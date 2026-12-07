package types

// Attribute events: type = the catalogue name in snake_case without the
// Event prefix, with snake_case attribute keys. Days are YYYY-MM-DD dates
// and times RFC 3339 in UTC. Every state change emits an event, whatever its
// source (D-79); events from the start of a block have no transaction.
// Access events come from the access library.
const (
	// EventTypeParamsUpdated is EventParamsUpdated.
	EventTypeParamsUpdated = "params_updated"
	// EventTypeTrustedMembersChanged is EventTrustedMembersChanged: members
	// added or removed, with the signer.
	EventTypeTrustedMembersChanged = "trusted_members_changed"
	// EventTypeDistributionTypeAdded is EventDistributionTypeAdded: the
	// module first sees a type defined in code and writes its state record,
	// after genesis or at the first block after a start.
	EventTypeDistributionTypeAdded = "distribution_type_added"
	// EventTypeAlgorithmVersionRegistered is EventAlgorithmVersionRegistered.
	EventTypeAlgorithmVersionRegistered = "algorithm_version_registered"
	// EventTypeSnapshotRecorded is EventSnapshotRecorded, a block-level event.
	EventTypeSnapshotRecorded = "snapshot_recorded"
	// EventTypeDistributionCreated is EventDistributionCreated, a block-level
	// event: a new distribution, WAITING at round 0, with its allocation.
	EventTypeDistributionCreated = "distribution_created"
	// EventTypeDistributionOpened is EventDistributionOpened, a block-level
	// event: voting opened, with the new round and approve_after.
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
	// the groups and thresholds used, the votes counted and skipped, and the
	// outcome.
	EventTypeTallyRun = "tally_run"
	// EventTypeDistributionApproved is EventDistributionApproved, a
	// block-level event: the approved root with its summary values and its
	// totals per group, the eligible totals, the number of roots, the top
	// roots (the rest summed), the trusted set and who of it voted for the
	// root, and the end of the challenge window (D-81).
	EventTypeDistributionApproved = "distribution_approved"
	// EventTypeVotingAgentAuthorized is EventVotingAgentAuthorized.
	EventTypeVotingAgentAuthorized = "voting_agent_authorized"
	// EventTypeVotingAgentRevoked is EventVotingAgentRevoked.
	EventTypeVotingAgentRevoked = "voting_agent_revoked"

	// AttributeKeySigner is the message signer.
	AttributeKeySigner = "signer"
	// AttributeKeyParameter, AttributeKeyOldValue and AttributeKeyNewValue
	// are repeated once per changed parameter, in that order. A parameter is
	// named by its full path, for example approval.voting_period.
	AttributeKeyParameter = "parameter"
	AttributeKeyOldValue  = "old_value"
	AttributeKeyNewValue  = "new_value"
	// AttributeKeyID is a distribution type's id, on distribution_type_added.
	AttributeKeyID = "id"
	// AttributeKeyStartDay and AttributeKeyEndDay are a type's first date
	// and its last date, empty when it has none.
	AttributeKeyStartDay = "start_day"
	AttributeKeyEndDay   = "end_day"
	// AttributeKeyAdded and AttributeKeyRemoved are the trusted members
	// added and removed, separated by commas.
	AttributeKeyAdded   = "added"
	AttributeKeyRemoved = "removed"
	// AttributeKeyDistributionType is a distribution type's id.
	AttributeKeyDistributionType = "distribution_type"
	// AttributeKeyVersion, AttributeKeyActivationDay, AttributeKeyPrecision
	// and AttributeKeyReleaseHash (hex) describe an algorithm version.
	AttributeKeyVersion       = "version"
	AttributeKeyActivationDay = "activation_day"
	AttributeKeyPrecision     = "precision"
	AttributeKeyReleaseHash   = "release_hash"
	// AttributeKeyDay is a date.
	AttributeKeyDay = "day"
	// AttributeKeySnapshotHeight and AttributeKeySnapshotTime are a
	// snapshot's height and time.
	AttributeKeySnapshotHeight = "snapshot_height"
	AttributeKeySnapshotTime   = "snapshot_time"
	// AttributeKeyRound, AttributeKeyStatus, AttributeKeyApproveAfter and
	// AttributeKeyAllocation describe a distribution. Every event about a
	// distribution carries its type, day and round.
	AttributeKeyRound        = "round"
	AttributeKeyStatus       = "status"
	AttributeKeyApproveAfter = "approve_after"
	AttributeKeyAllocation   = "allocation"
	// AttributeKeyOperator, AttributeKeyAgent and AttributeKeyNode are
	// addresses: the principal a vote or grant is for, the node that sent a
	// vote, and the node a grant names.
	AttributeKeyOperator = "operator"
	AttributeKeyAgent    = "agent"
	AttributeKeyNode     = "node"
	// AttributeKeyGrantID is a voting-agent grant's id.
	AttributeKeyGrantID = "grant_id"
	// AttributeKeyRoot and AttributeKeyPreviousRoot are roots in hex. The
	// previous root is empty on an operator's first vote in a distribution.
	AttributeKeyRoot         = "root"
	AttributeKeyPreviousRoot = "previous_root"
	// AttributeKeyAlgorithmVersion is the version a vote states.
	AttributeKeyAlgorithmVersion = "algorithm_version"
	// AttributeKeyImplementationID and AttributeKeyImplementationVersion are
	// a vote's implementation: its id, and major.minor.patch.
	AttributeKeyImplementationID      = "implementation_id"
	AttributeKeyImplementationVersion = "implementation_version"
	// AttributeKeyVoteSnapshotHeight is the snapshot height a vote states;
	// AttributeKeySnapshotHeight is the recorded one.
	AttributeKeyVoteSnapshotHeight = "vote_snapshot_height"

	// Tally and approval attributes. A group's setting is its threshold
	// when enabled, "disabled" otherwise. Eligible totals are whole numbers.
	AttributeKeyApproved               = "approved"
	AttributeKeyGroupsValid            = "groups_valid"
	AttributeKeyLicenseGroup           = "license_group"
	AttributeKeyValidatorGroup         = "validator_group"
	AttributeKeyTrustedGroup           = "trusted_group"
	AttributeKeyStakeholderGroup       = "stakeholder_group"
	AttributeKeyEligibleLicenseUnits   = "eligible_license_units"
	AttributeKeyEligibleValidatorPower = "eligible_validator_power"
	AttributeKeyEligibleTrusted        = "eligible_trusted"
	AttributeKeyEligibleStake          = "eligible_stake"
	AttributeKeyRoots                  = "roots"
	AttributeKeyVotesCounted           = "votes_counted"
	AttributeKeyVotesSkipped           = "votes_skipped"
	AttributeKeyTopRoots               = "top_roots"
	AttributeKeyOtherRoots             = "other_roots"
	AttributeKeyNextTally              = "next_tally"
	AttributeKeySummaryRoot            = "summary_root"
	AttributeKeyRewardsRoot            = "rewards_root"
	AttributeKeyTotalAmount            = "total_amount"
	AttributeKeyRewardCount            = "reward_count"
	AttributeKeyRootTotals             = "root_totals"
	AttributeKeyTrustedSet             = "trusted_set"
	AttributeKeyTrustedVoted           = "trusted_voted"
	AttributeKeyChallengeEndsAt        = "challenge_ends_at"
)
