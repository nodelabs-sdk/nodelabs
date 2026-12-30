package keeper_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Timings of pruning and of the audit, run only with DISTRO_TIMING set:
//
//	DISTRO_TIMING=1 go test -run 'TestTiming' -v ./keeper/
//
// They measure on the test store (an in-memory store under a cache), not a
// node's IAVL tree, so they compare runs with each other: how the work
// grows with the state, not what a node will take.

func timingOnly(t *testing.T) {
	t.Helper()
	if os.Getenv("DISTRO_TIMING") == "" {
		t.Skip("set DISTRO_TIMING to run")
	}
}

// fillVotes writes n vote records on network's finalized dates, spread over
// them, as votes of many operators would be.
func fillVotes(t *testing.T, lc *liveChain, n int) {
	t.Helper()
	ds := dates(t, "2026-11-14", "2026-11-17")
	for i := 0; i < n; i++ {
		d := day(t, ds[i%len(ds)])
		op := sample.AccAddress()
		require.NoError(t, lc.Keeper.Votes.Set(lc.Ctx, collections.Join4("network", d, uint32(1), op),
			types.Vote{DistributionType: "network", Day: d, Operator: op, Round: 1}))
	}
}

// One pruning step with every kind on and the default limit of 500: with
// nothing to prune, with 500 records to delete, and with nothing left after
// 100,000 were deleted.
func TestTimingPruning(t *testing.T) {
	timingOnly(t)
	lc := finalizedVotes(t)
	lc.setConfig(func(c *types.Config) {
		c.Pruning.Votes, c.Pruning.VoteCounters, c.Pruning.ClaimChunks = true, true, true
		c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = 1, 500
	})
	lc.Ctx = lc.Ctx.WithBlockHeight(lc.height + 1)
	states := func() []types.DistributionType {
		var out []types.DistributionType
		require.NoError(t, lc.Keeper.DistributionTypes.Walk(lc.Ctx, nil, func(_ string, s types.DistributionType) (bool, error) {
			out = append(out, s)
			return false, nil
		}))
		return out
	}
	prune := func() time.Duration {
		ss := states()
		start := time.Now()
		require.NoError(t, keeper.PruneForTest(lc.Ctx, lc.Keeper, ss))
		return time.Since(start)
	}
	// Clear what the chain had.
	for prunable(t, lc) > 0 {
		prune()
	}
	const runs = 200
	var empty time.Duration
	for i := 0; i < runs; i++ {
		empty += prune()
	}
	var full time.Duration
	for i := 0; i < runs; i++ {
		fillVotes(t, lc, 500)
		full += prune()
	}
	require.Zero(t, prunable(t, lc))
	fillVotes(t, lc, 100_000)
	var many time.Duration
	blocks := 0
	for prunable(t, lc) > 0 {
		many += prune()
		blocks++
	}
	var after time.Duration
	for i := 0; i < runs; i++ {
		after += prune()
	}
	t.Logf("nothing to prune: %v a block", empty/runs)
	t.Logf("500 records deleted: %v a block", full/runs)
	t.Logf("100,000 records: %d blocks, %v a block", blocks, many/time.Duration(blocks))
	t.Logf("nothing to prune after 100,000 deleted: %v a block", after/runs)
}

// timingRewards is the reward_count of every date in TestTimingAudit: 20
// claim chunks a date.
const timingRewards = 20 * types.ChunkLeaves

// plantClaims gives every finalized network date of lc claim chunks, as
// claims would leave them, with pruning off: every other date has every
// reward claimed and is CLOSED, in ClaimChunksToPrune, and the rest are
// FINALIZED with all but 10 rewards claimed and 1 unit of their total
// unpaid. The claims records and minted_total follow. It returns the number
// of chunks written.
func plantClaims(t *testing.T, lc *liveChain) int {
	t.Helper()
	ctx := lc.Ctx
	var finalized []types.Distribution
	require.NoError(t, lc.Keeper.Distributions.Walk(ctx, collections.NewPrefixedPairRange[string, uint32]("network"),
		func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
			if d.Status == types.StatusFinalized {
				finalized = append(finalized, d)
			}
			return false, nil
		}))
	mt, err := lc.Keeper.GetModuleTotals(ctx)
	require.NoError(t, err)
	written := 0
	for i, d := range finalized {
		r := d.Summary.RewardCount
		require.Equal(t, uint64(timingRewards), r)
		key := collections.Join("network", d.Day)
		c := types.NewDistributionClaims("network", d.Day)
		closed := i%2 == 0
		c.ClaimedRewardCount, c.ClaimedRewardTotal = r, d.Summary.RewardTotal
		if !closed {
			c.ClaimedRewardCount, c.ClaimedRewardTotal = r-10, d.Summary.RewardTotal.SubRaw(1)
		}
		for chunk := uint64(0); chunk*types.ChunkLeaves < c.ClaimedRewardCount; chunk++ {
			bits := make([]byte, types.ChunkBytes)
			for idx := chunk * types.ChunkLeaves; idx < (chunk+1)*types.ChunkLeaves && idx < c.ClaimedRewardCount; idx++ {
				_, b, mask := types.ChunkOf(idx)
				bits[b] |= mask
			}
			require.NoError(t, lc.Keeper.ClaimChunks.Set(ctx, collections.Join3("network", d.Day, chunk),
				types.ClaimChunk{DistributionType: "network", Day: d.Day, Chunk: chunk, Bits: bits}))
			written++
		}
		require.NoError(t, lc.Keeper.DistributionClaims.Set(ctx, key, c))
		mt.MintedTotal = mt.MintedTotal.Add(c.ClaimedRewardTotal)
		if closed {
			d.Status, d.ClosedHeight, d.ClosedTime = types.StatusClosed, ctx.BlockHeight(), types.TimeRef(ctx.BlockTime())
			require.NoError(t, lc.Keeper.Distributions.Set(ctx, key, d))
			require.NoError(t, lc.Keeper.ClaimChunksToPrune.Set(ctx, key))
		}
	}
	require.NoError(t, lc.Keeper.ModuleTotals.Set(ctx, mt))
	return written
}

// The audit on multi-year state built with the test helpers, pruning off: a
// chain of one type voted on by 20 voters and finalized every day, with 20
// claim chunks on every finalized date (plantClaims), the other type voting
// with no votes, for one and two years, and what it reads. It is timed
// twice: on the test store as the chain left it, an IAVL tree none of whose
// writes was ever committed, and again after committing them, as a node's
// state is between blocks.
func TestTimingAudit(t *testing.T) {
	timingOnly(t)
	for _, days := range []int{365, 730} {
		lc := newLiveChain(t, "2026-01-01", 20)
		lc.rewardCount = timingRewards
		start := at(t, "2026-01-01T23:00:02Z")
		lc.run(t, start, start.Add(time.Duration(days)*24*time.Hour), 6*time.Hour, nil)
		chunks := plantClaims(t, lc)
		s := lc.state(t)
		audit := func() time.Duration {
			begin := time.Now()
			problems, err := lc.Keeper.Audit(lc.Ctx)
			took := time.Since(begin)
			require.NoError(t, err)
			require.Empty(t, problems)
			return took
		}
		uncommitted := audit()
		r := storeReads(t, lc.Fixture, func() { audit() })
		lc.Store.Commit()
		committed := audit()
		t.Logf("%d days (%d finalized, %d votes, %d counters, %d claim chunks): audit %v uncommitted, %v committed; %s",
			days, s.LastFinalizedDay-day(t, "2026-01-01")+1, voteCount(t, lc), counterCount(t, lc), chunks, uncommitted, committed, r)
	}
}
