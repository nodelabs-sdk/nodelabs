package keeper

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strconv"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Votes (D-14 to D-21, D-168). A vote is sent by a voting agent and counts
// for the agent's operator: one vote per operator per round of a
// distribution, which the operator's next vote in the round replaces
// (D-15). A new round's votes are new records: earlier rounds' votes stay
// until the distribution is finalized (D-168, D-169). Nothing about the operator's weight is read or stored, so
// a vote costs the same gas whatever the operator holds (D-6).
//
// The checks run in two places. A zero-fee vote's admission (AdmitFeeExempt)
// runs checkVote and then counts the agent's allowance. Every vote's handler
// runs checkVote again and then the rest. A vote that pays a fee skips
// admission, so it gets the same errors from the handler, which also counts
// it against the allowance (D-142). A zero-fee transaction carries one vote;
// a paid one may carry several, each counted (P-15).

// voteTarget is what checkVote found: the agent's voting-agent record, the
// distribution, the vote's key, and the operator's vote in this round, if
// any.
type voteTarget struct {
	day     uint32
	agent   types.VotingAgent
	dist    types.Distribution
	key     collections.Quad[string, uint32, uint32, string]
	prev    types.Vote
	hasPrev bool
}

// checkVote makes the checks admission and the handler share, in the
// Technical reference's order (D-16, D-20), after the checks against the
// coded limits, which read no state (MsgVote.CheckLimits: the
// implementation id's length, ErrInvalidImplementation; a reward count
// claims can prove, ErrInvalidVote):
//
//  1. the agent is a voting agent (ErrNotVotingAgent), and is active in
//     x/network under its operator (ErrNodeNotActive);
//  2. the distribution exists and is VOTING (WAITING or STALE:
//     ErrDistributionNotVoting; APPROVED or later: ErrDistributionApproved);
//  3. the vote names the current round (ErrWrongRound);
//  4. it is not the same root as the operator's vote in this round,
//     whichever of its agents sent it, while that vote still counts
//     (ErrDuplicateVote); it uses no allowance, since admission and the
//     handler both count the allowance only after this. A standing vote that no longer counts at a tally
//     (P-20: its agent was revoked, even if authorized again in a later
//     block, or is no longer an active node) is replaced by a vote for the
//     same root.
//
// It reads no weight. The vote must have passed Validate.
func (k Keeper) checkVote(ctx context.Context, msg *types.MsgVote) (voteTarget, error) {
	var t voteTarget
	if err := msg.CheckLimits(k.config.Limits); err != nil {
		return t, err
	}
	if err := k.requireNetwork(); err != nil {
		return t, err
	}
	day, err := types.DayFromDate(msg.Day)
	if err != nil {
		return t, err
	}
	t.day = day

	t.agent, err = k.VotingAgents.Get(ctx, msg.Agent)
	if errors.Is(err, collections.ErrNotFound) {
		return t, types.ErrNotVotingAgent.Wrapf("%s is not a voting agent", msg.Agent)
	}
	if err != nil {
		return t, err
	}
	active, err := k.networkKeeper.IsActiveNodeOf(ctx, sdk.MustAccAddressFromBech32(msg.Agent), sdk.MustAccAddressFromBech32(t.agent.Operator))
	if err != nil {
		return t, err
	}
	if !active {
		return t, types.ErrNodeNotActive.Wrapf("node %s is not active under %s", msg.Agent, t.agent.Operator)
	}

	t.dist, err = k.Distributions.Get(ctx, collections.Join(msg.DistributionType, day))
	if errors.Is(err, collections.ErrNotFound) {
		if !k.defs.Has(msg.DistributionType) {
			return t, types.ErrUnknownDistributionType.Wrapf("distribution type %q", msg.DistributionType)
		}
		return t, types.ErrDistributionNotFound.Wrapf("%s %s", msg.DistributionType, msg.Day)
	}
	if err != nil {
		return t, err
	}
	switch t.dist.Status {
	case types.StatusVoting:
	case types.StatusWaiting, types.StatusStale:
		return t, types.ErrDistributionNotVoting.Wrapf("%s %s is %s", msg.DistributionType, msg.Day, t.dist.Status)
	default:
		return t, types.ErrDistributionApproved.Wrapf("%s %s is %s", msg.DistributionType, msg.Day, t.dist.Status)
	}
	if msg.Round != t.dist.Round {
		return t, types.ErrWrongRound.Wrapf("%s %s is in round %d, not %d", msg.DistributionType, msg.Day, t.dist.Round, msg.Round)
	}

	t.key = collections.Join4(msg.DistributionType, day, msg.Round, t.agent.Operator)
	t.prev, err = k.Votes.Get(ctx, t.key)
	switch {
	case err == nil:
		t.hasPrev = true
		if bytes.Equal(t.prev.Root, msg.Root) {
			standing, err := k.standingVoteCounts(ctx, t)
			if err != nil {
				return t, err
			}
			if standing {
				return t, types.ErrDuplicateVote.Wrapf("operator %s's current vote is already for this root", t.agent.Operator)
			}
		}
	case !errors.Is(err, collections.ErrNotFound):
		return t, err
	}
	return t, nil
}

// standingVoteCounts reports whether the operator's standing vote, t.prev,
// still counts, by the tally's rule (voteStillValid). When the same agent
// sent it, step 1 has just read that agent's record and found it an active
// node of the operator, so only the time it was authorized is compared;
// otherwise the other agent's record and node are read.
func (k Keeper) standingVoteCounts(ctx context.Context, t voteTarget) (bool, error) {
	if t.prev.Agent == t.agent.Agent {
		return agentStanding{ok: true, authorizedTime: t.agent.AuthorizedTime}.counts(t.prev), nil
	}
	return k.voteStillValid(ctx, t.prev)
}

// useVoteAllowance counts a vote against its agent's allowance for the
// distribution and round (D-20): a vote is counted while the agent has used
// fewer than voting.agents.max_votes_per_round (ErrVoteLimitReached).
// Admission calls it for a zero-fee vote, whose use stays even if the
// handler then rejects the vote; the handler calls it for a paid vote.
//
// It emits no event: the Technical reference's event catalogue lists none
// for the allowance. The count is read by query (vote-allowance,
// Query/VoteAllowance) and is implied by the events: every vote that is
// recorded used one and emits EventVote. A paid vote that fails in its
// handler reverts its use with the rest of its writes. The one silent case
// is a zero-fee vote that passes admission (AdmitFeeExempt) and then fails
// in its handler: admission's use stays, and no event says so.
func (k Keeper) useVoteAllowance(ctx context.Context, msg *types.MsgVote, t voteTarget) error {
	params, err := k.GetParams(ctx)
	if err != nil {
		return err
	}
	key := collections.Join4(msg.DistributionType, t.day, t.dist.Round, msg.Agent)
	c, err := k.VoteCounters.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		c = types.VoteCounter{DistributionType: msg.DistributionType, Day: t.day, Round: t.dist.Round, Agent: msg.Agent}
	case err != nil:
		return err
	}
	if c.Used >= params.Voting.Agents.MaxVotesPerRound {
		return types.ErrVoteLimitReached.Wrapf("agent %s has used its %d votes on %s %s in round %d",
			msg.Agent, params.Voting.Agents.MaxVotesPerRound, msg.DistributionType, msg.Day, t.dist.Round)
	}
	c.Used++
	return k.VoteCounters.Set(ctx, key, c)
}

// Vote records the operator's vote. After checkVote it counts a paid vote
// against the agent's allowance (useVoteAllowance; admission counted a
// zero-fee one), then checks, in the Technical reference's order (D-21,
// D-64, D-82, D-146, D-151, D-173): the summary's reward denomination is the
// chain's (ErrRewardDenomMismatch); the summary's algorithm version is the
// one active for the day (ErrWrongAlgorithmVersion), and the running code
// defines its reward types (ErrUnsupportedAlgorithmVersion, FB-6); its tree format
// version is the date's version under the running code
// (ErrWrongFormatVersion), and the running code supports that version
// (ErrUnsupportedFormatVersion; also when the network's code gives the date
// no usable version, treeFormatVersion); the distribution summary leaf,
// built in that version, and its proof give a summary root (ErrInvalidSummaryProof) whose join
// with the rewards root is the root (ErrRootMismatch); the reward-type totals
// add up to the reward total (ErrSummaryTotalsMismatch); every reward type is in
// that algorithm version's list for the distribution type (ErrUnknownRewardType); and the
// total and each reward-type group are within the date's limits, read from
// the network's code now (readLimits, D-148; ErrAllocationExceeded). Limits
// that cannot be read fail the vote with ErrUnsupportedAlgorithmVersion when
// the rules do not support the version, else ErrLimitUnavailable (D-150).
//
// A vote whose snapshot height differs from the recorded one is recorded,
// with EventSnapshotHeightMismatch; its root can never be approved (D-5).
// The vote replaces the operator's earlier one in the round, leaving its
// votes in earlier rounds in place (D-168), and the root's summary, as
// the vote sent it, is stored by the first vote for it in the round. A vote
// that sent no implementation is stored with an empty one. No weight is read and no
// tally changes (D-6, D-15).
func (ms msgServer) Vote(ctx context.Context, msg *types.MsgVote) (*types.MsgVoteResponse, error) {
	if err := msg.Validate(); err != nil {
		return nil, err
	}
	k := ms.k
	t, err := k.checkVote(ctx, msg)
	if err != nil {
		return nil, err
	}

	if !feeexempt.Admitted(ctx) {
		if err := k.useVoteAllowance(ctx, msg, t); err != nil {
			return nil, err
		}
	}

	if msg.Summary.RewardDenom != k.config.RewardDenom {
		return nil, types.ErrRewardDenomMismatch.Wrapf("summary pays in %q, the chain's reward denomination is %q",
			msg.Summary.RewardDenom, k.config.RewardDenom)
	}
	version, ok, err := k.isActiveVersion(ctx, msg.Summary.AlgorithmVersion, t.day)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, types.ErrWrongAlgorithmVersion.Wrapf("version %d is not the one active for %s", msg.Summary.AlgorithmVersion, msg.Day)
	}
	if !k.defs.HasVersion(version.Version) {
		return nil, types.ErrUnsupportedAlgorithmVersion.Wrapf("the running code does not define algorithm version %d's reward types", version.Version)
	}
	if err := k.checkVoteFormatVersion(msg.Summary.TreeFormatVersion, t.day); err != nil {
		return nil, err
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	leaf, err := msg.SummaryLeaf(sdkCtx.ChainID(), t.day)
	if err != nil {
		return nil, err
	}
	root, rewardsRoot, aunts := msg.Words()
	summaryRoot, err := merkle.VerifyVoteRoot(root, rewardsRoot, leaf, aunts)
	switch {
	case errors.Is(err, merkle.ErrUnsupportedFormatVersion):
		// checkVoteFormatVersion has already refused it; kept so the
		// error stays the design's if the two ever disagree.
		return nil, types.ErrUnsupportedFormatVersion.Wrap(err.Error())
	case errors.Is(err, merkle.ErrRootMismatch):
		return nil, types.ErrRootMismatch.Wrap(err.Error())
	case err != nil:
		return nil, types.ErrInvalidSummaryProof.Wrap(err.Error())
	}

	if err := types.CheckSummaryAmounts(msg.DistributionType, msg.Summary.RewardTotal, msg.Summary.RewardTypeTotals,
		func(rewardType string) (bool, error) {
			_, ok := k.defs.RewardTypeOf(version.Version, msg.DistributionType, rewardType)
			return ok, nil
		}); err != nil {
		return nil, err
	}
	es, err := k.GetEmissionSettings(ctx)
	if err != nil {
		return nil, err
	}
	lim, err := k.readLimitsAt(ctx, msg.DistributionType, t.day, version, es)
	if err != nil {
		return nil, err
	}
	if err := types.CheckWithinLimits(msg.Summary.RewardTotal, msg.Summary.RewardTypeTotals, lim); err != nil {
		return nil, err
	}

	snapshot, err := k.Snapshots.Get(ctx, t.day)
	if err != nil {
		return nil, err
	}

	vote := types.Vote{
		DistributionType: msg.DistributionType, Day: t.day, Operator: t.agent.Operator, Agent: msg.Agent,
		Round: msg.Round, Root: msg.Root, Height: sdkCtx.BlockHeight(), Time: sdkCtx.BlockTime().UTC(),
	}
	if msg.Implementation != nil {
		vote.Implementation = *msg.Implementation
	}
	if err := k.Votes.Set(ctx, t.key, vote); err != nil {
		return nil, err
	}
	votedKey := collections.Join4(msg.DistributionType, t.day, msg.Round, msg.Root)
	if has, err := k.VotedRoots.Has(ctx, votedKey); err != nil {
		return nil, err
	} else if !has {
		if err := k.VotedRoots.Set(ctx, votedKey, types.VotedRoot{
			DistributionType: msg.DistributionType, Day: t.day, Round: msg.Round, Root: msg.Root,
			SummaryRoot: summaryRoot[:], RewardsRoot: msg.RewardsRoot, Summary: msg.Summary,
		}); err != nil {
			return nil, err
		}
	}

	// previous_root is the operator's earlier vote in this round. Its votes
	// in earlier rounds are other records: the event reports none.
	var prevRoot string
	if t.hasPrev {
		prevRoot = hex.EncodeToString(t.prev.Root)
	}
	common := []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyDistributionType, msg.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDay, msg.Day),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(msg.Round), 10)),
		sdk.NewAttribute(types.AttributeKeyOperator, vote.Operator),
		sdk.NewAttribute(types.AttributeKeyAgent, vote.Agent),
		sdk.NewAttribute(types.AttributeKeyRoot, hex.EncodeToString(msg.Root)),
	}
	voteAttrs := append(common,
		sdk.NewAttribute(types.AttributeKeyPreviousRoot, prevRoot),
		sdk.NewAttribute(types.AttributeKeyAlgorithmVersion, strconv.FormatUint(uint64(msg.Summary.AlgorithmVersion), 10)))
	// The implementation only if the vote sent one.
	if msg.Implementation != nil {
		voteAttrs = append(voteAttrs,
			sdk.NewAttribute(types.AttributeKeyImplementationID, msg.Implementation.Id),
			sdk.NewAttribute(types.AttributeKeyImplementationVersion, types.ImplementationVersion(*msg.Implementation)))
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeVote, voteAttrs...))
	if msg.Summary.SnapshotHeight != snapshot.Height {
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeSnapshotHeightMismatch, append(common,
			sdk.NewAttribute(types.AttributeKeyVoteSnapshotHeight, strconv.FormatInt(msg.Summary.SnapshotHeight, 10)),
			sdk.NewAttribute(types.AttributeKeySnapshotHeight, strconv.FormatInt(snapshot.Height, 10)))...))
	}
	return &types.MsgVoteResponse{}, nil
}

// checkVoteFormatVersion is the vote's tree format check (D-173, D-151): the
// summary's SDK Tree Format version must be the date's version under the
// running code (ErrWrongFormatVersion), and the running code must support
// it (ErrUnsupportedFormatVersion). A date for which the network's code
// gives no usable version (0, or a panic) fails with
// ErrUnsupportedFormatVersion whatever the summary states: no version can
// be right for it.
func (k Keeper) checkVoteFormatVersion(stated, day uint32) error {
	want := k.treeFormatVersion(day)
	if want == 0 {
		return types.ErrUnsupportedFormatVersion.Wrapf("the network's code gives %s no usable tree format version", types.DateFromDay(day))
	}
	if stated != want {
		return types.ErrWrongFormatVersion.Wrapf("summary states tree format version %d, %s's version is %d", stated, types.DateFromDay(day), want)
	}
	if !merkle.IsSupportedFormat(want) {
		return types.ErrUnsupportedFormatVersion.Wrapf("%s's tree format version %d is not supported by the running code", types.DateFromDay(day), want)
	}
	return nil
}
