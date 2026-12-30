package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"text/template"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/cmd/nodelabsd/cmd"
	"github.com/nodelabs-sdk/nodelabs/config"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// nodelabsd init writes the distro.queries section into app.toml with each
// option's default, and the node reads the file it wrote back to the
// defaults. The audit query's option before it was renamed is not written;
// read off, it changes nothing, and read on, it is refused.
func TestInitWritesDistroQueryOptions(t *testing.T) {
	home := t.TempDir()
	root := cmd.NewRootCmd()
	root.SetArgs([]string{"init", "test-node", "--home", home, "--chain-id", "nodelabs-test-1"})
	require.NoError(t, root.Execute())

	path := filepath.Join(home, "config", "app.toml")
	bz, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(bz), "[distro.queries]")
	require.Contains(t, string(bz), "max-page-size = 1000")
	require.Contains(t, string(bz), "\nmodule-audit = false")
	require.Contains(t, string(bz), "\ndistribution-audit = false")
	require.NotContains(t, string(bz), "\naudit =", "the option's name before v0.4.3-alpha.13")
	require.Contains(t, string(bz), "tally-preview = false")
	require.Contains(t, string(bz), "challenge-support = false")

	v := viper.New()
	v.SetConfigFile(path)
	require.NoError(t, v.ReadInConfig())
	got, err := distrotypes.ReadQueryOptions(v)
	require.NoError(t, err)
	require.Equal(t, distrotypes.DefaultQueryOptions(), got)

	// An operator's own values are read back as written.
	v.Set(distrotypes.QueryOptionMaxPageSize, 250)
	v.Set(distrotypes.QueryOptionModuleAudit, true)
	got, err = distrotypes.ReadQueryOptions(v)
	require.NoError(t, err)
	require.Equal(t, distrotypes.QueryOptions{MaxPageSize: 250, ModuleAudit: true}, got)

	// An app.toml an earlier init wrote, with the audit query's old option
	// off, is read as before; with it on, the node does not start.
	v.Set("distro.queries.audit", false)
	got, err = distrotypes.ReadQueryOptions(v)
	require.NoError(t, err)
	require.Equal(t, distrotypes.QueryOptions{MaxPageSize: 250, ModuleAudit: true}, got)
	v.Set("distro.queries.audit", true)
	_, err = distrotypes.ReadQueryOptions(v)
	require.ErrorContains(t, err, "it was renamed distro.queries.module-audit")
}

// The app.toml template writes each audit option under its own key with its
// own value: rendered with the two set differently, each way round, the
// file reads back to the options it was rendered with.
func TestTemplateWritesEachAuditOption(t *testing.T) {
	for _, c := range []struct{ module, distribution bool }{{true, false}, {false, true}} {
		tmpl, cfg := config.InitAppConfig("anode", 9000)
		app := cfg.(config.AppConfig)
		app.Distro.Queries.ModuleAudit, app.Distro.Queries.DistributionAudit = c.module, c.distribution
		parsed, err := template.New("app.toml").Parse(tmpl)
		require.NoError(t, err)
		path := filepath.Join(t.TempDir(), "app.toml")
		out, err := os.Create(path)
		require.NoError(t, err)
		require.NoError(t, parsed.Execute(out, app))
		require.NoError(t, out.Close())

		v := viper.New()
		v.SetConfigFile(path)
		require.NoError(t, v.ReadInConfig())
		require.Equal(t, c.module, v.GetBool("distro.queries.module-audit"))
		require.Equal(t, c.distribution, v.GetBool("distro.queries.distribution-audit"))
		got, err := distrotypes.ReadQueryOptions(v)
		require.NoError(t, err)
		require.Equal(t, distrotypes.QueryOptions{MaxPageSize: 1000, ModuleAudit: c.module, DistributionAudit: c.distribution}, got)
	}
}
