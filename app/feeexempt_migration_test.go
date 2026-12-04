package app

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	sdk "github.com/cosmos/cosmos-sdk/types"

	network "github.com/nodelabs-sdk/nodelabs/x/network"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// This app ships no upgrade handler: nodelabsd is a test chain. The upgrade
// that removes the caps on a zero-fee transaction from x/network needs only
// the ordinary module migrations, which is what a chain's standard handler
// runs. This test runs them directly on committed state shaped like
// v0.4.0-alpha.2.

// v2Settings encodes kept as the v0.4.0-alpha.2 binary stored its settings:
// fields 1 to 7, then the three caps in fields 8 to 10, then field 11 (the
// owner). Version 3 has no fields 8 to 10.
func v2Settings(t *testing.T, kept networktypes.Params, gas, msgs, size uint64) []byte {
	t.Helper()
	head := kept
	head.Owner = ""
	bz, err := head.Marshal()
	require.NoError(t, err)
	for _, f := range []struct {
		num protowire.Number
		v   uint64
	}{{8, gas}, {9, msgs}, {10, size}} {
		bz = protowire.AppendTag(bz, f.num, protowire.VarintType)
		bz = protowire.AppendVarint(bz, f.v)
	}
	if kept.Owner != "" {
		bz = protowire.AppendTag(bz, 11, protowire.BytesType)
		bz = protowire.AppendString(bz, kept.Owner)
	}
	return bz
}

// testMigrationFromV040Alpha2 rewinds the committed state to the shape a
// chain on v0.4.0-alpha.2 has (x/network at consensus version 2, its settings
// holding non-default caps in fields 8 to 10), runs the module migrations as
// a standard upgrade handler would, and finds: the settings rewritten without
// those fields and otherwise unchanged, x/network at version 3, its genesis
// export and import round-tripping, and zero-fee activation, status update
// and deactivation working under the limits in code (the old caps are not
// carried anywhere).
func testMigrationFromV040Alpha2(t *testing.T, f *appFixture) {
	ctx := f.uncachedCtx()
	kept, err := f.app.NetworkKeeper.GetParams(ctx)
	require.NoError(t, err)
	origStatusLimit := kept.StatusDailyLimit
	kept.StatusDailyLimit = 23 // away from its value, to show it survives
	legacy := v2Settings(t, kept, 1_234_567, 7, 31_337)
	ctx.KVStore(f.app.GetKey(networktypes.StoreKey)).Set(networktypes.ParamsPrefix, legacy)
	vm, err := f.app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	vm[networktypes.ModuleName] = 2
	require.NoError(t, f.app.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	f.nextBlock(t)

	// The stored record carries the caps: version 3's type decodes it but
	// would drop them on re-encoding.
	stored := f.queryCtx().KVStore(f.app.GetKey(networktypes.StoreKey)).Get(networktypes.ParamsPrefix)
	require.Equal(t, legacy, stored)
	keptBytes, err := kept.Marshal()
	require.NoError(t, err)
	require.NotEqual(t, keptBytes, stored)

	// The standard upgrade: run the module migrations, store the new map.
	ctx = f.uncachedCtx()
	fromVM, err := f.app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(2), fromVM[networktypes.ModuleName])
	toVM, err := f.app.ModuleManager.RunMigrations(ctx, f.app.Configurator(), fromVM)
	require.NoError(t, err)
	require.NoError(t, f.app.UpgradeKeeper.SetModuleVersionMap(ctx, toVM))
	f.nextBlock(t)

	qctx := f.queryCtx()
	got, err := f.app.NetworkKeeper.GetParams(qctx)
	require.NoError(t, err)
	require.Equal(t, kept, got)
	require.Equal(t, keptBytes, qctx.KVStore(f.app.GetKey(networktypes.StoreKey)).Get(networktypes.ParamsPrefix),
		"the x/network settings are re-encoded without fields 8 to 10")
	vm, err = f.app.UpgradeKeeper.GetModuleVersionMap(qctx)
	require.NoError(t, err)
	require.Equal(t, uint64(network.ConsensusVersion), vm[networktypes.ModuleName])
	require.Equal(t, uint64(3), vm[networktypes.ModuleName])

	// Export and import round-trip after the migration.
	testNetworkGenesisExportImport(t, f)

	// Zero-fee transactions work after the migration, under the limits in
	// code: the old cap of 7 messages is not in force (ten activations go
	// through), and the old gas cap of 1,234,567 is not either.
	activate, node := f.activateMsg()
	res := f.nextBlock(t, f.signTx(t, f.key, f.gasLimit(t, activate), nil, activate))
	require.Zero(t, res[0].Code, res[0].Log)
	status := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}
	res = f.nextBlock(t, f.signTx(t, node, f.gasLimit(t, status), nil, status))
	require.Zero(t, res[0].Code, res[0].Log)
	deactivate := &networktypes.MsgDeactivateNode{Signer: f.operator.addr.String(), NodeAddress: node.addr.String()}
	res = f.nextBlock(t, f.signTx(t, f.operator, f.gasLimit(t, deactivate), nil, deactivate))
	require.Zero(t, res[0].Code, res[0].Log)

	ten := make([]sdk.Msg, 10)
	for i := range ten {
		ten[i], _ = f.activateMsg()
	}
	res = f.nextBlock(t, f.signTx(t, f.key, f.gasLimit(t, ten...), nil, ten...))
	require.Zero(t, res[0].Code, res[0].Log)
	one, _ := f.activateMsg()
	res = f.nextBlock(t, f.signTx(t, f.key, FeeExemptMaxGas+1, nil, one))
	require.NotZero(t, res[0].Code, "a declared gas above the transaction's limit is rejected")

	// Put the status limit back for the steps after this one.
	ctx = f.uncachedCtx()
	kept.StatusDailyLimit = origStatusLimit
	require.NoError(t, f.app.NetworkKeeper.Params.Set(ctx, kept))
	f.nextBlock(t)
}
