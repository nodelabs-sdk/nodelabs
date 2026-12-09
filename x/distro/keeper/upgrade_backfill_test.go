package keeper_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The deploying upgrade of a type whose first date is before the upgrade
// day: the types in code start on Nov 15, and the upgrade runs in block
// 10,000 at Nov 23 10:00 (day U), so Nov 15 to Nov 22 have ended.
const (
	backfillFirst     = "2026-11-15"
	backfillYesterday = "2026-11-22"
	backfillU         = "2026-11-23"
	backfillHeight    = int64(10_000)
)

// backfillSnapshots is one snapshot per date from Nov 15 to Nov 22, as the
// handler works them out: the last block before each midnight, 600 blocks
// apart, the last below the upgrade block.
func backfillSnapshots(t testing.TB) []types.Snapshot {
	t.Helper()
	var out []types.Snapshot
	for i, date := range dates(t, backfillFirst, backfillYesterday) {
		out = append(out, types.Snapshot{Day: day(t, date), Height: 5_000 + 600*int64(i)})
	}
	return out
}

// backfillChain is a node whose distro store holds an earlier module's
// state, with the types in code starting on Nov 15, and the genesis its
// upgrade handler builds: the parameters, voting agents and grants it keeps
// (taken here from an export), no type states, and the snapshots given. The
// store also holds keys no collection of this module could decode, at
// prefix 0, at a prefix it uses and at prefixes it does not. It returns the
// chain, the genesis, and the upgrade block's context, which has not run.
func backfillChain(t *testing.T, snapshots []types.Snapshot) (*liveChain, *types.GenesisState, sdk.Context) {
	t.Helper()
	lc := newLiveChainWith(t, backfillFirst, 1, lifecycleTypes(t, backfillFirst))
	gs, err := lc.Keeper.ExportGenesis(lc.Ctx)
	require.NoError(t, err)
	require.Len(t, gs.TypeStates, 2)
	require.Empty(t, gs.Snapshots)
	gs.TypeStates = nil
	gs.Snapshots = snapshots

	store := lc.KVStore(lc.Ctx)
	for _, k := range [][]byte{{0x00}, {0x05, 0xff, 0xfe}, {25, 1, 2, 3}, {0xff, 0xff}} {
		store.Set(k, []byte("from the earlier module"))
	}
	lc.height = backfillHeight
	ctx := lc.Ctx.WithBlockHeight(backfillHeight).WithBlockTime(at(t, backfillU+"T10:00:00Z")).WithEventManager(sdk.NewEventManager())
	return lc, gs, ctx
}

// byType lists the type and day attributes of the events of typ, by type.
func byType(t *testing.T, ctx sdk.Context, typ string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, e := range eventsOf(ctx, typ) {
		id := attr(t, e, types.AttributeKeyDistributionType)
		out[id] = append(out[id], attr(t, e, types.AttributeKeyDay))
	}
	return out
}

// A deploying upgrade can start the types on a first date eight days
// before the upgrade day and pay those dates: the handler passes
// ReplaceEarlierModule a genesis with no type states that carries a
// snapshot for every date from the first date to yesterday. The upgrade
// block's BeginBlock creates and opens the eight dates of each type in date
// order, at their seeded heights, and nothing for the upgrade day; the
// first block after the next midnight records the upgrade day's snapshot
// at the upgrade block's height and creates it. A backfilled date is then
// voted, approved, finalized and claimed, and the state round-trips.
func TestReplaceEarlierModuleBackfillsPastFirstDate(t *testing.T) {
	seeded := backfillSnapshots(t)
	lc, gs, ctx := backfillChain(t, seeded)
	a := keepertest.ModuleAddress("backfill").String()
	tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", backfillFirst, fill(2, a, "network.node.lite", 5))
	lc.trees[backfillFirst] = tr

	// The upgrade handler, then the same block's BeginBlock.
	lc.Ctx = ctx
	require.NoError(t, lc.Keeper.ReplaceEarlierModule(ctx, gs))
	require.NoError(t, lc.Keeper.BeginBlock(ctx))

	backlog := dates(t, backfillFirst, backfillYesterday)
	require.Len(t, backlog, 8)
	ev := eventsOf(ctx, types.EventTypeSnapshotSeeded)
	require.Len(t, ev, 8)
	for i, s := range seeded {
		require.Equal(t, backlog[i], attr(t, ev[i], types.AttributeKeyDay))
		require.Equal(t, strconv.FormatInt(s.Height, 10), attr(t, ev[i], types.AttributeKeySnapshotHeight))
		require.Equal(t, s, snapshotOf(t, lc.Fixture, backlog[i]), "the seeded height is the date's snapshot")
	}
	require.Empty(t, eventsOf(ctx, types.EventTypeSnapshotRecorded), "every ended date was seeded")
	var added []string
	for _, e := range eventsOf(ctx, types.EventTypeDistributionTypeAdded) {
		added = append(added, attr(t, e, types.AttributeKeyID)+" from "+attr(t, e, types.AttributeKeyStartDay))
	}
	require.Equal(t, []string{"network from " + backfillFirst, "staking from " + backfillFirst}, added)
	created, opened := byType(t, ctx, types.EventTypeDistributionCreated), byType(t, ctx, types.EventTypeDistributionOpened)
	q := queryServer(lc.Fixture)
	for _, typ := range []string{"network", "staking"} {
		require.Equal(t, backlog, created[typ], typ+" created in date order")
		require.Equal(t, backlog, opened[typ], typ+" opened in date order")
		for _, date := range backlog {
			require.Equal(t, types.StatusVoting, distributionOf(t, lc.Fixture, typ, date).Status, typ+" "+date)
			require.Equal(t, backfillHeight, roundOf(t, lc.Fixture, typ, date, 1).OpenedHeight, typ+" "+date)
			l, err := q.Limits(lc.Ctx, &types.QueryLimitsRequest{DistributionType: typ, Day: date})
			require.NoError(t, err, typ+" "+date)
			require.True(t, l.Allocation.IsPositive(), typ+" "+date)
			require.Equal(t, uint32(1), l.AlgorithmVersion)
		}
		_, err := lc.Keeper.Distributions.Get(lc.Ctx, collections.Join(typ, day(t, backfillU)))
		require.ErrorIs(t, err, collections.ErrNotFound, "nothing for the upgrade day")
		s, err := lc.Keeper.DistributionTypeStates.Get(lc.Ctx, typ)
		require.NoError(t, err)
		require.Equal(t, day(t, backfillFirst), s.StartDay, typ)
		require.Equal(t, day(t, backfillFirst)-1, s.LastFinalizedDay, typ)
	}
	_, err := lc.Keeper.Snapshots.Get(lc.Ctx, day(t, backfillU))
	require.ErrorIs(t, err, collections.ErrNotFound, "no snapshot for the upgrade day")
	require.Equal(t, 16, countDistributions(t, lc.Fixture))
	require.Empty(t, eventsOf(ctx, types.EventTypeTallyRun))
	require.NoError(t, lc.Keeper.CheckInvariants(lc.Ctx))
	for _, kv := range rawStore(t, lc.Fixture, lc.Ctx) {
		require.NotEqual(t, []byte("from the earlier module"), kv[1], "the earlier module's keys are gone")
	}
	lc.vote(t, ctx)

	// The first block after the next midnight.
	next := lc.blockAtString(t, "2026-11-24T00:00:02Z")
	recorded := eventsOf(next, types.EventTypeSnapshotRecorded)
	require.Len(t, recorded, 1)
	require.Equal(t, backfillU, attr(t, recorded[0], types.AttributeKeyDay))
	require.Equal(t, types.Snapshot{Day: day(t, backfillU), Height: backfillHeight}, snapshotOf(t, lc.Fixture, backfillU))
	created = byType(t, next, types.EventTypeDistributionCreated)
	require.Equal(t, map[string][]string{"network": {backfillU}, "staking": {backfillU}}, created)

	// The first backfilled date through approval, finalization and a claim
	// at its seeded height.
	finalizeOn(t, lc, backfillFirst)
	d := lc.dist(t, backfillFirst)
	require.Equal(t, types.StatusFinalized, d.Status)
	require.Equal(t, seeded[0].Height, d.Summary.SnapshotHeight)
	before := balance(lc.Fixture, a)
	when := lc.Ctx.BlockTime().Add(time.Minute).Format(time.RFC3339)
	_, err = lc.claim(t, when, tr.claim(a, 0, 1))
	require.NoError(t, err)
	require.Equal(t, before.AddRaw(10), balance(lc.Fixture, a))
	require.Equal(t, types.StatusClosed, lc.dist(t, backfillFirst).Status)
	lc.roundTrip(t)
}

// ReplaceEarlierModule refuses a genesis whose snapshots would not pay the
// backlog at the right heights: a date missing from the run (genesis
// validation), and, with ErrInvalidSeededSnapshot, a run that stops before
// yesterday (the next BeginBlock would record the rest at the previous
// block's height), a height at or above the upgrade block's, heights going
// down, and a snapshot for the upgrade day or later. Each is refused before
// the old store is read, the store is left exactly as it was and nothing is
// emitted.
func TestReplaceEarlierModuleBackfillRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(t *testing.T, s []types.Snapshot) []types.Snapshot
		want   string
	}{
		"a missing day": {func(t *testing.T, s []types.Snapshot) []types.Snapshot {
			return append(append([]types.Snapshot(nil), s[:3]...), s[4:]...)
		}, "snapshot dates must run without a gap: 2026-11-19 follows 2026-11-17"},
		"stops before yesterday": {func(t *testing.T, s []types.Snapshot) []types.Snapshot {
			return s[:7]
		}, "2026-11-15 to 2026-11-21 stops before 2026-11-22"},
		"the block's height": {func(t *testing.T, s []types.Snapshot) []types.Snapshot {
			s[7].Height = backfillHeight
			return s
		}, "2026-11-22 has height 10000, not from 0 to below this block's height 10000"},
		"heights going down": {func(t *testing.T, s []types.Snapshot) []types.Snapshot {
			s[4].Height = s[3].Height - 1
			return s
		}, "2026-11-19 has height 6799, below 2026-11-18's 6800"},
		"the upgrade day": {func(t *testing.T, s []types.Snapshot) []types.Snapshot {
			return append(s, types.Snapshot{Day: day(t, backfillU), Height: backfillHeight - 1})
		}, "2026-11-23 has not ended"},
		"a later day": {func(t *testing.T, s []types.Snapshot) []types.Snapshot {
			s = append(s, types.Snapshot{Day: day(t, backfillU), Height: backfillHeight - 2})
			return append(s, types.Snapshot{Day: day(t, "2026-11-24"), Height: backfillHeight - 1})
		}, "2026-11-23 has not ended"},
	} {
		t.Run(name, func(t *testing.T) {
			lc, gs, ctx := backfillChain(t, tc.change(t, backfillSnapshots(t)))
			before := rawStore(t, lc.Fixture, lc.Ctx)
			var err error
			r := storeReads(t, lc.Fixture, func() { err = lc.Keeper.ReplaceEarlierModule(ctx, gs) })
			require.ErrorContains(t, err, tc.want)
			if name != "a missing day" {
				require.ErrorIs(t, err, types.ErrInvalidSeededSnapshot)
			}
			require.Zero(t, r.Entries, "no walk of the old store")
			require.Equal(t, before, rawStore(t, lc.Fixture, lc.Ctx), "the store is unchanged")
			require.Empty(t, ctx.EventManager().Events(), "nothing emitted")
		})
	}
}

// Without a snapshot for every date from the first date, the deploying
// upgrade is refused by the type's coverage rule, with the store unchanged:
// no snapshots, and a run that starts after the first date.
func TestReplaceEarlierModuleBackfillNeedsFirstDate(t *testing.T) {
	for name, snapshots := range map[string][]types.Snapshot{
		"no snapshots":           nil,
		"starts after the first": backfillSnapshots(t)[1:],
	} {
		t.Run(name, func(t *testing.T) {
			lc, gs, ctx := backfillChain(t, snapshots)
			before := rawStore(t, lc.Fixture, lc.Ctx)
			err := lc.Keeper.ReplaceEarlierModule(ctx, gs)
			require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
			require.ErrorContains(t, err, `distribution type "network" starts on 2026-11-15, which has ended`)
			require.Equal(t, before, rawStore(t, lc.Fixture, lc.Ctx), "the store is unchanged")
			require.Empty(t, ctx.EventManager().Events(), "nothing emitted")
		})
	}
}
