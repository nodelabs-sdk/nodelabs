package keeper_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle/merkletest"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// "Claims and a reset in the same block". Network Nov 14's challenge period
// ends Nov 21 00:00:02; a challenge on Nov 15 was upheld on Nov 20, so Nov
// 15 is stale and Nov 14 is not. In block 9,503,682 (Nov 21 00:00:07) Nov
// 14 is finalized at the start; Alice's claim on it succeeds; a reset of
// Nov 14 fails (it is finalized, so it is not stale: the handler's first
// check is ErrDistributionFinalized); a reset of Nov 15 succeeds; Bob's
// claim on Nov 15 fails, as it is not finalized.
func TestScenarioClaimsAndResetSameBlock(t *testing.T) {
	alice, bob := sample.AccAddress(), sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	defs := lc.Keeper.TypeDefinitions()
	tr14 := newRewardTree(t, defs, "network", "2026-11-14", []leafSpec{
		{recipient: alice, rewardType: "network.node.trust", amount: tokens(t, "18.17540564")},
		{recipient: bob, rewardType: "network.node.lite", amount: tokens(t, "6.05846854")},
	})
	tr15 := newRewardTree(t, defs, "network", "2026-11-15", []leafSpec{
		{recipient: bob, rewardType: "network.node.lite", amount: tokens(t, "12.11693709")},
		{recipient: alice, rewardType: "network.node.lite", amount: tokens(t, "1")},
	})
	lc.trees["2026-11-14"], lc.trees["2026-11-15"] = tr14, tr15
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-20T10:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
	requireTime(t, at(t, "2026-11-21T00:00:02Z"), lc.dist(t, "2026-11-14").ChallengePeriodEndTime)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-15").Status)
	ctx := lc.tx(t, "2026-11-20T10:00:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-15"))
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-11-15").Status)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
	// A STALE date pays nothing, whatever its approval.
	_, err := lc.claim(t, "2026-11-20T10:05:00Z", tr15.claim(bob, 0))
	require.ErrorIs(t, err, types.ErrDistributionNotFinalized)
	lc.run(t, at(t, "2026-11-20T11:00:02Z"), at(t, "2026-11-20T23:59:59Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)

	lc.height = 9_503_681
	ctx = lc.blockAtString(t, "2026-11-21T00:00:07Z")
	require.Equal(t, int64(9_503_682), ctx.BlockHeight())
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status, "finalized at the start of the block")

	_, err = lc.ms.Claim(ctx, tr14.claim(alice, 0))
	require.NoError(t, err, "1: Alice's Nov 14 claim")
	require.Equal(t, tr14.specs[0].amount, balance(lc.Fixture, alice))
	require.ErrorIs(t, lc.reset(ctx, "2026-11-14"), types.ErrDistributionFinalized, "2: Nov 14 is not stale")
	require.NoError(t, lc.reset(ctx, "2026-11-15"), "3: Nov 15 back to waiting")
	require.Equal(t, types.StatusWaiting, lc.dist(t, "2026-11-15").Status)
	_, err = lc.ms.Claim(ctx, tr15.claim(bob, 0))
	require.ErrorIs(t, err, types.ErrDistributionNotFinalized, "4: Bob's Nov 15 claim")
	require.True(t, balance(lc.Fixture, bob).IsZero())
	lc.roundTrip(t)
}

// The reset's third check (Technical reference 7.5): a STALE date with a
// claim chunk is refused with ErrRecordMismatch, though it has no claims
// record, and nothing changes. A finalized date can never be stale, so this is a second
// line of defence; the chunk is written by hand.
func TestResetRefusesDateWithClaimChunk(t *testing.T) {
	lc, second := staleFromApproved(t)
	key := collections.Join3("network", day(t, "2026-12-03"), uint64(7))
	bits := make([]byte, 32)
	bits[0] = 1
	require.NoError(t, lc.Keeper.ClaimChunks.Set(lc.Ctx, key, types.ClaimChunk{DistributionType: "network", Day: day(t, "2026-12-03"), Chunk: 7, Bits: bits}))
	ctx := lc.tx(t, "2026-12-08T11:00:00Z")
	err := lc.reset(ctx, "2026-12-03")
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.ErrorContains(t, err, "network 2026-12-03 is STALE, but a claim chunk of it was found")
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-12-03").Status, "nothing changes")
	require.NoError(t, lc.Keeper.ClaimChunks.Remove(lc.Ctx, key))
	// Without it the next check, the open challenge, is reached.
	require.ErrorIs(t, lc.reset(ctx, "2026-12-03"), types.ErrChallengesOpen)
	_ = second
}

// "Pausing and resuming" (c): Network Nov 18 and Nov 19 are finalized. Kim
// pauses Network from Nov 19 at Nov 27 11:00: claims on Nov 19 stop, claims
// on Nov 18 keep paying. The resume at Nov 27 13:00, with no extension,
// makes Nov 19's claims work again from the next transaction.
func TestScenarioPausedAfterFinalization(t *testing.T) {
	kim, b := sample.AccAddress(), sample.AccAddress()
	lc := newLiveChain(t, "2026-11-18", 1)
	defs := lc.Keeper.TypeDefinitions()
	tr18 := newRewardTree(t, defs, "network", "2026-11-18", []leafSpec{
		{recipient: b, rewardType: "network.node.lite", amount: tokens(t, "6.05846854")},
		{recipient: b, rewardType: "network.node.trust", amount: tokens(t, "12.11693709")},
	})
	tr19 := newRewardTree(t, defs, "network", "2026-11-19", []leafSpec{
		{recipient: b, rewardType: "network.node.lite", amount: tokens(t, "18.17540564")},
		{recipient: b, rewardType: "network.node.trust", amount: tokens(t, "1")},
	})
	lc.trees["2026-11-18"], lc.trees["2026-11-19"] = tr18, tr19
	grantPause(t, lc, kim)
	lc.run(t, at(t, "2026-11-19T00:00:02Z"), at(t, "2026-11-27T10:30:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-18").Status)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-19").Status)

	require.NoError(t, lc.pause(t, kim, "2026-11-27T11:00:00Z", "2026-11-19"))
	_, err := lc.claim(t, "2026-11-27T11:30:00Z", tr19.claim(b, 0))
	require.ErrorIs(t, err, types.ErrDistributionPaused)
	require.ErrorContains(t, err, "network 2026-11-19")
	// A paused date is not a reason a sender can skip (D-180 reworded): one
	// item on it fails the message, Nov 18's item with it, whatever skip
	// names; nothing is written.
	everyReason := []string{types.ReasonAlreadyPaid}
	for _, s := range [][]string{nil, everyReason} {
		ctx := lc.tx(t, "2026-11-27T11:31:00Z")
		writes := storeOps(t, lc.Fixture, func() { _, err = lc.ms.Claim(ctx, skip(claimOf(b, tr18.item(1), tr19.item(0)), s...)) })
		require.ErrorIs(t, err, types.ErrDistributionPaused, "skip %v", s)
		require.Empty(t, writes)
		require.Empty(t, ctx.EventManager().Events())
	}
	res, err := lc.claim(t, "2026-11-27T11:31:30Z", tr18.claim(b, 1))
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-18/1:PAID"}, outcomes(res))
	require.Equal(t, tr18.specs[1].amount, res.PaidTotal.Amount)
	_, err = lc.claim(t, "2026-11-27T11:32:00Z", tr18.claim(b, 0))
	require.NoError(t, err, "Nov 18 keeps paying")
	require.Equal(t, tr18.specs[0].amount.Add(tr18.specs[1].amount), balance(lc.Fixture, b))
	lc.roundTrip(t)

	require.NoError(t, lc.resume(t, "2026-11-27T13:00:00Z", "", nil))
	_, err = lc.claim(t, "2026-11-27T13:00:01Z", tr19.claim(b, 0))
	require.NoError(t, err, "Nov 19 pays again from the next transaction")
	require.Equal(t, tr18.specs[0].amount.Add(tr18.specs[1].amount).Add(tr19.specs[0].amount), balance(lc.Fixture, b))
	lc.roundTrip(t)
}

// grantPause gives signer distribution.pause for network.
func grantPause(t *testing.T, lc *liveChain, signer string) {
	t.Helper()
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, signer, []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause}}))
}

// "A double claim fails": Network Nov 14 has R = 48,213 leaves; B's leaf
// 4,117 is chunk 16, bit 21. B claims it at Nov 22 10:00 (minted, bit set);
// the same claim at 10:05 fails; of two copies of a claim for leaf 7,002 in
// one block the first mints and the second fails; two items for one leaf
// in one message fail with ErrDuplicateClaim. When the last leaf is
// claimed the date closes, and further claims fail on status alone.
func TestScenarioDoubleClaim(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a tree of 48,213 leaves")
	}
	b, c, filler := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	specs := fill(48_213, filler, "network.node.lite", 1)
	specs[4117] = leafSpec{recipient: b, rewardType: "network.node.trust", amount: tokens(t, "12.11693709")}
	specs[7002] = leafSpec{recipient: c, rewardType: "network.node.lite", amount: tokens(t, "6.05846854")}
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs)
	require.Equal(t, uint64(48_213), lc.dist(t, "2026-11-14").Summary.RewardCount)

	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(b, 4117))
	require.NoError(t, err)
	require.Equal(t, specs[4117].amount, balance(lc.Fixture, b))
	chunk, ok := chunkOf(t, lc, "network", "2026-11-14", 16)
	require.True(t, ok, "leaf 4,117 is in chunk 16")
	want := make([]byte, 32)
	want[2] = 1 << 5 // bit 21: byte 2, bit 5
	require.Equal(t, want, chunk.Bits)
	require.Equal(t, []bool{false, true, false}, claimedAt(t, lc, "2026-11-14", 4116, 4117, 4118))

	// A resend fails with ErrClaimAlreadyPaid; with claim.already_paid in skip it
	// succeeds, pays nothing, mints nothing (D-162, D-180).
	minted := lc.Bank.Minted
	_, err = lc.claim(t, "2026-11-22T10:05:00Z", tr.claim(sample.AccAddress(), 4117))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	res, err := lc.claim(t, "2026-11-22T10:05:00Z", skipPaid(tr.claim(sample.AccAddress(), 4117)))
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-14/4117:ALREADY_PAID claim.already_paid"}, outcomes(res))
	require.True(t, res.PaidTotal.Amount.IsZero())
	require.Equal(t, minted, lc.Bank.Minted)
	require.Equal(t, specs[4117].amount, balance(lc.Fixture, b))

	ctx := lc.tx(t, "2026-11-22T10:10:00Z")
	_, err = lc.ms.Claim(ctx, tr.claim(c, 7002))
	require.NoError(t, err, "the first copy")
	_, err = lc.ms.Claim(ctx, tr.claim(sample.AccAddress(), 7002))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid, "the second copy, in the same block, finds it paid")
	res, err = lc.ms.Claim(ctx, skipPaid(tr.claim(sample.AccAddress(), 7002)))
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-14/7002:ALREADY_PAID claim.already_paid"}, outcomes(res))
	require.Equal(t, specs[7002].amount, balance(lc.Fixture, c))

	_, err = lc.claim(t, "2026-11-22T10:11:00Z", tr.claim(c, 9000, 9001, 9000))
	require.ErrorIs(t, err, types.ErrDuplicateClaim)
	require.Equal(t, []bool{false, false}, claimedAt(t, lc, "2026-11-14", 9000, 9001))

	// Every other leaf, 500 a message.
	lc.setConfig(func(c *types.Config) { c.Limits.MaxClaimsPerMsg = 500 })
	var batch []int
	n := 0
	flush := func() {
		if len(batch) == 0 {
			return
		}
		n++
		_, err := lc.claim(t, "2026-11-23T00:00:00Z", tr.claim(filler, batch...))
		require.NoError(t, err)
		batch = batch[:0]
	}
	for i := range specs {
		if i == 4117 || i == 7002 {
			continue
		}
		batch = append(batch, i)
		if len(batch) == 500 {
			flush()
		}
	}
	flush()
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, uint64(48_213), lc.claims(t, "2026-11-14").ClaimedRewardCount)
	require.Equal(t, tr.total(), lc.claims(t, "2026-11-14").ClaimedRewardTotal)

	require.Equal(t, math.NewInt(48_211), balance(lc.Fixture, filler))
	require.Equal(t, tr.total(), mintedTotal(t, lc.Fixture))
	// A CLOSED date's rewards are all paid (D-180): no chunk is read.
	_, err = lc.claim(t, "2026-11-23T01:00:00Z", tr.claim(b, 4117))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	res, err = lc.claim(t, "2026-11-23T01:00:00Z", skipPaid(tr.claim(b, 4117)))
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-14/4117:ALREADY_PAID claim.already_paid"}, outcomes(res))
	lc.roundTrip(t)
}

// "A forged proof using an inner node fails": a rewards subtree of R = 5
// leaves L0 to L4. Every attempt fails, nothing is minted and no bit is
// set. With them, the proof checks the done-when list names: a wrong
// sibling, another tree's root, an index beyond R, a one-bit field change,
// and an over-long proof.
func TestScenarioForgedProof(t *testing.T) {
	r := sample.AccAddress()
	specs := []leafSpec{
		{recipient: r, rewardType: "network.node.lite", amount: tokens(t, "1")},
		{recipient: r, rewardType: "network.node.lite", amount: tokens(t, "2")},
		{recipient: r, rewardType: "network.node.lite", amount: tokens(t, "3")},
		{recipient: r, rewardType: "network.node.lite", amount: tokens(t, "4")},
		{recipient: r, rewardType: "network.node.trust", amount: tokens(t, "5")},
	}
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs)
	require.Len(t, tr.aunts[0], 3, "leaves 0 to 3 need 3 siblings")
	require.Len(t, tr.aunts[4], 1, "leaf 4 needs 1")
	h := func(i int) merkle.Word {
		enc, err := tr.leaves[i].Encode()
		require.NoError(t, err)
		return merkle.LeafHash(enc)
	}
	n01 := merkletest.InnerHash(h(0), h(1))
	n23 := merkletest.InnerHash(h(2), h(3))
	n0123 := merkletest.InnerHash(n01, n23)
	require.Equal(t, tr.root, merkletest.InnerHash(n0123, h(4)))
	d := lc.dist(t, "2026-11-14")
	summaryRoot, err := merkle.WordFromBytes(d.SummaryRoot)
	require.NoError(t, err)

	words := func(ws ...merkle.Word) [][]byte {
		out := make([][]byte, len(ws))
		for i, w := range ws {
			out[i] = w.Bytes()
		}
		return out
	}
	with := func(i int, change func(it *types.ClaimItem)) types.ClaimItem {
		it := tr.item(i)
		change(&it)
		return it
	}
	other := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", "2026-11-14", []leafSpec{specs[0], specs[1]})
	otherItem := other.item(0)

	for name, c := range map[string]struct {
		item types.ClaimItem
		want error
	}{
		// n23 sits where leaves 2 and 3 meet; presenting it as a leaf at
		// position 2 takes 2 siblings (n01, h4), but position 2 of 5 takes
		// 3, and the chain hashes L2's 288 bytes with 0x00, never n23.
		"inner node n23 as a leaf":    {with(2, func(it *types.ClaimItem) { it.Proof = words(n01, h(4)) }), types.ErrInvalidProof},
		"leaf 0 of a 2-leaf tree":     {with(0, func(it *types.ClaimItem) { it.Proof = words(h(1)) }), types.ErrInvalidProof},
		"against the joined root":     {with(4, func(it *types.ClaimItem) { it.Proof = words(n0123, summaryRoot) }), types.ErrInvalidProof},
		"summary root as a sibling":   {with(4, func(it *types.ClaimItem) { it.Proof = words(summaryRoot) }), types.ErrInvalidProof},
		"leaf 2 replayed at 3":        {with(2, func(it *types.ClaimItem) { it.Index = 3; it.Proof = tr.item(3).Proof }), types.ErrInvalidProof},
		"leaf 2's proof at 3":         {with(2, func(it *types.ClaimItem) { it.Index = 3 }), types.ErrInvalidProof},
		"wrong sibling":               {with(1, func(it *types.ClaimItem) { it.Proof[1] = h(3).Bytes() }), types.ErrInvalidProof},
		"sibling with one bit set":    {with(1, func(it *types.ClaimItem) { it.Proof[0][31] ^= 1 }), types.ErrInvalidProof},
		"another tree's root":         {otherItem, types.ErrInvalidProof},
		"index beyond R":              {with(4, func(it *types.ClaimItem) { it.Index = 5 }), types.ErrIndexOutOfRange},
		"amount one unit more":        {with(3, func(it *types.ClaimItem) { it.Amount = it.Amount.AddRaw(1) }), types.ErrInvalidProof},
		"another recipient":           {with(3, func(it *types.ClaimItem) { it.Recipient = sample.AccAddress() }), types.ErrInvalidProof},
		"another reward type":         {with(3, func(it *types.ClaimItem) { it.RewardType = "network.node.trust" }), types.ErrInvalidProof},
		"another date":                {with(3, func(it *types.ClaimItem) { it.Date = "2026-11-15" }), types.ErrDistributionNotFinalized},
		"one aunt too many":           {with(4, func(it *types.ClaimItem) { it.Proof = append(it.Proof, h(0).Bytes()) }), types.ErrInvalidProof},
		"one aunt too few":            {with(0, func(it *types.ClaimItem) { it.Proof = it.Proof[:2] }), types.ErrInvalidProof},
		"over max_proof_depth aunts":  {with(0, func(it *types.ClaimItem) { it.Proof = make([][]byte, 41); fillWords(it.Proof) }), types.ErrInvalidProof},
		"an aunt of 31 bytes":         {with(0, func(it *types.ClaimItem) { it.Proof[0] = it.Proof[0][:31] }), types.ErrInvalidProof},
		"attributes on a plain leaf":  {with(0, func(it *types.ClaimItem) { it.Attributes = []string{"2026-10-21"} }), types.ErrInvalidAttributes},
		"unknown reward type":         {with(0, func(it *types.ClaimItem) { it.RewardType = "network.node.nano" }), types.ErrUnknownRewardType},
		"other type's reward type":    {with(0, func(it *types.ClaimItem) { it.RewardType = "staking.standard" }), types.ErrUnknownRewardType},
		"proof of the valid leaf one": {with(0, func(it *types.ClaimItem) { it.Proof = tr.item(1).Proof }), types.ErrInvalidProof},
	} {
		_, err := lc.claim(t, "2026-11-22T10:00:00Z", claimOf(r, c.item))
		require.ErrorIs(t, err, c.want, name)
	}
	require.True(t, balance(lc.Fixture, r).IsZero(), "nothing minted")
	require.True(t, mintedTotal(t, lc.Fixture).IsZero())
	require.Equal(t, []bool{false, false, false, false, false}, claimedAt(t, lc, "2026-11-14", 0, 1, 2, 3, 4), "no bit set")
	// The honest claims all pass.
	_, err = lc.claim(t, "2026-11-22T11:00:00Z", tr.claim(r, 0, 1, 2, 3, 4))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
}

func fillWords(p [][]byte) {
	for i := range p {
		p[i] = make([]byte, 32)
	}
}

// heldTypes are the lifecycle types with a third network reward type,
// network.node.nano, whose leaves may carry an issued date (an optional
// field) and which the network's own claim check holds (holdCheck).
func heldTypes(t testing.TB, start string) []keepertest.Type {
	ts := lifecycleTypes(t, start)
	ts[0].RewardTypes = append(ts[0].RewardTypes, types.AlgorithmRewardType{
		Id:              "network.node.nano",
		AttributeFields: []types.AttributeField{{Name: "issued", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE, Optional: true}},
	})
	return ts
}

// reasonHeld is holdCheck's reason for a held nano reward and reasonWallet
// its reason for a recipient on a wallet hold, which is a network's own code
// (D-204); reasonExtra and reasonOther are the other reasons it lists,
// which tests give through Extra.
const (
	reasonHeld   = "example.claim.license_held"
	reasonWallet = "example.claim.wallet_hold"
	reasonExtra  = "example.claim.extra"
	reasonOther  = "example.claim.other"
)

// holdCheck is a network's own claim check, as a test network writes one
// (D-179): a network.node.nano reward with an issued date is held until
// Released names its recipient and date ("recipient/date"). Algorithms,
// when set, are the algorithms it holds under; others pass. It writes a
// key to the module's store on every call, to show the write is thrown
// away. Calls counts the calls and Seen keeps what it was given; Err, when
// set, is returned; Extra, when set, is added to every reward's reasons;
// HeldExtra, when set, is added after reasonHeld to a held reward's.
// HeldWallets, as a network's own wallet holds would (D-204), makes every
// reward of a recipient it names ineligible with reasonWallet, before any
// other reason.
type holdCheck struct {
	HeldExtra   []string
	HeldWallets map[string]bool
	Released    map[string]bool
	Algorithms  map[uint32]bool
	Calls       int
	Seen        []types.ClaimReward
	Err         error
	Extra       []string
	store       func(ctx context.Context) storetypes.KVStore
}

// useHoldCheck gives the chain's keeper a holdCheck.
func useHoldCheck(lc *liveChain) *holdCheck {
	h := &holdCheck{Released: map[string]bool{}, HeldWallets: map[string]bool{}, store: func(ctx context.Context) storetypes.KVStore {
		return lc.KVStore(sdk.UnwrapSDKContext(ctx))
	}}
	lc.SetClaimCheck(h)
	lc.ms = newMsgServer(lc.Fixture)
	return h
}

// claimCheckOf is the chain's holdCheck.
func claimCheckOf(lc *liveChain) *holdCheck { return lc.ClaimCheck.(*holdCheck) }

// holdCheckKey is the key holdCheck writes, under a network prefix.
var holdCheckKey = []byte{types.FirstNetworkPrefix, 'h'}

// Reasons implements types.ClaimCheck: every reason it may give.
func (h *holdCheck) Reasons() []string {
	return []string{reasonHeld, reasonWallet, reasonExtra, reasonOther}
}

// CheckClaim implements types.ClaimCheck.
func (h *holdCheck) CheckClaim(ctx context.Context, r types.ClaimReward) ([]string, error) {
	h.Calls++
	h.Seen = append(h.Seen, r)
	if h.store != nil {
		h.store(ctx).Set(holdCheckKey, []byte{1})
	}
	if h.Err != nil {
		return nil, h.Err
	}
	var reasons []string
	if h.HeldWallets[r.Recipient.String()] {
		reasons = append(reasons, reasonWallet)
	}
	reasons = append(reasons, h.Extra...)
	if r.RewardType != "network.node.nano" || (h.Algorithms != nil && !h.Algorithms[r.Algorithm]) {
		return reasons, nil
	}
	if issued, ok := r.Attributes["issued"]; ok && !h.Released[r.Recipient.String()+"/"+issued] {
		reasons = append(reasons, reasonHeld)
		reasons = append(reasons, h.HeldExtra...)
	}
	return reasons, nil
}

// "A held reward, before and after the hold is released", with the hold in
// the network's own claim check (D-179): Network Nov 14 is finalized, and
// operator B has three nano leaves, 4,117 with no issued date (12.11693709),
// 4,118 issued 2026-10-21 (18.17540564) and 4,119 issued 2026-10-31
// (6.05846854). Neither hold is released. 4,117 mints at Nov 22 10:00;
// 4,118 fails at 10:01 with ErrClaimIneligible, nothing minted; the
// 2026-10-21 hold is released; 4,118 mints at Dec 3 14:05; 4,119 fails at
// 14:06.
func TestScenarioHeldReward(t *testing.T) {
	b, filler := sample.AccAddress(), sample.AccAddress()
	specs := fill(4120, filler, "network.node.lite", 1)
	specs[4117] = leafSpec{recipient: b, rewardType: "network.node.nano", amount: tokens(t, "12.11693709"), attrs: []string{""}}
	specs[4118] = leafSpec{recipient: b, rewardType: "network.node.nano", amount: tokens(t, "18.17540564"), attrs: []string{"2026-10-21"}}
	specs[4119] = leafSpec{recipient: b, rewardType: "network.node.nano", amount: tokens(t, "6.05846854"), attrs: []string{"2026-10-31"}}
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs, heldTypes(t, "2026-11-14")...)
	h := useHoldCheck(lc)

	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(b, 4117))
	require.NoError(t, err, "no date, so not held")
	require.Equal(t, 1, h.Calls)
	require.Empty(t, h.Seen[0].Attributes, "an optional field with no value is left out")
	require.Equal(t, specs[4117].amount, balance(lc.Fixture, b))

	_, err = lc.claim(t, "2026-11-22T10:01:00Z", tr.claim(b, 4118))
	require.ErrorIs(t, err, types.ErrClaimIneligible)
	require.ErrorContains(t, err, "1 of 1 rewards can't be paid: network 2026-11-14 index 4118 ("+reasonHeld+")")
	require.Equal(t, specs[4117].amount, balance(lc.Fixture, b), "nothing minted")
	require.Equal(t, map[string]string{"issued": "2026-10-21"}, h.Seen[1].Attributes)
	require.Equal(t, uint32(1), h.Seen[1].Algorithm)
	require.Equal(t, specs[4118].amount, h.Seen[1].Amount)
	require.Nil(t, lc.KVStore(lc.Ctx).Get(holdCheckKey), "the check's write is thrown away")

	h.Released[b+"/2026-10-21"] = true
	_, err = lc.claim(t, "2026-12-03T14:05:00Z", tr.claim(b, 4118))
	require.NoError(t, err)
	require.Equal(t, specs[4117].amount.Add(specs[4118].amount), balance(lc.Fixture, b))

	_, err = lc.claim(t, "2026-12-03T14:06:00Z", tr.claim(b, 4119))
	require.ErrorIs(t, err, types.ErrClaimIneligible, "hold still in force")
	require.Equal(t, []bool{true, true, false}, claimedAt(t, lc, "2026-11-14", 4117, 4118, 4119))
	lc.roundTrip(t)

	h.Released[b+"/2026-10-31"] = true
	_, err = lc.claim(t, "2026-12-03T14:07:00Z", tr.claim(b, 4119))
	require.NoError(t, err)
}
