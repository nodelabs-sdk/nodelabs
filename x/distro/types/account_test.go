package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The module's two accounts (D-226): distro with Minter only, and
// distro_bonds with Burner only when slashed bonds may be burned. Each call
// returns a map and slices of its own.
func TestModuleAccountPermissions(t *testing.T) {
	require.Equal(t, "distro_bonds", types.BondAccountName)
	require.Equal(t, map[string][]string{"distro": {authtypes.Minter}, "distro_bonds": {authtypes.Burner}},
		types.ModuleAccountPermissions(true))
	require.Equal(t, map[string][]string{"distro": {authtypes.Minter}, "distro_bonds": {}},
		types.ModuleAccountPermissions(false))
	a := types.ModuleAccountPermissions(true)
	a[types.ModuleName][0] = "changed"
	a[types.BondAccountName][0] = "changed"
	require.Equal(t, authtypes.Minter, types.ModuleAccountPermissions(true)[types.ModuleName][0])
	require.Equal(t, authtypes.Burner, types.ModuleAccountPermissions(true)[types.BondAccountName][0])
}
