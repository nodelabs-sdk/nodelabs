package keeper_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The sender's choice (D-180 reworded), for every set of skip reasons over
// a reward that is already paid, held by a wallet hold, refused by the
// network's check with one reason and with two, and held and refused at
// once, each beside a payable reward: an ineligible reward is skipped only
// when every one of its reasons is in skip, an already paid one only when
// claim.already_paid is. A failed message writes, mints, sends and emits
// nothing. Items are rulesChain's: Nov 15's leaf 11 is paid, leaf 0 is not;
// Nov 16's leaf 1 (recipients[1]) is held by the network's check.
func TestClaimSkipMatrix(t *testing.T) {
	all := []string{types.ReasonAlreadyPaid, types.ReasonWalletHold, reasonHeld, reasonOther}
	cases := []struct {
		name    string
		reasons []string // the reward's reasons, in the order reported
		paid    bool
		setup   func(rc *rulesChain) types.ClaimItem
	}{
		{"already paid", []string{types.ReasonAlreadyPaid}, true, func(rc *rulesChain) types.ClaimItem { return rc.tr15.item(11) }},
		{"wallet hold", []string{types.ReasonWalletHold}, false, func(rc *rulesChain) types.ClaimItem {
			holdWallet(t, rc, rc.recipients[2])
			return rc.tr15.item(2)
		}},
		{"network, one reason", []string{reasonHeld}, false, func(rc *rulesChain) types.ClaimItem { return rc.tr16.item(1) }},
		{"network, two reasons", []string{reasonHeld, reasonOther}, false, func(rc *rulesChain) types.ClaimItem {
			rc.hold.HeldExtra = []string{reasonOther}
			return rc.tr16.item(1)
		}},
		{"wallet hold and network", []string{types.ReasonWalletHold, reasonHeld}, false, func(rc *rulesChain) types.ClaimItem {
			holdWallet(t, rc, rc.recipients[1])
			return rc.tr16.item(1)
		}},
	}
	for _, c := range cases {
		for mask := 0; mask < 1<<len(all); mask++ {
			var skipped []string
			named := map[string]bool{}
			for i, r := range all {
				if mask&(1<<i) != 0 {
					skipped = append(skipped, r)
					named[r] = true
				}
			}
			everyNamed := true
			for _, r := range c.reasons {
				everyNamed = everyNamed && named[r]
			}
			name := c.name + ", skip [" + strings.Join(skipped, " ") + "]"

			rc := newRulesChain(t)
			it := c.setup(rc)
			m := skip(claimOf(sample.AccAddress(), it, rc.tr15.item(0)), skipped...)
			minted, sends := rc.Bank.Minted, rc.Bank.Sends
			ctx := rc.tx(t, "2026-11-25T01:00:00Z")
			var res *types.MsgClaimResponse
			var err error
			writes := storeOps(t, rc.Fixture, func() { res, err = rc.ms.Claim(ctx, m) })
			if !everyNamed {
				want := types.ErrClaimIneligible
				if c.paid {
					want = types.ErrClaimAlreadyPaid
				}
				require.ErrorIs(t, err, want, name)
				require.ErrorContains(t, err, "("+strings.Join(c.reasons, ", ")+")", name)
				require.Empty(t, writes, name)
				require.Equal(t, minted, rc.Bank.Minted, name)
				require.Equal(t, sends, rc.Bank.Sends, name)
				require.Empty(t, ctx.EventManager().Events(), name)
				continue
			}
			require.NoError(t, err, name)
			result := "INELIGIBLE"
			if c.paid {
				result = "ALREADY_PAID"
			}
			require.Equal(t, []string{
				fmt.Sprintf("%s/%d:%s %s", it.Day, it.Index, result, strings.Join(c.reasons, ",")),
				"2026-11-15/0:PAID",
			}, outcomes(res), name)
			require.Equal(t, sdk.NewCoin(rc.Config.RewardDenom, math.NewInt(1000)), res.AmountPaid, name)
			require.Len(t, eventsOf(ctx, types.EventTypeRewardClaimed), 1, name)
		}
	}
}

// holdWallet puts wallet on hold, as MsgHoldWallets would.
func holdWallet(t *testing.T, rc *rulesChain, wallet string) {
	t.Helper()
	require.NoError(t, rc.Keeper.WalletHolds.Set(rc.Ctx, sdk.MustAccAddressFromBech32(wallet),
		types.WalletHold{Wallet: wallet, HeldBy: rc.Authority, Height: 1, Time: at(t, "2026-11-25T00:00:00Z")}))
}

// An ineligible reward decides the error over an already paid one, whatever
// skip names of the paid one.
func TestClaimIneligibleBeforeAlreadyPaid(t *testing.T) {
	rc := newRulesChain(t)
	for _, s := range [][]string{nil, {types.ReasonAlreadyPaid}} {
		_, err := rc.claim(t, "2026-11-25T01:00:00Z", skip(claimOf(sample.AccAddress(), rc.tr15.item(11), rc.tr16.item(1)), s...))
		require.ErrorIs(t, err, types.ErrClaimIneligible)
	}
	_, err := rc.claim(t, "2026-11-25T01:00:00Z", skip(claimOf(sample.AccAddress(), rc.tr15.item(11), rc.tr16.item(1)), reasonHeld))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
}

// skip names only reasons the network has, each once: an unknown reason, a
// repeated one and claim.date_paused (no longer a reason) fail with
// ErrInvalidSkipReason before anything is read, in ValidateBasic for a
// repeat and at the handler for an unknown one.
func TestClaimSkipReasonsValidated(t *testing.T) {
	rc := newRulesChain(t)
	for _, s := range [][]string{
		{"example.claim.unknown"},
		{"claim.date_paused"},
		{types.ReasonWalletHold, types.ReasonWalletHold},
		{reasonHeld, types.ReasonAlreadyPaid, reasonHeld},
		{""},
		{strings.Repeat("a", types.MaxSkipReasonBytes) + ".b"},
	} {
		m := skip(claimOf(sample.AccAddress(), rc.tr15.item(0)), s...)
		ctx := rc.tx(t, "2026-11-25T01:00:00Z")
		var err error
		writes := storeOps(t, rc.Fixture, func() { _, err = rc.ms.Claim(ctx, m) })
		require.ErrorIs(t, err, types.ErrInvalidSkipReason, "%q", s)
		require.Empty(t, writes, "%q", s)
	}
	for _, s := range [][]string{{types.ReasonWalletHold, types.ReasonWalletHold}, {""}} {
		require.ErrorIs(t, skip(claimOf(sample.AccAddress(), rc.tr15.item(0)), s...).ValidateBasic(), types.ErrInvalidSkipReason, "%q", s)
	}
	// Every reason the network has is accepted.
	_, err := rc.claim(t, "2026-11-25T01:00:00Z",
		skip(claimOf(sample.AccAddress(), rc.tr15.item(0)), types.ReasonAlreadyPaid, types.ReasonWalletHold, reasonHeld, reasonExtra, reasonOther))
	require.NoError(t, err)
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
		res, err = rc.ms.Claim(ctx, skip(skipPaid(claimOf(sample.AccAddress(), rc.tr15.item(11), rc.tr16.item(1))), reasonHeld))
	})
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-15/11:ALREADY_PAID claim.already_paid", "2026-11-16/1:INELIGIBLE " + reasonHeld}, outcomes(res))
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

// A paused date fails the message even when its distribution is CLOSED,
// every reward already paid, and skip names every reason the network has
// (D-180): nothing is written, minted, sent or emitted. Once the pause is
// lifted, the same reward with claim.already_paid in skip succeeds and pays
// nothing. Nov 16 is closed by paying its three leaves (the network's hold
// on leaf 1 released), then paused through MsgPauseDistributions.
func TestClaimPausedClosedDateFails(t *testing.T) {
	rc := newRulesChain(t)
	rc.hold.Released[rc.recipients[1]+"/2026-10-21"] = true
	_, err := rc.claim(t, "2026-11-25T01:00:00Z", claimOf(sample.AccAddress(), rc.tr16.item(0), rc.tr16.item(1), rc.tr16.item(2)))
	require.NoError(t, err)
	d := rc.dist(t, "2026-11-16")
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, d.Summary.RewardCount, d.LeavesClaimed)

	require.NoError(t, rc.pause(t, rc.owner, "2026-11-25T02:00:00Z", "2026-11-16"))
	require.True(t, types.IsPaused(rc.state(t), day(t, "2026-11-16")))

	every := append(append([]string{}, types.ModuleClaimReasons...), rc.hold.Reasons()...)
	require.Contains(t, every, types.ReasonAlreadyPaid)
	require.Contains(t, every, types.ReasonWalletHold)
	minted, sends := rc.Bank.Minted, rc.Bank.Sends
	ctx := rc.tx(t, "2026-11-25T03:00:00Z")
	writes := storeOps(t, rc.Fixture, func() {
		_, err = rc.ms.Claim(ctx, skip(claimOf(sample.AccAddress(), rc.tr16.item(0)), every...))
	})
	require.ErrorIs(t, err, types.ErrDistributionPaused)
	require.Empty(t, writes)
	require.Empty(t, ctx.EventManager().Events())
	require.Equal(t, minted, rc.Bank.Minted)
	require.Equal(t, sends, rc.Bank.Sends)

	// Control: the pause lifted, the same reward is skipped as paid.
	require.NoError(t, rc.resume(t, "2026-11-25T04:00:00Z", "", 0))
	require.False(t, types.IsPaused(rc.state(t), day(t, "2026-11-16")))
	res, err := rc.claim(t, "2026-11-25T05:00:00Z", skipPaid(claimOf(sample.AccAddress(), rc.tr16.item(0))))
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-16/0:ALREADY_PAID " + types.ReasonAlreadyPaid}, outcomes(res))
	require.True(t, res.AmountPaid.Amount.IsZero())
	require.Equal(t, minted, rc.Bank.Minted)
	require.Equal(t, sends, rc.Bank.Sends)
}

// The network's check is not called for an invalid item (the message fails
// first) and an error from it fails the message whatever the flags.
func TestClaimCheckCallsAndErrors(t *testing.T) {
	rc := newRulesChain(t)
	calls := rc.hold.Calls
	bad := rc.tr16.item(1)
	bad.Amount = bad.Amount.AddRaw(1)
	_, err := rc.claim(t, "2026-11-25T01:00:00Z", skip(skipPaid(claimOf(sample.AccAddress(), rc.tr15.item(0), bad)), reasonHeld))
	require.ErrorIs(t, err, types.ErrInvalidProof)
	require.Equal(t, calls, rc.hold.Calls, "no call: validity fails first")

	rc.hold.Err = errClaimCheck
	ctx := rc.tx(t, "2026-11-25T02:00:00Z")
	writes := storeOps(t, rc.Fixture, func() {
		_, err = rc.ms.Claim(ctx, skip(skipPaid(claimOf(sample.AccAddress(), rc.tr15.item(0))), reasonHeld))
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

	m := skip(skipPaid(claimOf(sample.AccAddress(),
		rc.tr16.item(2), rc.tr15.item(2), rc.tr15.item(11), rc.tr15.item(0), rc.tr16.item(1), rc.tr15.item(1), rc.tr16.item(0), rc.tr15.item(3))), types.ReasonWalletHold, reasonHeld)
	ctx := rc.tx(t, "2026-11-25T01:00:00Z")
	res, err := rc.ms.Claim(ctx, m)
	require.NoError(t, err)
	require.Equal(t, []string{
		"2026-11-16/2:PAID", "2026-11-15/2:INELIGIBLE " + types.ReasonWalletHold, "2026-11-15/11:ALREADY_PAID claim.already_paid",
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
		"2026-11-16/2:ALREADY_PAID claim.already_paid", "2026-11-15/2:INELIGIBLE " + types.ReasonWalletHold, "2026-11-15/11:ALREADY_PAID claim.already_paid",
		"2026-11-15/0:ALREADY_PAID claim.already_paid", "2026-11-16/1:PAID", "2026-11-15/1:ALREADY_PAID claim.already_paid", "2026-11-16/0:ALREADY_PAID claim.already_paid",
		"2026-11-15/3:ALREADY_PAID claim.already_paid",
	}, outcomes(res))
	require.Equal(t, types.StatusClosed, rc.dist(t, "2026-11-16").Status)
	require.Equal(t, math.NewInt(1001+6000), balance(rc.Fixture, r1))
	rc.roundTrip(t)
}

// The totals checks count only the items being paid: a batch whose skipped
// items would pass supply.max_supply succeeds, and one whose paid items
// pass it fails.
func TestClaimTotalsCountPaidOnly(t *testing.T) {
	rc := newRulesChain(t)
	supply := rc.Bank.GetSupply(rc.Ctx, rc.Config.RewardDenom).Amount
	rc.setConfig(func(c *types.Config) { c.Supply.MaxSupply = supply.AddRaw(5000) })

	// 5,000 paid and 6,000 skipped: within the maximum.
	res, err := rc.claim(t, "2026-11-25T01:00:00Z", skip(claimOf(sample.AccAddress(), rc.tr16.item(0), rc.tr16.item(1)), reasonHeld))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(5000), res.AmountPaid.Amount)
	// The hold released, the 6,000 is paid: over it.
	rc.hold.Released[rc.recipients[1]+"/2026-10-21"] = true
	_, err = rc.claim(t, "2026-11-25T02:00:00Z", skipPaid(claimOf(sample.AccAddress(), rc.tr16.item(0), rc.tr16.item(1))))
	require.ErrorIs(t, err, types.ErrMaxSupplyExceeded)
}

// supply.max_supply (D-189): the reward coin's whole supply, whoever minted
// it, plus the message's total may reach the maximum but not pass it, with
// the schedule's supply check on and off; 0 is no maximum. A failed claim
// writes, mints and emits nothing.
func TestClaimMaxSupply(t *testing.T) {
	for _, check := range []bool{false, true} {
		for _, extra := range []int64{0, 123_456} {
			name := fmt.Sprintf("supply.check %v, minted elsewhere %d", check, extra)
			rc := newRulesChain(t)
			rc.Bank.ExtraSupply = sdk.NewCoins(sdk.NewCoin(rc.Config.RewardDenom, math.NewInt(extra)))
			supply := rc.Bank.GetSupply(rc.Ctx, rc.Config.RewardDenom).Amount
			pay := math.NewInt(1000 + 1001) // Nov 15's leaves 0 and 1
			set := func(maxSupply math.Int) {
				rc.setConfig(func(c *types.Config) {
					c.Supply = types.SupplyConfig{Check: check, Base: math.NewIntWithDecimal(1, 30), MaxSupply: maxSupply}
				})
			}
			// Passed by 1.
			set(supply.Add(pay).SubRaw(1))
			minted, sends := rc.Bank.Minted, rc.Bank.Sends
			ctx := rc.tx(t, "2026-11-25T01:00:00Z")
			var err error
			writes := storeOps(t, rc.Fixture, func() { _, err = rc.ms.Claim(ctx, claimOf(sample.AccAddress(), rc.tr15.item(0), rc.tr15.item(1))) })
			require.ErrorIs(t, err, types.ErrMaxSupplyExceeded, name)
			require.Empty(t, writes, name)
			require.Equal(t, minted, rc.Bank.Minted, name)
			require.Equal(t, sends, rc.Bank.Sends, name)
			require.Empty(t, ctx.EventManager().Events(), name)
			// Exactly reached.
			set(supply.Add(pay))
			_, err = rc.claim(t, "2026-11-25T01:00:00Z", claimOf(sample.AccAddress(), rc.tr15.item(0), rc.tr15.item(1)))
			require.NoError(t, err, name)
			require.Equal(t, supply.Add(pay), rc.Bank.GetSupply(rc.Ctx, rc.Config.RewardDenom).Amount, name)
			// At the maximum, one more base unit fails; 0 is no maximum.
			_, err = rc.claim(t, "2026-11-25T01:00:00Z", claimOf(sample.AccAddress(), rc.tr15.item(3)))
			require.ErrorIs(t, err, types.ErrMaxSupplyExceeded, name)
			set(math.ZeroInt())
			rc.Bank.ExtraSupply = sdk.NewCoins(sdk.NewCoin(rc.Config.RewardDenom, math.NewIntWithDecimal(1, 29)))
			_, err = rc.claim(t, "2026-11-25T01:00:00Z", claimOf(sample.AccAddress(), rc.tr15.item(3)))
			require.NoError(t, err, name)
		}
	}
}

// Error text (Technical reference 7.7): how many of the message's rewards
// stopped it, then the first ten in message order with their type, date,
// index and reasons.
func TestClaimErrorText(t *testing.T) {
	rc := newRulesChain(t)
	r2 := rc.recipients[2]
	holdWallet(t, rc, r2)
	_, err := rc.claim(t, "2026-11-25T01:00:00Z", claimOf(sample.AccAddress(), rc.tr16.item(1), rc.tr15.item(2), rc.tr15.item(0)))
	require.ErrorIs(t, err, types.ErrClaimIneligible)
	require.Equal(t, "2 of 3 rewards can't be paid: network 2026-11-16 index 1 ("+reasonHeld+
		"); network 2026-11-15 index 2 ("+types.ReasonWalletHold+"): claim ineligible", err.Error())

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
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	var want strings.Builder
	want.WriteString("12 of 13 rewards can't be paid")
	for i := 0; i < 10; i++ {
		sep := "; "
		if i == 0 {
			sep = ": "
		}
		fmt.Fprintf(&want, "%snetwork 2026-11-15 index %d (claim.already_paid)", sep, i)
	}
	want.WriteString("; and 2 more: claim already paid")
	require.Equal(t, want.String(), err.Error())
}

// optionalTypes are heldTypes with network.node.counted, whose one field,
// n, is an optional uint.
func optionalTypes(t testing.TB, start string) []keepertest.Type {
	ts := heldTypes(t, start)
	ts[0].RewardTypes = append(ts[0].RewardTypes, types.AlgorithmRewardType{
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
	ts[0].RewardTypes = append(ts[0].RewardTypes, types.AlgorithmRewardType{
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
