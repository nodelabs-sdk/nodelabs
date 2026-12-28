package types

import (
	"fmt"
	"sort"

	"cosmossdk.io/math"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// DefaultGenesis is the default genesis state. Its challenge bond is unset.
// It passes Validate. It holds nothing about emission: the chain stores no
// precision and no decimals (D-170, D-189).
func DefaultGenesis() *GenesisState {
	return &GenesisState{
		Params:           DefaultParams(),
		TrustedOperators: []string{},
		Grants:           []accesstypes.Grant{},
		ModuleTotals:     DefaultModuleTotals(),
	}
}

// DefaultModuleTotals is the module totals before anything is finalized or
// minted: both zero.
func DefaultModuleTotals() ModuleTotals {
	return ModuleTotals{MintedTotal: math.ZeroInt(), FinalizedTotal: math.ZeroInt()}
}

// Validate checks the genesis state on its own, without the network's type
// definitions: params, trusted operators, grants, module totals, type
// states, snapshots, distributions and their round records, voting agents
// and their change counters, votes, voted roots and vote counters, root
// tallies and tally records, challenges and their supports
// (validateChallengeRecords) and claim chunks (validateClaims). Whether the
// module account holds the bonds of
// the challenges not yet ruled on needs the bank module: InitGenesis checks
// it. Without the definitions a type's first date is taken from its
// records: the day after its last_finalized_day, or its earliest
// distribution if that is earlier. The checks that need the
// definitions are made by ValidateWithTypes, which the module's genesis
// validation and InitGenesis use.
//
// Distributions are imported in every status: WAITING (never opened, or
// reset and not yet reopened), VOTING, APPROVED, STALE, FINALIZED or CLOSED,
// with a round record for each of their rounds.
//
// What it requires of each type's record and its dates (validateDateRuns):
// with the definitions, a type with no distributions has last_finalized_day
// the day before its first date in code; the type's distributions are one
// unbroken run of dates from its first date; last_finalized_day is at least
// the day before the first date; every date from the first date to
// last_finalized_day has a distribution and it is FINALIZED or CLOSED; no
// later date is FINALIZED or CLOSED or has a finalized_height; every date
// APPROVED or later follows a date APPROVED or later, or is the first date;
// finalized dates were finalized in date order; and no VOTING or APPROVED
// date follows a STALE one.
//
// Block processing reads all of this without a gas limit and cannot fail
// without stopping the chain, so anything that would make it fail is refused
// here.
func (gs GenesisState) Validate() error { return gs.validate(nil) }

// ValidateWithTypes is Validate with the network's type definitions. It
// also checks that every type record and distribution names a type defined
// in code, the start-up rules against the imported state
// (CheckTypesAgainstState), that every APPROVED date and every FINALIZED
// date not yet CLOSED has a summary under the algorithm the code gives for
// its date (CheckApprovedAlgorithm, D-194), the rule for a first date in the past against
// the snapshots (CheckStartDaysCovered, with the newest snapshot as the last
// date known to have ended), and that grants name defined types. Voted
// roots' reward types are checked only for their prefix, as without the
// definitions: nothing about reward types is checked against state (FB-6).
// InitGenesis applies the rule for a first date in the past again,
// against the genesis block's day.
func (gs GenesisState) ValidateWithTypes(defs TypeDefinitions) error { return gs.validate(&defs) }

func (gs GenesisState) validate(defs *TypeDefinitions) error {
	if err := gs.Params.Validate(); err != nil {
		return err
	}
	if err := ValidateTrustedOperators(gs.TrustedOperators); err != nil {
		return fmt.Errorf("trusted_operators: %w", err)
	}
	if gs.ModuleTotals.MintedTotal.IsNil() || gs.ModuleTotals.MintedTotal.IsNegative() {
		return fmt.Errorf("module_totals.minted_total must be >= 0")
	}
	if gs.ModuleTotals.FinalizedTotal.IsNil() || gs.ModuleTotals.FinalizedTotal.IsNegative() {
		return fmt.Errorf("module_totals.finalized_total must be >= 0")
	}
	if gs.ModuleTotals.MintedTotal.GT(gs.ModuleTotals.FinalizedTotal) {
		return fmt.Errorf("module_totals.minted_total %s is above finalized_total %s: the module never mints more than it has finalized",
			gs.ModuleTotals.MintedTotal, gs.ModuleTotals.FinalizedTotal)
	}

	if len(gs.DistributionTypes) > MaxDistributionTypes {
		return ErrInvalidTypeConfig.Wrapf("%d type records, more than %d", len(gs.DistributionTypes), MaxDistributionTypes)
	}
	statesByID := map[string]DistributionType{}
	for _, s := range gs.DistributionTypes {
		if err := ValidateDistributionTypeID(s.Id); err != nil {
			return err
		}
		if _, dup := statesByID[s.Id]; dup {
			return fmt.Errorf("distribution type record for %q listed twice", s.Id)
		}
		if err := validateTypeRecord(s); err != nil {
			return err
		}
		statesByID[s.Id] = s
	}
	// earliest is each type's earliest distribution: a type's dates run
	// unbroken from its first date (validateDateRuns).
	earliest := map[string]uint32{}
	for _, d := range gs.Distributions {
		if e, ok := earliest[d.DistributionType]; !ok || d.Day < e {
			earliest[d.DistributionType] = d.Day
		}
	}

	// typesByID holds what is known of each type: the definition when the
	// definitions are given. Without them only the first date is known, as
	// far as the records show it: the day after the type's
	// last_finalized_day, which is the day before its first date until that
	// date is finalized, or its earliest distribution if that is earlier.
	typesByID := map[string]TypeDates{}
	if defs != nil {
		for _, t := range defs.List() {
			typesByID[t.Id] = t
		}
		for _, s := range gs.DistributionTypes {
			t, ok := typesByID[s.Id]
			if !ok {
				return ErrInvalidTypeConfig.Wrapf("distribution type record for %q: the type is not defined in code", s.Id)
			}
			// The block step moves the record of a type whose first date
			// moved before it had a date; an imported record must already
			// match the code.
			if _, has := earliest[s.Id]; !has && s.LastFinalizedDay != t.FirstDay-1 {
				return fmt.Errorf("distribution type record for %q has last_finalized_day %s and no distributions; the type starts on %s in code, so it must be %s",
					s.Id, DateFromDay(s.LastFinalizedDay), DateFromDay(t.FirstDay), DateFromDay(t.FirstDay-1))
			}
		}
	} else {
		for _, s := range gs.DistributionTypes {
			first := s.LastFinalizedDay + 1
			if e, has := earliest[s.Id]; has && e < first {
				first = e
			}
			typesByID[s.Id] = TypeDates{Id: s.Id, FirstDay: first}
		}
	}
	for _, s := range gs.DistributionTypes {
		t := typesByID[s.Id]
		if s.LastFinalizedDay < t.FirstDay-1 {
			return fmt.Errorf("distribution type record for %q has last_finalized_day %s, before the day before its first date %s",
				s.Id, DateFromDay(s.LastFinalizedDay), DateFromDay(t.FirstDay))
		}
		if s.VotesPrunedDay < t.FirstDay-1 {
			return fmt.Errorf("distribution type record for %q has votes_pruned_day %s: it runs from the day before its first date %s to its last_finalized_day %s",
				s.Id, DateFromDay(s.VotesPrunedDay), DateFromDay(t.FirstDay), DateFromDay(s.LastFinalizedDay))
		}
	}

	if err := accesstypes.ValidateGrants(gs.Grants); err != nil {
		return err
	}
	// A network's own actions are part of the vocabulary only with the
	// definitions; without them only the module's own are known.
	spec := Spec()
	if defs != nil {
		spec = defs.SpecFor()
	}
	// The module's actions take no scope: a grant with one would never be
	// matched, so it is refused, including one an earlier build stored for
	// a distribution type.
	for _, g := range gs.Grants {
		if !spec.HasAction(g.Action) {
			return fmt.Errorf("action %q is not part of this module's vocabulary", g.Action)
		}
		if g.Scope != "" {
			return fmt.Errorf("grant of %q to %s has the scope %q: the module's actions take no scope", g.Action, g.Grantee, g.Scope)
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
	// Every type whose first date has ended by the newest snapshot starts on
	// or after the oldest snapshot: its dates have snapshots, or the next
	// block records them (CheckStartDaysCovered, with the newest snapshot as
	// yesterday). With the definitions the rule is CheckStartDaysCovered
	// itself, over every type in code, those new in code included, with the
	// first dates the type records give, each the day after its
	// last_finalized_day, as the types already seen. Without them
	// the type records are the only types known, and this is the same rule
	// for them.
	if defs != nil {
		stateTypes := make([]string, 0, len(gs.DistributionTypes))
		seen := make([]uint32, 0, len(gs.DistributionTypes))
		for _, s := range gs.DistributionTypes {
			stateTypes = append(stateTypes, s.Id)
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
		var mismatched []ApprovedAlgorithmMismatch
		for _, d := range gs.Distributions {
			if m, bad := CheckApprovedAlgorithm(*defs, d); bad {
				mismatched = append(mismatched, m)
			}
		}
		if err := ApprovedAlgorithmsError(*defs, mismatched); err != nil {
			return err
		}
	} else if run.Any {
		for _, st := range gs.DistributionTypes {
			if t := typesByID[st.Id]; t.FirstDay <= run.Newest && t.FirstDay < run.Oldest {
				return fmt.Errorf("distribution type %q starts on %s, before the oldest snapshot %s: its dates from %s need snapshots",
					t.Id, DateFromDay(t.FirstDay), DateFromDay(run.Oldest), DateFromDay(t.FirstDay))
			}
		}
	}
	if err := gs.validateDateRuns(typesByID, statesByID, run, defs != nil); err != nil {
		return err
	}
	if err := gs.validateRoundRecords(rounds); err != nil {
		return err
	}
	if err := gs.validateClaims(); err != nil {
		return err
	}
	// A voted root's reward types are checked only for their prefix
	// (validateVotedRoot), with or without the definitions (FB-6).
	if err := gs.validateVoting(rounds, statesByID); err != nil {
		return err
	}
	if err := gs.validateTallies(rounds); err != nil {
		return err
	}
	if err := gs.validateChallengeRecords(rounds); err != nil {
		return err
	}
	return nil
}

// validateTypeRecord checks a type's record on its own: a
// last_finalized_day with a date after it, a votes_pruned_day no later than
// last_finalized_day (pruning never passes finalization), and a pause unset
// unless the type is paused; a paused type names who paused it, when, at a
// height of at least 1, and a reason that passes the text rule. from_day 0
// pauses every date, and any from_day is accepted: a pause may name a date
// with no distribution yet. Both days are checked against the type's first
// date by validate, its last_finalized_day against its dates by
// validateDateRuns, and its votes_pruned_day against the votes and vote
// counters by validateVoting.
func validateTypeRecord(s DistributionType) error {
	if s.LastFinalizedDay == ^uint32(0) {
		return fmt.Errorf("distribution type record for %q has last_finalized_day %d, which has no date after it", s.Id, s.LastFinalizedDay)
	}
	if s.VotesPrunedDay > s.LastFinalizedDay {
		return fmt.Errorf("distribution type record for %q has votes_pruned_day %s, after its last_finalized_day %s",
			s.Id, DateFromDay(s.VotesPrunedDay), DateFromDay(s.LastFinalizedDay))
	}
	if s.Pause == nil {
		return nil
	}
	if err := accesstypes.ValidateCanonicalAddress("pause.updated_by", s.Pause.UpdatedBy); err != nil {
		return fmt.Errorf("distribution type record for %q: %w", s.Id, err)
	}
	// Bounded by the largest max_reason_bytes, not the current one: the
	// config can be lowered in an upgrade, and the export must still import.
	if err := ValidateText("pause reason", s.Pause.Reason, MaxReasonBytesCeiling, false, ErrInvalidReason); err != nil {
		return fmt.Errorf("distribution type record for %q: %w", s.Id, err)
	}
	if s.Pause.UpdatedHeight < 1 || s.Pause.UpdatedTime.IsZero() {
		return fmt.Errorf("distribution type record for %q is paused with no updated_height or updated_time", s.Id)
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

// indexRounds returns the round records by key, refusing duplicates and a
// zero optional time.
func (gs GenesisState) indexRounds() (map[roundKey]DistributionRound, error) {
	rounds := make(map[roundKey]DistributionRound, len(gs.DistributionRounds))
	for _, r := range gs.DistributionRounds {
		k := roundKey{r.DistributionType, r.Day, r.Round}
		if _, dup := rounds[k]; dup {
			return nil, fmt.Errorf("round record %s %s round %d listed twice", r.DistributionType, DateFromDay(r.Day), r.Round)
		}
		if err := r.ValidateTimes(); err != nil {
			return nil, fmt.Errorf("round record %s %s round %d: %w", r.DistributionType, DateFromDay(r.Day), r.Round, err)
		}
		rounds[k] = r
	}
	return rounds, nil
}

// validateDistributions checks the distributions: each of a type with a
// type record, unique, for a day from the type's start day with a
// snapshot record, WAITING, VOTING, APPROVED, STALE, FINALIZED or CLOSED,
// with the round record of its current round once opened, and each field
// as its status allows (validateDistribution). No
// limit is stored on a distribution (D-148), so none is checked here. It returns each type's
// first and last date. validate then applies the start-up rules and checks each type's
// dates as a whole (validateDateRuns).
func (gs GenesisState) validateDistributions(typesByID map[string]TypeDates, states map[string]DistributionType,
	snapshots map[uint32]Snapshot, rounds map[roundKey]DistributionRound, withDefs bool,
) (map[string]DayRange, error) {
	byType := make(map[string]map[uint32]struct{}, len(typesByID))
	ranges := map[string]DayRange{}
	for _, d := range gs.Distributions {
		// Every type gets its record before its first distribution,
		// and block processing reads it for each distribution's type.
		if _, ok := states[d.DistributionType]; !ok {
			if withDefs {
				if _, defined := typesByID[d.DistributionType]; !defined {
					return nil, ErrInvalidTypeConfig.Wrapf("distribution for type %q: the type is not defined in code", d.DistributionType)
				}
			}
			return nil, ErrUnknownDistributionType.Wrapf("distribution for type %q, which has no type record", d.DistributionType)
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
		if t := typesByID[d.DistributionType]; d.Day < t.FirstDay {
			return nil, fmt.Errorf("distribution %s %s: day is before the type's start day %s", d.DistributionType, DateFromDay(d.Day), DateFromDay(t.FirstDay))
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
// in code has no type record and no dates: the next block creates its
// backlog. The start-up rules (CheckTypesAgainstState) say the same of the
// first date and the last date.
//
// Approval and finalization follow date order (D-11), and last_finalized_day
// is where the walk starts (D-125): every date from the start day to
// last_finalized_day is FINALIZED or CLOSED, no later date is finalized
// (IsFinalized), a date APPROVED or later follows one APPROVED or later, and
// finalized dates were finalized in date order (finalized_time does not go
// down). finalization.min_interval is not checked between them: governance
// may have changed it since. No VOTING or APPROVED date follows a STALE one
// (Technical reference 13): an uphold makes every later VOTING or APPROVED
// date stale, and the open walk opens no date after a stale one. WAITING
// and STALE dates may follow each other in any order: resets can be sent in
// any order, and a date created while an earlier one is stale waits.
//
// Pruning keeps distributions, so the run's lower bound stays the start
// day.
func (gs GenesisState) validateDateRuns(typesByID map[string]TypeDates, states map[string]DistributionType, run SnapshotRun, withDefs bool) error {
	byType := make(map[string]map[uint32]Distribution, len(typesByID))
	for _, d := range gs.Distributions {
		if byType[d.DistributionType] == nil {
			byType[d.DistributionType] = map[uint32]Distribution{}
		}
		byType[d.DistributionType][d.Day] = d
	}
	ids := make([]string, 0, len(states))
	for id := range states {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		t := typesByID[id]
		lastFinalized := states[id].LastFinalizedDay
		days := byType[t.Id]
		n := uint32(len(days))
		for d := t.FirstDay; d < t.FirstDay+n; d++ {
			if _, ok := days[d]; !ok {
				return fmt.Errorf("distribution type %q has no distribution for %s but has other ones: its dates must run unbroken from its start day %s",
					t.Id, DateFromDay(d), DateFromDay(t.FirstDay))
			}
		}
		if lastFinalized >= t.FirstDay+n {
			return fmt.Errorf("distribution type %q has last_finalized_day %s, but no distribution for %s",
				t.Id, DateFromDay(lastFinalized), DateFromDay(t.FirstDay+n))
		}
		staleSeen := false
		for d := t.FirstDay; d < t.FirstDay+n; d++ {
			dist := days[d]
			finalized := IsFinalized(dist)
			if d <= lastFinalized && !finalized {
				return fmt.Errorf("distribution type %q has last_finalized_day %s, but %s is %s: every date to it is FINALIZED or CLOSED",
					t.Id, DateFromDay(lastFinalized), DateFromDay(d), dist.Status.ShortName())
			}
			if d > lastFinalized && finalized {
				return fmt.Errorf("distribution type %q has last_finalized_day %s, but %s after it is finalized",
					t.Id, DateFromDay(lastFinalized), DateFromDay(d))
			}
			if d == t.FirstDay {
				continue
			}
			prev := days[d-1]
			if dist.Status.ApprovedOrLater() && !prev.Status.ApprovedOrLater() {
				return fmt.Errorf("distribution type %q has %s approved but not the date before it", t.Id, DateFromDay(d))
			}
			if prev.Status == StatusStale {
				staleSeen = true
			}
			if staleSeen && (dist.Status == StatusVoting || dist.Status == StatusApproved) {
				return fmt.Errorf("distribution type %q has %s %s after a STALE date: an uphold makes every later VOTING or APPROVED date stale, and no date opens after a stale one",
					t.Id, DateFromDay(d), dist.Status.ShortName())
			}
			if finalized && TimeBefore(dist.FinalizedTime, prev.FinalizedTime) {
				return fmt.Errorf("distribution type %q has %s finalized before the date before it", t.Id, DateFromDay(d))
			}
		}
		if !withDefs || !run.Any || run.Newest < t.FirstDay {
			continue
		}
		last := LastDayThrough(t, run.Newest)
		if want := last - t.FirstDay + 1; n != want {
			return fmt.Errorf("distribution type %q has %d distributions; it needs one for each day from its start day %s to %s",
				t.Id, n, DateFromDay(t.FirstDay), DateFromDay(last))
		}
	}
	return nil
}

// validateDistribution checks one distribution with its snapshot and the
// round record of its current round. A WAITING date has never opened (round
// 0) or was reset and has not reopened (round above 0, its current round's
// record reset; validateRoundRecords); neither has a next_tally_time. Any
// other date has opened (round at least 1), its current round's record is
// not reset, and its next tally is after its day. An APPROVED, FINALIZED or
// CLOSED date carries its approval (validateApproval), and so does a STALE
// one whose round was approved before the uphold; any other carries none. A
// FINALIZED or CLOSED one was finalized at a height of at least 1, at or
// after its challenge period ended (validateFinalization), and its claim
// fields agree with its status (validateClaimFields). finalization_blocked is set only
// on an APPROVED date: an uphold and a reset clear it.
func validateDistribution(d Distribution, snapshots map[uint32]Snapshot, rounds map[roundKey]DistributionRound) error {
	if _, ok := snapshots[d.Day]; !ok {
		return fmt.Errorf("no snapshot record for its day")
	}
	if err := d.ValidateTimes(); err != nil {
		return err
	}
	var round DistributionRound
	live := false
	switch d.Status {
	case StatusWaiting:
		if d.NextTallyTime != nil {
			return fmt.Errorf("a WAITING distribution has no next_tally_time")
		}
	case StatusVoting, StatusApproved, StatusStale, StatusFinalized, StatusClosed:
		if d.Round == 0 {
			return fmt.Errorf("a %s distribution has opened, in round 1 or later, got round 0", d.Status.ShortName())
		}
		var ok bool
		if round, ok = rounds[roundKey{d.DistributionType, d.Day, d.Round}]; !ok {
			return fmt.Errorf("no round record for its round %d, which is written when the round opens", d.Round)
		}
		live = true
		if d.NextTallyTime == nil {
			return fmt.Errorf("a %s distribution has a next_tally_time, set when it opened", d.Status.ShortName())
		}
		if d.NextTallyTime.Before(StartOfDay(d.Day + 1)) {
			return fmt.Errorf("next_tally_time is before its day ended")
		}
		if roundResetSet(round) {
			return fmt.Errorf("its current round's record carries reset fields, but it is %s", d.Status.ShortName())
		}
	default:
		return fmt.Errorf("status %s is not a distribution status", d.Status.ShortName())
	}
	if carriesApproval(d, round) {
		if err := validateApproval(d, round); err != nil {
			return err
		}
	} else {
		// Set by approval only, and cleared by a reset.
		if !summaryUnset(d.Summary) {
			return fmt.Errorf("carries summary fields, which only approval sets")
		}
		if len(d.SummaryRoot) != 0 || len(d.RewardsRoot) != 0 || d.ChallengePeriodEndTime != nil {
			return fmt.Errorf("carries approval fields")
		}
		if live && roundApprovalSet(round) {
			return fmt.Errorf("its round record carries approval fields, but it is %s", d.Status.ShortName())
		}
	}
	if d.FinalizationBlocked && d.Status != StatusApproved {
		return fmt.Errorf("finalization_blocked is set on a %s distribution; only an APPROVED one can be blocked", d.Status.ShortName())
	}
	if err := validateFinalization(d); err != nil {
		return err
	}
	// A least end is set by a ruling or an extension once voting has opened
	// (D-51, D-52), and applied at approval, which never leaves the end
	// before it; later rulings move the end itself. A reset clears it. The
	// two are compared only on a date APPROVED or later: a STALE date that
	// was approved keeps both as they are, and a ruling or extension on it
	// moves only the least end (applyMinRemaining moves the end itself only
	// on an APPROVED date), which may then be after the end until a reset
	// clears both.
	if d.MinChallengePeriodEndTime != nil {
		if d.Status == StatusWaiting {
			return fmt.Errorf("a WAITING distribution carries min_challenge_period_end_time")
		}
		if d.Status.ApprovedOrLater() && TimeBefore(d.ChallengePeriodEndTime, d.MinChallengePeriodEndTime) {
			return fmt.Errorf("challenge_period_end_time is before min_challenge_period_end_time, which approval applies")
		}
	}
	return validateClaimFields(d)
}

// validateClaimFields checks the fields claims set: amount_claimed is 0 or
// more, and both are 0 on a date not finalized. On a FINALIZED date fewer
// than R leaves are paid, and on a CLOSED one all R (D-67); on either,
// amount_claimed is within the summary's total, the only limit on claims
// after finalization (D-148).
func validateClaimFields(d Distribution) error {
	if !d.AmountClaimed.IsNil() && d.AmountClaimed.IsNegative() {
		return fmt.Errorf("amount_claimed must be >= 0")
	}
	switch d.Status {
	case StatusFinalized, StatusClosed:
		if d.LeavesClaimed > d.Summary.RewardCount {
			return fmt.Errorf("leaves_claimed %d is more than its %d reward leaves", d.LeavesClaimed, d.Summary.RewardCount)
		}
		if d.Status == StatusFinalized && d.LeavesClaimed == d.Summary.RewardCount {
			return fmt.Errorf("FINALIZED with all %d leaves paid: the claim that pays the last leaf closes it", d.LeavesClaimed)
		}
		if d.Status == StatusClosed && d.LeavesClaimed != d.Summary.RewardCount {
			return fmt.Errorf("CLOSED with %d of %d leaves paid", d.LeavesClaimed, d.Summary.RewardCount)
		}
		if !d.AmountClaimed.IsNil() && d.AmountClaimed.GT(d.Summary.RewardTotal) {
			return fmt.Errorf("amount_claimed %s is more than the summary's total %s", d.AmountClaimed, d.Summary.RewardTotal)
		}
		if d.LeavesClaimed == 0 && !isNilOrZero(d.AmountClaimed) {
			return fmt.Errorf("amount_claimed %s with no leaf paid", d.AmountClaimed)
		}
		return nil
	default:
		if d.LeavesClaimed != 0 || !isNilOrZero(d.AmountClaimed) {
			return fmt.Errorf("carries claim fields, but it is %s", d.Status.ShortName())
		}
		return nil
	}
}

// carriesApproval reports whether a distribution carries its current round's
// approval: APPROVED or later, or STALE from APPROVED (its round record is
// approved; an uphold keeps the approval until a reset).
func carriesApproval(d Distribution, round DistributionRound) bool {
	return d.Status.ApprovedOrLater() || (d.Status == StatusStale && roundApprovalSet(round))
}

// roundApprovalSet reports whether a round record carries any approval field.
func roundApprovalSet(r DistributionRound) bool {
	return len(r.ApprovedRoot) != 0 || r.ApprovedHeight != 0 || r.ApprovedTime != nil
}

// roundResetSet reports whether a round record carries any reset field.
func roundResetSet(r DistributionRound) bool {
	return r.ResetHeight != 0 || r.ResetTime != nil
}

// validateRoundRecords checks the round records against their distributions
// (D-80, D-118, D-119; Technical reference 13): a distribution in round r
// has a record for each round from 1 to r and no other. Each opened at a
// height of at least 1, after its day ended, and no earlier than the round
// before it was reset. A round has ended when a later one exists or when its
// distribution is WAITING in it (reset, not yet reopened): an ended round's
// record carries its reset (a height of at least 1, a time no earlier than
// the round opened or was approved) and either a whole approval (approved at
// a height of at least 1, no earlier than it opened, and a 32-byte root) or
// none. The current round of a distribution that is not WAITING
// carries no reset; its approval is checked with the distribution
// (validateDistribution). An approved round's tally, voted root and root
// tally are checked with the tallies (validateTallies).
func (gs GenesisState) validateRoundRecords(rounds map[roundKey]DistributionRound) error {
	type distKey struct {
		typ string
		day uint32
	}
	dists := make(map[distKey]Distribution, len(gs.Distributions))
	for _, d := range gs.Distributions {
		dists[distKey{d.DistributionType, d.Day}] = d
	}
	counts := map[distKey]uint32{}
	for _, r := range gs.DistributionRounds {
		where := fmt.Sprintf("round record %s %s round %d", r.DistributionType, DateFromDay(r.Day), r.Round)
		d, ok := dists[distKey{r.DistributionType, r.Day}]
		if !ok {
			return fmt.Errorf("%s: no such distribution", where)
		}
		if d.Round == 0 {
			return fmt.Errorf("%s: the distribution has never opened", where)
		}
		if r.Round == 0 || r.Round > d.Round {
			return fmt.Errorf("%s: the distribution is in round %d", where, d.Round)
		}
		counts[distKey{r.DistributionType, r.Day}]++
		// Heights are not compared with each other: after a restart from an
		// export they may refer to the earlier chain.
		if r.OpenedHeight < 1 {
			return fmt.Errorf("%s: opened at height %d, less than 1", where, r.OpenedHeight)
		}
		if r.OpenedTime.Before(StartOfDay(r.Day + 1)) {
			return fmt.Errorf("%s: opened before its day ended", where)
		}
		if r.Round > 1 {
			if prev, ok := rounds[roundKey{r.DistributionType, r.Day, r.Round - 1}]; ok && TimeBefore(&r.OpenedTime, prev.ResetTime) {
				return fmt.Errorf("%s: opened before round %d was reset", where, r.Round-1)
			}
		}
		ended := r.Round < d.Round || d.Status == StatusWaiting
		if !ended {
			continue
		}
		if r.ResetHeight < 1 || r.ResetTime == nil || r.ResetTime.Before(r.OpenedTime) {
			return fmt.Errorf("%s: an ended round was reset at a height of at least 1, no earlier than it opened", where)
		}
		if !roundApprovalSet(r) {
			continue
		}
		if r.ApprovedHeight < 1 || r.ApprovedTime == nil || r.ApprovedTime.Before(r.OpenedTime) || len(r.ApprovedRoot) != merkle.WordSize {
			return fmt.Errorf("%s: an approved round was approved at a height of at least 1, no earlier than it opened, with a %d-byte root",
				where, merkle.WordSize)
		}
		if TimeBefore(r.ResetTime, r.ApprovedTime) {
			return fmt.Errorf("%s: reset before it was approved", where)
		}
	}
	// In genesis order, not the map's, so the error names the same date
	// every time. With the range and duplicate checks, a count equal to the
	// round means rounds 1 to it are all there.
	for _, d := range gs.Distributions {
		if n := counts[distKey{d.DistributionType, d.Day}]; n != d.Round {
			return fmt.Errorf("distribution %s %s is in round %d but has %d round records: it has one for each round from 1",
				d.DistributionType, DateFromDay(d.Day), d.Round, n)
		}
	}
	return nil
}

// validateFinalization checks the finalization fields: set on a FINALIZED
// or CLOSED date and on no other (the finalized check, IsFinalized, agrees
// with the status); finalized at a height of at least 1, no earlier than
// its challenge period ended. A FINALIZED date has leaves to pay and no
// closed fields. A CLOSED date with nothing to pay closed in the block that
// finalized it (the same height and time); one with leaves closed when its
// last leaf was paid, at a height of at least 1 and a time at or after its
// finalization. Its heights are not compared, for the reason
// validateSnapshots gives.
func validateFinalization(d Distribution) error {
	switch d.Status {
	case StatusFinalized, StatusClosed:
		if d.FinalizedHeight < 1 || d.FinalizedTime == nil {
			return fmt.Errorf("a %s distribution has a finalized_height of at least 1 and a finalized_time", d.Status.ShortName())
		}
		if TimeBefore(d.FinalizedTime, d.ChallengePeriodEndTime) {
			return fmt.Errorf("finalized before its challenge period ended")
		}
		if d.Status == StatusFinalized {
			if d.Summary.RewardCount == 0 {
				return fmt.Errorf("FINALIZED with no reward leaves: a date with nothing to pay closes when it is finalized")
			}
			if d.ClosedHeight != 0 || d.ClosedTime != nil {
				return fmt.Errorf("a FINALIZED distribution carries closed fields")
			}
			return nil
		}
		if d.Summary.RewardCount == 0 {
			if d.ClosedHeight != d.FinalizedHeight || !TimesEqual(d.ClosedTime, d.FinalizedTime) {
				return fmt.Errorf("a CLOSED distribution with nothing to pay closes in the block that finalizes it")
			}
			return nil
		}
		// Only the times are compared: a date finalized before a restart
		// from an export and closed after it has a closed_height of the new
		// chain, which may be below its finalized_height.
		if d.ClosedHeight < 1 || d.ClosedTime == nil || d.ClosedTime.Before(*d.FinalizedTime) {
			return fmt.Errorf("a CLOSED distribution closes at or after its finalization, with a closed_height of at least 1 and a closed_time")
		}
		return nil
	default:
		if IsFinalized(d) || d.FinalizedTime != nil || d.ClosedHeight != 0 || d.ClosedTime != nil {
			return fmt.Errorf("carries finalization fields, but it is %s", d.Status.ShortName())
		}
		return nil
	}
}

// validateApproval checks the approval of a distribution APPROVED or later,
// kept in its round record: approved at a height of at least 1, no earlier
// than the round opened or than next_tally_time; three 32-byte roots, the
// approved root the join of the distribution's two halves
// (ErrApprovedRootMismatch); a reward total that is set; and a challenge
// period ending no earlier than the approval. The total is not compared
// with any limit: limits are not stored, and import never calls the
// network's limit rules (D-148). That the summary is the approved root's, and the tally
// behind it, are checked with the voted roots and the tally records.
//
// A date whose roots do not join is one the finalize pass reports with
// EventFinalizationBlocked and never finalizes; so is one with no round
// record for its round, which validateDistribution refuses. A date blocked
// only by the limits read now (over them, or unreadable) is not a fault in
// state, and imports. Approval never writes one, so such a state
// is a fault: it is refused here, and the invariant that validates an
// export reports it. A chain holding a blocked date therefore exports, and
// that export does not import. This is kept on purpose: genesis accepts
// only states that satisfy the invariants, and a blocked date is a fault to
// repair, by a software upgrade or by challenge, uphold and reset.
// EventFinalizationBlocked is emitted once, when the date is first due and
// fails, and not again if the reasons change; an uphold and a reset clear
// finalization_blocked when the date leaves APPROVED, since only an
// APPROVED date may carry it (validateDistribution).
func validateApproval(d Distribution, r DistributionRound) error {
	if r.ApprovedHeight < 1 {
		return fmt.Errorf("approved_height %d is less than 1", r.ApprovedHeight)
	}
	if r.ApprovedTime == nil {
		return fmt.Errorf("an approved round has an approved_time")
	}
	if r.ApprovedTime.Before(r.OpenedTime) || TimeBefore(r.ApprovedTime, d.NextTallyTime) {
		return fmt.Errorf("approved_time is before the round opened or before next_tally_time")
	}
	if len(r.ApprovedRoot) != merkle.WordSize || len(d.SummaryRoot) != merkle.WordSize || len(d.RewardsRoot) != merkle.WordSize {
		return fmt.Errorf("approved_root, summary_root and rewards_root must be %d bytes", merkle.WordSize)
	}
	if !JoinsTo(d.SummaryRoot, d.RewardsRoot, r.ApprovedRoot) {
		return ErrApprovedRootMismatch.Wrap("the join of summary_root and rewards_root is not the round's approved root")
	}
	if d.Summary.RewardTotal.IsNil() {
		return fmt.Errorf("the approved summary's reward_total is unset")
	}
	if d.ChallengePeriodEndTime == nil {
		return fmt.Errorf("an approved distribution has a challenge_period_end_time")
	}
	if d.ChallengePeriodEndTime.Before(*r.ApprovedTime) {
		return fmt.Errorf("challenge_period_end_time is before approved_time")
	}
	return nil
}

// summaryUnset reports whether a summary is as creation leaves it: every
// field zero, reward_total zero or unset, no reward denomination.
func summaryUnset(s DistributionSummary) bool {
	return s.RewardCount == 0 && s.RewardDenom == "" && isNilOrZero(s.RewardTotal) && len(s.RewardTypeTotals) == 0 &&
		s.Algorithm == 0 && s.SnapshotHeight == 0 && s.TreeFormat == 0 && s.SummaryLeafCount == 0
}

func isNilOrZero(a math.Int) bool { return a.IsNil() || a.IsZero() }
