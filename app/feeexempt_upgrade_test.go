package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	dbm "github.com/cosmos/cosmos-db"

	"cosmossdk.io/log"
	"cosmossdk.io/store"
	"cosmossdk.io/store/metrics"
	storetypes "cosmossdk.io/store/types"
	upgradetypes "cosmossdk.io/x/upgrade/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/module"

	feeexempttypes "github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
	network "github.com/nodelabs-sdk/nodelabs/x/network"
	v2 "github.com/nodelabs-sdk/nodelabs/x/network/migrations/v2"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// This app ships no upgrade handlers: nodelabsd is a test chain. The
// migration that moves the caps on a zero-fee transaction out of x/network is
// a library for chains with their own handler (x/feeexempt/README.md, the
// upgrade guide). These tests run that library the way such a handler does,
// with a handler defined here and registered on the test's app instance.

// testUpgradeName is the upgrade the tests schedule. It is registered only on
// the test's app instance.
const testUpgradeName = "test-move-fee-exempt-caps"

// feeExemptCapsHandler is the handler of the upgrade guide: read the caps
// with the version 2 settings type, run the module migrations, write the caps
// into x/feeexempt. A chain already at x/network version 3 has no caps left
// to read, so the handler skips the copy there instead of failing (and so
// halting the chain).
func feeExemptCapsHandler(app *NodelabsApp) upgradetypes.UpgradeHandler {
	return func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
		if fromVM[networktypes.ModuleName] >= 3 {
			return app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
		}
		maxGas, maxMsgs, maxTxBytes, err := app.NetworkKeeper.LegacyFeeExemptCaps(ctx)
		if err != nil {
			return nil, fmt.Errorf("read the fee-exempt caps from x/network: %w", err)
		}
		vm, err := app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
		if err != nil {
			return nil, err
		}
		if err := app.FeeExemptKeeper.ImportCaps(ctx, maxGas, maxMsgs, maxTxBytes); err != nil {
			return nil, fmt.Errorf("import the fee-exempt caps: %w", err)
		}
		return vm, nil
	}
}

// rewindToV040Alpha2 rewrites the state behind ctx into the shape a chain on
// v0.4.0-alpha.2 has: x/network at version 2 with the three caps stored in
// its settings, and no x/feeexempt (no settings, not in the version map). It
// returns the version 3 part of the x/network settings it stored.
func rewindToV040Alpha2(t *testing.T, f *appFixture, ctx sdk.Context, gas, msgs, size uint64) networktypes.Params {
	t.Helper()
	kept, err := f.app.NetworkKeeper.GetParams(ctx)
	require.NoError(t, err)
	kept.StatusDailyLimit = 23 // away from the default, to show it survives
	legacy := v2.Params{Kept: kept, MaxGaslessGas: gas, MaxGaslessMsgs: msgs, MaxGaslessTxBytes: size}
	bz, err := legacy.Marshal()
	require.NoError(t, err)
	ctx.KVStore(f.app.GetKey(networktypes.StoreKey)).Set(networktypes.ParamsPrefix, bz)

	require.NoError(t, f.app.FeeExemptKeeper.Params.Remove(ctx))
	ctx.KVStore(f.app.GetKey(upgradetypes.StoreKey)).Delete(append([]byte{upgradetypes.VersionMapByte}, feeexempttypes.ModuleName...))
	require.NoError(t, f.app.UpgradeKeeper.SetModuleVersionMap(ctx, map[string]uint64{networktypes.ModuleName: 2}))

	vm, err := f.app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(2), vm[networktypes.ModuleName])
	require.NotContains(t, vm, feeexempttypes.ModuleName)
	return kept
}

// runUpgrade schedules the named upgrade for the next block and produces
// that block, so the handler runs in the PreBlocker as on a live chain.
func (f *appFixture) runUpgrade(t *testing.T, name string) {
	t.Helper()
	// A binary that holds the handler refuses to run any block before the
	// upgrade height while the plan is pending, so the plan is for the next
	// block.
	require.NoError(t, f.app.UpgradeKeeper.ScheduleUpgrade(f.uncachedCtx(), upgradetypes.Plan{Name: name, Height: f.height + 1}))
	f.nextBlock(t)
	done, err := f.app.UpgradeKeeper.GetDoneHeight(f.queryCtx(), name)
	require.NoError(t, err)
	require.Equal(t, f.height, done)
}

// testMigrationCarriesCaps starts from committed state shaped like
// v0.4.0-alpha.2 with non-default caps and runs an upgrade whose handler
// takes the three steps of the upgrade guide (LegacyFeeExemptCaps, the
// module migrations, ImportCaps). It finds the same caps in x/feeexempt
// afterwards. The x/network settings lose the three fields and keep
// everything else; reading the old caps afterwards fails; zero-fee
// transactions work under the carried caps. A second upgrade on the migrated
// chain skips the copy and leaves the caps alone.
//
// It leaves the chain upgraded.
func testMigrationCarriesCaps(t *testing.T, f *appFixture) {
	const gas, msgs, size = 900_000, 7, 31_337
	f.app.UpgradeKeeper.SetUpgradeHandler(testUpgradeName, feeExemptCapsHandler(f.app))

	kept := rewindToV040Alpha2(t, f, f.uncachedCtx(), gas, msgs, size)
	f.nextBlock(t)
	f.runUpgrade(t, testUpgradeName)
	ctx := f.queryCtx()

	got, err := f.app.FeeExemptKeeper.GetParams(ctx)
	require.NoError(t, err)
	want := feeexempttypes.DefaultParams()
	want.MaxGas, want.MaxMsgs, want.MaxTxBytes = gas, msgs, size
	want.DisabledMessages = nil // an empty list is stored as none
	require.Equal(t, want, got)

	networkParams, err := f.app.NetworkKeeper.GetParams(ctx)
	require.NoError(t, err)
	require.Equal(t, kept, networkParams)
	stored := ctx.KVStore(f.app.GetKey(networktypes.StoreKey)).Get(networktypes.ParamsPrefix)
	wantBytes, err := kept.Marshal()
	require.NoError(t, err)
	require.Equal(t, wantBytes, stored, "the x/network settings are re-encoded without fields 8 to 10")

	_, _, _, err = f.app.NetworkKeeper.LegacyFeeExemptCaps(ctx)
	require.Error(t, err, "reading the old caps after the migration must fail")

	vm, err := f.app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(network.ConsensusVersion), vm[networktypes.ModuleName])
	require.Equal(t, uint64(1), vm[feeexempttypes.ModuleName])

	// Zero-fee transactions work after the upgrade, under the imported caps.
	activate, _ := f.activateMsg()
	res := f.nextBlock(t, f.signTx(t, f.key, f.gasLimit(t, activate), nil, activate))
	require.Zero(t, res[0].Code, res[0].Log)
	over := make([]sdk.Msg, msgs+1)
	for i := range over {
		over[i], _ = f.activateMsg()
	}
	res = f.nextBlock(t, f.signTx(t, f.key, want.MaxGas, nil, over...))
	require.Equal(t, sdkerrors.ErrTooManySignatures.ABCICode(), res[0].Code, res[0].Log)

	// The same handler run again, on a chain already at x/network version 3,
	// skips the copy: the upgrade succeeds and the caps stay as they are.
	const again = testUpgradeName + "-again"
	f.app.UpgradeKeeper.SetUpgradeHandler(again, feeExemptCapsHandler(f.app))
	f.runUpgrade(t, again)
	got, err = f.app.FeeExemptKeeper.GetParams(f.queryCtx())
	require.NoError(t, err)
	require.Equal(t, want, got)
}

// TestFeeExemptStoreLoader: a database written without the feeexempt store
// loads with it at the upgrade height through the store loader of the
// upgrade guide, and the new store is usable and committed.
func TestFeeExemptStoreLoader(t *testing.T) {
	db := dbm.NewMemDB()
	networkKey := storetypes.NewKVStoreKey(networktypes.StoreKey)
	feeexemptKey := storetypes.NewKVStoreKey(feeexempttypes.StoreKey)

	// The old binary: no feeexempt store. Commit two versions.
	old := store.NewCommitMultiStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	old.MountStoreWithDB(networkKey, storetypes.StoreTypeIAVL, nil)
	require.NoError(t, old.LoadLatestVersion())
	for i := 0; i < 2; i++ {
		old.GetCommitKVStore(networkKey).Set([]byte{byte(i)}, []byte("v"))
		old.Commit()
	}

	// The new binary restarting at upgrade height 3.
	upgraded := store.NewCommitMultiStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	upgraded.MountStoreWithDB(networkKey, storetypes.StoreTypeIAVL, nil)
	upgraded.MountStoreWithDB(feeexemptKey, storetypes.StoreTypeIAVL, nil)
	loader := upgradetypes.UpgradeStoreLoader(3, &storetypes.StoreUpgrades{Added: []string{feeexempttypes.StoreKey}})
	require.NoError(t, loader(upgraded))
	upgraded.GetCommitKVStore(feeexemptKey).Set([]byte("k"), []byte("v"))
	id := upgraded.Commit()
	require.Equal(t, int64(3), id.Version)
	require.Equal(t, []byte("v"), upgraded.GetCommitKVStore(feeexemptKey).Get([]byte("k")))
	require.Equal(t, []byte("v"), upgraded.GetCommitKVStore(networkKey).Get([]byte{1}))
}
