package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// appOptions is a node's app options as the SDK gives them: a value per
// key, nil for a key not set.
type appOptions map[string]any

func (o appOptions) Get(key string) any { return o[key] }

// The node options: not set, each keeps its default (pages of 1,000, the
// three queries off); max-page-size lowered, raised, at 100 and in the forms
// app.toml, a flag or the environment give; below 100, or of the wrong kind,
// the options are refused with an error that names the option and says why.
func TestReadQueryOptions(t *testing.T) {
	def := types.DefaultQueryOptions()
	require.Equal(t, types.QueryOptions{MaxPageSize: 1000}, def)
	require.NoError(t, def.Validate())

	got, err := types.ReadQueryOptions(nil)
	require.NoError(t, err)
	require.Equal(t, def, got, "no app options")
	got, err = types.ReadQueryOptions(appOptions{})
	require.NoError(t, err)
	require.Equal(t, def, got, "not set")

	for name, tc := range map[string]struct {
		value any
		want  uint64
	}{
		"lowered":       {int64(250), 250},
		"raised":        {int64(5000), 5000},
		"100":           {int64(100), 100},
		"int":           {300, 300},
		"uint64":        {uint64(400), 400},
		"text":          {" 600 ", 600},
		"whole float64": {float64(700), 700},
	} {
		got, err := types.ReadQueryOptions(appOptions{types.QueryOptionMaxPageSize: tc.value})
		require.NoError(t, err, name)
		require.Equal(t, tc.want, got.MaxPageSize, name)
		require.False(t, got.Audit || got.TallyPreview || got.ChallengeSupport, name)
	}

	for name, v := range map[string]any{
		"99":       int64(99),
		"0":        int64(0),
		"negative": int64(-5),
		"fraction": 150.5,
		"word":     "many",
		"bool":     true,
	} {
		_, err := types.ReadQueryOptions(appOptions{types.QueryOptionMaxPageSize: v})
		require.ErrorContains(t, err, types.QueryOptionMaxPageSize, name)
	}
	_, err = types.ReadQueryOptions(appOptions{types.QueryOptionMaxPageSize: int64(99)})
	require.ErrorContains(t, err, "is 99 in app.toml, but it must be at least 100")

	all := appOptions{
		types.QueryOptionAudit:            true,
		types.QueryOptionTallyPreview:     "true",
		types.QueryOptionChallengeSupport: true,
	}
	got, err = types.ReadQueryOptions(all)
	require.NoError(t, err)
	require.Equal(t, types.QueryOptions{MaxPageSize: 1000, Audit: true, TallyPreview: true, ChallengeSupport: true}, got)
	for _, key := range []string{types.QueryOptionAudit, types.QueryOptionTallyPreview, types.QueryOptionChallengeSupport} {
		_, err := types.ReadQueryOptions(appOptions{key: "on"})
		require.ErrorContains(t, err, key)
		require.ErrorContains(t, err, "is not true or false")
	}

	require.ErrorContains(t, types.QueryOptions{MaxPageSize: 99}.Validate(), "at least 100")
	require.NoError(t, types.QueryOptions{MaxPageSize: 100}.Validate())
	require.Equal(t, types.AppConfig{Queries: def}, types.DefaultAppConfig())
}
