package app

import (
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

	feeexempttypes "github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
	network "github.com/nodelabs-sdk/nodelabs/x/network"
	v2 "github.com/nodelabs-sdk/nodelabs/x/network/migrations/v2"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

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

// testUpgradeFeeExemptFailsWithoutCaps: a chain whose x/network settings
// hold no caps (here: already at version 3) makes the handler fail instead
// of importing zeros.
func testUpgradeFeeExemptFailsWithoutCaps(t *testing.T, f *appFixture) {
	ctx, _ := f.uncachedCtx().CacheContext()
	vm, err := f.app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	_, err = f.app.upgradeFeeExempt(ctx, upgradetypes.Plan{}, vm)
	require.ErrorContains(t, err, "read the fee-exempt caps from x/network")
}

// testUpgradeFeeExemptGasFloor: this app's handler keeps the larger of the
// stored gas cap and 700,000, as the v2 handler's cap raise did, and carries
// the other two caps unchanged. It runs on a throwaway branch of the state.
func testUpgradeFeeExemptGasFloor(t *testing.T, f *appFixture) {
	ctx, _ := f.uncachedCtx().CacheContext()
	rewindToV040Alpha2(t, f, ctx, 300_000, 10, 50_000)
	fromVM, err := f.app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)

	_, err = f.app.upgradeFeeExempt(ctx, upgradetypes.Plan{}, fromVM)
	require.NoError(t, err)
	got, err := f.app.FeeExemptKeeper.GetParams(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(upgradeMinFeeExemptGas), got.MaxGas)
	require.Equal(t, uint64(10), got.MaxMsgs)
	require.Equal(t, uint64(50_000), got.MaxTxBytes)
}

// upgradeCarriesCaps returns a test that starts from committed state shaped
// like v0.4.0-alpha.2 with non-default caps, schedules the named upgrade and
// produces the upgrade block, so the handler runs in the PreBlocker as on a
// live chain. It finds the same caps in x/feeexempt afterwards. The x/network
// settings lose the three fields and keep everything else; reading the old
// caps afterwards fails; zero-fee transactions work under the carried caps.
//
// It leaves the chain upgraded. Each name can run once per chain, and each
// run starts by rewinding the state.
func upgradeCarriesCaps(name string, gas, msgs, size uint64) func(*testing.T, *appFixture) {
	return func(t *testing.T, f *appFixture) {
		testUpgradeCarriesCaps(t, f, name, gas, msgs, size)
	}
}

func testUpgradeCarriesCaps(t *testing.T, f *appFixture, name string, gas, msgs, size uint64) {
	kept := rewindToV040Alpha2(t, f, f.uncachedCtx(), gas, msgs, size)
	f.nextBlock(t)

	// A binary that holds the handler refuses to run any block before the
	// upgrade height while the plan is pending, so the plan is for the next
	// block.
	require.NoError(t, f.app.UpgradeKeeper.ScheduleUpgrade(f.uncachedCtx(), upgradetypes.Plan{Name: name, Height: f.height + 1}))
	f.nextBlock(t)
	ctx := f.queryCtx()
	done, err := f.app.UpgradeKeeper.GetDoneHeight(ctx, name)
	require.NoError(t, err)
	require.Equal(t, f.height, done)

	got, err := f.app.FeeExemptKeeper.GetParams(ctx)
	require.NoError(t, err)
	want := feeexempttypes.DefaultParams()
	want.MaxGas, want.MaxMsgs, want.MaxTxBytes = max(gas, upgradeMinFeeExemptGas), msgs, size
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
}

func TestStoreUpgrades(t *testing.T) {
	for _, name := range []string{UpgradeNameFeeExempt, UpgradeNameDenormalizedCounts} {
		require.Equal(t, &storetypes.StoreUpgrades{Added: []string{feeexempttypes.StoreKey}}, storeUpgradesFor(name), name)
	}
	require.Nil(t, storeUpgradesFor(""))
	require.Nil(t, storeUpgradesFor("some-other-upgrade"))
}

// TestFeeExemptStoreLoader: a database written without the feeexempt store
// loads with it at the upgrade height through the store loader this app
// installs, and the new store is usable and committed.
func TestFeeExemptStoreLoader(t *testing.T) {
	for _, name := range feeExemptUpgradeNames {
		t.Run(name, func(t *testing.T) { testFeeExemptStoreLoader(t, name) })
	}
}

func testFeeExemptStoreLoader(t *testing.T, name string) {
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
	loader := upgradetypes.UpgradeStoreLoader(3, storeUpgradesFor(name))
	require.NoError(t, loader(upgraded))
	upgraded.GetCommitKVStore(feeexemptKey).Set([]byte("k"), []byte("v"))
	id := upgraded.Commit()
	require.Equal(t, int64(3), id.Version)
	require.Equal(t, []byte("v"), upgraded.GetCommitKVStore(feeexemptKey).Get([]byte("k")))
	require.Equal(t, []byte("v"), upgraded.GetCommitKVStore(networkKey).Get([]byte{1}))
}
