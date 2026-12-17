package limits_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// tscTypes is the network and staking types tscRules covers, both listed by
// algorithm 1 from 2025-11-14 (day 20,406), with their reward types.
func tscTypes() types.Definitions {
	cfg := types.DefaultConfig()
	cfg.RewardDenom = "atsc"
	cfg.Voting.Groups.License.Weights = []types.LicenseWeight{{LicenseType: "nano", Weight: math.LegacyOneDec()}}
	return types.Definitions{Config: cfg, Algorithms: tscAlgorithms()}
}

// tscAlgorithms is tscTypes's algorithms, written out: algorithm 1 from day
// 20,406. Each call returns a new copy.
func tscAlgorithms() []types.Algorithm {
	rt := func(id string) types.AlgorithmRewardType { return types.AlgorithmRewardType{Id: id} }
	return []types.Algorithm{{Number: 1, EffectiveDay: 20406, DistributionTypes: []types.AlgorithmDistributionType{
		{Id: "network", RewardTypes: []types.AlgorithmRewardType{rt("network.node.lite"), rt("network.node.trust")}},
		{Id: "staking", RewardTypes: []types.AlgorithmRewardType{rt("staking.delegator"), rt("staking.extended.delegator"), rt("staking.validator")}},
	}}}
}

// tscDecimals is the decimals of TSC's reward coin's base unit, as a
// network states them in its test.
const tscDecimals = 18

// tscGenesis is a genesis for tscTypes.
func tscGenesis() *types.GenesisState {
	return types.DefaultGenesis()
}

// withAlgorithm2 adds algorithm 2 from day 21,000 (2027-07-01) to ts, as
// edit makes it from a copy of algorithm 1, and returns the written-out copy
// to match.
func withAlgorithm2(ts *types.Definitions, edit func(*types.Algorithm)) []types.Algorithm {
	a2 := types.NormalizeAlgorithms(ts.Algorithms[:1])[0]
	a2.Number, a2.EffectiveDay = 2, 21000
	edit(&a2)
	ts.Algorithms = append(ts.Algorithms, a2)
	return types.NormalizeAlgorithms(ts.Algorithms)
}

// CheckNetwork passes TSC's algorithms, rules and genesis, and reports each
// kind of mistake a network could make: algorithms in code that differ from
// the written-out copy; types sharing a schedule that could exceed it, from
// the start or from a later rule; a type the rules do not cover, or cover
// only from after its first date; rules for a type not in code; a
// reward-type limit naming another type's reward type, in a later rule too;
// algorithms the module refuses, a type listed again after an algorithm
// left it out (D-193) included; rules written for other decimals than the
// reward coin's, which the network states; with a genesis, an invalid
// genesis; and in the rules, a precision step above their own decimals and
// types whose allocations together pass the
// scheduled emission (D-165, D-170). A rule after a type's last date is not
// checked against it.
func TestCheckNetwork(t *testing.T) {
	require.NoError(t, limits.CheckNetwork(tscTypes(), tscAlgorithms(), tscRules(), tscDecimals, tscGenesis()))
	require.NoError(t, limits.CheckNetwork(tscTypes(), tscAlgorithms(), tscRules(), tscDecimals, nil))

	later := func(r limits.Rule, from uint32) limits.Rule {
		r.FromDay = from
		return r
	}
	type edit func(ts *types.Definitions, r *limits.Rules, gs *types.GenesisState) []types.Algorithm
	same := func(ts *types.Definitions) []types.Algorithm { return types.NormalizeAlgorithms(ts.Algorithms) }
	for name, c := range map[string]struct {
		change edit
		want   string
	}{
		"shares exceed the schedule": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			r.Types["staking"][0].Shares = []math.LegacyDec{dec("0.30")}
			return same(ts)
		}, "limit rules"},
		"a later rule exceeds the schedule": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			s := later(r.Types["staking"][0], 21000)
			s.Shares = []math.LegacyDec{dec("0.25")}
			r.Types["staking"] = append(r.Types["staking"], s)
			return same(ts)
		}, "limit rules"},
		"a type not covered": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			delete(r.Types, "staking")
			return same(ts)
		}, `distribution type "staking": no limit rule applies on its first date 2025-11-14`},
		"covered only after its first date": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			r.Types["network"][0].FromDay = 20407
			return same(ts)
		}, `distribution type "network": no limit rule applies on its first date`},
		"rules for a type not in code": {func(ts *types.Definitions, _ *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			ts.Algorithms[0].DistributionTypes = ts.Algorithms[0].DistributionTypes[:1]
			return same(ts)
		}, `limit rules name distribution type "staking", which no algorithm in code lists`},
		"a limit naming another type's reward type": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			r.Types["staking"][0].RewardTypeLimits[1].RewardTypes = []string{"network.node.lite"}
			return same(ts)
		}, `reward-type limit "extended" naming "network.node.lite", which no algorithm in code gives it`},
		"a later rule's limit naming an unknown reward type": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			s := later(r.Types["staking"][0], 21000)
			s.RewardTypeLimits = []types.RewardTypeLimit{{ID: "all", Share: dec("1"), RewardTypes: []string{"staking.gone"}}}
			r.Types["staking"] = append(r.Types["staking"], s)
			return same(ts)
		}, `the rule from 2027-07-01 has reward-type limit "all" naming "staking.gone"`},
		"algorithms the module refuses": {func(ts *types.Definitions, _ *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			ts.Algorithms[0].DistributionTypes[1].RewardTypes[0].Id = "network.delegator"
			return same(ts)
		}, "algorithms: "},
		"a type listed again after an algorithm left it out": {func(ts *types.Definitions, _ *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			withAlgorithm2(ts, func(a *types.Algorithm) { a.DistributionTypes = a.DistributionTypes[:1] })
			return withAlgorithm2(ts, func(a *types.Algorithm) { a.Number, a.EffectiveDay = 3, 21100 })
		}, "a type cannot return once an algorithm leaves it out"},
		"rules in other decimals than the reward coin's": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			r.BaseDecimals = 19
			return same(ts)
		}, "the limit rules are written for 19 decimals, the reward coin has 18"},
		"a precision step above base_decimals": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			r.Precision = append(r.Precision, limits.PrecisionStep{FromDay: 20500, Decimals: 19})
			return same(ts)
		}, "precision step 1 has 19 decimal places, more than base_decimals 18"},
		"allocations over the scheduled emission": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			r.Emission.CycleAmount = r.Emission.CycleAmount.QuoRaw(2)
			return same(ts)
		}, "are over the scheduled emission"},
		"a later rule over the scheduled emission": {func(ts *types.Definitions, r *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			// A rule on another schedule escapes CheckShares; the schedule
			// check still finds it.
			s := later(r.Types["staking"][0], 21000)
			s.Base.CycleAmount = s.Base.CycleAmount.MulRaw(2)
			r.Types["staking"] = append(r.Types["staking"], s)
			return same(ts)
		}, "on 2027-07-01 the types' allocations together"},
		"an invalid config": {func(ts *types.Definitions, _ *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			ts.Config.RewardDenom = ""
			return same(ts)
		}, "config: reward_denom is required"},
		"a reward type id over 32 bytes with the limit on": {func(ts *types.Definitions, _ *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			ts.Algorithms[0].DistributionTypes[0].RewardTypes[0].Id = "network.node.thirty_three_bytes_x"
			return same(ts)
		}, "algorithms: "},
		"a limit naming a reward type the day's algorithm drops": {func(ts *types.Definitions, _ *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			// Algorithm 2, from 2027-07-01, drops staking.extended.delegator,
			// which the staking rule still names.
			return withAlgorithm2(ts, func(a *types.Algorithm) {
				st := &a.DistributionTypes[1]
				st.RewardTypes = []types.AlgorithmRewardType{st.RewardTypes[0], st.RewardTypes[2]}
			})
		}, `distribution type "staking" on 2027-07-01: reward-type limit "extended" names "staking.extended.delegator", which algorithm 2 does not give it`},
		"an invalid genesis": {func(ts *types.Definitions, _ *limits.Rules, gs *types.GenesisState) []types.Algorithm {
			gs.Params.Voting.Agents.MaxPerOperator = 0
			return same(ts)
		}, "genesis: voting.agents.max_per_operator"},
		"a config with the license group on and no weights": {func(ts *types.Definitions, _ *limits.Rules, _ *types.GenesisState) []types.Algorithm {
			ts.Config.Voting.Groups.License.Weights = nil
			return same(ts)
		}, "voting.groups.license.weights"},
	} {
		t.Run(name, func(t *testing.T) {
			ts, r, gs := tscTypes(), tscRules(), tscGenesis()
			written := c.change(&ts, &r, gs)
			require.ErrorContains(t, limits.CheckNetwork(ts, written, r, tscDecimals, gs), c.want)
		})
	}

	t.Run("a reward type id over 32 bytes with the limit off", func(t *testing.T) {
		ts := tscTypes()
		ts.Config.Limits.AllowLongRewardTypeIds = true
		ts.Algorithms[0].DistributionTypes[0].RewardTypes[0].Id = "network.node.thirty_three_bytes_x"
		require.NoError(t, limits.CheckNetwork(ts, types.NormalizeAlgorithms(ts.Algorithms), tscRules(), tscDecimals, tscGenesis()))
	})

	// Algorithm 2 from 2027-07-01 leaves staking out: its last date is
	// 2027-06-30.
	leaveOutStaking := func(ts *types.Definitions) []types.Algorithm {
		return withAlgorithm2(ts, func(a *types.Algorithm) { a.DistributionTypes = a.DistributionTypes[:1] })
	}
	t.Run("a rule after the type's last date", func(t *testing.T) {
		ts, r := tscTypes(), tscRules()
		written := leaveOutStaking(&ts)
		s := r.Types["staking"][0]
		s.FromDay = 21000
		s.RewardTypeLimits = []types.RewardTypeLimit{{ID: "all", Share: dec("1"), RewardTypes: []string{"staking.gone"}}}
		r.Types["staking"] = append(r.Types["staking"], s)
		require.NoError(t, limits.CheckNetwork(ts, written, r, tscDecimals, tscGenesis()))
	})

	t.Run("a rule from the type's last date is checked", func(t *testing.T) {
		ts, r := tscTypes(), tscRules()
		written := leaveOutStaking(&ts)
		s := r.Types["staking"][0]
		s.FromDay = 20999
		s.RewardTypeLimits = []types.RewardTypeLimit{{ID: "all", Share: dec("1"), RewardTypes: []string{"staking.gone"}}}
		r.Types["staking"] = append(r.Types["staking"], s)
		require.ErrorContains(t, limits.CheckNetwork(ts, written, r, tscDecimals, tscGenesis()), `naming "staking.gone"`)
	})

	t.Run("a rule replaced on the type's first date is not checked against it", func(t *testing.T) {
		// staking's first rule, from 2025-03-29, names a reward type staking
		// does not have; the second, from its first date, replaces it, so the
		// first never applies to staking.
		ts, r := tscTypes(), tscRules()
		old := r.Types["staking"][0]
		old.RewardTypeLimits = []types.RewardTypeLimit{{ID: "all", Share: dec("1"), RewardTypes: []string{"staking.gone"}}}
		current := r.Types["staking"][0]
		current.FromDay = ts.Algorithms[0].EffectiveDay
		r.Types["staking"] = []limits.Rule{old, current}
		require.NoError(t, limits.CheckNetwork(ts, tscAlgorithms(), r, tscDecimals, tscGenesis()))
		// One day later, the first rule applies on the first date.
		r.Types["staking"][1].FromDay = ts.Algorithms[0].EffectiveDay + 1
		require.ErrorContains(t, limits.CheckNetwork(ts, tscAlgorithms(), r, tscDecimals, tscGenesis()), `naming "staking.gone"`)
	})

	t.Run("every problem is reported", func(t *testing.T) {
		r := tscRules()
		delete(r.Types, "network")
		r.Types["other"] = r.Types["staking"]
		written := tscAlgorithms()
		written[0].EffectiveDay++
		err := limits.CheckNetwork(tscTypes(), written, r, tscDecimals, nil)
		require.ErrorContains(t, err, `distribution type "network": no limit rule applies`)
		require.ErrorContains(t, err, `limit rules name distribution type "other"`)
		require.ErrorContains(t, err, "algorithm 1 differs from the written-out copy: effective date 2025-11-14 in code, 2025-11-15 written out")
	})
}

// CheckAlgorithmsMatch fails, naming the first difference, for every field
// of an algorithm that differs from the written-out copy, and passes when
// only the order of distribution types or reward types differs (D-192).
func TestCheckAlgorithmsMatch(t *testing.T) {
	withFields := func() []types.Algorithm {
		as := tscAlgorithms()
		as[0].DistributionTypes[0].RewardTypes[0].AttributeFields = []types.AttributeField{
			{Name: "region", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE},
			{Name: "uptime", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT, Optional: true},
		}
		return as
	}
	require.NoError(t, limits.CheckAlgorithmsMatch(withFields(), withFields()))
	reordered := withFields()
	dts := reordered[0].DistributionTypes
	dts[0], dts[1] = dts[1], dts[0]
	rts := dts[0].RewardTypes
	rts[0], rts[2] = rts[2], rts[0]
	require.NoError(t, limits.CheckAlgorithmsMatch(withFields(), reordered))

	for name, c := range map[string]struct {
		edit func([]types.Algorithm) []types.Algorithm
		want string
	}{
		"an algorithm missing": {func(as []types.Algorithm) []types.Algorithm { return nil },
			"algorithm 1 is in code but not in the written-out copy"},
		"an extra algorithm": {func(as []types.Algorithm) []types.Algorithm {
			return append(as, types.Algorithm{Number: 2, EffectiveDay: 21000})
		}, "algorithm 2 is in the written-out copy but not in code"},
		"another number": {func(as []types.Algorithm) []types.Algorithm { as[0].Number = 2; return as },
			"algorithm number 1 in code, 2 in the written-out copy"},
		"another effective date": {func(as []types.Algorithm) []types.Algorithm { as[0].EffectiveDay = 20407; return as },
			"effective date 2025-11-14 in code, 2025-11-15 written out"},
		"a type missing": {func(as []types.Algorithm) []types.Algorithm {
			as[0].DistributionTypes = as[0].DistributionTypes[:1]
			return as
		}, `distribution type "staking" is listed in code but not written out`},
		"a reward type missing": {func(as []types.Algorithm) []types.Algorithm {
			as[0].DistributionTypes[1].RewardTypes = as[0].DistributionTypes[1].RewardTypes[:2]
			return as
		}, `reward type "staking.validator" is in code but not written out`},
		"a reward type renamed": {func(as []types.Algorithm) []types.Algorithm {
			as[0].DistributionTypes[0].RewardTypes[1].Id = "network.node.trusted"
			return as
		}, `reward type "network.node.trust" in code where "network.node.trusted" is written out`},
		"a field's name": {func(as []types.Algorithm) []types.Algorithm {
			as[0].DistributionTypes[0].RewardTypes[0].AttributeFields[0].Name = "zone"
			return as
		}, `attribute field 0 is "region" in code, "zone" written out`},
		"a field's kind": {func(as []types.Algorithm) []types.Algorithm {
			as[0].DistributionTypes[0].RewardTypes[0].AttributeFields[1].Kind = types.AttributeKind_ATTRIBUTE_KIND_DATE
			return as
		}, `attribute field "uptime" has kind`},
		"a field's optional flag": {func(as []types.Algorithm) []types.Algorithm {
			as[0].DistributionTypes[0].RewardTypes[0].AttributeFields[1].Optional = false
			return as
		}, `attribute field "uptime" is optional true in code, false written out`},
		"the fields' order": {func(as []types.Algorithm) []types.Algorithm {
			f := as[0].DistributionTypes[0].RewardTypes[0].AttributeFields
			f[0], f[1] = f[1], f[0]
			return as
		}, `attribute field 0 is "region" in code, "uptime" written out`},
		"a field missing": {func(as []types.Algorithm) []types.Algorithm {
			f := &as[0].DistributionTypes[0].RewardTypes[0].AttributeFields
			*f = (*f)[:1]
			return as
		}, `attribute field 1 ("uptime") is in code but not written out`},
	} {
		t.Run(name, func(t *testing.T) {
			err := limits.CheckAlgorithmsMatch(withFields(), c.edit(withFields()))
			require.ErrorContains(t, err, c.want)
		})
	}
}

// CheckNetwork refuses rules written for other decimals than the reward
// coin's, as the network states them in its test, with a genesis or
// without: the chain records no decimals, so nothing else would catch it.
// Rules for 18 decimals on a coin of 6 would give allocations 10^12 too
// large.
func TestCheckNetworkRewardDecimals(t *testing.T) {
	for _, gs := range []*types.GenesisState{nil, tscGenesis()} {
		require.NoError(t, limits.CheckNetwork(tscTypes(), tscAlgorithms(), tscRules(), 18, gs))
		err := limits.CheckNetwork(tscTypes(), tscAlgorithms(), tscRules(), 6, gs)
		require.EqualError(t, err, "the limit rules are written for 18 decimals, the reward coin has 6")
	}
}
