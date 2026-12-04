package keeper_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	corestore "cosmossdk.io/core/store"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	"cosmossdk.io/store"
	"cosmossdk.io/store/metrics"
	storetypes "cosmossdk.io/store/types"
	dbm "github.com/cosmos/cosmos-db"

	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// storeOps counts the operations a keeper performs on its store.
type storeOps struct{ reads, writes, deletes, iterSteps int }

func (o storeOps) String() string {
	return fmt.Sprintf("reads=%d writes=%d deletes=%d iterator steps=%d", o.reads, o.writes, o.deletes, o.iterSteps)
}

type countingService struct {
	inner corestore.KVStoreService
	ops   *storeOps
}

func (s countingService) OpenKVStore(ctx context.Context) corestore.KVStore {
	return countingStore{s.inner.OpenKVStore(ctx), s.ops}
}

type countingStore struct {
	corestore.KVStore
	ops *storeOps
}

func (s countingStore) Get(key []byte) ([]byte, error) { s.ops.reads++; return s.KVStore.Get(key) }
func (s countingStore) Has(key []byte) (bool, error)   { s.ops.reads++; return s.KVStore.Has(key) }
func (s countingStore) Set(key, value []byte) error    { s.ops.writes++; return s.KVStore.Set(key, value) }
func (s countingStore) Delete(key []byte) error        { s.ops.deletes++; return s.KVStore.Delete(key) }
func (s countingStore) Iterator(start, end []byte) (corestore.Iterator, error) {
	it, err := s.KVStore.Iterator(start, end)
	return countingIter{it, s.ops}, err
}

func (s countingStore) ReverseIterator(start, end []byte) (corestore.Iterator, error) {
	it, err := s.KVStore.ReverseIterator(start, end)
	return countingIter{it, s.ops}, err
}

type countingIter struct {
	corestore.Iterator
	ops *storeOps
}

func (it countingIter) Next() { it.ops.iterSteps++; it.Iterator.Next() }

// benchKeeper is a keeper over an IAVL store whose operations are counted,
// with a context on an infinite gas meter.
func benchKeeper(b *testing.B) (keeper.Keeper, sdk.Context, *storeOps) {
	b.Helper()
	ops := &storeOps{}
	k, ctx := keeperWithService(b, func(inner corestore.KVStoreService) corestore.KVStoreService {
		return countingService{inner, ops}
	})
	return k, ctx.WithGasMeter(storetypes.NewInfiniteGasMeter()), ops
}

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

var benchTypes = []string{"node", "validator", "partner"}

// seedCounts writes license types and, for each of n holders, a count for
// every benchmark license type (1 to 3 licenses each). The rebuild reads only
// the counts, so the license records themselves are not written.
func seedCounts(b *testing.B, k keeper.Keeper, ctx sdk.Context, n int) {
	b.Helper()
	for _, id := range benchTypes {
		require.NoError(b, k.LicenseTypes.Set(ctx, id, types.LicenseType{Id: id, MaxSupply: math.ZeroInt(), IssuedCount: math.ZeroInt(), ActiveCount: math.ZeroInt(), RevokedCount: math.ZeroInt()}))
	}
	for i := 0; i < n; i++ {
		holder := sdk.AccAddress(fmt.Appendf(nil, "holder%014d", i)).String()
		for j, id := range benchTypes {
			require.NoError(b, k.ActiveLicenseCounts.Set(ctx, collections.Join(holder, id), uint64(1+(i+j)%3)))
		}
	}
}

func benchSettings(variant uint64) types.VoteSettings {
	return types.VoteSettings{
		Weights: []types.LicenseTypeVoteWeight{
			{LicenseTypeId: "node", Weight: 1 + variant},
			{LicenseTypeId: "validator", Weight: 5},
			{LicenseTypeId: "partner", Weight: 2},
		},
		MaxWeightPerHolder: 12,
	}
}

// BenchmarkRebuildVoteWeights measures a settings change that rewrites every
// holder's weight: each iteration alternates the node weight, so every
// holder's stored weight changes. "first" is the first rebuild after weights
// are set, with nothing stored yet.
func BenchmarkRebuildVoteWeights(b *testing.B) {
	for _, n := range []int{10_000, 50_000} {
		k, ctx, ops := benchKeeper(b)
		seedCounts(b, k, ctx, n)

		b.Run(fmt.Sprintf("holders=%d/first", n), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				require.NoError(b, k.HolderVoteWeights.Clear(ctx, nil))
				*ops = storeOps{}
				gas := ctx.GasMeter().GasConsumed()
				b.StartTimer()
				require.NoError(b, k.SetVoteSettings(ctx, benchSettings(0)))
				b.StopTimer()
				b.ReportMetric(float64(ctx.GasMeter().GasConsumed()-gas), "gas/op")
				b.ReportMetric(float64(ops.reads), "reads/op")
				b.ReportMetric(float64(ops.writes), "writes/op")
				b.ReportMetric(float64(ops.iterSteps), "itersteps/op")
				b.StartTimer()
			}
		})
		b.Run(fmt.Sprintf("holders=%d/change", n), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				*ops = storeOps{}
				gas := ctx.GasMeter().GasConsumed()
				b.StartTimer()
				require.NoError(b, k.SetVoteSettings(ctx, benchSettings(uint64(1+i%2))))
				b.StopTimer()
				b.ReportMetric(float64(ctx.GasMeter().GasConsumed()-gas), "gas/op")
				b.ReportMetric(float64(ops.reads), "reads/op")
				b.ReportMetric(float64(ops.writes), "writes/op")
				b.ReportMetric(float64(ops.iterSteps), "itersteps/op")
				b.StartTimer()
			}
		})
	}
}

// BenchmarkIssueOneLicense measures one MsgIssueLicenses of one entry, among
// 10,000 existing holders, each iteration to a new holder:
//
//   - weights=none: no vote settings, the baseline.
//   - weights=nocap: weights and no cap. Every license moves the holder's
//     weight and the capped total, so both are written for every license: the
//     most expensive case.
//   - weights=cap12: weights (5 per license) and a cap of 12. A single license
//     stays under the cap, so it costs the same as nocap; in the count=100 run
//     the holder passes the cap at the third license and the other 97 skip the
//     total's write, so this row is cheaper than nocap and is not the worst
//     case.
//
// The vote settings are read once for the whole message.
func BenchmarkIssueOneLicense(b *testing.B) {
	for _, c := range []struct {
		weights string
		count   uint64
	}{{"none", 1}, {"nocap", 1}, {"none", 100}, {"nocap", 100}, {"cap12", 100}} {
		b.Run(fmt.Sprintf("weights=%s/count=%d", c.weights, c.count), func(b *testing.B) {
			k, ctx, ops := benchKeeper(b)
			seedCounts(b, k, ctx, 10_000)
			issuer := sdk.AccAddress("issuer______________").String()
			require.NoError(b, k.Grants.Set(ctx, issuer, types.ActionIssue, "validator"))
			switch c.weights {
			case "nocap":
				s := benchSettings(0)
				s.MaxWeightPerHolder = 0
				require.NoError(b, k.SetVoteSettings(ctx, s))
			case "cap12":
				require.NoError(b, k.SetVoteSettings(ctx, benchSettings(0)))
			}
			ms := keeper.NewMsgServerImpl(k)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				holder := sdk.AccAddress(fmt.Appendf(nil, "fresh_%014d", i)).String()
				msg := &types.MsgIssueLicenses{Issuer: issuer, Entries: []types.IssueLicenseEntry{
					{LicenseTypeId: "validator", Holder: holder, StartDate: "2026-01-01", Count: c.count},
				}}
				*ops = storeOps{}
				gas := ctx.GasMeter().GasConsumed()
				b.StartTimer()
				_, err := ms.IssueLicenses(ctx, msg)
				require.NoError(b, err)
				b.StopTimer()
				b.ReportMetric(float64(ctx.GasMeter().GasConsumed()-gas), "gas/op")
				b.ReportMetric(float64(ops.reads), "reads/op")
				b.ReportMetric(float64(ops.writes), "writes/op")
				b.StartTimer()
			}
		})
	}
}
