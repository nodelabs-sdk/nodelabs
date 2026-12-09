package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	networkkeeper "github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// The planted-account attack (security audit, finding 1): a message that
// creates an account at any address it names (here x/network's
// MsgAuthorizeActivationKey, whose activation address gets an account) is
// sent with the distro module address, before the module has used its
// account. Were an ordinary account stored there, the bank keeper would
// panic loading the module account, so claims (ErrMinterUnavailable) and
// challenge filings would fail until a software upgrade.
//
// The chain starts through genesis, which stores the distro module account
// with the app's permissions, so the message finds an account and creates
// none. The account stays the module account; a challenge is filed and
// rejected, and a claim pays, afterwards.
func TestDistroPlantedModuleAccount(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	c := newChallengeApp(t)
	moduleAddr := authtypes.NewModuleAddress(distrotypes.ModuleName)
	requireModuleAccount := func() {
		t.Helper()
		macc, ok := c.app.AccountKeeper.GetAccount(c.queryCtx(), moduleAddr).(sdk.ModuleAccountI)
		require.True(t, ok, "the account at the distro module address is the module account")
		require.Equal(t, distrotypes.ModuleName, macc.GetName())
		require.True(t, macc.HasPermission(authtypes.Minter))
		require.True(t, macc.HasPermission(authtypes.Burner))
	}
	requireModuleAccount()

	// The attack.
	ctx := c.uncachedCtx()
	_, err := networkkeeper.NewMsgServerImpl(c.app.NetworkKeeper).AuthorizeActivationKey(ctx, &networktypes.MsgAuthorizeActivationKey{
		Operator: c.operator.addr.String(), ActivationAddress: moduleAddr.String(),
	})
	require.NoError(t, err, "an address whose account exists is authorized as before")
	c.nextBlock(t)
	requireModuleAccount()

	// A challenge is filed and rejected.
	id := c.fileAndReview(t)
	res := c.reject(t, id, "0")
	require.Zero(t, res.Code, res.Log)
	c.requireBondsHeld(t)

	// A claim pays.
	tr := newAppTree(t, 3)
	c.licenseWeights(t)
	big := c.newVoter(t, keyTypes[0], 100)
	c.makeValidator(t, big.operator.addr, 100)
	totals := map[string]math.Int{"network.node.lite": math.ZeroInt(), "network.node.trust": math.ZeroInt()}
	for i, a := range tr.amounts {
		totals[tr.types[i]] = totals[tr.types[i]].Add(a)
	}
	m := votetest.New(big.agent.addr.String(), "network", voteDate, 1, 1, c.snapshotHeight(t, voteDate), "claims",
		distrotypes.RewardTypeAmount{RewardType: "network.node.lite", Amount: totals["network.node.lite"]},
		distrotypes.RewardTypeAmount{RewardType: "network.node.trust", Amount: totals["network.node.trust"]})
	m.RewardsRoot = tr.root.Bytes()
	m.Summary.RewardCount = uint64(len(tr.amounts))
	res = c.zeroFee(t, big.agent, votetest.Seal(c.inAppDenom(m), testChainID, 3))
	require.Zero(t, res.Code, res.Log)
	for i := 0; i < 20 && c.distribution(t, "network", voteDate).Status != distrotypes.StatusFinalized; i++ {
		c.time = c.time.Add(12 * time.Hour)
		c.nextBlock(t)
	}
	require.Equal(t, distrotypes.StatusFinalized, c.distribution(t, "network", voteDate).Status)
	claimer := newTestAccount()
	ctx = c.uncachedCtx()
	c.app.AccountKeeper.SetAccount(ctx, c.app.AccountKeeper.NewAccountWithAddress(ctx, claimer.addr))
	c.nextBlock(t)
	c.fund(t, claimer.addr)
	denom := c.app.DistroKeeper.GetConfig().RewardDenom
	before := c.app.BankKeeper.GetBalance(c.queryCtx(), tr.recipients[0], denom).Amount
	res = c.paid(t, claimer, tr.claim(claimer.addr, 0))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, before.Add(tr.amounts[0]), c.app.BankKeeper.GetBalance(c.queryCtx(), tr.recipients[0], denom).Amount)
	requireModuleAccount()
	require.NoError(t, c.app.DistroKeeper.CheckInvariants(c.queryCtx()))
}

// On a chain whose distro module account is not stored (one started before
// InitGenesis stored it), the creating messages refuse the module address
// with the app's real account keeper; an ordinary account stored there by
// another route (an EVM state object at the address, say) makes
// ReplaceEarlierModule refuse with ErrMinterUnavailable, writing nothing;
// and ReplaceEarlierModule with no account stored stores the module
// account, after which challenges work.
func TestDistroReplaceStoresModuleAccount(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	c := newChallengeApp(t)
	moduleAddr := authtypes.NewModuleAddress(distrotypes.ModuleName)
	ctx := c.uncachedCtx()
	gs, err := c.app.DistroKeeper.ExportGenesis(ctx)
	require.NoError(t, err)
	c.app.AccountKeeper.RemoveAccount(ctx, c.app.AccountKeeper.GetAccount(ctx, moduleAddr))
	require.Nil(t, c.app.AccountKeeper.GetAccount(ctx, moduleAddr))

	_, err = networkkeeper.NewMsgServerImpl(c.app.NetworkKeeper).AuthorizeActivationKey(ctx, &networktypes.MsgAuthorizeActivationKey{
		Operator: c.operator.addr.String(), ActivationAddress: moduleAddr.String(),
	})
	require.ErrorIs(t, err, networktypes.ErrModuleAccountAddress)

	planted := c.app.AccountKeeper.NewAccountWithAddress(ctx, moduleAddr)
	c.app.AccountKeeper.SetAccount(ctx, planted)
	err = c.app.DistroKeeper.ReplaceEarlierModule(ctx, gs)
	require.ErrorIs(t, err, distrotypes.ErrMinterUnavailable)
	_, isModule := c.app.AccountKeeper.GetAccount(ctx, moduleAddr).(sdk.ModuleAccountI)
	require.False(t, isModule, "the planted account is left as it was")

	c.app.AccountKeeper.RemoveAccount(ctx, planted)
	require.NoError(t, c.app.DistroKeeper.ReplaceEarlierModule(ctx, gs))
	macc, ok := c.app.AccountKeeper.GetAccount(ctx, moduleAddr).(sdk.ModuleAccountI)
	require.True(t, ok)
	require.True(t, macc.HasPermission(authtypes.Minter))
	c.nextBlock(t)

	id := c.fileAndReview(t)
	res := c.reject(t, id, "0")
	require.Zero(t, res.Code, res.Log)
	c.requireBondsHeld(t)
}
