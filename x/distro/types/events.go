package types

// Attribute events: type = the catalogue name in snake_case without the
// Event prefix, with snake_case attribute keys, each event's attributes in a
// fixed order and every one always there, empty when it has no value. Days
// are YYYY-MM-DD dates, times RFC 3339 in UTC, roots lowercase hex and coins
// the amount followed by the denomination. Every state change emits an
// event, whatever its source (D-79), except pruning, the use counters and a
// software upgrade or genesis: what those set is read by query afterwards.
// Events from the start or end of a block have no transaction. Access
// events come from the access library. An event that changes a
// distribution's status carries the new one, as status, under its full
// name, right after round.
//
// The two use counters, an agent's vote allowance (VoteCounters) and an
// operator's daily voting-agent changes (AgentChangeCounters), have no event of
// their own: the Technical reference's catalogue lists none. The vote
// allowance is read by query (vote-allowance); the change counter has no
// query. Both are implied by the events of the messages that use them: each
// recorded vote (EventTypeVoteRecorded) used one allowance, and each zero-fee
// authorization or revocation (EventTypeVotingAgentAuthorized,
// EventTypeVotingAgentRevoked) one change; a paid one uses none.
// The one silent case: a zero-fee message that passes admission and then
// fails in its handler keeps the use admission counted, with no event.
const (
	// EventTypeParamsUpdated is EventParamsUpdated: only the signer, on
	// every MsgUpdateParams that succeeds, even one that changes no value.
	// It lists no values: the Params query gives them.
	EventTypeParamsUpdated = "params_updated"
	// EventTypeTrustedOperatorAdded is EventTrustedOperatorAdded: one per
	// operator a MsgAddTrustedOperators adds, in the message's order, with
	// the operator and the signer.
	EventTypeTrustedOperatorAdded = "trusted_operator_added"
	// EventTypeTrustedOperatorRemoved is EventTrustedOperatorRemoved: one per
	// operator a MsgRemoveTrustedOperators removes, in the message's order,
	// with the operator and the signer.
	EventTypeTrustedOperatorRemoved = "trusted_operator_removed"
	// EventTypeSnapshotRecorded is EventSnapshotRecorded, a block-level
	// event: a date's snapshot, the previous block's height, is written.
	EventTypeSnapshotRecorded = "snapshot_recorded"
	// EventTypeDistributionCreated is EventDistributionCreated, a block-level
	// event: a new distribution, WAITING at round 0. No limit is read or
	// stored when a distribution is created (D-148).
	EventTypeDistributionCreated = "distribution_created"
	// EventTypeDistributionOpened is EventDistributionOpened, a block-level
	// event: voting opened, with the new round, status VOTING and
	// next_tally_time.
	EventTypeDistributionOpened = "distribution_opened"
	// EventTypeVoteRecorded is EventVoteRecorded: a vote is stored, the
	// operator's first in the round or one replacing its earlier vote for
	// another root, with the distribution's type, date and round, the
	// operator, the agent and the root, and nothing else. A vote stating a
	// snapshot height other than the recorded one is stored with the same
	// event; its root can never be approved (D-5), and
	// distro_vote_snapshot_mismatch counts it.
	EventTypeVoteRecorded = "vote_recorded"
	// EventTypeDistributionTallied is EventDistributionTallied, a
	// block-level event at every tally, whether or not it approved: approved,
	// approved_root (empty when none was), blocked_root, blocked_reasons and
	// next_tally_time (empty when a root was approved). The tally's counts,
	// weights and thresholds are read with the Tally and RootTallies queries
	// at the event's height.
	EventTypeDistributionTallied = "distribution_tallied"
	// EventTypeDistributionApproved is EventDistributionApproved, a
	// block-level event after the approving tally's distribution_tallied:
	// status APPROVED, the approved root, summary_root and rewards_root, the
	// reward count and total (a coin) and the end of the challenge period
	// (D-81). The tally's numbers are read with the Tally and RootTallies
	// queries, and who voted for the root with VoteSummary.
	EventTypeDistributionApproved = "distribution_approved"
	// EventTypeDistributionFinalized is EventDistributionFinalized, a
	// block-level event: an APPROVED date is finalized and its claims open,
	// with status FINALIZED and its reward count and total (a coin).
	EventTypeDistributionFinalized = "distribution_finalized"
	// EventTypeDistributionClosed is EventDistributionClosed, a block-level
	// event: a date is CLOSED, its closing checks having passed (Technical
	// reference 8.7), with status CLOSED, reward_count, reward_total,
	// claimed_reward_count and claimed_reward_total, both totals coins. A
	// date with nothing to pay (reward_count 0) closes in the block that
	// finalizes it, with counts 0 and totals of 0; any other at the end of
	// the block whose claims paid its last reward (D-67, D-222).
	EventTypeDistributionClosed = "distribution_closed"
	// EventTypeClosingBlocked is EventClosingBlocked, a block-level event:
	// every reward of a date is claimed, or it has none, but a closing check
	// failed (Technical reference 8.7). The date stays FINALIZED and keeps
	// its claim chunks; it is not tried again, since only an upgrade could
	// correct the cause (Keeper.CloseDistribution). reasons lists every
	// check that failed, separated by commas (the Closing* reasons), then
	// reward_count, reward_total, claimed_reward_count and
	// claimed_reward_total, both totals coins; a value that could not be
	// read (no summary, no claims record) is empty, never 0.
	EventTypeClosingBlocked = "closing_blocked"
	// EventTypeRewardClaimed is EventRewardClaimed: one per leaf a claim
	// pays, with the distribution's type and date, the index, recipient,
	// reward type, amount (a coin of the reward denomination, such as
	// 7770000000000000000acoin), attributes (AttributeText) and claimer. It
	// is the one event about a distribution without its round: a reward
	// belongs to the distribution, and the round cannot change once rewards
	// can be claimed. An item a claim skips (its reasons named in skip)
	// emits nothing (D-180).
	EventTypeRewardClaimed = "reward_claimed"
	// EventTypeFinalizationBlocked is EventFinalizationBlocked, a
	// block-level event: an APPROVED date otherwise due to finalize fails a
	// check made at finalization (Technical reference 8.5; Error reference
	// 4). It always has the same fields: reasons, the checks that failed,
	// separated by commas, each once, in the order of the checks, the
	// network's own summary-check reasons in place among them (the Blocked*
	// reasons and the network's); root, the round's approved root;
	// summary_root, rewards_root, reward_count and reward_total (a coin),
	// the last two empty when the date has no summary. What explains each
	// reason is in the node's log (distribution blocked) and the
	// FinalizationPreview query. It is emitted once: the date's
	// finalization_blocked flag records that it was (P-13). The date stays
	// APPROVED and is checked again in later blocks (D-150).
	EventTypeFinalizationBlocked = "finalization_blocked"
	// EventTypeChallengePeriodExtended is EventChallengePeriodExtended: an
	// APPROVED date's challenge period end moved later (D-50 to D-52), to
	// challenge_period_end_time. cause is extension, rejection, close or
	// resume; challenge_id is the ruled challenge, or empty for an extension
	// or a resume; with the signer. Not emitted when nothing moved: a
	// rejection or close on a date not yet APPROVED, or one that left at
	// least the least time already. A change to
	// finalization.challenge_period never moves a stored end and emits
	// nothing.
	EventTypeChallengePeriodExtended = "challenge_period_extended"
	// EventTypeChallengeFiled is EventChallengeFiled: the challenge id, the
	// distribution, the challenger, the bond taken into the bond account,
	// distro_bonds, and the challenge's own summary. Evidence given at
	// filing has its own challenge_evidence_added.
	EventTypeChallengeFiled = "challenge_filed"
	// EventTypeChallengeEvidenceAdded is EventChallengeEvidenceAdded: the
	// challenge id, the challenger, evidence_index, the entry's position in
	// the challenge's evidence (0 for the first, whether given at filing or
	// added later), and the entry's evidence_summary and evidence_uri (empty
	// when it has no link). Filing with evidence emits it with index 0,
	// after challenge_filed and the challenger's challenge_supported.
	EventTypeChallengeEvidenceAdded = "challenge_evidence_added"
	// EventTypeChallengeSupported is EventChallengeSupported: the challenge
	// id and the supporter, with no weights (D-223). Filing emits it for the
	// challenger's support, after challenge_filed (D-224).
	EventTypeChallengeSupported = "challenge_supported"
	// EventTypeChallengeSupportWithdrawn is EventChallengeSupportWithdrawn:
	// the challenge id and the supporter whose support was deleted (D-225).
	EventTypeChallengeSupportWithdrawn = "challenge_support_withdrawn"
	// EventTypeChallengeUnderReview is EventChallengeUnderReview: the
	// challenge id and the signer.
	EventTypeChallengeUnderReview = "challenge_under_review"
	// EventTypeChallengeUpheld is EventChallengeUpheld: the challenge id,
	// its distribution and round, the signer and returned_amount, the whole
	// bond, then the ruling's resolution_summary and resolution_uri, each
	// empty when the ruling gives none. Emitted for every uphold, even one
	// that made nothing stale; each distribution made stale has its own
	// distribution_marked_stale.
	EventTypeChallengeUpheld = "challenge_upheld"
	// EventTypeChallengeRejected is EventChallengeRejected: the challenge id,
	// its distribution and round, the signer, slashed_amount,
	// slash_destination (challenges.slashing.destination, empty when nothing
	// was slashed), slash_recipient (challenges.slashing.recipient, when
	// something was slashed to SLASH_DESTINATION_RECIPIENT, else empty) and
	// returned_amount, then resolution_summary and resolution_uri. A
	// rejection that moves an APPROVED date's challenge period end also
	// emits challenge_period_extended, after it.
	EventTypeChallengeRejected = "challenge_rejected"
	// EventTypeChallengeClosed is EventChallengeClosed: the challenge id, its
	// distribution and round, the signer, returned_amount, the whole bond,
	// which a close always returns, then resolution_summary and
	// resolution_uri. A close that moves an APPROVED date's challenge period
	// end also emits challenge_period_extended, after it.
	EventTypeChallengeClosed = "challenge_closed"
	// EventTypeDistributionMarkedStale is EventDistributionMarkedStale,
	// emitted by an uphold once for each distribution it made stale (D-32,
	// D-116), in date order: that distribution's type, date and round,
	// status STALE and challenge_id, the upheld challenge. A distribution already STALE, or
	// WAITING, does not change and emits nothing.
	EventTypeDistributionMarkedStale = "distribution_marked_stale"

	// EventTypeDistributionReset is EventDistributionReset: a STALE date
	// returned to WAITING, with its type, date and round, status WAITING and
	// the signer, and nothing else. round is the round that was reset, which stays its round
	// until voting opens again; that round's record keeps its approved root.
	EventTypeDistributionReset = "distribution_reset"
	// EventTypeDistributionsPaused is EventDistributionsPaused: a type's
	// pause started or moved earlier (D-127), with the type, from_date, the
	// first date paused (empty for every date), and the signer. A pause
	// whose dates are already paused changes nothing and emits nothing.
	EventTypeDistributionsPaused = "distributions_paused"
	// EventTypeDistributionsResumed is EventDistributionsResumed: a paused
	// type's dates were released, with the type, through_date, the last
	// date released (empty when resume_all), resume_all, true when the
	// type's pause ended, and the signer. The times a resume moved are read
	// from the distributions; each APPROVED date whose challenge period end
	// moved also gets challenge_period_extended with cause resume.
	EventTypeDistributionsResumed = "distributions_resumed"
	// EventTypeVotingAgentAuthorized is EventVotingAgentAuthorized: the
	// operator and the agent.
	EventTypeVotingAgentAuthorized = "voting_agent_authorized"
	// EventTypeVotingAgentRevoked is EventVotingAgentRevoked: the operator
	// and the agent. The voting agent is deleted.
	EventTypeVotingAgentRevoked = "voting_agent_revoked"

	// AttributeKeySigner is the message signer.
	AttributeKeySigner = "signer"
	// AttributeKeyDistributionType is a distribution type's id.
	AttributeKeyDistributionType = "distribution_type"
	// AttributeKeyDate is a date, as YYYY-MM-DD text.
	AttributeKeyDate = "date"
	// AttributeKeySnapshotHeight is a snapshot's height.
	AttributeKeySnapshotHeight = "snapshot_height"
	// AttributeKeyRound, AttributeKeyStatus and AttributeKeyNextTallyTime
	// describe a distribution. Every event about a distribution carries its
	// type, date and round; one that changes its status, the new status
	// under its full name.
	AttributeKeyRound         = "round"
	AttributeKeyStatus        = "status"
	AttributeKeyNextTallyTime = "next_tally_time"
	// AttributeKeyApprovedRoot, AttributeKeyBlockedRoot and
	// AttributeKeyBlockedReasons are on distribution_tallied: the approved
	// root in hex (empty for none), the root that met every enabled group's threshold but was
	// not approved, in hex (empty for none), and every reason, separated by
	// commas: the module's own (the Tally* reasons) and those the network's
	// summary check gave, or invalid_voter_groups.
	AttributeKeyApprovedRoot   = "approved_root"
	AttributeKeyBlockedRoot    = "blocked_root"
	AttributeKeyBlockedReasons = "blocked_reasons"
	// AttributeKeyOperator and AttributeKeyAgent are addresses: the operator
	// a vote or voting agent is for, or the trusted operator added or
	// removed, and the agent that sent the vote or that was authorized or
	// revoked.
	AttributeKeyOperator = "operator"
	AttributeKeyAgent    = "agent"
	// AttributeKeyRoot is a root in hex.
	AttributeKeyRoot = "root"

	// Approval, finalization and closing attributes. AttributeKeyRewardTotal
	// is a coin: the summary's reward_total, then its reward_denom.
	AttributeKeyApproved           = "approved"
	AttributeKeySummaryRoot        = "summary_root"
	AttributeKeyRewardsRoot        = "rewards_root"
	AttributeKeyRewardTotal        = "reward_total"
	AttributeKeyRewardCount        = "reward_count"
	AttributeKeyChallengePeriodEnd = "challenge_period_end_time"

	// AttributeKeyReasons is why finalization is blocked, on
	// finalization_blocked, and why closing is, on closing_blocked: a list
	// separated by commas.
	AttributeKeyReasons = "reasons"
	// Claim attributes (7.8). AttributeKeyAmount is a coin: the amount in
	// base units, then the reward denomination. AttributeKeyAttributes is
	// the reward's attributes (AttributeText).
	AttributeKeyIndex      = "index"
	AttributeKeyRecipient  = "recipient"
	AttributeKeyRewardType = "reward_type"
	AttributeKeyAmount     = "amount"
	AttributeKeyAttributes = "attributes"
	AttributeKeyClaimer    = "claimer"
	// AttributeKeyClaimedRewardCount and AttributeKeyClaimedRewardTotal are
	// a distribution's claimed_reward_count and claimed_reward_total, from
	// its claims record, the total a coin.
	AttributeKeyClaimedRewardCount = "claimed_reward_count"
	AttributeKeyClaimedRewardTotal = "claimed_reward_total"
	// AttributeKeyCause is what moved a challenge period's end, on
	// challenge_period_extended: one of the Cause values below.
	AttributeKeyCause = "cause"

	// Challenge attributes. Amounts are coins. AttributeKeySummary is the
	// challenge's own summary; AttributeKeyEvidenceIndex an evidence entry's
	// position in its challenge's evidence, counted from 0, with its
	// AttributeKeyEvidenceSummary and AttributeKeyEvidenceURI; and
	// AttributeKeyResolutionSummary and AttributeKeyResolutionURI a ruling's
	// explanation, each empty when not given.
	AttributeKeyChallengeID       = "challenge_id"
	AttributeKeyChallenger        = "challenger"
	AttributeKeyBond              = "bond"
	AttributeKeySummary           = "summary"
	AttributeKeyEvidenceIndex     = "evidence_index"
	AttributeKeyEvidenceSummary   = "evidence_summary"
	AttributeKeyEvidenceURI       = "evidence_uri"
	AttributeKeyResolutionSummary = "resolution_summary"
	AttributeKeyResolutionURI     = "resolution_uri"
	AttributeKeySupporter         = "supporter"
	AttributeKeySlashedAmount     = "slashed_amount"
	AttributeKeySlashDestination  = "slash_destination"
	AttributeKeySlashRecipient    = "slash_recipient"
	AttributeKeyReturnedAmount    = "returned_amount"

	// Pause and resume attributes. AttributeKeyFromDate is a pause's first
	// date and AttributeKeyThroughDate a resume's last date released,
	// YYYY-MM-DD, empty for every date as each event says;
	// AttributeKeyResumeAll is whether a resume ended the pause.
	AttributeKeyFromDate    = "from_date"
	AttributeKeyThroughDate = "through_date"
	AttributeKeyResumeAll   = "resume_all"
)

// The causes on EventTypeChallengePeriodExtended.
const (
	CauseExtension = "extension"
	CauseRejection = "rejection"
	CauseClose     = "close"
	// CauseResume: a resume moved a released APPROVED date's end to the
	// latest of now + extensions.resume.min and now +
	// min_challenge_period_remaining; no challenge id (D-38, D-52).
	CauseResume = "resume"
)

// The outcomes of a ruling: the outcome label of the
// distro_challenge_resolved metric. Each ruling's event is named for its
// outcome and has no outcome field.
const (
	OutcomeUpheld   = "upheld"
	OutcomeRejected = "rejected"
	OutcomeClosed   = "closed"
)

// The reasons on EventTypeFinalizationBlocked (Error reference 4), each
// listed once, in the order of the checks, even when two checks give it,
// with the network's own reasons from its summary check in place among them
// (D-198). A reason and an error for the same problem have the same name.
const (
	// BlockedRecordMismatch: the chain's stored records disagree. The date's
	// records contradict its status (a finalized_height above 0, or a date
	// on or before its type's last_finalized_day; Technical reference 6.1);
	// a record the finalize walk needs is missing or wrong (the date's
	// challenge_period_end_time, the date before it, which must be FINALIZED
	// or CLOSED, under its own key, with a finalized_time, or its round's
	// record); one of its challenges is OPEN or UNDER_REVIEW although its
	// open_challenge_count is 0 (D-49); or it already has a claims record or
	// a claim chunk, so finalizing would overwrite what claims paid (D-222).
	BlockedRecordMismatch       = "record_mismatch"
	BlockedApprovedRootMismatch = "approved_root_mismatch"
	// BlockedWrongAlgorithm: the approved summary names an algorithm other
	// than the one the network's code gives for the date, or one it does
	// not define (D-194), as ErrWrongAlgorithm. A defensive check: a node
	// does not start with such a date.
	BlockedWrongAlgorithm     = "wrong_algorithm"
	BlockedAllocationExceeded = "allocation_exceeded"
	// BlockedLimitUnavailable: the network's limit rules failed (D-150), for
	// the date's own allocation, another type's allocation on the date, or
	// the date's allocation, every type together (AllocationForDay, D-165).
	BlockedLimitUnavailable = "limit_unavailable"
	// BlockedSummaryCheckUnavailable: the network's summary check failed
	// (D-150).
	BlockedSummaryCheckUnavailable = "summary_check_unavailable"
	// BlockedDailyAllocationExceeded: the check across every type of the
	// date against its allocation, AllocationForDay (D-165), fails.
	BlockedDailyAllocationExceeded = "daily_allocation_exceeded"
	// BlockedFinalizedTotalOverflow: the module's finalized total with the
	// date's reward_total added would not fit in 256 bits (D-166). It is
	// never wrapped or capped; the log line and FinalizationPreview give the
	// total before the date.
	BlockedFinalizedTotalOverflow = "finalized_total_overflow"
)

// The reasons on EventTypeClosingBlocked (Technical reference 8.7; Error
// reference 4), each listed once, in the order of the six closing checks:
// the status is FINALIZED, it has a claims record, it matches its approved
// root, claimed_reward_count is R, its claim chunks have exactly R bits
// set, and claimed_reward_total is the summary's reward_total. The audit
// keeps its own codes for the faults that share record_mismatch here.
const (
	// ClosingRecordMismatch: the chain's records disagree. The distribution
	// is not FINALIZED, or is stored under another key; it has no claims
	// record; its claimed_reward_count is not R; or its claim chunks do not
	// have exactly R bits set, one for each reward.
	ClosingRecordMismatch = BlockedRecordMismatch
	// ClosingApprovedRootMismatch: it does not match its approved root, all
	// three checks (ApprovedRootMismatch), or its round record cannot be
	// used.
	ClosingApprovedRootMismatch = "approved_root_mismatch"
	// ClosingClaimedTotalMismatch: claimed_reward_total is not the summary's
	// reward_total. The only one that can happen without a fault in the
	// state: the rewards in the approved tree add up to less than its
	// summary's total.
	ClosingClaimedTotalMismatch = "claimed_total_mismatch"
)
