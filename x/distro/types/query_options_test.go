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
// four queries off); max-page-size lowered, raised, at 100 and in the forms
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
		require.False(t, got.ModuleAudit || got.DistributionAudit || got.TallyPreview || got.ChallengeSupport, name)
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
		types.QueryOptionModuleAudit:       true,
		types.QueryOptionDistributionAudit: "true",
		types.QueryOptionTallyPreview:      "true",
		types.QueryOptionChallengeSupport:  true,
	}
	got, err = types.ReadQueryOptions(all)
	require.NoError(t, err)
	require.Equal(t, types.QueryOptions{MaxPageSize: 1000, ModuleAudit: true, DistributionAudit: true, TallyPreview: true, ChallengeSupport: true}, got)
	for _, key := range []string{types.QueryOptionModuleAudit, types.QueryOptionDistributionAudit, types.QueryOptionTallyPreview, types.QueryOptionChallengeSupport} {
		_, err := types.ReadQueryOptions(appOptions{key: "on"})
		require.ErrorContains(t, err, key)
		require.ErrorContains(t, err, "is not true or false")
	}

	require.ErrorContains(t, types.QueryOptions{MaxPageSize: 99}.Validate(), "at least 100")
	require.NoError(t, types.QueryOptions{MaxPageSize: 100}.Validate())
	require.Equal(t, types.AppConfig{Queries: def}, types.DefaultAppConfig())
}

// The audit query's option before it was renamed, distro.queries.audit: set
// to true, the node does not start, and the error names the new option; set
// to false, as a node's init wrote it before the rename, it is ignored and
// changes nothing; of the wrong kind, it is refused as any option is. It
// never turns either audit query on.
func TestRetiredQueryOption(t *testing.T) {
	const old = "distro.queries.audit"
	require.Equal(t, []struct{ Key, ReplacedBy string }{{old, types.QueryOptionModuleAudit}}, types.RetiredQueryOptions)

	for _, v := range []any{true, "true"} {
		_, err := types.ReadQueryOptions(appOptions{old: v, types.QueryOptionModuleAudit: true})
		require.EqualError(t, err, "distro.queries.audit = true in app.toml is no longer read: it was renamed distro.queries.module-audit; set distro.queries.module-audit = true instead and remove distro.queries.audit")
	}
	for _, v := range []any{false, "false"} {
		got, err := types.ReadQueryOptions(appOptions{old: v})
		require.NoError(t, err)
		require.Equal(t, types.DefaultQueryOptions(), got)
	}
	got, err := types.ReadQueryOptions(appOptions{old: false, types.QueryOptionModuleAudit: true})
	require.NoError(t, err)
	require.Equal(t, types.QueryOptions{MaxPageSize: 1000, ModuleAudit: true}, got)

	_, err = types.ReadQueryOptions(appOptions{old: "on"})
	require.ErrorContains(t, err, old+" in app.toml")
	require.ErrorContains(t, err, "is not true or false")
}

// The audit options' keys are pinned to their text, the keys an operator
// writes in app.toml: the other tests compare with the constants.
func TestAuditQueryOptionKeys(t *testing.T) {
	require.Equal(t, "distro.queries.module-audit", types.QueryOptionModuleAudit)
	require.Equal(t, "distro.queries.distribution-audit", types.QueryOptionDistributionAudit)
}
