package types

import (
	"math"
	"time"
)

// SecondsPerDay is the length of every Unix day (no leap seconds, D-223).
const SecondsPerDay = 86400

// DateLayout is the external date form (DV2.R59).
const DateLayout = "2006-01-02"

// DayFromDate converts YYYY-MM-DD to a Unix day number (2025-03-29 ↔ 20,176).
// A malformed date, or one before 1970-01-01, is ErrInvalidDate.
func DayFromDate(date string) (uint32, error) {
	t, err := time.Parse(DateLayout, date)
	if err != nil {
		return 0, ErrInvalidDate.Wrapf("%q is not a YYYY-MM-DD date", date)
	}
	// Reject non-canonical forms time.Parse would accept.
	if t.Format(DateLayout) != date {
		return 0, ErrInvalidDate.Wrapf("%q is not a canonical YYYY-MM-DD date", date)
	}
	days := t.Unix() / SecondsPerDay
	if days < 0 || days > math.MaxUint32 {
		return 0, ErrInvalidDate.Wrapf("%q is outside the Unix day range", date)
	}
	return uint32(days), nil
}

// DateFromDay converts a Unix day number to YYYY-MM-DD.
func DateFromDay(day uint32) string {
	return time.Unix(int64(day)*SecondsPerDay, 0).UTC().Format(DateLayout)
}

// DayOf returns the Unix day a time falls in: a time of exactly 00:00:00
// belongs to the new day (DV2.R46).
func DayOf(t time.Time) int64 {
	u := t.Unix()
	d := u / SecondsPerDay
	if u%SecondsPerDay < 0 {
		d--
	}
	return d
}
