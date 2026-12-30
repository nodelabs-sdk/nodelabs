package keeper_test

import (
	"slices"
	"strconv"
	"strings"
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

// Closing (Technical reference 8.7, D-222): a claim never writes the
// distribution; the end of the block closes each distribution whose last
// reward was claimed in it.

// plainClaim runs a claim with no end of block after it.
func plainClaim(lc *liveChain, ctx sdk.Context, m *types.MsgClaim) (*types.MsgClaimResponse, error) {
	return keeper.NewMsgServerImpl(lc.Keeper).Claim(ctx, m)
}

// distBytes is a distribution's record as stored.
func distBytes(t testing.TB, lc *liveChain, date string) []byte {
	t.Helper()
	d, err := lc.Keeper.Distributions.Get(lc.Ctx, collections.Join("network", day(t, date)))
	require.NoError(t, err)
	bz, err := d.Marshal()
	require.NoError(t, err)
	return bz
}

// toClose lists DistributionsToClose under ctx, as "type date".
func toClose(t testing.TB, ctx sdk.Context, lc *liveChain) []string {
	t.Helper()
	keys, err := keeper.DistributionsToCloseForTest(ctx, lc.Keeper)
	require.NoError(t, err)
	var out []string
	for _, k := range keys {
		out = append(out, k.K1()+" "+types.DateFromDay(k.K2()))
	}
	return out
}

// A claim, the last one included, leaves the distribution's stored bytes as
// they were; they change once after finalization, in the EndBlock of the
// block of the last claim, which sets CLOSED, closed_height and
// closed_time, adds the date to ClaimChunksToPrune and emits
// EventDistributionClosed with the claimed figures.
func TestClosingOnlyInEndBlock(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	finalized := distBytes(t, lc, "2026-11-14")
	ctx := lc.tx(t, "2026-11-22T10:00:00Z")
	_, err := plainClaim(lc, ctx, tr.claim(r, 0))
	require.NoError(t, err)
	require.Equal(t, finalized, distBytes(t, lc, "2026-11-14"), "a claim writes no distribution")
	require.NoError(t, lc.Keeper.EndBlock(ctx))
	require.Equal(t, finalized, distBytes(t, lc, "2026-11-14"), "not the last reward: nothing to close")
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionClosed))

	ctx = lc.tx(t, "2026-11-22T11:00:00Z")
	_, err = plainClaim(lc, ctx, tr.claim(r, 1, 2))
	require.NoError(t, err)
	require.Equal(t, finalized, distBytes(t, lc, "2026-11-14"), "the last claim writes no distribution either")
	require.Equal(t, []string{"network 2026-11-14"}, toClose(t, ctx, lc))
	require.False(t, queuedToPrune(t, lc.Fixture, "2026-11-14"))
	require.NoError(t, lc.Keeper.EndBlock(ctx))
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, ctx.BlockHeight(), d.ClosedHeight)
	requireTime(t, ctx.BlockTime(), d.ClosedTime, "closed_time")
	require.Empty(t, toClose(t, ctx, lc), "EndBlock empties the list")
	require.True(t, queuedToPrune(t, lc.Fixture, "2026-11-14"))
	ev := eventsOf(ctx, types.EventTypeDistributionClosed)
	require.Len(t, ev, 1)
	require.Equal(t, "3", attr(t, ev[0], types.AttributeKeyClaimedRewardCount))
	require.Equal(t, "3", attr(t, ev[0], types.AttributeKeyRewardCount))
	require.Equal(t, "15"+keepertest.TestRewardDenom, attr(t, ev[0], types.AttributeKeyClaimedRewardTotal))
	require.Equal(t, "15"+keepertest.TestRewardDenom, attr(t, ev[0], types.AttributeKeyRewardTotal))

	// Once closed, the bytes stay: a later block or claim changes nothing.
	closed := distBytes(t, lc, "2026-11-14")
	ctx = lc.tx(t, "2026-11-22T12:00:00Z")
	res, err := lc.ms.Claim(ctx, skipPaid(tr.claim(r, 0)))
	require.NoError(t, err)
	require.True(t, res.PaidTotal.IsZero())
	require.Equal(t, closed, distBytes(t, lc, "2026-11-14"))
	lc.roundTrip(t)
}

// One block closes several distributions, of two dates, in key order, each
// once, though several claims paid the last rewards; a claim for a date in
// the same block after its last reward was paid adds nothing.
func TestClosingSeveralInOneBlock(t *testing.T) {
	a, b := sample.AccAddress(), sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	defs := lc.Keeper.TypeDefinitions()
	t15 := newRewardTree(t, defs, "network", "2026-11-15", fill(2, a, "network.node.lite", 3))
	t16 := newRewardTree(t, defs, "network", "2026-11-16", fill(2, b, "network.node.lite", 4))
	lc.trees["2026-11-15"], lc.trees["2026-11-16"] = t15, t16
	finalizeOn(t, lc, "2026-11-16")
	ctx := lc.tx(t, "2026-11-25T10:00:00Z")
	for _, m := range []*types.MsgClaim{t16.claim(b, 0, 1), t15.claim(a, 0), t15.claim(a, 1)} {
		_, err := plainClaim(lc, ctx, m)
		require.NoError(t, err)
	}
	// Nov 16 again, after its last reward: every item already paid.
	res, err := plainClaim(lc, ctx, skipPaid(t16.claim(b, 0, 1)))
	require.NoError(t, err)
	require.True(t, res.PaidTotal.IsZero())
	require.Len(t, toClose(t, ctx, lc), 2)
	require.NoError(t, lc.Keeper.EndBlock(ctx))
	ev := eventsOf(ctx, types.EventTypeDistributionClosed)
	require.Len(t, ev, 2)
	require.Equal(t, "2026-11-15", attr(t, ev[0], types.AttributeKeyDate))
	require.Equal(t, "2026-11-16", attr(t, ev[1], types.AttributeKeyDate))
	for _, date := range []string{"2026-11-15", "2026-11-16"} {
		require.Equal(t, types.StatusClosed, lc.dist(t, date).Status, date)
		require.Equal(t, ctx.BlockHeight(), lc.dist(t, date).ClosedHeight, date)
	}
	require.Equal(t, math.NewInt(6), balance(lc.Fixture, a))
	require.Equal(t, math.NewInt(8), balance(lc.Fixture, b))
	lc.roundTrip(t)
}

// Claims run each in their own transaction. One that fails is undone and
// adds nothing to close: here, the last reward's claim fails after another
// claim in the block, so the date is not closed; a date whose last reward
// was paid by a claim before a failing one in the block still closes.
func TestClosingWithAFailedClaimInTheBlock(t *testing.T) {
	a := sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	defs := lc.Keeper.TypeDefinitions()
	t15 := newRewardTree(t, defs, "network", "2026-11-15", fill(2, a, "network.node.lite", 3))
	t16 := newRewardTree(t, defs, "network", "2026-11-16", fill(2, a, "network.node.lite", 4))
	lc.trees["2026-11-15"], lc.trees["2026-11-16"] = t15, t16
	finalizeOn(t, lc, "2026-11-16")
	ctx := lc.tx(t, "2026-11-25T10:00:00Z")
	deliver := func(m *types.MsgClaim) error {
		cctx, write := ctx.CacheContext()
		_, err := plainClaim(lc, cctx, m)
		if err == nil {
			write()
		}
		return err
	}
	require.NoError(t, deliver(t15.claim(a, 0, 1)), "Nov 15's last reward paid")
	require.NoError(t, deliver(t16.claim(a, 0)))
	// Nov 16's last reward, with a tampered amount: refused, undone.
	bad := t16.item(1)
	bad.Amount = bad.Amount.AddRaw(1)
	require.Error(t, deliver(claimOf(a, bad)))
	require.NoError(t, lc.Keeper.EndBlock(ctx))
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-15").Status)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-16").Status, "its last claim failed")
	require.Equal(t, uint64(1), lc.claims(t, "2026-11-16").ClaimedRewardCount)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionClosed), 1)
	require.Empty(t, eventsOf(ctx, types.EventTypeClosingBlocked))
	// The good claim in a later block closes it.
	ctx = lc.tx(t, "2026-11-25T11:00:00Z")
	_, err := lc.ms.Claim(ctx, t16.claim(a, 1))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-16").Status)
	lc.roundTrip(t)
}

// A claim made by a passed governance proposal runs in the governance
// module's EndBlock, before the module's (Technical reference 8.1), and the
// date closes in the same block. The app's EndBlock order puts the module
// after governance (types.ValidateEndBlockerOrder).
func TestClosingAfterGovernanceClaim(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(2, r, "network.node.lite", 5))
	gov := keepertest.ModuleAddress(types.GovModuleName).String()
	ctx := lc.tx(t, "2026-11-22T10:00:00Z")
	// The governance module's EndBlock runs the proposal's message...
	_, err := plainClaim(lc, ctx, tr.claim(gov, 0, 1))
	require.NoError(t, err)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	// ...then the module's.
	require.NoError(t, lc.Keeper.EndBlock(ctx))
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, math.NewInt(10), balance(lc.Fixture, r), "paid to the leaves' recipient, whoever claims")

	require.NoError(t, types.ValidateEndBlockerOrder([]string{"crisis", types.GovModuleName, "staking", types.ModuleName}))
	require.ErrorContains(t, types.ValidateEndBlockerOrder([]string{types.ModuleName, types.GovModuleName}), "after")
	require.ErrorContains(t, types.ValidateEndBlockerOrder([]string{types.GovModuleName}), types.ModuleName)
}

// A distribution with no rewards is closed through the same closing step
// when it is finalized, with its claims record created at zero and nothing
// added to ClaimChunksToPrune.
func TestClosingNoRewards(t *testing.T) {
	f := approvedChain(t, time.Hour)
	approveByHand(t, f, "network", "2026-11-01", at(t, "2026-11-10T00:00:05Z"), at(t, "2026-11-10T01:00:00Z"), 0)
	ctx := block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
	d := distributionOf(t, f, "network", "2026-11-01")
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, int64(101), d.FinalizedHeight)
	require.Equal(t, int64(101), d.ClosedHeight)
	c := claimsOf(t, f, "network", "2026-11-01")
	has, err := f.Keeper.DistributionClaims.Has(f.Ctx, collections.Join("network", d.Day))
	require.NoError(t, err)
	require.True(t, has, "finalizing created its claims record")
	require.Zero(t, c.ClaimedRewardCount)
	require.True(t, c.ClaimedRewardTotal.IsZero())
	require.False(t, queuedToPrune(t, f, "2026-11-01"))
	ev := eventsOf(ctx, types.EventTypeDistributionClosed)
	require.Len(t, ev, 1)
	// With no rewards, the counts are 0 and the totals a zero coin.
	requireValues(t, ev[0], types.AttributeKeyRewardCount, "0", types.AttributeKeyRewardTotal, "0"+keepertest.TestRewardDenom,
		types.AttributeKeyClaimedRewardCount, "0", types.AttributeKeyClaimedRewardTotal, "0"+keepertest.TestRewardDenom)
}

// closingBreak damages one thing a closing check reads, after the last
// claim and before the end of its block. name says what, reason is the one
// closing reason it gives, and check the one failed check the metric counts
// it under.
type closingBreak struct {
	name, reason, check string
	apply               func(t *testing.T, lc *liveChain, date string)
}

func closingBreaks() []closingBreak {
	key := func(t *testing.T, date string) collections.Pair[string, uint32] {
		return collections.Join("network", day(t, date))
	}
	editClaims := func(t *testing.T, lc *liveChain, date string, edit func(*types.DistributionClaims)) {
		c := lc.claims(t, date)
		edit(&c)
		require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, key(t, date), c))
	}
	// editChunk rewrites chunk 0 of the date, under its own key.
	editChunk := func(t *testing.T, lc *liveChain, date string, edit func(*types.ClaimChunk)) {
		c, ok := chunkOf(t, lc, "network", date, 0)
		require.True(t, ok)
		c.Bits = append([]byte(nil), c.Bits...)
		edit(&c)
		require.NoError(t, lc.Keeper.ClaimChunks.Set(lc.Ctx, collections.Join3("network", day(t, date), uint64(0)), c))
	}
	return []closingBreak{
		{"CLOSED already", types.ClosingRecordMismatch, keeper.ClosingCheckNotFinalized, func(t *testing.T, lc *liveChain, date string) {
			d := lc.dist(t, date)
			d.Status = types.StatusClosed
			d.ClosedHeight, d.ClosedTime = 7, types.TimeRef(at(t, "2026-11-22T00:00:00Z"))
			setDistribution(t, lc.Fixture, d)
		}},
		{"claims record removed", types.ClosingRecordMismatch, keeper.ClosingCheckClaimsRecordMissing, func(t *testing.T, lc *liveChain, date string) {
			require.NoError(t, lc.Keeper.DistributionClaims.Remove(lc.Ctx, key(t, date)))
		}},
		{"rewards root changed", types.ClosingApprovedRootMismatch, keeper.ClosingCheckApprovedRootMismatch, func(t *testing.T, lc *liveChain, date string) {
			d := lc.dist(t, date)
			d.RewardsRoot = append([]byte(nil), d.RewardsRoot...)
			d.RewardsRoot[0] ^= 1
			setDistribution(t, lc.Fixture, d)
		}},
		{"claimed_reward_count above R", types.ClosingRecordMismatch, keeper.ClosingCheckClaimedCountMismatch, func(t *testing.T, lc *liveChain, date string) {
			editClaims(t, lc, date, func(c *types.DistributionClaims) { c.ClaimedRewardCount++ })
		}},
		{"a chunk removed", types.ClosingRecordMismatch, keeper.ClosingCheckClaimChunksMismatch, func(t *testing.T, lc *liveChain, date string) {
			require.NoError(t, lc.Keeper.ClaimChunks.Remove(lc.Ctx, collections.Join3("network", day(t, date), uint64(0))))
		}},
		{"claimed_reward_total below the summary's", types.ClosingClaimedTotalMismatch, keeper.ClosingCheckClaimedTotalMismatch, func(t *testing.T, lc *liveChain, date string) {
			editClaims(t, lc, date, func(c *types.DistributionClaims) { c.ClaimedRewardTotal = c.ClaimedRewardTotal.SubRaw(1) })
		}},
		// A claims record stored under the date's key whose own date or type
		// is another's is no claims record of this date: its count and total,
		// though right, are not read.
		{"claims record of another date", types.ClosingRecordMismatch, keeper.ClosingCheckClaimsRecordMissing, func(t *testing.T, lc *liveChain, date string) {
			editClaims(t, lc, date, func(c *types.DistributionClaims) { c.Day++ })
		}},
		{"claims record of another type", types.ClosingRecordMismatch, keeper.ClosingCheckClaimsRecordMissing, func(t *testing.T, lc *liveChain, date string) {
			editClaims(t, lc, date, func(c *types.DistributionClaims) { c.DistributionType = "staking" })
		}},
		// Each chunk fault below leaves exactly R bits set below R, so the
		// fault is the only thing wrong.
		{"a bit set at R", types.ClosingRecordMismatch, keeper.ClosingCheckClaimChunksMismatch, func(t *testing.T, lc *liveChain, date string) {
			r := lc.dist(t, date).Summary.RewardCount
			require.Less(t, r, uint64(types.ChunkLeaves))
			editChunk(t, lc, date, func(c *types.ClaimChunk) {
				_, i, mask := types.ChunkOf(r)
				c.Bits[i] |= mask
			})
		}},
		{"a chunk past the last reward's", types.ClosingRecordMismatch, keeper.ClosingCheckClaimChunksMismatch, func(t *testing.T, lc *liveChain, date string) {
			d := day(t, date)
			// No bit set: only its place is wrong.
			require.NoError(t, lc.Keeper.ClaimChunks.Set(lc.Ctx, collections.Join3("network", d, uint64(1)),
				types.ClaimChunk{DistributionType: "network", Day: d, Chunk: 1, Bits: make([]byte, types.ChunkBytes)}))
		}},
		{"a chunk of another date", types.ClosingRecordMismatch, keeper.ClosingCheckClaimChunksMismatch, func(t *testing.T, lc *liveChain, date string) {
			editChunk(t, lc, date, func(c *types.ClaimChunk) { c.Day++ })
		}},
		{"a chunk of another type", types.ClosingRecordMismatch, keeper.ClosingCheckClaimChunksMismatch, func(t *testing.T, lc *liveChain, date string) {
			editChunk(t, lc, date, func(c *types.ClaimChunk) { c.DistributionType = "staking" })
		}},
		{"a chunk of another number", types.ClosingRecordMismatch, keeper.ClosingCheckClaimChunksMismatch, func(t *testing.T, lc *liveChain, date string) {
			editChunk(t, lc, date, func(c *types.ClaimChunk) { c.Chunk = 1 })
		}},
	}
}

// requireClosingBlocked runs the end of the block ctx, in which date's last
// reward was claimed and then a closing check broken, and checks that the
// closing was blocked for exactly the reasons want: the distribution's
// record is as it was, EventClosingBlocked is emitted once with want and no
// EventDistributionClosed, and the date is not added to ClaimChunksToPrune.
// Then later blocks run, with claim-chunk pruning on in lc's config, and its
// claim chunks are kept with no claim-chunk pruning started. It returns the
// EventClosingBlocked.
func requireClosingBlocked(t *testing.T, lc *liveChain, ctx sdk.Context, date string, want []string) sdk.Event {
	t.Helper()
	require.True(t, lc.Config.Pruning.ClaimChunks)
	before := distBytes(t, lc, date)
	left := chunks(t, lc, "network", date)
	require.NoError(t, lc.Keeper.EndBlock(ctx))
	require.Equal(t, before, distBytes(t, lc, date), "nothing written")
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionClosed))
	ev := eventsOf(ctx, types.EventTypeClosingBlocked)
	require.Len(t, ev, 1)
	require.Equal(t, strings.Join(want, ","), attr(t, ev[0], types.AttributeKeyReasons))
	require.False(t, queuedToPrune(t, lc.Fixture, date))

	// The chain carries on, and never prunes its chunks.
	runBlocks(t, lc, ctx.BlockTime().Add(time.Hour).Format(time.RFC3339), 3)
	require.Equal(t, left, chunks(t, lc, "network", date), "its chunks are kept")
	require.Nil(t, pruningOf(t, lc.Fixture, "network", date).ClaimChunks)
	require.False(t, queuedToPrune(t, lc.Fixture, date))
	return ev[0]
}

// Each closing check failing, by itself and together: the distribution
// stays as it was (FINALIZED, or the damaged record), the claims stand, its
// chunks are kept, it is not added to ClaimChunksToPrune, and
// EventClosingBlocked lists every reason that applies, in the Technical
// reference's order. The chain carries on: later blocks run, with
// claim-chunk pruning on, and never prune its chunks; a later claim for it
// pays nothing and does not try to close it again.
func TestClosingChecksBlock(t *testing.T) {
	breaks := closingBreaks()
	run := func(t *testing.T, chosen []closingBreak) {
		r := sample.AccAddress()
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
		lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
		ctx := lc.tx(t, "2026-11-22T10:00:00Z")
		_, err := plainClaim(lc, ctx, tr.claim(r, 0, 1, 2))
		require.NoError(t, err)
		require.Equal(t, math.NewInt(15), balance(lc.Fixture, r))
		require.Equal(t, uint64(3), lc.claims(t, "2026-11-14").ClaimedRewardCount)
		lc.Ctx = ctx
		var want, checks []string
		for _, b := range chosen {
			b.apply(t, lc, "2026-11-14")
			if !slices.Contains(want, b.reason) {
				want = append(want, b.reason)
			}
			checks = append(checks, b.check)
		}
		// Each reason is listed once, though several checks give
		// record_mismatch; the metric counts each failed check by its name.
		gotReasons, gotChecks, err := keeper.ClosingReasonsForTest(ctx, lc.Keeper, "network", day(t, "2026-11-14"))
		require.NoError(t, err)
		require.Equal(t, want, gotReasons)
		require.Equal(t, checks, gotChecks)
		ev := requireClosingBlocked(t, lc, ctx, "2026-11-14", want)
		require.Equal(t, "2026-11-14", attr(t, ev, types.AttributeKeyDate))
		// Every field is there. The summary's count and total are read; the
		// claimed ones are empty, never 0, when there is no claims record of
		// the date, and otherwise are the record's, as stored.
		requireKeys(t, ev, closingBlockedKeys...)
		requireValues(t, ev, types.AttributeKeyRewardCount, "3", types.AttributeKeyRewardTotal, "15"+keepertest.TestRewardDenom)
		if slices.Contains(checks, keeper.ClosingCheckClaimsRecordMissing) {
			requireValues(t, ev, types.AttributeKeyClaimedRewardCount, "", types.AttributeKeyClaimedRewardTotal, "")
		} else {
			c := lc.claims(t, "2026-11-14")
			requireValues(t, ev, types.AttributeKeyClaimedRewardCount, strconv.FormatUint(c.ClaimedRewardCount, 10),
				types.AttributeKeyClaimedRewardTotal, coinOf(c.ClaimedRewardTotal))
		}
		if !slices.Contains(checks, keeper.ClosingCheckNotFinalized) {
			require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
		}
		require.Equal(t, math.NewInt(15), balance(lc.Fixture, r), "the claims stand")

		// A later claim pays nothing and does not close it.
		ctx = lc.tx(t, "2026-11-22T12:00:00Z")
		res, err := plainClaim(lc, ctx, skipPaid(tr.claim(r, 0)))
		if err == nil {
			require.True(t, res.PaidTotal.IsZero())
		}
		require.Empty(t, toClose(t, ctx, lc), "not tried again")
		require.NoError(t, lc.Keeper.EndBlock(ctx))
		require.Empty(t, eventsOf(ctx, types.EventTypeClosingBlocked))
		require.Equal(t, math.NewInt(15), balance(lc.Fixture, r))
	}
	for _, b := range breaks {
		t.Run(b.name, func(t *testing.T) { run(t, []closingBreak{b}) })
	}
	// Together: every check but the claims record (whose absence leaves
	// the count and total unchecked), then the claims record with the rest
	// it leaves checkable.
	t.Run("all but claims_record_missing", func(t *testing.T) {
		run(t, []closingBreak{breaks[0], breaks[2], breaks[3], breaks[4], breaks[5]})
	})
	t.Run("claims_record_missing with the rest", func(t *testing.T) {
		run(t, []closingBreak{breaks[0], breaks[1], breaks[2], breaks[4]})
	})
}

// A distribution record stored under the date's key whose own date is
// another's is not closed under this key, though everything the closing
// checks read of it holds: here Nov 15's record, FINALIZED, with the same
// number and total of rewards as Nov 14 and its own round and approved
// root, is written under Nov 14's key after Nov 14's last claim. The closing
// is blocked with record_mismatch alone, and nothing is written.
func TestClosingRecordOfAnotherDate(t *testing.T) {
	r := sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
	defs := lc.Keeper.TypeDefinitions()
	t14 := newRewardTree(t, defs, "network", "2026-11-14", fill(3, r, "network.node.lite", 5))
	t15 := newRewardTree(t, defs, "network", "2026-11-15", fill(3, r, "network.node.lite", 5))
	lc.trees["2026-11-14"], lc.trees["2026-11-15"] = t14, t15
	finalizeOn(t, lc, "2026-11-15")
	ctx := lc.tx(t, "2026-11-25T10:00:00Z")
	_, err := plainClaim(lc, ctx, t14.claim(r, 0, 1, 2))
	require.NoError(t, err)
	lc.Ctx = ctx
	require.Equal(t, []string{"network 2026-11-14"}, toClose(t, ctx, lc))
	d15 := lc.dist(t, "2026-11-15")
	require.Equal(t, types.StatusFinalized, d15.Status)
	require.NoError(t, lc.Keeper.Distributions.Set(ctx, collections.Join("network", day(t, "2026-11-14")), d15))

	ev := requireClosingBlocked(t, lc, ctx, "2026-11-14", []string{types.ClosingRecordMismatch})
	require.Equal(t, "network", attr(t, ev, types.AttributeKeyDistributionType))
	require.Equal(t, "2026-11-14", attr(t, ev, types.AttributeKeyDate), "the key being closed, not the stored record's date")
	got, err := lc.Keeper.Distributions.Get(lc.Ctx, collections.Join("network", day(t, "2026-11-14")))
	require.NoError(t, err)
	require.Equal(t, d15, got, "still Nov 15's record, FINALIZED")
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-15").Status)
	require.Equal(t, math.NewInt(15), balance(lc.Fixture, r), "the claims stand")
}

// A FINALIZED distribution whose closing was blocked: a later claim, with
// rewards still to pay, pays them but does not try closing again unless the
// count reaches R; CloseDistribution, as an upgrade runs it after repairing
// the cause, closes it, and refuses a date with no distribution.
func TestCloseDistributionFromUpgrade(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	ctx := lc.tx(t, "2026-11-22T10:00:00Z")
	_, err := plainClaim(lc, ctx, tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	lc.Ctx = ctx
	saved := lc.claims(t, "2026-11-14")
	broken := saved
	broken.ClaimedRewardTotal = saved.ClaimedRewardTotal.SubRaw(1)
	key := collections.Join("network", day(t, "2026-11-14"))
	require.NoError(t, lc.Keeper.DistributionClaims.Set(ctx, key, broken))
	require.NoError(t, lc.Keeper.EndBlock(ctx))
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	// The blocked distribution passes the audit: blocked closing is no
	// fault by itself, and its cause is reported under its own code.
	problems, err := lc.Keeper.Audit(ctx)
	require.NoError(t, err)
	for _, p := range problems {
		require.NotEqual(t, types.AuditClosingMissed, p.Code, p.Detail)
	}

	// An upgrade repairs the record, then runs the closing step.
	up := lc.tx(t, "2026-11-23T00:00:00Z")
	require.NoError(t, lc.Keeper.DistributionClaims.Set(up, key, saved))
	problems, err = lc.Keeper.Audit(up)
	require.NoError(t, err)
	require.Len(t, problems, 1, "%v", problems)
	require.Equal(t, types.AuditClosingMissed, problems[0].Code)
	closed, err := lc.Keeper.CloseDistribution(up, "network", day(t, "2026-11-14"))
	require.NoError(t, err)
	require.True(t, closed)
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, up.BlockHeight(), d.ClosedHeight)
	require.True(t, queuedToPrune(t, lc.Fixture, "2026-11-14"))
	require.Len(t, eventsOf(up, types.EventTypeDistributionClosed), 1)
	require.NoError(t, lc.Keeper.UpgradeAudit(up))

	// Again: it is CLOSED now, so the checks fail and nothing changes.
	again := lc.tx(t, "2026-11-23T01:00:00Z")
	closed, err = lc.Keeper.CloseDistribution(again, "network", day(t, "2026-11-14"))
	require.NoError(t, err)
	require.False(t, closed)
	require.Equal(t, d, lc.dist(t, "2026-11-14"))
	ev := eventsOf(again, types.EventTypeClosingBlocked)
	require.Len(t, ev, 1)
	require.Equal(t, types.ClosingRecordMismatch, attr(t, ev[0], types.AttributeKeyReasons))

	_, err = lc.Keeper.CloseDistribution(again, "network", day(t, "2030-01-01"))
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	lc.roundTrip(t)
}
