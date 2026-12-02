package types

import (
	"time"
)

// IsFinalized is the one finalized check every rule uses (DV2.R67, D-227):
// status FINALIZED or CLOSED, or finalized_height set. finalized_height is
// set once at finalization and never cleared, so a distribution stays
// protected if either value were ever wrong.
func IsFinalized(d Distribution) bool {
	return d.Status == StatusFinalized || d.Status == StatusClosed || d.FinalizedHeight > 0
}

// StartOfDay returns midnight(day), 00:00:00 UTC at the start of a Unix day.
func StartOfDay(day uint32) time.Time {
	return time.Unix(int64(day)*SecondsPerDay, 0).UTC()
}

// ApproveAfterAtCreation is a new distribution's approve_after (DV2.R130):
// the latest of midnight(day+1) + voting_period_hours, opened +
// voting_period_hours − min_voting_margin_minutes, and, when the previous
// date of the type is already approved, its approved_time +
// catchup_interval_hours. prevApproved is nil when the previous date is not
// approved or does not exist.
func ApproveAfterAtCreation(day uint32, opened time.Time, p Params, prevApproved *time.Time) time.Time {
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
