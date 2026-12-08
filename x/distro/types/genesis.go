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
// totals, type states, snapshots, distributions and their round records,
// voting-agent grants, votes, voted roots and vote counters, root tallies
// and tally records. A type's start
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
// (CheckTypesAgainstState), the rule for a first date in the past against
// the snapshots (CheckStartDaysCovered, with the newest snapshot as the last
// date known to have ended), that grants name defined types, and that voted
// roots name reward types of their own distribution type usable on their
// date. InitGenesis applies the rule for a first date in the past again,
// against the genesis block's day.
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
			// effective-date order, so the first covers every later day too.
			if len(gs.AlgorithmVersions) == 0 || gs.AlgorithmVersions[0].EffectiveDay > t.StartDay {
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

	snapshots, run, err := gs.validateSnapshots()
	if err != nil {
		return err
	}
	rounds, err := gs.indexRounds()
	if err != nil {
		return err
	}
	ranges, err := gs.validateDistributions(typesByID, statesByID, snapshots, rounds, defs != nil)
	if err != nil {
		return err
	}
	// Every type whose start day has ended by the newest snapshot starts on
	// or after the oldest snapshot: its dates have snapshots, or the next
	// block records them (CheckStartDaysCovered, with the newest snapshot as
	// yesterday). With the definitions the rule is CheckStartDaysCovered
	// itself, over every type in code, those new in code included, with the
	// start days of the type states as the types already seen. Without them
	// the type states are the only types known, and this is the same rule
	// for them.
	if defs != nil {
		stateTypes := make([]string, 0, len(gs.TypeStates))
		seen := make([]uint32, 0, len(gs.TypeStates))
		for _, s := range gs.TypeStates {
			stateTypes = append(stateTypes, s.DistributionType)
			seen = append(seen, s.LastFinalizedDay+1)
		}
		if err := CheckTypesAgainstState(*defs, stateTypes, ranges); err != nil {
			return err
		}
		yesterday := int64(-1)
		if run.Any {
			yesterday = int64(run.Newest)
		}
		if err := CheckStartDaysCovered(defs.List(), seen, run, yesterday); err != nil {
			return err
		}
	} else if run.Any {
		for _, st := range gs.TypeStates {
			if t := typesByID[st.DistributionType]; t.StartDay <= run.Newest && t.StartDay < run.Oldest {
				return fmt.Errorf("distribution type %q starts on %s, before the oldest snapshot %s: its dates from %s need snapshots",
					t.Id, DateFromDay(t.StartDay), DateFromDay(run.Oldest), DateFromDay(t.StartDay))
			}
		}
	}
	if err := gs.validateDateRuns(typesByID, statesByID, run, defs != nil); err != nil {
		return err
	}
	// A voted root's reward types are checked as the vote that wrote it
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
	if err := gs.validateVoting(rewardTypeOf, rounds); err != nil {
		return err
	}
	if err := gs.validateTallies(rounds); err != nil {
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

// validateSnapshots checks the snapshot records: one unbroken run of dates,
// each with a height of at least 0. It returns the records by day and the
// run. The first block after an import at height 1 records the dates that
// ended before it at height 0: the genesis state.
//
// Heights are not compared with each other: a chain restarted from an
// export starts again at a lower height, and after that the heights stored
// before the restart refer to the earlier chain. SeedSnapshots, which only
// an upgrade calls, does compare them with their neighbours.
func (gs GenesisState) validateSnapshots() (map[uint32]Snapshot, SnapshotRun, error) {
	byDay := make(map[uint32]Snapshot, len(gs.Snapshots))
	var run SnapshotRun
	for i, s := range gs.Snapshots {
		if i > 0 && s.Day != gs.Snapshots[i-1].Day+1 {
			return nil, run, fmt.Errorf("snapshot dates must run without a gap: %s follows %s", DateFromDay(s.Day), DateFromDay(gs.Snapshots[i-1].Day))
		}
		if s.Height < 0 {
			return nil, run, fmt.Errorf("snapshot for %s has height %d, less than 0", DateFromDay(s.Day), s.Height)
		}
		byDay[s.Day] = s
	}
	if n := len(gs.Snapshots); n > 0 {
		run = SnapshotRun{Any: true, Oldest: gs.Snapshots[0].Day, Newest: gs.Snapshots[n-1].Day}
	}
	return byDay, run, nil
}

// roundKey is a round record's key.
type roundKey struct {
	typ        string
	day, round uint32
}

// indexRounds returns the round records by key, refusing duplicates.
func (gs GenesisState) indexRounds() (map[roundKey]DistributionRound, error) {
	rounds := make(map[roundKey]DistributionRound, len(gs.DistributionRounds))
	for _, r := range gs.DistributionRounds {
		k := roundKey{r.DistributionType, r.Day, r.Round}
		if _, dup := rounds[k]; dup {
			return nil, fmt.Errorf("round record %s %s round %d listed twice", r.DistributionType, DateFromDay(r.Day), r.Round)
		}
		rounds[k] = r
	}
	return rounds, nil
}

// validateDistributions checks the distributions this stage imports: each of
// a type with a state record, unique, for a day from the type's start day
// with a snapshot record, WAITING, VOTING or APPROVED, with the round record
// of its current round once opened, a non-negative allocation, well-formed
// reward-type limits, and none of the fields that only a later stage sets. It returns each type's first and last
// date. validate then applies the start-up rules and checks each type's
// dates as a whole (validateDateRuns).
func (gs GenesisState) validateDistributions(typesByID map[string]DistributionType, states map[string]DistributionTypeState,
	snapshots map[uint32]Snapshot, rounds map[roundKey]DistributionRound, withDefs bool,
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
		if err := validateDistribution(d, snapshots, rounds); err != nil {
			return nil, fmt.Errorf("distribution %s %s: %w", d.DistributionType, DateFromDay(d.Day), err)
		}
	}
	return ranges, nil
}

// validateDateRuns checks each seen type's dates as block processing leaves
// them. The block that records a date's snapshot creates that date's
// distribution for every type whose start day has come and whose last date
// (end_day) has not passed, so a type's dates are an unbroken run from its
// start day through the newest snapshot, or through its last date when that
// is earlier. A missing date would never be created, and the walk and the
// approval spacing expect none. Without the definitions the last date is
// not known, so only the run's start and continuity are checked. A type new
// in code has no state record and no dates: the next block creates its
// backlog. The start-up rules (CheckTypesAgainstState) say the same of the
// first date and the last date.
//
// Stage 5 pruning removes a type's oldest dates, which will move the run's
// lower bound from the start day to the first date not pruned.
func (gs GenesisState) validateDateRuns(typesByID map[string]DistributionType, states map[string]DistributionTypeState, run SnapshotRun, withDefs bool) error {
	byType := make(map[string]map[uint32]struct{}, len(typesByID))
	approved := map[string]map[uint32]bool{}
	for _, d := range gs.Distributions {
		if byType[d.DistributionType] == nil {
			byType[d.DistributionType] = map[uint32]struct{}{}
			approved[d.DistributionType] = map[uint32]bool{}
		}
		byType[d.DistributionType][d.Day] = struct{}{}
		approved[d.DistributionType][d.Day] = d.Status == StatusApproved
	}
	ids := make([]string, 0, len(states))
	for id := range states {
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
		if !withDefs || !run.Any || run.Newest < t.StartDay {
			continue
		}
		last := run.Newest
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

// validateDistribution checks one distribution with its snapshot and the
// round record of its current round. Until reset exists a WAITING date has
// never opened, and a VOTING or APPROVED one opened once, in round 1.
func validateDistribution(d Distribution, snapshots map[uint32]Snapshot, rounds map[roundKey]DistributionRound) error {
	if _, ok := snapshots[d.Day]; !ok {
		return fmt.Errorf("no snapshot record for its day")
	}
	var round DistributionRound
	switch d.Status {
	case StatusWaiting:
		if d.Round != 0 || !d.NextTallyTime.IsZero() {
			return fmt.Errorf("a WAITING distribution has round 0 and no next_tally_time")
		}
	case StatusVoting, StatusApproved:
		if d.Round != 1 {
			return fmt.Errorf("a %s distribution has round 1 until reset exists, got %d", d.Status, d.Round)
		}
		var ok bool
		if round, ok = rounds[roundKey{d.DistributionType, d.Day, d.Round}]; !ok {
			return fmt.Errorf("no round record for its round %d, which is written when the round opens", d.Round)
		}
		// Heights are not compared with each other: after a restart from an
		// export they may refer to the earlier chain.
		if round.OpenedHeight < 1 {
			return fmt.Errorf("its round opened at height %d, less than 1", round.OpenedHeight)
		}
		if round.OpenedTime.Before(StartOfDay(d.Day + 1)) {
			return fmt.Errorf("its round opened before its day ended")
		}
		if d.NextTallyTime.Before(StartOfDay(d.Day + 1)) {
			return fmt.Errorf("next_tally_time is before its day ended")
		}
		if round.ResetHeight != 0 || !round.ResetTime.IsZero() || round.ResetBy != "" || round.ResetReason != "" {
			return fmt.Errorf("its round record carries reset fields, which only a reset sets")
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
		if err := validateApproval(d, round); err != nil {
			return err
		}
	} else {
		// Set by approval only.
		if !summaryUnset(d.Summary) {
			return fmt.Errorf("carries summary fields, which only approval sets")
		}
		if len(d.SummaryRoot) != 0 || len(d.RewardsRoot) != 0 || !d.ChallengePeriodEndTime.IsZero() {
			return fmt.Errorf("carries approval fields")
		}
		if len(round.ApprovedRoot) != 0 || round.ApprovedHeight != 0 || !round.ApprovedTime.IsZero() || round.ApprovedTally != nil {
			return fmt.Errorf("its round record carries approval fields, but it is %s", d.Status)
		}
	}
	// Set by challenges, finalization and claims, none of which exists in
	// this stage.
	if !d.MinChallengePeriodEndTime.IsZero() {
		return fmt.Errorf("carries challenge fields")
	}
	if IsFinalized(d) || !d.FinalizedTime.IsZero() || d.ClosedHeight != 0 || !d.ClosedTime.IsZero() ||
		d.LeavesClaimed != 0 || !isNilOrZero(d.AmountClaimed) {
		return fmt.Errorf("carries finalization or claim fields")
	}
	return nil
}

// validateApproval checks an APPROVED distribution's approval, kept in its
// round record: approved at a height of at least 1, no earlier than the
// round opened or than next_tally_time; three 32-byte roots, the approved
// root the join of the distribution's two halves; a summary within the
// allocation; and a challenge period ending no earlier than the approval.
// That the summary is the approved root's, and the tally behind it, are
// checked with the voted roots and the tally records.
func validateApproval(d Distribution, r DistributionRound) error {
	if r.ApprovedHeight < 1 {
		return fmt.Errorf("approved_height %d is less than 1", r.ApprovedHeight)
	}
	if r.ApprovedTime.Before(r.OpenedTime) || r.ApprovedTime.Before(d.NextTallyTime) {
		return fmt.Errorf("approved_time is before the round opened or before next_tally_time")
	}
	if len(r.ApprovedRoot) != HashBytes || len(d.SummaryRoot) != HashBytes || len(d.RewardsRoot) != HashBytes {
		return fmt.Errorf("approved_root, summary_root and rewards_root must be %d bytes", HashBytes)
	}
	var sr, rr merkle.Word
	copy(sr[:], d.SummaryRoot)
	copy(rr[:], d.RewardsRoot)
	if j := merkle.Join(sr, rr); !bytes.Equal(j[:], r.ApprovedRoot) {
		return ErrRootMismatch.Wrap("the join of summary_root and rewards_root is not the round's approved root")
	}
	if d.Summary.TotalAmount.IsNil() || d.Summary.TotalAmount.GT(d.Allocation) {
		return fmt.Errorf("the approved total is unset or over the allocation")
	}
	if d.ChallengePeriodEndTime.Before(r.ApprovedTime) {
		return fmt.Errorf("challenge_period_end_time is before approved_time")
	}
	if r.ApprovedTally == nil {
		return fmt.Errorf("its round record has no approved_tally")
	}
	return nil
}

// summaryUnset reports whether a summary is as creation leaves it: every
// field zero, total_amount zero or unset, no reward denomination.
func summaryUnset(s Summary) bool {
	return s.RewardCount == 0 && s.ExtraLeafCount == 0 && isNilOrZero(s.TotalAmount) && len(s.RewardTypeTotals) == 0 &&
		s.AlgorithmVersion == 0 && s.SnapshotHeight == 0 && len(s.InputHash) == 0 && s.RewardDenom == ""
}

func isNilOrZero(a math.Int) bool { return a.IsNil() || a.IsZero() }
