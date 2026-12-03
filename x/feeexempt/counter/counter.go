// Package counter holds the day-rollover rule of the daily counters that
// admission checks keep for fee-exempt messages.
//
// A counter is a count plus the block time of the last counted action. The
// count applies only within one UTC day: at a block time on a different UTC
// day it starts again from zero. The package is functions over plain values,
// so a module keeps its own stored counter type and calls these.
package counter

import "time"

// SecondsPerDay is the length of a UTC day bucket.
const SecondsPerDay = 24 * 60 * 60

// Day returns the number of whole UTC days since the Unix epoch at t: the
// day bucket a counted action falls in.
//
// Times before the epoch, including the zero time.Time an unset counter
// holds, produce a value no real block time does, so an unset counter never
// shares a day with one.
func Day(t time.Time) uint64 {
	return uint64(t.Unix() / SecondsPerDay)
}

// SameDay reports whether a and b fall in the same UTC day bucket.
func SameDay(a, b time.Time) bool {
	return Day(a) == Day(b)
}

// Current returns the count that applies at now for a counter whose last
// counted action was at last: count when both fall in the same UTC day,
// zero otherwise. A caller that counts an action at now stores the returned
// count plus one, with now as the new last time.
//
// Block time never moves backwards, so "otherwise" means a later day.
func Current(count uint64, last, now time.Time) uint64 {
	if !SameDay(last, now) {
		return 0
	}
	return count
}
