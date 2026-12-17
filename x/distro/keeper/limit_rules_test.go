package keeper_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The chain records no decimals and never asks the rules for any (D-170,
// D-189): rules a software upgrade changes to other decimals are used as
// they are, and their figures, here truncated to precision 8 of 19
// decimals, are the chain's limits. Whether the rules are
// written for the reward coin's decimals is the network's tests' to check
// (limits.CheckNetwork). A restart logs nothing about them.
func TestLimitRulesDecimalsNotChecked(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, 2, countDistributions(t, f))
	before, err := queryServer(f).Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-20"})
	require.NoError(t, err)

	f.Rules.BaseDecimals = 19
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	require.Equal(t, 4, countDistributions(t, f))
	after, err := queryServer(f).Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-20"})
	require.NoError(t, err)
	require.False(t, before.Allocation.Equal(after.Allocation), "the rules' own figures, truncated in 19 decimals")

	f.SetTypes(f.Types...)
	f.Logs.Reset()
	require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(13).WithBlockTime(at(t, "2026-11-16T00:00:06Z"))))
	require.Empty(t, ruleLogs(t, f))
}

// misbehavingRules is a LimitRules that gives an allocation of
// 1,000 tokens and no reward-type limits until bad is set, then the figures
// bad returns.
type misbehavingRules struct {
	bad func() (math.Int, []types.RewardTypeLimit, error)
}

func (r *misbehavingRules) Allocation(context.Context, string, uint32, uint32) (math.Int, error) {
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

func (r *misbehavingRules) RewardTypeLimits(context.Context, string, uint32, uint32) ([]types.RewardTypeLimit, error) {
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
		network := keepertest.Type{DistributionType: types.DistributionType{Id: "network", StartDay: day(t, "2026-11-14")}, RewardTypes: []types.AlgorithmRewardType{
			{Id: "network.a"}, {Id: "network.b"}}}
		staking := keepertest.Type{DistributionType: types.DistributionType{Id: "staking", StartDay: day(t, "2026-11-14")}, RewardTypes: []types.AlgorithmRewardType{
			{Id: "staking.a"}}}
		// Genesis import refuses it.
		rules := &misbehavingRules{bad: bad}
		f := keepertest.NewFixtureWithRules(t, rules)
		f.SetTypes(network, staking)
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		requireRegistered(t, f.Keeper.InitGenesis(f.Ctx, gs), types.ErrInvalidLimitRule)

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
	f.SetTypes(keepertest.Type{DistributionType: types.DistributionType{Id: "network", StartDay: day(t, "2026-11-14")}, RewardTypes: []types.AlgorithmRewardType{
		{Id: "network.a"}, {Id: "network.b"}}})
	require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(101).WithBlockTime(at(t, "2026-11-14T11:00:00Z"))))
	r, err := queryServer(f).Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-14"})
	require.NoError(t, err)
	require.Len(t, r.RewardTypeLimits, 2)
	require.Equal(t, math.NewIntWithDecimal(500, 18), r.RewardTypeLimits[0].Amount)
}
