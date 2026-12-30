package types

// Attribute events: type = the catalogue name in snake_case without the
// Event prefix, with snake_case attribute keys. Days are YYYY-MM-DD dates
// and times RFC 3339 in UTC. Every state change emits an event, whatever its
// source (D-79); events from the start of a block have no transaction.
// Access events come from the access library.
//
// The two use counters, an agent's vote allowance (VoteCounters) and an
// operator's daily voting-agent changes (AgentChangeCounters), have no event of
// their own: the Technical reference's catalogue lists none. They are read
// by query (vote-allowance, agent-changes) and implied by the events of the
// messages that use them: each recorded vote (EventTypeVote) used one
// allowance, and each authorization or revocation
// (EventTypeVotingAgentAuthorized, EventTypeVotingAgentRevoked) one change.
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
	// EventTypeDistributionTypeAdded is EventDistributionTypeAdded: the
	// module first sees a type that an algorithm in code lists and writes its
	// type record, after genesis or at the first block after a start, with
	// its first and last dates worked out from the algorithms (D-192).
	EventTypeDistributionTypeAdded = "distribution_type_added"
	// EventTypeDistributionTypeStartMoved is EventDistributionTypeStartMoved,
	// a block-level event: a type with a type record and no distributions
	// has a different first date in code, worked out from the algorithms,
	// and its record moves to it, with the first date it had
	// before: the day after its old last_finalized_day.
	EventTypeDistributionTypeStartMoved = "distribution_type_start_moved"
	// EventTypeSnapshotRecorded is EventSnapshotRecorded, a block-level
	// event: a date's snapshot, the previous block's height, is written.
	EventTypeSnapshotRecorded = "snapshot_recorded"
	// EventTypeSnapshotSeeded is EventSnapshotSeeded: a past date's snapshot
	// is seeded by genesis or by an upgrade handler (SeedSnapshots, D-135).
	EventTypeSnapshotSeeded = "snapshot_seeded"
	// EventTypeSnapshotCorrected is EventSnapshotCorrected, which the
	// Technical reference does not list: an upgrade handler rewrote a date's
	// snapshot height (Keeper.CorrectSnapshot, plan P-10), with the new
	// height and the one it replaced, previous_snapshot_height.
	EventTypeSnapshotCorrected = "snapshot_corrected"
	// EventTypeDistributionCreated is EventDistributionCreated, a block-level
	// event: a new distribution, WAITING at round 0. No limit is read or
	// stored when a distribution is created (D-148).
	EventTypeDistributionCreated = "distribution_created"
	// EventTypeDistributionOpened is EventDistributionOpened, a block-level
	// event: voting opened, with the new round and next_tally_time.
	EventTypeDistributionOpened = "distribution_opened"
	// EventTypeVote is EventVote: a vote is stored, the operator's first in
	// the round or one replacing its earlier vote for another root, with the
	// distribution's type, date and round, the operator, the agent and the
	// root, and nothing else. A vote stating a snapshot height other than
	// the recorded one is stored with the same event; its root can never be
	// approved (D-5), and distro_vote_snapshot_mismatch counts it.
	EventTypeVote = "vote"
	// EventTypeTallyRun is EventTallyRun, a block-level event at every
	// tally: the top roots' totals (the rest summed), the eligible totals,
	// the groups and thresholds used, the votes counted, and the outcome.
	EventTypeTallyRun = "tally_run"
	// EventTypeDistributionApproved is EventDistributionApproved, a
	// block-level event: the approved root with its summary values and its
	// totals per group, the eligible totals, the number of roots, the top
	// roots (the rest summed), the trusted set and who of it voted for the
	// root, the end of the challenge period (D-81), and the limits the
	// approving tally read (allocation, reward_type_limits and the
	// algorithm they were read for; D-148).
	EventTypeDistributionApproved = "distribution_approved"
	// EventTypeDistributionFinalized is EventDistributionFinalized, a
	// block-level event: an APPROVED date is finalized and its claims open,
	// with its reward count and total and the limits it was checked against
	// (D-148).
	EventTypeDistributionFinalized = "distribution_finalized"
	// EventTypeDistributionClosed is EventDistributionClosed, a block-level
	// event: a date is CLOSED, its closing checks having passed (Technical
	// reference 8.7), with its reward count, claimed_reward_count and
	// claimed_reward_total. A date with nothing to pay (reward_count 0)
	// closes in the block that finalizes it; any other at the end of the
	// block whose claims paid its last reward (D-67, D-222).
	EventTypeDistributionClosed = "distribution_closed"
	// EventTypeClosingBlocked is EventClosingBlocked, a block-level event:
	// every reward of a date is claimed, or it has none, but a closing check
	// failed (Technical reference 8.7). The date stays FINALIZED and keeps
	// its claim chunks; it is not tried again, since only an upgrade could
	// correct the cause (Keeper.CloseDistribution). reason lists every check
	// that failed, separated by commas (the Closing* reasons), with
	// claimed_reward_count, reward_count (R), claimed_reward_total and
	// reward_total.
	EventTypeClosingBlocked = "closing_blocked"
	// EventTypeRewardClaimed is EventRewardClaimed: one per leaf a claim
	// pays, with the distribution's type and date, the index, recipient,
	// reward type, amount (a coin of the reward denomination, such as
	// 7770000000000000000acoin) and claimer. It is the one event about a
	// distribution without its round: a reward belongs to the distribution,
	// and the round cannot change once rewards can be claimed. An item a
	// claim skips (its reasons named in skip) emits nothing (D-180).
	EventTypeRewardClaimed = "reward_claimed"
	// EventTypeClaimChunksKept is EventClaimChunksKept (Technical reference
	// 8.6, D-188), a block-level event: a date's claim chunks are kept for
	// good because, read again before they are pruned, the date is not
	// CLOSED with claimed_reward_count equal to R and claimed_reward_total
	// equal to its summary's reward_total. The date leaves
	// ClaimChunksToPrune, so it is not tried again. With the distribution's
	// attributes, its status, claimed_reward_count, reward_count (R),
	// claimed_reward_total and reward_total.
	EventTypeClaimChunksKept = "claim_chunks_kept"
	// EventTypeFinalizationBlocked is EventFinalizationBlocked, a
	// block-level event: an APPROVED date otherwise due to finalize fails a
	// check made at finalization (Technical reference 8.5; Error reference
	// 4). reason lists the checks that failed, separated by commas, each
	// reason once, in the order of the checks: record_mismatch (a record the
	// checks need is missing, wrong or contradicts the date's status: its
	// round's record, the date before it, an open challenge its
	// open_challenge_count does not count, or a claims record or claim chunk
	// it already has; record, key and fields name the record when it is the
	// date's own or the date before it), approved_root_mismatch (its subtree
	// roots do not join to its round's approved root), wrong_algorithm (its
	// summary names an algorithm other than the one the network's code gives
	// for the date, or one the code does not define, D-194),
	// limit_unavailable (the limit rules failed, D-150, for its own
	// allocation, another type's on the date or the date's allocation;
	// limit_source, limit_reason and limit_detail say why for its own
	// allocation, schedule_reason and schedule_detail for the others),
	// allocation_exceeded (its total is over its distribution type's
	// allocation the network's code gives for the date now, D-197),
	// summary_check (the network's summary check gives reasons, D-198;
	// summary_check_reasons lists them, separated by commas),
	// summary_check_unavailable (the network's summary check failed, D-150;
	// limit_source, limit_reason and limit_detail say why),
	// daily_allocation_exceeded (D-165: for the date, the allocations of
	// every type with a distribution that date together, or the reward
	// totals of every APPROVED, FINALIZED or CLOSED distribution that date
	// together, this one included, are over the date's allocation,
	// AllocationForDay; allocations_total and approved_total are the two
	// sums), and finalized_total_overflow (the module's finalized total with
	// this date's reward_total added would not fit in 256 bits;
	// finalized_total is the total before it). It carries the reward total
	// and, when they were read, distribution_type_allocation and
	// allocation_for_date. It is emitted once: the date's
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
	// distribution, the challenger and the bond taken into the bond account,
	// distro_bonds. The summary and evidence are read from the challenge.
	EventTypeChallengeFiled = "challenge_filed"
	// EventTypeChallengeEvidenceAdded is EventChallengeEvidenceAdded: the
	// challenge id, the challenger and evidence_index, the entry's position
	// in the challenge's evidence (0 for the first, whether given at filing
	// or added later). Filing with evidence emits it with index 0, after
	// challenge_filed and the challenger's challenge_supported.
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
	// bond. Emitted for every uphold, even one that made nothing stale; each
	// distribution made stale has its own distribution_marked_stale. The
	// ruling's explanation is stored with the challenge, not in the event.
	EventTypeChallengeUpheld = "challenge_upheld"
	// EventTypeChallengeRejected is EventChallengeRejected: the challenge id,
	// its distribution and round, the signer, slashed_amount,
	// slash_destination (challenges.slashing.destination, empty when nothing
	// was slashed), slash_recipient (challenges.slashing.recipient, when
	// something was slashed to SLASH_DESTINATION_RECIPIENT, else empty) and
	// returned_amount. A rejection that moves an APPROVED date's challenge
	// period end also emits challenge_period_extended, after it.
	EventTypeChallengeRejected = "challenge_rejected"
	// EventTypeChallengeClosed is EventChallengeClosed: the challenge id, its
	// distribution and round, the signer and returned_amount, the whole bond,
	// which a close always returns. A close that moves an APPROVED date's
	// challenge period end also emits challenge_period_extended, after it.
	EventTypeChallengeClosed = "challenge_closed"
	// EventTypeDistributionMarkedStale is EventDistributionMarkedStale,
	// emitted by an uphold once for each distribution it made stale (D-32,
	// D-116), in date order: that distribution's type, date and round, and
	// challenge_id, the upheld challenge. A distribution already STALE, or
	// WAITING, does not change and emits nothing.
	EventTypeDistributionMarkedStale = "distribution_marked_stale"

	// EventTypeDistributionReset is EventDistributionReset: a STALE date
	// returned to WAITING, with its type, date and round and the signer, and
	// nothing else. round is the round that was reset, which stays its round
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
	// EventTypeRecordMismatch is EventRecordMismatch, a block-level event: a
	// tally did not count a vote, or did not approve a root, or a date was
	// not tallied, opened or finalized, because a stored record is missing,
	// does not match the key it is stored under or does not join to its
	// root. The block's walk emits it for a distribution record that does
	// not match the key it is read from, which ends the type's walk in that
	// block, and the finalize pass for a type whose last finalized date is
	// missing or not finalized, which holds the type's next date back. The
	// CheckRecordKeys invariant reports the records under a wrong key, and
	// genesis validation (CheckExportedGenesis) the missing ones.
	EventTypeRecordMismatch = "record_mismatch"
	// EventTypeVotingAgentAuthorized is EventVotingAgentAuthorized: the
	// operator and the agent.
	EventTypeVotingAgentAuthorized = "voting_agent_authorized"
	// EventTypeVotingAgentRevoked is EventVotingAgentRevoked: the operator
	// and the agent. The voting agent is deleted.
	EventTypeVotingAgentRevoked = "voting_agent_revoked"

	// AttributeKeySigner is the message signer.
	AttributeKeySigner = "signer"
	// AttributeKeyID is a distribution type's id, on distribution_type_added
	// and distribution_type_start_moved.
	AttributeKeyID = "id"
	// AttributeKeyStartDate and AttributeKeyEndDate are a type's first date
	// and its last date, empty when it has none. AttributeKeyPreviousStartDate
	// is the first date its record held before a move.
	AttributeKeyStartDate         = "start_date"
	AttributeKeyEndDate           = "end_date"
	AttributeKeyPreviousStartDate = "previous_start_date"
	// AttributeKeyDistributionType is a distribution type's id.
	AttributeKeyDistributionType = "distribution_type"
	// AttributeKeyDate is a date, as YYYY-MM-DD text.
	AttributeKeyDate = "date"
	// AttributeKeySnapshotHeight is a snapshot's height.
	AttributeKeySnapshotHeight = "snapshot_height"
	// AttributeKeyPreviousSnapshotHeight is the height a correction
	// replaced.
	AttributeKeyPreviousSnapshotHeight = "previous_snapshot_height"
	// AttributeKeyRound, AttributeKeyStatus and AttributeKeyNextTallyTime
	// describe a distribution. Every event about a distribution carries its
	// type, date and round.
	AttributeKeyRound         = "round"
	AttributeKeyStatus        = "status"
	AttributeKeyNextTallyTime = "next_tally_time"
	// AttributeKeyDistributionTypeAllocation is a distribution type's
	// allocation for the date, read from the network's code (D-148, D-197).
	AttributeKeyDistributionTypeAllocation = "distribution_type_allocation"
	// AttributeKeyLimitSource, AttributeKeyLimitReason and
	// AttributeKeyLimitDetail are, on finalization_blocked, which of the
	// network's limit rules and summary check failed (LimitSourceRules or
	// LimitSourceSummaryCheck), how (LimitReasonError or LimitReasonPanic)
	// and the error's message.
	AttributeKeyLimitSource = "limit_source"
	AttributeKeyLimitReason = "limit_reason"
	AttributeKeyLimitDetail = "limit_detail"
	// AttributeKeySummaryCheckReasons is the reasons the network's summary
	// check gave, separated by commas, on finalization_blocked when its
	// reason includes summary_check (D-198).
	AttributeKeySummaryCheckReasons = "summary_check_reasons"
	// AttributeKeyAllocationForDate is a date's allocation, every type
	// together (AllocationForDay, D-165); AttributeKeyAllocationsTotal and
	// AttributeKeyApprovedTotal are the sums checked against it at
	// finalization; AttributeKeyScheduleReason and AttributeKeyScheduleDetail
	// say why it, or another type's allocation, could not be read.
	AttributeKeyAllocationForDate = "allocation_for_date"
	AttributeKeyAllocationsTotal  = "allocations_total"
	AttributeKeyApprovedTotal     = "approved_total"
	AttributeKeyScheduleReason    = "schedule_reason"
	AttributeKeyScheduleDetail    = "schedule_detail"
	// AttributeKeyFinalizedTotal is the module's finalized total, on
	// finalization_blocked when the reason includes finalized_total_overflow.
	AttributeKeyFinalizedTotal = "finalized_total"
	// AttributeKeyLimitCheck is on tally_run: empty when the tally read no
	// limits (no root met every group, or the one that did has no usable
	// candidate root), else within, over, summary_check or unavailable, for the
	// root that met every group: the approved root or blocked_root.
	AttributeKeyLimitCheck = "limit_check"
	// AttributeKeyBlockedRoot and AttributeKeyBlockedReasons are on
	// tally_run: the root that met every enabled group's threshold but was
	// not approved, in hex (empty for none), and every reason, separated by
	// commas: the module's own (the Tally* reasons) and those the network's
	// summary check gave, or invalid_voter_groups.
	AttributeKeyBlockedRoot    = "blocked_root"
	AttributeKeyBlockedReasons = "blocked_reasons"
	// AttributeKeyRecord, AttributeKeyKey and AttributeKeyFields describe a
	// record mismatch: the record's kind (vote, candidate_root, round or
	// distribution), the key it is stored under, and the fields that do not
	// match, separated by commas, or "missing" when there is no record under
	// the key. The finalize pass gives "status" for a type's last finalized
	// date that is not FINALIZED or CLOSED.
	AttributeKeyRecord = "record"
	AttributeKeyKey    = "key"
	AttributeKeyFields = "fields"
	// AttributeKeyOperator and AttributeKeyAgent are addresses: the operator
	// a vote or voting agent is for, or the trusted operator added or
	// removed, and the agent that sent the vote or that was authorized or
	// revoked.
	AttributeKeyOperator = "operator"
	AttributeKeyAgent    = "agent"
	// AttributeKeyRoot is a root in hex.
	AttributeKeyRoot = "root"

	// Tally and approval attributes. A group's setting is its threshold
	// when enabled, "disabled" otherwise. Eligible totals are whole numbers.
	AttributeKeyApproved     = "approved"
	AttributeKeyGroupsValid  = "groups_valid"
	AttributeKeyLicenseGroup = "license_group"
	// AttributeKeyLicenseWeights is the license group's weights and cap a
	// tally used (types.LicenseWeightsSetting, D-176).
	AttributeKeyLicenseWeights         = "license_weights"
	AttributeKeyValidatorGroup         = "validator_group"
	AttributeKeyTrustedOperatorGroup   = "trusted_operator_group"
	AttributeKeyStakeholderGroup       = "stakeholder_group"
	AttributeKeyEligibleLicenseWeight  = "eligible_license_weight"
	AttributeKeyEligibleValidatorPower = "eligible_validator_power"
	AttributeKeyTrustedOperatorCount   = "trusted_operator_count"
	AttributeKeyEligibleStake          = "eligible_stake"
	AttributeKeyRoots                  = "roots"
	AttributeKeyVotesCounted           = "votes_counted"
	AttributeKeyTopRoots               = "top_roots"
	AttributeKeyOtherRoots             = "other_roots"
	AttributeKeySummaryRoot            = "summary_root"
	AttributeKeyRewardsRoot            = "rewards_root"
	AttributeKeyRewardTotal            = "reward_total"
	AttributeKeyRewardCount            = "reward_count"
	AttributeKeyRootTotals             = "root_totals"
	AttributeKeyTrustedOperators       = "trusted_operators"
	AttributeKeyTrustedVoters          = "trusted_voters"
	AttributeKeyChallengePeriodEnd     = "challenge_period_end_time"

	// AttributeKeyReason is why finalization is blocked, on
	// finalization_blocked, and why closing is, on closing_blocked.
	AttributeKeyReason = "reason"
	// Claim attributes (7.8). AttributeKeyAmount is a coin: the amount in
	// base units, then the reward denomination.
	AttributeKeyIndex      = "index"
	AttributeKeyRecipient  = "recipient"
	AttributeKeyRewardType = "reward_type"
	AttributeKeyAmount     = "amount"
	AttributeKeyClaimer    = "claimer"
	// AttributeKeyClaimedRewardCount and AttributeKeyClaimedRewardTotal are
	// a distribution's claimed_reward_count and claimed_reward_total, from
	// its claims record.
	AttributeKeyClaimedRewardCount = "claimed_reward_count"
	AttributeKeyClaimedRewardTotal = "claimed_reward_total"
	// AttributeKeyCause is what moved a challenge period's end, on
	// challenge_period_extended: one of the Cause values below.
	AttributeKeyCause = "cause"

	// Challenge attributes. Amounts are coins. AttributeKeyEvidenceIndex is
	// an evidence entry's position in its challenge's evidence, counted from
	// 0.
	AttributeKeyChallengeID      = "challenge_id"
	AttributeKeyChallenger       = "challenger"
	AttributeKeyBond             = "bond"
	AttributeKeyEvidenceIndex    = "evidence_index"
	AttributeKeySupporter        = "supporter"
	AttributeKeySlashedAmount    = "slashed_amount"
	AttributeKeySlashDestination = "slash_destination"
	AttributeKeySlashRecipient   = "slash_recipient"
	AttributeKeyReturnedAmount   = "returned_amount"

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
// listed once, in the order of the checks, even when two checks give it. A
// reason and an error for the same problem have the same name.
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
	// BlockedSummaryCheck: the network's summary check gives reasons for the
	// approved summary (D-198); summary_check_reasons lists them.
	BlockedSummaryCheck = "summary_check"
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
	// never wrapped or capped; finalized_total on the event is the total
	// before the date.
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

// The values of AttributeKeyLimitCheck on EventTypeTallyRun.
const (
	LimitCheckWithin       = "within"
	LimitCheckOver         = "over"
	LimitCheckSummaryCheck = "summary_check"
	LimitCheckUnavailable  = "unavailable"
)
