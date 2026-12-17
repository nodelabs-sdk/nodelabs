package limits_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func dec(s string) math.LegacyDec { return math.LegacyMustNewDecFromStr(s) }
func amt(s string) math.Int {
	v, ok := math.NewIntFromString(s)
	if !ok {
		panic(s)
	}
	return v
}

// TSC's schedule, the Technical reference's worked example: origin
// 2025-03-29 (day 20,176), 10,500,000 TSC per 1,461-day cycle halving, 18
// decimals, precision 8, an 80/20 split between network and staking, and
// staking's Standard and Extended limits at 0.50 each.
func tscBase() limits.Schedule {
	return limits.Schedule{OriginDay: 20176, CycleAmount: amt("10500000000000000000000000"), CycleDays: 1461, DecayNumerator: 1, DecayDenominator: 2}
}

func tscRules() limits.Rules {
	return limits.Rules{BaseDecimals: 18, Precision: limits.FixedPrecision(8), Emission: tscBase(), Types: map[string][]limits.Rule{
		"network": {{FromDay: 20176, Base: tscBase(), Shares: []math.LegacyDec{dec("0.80")}}},
		"staking": {{FromDay: 20176, Base: tscBase(), Shares: []math.LegacyDec{dec("0.20")},
			RewardTypeLimits: []types.RewardTypeLimit{
				{ID: "standard", Share: dec("0.50"), RewardTypes: []string{"staking.validator", "staking.delegator"}},
				{ID: "extended", Share: dec("0.50"), RewardTypes: []string{"staking.extended.delegator"}},
			}}},
	}}
}

// TSC's allocation figures reproduce exactly through a LimitRules
// implementation, including the reward-type limits the module works out from
// the shares it returns.
func TestTSCAllocationsThroughLimitRules(t *testing.T) {
	var lr types.LimitRules = tscRules()
	require.NoError(t, tscRules().Validate(), "0.80 + 0.20 = 1 passes")
	ctx := context.Background()

	// Expected values computed independently (exact integers in Python):
	// 7,186.85831622; 5,749.48665297; 1,437.37166324; 718.68583162.
	cases := []struct {
		day                                        uint32
		base, network, staking, standard, extended string
	}{
		{20176, "7186858316220000000000", "5749486652970000000000", "1437371663240000000000", "718685831620000000000", "718685831620000000000"},
		{21636, "7186858316220000000000", "5749486652970000000000", "1437371663240000000000", "718685831620000000000", "718685831620000000000"}, // last day of cycle 1
		{21637, "3593429158110000000000", "2874743326480000000000", "718685831620000000000", "359342915810000000000", "359342915810000000000"},  // first halving
		{23098, "1796714579050000000000", "1437371663240000000000", "359342915810000000000", "179671457900000000000", "179671457900000000000"},
	}
	for _, c := range cases {
		b, err := limits.BaseAmount(tscBase(), c.day, 18, 8)
		require.NoError(t, err)
		require.Equal(t, c.base, b.String(), "base day %d", c.day)

		n, err := lr.Allocation(ctx, "network", c.day, atPrecision(8))
		require.NoError(t, err)
		require.Equal(t, c.network, n.String(), "network day %d", c.day)

		s, err := lr.Allocation(ctx, "staking", c.day, atPrecision(8))
		require.NoError(t, err)
		require.Equal(t, c.staking, s.String(), "staking day %d", c.day)

		rtl, err := lr.RewardTypeLimits(ctx, "staking", c.day, atPrecision(0))
		require.NoError(t, err)
		require.Len(t, rtl, 2)
		standard, err := limits.ApplyShare(s, rtl[0].Share, 18, 8)
		require.NoError(t, err)
		extended, err := limits.ApplyShare(s, rtl[1].Share, 18, 8)
		require.NoError(t, err)
		require.Equal(t, c.standard, standard.String())
		require.Equal(t, c.extended, extended.String())

		none, err := lr.RewardTypeLimits(ctx, "network", c.day, atPrecision(0))
		require.NoError(t, err)
		require.Empty(t, none)
		// Every allocation is a multiple of 10^10 base units: truncated to 8
		// of 18 decimals by the rules (D-170).
		require.NoError(t, types.ValidateAllocation(n))
		require.True(t, n.ModRaw(1e10).IsZero())
		require.True(t, s.ModRaw(1e10).IsZero())
	}

	// A third type with 0.10 on the same schedule is rejected.
	over := tscRules()
	over.Types["extra"] = []limits.Rule{{FromDay: 20200, Base: tscBase(), Shares: []math.LegacyDec{dec("0.10")}}}
	require.ErrorIs(t, over.Validate(), types.ErrInvalidLimitRule)

	// A type the rules do not name, and a day before the first rule, are
	// errors, so registration can refuse them.
	_, err := lr.Allocation(ctx, "other", 20176, atPrecision(8))
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)
	_, err = lr.Allocation(ctx, "network", 20175, atPrecision(8))
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)
	_, err = lr.RewardTypeLimits(ctx, "other", 20176, atPrecision(0))
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)
}

// Example network B, invented to exercise what TSC does not: 6 decimals,
// precision 4, a 365-day cycle decaying by 3/4, a type with two shares
// applied in order, a later rule changing one type's share, and a
// reward-type limit.
func bBase() limits.Schedule {
	return limits.Schedule{OriginDay: 20454, CycleAmount: amt("3333333333333"), CycleDays: 365, DecayNumerator: 3, DecayDenominator: 4}
}

func bRules() limits.Rules {
	return limits.Rules{BaseDecimals: 6, Precision: limits.FixedPrecision(4), Emission: bBase(), Types: map[string][]limits.Rule{
		"operators": {
			{FromDay: 20454, Base: bBase(), Shares: []math.LegacyDec{dec("0.6")}},
			{FromDay: 21000, Base: bBase(), Shares: []math.LegacyDec{dec("0.55")}},
		},
		"validators": {
			{FromDay: 20454, Base: bBase(), Shares: []math.LegacyDec{dec("0.25"), dec("0.8")},
				RewardTypeLimits: []types.RewardTypeLimit{{ID: "commission", Share: dec("0.7"), RewardTypes: []string{"validators.commission"}}}},
		},
		"community": {
			{FromDay: 20454, Base: bBase(), Shares: []math.LegacyDec{dec("0.15")}},
		},
	}}
}

func TestNetworkBAllocations(t *testing.T) {
	rules := bRules()
	require.NoError(t, rules.Validate())
	ctx := context.Background()

	cases := []struct {
		day                                                uint32
		base, operators, validators, commission, community string
	}{
		{20454, "9132420000", "5479452000", "1826484000", "1278538800", "1369863000"},
		{20818, "9132420000", "5479452000", "1826484000", "1278538800", "1369863000"}, // last day of cycle 0
		{20819, "6849315000", "4109589000", "1369862900", "958904000", "1027397200"},  // cycle 1, before the operators rule from day 21000
		{21184, "5136986300", "2825342400", "1027397200", "719178000", "770547900"},   // cycle 2, operators at 0.55
		{20454 + 365*256, "0", "0", "0", "0", "0"},                                    // n >= 256
	}
	for _, c := range cases {
		b, err := limits.BaseAmount(bBase(), c.day, 6, 4)
		require.NoError(t, err)
		require.Equal(t, c.base, b.String(), "base day %d", c.day)
		for id, want := range map[string]string{"operators": c.operators, "validators": c.validators, "community": c.community} {
			a, err := rules.Allocation(ctx, id, c.day, atPrecision(4))
			require.NoError(t, err)
			require.Equal(t, want, a.String(), "%s day %d", id, c.day)
			if id == "validators" {
				rtl, err := rules.RewardTypeLimits(ctx, id, c.day, atPrecision(0))
				require.NoError(t, err)
				commission, err := limits.ApplyShare(a, rtl[0].Share, 6, 4)
				require.NoError(t, err)
				require.Equal(t, c.commission, commission.String())
			}
		}
	}

	// Raising community to 0.25 makes 0.6 + 0.2 + 0.25 = 1.05: rejected.
	over := bRules()
	over.Types["community"][0].Shares = []math.LegacyDec{dec("0.25")}
	require.ErrorIs(t, over.Validate(), types.ErrInvalidLimitRule)
	// Only types on one schedule add up: a type with a different schedule is
	// independent of the others.
	other := bRules()
	other.Types["community"][0].Base.CycleDays = 366
	other.Types["community"][0].Shares = []math.LegacyDec{dec("1")}
	require.NoError(t, other.Validate())
	// The check covers later ranges too: a rule from day 21000 that pushes the
	// sum over 1 is rejected even though the first range passes.
	late := bRules()
	late.Types["operators"][1].Shares = []math.LegacyDec{dec("0.7")}
	require.ErrorIs(t, late.Validate(), types.ErrInvalidLimitRule)
}

func TestTruncP(t *testing.T) {
	v, err := limits.TruncP(amt("123456789").BigInt(), 6, 4)
	require.NoError(t, err)
	require.Equal(t, "123456700", v.String())
	v, err = limits.TruncP(amt("5").BigInt(), 0, 0)
	require.NoError(t, err)
	require.Equal(t, "5", v.String())
	_, err = limits.TruncP(amt("5").BigInt(), 6, 8)
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)
}

// Base decimals above MaxBaseDecimals are refused: by Validate, and by
// TruncP and every function that reaches it, before 10 is raised to a power
// of the decimals: 18 is accepted (D-196), 19 and 4,000,000,000 are not.
// 19 comes first, so that with the bound removed the test fails at once
// rather than computing 10^4,000,000,000.
func TestBaseDecimalsBound(t *testing.T) {
	require.Equal(t, uint32(18), uint32(limits.MaxBaseDecimals))
	r := tscRules()
	r.BaseDecimals = 18
	require.NoError(t, r.Validate())
	v, err := limits.TruncP(amt("5").BigInt(), 18, 0)
	require.NoError(t, err)
	require.Equal(t, "0", v.String())
	ctx := context.Background()
	one := amt("1000000000000000000")
	// Every function that reaches the bound accepts 18.
	_, err = limits.ApplyShare(one, dec("0.5"), 18, 0)
	require.NoError(t, err)
	_, err = limits.BaseAmount(tscBase(), 20176, 18, 0)
	require.NoError(t, err)
	_, err = limits.EmissionThrough(tscBase(), limits.FixedPrecision(0), 20176, 18)
	require.NoError(t, err)
	_, err = limits.Allocation(r.Types["network"][0], 20176, 18, 0)
	require.NoError(t, err)
	_, err = r.Allocation(ctx, "network", 20176, 1)
	require.NoError(t, err)
	_, err = r.ScheduledEmission(ctx, 20176)
	require.NoError(t, err)
	_, err = r.ScheduledEmissionThrough(ctx, 20176)
	require.NoError(t, err)
	for _, d := range []uint32{19, 4_000_000_000} {
		want := fmt.Sprintf("base_decimals %d is more than 18", d)
		r := tscRules()
		r.BaseDecimals = d
		check := func(name string, err error) {
			t.Helper()
			require.ErrorIs(t, err, types.ErrInvalidLimitRule, "%s at %d", name, d)
			require.ErrorContains(t, err, want, "%s at %d", name, d)
		}
		check("Validate", r.Validate())
		_, err := limits.TruncP(amt("5").BigInt(), d, 0)
		check("TruncP", err)
		_, err = limits.ApplyShare(one, dec("0.5"), d, 0)
		check("ApplyShare", err)
		_, err = limits.BaseAmount(tscBase(), 20176, d, 0)
		check("BaseAmount", err)
		_, err = limits.EmissionThrough(tscBase(), limits.FixedPrecision(0), 20176, d)
		check("EmissionThrough", err)
		_, err = limits.Allocation(r.Types["network"][0], 20176, d, 0)
		check("Allocation", err)
		_, err = r.Allocation(ctx, "network", 20176, 1)
		check("Rules.Allocation", err)
		_, err = r.ScheduledEmission(ctx, 20176)
		check("Rules.ScheduledEmission", err)
		_, err = r.ScheduledEmissionThrough(ctx, 20176)
		check("Rules.ScheduledEmissionThrough", err)
	}
	// The keeper applies limit shares with no truncation: 0 and 0.
	v2, err := limits.ApplyShare(amt("7"), dec("0.5"), 0, 0)
	require.NoError(t, err)
	require.Equal(t, "3", v2.String())
}

// One test per rule condition.
func TestRuleValidation(t *testing.T) {
	good := func() limits.Rule {
		return limits.Rule{FromDay: 20500, Base: bBase(), Shares: []math.LegacyDec{dec("0.5")},
			RewardTypeLimits: []types.RewardTypeLimit{
				{ID: "a", Share: dec("0.6"), RewardTypes: []string{"x.a"}},
				{ID: "b", Share: dec("0.4"), RewardTypes: []string{"x.b"}},
			}}
	}
	require.NoError(t, limits.ValidateRule(good()))
	bad := map[string]func(*limits.Rule){
		"cycle_days < 1":          func(r *limits.Rule) { r.Base.CycleDays = 0 },
		"decay numerator 0":       func(r *limits.Rule) { r.Base.DecayNumerator = 0 },
		"numerator > denominator": func(r *limits.Rule) { r.Base.DecayNumerator = 5 },
		"origin after from_day":   func(r *limits.Rule) { r.Base.OriginDay = 20501 },
		"no shares":               func(r *limits.Rule) { r.Shares = nil },
		"share 0":                 func(r *limits.Rule) { r.Shares = []math.LegacyDec{dec("0")} },
		"share over 1":            func(r *limits.Rule) { r.Shares = []math.LegacyDec{dec("1.000000000000000001")} },
		"limit shares over 1":     func(r *limits.Rule) { r.RewardTypeLimits[1].Share = dec("0.41") },
		"overlapping reward types": func(r *limits.Rule) {
			r.RewardTypeLimits[1].RewardTypes = []string{"x.b", "x.a"}
		},
		"limit share 0":   func(r *limits.Rule) { r.RewardTypeLimits[0].Share = dec("0") },
		"limit id empty":  func(r *limits.Rule) { r.RewardTypeLimits[0].ID = "" },
		"limit id twice":  func(r *limits.Rule) { r.RewardTypeLimits[1].ID = "a" },
		"bad reward type": func(r *limits.Rule) { r.RewardTypeLimits[0].RewardTypes = []string{"X"} },
		"no reward types": func(r *limits.Rule) { r.RewardTypeLimits[0].RewardTypes = nil },
	}
	for name, mutate := range bad {
		r := good()
		mutate(&r)
		require.ErrorIs(t, limits.ValidateRule(r), types.ErrInvalidLimitRule, name)
	}
	// A share of exactly 1 is valid.
	r := good()
	r.Shares = []math.LegacyDec{dec("1")}
	require.NoError(t, limits.ValidateRule(r))

	// Type-level rules: at least one, increasing from_day.
	require.ErrorIs(t, limits.ValidateRules(nil), types.ErrInvalidLimitRule)
	require.ErrorIs(t, limits.ValidateRules([]limits.Rule{good(), good()}), types.ErrInvalidLimitRule)
	require.NoError(t, limits.ValidateRules([]limits.Rule{good()}))
}

// The lists the module reads unmetered are bounded.
func TestListMaximums(t *testing.T) {
	base := limits.Schedule{OriginDay: 100, CycleAmount: math.NewInt(1_000_000), CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2}
	rule := func(from uint32) limits.Rule {
		return limits.Rule{FromDay: from, Shares: []math.LegacyDec{dec("0.5")}, Base: base}
	}
	shares := func(n int) limits.Rule {
		r := rule(100)
		r.Shares = nil
		for i := 0; i < n; i++ {
			r.Shares = append(r.Shares, dec("1"))
		}
		return r
	}
	require.NoError(t, limits.ValidateRule(shares(limits.MaxSharesPerRule)))
	require.ErrorIs(t, limits.ValidateRule(shares(limits.MaxSharesPerRule+1)), types.ErrInvalidLimitRule)

	withLimits := func(n int) limits.Rule {
		r := rule(100)
		for i := 0; i < n; i++ {
			r.RewardTypeLimits = append(r.RewardTypeLimits, types.RewardTypeLimit{
				ID: fmt.Sprintf("l%d", i), Share: dec("0.01"), RewardTypes: []string{fmt.Sprintf("rt.%d", i)},
			})
		}
		return r
	}
	require.NoError(t, limits.ValidateRule(withLimits(types.MaxRewardTypeLimits)))
	require.ErrorIs(t, limits.ValidateRule(withLimits(types.MaxRewardTypeLimits+1)), types.ErrInvalidLimitRule)

	covered := func(n int) limits.Rule {
		r := rule(100)
		l := types.RewardTypeLimit{ID: "all", Share: dec("0.5")}
		for i := 0; i < n; i++ {
			l.RewardTypes = append(l.RewardTypes, fmt.Sprintf("rt.%d", i))
		}
		r.RewardTypeLimits = []types.RewardTypeLimit{l}
		return r
	}
	require.NoError(t, limits.ValidateRule(covered(types.MaxRewardTypesPerLimit)))
	require.ErrorIs(t, limits.ValidateRule(covered(types.MaxRewardTypesPerLimit+1)), types.ErrInvalidLimitRule)

	longID := rule(100)
	longID.RewardTypeLimits = []types.RewardTypeLimit{{ID: strings.Repeat("a", types.MaxNameBytes), Share: dec("0.5"), RewardTypes: []string{"rt.0"}}}
	require.NoError(t, limits.ValidateRule(longID))
	longID.RewardTypeLimits[0].ID += "a"
	require.ErrorIs(t, limits.ValidateRule(longID), types.ErrInvalidLimitRule)

	many := func(n int) []limits.Rule {
		out := make([]limits.Rule, n)
		for i := range out {
			out[i] = rule(100 + uint32(i))
		}
		return out
	}
	require.NoError(t, limits.ValidateRules(many(limits.MaxRulesPerType)))
	require.ErrorIs(t, limits.ValidateRules(many(limits.MaxRulesPerType+1)), types.ErrInvalidLimitRule)
}

// With two groups of types over the limit, the error names the same group
// every time.
func TestCheckSharesErrorIsStable(t *testing.T) {
	typ := func(cycle int64) []limits.Rule {
		return []limits.Rule{{FromDay: 100, Shares: []math.LegacyDec{dec("0.6")},
			Base: limits.Schedule{OriginDay: 100, CycleAmount: math.NewInt(cycle), CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2}}}
	}
	// a1+a2 share one schedule and sum to 1.2; b1+b2 share another and do too.
	all := map[string][]limits.Rule{"a1": typ(1000), "a2": typ(1000), "b1": typ(2000), "b2": typ(2000)}
	first := limits.CheckShares(all)
	require.ErrorIs(t, first, types.ErrInvalidLimitRule)
	for i := 0; i < 50; i++ {
		require.EqualError(t, limits.CheckShares(all), first.Error())
	}
}

// A schedule or rule that would divide by zero is an error, not a panic, on
// both entry points: BaseAmount on its own, and Allocation, which validates
// the whole rule first.
func TestInvalidScheduleIsAnErrorNotAPanic(t *testing.T) {
	good := limits.Schedule{OriginDay: 100, CycleAmount: math.NewInt(1_000_000), CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2}
	_, err := limits.BaseAmount(good, 100, 6, 6)
	require.NoError(t, err)

	for name, mutate := range map[string]func(*limits.Schedule){
		"zero cycle days":        func(b *limits.Schedule) { b.CycleDays = 0 },
		"zero decay denominator": func(b *limits.Schedule) { b.DecayDenominator = 0 },
		"zero decay numerator":   func(b *limits.Schedule) { b.DecayNumerator = 0 },
		"nil cycle amount":       func(b *limits.Schedule) { b.CycleAmount = math.Int{} },
	} {
		bad := good
		mutate(&bad)
		require.NotPanics(t, func() {
			_, err := limits.BaseAmount(bad, 100, 6, 6)
			require.ErrorIs(t, err, types.ErrInvalidLimitRule, name)
		}, name)
		rule := limits.Rule{FromDay: 100, Shares: []math.LegacyDec{dec("0.5")}, Base: bad}
		require.NotPanics(t, func() {
			_, err := limits.Allocation(rule, 100, 6, 6)
			require.ErrorIs(t, err, types.ErrInvalidLimitRule, name)
		}, name)
	}

	// A rule with a nil share is refused before it is multiplied.
	rule := limits.Rule{FromDay: 100, Shares: []math.LegacyDec{{}}, Base: good}
	require.NotPanics(t, func() {
		_, err := limits.Allocation(rule, 100, 6, 6)
		require.ErrorIs(t, err, types.ErrInvalidLimitRule)
	})
}

// atPrecision is algorithm 1, as the module passes one to the rules. An
// algorithm has no precision (D-170): p only records the precision the
// rules' own steps give the day, for the reader.
func atPrecision(p uint32) uint32 {
	_ = p
	return 1
}

// Versioned answers each algorithm from its own entry, and an unknown
// algorithm with ErrUnsupportedAlgorithm, never another error.
func TestVersionedRules(t *testing.T) {
	ctx := context.Background()
	v1 := tscRules()
	v2 := tscRules()
	v2.Types["network"] = []limits.Rule{{FromDay: 20176, Base: tscBase(), Shares: []math.LegacyDec{dec("0.5")}}}
	v := limits.Versioned{1: v1, 2: v2}
	require.NoError(t, v.Validate())

	at := func(n uint32) uint32 { return n }
	a1, err := v.Allocation(ctx, "network", 20176, at(1))
	require.NoError(t, err)
	require.Equal(t, "5749486652970000000000", a1.String())
	a2, err := v.Allocation(ctx, "network", 20176, at(2))
	require.NoError(t, err)
	require.Equal(t, "3593429158110000000000", a2.String())
	rtl, err := v.RewardTypeLimits(ctx, "staking", 20176, at(2))
	require.NoError(t, err)
	require.Len(t, rtl, 2)

	_, err = v.Allocation(ctx, "network", 20176, at(3))
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithm)
	_, err = v.RewardTypeLimits(ctx, "staking", 20176, at(3))
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithm)

	// An entry's own error is passed on as it is: it is not an unsupported
	// algorithm.
	_, err = v.Allocation(ctx, "other", 20176, at(1))
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)
	require.NotErrorIs(t, err, types.ErrUnsupportedAlgorithm)
}

// Validate refuses entries in different decimals, an invalid entry, a nil
// entry and no entries.
func TestVersionedRulesValidate(t *testing.T) {
	mixed := limits.Versioned{1: tscRules(), 2: bRules()}
	err := mixed.Validate()
	require.ErrorContains(t, err, "algorithm 2: limit rules in 6 decimals, other algorithms' in 18")

	bad := tscRules()
	bad.Types["extra"] = []limits.Rule{{FromDay: 20200, Base: tscBase(), Shares: []math.LegacyDec{dec("0.10")}}}
	err = limits.Versioned{1: tscRules(), 4: bad}.Validate()
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)
	require.ErrorContains(t, err, "algorithm 4")

	require.ErrorContains(t, limits.Versioned{1: nil}.Validate(), "algorithm 1: no limit rules")
	require.Error(t, limits.Versioned{}.Validate())

	// A nil entry is an unsupported algorithm when asked.
	_, err = limits.Versioned{1: nil}.Allocation(context.Background(), "network", 20176, atPrecision(8))
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithm)
}

// Plain Rules support every algorithm, and give the same answer for each:
// the precision is the rules' own, by date (D-170).
func TestRulesSupportEveryAlgorithm(t *testing.T) {
	ctx := context.Background()
	lr := tscRules()
	for _, n := range []uint32{1, 2, 77} {
		a, err := lr.Allocation(ctx, "network", 20176, n)
		require.NoError(t, err)
		require.Equal(t, "5749486652970000000000", a.String())
	}
	lr.Precision = []limits.PrecisionStep{{FromDay: 0, Decimals: 8}, {FromDay: 20177, Decimals: 2}}
	a, err := lr.Allocation(ctx, "network", 20176, 1)
	require.NoError(t, err)
	require.Equal(t, "5749486652970000000000", a.String(), "8 places on the day before the step")
	a, err = lr.Allocation(ctx, "network", 20177, 1)
	require.NoError(t, err)
	require.Equal(t, "5749480000000000000000", a.String(), "2 places from the step")
}
