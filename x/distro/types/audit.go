package types

import (
	"fmt"
	"strings"
)

// AuditProblem is one problem the audit found in the module's state
// (Technical reference 13): its code, one of the Audit* codes, and the record
// and what does not agree. Where a tally, finalization or closing gives a
// reason for the same fault, the code is that reason.
type AuditProblem struct {
	Code   string
	Detail string
}

func (p AuditProblem) String() string { return p.Code + ": " + p.Detail }

// The audit's codes (Technical reference 13). Those a tally, finalization or
// closing also gives share their constant's value.
const (
	AuditRecordMismatch                    = BlockedRecordMismatch
	AuditApprovalOrderInvalid              = "approval_order_invalid"
	AuditStaleOrderInvalid                 = "stale_order_invalid"
	AuditRoundRecordMissing                = "round_record_missing"
	AuditRoundMismatch                     = "round_mismatch"
	AuditClaimChunksMismatch               = ClosingClaimChunksMismatch
	AuditClaimedCountMismatch              = ClosingClaimedCountMismatch
	AuditClaimedTotalMismatch              = ClosingClaimedTotalMismatch
	AuditClosingMissed                     = "closing_missed"
	AuditClaimsRecordMissing               = ClosingClaimsRecordMissing
	AuditClaimsAlreadyRecorded             = BlockedClaimsAlreadyRecorded
	AuditPruningMismatch                   = "pruning_mismatch"
	AuditMintedTotalMismatch               = "minted_total_mismatch"
	AuditFinalizedTotalMismatch            = "finalized_total_mismatch"
	AuditApprovedRootMismatch              = BlockedApprovedRootMismatch
	AuditNextTallyTimeMismatch             = "next_tally_time_mismatch"
	AuditMinChallengePeriodEndTimeMismatch = "min_challenge_period_end_time_mismatch"
	AuditTallyMismatch                     = "tally_mismatch"
	AuditVoterGroupsInvalid                = TallyVoterGroupsInvalid
	AuditBondsNotCovered                   = "bonds_not_covered"
	AuditAgentIndexMismatch                = "agent_index_mismatch"
	AuditChallengeStillOpen                = "challenge_still_open"
	AuditFinalizationBlockedMismatch       = "finalization_blocked_mismatch"
	AuditOpenChallengeMismatch             = BlockedOpenChallengeMismatch
	AuditSupporterWithoutChallenge         = "supporter_without_challenge"
)

// AuditErrorProblems is how many problems an upgrade's audit error names.
const AuditErrorProblems = 10

// AuditError is the error an upgrade's audit gives (Technical reference 13):
// ErrRecordMismatch, with how many problems there are and the first
// AuditErrorProblems of them, or nil for none.
func AuditError(problems []AuditProblem) error {
	if len(problems) == 0 {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "the audit found %d problem(s) in the distro module's state", len(problems))
	for i, p := range problems {
		if i == AuditErrorProblems {
			fmt.Fprintf(&b, "; and %d more", len(problems)-AuditErrorProblems)
			break
		}
		sep := "; "
		if i == 0 {
			sep = ": "
		}
		b.WriteString(sep + p.String())
	}
	return ErrRecordMismatch.Wrap(b.String())
}
