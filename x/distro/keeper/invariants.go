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

// CheckInvariants runs the module audit (Audit) and validates the exported
// state as genesis (CheckExportedGenesis), and reports every problem either
// finds as one error, each audit problem wrapping ErrRecordMismatch with its code, or
// nil for none. A fault both find is reported by each. Tests call it after
// each step, between blocks, when the state is always valid genesis.
func (k Keeper) CheckInvariants(ctx context.Context) error {
	problems, err := k.Audit(ctx)
	if err != nil {
		return err
	}
	errs := make([]error, 0, len(problems)+1)
	for _, p := range problems {
		errs = append(errs, types.ErrRecordMismatch.Wrap(p.String()))
	}
	return errors.Join(append(errs, k.CheckExportedGenesis(ctx))...)
}

// CheckClaims checks the claim state beyond what CheckExportedGenesis'
// genesis validation covers (validateClaims: claims records against their
// dates, chunks against their claims records, minted_total and
// finalized_total against the distributions): each claim chunk is stored
// under the key its fields give, and ClaimChunksToPrune, which genesis does
// not export, holds exactly the dates that have a chunk and are CLOSED with
// every reward and their whole total paid (types.ClaimChunksPrunable,
// D-188). A date whose chunks were kept when read again before pruning is
// never added again.
func (k Keeper) CheckClaims(ctx context.Context) error {
	var errs []error
	want := map[string]bool{}
	closed := map[string]bool{}
	if err := k.Distributions.Walk(ctx, nil, func(key collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		c, fault, err := k.getClaims(ctx, key)
		if err != nil {
			return true, err
		}
		if fault == "" && types.ClaimChunksPrunable(d, &c) {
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
	more, err := compareKeySet(ctx, "ClaimChunksToPrune", k.ClaimChunksToPrune, want, claimWhere)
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

// CheckRecordKeys checks that each type record, snapshot, distribution,
// voting agent, vote, candidate root, counter, root tally, tally and round
// record is stored under the key its own fields give, and that each voted
// root's summary and rewards roots join to its root. Export writes the
// records only, so a record under the wrong key would change on export and
// import; a tally neither counts such a vote nor approves such a root, and
// writes each to the node's log as a record mismatch (ErrRecordMismatch
// here). The audit makes the same checks with the same words (the
// ...KeyFault functions).
func (k Keeper) CheckRecordKeys(ctx context.Context) error {
	var errs []error
	mismatch := func(fault string) {
		if fault != "" {
			errs = append(errs, types.ErrRecordMismatch.Wrap(fault))
		}
	}
	if err := k.DistributionTypes.Walk(ctx, nil, func(id string, s types.DistributionType) (bool, error) {
		mismatch(typeKeyFault(id, s))
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.Snapshots.Walk(ctx, nil, func(day uint32, s types.Snapshot) (bool, error) {
		mismatch(snapshotKeyFault(day, s))
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.Distributions.Walk(ctx, nil, func(key collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		mismatch(distributionKeyFault(key, d))
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.VotingAgents.Walk(ctx, nil, func(agent string, g types.VotingAgent) (bool, error) {
		mismatch(agentKeyFault(agent, g))
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.Votes.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, string], v types.Vote) (bool, error) {
		mismatch(voteKeyFault(key, v))
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.CandidateRoots.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, []byte], r types.CandidateRoot) (bool, error) {
		mismatch(candidateRootKeyFault(key, r))
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.VoteCounters.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, string], c types.VoteCounter) (bool, error) {
		mismatch(counterKeyFault(key, c))
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.RootTallies.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, []byte], t types.RootTally) (bool, error) {
		mismatch(rootTallyKeyFault(key, t))
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.Tallies.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint32], r types.Tally) (bool, error) {
		mismatch(tallyKeyFault(key, r))
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.DistributionRounds.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint32], r types.DistributionRound) (bool, error) {
		mismatch(roundKeyFault(key, r))
		return false, nil
	}); err != nil {
		return err
	}
	return sortedJoin(errs)
}

// The ...KeyFault functions say, in words, how a record is not stored under
// the key its own fields give, or "" when it is.

func typeKeyFault(id string, s types.DistributionType) string {
	if s.Id != id {
		return fmt.Sprintf("type record of %s is stored under %s", s.Id, id)
	}
	return ""
}

func snapshotKeyFault(day uint32, s types.Snapshot) string {
	if s.Day != day {
		return fmt.Sprintf("snapshot of %d is stored under %d", s.Day, day)
	}
	return ""
}

func distributionKeyFault(key collections.Pair[string, uint32], d types.Distribution) string {
	if d.DistributionType != key.K1() || d.Day != key.K2() {
		return fmt.Sprintf("distribution %s/%d is stored under %s/%d", d.DistributionType, d.Day, key.K1(), key.K2())
	}
	return ""
}

func agentKeyFault(agent string, g types.VotingAgent) string {
	if g.Agent != agent {
		return fmt.Sprintf("voting agent %s is stored under %s", g.Agent, agent)
	}
	return ""
}

func voteKeyFault(key collections.Quad[string, uint32, uint32, string], v types.Vote) string {
	if fields := voteKeyMismatch(key, v); fields != "" {
		return fmt.Sprintf("vote of %s on %s/%d round %d is stored under %s (%s)", v.Operator, v.DistributionType, v.Day, v.Round, voteKeyString(key), fields)
	}
	return ""
}

func candidateRootKeyFault(key collections.Quad[string, uint32, uint32, []byte], r types.CandidateRoot) string {
	if fields := types.CandidateRootMismatch(key.K1(), key.K2(), key.K3(), key.K4(), r); fields != "" {
		return fmt.Sprintf("candidate root %s does not match its key (%s)", candidateRootKeyString(key), fields)
	}
	return ""
}

func counterKeyFault(key collections.Quad[string, uint32, uint32, string], c types.VoteCounter) string {
	if c.DistributionType != key.K1() || c.Day != key.K2() || c.Round != key.K3() || c.Agent != key.K4() {
		return fmt.Sprintf("vote counter of %s on %s/%d round %d is stored under %s/%d round %d %s", c.Agent, c.DistributionType, c.Day, c.Round, key.K1(), key.K2(), key.K3(), key.K4())
	}
	return ""
}

func rootTallyKeyFault(key collections.Quad[string, uint32, uint32, []byte], t types.RootTally) string {
	if t.DistributionType != key.K1() || t.Day != key.K2() || t.Round != key.K3() || !bytes.Equal(t.Root, key.K4()) {
		return fmt.Sprintf("root tally of %s/%d round %d is stored under %s/%d round %d", t.DistributionType, t.Day, t.Round, key.K1(), key.K2(), key.K3())
	}
	return ""
}

func tallyKeyFault(key collections.Triple[string, uint32, uint32], r types.Tally) string {
	if r.DistributionType != key.K1() || r.Day != key.K2() || r.Round != key.K3() {
		return fmt.Sprintf("tally of %s/%d round %d is stored under %s/%d round %d", r.DistributionType, r.Day, r.Round, key.K1(), key.K2(), key.K3())
	}
	return ""
}

func roundKeyFault(key collections.Triple[string, uint32, uint32], r types.DistributionRound) string {
	if r.DistributionType != key.K1() || r.Day != key.K2() || r.Round != key.K3() {
		return fmt.Sprintf("round record of %s/%d round %d is stored under %s/%d round %d", r.DistributionType, r.Day, r.Round, key.K1(), key.K2(), key.K3())
	}
	return ""
}

// CheckExportedGenesis exports the whole state and validates it as genesis,
// with the network's coded types, as InitGenesis would (ValidateWithTypes).
// Among much else: the state agrees with the types in code, every vote has
// its candidate root, every vote, candidate root, counter, root tally and tally
// record is on a distribution that is VOTING, APPROVED, FINALIZED or
// CLOSED, in its current round, each voted summary's reward types are named
// for its distribution type and its totals add up, each date's
// claimed_reward_total is within its summary's reward_total (nothing about the
// limits is stored to compare with, D-148), and every distribution approved
// or later (APPROVED, FINALIZED or CLOSED) has its approving tally and a
// round record whose root's tally meets every threshold in force at that
// tally against that tally's eligible totals and the groups stored with it
// (D-6, D-22, D-121, D-178).
//
// It also checks the operators' daily counts of voting-agent changes
// (AgentChangeCounters) with genesis validation's own rule
// (validateAgentChangeCounters): a canonical operator address, a count of at
// least 1 and a time. A counter's record does not repeat its key, so the
// export names each counter by its key, and a counter stored under anything
// but a canonical operator address is reported as a bad operator address.
func (k Keeper) CheckExportedGenesis(ctx context.Context) error {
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

// CheckChallenges checks the challenges beyond what CheckExportedGenesis'
// genesis validation covers (validateChallengeRecords: ids from 1 to
// challenge_seq, each challenge's date exists, open_challenge_count equals each
// date's OPEN and UNDER_REVIEW challenges, and each support names a
// challenge). Export writes the records only, so what it adds is about the
// keys and the bond account:
//
//   - each challenge is stored under its own id, and
//     ChallengesByDistribution holds exactly one (type, day, id) entry per
//     challenge;
//   - each support is stored under its challenge id and address;
//   - the bond account, distro_bonds, holds at least the bonds of the OPEN
//     and UNDER_REVIEW challenges. It may hold more: anyone can send coins
//     to it. What the distro module account holds does not count.
func (k Keeper) CheckChallenges(ctx context.Context) error {
	var errs []error
	index := map[string]bool{}
	held := sdk.NewCoins()
	if err := k.Challenges.Walk(ctx, nil, func(id uint64, c types.Challenge) (bool, error) {
		if c.Id != id {
			errs = append(errs, fmt.Errorf("challenge stored under %d has id %d", id, c.Id))
		}
		index[fmt.Sprintf("%s/%s/%d", c.DistributionType, types.DateFromDay(c.Day), id)] = true
		if types.IsUnresolved(c.Status) {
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
	if err := k.ChallengeSupporters.Walk(ctx, nil, func(key collections.Pair[uint64, string], s types.ChallengeSupporter) (bool, error) {
		if s.ChallengeId != key.K1() || s.Address != key.K2() {
			errs = append(errs, fmt.Errorf("support stored under %d/%s is %d/%s", key.K1(), key.K2(), s.ChallengeId, s.Address))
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
