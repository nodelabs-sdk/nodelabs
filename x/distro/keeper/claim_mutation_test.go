package keeper_test

import (
	"bytes"
	"encoding/json"
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Tests added after the stage 6 part 1 mutation pass, one for each
// surviving mutation that was a real gap.

// rawReads runs fn with the store traced and counts every get, per store
// prefix byte, repeats included (prefixOps counts distinct keys).
func rawReads(t testing.TB, f *keepertest.Fixture, fn func()) map[byte]int {
	t.Helper()
	return countRawReads(t, storeTrace(f, fn))
}

// countRawReads is rawReads over a trace already taken.
func countRawReads(t testing.TB, trace []byte) map[byte]int {
	t.Helper()
	out := map[byte]int{}
	dec := json.NewDecoder(bytes.NewReader(trace))
	for dec.More() {
		var o struct {
			Operation string `json:"operation"`
			Key       []byte `json:"key"`
		}
		require.NoError(t, dec.Decode(&o))
		if o.Operation == "read" && len(o.Key) > 0 {
			out[o.Key[0]]++
		}
	}
	return out
}

// One message pays the last rewards of two dates of one type: the claim
// writes no distribution and no type state, and the end of the block closes
// both, each written once, and adds both to ClaimChunksToPrune. Events come
// in message order and name the claimer; the response is the message's own
// total, not the module's minted total.
func TestClaimClosesTwoDatesOfOneType(t *testing.T) {
	a, b, service := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	defs := lc.Keeper.TypeDefinitions()
	t15 := newRewardTree(t, defs, "network", "2026-11-15", []leafSpec{
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(10)},
		{recipient: b, rewardType: "network.node.lite", amount: math.NewInt(20)},
	})
	t16 := newRewardTree(t, defs, "network", "2026-11-16", []leafSpec{
		{recipient: a, rewardType: "network.node.trust", amount: math.NewInt(30)},
		{recipient: b, rewardType: "network.node.trust", amount: math.NewInt(40)},
	})
	lc.trees["2026-11-15"], lc.trees["2026-11-16"] = t15, t16
	finalizeOn(t, lc, "2026-11-16")
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-15").Status)
	before := queuedCount(t, lc.Fixture)

	_, err := lc.claim(t, "2026-11-25T10:00:00Z", t15.claim(a, 0))
	require.NoError(t, err)

	// Out of sorted order on purpose.
	m := claimOf(service, t16.item(1), t15.item(1), t16.item(0))
	ctx := lc.tx(t, "2026-11-25T11:00:00Z")
	var res *types.MsgClaimResponse
	var ops map[string][2]int
	// The claim alone, then the end of its block.
	ops = prefixOps(t, lc.Fixture, func() { res, err = keeper.NewMsgServerImpl(lc.Keeper).Claim(ctx, m) })
	require.NoError(t, err)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-15").Status, "closed only at the end of the block")
	require.Zero(t, ops["type states"][1], "a claim writes no type state")
	require.Zero(t, ops["distributions"][1], "a claim writes no distribution (D-222)")
	ends := prefixOps(t, lc.Fixture, func() { require.NoError(t, lc.Keeper.EndBlock(ctx)) })
	require.Equal(t, 2, ends["distributions"][1], "each date written once, by EndBlock")
	require.Equal(t, math.NewInt(90), res.PaidTotal.Amount, "the message's total")
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-15").Status)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-16").Status)
	require.Equal(t, before+2, queuedCount(t, lc.Fixture))

	ev := eventsOf(ctx, types.EventTypeRewardClaimed)
	require.Len(t, ev, 3)
	for i, want := range []struct{ date, index string }{{"2026-11-16", "1"}, {"2026-11-15", "1"}, {"2026-11-16", "0"}} {
		require.Equal(t, want.date, attr(t, ev[i], types.AttributeKeyDate), i)
		require.Equal(t, want.index, attr(t, ev[i], types.AttributeKeyIndex), i)
		require.Equal(t, service, attr(t, ev[i], types.AttributeKeyClaimer), i)
	}
	closed := eventsOf(ctx, types.EventTypeDistributionClosed)
	require.Len(t, closed, 2)
	for _, e := range closed {
		require.Equal(t, "2", attr(t, e, types.AttributeKeyClaimedRewardCount))
	}
	lc.roundTrip(t)
}

// Every get a claim of two dates makes, repeats included: the type state
// once, and no algorithm, since a claim builds its leaves in the
// tree format version stored with the approved summary (D-173).
func TestClaimReadsTypeStateOnceAndNoVersion(t *testing.T) {
	a := sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	defs := lc.Keeper.TypeDefinitions()
	t15 := newRewardTree(t, defs, "network", "2026-11-15", fill(3, a, "network.node.lite", 1))
	t16 := newRewardTree(t, defs, "network", "2026-11-16", fill(3, a, "network.node.lite", 1))
	lc.trees["2026-11-15"], lc.trees["2026-11-16"] = t15, t16
	finalizeOn(t, lc, "2026-11-16")
	ctx := lc.tx(t, "2026-11-25T10:00:00Z")
	var err error
	raw := rawReads(t, lc.Fixture, func() {
		_, err = lc.ms.Claim(ctx, claimOf(a, t15.item(0), t16.item(0)))
	})
	require.NoError(t, err)
	require.Equal(t, 1, raw[types.DistributionTypesPrefix[0]], "type state")
	require.Zero(t, raw[6], "nothing under the retired prefix 6, where algorithm versions were")
	require.Zero(t, raw[23], "nothing under the retired prefix 23, where the emission settings were")
	require.Equal(t, 2, raw[types.DistributionsPrefix[0]], "one get per distribution")
}

// minted_total may not pass 2^256 - 1: refused with ErrMintExceedsFinalized
// (the stored supply cap is gone, D-189).
func TestClaimMintBounds(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	mt, err := lc.Keeper.GetModuleTotals(lc.Ctx)
	require.NoError(t, err)
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	mt.MintedTotal = math.NewIntFromBigInt(max)
	require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, mt))
	_, err = lc.claim(t, "2026-11-22T10:02:00Z", tr.claim(r, 1))
	require.ErrorIs(t, err, types.ErrMintExceedsFinalized)
	require.ErrorContains(t, err, "2^256")
}

// The mint checks at each claim (D-166, D-164) take their limits exactly:
// minted_total may reach the finalized total, the schedule's emission
// since the first type's start date, and the supply, checked always
// (D-164), may reach the schedule's total; one base unit more is refused,
// with nothing paid or written. Coins minted elsewhere count toward the
// supply.
func TestClaimMintLimitsExact(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(6, r, "network.node.lite", 5))
	when := "2026-11-22T10:00:00Z"
	refused := func(t *testing.T, i int, want error) {
		t.Helper()
		minted := lc.Bank.Minted
		ctx := lc.tx(t, when)
		var err error
		writes := storeOps(t, lc.Fixture, func() { _, err = lc.ms.Claim(ctx, tr.claim(r, i)) })
		require.ErrorIs(t, err, want)
		require.Empty(t, writes)
		require.Empty(t, ctx.EventManager().Events())
		require.Equal(t, minted, lc.Bank.Minted)
	}

	// The finalized total.
	totals, err := lc.Keeper.GetModuleTotals(lc.Ctx)
	require.NoError(t, err)
	saved := totals
	totals.FinalizedTotal = totals.MintedTotal.AddRaw(4)
	require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, totals))
	refused(t, 0, types.ErrMintExceedsFinalized)
	totals.FinalizedTotal = totals.MintedTotal.AddRaw(5)
	require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, totals))
	_, err = lc.claim(t, when, tr.claim(r, 0))
	require.NoError(t, err, "exactly at the finalized total")
	saved.MintedTotal = saved.MintedTotal.AddRaw(5)
	require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, saved))

	// The schedule: from the earliest start date (2026-11-14) through the
	// day before the block's date (2026-11-21), with the minted total set
	// so the next leaf lands exactly on it.
	start, through := day(t, "2026-11-14"), day(t, "2026-11-21")
	upTo, err := lc.Rules.AllocationThroughDay(through)
	require.NoError(t, err)
	before, err := lc.Rules.AllocationThroughDay(start - 1)
	require.NoError(t, err)
	since := upTo.Sub(before)
	high := saved
	high.MintedTotal = since.SubRaw(4)
	high.FinalizedTotal = since.MulRaw(2)
	require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, high))
	refused(t, 1, types.ErrMintExceedsSchedule)
	high.MintedTotal = since.SubRaw(5)
	require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, high))
	_, err = lc.claim(t, when, tr.claim(r, 1))
	require.NoError(t, err, "exactly at the schedule")
	require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, saved))

	// The supply: coins minted elsewhere (a foreign mint) bring the supply
	// to just below the schedule's total.
	setSupply := func(total math.Int) {
		lc.Bank.ExtraSupply = nil
		held := lc.Bank.GetSupply(lc.Ctx, lc.Config.RewardDenom).Amount
		lc.Bank.ExtraSupply = sdk.NewCoins(sdk.NewCoin(lc.Config.RewardDenom, total.Sub(held)))
	}
	setSupply(upTo.SubRaw(4))
	refused(t, 2, types.ErrSupplyExceedsSchedule)
	_, err = lc.claim(t, when, tr.claim(r, 2))
	require.ErrorContains(t, err, "the schedule's total through 2026-11-21 is "+upTo.String())
	setSupply(upTo.SubRaw(5))
	_, err = lc.claim(t, when, tr.claim(r, 2))
	require.NoError(t, err, "exactly at the schedule's total")
	require.Equal(t, upTo, lc.Bank.GetSupply(lc.Ctx, lc.Config.RewardDenom).Amount)
	lc.Bank.ExtraSupply = nil
}

// Stored records the module never writes but the claim still checks: a
// claimed_reward_total that leaves less of the summary total than the leaf, an
// approved summary stating a tree format version this build does not
// support, and a claim chunk that does not
// match its key or is not 32 bytes. Each fails the claim; the claim pays
// once the record is put back.
func TestClaimStoredRecordFaults(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(2, r, "network.node.lite", 5))
	d := lc.dist(t, "2026-11-14")
	key := collections.Join3("network", d.Day, uint64(0))

	claims := lc.claims(t, "2026-11-14")
	low := claims
	low.ClaimedRewardTotal = d.Summary.RewardTotal.SubRaw(4)
	require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, collections.Join("network", d.Day), low))
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0))
	require.ErrorIs(t, err, types.ErrClaimExceedsTotal)
	require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, collections.Join("network", d.Day), claims))

	for _, v := range []uint32{0, 99} {
		bad := d
		summary := *d.Summary
		summary.TreeFormat = v
		bad.Summary = &summary
		setDistribution(t, lc.Fixture, bad)
		_, err = lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0))
		require.ErrorIs(t, err, types.ErrUnsupportedTreeFormat, "version %d", v)
	}
	setDistribution(t, lc.Fixture, d)

	for name, c := range map[string]types.ClaimChunk{
		"other day":   {DistributionType: "network", Day: d.Day + 1, Chunk: 0, Bits: make([]byte, 32)},
		"other type":  {DistributionType: "staking", Day: d.Day, Chunk: 0, Bits: make([]byte, 32)},
		"other chunk": {DistributionType: "network", Day: d.Day, Chunk: 1, Bits: make([]byte, 32)},
		"31 bytes":    {DistributionType: "network", Day: d.Day, Chunk: 0, Bits: make([]byte, 31)},
	} {
		require.NoError(t, lc.Keeper.ClaimChunks.Set(lc.Ctx, key, c))
		_, err = lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 1))
		require.ErrorIs(t, err, types.ErrRecordMismatch, name)
	}
	require.NoError(t, lc.Keeper.ClaimChunks.Remove(lc.Ctx, key))
	_, err = lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(5), balance(lc.Fixture, r))
}

// A message paying two leaves to one recipient and one to another mints
// once and sends once per recipient.
func TestClaimOneMintOneSendPerRecipient(t *testing.T) {
	a, b := sample.AccAddress(), sample.AccAddress()
	specs := []leafSpec{
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(5)},
		{recipient: b, rewardType: "network.node.lite", amount: math.NewInt(3)},
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(2)},
	}
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs)
	mints, sends := lc.Bank.MintCalls, lc.Bank.Sends
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(a, 0, 1, 2))
	require.NoError(t, err)
	require.Equal(t, mints+1, lc.Bank.MintCalls)
	require.Equal(t, sends+2, lc.Bank.Sends, "one send per recipient")
	require.Equal(t, math.NewInt(7), balance(lc.Fixture, a))
	require.Equal(t, math.NewInt(3), balance(lc.Fixture, b))
}

// taggedTypes are heldTypes with network.node.tagged: a reward type with a
// required attribute that the network's check does not hold.
func taggedTypes(t testing.TB, start string) []keepertest.Type {
	ts := heldTypes(t, start)
	ts[0].RewardTypes = append(ts[0].RewardTypes, types.AlgorithmRewardType{
		Id:              "network.node.tagged",
		AttributeFields: []types.AttributeField{{Name: "serial", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}},
	})
	return ts
}

// The network's claim check within one message (D-179): it runs once for
// each valid reward not already paid, in message order, even one already
// ineligible for another reason, and the reasons come in the module's
// order, wallet hold, then pause, then the network's own. Released holds
// apply per recipient and date.
func TestClaimCheckInOneMessage(t *testing.T) {
	b, c := sample.AccAddress(), sample.AccAddress()
	nano := func(r, date string) leafSpec {
		return leafSpec{recipient: r, rewardType: "network.node.nano", amount: math.NewInt(7), attrs: []string{date}}
	}
	specs := []leafSpec{
		nano(b, "2026-10-21"), nano(b, "2026-10-21"), nano(b, "2026-10-31"), nano(c, "2026-10-21"),
		{recipient: c, rewardType: "network.node.tagged", amount: math.NewInt(3), attrs: []string{"7"}},
	}
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs, taggedTypes(t, "2026-11-14")...)
	h := useHoldCheck(lc)

	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(c, 4))
	require.NoError(t, err, "a required attribute, not held")
	require.Equal(t, math.NewInt(3), balance(lc.Fixture, c))
	require.Equal(t, map[string]string{"serial": "7"}, h.Seen[0].Attributes)

	h.Released[b+"/2026-10-21"] = true
	_, err = lc.claim(t, "2026-11-22T10:01:00Z", tr.claim(b, 1, 2))
	require.ErrorIs(t, err, types.ErrClaimIneligible, "b's 2026-10-31 hold is not released")
	_, err = lc.claim(t, "2026-11-22T10:02:00Z", tr.claim(b, 1, 3))
	require.ErrorIs(t, err, types.ErrClaimIneligible, "c's 2026-10-21 hold is not released")
	require.True(t, balance(lc.Fixture, b).IsZero())

	// One call per reward, in message order, the paid one left out.
	calls := h.Calls
	h.Seen = nil
	ctx := lc.tx(t, "2026-11-22T10:03:00Z")
	res, err := lc.ms.Claim(ctx, skipPaid(claimOf(b, tr.item(1), tr.item(4), tr.item(0))))
	require.NoError(t, err)
	require.Equal(t, calls+2, h.Calls)
	require.Len(t, h.Seen, 2)
	for _, r := range h.Seen {
		require.Equal(t, "network.node.nano", r.RewardType)
		require.Equal(t, b, r.Recipient.String())
		require.Equal(t, day(t, "2026-11-14"), r.Day)
	}
	require.Equal(t, []string{"2026-11-14/1:PAID", "2026-11-14/4:ALREADY_PAID claim.already_paid", "2026-11-14/0:PAID"}, outcomes(res))
	require.Equal(t, math.NewInt(14), res.PaidTotal.Amount)
	require.Len(t, eventsOf(ctx, types.EventTypeRewardClaimed), 2, "an event per paid reward only")
	require.Equal(t, math.NewInt(14), balance(lc.Fixture, b))

	// Every reason, in the order the network's check gives them: here its
	// wallet hold first (a network's own code, D-204).
	h.Extra = []string{reasonExtra}
	h.HeldWallets[b] = true
	calls = h.Calls
	res, err = lc.claim(t, "2026-11-22T10:04:00Z", skip(tr.claim(b, 2), reasonWallet, reasonExtra, reasonHeld))
	require.NoError(t, err)
	require.Equal(t, calls+1, h.Calls, "the check runs even for a reward already ineligible")
	require.Equal(t, []string{"2026-11-14/2:INELIGIBLE " + reasonWallet + "," + reasonExtra + "," + reasonHeld}, outcomes(res))
	require.True(t, res.PaidTotal.Amount.IsZero())

	// A paused date is not a reason: the message fails with
	// ErrDistributionPaused whatever skip names.
	s := lc.state(t)
	s.Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-14"), UpdatedBy: sample.AccAddress(), UpdatedHeight: 1, UpdatedTime: at(t, "2026-11-22T00:00:00Z")}
	require.NoError(t, lc.Keeper.DistributionTypes.Set(lc.Ctx, "network", s))
	_, err = lc.claim(t, "2026-11-22T10:05:00Z", skip(tr.claim(b, 2), reasonWallet, reasonExtra, reasonHeld))
	require.ErrorIs(t, err, types.ErrDistributionPaused)
}

// Claims read nothing of x/license: a chain without it pays a nano leaf the
// network's check passes, with or without a date.
func TestClaimWithoutLicenseModule(t *testing.T) {
	b := sample.AccAddress()
	specs := []leafSpec{
		{recipient: b, rewardType: "network.node.nano", amount: math.NewInt(7), attrs: []string{"2026-10-21"}},
		{recipient: b, rewardType: "network.node.nano", amount: math.NewInt(8), attrs: []string{""}},
	}
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs, heldTypes(t, "2026-11-14")...)
	lc.DropLicense()
	lc.ms = newMsgServer(lc.Fixture)
	reads := lc.License.Reads + lc.License.Walks + lc.License.TypeReads
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(b, 0, 1))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(15), balance(lc.Fixture, b))
	require.Equal(t, reads, lc.License.Reads+lc.License.Walks+lc.License.TypeReads)
}

// ClaimedRewards reads a date's chunks with one range, never chunk by chunk:
// with leaves 1 and 299 of 300 claimed, the two stored chunks are iterated
// once each and none is read by key. (ClaimStatus took 1 to 100 indexes;
// ClaimedRewards takes none, so that limit has no counterpart.)
func TestClaimedRewardsReadsChunksOnce(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(300, r, "network.node.lite", 1))
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 1, 299))
	require.NoError(t, err)
	var res *types.QueryClaimedRewardsResponse
	ops := tracedOps(t, lc.Fixture, func() { res = claimedRewards(t, lc.Fixture, "network", "2026-11-14") })
	require.Equal(t, []uint64{1, 299}, types.ClaimedIndexes(res.Bits, res.RewardCount))
	reads, iterated := chunkOps(ops)
	require.Zero(t, reads, "no chunk read by key")
	require.Equal(t, 2, iterated, "chunks 0 and 1, once each")
}

// Pruning reads no more than it deletes: with a budget of 2, network's
// queue has Nov 2 (2 chunks), Nov 3 and Nov 4 (1 each), staking's Nov 2
// (1). The block reads queue entries up to Nov 3 (one past Nov 2) and two
// chunks, deletes Nov 2's chunks, and reads no chunk of Nov 3, Nov 4 or
// staking.
func TestPruneClaimChunksReadsOnlyWhatItDeletes(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-01")
	f.SetConfig(func() types.Config {
		c := f.Config
		c.Pruning.MaxRecordsPerBlock = 2
		c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1
		return c
	}())
	ctx := f.Ctx.WithBlockHeight(10)
	bits := func() []byte { b := make([]byte, 32); b[0] = 1; return b }
	put := func(typ, date string, chunks ...uint64) {
		setClosedPaid(t, f, typ, day(t, date))
		for _, c := range chunks {
			require.NoError(t, f.Keeper.ClaimChunks.Set(ctx, collections.Join3(typ, day(t, date), c),
				types.ClaimChunk{DistributionType: typ, Day: day(t, date), Chunk: c, Bits: bits()}))
		}
		require.NoError(t, f.Keeper.ClaimChunksToPrune.Set(ctx, collections.Join(typ, day(t, date))))
	}
	put("network", "2026-11-02", 0, 1)
	put("network", "2026-11-03", 0)
	put("network", "2026-11-04", 0)
	put("staking", "2026-11-02", 0)
	var states []types.DistributionType
	require.NoError(t, f.Keeper.DistributionTypes.Walk(ctx, nil, func(_ string, s types.DistributionType) (bool, error) {
		states = append(states, s)
		return false, nil
	}))
	ops := prefixOps(t, f, func() { require.NoError(t, keeper.PruneForTest(ctx, f.Keeper, states)) })
	require.Equal(t, [2]int{2, 2}, ops["chunks"], "Nov 2's two chunks read and deleted, nothing more read")
	require.Equal(t, [2]int{1, 1}, ops["ClaimChunksToPrune"], "only network's first entry read, once the budget is used up, and removed")

}

// A block whose budget ends inside a date leaves that date queued and its
// type's state unwritten.
func TestPruneClaimChunksPartDateWritesNoState(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-01")
	f.SetConfig(func() types.Config {
		c := f.Config
		c.Pruning.MaxRecordsPerBlock = 1
		c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1
		return c
	}())
	ctx := f.Ctx.WithBlockHeight(10)
	setClosedPaid(t, f, "network", day(t, "2026-11-02"))
	for _, c := range []uint64{0, 1} {
		b := make([]byte, 32)
		b[0] = 1
		require.NoError(t, f.Keeper.ClaimChunks.Set(ctx, collections.Join3("network", day(t, "2026-11-02"), c),
			types.ClaimChunk{DistributionType: "network", Day: day(t, "2026-11-02"), Chunk: c, Bits: b}))
	}
	require.NoError(t, f.Keeper.ClaimChunksToPrune.Set(ctx, collections.Join("network", day(t, "2026-11-02"))))
	var states []types.DistributionType
	require.NoError(t, f.Keeper.DistributionTypes.Walk(ctx, nil, func(_ string, s types.DistributionType) (bool, error) {
		states = append(states, s)
		return false, nil
	}))
	ops := prefixOps(t, f, func() { require.NoError(t, keeper.PruneForTest(ctx, f.Keeper, states)) })
	require.Equal(t, 1, ops["chunks"][1], "one chunk deleted")
	require.Zero(t, ops["type states"][1], "no state written")
	require.Zero(t, ops["ClaimChunksToPrune"][1], "the date stays queued")
}

// setClosedPaid writes a CLOSED distribution of typ on day with its one
// reward paid, and its claims record: one whose claim chunks may be pruned.
func setClosedPaid(t *testing.T, f *keepertest.Fixture, typ string, day uint32) {
	t.Helper()
	setDistribution(t, f, types.Distribution{
		DistributionType: typ, Day: day, Status: types.StatusClosed, Round: 1,
		FinalizedHeight: 3, ClosedHeight: 4,
		Summary: &types.DistributionSummary{RewardCount: 1, RewardTotal: math.NewInt(9)},
	})
	require.NoError(t, f.Keeper.DistributionClaims.Set(f.Ctx, collections.Join(typ, day),
		types.DistributionClaims{DistributionType: typ, Day: day, ClaimedRewardCount: 1, ClaimedRewardTotal: math.NewInt(9)}))
}
