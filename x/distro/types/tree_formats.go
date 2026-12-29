package types

import (
	"fmt"
	"slices"
)

// TreeFormats is a network's list of SDK Tree Format versions, each with the
// first date it applies to (D-173), in strictly increasing effective_day
// order. The chain app passes it to the keeper when it builds the module, as
// it passes its algorithms; it is required. It changes only through a
// software upgrade, separately from algorithms: an algorithm names no
// format. A network lists the first date the module handles as its first
// version's effective day, and never removes a version once it has taken
// effect.
//
// The module reads a date's version from it:
//
//   - at each vote, whose summary must state that version
//     (ErrWrongFormatVersion) and the running code must support
//     (ErrUnsupportedFormatVersion);
//   - at each tally, where a root whose summary states another version
//     never qualifies, so after an upgrade that changes a date's version
//     apps vote again in the new one;
//   - in the TreeFormats query, which returns the whole list.
//
// Claims never read it: they use the version stored with the approved
// summary, so an upgrade cannot change how an approved root is checked.
// NewKeeper checks the list with Validate and stops the node for an empty or
// badly ordered one. A version the running code does not support is allowed:
// it fails the votes and claims that need it, and never stops a node
// (D-151). The test helper (networktest) catches one before release.
type TreeFormats []TreeFormat

// VersionForDay returns the version of the last entry whose effective day
// is on or before day, or 0 when the list starts after day: a date before
// the first version has none.
func (s TreeFormats) VersionForDay(day uint32) uint32 {
	var v uint32
	for _, f := range s {
		if f.EffectiveDay > day {
			break
		}
		v = f.Number
	}
	return v
}

// Validate checks that the list has at least one version, every version is
// at least 1, and effective days strictly increase.
func (s TreeFormats) Validate() error {
	if len(s) == 0 {
		return fmt.Errorf("tree formats: the list is empty: a network lists at least one version, from the first date the module handles")
	}
	for i, f := range s {
		if f.Number == 0 {
			return fmt.Errorf("tree formats: entry %d: version must be at least 1", i)
		}
		if i > 0 && f.EffectiveDay <= s[i-1].EffectiveDay {
			return fmt.Errorf("tree formats: entry %d: effective date %s is not after entry %d's, %s",
				i, DateFromDay(f.EffectiveDay), i-1, DateFromDay(s[i-1].EffectiveDay))
		}
	}
	return nil
}

// Clone returns a copy of the list, so a keeper's list never shares an array
// with the caller's.
func (s TreeFormats) Clone() TreeFormats { return slices.Clone(s) }
