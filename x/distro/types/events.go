package types

// Attribute events: type = the catalogue name in snake_case without the
// Event prefix, snake_case attribute keys (DV2.R224, D-217). Days are
// YYYY-MM-DD dates and times RFC 3339 in UTC (DV2.R59, DV2.R226). Access
// events come from the access library.
const (
	// EventTypeParamsUpdated is EventParamsUpdated.
	EventTypeParamsUpdated = "params_updated"
	// EventTypeEmissionSettingsUpdated is EventEmissionSettingsUpdated.
	EventTypeEmissionSettingsUpdated = "emission_settings_updated"
	// EventTypeDistributionTypeRegistered is EventDistributionTypeRegistered.
	EventTypeDistributionTypeRegistered = "distribution_type_registered"
	// EventTypeDistributionTypeUpdated is EventDistributionTypeUpdated.
	EventTypeDistributionTypeUpdated = "distribution_type_updated"
	// EventTypeLimitRuleAdded is EventLimitRuleAdded.
	EventTypeLimitRuleAdded = "limit_rule_added"
	// EventTypeRewardTypeRegistered is EventRewardTypeRegistered.
	EventTypeRewardTypeRegistered = "reward_type_registered"
	// EventTypeRewardTypeUpdated is EventRewardTypeUpdated.
	EventTypeRewardTypeUpdated = "reward_type_updated"
	// EventTypeAlgorithmVersionRegistered is EventAlgorithmVersionRegistered.
	EventTypeAlgorithmVersionRegistered = "algorithm_version_registered"
	// EventTypeSnapshotRecorded is EventSnapshotRecorded, a block-level event.
	EventTypeSnapshotRecorded = "snapshot_recorded"
	// EventTypeDistributionCreated is EventDistributionCreated, a block-level
	// event.
	EventTypeDistributionCreated = "distribution_created"

	// AttributeKeySigner is the message signer.
	AttributeKeySigner = "signer"
	// AttributeKeySetting, AttributeKeyOldValue and AttributeKeyNewValue are
	// repeated once per changed setting, in that order.
	AttributeKeySetting  = "setting"
	AttributeKeyOldValue = "old_value"
	AttributeKeyNewValue = "new_value"
	// AttributeKeySupplyCap is the new supply cap, empty when none.
	AttributeKeySupplyCap = "supply_cap"
	// AttributeKeyEmittedBefore is the new emitted_before.
	AttributeKeyEmittedBefore = "emitted_before"
	// AttributeKeyID is a registry record's id.
	AttributeKeyID = "id"
	// AttributeKeyEnabled is whether a distribution type is enabled, on
	// distribution_type_updated.
	AttributeKeyEnabled = "enabled"
	// AttributeKeyDistributionType is a distribution type's id.
	AttributeKeyDistributionType = "distribution_type"
	// AttributeKeyFromDay is a limit rule's first date.
	AttributeKeyFromDay = "from_day"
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
	// AttributeKeyRound, AttributeKeyStatus, AttributeKeyStale,
	// AttributeKeyApproveAfter and AttributeKeyAllocation describe a
	// distribution.
	AttributeKeyRound        = "round"
	AttributeKeyStatus       = "status"
	AttributeKeyStale        = "stale"
	AttributeKeyApproveAfter = "approve_after"
	AttributeKeyAllocation   = "allocation"
)
