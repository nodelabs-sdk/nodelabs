package types

import (
	"fmt"
	"time"
)

// Optional times. A time on a distribution, a round or a challenge that is
// not set until something happens (next_tally_time, the challenge period
// ends, finalized_time, closed_time, approved_time, reset_time,
// reviewed_time, resolved_time) is a *time.Time: nil while unset, stored as
// nothing and returned as null. The zero time is never used for it, so
// there is one way to say a time is unset; genesis and the invariants
// refuse a zero one.

// TimeRef returns a new optional time holding t in UTC.
func TimeRef(t time.Time) *time.Time {
	u := t.UTC()
	return &u
}

// TimeBefore reports whether both times are set and a is before b. A caller
// that needs a time to be set checks it is not nil first.
func TimeBefore(a, b *time.Time) bool {
	return a != nil && b != nil && a.Before(*b)
}

// TimesEqual reports whether a and b are both unset, or both set to the
// same instant.
func TimesEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// checkOptionalTimes fails on an optional time set to the zero time, naming
// the field; unset times are left as nil.
func checkOptionalTimes(times ...namedTime) error {
	for _, t := range times {
		if t.t != nil && t.t.IsZero() {
			return fmt.Errorf("%s is the zero time: a time that is not set is left out", t.name)
		}
	}
	return nil
}

type namedTime struct {
	name string
	t    *time.Time
}

// ValidateTimes checks the distribution's optional times: none is the zero
// time.
func (d Distribution) ValidateTimes() error {
	return checkOptionalTimes(
		namedTime{"next_tally_time", d.NextTallyTime},
		namedTime{"challenge_period_end_time", d.ChallengePeriodEndTime},
		namedTime{"min_challenge_period_end_time", d.MinChallengePeriodEndTime},
		namedTime{"finalized_time", d.FinalizedTime},
		namedTime{"closed_time", d.ClosedTime},
	)
}

// ValidateTimes checks the round record's optional times: none is the zero
// time.
func (r DistributionRound) ValidateTimes() error {
	return checkOptionalTimes(
		namedTime{"approved_time", r.ApprovedTime},
		namedTime{"reset_time", r.ResetTime},
	)
}

// ValidateTimes checks the challenge's optional times: none is the zero
// time.
func (c Challenge) ValidateTimes() error {
	return checkOptionalTimes(
		namedTime{"reviewed_time", c.ReviewedTime},
		namedTime{"resolved_time", c.ResolvedTime},
	)
}
