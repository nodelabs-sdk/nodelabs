package license_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	"github.com/nodelabs-sdk/nodelabs/x/license"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// TestModuleMigrations: the module is at consensus version 3 and the
// migrations to it are registered, so an upgrade from version 2 — or from 1 —
// runs them and ends at 3.
func TestModuleMigrations(t *testing.T) {
	require.Equal(t, 3, license.ConsensusVersion)

	for _, from := range []uint64{1, 2} {
		f := keepertest.NewLicenseFixture(t)
		registry := codectypes.NewInterfaceRegistry()
		types.RegisterInterfaces(registry)
		cdc := codec.NewProtoCodec(registry)

		msgRouter := baseapp.NewMsgServiceRouter()
		msgRouter.SetInterfaceRegistry(registry)
		queryRouter := baseapp.NewGRPCQueryRouter()
		queryRouter.SetInterfaceRegistry(registry)
		cfg := module.NewConfigurator(cdc, msgRouter, queryRouter)

		am := license.NewAppModule(cdc, f.Keeper)
		require.Equal(t, uint64(3), am.ConsensusVersion())
		mm := module.NewManager(am)
		require.NoError(t, mm.RegisterServices(cfg))

		vm, err := mm.RunMigrations(f.Ctx, cfg, module.VersionMap{types.ModuleName: from})
		require.NoError(t, err, "from %d", from)
		require.Equal(t, uint64(3), vm[types.ModuleName], "from %d", from)

		require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	}
}
