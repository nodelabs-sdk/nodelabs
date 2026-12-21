package keeper_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// throughRules answers AllocationThroughDay for day with answer, and
// everything else from LimitRules.
type throughRules struct {
	types.LimitRules
	day    uint32
	answer func() (math.Int, error)
}

func (r *throughRules) AllocationThroughDay(day uint32) (math.Int, error) {
	if day == r.day {
		return r.answer()
	}
	return r.LimitRules.AllocationThroughDay(day)
}

// A paying claim, and the Totals query, ask the rules for the schedule's
// total through yesterday once, though two checks use it: the schedule's
// emission since the earliest start date and the supply limit, which is
// always checked (D-164). An answer the module cannot use (an error, a
// panic, a nil or a negative amount) fails the claim with
// ErrLimitUnavailable naming the total through yesterday, and fails the
// query the same way.
func TestScheduleThroughYesterdayAskedOnce(t *testing.T) {
	const when = "2026-11-25T01:00:00Z"
	y := day(t, "2026-11-24")
	{
		rc := newRulesChain(t)
		calls := 0
		rc.Rules.BeforeSchedule = func(d uint32, through bool) error {
			if through && d == y {
				calls++
			}
			return nil
		}
		_, err := rc.claim(t, when, claimOf(sample.AccAddress(), rc.tr15.item(9)))
		require.NoError(t, err)
		require.Equal(t, 1, calls, "one ask of the total through yesterday per paying claim")

		calls = 0
		res, err := queryServer(rc.Fixture).Totals(rc.tx(t, when), &types.QueryTotalsRequest{})
		require.NoError(t, err)
		require.Equal(t, 1, calls, "one ask in the Totals query")
		require.True(t, res.AllocationThroughDay.IsPositive())
		require.NotNil(t, res.SupplyLimit)
		require.Equal(t, res.AllocationThroughDay, *res.SupplyLimit)
	}

	for name, answer := range map[string]func() (math.Int, error){
		"error":    func() (math.Int, error) { return math.Int{}, errors.New("through broken") },
		"panic":    func() (math.Int, error) { panic("through") },
		"nil":      func() (math.Int, error) { return math.Int{}, nil },
		"negative": func() (math.Int, error) { return math.NewInt(-1), nil },
	} {
		{
			rc := newRulesChain(t)
			inner := *rc.Rules
			rc.Rules.Override = &throughRules{LimitRules: &inner, day: y, answer: answer}
			minted := rc.Bank.Minted
			_, err := rc.claim(t, when, claimOf(sample.AccAddress(), rc.tr15.item(9)))
			require.ErrorIs(t, err, types.ErrLimitUnavailable, name)
			require.ErrorContains(t, err, "the allocation through 2026-11-24", name)
			require.Equal(t, minted, rc.Bank.Minted)

			_, err = queryServer(rc.Fixture).Totals(rc.tx(t, when), &types.QueryTotalsRequest{})
			require.ErrorIs(t, err, types.ErrLimitUnavailable, name)
			require.ErrorContains(t, err, "the allocation through 2026-11-24", name)
		}
	}
}
