package keeper_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// misbehavingRules is a LimitRules that gives an allocation of 1,000
// tokens until bad is set, then the allocation bad returns. Its schedule is
// far above any allocation: 10^30 a day.
type misbehavingRules struct {
	bad func() (math.Int, error)
}

func (r *misbehavingRules) DistributionTypeAllocationForDay(string, uint32) (math.Int, error) {
	if r.bad == nil {
		return math.NewIntWithDecimal(1000, 18), nil
	}
	return r.bad()
}

func (r *misbehavingRules) AllocationForDay(uint32) (math.Int, error) {
	return math.NewIntWithDecimal(1, 30), nil
}

func (r *misbehavingRules) AllocationThroughDay(day uint32) (math.Int, error) {
	return math.NewIntWithDecimal(1, 30).MulRaw(int64(day) + 1), nil
}

// Whatever an app's rules return, genesis import refuses an answer the
// module cannot use on a type's first date, with ErrInvalidTypeConfig, a
// restart logs it, and once the chain runs, the same answer makes the
// limits unavailable (ErrLimitUnavailable, reason error) without stopping a
// block.
func TestMisbehavingLimitRules(t *testing.T) {
	for name, bad := range map[string]func() (math.Int, error){
		"negative allocation": func() (math.Int, error) { return math.NewInt(-1), nil },
		"nil allocation":      func() (math.Int, error) { return math.Int{}, nil },
		"allocation error":    func() (math.Int, error) { return math.Int{}, errors.New("no figure") },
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
