package types

import (
	"fmt"
	"sort"
	"strings"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

// Distribution types and reward types are defined in each network's code
// and passed to the keeper when the app is built (D-136, D-137). They are
// never stored and change only in a software upgrade. A distribution type
// has an id, a description and its first and last dates. Its reward types
// are defined per algorithm version (FB-6): each version the network's code
// defines lists, for each distribution type, the reward types with their
// attribute fields and claim rules. A vote is checked against the list of
// the version active for its date; a claim uses the definitions of the
// version stored with its distribution's approved summary. Nothing about
// them is recorded in state.
//
// NewTypeDefinitions checks them on their own; the keeper checks the
// distribution types against state after genesis and at the first block
// after each start (CheckTypesAgainstState). A version the code does not
// define fails the registration, votes and claims that need it, and never
// stops a node.

// AlgorithmVersionDefinition is one algorithm version's reward types as a
// network's code defines them (FB-6): for each distribution type it names,
// the reward types with their attribute fields and claim rules. A reward
// type's id and description are the same in every version that lists it; a
// later version may give it other fields or another claim rule, add reward
// types and leave some out. A version's definitions must never change once
// it is registered on a chain: a change takes a new version number
// (AlgorithmVersionFingerprint, which a network pins in its tests).
type AlgorithmVersionDefinition struct {
	// Version is the algorithm version number, at least 1.
	Version uint32
	// DistributionTypes are the version's reward types of each distribution
	// type, each type listed at most once. A type not listed has no reward
	// types in the version.
	DistributionTypes []VersionRewardTypes
}

// VersionRewardTypes is one distribution type's reward types in one
// algorithm version.
type VersionRewardTypes struct {
	// DistributionType is the distribution type's id.
	DistributionType string
	// RewardTypes are its reward types, at most
	// MaxRewardTypesPerDistributionType, each with an id that starts with
	// the distribution type's id and a dot.
	RewardTypes []RewardType
}

// TypeDefinitions is a network's distribution types and algorithm version
// definitions, checked, with lookups by id. The zero value has no types and
// no versions.
type TypeDefinitions struct {
	list     []DistributionType
	byID     map[string]int
	versions map[uint32]*versionDefinition
	// numbers are the defined version numbers, ascending.
	numbers []uint32
}

// versionDefinition is one checked version: its definition with the
// distribution types and reward types in id order, its reward types by id
// with the distribution type each belongs to, and its fingerprint.
type versionDefinition struct {
	def         AlgorithmVersionDefinition
	rewardTypes map[string]versionRewardType
	fingerprint [32]byte
}

// versionRewardType is a reward type of a version with its distribution
// type.
type versionRewardType struct {
	distributionType string
	rewardType       RewardType
}

// NewTypeDefinitions checks a network's distribution types and algorithm
// version definitions (ValidateTypeDefinitions) and returns them with their
// lookups, in id order. allowLongRewardTypeIDs is the config's
// limits.allow_long_reward_type_ids: without it a reward type id longer
// than 32 bytes is refused (FB-4). The definitions are copied, so later
// changes to the caller's slices change nothing.
func NewTypeDefinitions(distTypes []DistributionType, versions []AlgorithmVersionDefinition, allowLongRewardTypeIDs bool) (TypeDefinitions, error) {
	if err := ValidateTypeDefinitions(distTypes, versions, allowLongRewardTypeIDs); err != nil {
		return TypeDefinitions{}, err
	}
	list := append([]DistributionType(nil), distTypes...)
	sort.Slice(list, func(i, j int) bool { return list[i].Id < list[j].Id })
	td := TypeDefinitions{list: list, byID: make(map[string]int, len(list)), versions: make(map[uint32]*versionDefinition, len(versions))}
	for i, t := range list {
		td.byID[t.Id] = i
	}
	for _, v := range versions {
		def := normalizeVersion(v)
		vd := &versionDefinition{def: def, rewardTypes: map[string]versionRewardType{}, fingerprint: AlgorithmVersionFingerprint(def)}
		for _, g := range def.DistributionTypes {
			for _, rt := range g.RewardTypes {
				vd.rewardTypes[rt.Id] = versionRewardType{distributionType: g.DistributionType, rewardType: rt}
			}
		}
		td.versions[v.Version] = vd
		td.numbers = append(td.numbers, v.Version)
	}
	sort.Slice(td.numbers, func(i, j int) bool { return td.numbers[i] < td.numbers[j] })
	return td, nil
}

// normalizeVersion returns a deep copy of v with its distribution types and
// each type's reward types in id order, leaving out a type with no reward
// types: listing a type with none is the same as not listing it.
func normalizeVersion(v AlgorithmVersionDefinition) AlgorithmVersionDefinition {
	out := AlgorithmVersionDefinition{Version: v.Version}
	for _, g := range v.DistributionTypes {
		if len(g.RewardTypes) == 0 {
			continue
		}
		c := VersionRewardTypes{DistributionType: g.DistributionType, RewardTypes: cloneRewardTypes(g.RewardTypes)}
		sort.Slice(c.RewardTypes, func(i, j int) bool { return c.RewardTypes[i].Id < c.RewardTypes[j].Id })
		out.DistributionTypes = append(out.DistributionTypes, c)
	}
	sort.Slice(out.DistributionTypes, func(i, j int) bool {
		return out.DistributionTypes[i].DistributionType < out.DistributionTypes[j].DistributionType
	})
	return out
}

// cloneRewardTypes deep-copies reward types.
func cloneRewardTypes(rts []RewardType) []RewardType {
	out := make([]RewardType, len(rts))
	for i, rt := range rts {
		out[i] = cloneRewardType(rt)
	}
	return out
}

// cloneRewardType deep-copies a reward type.
func cloneRewardType(rt RewardType) RewardType {
	rt.AttributeFields = append([]AttributeField(nil), rt.AttributeFields...)
	return rt
}

// List returns copies of the distribution types, in id order.
func (td TypeDefinitions) List() []DistributionType {
	return append([]DistributionType(nil), td.list...)
}

// Len returns the number of distribution types.
func (td TypeDefinitions) Len() int { return len(td.list) }

// Get returns a copy of a distribution type, and whether it is defined.
func (td TypeDefinitions) Get(id string) (DistributionType, bool) {
	i, ok := td.byID[id]
	if !ok {
		return DistributionType{}, false
	}
	return td.list[i], true
}

// Has reports whether a distribution type is defined.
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

// EarliestStartDay returns the earliest first date of any type, and false
// when the network defines none. The minted total is checked against the
// schedule from this date (D-166).
func (td TypeDefinitions) EarliestStartDay() (uint32, bool) {
	if len(td.list) == 0 {
		return 0, false
	}
	first := td.list[0].StartDay
	for _, t := range td.list[1:] {
		first = min(first, t.StartDay)
	}
	return first, true
}

// HasVersion reports whether the code defines algorithm version v's reward
// types (FB-6).
func (td TypeDefinitions) HasVersion(v uint32) bool {
	_, ok := td.versions[v]
	return ok
}

// Versions returns the algorithm version numbers the code defines,
// ascending.
func (td TypeDefinitions) Versions() []uint32 {
	return append([]uint32(nil), td.numbers...)
}

// Version returns a copy of version v's definition, with its distribution
// types and reward types in id order, and whether the code defines it.
func (td TypeDefinitions) Version(v uint32) (AlgorithmVersionDefinition, bool) {
	vd, ok := td.versions[v]
	if !ok {
		return AlgorithmVersionDefinition{}, false
	}
	out := AlgorithmVersionDefinition{Version: vd.def.Version, DistributionTypes: make([]VersionRewardTypes, len(vd.def.DistributionTypes))}
	for i, g := range vd.def.DistributionTypes {
		out.DistributionTypes[i] = VersionRewardTypes{DistributionType: g.DistributionType, RewardTypes: cloneRewardTypes(g.RewardTypes)}
	}
	return out, true
}

// Fingerprint returns version v's fingerprint (AlgorithmVersionFingerprint)
// and whether the code defines it.
func (td TypeDefinitions) Fingerprint(v uint32) ([32]byte, bool) {
	vd, ok := td.versions[v]
	if !ok {
		return [32]byte{}, false
	}
	return vd.fingerprint, true
}

// RewardTypes returns copies of the reward types version v lists for
// distributionType, or for every distribution type when it is empty, in id
// order, and whether the code defines the version. A distribution type the
// version does not list has none.
func (td TypeDefinitions) RewardTypes(v uint32, distributionType string) ([]RewardType, bool) {
	vd, ok := td.versions[v]
	if !ok {
		return nil, false
	}
	out := []RewardType{}
	for _, g := range vd.def.DistributionTypes {
		if distributionType == "" || g.DistributionType == distributionType {
			out = append(out, cloneRewardTypes(g.RewardTypes)...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out, true
}

// RewardType returns a copy of a reward type as version v defines it, with
// the id of the distribution type it belongs to, and whether the version
// lists it. A version the code does not define lists none.
func (td TypeDefinitions) RewardType(v uint32, id string) (RewardType, string, bool) {
	vd, ok := td.versions[v]
	if !ok {
		return RewardType{}, "", false
	}
	r, ok := vd.rewardTypes[id]
	if !ok {
		return RewardType{}, "", false
	}
	return cloneRewardType(r.rewardType), r.distributionType, true
}

// RewardTypeOf returns a copy of a reward type as version v defines it for
// distributionType, and whether the version lists it for that type: the
// rule of votes and claims (ErrUnknownRewardType). It reads no state.
func (td TypeDefinitions) RewardTypeOf(v uint32, distributionType, id string) (RewardType, bool) {
	rt, owner, ok := td.RewardType(v, id)
	if !ok || owner != distributionType {
		return RewardType{}, false
	}
	return rt, true
}

// CreatesDistributionFor reports whether a type gets a distribution for day:
// day is on or after its first date and on or before its last date, if it
// has one. A type's last date stops new dates and nothing else.
func CreatesDistributionFor(t DistributionType, day uint32) bool {
	return day >= t.StartDay && (t.EndDay == 0 || day <= t.EndDay)
}

// ValidateTypeDefinitions checks a network's distribution types and
// algorithm version definitions on their own, the start-up rules that need
// no state (Technical reference 12). Every error wraps ErrInvalidTypeConfig.
//
// Distribution types: at most MaxDistributionTypes; each id unique and well
// formed ([a-z0-9_]{1,32}); a first date of 1 or later and a last date, when
// set, not before it; a bounded description.
//
// Algorithm versions (FB-6): each version number at least 1 and defined
// once; each distribution type a version names defined, and named once in
// the version, with at most MaxRewardTypesPerDistributionType reward types;
// each reward type listed once in the version, with an id that is well
// formed ([a-z0-9._]{1,64}), at most 32 bytes unless allowLongRewardTypeIDs
// (FB-4), and starts with its distribution type's id and a dot, a bounded
// description that is the same in every version that lists the reward
// type, attribute fields whose names are not repeated and whose kinds are
// known, and a supported claim rule whose date field, for LICENSE_HOLD, is
// one of the version's fields of kind date for it. A reward type therefore
// belongs to one distribution type in every version: its id's prefix before
// the first dot, since a distribution type id has no dot.
func ValidateTypeDefinitions(distTypes []DistributionType, versions []AlgorithmVersionDefinition, allowLongRewardTypeIDs bool) error {
	if len(distTypes) > MaxDistributionTypes {
		return ErrInvalidTypeConfig.Wrapf("%d distribution types, more than %d", len(distTypes), MaxDistributionTypes)
	}
	typeIDs := make(map[string]struct{}, len(distTypes))
	for _, t := range distTypes {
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
	}
	numbers := make(map[uint32]struct{}, len(versions))
	// descriptions holds each reward type's description, from the first
	// version that lists it.
	descriptions := map[string]string{}
	for _, v := range versions {
		if v.Version == 0 {
			return ErrInvalidTypeConfig.Wrap("algorithm version 0 is defined: versions start at 1")
		}
		if _, dup := numbers[v.Version]; dup {
			return ErrInvalidTypeConfig.Wrapf("algorithm version %d is defined twice", v.Version)
		}
		numbers[v.Version] = struct{}{}
		named := map[string]struct{}{}
		rewardIDs := map[string]struct{}{}
		for _, g := range v.DistributionTypes {
			if _, ok := typeIDs[g.DistributionType]; !ok {
				return ErrInvalidTypeConfig.Wrapf("algorithm version %d names distribution type %q, which is not defined", v.Version, g.DistributionType)
			}
			if _, dup := named[g.DistributionType]; dup {
				return ErrInvalidTypeConfig.Wrapf("algorithm version %d names distribution type %q twice", v.Version, g.DistributionType)
			}
			named[g.DistributionType] = struct{}{}
			if len(g.RewardTypes) > MaxRewardTypesPerDistributionType {
				return ErrInvalidTypeConfig.Wrapf("algorithm version %d gives distribution type %q %d reward types, more than %d",
					v.Version, g.DistributionType, len(g.RewardTypes), MaxRewardTypesPerDistributionType)
			}
			for _, rt := range g.RewardTypes {
				if err := validateRewardTypeDefinition(v.Version, g.DistributionType, rt, allowLongRewardTypeIDs); err != nil {
					return err
				}
				if _, dup := rewardIDs[rt.Id]; dup {
					return ErrInvalidTypeConfig.Wrapf("algorithm version %d lists reward type %q twice", v.Version, rt.Id)
				}
				rewardIDs[rt.Id] = struct{}{}
				if d, seen := descriptions[rt.Id]; seen && d != rt.Description {
					return ErrInvalidTypeConfig.Wrapf("reward type %q has another description in algorithm version %d than in an earlier one: a reward type's description is the same in every version",
						rt.Id, v.Version)
				}
				descriptions[rt.Id] = rt.Description
			}
		}
	}
	return nil
}

// validateRewardTypeDefinition checks one reward type of distribution type
// typeID in algorithm version version (D-4, FB-4, FB-6).
func validateRewardTypeDefinition(version uint32, typeID string, rt RewardType, allowLong bool) error {
	if err := ValidateRewardTypeID(rt.Id); err != nil {
		return ErrInvalidTypeConfig.Wrapf("algorithm version %d: %s", version, err)
	}
	if !allowLong && len(rt.Id) > MaxShortRewardTypeIDBytes {
		return ErrInvalidTypeConfig.Wrapf("algorithm version %d: reward type %q is %d bytes, more than %d: longer reward type ids need limits.allow_long_reward_type_ids",
			version, rt.Id, len(rt.Id), MaxShortRewardTypeIDBytes)
	}
	if prefix := typeID + "."; !strings.HasPrefix(rt.Id, prefix) || len(rt.Id) == len(prefix) {
		return ErrInvalidTypeConfig.Wrapf("algorithm version %d: reward type %q does not start with its distribution type's id and a dot, %q", version, rt.Id, prefix)
	}
	if len(rt.Description) > MaxDescriptionBytes {
		return ErrInvalidTypeConfig.Wrapf("algorithm version %d: reward type %q description is %d bytes, more than %d", version, rt.Id, len(rt.Description), MaxDescriptionBytes)
	}
	if len(rt.AttributeFields) > MaxAttributeFields {
		return ErrInvalidTypeConfig.Wrapf("algorithm version %d: reward type %q has %d attribute fields, more than %d", version, rt.Id, len(rt.AttributeFields), MaxAttributeFields)
	}
	kinds := map[string]AttributeKind{}
	for _, f := range rt.AttributeFields {
		if f.Name == "" {
			return ErrInvalidTypeConfig.Wrapf("algorithm version %d: reward type %q has an attribute field with no name", version, rt.Id)
		}
		if len(f.Name) > MaxNameBytes {
			return ErrInvalidTypeConfig.Wrapf("algorithm version %d: reward type %q attribute field name is %d bytes, more than %d", version, rt.Id, len(f.Name), MaxNameBytes)
		}
		if _, dup := kinds[f.Name]; dup {
			return ErrInvalidTypeConfig.Wrapf("algorithm version %d: reward type %q lists attribute field %q twice", version, rt.Id, f.Name)
		}
		switch f.Kind {
		case AttributeKind_ATTRIBUTE_KIND_DATE, AttributeKind_ATTRIBUTE_KIND_UINT,
			AttributeKind_ATTRIBUTE_KIND_ADDRESS, AttributeKind_ATTRIBUTE_KIND_BYTES32:
		default:
			return ErrInvalidTypeConfig.Wrapf("algorithm version %d: reward type %q attribute field %q has kind %s", version, rt.Id, f.Name, f.Kind)
		}
		kinds[f.Name] = f.Kind
	}
	if err := validateClaimRule(rt.Id, rt.ClaimRule, kinds); err != nil {
		return ErrInvalidTypeConfig.Wrapf("algorithm version %d: %s", version, err)
	}
	return nil
}

// validateClaimRule checks a claim rule against the reward type's attribute
// fields: NONE, or LICENSE_HOLD naming a license type and a field of kind
// date.
func validateClaimRule(id string, r ClaimRule, kinds map[string]AttributeKind) error {
	switch r.Kind {
	case ClaimRuleKind_CLAIM_RULE_KIND_NONE:
	case ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD:
		if r.LicenseType == "" {
			return fmt.Errorf("reward type %q: LICENSE_HOLD needs a license_type", id)
		}
		if len(r.LicenseType) > MaxNameBytes {
			return fmt.Errorf("reward type %q: license_type is %d bytes, more than %d", id, len(r.LicenseType), MaxNameBytes)
		}
		if kinds[r.DateField] != AttributeKind_ATTRIBUTE_KIND_DATE {
			return fmt.Errorf("reward type %q: date_field %q is not a date attribute field", id, r.DateField)
		}
	default:
		return fmt.Errorf("reward type %q: claim rule %s is not supported", id, r.Kind)
	}
	return nil
}

// ValidateAlgorithmVersion checks one version on its own: a version of at
// least 1. It has no precision: that is part of the algorithm, in the
// network's code (D-170). Nor does it name a tree format: each network's
// code sets which SDK Tree Format version a date uses (D-173, TreeFormats).
func ValidateAlgorithmVersion(v AlgorithmVersion) error {
	if v.Version == 0 {
		return sdkerrors.ErrInvalidRequest.Wrap("algorithm version must be at least 1")
	}
	return nil
}

// ValidateAlgorithmVersions checks each version and that versions and
// effective days strictly increase (D-82, D-83).
func ValidateAlgorithmVersions(vs []AlgorithmVersion) error {
	for i, v := range vs {
		if err := ValidateAlgorithmVersion(v); err != nil {
			return err
		}
		if i > 0 {
			if v.Version <= vs[i-1].Version {
				return ErrAlgorithmVersionExists.Wrapf("version %d is not greater than %d", v.Version, vs[i-1].Version)
			}
			if v.EffectiveDay <= vs[i-1].EffectiveDay {
				return ErrInvalidEffectiveDay.Wrapf("version %d effective day %s is not after %s",
					v.Version, DateFromDay(v.EffectiveDay), DateFromDay(vs[i-1].EffectiveDay))
			}
		}
	}
	return nil
}

// CheckVersionsCoverTypes checks that the first version takes effect no
// later than every type's first date, so every distribution has an active
// version. Genesis, start-up, and updating or removing a version check it.
func CheckVersionsCoverTypes(vs []AlgorithmVersion, types []DistributionType) error {
	for _, t := range types {
		if len(vs) == 0 || vs[0].EffectiveDay > t.StartDay {
			return ErrInvalidEffectiveDay.Wrapf("no algorithm version takes effect by distribution type %q's start_day %s",
				t.Id, DateFromDay(t.StartDay))
		}
	}
	return nil
}
