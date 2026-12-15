package keeper_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// decimalsGenesis is a genesis with base_decimals stored and version 1 at
// precision from 2026-10-01. withType defines the network type from
// 2026-11-01 in f's code.
func decimalsGenesis(t *testing.T, f *keepertest.Fixture, stored, precision uint32, withType bool) *types.GenesisState {
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = stored
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, EffectiveDay: day(t, "2026-10-01")}}
	if withType {
		f.SetTypes(tscType(t, "network"))
	}
	return gs
}

// The rules report the decimals they are written in, and genesis import
// refuses them unless they equal the stored base_decimals; the first block
// after a start that adds a type logs the mismatch and goes on. Rules for 18 decimals
// on a chain of 6 would give allocations 10^12 too large; rules for 6 on a
// chain of 18 are caught by truncation only when a figure is not round; and
// rules for 19 on a chain of 18 pass truncation always.
func TestLimitRulesDecimalsMustMatch(t *testing.T) {
	// The type added in code after the first block starts on that block's
	// day, the first not yet recorded, as a new type must.
	addedType := tscType(t, "network")
	addedType.StartDay = day(t, "2026-11-14")
	for _, c := range []struct{ rules, stored, precision uint32 }{
		{rules: 18, stored: 6, precision: 4},
		{rules: 6, stored: 18, precision: 4},
		{rules: 19, stored: 18, precision: 8},
	} {
		want := mismatch(c.rules, c.stored)

		// Genesis import with a type.
		f := keepertest.NewFixture(t)
		f.Rules.BaseDecimals = c.rules
		err := f.Keeper.InitGenesis(f.Ctx, decimalsGenesis(t, f, c.stored, c.precision, true))
		require.ErrorIs(t, err, types.ErrInvalidLimitRule)
		require.ErrorContains(t, err, want)

		// A type added in code to a chain that imported none: the first
		// block after the start logs the mismatch and runs.
		f = keepertest.NewFixture(t)
		f.Rules.BaseDecimals = c.rules
		require.NoError(t, f.Keeper.InitGenesis(f.Ctx, decimalsGenesis(t, f, c.stored, c.precision, false)), "no type, so the rules are not asked")
		f.Ctx = block(t, f, 1, at(t, "2026-11-14T10:00:00Z"))
		f.SetTypes(addedType)
		f.Logs.Reset()
		require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(2).WithBlockTime(at(t, "2026-11-14T10:00:05Z"))))
		logs := ruleLogs(t, f)
		require.NotEmpty(t, logs)
		require.Equal(t, "decimals", logs[0].Reason)
		require.Contains(t, logs[0].Detail, want)

		// Equal decimals are accepted both ways.
		f = keepertest.NewFixture(t)
		f.Rules.BaseDecimals = c.stored
		require.NoError(t, f.Keeper.InitGenesis(f.Ctx, decimalsGenesis(t, f, c.stored, c.precision, true)))
		f = keepertest.NewFixture(t)
		f.Rules.BaseDecimals = c.stored
		require.NoError(t, f.Keeper.InitGenesis(f.Ctx, decimalsGenesis(t, f, c.stored, c.precision, false)))
		f.Ctx = block(t, f, 1, at(t, "2026-11-14T10:00:00Z"))
		f.SetTypes(addedType)
		block(t, f, 2, at(t, "2026-11-14T10:00:05Z"))
	}
}

// Rules changed under a running chain, by a software upgrade, to other
// decimals: the chain carries on and creates its dates, since nothing is
// asked of the rules at creation, but every read of the limits fails with
// ErrLimitUnavailable and the clear message. A restart logs the mismatch and
// carries on.
func TestLimitRulesDecimalsChangedLater(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, 2, countDistributions(t, f))

	f.Rules.BaseDecimals = 6
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	require.Equal(t, 4, countDistributions(t, f))

	_, err := queryServer(f).Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-20"})
	require.ErrorIs(t, err, types.ErrLimitUnavailable)
	require.ErrorContains(t, err, mismatch(6, 18))
	le, ok := types.AsLimitError(err)
	require.True(t, ok)
	require.Equal(t, types.LimitReasonError, le.Reason)

	// A restart logs them and carries on.
	f.SetTypes(f.Types...)
	f.Logs.Reset()
	require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(13).WithBlockTime(at(t, "2026-11-16T00:00:06Z"))))
	logs := ruleLogs(t, f)
	require.NotEmpty(t, logs)
	require.Equal(t, "decimals", logs[0].Reason)
	require.Contains(t, logs[0].Detail, mismatch(6, 18))
}

func mismatch(rules, stored uint32) string {
	return fmt.Sprintf("the limit rules are written for %d base decimals but the module's base_decimals is %d", rules, stored)
}

// misbehavingRules is a LimitRules that gives 18 decimals, an allocation of
// 1,000 tokens and no reward-type limits until bad is set, then the figures
// bad returns.
type misbehavingRules struct {
	bad func() (math.Int, []types.RewardTypeLimit, error)
}

func (r *misbehavingRules) Decimals() uint32 { return 18 }

func (r *misbehavingRules) Allocation(context.Context, string, uint32, types.AlgorithmVersion) (math.Int, error) {
	if r.bad == nil {
		return math.NewIntWithDecimal(1000, 18), nil
	}
	a, _, err := r.bad()
	return a, err
}

// ScheduledEmission is a schedule far above any allocation: 10^30 a day.
func (r *misbehavingRules) ScheduledEmission(context.Context, uint32) (math.Int, error) {
	return math.NewIntWithDecimal(1, 30), nil
}

func (r *misbehavingRules) ScheduledEmissionThrough(_ context.Context, day uint32) (math.Int, error) {
	return math.NewIntWithDecimal(1, 30).MulRaw(int64(day) + 1), nil
}

func (r *misbehavingRules) RewardTypeLimits(context.Context, string, uint32, types.AlgorithmVersion) ([]types.RewardTypeLimit, error) {
	if r.bad == nil {
		return nil, nil
	}
	_, l, _ := r.bad()
	return l, nil
}

// Whatever an app's rules return, genesis import refuses an answer the
// module cannot use on a type's first date, a restart logs it, and once the
// chain runs, the same answer makes the limits unavailable
// (ErrLimitUnavailable, reason error) without stopping a block.
func TestMisbehavingLimitRules(t *testing.T) {
	good := math.NewIntWithDecimal(1000, 18)
	half := math.LegacyMustNewDecFromStr("0.5")
	limit := func(id string, share math.LegacyDec, rts ...string) types.RewardTypeLimit {
		return types.RewardTypeLimit{ID: id, Share: share, RewardTypes: rts}
	}
	for name, bad := range map[string]func() (math.Int, []types.RewardTypeLimit, error){
		"negative allocation": func() (math.Int, []types.RewardTypeLimit, error) { return math.NewInt(-1), nil, nil },
		"nil allocation":      func() (math.Int, []types.RewardTypeLimit, error) { return math.Int{}, nil, nil },
		"allocation error":    func() (math.Int, []types.RewardTypeLimit, error) { return math.Int{}, nil, errors.New("no figure") },
		"share over 1": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("a", math.LegacyMustNewDecFromStr("1.5"), "network.a")}, nil
		},
		"zero share": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("a", math.LegacyZeroDec(), "network.a")}, nil
		},
		"nil share": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("a", math.LegacyDec{}, "network.a")}, nil
		},
		"shares over 1": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("a", half, "network.a"), limit("b", math.LegacyMustNewDecFromStr("0.6"), "network.b")}, nil
		},
		"empty limit id": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("", half, "network.a")}, nil
		},
		"invalid reward type": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("a", half, "Not Valid")}, nil
		},
		"reward type in two limits": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("a", half, "network.a"), limit("b", half, "network.a")}, nil
		},
		"limit naming no reward type": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("a", half)}, nil
		},
		"limit naming another type's reward type": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("a", half, "staking.a")}, nil
		},
		"limit naming an undefined reward type": func() (math.Int, []types.RewardTypeLimit, error) {
			return good, []types.RewardTypeLimit{limit("a", half, "network.c")}, nil
		},
	} {
		network := keepertest.Type{DistributionType: types.DistributionType{Id: "network", StartDay: day(t, "2026-11-14")}, RewardTypes: []types.RewardType{
			{Id: "network.a", ClaimRule: noneRule()}, {Id: "network.b", ClaimRule: noneRule()}}}
		staking := keepertest.Type{DistributionType: types.DistributionType{Id: "staking", StartDay: day(t, "2026-11-14")}, RewardTypes: []types.RewardType{
			{Id: "staking.a", ClaimRule: noneRule()}}}
		// Genesis import refuses it.
		rules := &misbehavingRules{bad: bad}
		f := keepertest.NewFixtureWithRules(t, rules)
		f.SetTypes(network, staking)
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		gs.EmissionSettings.BaseDecimals = 18
		gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, EffectiveDay: day(t, "2026-11-01")}}
		requireRegistered(t, f.Keeper.InitGenesis(f.Ctx, gs), types.ErrInvalidTypeConfig)

		// A restart that adds the types logs it, and the block runs.
		f = configuredWith(t, keepertest.NewFixtureWithRules(t, rules))
		f.SetTypes(network, staking)
		f.Logs.Reset()
		require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(101).WithBlockTime(at(t, "2026-11-14T11:00:00Z"))), name)
		require.NotEmpty(t, ruleLogs(t, f), name)
		var err error

		// Added while the rules were good, then changed: the next block
		// runs, and the limits are unavailable.
		rules = &misbehavingRules{}
		f = configuredWith(t, keepertest.NewFixtureWithRules(t, rules))
		f.SetTypes(network, staking)
		require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(101).WithBlockTime(at(t, "2026-11-14T11:00:00Z"))), name)
		rules.bad = bad
		ctx := f.Ctx.WithBlockHeight(102).WithBlockTime(at(t, "2026-11-15T00:00:01Z"))
		require.NotPanics(t, func() { err = f.Keeper.BeginBlock(ctx) }, name)
		require.NoError(t, err, name)
		_, err = queryServer(f).Limits(ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-14"})
		require.ErrorIs(t, err, types.ErrLimitUnavailable, name)
		le, ok := types.AsLimitError(err)
		require.True(t, ok, name)
		require.Equal(t, types.LimitReasonError, le.Reason, name)
	}
}

// The same rules with limits naming only the type's own reward types are
// usable: the reward-type check is on what the type defines.
func TestLimitRulesNamingOwnRewardTypes(t *testing.T) {
	half := math.LegacyMustNewDecFromStr("0.5")
	rules := &misbehavingRules{bad: func() (math.Int, []types.RewardTypeLimit, error) {
		return math.NewIntWithDecimal(1000, 18), []types.RewardTypeLimit{
			{ID: "a", Share: half, RewardTypes: []string{"network.a"}}, {ID: "b", Share: half, RewardTypes: []string{"network.b"}}}, nil
	}}
	f := configuredWith(t, keepertest.NewFixtureWithRules(t, rules))
	f.SetTypes(keepertest.Type{DistributionType: types.DistributionType{Id: "network", StartDay: day(t, "2026-11-14")}, RewardTypes: []types.RewardType{
		{Id: "network.a", ClaimRule: noneRule()}, {Id: "network.b", ClaimRule: noneRule()}}})
	require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(101).WithBlockTime(at(t, "2026-11-14T11:00:00Z"))))
	r, err := queryServer(f).Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-14"})
	require.NoError(t, err)
	require.Len(t, r.RewardTypeLimits, 2)
	require.Equal(t, math.NewIntWithDecimal(500, 18), r.RewardTypeLimits[0].Amount)
}
