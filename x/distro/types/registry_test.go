package types_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func noneRule() types.ClaimRule {
	return types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_NONE}
}

func codedTypes() []types.DistributionType {
	return []types.DistributionType{
		{Id: "staking", StartDay: 100},
		{Id: "network", StartDay: 100, EndDay: 200},
	}
}

// holdRule is a LICENSE_HOLD rule on the date field field.
func holdRule(field string) types.ClaimRule {
	return types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD, LicenseType: "nodelabs.node", DateField: field}
}

// codedVersions defines two algorithm versions. Version 1 gives staking a
// validator and a delegator reward and network a held node reward with one
// date field. Version 2 leaves the delegator reward out, and gives the node
// reward a second field and the NONE claim rule.
func codedVersions() []types.AlgorithmVersionDefinition {
	since := types.AttributeField{Name: "since", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE}
	index := types.AttributeField{Name: "index", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}
	return []types.AlgorithmVersionDefinition{
		{Version: 1, DistributionTypes: []types.VersionRewardTypes{
			{DistributionType: "staking", RewardTypes: []types.RewardType{
				{Id: "staking.validator", Description: "validators", ClaimRule: noneRule()},
				{Id: "staking.delegator", Description: "delegators", ClaimRule: noneRule()},
			}},
			{DistributionType: "network", RewardTypes: []types.RewardType{
				{Id: "network.node", Description: "nodes", AttributeFields: []types.AttributeField{since}, ClaimRule: holdRule("since")},
			}},
		}},
		{Version: 2, DistributionTypes: []types.VersionRewardTypes{
			{DistributionType: "network", RewardTypes: []types.RewardType{
				{Id: "network.node", Description: "nodes", AttributeFields: []types.AttributeField{since, index}, ClaimRule: noneRule()},
			}},
			{DistributionType: "staking", RewardTypes: []types.RewardType{
				{Id: "staking.validator", Description: "validators", ClaimRule: noneRule()},
			}},
		}},
	}
}

// TestTypeDefinitions: the definitions are checked, copied and sorted by
// id, with lookups by type, by version and by reward type within a version
// (FB-6).
func TestTypeDefinitions(t *testing.T) {
	in, vs := codedTypes(), codedVersions()
	defs, err := types.NewTypeDefinitions(in, vs, false)
	require.NoError(t, err)
	require.Equal(t, 2, defs.Len())
	require.Equal(t, "network", defs.List()[0].Id, "sorted by id")
	in[0].StartDay = 1
	vs[1].DistributionTypes[0].RewardTypes[0].AttributeFields[0].Name = "changed"
	got, ok := defs.Get("staking")
	require.True(t, ok)
	require.Equal(t, uint32(100), got.StartDay, "a later change to the caller's slice changes nothing")
	require.True(t, defs.Has("network"))
	require.False(t, defs.Has("other"))

	require.Equal(t, []uint32{1, 2}, defs.Versions())
	require.True(t, defs.HasVersion(1))
	require.True(t, defs.HasVersion(2))
	require.False(t, defs.HasVersion(3))
	require.False(t, defs.HasVersion(0))

	// One reward type, two definitions: each version's own.
	rt, typ, ok := defs.RewardType(1, "network.node")
	require.True(t, ok)
	require.Equal(t, "network", typ)
	require.Equal(t, []types.AttributeField{{Name: "since", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE}}, rt.AttributeFields)
	require.Equal(t, types.ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD, rt.ClaimRule.Kind)
	rt2, ok := defs.RewardTypeOf(2, "network", "network.node")
	require.True(t, ok)
	require.Equal(t, "since", rt2.AttributeFields[0].Name, "a later change to the caller's slice changes nothing")
	require.Len(t, rt2.AttributeFields, 2)
	require.Equal(t, types.ClaimRuleKind_CLAIM_RULE_KIND_NONE, rt2.ClaimRule.Kind)
	rt2.AttributeFields[0].Name = "mutated"
	again, _ := defs.RewardTypeOf(2, "network", "network.node")
	require.Equal(t, "since", again.AttributeFields[0].Name, "lookups return copies")

	// A reward type applies only where its version lists it, for its own
	// distribution type.
	_, ok = defs.RewardTypeOf(1, "staking", "staking.delegator")
	require.True(t, ok)
	_, ok = defs.RewardTypeOf(2, "staking", "staking.delegator")
	require.False(t, ok, "version 2 leaves it out")
	_, ok = defs.RewardTypeOf(1, "network", "staking.validator")
	require.False(t, ok, "another type's reward type")
	_, ok = defs.RewardTypeOf(3, "staking", "staking.validator")
	require.False(t, ok, "a version the code does not define lists none")
	_, _, ok = defs.RewardType(1, "network.other")
	require.False(t, ok)

	all, ok := defs.RewardTypes(1, "")
	require.True(t, ok)
	require.Equal(t, []string{"network.node", "staking.delegator", "staking.validator"}, ids(all), "in id order")
	stakingOnly, ok := defs.RewardTypes(2, "staking")
	require.True(t, ok)
	require.Equal(t, []string{"staking.validator"}, ids(stakingOnly))
	none, ok := defs.RewardTypes(2, "other")
	require.True(t, ok)
	require.Empty(t, none)
	_, ok = defs.RewardTypes(3, "")
	require.False(t, ok)

	v2, ok := defs.Version(2)
	require.True(t, ok)
	require.Equal(t, "network", v2.DistributionTypes[0].DistributionType, "types in id order")
	fp, ok := defs.Fingerprint(2)
	require.True(t, ok)
	require.Equal(t, types.AlgorithmVersionFingerprint(codedVersions()[1]), fp)
	_, ok = defs.Fingerprint(3)
	require.False(t, ok)

	var zero types.TypeDefinitions
	require.Equal(t, 0, zero.Len())
	require.False(t, zero.Has("network"))
	require.False(t, zero.HasVersion(1))
	require.Empty(t, zero.Versions())
}

func ids(rts []types.RewardType) []string {
	out := make([]string, len(rts))
	for i, rt := range rts {
		out[i] = rt.Id
	}
	return out
}

// TestCreatesDistributionFor: a type gets dates from its first date through
// its last date, if it has one.
func TestCreatesDistributionFor(t *testing.T) {
	open := types.DistributionType{Id: "a", StartDay: 100}
	require.False(t, types.CreatesDistributionFor(open, 99))
	require.True(t, types.CreatesDistributionFor(open, 100))
	require.True(t, types.CreatesDistributionFor(open, 1_000_000))
	ended := types.DistributionType{Id: "a", StartDay: 100, EndDay: 102}
	require.True(t, types.CreatesDistributionFor(ended, 102))
	require.False(t, types.CreatesDistributionFor(ended, 103))
}

// coded is a network's definitions, for TestValidateTypeDefinitions to
// break one rule at a time.
type coded struct {
	ts []types.DistributionType
	vs []types.AlgorithmVersionDefinition
}

// TestValidateTypeDefinitions covers the start-up rules that need no state:
// malformed and repeated ids among them, and the rules on algorithm version
// definitions (FB-6).
func TestValidateTypeDefinitions(t *testing.T) {
	require.NoError(t, types.ValidateTypeDefinitions(codedTypes(), codedVersions(), false))
	require.NoError(t, types.ValidateTypeDefinitions(nil, nil, false))
	require.NoError(t, types.ValidateTypeDefinitions(codedTypes(), nil, false), "types with no version defined")
	// v1's first reward type of the first type listed (staking.validator),
	// and the network reward type of v1.
	first := func(c *coded) *types.RewardType { return &c.vs[0].DistributionTypes[0].RewardTypes[0] }
	node := func(c *coded) *types.RewardType { return &c.vs[0].DistributionTypes[1].RewardTypes[0] }
	cases := map[string]func(c *coded){
		"type id malformed": func(c *coded) { c.ts[0].Id = "Staking" },
		"type id empty":     func(c *coded) { c.ts[0].Id = "" },
		"type id too long":  func(c *coded) { c.ts[0].Id = strings.Repeat("a", 33) },
		"type id repeated": func(c *coded) {
			c.ts = append(c.ts, types.DistributionType{Id: "network", StartDay: 5})
		},
		"start day 0":      func(c *coded) { c.ts[0].StartDay = 0 },
		"end before start": func(c *coded) { c.ts[1].EndDay = 99 },
		"description too long": func(c *coded) {
			c.ts[0].Description = strings.Repeat("x", types.MaxDescriptionBytes+1)
		},
		"version 0":        func(c *coded) { c.vs[1].Version = 0 },
		"version repeated": func(c *coded) { c.vs[1].Version = 1 },
		"version names a type not in code": func(c *coded) {
			c.vs[1].DistributionTypes[0].DistributionType = "other"
		},
		"version names a type twice": func(c *coded) {
			c.vs[1].DistributionTypes = append(c.vs[1].DistributionTypes, types.VersionRewardTypes{DistributionType: "network"})
		},
		"reward id malformed":                 func(c *coded) { first(c).Id = "staking.Validator" },
		"reward id without its type's prefix": func(c *coded) { first(c).Id = "stakingx.validator" },
		"reward id only the prefix":           func(c *coded) { first(c).Id = "staking." },
		"reward id of another type":           func(c *coded) { first(c).Id = "network.node" },
		"reward id repeated in a version": func(c *coded) {
			c.vs[0].DistributionTypes[0].RewardTypes[1].Id = "staking.validator"
		},
		"reward id over 32 bytes with the limit": func(c *coded) {
			first(c).Id = "staking." + strings.Repeat("v", 25)
		},
		"reward id over 64 bytes": func(c *coded) {
			first(c).Id = "staking." + strings.Repeat("v", 57)
		},
		"reward description too long": func(c *coded) {
			first(c).Description = strings.Repeat("x", types.MaxDescriptionBytes+1)
		},
		"reward description differs between versions": func(c *coded) {
			c.vs[1].DistributionTypes[1].RewardTypes[0].Description = "other"
		},
		"too many reward types": func(c *coded) {
			g := &c.vs[0].DistributionTypes[0]
			g.RewardTypes = nil
			for i := 0; i <= types.MaxRewardTypesPerDistributionType; i++ {
				g.RewardTypes = append(g.RewardTypes, types.RewardType{Id: fmt.Sprintf("staking.r%d", i), ClaimRule: noneRule()})
			}
		},
		"attribute field unnamed": func(c *coded) {
			first(c).AttributeFields = []types.AttributeField{{Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
		},
		"attribute field repeated": func(c *coded) {
			f := types.AttributeField{Name: "a", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}
			first(c).AttributeFields = []types.AttributeField{f, f}
		},
		"attribute kind unspecified": func(c *coded) {
			first(c).AttributeFields = []types.AttributeField{{Name: "a"}}
		},
		"claim rule unspecified":            func(c *coded) { first(c).ClaimRule = types.ClaimRule{} },
		"license hold without license type": func(c *coded) { node(c).ClaimRule.LicenseType = "" },
		"license hold date field not a date": func(c *coded) {
			node(c).AttributeFields[0].Kind = types.AttributeKind_ATTRIBUTE_KIND_UINT
		},
		"license hold date field missing": func(c *coded) { node(c).ClaimRule.DateField = "other" },
		// The date field must be one of the same version's fields: version
		// 2's rule may not name a field only version 1 gives.
		"license hold date field of another version only": func(c *coded) {
			rt := &c.vs[1].DistributionTypes[0].RewardTypes[0]
			rt.AttributeFields = []types.AttributeField{{Name: "index", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
			rt.ClaimRule = holdRule("since")
		},
	}
	for name, mutate := range cases {
		c := coded{codedTypes(), codedVersions()}
		mutate(&c)
		err := types.ValidateTypeDefinitions(c.ts, c.vs, false)
		require.ErrorIs(t, err, types.ErrInvalidTypeConfig, name)
		_, err = types.NewTypeDefinitions(c.ts, c.vs, false)
		require.ErrorIs(t, err, types.ErrInvalidTypeConfig, name)
	}
	many := make([]types.DistributionType, types.MaxDistributionTypes+1)
	for i := range many {
		many[i] = types.DistributionType{Id: fmt.Sprintf("t%d", i), StartDay: 1}
	}
	require.ErrorIs(t, types.ValidateTypeDefinitions(many, nil, false), types.ErrInvalidTypeConfig, "too many types")
	require.NoError(t, types.ValidateTypeDefinitions(many[:types.MaxDistributionTypes], nil, false))
}

// TestRewardTypeIDLength: with the limit (the default config), a reward type
// id of 33 bytes is refused and one of 32 accepted; without it, ids up to 64
// bytes are accepted (FB-4). The limit is the config's.
func TestRewardTypeIDLength(t *testing.T) {
	with := func(id string) []types.AlgorithmVersionDefinition {
		return []types.AlgorithmVersionDefinition{{Version: 1, DistributionTypes: []types.VersionRewardTypes{
			{DistributionType: "staking", RewardTypes: []types.RewardType{{Id: id, ClaimRule: noneRule()}}},
		}}}
	}
	id32 := "staking." + strings.Repeat("v", 24)
	id33 := id32 + "v"
	id64 := "staking." + strings.Repeat("v", 56)
	require.Len(t, id32, 32)
	require.Len(t, id33, 33)
	require.Len(t, id64, 64)
	require.False(t, types.DefaultConfig().Limits.AllowLongRewardTypeIds, "limited by default")

	require.NoError(t, types.ValidateTypeDefinitions(codedTypes(), with(id32), false))
	err := types.ValidateTypeDefinitions(codedTypes(), with(id33), false)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, "limits.allow_long_reward_type_ids")
	require.NoError(t, types.ValidateTypeDefinitions(codedTypes(), with(id33), true))
	require.NoError(t, types.ValidateTypeDefinitions(codedTypes(), with(id64), true))
	require.ErrorIs(t, types.ValidateTypeDefinitions(codedTypes(), with(id64+"v"), true), types.ErrInvalidTypeConfig)
}

// TestCheckTypesAgainstState covers each start-up rule that needs state.
func TestCheckTypesAgainstState(t *testing.T) {
	defs, err := types.NewTypeDefinitions(codedTypes(), codedVersions(), false)
	require.NoError(t, err)
	both := []string{"network", "staking"}
	run := map[string]types.DayRange{"network": {First: 100, Last: 120}, "staking": {First: 100, Last: 120}}

	require.NoError(t, types.CheckTypesAgainstState(defs, both, run))
	require.NoError(t, types.CheckTypesAgainstState(defs, nil, nil), "no state")
	require.NoError(t, types.CheckTypesAgainstState(defs, both, nil), "states, no distributions")

	// A type with state or distributions that is not in code.
	err = types.CheckTypesAgainstState(defs, append(both, "gone"), run)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, `"gone" has a type state but is not defined in code`)
	withGone := map[string]types.DayRange{"gone": {First: 1, Last: 2}}
	for k, v := range run {
		withGone[k] = v
	}
	err = types.CheckTypesAgainstState(defs, both, withGone)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, `"gone" has distributions but is not defined in code`)

	// A first date different from the coded start day.
	moved := map[string]types.DayRange{"network": {First: 101, Last: 120}, "staking": {First: 100, Last: 120}}
	err = types.CheckTypesAgainstState(defs, both, moved)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, "first distribution")

	// A last date before the newest distribution; on it is fine.
	past := map[string]types.DayRange{"network": {First: 100, Last: 201}, "staking": {First: 100, Last: 120}}
	err = types.CheckTypesAgainstState(defs, both, past)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, "before its newest distribution")
	onEnd := map[string]types.DayRange{"network": {First: 100, Last: 200}, "staking": {First: 100, Last: 150}}
	require.NoError(t, types.CheckTypesAgainstState(defs, both, onEnd))

}

// TestCheckStartDaysCovered: a type whose first date has ended starts only
// when every date from it to yesterday has a snapshot, or will be recorded
// correctly by the block about to run (D-135). The types already seen are
// given by their stored start days, not by code.
func TestCheckStartDaysCovered(t *testing.T) {
	in := codedTypes()
	in[1].StartDay = 105 // network
	defs, err := types.NewTypeDefinitions(in, nil, false)
	require.NoError(t, err)
	all := defs.List()
	staking, network := all[1], all[0]
	require.Equal(t, "staking", staking.Id)
	none := types.SnapshotRun{}

	// A fresh chain: nothing has ended yet, or something has and nothing was
	// recorded for it.
	require.NoError(t, types.CheckStartDaysCovered(all, nil, none, 99))
	err = types.CheckStartDaysCovered(all, nil, none, 100)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, `distribution type "staking" starts on 1970-04-11, which has ended, and not every date from it to 1970-04-11 has a snapshot`)

	// No snapshots, but staking is known from 100: the next block records
	// from that day. network starts later, so it is covered too; a halt
	// makes no difference.
	require.NoError(t, types.CheckStartDaysCovered(all, []uint32{100}, none, 120))
	// Only network known: staking's earlier dates were never recorded.
	err = types.CheckStartDaysCovered(all, []uint32{105}, none, 120)
	require.ErrorContains(t, err, `"staking"`)
	// A start day moved in code is judged against the stored one: network
	// stored from 110 and moved to 105 is not covered by itself, but is
	// when staking is known from 100.
	require.ErrorContains(t, types.CheckStartDaysCovered([]types.DistributionType{network}, []uint32{110}, none, 120), `"network" starts on 1970-04-16`)
	require.NoError(t, types.CheckStartDaysCovered([]types.DistributionType{network}, []uint32{100, 110}, none, 120))
	// Only the types given are checked.
	require.NoError(t, types.CheckStartDaysCovered([]types.DistributionType{network}, []uint32{105}, none, 120))

	// With snapshots from 103: a type starting on or after the oldest is
	// covered (the dates after the newest are recorded by the next block),
	// one starting before it is not.
	run := types.SnapshotRun{Any: true, Oldest: 103, Newest: 110}
	require.NoError(t, types.CheckStartDaysCovered(all, []uint32{100, 105}, types.SnapshotRun{Any: true, Oldest: 100, Newest: 110}, 120))
	err = types.CheckStartDaysCovered(all, []uint32{105}, run, 120)
	require.ErrorContains(t, err, `"staking" starts on 1970-04-11`)
	// Seeded back to 100: covered.
	run.Oldest = 100
	require.NoError(t, types.CheckStartDaysCovered(all, []uint32{105}, run, 120))
	// A start day after yesterday is never checked: network starts on 105.
	require.NoError(t, types.CheckStartDaysCovered(all, []uint32{100}, types.SnapshotRun{Any: true, Oldest: 100, Newest: 103}, 104))
	require.ErrorIs(t, types.CheckStartDaysCovered(all, []uint32{100}, types.SnapshotRun{Any: true, Oldest: 104, Newest: 104}, 105), types.ErrInvalidTypeConfig)
}
