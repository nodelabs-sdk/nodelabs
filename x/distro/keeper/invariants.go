package keeper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	"cosmossdk.io/collections"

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
	)
}

// CheckVotingIndexes rebuilds the indexes from the records and compares:
// ActiveGrantByNode and ActiveGrantsByOperator hold exactly the ACTIVE
// grants, GrantsByOperator and NodesGrantedByOperator every grant, and
// GrantSeq is past every grant id.
func (k Keeper) CheckVotingIndexes(ctx context.Context) error {
	active := map[string]uint64{}
	byOperator, activeByOperator, nodesByOperator := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var maxID uint64
	if err := k.VotingAgentGrants.Walk(ctx, nil, func(id uint64, g types.VotingAgentGrant) (bool, error) {
		name := fmt.Sprintf("%s/%d", g.Operator, id)
		if g.Status == types.GrantActive {
			active[g.Node] = id
			activeByOperator[name] = true
		}
		byOperator[name] = true
		nodesByOperator[g.Operator+"/"+g.Node] = true
		maxID = max(maxID, id)
		return false, nil
	}); err != nil {
		return err
	}
	var errs []error
	if err := k.ActiveGrantByNode.Walk(ctx, nil, func(node string, id uint64) (bool, error) {
		if want, ok := active[node]; !ok || want != id {
			errs = append(errs, fmt.Errorf("active grant index: node %s points at grant %d, the records say %d", node, id, want))
		}
		delete(active, node)
		return false, nil
	}); err != nil {
		return err
	}
	for node, id := range active {
		errs = append(errs, fmt.Errorf("active grant index: node %s's ACTIVE grant %d is missing", node, id))
	}
	idName := func(key collections.Pair[string, uint64]) string { return fmt.Sprintf("%s/%d", key.K1(), key.K2()) }
	strName := func(key collections.Pair[string, string]) string { return key.K1() + "/" + key.K2() }
	for _, check := range []func() ([]error, error){
		func() ([]error, error) {
			return compareKeySet(ctx, "operator grant index", k.GrantsByOperator, byOperator, idName)
		},
		func() ([]error, error) {
			return compareKeySet(ctx, "operator active grant index", k.ActiveGrantsByOperator, activeByOperator, idName)
		},
		func() ([]error, error) {
			return compareKeySet(ctx, "operator node index", k.NodesGrantedByOperator, nodesByOperator, strName)
		},
	} {
		found, err := check()
		if err != nil {
			return err
		}
		errs = append(errs, found...)
	}
	if seq, err := k.GrantSeq.Peek(ctx); err != nil {
		return err
	} else if maxID > 0 && seq <= maxID {
		errs = append(errs, fmt.Errorf("grant sequence %d is not past grant id %d", seq, maxID))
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
// grant, vote, voted root, counter, root tally, tally record and round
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
	if err := k.VotingAgentGrants.Walk(ctx, nil, func(id uint64, g types.VotingAgentGrant) (bool, error) {
		if g.GrantId != id {
			mismatch("grant %d is stored under id %d", g.GrantId, id)
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.Votes.Walk(ctx, nil, func(key collections.Triple[string, uint32, string], v types.Vote) (bool, error) {
		if fields := voteKeyMismatch(key, v); fields != "" {
			mismatch("vote of %s on %s/%d is stored under %s/%d/%s (%s)", v.Operator, v.DistributionType, v.Day, key.K1(), key.K2(), key.K3(), fields)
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
// every vote, voted root, counter, root tally and tally record is on a VOTING
// or APPROVED distribution in its current round, every vote names a grant
// of its operator to its agent, each summary names reward types usable on
// its date and is within the allocation and limits, the settings meet the
// voter-group rule,
// and every approved distribution has its approving tally and a round record
// whose root's tally meets every threshold in force at that tally against
// that tally's eligible totals (D-6, D-22, D-121).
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
