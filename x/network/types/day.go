package types

import (
	"time"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/counter"
)

// secondsPerDay is the length of a UTC day bucket.
const secondsPerDay = counter.SecondsPerDay

// DayEpoch returns the number of whole UTC days since the Unix epoch for t.
// It is the day key used by the recent-activity windows and the daily
// counters, and is x/feeexempt's counter.Day.
func DayEpoch(t time.Time) uint64 {
	return counter.Day(t)
}

// SameDay reports whether a and b fall in the same UTC day bucket. It is
// x/feeexempt's counter.SameDay.
//
// Nothing in this repository calls it. It is kept because consuming chains'
// modules do; new code should call x/feeexempt/counter (counter.SameDay or
// counter.Current) instead.
func SameDay(a, b time.Time) bool {
	return counter.SameDay(a, b)
}

// LookbackStart returns midnight UTC of the day before blockTime: the start
// of the two-day window (yesterday + today) that recent-activity checks
// cover.
func LookbackStart(blockTime time.Time) time.Time {
	return time.Unix(int64(DayEpoch(blockTime)-1)*secondsPerDay, 0).UTC()
}
