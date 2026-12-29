package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	vestingtypes "github.com/cosmos/cosmos-sdk/x/auth/vesting/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	networkkeeper "github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// The planted-account attack (security audit, finding 1): a message that
// creates an account at any address it names (here x/network's
// MsgAuthorizeActivationKey, whose activation address gets an account) is
// sent with the distro module address or the bond account's, distro_bonds,
// before the module has used them. Were an ordinary account stored there, the bank keeper would
// panic loading the module account, so claims (ErrMinterUnavailable) and
// challenge filings would fail until a software upgrade.
//
// The chain starts through genesis, which stores both module accounts with
// the app's permissions, so the message finds an account and creates none.
// Each stays the module account; a challenge is filed and
// rejected, and a claim pays, afterwards.
func TestDistroPlantedModuleAccount(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	c := newChallengeApp(t)
	requireModuleAccounts := func() {
		t.Helper()
		for name, perm := range map[string]string{distrotypes.ModuleName: authtypes.Minter, distrotypes.BondAccountName: authtypes.Burner} {
			macc, ok := c.app.AccountKeeper.GetAccount(c.queryCtx(), authtypes.NewModuleAddress(name)).(sdk.ModuleAccountI)
			require.True(t, ok, "the account at the %s address is the module account", name)
			require.Equal(t, name, macc.GetName())
			require.Equal(t, []string{perm}, macc.GetPermissions())
		}
	}
	requireModuleAccounts()

	// The attack, on both addresses.
	ctx := c.uncachedCtx()
	for _, name := range []string{distrotypes.ModuleName, distrotypes.BondAccountName} {
		_, err := networkkeeper.NewMsgServerImpl(c.app.NetworkKeeper).AuthorizeActivationKey(ctx, &networktypes.MsgAuthorizeActivationKey{
			Operator: c.operator.addr.String(), ActivationAddress: authtypes.NewModuleAddress(name).String(),
		})
		require.NoError(t, err, "an address whose account exists is authorized as before")
	}
	c.nextBlock(t)
	requireModuleAccounts()

	// A challenge is filed and rejected.
	id := c.fileAndReview(t)
	res := c.reject(t, id, "0")
	require.Zero(t, res.Code, res.Log)
	c.requireBondsHeld(t)

	// A claim pays.
	tr := newAppTree(t, 3)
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
	requireModuleAccounts()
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

// An account stored at the bond account's address that is not the bond
// account, here a vesting account holding the bonds, as when coins were
// sent there before the bond account was stored, is turned into the bond
// account by ReplaceEarlierModule, keeping its account number and its
// balance; the challenge whose bond it holds is then ruled on as usual.
func TestDistroBondAccountTakesOverStoredAccount(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	c := newChallengeApp(t)
	id := c.fileAndReview(t)
	bondsAddr := authtypes.NewModuleAddress(distrotypes.BondAccountName)
	ctx := c.uncachedCtx()
	gs, err := c.app.DistroKeeper.ExportGenesis(ctx)
	require.NoError(t, err)
	c.app.AccountKeeper.RemoveAccount(ctx, c.app.AccountKeeper.GetAccount(ctx, bondsAddr))
	base, ok := c.app.AccountKeeper.NewAccountWithAddress(ctx, bondsAddr).(*authtypes.BaseAccount)
	require.True(t, ok)
	number := base.GetAccountNumber()
	vesting, err := vestingtypes.NewContinuousVestingAccount(base, sdk.NewCoins(sdk.NewInt64Coin("stake", 1_000)),
		ctx.BlockTime().Unix(), ctx.BlockTime().Unix()+1_000_000)
	require.NoError(t, err)
	c.app.AccountKeeper.SetAccount(ctx, vesting)
	held := c.stake(t, bondsAddr)
	require.Equal(t, math.NewInt(1_000), held)

	require.NoError(t, c.app.DistroKeeper.ReplaceEarlierModule(ctx, gs))
	macc, ok := c.app.AccountKeeper.GetAccount(ctx, bondsAddr).(sdk.ModuleAccountI)
	require.True(t, ok)
	require.Equal(t, distrotypes.BondAccountName, macc.GetName())
	require.Equal(t, number, macc.GetAccountNumber())
	require.Equal(t, []string{authtypes.Burner}, macc.GetPermissions())
	c.nextBlock(t)
	require.Equal(t, held, c.stake(t, bondsAddr))

	balance := c.stake(t, c.challenger.addr)
	res := c.reject(t, id, "0.5")
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, balance.AddRaw(500), c.stake(t, c.challenger.addr))
	c.requireBondsHeld(t)
}
