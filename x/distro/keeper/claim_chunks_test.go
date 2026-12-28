package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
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

// queued reports whether a date is in the claim-chunk prune queue.
func queued(t *testing.T, lc *liveChain, date string) bool {
	t.Helper()
	has, err := lc.Keeper.ClosedDaysToPrune.Has(lc.Ctx, collections.Join("network", day(t, date)))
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
	require.False(t, lc.Config.Performance.PruneClaimChunks, "off by default")
	lc.setConfig(func(c *types.Config) {
		c.Performance.MaxPrunePerBlock = 1
		c.Limits.MaxClaimsPerMsg = 500
	})
	ctx := closeDate(t, lc, tr, r, "2026-11-22T10:00:00Z", 300)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	require.Empty(t, eventsOf(ctx, types.EventTypeClaimChunksKept), "every reward paid: no kept event")
	require.Equal(t, 2, chunks(t, lc, "network", "2026-11-14"))
	require.True(t, queued(t, lc, "2026-11-14"))
	require.Equal(t, uint32(1), lc.state(t).ClosedDaysToPrune)

	events := runBlocks(t, lc, "2026-11-22T10:01:00Z", 5)
	require.Empty(t, ofType(events, types.EventTypeClaimChunksKept))
	require.Equal(t, 2, chunks(t, lc, "network", "2026-11-14"), "kept")
	require.True(t, queued(t, lc, "2026-11-14"))
	require.Equal(t, []bool{true, true}, claimedAt(t, lc, "2026-11-14", 0, 299))
	lc.roundTrip(t)

	// Turned on later: the earlier date is pruned one chunk a block.
	lc.setConfig(func(c *types.Config) { c.Performance.PruneClaimChunks = true })
	runBlocks(t, lc, "2026-11-22T11:00:00Z", 1)
	require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"), "max_prune_per_block 1")
	require.True(t, queued(t, lc, "2026-11-14"))
	runBlocks(t, lc, "2026-11-22T11:01:00Z", 1)
	require.Zero(t, chunks(t, lc, "network", "2026-11-14"))
	require.False(t, queued(t, lc, "2026-11-14"))
	require.Zero(t, lc.state(t).ClosedDaysToPrune)
	require.Equal(t, []bool{true, true}, claimedAt(t, lc, "2026-11-14", 0, 299), "a CLOSED date still answers claimed")
	_, err := lc.claim(t, "2026-11-22T11:02:00Z", tr.claim(r, 0))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	lc.roundTrip(t)
}

// D-188, pruning on: the closing claim queues the date and the next blocks
// prune its chunks with no kept event.
func TestClaimChunksPrunedWithPruningOn(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
	lc.setConfig(func(c *types.Config) { c.Performance.PruneClaimChunks = true })
	closeDate(t, lc, tr, r, "2026-11-22T10:00:00Z", 3)
	require.True(t, queued(t, lc, "2026-11-14"))
	events := runBlocks(t, lc, "2026-11-22T10:01:00Z", 1)
	require.Empty(t, ofType(events, types.EventTypeClaimChunksKept))
	require.Zero(t, chunks(t, lc, "network", "2026-11-14"))
	require.False(t, queued(t, lc, "2026-11-14"))
	lc.roundTrip(t)
}

// A date that closes with less paid than its summary's total is never
// queued, whatever the setting: the closing claim emits
// EventClaimChunksKept with the figures, and its chunks stay.
func TestClaimChunksKeptWhenClosedShort(t *testing.T) {
	for _, on := range []bool{false, true} {
		r := sample.AccAddress()
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
		lc.setConfig(func(c *types.Config) { c.Performance.PruneClaimChunks = on })
		// One more than the leaves pay, in the voted root's summary too.
		editApprovedSummary(t, lc.Fixture, "network", "2026-11-14", func(s *types.DistributionSummary) { s.RewardTotal = math.NewInt(13) })
		mt, err := lc.Keeper.GetModuleTotals(lc.Ctx)
		require.NoError(t, err)
		mt.FinalizedTotal = mt.FinalizedTotal.AddRaw(1)
		require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, mt))
		ctx := closeDate(t, lc, tr, r, "2026-11-22T10:00:00Z", 3)
		require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
		kept := eventsOf(ctx, types.EventTypeClaimChunksKept)
		require.Len(t, kept, 1)
		require.Equal(t, "network", attr(t, kept[0], types.AttributeKeyDistributionType))
		require.Equal(t, "CLOSED", attr(t, kept[0], types.AttributeKeyStatus))
		require.Equal(t, "3", attr(t, kept[0], types.AttributeKeyLeavesClaimed))
		require.Equal(t, "3", attr(t, kept[0], types.AttributeKeyRewardCount))
		require.Equal(t, "12", attr(t, kept[0], types.AttributeKeyAmountClaimed))
		require.Equal(t, "13", attr(t, kept[0], types.AttributeKeyRewardTotal))
		require.False(t, queued(t, lc, "2026-11-14"))
		require.Zero(t, lc.state(t).ClosedDaysToPrune)
		runBlocks(t, lc, "2026-11-22T10:01:00Z", 2)
		require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"))
		// No round trip: the edited summary is not one a vote could have
		// proved against the root.
	}
}

// Before pruning a queued date the module reads its distribution again and
// prunes only if it is CLOSED with leaves_claimed = R and amount_claimed =
// summary.reward_total. For each condition failing: the chunks are kept,
// EventClaimChunksKept is emitted once, the date leaves the queue and is
// not tried again.
func TestClaimChunksPrePruneCheck(t *testing.T) {
	for name, edit := range map[string]func(d *types.Distribution){
		"not CLOSED":                        func(d *types.Distribution) { d.Status = types.StatusFinalized },
		"leaves_claimed below R":            func(d *types.Distribution) { d.LeavesClaimed-- },
		"amount_claimed below reward_total": func(d *types.Distribution) { d.AmountClaimed = d.AmountClaimed.SubRaw(1) },
	} {
		r := sample.AccAddress()
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
		lc.setConfig(func(c *types.Config) { c.Performance.PruneClaimChunks = true })
		closeDate(t, lc, tr, r, "2026-11-22T10:00:00Z", 3)
		require.True(t, queued(t, lc, "2026-11-14"), name)
		d := lc.dist(t, "2026-11-14")
		edit(&d)
		setDistribution(t, lc.Fixture, d)

		events := runBlocks(t, lc, "2026-11-22T10:01:00Z", 1)
		kept := ofType(events, types.EventTypeClaimChunksKept)
		require.Len(t, kept, 1, name)
		require.Equal(t, d.Status.ShortName(), attr(t, kept[0], types.AttributeKeyStatus), name)
		require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"), name)
		require.False(t, queued(t, lc, "2026-11-14"), name)
		require.Zero(t, lc.state(t).ClosedDaysToPrune, name)

		// Not tried again: later blocks emit nothing and keep the chunks.
		events = runBlocks(t, lc, "2026-11-22T10:02:00Z", 3)
		require.Empty(t, ofType(events, types.EventTypeClaimChunksKept), name)
		require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"), name)
	}
}
