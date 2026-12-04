package types

const (
	EventTypeCreateLicenseType  = "create_license_type"
	EventTypeUpdateLicenseType  = "update_license_type"
	EventTypeIssueLicenses      = "issue_licenses"
	EventTypeRevokeLicenses     = "revoke_licenses"
	EventTypeUpdateVoteSettings = "update_vote_settings"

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

	AttributeKeyMaxWeightPerHolder    = "max_weight_per_holder"
	AttributeKeyTotalCappedVoteWeight = "total_capped_vote_weight"
)
