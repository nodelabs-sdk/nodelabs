package keeper_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The start-up rule on reward types: every reward type a stored summary
// names is usable on that summary's date under the code's definitions. A
// reward type's last date is not held to its type's newest date.

// restartLive rebuilds the live chain's keeper with ts, as a node restarted
// with new code, and returns the error of its first block's BeginBlock, at
// when. On success the block's votes are sent as usual.
func restartLive(t *testing.T, lc *liveChain, ts []types.DistributionType, when string) error {
	t.Helper()
	lc.SetTypes(ts...)
	lc.ms = newMsgServer(lc.Fixture)
	lc.height++
	ctx := lc.Ctx.WithBlockHeight(lc.height).WithBlockTime(at(t, when))
	if err := lc.Keeper.BeginBlock(ctx); err != nil {
		return err
	}
	lc.Ctx = ctx
	lc.vote(t, ctx)
	return nil
}

// withRewardTypes is lifecycle's types from 2026-11-14 with network's reward
// types changed by edit.
func withRewardTypes(t *testing.T, edit func(rts []types.RewardType) []types.RewardType) []types.DistributionType {
	t.Helper()
	ts := lifecycleTypes(t, "2026-11-14")
	ts[0].RewardTypes = edit(append([]types.RewardType(nil), ts[0].RewardTypes...))
	return ts
}

// (a) A reward type ends on schedule while its type carries on: the dates
// after its last date are created, voted without it, approved and
// finalized. A restart with the same code starts, and the state passes the
// invariants and round-trips through export and import. The rule this
// replaces refused it, since the reward type's last date is before the
// type's newest date.
func TestRewardTypeEndsWhileItsTypeCarriesOn(t *testing.T) {
	ts := withRewardTypes(t, func(rts []types.RewardType) []types.RewardType {
		require.Equal(t, "network.node.lite", rts[1].Id)
		rts[1].EndDay = day(t, "2026-11-16")
		return rts
	})
	lc := newLiveChainWith(t, "2026-11-14", 1, ts)
	lc.totals = func(date string) []types.RewardTypeAmount {
		if day(t, date) > day(t, "2026-11-16") {
			return []types.RewardTypeAmount{votetest.Total("network.node.trust", 1000)}
		}
		return []types.RewardTypeAmount{votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)}
	}
	lc.run(t, at(t, "2026-11-14T23:00:02Z"), at(t, "2026-11-28T01:00:00Z"), time.Hour, nil)
	require.Greater(t, lc.state(t).LastFinalizedDay, day(t, "2026-11-17"), "dates after the reward type's last date are finalized")
	require.Len(t, lc.dist(t, "2026-11-18").Summary.RewardTypeTotals, 1, "voted without the ended reward type")

	require.NoError(t, restartLive(t, lc, ts, "2026-11-28T01:00:05Z"))
	require.NoError(t, lc.Keeper.CheckInvariants(lc.Ctx))
	lc.roundTrip(t)
}

// liveWithSummaries is a live chain from 2026-11-14 whose network dates
// 2026-11-14 to 2026-11-17 have voted roots naming network.node.trust and
// network.node.lite. Its newest network date is 2026-11-17.
func liveWithSummaries(t *testing.T) *liveChain {
	t.Helper()
	lc := newLiveChain(t, "2026-11-14", 1)
	lc.run(t, at(t, "2026-11-14T23:00:02Z"), at(t, "2026-11-18T01:00:00Z"), time.Hour, nil)
	n := 0
	require.NoError(t, lc.Keeper.VotedRoots.Walk(lc.Ctx, collections.NewPrefixedQuadRange[string, uint32, uint32, []byte]("network"),
		func(k collections.Quad[string, uint32, uint32, []byte], _ types.VotedRoot) (bool, error) {
			require.LessOrEqual(t, k.K2(), day(t, "2026-11-17"))
			n++
			return false, nil
		}))
	require.Equal(t, 4, n)
	return lc
}

// (b) and (c): at a restart, and at InitGenesis, code whose reward type is
// not usable on a date whose stored summary names it is refused, with an
// error that names the reward type and the date. Genesis validation refuses
// the export with the same code.
func TestRestartRefusesRewardTypeAStoredSummaryNames(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(rts []types.RewardType) []types.RewardType
		want string
	}{
		"last date before a date whose summary names it": {func(rts []types.RewardType) []types.RewardType {
			rts[1].EndDay = day(t, "2026-11-16")
			return rts
		}, `reward type "network.node.lite" has last date 2026-11-16 in code, before 2026-11-17, whose stored summary of "network" names it`},
		"removed from code": {func(rts []types.RewardType) []types.RewardType {
			return rts[:1]
		}, `reward type "network.node.lite" is not defined in code, but a stored summary of "network" for 2026-11-14 names it`},
	} {
		t.Run(name, func(t *testing.T) {
			lc := liveWithSummaries(t)
			exported, err := lc.Keeper.ExportGenesis(lc.Ctx)
			require.NoError(t, err)
			ts := withRewardTypes(t, c.edit)

			err = restartLive(t, lc, ts, "2026-11-18T01:00:05Z")
			require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
			require.ErrorContains(t, err, c.want)

			defs, err := types.NewTypeDefinitions(ts)
			require.NoError(t, err)
			err = exported.ValidateWithTypes(defs)
			require.ErrorIs(t, err, types.ErrUnknownRewardType)
			require.ErrorContains(t, err, `"network.node.lite"`)

			// InitGenesis runs the same start-up check after its own
			// validation; the check alone refuses the stored state too.
			require.ErrorContains(t, keeper.CheckStoredRewardTypesForTest(lc.Ctx, lc.Keeper), c.want)
			f := keepertest.NewFixture(t)
			f.Rules.BaseDecimals = lc.Rules.BaseDecimals
			f.Rules.Precision, f.Rules.Emission = lc.Rules.Precision, lc.Rules.Emission
			f.Rules.Types = lc.Rules.Types
			f.SetTypes(ts...)
			f.Ctx = f.Ctx.WithChainID(voteChain)
			require.ErrorIs(t, f.Keeper.InitGenesis(f.Ctx, exported), types.ErrUnknownRewardType)
		})
	}
}

// (d) Code that ends a reward type on or after the newest date whose stored
// summary names it, or ends or drops a reward type no stored summary names,
// starts, and the state round-trips with that code.
func TestRestartAcceptsRewardTypeNoStoredSummaryNames(t *testing.T) {
	for name, ts := range map[string]func(t *testing.T) []types.DistributionType{
		"last date on the newest date a summary names it": func(t *testing.T) []types.DistributionType {
			return withRewardTypes(t, func(rts []types.RewardType) []types.RewardType {
				rts[1].EndDay = day(t, "2026-11-17")
				return rts
			})
		},
		"a reward type no summary names, ended at the type's start": func(t *testing.T) []types.DistributionType {
			ts := lifecycleTypes(t, "2026-11-14")
			ts[1].RewardTypes[1].EndDay = day(t, "2026-11-14")
			return ts
		},
		"a reward type no summary names, removed": func(t *testing.T) []types.DistributionType {
			ts := lifecycleTypes(t, "2026-11-14")
			ts[1].RewardTypes = ts[1].RewardTypes[:1]
			return ts
		},
	} {
		t.Run(name, func(t *testing.T) {
			lc := liveWithSummaries(t)
			lc.noVotes = true
			require.NoError(t, restartLive(t, lc, ts(t), "2026-11-18T01:00:05Z"))
			lc.roundTrip(t)
		})
	}
}

// TestStartupRewardTypeWalkCost measures the start-up walk over 2,000
// stored voted roots (2 types × 1,000 dates), each naming two reward types.
// It reports the figure; it asserts only that the walk passes and that it
// finds a fault in the last record.
func TestStartupRewardTypeWalkCost(t *testing.T) {
	f, last := walkFixture(t, 1000)
	ctx := f.Ctx
	start := time.Now()
	require.NoError(t, keeper.CheckStoredRewardTypesForTest(ctx, f.Keeper))
	t.Logf("start-up reward-type walk over 2,000 voted roots: %v", time.Since(start))

	// A fault in the last record is found.
	r, err := f.Keeper.VotedRoots.Get(ctx, last)
	require.NoError(t, err)
	r.Summary.RewardTypeTotals[1].RewardType = "staking.gone"
	require.NoError(t, f.Keeper.VotedRoots.Set(ctx, last, r))
	require.ErrorContains(t, keeper.CheckStoredRewardTypesForTest(ctx, f.Keeper), `reward type "staking.gone" is not defined in code`)
}

func BenchmarkStartupRewardTypeWalk(b *testing.B) {
	f, _ := walkFixture(b, 1000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := keeper.CheckStoredRewardTypesForTest(f.Ctx, f.Keeper); err != nil {
			b.Fatal(err)
		}
	}
}

// walkFixture stores, for network and staking, one voted root per date for
// dates dates from 2024-01-01, each naming the type's two reward types, and
// returns the key of the last one.
func walkFixture(t testing.TB, dates int) (*keepertest.Fixture, collections.Quad[string, uint32, uint32, []byte]) {
	t.Helper()
	ts := lifecycleTypes(t, "2024-01-01")
	f := keepertest.NewFixture(t)
	tscRules(f)
	f.SetTypes(ts...)
	var last collections.Quad[string, uint32, uint32, []byte]
	for _, typ := range ts {
		for i := 0; i < dates; i++ {
			d := typ.StartDay + uint32(i)
			root := votetest.Word(fmt.Sprintf("%s/%d", typ.Id, d))
			last = collections.Join4(typ.Id, d, uint32(1), root)
			require.NoError(t, f.Keeper.VotedRoots.Set(f.Ctx, last, types.VotedRoot{
				DistributionType: typ.Id, Day: d, Round: 1, Root: root,
				SummaryRoot: votetest.Word("s"), RewardsRoot: votetest.Word("r"),
				Summary: types.DistributionSummary{
					RewardCount: 1000, RewardTotal: math.NewInt(1_000_000_000_000),
					RewardTypeTotals: []types.RewardTypeAmount{
						{RewardType: typ.RewardTypes[0].Id, Amount: math.NewInt(700_000_000_000)},
						{RewardType: typ.RewardTypes[1].Id, Amount: math.NewInt(300_000_000_000)},
					},
					AlgorithmVersion: 1, SnapshotHeight: 100, SourceDataHash: votetest.Word("i"), RewardDenom: votetest.RewardDenom,
					SummaryLeafCount: 1,
				},
			}))
		}
	}
	return f, last
}
