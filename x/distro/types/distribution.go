package types

import (
	"time"
)

// IsFinalized is the one finalized check every rule uses: status FINALIZED
// or CLOSED, or finalized_height set. finalized_height is set once at
// finalization and never cleared, so a distribution stays protected if either
// value were ever wrong.
func IsFinalized(d Distribution) bool {
	return d.Status == StatusFinalized || d.Status == StatusClosed || d.FinalizedHeight > 0
}

// StartOfDay returns midnight(day), 00:00:00 UTC at the start of a Unix day.
func StartOfDay(day uint32) time.Time {
	return time.Unix(int64(day)*SecondsPerDay, 0).UTC()
}

// IsPaused reports whether a date of a type is paused: the type is paused
// and the date is on or after paused_from_day. Pausing lives only on the
// type; a distribution carries no pause field.
func IsPaused(s TypeState, day uint32) bool {
	return s.Paused && day >= s.PausedFromDay
}

// ApproveAfterAtOpening is approve_after when voting opens (D-12, D-13,
// D-35): the latest of midnight(day+1) + voting_period_hours, opened +
// voting_period_hours − min_voting_margin_minutes, and, when the previous
// date of the type is already approved, its approved_time +
// catchup_interval_hours. prevApproved is nil when the previous date is not
// approved or does not exist. A reopened distribution gets a full voting
// period from reopening through the second term.
func ApproveAfterAtOpening(day uint32, opened time.Time, p Params, prevApproved *time.Time) time.Time {
	voting := time.Duration(p.VotingPeriodHours) * time.Hour
	t := StartOfDay(day).Add(SecondsPerDay*time.Second + voting)
	if minimum := opened.Add(voting - time.Duration(p.MinVotingMarginMinutes)*time.Minute); minimum.After(t) {
		t = minimum
	}
	if prevApproved != nil {
		if catchup := prevApproved.Add(time.Duration(p.CatchupIntervalHours) * time.Hour); catchup.After(t) {
			t = catchup
		}
	}
	return t.UTC()
}
