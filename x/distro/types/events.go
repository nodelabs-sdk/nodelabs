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
	// EventTypeParamsUpdated is EventParamsUpdated.
	EventTypeParamsUpdated = "params_updated"
	// EventTypeTrustedOperatorsChanged is EventTrustedOperatorsChanged:
	// trusted operators added or removed, with the signer (the authority, or the holder of
	// trusted.operators.add or trusted.operators.remove).
	EventTypeTrustedOperatorsChanged = "trusted_operators_changed"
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
	// EventTypeVote is EventVote: a vote is recorded, with the operator's
	// previous root in the same distribution, if any.
	EventTypeVote = "vote"
	// EventTypeSnapshotHeightMismatch is EventSnapshotHeightMismatch: a
	// recorded vote states a snapshot height other than the recorded one, so
	// its root can never be approved (D-5).
	EventTypeSnapshotHeightMismatch = "snapshot_height_mismatch"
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
	// pays, with the distribution's attributes, the index, recipient, reward
	// type, amount (in base units of the reward denomination) and claimer.
	// An item a claim skips (its reasons named in skip) emits nothing
	// (D-180).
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
	// check made at finalization (Technical reference 8.5). reason lists the
	// checks that failed, separated by commas: round_record (its round's
	// record is missing or under the wrong key), approved_root_mismatch (its
	// subtree roots do not join to its round's approved root),
	// algorithm_mismatch (its summary names an algorithm other than the one
	// the network's code gives for the date, or one the code does not
	// define, D-194), allocation_exceeded (its total is over its
	// distribution type's allocation the network's code gives for the date
	// now, D-197), summary_check (the network's summary check gives reasons,
	// D-198; summary_check_reasons lists them, separated by commas),
	// limit_unavailable (the limit rules or the summary check failed, D-150;
	// limit_source, limit_reason and limit_detail say which and why, as on
	// EventLimitUnavailable), scheduled_emission_exceeded (D-165: for the
	// date, the allocations of every type with a distribution that date
	// together, or the reward totals of every APPROVED, FINALIZED or CLOSED
	// distribution that date together, this one included, are over the
	// date's allocation, AllocationForDay; allocations_total and
	// approved_total are the two sums) and schedule_unavailable (the date's
	// allocation, or another type's allocation that date, cannot be read;
	// schedule_reason and schedule_detail say why), and
	// finalized_total_overflow (the module's finalized total with this date's
	// reward_total added would not fit in 256 bits; finalized_total is the
	// total before it). It carries the reward total and, when they were
	// read, distribution_type_allocation and allocation_for_date. It is
	// emitted once: the date's finalization_blocked flag records that it was
	// (P-13). The date stays APPROVED and is checked again in later blocks
	// (D-150).
	EventTypeFinalizationBlocked = "finalization_blocked"
	// EventTypeLimitUnavailable is EventLimitUnavailable, a block-level
	// event: a tally found a root that meets every group but the network's
	// limit rules or summary check failed for it, so it approved nothing and
	// tallies again after approval.tally_interval (D-150). source is
	// limit_rules or summary_check, reason is error or panic, and detail the
	// error's message, or empty for a panic.
	EventTypeLimitUnavailable = "limit_unavailable"
	// EventTypeChallengePeriodExtended is EventChallengePeriodExtended: a
	// least time left was applied to a date and moved its challenge period's
	// end later (D-50 to D-52). On an APPROVED date challenge_period_end_time
	// is the new end. On a date not yet approved the end is not set yet:
	// min_challenge_period_end_time is the new minimum, which approval
	// applies, and challenge_period_end_time is empty. cause is extension,
	// rejection or close; challenge_id is the ruled challenge, or empty for
	// an extension. Not emitted when the time left was already at least the
	// least time: nothing changes. A change to finalization.challenge_period
	// never moves a stored end and emits nothing.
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
	// EventTypeChallengeResolved is EventChallengeResolved: the challenge id,
	// the outcome (upheld, rejected or closed), the signer, the resolution
	// summary and URI (each empty when not given), the slash fraction,
	// slashed_amount as the challenge records it and where it went, the amount
	// returned to the challenger, and min_remaining as applied (empty for an
	// uphold). For an uphold, stale_distributions lists the distributions it
	// made stale as type/date/round, separated by commas, in date order, as
	// distributions_marked_stale does; empty for every other ruling.
	EventTypeChallengeResolved = "challenge_resolved"
	// EventTypeDistributionsMarkedStale is EventDistributionsMarkedStale: an
	// uphold made dates stale (D-32, D-116). distribution_type, date and round
	// are the upheld challenge's date and round, challenge_id the challenge,
	// and stale_distributions each date it made stale as type/date/round,
	// separated by commas, in date order. Not emitted when the uphold made
	// nothing stale (its date was already STALE and no later date was VOTING
	// or APPROVED).
	EventTypeDistributionsMarkedStale = "distributions_marked_stale"
	// EventTypeDistributionReset is EventDistributionReset: a STALE date
	// returned to WAITING. round is the round it ended, which stays its
	// round until it reopens; root is that round's approved root in hex, or
	// empty if it was not approved; with the signer and the reason given.
	EventTypeDistributionReset = "distribution_reset"
	// EventTypeDistributionsPaused is EventDistributionsPaused: a type's
	// pause started or moved earlier (D-127). effective_day is the first date
	// paused, empty for every date; previous_effective_day the pause's date
	// before, empty when the type was not paused (a pause of every date can
	// only stay as it is, which emits nothing). With the signer and reason.
	EventTypeDistributionsPaused = "distributions_paused"
	// EventTypeDistributionsResumed is EventDistributionsResumed: a type's
	// pause was lifted (lifted true, effective_day empty) or moved later to
	// effective_day. released_from and released_to are the first and last
	// dates released, released_from empty for every date before the new one
	// and released_to empty for every date after the old one. extend is the
	// extension asked for; held_until the time released VOTING and APPROVED
	// dates were held to, MAX(extend, extensions.resume.min) from now (D-38,
	// D-52); times_moved each date whose time moved, as
	// date:next_tally_time=time for a VOTING date and
	// date:challenge_period_end_time=time for an APPROVED one, separated by
	// commas. With the signer and reason.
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
	// AttributeKeyParameter, AttributeKeyOldValue and AttributeKeyNewValue
	// are repeated once per changed parameter, in that order. A parameter is
	// named by its full path, for example approval.voting_period.
	AttributeKeyParameter = "parameter"
	AttributeKeyOldValue  = "old_value"
	AttributeKeyNewValue  = "new_value"
	// AttributeKeyID is a distribution type's id, on distribution_type_added
	// and distribution_type_start_moved.
	AttributeKeyID = "id"
	// AttributeKeyStartDate and AttributeKeyEndDate are a type's first date
	// and its last date, empty when it has none. AttributeKeyPreviousStartDate
	// is the first date its record held before a move.
	AttributeKeyStartDate         = "start_date"
	AttributeKeyEndDate           = "end_date"
	AttributeKeyPreviousStartDate = "previous_start_date"
	// AttributeKeyAdded and AttributeKeyRemoved are the trusted operators
	// added and removed, separated by commas.
	AttributeKeyAdded   = "added"
	AttributeKeyRemoved = "removed"
	// AttributeKeyDistributionType is a distribution type's id.
	AttributeKeyDistributionType = "distribution_type"
	// AttributeKeyEffectiveDay is the date a pause or a resume takes effect
	// from; AttributeKeyPreviousEffectiveDay is a pause's date before it.
	// They keep their names until the pause and resume messages are
	// reshaped, which renames them with the messages' effective_day.
	AttributeKeyEffectiveDay         = "effective_day"
	AttributeKeyPreviousEffectiveDay = "previous_effective_day"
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
	// AttributeKeyDetail and AttributeKeySource are a limit failure's detail
	// and which of the network's limit rules and summary check failed, on
	// limit_unavailable; AttributeKeyLimitSource, AttributeKeyLimitReason
	// and AttributeKeyLimitDetail are the same on finalization_blocked,
	// whose reason attribute lists its checks.
	AttributeKeyDetail      = "detail"
	AttributeKeySource      = "source"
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
	// commas (the Tally* reasons), or voter_groups_invalid.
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
	// a vote or voting agent is for, and the agent that sent the vote or
	// that was authorized or revoked.
	AttributeKeyOperator = "operator"
	AttributeKeyAgent    = "agent"
	// AttributeKeyRoot and AttributeKeyPreviousRoot are roots in hex. The
	// previous root is empty on an operator's first vote in a distribution.
	AttributeKeyRoot         = "root"
	AttributeKeyPreviousRoot = "previous_root"
	// AttributeKeyAlgorithm is the number of the algorithm a vote's summary
	// names.
	AttributeKeyAlgorithm = "algorithm"
	// AttributeKeyImplementationID and AttributeKeyImplementationVersion are
	// a vote's implementation: its id, and major.minor.patch.
	AttributeKeyImplementationID      = "implementation_id"
	AttributeKeyImplementationVersion = "implementation_version"
	// AttributeKeyVoteSnapshotHeight is the snapshot height a vote states;
	// AttributeKeySnapshotHeight is the recorded one.
	AttributeKeyVoteSnapshotHeight = "vote_snapshot_height"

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
	// finalization_blocked, and the reason a message gave, on the events of
	// messages that carry one.
	AttributeKeyReason = "reason"
	// Claim attributes (7.8). AttributeKeyAmount is in base units of the
	// reward denomination, AttributeKeyDenom.
	AttributeKeyIndex      = "index"
	AttributeKeyRecipient  = "recipient"
	AttributeKeyRewardType = "reward_type"
	AttributeKeyAmount     = "amount"
	AttributeKeyDenom      = "denom"
	AttributeKeyClaimer    = "claimer"
	// AttributeKeyClaimedRewardCount and AttributeKeyClaimedRewardTotal are
	// a distribution's claimed_reward_count and claimed_reward_total, from
	// its claims record.
	AttributeKeyClaimedRewardCount = "claimed_reward_count"
	AttributeKeyClaimedRewardTotal = "claimed_reward_total"
	// AttributeKeyCause is what moved a challenge period's end, on
	// challenge_period_extended: one of the Cause values below.
	AttributeKeyCause = "cause"
	// AttributeKeyMinChallengePeriodEnd is a date's
	// min_challenge_period_end_time, the least end approval applies.
	AttributeKeyMinChallengePeriodEnd = "min_challenge_period_end_time"
	// AttributeKeyMinRemaining is a least time left, as a duration.
	AttributeKeyMinRemaining = "min_remaining"

	// Challenge attributes. Amounts are coins. AttributeKeyEvidenceIndex is
	// an evidence entry's position in its challenge's evidence, counted from
	// 0.
	AttributeKeyChallengeID        = "challenge_id"
	AttributeKeyChallenger         = "challenger"
	AttributeKeyBond               = "bond"
	AttributeKeyEvidenceIndex      = "evidence_index"
	AttributeKeySupporter          = "supporter"
	AttributeKeyOutcome            = "outcome"
	AttributeKeyResolutionSummary  = "resolution_summary"
	AttributeKeyResolutionURI      = "resolution_uri"
	AttributeKeySlashFraction      = "slash_fraction"
	AttributeKeySlashedAmount      = "slashed_amount"
	AttributeKeySlashDestination   = "slash_destination"
	AttributeKeyAmountReturned     = "amount_returned"
	AttributeKeyStaleDistributions = "stale_distributions"

	// Pause and resume attributes. Dates are YYYY-MM-DD, empty for "every
	// date" as each event says.
	AttributeKeyLifted       = "lifted"
	AttributeKeyReleasedFrom = "released_from"
	AttributeKeyReleasedTo   = "released_to"
	AttributeKeyExtend       = "extend"
	AttributeKeyHeldUntil    = "held_until"
	AttributeKeyTimesMoved   = "times_moved"
)

// The causes on EventTypeChallengePeriodExtended.
const (
	CauseExtension = "extension"
	CauseRejection = "rejection"
	CauseClose     = "close"
	// CauseResume: a resume held a released APPROVED date until now +
	// MAX(extend, extensions.resume.min), given as min_remaining; no
	// challenge id (D-38, D-52).
	CauseResume = "resume"
)

// The outcomes on EventTypeChallengeResolved.
const (
	OutcomeUpheld   = "upheld"
	OutcomeRejected = "rejected"
	OutcomeClosed   = "closed"
)

// The reasons on EventTypeFinalizationBlocked.
const (
	BlockedRoundRecord          = "round_record"
	BlockedApprovedRootMismatch = "approved_root_mismatch"
	// BlockedAlgorithmMismatch: the approved summary names an algorithm
	// other than the one the network's code gives for the date, or one it
	// does not define (D-194). A defensive check: a node does not start with
	// such a date.
	BlockedAlgorithmMismatch  = "algorithm_mismatch"
	BlockedAllocationExceeded = "allocation_exceeded"
	// BlockedSummaryCheck: the network's summary check gives reasons for the
	// approved summary (D-198).
	BlockedSummaryCheck     = "summary_check"
	BlockedLimitUnavailable = "limit_unavailable"
	// BlockedScheduledEmissionExceeded and BlockedScheduleUnavailable are
	// the check across every type of the date against its allocation,
	// AllocationForDay (D-165).
	BlockedScheduledEmissionExceeded = "scheduled_emission_exceeded"
	BlockedScheduleUnavailable       = "schedule_unavailable"
	// BlockedFinalizedTotalOverflow: the module's finalized total with the
	// date's reward_total added would not fit in 256 bits (D-166). It is
	// never wrapped or capped; finalized_total on the event is the total
	// before the date.
	BlockedFinalizedTotalOverflow = "finalized_total_overflow"
	// BlockedRecordMismatch: the date's records contradict its status (a
	// finalized_height above 0, or a date on or before its type's
	// last_finalized_day; Technical reference 6.1), or a record the
	// finalize walk needs is missing or wrong: the date's
	// challenge_period_end_time, or the date before it, which must be
	// FINALIZED or CLOSED, under its own key, with a finalized_time. The
	// event names the record.
	BlockedRecordMismatch = "record_mismatch"
	// BlockedOpenChallengeMismatch: open_challenge_count is 0, but one of
	// the date's challenges is OPEN or UNDER_REVIEW (D-49).
	BlockedOpenChallengeMismatch = "open_challenge_mismatch"
	// BlockedClaimsAlreadyRecorded: the date already has a claims record or
	// claim chunks (Technical reference 8.5), checked when every other check
	// passes. Finalization creates the claims record, so it never
	// overwrites what claims have already paid.
	BlockedClaimsAlreadyRecorded = "claims_already_recorded"
)

// The reasons on EventTypeClosingBlocked, the six closing checks in the
// order of the Technical reference (8.7). The audit gives the same codes for
// the same faults.
const (
	// ClosingNotFinalized: the distribution is not FINALIZED.
	ClosingNotFinalized = "not_finalized"
	// ClosingClaimsRecordMissing: it has no claims record for its type and
	// date.
	ClosingClaimsRecordMissing = "claims_record_missing"
	// ClosingApprovedRootMismatch: it does not match its approved root, all
	// three checks (ApprovedRootMismatch), or its round record cannot be
	// used.
	ClosingApprovedRootMismatch = "approved_root_mismatch"
	// ClosingClaimedCountMismatch: claimed_reward_count is not R.
	ClosingClaimedCountMismatch = "claimed_count_mismatch"
	// ClosingClaimChunksMismatch: its claim chunks do not have exactly R
	// bits set, one for each reward.
	ClosingClaimChunksMismatch = "claim_chunks_mismatch"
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
