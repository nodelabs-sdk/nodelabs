package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// TestDistroWalletHold holds a wallet with a real transaction, sees its claim
// refused as ineligible (claim.wallet_hold, D-180) and nothing paid, releases it
// with another, and sees the same claim paid. The holds are read back
// through the query service. It logs the gas a hold and a release of 1 and
// of 100 wallets use, and checks that a memo on a hold is refused.
func TestDistroWalletHold(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newVotingAppFixture(t)
	denom := f.app.DistroKeeper.GetConfig().RewardDenom
	tr := newAppTree(t, 3)
	held := tr.recipients[0]

	// Vote, approve and finalize network voteDate with the tree.
	big := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, big.operator.addr, 100)
	totals := map[string]math.Int{"network.node.lite": math.ZeroInt(), "network.node.trust": math.ZeroInt()}
	for i, a := range tr.amounts {
		totals[tr.types[i]] = totals[tr.types[i]].Add(a)
	}
	m := votetest.New(big.agent.addr.String(), "network", voteDate, 1, 1, f.snapshotHeight(t, voteDate), "holds",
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

	// A warden holding both wallet actions, and a claimer.
	warden, claimer := newTestAccount(), newTestAccount()
	ctx := f.uncachedCtx()
	for _, a := range []testAccount{warden, claimer} {
		f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, a.addr))
	}
	// Built from JSON so that this package does not import the access
	// module (it would change go.mod), as the challenge test does.
	var grant distrotypes.MsgGrantAccess
	require.NoError(t, json.Unmarshal([]byte(`{"grants":[{"action":"`+distrotypes.ActionWalletHold+`"},{"action":"`+
		distrotypes.ActionWalletRelease+`"}]}`), &grant))
	require.Len(t, grant.Grants, 2)
	require.NoError(t, f.app.DistroKeeper.Grants.GrantTo(ctx, warden.addr.String(), grant.Grants))
	f.nextBlock(t)
	for _, a := range []testAccount{warden, claimer} {
		f.fund(t, a.addr)
	}
	q := distrokeeper.NewQuerier(f.app.DistroKeeper)
	holdOf := func(w sdk.AccAddress) distrotypes.WalletHold {
		t.Helper()
		r, err := q.WalletHold(f.queryCtx(), &distrotypes.QueryWalletHoldRequest{Wallet: w.String()})
		require.NoError(t, err)
		return r.Hold
	}
	bal := func(a sdk.AccAddress) math.Int { return f.app.BankKeeper.GetBalance(f.queryCtx(), a, denom).Amount }
	supply := func() math.Int { return f.app.BankKeeper.GetSupply(f.queryCtx(), denom).Amount }

	// The claimer may not hold.
	res = f.paid(t, claimer, &distrotypes.MsgHoldWallets{Signer: claimer.addr.String(), Wallets: []string{held.String()}})
	requireCode(t, distrotypes.ErrUnauthorized, res.Code, res.Codespace, res.Log)
	// A memo on a hold is refused.
	memo := f.nextBlock(t, f.signTxWith(t, signOpts{memo: "hi"}, warden, paidGas, f.paidFee(paidGas),
		&distrotypes.MsgHoldWallets{Signer: warden.addr.String(), Wallets: []string{held.String()}}))[0]
	requireCode(t, distrotypes.ErrMemoNotAllowed, memo.Code, memo.Codespace, memo.Log)
	_, err := q.WalletHold(f.queryCtx(), &distrotypes.QueryWalletHoldRequest{Wallet: held.String()})
	require.ErrorIs(t, err, distrotypes.ErrWalletHoldNotFound, "not on hold")

	// Held with a real transaction.
	hold1 := f.paid(t, warden, &distrotypes.MsgHoldWallets{Signer: warden.addr.String(), Wallets: []string{held.String()}, Reason: "reported stolen"})
	require.Zero(t, hold1.Code, hold1.Log)
	h := holdOf(held)
	require.Equal(t, warden.addr.String(), h.HeldBy)
	require.Equal(t, "reported stolen", h.Reason)
	all, err := q.WalletHolds(f.queryCtx(), &distrotypes.QueryWalletHoldsRequest{})
	require.NoError(t, err)
	require.Len(t, all.Holds, 1)

	// The claim of its leaf is refused, and nothing is paid or minted.
	s := supply()
	res = f.paid(t, claimer, tr.claim(claimer.addr, 0))
	requireCode(t, distrotypes.ErrRewardsIneligible, res.Code, res.Codespace, res.Log)
	require.Contains(t, res.Log, distrotypes.ReasonWalletHold)
	require.True(t, bal(held).IsZero())
	require.Zero(t, f.distribution(t, "network", voteDate).LeavesClaimed)
	mt, err := f.app.DistroKeeper.GetModuleTotals(f.queryCtx())
	require.NoError(t, err)
	require.True(t, mt.MintedTotal.IsZero())
	require.True(t, supply().LTE(s), "no mint: supply only falls by fees")

	// Released with a real transaction, the same claim pays.
	release1 := f.paid(t, warden, &distrotypes.MsgReleaseWallets{Signer: warden.addr.String(), Wallets: []string{held.String()}, Reason: "cleared"})
	require.Zero(t, release1.Code, release1.Log)
	_, err = q.WalletHold(f.queryCtx(), &distrotypes.QueryWalletHoldRequest{Wallet: held.String()})
	require.ErrorIs(t, err, distrotypes.ErrWalletHoldNotFound)
	s = supply()
	res = f.paid(t, claimer, tr.claim(claimer.addr, 0))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, tr.amounts[0], bal(held))
	require.Equal(t, uint64(1), f.distribution(t, "network", voteDate).LeavesClaimed)
	require.Equal(t, s.Add(tr.amounts[0]), supply(), "supply rose by the claim")

	// 100 wallets held and released in one transaction each.
	hundred := make([]string, 100)
	for i := range hundred {
		hundred[i] = newTestAccount().addr.String()
	}
	hold100 := f.paid(t, warden, &distrotypes.MsgHoldWallets{Signer: warden.addr.String(), Wallets: hundred, Reason: "reported stolen"})
	require.Zero(t, hold100.Code, hold100.Log)
	all, err = q.WalletHolds(f.queryCtx(), &distrotypes.QueryWalletHoldsRequest{})
	require.NoError(t, err)
	require.Len(t, all.Holds, 100)
	release100 := f.paid(t, warden, &distrotypes.MsgReleaseWallets{Signer: warden.addr.String(), Wallets: hundred, Reason: "cleared"})
	require.Zero(t, release100.Code, release100.Log)
	t.Logf("gas used: hold of 1 wallet %d, of 100 wallets %d; release of 1 wallet %d, of 100 wallets %d",
		hold1.GasUsed, hold100.GasUsed, release1.GasUsed, release100.GasUsed)
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(f.queryCtx()))
}
