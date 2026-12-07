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
// it has none. A type new in code whose start day has already been
// recorded is refused by CheckNewTypeStartDays, not here.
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

// CheckNewTypeStartDays requires every type with no state record, so new in
// code, to start after lastRecordedDay, the last day whose snapshot is
// recorded: snapshots are recorded only for days that end after the type is
// added, so a type starting on or before that day would never get its first
// date, and at the next midnight would get a first distribution for a day
// that is not its start day. stateTypes are the types with a state record.
// The first block after each start, InitGenesis and genesis validation apply
// it; CheckStartDaysAfter applies the same rule to every type of a genesis
// that has not run a block. Part 2 replaces both with snapshots for past
// start days (D-135).
func CheckNewTypeStartDays(defs TypeDefinitions, stateTypes []string, lastRecordedDay int64) error {
	known := make(map[string]bool, len(stateTypes))
	for _, id := range stateTypes {
		known[id] = true
	}
	for _, t := range defs.List() {
		if known[t.Id] || int64(t.StartDay) > lastRecordedDay {
			continue
		}
		return ErrInvalidTypeConfig.Wrapf("distribution type %q is new in code and starts on %s, not after %s, the last day already recorded",
			t.Id, DateFromDay(t.StartDay), DateFromDay(uint32(max(lastRecordedDay, 0))))
	}
	return nil
}

// CheckStartDaysAfter requires every type to start after lastRecordedDay.
// InitGenesis applies it to a genesis that has not run a block, with the
// day before the genesis block's: the first block records nothing before
// its own day, so a type starting earlier would never get its first date.
// This is the rule type registration applied before types moved into code;
// part 2 replaces it with snapshots for start days in the past.
func CheckStartDaysAfter(defs TypeDefinitions, lastRecordedDay int64) error {
	for _, t := range defs.List() {
		if int64(t.StartDay) <= lastRecordedDay {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q starts on %s, not after %s, the last day before the first block",
				t.Id, DateFromDay(t.StartDay), DateFromDay(uint32(max(lastRecordedDay, 0))))
		}
	}
	return nil
}
