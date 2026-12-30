package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// closeDate claims every one of tr's leaves for recipient in one message,
// closing its date, and returns the message's context.
func closeDate(t *testing.T, lc *liveChain, tr *rewardTree, recipient, when string, n int) sdk.Context {
	t.Helper()
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	ctx := lc.tx(t, when)
	_, err := lc.ms.Claim(ctx, tr.claim(recipient, idx...))
	require.NoError(t, err)
	return ctx
}

// queued reports whether a date is in ClaimChunksToPrune.
func queued(t *testing.T, lc *liveChain, date string) bool {
	t.Helper()
	has, err := lc.Keeper.ClaimChunksToPrune.Has(lc.Ctx, collections.Join("network", day(t, date)))
	require.NoError(t, err)
	return has
}

// runBlocks runs n blocks a minute apart from when, with no votes, and
// returns the events of every block.
func runBlocks(t *testing.T, lc *liveChain, when string, n int) []sdk.Event {
	t.Helper()
	lc.noVotes = true
	defer func() { lc.noVotes = false }()
	now := at(t, when)
	var out []sdk.Event
	for i := 0; i < n; i++ {
		ctx := lc.blockAt(t, now)
		out = append(out, ctx.EventManager().Events()...)
		now = now.Add(time.Minute)
	}
	return out
}

func ofType(events []sdk.Event, typ string) []sdk.Event {
	var out []sdk.Event
	for _, e := range events {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

// D-188, pruning off (the default): a closed date's claim chunks are never
// pruned, however many blocks pass, and the date stays in the queue, so
// turning pruning on later prunes it too, in the same bounded batches.
func TestClaimChunksKeptWithPruningOff(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(300, r, "network.node.lite", 1))
	require.False(t, lc.Config.Pruning.ClaimChunks, "off by default")
	lc.setConfig(func(c *types.Config) {
		c.Pruning.MaxRecordsPerBlock = 1
		c.Limits.MaxClaimsPerMsg = 500
	})
	lc.Logs.Reset()
	closeDate(t, lc, tr, r, "2026-11-22T10:00:00Z", 300)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	require.Empty(t, mismatchLogs(t, lc.Fixture), "every reward paid: nothing kept")
	require.Equal(t, 2, chunks(t, lc, "network", "2026-11-14"))
	require.True(t, queued(t, lc, "2026-11-14"))
	require.Equal(t, 1, queuedCount(t, lc.Fixture))

	runBlocks(t, lc, "2026-11-22T10:01:00Z", 5)
	require.Empty(t, mismatchLogs(t, lc.Fixture))
	require.Equal(t, 2, chunks(t, lc, "network", "2026-11-14"), "kept")
	require.True(t, queued(t, lc, "2026-11-14"))
	require.Equal(t, []bool{true, true}, claimedAt(t, lc, "2026-11-14", 0, 299))
	lc.roundTrip(t)

	// Turned on later: the earlier date is pruned one chunk a block.
	lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
	runBlocks(t, lc, "2026-11-22T11:00:00Z", 1)
	require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"), "max_records_per_block 1")
	require.True(t, queued(t, lc, "2026-11-14"))
	runBlocks(t, lc, "2026-11-22T11:01:00Z", 1)
	require.Zero(t, chunks(t, lc, "network", "2026-11-14"))
	require.False(t, queued(t, lc, "2026-11-14"))
	require.Zero(t, queuedCount(t, lc.Fixture))
	require.Equal(t, []bool{true, true}, claimedAt(t, lc, "2026-11-14", 0, 299), "a CLOSED date still answers claimed")
	_, err := lc.claim(t, "2026-11-22T11:02:00Z", tr.claim(r, 0))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	lc.roundTrip(t)
}

// D-188, pruning on: the closing claim queues the date and the next blocks
// prune its chunks with nothing kept.
func TestClaimChunksPrunedWithPruningOn(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
	lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
	closeDate(t, lc, tr, r, "2026-11-22T10:00:00Z", 3)
	require.True(t, queued(t, lc, "2026-11-14"))
	lc.Logs.Reset()
	runBlocks(t, lc, "2026-11-22T10:01:00Z", 1)
	require.Empty(t, mismatchLogs(t, lc.Fixture))
	require.Zero(t, chunks(t, lc, "network", "2026-11-14"))
	require.False(t, queued(t, lc, "2026-11-14"))
	lc.roundTrip(t)
}

// A date whose rewards pay less than its summary's total never closes,
// whatever the setting (D-222): the end-of-block step after its last claim
// emits EventClosingBlocked with claimed_total_mismatch and the figures, the
// date stays FINALIZED, is never queued, and its chunks stay.
func TestClaimChunksKeptWhenClosedShort(t *testing.T) {
	for _, on := range []bool{false, true} {
		r := sample.AccAddress()
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
		lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = on, 1 })
		// One more than the leaves pay, in the candidate root's summary too.
		editApprovedSummary(t, lc.Fixture, "network", "2026-11-14", func(s *types.DistributionSummary) { s.RewardTotal = math.NewInt(13) })
		mt, err := lc.Keeper.GetModuleTotals(lc.Ctx)
		require.NoError(t, err)
		mt.FinalizedTotal = mt.FinalizedTotal.AddRaw(1)
		require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, mt))
		ctx := closeDate(t, lc, tr, r, "2026-11-22T10:00:00Z", 3)
		require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
		require.Empty(t, eventsOf(ctx, types.EventTypeDistributionClosed))
		kept := eventsOf(ctx, types.EventTypeClosingBlocked)
		require.Len(t, kept, 1)
		require.Equal(t, "network", attr(t, kept[0], types.AttributeKeyDistributionType))
		require.Equal(t, types.ClosingClaimedTotalMismatch, attr(t, kept[0], types.AttributeKeyReasons))
		require.Equal(t, "3", attr(t, kept[0], types.AttributeKeyClaimedRewardCount))
		require.Equal(t, "3", attr(t, kept[0], types.AttributeKeyRewardCount))
		require.Equal(t, "12"+keepertest.TestRewardDenom, attr(t, kept[0], types.AttributeKeyClaimedRewardTotal))
		require.Equal(t, "13"+keepertest.TestRewardDenom, attr(t, kept[0], types.AttributeKeyRewardTotal))
		require.False(t, queued(t, lc, "2026-11-14"))
		require.Zero(t, queuedCount(t, lc.Fixture))
		runBlocks(t, lc, "2026-11-22T10:01:00Z", 2)
		require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"))
		// No round trip: the edited summary is not one a vote could have
		// proved against the root.
	}
}

// Before pruning a queued date the module reads its distribution and claims
// record again and prunes only if it is CLOSED with claimed_reward_count = R
// and claimed_reward_total = summary.reward_total, and both are the date's
// own: a record stored under its key whose own type or date is another's is
// never prunable, however right its figures. For each condition failing: the
// chunks are kept, one line in the node's log names the record, its key and
// the fields that are wrong, distro_claim_chunks_kept counts it, the date
// leaves the queue and is not tried again, so the line is not written again.
// The records are written back under the date's key, whatever their own
// fields say. No event is emitted.
func TestClaimChunksPrePruneCheck(t *testing.T) {
	type edit struct {
		edit           func(d *types.Distribution, c *types.DistributionClaims)
		record, fields string
	}
	for name, e := range map[string]edit{
		"not CLOSED": {func(d *types.Distribution, _ *types.DistributionClaims) { d.Status = types.StatusFinalized }, "distribution", "status"},
		"claimed_reward_count below R": {func(_ *types.Distribution, c *types.DistributionClaims) { c.ClaimedRewardCount-- },
			"distribution_claims", "claimed_reward_count"},
		"claimed_reward_total below reward_total": {func(_ *types.Distribution, c *types.DistributionClaims) {
			c.ClaimedRewardTotal = c.ClaimedRewardTotal.SubRaw(1)
		}, "distribution_claims", "claimed_reward_total"},
		"distribution record of another date": {func(d *types.Distribution, _ *types.DistributionClaims) { d.Day++ }, "distribution", "day"},
		"distribution record of another type": {func(d *types.Distribution, _ *types.DistributionClaims) { d.DistributionType = "staking" },
			"distribution", "distribution_type"},
		"claims record of another date": {func(_ *types.Distribution, c *types.DistributionClaims) { c.Day++ }, "distribution_claims", "day"},
		"claims record of another type": {func(_ *types.Distribution, c *types.DistributionClaims) { c.DistributionType = "staking" },
			"distribution_claims", "distribution_type"},
	} {
		r := sample.AccAddress()
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
		lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
		closeDate(t, lc, tr, r, "2026-11-22T10:00:00Z", 3)
		require.True(t, queued(t, lc, "2026-11-14"), name)
		d, c := lc.dist(t, "2026-11-14"), lc.claims(t, "2026-11-14")
		e.edit(&d, &c)
		key := collections.Join("network", day(t, "2026-11-14"))
		require.NoError(t, lc.Keeper.Distributions.Set(lc.Ctx, key, d))
		require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, key, c))

		lc.Logs.Reset()
		events := runBlocks(t, lc, "2026-11-22T10:01:00Z", 1)
		for _, removed := range removedEvents {
			require.Empty(t, ofType(events, removed), name)
		}
		// The line names the key's type and date, whatever the records
		// stored under it say.
		l := requireMismatchLog(t, mismatchLogs(t, lc.Fixture), keeper.LogStepPruning, "network", "2026-11-14", e.record, e.fields)
		require.Equal(t, "network/2026-11-14", l.Key, name)
		require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"), name)
		require.False(t, queued(t, lc, "2026-11-14"), name)
		require.Zero(t, queuedCount(t, lc.Fixture), name)

		// Not tried again: later pruning blocks write no line and keep the
		// chunks.
		lc.Logs.Reset()
		runBlocks(t, lc, "2026-11-22T10:02:00Z", 3)
		require.Empty(t, mismatchLogs(t, lc.Fixture), name)
		require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"), name)
	}
}

// A pruning block checks at most pruning.max_records_per_block dates of
// ClaimChunksToPrune, even when none of them is prunable and so none uses
// the limit: the rest wait for later pruning blocks.
func TestClaimChunksToPruneChecksBounded(t *testing.T) {
	r := sample.AccAddress()
	lc, _ := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
	lc.setConfig(func(c *types.Config) {
		c.Pruning.ClaimChunks, c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = true, 1, 2
	})
	// Five dates with no distribution: never prunable.
	for i := uint32(0); i < 5; i++ {
		require.NoError(t, lc.Keeper.ClaimChunksToPrune.Set(lc.Ctx, collections.Join("unknown", i)))
	}
	require.Equal(t, 5, queuedCount(t, lc.Fixture))

	lc.Logs.Reset()
	runBlocks(t, lc, "2026-11-22T10:01:00Z", 1)
	require.Len(t, mismatchLogs(t, lc.Fixture), 2)
	for _, l := range mismatchLogs(t, lc.Fixture) {
		require.Equal(t, keeper.LogStepPruning, l.Step)
		require.Equal(t, "distribution", l.Record)
		require.Equal(t, "missing", l.Fields)
	}
	require.Equal(t, 3, queuedCount(t, lc.Fixture))

	lc.Logs.Reset()
	runBlocks(t, lc, "2026-11-22T10:02:00Z", 2)
	require.Len(t, mismatchLogs(t, lc.Fixture), 3)
	require.Zero(t, queuedCount(t, lc.Fixture))
}
