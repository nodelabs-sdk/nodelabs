package types

const (
	EventTypeCreateLicenseType  = "create_license_type"
	EventTypeUpdateLicenseType  = "update_license_type"
	EventTypeIssueLicenses      = "issue_licenses"
	EventTypeRevokeLicenses     = "revoke_licenses"
	EventTypeUpdateVoteSettings = "update_vote_settings"
	EventTypePlaceLicenseHold   = "place_license_hold"
	EventTypeReleaseLicenseHold = "release_license_hold"

	AttributeKeyLicenseTypeID = "license_type_id"
	AttributeKeyLicenseID     = "license_id"
	AttributeKeyHolder        = "holder"
	AttributeKeyStatus        = "status"
	AttributeKeyCount         = "count"

	// AttributeKeyFirstLicenseID and AttributeKeyLastLicenseID bound the ids
	// one issue entry was given. Ids within an entry are consecutive, so the
	// pair names every one of them in constant space however large the count.
	AttributeKeyFirstLicenseID = "first_license_id"
	AttributeKeyLastLicenseID  = "last_license_id"

	// Hold attributes. hold_date is the hold's date as YYYY-MM-DD,
	// hold_count the hold's count after the event, height the block height of
	// the event, and releaser the signer of a release.
	AttributeKeyHoldDate  = "hold_date"
	AttributeKeyHoldCount = "hold_count"
	AttributeKeyHeight    = "height"
	AttributeKeyReleaser  = "releaser"

	// AttributeKeyHoldDays is a license type's hold period in days, on
	// create_license_type and on the update_license_type an upgrade handler's
	// SetLicenseTypeHoldDays emits.
	AttributeKeyHoldDays = "hold_days"

	AttributeKeyMaxWeightPerHolder    = "max_weight_per_holder"
	AttributeKeyTotalCappedVoteWeight = "total_capped_vote_weight"
)
