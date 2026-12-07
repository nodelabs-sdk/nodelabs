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

// IsPaused reports whether a date of a type is paused: the type has a pause
// and the date is on or after its from_day (D-127). Pausing lives only on
// the type; a distribution carries no pause field.
func IsPaused(s DistributionTypeState, day uint32) bool {
	return s.Pause != nil && day >= s.Pause.FromDay
}

// NextTallyTimeAtOpening is next_tally_time when voting opens (D-12, D-13,
// D-35): the latest of midnight(day+1) + approval.voting_period, opened +
// approval.voting_period − the configured approval.voting_period_tolerance,
// and, when the previous date of the type is already approved, its
// approved_time + approval.min_interval. prevApproved is nil when the
// previous date is not approved or does not exist. A reopened distribution
// gets a full voting period from reopening through the second term.
func NextTallyTimeAtOpening(day uint32, opened time.Time, p ApprovalParams, tolerance time.Duration, prevApproved *time.Time) time.Time {
	t := StartOfDay(day).Add(SecondsPerDay*time.Second + p.VotingPeriod)
	if minimum := opened.Add(p.VotingPeriod - tolerance); minimum.After(t) {
		t = minimum
	}
	if prevApproved != nil {
		if catchup := prevApproved.Add(p.MinInterval); catchup.After(t) {
			t = catchup
		}
	}
	return t.UTC()
}
