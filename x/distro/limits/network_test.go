package limits_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// tscTypes is the network and staking types tscRules covers, from
// 2026-11-14 (day 20,406).
func tscTypes() []types.DistributionType {
	none := types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_NONE}
	rt := func(id string) types.RewardType { return types.RewardType{Id: id, ClaimRule: none} }
	return []types.DistributionType{
		{Id: "network", StartDay: 20406, RewardTypes: []types.RewardType{rt("network.node.lite"), rt("network.node.trust")}},
		{Id: "staking", StartDay: 20406, RewardTypes: []types.RewardType{rt("staking.delegator"), rt("staking.extended.delegator"), rt("staking.validator")}},
	}
}

// tscGenesis is a genesis for tscTypes: base_decimals 18 and version 1
// from their start day.
func tscGenesis() *types.GenesisState {
	gs := types.DefaultGenesis()
	gs.EmissionSettings.BaseDecimals = 18
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, EffectiveDay: 20406, FormatVersion: 1}}
	return gs
}

// CheckNetwork passes TSC's types, rules and genesis, and reports each kind
// of mistake a network could make: types sharing a schedule that could
// exceed it, from the start or from a later rule; a type the rules do not
// cover, or cover only from after its start; rules for a type not in code; a
// reward-type limit naming another type's reward type, in a later rule too;
// types the module refuses; and, with a genesis, base_decimals other than
// the rules', no version by a type's start, and an invalid genesis; and in
// the rules, a precision step above base_decimals and types whose
// allocations together pass the scheduled emission (D-165, D-170). A rule after a type's end_day is
// not checked against it.
func TestCheckNetwork(t *testing.T) {
	require.NoError(t, limits.CheckNetwork(tscTypes(), tscRules(), tscGenesis()))
	require.NoError(t, limits.CheckNetwork(tscTypes(), tscRules(), nil))

	later := func(r limits.Rule, from uint32) limits.Rule {
		r.FromDay = from
		return r
	}
	for name, c := range map[string]struct {
		change func(ts []types.DistributionType, r *limits.Rules, gs *types.GenesisState) []types.DistributionType
		want   string
	}{
		"shares exceed the schedule": {func(ts []types.DistributionType, r *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			r.Types["staking"][0].Shares = []math.LegacyDec{dec("0.30")}
			return ts
		}, "limit rules"},
		"a later rule exceeds the schedule": {func(ts []types.DistributionType, r *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			s := later(r.Types["staking"][0], 21000)
			s.Shares = []math.LegacyDec{dec("0.25")}
			r.Types["staking"] = append(r.Types["staking"], s)
			return ts
		}, "limit rules"},
		"a type not covered": {func(ts []types.DistributionType, r *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			delete(r.Types, "staking")
			return ts
		}, `distribution type "staking": no limit rule applies on its start_day 2025-11-14`},
		"covered only after its start": {func(ts []types.DistributionType, r *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			r.Types["network"][0].FromDay = 20407
			return ts
		}, `distribution type "network": no limit rule applies on its start_day`},
		"rules for a type not in code": {func(ts []types.DistributionType, _ *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			return ts[:1]
		}, `limit rules name distribution type "staking", which is not in code`},
		"a limit naming another type's reward type": {func(ts []types.DistributionType, r *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			r.Types["staking"][0].RewardTypeLimits[1].RewardTypes = []string{"network.node.lite"}
			return ts
		}, `reward-type limit "extended" naming "network.node.lite", which is not one of its reward types`},
		"a later rule's limit naming an unknown reward type": {func(ts []types.DistributionType, r *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			s := later(r.Types["staking"][0], 21000)
			s.RewardTypeLimits = []types.RewardTypeLimit{{ID: "all", Share: dec("1"), RewardTypes: []string{"staking.gone"}}}
			r.Types["staking"] = append(r.Types["staking"], s)
			return ts
		}, `the rule from 2027-07-01 has reward-type limit "all" naming "staking.gone"`},
		"types the module refuses": {func(ts []types.DistributionType, _ *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			ts[1].RewardTypes[0].Id = "network.delegator"
			return ts
		}, "distribution types"},
		"base_decimals differ": {func(ts []types.DistributionType, _ *limits.Rules, gs *types.GenesisState) []types.DistributionType {
			gs.EmissionSettings.BaseDecimals = 6
			return ts
		}, "the limit rules are written for 18 base decimals, genesis has base_decimals 6"},
		"no version by a type's start": {func(ts []types.DistributionType, _ *limits.Rules, gs *types.GenesisState) []types.DistributionType {
			gs.AlgorithmVersions[0].EffectiveDay = 20407
			return ts
		}, `no algorithm version takes effect by distribution type "network"'s start_day`},
		"a precision step above base_decimals": {func(ts []types.DistributionType, r *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			r.Precision = append(r.Precision, limits.PrecisionStep{FromDay: 20500, Decimals: 19})
			return ts
		}, "precision step 1 has 19 decimal places, more than base_decimals 18"},
		"allocations over the scheduled emission": {func(ts []types.DistributionType, r *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			r.Emission.CycleAmount = r.Emission.CycleAmount.QuoRaw(2)
			return ts
		}, "are over the scheduled emission"},
		"a later rule over the scheduled emission": {func(ts []types.DistributionType, r *limits.Rules, _ *types.GenesisState) []types.DistributionType {
			// A rule on another schedule escapes CheckShares; the schedule
			// check still finds it.
			s := later(r.Types["staking"][0], 21000)
			s.Base.CycleAmount = s.Base.CycleAmount.MulRaw(2)
			r.Types["staking"] = append(r.Types["staking"], s)
			return ts
		}, "on 2027-07-01 the types' allocations together"},
		"an invalid genesis": {func(ts []types.DistributionType, _ *limits.Rules, gs *types.GenesisState) []types.DistributionType {
			gs.Params.Voting.Groups.License.Enabled = false
			gs.Params.Voting.Groups.Validator.Enabled = false
			return ts
		}, "genesis: no voter group is enabled"},
	} {
		t.Run(name, func(t *testing.T) {
			ts, r, gs := tscTypes(), tscRules(), tscGenesis()
			ts = c.change(ts, &r, gs)
			require.ErrorContains(t, limits.CheckNetwork(ts, r, gs), c.want)
		})
	}

	t.Run("a rule after the type's end_day", func(t *testing.T) {
		ts, r := tscTypes(), tscRules()
		ts[1].EndDay = 20999
		s := r.Types["staking"][0]
		s.FromDay = 21000
		s.RewardTypeLimits = []types.RewardTypeLimit{{ID: "all", Share: dec("1"), RewardTypes: []string{"staking.gone"}}}
		r.Types["staking"] = append(r.Types["staking"], s)
		require.NoError(t, limits.CheckNetwork(ts, r, tscGenesis()))
	})

	t.Run("a rule from the type's end_day is checked", func(t *testing.T) {
		ts, r := tscTypes(), tscRules()
		ts[1].EndDay = 21000
		s := r.Types["staking"][0]
		s.FromDay = 21000
		s.RewardTypeLimits = []types.RewardTypeLimit{{ID: "all", Share: dec("1"), RewardTypes: []string{"staking.gone"}}}
		r.Types["staking"] = append(r.Types["staking"], s)
		require.ErrorContains(t, limits.CheckNetwork(ts, r, tscGenesis()), `naming "staking.gone"`)
	})

	t.Run("a rule replaced on the type's start_day is not checked against it", func(t *testing.T) {
		// staking's first rule, from 2025-03-29, names a reward type staking
		// does not have; the second, from its start_day, replaces it, so the
		// first never applies to staking.
		ts, r := tscTypes(), tscRules()
		old := r.Types["staking"][0]
		old.RewardTypeLimits = []types.RewardTypeLimit{{ID: "all", Share: dec("1"), RewardTypes: []string{"staking.gone"}}}
		current := r.Types["staking"][0]
		current.FromDay = ts[1].StartDay
		r.Types["staking"] = []limits.Rule{old, current}
		require.NoError(t, limits.CheckNetwork(ts, r, tscGenesis()))
		// One day later, the first rule applies on the start day.
		r.Types["staking"][1].FromDay = ts[1].StartDay + 1
		require.ErrorContains(t, limits.CheckNetwork(ts, r, tscGenesis()), `naming "staking.gone"`)
	})

	t.Run("every problem is reported", func(t *testing.T) {
		r := tscRules()
		delete(r.Types, "network")
		r.Types["other"] = r.Types["staking"]
		err := limits.CheckNetwork(tscTypes(), r, nil)
		require.ErrorContains(t, err, `distribution type "network": no limit rule applies`)
		require.ErrorContains(t, err, `limit rules name distribution type "other"`)
	})
}
