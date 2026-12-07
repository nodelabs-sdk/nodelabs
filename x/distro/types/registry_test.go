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
		{Id: "staking", StartDay: 100, RewardTypes: []types.RewardType{
			{Id: "staking.validator", ClaimRule: noneRule()},
			{Id: "staking.delegator", ClaimRule: noneRule(), EndDay: 150},
		}},
		{Id: "network", StartDay: 100, EndDay: 200, RewardTypes: []types.RewardType{
			{Id: "network.node", ClaimRule: types.ClaimRule{
				Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD, LicenseType: "nodelabs.node", DateField: "since",
			}, AttributeFields: []types.AttributeField{{Name: "since", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE}}},
		}},
	}
}

// TestTypeDefinitions: the definitions are checked, copied and sorted by
// id, with lookups by type and reward type.
func TestTypeDefinitions(t *testing.T) {
	in := codedTypes()
	defs, err := types.NewTypeDefinitions(in)
	require.NoError(t, err)
	require.Equal(t, 2, defs.Len())
	require.Equal(t, "network", defs.List()[0].Id, "sorted by id")
	in[0].StartDay = 1
	in[0].RewardTypes[0].Id = "changed"
	got, ok := defs.Get("staking")
	require.True(t, ok)
	require.Equal(t, uint32(100), got.StartDay, "a later change to the caller's slice changes nothing")
	require.Equal(t, "staking.validator", got.RewardTypes[0].Id)
	got.RewardTypes[0].Id = "mutated"
	again, _ := defs.Get("staking")
	require.Equal(t, "staking.validator", again.RewardTypes[0].Id, "Get returns a copy")
	require.True(t, defs.Has("network"))
	require.False(t, defs.Has("other"))
	rt, typ, ok := defs.RewardType("network.node")
	require.True(t, ok)
	require.Equal(t, "network", typ)
	require.Equal(t, "since", rt.AttributeFields[0].Name)
	_, _, ok = defs.RewardType("network.other")
	require.False(t, ok)

	// A reward type is usable for its own type, through its last date.
	require.True(t, defs.RewardTypeUsable("staking", "staking.delegator", 150))
	require.False(t, defs.RewardTypeUsable("staking", "staking.delegator", 151))
	require.True(t, defs.RewardTypeUsable("staking", "staking.validator", 10_000))
	require.False(t, defs.RewardTypeUsable("network", "staking.validator", 100), "another type's reward type")
	require.False(t, defs.RewardTypeUsable("staking", "staking.unknown", 100))

	var zero types.TypeDefinitions
	require.Equal(t, 0, zero.Len())
	require.False(t, zero.Has("network"))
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

// TestValidateTypeDefinitions covers the start-up rules that need no state:
// malformed and repeated ids among them.
func TestValidateTypeDefinitions(t *testing.T) {
	require.NoError(t, types.ValidateTypeDefinitions(codedTypes()))
	require.NoError(t, types.ValidateTypeDefinitions(nil))
	cases := map[string]func([]types.DistributionType) []types.DistributionType{
		"type id malformed": func(d []types.DistributionType) []types.DistributionType { d[0].Id = "Staking"; return d },
		"type id empty":     func(d []types.DistributionType) []types.DistributionType { d[0].Id = ""; return d },
		"type id too long":  func(d []types.DistributionType) []types.DistributionType { d[0].Id = strings.Repeat("a", 33); return d },
		"type id repeated": func(d []types.DistributionType) []types.DistributionType {
			return append(d, types.DistributionType{Id: "network", StartDay: 5})
		},
		"start day 0":      func(d []types.DistributionType) []types.DistributionType { d[0].StartDay = 0; return d },
		"end before start": func(d []types.DistributionType) []types.DistributionType { d[1].EndDay = 99; return d },
		"description too long": func(d []types.DistributionType) []types.DistributionType {
			d[0].Description = strings.Repeat("x", types.MaxDescriptionBytes+1)
			return d
		},
		"reward id malformed": func(d []types.DistributionType) []types.DistributionType {
			d[0].RewardTypes[0].Id = "staking.Validator"
			return d
		},
		"reward id without its type's prefix": func(d []types.DistributionType) []types.DistributionType {
			d[0].RewardTypes[0].Id = "stakingx.validator"
			return d
		},
		"reward id only the prefix": func(d []types.DistributionType) []types.DistributionType {
			d[0].RewardTypes[0].Id = "staking."
			return d
		},
		"reward id repeated in a type": func(d []types.DistributionType) []types.DistributionType {
			d[0].RewardTypes[1].Id = "staking.validator"
			return d
		},
		"reward end before type start": func(d []types.DistributionType) []types.DistributionType {
			d[0].RewardTypes[1].EndDay = 99
			return d
		},
		"too many reward types": func(d []types.DistributionType) []types.DistributionType {
			d[0].RewardTypes = nil
			for i := 0; i <= types.MaxRewardTypesPerDistributionType; i++ {
				d[0].RewardTypes = append(d[0].RewardTypes, types.RewardType{Id: fmt.Sprintf("staking.r%d", i), ClaimRule: noneRule()})
			}
			return d
		},
		"attribute field unnamed": func(d []types.DistributionType) []types.DistributionType {
			d[0].RewardTypes[0].AttributeFields = []types.AttributeField{{Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
			return d
		},
		"attribute field repeated": func(d []types.DistributionType) []types.DistributionType {
			f := types.AttributeField{Name: "a", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}
			d[0].RewardTypes[0].AttributeFields = []types.AttributeField{f, f}
			return d
		},
		"attribute kind unspecified": func(d []types.DistributionType) []types.DistributionType {
			d[0].RewardTypes[0].AttributeFields = []types.AttributeField{{Name: "a"}}
			return d
		},
		"claim rule unspecified": func(d []types.DistributionType) []types.DistributionType {
			d[0].RewardTypes[0].ClaimRule = types.ClaimRule{}
			return d
		},
		"license hold without license type": func(d []types.DistributionType) []types.DistributionType {
			d[1].RewardTypes[0].ClaimRule.LicenseType = ""
			return d
		},
		"license hold date field not a date": func(d []types.DistributionType) []types.DistributionType {
			d[1].RewardTypes[0].AttributeFields[0].Kind = types.AttributeKind_ATTRIBUTE_KIND_UINT
			return d
		},
		"license hold date field missing": func(d []types.DistributionType) []types.DistributionType {
			d[1].RewardTypes[0].ClaimRule.DateField = "other"
			return d
		},
	}
	for name, mutate := range cases {
		err := types.ValidateTypeDefinitions(mutate(codedTypes()))
		require.ErrorIs(t, err, types.ErrInvalidTypeConfig, name)
		_, err = types.NewTypeDefinitions(mutate(codedTypes()))
		require.ErrorIs(t, err, types.ErrInvalidTypeConfig, name)
	}
	// A reward type id repeated across types is caught by the prefix rule
	// before the uniqueness rule can see it, so both are covered by it.
	many := make([]types.DistributionType, types.MaxDistributionTypes+1)
	for i := range many {
		many[i] = types.DistributionType{Id: fmt.Sprintf("t%d", i), StartDay: 1}
	}
	require.ErrorIs(t, types.ValidateTypeDefinitions(many), types.ErrInvalidTypeConfig, "too many types")
	require.NoError(t, types.ValidateTypeDefinitions(many[:types.MaxDistributionTypes]))
}

// TestCheckTypesAgainstState covers each start-up rule that needs state.
func TestCheckTypesAgainstState(t *testing.T) {
	defs, err := types.NewTypeDefinitions(codedTypes())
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

	// A reward type's last date before its type's newest distribution;
	// on it is fine (above, staking.delegator ends on 150).
	rewardPast := map[string]types.DayRange{"network": {First: 100, Last: 200}, "staking": {First: 100, Last: 151}}
	err = types.CheckTypesAgainstState(defs, both, rewardPast)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, `reward type "staking.delegator" has last date 1970-05-31 in code, before the newest distribution of "staking", 1970-06-01`)
}

// TestCheckNewTypeStartDays: a type with no state record starts after the
// last day recorded; a type with one is not checked.
func TestCheckNewTypeStartDays(t *testing.T) {
	defs, err := types.NewTypeDefinitions(codedTypes())
	require.NoError(t, err)
	require.NoError(t, types.CheckNewTypeStartDays(defs, nil, 99))
	err = types.CheckNewTypeStartDays(defs, nil, 100)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, `distribution type "network" is new in code and starts on 1970-04-11, not after 1970-04-11`)
	err = types.CheckNewTypeStartDays(defs, []string{"network"}, 150)
	require.ErrorContains(t, err, `distribution type "staking" is new in code`)
	require.NoError(t, types.CheckNewTypeStartDays(defs, []string{"network", "staking"}, 150))
}

// TestCheckStartDaysAfter: before the first block, every type starts after
// the day before the genesis block's.
func TestCheckStartDaysAfter(t *testing.T) {
	defs, err := types.NewTypeDefinitions(codedTypes())
	require.NoError(t, err)
	require.NoError(t, types.CheckStartDaysAfter(defs, 99))
	err = types.CheckStartDaysAfter(defs, 100)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, "the last day before the first block")
}
