package types_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func dec(s string) math.LegacyDec { return math.LegacyMustNewDecFromStr(s) }

func TestDates(t *testing.T) {
	d, err := types.DayFromDate("2025-03-29")
	require.NoError(t, err)
	require.Equal(t, uint32(20176), d)
	require.Equal(t, "2025-03-29", types.DateFromDay(20176))
	for _, bad := range []string{"", "2025-3-29", "2025-02-30", "29/03/2025", "1969-12-31"} {
		_, err := types.DayFromDate(bad)
		require.ErrorIs(t, err, types.ErrInvalidDate, bad)
	}
	// 00:00:00 belongs to the new day.
	require.Equal(t, int64(20176), types.DayOf(types.StartOfDay(20176)))
	require.Equal(t, int64(20175), types.DayOf(types.StartOfDay(20176).Add(-time.Nanosecond)))
}

// TestNextTallyTimeAtOpening covers the three terms: the voting period after
// the day ends, the minimum voting time from opening, and the catch-up
// spacing after an approved previous date.
func TestNextTallyTimeAtOpening(t *testing.T) {
	p := types.DefaultParams().Approval                               // 72 h voting, 12 h catch-up
	tolerance := types.DefaultConfig().Approval.VotingPeriodTolerance // 10 min
	const day = 20500
	end := types.StartOfDay(day + 1)

	// Opened just after the day ended: the first term wins.
	opened := end.Add(5 * time.Second)
	require.Equal(t, end.Add(72*time.Hour), types.NextTallyTimeAtOpening(day, opened, p, tolerance, nil))

	// Opened a day late (a halt): the second term wins, a full period less
	// the margin from opening.
	opened = end.Add(24 * time.Hour)
	require.Equal(t, opened.Add(72*time.Hour-10*time.Minute), types.NextTallyTimeAtOpening(day, opened, p, tolerance, nil))

	// The previous date approved late: the catch-up term wins.
	prev := end.Add(80 * time.Hour)
	opened = end.Add(5 * time.Second)
	require.Equal(t, prev.Add(12*time.Hour), types.NextTallyTimeAtOpening(day, opened, p, tolerance, &prev))
}

func TestIsPaused(t *testing.T) {
	s := types.DistributionTypeState{DistributionType: "a", LastFinalizedDay: 99}
	require.False(t, types.IsPaused(s, 100))
	s.Pause = &types.DistributionTypePause{FromDay: 105}
	require.False(t, types.IsPaused(s, 104))
	require.True(t, types.IsPaused(s, 105))
	require.True(t, types.IsPaused(s, 200))
	s.Pause.FromDay = 0 // the whole type
	require.True(t, types.IsPaused(s, 100))
}
