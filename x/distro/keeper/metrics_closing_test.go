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

// distro_tally_run's result keeps the names the tally's reasons had before
// they were renamed: approved; the first of its blocked reasons in the
// metric's order, whatever order the tally lists them in, each under its
// metric name, a network's own reasons as summary_check and both
// unavailable reasons as limits_unavailable; or no_root when no root has
// enough support.
func TestMetricsTallyResultNames(t *testing.T) {
	// Each reason a tally gives, in the metric's order, with its metric name.
	order := []struct{ reason, result string }{
		{types.TallyInvalidVoterGroups, "voter_groups_invalid"},
		{types.TallyCandidateRootMismatch, "candidate_root_mismatch"},
		{types.TallyWrongSnapshotHeight, "snapshot_mismatch"},
		{types.TallyWrongTreeFormat, "tree_format_mismatch"},
		{types.TallyWrongAlgorithm, "algorithm_mismatch"},
		{types.TallyAllocationExceeded, "over_allocation"},
		{"example.summary.over_limit", "summary_check"},
		{types.TallyLimitUnavailable, "limits_unavailable"},
	}
	require.Equal(t, keeper.TallyApproved, keeper.TallyOutcomeForTest(true, nil))
	require.Equal(t, keeper.TallyNoRoot, keeper.TallyOutcomeForTest(false, nil))
	for i, r := range order {
		require.Equal(t, r.result, keeper.TallyOutcomeForTest(false, []string{r.reason}), "alone")
		// With every later reason, listed first: the earlier one wins.
		var reasons []string
		for _, later := range order[i+1:] {
			reasons = append(reasons, later.reason)
		}
		reasons = append(reasons, r.reason)
		require.Equal(t, r.result, keeper.TallyOutcomeForTest(false, reasons), "first in the metric's order")
	}
	require.Equal(t, "limits_unavailable", keeper.TallyOutcomeForTest(false, []string{types.TallySummaryCheckUnavailable}))
	require.Equal(t, "limits_unavailable",
		keeper.TallyOutcomeForTest(false, []string{types.TallyLimitUnavailable, types.TallySummaryCheckUnavailable}))
	require.Equal(t, "summary_check",
		keeper.TallyOutcomeForTest(false, []string{types.TallyLimitUnavailable, "example.summary.a", "example.summary.b"}))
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
// claimed but that can't close once for each check that fails, under the
// check's own label (the event may give one reason for several),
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
			requireCounter(t, sink, 1, keeper.MetricClosingBlocked, with(keeper.LabelReason, b.check)...)
		}
		require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricClosingBlocked)+";"), len(chosen))
		requireCounter(t, sink, 0, keeper.MetricDistributionClosed, net...)
	}
}

// A date queued for closing whose distribution record is gone from the
// store fails the first closing check alone: closing_blocked gives the
// reason record_mismatch and nothing else, and distro_closing_blocked counts
// it once, under the check's own name, not_finalized.
func TestClosingBlockedMissingDistribution(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)
	ctx := lc.tx(t, "2026-11-22T10:00:00Z")
	_, err := plainClaim(lc, ctx, tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	lc.Ctx = ctx
	require.NoError(t, lc.Keeper.Distributions.Remove(ctx, collections.Join("network", day(t, "2026-11-14"))))
	require.NoError(t, lc.Keeper.EndBlock(ctx))
	blocked := eventsOf(ctx, types.EventTypeClosingBlocked)
	require.Len(t, blocked, 1)
	require.Equal(t, "network", attr(t, blocked[0], types.AttributeKeyDistributionType))
	require.Equal(t, "2026-11-14", attr(t, blocked[0], types.AttributeKeyDate))
	require.Equal(t, "record_mismatch", attr(t, blocked[0], types.AttributeKeyReasons))
	// With no distribution nothing past it is read: every count and total
	// is empty, never 0, and its round reads 0.
	requireValues(t, blocked[0], types.AttributeKeyRound, "0", types.AttributeKeyRewardCount, "", types.AttributeKeyRewardTotal, "",
		types.AttributeKeyClaimedRewardCount, "", types.AttributeKeyClaimedRewardTotal, "")
	requireCounter(t, sink, 1, keeper.MetricClosingBlocked, with(keeper.LabelReason, "not_finalized")...)
	require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricClosingBlocked)+";"), 1)
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionClosed))
	requireCounter(t, sink, 0, keeper.MetricDistributionClosed, net...)
}

// distro_claim_chunks_kept counts a closed distribution whose claim chunks a
// pruning block keeps because a check failed, once, with the line in the
// node's log. A distribution pruned normally is not counted.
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

	lc.Logs.Reset()
	runBlocks(t, lc, "2026-11-22T10:01:00Z", 3)
	require.Len(t, mismatchLogs(t, lc.Fixture), 1)
	requireCounter(t, sink, 1, keeper.MetricClaimChunksKept, net...)
	requireCounter(t, sink, 0, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "distribution_claims")...)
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
