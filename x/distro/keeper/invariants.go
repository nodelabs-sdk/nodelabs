package keeper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Consistency checks over the voting state. Like x/network's, they are plain
// keeper methods rather than sdk.Invariant, which is deprecated with
// x/crisis. They can be called from tests, a debug query or an upgrade.

// CheckInvariants runs every check and reports all problems.
func (k Keeper) CheckInvariants(ctx context.Context) error {
	return errors.Join(
		k.CheckVotingIndexes(ctx),
		k.CheckRecordKeys(ctx),
		k.CheckVotingRecords(ctx),
		k.CheckChallenges(ctx),
		k.CheckClaims(ctx),
		k.CheckWalletHolds(ctx),
	)
}

// CheckWalletHolds checks that each wallet hold is stored under its own
// wallet's key: the address bytes its wallet field names. Export writes the
// holds only, so a hold under another key would move on export and import,
// and a claim, which reads its recipient's key, would not see it.
func (k Keeper) CheckWalletHolds(ctx context.Context) error {
	var errs []error
	if err := k.WalletHolds.Walk(ctx, nil, func(key sdk.AccAddress, h types.WalletHold) (bool, error) {
		if key.String() != h.Wallet {
			errs = append(errs, types.ErrRecordMismatch.Wrapf("wallet hold under %s carries wallet %q", key, h.Wallet))
		}
		return false, nil
	}); err != nil {
		return err
	}
	return sortedJoin(errs)
}

// CheckClaims checks the claim state beyond what CheckVotingRecords'
// genesis validation covers (validateClaims: chunks against their dates,
// leaves_claimed against the bits, minted_total and finalized_total against
// the distributions,
// closed_days_to_prune against the dates): each claim chunk is stored under
// the key its fields give, and the prune queue, which genesis does not
// export, holds exactly the dates that have a chunk and are CLOSED with
// every reward and their whole total paid (types.ClaimChunksPrunable,
// D-188). A date that closed with less, or failed that check when it was
// read again before pruning, is never queued again: its chunks are kept.
func (k Keeper) CheckClaims(ctx context.Context) error {
	var errs []error
	want := map[string]bool{}
	closed := map[string]bool{}
	if err := k.Distributions.Walk(ctx, nil, func(key collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		if types.ClaimChunksPrunable(d) {
			closed[claimWhere(key)] = true
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.ClaimChunks.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint64], c types.ClaimChunk) (bool, error) {
		if c.DistributionType != key.K1() || c.Day != key.K2() || c.Chunk != key.K3() {
			errs = append(errs, types.ErrRecordMismatch.Wrapf("claim chunk under %s/%s/%d carries %s/%s/%d",
				key.K1(), types.DateFromDay(key.K2()), key.K3(), c.DistributionType, types.DateFromDay(c.Day), c.Chunk))
		}
		if w := claimWhere(collections.Join(key.K1(), key.K2())); closed[w] {
			want[w] = true
		}
		return false, nil
	}); err != nil {
		return err
	}
	more, err := compareKeySet(ctx, "prune queue", k.ClosedDaysToPrune, want, claimWhere)
	if err != nil {
		return err
	}
	return sortedJoin(append(errs, more...))
}

// CheckVotingIndexes rebuilds AgentsByOperator from the voting agents and
// compares: it holds exactly one (operator, agent) entry per voting agent.
func (k Keeper) CheckVotingIndexes(ctx context.Context) error {
	byOperator := map[string]bool{}
	if err := k.VotingAgents.Walk(ctx, nil, func(_ string, g types.VotingAgent) (bool, error) {
		byOperator[g.Operator+"/"+g.Agent] = true
		return false, nil
	}); err != nil {
		return err
	}
	errs, err := compareKeySet(ctx, "operator agent index", k.AgentsByOperator, byOperator,
		func(key collections.Pair[string, string]) string { return key.K1() + "/" + key.K2() })
	if err != nil {
		return err
	}
	return sortedJoin(errs)
}

// compareKeySet reports the entries of an index that want does not name and
// the names in want the index lacks.
func compareKeySet[K any](ctx context.Context, what string, ks collections.KeySet[K], want map[string]bool, name func(K) string) ([]error, error) {
	var errs []error
	seen := map[string]bool{}
	if err := ks.Walk(ctx, nil, func(key K) (bool, error) {
		n := name(key)
		if !want[n] {
			errs = append(errs, fmt.Errorf("%s: %s has no matching record", what, n))
		}
		seen[n] = true
		return false, nil
	}); err != nil {
		return nil, err
	}
	for n := range want {
		if !seen[n] {
			errs = append(errs, fmt.Errorf("%s: %s is missing", what, n))
		}
	}
	return errs, nil
}

// CheckRecordKeys checks that each type state, snapshot, distribution,
// voting agent, vote, voted root, counter, root tally, tally record and round
// record is stored under the key its own fields give, and that each voted
// root's summary and rewards roots join to its root. Export writes the
// records only, so a record under the wrong key would change on export and
// import; a tally neither counts such a vote nor approves such a root, and
// reports each with EventRecordMismatch (ErrRecordMismatch here).
func (k Keeper) CheckRecordKeys(ctx context.Context) error {
	var errs []error
	mismatch := func(format string, args ...any) {
		errs = append(errs, types.ErrRecordMismatch.Wrapf(format, args...))
	}
	if err := k.DistributionTypeStates.Walk(ctx, nil, func(id string, s types.DistributionTypeState) (bool, error) {
		if s.DistributionType != id {
			mismatch("type state of %s is stored under %s", s.DistributionType, id)
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.Snapshots.Walk(ctx, nil, func(day uint32, s types.Snapshot) (bool, error) {
		if s.Day != day {
			mismatch("snapshot of %d is stored under %d", s.Day, day)
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.Distributions.Walk(ctx, nil, func(key collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		if d.DistributionType != key.K1() || d.Day != key.K2() {
			mismatch("distribution %s/%d is stored under %s/%d", d.DistributionType, d.Day, key.K1(), key.K2())
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.VotingAgents.Walk(ctx, nil, func(agent string, g types.VotingAgent) (bool, error) {
		if g.Agent != agent {
			mismatch("voting agent %s is stored under %s", g.Agent, agent)
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.Votes.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, string], v types.Vote) (bool, error) {
		if fields := voteKeyMismatch(key, v); fields != "" {
			mismatch("vote of %s on %s/%d round %d is stored under %s (%s)", v.Operator, v.DistributionType, v.Day, v.Round, voteKeyString(key), fields)
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.VotedRoots.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, []byte], r types.VotedRoot) (bool, error) {
		if fields := types.VotedRootMismatch(key.K1(), key.K2(), key.K3(), key.K4(), r); fields != "" {
			mismatch("voted root %s does not match its key (%s)", votedRootKeyString(key), fields)
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.VoteCounters.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, string], c types.VoteCounter) (bool, error) {
		if c.DistributionType != key.K1() || c.Day != key.K2() || c.Round != key.K3() || c.Agent != key.K4() {
			mismatch("vote counter of %s on %s/%d round %d is stored under %s/%d round %d %s", c.Agent, c.DistributionType, c.Day, c.Round, key.K1(), key.K2(), key.K3(), key.K4())
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.RootTallies.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, []byte], t types.RootTally) (bool, error) {
		if t.DistributionType != key.K1() || t.Day != key.K2() || t.Round != key.K3() || !bytes.Equal(t.Root, key.K4()) {
			mismatch("root tally of %s/%d round %d is stored under %s/%d round %d", t.DistributionType, t.Day, t.Round, key.K1(), key.K2(), key.K3())
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.TallyRecords.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint32], r types.TallyRecord) (bool, error) {
		if r.DistributionType != key.K1() || r.Day != key.K2() || r.Round != key.K3() {
			mismatch("tally record of %s/%d round %d is stored under %s/%d round %d", r.DistributionType, r.Day, r.Round, key.K1(), key.K2(), key.K3())
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.DistributionRounds.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint32], r types.DistributionRound) (bool, error) {
		if r.DistributionType != key.K1() || r.Day != key.K2() || r.Round != key.K3() {
			mismatch("round record of %s/%d round %d is stored under %s/%d round %d", r.DistributionType, r.Day, r.Round, key.K1(), key.K2(), key.K3())
		}
		return false, nil
	}); err != nil {
		return err
	}
	return sortedJoin(errs)
}

// CheckVotingRecords exports the state and validates it as genesis, with
// the network's coded types, as InitGenesis would (ValidateWithTypes): the
// state agrees with the types in code, every vote has its voted root,
// every vote, voted root, counter, root tally and tally record is on a
// distribution that is VOTING, APPROVED, FINALIZED or CLOSED, in its current
// round, each summary names reward types usable on its date and its totals
// add up, each date's amount_claimed is within its summary's reward_total
// (nothing about the limits is stored to compare with, D-148), and every distribution approved or later (APPROVED, FINALIZED or CLOSED) has
// its approving tally and a round record
// whose root's tally meets every threshold in force at that tally against
// that tally's eligible totals and the groups stored with it (D-6, D-22,
// D-121, D-178).
//
// It also checks the operators' daily counts of voting-agent changes
// (AgentChangeCounters) with genesis validation's own rule
// (validateAgentChangeCounters): a canonical operator address, a count of at
// least 1 and a time. A counter's record does not repeat its key, so the
// export names each counter by its key, and a counter stored under anything
// but a canonical operator address is reported as a bad operator address.
func (k Keeper) CheckVotingRecords(ctx context.Context) error {
	gs, err := k.ExportGenesis(ctx)
	if err != nil {
		return err
	}
	if err := gs.ValidateWithTypes(k.defs); err != nil {
		return fmt.Errorf("exported state is not valid genesis: %w", err)
	}
	return nil
}

func sortedJoin(errs []error) error {
	// Map walks above make the order of some lines random; sort them so a
	// report reads the same every time.
	sort.Slice(errs, func(i, j int) bool { return errs[i].Error() < errs[j].Error() })
	return errors.Join(errs...)
}

// CheckChallenges checks the challenges against their index, their dates
// and the module account:
//
//   - each challenge is stored under its own id, at most challenge_seq, and
//     ChallengesByDistribution holds exactly one (type, day, id) entry per
//     challenge;
//   - each challenge's date exists, and its open_challenges equals its OPEN
//     and UNDER_REVIEW challenges, for every date;
//   - each support is stored under its challenge id and supporter, and names
//     a challenge;
//   - the module account holds at least the bonds of the OPEN and
//     UNDER_REVIEW challenges. It may hold more: anyone can send coins to
//     it.
func (k Keeper) CheckChallenges(ctx context.Context) error {
	var errs []error
	seq, err := k.ChallengeSeq.Peek(ctx)
	if err != nil {
		return err
	}
	index := map[string]bool{}
	open := map[string]uint64{}
	held := sdk.NewCoins()
	if err := k.Challenges.Walk(ctx, nil, func(id uint64, c types.Challenge) (bool, error) {
		if c.ChallengeId != id {
			errs = append(errs, fmt.Errorf("challenge stored under %d has id %d", id, c.ChallengeId))
		}
		if id == 0 || id > seq {
			errs = append(errs, fmt.Errorf("challenge %d: ids run from 1 to challenge_seq %d", id, seq))
		}
		dateKey := c.DistributionType + "/" + types.DateFromDay(c.Day)
		index[fmt.Sprintf("%s/%d", dateKey, id)] = true
		if has, err := k.Distributions.Has(ctx, collections.Join(c.DistributionType, c.Day)); err != nil {
			return true, err
		} else if !has {
			errs = append(errs, fmt.Errorf("challenge %d: no distribution %s", id, dateKey))
		}
		if types.IsUnresolved(c.Status) {
			open[dateKey]++
			held = held.Add(c.Bond)
		}
		return false, nil
	}); err != nil {
		return err
	}
	idxErrs, err := compareKeySet(ctx, "challenge index", k.ChallengesByDistribution, index,
		func(key collections.Triple[string, uint32, uint64]) string {
			return fmt.Sprintf("%s/%s/%d", key.K1(), types.DateFromDay(key.K2()), key.K3())
		})
	if err != nil {
		return err
	}
	errs = append(errs, idxErrs...)
	if err := k.Distributions.Walk(ctx, nil, func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		dateKey := d.DistributionType + "/" + types.DateFromDay(d.Day)
		if d.OpenChallenges != open[dateKey] {
			errs = append(errs, fmt.Errorf("distribution %s has open_challenges %d, but %d of its challenges are OPEN or UNDER_REVIEW",
				dateKey, d.OpenChallenges, open[dateKey]))
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.ChallengeSupports.Walk(ctx, nil, func(key collections.Pair[uint64, string], s types.ChallengeSupport) (bool, error) {
		if s.ChallengeId != key.K1() || s.Supporter != key.K2() {
			errs = append(errs, fmt.Errorf("support stored under %d/%s is %d/%s", key.K1(), key.K2(), s.ChallengeId, s.Supporter))
		}
		if has, err := k.Challenges.Has(ctx, key.K1()); err != nil {
			return true, err
		} else if !has {
			errs = append(errs, fmt.Errorf("support %d/%s: no such challenge", key.K1(), key.K2()))
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.checkBondsHeld(ctx, held); err != nil {
		errs = append(errs, err)
	}
	return sortedJoin(errs)
}
