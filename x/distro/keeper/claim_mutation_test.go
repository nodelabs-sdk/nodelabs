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

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Tests added after the stage 6 part 1 mutation pass, one for each
// surviving mutation that was a real gap.

// rawReads runs fn with the store traced and counts every get, per store
// prefix byte, repeats included (prefixOps counts distinct keys).
func rawReads(t testing.TB, f *keepertest.Fixture, fn func()) map[byte]int {
	t.Helper()
	var trace bytes.Buffer
	f.Store.SetTracer(&trace)
	fn()
	f.Store.SetTracer(nil)
	out := map[byte]int{}
	dec := json.NewDecoder(&trace)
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

// One message closes two dates of one type: the type's state is read once
// and written once, with closed_days_to_prune raised by 2; the algorithm
// version is read once. Events come in message order, name the claimer,
// and each distribution_closed carries its leaves_claimed; the response is
// the message's own total, not the module's minted total.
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
	before := lc.state(t).ClosedDaysToPrune

	_, err := lc.claim(t, "2026-11-25T10:00:00Z", t15.claim(a, 0))
	require.NoError(t, err)

	// Out of sorted order on purpose.
	m := claimOf(service, t16.item(1), t15.item(1), t16.item(0))
	ctx := lc.tx(t, "2026-11-25T11:00:00Z")
	var res *types.MsgClaimResponse
	var ops map[string][2]int
	ops = prefixOps(t, lc.Fixture, func() { res, err = lc.ms.Claim(ctx, m) })
	require.NoError(t, err)
	require.Equal(t, math.NewInt(90), res.AmountPaid.Amount, "the message's total")
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-15").Status)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-16").Status)
	require.Equal(t, before+2, lc.state(t).ClosedDaysToPrune)
	require.Equal(t, 1, ops["type states"][1], "the type state written once")
	ev := eventsOf(ctx, types.EventTypeRewardClaimed)
	require.Len(t, ev, 3)
	for i, want := range []struct{ date, index string }{{"2026-11-16", "1"}, {"2026-11-15", "1"}, {"2026-11-16", "0"}} {
		require.Equal(t, want.date, attr(t, ev[i], types.AttributeKeyDay), i)
		require.Equal(t, want.index, attr(t, ev[i], types.AttributeKeyIndex), i)
		require.Equal(t, service, attr(t, ev[i], types.AttributeKeyClaimer), i)
	}
	closed := eventsOf(ctx, types.EventTypeDistributionClosed)
	require.Len(t, closed, 2)
	for _, e := range closed {
		require.Equal(t, "2", attr(t, e, types.AttributeKeyLeavesClaimed))
	}
	lc.roundTrip(t)
}

// Every get a claim of two dates makes, repeats included: the type state
// once, and no algorithm version, since a claim builds its leaves in the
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
	require.Equal(t, 1, raw[types.DistributionTypeStatesPrefix[0]], "type state")
	require.Zero(t, raw[types.AlgorithmVersionsPrefix[0]], "no algorithm version")
	require.Equal(t, 2, raw[types.DistributionsPrefix[0]], "one get per distribution")
}

// The supply cap: emitted_before + minted_total may reach the cap but not
// pass it; with no cap, minted_total may not pass 2^256 - 1.
func TestClaimMintBounds(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	es, err := lc.Keeper.GetEmissionSettings(lc.Ctx)
	require.NoError(t, err)
	setCap := func(emittedBefore int64, capv math.Int) {
		e := es
		e.EmittedBefore = math.NewInt(emittedBefore)
		e.SupplyCap = &capv
		require.NoError(t, lc.Keeper.EmissionSettings.Set(lc.Ctx, e))
	}
	minted := mintedTotal(t, lc.Fixture)
	// Exactly at the cap: accepted.
	setCap(1000, minted.AddRaw(1000+5))
	_, err = lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0))
	require.NoError(t, err)
	// One over: refused.
	minted = mintedTotal(t, lc.Fixture)
	setCap(1000, minted.AddRaw(1000+5-1))
	_, err = lc.claim(t, "2026-11-22T10:01:00Z", tr.claim(r, 1))
	require.ErrorIs(t, err, types.ErrSupplyCapExceeded)
	// No cap, minted_total at 2^256 - 1: refused.
	e := es
	e.SupplyCap = nil
	require.NoError(t, lc.Keeper.EmissionSettings.Set(lc.Ctx, e))
	mt, err := lc.Keeper.GetModuleTotals(lc.Ctx)
	require.NoError(t, err)
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	mt.MintedTotal = math.NewIntFromBigInt(max)
	require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, mt))
	_, err = lc.claim(t, "2026-11-22T10:02:00Z", tr.claim(r, 1))
	require.ErrorIs(t, err, types.ErrSupplyCapExceeded)
	require.ErrorContains(t, err, "2^256")
}

// The mint checks at each claim (D-166, D-164) take their limits exactly:
// minted_total may reach the finalized total, the schedule's emission
// since the first type's start date, and, with supply.check on, the supply
// may reach supply.base plus the schedule's total; one base unit more is
// refused, with nothing paid or written.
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
	upTo, err := lc.Rules.ScheduledEmissionThrough(lc.Ctx, through)
	require.NoError(t, err)
	before, err := lc.Rules.ScheduledEmissionThrough(lc.Ctx, start-1)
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

	// The supply, with supply.check on and supply.base 7: coins held
	// elsewhere bring the supply to just below the limit.
	lc.setConfig(func(c *types.Config) { c.Supply = types.SupplyConfig{Check: true, Base: math.NewInt(7)} })
	setSupply := func(total math.Int) {
		lc.Bank.ExtraSupply = nil
		held := lc.Bank.GetSupply(lc.Ctx, lc.Config.RewardDenom).Amount
		lc.Bank.ExtraSupply = sdk.NewCoins(sdk.NewCoin(lc.Config.RewardDenom, total.Sub(held)))
	}
	setSupply(upTo.AddRaw(7 - 4))
	refused(t, 2, types.ErrSupplyExceedsSchedule)
	setSupply(upTo.AddRaw(7 - 5))
	_, err = lc.claim(t, when, tr.claim(r, 2))
	require.NoError(t, err, "exactly at supply.base plus the schedule")
	lc.setConfig(func(c *types.Config) { c.Supply = types.SupplyConfig{Base: math.ZeroInt()} })
}

// Stored records the module never writes but the claim still checks: an
// amount_claimed that leaves less of the summary total than the leaf, an
// approved summary stating a tree format version this build does not
// support, and a claim chunk that does not
// match its key or is not 32 bytes. Each fails the claim; the claim pays
// once the record is put back.
func TestClaimStoredRecordFaults(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(2, r, "network.node.lite", 5))
	d := lc.dist(t, "2026-11-14")
	key := collections.Join3("network", d.Day, uint64(0))

	low := d
	low.AmountClaimed = d.Summary.RewardTotal.SubRaw(4)
	setDistribution(t, lc.Fixture, low)
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0))
	require.ErrorIs(t, err, types.ErrClaimExceedsTotal)
	setDistribution(t, lc.Fixture, d)

	for _, v := range []uint32{0, 99} {
		bad := d
		bad.Summary.TreeFormatVersion = v
		setDistribution(t, lc.Fixture, bad)
		_, err = lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0))
		require.ErrorIs(t, err, types.ErrUnsupportedFormatVersion, "version %d", v)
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

// A message paying one recipient and giving another a 0 leaf mints once
// and sends once: no transfer of nothing. A message of only 0 leaves reads
// no emission settings and writes no module totals.
func TestClaimZeroLeafSendsNothing(t *testing.T) {
	a, b := sample.AccAddress(), sample.AccAddress()
	specs := []leafSpec{
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(5)},
		{recipient: b, rewardType: "network.node.lite", amount: math.ZeroInt()},
		{recipient: b, rewardType: "network.node.lite", amount: math.ZeroInt()},
	}
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs)
	mints, sends := lc.Bank.MintCalls, lc.Bank.Sends
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(a, 0, 1))
	require.NoError(t, err)
	require.Equal(t, mints+1, lc.Bank.MintCalls)
	require.Equal(t, sends+1, lc.Bank.Sends, "only a is sent anything")

	ctx := lc.tx(t, "2026-11-22T10:01:00Z")
	ops := prefixOps(t, lc.Fixture, func() { _, err = lc.ms.Claim(ctx, tr.claim(a, 2)) })
	require.NoError(t, err)
	_, read := ops["emission settings"]
	require.False(t, read, "no mint, so no supply cap to check: %v", ops)
	require.Zero(t, ops["module totals"][1], "minted_total unchanged, not written")
	require.Equal(t, mints+1, lc.Bank.MintCalls)
}

// taggedTypes are heldTypes with network.node.tagged: a reward type with a
// required attribute that the network's check does not hold.
func taggedTypes(t testing.TB, start string) []keepertest.Type {
	ts := heldTypes(t, start)
	ts[0].RewardTypes = append(ts[0].RewardTypes, types.RewardType{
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
	require.ErrorIs(t, err, types.ErrRewardsIneligible, "b's 2026-10-31 hold is not released")
	_, err = lc.claim(t, "2026-11-22T10:02:00Z", tr.claim(b, 1, 3))
	require.ErrorIs(t, err, types.ErrRewardsIneligible, "c's 2026-10-21 hold is not released")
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
	require.Equal(t, []string{"2026-11-14/1:PAID", "2026-11-14/4:ALREADY_PAID", "2026-11-14/0:PAID"}, outcomes(res))
	require.Equal(t, math.NewInt(14), res.AmountPaid.Amount)
	require.Len(t, eventsOf(ctx, types.EventTypeRewardClaimed), 2, "an event per paid reward only")
	require.Equal(t, math.NewInt(14), balance(lc.Fixture, b))

	// Every reason, in order: the wallet hold, the pause, the network's.
	h.Extra = []string{"example.claim.extra"}
	require.NoError(t, lc.Keeper.WalletHolds.Set(lc.Ctx, sdk.MustAccAddressFromBech32(b),
		types.WalletHold{Wallet: b, HeldBy: lc.Authority, Height: 1, Time: at(t, "2026-11-22T00:00:00Z")}))
	s := lc.state(t)
	s.Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-14"), UpdatedBy: sample.AccAddress(), UpdatedHeight: 1, UpdatedTime: at(t, "2026-11-22T00:00:00Z")}
	require.NoError(t, lc.Keeper.DistributionTypeStates.Set(lc.Ctx, "network", s))
	calls = h.Calls
	res, err = lc.claim(t, "2026-11-22T10:04:00Z", skipIneligible(tr.claim(b, 2)))
	require.NoError(t, err)
	require.Equal(t, calls+1, h.Calls, "the check runs even for a reward already ineligible")
	require.Equal(t, []string{"2026-11-14/2:INELIGIBLE " + types.ReasonWalletHold + "," + types.ReasonDatePaused + ",example.claim.extra," + reasonHeld}, outcomes(res))
	require.True(t, res.AmountPaid.Amount.IsZero())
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
	lc.ms = keeper.NewMsgServerImpl(lc.Keeper)
	reads := lc.License.Reads + lc.License.Walks + lc.License.TypeReads
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(b, 0, 1))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(15), balance(lc.Fixture, b))
	require.Equal(t, reads, lc.License.Reads+lc.License.Walks+lc.License.TypeReads)
}

// ClaimStatus takes exactly MaxClaimStatusIndexes indexes, and reads each
// chunk it needs once, however many indexes fall in it.
func TestClaimStatusLimitsAndReads(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(300, r, "network.node.lite", 1))
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 1, 299))
	require.NoError(t, err)
	idx := make([]uint64, types.MaxClaimStatusIndexes)
	for i := range idx {
		idx[i] = uint64(i)
	}
	q := queryServer(lc.Fixture)
	res, err := q.ClaimStatus(lc.Ctx, &types.QueryClaimStatusRequest{DistributionType: "network", Day: "2026-11-14", Indexes: idx})
	require.NoError(t, err)
	require.Len(t, res.Claims, types.MaxClaimStatusIndexes)
	require.True(t, res.Claims[1].Claimed)
	require.False(t, res.Claims[2].Claimed)
	raw := rawReads(t, lc.Fixture, func() {
		_, err = q.ClaimStatus(lc.Ctx, &types.QueryClaimStatusRequest{DistributionType: "network", Day: "2026-11-14", Indexes: []uint64{0, 1, 2, 299, 298}})
	})
	require.NoError(t, err)
	require.Equal(t, 2, raw[types.ClaimChunksPrefix[0]], "chunks 0 and 1, once each")
}

// Pruning reads no more than it deletes: with a budget of 2, network's
// queue has Nov 2 (2 chunks), Nov 3 and Nov 4 (1 each), staking's Nov 2
// (1). The block reads two queue entries and two chunks, deletes Nov 2's
// chunks, and reads nothing of Nov 3, Nov 4 or staking.
func TestPruneClaimChunksReadsOnlyWhatItDeletes(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-01")
	f.SetConfig(func() types.Config { c := f.Config; c.Performance.MaxPrunePerBlock = 2; return c }())
	ctx := f.Ctx
	bits := func() []byte { b := make([]byte, 32); b[0] = 1; return b }
	put := func(typ, date string, chunks ...uint64) {
		for _, c := range chunks {
			require.NoError(t, f.Keeper.ClaimChunks.Set(ctx, collections.Join3(typ, day(t, date), c),
				types.ClaimChunk{DistributionType: typ, Day: day(t, date), Chunk: c, Bits: bits()}))
		}
		require.NoError(t, f.Keeper.ClosedDaysToPrune.Set(ctx, collections.Join(typ, day(t, date))))
	}
	put("network", "2026-11-02", 0, 1)
	put("network", "2026-11-03", 0)
	put("network", "2026-11-04", 0)
	put("staking", "2026-11-02", 0)
	var states []types.DistributionTypeState
	require.NoError(t, f.Keeper.DistributionTypeStates.Walk(ctx, nil, func(_ string, s types.DistributionTypeState) (bool, error) {
		s.ClosedDaysToPrune = map[string]uint32{"network": 3, "staking": 1}[s.DistributionType]
		require.NoError(t, f.Keeper.DistributionTypeStates.Set(ctx, s.DistributionType, s))
		states = append(states, s)
		return false, nil
	}))
	ops := prefixOps(t, f, func() { require.NoError(t, keeper.PruneVotesForTest(ctx, f.Keeper, states)) })
	require.Equal(t, [2]int{2, 2}, ops["chunks"], "Nov 2's two chunks read and deleted, nothing more read")
	require.Equal(t, [2]int{2, 1}, ops["prune queue"], "network's first two entries read, Nov 2's removed")
}

// A block whose budget ends inside a date leaves that date queued and its
// type's state unwritten: nothing about the state changed.
func TestPruneClaimChunksPartDateWritesNoState(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-01")
	f.SetConfig(func() types.Config { c := f.Config; c.Performance.MaxPrunePerBlock = 1; return c }())
	ctx := f.Ctx
	for _, c := range []uint64{0, 1} {
		b := make([]byte, 32)
		b[0] = 1
		require.NoError(t, f.Keeper.ClaimChunks.Set(ctx, collections.Join3("network", day(t, "2026-11-02"), c),
			types.ClaimChunk{DistributionType: "network", Day: day(t, "2026-11-02"), Chunk: c, Bits: b}))
	}
	require.NoError(t, f.Keeper.ClosedDaysToPrune.Set(ctx, collections.Join("network", day(t, "2026-11-02"))))
	s, err := f.Keeper.DistributionTypeStates.Get(ctx, "network")
	require.NoError(t, err)
	s.ClosedDaysToPrune = 1
	require.NoError(t, f.Keeper.DistributionTypeStates.Set(ctx, "network", s))
	var states []types.DistributionTypeState
	require.NoError(t, f.Keeper.DistributionTypeStates.Walk(ctx, nil, func(_ string, s types.DistributionTypeState) (bool, error) {
		states = append(states, s)
		return false, nil
	}))
	ops := prefixOps(t, f, func() { require.NoError(t, keeper.PruneVotesForTest(ctx, f.Keeper, states)) })
	require.Equal(t, 1, ops["chunks"][1], "one chunk deleted")
	require.Zero(t, ops["type states"][1], "no state written")
	require.Zero(t, ops["prune queue"][1], "the date stays queued")
}
