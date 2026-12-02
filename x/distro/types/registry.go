package types

import (
	errorsmod "cosmossdk.io/errors"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

// MaxPrecision is the largest algorithm-version precision (DV2.R31 AC3).
const MaxPrecision = 18

// Registry validation shared by the messages and genesis, so a record that
// one path refuses can never enter through the other.

// ValidateDistributionType checks a distribution type on its own: its id
// (DV2.R20 AC2), its description and its limit rules (DV2.R20 AC5). Whether
// the module is configured, whether an algorithm version covers start_day and
// the cross-type check need the rest of the state.
func ValidateDistributionType(t DistributionType) error {
	if err := ValidateDistributionTypeID(t.Id); err != nil {
		return err
	}
	if len(t.Description) > MaxDescriptionBytes {
		return ErrInvalidDistributionType.Wrapf("distribution type %q description is %d bytes, more than %d", t.Id, len(t.Description), MaxDescriptionBytes)
	}
	if err := ValidateLimitRules(t.StartDay, t.LimitRules); err != nil {
		return errorsmod.Wrapf(err, "distribution type %q", t.Id)
	}
	return nil
}

// ValidateRewardType checks a reward type on its own (DV2.R26, DV2.R28).
func ValidateRewardType(rt RewardType) error {
	if err := ValidateRewardTypeID(rt.Id); err != nil {
		return err
	}
	if err := ValidateDistributionTypeID(rt.DistributionType); err != nil {
		return ErrInvalidRewardType.Wrapf("reward type %q: %v", rt.Id, err)
	}
	if len(rt.Description) > MaxDescriptionBytes {
		return ErrInvalidRewardType.Wrapf("reward type %q description is %d bytes, more than %d", rt.Id, len(rt.Description), MaxDescriptionBytes)
	}
	if len(rt.MetadataFields) > MaxMetadataFields {
		return ErrInvalidRewardType.Wrapf("reward type %q has %d metadata fields, more than %d", rt.Id, len(rt.MetadataFields), MaxMetadataFields)
	}
	kinds := map[string]MetadataFieldKind{}
	for _, f := range rt.MetadataFields {
		if f.Name == "" {
			return ErrInvalidRewardType.Wrapf("reward type %q has a metadata field with no name", rt.Id)
		}
		if len(f.Name) > MaxNameBytes {
			return ErrInvalidRewardType.Wrapf("reward type %q field name is %d bytes, more than %d", rt.Id, len(f.Name), MaxNameBytes)
		}
		if _, dup := kinds[f.Name]; dup {
			return ErrInvalidRewardType.Wrapf("reward type %q lists metadata field %q twice", rt.Id, f.Name)
		}
		switch f.Kind {
		case MetadataFieldKind_METADATA_FIELD_KIND_DATE, MetadataFieldKind_METADATA_FIELD_KIND_UINT,
			MetadataFieldKind_METADATA_FIELD_KIND_ADDRESS, MetadataFieldKind_METADATA_FIELD_KIND_BYTES32:
		default:
			return ErrInvalidRewardType.Wrapf("reward type %q field %q has kind %s", rt.Id, f.Name, f.Kind)
		}
		kinds[f.Name] = f.Kind
	}
	return validateClaimRule(rt.Id, rt.ClaimRule, kinds)
}

// validateClaimRule checks a claim rule against the reward type's metadata
// fields: LICENSE_HOLD names a license type and a field of kind date.
func validateClaimRule(id string, r ClaimRule, kinds map[string]MetadataFieldKind) error {
	switch r.Kind {
	case ClaimRuleKind_CLAIM_RULE_KIND_NONE:
	case ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD:
		if r.LicenseType == "" {
			return ErrInvalidRewardType.Wrapf("reward type %q: LICENSE_HOLD needs a license_type", id)
		}
		if len(r.LicenseType) > MaxNameBytes {
			return ErrInvalidRewardType.Wrapf("reward type %q: license_type is %d bytes, more than %d", id, len(r.LicenseType), MaxNameBytes)
		}
		if kinds[r.DateField] != MetadataFieldKind_METADATA_FIELD_KIND_DATE {
			return ErrInvalidRewardType.Wrapf("reward type %q: date_field %q is not a date field", id, r.DateField)
		}
	default:
		return ErrUnknownClaimRule.Wrapf("reward type %q: claim rule %s", id, r.Kind)
	}
	return nil
}

// ValidateAlgorithmVersion checks one version on its own: precision 0-18
// (DV2.R31 AC3) and the bounded text and hash fields.
func ValidateAlgorithmVersion(v AlgorithmVersion) error {
	if v.Precision > MaxPrecision {
		return ErrInvalidPrecision.Wrapf("version %d precision %d outside 0-%d", v.Version, v.Precision, MaxPrecision)
	}
	switch {
	case len(v.ChangeDescription) > MaxDescriptionBytes:
		return sdkerrors.ErrInvalidRequest.Wrapf("version %d change_description is %d bytes, more than %d", v.Version, len(v.ChangeDescription), MaxDescriptionBytes)
	case len(v.ChangeUri) > MaxURIBytes:
		return sdkerrors.ErrInvalidRequest.Wrapf("version %d change_uri is %d bytes, more than %d", v.Version, len(v.ChangeUri), MaxURIBytes)
	case len(v.ChangeHash) > MaxHashBytes:
		return sdkerrors.ErrInvalidRequest.Wrapf("version %d change_hash is %d bytes, more than %d", v.Version, len(v.ChangeHash), MaxHashBytes)
	case len(v.ReleaseHash) > MaxHashBytes:
		return sdkerrors.ErrInvalidRequest.Wrapf("version %d release_hash is %d bytes, more than %d", v.Version, len(v.ReleaseHash), MaxHashBytes)
	case len(v.TestVectorRoots) > MaxTestVectorRoots:
		return sdkerrors.ErrInvalidRequest.Wrapf("version %d has %d test vector roots, more than %d", v.Version, len(v.TestVectorRoots), MaxTestVectorRoots)
	}
	for i, r := range v.TestVectorRoots {
		if len(r) > MaxHashBytes {
			return sdkerrors.ErrInvalidRequest.Wrapf("version %d test vector root %d is %d bytes, more than %d", v.Version, i, len(r), MaxHashBytes)
		}
	}
	return nil
}

// ValidateAlgorithmVersions checks each version and that versions and
// activation days strictly increase (DV2.R31).
func ValidateAlgorithmVersions(vs []AlgorithmVersion) error {
	for i, v := range vs {
		if err := ValidateAlgorithmVersion(v); err != nil {
			return err
		}
		if i > 0 {
			if v.Version <= vs[i-1].Version {
				return ErrAlgorithmVersionExists.Wrapf("version %d is not greater than %d", v.Version, vs[i-1].Version)
			}
			if v.ActivationDay <= vs[i-1].ActivationDay {
				return ErrInvalidActivationDay.Wrapf("version %d activation day %d is not after %d", v.Version, v.ActivationDay, vs[i-1].ActivationDay)
			}
		}
	}
	return nil
}

// ValidatePrecisionFits rejects an algorithm version whose precision exceeds
// base_decimals: every allocation for a day it covers would fail. No message
// can change base_decimals, so this is checked wherever a version enters
// state: genesis and registration by message.
func ValidatePrecisionFits(v AlgorithmVersion, es EmissionSettings) error {
	if v.Precision > es.BaseDecimals {
		return ErrInvalidPrecision.Wrapf("version %d precision %d exceeds base_decimals %d", v.Version, v.Precision, es.BaseDecimals)
	}
	return nil
}

// ToLimitRule converts a rule as a message carries it, with YYYY-MM-DD dates,
// to the stored form. A malformed date is ErrInvalidDate (DV2.R59 AC2). The
// rule itself is not validated here.
func (r LimitRuleInput) ToLimitRule() (LimitRule, error) {
	from, err := DayFromDate(r.FromDay)
	if err != nil {
		return LimitRule{}, errorsmod.Wrap(err, "from_day")
	}
	origin, err := DayFromDate(r.Base.OriginDay)
	if err != nil {
		return LimitRule{}, errorsmod.Wrap(err, "origin_day")
	}
	return LimitRule{
		FromDay: from,
		Base: BaseSchedule{
			OriginDay:        origin,
			CycleAmount:      r.Base.CycleAmount,
			CycleDays:        r.Base.CycleDays,
			DecayNumerator:   r.Base.DecayNumerator,
			DecayDenominator: r.Base.DecayDenominator,
		},
		Shares:           r.Shares,
		RewardTypeLimits: r.RewardTypeLimits,
	}, nil
}
