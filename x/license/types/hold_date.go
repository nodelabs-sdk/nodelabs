package types

import (
	"fmt"
	"math"
	"time"
)

// A hold's date is a Unix day number (days since 1970-01-01, UTC) in store
// keys, stored records and arithmetic, and a YYYY-MM-DD string in messages,
// query requests and events. The conversion happens at that boundary, with
// the same rule x/distro uses for its dates.

// SecondsPerDay is the length of every Unix day (Unix time has no leap
// seconds).
const SecondsPerDay = 86400

// HoldDateLayout is the external form of a hold date, YYYY-MM-DD.
const HoldDateLayout = "2006-01-02"

// MaxHoldDay is the last Unix day a hold can have: 9999-12-31, the last day
// a four-digit YYYY-MM-DD date can name. Every day from 1 to MaxHoldDay
// converts to a date and parses back to itself; a later day would format with
// a five-digit year that HoldDayFromDate rejects.
const MaxHoldDay uint32 = 2932896

// HoldDayFromDate converts a YYYY-MM-DD date to its Unix day number
// (2026-12-01 ↔ 20788). The date must be the canonical form of a real
// calendar date on or after 1970-01-01; anything else is ErrInvalidHoldDate,
// naming the value. 1970-01-01 parses to day 0, which callers then reject as
// "no hold".
func HoldDayFromDate(date string) (uint32, error) {
	t, err := time.Parse(HoldDateLayout, date)
	if err != nil {
		return 0, ErrInvalidHoldDate.Wrapf("%q is not a YYYY-MM-DD date", date)
	}
	// Reject non-canonical forms time.Parse would accept.
	if t.Format(HoldDateLayout) != date {
		return 0, ErrInvalidHoldDate.Wrapf("%q is not a canonical YYYY-MM-DD date", date)
	}
	days := t.Unix() / SecondsPerDay
	if days < 0 || days > math.MaxUint32 {
		return 0, ErrInvalidHoldDate.Wrapf("%q is outside the Unix day range", date)
	}
	return uint32(days), nil
}

// HoldDate converts a Unix day number to its YYYY-MM-DD date. For every day
// from 0 to MaxHoldDay, HoldDayFromDate(HoldDate(day)) returns day.
func HoldDate(day uint32) string {
	return time.Unix(int64(day)*SecondsPerDay, 0).UTC().Format(HoldDateLayout)
}

// HoldDayOf returns the Unix day containing t: the hold day of licenses held
// by a block with that time. It fails for a time before 1970-01-02, whose day
// would be 0 (the "no hold" value) or negative, and for one after
// 9999-12-31 (MaxHoldDay), whose date has no YYYY-MM-DD form.
func HoldDayOf(t time.Time) (uint32, error) {
	sec := t.Unix()
	if sec < SecondsPerDay {
		return 0, ErrInvalidHoldDate.Wrapf("block time %s is before 1970-01-02", t.UTC().Format(time.RFC3339))
	}
	day := sec / SecondsPerDay
	if day > int64(MaxHoldDay) {
		return 0, ErrInvalidHoldDate.Wrapf("block time %s is after %s", t.UTC().Format(time.RFC3339), HoldDate(MaxHoldDay))
	}
	return uint32(day), nil
}

// MaxHoldDays is the longest hold period a license type can have, in days:
// about one hundred years.
const MaxHoldDays uint32 = 36_500

// ValidateHoldDays checks a license type's hold_days: from 0 (no hold
// period) to MaxHoldDays. Anything else is ErrInvalidHoldDays.
func ValidateHoldDays(holdDays uint32) error {
	if holdDays > MaxHoldDays {
		return ErrInvalidHoldDays.Wrapf("hold_days %d is above %d", holdDays, MaxHoldDays)
	}
	return nil
}

// HoldDayFromStart returns the hold day of a license of a type with a hold
// period: the Unix day of its start_date plus holdDays. holdDays must be
// from 1 to MaxHoldDays (ErrInvalidHoldDays: 0 means the type has no hold
// period, and its licenses are dated by the issuing block instead), and
// startDate a canonical YYYY-MM-DD date on or after 1970-01-01
// (ErrInvalidHoldDate). A result after MaxHoldDay is ErrInvalidHoldDate. The
// day may be after the current block's day.
func HoldDayFromStart(startDate string, holdDays uint32) (uint32, error) {
	if holdDays == 0 {
		return 0, ErrInvalidHoldDays.Wrap("hold_days 0 is no hold period")
	}
	if err := ValidateHoldDays(holdDays); err != nil {
		return 0, err
	}
	start, err := HoldDayFromDate(startDate)
	if err != nil {
		return 0, ErrInvalidHoldDate.Wrapf("start_date: %s", err)
	}
	day := uint64(start) + uint64(holdDays)
	if day > uint64(MaxHoldDay) {
		return 0, ErrInvalidHoldDate.Wrapf("start_date %s plus %d hold days is after %s", startDate, holdDays, HoldDate(MaxHoldDay))
	}
	return uint32(day), nil
}

// HoldKeyString renders a hold key for error messages.
func HoldKeyString(holder, typeID string, day uint32) string {
	return fmt.Sprintf("(holder %s, license type %s, hold date %s)", holder, typeID, HoldDate(day))
}
