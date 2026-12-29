package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"

	distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// challengeApp is the voting app fixture with a challenger holding 10,000
// stake and a reviewer holding every challenge action for network, both
// with fee coins, and no inflation, so that the stake supply and the
// community pool move only by what the challenges do. The bond is 1,000
// stake (distroGenesis).
type challengeApp struct {
	*appFixture
	challenger, reviewer testAccount
}

func newChallengeApp(t *testing.T) *challengeApp {
	t.Helper()
	f := newVotingAppFixture(t)
	require.NotEqual(t, "stake", evmDenom(), "fees must not move the bond denomination")
	c := &challengeApp{appFixture: f, challenger: newTestAccount(), reviewer: newTestAccount()}
	ctx := f.uncachedCtx()
	params, err := f.app.MintKeeper.Params.Get(ctx)
	require.NoError(t, err)
	params.InflationMin, params.InflationMax = math.LegacyZeroDec(), math.LegacyZeroDec()
	require.NoError(t, f.app.MintKeeper.Params.Set(ctx, params))
	require.NoError(t, f.app.MintKeeper.Minter.Set(ctx, minttypes.Minter{Inflation: math.LegacyZeroDec(), AnnualProvisions: math.LegacyZeroDec()}))
	for _, a := range []testAccount{c.challenger, c.reviewer} {
		f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, a.addr))
	}
	// The grants are built from JSON so that this package does not import
	// the access module (it would change go.mod).
	var grant distrotypes.MsgGrantAccess
	var list []string
	for _, a := range []string{distrotypes.ActionChallengeReview, distrotypes.ActionChallengeUphold, distrotypes.ActionChallengeReject,
		distrotypes.ActionChallengeClose} {
		list = append(list, fmt.Sprintf(`{"action":%q}`, a))
	}
	require.NoError(t, json.Unmarshal([]byte(`{"grants":[`+strings.Join(list, ",")+`]}`), &grant))
	require.Len(t, grant.Grants, 4)
	require.NoError(t, f.app.DistroKeeper.Grants.GrantTo(ctx, c.reviewer.addr.String(), grant.Grants))
	f.fundBond(t, c.challenger.addr, math.NewInt(10_000))
	f.nextBlock(t)
	f.fund(t, c.challenger.addr)
	f.fund(t, c.reviewer.addr)
	return c
}

func (c *challengeApp) stake(t *testing.T, addr sdk.AccAddress) math.Int {
	t.Helper()
	return c.app.BankKeeper.GetBalance(c.queryCtx(), addr, "stake").Amount
}

func (c *challengeApp) supply(t *testing.T) math.Int {
	t.Helper()
	return c.app.BankKeeper.GetSupply(c.queryCtx(), "stake").Amount
}

func (c *challengeApp) communityPool(t *testing.T) math.LegacyDec {
	t.Helper()
	fp, err := c.app.DistrKeeper.FeePool.Get(c.queryCtx())
	require.NoError(t, err)
	return fp.CommunityPool.AmountOf("stake")
}

// requireBondsHeld requires the bond account's stake, distro_bonds', to
// equal the bonds of the OPEN and UNDER_REVIEW challenges, and the distro
// module account to hold no stake: no bond goes through it.
func (c *challengeApp) requireBondsHeld(t *testing.T) {
	t.Helper()
	ctx := c.queryCtx()
	held := math.ZeroInt()
	require.NoError(t, c.app.DistroKeeper.Challenges.Walk(ctx, nil, func(_ uint64, ch distrotypes.Challenge) (bool, error) {
		if distrotypes.IsUnresolved(ch.Status) {
			held = held.Add(ch.Bond.Amount)
		}
		return false, nil
	}))
	require.Equal(t, held, c.stake(t, authtypes.NewModuleAddress(distrotypes.BondAccountName)), "distro_bonds holds the bonds")
	require.True(t, c.stake(t, authtypes.NewModuleAddress(distrotypes.ModuleName)).IsZero(), "the module account holds none")
	require.NoError(t, c.app.DistroKeeper.CheckChallenges(ctx))
}

func (c *challengeApp) deliver(t *testing.T, signer testAccount, msg sdk.Msg) *abci.ExecTxResult {
	t.Helper()
	return c.paid(t, signer, msg)
}

// fileAndReview files a challenge on network voteDate and reviews it, each
// in its own transaction, and returns its id.
func (c *challengeApp) fileAndReview(t *testing.T) uint64 {
	t.Helper()
	before := c.stake(t, c.challenger.addr)
	res := c.deliver(t, c.challenger, &distrotypes.MsgFileChallenge{Challenger: c.challenger.addr.String(), DistributionType: "network",
		Date: voteDate, Bond: c.bond(t), Summary: "node X is paid twice"})
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, before.SubRaw(1_000), c.stake(t, c.challenger.addr), "filing takes the bond")
	seq, err := c.app.DistroKeeper.ChallengeSeq.Peek(c.queryCtx())
	require.NoError(t, err)
	c.requireBondsHeld(t)
	res = c.deliver(t, c.reviewer, &distrotypes.MsgReviewChallenge{Signer: c.reviewer.addr.String(), ChallengeId: seq,
		DistributionType: "network", Date: voteDate})
	require.Zero(t, res.Code, res.Log)
	return seq
}

// bond is challenges.bond now, which a filing must state.
func (c *challengeApp) bond(t *testing.T) sdk.Coin {
	t.Helper()
	p, err := c.app.DistroKeeper.GetParams(c.queryCtx())
	require.NoError(t, err)
	return p.Challenges.Bond
}

func (c *challengeApp) reject(t *testing.T, id uint64, fraction string) *abci.ExecTxResult {
	t.Helper()
	return c.deliver(t, c.reviewer, &distrotypes.MsgRejectChallenge{Signer: c.reviewer.addr.String(), ChallengeId: id,
		DistributionType: "network", Date: voteDate, SlashFraction: math.LegacyMustNewDecFromStr(fraction), ResolutionSummary: "the tree is correct"})
}

func (c *challengeApp) status(t *testing.T, id uint64) distrotypes.ChallengeStatus {
	t.Helper()
	ch, err := c.app.DistroKeeper.Challenges.Get(c.queryCtx(), id)
	require.NoError(t, err)
	return ch.Status
}

// updateSlashing changes the slash destination through MsgUpdateParams, as
// governance would, and commits it when it is accepted.
func (c *challengeApp) updateSlashing(t *testing.T, s distrotypes.Slashing) error {
	t.Helper()
	ctx := c.uncachedCtx()
	p, err := c.app.DistroKeeper.GetParams(ctx)
	require.NoError(t, err)
	p.Challenges.Slashing = s
	_, err = distrokeeper.NewMsgServerImpl(c.app.DistroKeeper).UpdateParams(ctx, &distrotypes.MsgUpdateParams{
		Authority: c.app.DistroKeeper.GetAuthority(), Params: p})
	c.nextBlock(t)
	return err
}

// TestDistroChallengeBonds runs challenge messages, delivered in blocks,
// against the app's own bank, account and community pool keepers: the bond
// is taken on filing and refused to a filer who cannot pay it; a rejection
// pays its slash to each destination and returns the rest; a blocked
// recipient is refused; an uphold returns the whole bond; and the bond
// account, distro_bonds, holds exactly the bonds of the challenges not
// ruled on after each step, the module account none. Last, the stored bond
// account loses Burner: the BURN destination is refused when set and when
// a ruling slashes, with no panic.
func TestDistroChallengeBonds(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	c := newChallengeApp(t)
	steps := []struct {
		name string
		run  func(*testing.T, *challengeApp)
	}{
		{"FilerWithTooLittleBalance", testFilerWithTooLittleBalance},
		{"RejectToCommunityPool", testRejectToCommunityPool},
		{"RejectBurns", testRejectBurns},
		{"RejectToRecipient", testRejectToRecipient},
		{"BlockedRecipientRefused", testBlockedRecipientRefused},
		{"UpholdReturnsWholeBond", testUpholdReturnsWholeBond},
		// Last: it takes Burner from the stored module account.
		{"StoredModuleAccountWithoutBurner", testStoredModuleAccountWithoutBurner},
	}
	for _, step := range steps {
		if !t.Run(step.name, func(t *testing.T) { step.run(t, c) }) {
			t.FailNow()
		}
	}
	require.NoError(t, c.app.DistroKeeper.CheckInvariants(c.queryCtx()))
}

func testFilerWithTooLittleBalance(t *testing.T, c *challengeApp) {
	poor := newTestAccount()
	ctx := c.uncachedCtx()
	c.app.AccountKeeper.SetAccount(ctx, c.app.AccountKeeper.NewAccountWithAddress(ctx, poor.addr))
	c.fundBond(t, poor.addr, math.NewInt(999))
	c.nextBlock(t)
	c.fund(t, poor.addr)
	res := c.deliver(t, poor, &distrotypes.MsgFileChallenge{Challenger: poor.addr.String(), DistributionType: "network",
		Date: voteDate, Bond: c.bond(t), Summary: "too poor"})
	requireCode(t, distrotypes.ErrInsufficientBond, res.Code, res.Codespace, res.Log)
	require.Equal(t, math.NewInt(999), c.stake(t, poor.addr))
	c.requireBondsHeld(t)
}

func testRejectToCommunityPool(t *testing.T, c *challengeApp) {
	p, err := c.app.DistroKeeper.GetParams(c.queryCtx())
	require.NoError(t, err)
	require.Equal(t, distrotypes.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL, p.Challenges.Slashing.Destination)
	id := c.fileAndReview(t)
	pool, balance := c.communityPool(t), c.stake(t, c.challenger.addr)
	res := c.reject(t, id, "0.25")
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, math.LegacyNewDec(250), c.communityPool(t).Sub(pool), "the fee pool rises by the slash")
	require.Equal(t, balance.AddRaw(750), c.stake(t, c.challenger.addr), "the rest returned")
	require.Equal(t, distrotypes.ChallengeRejected, c.status(t, id))
	c.requireBondsHeld(t)
}

func testRejectBurns(t *testing.T, c *challengeApp) {
	require.NoError(t, c.updateSlashing(t, distrotypes.Slashing{Destination: distrotypes.SlashDestination_SLASH_DESTINATION_BURN}))
	id := c.fileAndReview(t)
	supply, balance := c.supply(t), c.stake(t, c.challenger.addr)
	res := c.reject(t, id, "0.5")
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, supply.SubRaw(500), c.supply(t), "total supply falls by the slash")
	require.Equal(t, balance.AddRaw(500), c.stake(t, c.challenger.addr))
	c.requireBondsHeld(t)
}

func testRejectToRecipient(t *testing.T, c *challengeApp) {
	recipient := newTestAccount().addr
	require.NoError(t, c.updateSlashing(t, distrotypes.Slashing{Destination: distrotypes.SlashDestination_SLASH_DESTINATION_RECIPIENT,
		Recipient: recipient.String()}))
	id := c.fileAndReview(t)
	balance := c.stake(t, c.challenger.addr)
	res := c.reject(t, id, "0.3")
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, math.NewInt(300), c.stake(t, recipient), "the recipient's balance rises by the slash")
	require.Equal(t, balance.AddRaw(700), c.stake(t, c.challenger.addr))
	c.requireBondsHeld(t)
}

func testBlockedRecipientRefused(t *testing.T, c *challengeApp) {
	blocked := authtypes.NewModuleAddress(distrtypes.ModuleName)
	require.True(t, c.app.BankKeeper.BlockedAddr(blocked))
	to := distrotypes.Slashing{Destination: distrotypes.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: blocked.String()}
	err := c.updateSlashing(t, to)
	require.ErrorIs(t, err, distrotypes.ErrSlashDestinationUnavailable)
	require.Equal(t, uint32(1145), distrotypes.ErrSlashDestinationUnavailable.ABCICode())

	// In force all the same (written without the check, as by an earlier
	// binary), a ruling that slashes to it is refused and moves nothing.
	id := c.fileAndReview(t)
	c.setDistroParams(t, func(p *distrotypes.Params) { p.Challenges.Slashing = to })
	balance, theirs := c.stake(t, c.challenger.addr), c.stake(t, blocked)
	res := c.reject(t, id, "0.5")
	requireCode(t, distrotypes.ErrSlashDestinationUnavailable, res.Code, res.Codespace, res.Log)
	require.Equal(t, uint32(1145), res.Code)
	require.Equal(t, distrotypes.ChallengeUnderReview, c.status(t, id))
	require.Equal(t, balance, c.stake(t, c.challenger.addr))
	require.Equal(t, theirs, c.stake(t, blocked))
	c.requireBondsHeld(t)
	res = c.reject(t, id, "0")
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, balance.AddRaw(1_000), c.stake(t, c.challenger.addr))
	c.requireBondsHeld(t)
	require.NoError(t, c.updateSlashing(t, distrotypes.Slashing{Destination: distrotypes.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL}))
}

func testUpholdReturnsWholeBond(t *testing.T, c *challengeApp) {
	id := c.fileAndReview(t)
	balance := c.stake(t, c.challenger.addr)
	res := c.deliver(t, c.reviewer, &distrotypes.MsgUpholdChallenge{Signer: c.reviewer.addr.String(), ChallengeId: id,
		DistributionType: "network", Date: voteDate, ResolutionSummary: "double counted"})
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, balance.AddRaw(1_000), c.stake(t, c.challenger.addr))
	require.Equal(t, distrotypes.ChallengeUpheld, c.status(t, id))
	c.requireBondsHeld(t)
}

// testStoredModuleAccountWithoutBurner: the app's permission map gives the
// bond account, distro_bonds, Burner, but the account stored earlier has
// none, as on a chain whose bond account was stored with other
// permissions. Setting BURN is refused, and with BURN already in force a
// ruling that slashes fails with 1145, not a panic, leaving the challenge
// under review and the bond in distro_bonds. A ruling that slashes nothing
// goes through.
func testStoredModuleAccountWithoutBurner(t *testing.T, c *challengeApp) {
	burn := distrotypes.Slashing{Destination: distrotypes.SlashDestination_SLASH_DESTINATION_BURN}
	require.NoError(t, c.updateSlashing(t, burn))
	id := c.fileAndReview(t)

	ctx := c.uncachedCtx()
	stored, ok := c.app.AccountKeeper.GetModuleAccount(ctx, distrotypes.BondAccountName).(*authtypes.ModuleAccount)
	require.True(t, ok)
	require.True(t, stored.HasPermission(authtypes.Burner))
	c.app.AccountKeeper.SetModuleAccount(ctx, authtypes.NewModuleAccount(stored.BaseAccount, distrotypes.BondAccountName))
	c.nextBlock(t)
	_, perms := c.app.AccountKeeper.GetModuleAddressAndPermissions(distrotypes.BondAccountName)
	require.Contains(t, perms, authtypes.Burner, "the app's map still gives Burner")

	err := c.updateSlashing(t, burn)
	require.ErrorIs(t, err, distrotypes.ErrSlashDestinationUnavailable)
	require.ErrorContains(t, err, "stored")

	balance, supply := c.stake(t, c.challenger.addr), c.supply(t)
	res := c.reject(t, id, "0.5")
	requireCode(t, distrotypes.ErrSlashDestinationUnavailable, res.Code, res.Codespace, res.Log)
	require.Equal(t, uint32(1145), res.Code)
	require.NotContains(t, res.Log, "panic")
	require.Equal(t, distrotypes.ChallengeUnderReview, c.status(t, id))
	require.Equal(t, balance, c.stake(t, c.challenger.addr))
	require.Equal(t, supply, c.supply(t))
	c.requireBondsHeld(t)

	res = c.reject(t, id, "0")
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, balance.AddRaw(1_000), c.stake(t, c.challenger.addr))
	require.Equal(t, distrotypes.ChallengeRejected, c.status(t, id))
	c.requireBondsHeld(t)
}
