package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The sender's choice (D-180), for every pair of skip flags over messages
// with an already paid item, an ineligible item, both, or neither. An
// ineligible item decides the error over an already paid one. A failed
// message writes, mints, sends and emits nothing. Items are rulesChain's:
// Nov 15's leaf 11 is paid, leaf 0 is not; Nov 16's leaf 1 is held by the
// network's check.
func TestClaimSkipFlagsMatrix(t *testing.T) {
	const (
		paid       = "paid"
		ineligible = "ineligible"
		payable    = "payable"
	)
	type want struct {
		err      error
		outcomes []string
	}
	cases := []struct {
		name  string
		items []string
		flags map[[2]bool]want
	}{
		{"paid and payable", []string{paid, payable}, map[[2]bool]want{
			{false, false}: {err: types.ErrRewardsAlreadyPaid},
			{false, true}:  {err: types.ErrRewardsAlreadyPaid},
			{true, false}:  {outcomes: []string{"2026-11-15/11:ALREADY_PAID", "2026-11-15/0:PAID"}},
			{true, true}:   {outcomes: []string{"2026-11-15/11:ALREADY_PAID", "2026-11-15/0:PAID"}},
		}},
		{"ineligible and payable", []string{ineligible, payable}, map[[2]bool]want{
			{false, false}: {err: types.ErrRewardsIneligible},
			{true, false}:  {err: types.ErrRewardsIneligible},
			{false, true}:  {outcomes: []string{"2026-11-16/1:INELIGIBLE " + reasonHeld, "2026-11-15/0:PAID"}},
			{true, true}:   {outcomes: []string{"2026-11-16/1:INELIGIBLE " + reasonHeld, "2026-11-15/0:PAID"}},
		}},
		{"paid, payable and ineligible", []string{paid, payable, ineligible}, map[[2]bool]want{
			{false, false}: {err: types.ErrRewardsIneligible},
			{true, false}:  {err: types.ErrRewardsIneligible},
			{false, true}:  {err: types.ErrRewardsAlreadyPaid},
			{true, true}: {outcomes: []string{"2026-11-15/11:ALREADY_PAID", "2026-11-15/0:PAID",
				"2026-11-16/1:INELIGIBLE " + reasonHeld}},
		}},
		{"payable only", []string{payable}, map[[2]bool]want{
			{false, false}: {outcomes: []string{"2026-11-15/0:PAID"}},
			{true, true}:   {outcomes: []string{"2026-11-15/0:PAID"}},
		}},
	}
	for _, c := range cases {
		for flags, w := range c.flags {
			rc := newRulesChain(t)
			byKind := map[string]types.ClaimItem{paid: rc.tr15.item(11), payable: rc.tr15.item(0), ineligible: rc.tr16.item(1)}
			m := &types.MsgClaim{Claimer: sample.AccAddress(), SkipAlreadyPaid: flags[0], SkipIneligible: flags[1]}
			for _, k := range c.items {
				m.Items = append(m.Items, byKind[k])
			}
			name := c.name + map[[2]bool]string{{false, false}: "", {true, false}: ", skip paid", {false, true}: ", skip ineligible", {true, true}: ", skip both"}[flags]
			minted, sends := rc.Bank.Minted, rc.Bank.Sends
			ctx := rc.tx(t, "2026-11-25T01:00:00Z")
			var res *types.MsgClaimResponse
			var err error
			writes := storeOps(t, rc.Fixture, func() { res, err = rc.ms.Claim(ctx, m) })
			if w.err != nil {
				require.ErrorIs(t, err, w.err, name)
				require.Empty(t, writes, name)
				require.Equal(t, minted, rc.Bank.Minted, name)
				require.Equal(t, sends, rc.Bank.Sends, name)
				require.Empty(t, ctx.EventManager().Events(), name)
				continue
			}
			require.NoError(t, err, name)
			require.Equal(t, w.outcomes, outcomes(res), name)
			require.Equal(t, sdk.NewCoin(rc.Config.RewardDenom, math.NewInt(1000)), res.AmountPaid, name)
			require.Len(t, eventsOf(ctx, types.EventTypeRewardClaimed), 1, name)
		}
	}
}

// Everything skipped: the message succeeds, pays nothing, writes nothing,
// leaves minted_total as it was and emits no event. The check is called
// for the ineligible item, not for the paid one, and its write is not kept.
func TestClaimEverythingSkipped(t *testing.T) {
	rc := newRulesChain(t)
	totals, err := rc.Keeper.GetModuleTotals(rc.Ctx)
	require.NoError(t, err)
	minted, sends, calls := rc.Bank.Minted, rc.Bank.Sends, rc.hold.Calls
	ctx := rc.tx(t, "2026-11-25T01:00:00Z")
	var res *types.MsgClaimResponse
	writes := storeOps(t, rc.Fixture, func() {
		res, err = rc.ms.Claim(ctx, skipIneligible(skipPaid(claimOf(sample.AccAddress(), rc.tr15.item(11), rc.tr16.item(1)))))
	})
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-15/11:ALREADY_PAID", "2026-11-16/1:INELIGIBLE " + reasonHeld}, outcomes(res))
	require.True(t, res.AmountPaid.Amount.IsZero())
	require.Equal(t, rc.Config.RewardDenom, res.AmountPaid.Denom)
	require.Empty(t, writes)
	require.Empty(t, ctx.EventManager().Events())
	require.Equal(t, minted, rc.Bank.Minted)
	require.Equal(t, sends, rc.Bank.Sends)
	after, err := rc.Keeper.GetModuleTotals(rc.Ctx)
	require.NoError(t, err)
	require.Equal(t, totals.MintedTotal, after.MintedTotal)
	require.Equal(t, calls+1, rc.hold.Calls, "called for the ineligible item only")
	require.Nil(t, rc.KVStore(rc.Ctx).Get(holdCheckKey), "the check's write is not kept")

	// Each result names the reward in full.
	r := res.Results[1]
	require.Equal(t, types.RewardClaimResult{
		DistributionType: "network", Day: "2026-11-16", Index: 1, Recipient: rc.recipients[1],
		RewardType: "network.node.nano", Amount: math.NewInt(6000), Result: types.ClaimResult_CLAIM_RESULT_INELIGIBLE,
		Reasons: []string{reasonHeld},
	}, r)
}

// The network's check is not called for an invalid item (the message fails
// first) and an error from it fails the message whatever the flags.
func TestClaimCheckCallsAndErrors(t *testing.T) {
	rc := newRulesChain(t)
	calls := rc.hold.Calls
	bad := rc.tr16.item(1)
	bad.Amount = bad.Amount.AddRaw(1)
	_, err := rc.claim(t, "2026-11-25T01:00:00Z", skipIneligible(skipPaid(claimOf(sample.AccAddress(), rc.tr15.item(0), bad))))
	require.ErrorIs(t, err, types.ErrInvalidProof)
	require.Equal(t, calls, rc.hold.Calls, "no call: validity fails first")

	rc.hold.Err = errClaimCheck
	ctx := rc.tx(t, "2026-11-25T02:00:00Z")
	writes := storeOps(t, rc.Fixture, func() {
		_, err = rc.ms.Claim(ctx, skipIneligible(skipPaid(claimOf(sample.AccAddress(), rc.tr15.item(0)))))
	})
	require.ErrorIs(t, err, errClaimCheck)
	require.ErrorContains(t, err, "the network's claim check failed")
	require.Empty(t, writes)
	require.Empty(t, ctx.EventManager().Events())
	rc.hold.Err = nil
}

// A mixed batch over two distributions and three recipients, with a held
// wallet and the network's hold: the paid items' bits, leaves_claimed,
// amount_claimed, minted_total and balances are exact, the skipped items
// change nothing, and the last leaf closes its date once paid.
func TestClaimMixedBatchExact(t *testing.T) {
	rc := newRulesChain(t)
	r0, r1, r2 := rc.recipients[0], rc.recipients[1], rc.recipients[2]
	// recipients[2] is held: Nov 15's leaves 2, 5 and 8 are ineligible.
	require.NoError(t, rc.Keeper.WalletHolds.Set(rc.Ctx, sdk.MustAccAddressFromBech32(r2),
		types.WalletHold{Wallet: r2, HeldBy: rc.Authority, Height: 1, Time: at(t, "2026-11-25T00:00:00Z")}))
	minted0 := mintedTotal(t, rc.Fixture)
	d15, d16 := rc.dist(t, "2026-11-15"), rc.dist(t, "2026-11-16")

	m := skipIneligible(skipPaid(claimOf(sample.AccAddress(),
		rc.tr16.item(2), rc.tr15.item(2), rc.tr15.item(11), rc.tr15.item(0), rc.tr16.item(1), rc.tr15.item(1), rc.tr16.item(0), rc.tr15.item(3))))
	ctx := rc.tx(t, "2026-11-25T01:00:00Z")
	res, err := rc.ms.Claim(ctx, m)
	require.NoError(t, err)
	require.Equal(t, []string{
		"2026-11-16/2:PAID", "2026-11-15/2:INELIGIBLE " + types.ReasonWalletHold, "2026-11-15/11:ALREADY_PAID",
		"2026-11-15/0:PAID", "2026-11-16/1:INELIGIBLE " + reasonHeld, "2026-11-15/1:PAID", "2026-11-16/0:PAID",
		"2026-11-15/3:PAID",
	}, outcomes(res))
	paid15 := math.NewInt(1000 + 1001 + 1003)
	paid16 := math.NewInt(7000 + 5000)
	require.Equal(t, paid15.Add(paid16), res.AmountPaid.Amount)
	require.Len(t, eventsOf(ctx, types.EventTypeRewardClaimed), 5)

	require.Equal(t, []bool{true, true, false, true, false, false, false, false, false, false, false, true},
		claimStatus(t, rc.liveChain, "2026-11-15", 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11))
	require.Equal(t, []bool{true, false, true}, claimStatus(t, rc.liveChain, "2026-11-16", 0, 1, 2))
	a15, a16 := rc.dist(t, "2026-11-15"), rc.dist(t, "2026-11-16")
	require.Equal(t, d15.LeavesClaimed+3, a15.LeavesClaimed)
	require.Equal(t, d15.AmountClaimed.Add(paid15), a15.AmountClaimed)
	require.Equal(t, d16.LeavesClaimed+2, a16.LeavesClaimed)
	require.Equal(t, d16.AmountClaimed.Add(paid16), a16.AmountClaimed)
	require.Equal(t, types.StatusFinalized, a16.Status, "leaf 1 is unpaid")
	require.Equal(t, minted0.Add(paid15).Add(paid16), mintedTotal(t, rc.Fixture))
	require.Equal(t, math.NewInt(1000+1003+5000), balance(rc.Fixture, r0))
	require.Equal(t, math.NewInt(1001), balance(rc.Fixture, r1))
	require.Equal(t, math.NewInt(1011), balance(rc.Fixture, r2), "leaf 11, paid before the hold")
	require.Equal(t, math.NewInt(7000), balance(rc.Fixture, rc.blocked))

	// The hold released, the same message pays leaf 1 and closes Nov 16.
	rc.hold.Released[r1+"/2026-10-21"] = true
	res, err = rc.claim(t, "2026-11-25T02:00:00Z", m)
	require.NoError(t, err)
	require.Equal(t, []string{
		"2026-11-16/2:ALREADY_PAID", "2026-11-15/2:INELIGIBLE " + types.ReasonWalletHold, "2026-11-15/11:ALREADY_PAID",
		"2026-11-15/0:ALREADY_PAID", "2026-11-16/1:PAID", "2026-11-15/1:ALREADY_PAID", "2026-11-16/0:ALREADY_PAID",
		"2026-11-15/3:ALREADY_PAID",
	}, outcomes(res))
	require.Equal(t, types.StatusClosed, rc.dist(t, "2026-11-16").Status)
	require.Equal(t, math.NewInt(1001+6000), balance(rc.Fixture, r1))
	rc.roundTrip(t)
}

// The totals checks count only the items being paid: a batch whose skipped
// items would exceed the supply cap succeeds, and one whose paid items
// exceed it fails.
func TestClaimTotalsCountPaidOnly(t *testing.T) {
	rc := newRulesChain(t)
	es, err := rc.Keeper.GetEmissionSettings(rc.Ctx)
	require.NoError(t, err)
	capped := es
	c := mintedTotal(t, rc.Fixture).AddRaw(5000)
	capped.SupplyCap = &c
	require.NoError(t, rc.Keeper.EmissionSettings.Set(rc.Ctx, capped))

	// 5,000 paid and 6,000 skipped: within the cap.
	res, err := rc.claim(t, "2026-11-25T01:00:00Z", skipIneligible(claimOf(sample.AccAddress(), rc.tr16.item(0), rc.tr16.item(1))))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(5000), res.AmountPaid.Amount)
	// The hold released, the 6,000 is paid: over the cap.
	rc.hold.Released[rc.recipients[1]+"/2026-10-21"] = true
	_, err = rc.claim(t, "2026-11-25T02:00:00Z", skipPaid(claimOf(sample.AccAddress(), rc.tr16.item(0), rc.tr16.item(1))))
	require.ErrorIs(t, err, types.ErrSupplyCapExceeded)
}

// Error text: how many rewards stopped the message, then the first ten in
// message order with their type, date, index and reasons.
func TestClaimErrorText(t *testing.T) {
	rc := newRulesChain(t)
	r2 := rc.recipients[2]
	require.NoError(t, rc.Keeper.WalletHolds.Set(rc.Ctx, sdk.MustAccAddressFromBech32(r2),
		types.WalletHold{Wallet: r2, HeldBy: rc.Authority, Height: 1, Time: at(t, "2026-11-25T00:00:00Z")}))
	_, err := rc.claim(t, "2026-11-25T01:00:00Z", claimOf(sample.AccAddress(), rc.tr16.item(1), rc.tr15.item(2), rc.tr15.item(0)))
	require.ErrorIs(t, err, types.ErrRewardsIneligible)
	require.Equal(t, "2 of the message's rewards cannot be paid now: network 2026-11-16 index 1 ("+reasonHeld+
		"); network 2026-11-15 index 2 ("+types.ReasonWalletHold+"): rewards ineligible", err.Error())

	// Twelve already paid: ten named, then how many more.
	var items []types.ClaimItem
	for i := 0; i < 11; i++ {
		items = append(items, rc.tr15.item(i))
	}
	require.NoError(t, rc.Keeper.WalletHolds.Remove(rc.Ctx, sdk.MustAccAddressFromBech32(r2)))
	_, err = rc.claim(t, "2026-11-25T02:00:00Z", claimOf(sample.AccAddress(), items...))
	require.NoError(t, err)
	items = append(items, rc.tr15.item(11), rc.tr16.item(0))
	_, err = rc.claim(t, "2026-11-25T03:00:00Z", claimOf(sample.AccAddress(), items...))
	require.ErrorIs(t, err, types.ErrRewardsAlreadyPaid)
	require.Equal(t, "12 of the message's rewards already paid: network 2026-11-15 index 0; network 2026-11-15 index 1; "+
		"network 2026-11-15 index 2; network 2026-11-15 index 3; network 2026-11-15 index 4; network 2026-11-15 index 5; "+
		"network 2026-11-15 index 6; network 2026-11-15 index 7; network 2026-11-15 index 8; network 2026-11-15 index 9; "+
		"and 2 more: rewards already paid", err.Error())
}

// optionalTypes are heldTypes with network.node.counted, whose one field,
// n, is an optional uint.
func optionalTypes(t testing.TB, start string) []keepertest.Type {
	ts := heldTypes(t, start)
	ts[0].RewardTypes = append(ts[0].RewardTypes, types.RewardType{
		Id:              "network.node.counted",
		AttributeFields: []types.AttributeField{{Name: "n", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT, Optional: true}},
	})
	return ts
}

// Optional attributes (D-184, D-185, D-186): a leaf with no value and one
// with 0 are different leaves, so neither can be claimed with the other's
// text; a required attribute sent as "" is invalid, and so is every text
// that is not its kind's one form.
func TestClaimOptionalAttributes(t *testing.T) {
	r := sample.AccAddress()
	specs := []leafSpec{
		{recipient: r, rewardType: "network.node.counted", amount: math.NewInt(3), attrs: []string{""}},
		{recipient: r, rewardType: "network.node.counted", amount: math.NewInt(3), attrs: []string{"0"}},
		{recipient: r, rewardType: "network.node.tagged", amount: math.NewInt(4), attrs: []string{"7"}},
		{recipient: r, rewardType: "network.node.nano", amount: math.NewInt(5), attrs: []string{"2026-10-21"}},
	}
	ts := optionalTypes(t, "2026-11-14")
	ts[0].RewardTypes = append(ts[0].RewardTypes, types.RewardType{
		Id:              "network.node.tagged",
		AttributeFields: []types.AttributeField{{Name: "serial", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}},
	})
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs, ts...)
	h := useHoldCheck(lc)
	h.Released[r+"/2026-10-21"] = true

	with := func(i int, attrs ...string) types.ClaimItem {
		it := tr.item(i)
		it.Attributes = attrs
		return it
	}
	attrs := types.ErrInvalidAttributes
	invalid := map[string]struct {
		item types.ClaimItem
		want error
	}{
		"no value proven, 0 sent":         {with(0, "0"), types.ErrInvalidProof},
		"0 proven, no value sent":         {with(1, ""), types.ErrInvalidProof},
		"required sent as no value":       {with(2, ""), attrs},
		"uint with a leading zero":        {with(2, "07"), attrs},
		"uint with a sign":                {with(2, "+7"), attrs},
		"uint with spaces":                {with(2, " 7"), attrs},
		"uint in hex":                     {with(2, "0x7"), attrs},
		"uint over 2^256-1":               {with(2, "115792089237316195423570985008687907853269984665640564039457584007913129639936"), attrs},
		"date with a time":                {with(3, "2026-10-21T00:00:00Z"), attrs},
		"date not a calendar date":        {with(3, "2026-02-30"), attrs},
		"date without padding":            {with(3, "2026-1-21"), attrs},
		"too few attributes":              {with(3), attrs},
		"too many attributes":             {with(3, "2026-10-21", ""), attrs},
		"an optional field's value wrong": {with(0, "x"), attrs},
	}
	for name, c := range invalid {
		_, err := lc.claim(t, "2026-11-22T10:00:00Z", claimOf(r, c.item))
		require.ErrorIs(t, err, c.want, name)
	}
	require.True(t, balance(lc.Fixture, r).IsZero())

	res, err := lc.claim(t, "2026-11-22T11:00:00Z", tr.claim(r, 0, 1, 2, 3))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(15), res.AmountPaid.Amount)
	require.Empty(t, h.Seen[len(h.Seen)-4].Attributes, "no value: left out of the map")
	require.Equal(t, map[string]string{"n": "0"}, h.Seen[len(h.Seen)-3].Attributes)
}
