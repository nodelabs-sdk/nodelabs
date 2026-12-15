package types_test

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// TestAlgorithmVersionFingerprint: the fingerprint is stable, ignores the
// order of the lists and the descriptions, and changes with the version
// number and with any reward type, field name, field kind, field order or
// claim rule (FB-6).
func TestAlgorithmVersionFingerprint(t *testing.T) {
	base := func() types.AlgorithmVersionDefinition { return codedVersions()[0] }
	fp := types.AlgorithmVersionFingerprint(base())
	require.Equal(t, fp, types.AlgorithmVersionFingerprint(base()), "stable")

	same := map[string]func(d *types.AlgorithmVersionDefinition){
		"descriptions": func(d *types.AlgorithmVersionDefinition) {
			d.DistributionTypes[0].RewardTypes[0].Description = "another description"
		},
		"distribution types listed in another order": func(d *types.AlgorithmVersionDefinition) {
			g := d.DistributionTypes
			g[0], g[1] = g[1], g[0]
		},
		"reward types listed in another order": func(d *types.AlgorithmVersionDefinition) {
			rts := d.DistributionTypes[0].RewardTypes
			rts[0], rts[1] = rts[1], rts[0]
		},
		"a distribution type listed with no reward types": func(d *types.AlgorithmVersionDefinition) {
			d.DistributionTypes = append(d.DistributionTypes, types.VersionRewardTypes{DistributionType: "other"})
		},
	}
	for name, mutate := range same {
		d := base()
		mutate(&d)
		require.Equal(t, fp, types.AlgorithmVersionFingerprint(d), name)
	}

	date := types.AttributeKind_ATTRIBUTE_KIND_DATE
	uint := types.AttributeKind_ATTRIBUTE_KIND_UINT
	node := func(d *types.AlgorithmVersionDefinition) *types.RewardType {
		return &d.DistributionTypes[1].RewardTypes[0]
	}
	differ := map[string]func(d *types.AlgorithmVersionDefinition){
		"version number": func(d *types.AlgorithmVersionDefinition) { d.Version = 9 },
		"a field's name": func(d *types.AlgorithmVersionDefinition) {
			node(d).AttributeFields[0].Name = "from"
			node(d).ClaimRule.DateField = "from"
		},
		"a field's kind": func(d *types.AlgorithmVersionDefinition) {
			node(d).AttributeFields = append(node(d).AttributeFields, types.AttributeField{Name: "n", Kind: uint})
			d2 := base()
			node(&d2).AttributeFields = append(node(&d2).AttributeFields, types.AttributeField{Name: "n", Kind: date})
			require.NotEqual(t, types.AlgorithmVersionFingerprint(d2), types.AlgorithmVersionFingerprint(*d))
		},
		"a field added": func(d *types.AlgorithmVersionDefinition) {
			node(d).AttributeFields = append(node(d).AttributeFields, types.AttributeField{Name: "n", Kind: uint})
		},
		"the fields' order": func(d *types.AlgorithmVersionDefinition) {
			node(d).AttributeFields = []types.AttributeField{{Name: "n", Kind: uint}, {Name: "since", Kind: date}}
			d2 := base()
			node(&d2).AttributeFields = []types.AttributeField{{Name: "since", Kind: date}, {Name: "n", Kind: uint}}
			require.NotEqual(t, types.AlgorithmVersionFingerprint(d2), types.AlgorithmVersionFingerprint(*d))
		},
		"the claim rule's kind": func(d *types.AlgorithmVersionDefinition) { node(d).ClaimRule = noneRule() },
		"the claim rule's license type": func(d *types.AlgorithmVersionDefinition) {
			node(d).ClaimRule.LicenseType = "nodelabs.other"
		},
		"the claim rule's date field": func(d *types.AlgorithmVersionDefinition) {
			node(d).AttributeFields = append(node(d).AttributeFields, types.AttributeField{Name: "until", Kind: date})
			d2 := base()
			node(&d2).AttributeFields = append(node(&d2).AttributeFields, types.AttributeField{Name: "until", Kind: date})
			node(d).ClaimRule.DateField = "until"
			require.NotEqual(t, types.AlgorithmVersionFingerprint(d2), types.AlgorithmVersionFingerprint(*d))
		},
		"a reward type added": func(d *types.AlgorithmVersionDefinition) {
			d.DistributionTypes[0].RewardTypes = append(d.DistributionTypes[0].RewardTypes, types.RewardType{Id: "staking.extra", ClaimRule: noneRule()})
		},
		"a reward type left out": func(d *types.AlgorithmVersionDefinition) {
			d.DistributionTypes[0].RewardTypes = d.DistributionTypes[0].RewardTypes[:1]
		},
		"a reward type renamed": func(d *types.AlgorithmVersionDefinition) {
			d.DistributionTypes[0].RewardTypes[1].Id = "staking.delegators"
		},
		"a reward type moved to another distribution type": func(d *types.AlgorithmVersionDefinition) {
			d.DistributionTypes[0].DistributionType = "stakingx"
		},
		// Lengths are prefixed, so moving bytes between neighbouring strings
		// changes the encoding: "ab" + "c" is not "a" + "bc".
		"bytes moved between a field name and a license type": func(d *types.AlgorithmVersionDefinition) {
			node(d).ClaimRule.LicenseType = "nodelabs.nod"
			d2 := base()
			node(&d2).ClaimRule.LicenseType = "nodelabs.nod"
			node(&d2).AttributeFields[0].Name = "sincee"
			node(&d2).ClaimRule.DateField = "sincee"
			require.NotEqual(t, types.AlgorithmVersionFingerprint(d2), types.AlgorithmVersionFingerprint(*d))
		},
	}
	for name, mutate := range differ {
		d := base()
		mutate(&d)
		require.NotEqual(t, fp, types.AlgorithmVersionFingerprint(d), name)
	}
}

// TestAlgorithmVersionFingerprintEncoding builds the documented encoding by
// hand for a small definition, so the README's description and the code
// agree byte for byte.
func TestAlgorithmVersionFingerprintEncoding(t *testing.T) {
	def := types.AlgorithmVersionDefinition{Version: 3, DistributionTypes: []types.VersionRewardTypes{
		{DistributionType: "net", RewardTypes: []types.RewardType{
			{Id: "net.b", Description: "ignored", ClaimRule: noneRule()},
			{Id: "net.a", AttributeFields: []types.AttributeField{{Name: "d", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE}},
				ClaimRule: types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD, LicenseType: "lt", DateField: "d"}},
		}},
	}}
	var b []byte
	u32 := func(n uint32) { b = binary.BigEndian.AppendUint32(b, n) }
	str := func(s string) { u32(uint32(len(s))); b = append(b, s...) }
	u32(3) // version
	u32(1) // one distribution type
	str("net")
	u32(2) // two reward types, in id order
	str("net.a")
	u32(1)
	str("d")
	u32(1) // DATE
	u32(2) // LICENSE_HOLD
	str("lt")
	str("d")
	str("net.b")
	u32(0)
	u32(1) // NONE
	str("")
	str("")
	want := sha256.Sum256(b)
	require.Equal(t, hex.EncodeToString(want[:]), hex.EncodeToString(func() []byte {
		f := types.AlgorithmVersionFingerprint(def)
		return f[:]
	}()))
}
