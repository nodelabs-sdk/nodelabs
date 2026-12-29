package types_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// A summary is within its allocation when its reward_total is at most the
// allocation (D-197); an unset total is not.
func TestCheckAllocation(t *testing.T) {
	require.NoError(t, types.CheckAllocation(math.NewInt(100), math.NewInt(100)))
	require.NoError(t, types.CheckAllocation(math.ZeroInt(), math.ZeroInt()))
	require.ErrorIs(t, types.CheckAllocation(math.NewInt(101), math.NewInt(100)), types.ErrAllocationExceeded)
	require.ErrorIs(t, types.CheckAllocation(math.Int{}, math.NewInt(100)), types.ErrAllocationExceeded)
}

// A limit failure wraps ErrLimitUnavailable for the limit rules and
// ErrSummaryCheckUnavailable for the summary check, never the other or
// ErrUnsupportedAlgorithm, carries its source, reason and detail, names the
// network code that failed, and a panic's message has no detail.
func TestLimitError(t *testing.T) {
	for source, want := range map[string][2]error{
		types.LimitSourceRules:        {types.ErrLimitUnavailable, types.ErrSummaryCheckUnavailable},
		types.LimitSourceSummaryCheck: {types.ErrSummaryCheckUnavailable, types.ErrLimitUnavailable},
	} {
		for _, reason := range []string{types.LimitReasonError, types.LimitReasonPanic} {
			e := types.NewLimitError(source, reason, "boom", "limits of x")
			require.ErrorIs(t, e, want[0])
			require.NotErrorIs(t, e, want[1])
			require.NotErrorIs(t, e, types.ErrUnsupportedAlgorithm)
			require.Equal(t, source, e.Source)
			require.Equal(t, reason, e.Reason)
		}
	}
	require.Contains(t, types.NewLimitError(types.LimitSourceRules, types.LimitReasonError, "boom", "x").Error(), "the network's limit rules failed: boom")
	require.Contains(t, types.NewLimitError(types.LimitSourceSummaryCheck, types.LimitReasonError, "boom", "x").Error(), "the network's summary check failed: boom")
	require.NotContains(t, types.NewLimitError(types.LimitSourceRules, types.LimitReasonPanic, "boom", "x").Error(), "boom")
	require.Contains(t, types.NewLimitError(types.LimitSourceSummaryCheck, types.LimitReasonPanic, "", "x").Error(), "the network's summary check panicked")
	wrapped := fmt.Errorf("vote: %w", types.NewLimitError(types.LimitSourceRules, types.LimitReasonError, "3", "x"))
	got, ok := types.AsLimitError(wrapped)
	require.True(t, ok)
	require.Equal(t, "3", got.Detail)
	_, ok = types.AsLimitError(errors.New("other"))
	require.False(t, ok)
}

// rulesFunc is limit rules whose every method answers with f.
type rulesFunc func() (math.Int, error)

func (f rulesFunc) AllocationForDay(uint32) (math.Int, error)     { return f() }
func (f rulesFunc) AllocationThroughDay(uint32) (math.Int, error) { return f() }
func (f rulesFunc) DistributionTypeAllocationForDay(string, uint32) (math.Int, error) {
	return f()
}

// The three readers of the limit rules give the amount the rules give, as
// a copy, and turn an error, a panic, or an amount that is unset or
// negative into a *LimitError from the limit rules wrapping
// ErrLimitUnavailable; a panic has no detail, and an out-of-gas panic is
// passed on only when asked.
func TestReadLimitRules(t *testing.T) {
	readers := map[string]func(types.LimitRules, bool) (math.Int, error){
		"type allocation": func(r types.LimitRules, pass bool) (math.Int, error) {
			return types.ReadDistributionTypeAllocation(r, "x", 20000, pass)
		},
		"for day": func(r types.LimitRules, pass bool) (math.Int, error) {
			return types.ReadAllocationForDay(r, 20000, pass)
		},
		"through day": func(r types.LimitRules, pass bool) (math.Int, error) {
			return types.ReadAllocationThroughDay(r, 20000, pass)
		},
	}
	for name, read := range readers {
		given := math.NewInt(7)
		got, err := read(rulesFunc(func() (math.Int, error) { return given, nil }), false)
		require.NoError(t, err, name)
		require.Equal(t, "7", got.String(), name)
		require.NotSame(t, given.BigInt(), got.BigInt(), name)
		got, err = read(rulesFunc(func() (math.Int, error) { return math.ZeroInt(), nil }), false)
		require.NoError(t, err, name)
		require.True(t, got.IsZero(), name)

		for what, c := range map[string]struct {
			f      func() (math.Int, error)
			reason string
			detail string
		}{
			"error":    {func() (math.Int, error) { return math.Int{}, errors.New("no rule") }, types.LimitReasonError, "no rule"},
			"nil":      {func() (math.Int, error) { return math.Int{}, nil }, types.LimitReasonError, "the amount must be set and at least 0"},
			"negative": {func() (math.Int, error) { return math.NewInt(-1), nil }, types.LimitReasonError, "the amount must be set and at least 0"},
			"panic":    {func() (math.Int, error) { panic("boom") }, types.LimitReasonPanic, ""},
		} {
			_, err := read(rulesFunc(c.f), false)
			require.ErrorIs(t, err, types.ErrLimitUnavailable, name, what)
			le, ok := types.AsLimitError(err)
			require.True(t, ok, name, what)
			require.Equal(t, types.LimitSourceRules, le.Source, name, what)
			require.Equal(t, c.reason, le.Reason, name, what)
			require.Equal(t, c.detail, le.Detail, name, what)
		}
		oog := rulesFunc(func() (math.Int, error) { panic(storetypes.ErrorOutOfGas{Descriptor: "x"}) })
		_, err = read(oog, false)
		require.ErrorIs(t, err, types.ErrLimitUnavailable, name)
		require.PanicsWithValue(t, storetypes.ErrorOutOfGas{Descriptor: "x"}, func() { _, _ = read(oog, true) }, name)
	}
}

// checkFunc is a summary check listing reasons and answering with f.
type checkFunc struct {
	reasons []string
	f       func(string, uint32, types.DistributionSummary) ([]string, error)
}

func (c checkFunc) Reasons() []string { return c.reasons }
func (c checkFunc) CheckSummary(id string, day uint32, s types.DistributionSummary) ([]string, error) {
	return c.f(id, day, s)
}

// The summary check's reasons are checked once by the claim check's rules:
// none is fine, a nil check is refused, and a reason that breaks the naming
// rule, is too long, starts with "claim" or is listed twice is refused with
// ErrInvalidTypeConfig.
func TestNewSummaryCheckReasons(t *testing.T) {
	_, err := types.NewSummaryCheckReasons(nil)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	got, err := types.NewSummaryCheckReasons(types.NoSummaryCheck{})
	require.NoError(t, err)
	require.Empty(t, got)
	got, err = types.NewSummaryCheckReasons(checkFunc{reasons: []string{"example.a", "example.b"}})
	require.NoError(t, err)
	require.Len(t, got, 2)
	for name, reasons := range map[string][]string{
		"one part":     {"example"},
		"upper case":   {"Example.a"},
		"too long":     {"example." + strings.Repeat("a", types.MaxSkipReasonBytes)},
		"claim":        {"claim.example"},
		"listed twice": {"example.a", "example.a"},
		"empty":        {""},
	} {
		_, err := types.NewSummaryCheckReasons(checkFunc{reasons: reasons})
		require.ErrorIs(t, err, types.ErrInvalidTypeConfig, name)
		require.Contains(t, err.Error(), "summary check reason", name)
	}
	// One implementation: the claim check's reasons follow the same rules.
	require.ErrorIs(t, types.ValidateClaimReasons([]string{"example.a", "example.a"}), types.ErrInvalidTypeConfig)
	require.Contains(t, types.ValidateClaimReasons([]string{"example.a", "example.a"}).Error(), "claim check reason")
}

// RunSummaryCheck gives the check the type, the day and a copy of the
// summary it cannot use to change the caller's; returns the listed reasons
// it gives; and turns an error, a panic, an unlisted reason or a reason
// given twice into a *LimitError from the summary check wrapping
// ErrLimitUnavailable, passing an out-of-gas panic on only when asked.
func TestRunSummaryCheck(t *testing.T) {
	listed, err := types.NewSummaryCheckReasons(checkFunc{reasons: []string{"example.a", "example.b"}})
	require.NoError(t, err)
	summary := types.DistributionSummary{RewardCount: 2, RewardTotal: math.NewInt(10),
		RewardTypeTotals: []types.RewardTypeAmount{{RewardType: "x.a", Amount: math.NewInt(4)}, {RewardType: "x.b", Amount: math.NewInt(6)}}}
	want := types.CloneSummary(summary)
	var seenID string
	var seenDay uint32
	var seen types.DistributionSummary
	mutate := checkFunc{f: func(id string, day uint32, s types.DistributionSummary) ([]string, error) {
		seenID, seenDay, seen = id, day, types.CloneSummary(s)
		s.RewardTypeTotals[0].Amount = math.NewInt(999)
		s.RewardTypeTotals[1].RewardType = "x.z"
		return []string{"example.b", "example.a"}, nil
	}}
	got, err := types.RunSummaryCheck(mutate, listed, "x", 20000, summary, false)
	require.NoError(t, err)
	require.Equal(t, []string{"example.b", "example.a"}, got)
	require.Equal(t, "x", seenID)
	require.Equal(t, uint32(20000), seenDay)
	require.Equal(t, want, seen)
	require.Equal(t, want, summary, "the check cannot change the caller's summary")

	got, err = types.RunSummaryCheck(types.NoSummaryCheck{}, nil, "x", 20000, summary, false)
	require.NoError(t, err)
	require.Empty(t, got)

	for name, c := range map[string]struct {
		f      func(string, uint32, types.DistributionSummary) ([]string, error)
		reason string
		detail string
	}{
		"error": {func(string, uint32, types.DistributionSummary) ([]string, error) { return nil, errors.New("broken") },
			types.LimitReasonError, "broken"},
		"error with reasons": {func(string, uint32, types.DistributionSummary) ([]string, error) {
			return []string{"example.a"}, errors.New("broken")
		}, types.LimitReasonError, "broken"},
		"panic": {func(string, uint32, types.DistributionSummary) ([]string, error) { panic("boom") }, types.LimitReasonPanic, ""},
		"unlisted": {func(string, uint32, types.DistributionSummary) ([]string, error) {
			return []string{"example.a", "example.c"}, nil
		},
			types.LimitReasonError, `it gave the reason "example.c", which it does not list`},
		"twice": {func(string, uint32, types.DistributionSummary) ([]string, error) {
			return []string{"example.a", "example.b", "example.a"}, nil
		}, types.LimitReasonError, `it gave the reason "example.a" twice`},
	} {
		_, err := types.RunSummaryCheck(checkFunc{f: c.f}, listed, "x", 20000, summary, false)
		require.ErrorIs(t, err, types.ErrSummaryCheckUnavailable, name)
		require.NotErrorIs(t, err, types.ErrLimitUnavailable, name)
		le, ok := types.AsLimitError(err)
		require.True(t, ok, name)
		require.Equal(t, types.LimitSourceSummaryCheck, le.Source, name)
		require.Equal(t, c.reason, le.Reason, name)
		require.Equal(t, c.detail, le.Detail, name)
	}
	// A long unlisted reason is cut in the detail.
	_, err = types.RunSummaryCheck(checkFunc{f: func(string, uint32, types.DistributionSummary) ([]string, error) {
		return []string{strings.Repeat("a", 1<<20)}, nil
	}}, listed, "x", 20000, summary, false)
	le, ok := types.AsLimitError(err)
	require.True(t, ok)
	require.LessOrEqual(t, len(le.Detail), types.MaxLimitDetailBytes)

	oog := checkFunc{f: func(string, uint32, types.DistributionSummary) ([]string, error) {
		panic(storetypes.ErrorOutOfGas{Descriptor: "x"})
	}}
	_, err = types.RunSummaryCheck(oog, listed, "x", 20000, summary, false)
	require.ErrorIs(t, err, types.ErrSummaryCheckUnavailable)
	require.PanicsWithValue(t, storetypes.ErrorOutOfGas{Descriptor: "x"}, func() {
		_, _ = types.RunSummaryCheck(oog, listed, "x", 20000, summary, true)
	})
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
