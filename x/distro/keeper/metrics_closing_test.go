package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// distro_tally_run's result is the tally's own name: approved; the first of
// its blocked reasons in the Technical reference's order, whatever order
// the tally lists them in; or no_root when no root has enough support.
func TestMetricsTallyResultNames(t *testing.T) {
	order := []string{types.TallyVoterGroupsInvalid, types.TallyCandidateRootMismatch, types.TallySnapshotMismatch,
		types.TallyTreeFormatMismatch, types.TallyAlgorithmMismatch, types.TallyOverAllocation, types.TallySummaryCheck,
		types.TallyLimitsUnavailable}
	require.Equal(t, keeper.TallyApproved, keeper.TallyOutcomeForTest(true, nil))
	require.Equal(t, keeper.TallyNoRoot, keeper.TallyOutcomeForTest(false, nil))
	for i, r := range order {
		require.Equal(t, r, keeper.TallyOutcomeForTest(false, []string{r}), "alone")
		// With every later reason, listed first: the earlier one wins.
		reasons := append(append([]string(nil), order[i+1:]...), r)
		require.Equal(t, r, keeper.TallyOutcomeForTest(false, reasons), "first in the reference's order")
	}
	require.Equal(t, types.TallySummaryCheck,
		keeper.TallyOutcomeForTest(false, []string{types.TallyLimitsUnavailable, types.TallySummaryCheck}))
}

// distro_distribution_closed counts a distribution when it closes, at the
// end of the block, not in the claim that paid its last reward; the
// end-of-block step is timed as end_blocker{module="distro"}.
func TestMetricsClosedAtEndOfBlock(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)
	ctx := lc.tx(t, "2026-11-22T10:00:00Z")
	_, err := plainClaim(lc, ctx, tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	requireCounter(t, sink, 3, keeper.MetricClaimRewardsPaid, net...)
	requireCounter(t, sink, 0, keeper.MetricDistributionClosed, net...)
	require.Zero(t, sampleCount(sink, "end_blocker;module=distro"))

	require.NoError(t, lc.Keeper.EndBlock(ctx))
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	requireCounter(t, sink, 1, keeper.MetricDistributionClosed, net...)
	require.Equal(t, 1, sampleCount(sink, "end_blocker;module=distro"))
	// An end of block with nothing to close is timed too, and counts nothing.
	require.NoError(t, lc.Keeper.EndBlock(lc.tx(t, "2026-11-22T11:00:00Z")))
	require.Equal(t, 2, sampleCount(sink, "end_blocker;module=distro"))
	requireCounter(t, sink, 1, keeper.MetricDistributionClosed, net...)
}

// distro_closing_blocked counts a distribution whose rewards are all
// claimed but that can't close once for each reason closing_blocked gives,
// and it is not counted as closed.
func TestMetricsClosingBlocked(t *testing.T) {
	breaks := closingBreaks()
	for _, chosen := range [][]closingBreak{{breaks[5]}, {breaks[0], breaks[2], breaks[5]}} {
		r := sample.AccAddress()
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
		inBlockExecution(lc.Fixture)
		sink := useMetricsSink(t)
		ctx := lc.tx(t, "2026-11-22T10:00:00Z")
		_, err := plainClaim(lc, ctx, tr.claim(r, 0, 1, 2))
		require.NoError(t, err)
		lc.Ctx = ctx
		for _, b := range chosen {
			b.apply(t, lc, "2026-11-14")
		}
		require.NoError(t, lc.Keeper.EndBlock(ctx))
		require.Len(t, eventsOf(ctx, types.EventTypeClosingBlocked), 1)
		for _, b := range chosen {
			requireCounter(t, sink, 1, keeper.MetricClosingBlocked, with(keeper.LabelReason, b.reason)...)
		}
		require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricClosingBlocked)+";"), len(chosen))
		requireCounter(t, sink, 0, keeper.MetricDistributionClosed, net...)
	}
}

// distro_claim_chunks_kept counts each claim_chunks_kept event: a closed
// distribution whose claim chunks a pruning block keeps because a check
// failed. A distribution pruned normally is not counted.
func TestMetricsClaimChunksKept(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
	lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)
	closeDate(t, lc, tr, r, "2026-11-22T10:00:00Z", 3)
	require.True(t, queued(t, lc, "2026-11-14"))
	c := lc.claims(t, "2026-11-14")
	c.ClaimedRewardTotal = c.ClaimedRewardTotal.Sub(math.OneInt())
	require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, collections.Join("network", day(t, "2026-11-14")), c))

	events := runBlocks(t, lc, "2026-11-22T10:01:00Z", 3)
	require.Len(t, ofType(events, types.EventTypeClaimChunksKept), 1)
	requireCounter(t, sink, 1, keeper.MetricClaimChunksKept, net...)
	require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"))

	// A date pruned normally counts nothing.
	r2 := sample.AccAddress()
	lc2, tr2 := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r2, "network.node.lite", 4))
	lc2.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
	inBlockExecution(lc2.Fixture)
	sink = useMetricsSink(t)
	closeDate(t, lc2, tr2, r2, "2026-11-22T10:00:00Z", 3)
	runBlocks(t, lc2, "2026-11-22T10:01:00Z", 2)
	require.Zero(t, chunks(t, lc2, "network", "2026-11-14"))
	requireCounter(t, sink, 0, keeper.MetricClaimChunksKept, net...)
}
