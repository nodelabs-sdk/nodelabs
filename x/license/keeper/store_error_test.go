package keeper_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	corestore "cosmossdk.io/core/store"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	"cosmossdk.io/store"
	"cosmossdk.io/store/metrics"
	storetypes "cosmossdk.io/store/types"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

var errInjected = errors.New("injected store read failure")

// keeperWithService builds a keeper over an IAVL store reached through the
// store service wrap returns, so tests can observe or break store access.
func keeperWithService(t testing.TB, wrap func(corestore.KVStoreService) corestore.KVStoreService) (keeper.Keeper, sdk.Context) {
	t.Helper()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	db := dbm.NewMemDB()
	ms := store.NewCommitMultiStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	ms.MountStoreWithDB(key, storetypes.StoreTypeIAVL, db)
	require.NoError(t, ms.LoadLatestVersion())
	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	k := keeper.NewKeeper(codec.NewProtoCodec(registry), wrap(runtime.NewKVStoreService(key)),
		log.NewNopLogger(), "", keepertest.NewFakeAccountKeeper())
	return k, sdk.NewContext(ms, tmproto.Header{}, false, log.NewNopLogger())
}

// failingReads makes every Get of a key under *prefix fail while *prefix is
// non-nil. Has is left alone, so grant checks still work.
type failingReads struct {
	inner  corestore.KVStoreService
	prefix *[]byte
}

func (s failingReads) OpenKVStore(ctx context.Context) corestore.KVStore {
	return failingStore{s.inner.OpenKVStore(ctx), s.prefix}
}

type failingStore struct {
	corestore.KVStore
	prefix *[]byte
}

func (s failingStore) Get(key []byte) ([]byte, error) {
	if *s.prefix != nil && bytes.HasPrefix(key, *s.prefix) {
		return nil, errInjected
	}
	return s.KVStore.Get(key)
}

// storeErrorFixture is a keeper whose reads under one prefix can be made to
// fail, with an owner, a license type "node", one license (id 1) and the
// grants the msg server needs.
type storeErrorFixture struct {
	k      keeper.Keeper
	ctx    sdk.Context
	ms     types.MsgServer
	q      keeper.Querier
	owner  string
	failOn *[]byte
}

func newStoreErrorFixture(t *testing.T) *storeErrorFixture {
	t.Helper()
	var failOn []byte
	k, ctx := keeperWithService(t, func(inner corestore.KVStoreService) corestore.KVStoreService {
		return failingReads{inner, &failOn}
	})
	owner := sample.AccAddress()
	require.NoError(t, k.Params.Set(ctx, types.Params{Owner: owner}))
	require.NoError(t, k.Grants.Set(ctx, owner, types.ActionCreateType, ""))
	ms := keeper.NewMsgServerImpl(k)
	_, err := ms.CreateLicenseType(ctx, &types.MsgCreateLicenseType{Creator: owner, Id: "node", MaxSupply: math.NewInt(10)})
	require.NoError(t, err)
	require.NoError(t, k.Grants.Set(ctx, owner, types.ActionIssue, "node"))
	_, err = ms.IssueLicenses(ctx, &types.MsgIssueLicenses{Issuer: owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node", Holder: sample.AccAddress(), StartDate: "2026-01-01", Count: 1},
	}})
	require.NoError(t, err)
	return &storeErrorFixture{k: k, ctx: ctx, ms: ms, q: keeper.NewQuerier(k), owner: owner, failOn: &failOn}
}

func (f *storeErrorFixture) fail(prefix []byte) { *f.failOn = prefix }

// TestGetSurfacesStoreErrors: a failing store read comes back from
// GetLicenseType and GetLicense as an error, not as "not found", while a
// record that is really absent is still reported as not found without error.
func TestGetSurfacesStoreErrors(t *testing.T) {
	f := newStoreErrorFixture(t)
	k, ctx := f.k, f.ctx

	// Absent records: not found, no error.
	_, found, err := k.GetLicenseType(ctx, "missing")
	require.NoError(t, err)
	require.False(t, found)
	_, found, err = k.GetLicense(ctx, 2)
	require.NoError(t, err)
	require.False(t, found)

	// Present records read normally.
	_, found, err = k.GetLicenseType(ctx, "node")
	require.NoError(t, err)
	require.True(t, found)
	_, found, err = k.GetLicense(ctx, 1)
	require.NoError(t, err)
	require.True(t, found)

	// A failing read is an error, for present and absent records alike.
	f.fail(types.LicenseTypePrefix)
	for _, id := range []string{"node", "missing"} {
		_, found, err = k.GetLicenseType(ctx, id)
		require.ErrorIs(t, err, errInjected, id)
		require.False(t, found)
	}
	f.fail(types.LicensePrefix)
	for _, id := range []uint64{1, 2} {
		_, found, err = k.GetLicense(ctx, id)
		require.ErrorIs(t, err, errInjected)
		require.False(t, found)
	}
}

// TestHandlersSurfaceStoreErrors: every msg and query handler that reads a
// license type or a license returns a read failure as that error, never as
// "not found" (or, for create, as "absent, go ahead").
func TestHandlersSurfaceStoreErrors(t *testing.T) {
	t.Run("create on an existing type does not overwrite", func(t *testing.T) {
		f := newStoreErrorFixture(t)
		f.fail(types.LicenseTypePrefix)
		_, err := f.ms.CreateLicenseType(f.ctx, &types.MsgCreateLicenseType{Creator: f.owner, Id: "node", Transferrable: true, MaxSupply: math.ZeroInt()})
		require.ErrorIs(t, err, errInjected)
		f.fail(nil)
		lt, found, err := f.k.GetLicenseType(f.ctx, "node")
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, "10", lt.MaxSupply.String())
		require.Equal(t, "1", lt.ActiveCount.String())
		require.False(t, lt.Transferrable)
	})
	t.Run("update", func(t *testing.T) {
		f := newStoreErrorFixture(t)
		f.fail(types.LicenseTypePrefix)
		_, err := f.ms.UpdateLicenseType(f.ctx, &types.MsgUpdateLicenseType{Owner: f.owner, Id: "node", Transferrable: true})
		require.ErrorIs(t, err, errInjected)
		require.NotErrorIs(t, err, types.ErrLicenseTypeNotFound)
	})
	t.Run("issue", func(t *testing.T) {
		f := newStoreErrorFixture(t)
		f.fail(types.LicenseTypePrefix)
		_, err := f.ms.IssueLicenses(f.ctx, &types.MsgIssueLicenses{Issuer: f.owner, Entries: []types.IssueLicenseEntry{
			{LicenseTypeId: "node", Holder: sample.AccAddress(), StartDate: "2026-01-01", Count: 1},
		}})
		require.ErrorIs(t, err, errInjected)
		require.NotErrorIs(t, err, types.ErrLicenseTypeNotFound)
	})
	t.Run("license type query", func(t *testing.T) {
		f := newStoreErrorFixture(t)
		f.fail(types.LicenseTypePrefix)
		_, err := f.q.LicenseType(f.ctx, &types.QueryLicenseTypeRequest{Id: "node"})
		require.ErrorIs(t, err, errInjected)
		require.NotErrorIs(t, err, types.ErrLicenseTypeNotFound)
	})
	t.Run("license query", func(t *testing.T) {
		f := newStoreErrorFixture(t)
		f.fail(types.LicensePrefix)
		_, err := f.q.License(f.ctx, &types.QueryLicenseRequest{Id: 1})
		require.ErrorIs(t, err, errInjected)
		require.NotErrorIs(t, err, types.ErrLicenseNotFound)
	})
}
