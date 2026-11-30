package types

// Attribute events: type = the catalogue name in snake_case without the
// Event prefix, snake_case attribute keys (DV2.R224, D-217). Stage 1 emits
// only the two below; access events come from the access library.
const (
	// EventTypeParamsUpdated is EventParamsUpdated.
	EventTypeParamsUpdated = "params_updated"
	// EventTypeEmissionSettingsUpdated is EventEmissionSettingsUpdated.
	EventTypeEmissionSettingsUpdated = "emission_settings_updated"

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
)
