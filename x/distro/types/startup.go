package types

import "sort"

// DayRange is the first and last date of a type's distributions.
type DayRange struct {
	First, Last uint32
}

// CheckTypesAgainstState checks the network's type definitions against the
// state the node holds. Genesis validation, InitGenesis and the first block
// after each start run it, and a node whose code fails it does not start.
//
//   - Every type with a state record or distributions is defined in code: a
//     type cannot be removed from code once it has state.
//   - A type with distributions has its first one on its start day: the
//     start day cannot move once dates exist.
//   - A type with distributions has no last date (end_day) before its newest
//     one, and neither has any of its reward types: a last date cannot
//     remove a date that exists, nor a reward type from a date that exists.
//
// distributions gives each type's first and last date; a type absent from
// it has none. A first date in the past is CheckStartDaysCovered's rule.
func CheckTypesAgainstState(defs TypeDefinitions, stateTypes []string, distributions map[string]DayRange) error {
	for _, id := range stateTypes {
		if !defs.Has(id) {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q has a type state but is not defined in code", id)
		}
	}
	ids := make([]string, 0, len(distributions))
	for id := range distributions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := distributions[id]
		t, ok := defs.Get(id)
		if !ok {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q has distributions but is not defined in code", id)
		}
		if r.First != t.StartDay {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q starts on %s in code, but its first distribution is for %s",
				id, DateFromDay(t.StartDay), DateFromDay(r.First))
		}
		if t.EndDay != 0 && t.EndDay < r.Last {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q has last date %s in code, before its newest distribution %s",
				id, DateFromDay(t.EndDay), DateFromDay(r.Last))
		}
		for _, rt := range t.RewardTypes {
			if rt.EndDay != 0 && rt.EndDay < r.Last {
				return ErrInvalidTypeConfig.Wrapf("reward type %q has last date %s in code, before the newest distribution of %q, %s",
					rt.Id, DateFromDay(rt.EndDay), id, DateFromDay(r.Last))
			}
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
//   - with none, every date from the earliest of seen, the start days of the
//     types the module has already seen as its stored state records give
//     them: the previous block recorded from that day had it ended, so no
//     block has run in a day after it.
//
// seen must come from the stored records, not from code: they hold the
// start days the previous block ran with, while code may have moved one.
// For a type without distributions that is last_finalized_day + 1; for a
// type with distributions it is its coded start day, which the start-up
// checks pin to its first distribution (CheckTypesAgainstState).
//
// Since snapshots are one unbroken run, a type is covered when its start day
// is not before the oldest snapshot, or, with no snapshots, not before the
// earliest of seen. A type whose first date is earlier needs the missing
// snapshots seeded, by genesis or by its upgrade's handler
// (Keeper.SeedSnapshots), or the node does not start.
//
// InitGenesis applies it with the genesis block's yesterday. BeginBlock
// applies it in every block, before it records, to the types new in code
// and to each type with a state record and no distributions whose coded
// start day differs from its stored one, which it treats as new; the types
// it has seen with an unchanged start day are not checked again. Genesis
// validation applies it to every type in code with the newest snapshot as
// yesterday, the last date it knows has ended.
func CheckStartDaysCovered(check []DistributionType, seen []uint32, snaps SnapshotRun, yesterday int64) error {
	earliestSeen, anySeen := uint32(0), false
	for _, d := range seen {
		if !anySeen || d < earliestSeen {
			earliestSeen, anySeen = d, true
		}
	}
	for _, t := range check {
		if int64(t.StartDay) > yesterday {
			continue
		}
		var covered bool
		switch {
		case snaps.Any:
			covered = t.StartDay >= snaps.Oldest
		default:
			covered = anySeen && t.StartDay >= earliestSeen
		}
		if !covered {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q starts on %s, which has ended, and not every date from it to %s has a snapshot; seed the missing snapshots or start it later",
				t.Id, DateFromDay(t.StartDay), DateFromDay(uint32(yesterday)))
		}
	}
	return nil
}
