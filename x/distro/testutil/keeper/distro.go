// Package keeper builds a distro keeper on an in-memory store for tests.
package keeper

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/log"
	"cosmossdk.io/store"
	"cosmossdk.io/store/metrics"
	storetypes "cosmossdk.io/store/types"
	dbm "github.com/cosmos/cosmos-db"

	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Fixture is a distro keeper with a fresh authority. No owner is set. Store
// is the multistore under Ctx, for tests that trace store access.
type Fixture struct {
	Keeper    keeper.Keeper
	Ctx       sdk.Context
	Authority string
	Cdc       codec.Codec
	Store     storetypes.CommitMultiStore
}

// NewFixture builds the fixture.
func NewFixture(t testing.TB) *Fixture {
	t.Helper()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	db := dbm.NewMemDB()
	ms := store.NewCommitMultiStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	ms.MountStoreWithDB(key, storetypes.StoreTypeIAVL, db)
	require.NoError(t, ms.LoadLatestVersion())

	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)
	authority := sample.AccAddress()
	k := keeper.NewKeeper(cdc, runtime.NewKVStoreService(key), log.NewNopLogger(), authority)
	ctx := sdk.NewContext(ms, tmproto.Header{}, false, log.NewNopLogger())
	return &Fixture{Keeper: k, Ctx: ctx, Authority: authority, Cdc: cdc, Store: ms}
}
