package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle/merkletest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// appTree is a real rewards tree of network voteDate for the test chain.
type appTree struct {
	date       string
	recipients []sdk.AccAddress
	amounts    []math.Int
	types      []string
	root       merkle.Word
	aunts      [][]merkle.Word
}

func newAppTree(t *testing.T, n int) *appTree {
	t.Helper()
	return newAppTreeOn(t, n, voteDate)
}

// newAppTreeOn is newAppTree for network date.
func newAppTreeOn(t *testing.T, n int, date string) *appTree {
	t.Helper()
	tr := &appTree{date: date}
	var leaves []merkle.RewardLeaf
	people := []sdk.AccAddress{newTestAccount().addr, newTestAccount().addr, newTestAccount().addr}
	for i := 0; i < n; i++ {
		r := people[i%len(people)]
		amt := math.NewIntWithDecimal(int64(1+i), 16)
		rt := []string{"network.node.lite", "network.node.trust"}[i%2]
		w, err := merkle.AddressWord(r)
		require.NoError(t, err)
		leaves = append(leaves, merkle.RewardLeaf{ChainIDHash: distrotypes.ChainIDHash(testChainID), DistributionTypeID: merkle.TypeIDWord("network"),
			Day: uint64(dayOf(t, date)), Index: uint64(i), Recipient: w, RewardTypeID: merkle.TypeIDWord(rt), Amount: amt.BigInt()})
		tr.recipients, tr.amounts, tr.types = append(tr.recipients, r), append(tr.amounts, amt), append(tr.types, rt)
	}
	var err error
	tr.root, tr.aunts, err = merkletest.RewardsTree(leaves)
	require.NoError(t, err)
	return tr
}

func (tr *appTree) total() math.Int {
	s := math.ZeroInt()
	for _, a := range tr.amounts {
		s = s.Add(a)
	}
	return s
}

func (tr *appTree) claim(claimer sdk.AccAddress, idx ...int) *distrotypes.MsgClaim {
	m := &distrotypes.MsgClaim{Claimer: claimer.String()}
	for _, i := range idx {
		proof := make([][]byte, len(tr.aunts[i]))
		for j, a := range tr.aunts[i] {
			proof[j] = a.Bytes()
		}
		m.Items = append(m.Items, distrotypes.ClaimItem{DistributionType: "network", Date: tr.date, Index: uint64(i),
			Recipient: tr.recipients[i].String(), RewardType: tr.types[i], Amount: tr.amounts[i], Proof: proof})
	}
	return m
}

// TestDistroClaims runs claims against the real bank: network voteDate is
// voted with a real tree of 120 leaves, approved by its tally and finalized
// when its challenge period ends; then claims of 1 and 50 items, two
// transactions for one leaf in one block, and the rest of the leaves. At
// each step the recipients' balances, the total supply and the module
// account's balance are right, minted_total follows the supply, and the
// last leaf closes the date. It logs the gas a claim of 1 and of 50 items
// uses.
func TestDistroClaims(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newVotingAppFixture(t)
	denom := f.app.DistroKeeper.GetConfig().RewardDenom
	tr := newAppTree(t, 120)

	big := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, big.operator.addr, 100)
	totals := map[string]math.Int{"network.node.lite": math.ZeroInt(), "network.node.trust": math.ZeroInt()}
	for i, a := range tr.amounts {
		totals[tr.types[i]] = totals[tr.types[i]].Add(a)
	}
	m := votetest.New(big.agent.addr.String(), "network", voteDate, 1, 1, f.snapshotHeight(t, voteDate), "claims",
		distrotypes.RewardTypeAmount{RewardType: "network.node.lite", Amount: totals["network.node.lite"]},
		distrotypes.RewardTypeAmount{RewardType: "network.node.trust", Amount: totals["network.node.trust"]})
	m.RewardsRoot = tr.root.Bytes()
	m.Summary.RewardCount = uint64(len(tr.amounts))
	res := f.zeroFee(t, big.agent, votetest.Seal(f.inAppDenom(m), testChainID, 3))
	require.Zero(t, res.Code, res.Log)
	for i := 0; i < 20 && f.distribution(t, "network", voteDate).Status != distrotypes.StatusFinalized; i++ {
		f.time = f.time.Add(12 * time.Hour)
		f.nextBlock(t)
	}
	d := f.distribution(t, "network", voteDate)
	require.Equal(t, distrotypes.StatusFinalized, d.Status)
	require.Equal(t, tr.total(), d.Summary.RewardTotal)

	claimer, other := newTestAccount(), newTestAccount()
	for _, a := range []testAccount{claimer, other} {
		ctx := f.uncachedCtx()
		f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, a.addr))
		f.nextBlock(t)
		f.fund(t, a.addr)
	}
	moduleAddr := authtypes.NewModuleAddress(distrotypes.ModuleName)
	supply := func() math.Int { return f.app.BankKeeper.GetSupply(f.queryCtx(), denom).Amount }
	bal := func(a sdk.AccAddress) math.Int { return f.app.BankKeeper.GetBalance(f.queryCtx(), a, denom).Amount }
	minted := func() math.Int {
		mt, err := f.app.DistroKeeper.GetModuleTotals(f.queryCtx())
		require.NoError(t, err)
		return mt.MintedTotal
	}
	paid := map[string]math.Int{}
	for _, r := range tr.recipients {
		paid[r.String()] = math.ZeroInt()
	}
	moduleBefore := bal(moduleAddr)
	claimed := math.ZeroInt()
	// check delivers a claim and checks what it paid. The fee is paid in
	// the same denomination, so supply is compared before and after the
	// claim's mint, which is the only change of supply in the block when
	// the fee is not burned: the check is that supply rose by exactly the
	// claim's total.
	check := func(res txResult, idx ...int) {
		t.Helper()
		require.Zero(t, res.Code, res.Log)
		for _, i := range idx {
			paid[tr.recipients[i].String()] = paid[tr.recipients[i].String()].Add(tr.amounts[i])
			claimed = claimed.Add(tr.amounts[i])
		}
		for _, r := range tr.recipients {
			require.Equal(t, paid[r.String()], bal(r), r.String())
		}
		require.Equal(t, moduleBefore, bal(moduleAddr), "nothing stays in the module account")
		require.Equal(t, claimed, minted())
		require.True(t, claimed.LTE(d.Summary.RewardTotal))
	}

	s0 := supply()
	one := f.paid(t, claimer, tr.claim(claimer.addr, 0))
	check(txResult{one.Code, one.Log}, 0)
	require.Equal(t, s0.Add(tr.amounts[0]), supply(), "supply rose by the claim")

	idx := make([]int, 50)
	for i := range idx {
		idx[i] = 1 + i
	}
	s1 := supply()
	fifty := f.paid(t, claimer, tr.claim(claimer.addr, idx...))
	check(txResult{fifty.Code, fifty.Log}, idx...)
	sum := math.ZeroInt()
	for _, i := range idx {
		sum = sum.Add(tr.amounts[i])
	}
	require.Equal(t, s1.Add(sum), supply())
	t.Logf("gas used: claim of 1 item %d, of 50 items %d", one.GasUsed, fifty.GasUsed)

	// Two transactions for one leaf in one block: the second, sent with
	// claim.already_paid in skip, succeeds and pays and mints nothing
	// (D-181).
	s2 := supply()
	skipping := tr.claim(other.addr, 60)
	skipping.Skip = []string{distrotypes.ReasonAlreadyPaid}
	results := f.nextBlock(t,
		f.signTx(t, claimer, paidGas, f.paidFee(paidGas), tr.claim(claimer.addr, 60)),
		f.signTx(t, other, paidGas, f.paidFee(paidGas), skipping))
	check(txResult{results[0].Code, results[0].Log}, 60)
	require.Zero(t, results[1].Code, results[1].Log)
	require.Equal(t, s2.Add(tr.amounts[60]), supply())
	// Without it the same claim fails, naming the reward.
	res = f.paid(t, other, tr.claim(other.addr, 60))
	requireCode(t, distrotypes.ErrClaimAlreadyPaid, res.Code, res.Codespace, res.Log)
	require.Contains(t, res.Log, "network 2026-01-05 index 60")
	require.Equal(t, s2.Add(tr.amounts[60]), supply())

	// The rest, 50 a message: the last closes the date.
	var rest []int
	for i := 51; i < 120; i++ {
		if i != 60 {
			rest = append(rest, i)
		}
	}
	for len(rest) > 0 {
		n := min(50, len(rest))
		res := f.paid(t, claimer, tr.claim(claimer.addr, rest[:n]...))
		check(txResult{res.Code, res.Log}, rest[:n]...)
		rest = rest[n:]
	}
	d = f.distribution(t, "network", voteDate)
	require.Equal(t, distrotypes.StatusClosed, d.Status)
	require.Equal(t, tr.total(), f.claims(t, "network", voteDate).ClaimedRewardTotal)
	require.Equal(t, tr.total(), minted())
	require.Equal(t, s0.Add(tr.total()), supply())
	res = f.paid(t, claimer, tr.claim(claimer.addr, 0))
	requireCode(t, distrotypes.ErrClaimAlreadyPaid, res.Code, res.Codespace, res.Log)
	// This app keeps claim chunks (pruning.claim_chunks off, D-188): the
	// next block leaves the date in ClaimChunksToPrune and its chunks kept.
	f.nextBlock(t)
	has, err := f.app.DistroKeeper.ClaimChunksToPrune.Has(f.queryCtx(), collections.Join("network", dayOf(t, voteDate)))

	require.NoError(t, err)
	require.True(t, has)
	kept, err := f.app.DistroKeeper.ClaimChunks.Has(f.queryCtx(), collections.Join3("network", dayOf(t, voteDate), uint64(0)))
	require.NoError(t, err)
	require.True(t, kept)
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(f.queryCtx()))
}

type txResult struct {
	Code uint32
	Log  string
}

// TestDistroClaimByGovernanceProposal: a distribution's last reward is paid
// by a claim that a real governance proposal carries. Network voteDate is
// voted with a tree of three leaves and finalized; two leaves are claimed by
// a transaction; then a proposal whose one message is the claim of the last
// leaf, with the Governance Module's account as claimer, is submitted,
// voted yes by the only validator of weight and passes when its voting
// period ends. The Governance Module's EndBlocker runs the claim in that
// block, and the module's EndBlocker, after it, closes the date in the same
// block: CLOSED with closed_height that block's height, the leaf's
// recipient paid, and EventDistributionClosed among the block's events.
func TestDistroClaimByGovernanceProposal(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newVotingAppFixture(t)
	denom := f.app.DistroKeeper.GetConfig().RewardDenom
	tr := newAppTree(t, 3)

	big := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, big.operator.addr, 100)
	totals := map[string]math.Int{"network.node.lite": math.ZeroInt(), "network.node.trust": math.ZeroInt()}
	for i, a := range tr.amounts {
		totals[tr.types[i]] = totals[tr.types[i]].Add(a)
	}
	m := votetest.New(big.agent.addr.String(), "network", voteDate, 1, 1, f.snapshotHeight(t, voteDate), "claims",
		distrotypes.RewardTypeAmount{RewardType: "network.node.lite", Amount: totals["network.node.lite"]},
		distrotypes.RewardTypeAmount{RewardType: "network.node.trust", Amount: totals["network.node.trust"]})
	m.RewardsRoot = tr.root.Bytes()
	m.Summary.RewardCount = uint64(len(tr.amounts))
	res := f.zeroFee(t, big.agent, votetest.Seal(f.inAppDenom(m), testChainID, 3))
	require.Zero(t, res.Code, res.Log)
	for i := 0; i < 20 && f.distribution(t, "network", voteDate).Status != distrotypes.StatusFinalized; i++ {
		f.time = f.time.Add(12 * time.Hour)
		f.nextBlock(t)
	}
	require.Equal(t, distrotypes.StatusFinalized, f.distribution(t, "network", voteDate).Status)

	claimer := newTestAccount()
	ctx := f.uncachedCtx()
	f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, claimer.addr))
	f.nextBlock(t)
	f.fund(t, claimer.addr)
	res = f.paid(t, claimer, tr.claim(claimer.addr, 0, 1))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, uint64(2), f.claims(t, "network", voteDate).ClaimedRewardCount)

	// Governance with a short voting period and a small deposit, so the
	// proposal runs its whole course in a few blocks.
	bondDenom, err := f.app.StakingKeeper.BondDenom(f.queryCtx())
	require.NoError(t, err)
	ctx = f.uncachedCtx()
	gp, err := f.app.GovKeeper.Params.Get(ctx)
	require.NoError(t, err)
	voting, expedited := time.Minute, 30*time.Second
	gp.VotingPeriod, gp.ExpeditedVotingPeriod = &voting, &expedited
	gp.MinDeposit = sdk.NewCoins(sdk.NewInt64Coin(bondDenom, 1))
	require.NoError(t, gp.ValidateBasic())
	require.NoError(t, f.app.GovKeeper.Params.Set(ctx, gp))
	f.nextBlock(t)
	f.fundBond(t, big.operator.addr, math.NewInt(1000))
	f.nextBlock(t)

	gov := authtypes.NewModuleAddress(distrotypes.GovModuleName)
	last := tr.recipients[2]
	before := f.app.BankKeeper.GetBalance(f.queryCtx(), last, denom).Amount
	submit, err := govv1.NewMsgSubmitProposal([]sdk.Msg{tr.claim(gov, 2)}, sdk.NewCoins(sdk.NewInt64Coin(bondDenom, 1)),
		big.operator.addr.String(), "", "claim the last reward", "the governance module claims network's last reward", false)
	require.NoError(t, err)
	res = f.paid(t, big.operator, submit)
	require.Zero(t, res.Code, res.Log)
	var proposal govv1.Proposal
	n := 0
	require.NoError(t, f.app.GovKeeper.Proposals.Walk(f.queryCtx(), nil, func(_ uint64, p govv1.Proposal) (bool, error) {
		proposal, n = p, n+1
		return false, nil
	}))
	require.Equal(t, 1, n)
	require.Equal(t, govv1.StatusVotingPeriod, proposal.Status)
	res = f.paid(t, big.operator, govv1.NewMsgVote(big.operator.addr, proposal.Id, govv1.OptionYes, ""))
	require.Zero(t, res.Code, res.Log)

	// Blocks up to the end of the voting period: the claim has not run.
	for f.time.Add(5 * time.Second).Before(*proposal.VotingEndTime) {
		f.nextBlock(t)
	}
	require.Equal(t, distrotypes.StatusFinalized, f.distribution(t, "network", voteDate).Status)
	require.Equal(t, before, f.app.BankKeeper.GetBalance(f.queryCtx(), last, denom).Amount)

	// The block whose time reaches the end of the voting period.
	var events []abci.Event
	onFinalizeBlock = func(r *abci.ResponseFinalizeBlock) { events = r.Events }
	t.Cleanup(func() { onFinalizeBlock = nil })
	f.nextBlock(t)
	onFinalizeBlock = nil
	require.False(t, f.time.Before(*proposal.VotingEndTime))
	p, err := f.app.GovKeeper.Proposals.Get(f.queryCtx(), proposal.Id)
	require.NoError(t, err)
	require.Equal(t, govv1.StatusPassed, p.Status, "the proposal passed and its claim ran: %s", p.FailedReason)
	require.Equal(t, before.Add(tr.amounts[2]), f.app.BankKeeper.GetBalance(f.queryCtx(), last, denom).Amount, "paid to the leaf's recipient")
	d := f.distribution(t, "network", voteDate)
	require.Equal(t, distrotypes.StatusClosed, d.Status)
	require.Equal(t, f.height, d.ClosedHeight, "closed in the block the proposal's claim ran")
	require.Equal(t, uint64(3), f.claims(t, "network", voteDate).ClaimedRewardCount)
	require.Equal(t, 1, countEvents(events, distrotypes.EventTypeDistributionClosed))
	require.Zero(t, countEvents(events, distrotypes.EventTypeClosingBlocked))
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(f.queryCtx()))
}
