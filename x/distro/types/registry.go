package types

import (
	"sort"
	"strings"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

// MaxPrecision is the largest algorithm-version precision.
const MaxPrecision = 18

// Distribution types and reward types are defined in each network's code
// and passed to the keeper when the app is built (D-136, D-137). They are
// never stored and change only in a software upgrade. NewTypeDefinitions
// checks them on their own; the keeper checks them against state after
// genesis and at the first block after each start (CheckTypesAgainstState).

// TypeDefinitions is a network's distribution types, checked, with lookups
// by id. The zero value has no types.
type TypeDefinitions struct {
	list        []DistributionType
	byID        map[string]int
	rewardTypes map[string]rewardTypeRef
}

// rewardTypeRef locates a reward type: its distribution type's index in the
// list and its own index in that type's reward types.
type rewardTypeRef struct{ typeIdx, idx int }

// NewTypeDefinitions checks a network's types (ValidateTypeDefinitions) and
// returns them with their lookups, in id order. The definitions are copied,
// so later changes to the caller's slice change nothing.
func NewTypeDefinitions(defs []DistributionType) (TypeDefinitions, error) {
	if err := ValidateTypeDefinitions(defs); err != nil {
		return TypeDefinitions{}, err
	}
	list := make([]DistributionType, len(defs))
	for i, t := range defs {
		list[i] = cloneDistributionType(t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Id < list[j].Id })
	td := TypeDefinitions{list: list, byID: make(map[string]int, len(list)), rewardTypes: map[string]rewardTypeRef{}}
	for i, t := range list {
		td.byID[t.Id] = i
		for j, rt := range t.RewardTypes {
			td.rewardTypes[rt.Id] = rewardTypeRef{i, j}
		}
	}
	return td, nil
}

// cloneDistributionType deep-copies a definition.
func cloneDistributionType(t DistributionType) DistributionType {
	out := t
	out.RewardTypes = make([]RewardType, len(t.RewardTypes))
	for i, rt := range t.RewardTypes {
		rt.AttributeFields = append([]AttributeField(nil), rt.AttributeFields...)
		out.RewardTypes[i] = rt
	}
	return out
}

// List returns copies of the types, in id order.
func (td TypeDefinitions) List() []DistributionType {
	out := make([]DistributionType, len(td.list))
	for i, t := range td.list {
		out[i] = cloneDistributionType(t)
	}
	return out
}

// Len returns the number of types.
func (td TypeDefinitions) Len() int { return len(td.list) }

// Get returns a copy of a type, and whether it is defined.
func (td TypeDefinitions) Get(id string) (DistributionType, bool) {
	i, ok := td.byID[id]
	if !ok {
		return DistributionType{}, false
	}
	return cloneDistributionType(td.list[i]), true
}

// Has reports whether a type is defined.
func (td TypeDefinitions) Has(id string) bool {
	_, ok := td.byID[id]
	return ok
}

// StartDay returns a type's first date and whether it is defined.
func (td TypeDefinitions) StartDay(id string) (uint32, bool) {
	i, ok := td.byID[id]
	if !ok {
		return 0, false
	}
	return td.list[i].StartDay, true
}

// RewardType returns a copy of a reward type with the id of the distribution
// type it belongs to, and whether it is defined.
func (td TypeDefinitions) RewardType(id string) (RewardType, string, bool) {
	ref, ok := td.rewardTypes[id]
	if !ok {
		return RewardType{}, "", false
	}
	t := td.list[ref.typeIdx]
	rt := t.RewardTypes[ref.idx]
	rt.AttributeFields = append([]AttributeField(nil), rt.AttributeFields...)
	return rt, t.Id, true
}

// RewardTypeUsable reports whether a reward type is defined for a
// distribution type and may appear in its trees for day: day is on or
// before the reward type's last date, if it has one. It reads no state.
func (td TypeDefinitions) RewardTypeUsable(distributionType, rewardType string, day uint32) bool {
	ref, ok := td.rewardTypes[rewardType]
	if !ok {
		return false
	}
	t := td.list[ref.typeIdx]
	if t.Id != distributionType {
		return false
	}
	end := t.RewardTypes[ref.idx].EndDay
	return end == 0 || day <= end
}

// CreatesDistributionFor reports whether a type gets a distribution for day:
// day is on or after its first date and on or before its last date, if it
// has one. A type's last date stops new dates and nothing else.
func CreatesDistributionFor(t DistributionType, day uint32) bool {
	return day >= t.StartDay && (t.EndDay == 0 || day <= t.EndDay)
}

// ValidateTypeDefinitions checks a network's types on their own, the
// start-up rules that need no state (Technical reference 12): at most
// MaxDistributionTypes types; each type id unique and well formed
// ([a-z0-9_]{1,32}); a first date of 1 or later and a last date, when set,
// not before it; a bounded description; at most
// MaxRewardTypesPerDistributionType reward types, each with an id that is
// unique across every type, well formed and starts with its type's id and a
// dot, a bounded description, a last date, when set, not before its type's
// first date, attribute fields whose names are not repeated and whose kinds
// are known, and a supported claim rule. Every error wraps
// ErrInvalidTypeConfig.
func ValidateTypeDefinitions(defs []DistributionType) error {
	if len(defs) > MaxDistributionTypes {
		return ErrInvalidTypeConfig.Wrapf("%d distribution types, more than %d", len(defs), MaxDistributionTypes)
	}
	typeIDs := make(map[string]struct{}, len(defs))
	rewardIDs := map[string]string{}
	for _, t := range defs {
		if err := ValidateDistributionTypeID(t.Id); err != nil {
			return ErrInvalidTypeConfig.Wrap(err.Error())
		}
		if _, dup := typeIDs[t.Id]; dup {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q is defined twice", t.Id)
		}
		typeIDs[t.Id] = struct{}{}
		// last_finalized_day starts at the day before start_day, so
		// start_day is at least 1 (1970-01-02).
		if t.StartDay == 0 {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q start_day must be after 1970-01-01", t.Id)
		}
		if t.EndDay != 0 && t.EndDay < t.StartDay {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q end_day %s is before its start_day %s",
				t.Id, DateFromDay(t.EndDay), DateFromDay(t.StartDay))
		}
		if len(t.Description) > MaxDescriptionBytes {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q description is %d bytes, more than %d", t.Id, len(t.Description), MaxDescriptionBytes)
		}
		if len(t.RewardTypes) > MaxRewardTypesPerDistributionType {
			return ErrInvalidTypeConfig.Wrapf("distribution type %q has %d reward types, more than %d",
				t.Id, len(t.RewardTypes), MaxRewardTypesPerDistributionType)
		}
		for _, rt := range t.RewardTypes {
			if err := validateRewardTypeDefinition(t, rt); err != nil {
				return err
			}
			if other, dup := rewardIDs[rt.Id]; dup {
				return ErrInvalidTypeConfig.Wrapf("reward type %q is defined in %q and %q", rt.Id, other, t.Id)
			}
			rewardIDs[rt.Id] = t.Id
		}
	}
	return nil
}

// validateRewardTypeDefinition checks one reward type of t (D-4).
func validateRewardTypeDefinition(t DistributionType, rt RewardType) error {
	if err := ValidateRewardTypeID(rt.Id); err != nil {
		return ErrInvalidTypeConfig.Wrap(err.Error())
	}
	if prefix := t.Id + "."; !strings.HasPrefix(rt.Id, prefix) || len(rt.Id) == len(prefix) {
		return ErrInvalidTypeConfig.Wrapf("reward type %q does not start with its distribution type's id and a dot, %q", rt.Id, prefix)
	}
	if len(rt.Description) > MaxDescriptionBytes {
		return ErrInvalidTypeConfig.Wrapf("reward type %q description is %d bytes, more than %d", rt.Id, len(rt.Description), MaxDescriptionBytes)
	}
	if rt.EndDay != 0 && rt.EndDay < t.StartDay {
		return ErrInvalidTypeConfig.Wrapf("reward type %q end_day %s is before its distribution type's start_day %s",
			rt.Id, DateFromDay(rt.EndDay), DateFromDay(t.StartDay))
	}
	if len(rt.AttributeFields) > MaxAttributeFields {
		return ErrInvalidTypeConfig.Wrapf("reward type %q has %d attribute fields, more than %d", rt.Id, len(rt.AttributeFields), MaxAttributeFields)
	}
	kinds := map[string]AttributeKind{}
	for _, f := range rt.AttributeFields {
		if f.Name == "" {
			return ErrInvalidTypeConfig.Wrapf("reward type %q has an attribute field with no name", rt.Id)
		}
		if len(f.Name) > MaxNameBytes {
			return ErrInvalidTypeConfig.Wrapf("reward type %q attribute field name is %d bytes, more than %d", rt.Id, len(f.Name), MaxNameBytes)
		}
		if _, dup := kinds[f.Name]; dup {
			return ErrInvalidTypeConfig.Wrapf("reward type %q lists attribute field %q twice", rt.Id, f.Name)
		}
		switch f.Kind {
		case AttributeKind_ATTRIBUTE_KIND_DATE, AttributeKind_ATTRIBUTE_KIND_UINT,
			AttributeKind_ATTRIBUTE_KIND_ADDRESS, AttributeKind_ATTRIBUTE_KIND_BYTES32:
		default:
			return ErrInvalidTypeConfig.Wrapf("reward type %q attribute field %q has kind %s", rt.Id, f.Name, f.Kind)
		}
		kinds[f.Name] = f.Kind
	}
	return validateClaimRule(rt.Id, rt.ClaimRule, kinds)
}

// validateClaimRule checks a claim rule against the reward type's attribute
// fields: NONE, or LICENSE_HOLD naming a license type and a field of kind
// date.
func validateClaimRule(id string, r ClaimRule, kinds map[string]AttributeKind) error {
	switch r.Kind {
	case ClaimRuleKind_CLAIM_RULE_KIND_NONE:
	case ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD:
		if r.LicenseType == "" {
			return ErrInvalidTypeConfig.Wrapf("reward type %q: LICENSE_HOLD needs a license_type", id)
		}
		if len(r.LicenseType) > MaxNameBytes {
			return ErrInvalidTypeConfig.Wrapf("reward type %q: license_type is %d bytes, more than %d", id, len(r.LicenseType), MaxNameBytes)
		}
		if kinds[r.DateField] != AttributeKind_ATTRIBUTE_KIND_DATE {
			return ErrInvalidTypeConfig.Wrapf("reward type %q: date_field %q is not a date attribute field", id, r.DateField)
		}
	default:
		return ErrInvalidTypeConfig.Wrapf("reward type %q: claim rule %s is not supported", id, r.Kind)
	}
	return nil
}

// ValidateAlgorithmVersion checks one version on its own: precision 0-18
// and the bounded text and hash fields.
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
// activation days strictly increase (D-82, D-83).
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
