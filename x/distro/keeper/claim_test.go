package keeper_test

import (
	"math/bits"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// addr32 is a 32-byte account address.
func addr32(label string) string {
	b := make([]byte, 32)
	copy(b, label)
	b[31] = 1
	return sdk.AccAddress(b).String()
}

// claimChain is a live chain from start whose network date date is voted
// with tree specs, run hourly until it is FINALIZED. It returns the chain
// and the tree.
func claimChain(t *testing.T, start, date string, specs []leafSpec, ts ...keepertest.Type) (*liveChain, *rewardTree) {
	t.Helper()
	if len(ts) == 0 {
		ts = lifecycleTypes(t, start)
	}
	lc := newLiveChainWith(t, start, 1, ts)
	tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", date, specs)
	lc.trees[date] = tr
	finalizeOn(t, lc, date)
	return lc, tr
}

// finalizeOn runs the chain hourly, from the first block after its last,
// until date is FINALIZED, and returns the time of the block that finalized
// it.
func finalizeOn(t *testing.T, lc *liveChain, date string) time.Time {
	t.Helper()
	now := lc.Ctx.BlockTime()
	if now.IsZero() || now.Before(types.StartOfDay(day(t, date)+1)) {
		now = types.StartOfDay(day(t, date) + 1).Add(2 * time.Second)
	} else {
		now = now.Add(time.Hour)
	}
	for i := 0; i < 24*14; i++ {
		lc.blockAt(t, now)
		if lc.dist(t, date).Status == types.StatusFinalized {
			return now
		}
		now = now.Add(time.Hour)
	}
	t.Fatalf("%s not finalized by %s", date, now)
	return now
}

func (lc *liveChain) claim(t testing.TB, when string, m *types.MsgClaim) (*types.MsgClaimResponse, error) {
	t.Helper()
	return lc.ms.Claim(lc.tx(t, when), m)
}

func chunkOf(t testing.TB, lc *liveChain, typ, date string, chunk uint64) (types.ClaimChunk, bool) {
	t.Helper()
	c, err := lc.Keeper.ClaimChunks.Get(lc.Ctx, collections.Join3(typ, day(t, date), chunk))
	if err != nil {
		return c, false
	}
	return c, true
}

// claimedAt answers, for each index, whether it is claimed, read from
// ClaimedRewards' bits. Every answer is checked against the query's rules:
// ceil(R / 8) bytes, no bit set at or past R, and claimed_reward_count 1 bits. An
// index at or past R reads unclaimed, and is accepted only on a date not
// yet finalized (where every reward is unclaimed).
func claimedAt(t testing.TB, lc *liveChain, date string, idx ...uint64) []bool {
	t.Helper()
	res := claimedRewards(t, lc.Fixture, "network", date)
	out := make([]bool, len(idx))
	for i, x := range idx {
		if x >= res.RewardCount {
			require.NotContains(t, []types.DistributionStatus{types.StatusFinalized, types.StatusClosed}, res.Status,
				"index %d of a finalized date with %d rewards", x, res.RewardCount)
			continue
		}
		out[i] = res.Bits == nil || res.Bits[x/8]>>(x%8)&1 == 1
	}
	return out
}

// claimedRewards queries ClaimedRewards and checks the rules every answer
// keeps: bits is ceil(R / 8) bytes, nothing is set at or past R, and
// claimed_reward_count is the number of 1 bits; or, once its claim chunks
// are being pruned, no bits, CLOSED, with every reward claimed.
func claimedRewards(t testing.TB, f *keepertest.Fixture, typ, date string) *types.QueryClaimedRewardsResponse {
	t.Helper()
	res, err := queryServer(f).ClaimedRewards(f.Ctx, &types.QueryClaimedRewardsRequest{DistributionType: typ, Date: date})
	require.NoError(t, err)
	if res.Bits == nil && res.RewardCount > 0 {
		// Its claim chunks are being pruned: it is CLOSED, every reward
		// claimed.
		require.Equal(t, types.StatusClosed, res.Status)
		require.Equal(t, res.RewardCount, res.ClaimedRewardCount)
		return res
	}
	require.Len(t, res.Bits, int((res.RewardCount+7)/8), "ceil(R / 8) bytes")
	if r := res.RewardCount % 8; r != 0 {
		require.Zero(t, res.Bits[len(res.Bits)-1]>>r, "no bit set past R")
	}
	var ones uint64
	for _, b := range res.Bits {
		ones += uint64(bits.OnesCount8(b))
	}
	require.Equal(t, res.ClaimedRewardCount, ones, "claimed_reward_count is the number of 1 bits")
	return res
}

// "A normal day, end to end", through claims and closing. Network Nov 14
// is approved at Nov 18 00:00:02 and finalized at Nov 21 00:00:04 (the
// first block after its challenge period). Then recipients and a claim
// service claim with proofs: each claim sets a bit and mints its amount;
// the last leaf closes the date, with closed_height, closed_time and
// distribution_closed; a later claim fails on status alone; the next
// block prunes the date's chunks; queries, genesis and invariants hold at
// every step, and the mint and supply add up.
func TestScenarioNormalDayClaims(t *testing.T) {
	alice, bob, service := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	carol := addr32("carol")
	specs := []leafSpec{
		{recipient: alice, rewardType: "network.node.trust", amount: tokens(t, "7.00000001")},
		{recipient: bob, rewardType: "network.node.lite", amount: tokens(t, "3.5")},
		{recipient: carol, rewardType: "network.node.lite", amount: tokens(t, "1.25")},
		{recipient: bob, rewardType: "network.node.trust", amount: tokens(t, "0.00000001")},
		{recipient: alice, rewardType: "network.node.lite", amount: tokens(t, "2")},
	}
	lc := newLiveChainWith(t, "2026-11-14", 1, lifecycleTypes(t, "2026-11-14"))
	// This network prunes closed dates' claim chunks (D-188).
	lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
	tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", "2026-11-14", specs)
	lc.trees["2026-11-14"] = tr
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-21T00:00:00Z"), time.Hour, nil)
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusApproved, d.Status)
	requireTime(t, at(t, "2026-11-21T00:00:02Z"), d.ChallengePeriodEndTime)
	// Not claimable before it is finalized.
	_, err := lc.claim(t, "2026-11-20T23:59:59Z", tr.claim(alice, 0))
	require.ErrorIs(t, err, types.ErrDistributionNotFinalized)
	ctx := lc.blockAtString(t, "2026-11-21T00:00:04Z")
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionFinalized), 1)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, []bool{false, false, false, false, false}, claimedAt(t, lc, "2026-11-14", 0, 1, 2, 3, 4))

	// Alice claims her first leaf.
	res, err := lc.claim(t, "2026-11-21T10:00:00Z", tr.claim(alice, 0))
	require.NoError(t, err)
	require.Equal(t, specs[0].amount, res.PaidTotal.Amount)
	require.Equal(t, specs[0].amount, balance(lc.Fixture, alice))
	c, ok := chunkOf(t, lc, "network", "2026-11-14", 0)
	require.True(t, ok)
	want := make([]byte, 32)
	want[0] = 0x01
	require.Equal(t, want, c.Bits, "a chunk with only its first leaf claimed is 01 00 ... 00")
	ev := eventsOf(lc.Ctx, types.EventTypeRewardClaimed)
	require.Len(t, ev, 1)
	require.Equal(t, "0", attr(t, ev[0], types.AttributeKeyIndex))
	require.Equal(t, alice, attr(t, ev[0], types.AttributeKeyRecipient))
	require.Equal(t, alice, attr(t, ev[0], types.AttributeKeyClaimer))
	require.Equal(t, "network.node.trust", attr(t, ev[0], types.AttributeKeyRewardType))
	require.Equal(t, specs[0].amount.String()+keepertest.TestRewardDenom, attr(t, ev[0], types.AttributeKeyAmount),
		"the amount is a coin")
	require.Equal(t, "2026-11-14", attr(t, ev[0], types.AttributeKeyDate))
	lc.roundTrip(t)

	// A claim service claims three leaves for others; each goes to its
	// leaf's recipient, nothing to the service.
	_, err = lc.claim(t, "2026-11-21T11:00:00Z", tr.claim(service, 3, 1, 2))
	require.NoError(t, err)
	require.True(t, balance(lc.Fixture, service).IsZero())
	require.Equal(t, specs[1].amount.Add(specs[3].amount), balance(lc.Fixture, bob))
	require.Equal(t, specs[2].amount, balance(lc.Fixture, carol))
	require.Len(t, eventsOf(lc.Ctx, types.EventTypeRewardClaimed), 3)
	require.Equal(t, []bool{true, true, true, true, false}, claimedAt(t, lc, "2026-11-14", 0, 1, 2, 3, 4))
	d = lc.dist(t, "2026-11-14")
	require.Equal(t, uint64(4), lc.claims(t, "2026-11-14").ClaimedRewardCount)
	require.Equal(t, types.StatusFinalized, d.Status)
	lc.roundTrip(t)

	// The last leaf closes the date.
	_, err = lc.claim(t, "2026-11-22T09:30:00Z", tr.claim(bob, 4))
	require.NoError(t, err)
	d = lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, uint64(5), lc.claims(t, "2026-11-14").ClaimedRewardCount)
	require.Equal(t, tr.total(), lc.claims(t, "2026-11-14").ClaimedRewardTotal)
	require.Equal(t, lc.Ctx.BlockHeight(), d.ClosedHeight)
	requireTime(t, at(t, "2026-11-22T09:30:00Z"), d.ClosedTime)
	closed := eventsOf(lc.Ctx, types.EventTypeDistributionClosed)
	require.Len(t, closed, 1)
	require.Equal(t, "5", attr(t, closed[0], types.AttributeKeyRewardCount))
	require.Equal(t, tr.total().String()+keepertest.TestRewardDenom, attr(t, closed[0], types.AttributeKeyClaimedRewardTotal))
	require.Equal(t, 1, queuedCount(t, lc.Fixture))
	require.Equal(t, specs[0].amount.Add(specs[4].amount), balance(lc.Fixture, alice))

	// The mint adds up: minted_total, the bank's mint, and nothing left in
	// the module account.
	require.Equal(t, tr.total(), mintedTotal(t, lc.Fixture))
	require.Equal(t, tr.total(), lc.Bank.Minted.AmountOf("atoken"))
	require.True(t, lc.Bank.ModuleBalance().AmountOf("atoken").IsZero())
	lc.roundTrip(t)

	// On a CLOSED date every reward is already paid (D-180).
	_, err = lc.claim(t, "2026-11-22T09:31:00Z", tr.claim(bob, 4))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)

	// The next block prunes the chunks; the date still answers as claimed.
	lc.noVotes = true
	lc.blockAtString(t, "2026-11-22T10:00:00Z")
	_, ok = chunkOf(t, lc, "network", "2026-11-14", 0)
	require.False(t, ok, "pruned")
	require.Zero(t, queuedCount(t, lc.Fixture))
	has, err := lc.Keeper.ClaimChunksToPrune.Has(lc.Ctx, collections.Join("network", day(t, "2026-11-14")))
	require.NoError(t, err)
	require.False(t, has)
	require.Equal(t, []bool{true, true, true, true, true}, claimedAt(t, lc, "2026-11-14", 0, 1, 2, 3, 4))
	_, err = lc.claim(t, "2026-11-22T10:01:00Z", tr.claim(bob, 4))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	// With claim.already_paid in skip it succeeds, reading no chunk: they are pruned.
	raw := rawReads(t, lc.Fixture, func() {
		res, err = lc.claim(t, "2026-11-22T10:01:00Z", skipPaid(tr.claim(bob, 4)))
	})
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-14/4:ALREADY_PAID claim.already_paid"}, outcomes(res))
	require.Zero(t, raw[types.ClaimChunksPrefix[0]])
	lc.roundTrip(t)
	// An idle block writes nothing.
	r := storeReads(t, lc.Fixture, func() { lc.blockAtString(t, "2026-11-22T10:00:05Z") })
	require.Zero(t, r.Writes)
	require.Equal(t, tr.total(), mintedTotal(t, lc.Fixture))
}

// A claim's response gives paid_total, a coin of the reward denomination:
// the sum of a message that pays every reward, of one that skips some, and
// 0 for one that skips them all. Each reward paid emits one reward_claimed,
// with exactly the distribution's type and date, the index, recipient,
// reward type, amount as a coin and claimer: no denom field and no round.
// A skipped reward emits none. Every other event about a distribution, from
// voting to closing, keeps its round.
func TestClaimPaidTotalAndRewardClaimedEvent(t *testing.T) {
	alice, bob, carol, service := sample.AccAddress(), sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	specs := []leafSpec{
		{recipient: alice, rewardType: "network.node.trust", amount: tokens(t, "7.77")},
		{recipient: bob, rewardType: "network.node.lite", amount: tokens(t, "3.5")},
		{recipient: carol, rewardType: "network.node.lite", amount: tokens(t, "1.25")},
	}
	const date = "2026-11-14"
	lc := newLiveChainWith(t, date, 1, lifecycleTypes(t, date))
	tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", date, specs)
	lc.trees[date] = tr
	var all []sdk.Event
	now := types.StartOfDay(day(t, date) + 1).Add(2 * time.Second)
	for i := 0; i < 24*14; i++ {
		all = append(all, lc.blockAt(t, now).EventManager().Events()...)
		if lc.dist(t, date).Status == types.StatusFinalized {
			break
		}
		now = now.Add(time.Hour)
	}
	require.Equal(t, types.StatusFinalized, lc.dist(t, date).Status)

	wantKeys := []string{types.AttributeKeyDistributionType, types.AttributeKeyDate, types.AttributeKeyIndex,
		types.AttributeKeyRecipient, types.AttributeKeyRewardType, types.AttributeKeyAmount, types.AttributeKeyAttributes, types.AttributeKeyClaimer}
	rewardClaimed := func(ctx sdk.Context) [][]string {
		var out [][]string
		for _, ev := range eventsOf(ctx, types.EventTypeRewardClaimed) {
			keys := make([]string, len(ev.Attributes))
			vals := make([]string, len(ev.Attributes))
			for i, a := range ev.Attributes {
				keys[i], vals[i] = a.Key, a.Value
			}
			require.Equal(t, wantKeys, keys, "no denom, no round")
			out = append(out, vals)
		}
		return out
	}
	coin := func(i int) string { return specs[i].amount.String() + keepertest.TestRewardDenom }

	// Every reward the message names is paid.
	ctx := lc.tx(t, "2026-11-21T10:00:00Z")
	res, err := lc.ms.Claim(ctx, tr.claim(service, 1))
	require.NoError(t, err)
	require.Equal(t, sdk.NewCoin(keepertest.TestRewardDenom, specs[1].amount), res.PaidTotal)
	require.Equal(t, [][]string{{"network", date, "1", bob, "network.node.lite", coin(1), "", service}}, rewardClaimed(ctx))
	all = append(all, ctx.EventManager().Events()...)

	// Some skipped: the total is what was paid, one event per reward paid,
	// in message order.
	ctx = lc.tx(t, "2026-11-21T11:00:00Z")
	res, err = lc.ms.Claim(ctx, skipPaid(tr.claim(service, 2, 1, 0)))
	require.NoError(t, err)
	require.Equal(t, sdk.NewCoin(keepertest.TestRewardDenom, specs[0].amount.Add(specs[2].amount)), res.PaidTotal)
	require.Equal(t, [][]string{
		{"network", date, "2", carol, "network.node.lite", coin(2), "", service},
		{"network", date, "0", alice, "network.node.trust", coin(0), "", service},
	}, rewardClaimed(ctx))
	// The last reward paid, the distribution closes at the end of the block
	// (the test's message server runs it after each claim).
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionClosed), 1)
	all = append(all, ctx.EventManager().Events()...)

	// Every one skipped: 0, in the reward denomination, and no event.
	ctx = lc.tx(t, "2026-11-21T12:00:00Z")
	res, err = lc.ms.Claim(ctx, skipPaid(tr.claim(service, 0, 1, 2)))
	require.NoError(t, err)
	require.Equal(t, sdk.NewCoin(keepertest.TestRewardDenom, math.ZeroInt()), res.PaidTotal)
	require.Empty(t, rewardClaimed(ctx))

	seen := map[string]bool{}
	for _, ev := range all {
		attrs := map[string]bool{}
		for _, a := range ev.Attributes {
			attrs[a.Key] = true
		}
		if !attrs[types.AttributeKeyDistributionType] || !attrs[types.AttributeKeyDate] {
			continue
		}
		seen[ev.Type] = true
		if ev.Type == types.EventTypeRewardClaimed {
			require.False(t, attrs[types.AttributeKeyRound], ev.Type)
			continue
		}
		require.True(t, attrs[types.AttributeKeyRound], "%s keeps its round", ev.Type)
	}
	for _, typ := range []string{types.EventTypeVoteRecorded, types.EventTypeDistributionApproved, types.EventTypeDistributionFinalized,
		types.EventTypeRewardClaimed, types.EventTypeDistributionClosed} {
		require.True(t, seen[typ], "%s was checked", typ)
	}
}
