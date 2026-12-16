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

// recordingConfigurator records the migrations a module registers.
type recordingConfigurator struct {
	module.Configurator
	from []uint64
}

func (c *recordingConfigurator) RegisterMigration(moduleName string, fromVersion uint64, handler module.MigrationHandler) error {
	c.from = append(c.from, fromVersion)
	return c.Configurator.RegisterMigration(moduleName, fromVersion, handler)
}

// TestModuleMigrations pins the module at consensus version 2, the version
// mainnet runs, with exactly one migration registered: 1 to 2. Vote weights
// and license holds, which once raised it to 3 and 4 on pre-release test
// networks, left the module, so the stored state is the version 2 shape
// again. Do not raise the version without a real state change and a
// migration from mainnet's version 2: an upgrade would otherwise run no
// migration while every node records a version no store change matches.
func TestModuleMigrations(t *testing.T) {
	require.Equal(t, 2, license.ConsensusVersion)

	f := keepertest.NewLicenseFixture(t)
	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)

	msgRouter := baseapp.NewMsgServiceRouter()
	msgRouter.SetInterfaceRegistry(registry)
	queryRouter := baseapp.NewGRPCQueryRouter()
	queryRouter.SetInterfaceRegistry(registry)
	cfg := &recordingConfigurator{Configurator: module.NewConfigurator(cdc, msgRouter, queryRouter)}

	am := license.NewAppModule(cdc, f.Keeper)
	require.Equal(t, uint64(2), am.ConsensusVersion())
	am.RegisterServices(cfg)
	require.Equal(t, []uint64{1}, cfg.from, "exactly one migration, from version 1")

	// An upgrade from version 1 runs it and ends at 2.
	mm := module.NewManager(am)
	vm, err := mm.RunMigrations(f.Ctx, cfg.Configurator, module.VersionMap{types.ModuleName: 1})
	require.NoError(t, err)
	require.Equal(t, uint64(2), vm[types.ModuleName])
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}
