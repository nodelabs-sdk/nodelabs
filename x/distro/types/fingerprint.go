package types

import (
	"crypto/sha256"
	"encoding/binary"
	"sort"
)

// AlgorithmVersionFingerprint returns the fingerprint of one algorithm
// version's definitions (FB-6): SHA-256 of the byte encoding below of its
// version number and, for each distribution type in ascending id order,
// each of its reward types in ascending id order with its id, its attribute
// fields in their declared order and its claim rule. Descriptions are not
// part of it. A registered version's definitions must never change, so a
// network pins the fingerprint of every version it defines in its tests: a
// changed fingerprint fails the build, not a claim.
//
// The design asks for a fingerprint and does not fix its encoding; this
// encoding is this module's own, written out so another implementation can
// reproduce it. u32(n) is n as 4 bytes, big-endian; str(s) is u32 of the
// length of s's UTF-8 bytes, then those bytes. Ids are ordered by their
// bytes, as unsigned values.
//
//	fingerprint  = SHA-256(u32(version) ‖ u32(D) ‖ type_1 ‖ … ‖ type_D)
//	type         = str(distribution type id) ‖ u32(R) ‖ reward_1 ‖ … ‖ reward_R
//	reward       = str(reward type id) ‖ u32(F) ‖ field_1 ‖ … ‖ field_F ‖ rule
//	field        = str(name) ‖ u32(kind)
//	rule         = u32(kind) ‖ str(license_type) ‖ str(date_field)
//
// D counts the distribution types with at least one reward type: listing a
// type with none is the same as not listing it. A kind is the number of its
// AttributeKind or ClaimRuleKind value, for example DATE 1 and
// LICENSE_HOLD 2; a NONE rule's license type and date field are empty
// strings. Every variable part is preceded by its length or count, so no
// two different definitions encode to the same bytes.
//
// It is a pure function of def: the order of def's lists does not matter,
// except the order of each reward type's attribute fields, which is part of
// the definition. A definition that lists a distribution type twice is
// treated as one list of its reward types; NewTypeDefinitions refuses such a
// definition.
func AlgorithmVersionFingerprint(def AlgorithmVersionDefinition) [32]byte {
	byType := map[string][]RewardType{}
	for _, g := range def.DistributionTypes {
		byType[g.DistributionType] = append(byType[g.DistributionType], g.RewardTypes...)
	}
	typeIDs := make([]string, 0, len(byType))
	for id, rts := range byType {
		if len(rts) > 0 {
			typeIDs = append(typeIDs, id)
		}
	}
	sort.Strings(typeIDs)

	var buf []byte
	u32 := func(n uint32) { buf = binary.BigEndian.AppendUint32(buf, n) }
	str := func(s string) { u32(uint32(len(s))); buf = append(buf, s...) }

	u32(def.Version)
	u32(uint32(len(typeIDs)))
	for _, id := range typeIDs {
		rts := append([]RewardType(nil), byType[id]...)
		sort.SliceStable(rts, func(i, j int) bool { return rts[i].Id < rts[j].Id })
		str(id)
		u32(uint32(len(rts)))
		for _, rt := range rts {
			str(rt.Id)
			u32(uint32(len(rt.AttributeFields)))
			for _, f := range rt.AttributeFields {
				str(f.Name)
				u32(uint32(f.Kind))
			}
			u32(uint32(rt.ClaimRule.Kind))
			str(rt.ClaimRule.LicenseType)
			str(rt.ClaimRule.DateField)
		}
	}
	return sha256.Sum256(buf)
}
