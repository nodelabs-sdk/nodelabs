package keeper

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strconv"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Votes (D-14 to D-21). A vote is sent by a voting agent and counts for the
// agent's operator: one vote per operator per distribution, which the next
// replaces (D-15). Nothing about the operator's weight is read or stored, so
// a vote costs the same gas whatever the operator holds (D-6).
//
// The checks run in two places. A zero-fee vote's admission (AdmitFeeExempt)
// runs checkVote and then counts the agent's allowance. Every vote's handler
// runs checkVote again and then the rest. A vote that pays a fee skips
// admission, so it gets the same errors from the handler and is not counted
// against the allowance (Q-9).

// voteTarget is what checkVote found: the agent's grant, the distribution
// and its key, and the operator's current vote, if any.
type voteTarget struct {
	day     uint32
	grant   types.VotingAgentGrant
	dist    types.Distribution
	key     collections.Triple[string, uint32, string]
	prev    types.Vote
	hasPrev bool
}

// checkVote makes the checks admission and the handler share, in the
// Technical reference's order (D-16, D-20):
//
//  1. the agent has an ACTIVE grant (ErrNotVotingAgent), and its node is
//     active in x/network under the grant's operator (ErrNodeNotActive);
//  2. the distribution exists and is VOTING (WAITING or STALE:
//     ErrDistributionNotVoting; APPROVED or later: ErrDistributionApproved);
//  3. the vote names the current round (ErrWrongRound);
//  4. it is not the operator's current vote again, same round and root,
//     whichever of its agents sent it, while that vote still counts
//     (ErrDuplicateVote). A standing vote whose agent has lost its grant
//     or whose node is no longer active does not count at a tally (P-20),
//     so a vote for the same root replaces it.
//
// It reads no weight. The vote must have passed Validate.
func (k Keeper) checkVote(ctx context.Context, msg *types.MsgVote) (voteTarget, error) {
	var t voteTarget
	if err := k.requireNetwork(); err != nil {
		return t, err
	}
	day, err := types.DayFromDate(msg.Day)
	if err != nil {
		return t, err
	}
	t.day = day

	id, err := k.ActiveGrantByNode.Get(ctx, msg.Agent)
	if errors.Is(err, collections.ErrNotFound) {
		return t, types.ErrNotVotingAgent.Wrapf("%s has no active grant", msg.Agent)
	}
	if err != nil {
		return t, err
	}
	if t.grant, err = k.VotingAgentGrants.Get(ctx, id); err != nil {
		return t, err
	}
	active, err := k.networkKeeper.IsActiveNodeOf(ctx, sdk.MustAccAddressFromBech32(msg.Agent), sdk.MustAccAddressFromBech32(t.grant.Operator))
	if err != nil {
		return t, err
	}
	if !active {
		return t, types.ErrNodeNotActive.Wrapf("node %s is not active under %s", msg.Agent, t.grant.Operator)
	}

	t.dist, err = k.Distributions.Get(ctx, collections.Join(msg.DistributionType, day))
	if errors.Is(err, collections.ErrNotFound) {
		if has, err := k.DistributionTypes.Has(ctx, msg.DistributionType); err != nil {
			return t, err
		} else if !has {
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

	t.key = collections.Join3(msg.DistributionType, day, t.grant.Operator)
	t.prev, err = k.Votes.Get(ctx, t.key)
	switch {
	case err == nil:
		t.hasPrev = true
		if t.prev.Round == msg.Round && bytes.Equal(t.prev.Root, msg.Root) {
			standing, err := k.standingVoteCounts(ctx, t)
			if err != nil {
				return t, err
			}
			if standing {
				return t, types.ErrDuplicateVote.Wrapf("operator %s's current vote is already for this root", t.grant.Operator)
			}
		}
	case !errors.Is(err, collections.ErrNotFound):
		return t, err
	}
	return t, nil
}

// standingVoteCounts reports whether the operator's standing vote, t.prev,
// still counts, by the tally's rule (voteStillValid). When it was cast under
// the grant this vote is sent under, step 1 has just found that grant ACTIVE
// and its node active under the operator, so it counts with no further
// read; otherwise its own grant and node are read.
func (k Keeper) standingVoteCounts(ctx context.Context, t voteTarget) (bool, error) {
	if t.prev.GrantId == t.grant.GrantId && t.prev.Agent == t.grant.Node && t.prev.Operator == t.grant.Operator {
		return true, nil
	}
	return k.voteStillValid(ctx, t.prev)
}

// Vote records the operator's vote. After checkVote it checks, in the
// Technical reference's order (D-21, D-64, D-82): the algorithm version is
// the one active for the day (ErrWrongAlgorithmVersion); the summary leaf
// and its proof give a summary root (ErrInvalidSummaryProof) whose join with
// the rewards root is the root (ErrRootMismatch); the reward-type totals add
// up to the total (ErrSummaryTotalsMismatch); every reward type is
// registered for the distribution's type (ErrUnknownRewardType); and the
// total is within the allocation and each reward-type limit within its
// amount (ErrAllocationExceeded).
//
// A vote whose snapshot height differs from the recorded one is recorded,
// with EventSnapshotHeightMismatch; its root can never be approved (D-5).
// The vote replaces the operator's earlier one, and the root's summary is
// stored by the first vote for it in the round. No weight is read and no
// tally changes (D-6, D-15). It does not count the allowance: admission did
// that, for a zero-fee vote.
func (ms msgServer) Vote(ctx context.Context, msg *types.MsgVote) (*types.MsgVoteResponse, error) {
	if err := msg.Validate(); err != nil {
		return nil, err
	}
	k := ms.k
	t, err := k.checkVote(ctx, msg)
	if err != nil {
		return nil, err
	}

	if ok, err := k.isActiveVersion(ctx, msg.AlgorithmVersion, t.day); err != nil {
		return nil, err
	} else if !ok {
		return nil, types.ErrWrongAlgorithmVersion.Wrapf("version %d is not the one active for %s", msg.AlgorithmVersion, msg.Day)
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	leaf, err := msg.SummaryLeaf(sdkCtx.ChainID(), t.day)
	if err != nil {
		return nil, err
	}
	root, rewardsRoot, aunts := msg.Words()
	summaryRoot, err := merkle.VerifyVoteRoot(root, rewardsRoot, leaf, aunts)
	switch {
	case errors.Is(err, merkle.ErrRootMismatch):
		return nil, types.ErrRootMismatch.Wrap(err.Error())
	case err != nil:
		return nil, types.ErrInvalidSummaryProof.Wrap(err.Error())
	}

	if err := types.CheckSummaryAmounts(msg.DistributionType, msg.Summary.TotalAmount, msg.Summary.RewardTypeTotals,
		t.dist.Allocation, t.dist.RewardTypeLimits, func(rewardType string) (bool, error) {
			return k.RewardTypesByDistributionType.Has(ctx, collections.Join(msg.DistributionType, rewardType))
		}); err != nil {
		return nil, err
	}

	snapshot, err := k.Snapshots.Get(ctx, t.day)
	if err != nil {
		return nil, err
	}

	vote := types.Vote{
		DistributionType: msg.DistributionType, Day: t.day, Operator: t.grant.Operator, Agent: msg.Agent,
		Round: msg.Round, Root: msg.Root, AlgorithmVersion: msg.AlgorithmVersion, Implementation: msg.Implementation,
		Height: sdkCtx.BlockHeight(), Time: sdkCtx.BlockTime().UTC(), GrantId: t.grant.GrantId,
	}
	if err := k.Votes.Set(ctx, t.key, vote); err != nil {
		return nil, err
	}
	summaryKey := collections.Join4(msg.DistributionType, t.day, msg.Round, msg.Root)
	if has, err := k.RootSummaries.Has(ctx, summaryKey); err != nil {
		return nil, err
	} else if !has {
		if err := k.RootSummaries.Set(ctx, summaryKey, types.RootSummary{
			DistributionType: msg.DistributionType, Day: t.day, Round: msg.Round, Root: msg.Root,
			SummaryRoot: summaryRoot[:], RewardsRoot: msg.RewardsRoot, Summary: msg.StoredSummary(),
		}); err != nil {
			return nil, err
		}
	}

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
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeVote, append(common,
		sdk.NewAttribute(types.AttributeKeyPreviousRoot, prevRoot),
		sdk.NewAttribute(types.AttributeKeyAlgorithmVersion, strconv.FormatUint(uint64(msg.AlgorithmVersion), 10)),
		sdk.NewAttribute(types.AttributeKeyImplementationID, msg.Implementation.Id),
		sdk.NewAttribute(types.AttributeKeyImplementationVersion, types.ImplementationVersion(msg.Implementation)))...))
	if msg.Summary.SnapshotHeight != snapshot.SnapshotHeight {
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeSnapshotHeightMismatch, append(common,
			sdk.NewAttribute(types.AttributeKeyVoteSnapshotHeight, strconv.FormatInt(msg.Summary.SnapshotHeight, 10)),
			sdk.NewAttribute(types.AttributeKeySnapshotHeight, strconv.FormatInt(snapshot.SnapshotHeight, 10)))...))
	}
	return &types.MsgVoteResponse{}, nil
}
