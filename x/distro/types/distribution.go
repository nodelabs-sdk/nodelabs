package types

import (
	"bytes"
	"strings"
	"time"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// IsFinalized is the one finalized check every rule uses: status FINALIZED
// or CLOSED. Only the status says what state a distribution is in (Technical
// reference 6.1). A distribution whose other records say otherwise is a
// record mismatch (RecordsDisagree), never another way to be finalized.
func IsFinalized(d Distribution) bool {
	return d.Status == StatusFinalized || d.Status == StatusClosed
}

// RecordsDisagree is the check that a distribution's records agree with its
// status (Technical reference 6.1), made before creating, opening,
// approving, finalizing, making stale and resetting a distribution. A
// distribution that is not FINALIZED or CLOSED must have nothing that only
// finalizing writes: a finalized_height of 0, and a date after its type's
// last_finalized_day. It returns the record that does not agree and its
// field, ("distribution", "finalized_height") or ("distribution_type",
// "last_finalized_day"), or two empty strings when they agree. A
// distribution about to be created is checked with an empty Distribution
// of its date. The third rule, that it has no DistributionClaims record,
// needs a read: the keeper makes it after this one (Keeper.statusFault).
func RecordsDisagree(d Distribution, lastFinalizedDay uint32) (record, field string) {
	if IsFinalized(d) {
		return "", ""
	}
	if d.FinalizedHeight != 0 {
		return "distribution", "finalized_height"
	}
	if d.Day <= lastFinalizedDay {
		return "distribution_type", "last_finalized_day"
	}
	return "", ""
}

// HasApprovedRoot reports whether root, summary_root, rewards_root and
// summary are all set, as approval sets them together. Code that reads a
// distribution's summary checks this, or that the summary is not nil, first.
func (d Distribution) HasApprovedRoot() bool {
	return len(d.Root) != 0 && len(d.SummaryRoot) != 0 && len(d.RewardsRoot) != 0 && d.Summary != nil
}

// HasNoApprovedRoot reports whether none of root, summary_root,
// rewards_root and summary is set, as a distribution is before approval and
// after an upheld challenge makes it stale.
func (d Distribution) HasNoApprovedRoot() bool {
	return len(d.Root) == 0 && len(d.SummaryRoot) == 0 && len(d.RewardsRoot) == 0 && d.Summary == nil
}

// ApprovedRootMismatch makes the three checks of a distribution against its
// approved root (Technical reference 3, "Matching the approved root"), the
// one shared check before a date is finalized and before a claim on it is
// paid, and names those that fail, separated by commas, or returns "":
//
//  1. "root": its root is not 32 bytes, or not the approved_root of its
//     current round's record, round;
//  2. "join": SHA-256(0x02 ‖ summary_root ‖ rewards_root) is not its root;
//  3. "candidate_root": voted, the CandidateRoot record of the round's approved
//     root, is missing (nil) or does not match its key; or "summary": its
//     summary is unset, or is not the candidate root's, field by field. The
//     vote that first wrote the record proved that summary against the root
//     with its summary proof, which is not stored; candidate roots are never
//     pruned.
//
// Approval makes the second check on the candidate root itself before copying
// anything from it (CandidateRootMismatch).
func ApprovedRootMismatch(d Distribution, round DistributionRound, voted *CandidateRoot) string {
	var fields []string
	if len(d.Root) != merkle.WordSize || !bytes.Equal(d.Root, round.ApprovedRoot) {
		fields = append(fields, "root")
	}
	if !JoinsTo(d.SummaryRoot, d.RewardsRoot, d.Root) {
		fields = append(fields, "join")
	}
	switch {
	case voted == nil || CandidateRootMismatch(d.DistributionType, d.Day, d.Round, round.ApprovedRoot, *voted) != "":
		fields = append(fields, "candidate_root")
	case d.Summary == nil || !SummaryEqual(*d.Summary, voted.Summary):
		fields = append(fields, "summary")
	}
	return strings.Join(fields, ",")
}

// StartOfDay returns midnight(day), 00:00:00 UTC at the start of a Unix day.
func StartOfDay(day uint32) time.Time {
	return time.Unix(int64(day)*SecondsPerDay, 0).UTC()
}

// IsPaused reports whether a date of a type is paused: the type has a pause
// and the date is on or after its from_day (D-127). Pausing lives only on
// the type; a distribution carries no pause field.
func IsPaused(s DistributionType, day uint32) bool {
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

// ShortName is the status's short name, such as VOTING, which error texts
// use (Technical reference 11).
func (s DistributionStatus) ShortName() string {
	return strings.TrimPrefix(s.String(), "DISTRIBUTION_STATUS_")
}

// ApprovedOrLater reports whether a status is APPROVED, FINALIZED or
// CLOSED: a date with an approved root, whose round record carries an
// approved_time.
func (s DistributionStatus) ApprovedOrLater() bool {
	return s == StatusApproved || s == StatusFinalized || s == StatusClosed
}

// ShortName is the status's short name, such as UNDER_REVIEW, which error
// texts use (Technical reference 11).
func (s ChallengeStatus) ShortName() string {
	return strings.TrimPrefix(s.String(), "CHALLENGE_STATUS_")
}

// ClaimChunksPrunable reports whether a distribution's claim chunks may be
// pruned, when the network turns pruning.claim_chunks on (Technical
// reference 8.6, D-188): it is CLOSED, and its claims record c says that
// claimed_reward_count is R and claimed_reward_total is its summary's
// reward_total. So chunks are never pruned while the distribution has any
// amount left to pay. c may be nil, for a distribution with no claims
// record, which is never prunable.
func ClaimChunksPrunable(d Distribution, c *DistributionClaims) bool {
	return d.Status == StatusClosed && d.Summary != nil && c != nil &&
		c.ClaimedRewardCount == d.Summary.RewardCount &&
		!c.ClaimedRewardTotal.IsNil() && !d.Summary.RewardTotal.IsNil() &&
		c.ClaimedRewardTotal.Equal(d.Summary.RewardTotal)
}

// ClaimsKeyMismatch names the fields of a claims record that are not the
// distribution type and date it is stored under, or returns "".
func ClaimsKeyMismatch(typ string, day uint32, c DistributionClaims) string {
	var fields []string
	if c.DistributionType != typ {
		fields = append(fields, "distribution_type")
	}
	if c.Day != day {
		fields = append(fields, "day")
	}
	return strings.Join(fields, ",")
}

// PruningKeyMismatch names the fields of a pruning record that are not the
// distribution type and date it is stored under, or returns "".
func PruningKeyMismatch(typ string, day uint32, p DistributionPruning) string {
	var fields []string
	if p.DistributionType != typ {
		fields = append(fields, "distribution_type")
	}
	if p.Day != day {
		fields = append(fields, "day")
	}
	return strings.Join(fields, ",")
}

// NewDistributionClaims is a distribution's claims record as finalization
// creates it: nothing claimed.
func NewDistributionClaims(typ string, day uint32) DistributionClaims {
	return DistributionClaims{DistributionType: typ, Day: day, ClaimedRewardTotal: math.ZeroInt()}
}
