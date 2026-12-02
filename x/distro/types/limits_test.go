package types_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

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

// TSC (Specification §12.4): origin 2025-03-29 (day 20,176), 10,500,000 TSC
// per 1,461-day cycle halving, 18 decimals, precision 8, 80/20 split,
// staking's Standard and Extended limits 0.50 each.
func tscBase() types.BaseSchedule {
	return types.BaseSchedule{OriginDay: 20176, CycleAmount: amt("10500000000000000000000000"), CycleDays: 1461, DecayNumerator: 1, DecayDenominator: 2}
}

func tscTypes() []types.DistributionType {
	return []types.DistributionType{
		{Id: "network", StartDay: 20176, Enabled: true, LimitRules: []types.LimitRule{{FromDay: 20176, Base: tscBase(), Shares: []math.LegacyDec{dec("0.80")}}}},
		{Id: "staking", StartDay: 20176, Enabled: true, LimitRules: []types.LimitRule{{FromDay: 20176, Base: tscBase(), Shares: []math.LegacyDec{dec("0.20")},
			RewardTypeLimits: []types.RewardTypeLimit{
				{Id: "standard", Share: dec("0.50"), RewardTypes: []string{"staking.validator", "staking.delegator"}},
				{Id: "extended", Share: dec("0.50"), RewardTypes: []string{"staking.extended.delegator"}},
			}}}},
	}
}

func TestTSCAllocations(t *testing.T) {
	ts := tscTypes()
	require.NoError(t, types.CheckCrossTypeLimits(ts), "0.80 + 0.20 = 1 passes (DV2.R42 AC1)")

	// Expected values computed independently (exact integers in Python) and
	// matching the plan: 7,186.85831622; 5,749.48665297; 1,437.37166324;
	// 718.68583162.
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
		b, err := types.BaseAmount(tscBase(), c.day, 18, 8)
		require.NoError(t, err)
		require.Equal(t, c.base, b.String(), "base day %d", c.day)

		n, err := types.ComputeAllocation(ts[0].LimitRules, c.day, 18, 8)
		require.NoError(t, err)
		require.Equal(t, c.network, n.Amount.String(), "network day %d", c.day)

		s, err := types.ComputeAllocation(ts[1].LimitRules, c.day, 18, 8)
		require.NoError(t, err)
		require.Equal(t, c.staking, s.Amount.String(), "staking day %d", c.day)
		require.Len(t, s.RewardTypeLimits, 2)
		require.Equal(t, c.standard, s.RewardTypeLimits[0].Amount.String())
		require.Equal(t, c.extended, s.RewardTypeLimits[1].Amount.String())
		// DV2.R39 AC1: every allocation is a multiple of 10^10 base units.
		require.True(t, n.Amount.Mod(math.NewInt(10_000_000_000)).IsZero())
	}

	// A third type with 0.10 on the same base is rejected (DV2.R42 AC2).
	third := types.DistributionType{Id: "extra", StartDay: 20200, LimitRules: []types.LimitRule{{FromDay: 20200, Base: tscBase(), Shares: []math.LegacyDec{dec("0.10")}}}}
	require.ErrorIs(t, types.CheckCrossTypeLimits(append(tscTypes(), third)), types.ErrInvalidLimitRule)
}

// Example network B, invented to exercise what TSC does not: 6 decimals,
// precision 4, a 365-day cycle decaying by 3/4, a type with two shares
// applied in order, a later rule changing one type's share, and a
// reward-type limit.
func bBase() types.BaseSchedule {
	return types.BaseSchedule{OriginDay: 20454, CycleAmount: amt("3333333333333"), CycleDays: 365, DecayNumerator: 3, DecayDenominator: 4}
}

func bTypes() []types.DistributionType {
	return []types.DistributionType{
		{Id: "operators", StartDay: 20454, LimitRules: []types.LimitRule{
			{FromDay: 20454, Base: bBase(), Shares: []math.LegacyDec{dec("0.6")}},
			{FromDay: 21000, Base: bBase(), Shares: []math.LegacyDec{dec("0.55")}},
		}},
		{Id: "validators", StartDay: 20454, LimitRules: []types.LimitRule{
			{FromDay: 20454, Base: bBase(), Shares: []math.LegacyDec{dec("0.25"), dec("0.8")},
				RewardTypeLimits: []types.RewardTypeLimit{{Id: "commission", Share: dec("0.7"), RewardTypes: []string{"validators.commission"}}}},
		}},
		{Id: "community", StartDay: 20454, LimitRules: []types.LimitRule{
			{FromDay: 20454, Base: bBase(), Shares: []math.LegacyDec{dec("0.15")}},
		}},
	}
}

func TestNetworkBAllocations(t *testing.T) {
	bt := bTypes()
	require.NoError(t, types.CheckCrossTypeLimits(bt))
	for _, ty := range bt {
		require.NoError(t, types.ValidateLimitRules(ty.StartDay, ty.LimitRules), ty.Id)
	}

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
		b, err := types.BaseAmount(bBase(), c.day, 6, 4)
		require.NoError(t, err)
		require.Equal(t, c.base, b.String(), "base day %d", c.day)
		for i, want := range []string{c.operators, c.validators, c.community} {
			a, err := types.ComputeAllocation(bt[i].LimitRules, c.day, 6, 4)
			require.NoError(t, err)
			require.Equal(t, want, a.Amount.String(), "%s day %d", bt[i].Id, c.day)
			if i == 1 {
				require.Equal(t, c.commission, a.RewardTypeLimits[0].Amount.String())
			}
		}
	}

	// Raising community to 0.25 makes 0.6 + 0.2 + 0.25 = 1.05: rejected.
	over := bTypes()
	over[2].LimitRules[0].Shares = []math.LegacyDec{dec("0.25")}
	require.ErrorIs(t, types.CheckCrossTypeLimits(over), types.ErrInvalidLimitRule)
	// Only the overlapping range counts: a type with a different base is
	// independent of the others.
	other := bTypes()
	other[2].LimitRules[0].Base.CycleDays = 366
	other[2].LimitRules[0].Shares = []math.LegacyDec{dec("1")}
	require.NoError(t, types.CheckCrossTypeLimits(other))
	// The check covers later ranges too: a rule from day 21000 that pushes the
	// sum over 1 is rejected even though the first range passes.
	late := bTypes()
	late[0].LimitRules[1].Shares = []math.LegacyDec{dec("0.7")}
	require.ErrorIs(t, types.CheckCrossTypeLimits(late), types.ErrInvalidLimitRule)
}

func TestTruncP(t *testing.T) {
	v, err := types.TruncP(amt("123456789").BigInt(), 6, 4)
	require.NoError(t, err)
	require.Equal(t, "123456700", v.String())
	v, err = types.TruncP(amt("5").BigInt(), 0, 0)
	require.NoError(t, err)
	require.Equal(t, "5", v.String())
	_, err = types.TruncP(amt("5").BigInt(), 6, 8)
	require.ErrorIs(t, err, types.ErrInvalidPrecision)
	_, err = types.ComputeAllocation(tscTypes()[0].LimitRules, 20175, 18, 8)
	require.ErrorIs(t, err, types.ErrInvalidLimitRule, "no rule before the first from_day")
}

// One test per DV2.R41 condition.
func TestLimitRuleValidation(t *testing.T) {
	good := func() types.LimitRule {
		return types.LimitRule{FromDay: 20500, Base: bBase(), Shares: []math.LegacyDec{dec("0.5")},
			RewardTypeLimits: []types.RewardTypeLimit{
				{Id: "a", Share: dec("0.6"), RewardTypes: []string{"x.a"}},
				{Id: "b", Share: dec("0.4"), RewardTypes: []string{"x.b"}},
			}}
	}
	require.NoError(t, types.ValidateLimitRule(good()))
	bad := map[string]func(*types.LimitRule){
		"cycle_days < 1":          func(r *types.LimitRule) { r.Base.CycleDays = 0 },
		"decay numerator 0":       func(r *types.LimitRule) { r.Base.DecayNumerator = 0 },
		"numerator > denominator": func(r *types.LimitRule) { r.Base.DecayNumerator = 5 },
		"origin after from_day":   func(r *types.LimitRule) { r.Base.OriginDay = 20501 },
		"no shares":               func(r *types.LimitRule) { r.Shares = nil },
		"share 0":                 func(r *types.LimitRule) { r.Shares = []math.LegacyDec{dec("0")} },
		"share over 1":            func(r *types.LimitRule) { r.Shares = []math.LegacyDec{dec("1.000000000000000001")} },
		"limit shares over 1":     func(r *types.LimitRule) { r.RewardTypeLimits[1].Share = dec("0.41") },
		"overlapping reward types": func(r *types.LimitRule) {
			r.RewardTypeLimits[1].RewardTypes = []string{"x.b", "x.a"}
		},
		"limit share 0": func(r *types.LimitRule) { r.RewardTypeLimits[0].Share = dec("0") },
	}
	for name, mutate := range bad {
		r := good()
		mutate(&r)
		require.ErrorIs(t, types.ValidateLimitRule(r), types.ErrInvalidLimitRule, name)
	}
	// Share of exactly 1 is valid.
	r := good()
	r.Shares = []math.LegacyDec{dec("1")}
	require.NoError(t, types.ValidateLimitRule(r))

	// Reward types belonging to another distribution type.
	owner := func(id string) (string, bool) { return map[string]string{"x.a": "other"}[id], id == "x.a" }
	require.ErrorIs(t, types.ValidateRewardTypeOwnership("mine", []types.LimitRule{good()}, owner), types.ErrInvalidLimitRule)
	require.NoError(t, types.ValidateRewardTypeOwnership("other", []types.LimitRule{good()}, owner))

	// Type-level rules: at least one; first from_day <= start_day; increasing.
	require.ErrorIs(t, types.ValidateLimitRules(20500, nil), types.ErrInvalidLimitRule)
	require.ErrorIs(t, types.ValidateLimitRules(20499, []types.LimitRule{good()}), types.ErrInvalidLimitRule)
	require.ErrorIs(t, types.ValidateLimitRules(20500, []types.LimitRule{good(), good()}), types.ErrInvalidLimitRule)
}

func TestDates(t *testing.T) {
	d, err := types.DayFromDate("2025-03-29")
	require.NoError(t, err)
	require.Equal(t, uint32(20176), d)
	require.Equal(t, "2025-03-29", types.DateFromDay(20176))
	for _, bad := range []string{"", "2025-3-29", "2025-02-30", "29/03/2025", "1969-12-31"} {
		_, err := types.DayFromDate(bad)
		require.ErrorIs(t, err, types.ErrInvalidDate, bad)
	}
}

// The lists governance writes and the module reads unmetered are bounded.
func TestListMaximums(t *testing.T) {
	base := types.BaseSchedule{OriginDay: 100, CycleAmount: math.NewInt(1_000_000), CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2}
	rule := func(from uint32) types.LimitRule {
		return types.LimitRule{FromDay: from, Shares: []math.LegacyDec{dec("0.5")}, Base: base}
	}
	shares := func(n int) types.LimitRule {
		r := rule(100)
		r.Shares = nil
		for i := 0; i < n; i++ {
			r.Shares = append(r.Shares, dec("1"))
		}
		return r
	}
	require.NoError(t, types.ValidateLimitRule(shares(types.MaxSharesPerRule)))
	require.ErrorIs(t, types.ValidateLimitRule(shares(types.MaxSharesPerRule+1)), types.ErrInvalidLimitRule)

	limits := func(n int) types.LimitRule {
		r := rule(100)
		for i := 0; i < n; i++ {
			r.RewardTypeLimits = append(r.RewardTypeLimits, types.RewardTypeLimit{
				Id: fmt.Sprintf("l%d", i), Share: dec("0.01"), RewardTypes: []string{fmt.Sprintf("rt.%d", i)},
			})
		}
		return r
	}
	require.NoError(t, types.ValidateLimitRule(limits(types.MaxRewardTypeLimitsPerRule)))
	require.ErrorIs(t, types.ValidateLimitRule(limits(types.MaxRewardTypeLimitsPerRule+1)), types.ErrInvalidLimitRule)

	covered := func(n int) types.LimitRule {
		r := rule(100)
		l := types.RewardTypeLimit{Id: "all", Share: dec("0.5")}
		for i := 0; i < n; i++ {
			l.RewardTypes = append(l.RewardTypes, fmt.Sprintf("rt.%d", i))
		}
		r.RewardTypeLimits = []types.RewardTypeLimit{l}
		return r
	}
	longID := rule(100)
	longID.RewardTypeLimits = []types.RewardTypeLimit{{Id: strings.Repeat("a", types.MaxNameBytes), Share: dec("0.5"), RewardTypes: []string{"rt.0"}}}
	require.NoError(t, types.ValidateLimitRule(longID))
	longID.RewardTypeLimits[0].Id += "a"
	require.ErrorIs(t, types.ValidateLimitRule(longID), types.ErrInvalidLimitRule)

	require.NoError(t, types.ValidateLimitRule(covered(types.MaxRewardTypesPerLimit)))
	require.ErrorIs(t, types.ValidateLimitRule(covered(types.MaxRewardTypesPerLimit+1)), types.ErrInvalidLimitRule)

	rules := func(n int) []types.LimitRule {
		out := make([]types.LimitRule, n)
		for i := range out {
			out[i] = rule(100 + uint32(i))
		}
		return out
	}
	require.NoError(t, types.ValidateLimitRules(100, rules(types.MaxLimitRulesPerType)))
	require.ErrorIs(t, types.ValidateLimitRules(100, rules(types.MaxLimitRulesPerType+1)), types.ErrInvalidLimitRule)
}

// With two groups of types over the limit, the cross-type error names the
// same group every time.
func TestCrossTypeErrorIsStable(t *testing.T) {
	typ := func(id string, cycle int64) types.DistributionType {
		return types.DistributionType{Id: id, StartDay: 100, Enabled: true, LimitRules: []types.LimitRule{{
			FromDay: 100, Shares: []math.LegacyDec{dec("0.6")},
			Base: types.BaseSchedule{OriginDay: 100, CycleAmount: math.NewInt(cycle), CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2},
		}}}
	}
	// a1+a2 share one base and sum to 1.2; b1+b2 share another and do too.
	all := []types.DistributionType{typ("a1", 1000), typ("a2", 1000), typ("b1", 2000), typ("b2", 2000)}
	first := types.CheckCrossTypeLimits(all)
	require.ErrorIs(t, first, types.ErrInvalidLimitRule)
	for i := 0; i < 50; i++ {
		require.EqualError(t, types.CheckCrossTypeLimits(all), first.Error())
	}
}

// A schedule or rule that would divide by zero is an error, not a panic, on
// both entry points: BaseAmount on its own, and ComputeAllocation, which
// validates the whole rule once.
func TestInvalidScheduleIsAnErrorNotAPanic(t *testing.T) {
	good := types.BaseSchedule{OriginDay: 100, CycleAmount: math.NewInt(1_000_000), CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2}
	_, err := types.BaseAmount(good, 100, 6, 6)
	require.NoError(t, err)

	for name, mutate := range map[string]func(*types.BaseSchedule){
		"zero cycle days":        func(b *types.BaseSchedule) { b.CycleDays = 0 },
		"zero decay denominator": func(b *types.BaseSchedule) { b.DecayDenominator = 0 },
		"zero decay numerator":   func(b *types.BaseSchedule) { b.DecayNumerator = 0 },
		"nil cycle amount":       func(b *types.BaseSchedule) { b.CycleAmount = math.Int{} },
	} {
		bad := good
		mutate(&bad)
		require.NotPanics(t, func() {
			_, err := types.BaseAmount(bad, 100, 6, 6)
			require.ErrorIs(t, err, types.ErrInvalidLimitRule, name)
		}, name)
		rules := []types.LimitRule{{FromDay: 100, Shares: []math.LegacyDec{dec("0.5")}, Base: bad}}
		require.NotPanics(t, func() {
			_, err := types.ComputeAllocation(rules, 100, 6, 6)
			require.ErrorIs(t, err, types.ErrInvalidLimitRule, name)
		}, name)
	}

	// A rule with a nil share is refused before it is multiplied.
	rules := []types.LimitRule{{FromDay: 100, Shares: []math.LegacyDec{{}}, Base: good}}
	require.NotPanics(t, func() {
		_, err := types.ComputeAllocation(rules, 100, 6, 6)
		require.ErrorIs(t, err, types.ErrInvalidLimitRule)
	})
}
