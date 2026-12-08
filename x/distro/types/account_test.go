package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The module account permissions list Minter always and Burner only when
// slashed bonds may be burned, and each call returns a slice of its own.
func TestModuleAccountPermissions(t *testing.T) {
	require.Equal(t, []string{authtypes.Minter, authtypes.Burner}, types.ModuleAccountPermissions(true))
	require.Equal(t, []string{authtypes.Minter}, types.ModuleAccountPermissions(false))
	a := types.ModuleAccountPermissions(true)
	a[0] = "changed"
	require.Equal(t, authtypes.Minter, types.ModuleAccountPermissions(true)[0])
}
