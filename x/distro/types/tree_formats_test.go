package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// A schedule gives each date the version of the last step on or before it,
// and 0 before its first step.
func TestTreeFormatScheduleVersionForDate(t *testing.T) {
	s := types.TreeFormatSchedule{{FirstDay: 100, Version: 1}, {FirstDay: 200, Version: 2}, {FirstDay: 300, Version: 5}}
	require.NoError(t, s.Validate())
	for day, want := range map[uint32]uint32{0: 0, 99: 0, 100: 1, 199: 1, 200: 2, 299: 2, 300: 5, ^uint32(0): 5} {
		require.Equal(t, want, s.TreeFormatVersionForDate(day), "day %d", day)
	}
	one := types.OneTreeFormat(1)
	require.NoError(t, one.Validate())
	for _, day := range []uint32{0, 20_000, ^uint32(0)} {
		require.Equal(t, uint32(1), one.TreeFormatVersionForDate(day))
	}
	require.Equal(t, uint32(0), types.TreeFormatSchedule(nil).TreeFormatVersionForDate(20_000))
}

func TestTreeFormatScheduleValidate(t *testing.T) {
	for name, s := range map[string]types.TreeFormatSchedule{
		"no steps":         nil,
		"version 0":        {{FirstDay: 0, Version: 0}},
		"later version 0":  {{FirstDay: 0, Version: 1}, {FirstDay: 10, Version: 0}},
		"same first day":   {{FirstDay: 10, Version: 1}, {FirstDay: 10, Version: 2}},
		"first day before": {{FirstDay: 10, Version: 1}, {FirstDay: 5, Version: 2}},
	} {
		require.Error(t, s.Validate(), name)
	}
	// A schedule may go back to an earlier version; only the days must
	// increase.
	require.NoError(t, types.TreeFormatSchedule{{FirstDay: 0, Version: 2}, {FirstDay: 10, Version: 1}}.Validate())
}
