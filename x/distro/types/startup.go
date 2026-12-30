package types

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// DayRange is the first and last date of a type's distributions.
type DayRange struct {
	First, Last uint32
}

// CheckTypesAgainstState checks the network's type definitions against the
// state the node holds. Genesis validation, InitGenesis and the first block
// after each start run it, and a node whose code fails it does not start.
//
//   - Every type with a type record or distributions is defined in code: a
//     type cannot be removed from code once it has state.
//   - A type with distributions has its first one on its start day: the
//     start day cannot move once dates exist.
//   - A type with distributions has no last date (end_day) before its newest
//     one: a last date cannot remove a date that exists.
//
// Nothing about reward types is checked against state (FB-6): they are
// defined per algorithm. An approved summary's algorithm is
// CheckApprovedAlgorithms's rule (D-194).
//
// distributions gives each type's first and last date; a type absent from
// it has none. A first date in the past is CheckStartDaysCovered's rule.
func CheckTypesAgainstState(defs TypeDefinitions, stateTypes []string, distributions map[string]DayRange) error {
	for _, id := range stateTypes {
		if !defs.Has(id) {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q has a type record but is not defined in code", id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(distributions)) {
		r := distributions[id]
		t, ok := defs.Get(id)
		if !ok {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q has distributions but is not defined in code", id)
		}
		if r.First != t.FirstDay {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q starts on %s in code, but its first distribution is for %s",
				id, DateFromDay(t.FirstDay), DateFromDay(r.First))
		}
		if t.EndDay != 0 && t.EndDay < r.Last {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q has last date %s in code, before its newest distribution %s",
				id, DateFromDay(t.EndDay), DateFromDay(r.Last))
		}
	}
	return nil
}

// SnapshotRun describes the snapshot records, which are always one unbroken
// run of dates: whether there are any, and the oldest and newest date.
type SnapshotRun struct {
	Any            bool
	Oldest, Newest uint32
}

// Contains reports whether day has a snapshot.
func (r SnapshotRun) Contains(day uint32) bool {
	return r.Any && day >= r.Oldest && day <= r.Newest
}

// CheckStartDaysCovered is the start-up rule for a first date in the past
// (D-135): a type whose start day is on or before yesterday, the last date
// that has ended, needs a snapshot for every date from its start day to
// yesterday. It checks the types in check. A date counts as covered when it
// has a snapshot, or when the block about to run will record it correctly:
//
//   - with snapshots, every date after the newest: no block has run in a day
//     after the newest's next day, or it would have recorded that day, so the
//     previous block is the last before each of those midnights, as after a
//     halt (D-5);
//   - with none, every date from the earliest of seen, the first dates of
//     the types the module has already seen as its stored type records give
//     them, each the day after its last_finalized_day: the previous block
//     recorded from that day had it ended, so no block has run in a day
//     after it.
//
// seen must come from the stored records, not from code: they hold the
// first dates the previous block ran with, while code may have moved one.
//
// Since snapshots are one unbroken run, a type is covered when its start day
// is not before the oldest snapshot, or, with no snapshots, not before the
// earliest of seen. A type whose first date is earlier needs the missing
// snapshots seeded, by genesis or by its upgrade's handler
// (Keeper.SeedSnapshots), or the node does not start.
//
// InitGenesis applies it with the genesis block's yesterday. BeginBlock
// applies it in every block, before it records, to the types new in code
// and to each type with a type record and no distributions whose
// last_finalized_day is not the day before its first date in code, which it
// treats as new; the types it has seen with an unchanged first date are not
// checked again. Genesis
// validation applies it to every type in code with the newest snapshot as
// yesterday, the last date it knows has ended.
func CheckStartDaysCovered(check []TypeDates, seen []uint32, snaps SnapshotRun, yesterday int64) error {
	earliestSeen, anySeen := uint32(0), false
	for _, d := range seen {
		if !anySeen || d < earliestSeen {
			earliestSeen, anySeen = d, true
		}
	}
	for _, t := range check {
		if int64(t.FirstDay) > yesterday {
			continue
		}
		var covered bool
		switch {
		case snaps.Any:
			covered = t.FirstDay >= snaps.Oldest
		default:
			covered = anySeen && t.FirstDay >= earliestSeen
		}
		if !covered {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q starts on %s, which has ended, and not every date from it to %s has a snapshot; seed the missing snapshots or start it later",
				t.Id, DateFromDay(t.FirstDay), DateFromDay(uint32(yesterday)))
		}
	}
	return nil
}

// ApprovedAlgorithmMismatch is one date whose approved summary names an
// algorithm the code does not define, or not the one the code gives for the
// date (D-194).
type ApprovedAlgorithmMismatch struct {
	DistributionType string
	Day              uint32
	Status           DistributionStatus
	Algorithm        uint32
}

// NeedsCodedAlgorithm reports whether a date's approved summary must name
// the algorithm the code gives for its date (D-194): an APPROVED date, which
// finalization will pay, and a FINALIZED date not yet CLOSED, which claims
// still pay. A CLOSED date pays nothing more, and a VOTING, WAITING or
// STALE date's summary is not approved, so neither is checked.
func NeedsCodedAlgorithm(d Distribution) bool {
	return d.Status == StatusApproved || d.Status == StatusFinalized
}

// CheckApprovedAlgorithm returns the mismatch for one date, if any: d needs
// the coded algorithm (NeedsCodedAlgorithm) and its summary's algorithm is
// not defined in code or is not the one the code gives for its date. A date
// with no summary is left to the checks of its approved root, which block
// its finalization and its claims (ApprovedRootMismatch).
func CheckApprovedAlgorithm(defs TypeDefinitions, d Distribution) (ApprovedAlgorithmMismatch, bool) {
	if !NeedsCodedAlgorithm(d) || d.Summary == nil || defs.CheckAlgorithmFor(d.Summary.Algorithm, d.Day) == nil {
		return ApprovedAlgorithmMismatch{}, false
	}
	return ApprovedAlgorithmMismatch{
		DistributionType: d.DistributionType,
		Day:              d.Day,
		Status:           d.Status,
		Algorithm:        d.Summary.Algorithm,
	}, true
}

// ApprovedAlgorithmsError is the start-up refusal for the dates found by
// CheckApprovedAlgorithm (D-194), naming each, or nil for none. A node
// whose code fails it does not start: the code must define, for every date
// still to be paid, the algorithm its approved summary was calculated with.
func ApprovedAlgorithmsError(defs TypeDefinitions, found []ApprovedAlgorithmMismatch) error {
	if len(found) == 0 {
		return nil
	}
	parts := make([]string, len(found))
	for i, m := range found {
		why := "which the code does not define"
		if defs.HasAlgorithm(m.Algorithm) {
			if n, ok := defs.AlgorithmFor(m.Day); ok {
				why = "but the code gives algorithm " + strconv.FormatUint(uint64(n), 10) + " for the date"
			} else {
				why = "but the code gives no algorithm for the date"
			}
		}
		parts[i] = m.DistributionType + " " + DateFromDay(m.Day) + " (" + m.Status.ShortName() + "): summary names algorithm " + strconv.FormatUint(uint64(m.Algorithm), 10) + ", " + why
	}
	return ErrInvalidTypeConfig.Wrapf("%d dates still to be paid have an approved summary under an algorithm the code does not give for them: %s",
		len(found), strings.Join(parts, "; "))
}

// FirstOpenDay returns a type's first date not yet finalized: the day after
// its state's last_finalized_day, or its first date in code when it has no
// type record (state nil). open is false when its last date in code is
// before that date, so it has no date left to vote. The start-up check of
// the limit rules (Technical reference 12.2) asks the rules for the type's
// allocation on it, in the keeper and in the network test helper.
func FirstOpenDay(t TypeDates, state *DistributionType) (day uint32, open bool) {
	day = t.FirstDay
	if state != nil {
		day = state.LastFinalizedDay + 1
	}
	if t.EndDay != 0 && day > t.EndDay {
		return day, false
	}
	return day, true
}
