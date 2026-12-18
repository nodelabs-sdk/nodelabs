package keeper_test

import (
	"testing"
	"time"

	"cosmossdk.io/log"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/network/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/network/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// The values a chain on older node software passes: what TSC's settings
// held before consensus version 3.
const (
	chainGaslessGas  = 700_000
	chainGaslessMsgs = 10
)

// legacyKeeper is a keeper on the fixture's store built as a chain that sets
// the deprecated fields builds it, with opts.
func legacyKeeper(f *keepertest.NetworkFixture, opts ...keeper.Option) keeper.Keeper {
	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	return keeper.NewKeeper(codec.NewProtoCodec(registry), f.Keeper.StoreService(), log.NewNopLogger(),
		f.Authority, f.LicenseKeeper, f.AccountKeeper, f.BankKeeper, opts...)
}

// varintFields reads a protobuf message's top-level varint fields, and
// reports every field number present.
func varintFields(t *testing.T, bz []byte) (map[protowire.Number]uint64, map[protowire.Number]bool) {
	t.Helper()
	values, present := map[protowire.Number]uint64{}, map[protowire.Number]bool{}
	for len(bz) > 0 {
		num, typ, n := protowire.ConsumeTag(bz)
		require.GreaterOrEqual(t, n, 0)
		bz = bz[n:]
		present[num] = true
		if typ == protowire.VarintType {
			v, n := protowire.ConsumeVarint(bz)
			require.GreaterOrEqual(t, n, 0)
			values[num] = v
			bz = bz[n:]
			continue
		}
		n = protowire.ConsumeFieldValue(num, typ, bz)
		require.GreaterOrEqual(t, n, 0)
		bz = bz[n:]
	}
	return values, present
}

// requireStoredWithoutLegacy checks the stored settings record carries none
// of fields 8 to 10, by its bytes and decoded, and that the invariant holds.
func requireStoredWithoutLegacy(t *testing.T, f *keepertest.NetworkFixture, ctx sdk.Context) {
	t.Helper()
	stored, err := f.Keeper.StoreService().OpenKVStore(ctx).Get(types.ParamsPrefix)
	require.NoError(t, err)
	require.NotNil(t, stored)
	_, present := varintFields(t, stored)
	for _, num := range []protowire.Number{8, 9, 10} {
		require.False(t, present[num], "stored settings carry field %d", num)
	}
	got, err := f.Keeper.GetParams(ctx)
	require.NoError(t, err)
	require.Zero(t, got.MaxGaslessGas)
	require.Zero(t, got.MaxGaslessMsgs)
	require.NoError(t, f.Keeper.CheckStoredParams(ctx))
	require.NoError(t, f.Keeper.CheckInvariants(ctx))
}

// TestLegacyGaslessParamsQuery: the Params query returns the stored settings
// with the chain's two values in fields 8 and 9; the stored record has
// neither, and every other read sees zero. With the option off, or zero, the
// query returns zeros.
func TestLegacyGaslessParamsQuery(t *testing.T) {
	f, _ := setup(t)
	stored, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)

	k := legacyKeeper(f, keeper.WithLegacyGaslessParams(chainGaslessGas, chainGaslessMsgs))
	resp, err := keeper.NewQuerier(k).Params(f.Ctx, &types.QueryParamsRequest{})
	require.NoError(t, err)
	want := stored
	want.MaxGaslessGas, want.MaxGaslessMsgs = chainGaslessGas, chainGaslessMsgs
	require.Equal(t, want, resp.Params)

	// Only the query sets them.
	got, err := k.GetParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, stored, got)
	requireStoredWithoutLegacy(t, f, f.Ctx)

	// Off: the fixture's keeper has no option; a zero option is off too.
	for _, off := range []keeper.Keeper{f.Keeper, legacyKeeper(f), legacyKeeper(f, keeper.WithLegacyGaslessParams(0, 0))} {
		resp, err := keeper.NewQuerier(off).Params(f.Ctx, &types.QueryParamsRequest{})
		require.NoError(t, err)
		require.Equal(t, stored, resp.Params)
		require.Zero(t, resp.Params.MaxGaslessGas)
		require.Zero(t, resp.Params.MaxGaslessMsgs)
	}
}

// TestLegacyGaslessParamsNeverStored: an update, an ownership transfer and a
// genesis import that carry fields 8 and 9 store neither, the update is not
// refused for them, and an export carries neither. The query still returns
// the chain's values, not the ones sent.
func TestLegacyGaslessParamsNeverStored(t *testing.T) {
	f, ms := setup(t)
	k := legacyKeeper(f, keeper.WithLegacyGaslessParams(chainGaslessGas, chainGaslessMsgs))
	queryChainValues := func(ctx sdk.Context) {
		t.Helper()
		resp, err := keeper.NewQuerier(k).Params(ctx, &types.QueryParamsRequest{})
		require.NoError(t, err)
		require.Equal(t, uint64(chainGaslessGas), resp.Params.MaxGaslessGas)
		require.Equal(t, uint64(chainGaslessMsgs), resp.Params.MaxGaslessMsgs)
	}

	// UpdateParams, through the keeper built with the option and through
	// the fixture's.
	for _, server := range []types.MsgServer{ms, keeper.NewMsgServerImpl(k)} {
		update := types.DefaultParams()
		update.Owner = f.Owner
		update.StatusDailyLimit = 23
		update.MaxGaslessGas, update.MaxGaslessMsgs = 1_234_567, 7
		_, err := server.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Keeper.GetAuthority(), Params: update})
		require.NoError(t, err)
		requireStoredWithoutLegacy(t, f, f.Ctx)
		got, err := f.Keeper.GetParams(f.Ctx)
		require.NoError(t, err)
		require.Equal(t, uint64(23), got.StatusDailyLimit)
		queryChainValues(f.Ctx)
	}

	// TransferOwnership rewrites the stored record; a record that somehow
	// carried the fields (written past setParams) is cleaned by it.
	planted, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	planted.MaxGaslessGas, planted.MaxGaslessMsgs = 1_234_567, 7
	require.NoError(t, f.Keeper.Params.Set(f.Ctx, planted))
	require.ErrorContains(t, f.Keeper.CheckStoredParams(f.Ctx), "max_gasless_gas 1234567, max_gasless_msgs 7")
	require.ErrorContains(t, f.Keeper.CheckInvariants(f.Ctx), "stored params carry the deprecated fields")
	newOwner := sample.AccAddress()
	_, err = keeper.NewMsgServerImpl(k).TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: f.Owner, NewOwner: newOwner})
	require.NoError(t, err)
	requireStoredWithoutLegacy(t, f, f.Ctx)
	got, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, newOwner, got.Owner)
	queryChainValues(f.Ctx)

	// InitGenesis ignores them; ExportGenesis carries neither.
	exported := f.Keeper.ExportGenesis(f.Ctx)
	require.Zero(t, exported.Params.MaxGaslessGas)
	require.Zero(t, exported.Params.MaxGaslessMsgs)
	exported.Params.MaxGaslessGas, exported.Params.MaxGaslessMsgs = 1_234_567, 7
	require.NoError(t, exported.Validate())

	g, _ := setup(t)
	gk := legacyKeeper(g, keeper.WithLegacyGaslessParams(chainGaslessGas, chainGaslessMsgs))
	require.NoError(t, gk.InitGenesis(g.Ctx, exported))
	requireStoredWithoutLegacy(t, g, g.Ctx)
	reexported := gk.ExportGenesis(g.Ctx)
	require.Zero(t, reexported.Params.MaxGaslessGas)
	require.Zero(t, reexported.Params.MaxGaslessMsgs)
	want := exported.Params
	want.MaxGaslessGas, want.MaxGaslessMsgs = 0, 0
	require.Equal(t, want, reexported.Params)
}

// TestMigrate2to3DropsAllCaps starts from version 2 settings written field
// by field, with fields 8, 9 and 10 set. Fields 8 and 9 are known to the
// version 3 type again, so decoding alone would keep them; the migration
// clears them, field 10 is dropped as an unknown field, and every other
// field is kept.
func TestMigrate2to3DropsAllCaps(t *testing.T) {
	f, _ := setup(t)
	owner := sample.AccAddress()

	fee := sdk.NewInt64Coin("atest", 4200)
	coin, err := fee.Marshal()
	require.NoError(t, err)

	var raw []byte
	varint := func(num protowire.Number, v uint64) {
		raw = protowire.AppendTag(raw, num, protowire.VarintType)
		raw = protowire.AppendVarint(raw, v)
	}
	bytesField := func(num protowire.Number, v []byte) {
		raw = protowire.AppendTag(raw, num, protowire.BytesType)
		raw = protowire.AppendBytes(raw, v)
	}
	// google.protobuf.Duration of 36 hours: seconds = 129,600.
	var duration []byte
	duration = protowire.AppendTag(duration, 1, protowire.VarintType)
	duration = protowire.AppendVarint(duration, uint64((36 * time.Hour).Seconds()))

	varint(1, 7)
	varint(2, 21)
	varint(3, 11)
	varint(4, 13)
	bytesField(5, duration)
	varint(6, 17)
	bytesField(7, coin)
	varint(8, 1_234_567)
	varint(9, 7)
	varint(10, 31_337)
	bytesField(11, []byte(owner))

	values, present := varintFields(t, raw)
	require.Equal(t, uint64(1_234_567), values[8])
	require.Equal(t, uint64(7), values[9])
	require.Equal(t, uint64(31_337), values[10])
	require.True(t, present[11])

	store := f.Keeper.StoreService().OpenKVStore(f.Ctx)
	require.NoError(t, store.Set(types.ParamsPrefix, raw))
	require.ErrorContains(t, f.Keeper.CheckStoredParams(f.Ctx), "max_gasless_gas 1234567, max_gasless_msgs 7")

	require.NoError(t, keeper.NewMigrator(f.Keeper).Migrate2to3(f.Ctx))

	requireStoredWithoutLegacy(t, f, f.Ctx)
	got, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, types.Params{
		ActivationLimitMultiplier: 7,
		SpamLimitMultiplier:       21,
		MaxActivationKeys:         11,
		RecentKeyLimit:            13,
		RecentKeyWindow:           36 * time.Hour,
		StatusDailyLimit:          17,
		DeauthorizeFee:            sdk.NewCoins(sdk.NewInt64Coin("atest", 4200)),
		Owner:                     owner,
	}, got)

	// The stored record is exactly the encoding of the kept fields.
	stored, err := store.Get(types.ParamsPrefix)
	require.NoError(t, err)
	want, err := got.Marshal()
	require.NoError(t, err)
	require.Equal(t, want, stored)
}

// TestLegacyGaslessParamsOldClient: a Params response encoded by this code
// decodes, by a reader that knows only the old field numbers 8 and 9 of
// Params (written here with raw protobuf, as old node software's generated
// type reads them), to the chain's two values.
func TestLegacyGaslessParamsOldClient(t *testing.T) {
	f, _ := setup(t)
	k := legacyKeeper(f, keeper.WithLegacyGaslessParams(chainGaslessGas, chainGaslessMsgs))
	resp, err := keeper.NewQuerier(k).Params(f.Ctx, &types.QueryParamsRequest{})
	require.NoError(t, err)
	bz, err := resp.Marshal()
	require.NoError(t, err)

	// QueryParamsResponse: params = 1. Params: max_gasless_gas = 8,
	// max_gasless_msgs = 9.
	var params []byte
	for b := bz; len(b) > 0; {
		num, typ, n := protowire.ConsumeTag(b)
		require.GreaterOrEqual(t, n, 0)
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			v, n := protowire.ConsumeBytes(b)
			require.GreaterOrEqual(t, n, 0)
			params = v
			b = b[n:]
			continue
		}
		n = protowire.ConsumeFieldValue(num, typ, b)
		require.GreaterOrEqual(t, n, 0)
		b = b[n:]
	}
	require.NotNil(t, params)
	values, _ := varintFields(t, params)
	require.Equal(t, uint64(chainGaslessGas), values[8])
	require.Equal(t, uint64(chainGaslessMsgs), values[9])

	// With the option off an old reader finds neither field, which it reads
	// as zero.
	resp, err = keeper.NewQuerier(f.Keeper).Params(f.Ctx, &types.QueryParamsRequest{})
	require.NoError(t, err)
	pb, err := resp.Params.Marshal()
	require.NoError(t, err)
	_, present := varintFields(t, pb)
	require.False(t, present[8])
	require.False(t, present[9])
}

// TestCheckStoredParams: the invariant reports a stored record carrying
// either deprecated field on its own, with both figures, and finds no fault
// in settings not yet stored.
func TestCheckStoredParams(t *testing.T) {
	f, _ := setup(t)
	base, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, f.Keeper.CheckStoredParams(f.Ctx))

	onlyGas := base
	onlyGas.MaxGaslessGas = 1_234_567
	require.NoError(t, f.Keeper.Params.Set(f.Ctx, onlyGas))
	require.ErrorContains(t, f.Keeper.CheckStoredParams(f.Ctx), "max_gasless_gas 1234567, max_gasless_msgs 0")

	onlyMsgs := base
	onlyMsgs.MaxGaslessMsgs = 7
	require.NoError(t, f.Keeper.Params.Set(f.Ctx, onlyMsgs))
	require.ErrorContains(t, f.Keeper.CheckStoredParams(f.Ctx), "max_gasless_gas 0, max_gasless_msgs 7")

	require.NoError(t, f.Keeper.StoreService().OpenKVStore(f.Ctx).Delete(types.ParamsPrefix))
	has, err := f.Keeper.Params.Has(f.Ctx)
	require.NoError(t, err)
	require.False(t, has)
	require.NoError(t, f.Keeper.CheckStoredParams(f.Ctx))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}
