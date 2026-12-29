package app

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/module"

	errorsmod "cosmossdk.io/errors"

	"github.com/nodelabs-sdk/nodelabs/feeexempt/counter"
	distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	licensetest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	networkkeeper "github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// voteDate is the distribution the voting tests vote on: the fixture's first
// day, VOTING in round 1 from the first block of the next day.
const voteDate = "2026-01-05"

// votingGenesis is distroGenesis. The network type's reward types,
// network.node.lite and network.node.trust, and its first date are the
// app's code (DistroAlgorithms).
func votingGenesis(t *testing.T) *distrotypes.GenesisState {
	t.Helper()
	return distroGenesis()
}

// newVotingAppFixture is the app fixture with votingGenesis, run to the first
// block of the day after voteDate, so that network voteDate is VOTING.
func newVotingAppFixture(t *testing.T) *appFixture {
	t.Helper()
	f := newAppFixtureWith(t, votingGenesis(t))
	f.toNextDay(t)
	f.nextBlock(t)
	d := f.distribution(t, "network", voteDate)
	require.Equal(t, distrotypes.StatusVoting, d.Status)
	require.Equal(t, uint32(1), d.Round)
	return f
}

func (f *appFixture) distribution(t *testing.T, typ, date string) distrotypes.Distribution {
	t.Helper()
	d, err := f.app.DistroKeeper.Distributions.Get(f.queryCtx(), collections.Join(typ, dayOf(t, date)))
	require.NoError(t, err)
	return d
}

// claims is a finalized date's claims record (D-222).
func (f *appFixture) claims(t *testing.T, typ, date string) distrotypes.DistributionClaims {
	t.Helper()
	c, err := f.app.DistroKeeper.DistributionClaims.Get(f.queryCtx(), collections.Join(typ, dayOf(t, date)))
	require.NoError(t, err)
	return c
}

func (f *appFixture) snapshotHeight(t *testing.T, date string) int64 {

	t.Helper()
	s, err := f.app.DistroKeeper.Snapshots.Get(f.queryCtx(), dayOf(t, date))
	require.NoError(t, err)
	return s.Height
}

// appVoter is an operator with a key, holding licenses, with one node
// activated under it and authorized as its voting agent.
type appVoter struct {
	operator, agent testAccount
}

// newVoter licenses a new operator of key type kt with licenses licenses,
// activates a node for it with a zero-fee activation, and has the operator
// authorize the node as its voting agent, paying a fee.
func (f *appFixture) newVoter(t *testing.T, kt keyType, licenses uint64) appVoter {
	t.Helper()
	v := appVoter{operator: kt.gen(t)}
	key := kt.gen(t)
	ctx := f.uncachedCtx()
	licensetest.SeedActiveLicenses(t, f.app.LicenseKeeper, ctx, v.operator.addr.String(), "nodelabs.node.trust", licenses)
	for _, acc := range []testAccount{v.operator, key} {
		f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, acc.addr))
	}
	_, err := networkkeeper.NewMsgServerImpl(f.app.NetworkKeeper).AuthorizeActivationKey(ctx, &networktypes.MsgAuthorizeActivationKey{
		Operator: v.operator.addr.String(), ActivationAddress: key.addr.String(),
	})
	require.NoError(t, err)
	f.nextBlock(t)
	v.agent = f.activate(t, kt, key, v.operator)
	f.fund(t, v.operator.addr)
	res := f.paid(t, v.operator, &distrotypes.MsgAuthorizeVotingAgent{Operator: v.operator.addr.String(), Agent: v.agent.addr.String()})
	require.Zero(t, res.Code, res.Log)
	return v
}

// activate activates a new node of key type kt under operator, zero-fee,
// signed by the operator's activation key.
func (f *appFixture) activate(t *testing.T, kt keyType, key, operator testAccount) testAccount {
	t.Helper()
	node := kt.gen(t)
	msg := &networktypes.MsgActivateNode{ActivationAddress: key.addr.String(), Operator: operator.addr.String(),
		NodeAddress: node.addr.String(), NodeType: f.nodeType}
	res := f.zeroFee(t, key, msg)
	require.Zero(t, res.Code, res.Log)
	return node
}

// zeroFee delivers msgs from signer with no fee, declaring the gate's limit.
func (f *appFixture) zeroFee(t *testing.T, signer testAccount, msgs ...sdk.Msg) *abci.ExecTxResult {
	t.Helper()
	return f.nextBlock(t, f.signTx(t, signer, f.gasLimit(t, msgs...), nil, msgs...))[0]
}

// paidGas is the gas a paid transaction in these tests declares.
const paidGas = 2_000_000

// paid delivers msgs from signer with a fee.
func (f *appFixture) paid(t *testing.T, signer testAccount, msgs ...sdk.Msg) *abci.ExecTxResult {
	t.Helper()
	return f.nextBlock(t, f.signTx(t, signer, paidGas, f.paidFee(paidGas), msgs...))[0]
}

// checkTx runs a transaction through CheckTx.
func (f *appFixture) checkTx(t *testing.T, bz []byte) *abci.ResponseCheckTx {
	t.Helper()
	res, err := f.app.CheckTx(&abci.RequestCheckTx{Tx: bz, Type: abci.CheckTxType_New})
	require.NoError(t, err)
	return res
}

// vote is a valid network vote of v's agent on date in round 1, labelled,
// paid in the app's reward denomination.
func (f *appFixture) vote(t *testing.T, v appVoter, date, label string) *distrotypes.MsgVote {
	t.Helper()
	m := votetest.New(v.agent.addr.String(), "network", date, 1, 1, f.snapshotHeight(t, date), label,
		votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300))
	return votetest.Seal(f.inAppDenom(m), testChainID, 3)
}

// inAppDenom sets an unsealed vote's reward denomination to the app's.
func (f *appFixture) inAppDenom(m *distrotypes.MsgVote) *distrotypes.MsgVote {
	m.Summary.RewardDenom = f.app.DistroKeeper.GetConfig().RewardDenom
	return m
}

// used is the allowance v's agent has used on network date in its current
// round.
func (f *appFixture) used(t *testing.T, v appVoter, date string) uint32 {
	t.Helper()
	res, err := distrokeeper.NewQuerier(f.app.DistroKeeper).VoteAllowance(f.queryCtx(), &distrotypes.QueryVoteAllowanceRequest{
		DistributionType: "network", Date: date, Agent: v.agent.addr.String()})
	require.NoError(t, err)
	return res.VoteCount
}

// agentChangesUsed is how many voting agent changes operator's counter
// holds for the UTC day of the query block, as the daily limit reads it.
func (f *appFixture) agentChangesUsed(t *testing.T, operator string) uint32 {
	t.Helper()
	ctx := f.queryCtx()
	c, err := f.app.DistroKeeper.AgentChangeCounters.Get(ctx, operator)
	if errors.Is(err, collections.ErrNotFound) {
		return 0
	}
	require.NoError(t, err)
	return uint32(counter.Current(uint64(c.Count), c.LastTime, ctx.BlockTime()))
}

// currentVote is v's operator's vote on network date in its current round.
func (f *appFixture) currentVote(t *testing.T, v appVoter, date string) distrotypes.Vote {
	t.Helper()
	got, err := f.app.DistroKeeper.Votes.Get(f.queryCtx(), collections.Join4("network", dayOf(t, date), f.distribution(t, "network", date).Round, v.operator.addr.String()))
	require.NoError(t, err)
	return got
}

// requireCode requires a result to carry a registered error.
func requireCode(t *testing.T, want *errorsmod.Error, code uint32, codespace, log string) {
	t.Helper()
	require.Equal(t, want.ABCICode(), code, log)
	require.Equal(t, want.Codespace(), codespace, log)
}

// TestDistroVoting runs the app-level voting tests on one chain, in order.
func TestDistroVoting(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newVotingAppFixture(t)
	steps := []struct {
		name string
		run  func(*testing.T, *appFixture)
	}{
		{"ValidatorAuthorizesOnlyItsOwnNodes", testValidatorAuthorizesOnlyItsOwnNodes},
		{"VoteGasSameForOneAndTenThousandLicenses", testVoteGasSameForOneAndTenThousandLicenses},
		{"DuplicateRejectedBeforeMempoolAndNoOpInBlock", testDuplicateVote},
		{"AdmittedThenFailedUsesAllowance", testAdmittedThenFailedUsesAllowance},
		{"PaidFailingVoteGetsSameError", testPaidFailingVoteGetsSameError},
		{"TwoVotesZeroFeeRejectedPaidAccepted", testTwoVotesInOneTransaction},
		{"PaidVotePastAllowanceFails", testPaidVotePastAllowanceFails},
		{"WrongDenominationRejected", testWrongDenominationRejected},
		{"WaitingStaleAndWrongRoundRejected", testWaitingStaleAndWrongRoundRejected},
		{"MemoOnVoteRejected", testMemoOnVoteRejected},
		{"ScenarioChangingAVote", testScenarioChangingAVote},
		{"ScenarioSeveralDatesVoting", testScenarioSeveralDatesVoting},
		{"GenesisExportImport", testDistroGenesisExportImport},
		// Last: it moves the clock to the next day.
		{"AgentChangesPaidNotLimited", testAgentChangesPaidNotLimited},
	}
	for _, step := range steps {
		if !t.Run(step.name, func(t *testing.T) { step.run(t, f) }) {
			t.FailNow()
		}
	}
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(f.queryCtx()))
}

// testValidatorAuthorizesOnlyItsOwnNodes follows "A validator's voting
// account needs a license" up to the authorization: a validator's operator account
// with no license cannot authorize another operator's node, nor a node it
// does not have; once licensed it activates a node and authorizes it, and
// the node votes. Authorizations pay a fee on this chain (P-22): a zero-fee
// authorization is refused.
func testValidatorAuthorizesOnlyItsOwnNodes(t *testing.T, f *appFixture) {
	other := f.newVoter(t, keyTypes[0], 1)
	blue := newTestAccount()
	ctx := f.uncachedCtx()
	f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, blue.addr))
	f.nextBlock(t)
	f.fund(t, blue.addr)

	res := f.paid(t, blue, &distrotypes.MsgAuthorizeVotingAgent{Operator: blue.addr.String(), Agent: other.agent.addr.String()})
	requireCode(t, distrotypes.ErrNodeNotOwned, res.Code, res.Codespace, res.Log)
	res = f.paid(t, blue, &distrotypes.MsgAuthorizeVotingAgent{Operator: blue.addr.String(), Agent: newTestAccount().addr.String()})
	requireCode(t, distrotypes.ErrNodeNotActive, res.Code, res.Codespace, res.Log)

	// Licensed, Blue activates its own node and authorizes it.
	ctx = f.uncachedCtx()
	licensetest.SeedActiveLicenses(t, f.app.LicenseKeeper, ctx, blue.addr.String(), "nodelabs.node.trust", 1)
	key := newTestAccount()
	f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, key.addr))
	_, err := networkkeeper.NewMsgServerImpl(f.app.NetworkKeeper).AuthorizeActivationKey(ctx, &networktypes.MsgAuthorizeActivationKey{
		Operator: blue.addr.String(), ActivationAddress: key.addr.String()})
	require.NoError(t, err)
	f.nextBlock(t)
	node := f.activate(t, keyTypes[0], key, blue)
	authorize := &distrotypes.MsgAuthorizeVotingAgent{Operator: blue.addr.String(), Agent: node.addr.String()}
	res = f.nextBlock(t, f.signTx(t, blue, 200_000, nil, authorize))[0]
	require.NotZero(t, res.Code, "a zero-fee authorization is refused: %s", res.Log)
	res = f.paid(t, blue, authorize)
	require.Zero(t, res.Code, res.Log)

	v := appVoter{operator: blue, agent: node}
	res = f.zeroFee(t, node, f.vote(t, v, voteDate, "blue"))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, node.addr.String(), f.currentVote(t, v, voteDate).Agent)
}

// testVoteGasSameForOneAndTenThousandLicenses: a vote from an operator with
// 1 license and one from an operator with 10,000 use the same gas. Each is
// its agent's first transaction and votes a new root.
func testVoteGasSameForOneAndTenThousandLicenses(t *testing.T, f *appFixture) {
	small := f.newVoter(t, keyTypes[0], 1)
	large := f.newVoter(t, keyTypes[0], 10_000)
	a := f.zeroFee(t, small.agent, f.vote(t, small, voteDate, "gas-a"))
	require.Zero(t, a.Code, a.Log)
	b := f.zeroFee(t, large.agent, f.vote(t, large, voteDate, "gas-b"))
	require.Zero(t, b.Code, b.Log)
	require.Equal(t, a.GasUsed, b.GasUsed, "1 license and 10,000 licenses")
	t.Logf("a vote with 1 license and with 10,000: %d gas", a.GasUsed)
}

// testDuplicateVote: a vote for the operator's current root, sent again in
// the same block, fails in admission and uses no allowance; sent after, it
// is refused at CheckTx, before the mempool.
func testDuplicateVote(t *testing.T, f *appFixture) {
	v := f.newVoter(t, keyTypes[0], 1)
	first := f.vote(t, v, voteDate, "dup")
	limit := f.gasLimit(t, first)
	// The retry follows the first at the agent's next sequence, as a client
	// retrying while its first transaction waits for a block would sign it.
	res := f.nextBlock(t, f.signTx(t, v.agent, limit, nil, first),
		f.signTxWith(t, signOpts{seqOffset: 1}, v.agent, limit, nil, f.vote(t, v, voteDate, "dup")))
	require.Zero(t, res[0].Code, res[0].Log)
	requireCode(t, distrotypes.ErrDuplicateVote, res[1].Code, res[1].Codespace, res[1].Log)
	require.Equal(t, uint32(1), f.used(t, v, voteDate))

	ct := f.checkTx(t, f.signTx(t, v.agent, limit, nil, f.vote(t, v, voteDate, "dup")))
	requireCode(t, distrotypes.ErrDuplicateVote, ct.Code, ct.Codespace, ct.Log)
	require.Equal(t, uint32(1), f.used(t, v, voteDate))
	require.Equal(t, first.Root, f.currentVote(t, v, voteDate).Root)
}

// testAdmittedThenFailedUsesAllowance: a vote whose proof does not give its
// root passes admission and fails in the handler; it uses allowance.
func testAdmittedThenFailedUsesAllowance(t *testing.T, f *appFixture) {
	v := f.newVoter(t, keyTypes[0], 1)
	bad := f.vote(t, v, voteDate, "bad")
	bad.SummaryProof[0] = votetest.Word("tampered")
	res := f.zeroFee(t, v.agent, bad)
	requireCode(t, distrotypes.ErrRootMismatch, res.Code, res.Codespace, res.Log)
	require.Equal(t, uint32(1), f.used(t, v, voteDate))
	has, err := f.app.DistroKeeper.Votes.Has(f.queryCtx(), collections.Join4("network", dayOf(t, voteDate), f.distribution(t, "network", voteDate).Round, v.operator.addr.String()))
	require.NoError(t, err)
	require.False(t, has)
}

// testPaidFailingVoteGetsSameError: a vote that pays a fee gets the error a
// zero-fee one gets, for a check admission makes (the round) and for one
// only the handler makes (the proof). A paid vote is counted in the handler,
// so a failing one's use is rolled back with the rest of the message: it
// uses no allowance.
func testPaidFailingVoteGetsSameError(t *testing.T, f *appFixture) {
	v := f.newVoter(t, keyTypes[0], 1)
	f.fund(t, v.agent.addr)
	wrongRound := func() *distrotypes.MsgVote {
		m := votetest.New(v.agent.addr.String(), "network", voteDate, 2, 1, f.snapshotHeight(t, voteDate), "round",
			votetest.Total("network.node.trust", 1))
		return votetest.Seal(m, testChainID, 0)
	}
	badProof := func() *distrotypes.MsgVote {
		m := f.vote(t, v, voteDate, "proof")
		m.SummaryProof[1] = votetest.Word("tampered")
		return m
	}
	for _, c := range []struct {
		name string
		msg  func() *distrotypes.MsgVote
		want *errorsmod.Error
	}{{"wrong round", wrongRound, distrotypes.ErrWrongRound}, {"bad proof", badProof, distrotypes.ErrRootMismatch}} {
		before := f.used(t, v, voteDate)
		zero := f.zeroFee(t, v.agent, c.msg())
		requireCode(t, c.want, zero.Code, zero.Codespace, zero.Log)
		afterZero := f.used(t, v, voteDate)
		paid := f.paid(t, v.agent, c.msg())
		requireCode(t, c.want, paid.Code, paid.Codespace, paid.Log)
		require.Equal(t, afterZero, f.used(t, v, voteDate), "%s: a failed paid vote uses no allowance", c.name)
		t.Logf("%s: zero-fee %d/%s, paid %d/%s; allowance %d then %d", c.name, zero.Code, zero.Codespace, paid.Code, paid.Codespace, before, afterZero)
	}
}

// testTwoVotesInOneTransaction: the gate refuses two votes in one zero-fee
// transaction; with a fee both are executed, the second replacing the
// first, and each is counted (P-15, D-142).
func testTwoVotesInOneTransaction(t *testing.T, f *appFixture) {
	v := f.newVoter(t, keyTypes[0], 1)
	f.fund(t, v.agent.addr)
	one, two := f.vote(t, v, voteDate, "two-1"), f.vote(t, v, voteDate, "two-2")
	res := f.nextBlock(t, f.signTx(t, v.agent, f.gasLimit(t, one), nil, one, two))[0]
	requireCode(t, sdkerrors.ErrTooManySignatures, res.Code, res.Codespace, res.Log)
	require.Zero(t, f.used(t, v, voteDate))

	res = f.paid(t, v.agent, one, two)
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, two.Root, f.currentVote(t, v, voteDate).Root)
	require.Equal(t, uint32(2), f.used(t, v, voteDate), "each paid vote is counted")
}

// testPaidVotePastAllowanceFails: votes paid for are counted against the
// allowance with the zero-fee ones; past it a paid vote fails in the
// handler (D-142), as a zero-fee one fails at admission.
func testPaidVotePastAllowanceFails(t *testing.T, f *appFixture) {
	v := f.newVoter(t, keyTypes[0], 1)
	f.fund(t, v.agent.addr)
	res := f.zeroFee(t, v.agent, f.vote(t, v, voteDate, "past-0"))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, uint32(1), f.used(t, v, voteDate), "a zero-fee vote is counted once")
	for i := 1; i < 5; i++ {
		res := f.paid(t, v.agent, f.vote(t, v, voteDate, fmt.Sprintf("past-%d", i)))
		require.Zero(t, res.Code, res.Log)
		require.Equal(t, uint32(i+1), f.used(t, v, voteDate))
	}
	m := f.vote(t, v, voteDate, "past-5")
	res = f.paid(t, v.agent, m)
	requireCode(t, distrotypes.ErrVoteLimitReached, res.Code, res.Codespace, res.Log)
	res = f.zeroFee(t, v.agent, m)
	requireCode(t, distrotypes.ErrVoteLimitReached, res.Code, res.Codespace, res.Log)
	require.Equal(t, uint32(5), f.used(t, v, voteDate))
	require.Equal(t, f.vote(t, v, voteDate, "past-4").Root, f.currentVote(t, v, voteDate).Root)
}

// testWrongDenominationRejected: a vote whose summary names another reward
// denomination fails (D-146), zero-fee or paid, and changes no vote.
func testWrongDenominationRejected(t *testing.T, f *appFixture) {
	v := f.newVoter(t, keyTypes[0], 1)
	f.fund(t, v.agent.addr)
	wrong := func() *distrotypes.MsgVote {
		m := votetest.New(v.agent.addr.String(), "network", voteDate, 1, 1, f.snapshotHeight(t, voteDate), "denom",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300))
		m.Summary.RewardDenom = "utsc"
		return votetest.Seal(m, testChainID, 3)
	}
	res := f.zeroFee(t, v.agent, wrong())
	requireCode(t, distrotypes.ErrRewardDenomMismatch, res.Code, res.Codespace, res.Log)
	res = f.paid(t, v.agent, wrong())
	requireCode(t, distrotypes.ErrRewardDenomMismatch, res.Code, res.Codespace, res.Log)
	has, err := f.app.DistroKeeper.Votes.Has(f.queryCtx(), collections.Join4("network", dayOf(t, voteDate), f.distribution(t, "network", voteDate).Round, v.operator.addr.String()))
	require.NoError(t, err)
	require.False(t, has)
}

// testAgentChangesPaidNotLimited: on this chain authorizing and revoking
// pay a fee (P-22), and voting.agents.max_changes_per_day covers only
// zero-fee changes (D-142): an operator makes more paid changes in a day
// than the limit, every one succeeds, and its count stays at 0.
func testAgentChangesPaidNotLimited(t *testing.T, f *appFixture) {
	require.False(t, f.app.FeeExemptGate.IsFeeExempt(sdk.MsgTypeURL(&distrotypes.MsgAuthorizeVotingAgent{})))
	require.False(t, f.app.FeeExemptGate.IsFeeExempt(sdk.MsgTypeURL(&distrotypes.MsgRevokeVotingAgent{})))
	p, err := f.app.DistroKeeper.Params.Get(f.queryCtx())
	require.NoError(t, err)
	limit := p.Voting.Agents.MaxChangesPerDay
	require.Equal(t, uint32(5), limit)
	v := f.newVoter(t, keyTypes[0], 1)
	used := func() uint32 { return f.agentChangesUsed(t, v.operator.addr.String()) }
	require.Zero(t, used(), "its paid authorization was not counted")
	revoke := &distrotypes.MsgRevokeVotingAgent{Operator: v.operator.addr.String(), Agent: v.agent.addr.String()}
	authorize := &distrotypes.MsgAuthorizeVotingAgent{Operator: v.operator.addr.String(), Agent: v.agent.addr.String()}
	for i := uint32(0); i < 2*limit+1; i++ {
		msg := sdk.Msg(revoke)
		if i%2 == 1 {
			msg = authorize
		}
		res := f.paid(t, v.operator, msg)
		require.Zero(t, res.Code, res.Log)
	}
	require.Zero(t, used())
	// 2 * limit + 1 changes from an authorized agent end revoked; a last
	// one authorizes it again for the tests that follow.
	res := f.paid(t, v.operator, authorize)
	require.Zero(t, res.Code, res.Log)
	require.Zero(t, used())
}

// testWaitingStaleAndWrongRoundRejected: votes for a WAITING or STALE
// distribution, or naming a round other than the current one, are refused at
// CheckTx and in a block, and use no allowance.
func testWaitingStaleAndWrongRoundRejected(t *testing.T, f *appFixture) {
	v := f.newVoter(t, keyTypes[0], 1)
	// Distributions in the statuses a later stage leaves, on dates before
	// the type's start; removed again at the end.
	base := f.distribution(t, "network", voteDate)
	ctx := f.uncachedCtx()
	crafted := map[string]distrotypes.DistributionStatus{"2026-01-03": distrotypes.StatusWaiting, "2026-01-04": distrotypes.StatusStale}
	for date, status := range crafted {
		d := base
		d.Day, d.Status = dayOf(t, date), status
		require.NoError(t, f.app.DistroKeeper.Distributions.Set(ctx, collections.Join("network", d.Day), d))
		require.NoError(t, f.app.DistroKeeper.Snapshots.Set(ctx, d.Day, distrotypes.Snapshot{Day: d.Day, Height: 1}))
	}
	f.nextBlock(t)
	defer func() {
		ctx := f.uncachedCtx()
		for date := range crafted {
			require.NoError(t, f.app.DistroKeeper.Distributions.Remove(ctx, collections.Join("network", dayOf(t, date))))
			require.NoError(t, f.app.DistroKeeper.Snapshots.Remove(ctx, dayOf(t, date)))
		}
		f.nextBlock(t)
	}()

	onDate := func(date string, round uint32) *distrotypes.MsgVote {
		m := votetest.New(v.agent.addr.String(), "network", date, round, 1, 1, "x", votetest.Total("network.node.trust", 1))
		return votetest.Seal(m, testChainID, 0)
	}
	for _, c := range []struct {
		name string
		msg  *distrotypes.MsgVote
		date string
		want *errorsmod.Error
	}{
		{"waiting", onDate("2026-01-03", 1), "2026-01-03", distrotypes.ErrDistributionNotVoting},
		{"stale", onDate("2026-01-04", 1), "2026-01-04", distrotypes.ErrDistributionNotVoting},
		{"round 2", onDate(voteDate, 2), voteDate, distrotypes.ErrWrongRound},
		{"round 0", onDate(voteDate, 0), voteDate, distrotypes.ErrWrongRound},
	} {
		bz := f.signTx(t, v.agent, f.gasLimit(t, c.msg), nil, c.msg)
		ct := f.checkTx(t, bz)
		requireCode(t, c.want, ct.Code, ct.Codespace, c.name+": "+ct.Log)
		res := f.nextBlock(t, bz)[0]
		requireCode(t, c.want, res.Code, res.Codespace, c.name+": "+res.Log)
		// The crafted dates are before the type's start, so the
		// VoteAllowance query answers them as pruned (D-169): read the
		// counters themselves.
		has, err := f.app.DistroKeeper.VoteCounters.Has(f.queryCtx(),
			collections.Join4("network", dayOf(t, c.date), f.distribution(t, "network", c.date).Round, v.agent.addr.String()))
		require.NoError(t, err)
		require.False(t, has, c.name)
	}
}

// testMemoOnVoteRejected: a vote transaction with a memo is refused, with or
// without a fee, and uses no allowance.
func testMemoOnVoteRejected(t *testing.T, f *appFixture) {
	v := f.newVoter(t, keyTypes[0], 1)
	f.fund(t, v.agent.addr)
	m := f.vote(t, v, voteDate, "memo")
	zero := f.nextBlock(t, f.signTxWith(t, signOpts{memo: "hello"}, v.agent, f.gasLimit(t, m), nil, m))[0]
	requireCode(t, distrotypes.ErrMemoNotAllowed, zero.Code, zero.Codespace, zero.Log)
	paid := f.nextBlock(t, f.signTxWith(t, signOpts{memo: "hello"}, v.agent, paidGas, f.paidFee(paidGas), m))[0]
	requireCode(t, distrotypes.ErrMemoNotAllowed, paid.Code, paid.Codespace, paid.Log)
	require.Zero(t, f.used(t, v, voteDate))
	res := f.zeroFee(t, v.agent, m)
	require.Zero(t, res.Code, res.Log)
}

// testScenarioChangingAVote is the scenario "Changing a vote, duplicates and
// the vote allowance", without its reset steps (Nov 16), which need resets.
// Operator Acme has five agents, the most voting.agents.max_per_operator
// allows by default: N1 and N2 act as the scenario says, N3 to N5 stand by.
// Each has an allowance of 5. A sixth agent is refused.
func testScenarioChangingAVote(t *testing.T, f *appFixture) {
	p, err := f.app.DistroKeeper.Params.Get(f.queryCtx())
	require.NoError(t, err)
	require.Equal(t, uint32(5), p.Voting.Agents.MaxVotesPerRound)
	require.Equal(t, uint32(5), p.Voting.Agents.MaxPerOperator)

	acme := f.newVoter(t, keyTypes[0], 10)
	agents := []appVoter{acme}
	// Four more nodes of Acme's, authorized as N2 to N5, and a sixth.
	key := newTestAccount()
	ctx := f.uncachedCtx()
	f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, key.addr))
	_, err = networkkeeper.NewMsgServerImpl(f.app.NetworkKeeper).AuthorizeActivationKey(ctx, &networktypes.MsgAuthorizeActivationKey{
		Operator: acme.operator.addr.String(), ActivationAddress: key.addr.String()})
	require.NoError(t, err)
	f.nextBlock(t)
	for range 4 {
		n := appVoter{operator: acme.operator, agent: f.activate(t, keyTypes[0], key, acme.operator)}
		res := f.paid(t, acme.operator, &distrotypes.MsgAuthorizeVotingAgent{Operator: acme.operator.addr.String(), Agent: n.agent.addr.String()})
		require.Zero(t, res.Code, res.Log)
		agents = append(agents, n)
	}
	sixth := f.activate(t, keyTypes[0], key, acme.operator)
	res := f.paid(t, acme.operator, &distrotypes.MsgAuthorizeVotingAgent{Operator: acme.operator.addr.String(), Agent: sixth.addr.String()})
	requireCode(t, distrotypes.ErrTooManyVotingAgents, res.Code, res.Codespace, res.Log)
	all, err := distrokeeper.NewQuerier(f.app.DistroKeeper).VotingAgents(f.queryCtx(),
		&distrotypes.QueryVotingAgentsRequest{Operator: acme.operator.addr.String()})
	require.NoError(t, err)
	require.Len(t, all.VotingAgents, 5)
	n1, n2 := agents[0], agents[1]

	state := func(root []byte, agent testAccount, usedN1, usedN2 uint32) {
		t.Helper()
		got := f.currentVote(t, acme, voteDate)
		require.Equal(t, root, got.Root)
		require.Equal(t, agent.addr.String(), got.Agent)
		require.Equal(t, usedN1, f.used(t, n1, voteDate), "N1 used")
		require.Equal(t, usedN2, f.used(t, n2, voteDate), "N2 used")
		for i, n := range agents[2:] {
			require.Zero(t, f.used(t, n, voteDate), "N%d used", i+3)
		}
	}
	zeroTx := func(v appVoter, m *distrotypes.MsgVote) []byte { return f.signTx(t, v.agent, f.gasLimit(t, m), nil, m) }

	// 00:20: N1 votes A; a quick retry, at the agent's next sequence, lands
	// in the same block. The retry is a no-op and uses nothing.
	a := f.vote(t, n1, voteDate, "A")
	block := f.nextBlock(t, zeroTx(n1, a),
		f.signTxWith(t, signOpts{seqOffset: 1}, n1.agent, f.gasLimit(t, a), nil, f.vote(t, n1, voteDate, "A")))
	require.Zero(t, block[0].Code, block[0].Log)
	requireCode(t, distrotypes.ErrDuplicateVote, block[1].Code, block[1].Codespace, block[1].Log)
	state(a.Root, n1.agent, 1, 0)

	// 00:25: N1 retries again: refused before the mempool.
	ct := f.checkTx(t, zeroTx(n1, f.vote(t, n1, voteDate, "A")))
	requireCode(t, distrotypes.ErrDuplicateVote, ct.Code, ct.Codespace, ct.Log)
	state(a.Root, n1.agent, 1, 0)

	// 09:00: N1 votes B, which replaces A.
	b := f.vote(t, n1, voteDate, "B")
	res = f.zeroFee(t, n1.agent, b)
	require.Zero(t, res.Code, res.Log)
	state(b.Root, n1.agent, 2, 0)

	// 09:05: N2 also votes B: refused, whichever agent cast it. So are N3
	// to N5.
	for _, n := range agents[1:] {
		res = f.zeroFee(t, n.agent, f.vote(t, n, voteDate, "B"))
		requireCode(t, distrotypes.ErrDuplicateVote, res.Code, res.Codespace, res.Log)
	}
	state(b.Root, n1.agent, 2, 0)

	// 10:00-10:30: three of N1's votes land in blocks and fail in execution.
	for range 3 {
		bad := f.vote(t, n1, voteDate, "failing")
		bad.SummaryProof[0] = votetest.Word("tampered")
		res = f.zeroFee(t, n1.agent, bad)
		requireCode(t, distrotypes.ErrRootMismatch, res.Code, res.Codespace, res.Log)
	}
	state(b.Root, n1.agent, 5, 0)

	// 11:00: N1 votes again: allowance used up.
	ct = f.checkTx(t, zeroTx(n1, f.vote(t, n1, voteDate, "late")))
	requireCode(t, distrotypes.ErrVoteLimitReached, ct.Code, ct.Codespace, ct.Log)
	res = f.zeroFee(t, n1.agent, f.vote(t, n1, voteDate, "late"))
	requireCode(t, distrotypes.ErrVoteLimitReached, res.Code, res.Codespace, res.Log)
	state(b.Root, n1.agent, 5, 0)

	// 11:10: N2 votes C, which replaces B. N1's allowance does not affect N2.
	c := f.vote(t, n2, voteDate, "C")
	res = f.zeroFee(t, n2.agent, c)
	require.Zero(t, res.Code, res.Log)
	state(c.Root, n2.agent, 5, 1)
}

// testScenarioSeveralDatesVoting is the scenario "Several dates voting at
// once": with one date approved by its tally and the next three VOTING, a
// newly authorized agent votes on each of the three, each using one of that
// distribution's allowance; a vote on the approved date is refused and uses
// none. The approving voter is a validator whose operator account is
// licensed, voting the root the 10,000-license operator voted, so the root
// has both groups' thresholds.
func testScenarioSeveralDatesVoting(t *testing.T, f *appFixture) {
	big := f.newVoter(t, keyTypes[0], 1)
	f.makeValidator(t, big.operator.addr, 100)
	res := f.zeroFee(t, big.agent, f.vote(t, big, voteDate, "gas-b"))
	require.Zero(t, res.Code, res.Log)

	dates := []string{"2026-01-06", "2026-01-07", "2026-01-08"}
	for range dates {
		f.toNextDay(t)
		f.nextBlock(t)
	}
	f.time = f.time.Add(12 * time.Hour)
	f.nextBlock(t)
	approved := f.distribution(t, "network", voteDate)
	require.Equal(t, distrotypes.StatusApproved, approved.Status)
	round, err := f.app.DistroKeeper.DistributionRounds.Get(f.queryCtx(), collections.Join3("network", approved.Day, approved.Round))
	require.NoError(t, err)
	require.Equal(t, f.vote(t, big, voteDate, "gas-b").Root, round.ApprovedRoot)
	for _, date := range dates {
		d := f.distribution(t, "network", date)
		require.Equal(t, distrotypes.StatusVoting, d.Status, date)
		require.Equal(t, uint32(1), d.Round, date)
	}

	gita := f.newVoter(t, keyTypes[0], 1)
	for _, date := range dates {
		res := f.zeroFee(t, gita.agent, f.vote(t, gita, date, "gita"))
		require.Zero(t, res.Code, "%s: %s", date, res.Log)
		require.Equal(t, uint32(1), f.used(t, gita, date), date)
	}
	res = f.zeroFee(t, gita.agent, f.vote(t, gita, voteDate, "gita"))
	requireCode(t, distrotypes.ErrDistributionApproved, res.Code, res.Codespace, res.Log)
	// The approved date is no longer voting: it has no allowance to show.
	_, err = distrokeeper.NewQuerier(f.app.DistroKeeper).VoteAllowance(f.queryCtx(), &distrotypes.QueryVoteAllowanceRequest{
		DistributionType: "network", Date: voteDate, Agent: gita.agent.addr.String()})
	require.ErrorIs(t, err, distrotypes.ErrDistributionNotVoting)
}

// testDistroGenesisExportImport: the app's export of the distro genesis,
// with voting agents, daily counts of voting-agent changes, votes, candidate roots,
// counters, tallies and an
// approved date, imported into
// emptied stores, exports identically. This chain's agent changes pay a fee
// and are never counted, so one operator's count is written as a chain with
// zero-fee agent changes would hold it, and removed again at the end.
func testDistroGenesisExportImport(t *testing.T, f *appFixture) {
	modules := []string{distrotypes.ModuleName}
	var operator string
	require.NoError(t, f.app.DistroKeeper.VotingAgents.Walk(f.queryCtx(), nil, func(_ string, a distrotypes.VotingAgent) (bool, error) {
		operator = a.Operator
		return true, nil
	}))
	require.NotEmpty(t, operator)
	require.NoError(t, f.app.DistroKeeper.AgentChangeCounters.Set(f.uncachedCtx(), operator,
		distrotypes.DailyCounter{Count: 1, LastTime: f.queryCtx().BlockTime().UTC()}))
	f.nextBlock(t)
	defer func() {
		require.NoError(t, f.app.DistroKeeper.AgentChangeCounters.Remove(f.uncachedCtx(), operator))
		f.nextBlock(t)
	}()
	exported, err := f.app.ModuleManager.ExportGenesisForModules(f.queryCtx(), f.app.AppCodec(), modules)
	require.NoError(t, err)
	var gs distrotypes.GenesisState
	f.app.AppCodec().MustUnmarshalJSON(exported[distrotypes.ModuleName], &gs)
	require.NotEmpty(t, gs.VotingAgents)
	require.NotEmpty(t, gs.AgentChangeCounters)
	require.NotEmpty(t, gs.Votes)
	require.NotEmpty(t, gs.CandidateRoots)
	require.NotEmpty(t, gs.VoteCounters)
	require.NotEmpty(t, gs.RootTallies)
	require.NotEmpty(t, gs.Tallies)
	require.NotEmpty(t, gs.DistributionRounds)
	require.NoError(t, gs.Validate())

	ctx, _ := f.uncachedCtx().CacheContext()
	st := ctx.KVStore(f.app.GetKey(distrotypes.StoreKey))
	it := st.Iterator(nil, nil)
	var keys [][]byte
	for ; it.Valid(); it.Next() {
		keys = append(keys, it.Key())
	}
	require.NoError(t, it.Close())
	for _, k := range keys {
		st.Delete(k)
	}
	mod, ok := f.app.ModuleManager.Modules[distrotypes.ModuleName].(module.HasABCIGenesis)
	require.True(t, ok)
	mod.InitGenesis(ctx, f.app.AppCodec(), exported[distrotypes.ModuleName])
	reexported, err := f.app.ModuleManager.ExportGenesisForModules(ctx, f.app.AppCodec(), modules)
	require.NoError(t, err)
	require.JSONEq(t, string(exported[distrotypes.ModuleName]), string(reexported[distrotypes.ModuleName]))
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(ctx))
}
