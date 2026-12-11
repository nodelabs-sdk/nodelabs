package types_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// A summary is within its limits when its total is at most the allocation
// and each group's named totals add up to at most the group's amount;
// totals a group does not name do not count against it.
func TestCheckWithinLimits(t *testing.T) {
	l := types.Limits{AlgorithmVersion: 1, Allocation: math.NewInt(100), RewardTypeLimits: []types.RewardTypeLimitAmount{
		{Id: "ab", Amount: math.NewInt(60), RewardTypes: []string{"x.a", "x.b"}},
		{Id: "c", Amount: math.NewInt(30), RewardTypes: []string{"x.c"}},
	}}
	tot := func(a, b, c int64) []types.RewardTypeAmount {
		return []types.RewardTypeAmount{
			{RewardType: "x.a", Amount: math.NewInt(a)}, {RewardType: "x.b", Amount: math.NewInt(b)},
			{RewardType: "x.c", Amount: math.NewInt(c)}, {RewardType: "x.d", Amount: math.NewInt(10)},
		}
	}
	sum := func(a, b, c int64) math.Int { return math.NewInt(a + b + c + 10) }
	for name, c := range map[string]struct {
		a, b, c int64
		ok      bool
	}{
		"every limit exactly":  {30, 30, 30, true},
		"under":                {10, 10, 10, true},
		"group ab over by one": {31, 30, 29, false},
		"group c over by one":  {20, 20, 31, false},
		"total over by one":    {30, 30, 31, false},
	} {
		err := types.CheckWithinLimits(sum(c.a, c.b, c.c), tot(c.a, c.b, c.c), l)
		if c.ok {
			require.NoError(t, err, name)
		} else {
			require.ErrorIs(t, err, types.ErrAllocationExceeded, name)
		}
	}
	require.ErrorIs(t, types.CheckWithinLimits(math.Int{}, nil, l), types.ErrAllocationExceeded)
	require.ErrorIs(t, types.CheckWithinLimits(math.NewInt(101), nil, l), types.ErrAllocationExceeded)
	require.NoError(t, types.CheckWithinLimits(math.NewInt(100), nil, l))
	require.Equal(t, "ab:60;c:30", l.RewardTypeLimitsString())
	require.Equal(t, "", types.Limits{}.RewardTypeLimitsString())
}

// A limit failure wraps ErrUnsupportedAlgorithmVersion for an unsupported
// version and ErrLimitUnavailable otherwise, carries its reason and detail,
// and a panic's message has no detail.
func TestLimitError(t *testing.T) {
	u := types.NewLimitError(types.LimitReasonUnsupportedVersion, "3", "limits of x")
	require.ErrorIs(t, u, types.ErrUnsupportedAlgorithmVersion)
	require.NotErrorIs(t, u, types.ErrLimitUnavailable)
	require.Contains(t, u.Error(), "algorithm version 3")
	for _, reason := range []string{types.LimitReasonError, types.LimitReasonPanic} {
		e := types.NewLimitError(reason, "boom", "limits of x")
		require.ErrorIs(t, e, types.ErrLimitUnavailable)
		require.NotErrorIs(t, e, types.ErrUnsupportedAlgorithmVersion)
	}
	require.NotContains(t, types.NewLimitError(types.LimitReasonPanic, "", "limits of x").Error(), "boom")
	wrapped := fmt.Errorf("vote: %w", u)
	got, ok := types.AsLimitError(wrapped)
	require.True(t, ok)
	require.Equal(t, "3", got.Detail)
	_, ok = types.AsLimitError(errors.New("other"))
	require.False(t, ok)
}

// A limit failure's detail is cut to MaxLimitDetailBytes, never inside a
// UTF-8 character.
func TestCutLimitDetail(t *testing.T) {
	require.Equal(t, 256, types.MaxLimitDetailBytes)
	for _, n := range []int{0, 255, 256} {
		s := strings.Repeat("a", n)
		require.Equal(t, s, types.CutLimitDetail(s))
	}
	require.Equal(t, strings.Repeat("a", 256), types.CutLimitDetail(strings.Repeat("a", 257)))
	require.Equal(t, strings.Repeat("a", 256), types.CutLimitDetail(strings.Repeat("a", 1<<20)))

	// "é" is 2 bytes and "€" 3; each across the cut is dropped whole.
	for _, c := range []struct {
		s    string
		want int
	}{
		{strings.Repeat("a", 255) + "é", 255},
		{strings.Repeat("a", 254) + "é" + "b", 256},
		{strings.Repeat("a", 254) + "€", 254},
		{strings.Repeat("a", 255) + "€", 255},
		{strings.Repeat("a", 253) + "€" + "b", 256},
	} {
		got := types.CutLimitDetail(c.s)
		require.Len(t, got, c.want)
		require.True(t, utf8.ValidString(got))
		require.True(t, strings.HasPrefix(c.s, got))
	}
}
