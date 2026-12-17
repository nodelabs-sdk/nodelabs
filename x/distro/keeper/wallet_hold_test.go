package keeper_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// warden grants lc.owner the two unscoped wallet actions and returns it.
func (lc *liveChain) warden(t testing.TB) string {
	t.Helper()
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, lc.owner, []accesstypes.ActionScopes{
		{Action: types.ActionWalletHold}, {Action: types.ActionWalletRelease}}))
	return lc.owner
}

func (lc *liveChain) hold(t testing.TB, when, signer, reason string, wallets ...string) error {
	t.Helper()
	_, err := lc.ms.HoldWallets(lc.tx(t, when), &types.MsgHoldWallets{Signer: signer, Wallets: wallets, Reason: reason})
	return err
}

func (lc *liveChain) release(t testing.TB, when, signer, reason string, wallets ...string) error {
	t.Helper()
	_, err := lc.ms.ReleaseWallets(lc.tx(t, when), &types.MsgReleaseWallets{Signer: signer, Wallets: wallets, Reason: reason})
	return err
}

// holdOf queries a wallet's hold: whether it is held, and the hold.
func holdOf(t testing.TB, lc *liveChain, wallet string) (types.WalletHold, bool) {
	t.Helper()
	res, err := queryServer(lc.Fixture).WalletHold(lc.Ctx, &types.QueryWalletHoldRequest{Wallet: wallet})
	if err != nil {
		require.ErrorIs(t, err, types.ErrWalletHoldNotFound)
		require.ErrorContains(t, err, wallet+" is not on hold")
		return types.WalletHold{}, false
	}
	return res.Hold, true
}

// finalizeTypeOn runs the chain hourly until typ's date is FINALIZED.
func finalizeTypeOn(t *testing.T, lc *liveChain, typ, date string) {
	t.Helper()
	now := lc.Ctx.BlockTime().Add(time.Hour)
	for i := 0; i < 24*14; i++ {
		if distributionOf(t, lc.Fixture, typ, date).Status == types.StatusFinalized {
			return
		}
		lc.blockAt(t, now)
		now = now.Add(time.Hour)
	}
	t.Fatalf("%s %s not finalized by %s", typ, date, now)
}

// failsWithNothingDone runs a claim that must fail with want, and checks it
// wrote nothing, minted nothing, sent nothing and emitted nothing.
func failsWithNothingDone(t *testing.T, lc *liveChain, when string, m *types.MsgClaim, want error, watch ...string) {
	t.Helper()
	minted := lc.Bank.Minted.AmountOf(keepertest.TestRewardDenom)
	before := make([]math.Int, len(watch))
	for i, a := range watch {
		before[i] = balance(lc.Fixture, a)
	}
	var err error
	r := storeReads(t, lc.Fixture, func() { _, err = lc.claim(t, when, m) })
	require.ErrorIs(t, err, want)
	require.Zero(t, r.Writes, "nothing written")
	require.Equal(t, minted, lc.Bank.Minted.AmountOf(keepertest.TestRewardDenom), "nothing minted")
	for i, a := range watch {
		require.Equal(t, before[i], balance(lc.Fixture, a), "nothing sent to %s", a)
	}
	require.Empty(t, lc.Ctx.EventManager().Events(), "no event")
}

// A held wallet's claims fail in every distribution of every type (D-78):
// here a network date and a staking date, each with a leaf for the held
// wallet and one for another wallet. While held, each claim of the held
// wallet's leaf fails with ErrClaimIneligible and the reason
// claim.wallet_hold (D-181), writing, minting, sending and
// emitting nothing; the other wallet's leaves pay. Once released, the held
// wallet's leaves pay in both, and both dates close.
func TestWalletHoldBlocksClaimsInEveryType(t *testing.T) {
	held, other := sample.AccAddress(), sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	defs := lc.Keeper.TypeDefinitions()
	network := newRewardTree(t, defs, "network", "2026-11-14", []leafSpec{
		{recipient: held, rewardType: "network.node.trust", amount: math.NewInt(700)},
		{recipient: other, rewardType: "network.node.lite", amount: math.NewInt(300)},
	})
	staking := newRewardTree(t, defs, "staking", "2026-11-14", []leafSpec{
		{recipient: other, rewardType: "staking.standard", amount: math.NewInt(40)},
		{recipient: held, rewardType: "staking.extended", amount: math.NewInt(60)},
	})
	lc.trees["2026-11-14"] = network
	lc.otherTrees = []*rewardTree{staking}
	finalizeOn(t, lc, "2026-11-14")
	finalizeTypeOn(t, lc, "staking", "2026-11-14")

	warden := lc.warden(t)
	require.NoError(t, lc.hold(t, "2026-11-25T09:00:00Z", warden, "reported stolen", held))
	failsWithNothingDone(t, lc, "2026-11-25T10:00:00Z", network.claim(held, 0), types.ErrClaimIneligible, held)
	failsWithNothingDone(t, lc, "2026-11-25T10:01:00Z", staking.claim(other, 1), types.ErrClaimIneligible, held)
	_, err := lc.claim(t, "2026-11-25T10:02:00Z", network.claim(held, 0))
	require.ErrorContains(t, err, "network 2026-11-14 index 0 ("+types.ReasonWalletHold+")", "the error gives the reason's code")
	// Neither date changed.
	for _, typ := range []string{"network", "staking"} {
		d := distributionOf(t, lc.Fixture, typ, "2026-11-14")
		require.Equal(t, types.StatusFinalized, d.Status, typ)
		require.Zero(t, d.LeavesClaimed, typ)
	}
	// The other wallet's leaves pay.
	_, err = lc.claim(t, "2026-11-25T11:00:00Z", claimOf(other, network.item(1), staking.item(0)))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(340), balance(lc.Fixture, other))
	lc.roundTrip(t)

	require.NoError(t, lc.release(t, "2026-11-26T09:00:00Z", warden, "ownership confirmed", held))
	_, err = lc.claim(t, "2026-11-26T10:00:00Z", claimOf(other, network.item(0), staking.item(1)))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(760), balance(lc.Fixture, held))
	for _, typ := range []string{"network", "staking"} {
		require.Equal(t, types.StatusClosed, distributionOf(t, lc.Fixture, typ, "2026-11-14").Status, typ)
	}
	lc.roundTrip(t)
}

// A claim with several recipients, one of them held, pays nobody: no bit,
// no mint, no transfer, no event.
func TestWalletHoldOneHeldRecipientPaysNobody(t *testing.T) {
	a, b, c := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", []leafSpec{
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(5)},
		{recipient: b, rewardType: "network.node.lite", amount: math.NewInt(6)},
		{recipient: c, rewardType: "network.node.trust", amount: math.NewInt(7)},
		{recipient: a, rewardType: "network.node.trust", amount: math.NewInt(8)},
	})
	warden := lc.warden(t)
	require.NoError(t, lc.hold(t, "2026-11-25T09:00:00Z", warden, "", b))
	failsWithNothingDone(t, lc, "2026-11-25T10:00:00Z", tr.claim(c, 0, 1, 2, 3), types.ErrClaimIneligible, a, b, c)
	_, err := lc.claim(t, "2026-11-25T10:00:30Z", tr.claim(c, 1))
	require.ErrorIs(t, err, types.ErrClaimIneligible)
	require.ErrorContains(t, err, "1 of 1 rewards can't be paid: network 2026-11-14 index 1 ("+types.ReasonWalletHold+")")
	_, ok := chunkOf(t, lc, "network", "2026-11-14", 0)
	require.False(t, ok)
	require.Zero(t, lc.dist(t, "2026-11-14").LeavesClaimed)
	// With claim.wallet_hold in skip the others pay and the held one is
	// reported.
	res, err := lc.claim(t, "2026-11-25T10:01:00Z", skipHeld(tr.claim(c, 0, 1, 2, 3)))
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-14/0:PAID", "2026-11-14/1:INELIGIBLE " + types.ReasonWalletHold,
		"2026-11-14/2:PAID", "2026-11-14/3:PAID"}, outcomes(res))
	require.Equal(t, b, res.Results[1].Recipient)
	require.Equal(t, math.NewInt(6), res.Results[1].Amount)
	require.Equal(t, math.NewInt(20), res.AmountPaid.Amount)
	require.Equal(t, math.NewInt(13), balance(lc.Fixture, a))
	require.Equal(t, math.NewInt(7), balance(lc.Fixture, c))
	require.True(t, balance(lc.Fixture, b).IsZero())
}

// A held wallet may still send a claim for others: the hold is checked on
// recipients only, as the reference's per-item check says.
func TestWalletHoldDoesNotStopTheHeldWalletClaimingForOthers(t *testing.T) {
	h, a := sample.AccAddress(), sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", []leafSpec{
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(5)},
		{recipient: h, rewardType: "network.node.lite", amount: math.NewInt(6)},
	})
	require.NoError(t, lc.hold(t, "2026-11-25T09:00:00Z", lc.warden(t), "", h))
	_, err := lc.claim(t, "2026-11-25T10:00:00Z", tr.claim(h, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(5), balance(lc.Fixture, a))
	_, err = lc.claim(t, "2026-11-25T10:01:00Z", tr.claim(a, 1))
	require.ErrorIs(t, err, types.ErrClaimIneligible)
}

// "A wallet on hold keeps its distribution finalized, not closed": every
// other leaf of the date is claimed; the date stays FINALIZED with the held
// leaf unpaid, is not queued for chunk pruning, keeps its chunk through
// later blocks, and passes export and import with the hold. Once the hold
// is released and the leaf claimed, the date closes and is queued.
func TestWalletHoldKeepsDateFinalized(t *testing.T) {
	a, h := sample.AccAddress(), sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", []leafSpec{
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(5)},
		{recipient: h, rewardType: "network.node.trust", amount: math.NewInt(6)},
		{recipient: a, rewardType: "network.node.trust", amount: math.NewInt(7)},
	})
	warden := lc.warden(t)
	require.NoError(t, lc.hold(t, "2026-11-25T09:00:00Z", warden, "under review", h))
	_, err := lc.claim(t, "2026-11-25T10:00:00Z", tr.claim(a, 0, 2))
	require.NoError(t, err)
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusFinalized, d.Status)
	require.Equal(t, uint64(2), d.LeavesClaimed)
	require.Equal(t, []bool{true, false, true}, claimStatus(t, lc, "2026-11-14", 0, 1, 2))
	notQueued := func() {
		t.Helper()
		require.Zero(t, lc.state(t).ClosedDaysToPrune)
		has, err := lc.Keeper.ClosedDaysToPrune.Has(lc.Ctx, collections.Join("network", day(t, "2026-11-14")))
		require.NoError(t, err)
		require.False(t, has)
	}
	notQueued()
	lc.blockAtString(t, "2026-11-25T11:00:00Z")
	lc.blockAtString(t, "2026-11-26T11:00:00Z")
	notQueued()
	_, ok := chunkOf(t, lc, "network", "2026-11-14", 0)
	require.True(t, ok, "a finalized date's chunk is never pruned")
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	exported := lc.roundTrip(t)
	require.Len(t, exported.WalletHolds, 1)
	require.Equal(t, h, exported.WalletHolds[0].Wallet)
	require.Equal(t, "under review", exported.WalletHolds[0].Reason)
	require.Equal(t, warden, exported.WalletHolds[0].HeldBy)
	require.Equal(t, at(t, "2026-11-25T09:00:00Z"), exported.WalletHolds[0].Time)

	require.NoError(t, lc.release(t, "2026-11-27T09:00:00Z", warden, "cleared", h))
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status, "a release changes no status")
	_, err = lc.claim(t, "2026-11-27T10:00:00Z", tr.claim(a, 1))
	require.NoError(t, err)
	d = lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, uint32(1), lc.state(t).ClosedDaysToPrune)
	require.Equal(t, math.NewInt(6), balance(lc.Fixture, h))
	exported = lc.roundTrip(t)
	require.Empty(t, exported.WalletHolds)
}

// The key a claim reads is the key a hold writes, for a 20-byte and a
// 32-byte recipient: the address's bytes.
func TestWalletHoldKeyIsTheClaimsKey(t *testing.T) {
	r20, r32 := sample.AccAddress(), addr32("thirty-two bytes")
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", []leafSpec{
		{recipient: r20, rewardType: "network.node.lite", amount: math.NewInt(5)},
		{recipient: r32, rewardType: "network.node.lite", amount: math.NewInt(6)},
	})
	warden := lc.warden(t)
	require.NoError(t, lc.hold(t, "2026-11-25T09:00:00Z", warden, "", r20, r32))
	var keys []sdk.AccAddress
	require.NoError(t, lc.Keeper.WalletHolds.Walk(lc.Ctx, nil, func(k sdk.AccAddress, h types.WalletHold) (bool, error) {
		require.Equal(t, k.String(), h.Wallet)
		keys = append(keys, k)
		return false, nil
	}))
	require.Len(t, keys, 2)
	lengths := map[int]bool{len(keys[0]): true, len(keys[1]): true}
	require.Equal(t, map[int]bool{20: true, 32: true}, lengths)
	for i, r := range []string{r20, r32} {
		_, err := lc.claim(t, "2026-11-25T10:00:00Z", tr.claim(r, i))
		require.ErrorIs(t, err, types.ErrClaimIneligible, r)
		has, err := lc.Keeper.WalletHolds.Has(lc.Ctx, sdk.MustAccAddressFromBech32(r))
		require.NoError(t, err)
		require.True(t, has)
	}
	require.NoError(t, lc.release(t, "2026-11-25T11:00:00Z", warden, "", r32, r20))
	for i, r := range []string{r20, r32} {
		_, err := lc.claim(t, "2026-11-25T12:00:00Z", tr.claim(r, i))
		require.NoError(t, err, r)
	}
	require.Equal(t, math.NewInt(5), balance(lc.Fixture, r20))
	require.Equal(t, math.NewInt(6), balance(lc.Fixture, r32))
}

// The hold check reads WalletHolds once per recipient, however many items
// name it: every read is counted, repeats included.
func TestWalletHoldReadOncePerRecipient(t *testing.T) {
	a, b := sample.AccAddress(), sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	defs := lc.Keeper.TypeDefinitions()
	t15 := newRewardTree(t, defs, "network", "2026-11-15", []leafSpec{
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(1)},
		{recipient: b, rewardType: "network.node.lite", amount: math.NewInt(1)},
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(1)},
	})
	t16 := newRewardTree(t, defs, "network", "2026-11-16", fill(3, a, "network.node.trust", 1))
	lc.trees["2026-11-15"], lc.trees["2026-11-16"] = t15, t16
	finalizeOn(t, lc, "2026-11-16")
	// Another wallet is held, so the collection is not empty.
	require.NoError(t, lc.hold(t, "2026-11-25T09:00:00Z", lc.warden(t), "", sample.AccAddress()))
	ctx := lc.tx(t, "2026-11-25T10:00:00Z")
	var err error
	raw := rawReads(t, lc.Fixture, func() {
		_, err = lc.ms.Claim(ctx, claimOf(b, t15.item(0), t15.item(1), t15.item(2), t16.item(0)))
	})
	require.NoError(t, err)
	require.Equal(t, 2, raw[types.WalletHoldsPrefix[0]], "four items, two recipients, a named three times: two reads")
	// A held recipient named by two items: one read, then the failure,
	// which names both.
	require.NoError(t, lc.hold(t, "2026-11-25T11:00:00Z", lc.owner, "", a))
	ctx = lc.tx(t, "2026-11-25T12:00:00Z")
	raw = rawReads(t, lc.Fixture, func() { _, err = lc.ms.Claim(ctx, claimOf(b, t16.item(1), t16.item(2))) })
	require.ErrorIs(t, err, types.ErrClaimIneligible)
	require.Equal(t, 1, raw[types.WalletHoldsPrefix[0]])
}

// Holding and releasing: the action, the wallets, the reason, the state,
// and all or nothing.
func TestHoldAndReleaseWallets(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 1)
	w1, w2, w3 := sample.AccAddress(), sample.AccAddress(), addr32("w3")
	stranger := sample.AccAddress()

	// Without the action, and with only the other one, or a scoped one.
	require.ErrorIs(t, lc.hold(t, "2026-11-15T09:00:00Z", stranger, "", w1), types.ErrUnauthorized)
	require.ErrorIs(t, lc.hold(t, "2026-11-15T09:00:00Z", lc.owner, "", w1), types.ErrUnauthorized, "the owner's scoped actions do not include it")
	releaser := sample.AccAddress()
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, releaser, []accesstypes.ActionScopes{{Action: types.ActionWalletRelease}}))
	require.ErrorIs(t, lc.hold(t, "2026-11-15T09:00:00Z", releaser, "", w1), types.ErrUnauthorized)
	warden := lc.warden(t)
	require.ErrorIs(t, lc.release(t, "2026-11-15T09:00:00Z", stranger, "", w1), types.ErrUnauthorized)

	// With it: two wallets, one event each, in message order.
	ctx := lc.tx(t, "2026-11-15T10:00:00Z")
	_, err := lc.ms.HoldWallets(ctx, &types.MsgHoldWallets{Signer: warden, Wallets: []string{w3, w1}, Reason: "reported stolen"})
	require.NoError(t, err)
	ev := eventsOf(ctx, types.EventTypeWalletHeld)
	require.Len(t, ev, 2)
	for i, w := range []string{w3, w1} {
		require.Equal(t, w, attr(t, ev[i], types.AttributeKeyWallet))
		require.Equal(t, "reported stolen", attr(t, ev[i], types.AttributeKeyReason))
		require.Equal(t, warden, attr(t, ev[i], types.AttributeKeySigner))
	}
	got, held := holdOf(t, lc, w1)
	require.True(t, held)
	require.Equal(t, types.WalletHold{Wallet: w1, Reason: "reported stolen", HeldBy: warden, Height: ctx.BlockHeight(),
		Time: at(t, "2026-11-15T10:00:00Z")}, got)
	_, held = holdOf(t, lc, w2)
	require.False(t, held, "not held: ErrWalletHoldNotFound, saying so")
	_, err = queryServer(lc.Fixture).WalletHold(lc.Ctx, &types.QueryWalletHoldRequest{Wallet: strings.ToUpper(w1)})
	require.ErrorIs(t, err, types.ErrInvalidAddress)
	list, err := queryServer(lc.Fixture).WalletHolds(lc.Ctx, &types.QueryWalletHoldsRequest{Pagination: &query.PageRequest{Limit: 1}})
	require.NoError(t, err)
	require.Len(t, list.Holds, 1)
	require.NotNil(t, list.Pagination.NextKey)
	list, err = queryServer(lc.Fixture).WalletHolds(lc.Ctx, &types.QueryWalletHoldsRequest{Pagination: &query.PageRequest{Key: list.Pagination.NextKey}})
	require.NoError(t, err)
	require.Len(t, list.Holds, 1)
	lc.roundTrip(t)

	// noChange runs a message that must fail with want and checks it wrote
	// and emitted nothing.
	noChange := func(want error, run func(ctx sdk.Context) error, msgAndArgs ...any) {
		t.Helper()
		ctx := lc.tx(t, "2026-11-15T11:00:00Z")
		var err error
		r := storeReads(t, lc.Fixture, func() { err = run(ctx) })
		require.ErrorIs(t, err, want, msgAndArgs...)
		require.Zero(t, r.Writes, msgAndArgs...)
		require.Empty(t, ctx.EventManager().Events(), msgAndArgs...)
	}
	hold := func(reason string, wallets ...string) func(ctx sdk.Context) error {
		return func(ctx sdk.Context) error {
			_, err := lc.ms.HoldWallets(ctx, &types.MsgHoldWallets{Signer: warden, Wallets: wallets, Reason: reason})
			return err
		}
	}
	release := func(reason string, wallets ...string) func(ctx sdk.Context) error {
		return func(ctx sdk.Context) error {
			_, err := lc.ms.ReleaseWallets(ctx, &types.MsgReleaseWallets{Signer: warden, Wallets: wallets, Reason: reason})
			return err
		}
	}
	// Already held, alone or after a new wallet: nothing is written.
	noChange(types.ErrWalletAlreadyOnHold, hold("", w1))
	noChange(types.ErrWalletAlreadyOnHold, hold("", w2, w1))
	// Listed twice (ErrDuplicateWallet), whether or not held.
	noChange(types.ErrDuplicateWallet, hold("", w2, w2))
	noChange(types.ErrDuplicateWallet, hold("", w2, w1, w2))
	noChange(types.ErrDuplicateWallet, release("", w1, w1))
	noChange(types.ErrDuplicateWallet, release("", w2, w2))
	// Not held, alone or after a held one.
	noChange(types.ErrWalletHoldNotFound, release("", w2))
	noChange(types.ErrWalletHoldNotFound, release("", w1, w2))
	// No wallet; one bad wallet among many.
	noChange(types.ErrNoWallets, hold(""))
	noChange(types.ErrNoWallets, release(""))
	bad := map[string]string{
		"not bech32":           "nope",
		"upper case":           strings.ToUpper(w2),
		"another prefix":       sdk.MustBech32ifyAddressBytes("other", sdk.MustAccAddressFromBech32(w2)),
		"25 bytes":             sdk.AccAddress(make([]byte, 25)).String(),
		"twelve zero bytes":    sdk.AccAddress(append(make([]byte, 12), sdk.MustAccAddressFromBech32(w2)...)).String(),
		"empty":                "",
		"20 bytes, then bad 1": w2 + "x",
	}
	for name, b := range bad {
		many := []string{sample.AccAddress(), sample.AccAddress(), b, sample.AccAddress()}
		noChange(types.ErrInvalidAddress, hold("", many...), name)
		noChange(types.ErrInvalidAddress, release("", w1, b), name)
	}
	// The reason: at most limits.max_reason_bytes, and the text rule.
	long := strings.Repeat("r", int(lc.Config.Limits.MaxReasonBytes)+1)
	noChange(types.ErrInvalidReason, hold(long, w2))
	noChange(types.ErrInvalidReason, release(long, w1))
	noChange(types.ErrInvalidText, hold("bell\a", w2))
	noChange(types.ErrInvalidText, release("rtl ‮", w1))
	noChange(types.ErrInvalidReason, hold("   ", w2))
	require.NoError(t, lc.hold(t, "2026-11-15T12:00:00Z", warden, strings.Repeat("r", int(lc.Config.Limits.MaxReasonBytes)), w2))

	// Release: one event each, the hold deleted.
	ctx = lc.tx(t, "2026-11-16T10:00:00Z")
	_, err = lc.ms.ReleaseWallets(ctx, &types.MsgReleaseWallets{Signer: warden, Wallets: []string{w1, w2}, Reason: "cleared"})
	require.NoError(t, err)
	ev = eventsOf(ctx, types.EventTypeWalletReleased)
	require.Len(t, ev, 2)
	for i, w := range []string{w1, w2} {
		require.Equal(t, w, attr(t, ev[i], types.AttributeKeyWallet))
		require.Equal(t, "cleared", attr(t, ev[i], types.AttributeKeyReason))
		require.Equal(t, warden, attr(t, ev[i], types.AttributeKeySigner))
	}
	_, held = holdOf(t, lc, w1)
	require.False(t, held)
	_, held = holdOf(t, lc, w3)
	require.True(t, held)
	// Released, a wallet can be held again.
	require.NoError(t, lc.hold(t, "2026-11-16T11:00:00Z", warden, "again", w1))
	got, _ = holdOf(t, lc, w1)
	require.Equal(t, "again", got.Reason)
	lc.roundTrip(t)
}

// 1 to limits.max_wallets_per_hold_msg wallets: the default, 100, passes
// and 101 fails; a lower configured limit applies in the handler, under
// ValidateBasic's bound of 1,000. It logs the gas of a hold and a release
// of 1 and of 100 wallets, in the keeper.
func TestHoldWalletsLimit(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 1)
	warden := lc.warden(t)
	require.Equal(t, uint32(100), lc.Config.Limits.MaxWalletsPerHoldMsg)
	wallets := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = sample.AccAddress()
		}
		return out
	}
	gas := func(run func(ctx sdk.Context) error) uint64 {
		t.Helper()
		ctx := lc.tx(t, "2026-11-15T10:00:00Z").WithGasMeter(storetypes.NewInfiniteGasMeter())
		require.NoError(t, run(ctx))
		return ctx.GasMeter().GasConsumed()
	}
	holdGas := func(ws []string) uint64 {
		return gas(func(ctx sdk.Context) error {
			_, err := lc.ms.HoldWallets(ctx, &types.MsgHoldWallets{Signer: warden, Wallets: ws, Reason: "reported stolen"})
			return err
		})
	}
	releaseGas := func(ws []string) uint64 {
		return gas(func(ctx sdk.Context) error {
			_, err := lc.ms.ReleaseWallets(ctx, &types.MsgReleaseWallets{Signer: warden, Wallets: ws, Reason: "cleared"})
			return err
		})
	}
	one, hundred := wallets(1), wallets(100)
	h1, h100 := holdGas(one), holdGas(hundred)
	r1, r100 := releaseGas(one), releaseGas(hundred)
	t.Logf("keeper gas: hold 1 wallet %d, 100 wallets %d; release 1 wallet %d, 100 wallets %d", h1, h100, r1, r100)

	over := wallets(101)
	require.ErrorIs(t, lc.hold(t, "2026-11-15T11:00:00Z", warden, "", over...), types.ErrTooManyWallets)
	require.ErrorIs(t, lc.release(t, "2026-11-15T11:00:00Z", warden, "", over...), types.ErrTooManyWallets)
	require.ErrorIs(t, (&types.MsgHoldWallets{Signer: warden, Wallets: wallets(1001)}).ValidateBasic(), types.ErrTooManyWallets)
	require.NoError(t, (&types.MsgHoldWallets{Signer: warden, Wallets: wallets(1000)}).ValidateBasic())
	lc.setConfig(func(c *types.Config) { c.Limits.MaxWalletsPerHoldMsg = 3 })
	require.ErrorIs(t, lc.hold(t, "2026-11-15T12:00:00Z", warden, "", wallets(4)...), types.ErrTooManyWallets)
	require.NoError(t, lc.hold(t, "2026-11-15T12:00:00Z", warden, "", wallets(3)...))
}

// Genesis validation of wallet holds, and the invariant.
func TestWalletHoldGenesis(t *testing.T) {
	w, by := sample.AccAddress(), sample.AccAddress()
	good := types.WalletHold{Wallet: w, Reason: "why", HeldBy: by, Height: 7, Time: at(t, "2026-11-15T10:00:00Z")}
	gs := types.DefaultGenesis()
	gs.WalletHolds = []types.WalletHold{good, {Wallet: addr32("w"), HeldBy: by, Height: 1, Time: good.Time}}
	require.NoError(t, gs.Validate())

	cases := map[string]func(h *types.WalletHold){
		"non-canonical wallet": func(h *types.WalletHold) { h.Wallet = strings.ToUpper(w) },
		"25-byte wallet":       func(h *types.WalletHold) { h.Wallet = sdk.AccAddress(make([]byte, 25)).String() },
		"twelve zero bytes": func(h *types.WalletHold) {
			h.Wallet = sdk.AccAddress(append(make([]byte, 12), make([]byte, 20)...)).String()
		},
		"non-canonical held_by":     func(h *types.WalletHold) { h.HeldBy = strings.ToUpper(by) },
		"no held_by":                func(h *types.WalletHold) { h.HeldBy = "" },
		"reason fails the rule":     func(h *types.WalletHold) { h.Reason = "a\x00b" },
		"reason with no character":  func(h *types.WalletHold) { h.Reason = "  " },
		"reason over every ceiling": func(h *types.WalletHold) { h.Reason = strings.Repeat("r", types.MaxReasonBytesCeiling+1) },
		"height 0":                  func(h *types.WalletHold) { h.Height = 0 },
		"no time":                   func(h *types.WalletHold) { h.Time = time.Time{} },
	}
	for name, change := range cases {
		h := good
		change(&h)
		gs := types.DefaultGenesis()
		gs.WalletHolds = []types.WalletHold{h}
		require.Error(t, gs.Validate(), name)
	}
	gs = types.DefaultGenesis()
	gs.WalletHolds = []types.WalletHold{good, good}
	require.ErrorContains(t, gs.Validate(), "listed twice")
	// A reason longer than the current limit, within the ceiling, imports:
	// the limit may have been lowered since.
	h := good
	h.Reason = strings.Repeat("r", types.MaxReasonBytesCeiling)
	gs = types.DefaultGenesis()
	gs.WalletHolds = []types.WalletHold{h}
	require.NoError(t, gs.Validate())

	// Imported, exported in key order, and the same again.
	lc := newLiveChain(t, "2026-11-14", 1)
	for _, x := range []string{addr32("b"), sample.AccAddress(), sample.AccAddress()} {
		require.NoError(t, lc.Keeper.WalletHolds.Set(lc.Ctx, sdk.MustAccAddressFromBech32(x),
			types.WalletHold{Wallet: x, HeldBy: by, Height: 3, Time: good.Time}))
	}
	exported := lc.roundTrip(t)
	require.Len(t, exported.WalletHolds, 3)
	for i := 1; i < 3; i++ {
		require.Negative(t, strings.Compare(string(sdk.MustAccAddressFromBech32(exported.WalletHolds[i-1].Wallet)),
			string(sdk.MustAccAddressFromBech32(exported.WalletHolds[i].Wallet))))
	}

	// The invariant: a hold under another wallet's key.
	other := sdk.MustAccAddressFromBech32(sample.AccAddress())
	require.NoError(t, lc.Keeper.WalletHolds.Set(lc.Ctx, other, good))
	require.ErrorIs(t, lc.Keeper.CheckWalletHolds(lc.Ctx), types.ErrRecordMismatch)
	require.ErrorIs(t, lc.Keeper.CheckInvariants(lc.Ctx), types.ErrRecordMismatch)
}

// Neither wallet-hold message is fee-exempt, with or without the optional
// list.
func TestWalletHoldMessagesAreNotFeeExempt(t *testing.T) {
	for _, m := range types.FeeExemptMessages(true) {
		require.NotEqual(t, sdk.MsgTypeURL(&types.MsgHoldWallets{}), m.TypeURL)
		require.NotEqual(t, sdk.MsgTypeURL(&types.MsgReleaseWallets{}), m.TypeURL)
	}
}

// Each action allows only its own message: wallet.hold does not release and
// wallet.release does not hold.
func TestWalletActionsAreSeparate(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 1)
	holder, releaser, w := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, holder, []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}))
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, releaser, []accesstypes.ActionScopes{{Action: types.ActionWalletRelease}}))
	require.ErrorIs(t, lc.hold(t, "2026-11-15T09:00:00Z", releaser, "", w), types.ErrUnauthorized)
	require.NoError(t, lc.hold(t, "2026-11-15T09:01:00Z", holder, "", w))
	require.ErrorIs(t, lc.release(t, "2026-11-15T09:02:00Z", holder, "", w), types.ErrUnauthorized)
	require.NoError(t, lc.release(t, "2026-11-15T09:03:00Z", releaser, "", w))
}

// ValidateBasic, on its own, refuses a bad signer, no wallet or more than
// the bound, a bad wallet and a reason failing the text rule, for both
// messages; the handler refuses a bad signer with the same error, before
// the access check.
func TestWalletMsgsValidateBasic(t *testing.T) {
	w, s := sample.AccAddress(), sample.AccAddress()
	many := make([]string, types.MaxWalletsPerHoldMsgBound+1)
	for i := range many {
		many[i] = w
	}
	cases := []struct {
		signer  string
		wallets []string
		reason  string
		want    error
	}{
		{s, []string{w}, "fine", nil},
		{"nope", []string{w}, "", types.ErrInvalidAddress},
		{strings.ToUpper(s), []string{w}, "", types.ErrInvalidAddress},
		{s, nil, "", types.ErrNoWallets},
		{s, []string{w, w}, "", types.ErrDuplicateWallet},
		{s, many, "", types.ErrTooManyWallets},
		{s, []string{w, "nope"}, "", types.ErrInvalidAddress},
		{s, []string{w}, "bell\a", types.ErrInvalidText},
		{s, []string{w}, "  ", types.ErrInvalidReason},
	}
	for i, c := range cases {
		for _, m := range []interface{ ValidateBasic() error }{
			&types.MsgHoldWallets{Signer: c.signer, Wallets: c.wallets, Reason: c.reason},
			&types.MsgReleaseWallets{Signer: c.signer, Wallets: c.wallets, Reason: c.reason},
		} {
			if c.want == nil {
				require.NoError(t, m.ValidateBasic(), i)
			} else {
				require.ErrorIs(t, m.ValidateBasic(), c.want, i)
			}
		}
	}
	lc := newLiveChain(t, "2026-11-14", 1)
	require.ErrorIs(t, lc.hold(t, "2026-11-15T09:00:00Z", "nope", "", w), types.ErrInvalidAddress)
	require.ErrorIs(t, lc.release(t, "2026-11-15T09:00:00Z", "nope", "", w), types.ErrInvalidAddress)
}
