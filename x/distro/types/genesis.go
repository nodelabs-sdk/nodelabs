package types

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// DefaultGenesis is the default genesis state. Its emission settings carry
// no base_decimals and it has no algorithm version, because the design gives
// neither, and its challenge bond is unset. It passes Validate. A network
// whose code defines types sets the emission settings and an algorithm
// version covering their start days in its own default genesis, which the
// keeper's start-up checks require.
func DefaultGenesis() *GenesisState {
	return &GenesisState{
		Params:           DefaultParams(),
		TrustedMembers:   []string{},
		Grants:           []accesstypes.Grant{},
		EmissionSettings: DefaultEmissionSettings(),
		ModuleTotals:     ModuleTotals{MintedTotal: math.ZeroInt(), EscrowedBonds: sdk.Coins{}},
	}
}

// Validate checks the genesis state on its own, without the network's type
// definitions: params, trusted members, grants, emission settings, module
// totals, type states, the block-processing singletons, snapshots,
// distributions, voting-agent grants, votes, root summaries and vote
// counters, root tallies, tally records and round records. A type's start
// day is taken from its state (last_finalized_day + 1, until finalization
// exists). The checks that need the definitions are made by
// ValidateWithTypes, which the module's genesis validation and InitGenesis
// use.
//
// Distributions are imported only while WAITING, VOTING or APPROVED, the
// statuses reached so far; the other lifecycle collections are imported by
// the stage that owns them, and until then a non-empty list is rejected
// rather than silently dropped.
//
// Block processing reads all of this without a gas limit and cannot fail
// without stopping the chain, so anything that would make it fail is refused
// here.
func (gs GenesisState) Validate() error { return gs.validate(nil) }

// ValidateWithTypes is Validate with the network's type definitions. It
// also checks that every type state and distribution names a type defined
// in code, that each defined type's start day is covered by an algorithm
// version, the start-up rules against the imported state
// (CheckTypesAgainstState), that each type's dates run unbroken from its
// start day through last_snapshot_day or its last date, that a type with no
// state starts after last_snapshot_day (CheckNewTypeStartDays), that grants
// name defined types, and that root summaries name reward types of their
// own distribution type usable on their date.
func (gs GenesisState) ValidateWithTypes(defs TypeDefinitions) error { return gs.validate(&defs) }

func (gs GenesisState) validate(defs *TypeDefinitions) error {
	if err := gs.Params.Validate(); err != nil {
		return err
	}
	if err := ValidateTrustedMembers(gs.TrustedMembers); err != nil {
		return fmt.Errorf("trusted_members: %w", err)
	}
	if gs.ModuleTotals.MintedTotal.IsNil() || gs.ModuleTotals.MintedTotal.IsNegative() {
		return fmt.Errorf("module_totals.minted_total must be >= 0")
	}
	if err := gs.ModuleTotals.EscrowedBonds.Validate(); err != nil {
		return fmt.Errorf("module_totals.escrowed_bonds: %w", err)
	}
	if err := gs.EmissionSettings.ValidateAgainst(gs.ModuleTotals.MintedTotal); err != nil {
		return err
	}
	if err := ValidateAlgorithmVersions(gs.AlgorithmVersions); err != nil {
		return err
	}
	for _, v := range gs.AlgorithmVersions {
		if err := ValidatePrecisionFits(v, gs.EmissionSettings); err != nil {
			return err
		}
	}

	if len(gs.TypeStates) > MaxDistributionTypes {
		return ErrInvalidTypeConfig.Wrapf("%d type states, more than %d", len(gs.TypeStates), MaxDistributionTypes)
	}
	statesByID := map[string]DistributionTypeState{}
	for _, s := range gs.TypeStates {
		if err := ValidateDistributionTypeID(s.DistributionType); err != nil {
			return err
		}
		if _, dup := statesByID[s.DistributionType]; dup {
			return fmt.Errorf("type state for %q listed twice", s.DistributionType)
		}
		if err := validateTypeState(s); err != nil {
			return err
		}
		statesByID[s.DistributionType] = s
	}

	// typesByID holds what is known of each type: the definition when the
	// definitions are given; otherwise only the start day, from the state.
	typesByID := map[string]DistributionType{}
	if defs != nil {
		for _, t := range defs.List() {
			typesByID[t.Id] = t
			// A type's start day must be covered by an algorithm version, or
			// its first distribution would have no precision. Versions are in
			// activation order and never removed, so the first covers every
			// later day too.
			if len(gs.AlgorithmVersions) == 0 || gs.AlgorithmVersions[0].ActivationDay > t.StartDay {
				return ErrAlgorithmVersionNotFound.Wrapf("no algorithm version covers distribution type %q start day %s", t.Id, DateFromDay(t.StartDay))
			}
		}
		for _, s := range gs.TypeStates {
			t, ok := typesByID[s.DistributionType]
			if !ok {
				return ErrInvalidTypeConfig.Wrapf("type state for %q: the type is not defined in code", s.DistributionType)
			}
			if s.LastFinalizedDay != t.StartDay-1 {
				return fmt.Errorf("type state for %q has last_finalized_day %d; before finalization exists it is the day before start_day (%d)",
					s.DistributionType, s.LastFinalizedDay, t.StartDay-1)
			}
		}
	} else {
		for _, s := range gs.TypeStates {
			typesByID[s.DistributionType] = DistributionType{Id: s.DistributionType, StartDay: s.LastFinalizedDay + 1}
		}
	}

	if err := accesstypes.ValidateGrants(gs.Grants); err != nil {
		return err
	}
	spec := Spec(nil)
	for _, g := range gs.Grants {
		if !spec.HasAction(g.Action) {
			return fmt.Errorf("action %q is not part of this module's vocabulary", g.Action)
		}
		if spec.IsUnscoped(g.Action) {
			if g.Scope != "" {
				return fmt.Errorf("action %q is module-wide: scope must be empty, got %q", g.Action, g.Scope)
			}
			continue
		}
		if defs == nil {
			if err := ValidateDistributionTypeID(g.Scope); err != nil {
				return fmt.Errorf("action %q must name a distribution type, got %q", g.Action, g.Scope)
			}
			continue
		}
		if _, ok := typesByID[g.Scope]; !ok {
			return fmt.Errorf("action %q must name a distribution type defined in code, got %q", g.Action, g.Scope)
		}
	}

	if err := gs.validateBlockState(); err != nil {
		return err
	}
	snapshots, err := gs.validateSnapshots()
	if err != nil {
		return err
	}
	ranges, err := gs.validateDistributions(typesByID, statesByID, snapshots, defs != nil)
	if err != nil {
		return err
	}
	if defs != nil && gs.LastSnapshotDay != nil {
		stateTypes := make([]string, 0, len(gs.TypeStates))
		for _, s := range gs.TypeStates {
			stateTypes = append(stateTypes, s.DistributionType)
		}
		if err := CheckTypesAgainstState(*defs, stateTypes, ranges); err != nil {
			return err
		}
		if err := CheckNewTypeStartDays(*defs, stateTypes, int64(gs.LastSnapshotDay.Day)); err != nil {
			return err
		}
	}
	if err := gs.validateDateRuns(typesByID, defs != nil); err != nil {
		return err
	}
	// A root summary's reward types are checked as the vote that wrote it
	// was: defined for its type and usable on its date. Without the
	// definitions only the id's prefix is known. CheckTypesAgainstState
	// refuses a reward type's last date before its type's newest
	// distribution, so a state the start-up checks accept passes this.
	rewardTypeOf := func(distributionType, rewardType string, _ uint32) bool {
		return strings.HasPrefix(rewardType, distributionType+".")
	}
	if defs != nil {
		rewardTypeOf = defs.RewardTypeUsable
	}
	if err := gs.validateVoting(rewardTypeOf); err != nil {
		return err
	}
	if err := gs.validateTallies(); err != nil {
		return err
	}

	// A slice, not a map: when several lists are non-empty the error always
	// names the first in this order.
	for _, c := range []struct {
		name string
		n    int
	}{
		{"vote_limit_raises", len(gs.VoteLimitRaises)}, {"challenges", len(gs.Challenges)},
		{"challenge_supports", len(gs.ChallengeSupports)}, {"wallet_holds", len(gs.WalletHolds)},
		{"wallet_hold_history", len(gs.WalletHoldHistory)}, {"claim_bitmaps", len(gs.ClaimBitmaps)},
	} {
		if c.n != 0 {
			return fmt.Errorf("genesis %s: importing this collection is not supported until the stage that owns it", c.name)
		}
	}
	return nil
}

// validateTypeState checks a type's state record on its own. Its pause is
// unset unless the type is paused; a paused type names who paused it and
// when. from_day 0 pauses every date.
func validateTypeState(s DistributionTypeState) error {
	if s.Pause == nil {
		return nil
	}
	if err := accesstypes.ValidateCanonicalAddress("pause.updated_by", s.Pause.UpdatedBy); err != nil {
		return fmt.Errorf("type state for %q: %w", s.DistributionType, err)
	}
	// Bounded by the largest max_reason_bytes, not the current one: the
	// config can be lowered in an upgrade, and the export must still import.
	if len(s.Pause.Reason) > MaxReasonBytesCeiling {
		return fmt.Errorf("type state for %q pause reason is %d bytes, more than %d", s.DistributionType, len(s.Pause.Reason), MaxReasonBytesCeiling)
	}
	if s.Pause.UpdatedTime.IsZero() {
		return fmt.Errorf("type state for %q is paused with no updated_time", s.DistributionType)
	}
	return nil
}

// validateBlockState checks the block-processing singletons. After any block
// the module has run in, both are set and LastSnapshotDay is the day before
// LastBlock's day; before the first, neither is. Anything else would make the
// next block record a wrong snapshot or fail to record one.
func (gs GenesisState) validateBlockState() error {
	if gs.LastBlock == nil {
		if gs.LastSnapshotDay != nil {
			return fmt.Errorf("last_snapshot_day needs last_block")
		}
		return nil
	}
	if gs.LastBlock.Height < 1 {
		return fmt.Errorf("last_block height %d must be at least 1", gs.LastBlock.Height)
	}
	if gs.LastSnapshotDay == nil {
		return fmt.Errorf("last_block needs last_snapshot_day")
	}
	if want := DayOf(gs.LastBlock.Time) - 1; int64(gs.LastSnapshotDay.Day) != want {
		return fmt.Errorf("last_snapshot_day %d is not the day before last_block's day (%d)", gs.LastSnapshotDay.Day, want)
	}
	return nil
}

// validateSnapshots checks the snapshot records: consecutive days ending at
// last_snapshot_day, each with its date and a height of at least 1, times
// non-decreasing, each taken before the midnight that ends its day. It
// returns the records by day.
//
// Heights are not compared with each other or with last_block: a chain
// restarted from an export starts again at a lower height, and after that
// the heights stored before the restart refer to the earlier chain.
func (gs GenesisState) validateSnapshots() (map[uint32]Snapshot, error) {
	byDay := make(map[uint32]Snapshot, len(gs.Snapshots))
	if len(gs.Snapshots) == 0 {
		return byDay, nil
	}
	if gs.LastSnapshotDay == nil {
		return nil, fmt.Errorf("snapshots need last_snapshot_day")
	}
	if last := gs.Snapshots[len(gs.Snapshots)-1].Day; last != gs.LastSnapshotDay.Day {
		return nil, fmt.Errorf("the last snapshot is for day %d, not last_snapshot_day %d", last, gs.LastSnapshotDay.Day)
	}
	for i, s := range gs.Snapshots {
		if i > 0 {
			prev := gs.Snapshots[i-1]
			if s.Day != prev.Day+1 {
				return nil, fmt.Errorf("snapshot days must be consecutive: %d follows %d", s.Day, prev.Day)
			}
			if s.SnapshotTime.Before(prev.SnapshotTime) {
				return nil, fmt.Errorf("snapshot for day %d goes back in time", s.Day)
			}
		}
		if s.Date != DateFromDay(s.Day) {
			return nil, fmt.Errorf("snapshot for day %d has date %q, want %q", s.Day, s.Date, DateFromDay(s.Day))
		}
		if s.SnapshotHeight < 1 {
			return nil, fmt.Errorf("snapshot for day %d has height %d, less than 1", s.Day, s.SnapshotHeight)
		}
		if DayOf(s.SnapshotTime) > int64(s.Day) {
			return nil, fmt.Errorf("snapshot for day %d was taken after the day ended", s.Day)
		}
		byDay[s.Day] = s
	}
	return byDay, nil
}

// validateDistributions checks the distributions this stage imports: each of
// a type with a state record, unique, for a day from the type's start day to
// last_snapshot_day with a snapshot record, WAITING, VOTING or APPROVED, with a
// non-negative allocation, well-formed reward-type limits, and none of the
// fields that only a later stage sets. It returns each type's first and last
// date. validate then applies the start-up rules and checks each type's
// dates as a whole (validateDateRuns).
func (gs GenesisState) validateDistributions(typesByID map[string]DistributionType, states map[string]DistributionTypeState,
	snapshots map[uint32]Snapshot, withDefs bool,
) (map[string]DayRange, error) {
	byType := make(map[string]map[uint32]struct{}, len(typesByID))
	ranges := map[string]DayRange{}
	for _, d := range gs.Distributions {
		// Every type gets its state record before its first distribution,
		// and block processing reads it for each distribution's type.
		if _, ok := states[d.DistributionType]; !ok {
			if withDefs {
				if _, defined := typesByID[d.DistributionType]; !defined {
					return nil, ErrInvalidTypeConfig.Wrapf("distribution for type %q: the type is not defined in code", d.DistributionType)
				}
			}
			return nil, ErrUnknownDistributionType.Wrapf("distribution for type %q, which has no type state", d.DistributionType)
		}
		days := byType[d.DistributionType]
		if days == nil {
			days = map[uint32]struct{}{}
			byType[d.DistributionType] = days
		}
		if _, dup := days[d.Day]; dup {
			return nil, fmt.Errorf("distribution %s %s listed twice", d.DistributionType, DateFromDay(d.Day))
		}
		days[d.Day] = struct{}{}
		r, seen := ranges[d.DistributionType]
		if !seen || d.Day < r.First {
			r.First = d.Day
		}
		if !seen || d.Day > r.Last {
			r.Last = d.Day
		}
		ranges[d.DistributionType] = r
		if t := typesByID[d.DistributionType]; d.Day < t.StartDay {
			return nil, fmt.Errorf("distribution %s %s: day is before the type's start day %s", d.DistributionType, DateFromDay(d.Day), DateFromDay(t.StartDay))
		}
		if err := validateDistribution(d, snapshots, gs.LastBlock); err != nil {
			return nil, fmt.Errorf("distribution %s %s: %w", d.DistributionType, DateFromDay(d.Day), err)
		}
	}
	return ranges, nil
}

// validateDateRuns checks each type's dates as block processing leaves them.
// Each midnight creates a distribution for every type whose start day has
// come and whose last date (end_day) has not passed, for every day it
// records. So a type's dates are an unbroken run from its start day through
// last_snapshot_day, or through its last date when that is earlier. A
// missing date would never be created, and the walk and the approval spacing
// expect none. Without the definitions the last date is not known, so only
// the run's start and continuity are checked. The start-up rules
// (CheckTypesAgainstState) say the same of the first date and the last date.
//
// Stage 5 pruning removes a type's oldest dates, which will move the run's
// lower bound from the start day to the first date not pruned.
func (gs GenesisState) validateDateRuns(typesByID map[string]DistributionType, withDefs bool) error {
	byType := make(map[string]map[uint32]struct{}, len(typesByID))
	for _, d := range gs.Distributions {
		if byType[d.DistributionType] == nil {
			byType[d.DistributionType] = map[uint32]struct{}{}
		}
		byType[d.DistributionType][d.Day] = struct{}{}
	}
	approved := map[string]map[uint32]bool{}
	for _, d := range gs.Distributions {
		if approved[d.DistributionType] == nil {
			approved[d.DistributionType] = map[uint32]bool{}
		}
		approved[d.DistributionType][d.Day] = d.Status == StatusApproved
	}
	ids := make([]string, 0, len(typesByID))
	for id := range typesByID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		t := typesByID[id]
		days := byType[t.Id]
		n := uint32(len(days))
		for d := t.StartDay; d < t.StartDay+n; d++ {
			if _, ok := days[d]; !ok {
				return fmt.Errorf("distribution type %q has no distribution for %s but has other ones: its dates must run unbroken from its start day %s",
					t.Id, DateFromDay(d), DateFromDay(t.StartDay))
			}
		}
		// Approval follows date order (D-11), and nothing is finalized yet,
		// so a type's approved dates come first.
		for d := t.StartDay + 1; d < t.StartDay+n; d++ {
			if approved[t.Id][d] && !approved[t.Id][d-1] {
				return fmt.Errorf("distribution type %q has %s approved but not the date before it", t.Id, DateFromDay(d))
			}
		}
		if !withDefs || gs.LastSnapshotDay == nil || gs.LastSnapshotDay.Day < t.StartDay {
			continue
		}
		last := gs.LastSnapshotDay.Day
		if t.EndDay != 0 && t.EndDay < last {
			last = t.EndDay
		}
		if want := last - t.StartDay + 1; n != want {
			return fmt.Errorf("distribution type %q has %d distributions; it needs one for each day from its start day %s to %s",
				t.Id, n, DateFromDay(t.StartDay), DateFromDay(last))
		}
	}
	return nil
}

func validateDistribution(d Distribution, snapshots map[uint32]Snapshot, last *LastBlock) error {
	if _, ok := snapshots[d.Day]; !ok {
		return fmt.Errorf("no snapshot record for its day")
	}
	switch d.Status {
	case StatusWaiting:
		// Created and not yet opened. Without reset, which a later stage
		// adds, a waiting distribution has never opened.
		if d.Round != 0 || d.OpenedHeight != 0 || !d.OpenedTime.IsZero() || !d.ApproveAfter.IsZero() {
			return fmt.Errorf("a WAITING distribution has round 0 and no opening fields")
		}
	case StatusVoting, StatusApproved:
		// Opened once. Without reset, the round is 1.
		if d.Round != 1 {
			return fmt.Errorf("a %s distribution has round 1 until reset exists, got %d", d.Status, d.Round)
		}
		// Not compared with last_block's height: after a restart from an
		// export it may refer to the earlier chain.
		if d.OpenedHeight < 1 {
			return fmt.Errorf("opened_height %d is less than 1", d.OpenedHeight)
		}
		// snapshots is non-empty here, so last is set.
		if d.OpenedTime.Before(StartOfDay(d.Day+1)) || d.OpenedTime.After(last.Time) {
			return fmt.Errorf("opened_time is before its day ended or after last_block")
		}
		if d.ApproveAfter.Before(StartOfDay(d.Day + 1)) {
			return fmt.Errorf("approve_after is before its day ended")
		}
	default:
		return fmt.Errorf("status %s: only WAITING, VOTING and APPROVED distributions can be imported until the stage that owns the others", d.Status)
	}
	if d.Allocation.IsNil() || d.Allocation.IsNegative() {
		return fmt.Errorf("allocation must be >= 0")
	}
	if err := ValidateRewardTypeLimitAmounts(d.RewardTypeLimits, d.Allocation); err != nil {
		return err
	}
	if d.Status == StatusApproved {
		if err := validateApproval(d, last); err != nil {
			return err
		}
	} else {
		// Set by approval only.
		if !summaryUnset(d.Summary) {
			return fmt.Errorf("carries summary fields, which only approval sets")
		}
		if len(d.Root) != 0 || len(d.SummaryRoot) != 0 || len(d.RewardsRoot) != 0 || d.ApprovedHeight != 0 || !d.ApprovedTime.IsZero() || !d.ChallengeEndsAt.IsZero() {
			return fmt.Errorf("carries approval fields")
		}
	}
	// Set by challenges, finalization and claims, none of which exists in
	// this stage.
	if d.OpenChallengeCount != 0 || len(d.StaleCauseChallengeIds) != 0 || !d.MinChallengeEnd.IsZero() {
		return fmt.Errorf("carries challenge fields")
	}
	if IsFinalized(d) || !d.FinalizedTime.IsZero() || d.ClosedHeight != 0 || !d.ClosedTime.IsZero() ||
		d.ClaimsPaid != 0 || !isNilOrZero(d.AmountPaid) {
		return fmt.Errorf("carries finalization or claim fields")
	}
	return nil
}

// validateApproval checks an APPROVED distribution's own approval fields:
// approved at a height of at least 1, no earlier than it opened or than
// approve_after and no later than last_block; three 32-byte roots, the root
// the join of the other two; a summary within the allocation; and a
// challenge window ending no earlier than the approval. That the summary is
// the approved root's, and the tally behind it, are checked with the root
// summaries and round records.
func validateApproval(d Distribution, last *LastBlock) error {
	if d.ApprovedHeight < 1 {
		return fmt.Errorf("approved_height %d is less than 1", d.ApprovedHeight)
	}
	if d.ApprovedTime.Before(d.OpenedTime) || d.ApprovedTime.Before(d.ApproveAfter) || d.ApprovedTime.After(last.Time) {
		return fmt.Errorf("approved_time is before it opened or before approve_after, or after last_block")
	}
	if len(d.Root) != HashBytes || len(d.SummaryRoot) != HashBytes || len(d.RewardsRoot) != HashBytes {
		return fmt.Errorf("root, summary_root and rewards_root must be %d bytes", HashBytes)
	}
	var sr, rr merkle.Word
	copy(sr[:], d.SummaryRoot)
	copy(rr[:], d.RewardsRoot)
	if j := merkle.Join(sr, rr); !bytes.Equal(j[:], d.Root) {
		return ErrRootMismatch.Wrap("the join of summary_root and rewards_root is not the root")
	}
	if d.Summary.TotalAmount.IsNil() || d.Summary.TotalAmount.GT(d.Allocation) {
		return fmt.Errorf("the approved total is unset or over the allocation")
	}
	if d.ChallengeEndsAt.Before(d.ApprovedTime) {
		return fmt.Errorf("challenge_ends_at is before approved_time")
	}
	return nil
}

// summaryUnset reports whether a summary is as creation leaves it: every
// field zero, total_amount zero or unset.
func summaryUnset(s Summary) bool {
	return s.RewardCount == 0 && s.ExtraLeafCount == 0 && isNilOrZero(s.TotalAmount) && len(s.RewardTypeTotals) == 0 &&
		s.AlgorithmVersion == 0 && s.SnapshotHeight == 0 && len(s.InputHash) == 0
}

func isNilOrZero(a math.Int) bool { return a.IsNil() || a.IsZero() }
