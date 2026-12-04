package types

// Attribute events: type = the catalogue name in snake_case without the
// Event prefix, with snake_case attribute keys. Days are YYYY-MM-DD dates
// and times RFC 3339 in UTC. Every state change emits an event, whatever its
// source (D-79); events from the start of a block have no transaction.
// Access events come from the access library.
const (
	// EventTypeParamsUpdated is EventParamsUpdated.
	EventTypeParamsUpdated = "params_updated"
	// EventTypeDistributionTypeRegistered is EventDistributionTypeRegistered.
	EventTypeDistributionTypeRegistered = "distribution_type_registered"
	// EventTypeDistributionTypeUpdated is EventDistributionTypeUpdated.
	EventTypeDistributionTypeUpdated = "distribution_type_updated"
	// EventTypeRewardTypeRegistered is EventRewardTypeRegistered.
	EventTypeRewardTypeRegistered = "reward_type_registered"
	// EventTypeRewardTypeUpdated is EventRewardTypeUpdated.
	EventTypeRewardTypeUpdated = "reward_type_updated"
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
	// EventTypeVotingAgentAuthorized is EventVotingAgentAuthorized.
	EventTypeVotingAgentAuthorized = "voting_agent_authorized"
	// EventTypeVotingAgentRevoked is EventVotingAgentRevoked.
	EventTypeVotingAgentRevoked = "voting_agent_revoked"

	// AttributeKeySigner is the message signer.
	AttributeKeySigner = "signer"
	// AttributeKeySetting, AttributeKeyOldValue and AttributeKeyNewValue are
	// repeated once per changed setting, in that order.
	AttributeKeySetting  = "setting"
	AttributeKeyOldValue = "old_value"
	AttributeKeyNewValue = "new_value"
	// AttributeKeyID is a registry record's id.
	AttributeKeyID = "id"
	// AttributeKeyEnabled is whether a distribution type is enabled, on
	// distribution_type_updated.
	AttributeKeyEnabled = "enabled"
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
)
