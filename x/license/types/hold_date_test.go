package types_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// TestHoldDayFromDate: the date rule, the same as x/distro's DayFromDate. A
// canonical YYYY-MM-DD for a real calendar date on or after 1970-01-01 is
// accepted; anything else is ErrInvalidHoldDate naming the value.
func TestHoldDayFromDate(t *testing.T) {
	for date, want := range map[string]uint32{
		"1970-01-01": 0,
		"1970-01-02": 1,
		"2025-03-29": 20176,
		"2026-12-01": 20788,
		"2028-02-29": 21243,
		"9999-12-31": types.MaxHoldDay,
	} {
		got, err := types.HoldDayFromDate(date)
		require.NoError(t, err, date)
		require.Equal(t, want, got, date)
		require.Equal(t, date, types.HoldDate(want), date)
	}

	for _, bad := range []string{
		"",
		"20788",       // a day number
		"2026-12-7",   // unpadded day
		"2026-1-07",   // unpadded month
		"26-12-07",    // two-digit year
		"2026/12/07",  // other separators
		"07-12-2026",  // other order
		"2026-12-07 ", // trailing space
		" 2026-12-07", // leading space
		"2026-12-07T00:00:00Z",
		"+2026-12-07",
		"2026-02-29", // not a leap year
		"2026-04-31", // no such day
		"2026-13-01", // no such month
		"2026-00-10",
		"2026-12-00",
		"1969-12-31", // before the Unix epoch
		"0000-01-01",
		"10000-01-01", // five-digit year
	} {
		_, err := types.HoldDayFromDate(bad)
		require.ErrorIs(t, err, types.ErrInvalidHoldDate, bad)
		require.Contains(t, err.Error(), fmt.Sprintf("%q", bad), bad)
	}
}

// TestHoldDateRoundTrip: every day the module can store (1 to MaxHoldDay)
// converts to a date that parses back to the same day, and the dates
// ascend one calendar day at a time. The day after MaxHoldDay has no
// YYYY-MM-DD form, which is why HoldDayOf and genesis stop there.
func TestHoldDateRoundTrip(t *testing.T) {
	prev := time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	for day := uint32(1); day <= types.MaxHoldDay; day++ {
		date := types.HoldDate(day)
		got, err := types.HoldDayFromDate(date)
		if err != nil || got != day {
			t.Fatalf("day %d: date %q parses to %d, %v", day, date, got, err)
		}
		if day%10_000 == 0 || day == types.MaxHoldDay {
			want := prev.AddDate(0, 0, 10_000)
			if day == types.MaxHoldDay {
				want = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
			}
			require.Equal(t, want.Format(types.HoldDateLayout), date, "day %d", day)
			prev = want
		}
	}
	_, err := types.HoldDayFromDate(types.HoldDate(types.MaxHoldDay + 1))
	require.ErrorIs(t, err, types.ErrInvalidHoldDate)
}
