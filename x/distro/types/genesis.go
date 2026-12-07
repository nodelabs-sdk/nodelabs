package types

import (
	"bytes"
	"fmt"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// DefaultGenesis is the default genesis state. It is valid and inert: its
// params carry no challenge_bond or reward_denom and its emission settings no
// base_decimals, because the design gives none. No distribution type can
// exist until a network sets them, so nothing runs.
func DefaultGenesis() *GenesisState {
	return &GenesisState{
		Params:           DefaultParams(),
		Grants:           []accesstypes.Grant{},
		EmissionSettings: DefaultEmissionSettings(),
		ModuleTotals:     ModuleTotals{MintedTotal: math.ZeroInt(), EscrowedBonds: sdk.Coins{}},
	}
}

// Validate checks the genesis state: params, grants, emission settings,
// module totals, the registries, the block-processing singletons, snapshots,
// distributions, voting-agent grants, votes, root summaries and vote
// counters, root tallies, tally records and round records. Distributions are
// imported only while WAITING, VOTING or APPROVED, the statuses reached so
// far; the other lifecycle collections are imported by
// the stage that owns them, and until then a non-empty list is rejected
// rather than silently dropped. Whether the network's limit rules cover each
// type is checked by InitGenesis, which has the rules.
//
// Block processing reads all of this without a gas limit and cannot fail
// without stopping the chain, so anything that would make it fail is refused
// here.
func (gs GenesisState) Validate() error {
	if err := gs.Params.Validate(); err != nil {
		return err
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

	if len(gs.DistributionTypes) > 0 {
		if err := gs.Params.RequireConfigured(); err != nil {
			return err
		}
	}
	if len(gs.DistributionTypes) > MaxDistributionTypes {
		return ErrInvalidDistributionType.Wrapf("%d distribution types, more than %d", len(gs.DistributionTypes), MaxDistributionTypes)
	}
	typesByID := map[string]DistributionType{}
	for _, t := range gs.DistributionTypes {
		if err := ValidateDistributionType(t); err != nil {
			return err
		}
		if _, dup := typesByID[t.Id]; dup {
			return ErrDistributionTypeExists.Wrapf("distribution type %q listed twice", t.Id)
		}
		typesByID[t.Id] = t
		// A type's start day must be covered by an algorithm version, or its
		// first distribution would have no precision. Versions are
		// in activation order and never removed, so the first covers every
		// later day too.
		if len(gs.AlgorithmVersions) == 0 || gs.AlgorithmVersions[0].ActivationDay > t.StartDay {
			return ErrAlgorithmVersionNotFound.Wrapf("no algorithm version covers distribution type %q start day %s", t.Id, DateFromDay(t.StartDay))
		}
	}
	statesByID := map[string]TypeState{}
	for _, s := range gs.TypeStates {
		if _, ok := typesByID[s.DistributionType]; !ok {
			return ErrUnknownDistributionType.Wrapf("type state for %q", s.DistributionType)
		}
		if _, dup := statesByID[s.DistributionType]; dup {
			return fmt.Errorf("type state for %q listed twice", s.DistributionType)
		}
		if err := validateTypeState(s, typesByID[s.DistributionType]); err != nil {
			return err
		}
		statesByID[s.DistributionType] = s
	}
	// Every type has exactly one state record. Registering a type creates
	// it, and block processing reads it for every type without
	// expecting it to be missing, so a type imported without one would stop
	// the chain at its first block.
	for _, t := range gs.DistributionTypes {
		if _, ok := statesByID[t.Id]; !ok {
			return ErrInvalidDistributionType.Wrapf("distribution type %q has no type state", t.Id)
		}
	}

	seenRewardTypes := map[string]struct{}{}
	rewardTypesPerType := map[string]int{}
	for _, rt := range gs.RewardTypes {
		if err := ValidateRewardType(rt); err != nil {
			return err
		}
		if _, ok := typesByID[rt.DistributionType]; !ok {
			return ErrUnknownDistributionType.Wrapf("reward type %q names %q", rt.Id, rt.DistributionType)
		}
		if _, dup := seenRewardTypes[rt.Id]; dup {
			return ErrRewardTypeExists.Wrapf("reward type %q listed twice", rt.Id)
		}
		seenRewardTypes[rt.Id] = struct{}{}
		if rewardTypesPerType[rt.DistributionType]++; rewardTypesPerType[rt.DistributionType] > MaxRewardTypesPerDistributionType {
			return ErrInvalidRewardType.Wrapf("distribution type %q has more than %d reward types", rt.DistributionType, MaxRewardTypesPerDistributionType)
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
		if _, ok := typesByID[g.Scope]; !ok {
			return fmt.Errorf("action %q must name a distribution type in genesis, got %q", g.Action, g.Scope)
		}
	}

	if err := gs.validateBlockState(); err != nil {
		return err
	}
	snapshots, err := gs.validateSnapshots()
	if err != nil {
		return err
	}
	if err := gs.validateDistributions(typesByID, snapshots); err != nil {
		return err
	}
	if err := gs.validateVoting(typesByID); err != nil {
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

// validateTypeState checks a type's state record. In this stage nothing is
// finalized yet, so last_finalized_day is the day before the type's start
// day. The pause fields are all unset unless the type is paused; a paused
// type names who paused it and when. paused_from_day 0 pauses every date.
func validateTypeState(s TypeState, t DistributionType) error {
	if s.LastFinalizedDay != t.StartDay-1 {
		return fmt.Errorf("type state for %q has last_finalized_day %d; before finalization exists it is the day before start_day (%d)",
			s.DistributionType, s.LastFinalizedDay, t.StartDay-1)
	}
	if !s.Paused {
		if s.PausedFromDay != 0 || !s.PausedAt.IsZero() || s.PausedBy != "" || s.PauseReason != "" {
			return fmt.Errorf("type state for %q carries pause fields but is not paused", s.DistributionType)
		}
		return nil
	}
	if err := accesstypes.ValidateCanonicalAddress("paused_by", s.PausedBy); err != nil {
		return fmt.Errorf("type state for %q: %w", s.DistributionType, err)
	}
	// Bounded by the largest max_reason_bytes, not the current one: the
	// setting can be lowered after a pause, and the export must still import.
	if len(s.PauseReason) > MaxReasonBytesCeiling {
		return fmt.Errorf("type state for %q pause_reason is %d bytes, more than %d", s.DistributionType, len(s.PauseReason), MaxReasonBytesCeiling)
	}
	if s.PausedAt.IsZero() {
		return fmt.Errorf("type state for %q is paused with no paused_at", s.DistributionType)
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
// a registered type, unique, for a day from the type's start day to
// last_snapshot_day with a snapshot record, WAITING, VOTING or APPROVED, with a
// non-negative allocation, well-formed reward-type limits, and none of the
// fields that only a later stage sets. Then it checks each type's dates as
// a whole (validateDateRuns).
func (gs GenesisState) validateDistributions(typesByID map[string]DistributionType, snapshots map[uint32]Snapshot) error {
	byType := make(map[string]map[uint32]struct{}, len(typesByID))
	for _, d := range gs.Distributions {
		t, ok := typesByID[d.DistributionType]
		if !ok {
			return ErrUnknownDistributionType.Wrapf("distribution for type %q", d.DistributionType)
		}
		days := byType[d.DistributionType]
		if days == nil {
			days = map[uint32]struct{}{}
			byType[d.DistributionType] = days
		}
		if _, dup := days[d.Day]; dup {
			return fmt.Errorf("distribution %s %s listed twice", d.DistributionType, DateFromDay(d.Day))
		}
		days[d.Day] = struct{}{}
		if err := validateDistribution(d, t, snapshots, gs.LastBlock); err != nil {
			return fmt.Errorf("distribution %s %s: %w", d.DistributionType, DateFromDay(d.Day), err)
		}
	}
	return gs.validateDateRuns(byType)
}

// validateDateRuns checks each type's dates as block processing leaves them.
// Each midnight creates a distribution for every enabled type whose start
// day has come, for every day it records, and a disabled type gets no new
// one and is never enabled again. So a type's dates are an unbroken run from
// its start day: for an enabled type, through last_snapshot_day once that is
// on or after the start day; for a disabled type, through any day up to
// last_snapshot_day, or none, when it was disabled before its first date was
// created. A missing date would never be created, and the walk and the
// approval spacing expect none. Every date is on or after the start day and
// unique, which validateDistributions has checked, so n dates are unbroken
// exactly when they are the start day and the n-1 days after it.
//
// Stage 5 pruning removes a type's oldest dates, which will move the run's
// lower bound from the start day to the first date not pruned.
func (gs GenesisState) validateDateRuns(byType map[string]map[uint32]struct{}) error {
	approved := map[string]map[uint32]bool{}
	for _, d := range gs.Distributions {
		if approved[d.DistributionType] == nil {
			approved[d.DistributionType] = map[uint32]bool{}
		}
		approved[d.DistributionType][d.Day] = d.Status == StatusApproved
	}
	for _, t := range gs.DistributionTypes {
		days := byType[t.Id]
		n := uint32(len(days))
		for d := t.StartDay; d < t.StartDay+n; d++ {
			if _, ok := days[d]; !ok {
				return fmt.Errorf("distribution type %q has no distribution for %s but has later ones: its dates must run unbroken from its start day %s",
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
		if !t.Enabled || gs.LastSnapshotDay == nil || gs.LastSnapshotDay.Day < t.StartDay {
			continue
		}
		if want := gs.LastSnapshotDay.Day - t.StartDay + 1; n != want {
			return fmt.Errorf("enabled distribution type %q has %d distributions; it needs one for each day from its start day %s to last_snapshot_day %s",
				t.Id, n, DateFromDay(t.StartDay), DateFromDay(gs.LastSnapshotDay.Day))
		}
	}
	return nil
}

func validateDistribution(d Distribution, t DistributionType, snapshots map[uint32]Snapshot, last *LastBlock) error {
	if d.Day < t.StartDay {
		return fmt.Errorf("day is before the type's start day %s", DateFromDay(t.StartDay))
	}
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
