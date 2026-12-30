package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// A list gives each date the version of the last entry on or before it, and
// 0 before its first entry: a list of one version and a list of two, the
// day a version takes effect and the day before.
func TestTreeFormatsVersionForDay(t *testing.T) {
	one := types.TreeFormats{{Number: 1, EffectiveDay: 100}}
	require.NoError(t, one.Validate())
	for day, want := range map[uint32]uint32{0: 0, 99: 0, 100: 1, 101: 1, ^uint32(0): 1} {
		require.Equal(t, want, one.VersionForDay(day), "one version, day %d", day)
	}
	two := types.TreeFormats{{Number: 1, EffectiveDay: 100}, {Number: 2, EffectiveDay: 200}}
	require.NoError(t, two.Validate())
	for day, want := range map[uint32]uint32{0: 0, 99: 0, 100: 1, 199: 1, 200: 2, 201: 2, ^uint32(0): 2} {
		require.Equal(t, want, two.VersionForDay(day), "two versions, day %d", day)
	}
	require.Equal(t, uint32(0), types.TreeFormats(nil).VersionForDay(20_000))
}

func TestTreeFormatsValidate(t *testing.T) {
	for name, s := range map[string]types.TreeFormats{
		"empty":                 nil,
		"empty, not nil":        {},
		"version 0":             {{Number: 0, EffectiveDay: 0}},
		"later version 0":       {{Number: 1, EffectiveDay: 0}, {Number: 0, EffectiveDay: 10}},
		"same effective day":    {{Number: 1, EffectiveDay: 10}, {Number: 2, EffectiveDay: 10}},
		"effective day earlier": {{Number: 1, EffectiveDay: 10}, {Number: 2, EffectiveDay: 5}},
	} {
		require.Error(t, s.Validate(), name)
	}
	// A list may go back to an earlier version; only the days must
	// increase.
	require.NoError(t, types.TreeFormats{{Number: 2, EffectiveDay: 0}, {Number: 1, EffectiveDay: 10}}.Validate())
}

// Clone shares no array with the list it copies.
func TestTreeFormatsClone(t *testing.T) {
	s := types.TreeFormats{{Number: 1, EffectiveDay: 10}}
	c := s.Clone()
	s[0].Number = 2
	require.Equal(t, uint32(1), c[0].Number)
}
