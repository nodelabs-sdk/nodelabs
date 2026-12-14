package limits_test

import (
	"context"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// TSC's schedule with calendar cycles (TSC D-3): four calendar years from
// 2025-03-29, 10,500,000 TSC in the first, halving each cycle, each cycle's
// amount divided by its own number of days.
func calendarBase() limits.Schedule {
	return limits.Schedule{OriginDay: 20176, CycleAmount: amt("10500000000000000000000000"), CycleYears: 4, DecayNumerator: 1, DecayDenominator: 2}
}

func calendarRules() limits.Rules {
	r := tscRules()
	for id, rs := range r.Types {
		rs[0].Base = calendarBase()
		r.Types[id] = rs
	}
	r.Emission = calendarBase()
	return r
}

func day(t *testing.T, date string) uint32 {
	t.Helper()
	d, err := types.DayFromDate(date)
	require.NoError(t, err)
	return d
}

// Cycle 1 has 1,461 days, the same length the fixed schedule uses, so its
// figures are bit for bit the fixed schedule's, through its last day.
func TestCalendarCycleOneMatchesFixed(t *testing.T) {
	require.NoError(t, calendarRules().Validate())
	var lr types.LimitRules = calendarRules()
	ctx := context.Background()
	for _, d := range []uint32{20176, day(t, "2027-01-01"), day(t, "2028-02-29"), day(t, "2029-03-28")} {
		cal, err := limits.BaseAmount(calendarBase(), d, 18, 8)
		require.NoError(t, err)
		fixed, err := limits.BaseAmount(tscBase(), d, 18, 8)
		require.NoError(t, err)
		require.Equal(t, "7186858316220000000000", cal.String(), types.DateFromDay(d))
		require.Equal(t, fixed, cal)

		n, err := lr.Allocation(ctx, "network", d, atPrecision(8))
		require.NoError(t, err)
		require.Equal(t, "5749486652970000000000", n.String())
		s, err := lr.Allocation(ctx, "staking", d, atPrecision(8))
		require.NoError(t, err)
		require.Equal(t, "1437371663240000000000", s.String())
		rtl, err := lr.RewardTypeLimits(ctx, "staking", d, atPrecision(8))
		require.NoError(t, err)
		for _, l := range rtl {
			v, err := limits.ApplyShare(s, l.Share, 18, 8)
			require.NoError(t, err)
			require.Equal(t, "718685831620000000000", v.String(), l.ID)
		}
	}
}

// Every cycle starts on March 29, four years after the last, across 2100,
// which is not a leap year; a cycle has 1,461 days with a leap day and 1,460
// without, the first 1,460-day cycle being 2097-03-29 to 2101-03-28.
func TestCalendarCycleBoundaries(t *testing.T) {
	b := calendarBase()
	prevStart := uint32(0)
	for k := uint32(0); k < 40; k++ {
		year := 2025 + 4*int(k)
		start := day(t, time.Date(year, 3, 29, 0, 0, 0, 0, time.UTC).Format(types.DateLayout))
		next := day(t, time.Date(year+4, 3, 29, 0, 0, 0, 0, time.UTC).Format(types.DateLayout))
		for _, d := range []uint32{start, start + 1, next - 1} {
			n, s, days, err := limits.Cycle(b, d)
			require.NoError(t, err)
			require.Equal(t, k, n, types.DateFromDay(d))
			require.Equal(t, start, s, types.DateFromDay(d))
			require.Equal(t, next-start, days, types.DateFromDay(d))
		}
		if k > 0 {
			_, s, _, err := limits.Cycle(b, start-1)
			require.NoError(t, err)
			require.Equal(t, prevStart, s, "the day before %s is in the previous cycle", types.DateFromDay(start))
		}
		prevStart = start

		// A leap day falls in the cycle unless the cycle's February 29 would
		// be in a century year not divisible by 400.
		feb := year + 3 // the February of the cycle's fourth year
		leap := feb%4 == 0 && (feb%100 != 0 || feb%400 == 0)
		want := uint32(1460)
		if leap {
			want = 1461
		}
		require.Equal(t, want, next-start, "cycle from %d", year)
	}

	n, s, days, err := limits.Cycle(b, day(t, "2100-03-01"))
	require.NoError(t, err)
	require.Equal(t, uint32(18), n)
	require.Equal(t, "2097-03-29", types.DateFromDay(s))
	require.Equal(t, uint32(1460), days)
	_, s, days, err = limits.Cycle(b, day(t, "2101-03-28"))
	require.NoError(t, err)
	require.Equal(t, "2097-03-29", types.DateFromDay(s))
	require.Equal(t, uint32(1460), days)
	n, s, days, err = limits.Cycle(b, day(t, "2101-03-29"))
	require.NoError(t, err)
	require.Equal(t, uint32(19), n)
	require.Equal(t, "2101-03-29", types.DateFromDay(s))
	require.Equal(t, uint32(1461), days)
	for _, d := range []string{"2029-03-29", "2033-03-29", "2097-03-29", "2101-03-29"} {
		_, s, _, err := limits.Cycle(b, day(t, d))
		require.NoError(t, err)
		require.Equal(t, d, types.DateFromDay(s))
	}

	// The fixed schedule drifts from March 29 from the first 1,460-day
	// cycle on; the calendar one does not.
	_, s, _, err = limits.Cycle(tscBase(), day(t, "2101-03-29"))
	require.NoError(t, err)
	require.NotEqual(t, "2101-03-29", types.DateFromDay(s))
}

// The cycle 2097-03-29 to 2101-03-28 divides its amount by 1,460 days, not
// 1,461: 10,500,000 / 2^18 / 1,460 TSC a day, truncated to 8 decimals.
func TestCalendarShortCycleAmount(t *testing.T) {
	got, err := limits.BaseAmount(calendarBase(), day(t, "2099-01-01"), 18, 8)
	require.NoError(t, err)
	want := new(big.Int).Quo(amt("10500000000000000000000000").BigInt(), big.NewInt(1460*(1<<18)))
	unit := big.NewInt(10_000_000_000)
	want.Quo(want, unit).Mul(want, unit)
	require.Equal(t, want.String(), got.String())
	fixedLen := new(big.Int).Quo(amt("10500000000000000000000000").BigInt(), big.NewInt(1461*(1<<18)))
	require.Equal(t, 1, got.BigInt().Cmp(fixedLen), "a 1,460-day cycle pays more a day than a 1,461-day one")
}

// No cycle's days pay more than the cycle's amount, nor the two types
// together more than the base, and the whole schedule, every cycle to
// MaxCycles, stays within 21,000,000 TSC.
func TestCalendarNeverExceedsCycleAmounts(t *testing.T) {
	b := calendarBase()
	r := calendarRules()
	ctx := context.Background()
	total := math.ZeroInt()
	cycleAmount := b.CycleAmount
	for k := uint32(0); k < limits.MaxCycles+2; k++ {
		start := day(t, time.Date(2025+4*int(k), 3, 29, 0, 0, 0, 0, time.UTC).Format(types.DateLayout))
		n, s, days, err := limits.Cycle(b, start)
		require.NoError(t, err)
		require.Equal(t, k, n)
		require.Equal(t, start, s)
		base, err := limits.BaseAmount(b, start, 18, 8)
		require.NoError(t, err)
		if k >= limits.MaxCycles {
			require.True(t, base.IsZero())
			continue
		}
		// The daily amount is constant within a cycle.
		last, err := limits.BaseAmount(b, start+days-1, 18, 8)
		require.NoError(t, err)
		require.Equal(t, base, last)
		paid := base.MulRaw(int64(days))
		require.True(t, paid.LTE(cycleAmount), "cycle %d pays %s over %d days, more than its %s", k, paid, days, cycleAmount)
		net, err := r.Allocation(ctx, "network", start, atPrecision(8))
		require.NoError(t, err)
		stk, err := r.Allocation(ctx, "staking", start, atPrecision(8))
		require.NoError(t, err)
		require.True(t, net.Add(stk).LTE(base))
		total = total.Add(paid)
		cycleAmount = cycleAmount.QuoRaw(2)
	}
	require.True(t, total.LTE(amt("21000000000000000000000000")), "total %s", total)
	require.True(t, total.GT(amt("20999000000000000000000000")), "total %s", total)
}

// The calendar schedule's own rules: one kind of cycle only, a bounded
// length, no February 29 origin; and fixed schedules are unchanged.
func TestCalendarScheduleValidation(t *testing.T) {
	both := calendarBase()
	both.CycleDays = 1461
	_, err := limits.BaseAmount(both, 20176, 18, 8)
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)

	long := calendarBase()
	long.CycleYears = limits.MaxCycleYears + 1
	_, err = limits.BaseAmount(long, 20176, 18, 8)
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)

	leap := calendarBase()
	leap.OriginDay = day(t, "2028-02-29")
	_, err = limits.BaseAmount(leap, leap.OriginDay, 18, 8)
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)

	_, err = limits.BaseAmount(calendarBase(), 20175, 18, 8)
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)

	// A calendar schedule and a fixed one with the same figures are
	// different schedules to CheckShares.
	mixed := tscRules()
	rs := mixed.Types["staking"]
	rs[0].Base = calendarBase()
	rs[0].Shares = []math.LegacyDec{dec("0.80")}
	mixed.Types["staking"] = rs
	require.NoError(t, mixed.Validate())
	over := calendarRules()
	rs = over.Types["staking"]
	rs[0].Shares = []math.LegacyDec{dec("0.21")}
	over.Types["staking"] = rs
	require.ErrorIs(t, over.Validate(), types.ErrInvalidLimitRule)
}
