package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// InitGenesis stores the module account and the bond account with the
// app's permissions when none is stored (security audit, finding 1: before, the account was stored
// on first use, and any module creating an account at an address a message
// names could store an ordinary one there first). A module account already
// stored is kept as it is, whatever its permissions.
func TestInitGenesisStoresModuleAccount(t *testing.T) {
	module := keepertest.ModuleAddress(types.ModuleName).String()
	gs := func(f *keepertest.Fixture) *types.GenesisState {
		g := types.DefaultGenesis()
		g.Params = validParams()
		withTypes(f, g, distType("network"))
		return g
	}

	f := keepertest.NewFixture(t)
	require.Nil(t, f.Accounts.Stored[module])
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs(f)))
	macc, ok := f.Accounts.Stored[module].(sdk.ModuleAccountI)
	require.True(t, ok)
	require.Equal(t, types.ModuleName, macc.GetName())
	require.Equal(t, []string{authtypes.Minter}, macc.GetPermissions())
	bonds, ok := f.Accounts.Stored[keepertest.ModuleAddress(types.BondAccountName).String()].(sdk.ModuleAccountI)
	require.True(t, ok, "the bond account is stored too")
	require.Equal(t, types.BondAccountName, bonds.GetName())
	require.Equal(t, []string{authtypes.Burner}, bonds.GetPermissions())

	f = keepertest.NewFixture(t)
	f.Accounts.StoreModuleAccount(types.ModuleName, authtypes.Burner)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs(f)))
	require.Equal(t, []string{authtypes.Burner}, f.Accounts.Stored[module].(sdk.ModuleAccountI).GetPermissions(),
		"a stored module account is kept; a claim checks its Minter (checkMinter)")
}

// An account at the module address that is not the module's own (an
// ordinary account, or a module account of another name) makes InitGenesis
// return ErrMinterUnavailable before it writes anything, without a panic.
func TestInitGenesisRefusesForeignModuleAddressAccount(t *testing.T) {
	addr := keepertest.ModuleAddress(types.ModuleName)
	for name, acc := range map[string]sdk.AccountI{
		"ordinary account":           authtypes.NewBaseAccountWithAddress(addr),
		"another module's name here": authtypes.NewModuleAccount(authtypes.NewBaseAccountWithAddress(addr), "other", authtypes.Minter),
	} {
		t.Run(name, func(t *testing.T) {
			f := keepertest.NewFixture(t)
			f.Accounts.Stored[addr.String()] = acc
			g := types.DefaultGenesis()
			g.Params = validParams()
			withTypes(f, g, distType("network"))
			var err error
			r := storeReads(t, f, func() {
				require.NotPanics(t, func() { err = f.Keeper.InitGenesis(f.Ctx, g) })
			})
			require.ErrorIs(t, err, types.ErrMinterUnavailable)
			require.ErrorContains(t, err, "is not the distro module account")
			require.Zero(t, r.Writes, "nothing written")
			require.Same(t, acc, f.Accounts.Stored[addr.String()], "the account is left as it was")
		})
	}
}

// ReplaceEarlierModule refuses the same way, leaving the earlier module's
// store and the account as they were; with no account stored it stores the
// module account.
func TestReplaceEarlierModuleModuleAccount(t *testing.T) {
	p := populatedChain(t)
	gs, err := p.Keeper.ExportGenesis(p.Ctx)
	require.NoError(t, err)
	module := keepertest.ModuleAddress(types.ModuleName).String()

	f := earlierModule(t, p)
	planted := authtypes.NewBaseAccountWithAddress(keepertest.ModuleAddress(types.ModuleName))
	f.Accounts.Stored[module] = planted
	before := rawStore(t, f, f.Ctx)
	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	require.NotPanics(t, func() { err = f.Keeper.ReplaceEarlierModule(ctx, gs) })
	require.ErrorIs(t, err, types.ErrMinterUnavailable)
	require.Equal(t, before, rawStore(t, f, f.Ctx), "the store is unchanged")
	require.Empty(t, ctx.EventManager().Events())
	require.Same(t, planted, f.Accounts.Stored[module])

	f = earlierModule(t, p)
	delete(f.Accounts.Stored, module)
	require.NoError(t, f.Keeper.ReplaceEarlierModule(f.Ctx, gs))
	macc, ok := f.Accounts.Stored[module].(sdk.ModuleAccountI)
	require.True(t, ok)
	require.Equal(t, types.ModuleName, macc.GetName())
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}
