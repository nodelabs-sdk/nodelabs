package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/cmd/nodelabsd/cmd"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// nodelabsd init writes the distro.queries section into app.toml with each
// option's default, and the node reads the file it wrote back to the
// defaults.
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
	require.Contains(t, string(bz), "audit = false")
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
	v.Set(distrotypes.QueryOptionAudit, true)
	got, err = distrotypes.ReadQueryOptions(v)
	require.NoError(t, err)
	require.Equal(t, distrotypes.QueryOptions{MaxPageSize: 250, Audit: true}, got)
}
