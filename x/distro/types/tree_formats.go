package types

import "fmt"

// TreeFormats is how a network's code tells this module which SDK Tree
// Format version applies to each date (D-173). The chain app supplies an
// implementation when it builds the module, as it supplies LimitRules; it
// is required. It changes only through a software upgrade, separately from
// algorithm versions: an algorithm version names no format. A network that
// uses one version for every date, or a list of versions with their first
// dates, can use TreeFormatSchedule instead of writing its own.
//
// The module asks it for a date's version:
//
//   - at each vote, whose summary must state that version
//     (ErrWrongFormatVersion) and the running code must support
//     (ErrUnsupportedFormatVersion);
//   - at each tally, where a root whose summary states another version
//     never qualifies, so after an upgrade that changes a date's version
//     apps vote again in the new one;
//   - in the TreeFormatVersion and TreeFormatVersionsInUse queries.
//
// Claims never ask it: they use the version stored with the approved
// summary, so an upgrade cannot change how an approved root is checked.
// Nothing about it is checked at start-up: a version the running code does
// not support fails the votes and claims that need it, and never stops a
// node (D-151).
type TreeFormats interface {
	// TreeFormatVersionForDate returns the SDK Tree Format version for day.
	// Must not read state.
	TreeFormatVersionForDate(day uint32) uint32
}

// The design gives TreeFormatVersionForDate no error return. This module's
// own rule, not the design's: an answer of 0, or a panic in the network's
// method, means the date has no usable version. A vote for it fails with
// ErrUnsupportedFormatVersion, a tally approves nothing for it, and the
// queries report it as version 0, not supported. Like the limit rules
// (D-150), the network's method can never halt the chain or stop a node.

// TreeFormatStep is one step of a TreeFormatSchedule: Version applies from
// FirstDay (a Unix day number) until the next step's first day.
type TreeFormatStep struct {
	FirstDay uint32
	Version  uint32
}

// TreeFormatSchedule is a ready-made TreeFormats: a list of steps, in
// strictly increasing FirstDay order. A date before the first step has no
// version (0). Validate checks the list; NewKeeper calls it and panics on an
// invalid one.
type TreeFormatSchedule []TreeFormatStep

var _ TreeFormats = TreeFormatSchedule(nil)

// OneTreeFormat returns a schedule that gives version for every date.
func OneTreeFormat(version uint32) TreeFormatSchedule {
	return TreeFormatSchedule{{FirstDay: 0, Version: version}}
}

// TreeFormatVersionForDate implements TreeFormats: the version of the last
// step whose first day is on or before day, or 0 if there is none.
func (s TreeFormatSchedule) TreeFormatVersionForDate(day uint32) uint32 {
	var v uint32
	for _, step := range s {
		if step.FirstDay > day {
			break
		}
		v = step.Version
	}
	return v
}

// Validate checks that the schedule has at least one step, every version is
// at least 1, and first days strictly increase. A version the running code
// does not support is allowed: votes and claims that need it fail until an
// upgrade adds it (D-151).
func (s TreeFormatSchedule) Validate() error {
	if len(s) == 0 {
		return fmt.Errorf("tree format schedule has no steps")
	}
	for i, step := range s {
		if step.Version == 0 {
			return fmt.Errorf("tree format schedule step %d: version must be at least 1", i)
		}
		if i > 0 && step.FirstDay <= s[i-1].FirstDay {
			return fmt.Errorf("tree format schedule step %d: first day %s is not after step %d's, %s",
				i, DateFromDay(step.FirstDay), i-1, DateFromDay(s[i-1].FirstDay))
		}
	}
	return nil
}
