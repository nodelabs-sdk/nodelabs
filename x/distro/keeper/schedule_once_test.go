package keeper_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// throughRules answers ScheduledEmissionThrough for day with answer, and
// everything else from LimitRules.
type throughRules struct {
	types.LimitRules
	day    uint32
	answer func() (math.Int, error)
}

func (r *throughRules) ScheduledEmissionThrough(ctx context.Context, day uint32) (math.Int, error) {
	if day == r.day {
		return r.answer()
	}
	return r.LimitRules.ScheduledEmissionThrough(ctx, day)
}

// A paying claim, and the Totals query, ask the rules for the schedule's
// total through yesterday once, though two checks use it when supply.check
// is on: the schedule's emission since the earliest start date and the
// supply limit. An answer the module cannot use (an error, a panic, a nil
// or a negative amount) fails the claim with ErrLimitUnavailable naming the
// total through yesterday, with supply.check on or off, and the query
// reports it in schedule_error with no amounts.
func TestScheduleThroughYesterdayAskedOnce(t *testing.T) {
	const when = "2026-11-25T01:00:00Z"
	y := day(t, "2026-11-24")
	supplyCheck := func(on bool) func(c *types.Config) {
		return func(c *types.Config) {
			c.Supply = types.SupplyConfig{Check: on, Base: math.NewIntWithDecimal(1, 30), MaxSupply: math.ZeroInt()}
		}
	}
	for _, on := range []bool{true, false} {
		rc := newRulesChain(t)
		rc.setConfig(supplyCheck(on))
		calls := 0
		rc.Rules.BeforeSchedule = func(_ context.Context, d uint32, through bool) error {
			if through && d == y {
				calls++
			}
			return nil
		}
		_, err := rc.claim(t, when, claimOf(sample.AccAddress(), rc.tr15.item(9)))
		require.NoError(t, err)
		require.Equal(t, 1, calls, "supply.check %t: one ask of the total through yesterday per paying claim", on)

		calls = 0
		res, err := queryServer(rc.Fixture).Totals(rc.tx(t, when), &types.QueryTotalsRequest{})
		require.NoError(t, err)
		require.Equal(t, 1, calls, "supply.check %t: one ask in the Totals query", on)
		require.NotNil(t, res.ScheduledEmission)
		require.Equal(t, on, res.SupplyLimit != nil)
	}

	for name, answer := range map[string]func() (math.Int, error){
		"error":    func() (math.Int, error) { return math.Int{}, errors.New("through broken") },
		"panic":    func() (math.Int, error) { panic("through") },
		"nil":      func() (math.Int, error) { return math.Int{}, nil },
		"negative": func() (math.Int, error) { return math.NewInt(-1), nil },
	} {
		for _, on := range []bool{true, false} {
			rc := newRulesChain(t)
			rc.setConfig(supplyCheck(on))
			inner := *rc.Rules
			rc.Rules.Override = &throughRules{LimitRules: &inner, day: y, answer: answer}
			minted := rc.Bank.Minted
			_, err := rc.claim(t, when, claimOf(sample.AccAddress(), rc.tr15.item(9)))
			require.ErrorIs(t, err, types.ErrLimitUnavailable, "%s, supply.check %t", name, on)
			require.ErrorContains(t, err, "the scheduled emission through 2026-11-24", "%s, supply.check %t", name, on)
			require.Equal(t, minted, rc.Bank.Minted)

			res, err := queryServer(rc.Fixture).Totals(rc.tx(t, when), &types.QueryTotalsRequest{})
			require.NoError(t, err)
			require.Contains(t, res.ScheduleError, "the scheduled emission through 2026-11-24", "%s, supply.check %t", name, on)
			require.Nil(t, res.ScheduledEmission)
			require.Nil(t, res.SupplyLimit)
		}
	}
}
