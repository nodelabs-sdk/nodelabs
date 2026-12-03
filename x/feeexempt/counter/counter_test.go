package counter_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/counter"
)

func TestDay(t *testing.T) {
	require.Equal(t, uint64(0), counter.Day(time.Unix(0, 0)))
	require.Equal(t, uint64(0), counter.Day(time.Unix(counter.SecondsPerDay-1, 0)))
	require.Equal(t, uint64(1), counter.Day(time.Unix(counter.SecondsPerDay, 0)))

	d := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	require.Equal(t, uint64(d.Unix()/counter.SecondsPerDay), counter.Day(d))

	// The bucket is the UTC day whatever location the time carries.
	ny, err := time.LoadLocation("America/New_York")
	if err == nil {
		require.Equal(t, counter.Day(d), counter.Day(d.In(ny)))
	}

	// The zero time is far from any real day.
	require.NotEqual(t, counter.Day(d), counter.Day(time.Time{}))
}

func TestSameDay(t *testing.T) {
	midnight := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		a, b time.Time
		want bool
	}{
		{"same instant", midnight, midnight, true},
		{"start and end of a day", midnight, midnight.Add(24*time.Hour - time.Nanosecond), true},
		{"last second and next midnight", midnight.Add(-time.Second), midnight, false},
		{"a week apart", midnight, midnight.Add(7 * 24 * time.Hour), false},
		{"unset and real", time.Time{}, midnight, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, counter.SameDay(tc.a, tc.b))
			require.Equal(t, tc.want, counter.SameDay(tc.b, tc.a))
		})
	}
}

func TestCurrent(t *testing.T) {
	noon := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// Within the day the count carries on.
	require.Equal(t, uint64(4), counter.Current(4, noon, noon.Add(11*time.Hour)))
	// At the next UTC midnight it starts again.
	require.Equal(t, uint64(0), counter.Current(4, noon, noon.Add(12*time.Hour)))
	// Several days later as well.
	require.Equal(t, uint64(0), counter.Current(4, noon, noon.Add(72*time.Hour)))
	// An unset counter (zero time) starts from zero.
	require.Equal(t, uint64(0), counter.Current(9, time.Time{}, noon))
}

// TestModuleOwnCounterType shows the intended use by a module with its own
// stored counter type: roll, count, store.
func TestModuleOwnCounterType(t *testing.T) {
	type myCounter struct {
		Count uint64
		Last  time.Time
	}
	count := func(c myCounter, now time.Time, limit uint64) (myCounter, bool) {
		c.Count = counter.Current(c.Count, c.Last, now) + 1
		c.Last = now
		return c, c.Count <= limit
	}

	day1 := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	c := myCounter{}
	var ok bool
	for i := 0; i < 3; i++ {
		c, ok = count(c, day1.Add(time.Duration(i)*time.Hour), 3)
		require.True(t, ok)
	}
	_, ok = count(c, day1.Add(5*time.Hour), 3)
	require.False(t, ok, "a fourth action on the same day is over the limit")

	c, ok = count(c, day1.Add(24*time.Hour), 3)
	require.True(t, ok)
	require.Equal(t, uint64(1), c.Count, "the next day starts again")
}
