package limits_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// dayByDay sums ScheduledEmission from from through to, one day at a time:
// what ScheduledEmissionThrough must equal without the loop.
func dayByDay(t *testing.T, r limits.Rules, from, to uint32) math.Int {
	t.Helper()
	total := math.ZeroInt()
	for d := uint64(from); d <= uint64(to); d++ {
		a, err := r.ScheduledEmission(context.Background(), uint32(d))
		require.NoError(t, err)
		total = total.Add(a)
	}
	return total
}

// ScheduledEmissionThrough equals the day-by-day sum of ScheduledEmission
// (D-164, D-166): before the first date (0), across every cycle boundary
// and every precision step, to MaxCycles and far beyond, where the
// schedule pays nothing more.
func TestScheduledEmissionThroughMatchesDayByDay(t *testing.T) {
	ctx := context.Background()
	// A short fixed cycle so every one of the 256 cycles is summed day by
	// day: 7 days, decaying by 2/3, 18 decimals, with precision 2 from the
	// start, one more place every 3 cycles, up to 18, and a step that falls
	// inside a cycle.
	b := limits.Schedule{OriginDay: 1000, CycleAmount: math.NewIntWithDecimal(7_000_000, 18), CycleDays: 7,
		DecayNumerator: 2, DecayDenominator: 3}
	steps, err := limits.PrecisionByCycles(b, 2, 3, 18)
	require.NoError(t, err)
	steps = append(steps[:2:2], append([]limits.PrecisionStep{{FromDay: 1000 + 3*7 + 4, Decimals: 3}}, steps[2:]...)...)
	r := limits.Rules{BaseDecimals: 18, Precision: steps, Emission: b,
		Types: map[string][]limits.Rule{"a": {{FromDay: 1000, Base: b, Shares: []math.LegacyDec{dec("1")}}}}}
	require.NoError(t, r.Validate())

	end := uint32(1000 + 7*limits.MaxCycles + 20)
	running := math.ZeroInt()
	var checked int
	for d := uint32(990); d <= end; d++ {
		if d >= 1000 {
			a, err := r.ScheduledEmission(ctx, d)
			require.NoError(t, err)
			running = running.Add(a)
		}
		got, err := r.ScheduledEmissionThrough(ctx, d)
		require.NoError(t, err)
		require.Equal(t, running.String(), got.String(), "through day %d", d)
		checked++
	}
	require.Greater(t, checked, 1800)
	before, err := r.ScheduledEmissionThrough(ctx, 999)
	require.NoError(t, err)
	require.True(t, before.IsZero(), "before the first date")
	// Far in the future the total stops growing: from MaxCycles on the
	// schedule pays 0.
	far, err := r.ScheduledEmissionThrough(ctx, ^uint32(0))
	require.NoError(t, err)
	require.Equal(t, running.String(), far.String())
	zero, err := r.ScheduledEmission(ctx, ^uint32(0))
	require.NoError(t, err)
	require.True(t, zero.IsZero())
}

// TSC's schedule with its precision steps (8 places for cycles 1 to 3, then
// one more every 3 cycles): the closed form equals the day-by-day sum
// through the first precision step, and the first cycle pays its amount
// less what truncation drops.
func TestTSCScheduledEmissionThrough(t *testing.T) {
	ctx := context.Background()
	steps, err := limits.PrecisionByCycles(tscBase(), 8, 3, 18)
	require.NoError(t, err)
	require.Equal(t, limits.PrecisionStep{FromDay: 0, Decimals: 8}, steps[0])
	require.Equal(t, limits.PrecisionStep{FromDay: 20176 + 3*1461, Decimals: 9}, steps[1], "cycle 4 starts the 9th place")
	require.Equal(t, uint32(18), steps[len(steps)-1].Decimals)
	require.Len(t, steps, 11)
	r := tscRules()
	r.Precision = steps
	require.NoError(t, r.Validate())

	last := uint32(20176 + 3*1461 + 30) // a month past the first step
	got, err := r.ScheduledEmissionThrough(ctx, last)
	require.NoError(t, err)
	require.Equal(t, dayByDay(t, r, 20176, last).String(), got.String())
	cycle1, err := r.ScheduledEmissionThrough(ctx, 20176+1460)
	require.NoError(t, err)
	require.Equal(t, "10499999999997420000000000", cycle1.String(), "1,461 days of 7,186.85831622")
}

// A calendar cycle of 1,460 days, with no leap day (2097-03-29 to
// 2101-03-28: 2100 is not a leap year), pays its own daily amount, and the
// closed form still equals the day-by-day sum across it.
func TestScheduledEmissionThroughLeapFreeCycle(t *testing.T) {
	ctx := context.Background()
	r := calendarRules()
	require.NoError(t, r.Validate())
	start, end := day(t, "2097-03-29"), day(t, "2101-03-28")
	n, s, days, err := limits.Cycle(calendarBase(), start)
	require.NoError(t, err)
	require.Equal(t, uint32(18), n)
	require.Equal(t, start, s)
	require.Equal(t, uint32(1460), days)
	from, err := r.ScheduledEmissionThrough(ctx, start-1)
	require.NoError(t, err)
	to, err := r.ScheduledEmissionThrough(ctx, end+3)
	require.NoError(t, err)
	require.Equal(t, dayByDay(t, r, start, end+3).String(), to.Sub(from).String())
	daily, err := r.ScheduledEmission(ctx, start)
	require.NoError(t, err)
	inCycle, err := r.ScheduledEmissionThrough(ctx, end)
	require.NoError(t, err)
	require.Equal(t, daily.MulRaw(1460).String(), inCycle.Sub(from).String())
}

// The precision helpers and their checks (D-170).
func TestPrecisionSteps(t *testing.T) {
	require.Equal(t, []limits.PrecisionStep{{FromDay: 0, Decimals: 6}}, limits.FixedPrecision(6))
	p, ok := limits.PrecisionOn([]limits.PrecisionStep{{0, 2}, {10, 3}}, 9)
	require.True(t, ok)
	require.Equal(t, uint32(2), p)
	p, _ = limits.PrecisionOn([]limits.PrecisionStep{{0, 2}, {10, 3}}, 10)
	require.Equal(t, uint32(3), p)
	_, ok = limits.PrecisionOn([]limits.PrecisionStep{{5, 2}}, 4)
	require.False(t, ok)

	require.NoError(t, limits.ValidatePrecision([]limits.PrecisionStep{{0, 2}, {10, 18}}, 18, 3))
	for name, c := range map[string]struct {
		steps []limits.PrecisionStep
		want  string
	}{
		"none":                {nil, "at least one precision step"},
		"not ascending":       {[]limits.PrecisionStep{{0, 2}, {10, 3}, {10, 4}}, "is not after"},
		"above base_decimals": {[]limits.PrecisionStep{{0, 2}, {10, 19}}, "more than base_decimals 18"},
		"after the first day": {[]limits.PrecisionStep{{4, 2}}, "the first precision step starts on"},
	} {
		err := limits.ValidatePrecision(c.steps, 18, 3)
		require.ErrorIs(t, err, types.ErrInvalidLimitRule, name)
		require.ErrorContains(t, err, c.want, name)
	}
	_, err := limits.PrecisionByCycles(tscBase(), 8, 0, 18)
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)
	_, err = limits.PrecisionByCycles(tscBase(), 19, 3, 18)
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)

	// Rules refuse steps that do not cover a type's first rule, a step above
	// base_decimals, and a missing emission schedule.
	r := tscRules()
	r.Precision = []limits.PrecisionStep{{FromDay: 20177, Decimals: 8}}
	require.ErrorIs(t, r.Validate(), types.ErrInvalidLimitRule)
	r = tscRules()
	r.Precision = limits.FixedPrecision(19)
	require.ErrorIs(t, r.Validate(), types.ErrInvalidLimitRule)
	r = tscRules()
	r.Emission = limits.Schedule{}
	require.ErrorIs(t, r.Validate(), types.ErrInvalidLimitRule)
	_, err = r.ScheduledEmissionThrough(context.Background(), 20176)
	require.Error(t, err)
}

// Versioned answers the schedule from its lowest-numbered entry, and
// Validate refuses entries whose schedule or precision differ, so which
// entry answers never matters.
func TestVersionedSchedule(t *testing.T) {
	ctx := context.Background()
	v2 := tscRules()
	v2.Types["network"] = []limits.Rule{{FromDay: 20176, Base: tscBase(), Shares: []math.LegacyDec{dec("0.5")}}}
	v := limits.Versioned{2: v2, 1: tscRules()}
	require.NoError(t, v.Validate())
	got, err := v.ScheduledEmission(ctx, 20176)
	require.NoError(t, err)
	require.Equal(t, "7186858316220000000000", got.String())
	through, err := v.ScheduledEmissionThrough(ctx, 20177)
	require.NoError(t, err)
	require.Equal(t, "14373716632440000000000", through.String())

	other := tscRules()
	other.Emission.CycleAmount = other.Emission.CycleAmount.MulRaw(2)
	require.ErrorContains(t, limits.Versioned{1: tscRules(), 2: other}.Validate(), "emission schedule or precision differs")
	steps := tscRules()
	steps.Precision = limits.FixedPrecision(6)
	require.ErrorContains(t, limits.Versioned{1: tscRules(), 2: steps}.Validate(), "emission schedule or precision differs")

	// A nil lowest entry is skipped; with none at all the schedule is
	// unavailable.
	got, err = limits.Versioned{1: nil, 3: tscRules()}.ScheduledEmission(ctx, 20176)
	require.NoError(t, err)
	require.Equal(t, "7186858316220000000000", got.String())
	_, err = limits.Versioned{1: nil}.ScheduledEmission(ctx, 20176)
	require.Error(t, err)
}

// constSchedule is limit rules of another kind than Rules whose schedule is
// a constant amount every day, through-totals included: it answers a
// different schedule than tscRules on every probe day.
type constSchedule struct{ limits.Rules }

func (constSchedule) ScheduledEmission(context.Context, uint32) (math.Int, error) {
	return math.NewInt(7), nil
}

func (constSchedule) ScheduledEmissionThrough(context.Context, uint32) (math.Int, error) {
	return math.NewInt(7), nil
}

// Validate compares an entry of another kind with the Rules entry whichever
// of the two is numbered lower, so a custom entry that answers for the
// schedule cannot disagree with the Rules entry's allocations. An entry of
// another kind that gives the Rules schedule passes in either order.
func TestVersionedValidateComparesEveryOrder(t *testing.T) {
	custom := constSchedule{tscRules()}
	for _, v := range []limits.Versioned{
		{1: custom, 2: tscRules()},
		{1: tscRules(), 2: custom},
	} {
		require.ErrorContains(t, v.Validate(), "differs from the schedule the versioned rules give")
	}

	same := wrapped{tscRules()}
	require.NoError(t, limits.Versioned{1: same, 2: tscRules()}.Validate())
	require.NoError(t, limits.Versioned{1: tscRules(), 2: same}.Validate())

	// With no Rules entry there is nothing to compare with: only each
	// entry's own Validate applies, as before.
	require.NoError(t, limits.Versioned{1: custom, 2: same}.Validate())
}

// wrapped is limit rules of another kind than Rules that give the Rules'
// own answers.
type wrapped struct{ limits.Rules }
