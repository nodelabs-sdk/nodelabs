package types

const (
	EventTypeCreateLicenseType = "create_license_type"
	EventTypeUpdateLicenseType = "update_license_type"
	EventTypeIssueLicenses     = "issue_licenses"
	EventTypeRevokeLicenses    = "revoke_licenses"
	// EventTypeLicenseTally is emitted in the block a governance proposal is
	// tallied. Gov's own event still reports the combined result.
	EventTypeLicenseTally       = "license_tally"
	EventTypeUpdateVotingParams = "update_voting_params"

	AttributeKeyLicenseTypeID = "license_type_id"
	AttributeKeyLicenseID     = "license_id"
	AttributeKeyHolder        = "holder"
	AttributeKeyStatus        = "status"

	AttributeKeyProposalID     = "proposal_id"
	AttributeKeyOutcome        = "outcome"
	AttributeKeyStakePassed    = "stake_passed"
	AttributeKeyVotedWeight    = "voted_weight"
	AttributeKeyEligibleWeight = "eligible_weight"
	AttributeKeyYes            = "yes"
	AttributeKeyAbstain        = "abstain"
	AttributeKeyNo             = "no"
	AttributeKeyNoWithVeto     = "no_with_veto"
)
