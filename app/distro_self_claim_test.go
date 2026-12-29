package app

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle/merkletest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// useSelfClaims turns fee_exemptions.self_claims on for the apps the test
// builds after it, so the app's gate lists MsgClaim (D-203).
func useSelfClaims(t *testing.T) {
	t.Helper()
	prev := distroConfig
	t.Cleanup(func() { distroConfig = prev })
	distroConfig = func() distrotypes.Config {
		c := prev()
		c.FeeExemptions.SelfClaims = true
		return c
	}
}

// ownTreeSlots is the number of rewards an ownTree has: one at each of
// the indexes 0, 256, 512 and 768 of a tree of 2^32 leaves.
const ownTreeSlots = 4

// ownTreeCount is an ownTree's reward count, the largest a tree may have
// under this app's limits.max_proof_depth of 32: every proof has 32 aunts.
const ownTreeCount = uint64(1) << 32

// ownTree is a rewards tree of one network date with a reward count of
// ownTreeCount, of which only ownTreeSlots leaves are real: slot j is the
// leaf at index 256*j, so each is in a claim chunk of its own and every
// proof has 32 aunts, the longest this app accepts. The rest of the tree
// is random hashes.
type ownTree struct {
	date       string
	recipients []sdk.AccAddress
	amounts    []math.Int
	types      []string
	root       merkle.Word
	aunts      [][]merkle.Word
}

func randomWord(t *testing.T) merkle.Word {
	var w merkle.Word
	_, err := rand.Read(w[:])
	require.NoError(t, err)
	return w
}

// newOwnTree builds the tree of date paying recipients[j] amount in slot
// j, of type network.node.lite in even slots and network.node.trust in odd
// ones. Each proof is checked with the module's own verifier.
func newOwnTree(t *testing.T, date string, recipients []sdk.AccAddress, amount math.Int) *ownTree {
	t.Helper()
	require.Len(t, recipients, ownTreeSlots)
	day, err := distrotypes.DayFromDate(date)
	require.NoError(t, err)
	tr := &ownTree{date: date, recipients: recipients}
	leaves := make([]merkle.RewardLeaf, ownTreeSlots)
	// Each slot's subtree of 256 leaves, with random aunts below it.
	sub := make([]merkle.Word, ownTreeSlots)
	low := make([][]merkle.Word, ownTreeSlots)
	for j, r := range recipients {
		rt := []string{"network.node.lite", "network.node.trust"}[j%2]
		w, err := merkle.AddressWord(r)
		require.NoError(t, err)
		leaves[j] = merkle.RewardLeaf{ChainIDHash: distrotypes.ChainIDHash(testChainID), DistributionTypeID: merkle.TypeIDWord("network"),
			Day: uint64(day), Index: uint64(256 * j), Recipient: w, RewardTypeID: merkle.TypeIDWord(rt), Amount: amount.BigInt()}
		tr.amounts, tr.types = append(tr.amounts, amount), append(tr.types, rt)
		enc, err := leaves[j].Encode()
		require.NoError(t, err)
		h := merkle.LeafHash(enc)
		for range 8 {
			a := randomWord(t)
			low[j] = append(low[j], a)
			h = merkletest.InnerHash(h, a)
		}
		sub[j] = h
	}
	pair := []merkle.Word{merkletest.InnerHash(sub[0], sub[1]), merkletest.InnerHash(sub[2], sub[3])}
	h := merkletest.InnerHash(pair[0], pair[1])
	var high []merkle.Word
	for range 32 - 10 {
		a := randomWord(t)
		high = append(high, a)
		h = merkletest.InnerHash(h, a)
	}
	tr.root = h
	for j := range recipients {
		aunts := append([]merkle.Word{}, low[j]...)
		aunts = append(aunts, sub[j^1], pair[1-j/2])
		aunts = append(aunts, high...)
		require.Len(t, aunts, 32)
		require.NoError(t, merkle.VerifyRewardProof(tr.root, ownTreeCount, leaves[j], aunts))
		tr.aunts = append(tr.aunts, aunts)
	}
	return tr
}

// item is the claim item of slot j.
func (tr *ownTree) item(j int) distrotypes.ClaimItem {
	proof := make([][]byte, len(tr.aunts[j]))
	for i, a := range tr.aunts[j] {
		proof[i] = a.Bytes()
	}
	return distrotypes.ClaimItem{DistributionType: "network", Date: tr.date, Index: uint64(256 * j),
		Recipient: tr.recipients[j].String(), RewardType: tr.types[j], Amount: tr.amounts[j], Proof: proof}
}

// totals is the vote's reward-type totals for tr.
func (tr *ownTree) totals() []distrotypes.RewardTypeAmount {
	sum := map[string]math.Int{"network.node.lite": math.ZeroInt(), "network.node.trust": math.ZeroInt()}
	for j, a := range tr.amounts {
		sum[tr.types[j]] = sum[tr.types[j]].Add(a)
	}
	return []distrotypes.RewardTypeAmount{
		{RewardType: "network.node.lite", Amount: sum["network.node.lite"]},
		{RewardType: "network.node.trust", Amount: sum["network.node.trust"]},
	}
}

// claimOf is a claim by claimer of the given slots of trees, in order.
func claimOf(claimer sdk.AccAddress, items ...distrotypes.ClaimItem) *distrotypes.MsgClaim {
	return &distrotypes.MsgClaim{Claimer: claimer.String(), Items: items}
}

// voteOwnDates votes n network dates from voteDate on, one a day, each with
// an ownTree paying recipients amount, and runs the chain until every one
// is finalized. The fixture must be newVotingAppFixture's, at voteDate's
// first voting block, and voter must carry the vote alone.
func (f *appFixture) voteOwnDates(t *testing.T, voter appVoter, recipients []sdk.AccAddress, n int, amount math.Int) []*ownTree {
	t.Helper()
	first, err := distrotypes.DayFromDate(voteDate)
	require.NoError(t, err)
	var trees []*ownTree
	for i := range n {
		date := distrotypes.DateFromDay(first + uint32(i))
		if i > 0 {
			f.toNextDay(t)
			f.nextBlock(t)
		}
		require.Equal(t, distrotypes.StatusVoting, f.distribution(t, "network", date).Status, date)
		tr := newOwnTree(t, date, recipients, amount)
		m := votetest.New(voter.agent.addr.String(), "network", date, 1, 1, f.snapshotHeight(t, date), "own", tr.totals()...)
		m.RewardsRoot = tr.root.Bytes()
		m.Summary.RewardCount = ownTreeCount
		res := f.zeroFee(t, voter.agent, votetest.Seal(f.inAppDenom(m), testChainID, 3))
		require.Zero(t, res.Code, "%s: %s", date, res.Log)
		trees = append(trees, tr)
	}
	last := trees[len(trees)-1].date
	for i := 0; i < 40 && f.distribution(t, "network", last).Status != distrotypes.StatusFinalized; i++ {
		f.time = f.time.Add(12 * time.Hour)
		f.nextBlock(t)
	}
	for _, tr := range trees {
		require.Equal(t, distrotypes.StatusFinalized, f.distribution(t, "network", tr.date).Status, tr.date)
	}
	return trees
}

// newClaimer is an account of key type kt that exists on chain, with no
// public key and no funds.
func (f *appFixture) newClaimer(t *testing.T, kt keyType) testAccount {
	t.Helper()
	a := kt.gen(t)
	ctx := f.uncachedCtx()
	f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, a.addr))
	f.nextBlock(t)
	return a
}

// freeClaimKeys counts the keys in the distro module's transient store on
// ctx: FreeClaimRewards is its only content.
func (f *appFixture) freeClaimKeys(ctx sdk.Context) int {
	it := ctx.TransientStore(f.app.GetTKey(distrotypes.TransientStoreKey)).Iterator(nil, nil)
	defer it.Close()
	n := 0
	for ; it.Valid(); it.Next() {
		n++
	}
	return n
}

// TestDistroSelfClaims runs zero-fee claims of the sender's own rewards
// (D-203) through the real app, its ante chain and its gate, with
// fee_exemptions.self_claims on. Two network dates are voted, each paying
// a, b, c and d one reward (slots 0 to 3).
func TestDistroSelfClaims(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	useSelfClaims(t)
	f := newVotingAppFixture(t)
	claimURL := sdk.MsgTypeURL(&distrotypes.MsgClaim{})
	require.True(t, f.app.FeeExemptGate.IsFeeExempt(claimURL))
	denom := f.app.DistroKeeper.GetConfig().RewardDenom
	bal := func(a sdk.AccAddress) math.Int { return f.app.BankKeeper.GetBalance(f.queryCtx(), a, denom).Amount }
	seq := func(a testAccount) uint64 {
		acc := f.app.AccountKeeper.GetAccount(f.queryCtx(), a.addr)
		return acc.GetSequence()
	}

	voter := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, voter.operator.addr, 100)
	a, b, c, d := f.newClaimer(t, keyTypes[0]), f.newClaimer(t, keyTypes[1]), f.newClaimer(t, keyTypes[0]), f.newClaimer(t, keyTypes[0])
	payer := newTestAccount()
	ctx := f.uncachedCtx()
	f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, payer.addr))
	f.nextBlock(t)
	f.fund(t, payer.addr)
	amount := math.NewIntWithDecimal(1, 18)
	trees := f.voteOwnDates(t, voter, []sdk.AccAddress{a.addr, b.addr, c.addr, d.addr}, 3, amount)
	d0, d1, d2 := trees[0], trees[1], trees[2]

	zeroFeeTx := func(signer testAccount, offset uint64, msgs ...sdk.Msg) []byte {
		return f.signTxWith(t, signOpts{seqOffset: offset}, signer, f.gasLimit(t, msgs...), nil, msgs...)
	}
	paidTx := func(signer testAccount, offset uint64, msgs ...sdk.Msg) []byte {
		return f.signTxWith(t, signOpts{seqOffset: offset}, signer, paidGas, f.paidFee(paidGas), msgs...)
	}

	t.Run("copies in one block: only the first is admitted; another reward is admitted beside it", func(t *testing.T) {
		own := claimOf(a.addr, d0.item(0))
		before := bal(a.addr)
		res := f.nextBlock(t,
			zeroFeeTx(a, 0, own), zeroFeeTx(a, 1, own), zeroFeeTx(a, 2, own),
			zeroFeeTx(b, 0, claimOf(b.addr, d0.item(1))))
		require.Zero(t, res[0].Code, res[0].Log)
		// The second copy, with the next sequence, fails at admission: its
		// reward is paid. Its sequence is not used, so the third fails the
		// sequence check.
		requireCode(t, distrotypes.ErrClaimAlreadyPaid, res[1].Code, res[1].Codespace, res[1].Log)
		requireCode(t, sdkerrors.ErrWrongSequence, res[2].Code, res[2].Codespace, res[2].Log)
		require.Zero(t, res[3].Code, res[3].Log)
		require.Equal(t, before.Add(amount), bal(a.addr), "paid once")
		require.Equal(t, amount, bal(b.addr))
		require.Equal(t, uint64(1), seq(a))
		t.Logf("zero-fee self-claim of one item, depth 32: %d gas used of %d declared; refused copy %d gas", res[0].GasUsed, res[0].GasWanted, res[1].GasUsed)
		// The list is gone after the block.
		require.Zero(t, f.freeClaimKeys(f.uncachedCtx()))
	})

	t.Run("copies in CheckTx: refused until the next block; the list is empty in the next block", func(t *testing.T) {
		own := claimOf(a.addr, d1.item(0))
		first := zeroFeeTx(a, 0, own)
		r := f.checkTx(t, first)
		require.Zero(t, r.Code, r.Log)
		// A copy with the next sequence, in the same mempool: its reward is
		// in FreeClaimRewards. (The fixture signs with the check state's
		// sequence, which the first has already moved on.)
		r = f.checkTx(t, zeroFeeTx(a, 0, own))
		requireCode(t, distrotypes.ErrClaimAlreadyPaid, r.Code, r.Codespace, r.Log)
		// The same with claim.already_paid in skip: it would pay nothing.
		skipping := claimOf(a.addr, d1.item(0))
		skipping.Skip = []string{distrotypes.ReasonAlreadyPaid}
		r = f.checkTx(t, zeroFeeTx(a, 0, skipping))
		requireCode(t, distrotypes.ErrClaimAlreadyPaid, r.Code, r.Codespace, r.Log)
		require.Contains(t, r.Log, "a zero-fee claim must pay at least one reward")
		// A block without it: the check state starts again, so the same
		// claim is admitted again.
		f.nextBlock(t)
		require.Zero(t, f.freeClaimKeys(f.uncachedCtx()))
		r = f.checkTx(t, first)
		require.Zero(t, r.Code, r.Log)
		// And then delivered.
		res := f.nextBlock(t, first)
		require.Zero(t, res[0].Code, res[0].Log)
		require.Equal(t, amount.MulRaw(2), bal(a.addr))
	})

	t.Run("not admitted", func(t *testing.T) {
		before := seq(a)
		paysNothing := claimOf(a.addr, d0.item(0))
		paysNothing.Skip = []string{distrotypes.ReasonAlreadyPaid}
		res := f.nextBlock(t, zeroFeeTx(a, 0, paysNothing))[0]
		requireCode(t, distrotypes.ErrClaimAlreadyPaid, res.Code, res.Codespace, res.Log)
		require.Contains(t, res.Log, "a zero-fee claim must pay at least one reward")

		// Someone else's reward, alone or beside the claimer's own.
		res = f.nextBlock(t, zeroFeeTx(a, 0, claimOf(a.addr, d2.item(2))))[0]
		requireCode(t, distrotypes.ErrFeeExemptClaimForOthers, res.Code, res.Codespace, res.Log)
		require.Equal(t, uint32(1176), res.Code)
		res = f.nextBlock(t, zeroFeeTx(a, 0, claimOf(a.addr, d2.item(0), d2.item(2))))[0]
		requireCode(t, distrotypes.ErrFeeExemptClaimForOthers, res.Code, res.Codespace, res.Log)

		// A bad proof.
		bad := d2.item(0)
		bad.Proof[5] = append([]byte{}, bad.Proof[5]...)
		bad.Proof[5][0] ^= 1
		res = f.nextBlock(t, zeroFeeTx(a, 0, claimOf(a.addr, bad)))[0]
		requireCode(t, distrotypes.ErrInvalidProof, res.Code, res.Codespace, res.Log)

		// Two MsgClaims: one per zero-fee transaction.
		two := []sdk.Msg{claimOf(a.addr, d2.item(0)), claimOf(a.addr, d0.item(0))}
		res = f.nextBlock(t, f.signTx(t, a, f.gasLimit(t, two...), nil, two...))[0]
		requireCode(t, sdkerrors.ErrTooManySignatures, res.Code, res.Codespace, res.Log)
		require.Contains(t, res.Log, "zero-fee tx carries more than 1 "+claimURL)

		// None of them was charged or used a sequence, and nothing was paid.
		require.Equal(t, before, seq(a))
		require.Equal(t, amount.MulRaw(2), bal(a.addr))
		require.Zero(t, f.freeClaimKeys(f.uncachedCtx()))
	})

	t.Run("a paid claim and a zero-fee claim for one reward in one block", func(t *testing.T) {
		// Zero-fee first: it is admitted and pays; the paid claim after it
		// fails as already paid and its fee is kept.
		payerBefore := f.app.BankKeeper.GetBalance(f.queryCtx(), payer.addr, evmDenom()).Amount
		res := f.nextBlock(t,
			zeroFeeTx(c, 0, claimOf(c.addr, d0.item(2))),
			paidTx(payer, 0, claimOf(payer.addr, d0.item(2))))
		require.Zero(t, res[0].Code, res[0].Log)
		requireCode(t, distrotypes.ErrClaimAlreadyPaid, res[1].Code, res[1].Codespace, res[1].Log)
		require.Equal(t, amount, bal(c.addr))
		require.True(t, f.app.BankKeeper.GetBalance(f.queryCtx(), payer.addr, evmDenom()).Amount.LT(payerBefore), "the paid claim paid its fee")

		// Paid first: it pays d's reward; the zero-fee claim after it,
		// admitted in CheckTx before the block, is refused at admission in
		// the block, as its only reward is paid: it is not charged and its
		// sequence is not used.
		own := zeroFeeTx(d, 0, claimOf(d.addr, d0.item(3)))
		r := f.checkTx(t, own)
		require.Zero(t, r.Code, r.Log)
		res = f.nextBlock(t,
			paidTx(payer, 0, claimOf(payer.addr, d0.item(3))),
			own)
		require.Zero(t, res[0].Code, res[0].Log)
		requireCode(t, distrotypes.ErrClaimAlreadyPaid, res[1].Code, res[1].Codespace, res[1].Log)
		require.Equal(t, amount, bal(d.addr), "paid once, by the paid claim")
		require.Zero(t, seq(d))
		t.Logf("zero-fee claim refused at admission in a block: %d gas used, no fee", res[1].GasUsed)
	})

	t.Run("the paid path is unchanged: a claim for others pays the fee", func(t *testing.T) {
		res := f.nextBlock(t, paidTx(payer, 0, claimOf(payer.addr, d1.item(1), d1.item(2))))[0]
		require.Zero(t, res.Code, res.Log)
		require.Equal(t, amount.MulRaw(2), bal(b.addr))
		// A zero-fee claim for others never reaches the handler.
		res = f.nextBlock(t, zeroFeeTx(payer, 0, claimOf(payer.addr, d1.item(3))))[0]
		requireCode(t, distrotypes.ErrFeeExemptClaimForOthers, res.Code, res.Codespace, res.Log)
	})
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(f.queryCtx()))
}

// TestDistroSelfClaimsOff: with fee_exemptions.self_claims off, as in this
// app, the gate does not list MsgClaim, so a zero-fee claim of the sender's
// own reward is refused for its fee, as before D-203, and never reaches
// admission; the same claim paying a fee is paid.
func TestDistroSelfClaimsOff(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newVotingAppFixture(t)
	require.False(t, f.app.DistroKeeper.GetConfig().FeeExemptions.SelfClaims)
	require.False(t, f.app.FeeExemptGate.IsFeeExempt(sdk.MsgTypeURL(&distrotypes.MsgClaim{})))
	voter := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, voter.operator.addr, 100)
	a := f.newClaimer(t, keyTypes[0])
	f.fund(t, a.addr)
	others := []sdk.AccAddress{newTestAccount().addr, newTestAccount().addr, newTestAccount().addr}
	tr := f.voteOwnDates(t, voter, append([]sdk.AccAddress{a.addr}, others...), 1, math.NewIntWithDecimal(1, 18))[0]
	own := claimOf(a.addr, tr.item(0))
	res := f.nextBlock(t, f.signTx(t, a, 1_000_000, nil, own))[0]
	requireCode(t, sdkerrors.ErrInsufficientFee, res.Code, res.Codespace, res.Log)
	r := f.checkTx(t, f.signTx(t, a, 1_000_000, nil, own))
	requireCode(t, sdkerrors.ErrInsufficientFee, r.Code, r.Codespace, r.Log)
	res = f.paid(t, a, own)
	require.Zero(t, res.Code, res.Log)
	require.Zero(t, f.freeClaimKeys(f.uncachedCtx()))
}

// TestDistroFeeExemptionsMustMatchTheGate: each value of fee_exemptions
// must match the app's gate, or the node refuses to start, naming the
// value. Four mismatches, on an app with both values off and one with both
// on; the app's own gate passes in both.
func TestDistroFeeExemptionsMustMatchTheGate(t *testing.T) {
	start := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	gate := func(t *testing.T, app *NodelabsApp, msgs []feeexempt.Message) *feeexemptante.Gate {
		g, err := feeexemptante.NewGate(app.FeeExemptGate.Options(),
			feeexemptante.Registration{Messages: networktypes.FeeExemptMessages(), Admission: app.NetworkKeeper},
			feeexemptante.Registration{Messages: msgs, Admission: app.DistroKeeper})
		require.NoError(t, err)
		return g
	}
	check := func(t *testing.T, app *NodelabsApp, g *feeexemptante.Gate, want string) {
		t.Helper()
		app.DistroKeeper.SetFeeExemptChecker(g)
		ctx, _ := blockCtx(app, 1, start).CacheContext()
		err := app.DistroKeeper.InitGenesis(ctx, distrotypes.DefaultGenesis())
		if want == "" {
			require.NoError(t, err)
			return
		}
		require.ErrorIs(t, err, distrotypes.ErrInvalidConfig)
		require.ErrorContains(t, err, want)
	}
	vote := distrotypes.RequiredFeeExemptMessages()
	agents := distrotypes.OptionalFeeExemptMessages()
	claims := distrotypes.SelfClaimFeeExemptMessages()
	join := func(lists ...[]feeexempt.Message) []feeexempt.Message {
		var out []feeexempt.Message
		for _, l := range lists {
			out = append(out, l...)
		}
		return out
	}

	off := newTestApp(t)
	check(t, off, off.FeeExemptGate, "")
	check(t, off, gate(t, off, join(vote, claims)), "fee_exemptions.self_claims is off")
	check(t, off, gate(t, off, join(vote, agents)), "fee_exemptions.voting_agent_messages is off")

	prev := distroConfig
	t.Cleanup(func() { distroConfig = prev })
	distroConfig = func() distrotypes.Config {
		c := prev()
		c.FeeExemptions = distrotypes.FeeExemptionsConfig{SelfClaims: true, VotingAgentMessages: true}
		return c
	}
	on := newTestApp(t)
	check(t, on, on.FeeExemptGate, "")
	check(t, on, gate(t, on, join(vote, agents)), "fee_exemptions.self_claims is on")
	check(t, on, gate(t, on, join(vote, claims)), "fee_exemptions.voting_agent_messages is on")
}

// TestDistroSelfClaimOutOfGasIsFreeKnownLimit pins a known limit of
// zero-fee claims (D-203), as today's behaviour: a zero-fee claim of the
// sender's own reward that declares enough gas for the ante chain,
// admission included, but too little for its handler passes admission,
// runs out of gas in its handler and fails in the block with no fee taken.
// Its sequence is used (the ante chain's writes are kept), its reward stays
// unpaid, and FreeClaimRewards is empty again in the next block, so the
// same sender can do it again there with its next sequence: one free
// failing transaction per unpaid reward per block, each taking block space
// and up to its declared gas. The design gives claims no limit (D-203):
// there is no allowance, as votes have, and no gas floor. A claim with
// enough gas then pays the reward.
func TestDistroSelfClaimOutOfGasIsFreeKnownLimit(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	useSelfClaims(t)
	f := newVotingAppFixture(t)
	denom := f.app.DistroKeeper.GetConfig().RewardDenom
	voter := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, voter.operator.addr, 100)
	a := f.newClaimer(t, keyTypes[0])
	others := []sdk.AccAddress{newTestAccount().addr, newTestAccount().addr, newTestAccount().addr}
	amount := math.NewIntWithDecimal(1, 18)
	tr := f.voteOwnDates(t, voter, append([]sdk.AccAddress{a.addr}, others...), 1, amount)[0]
	own := claimOf(a.addr, tr.item(0))
	bal := func() math.Int { return f.app.BankKeeper.GetBalance(f.queryCtx(), a.addr, denom).Amount }
	feeBal := func() math.Int { return f.app.BankKeeper.GetBalance(f.queryCtx(), a.addr, evmDenom()).Amount }
	seq := func() uint64 { return f.app.AccountKeeper.GetAccount(f.queryCtx(), a.addr).GetSequence() }

	// selfClaimShortGas covers the ante chain of this claim, admission
	// included, but not its handler.
	const selfClaimShortGas = 100_000
	for block := range 2 {
		before := seq()
		res := f.nextBlock(t, f.signTx(t, a, selfClaimShortGas, nil, own))[0]
		requireCode(t, sdkerrors.ErrOutOfGas, res.Code, res.Codespace, res.Log)
		require.Equal(t, before+1, seq(), "block %d: the sequence is used", block)
		require.True(t, bal().IsZero(), "block %d: the reward is unpaid", block)
		require.True(t, feeBal().IsZero(), "block %d: no fee taken", block)
		require.Zero(t, f.freeClaimKeys(f.uncachedCtx()), "block %d: FreeClaimRewards is empty after the block", block)
		t.Logf("block %d: zero-fee self-claim out of gas in its handler: declared %d, used %d gas, no fee", block, res.GasWanted, res.GasUsed)
	}
	res := f.zeroFee(t, a, own)
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, amount, bal())
	t.Logf("with its limit declared (%d) it pays: used %d gas", res.GasWanted, res.GasUsed)
}
