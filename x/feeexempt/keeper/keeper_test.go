package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"

	"cosmossdk.io/log"
	"cosmossdk.io/store"
	"cosmossdk.io/store/metrics"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

const (
	urlA = "/a.v1.MsgA"
	urlB = "/b.v1.MsgB"
	urlC = "/c.v1.MsgC"
)

// testMessages is deliberately unsorted: the keeper sorts it.
var testMessages = []types.Message{
	{TypeURL: urlC, MaxGas: 30, MaxBytes: 300},
	{TypeURL: urlA, MaxGas: 10, MaxBytes: 100},
	{TypeURL: urlB, MaxGas: 20, MaxBytes: 200},
}

const testAuthority = "cosmos10d07y265gmmuvt4z0w9aw880jnsr700j6zn9kn"

type fixture struct {
	keeper keeper.Keeper
	ctx    sdk.Context
	cdc    codec.Codec
	key    *storetypes.KVStoreKey
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	db := dbm.NewMemDB()
	ms := store.NewCommitMultiStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	ms.MountStoreWithDB(key, storetypes.StoreTypeIAVL, db)
	require.NoError(t, ms.LoadLatestVersion())

	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)

	k := keeper.NewKeeper(cdc, runtime.NewKVStoreService(key), log.NewNopLogger(), testAuthority, testMessages)
	ctx := sdk.NewContext(ms, cmtproto.Header{Height: 1}, false, log.NewNopLogger())
	require.NoError(t, k.InitGenesis(ctx, types.DefaultGenesis()))
	return fixture{keeper: k, ctx: ctx, cdc: cdc, key: key}
}

func TestNewKeeperDefaultsAuthorityToGovernance(t *testing.T) {
	key := storetypes.NewKVStoreKey(types.StoreKey)
	k := keeper.NewKeeper(codec.NewProtoCodec(codectypes.NewInterfaceRegistry()), runtime.NewKVStoreService(key), log.NewNopLogger(), "", nil)
	require.Equal(t, authtypes.NewModuleAddress(govtypes.ModuleName).String(), k.GetAuthority())

	f := newFixture(t)
	require.Equal(t, testAuthority, f.keeper.GetAuthority())
}

func TestNewKeeperRejectsBadMessageList(t *testing.T) {
	key := storetypes.NewKVStoreKey(types.StoreKey)
	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())
	require.Panics(t, func() {
		keeper.NewKeeper(cdc, runtime.NewKVStoreService(key), log.NewNopLogger(), "", []types.Message{
			{TypeURL: urlA, MaxGas: 1, MaxBytes: 1}, {TypeURL: urlA, MaxGas: 1, MaxBytes: 1},
		})
	})
	require.Panics(t, func() {
		keeper.NewKeeper(cdc, runtime.NewKVStoreService(key), log.NewNopLogger(), "", []types.Message{{TypeURL: urlA, MaxBytes: 1}})
	})
}

func TestMessagesSorted(t *testing.T) {
	f := newFixture(t)
	got := f.keeper.Messages()
	require.Equal(t, []string{urlA, urlB, urlC}, []string{got[0].TypeURL, got[1].TypeURL, got[2].TypeURL})
	got[0].MaxGas = 999
	require.Equal(t, uint64(10), f.keeper.Messages()[0].MaxGas, "the caller owns the returned slice")
}

func TestUpdateParams(t *testing.T) {
	f := newFixture(t)
	ms := keeper.NewMsgServerImpl(f.keeper)

	p := types.DefaultParams()
	p.MaxGas = 900_000
	p.DisabledMessages = []string{urlA, urlC}

	// Only the authority may sign.
	_, err := ms.UpdateParams(f.ctx, &types.MsgUpdateParams{Authority: "cosmos1notauthority", Params: p})
	require.ErrorIs(t, err, types.ErrInvalidSigner)

	_, err = ms.UpdateParams(f.ctx, &types.MsgUpdateParams{Authority: testAuthority, Params: p})
	require.NoError(t, err)
	got, err := f.keeper.GetParams(f.ctx)
	require.NoError(t, err)
	require.Equal(t, p, got)

	// An entry that is not a fee-exempt message is rejected, and the stored
	// settings are left alone.
	bad := p
	bad.DisabledMessages = []string{urlA, "/a.v1.MsgTypo"}
	_, err = ms.UpdateParams(f.ctx, &types.MsgUpdateParams{Authority: testAuthority, Params: bad})
	require.ErrorIs(t, err, types.ErrInvalidParams)
	require.ErrorContains(t, err, "not a fee-exempt message")
	got, err = f.keeper.GetParams(f.ctx)
	require.NoError(t, err)
	require.Equal(t, p, got)

	// Structurally invalid settings are rejected too.
	bad = p
	bad.MaxMsgs = 0
	_, err = ms.UpdateParams(f.ctx, &types.MsgUpdateParams{Authority: testAuthority, Params: bad})
	require.ErrorIs(t, err, types.ErrInvalidParams)
}

func TestImportCaps(t *testing.T) {
	f := newFixture(t)

	before := types.DefaultParams()
	before.BaseGas = 12_345
	before.BaseTxBytes = 678
	before.DisabledMessages = []string{urlB}
	require.NoError(t, f.keeper.SetParams(f.ctx, before))

	require.NoError(t, f.keeper.ImportCaps(f.ctx, 1_234_567, 7, 31_337))
	got, err := f.keeper.GetParams(f.ctx)
	require.NoError(t, err)
	want := before
	want.MaxGas, want.MaxMsgs, want.MaxTxBytes = 1_234_567, 7, 31_337
	require.Equal(t, want, got, "the other settings are kept")

	// Zeros are rejected, each on its own.
	for _, caps := range [][3]uint64{{0, 7, 31_337}, {1_234_567, 0, 31_337}, {1_234_567, 7, 0}} {
		require.ErrorIs(t, f.keeper.ImportCaps(f.ctx, caps[0], caps[1], caps[2]), types.ErrInvalidParams)
	}
	got, err = f.keeper.GetParams(f.ctx)
	require.NoError(t, err)
	require.Equal(t, want, got, "a rejected import changes nothing")

	// Caps below the kept base amounts are accepted: the cap then limits a
	// zero-fee transaction on its own (see the ante package's limit tests).
	require.NoError(t, f.keeper.ImportCaps(f.ctx, before.BaseGas-1, 7, before.BaseTxBytes-1))
	got, err = f.keeper.GetParams(f.ctx)
	require.NoError(t, err)
	require.Equal(t, before.BaseGas-1, got.MaxGas)
	require.Equal(t, before.BaseTxBytes-1, got.MaxTxBytes)
	require.Equal(t, before.BaseGas, got.BaseGas)

	// Without stored settings there is nothing to keep, and the import fails.
	empty := newFixture(t)
	require.NoError(t, empty.keeper.Params.Remove(empty.ctx))
	require.Error(t, empty.keeper.ImportCaps(empty.ctx, 1, 1, 1))
}

func TestQueries(t *testing.T) {
	f := newFixture(t)
	p := types.DefaultParams()
	p.DisabledMessages = []string{urlB}
	require.NoError(t, f.keeper.SetParams(f.ctx, p))
	q := keeper.NewQuerier(f.keeper)

	pr, err := q.Params(f.ctx, &types.QueryParamsRequest{})
	require.NoError(t, err)
	require.Equal(t, p, pr.Params)

	mr, err := q.Messages(f.ctx, &types.QueryMessagesRequest{})
	require.NoError(t, err)
	require.Equal(t, []types.FeeExemptMessage{
		{TypeUrl: urlA, MaxGas: 10, MaxBytes: 100},
		{TypeUrl: urlB, MaxGas: 20, MaxBytes: 200, Disabled: true},
		{TypeUrl: urlC, MaxGas: 30, MaxBytes: 300},
	}, mr.Messages)
}

// TestGenesisRoundTrip: export then import gives identical state, both as
// the exported document and as the bytes in the store.
func TestGenesisRoundTrip(t *testing.T) {
	f := newFixture(t)
	p := types.Params{MaxGas: 800_000, MaxMsgs: 4, MaxTxBytes: 20_000, BaseGas: 40_000, BaseTxBytes: 900, DisabledMessages: []string{urlA, urlB}}
	require.NoError(t, f.keeper.SetParams(f.ctx, p))

	exported, err := f.keeper.ExportGenesis(f.ctx)
	require.NoError(t, err)
	bz := f.cdc.MustMarshalJSON(exported)

	var imported types.GenesisState
	require.NoError(t, f.cdc.UnmarshalJSON(bz, &imported))
	g := newFixture(t)
	require.NoError(t, g.keeper.InitGenesis(g.ctx, &imported))

	reexported, err := g.keeper.ExportGenesis(g.ctx)
	require.NoError(t, err)
	require.Equal(t, exported, reexported)
	require.Equal(t, string(bz), string(g.cdc.MustMarshalJSON(reexported)))
	require.Equal(t, f.ctx.KVStore(f.key).Get(types.ParamsPrefix), g.ctx.KVStore(g.key).Get(types.ParamsPrefix))
}

func TestInitGenesisRejectsUnknownDisabledMessage(t *testing.T) {
	f := newFixture(t)
	gs := types.DefaultGenesis()
	gs.Params.DisabledMessages = []string{"/x.v1.MsgUnknown"}
	require.NoError(t, gs.Validate(), "stateless validation cannot see the message list")
	require.ErrorContains(t, f.keeper.InitGenesis(f.ctx, gs), "not a fee-exempt message")
}
