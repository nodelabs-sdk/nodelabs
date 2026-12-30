package keeper_test

import (
	"maps"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	vestingtypes "github.com/cosmos/cosmos-sdk/x/auth/vesting/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// balances copies every balance of the test bank, and what it burned.
func balances(f *keepertest.Fixture) (map[string]sdk.Coins, sdk.Coins) {
	return maps.Clone(f.Bank.Balances), f.Bank.Burned
}

// Every bond moves between the challenger and the bond account,
// distro_bonds, and a slash from there to its destination: exact amounts on
// each account, and the module account, which claims are paid through,
// never changes.
func TestBondAccountMovements(t *testing.T) {
	setSlashing := func(t *testing.T, cf *challengeFixture, s types.Slashing) {
		p, err := cf.Keeper.GetParams(cf.Ctx)
		require.NoError(t, err)
		p.Challenges.Slashing = s
		_, err = cf.ms.UpdateParams(cf.Ctx, &types.MsgUpdateParams{Authority: cf.Authority, Params: p})
		require.NoError(t, err)
	}
	module := keepertest.ModuleAddress(types.ModuleName).String()
	bonds := keepertest.ModuleAddress(types.BondAccountName).String()

	// filed files and reviews a challenge, checking the filing's two
	// balances, and returns the challenge and the balances before the ruling.
	filed := func(t *testing.T, cf *challengeFixture) (sdk.Context, uint64) {
		ctx := cf.tx(t, "2026-11-10T00:30:00Z")
		cf.Bank.Fund(module, stake(77))
		before := cf.Bank.Balance(cf.challenger, "stake")
		id := cf.file(t, ctx, "2026-11-02")
		require.Equal(t, before.Sub(stake(1_000)), cf.Bank.Balance(cf.challenger, "stake"), "the bond leaves the challenger")
		require.Equal(t, sdk.NewCoins(stake(1_000)), cf.Bank.BondBalance(), "and arrives in distro_bonds")
		require.Equal(t, sdk.NewCoins(stake(77)), cf.Bank.ModuleBalance(), "the module account is untouched")
		cf.review(t, ctx, id)
		return ctx, id
	}
	// moved checks that, against before, exactly the given changes happened.
	moved := func(t *testing.T, cf *challengeFixture, before map[string]sdk.Coins, burnedBefore sdk.Coins, burned int64, changes map[string]int64) {
		t.Helper()
		for addr, bal := range cf.Bank.Balances {
			want := before[addr].AmountOf("stake").AddRaw(changes[addr])
			require.True(t, want.Equal(bal.AmountOf("stake")), "%s: %s, want %s", addr, bal.AmountOf("stake"), want)
		}
		for addr, n := range changes {
			require.Equal(t, before[addr].AmountOf("stake").AddRaw(n).String(), cf.Bank.Balances[addr].AmountOf("stake").String(), addr)
		}
		require.Equal(t, burnedBefore.AmountOf("stake").AddRaw(burned).String(), cf.Bank.Burned.AmountOf("stake").String(), "burned")
	}

	t.Run("reject, burned", func(t *testing.T) {
		cf := newChallengeFixture(t)
		setSlashing(t, cf, types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_BURN})
		ctx, id := filed(t, cf)
		before, burned := balances(cf.Fixture)
		require.NoError(t, cf.reject(ctx, id, "0.5", nil))
		moved(t, cf, before, burned, 500, map[string]int64{cf.challenger: 500, bonds: -1_000})
	})
	t.Run("reject, community pool", func(t *testing.T) {
		cf := newChallengeFixture(t)
		setSlashing(t, cf, types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL})
		ctx, id := filed(t, cf)
		before, burned := balances(cf.Fixture)
		require.NoError(t, cf.reject(ctx, id, "0.5", nil))
		pool := keepertest.ModuleAddress(keepertest.CommunityPoolModule).String()
		moved(t, cf, before, burned, 0, map[string]int64{cf.challenger: 500, bonds: -1_000, pool: 500})
	})
	t.Run("reject, recipient", func(t *testing.T) {
		cf := newChallengeFixture(t)
		recipient := sample.AccAddress()
		setSlashing(t, cf, types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: recipient})
		ctx, id := filed(t, cf)
		before, burned := balances(cf.Fixture)
		require.NoError(t, cf.reject(ctx, id, "0.25", nil))
		moved(t, cf, before, burned, 0, map[string]int64{cf.challenger: 750, bonds: -1_000, recipient: 250})
	})
	t.Run("uphold", func(t *testing.T) {
		cf := newChallengeFixture(t)
		ctx, id := filed(t, cf)
		before, burned := balances(cf.Fixture)
		_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "found"})
		require.NoError(t, err)
		moved(t, cf, before, burned, 0, map[string]int64{cf.challenger: 1_000, bonds: -1_000})
	})
	t.Run("reject, 0 slashes nothing", func(t *testing.T) {
		cf := newChallengeFixture(t)
		setSlashing(t, cf, types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_BURN})
		ctx, id := filed(t, cf)
		before, burned := balances(cf.Fixture)
		require.NoError(t, cf.reject(ctx, id, "0", nil))
		moved(t, cf, before, burned, 0, map[string]int64{cf.challenger: 1_000, bonds: -1_000})
		require.Equal(t, stake(0), *challengeOf(t, cf.Fixture, id).SlashedAmount)
	})
	t.Run("reject, 1 slashes all of it", func(t *testing.T) {
		cf := newChallengeFixture(t)
		setSlashing(t, cf, types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_BURN})
		ctx, id := filed(t, cf)
		before, burned := balances(cf.Fixture)
		require.NoError(t, cf.reject(ctx, id, "1", nil))
		moved(t, cf, before, burned, 1_000, map[string]int64{bonds: -1_000})
		require.Equal(t, stake(1_000), *challengeOf(t, cf.Fixture, id).SlashedAmount)
	})
	t.Run("reject with no slash fraction", func(t *testing.T) {
		cf := newChallengeFixture(t)
		ctx, id := filed(t, cf)
		before, burned := balances(cf.Fixture)
		c := challengeOf(t, cf.Fixture, id)
		ctx = ctx.WithEventManager(checkedEvents(t))
		_, err := keeper.NewMsgServerImpl(cf.Keeper).RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.reviewer, ChallengeId: id,
			DistributionType: "network", Date: "2026-11-02", ResolutionSummary: "fine"})
		require.ErrorIs(t, err, types.ErrInvalidSlashFraction)
		moved(t, cf, before, burned, 0, nil)
		require.Equal(t, c, challengeOf(t, cf.Fixture, id))
		require.Empty(t, ctx.EventManager().Events())
	})
	// A close never slashes, whatever the destination, and never reads it:
	// it returns the whole bond even when the destination is one the chain
	// cannot provide, and records a slashed_amount of 0.
	recipient := sample.AccAddress()
	closes := map[string]struct {
		slashing    types.Slashing
		unavailable func(cf *challengeFixture)
	}{
		"burn": {slashing: types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_BURN}},
		"burn, no burner permission": {slashing: types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_BURN}, unavailable: func(cf *challengeFixture) {
			cf.Accounts.Permissions[types.BondAccountName] = nil
			delete(cf.Accounts.Stored, bonds)
		}},
		"community pool":       {slashing: types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL}},
		"community pool, none": {slashing: types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL}, unavailable: func(cf *challengeFixture) { cf.SetCommunityPool(false); cf.ms = newMsgServer(cf.Fixture) }},
		"recipient":            {slashing: types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: recipient}},
		"recipient, blocked":   {slashing: types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: recipient}, unavailable: func(cf *challengeFixture) { cf.Bank.Blocked[recipient] = true }},
	}
	for name, c := range closes {
		t.Run("close, "+name, func(t *testing.T) {
			cf := newChallengeFixture(t)
			setSlashing(t, cf, c.slashing)
			ctx, id := filed(t, cf)
			if c.unavailable != nil {
				c.unavailable(cf)
				p, err := cf.Keeper.GetParams(ctx)
				require.NoError(t, err)
				require.ErrorIs(t, cf.reject(ctx.WithEventManager(checkedEvents(t)), id, "0.5", nil), types.ErrSlashDestinationUnavailable,
					"the destination is one a rejection that slashes can't use: %s", p.Challenges.Slashing.Destination)
			}
			before, burned := balances(cf.Fixture)
			ctx = ctx.WithEventManager(checkedEvents(t))
			_, err := cf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "withdrawn"})
			require.NoError(t, err)
			moved(t, cf, before, burned, 0, map[string]int64{cf.challenger: 1_000, bonds: -1_000})
			ch := challengeOf(t, cf.Fixture, id)
			require.Equal(t, types.ChallengeClosed, ch.Status)
			require.Equal(t, stake(0), *ch.SlashedAmount)
			closed := eventsOf(ctx, types.EventTypeChallengeClosed)
			require.Len(t, closed, 1)
			require.Equal(t, stake(1_000).String(), attr(t, closed[0], types.AttributeKeyReturnedAmount))
		})
	}
}

// An account that holds challenge.close but not challenge.reject can end a
// challenge only by returning its whole bond: it cannot reject it, and a
// close has no way to slash.
func TestCloseOnlyCannotSlash(t *testing.T) {
	cf := newChallengeFixture(t)
	closer := sample.AccAddress()
	require.NoError(t, cf.Keeper.Grants.GrantTo(cf.Ctx, closer, []accesstypes.ActionScopes{{Action: types.ActionChallengeClose}}))
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	before, burned := balances(cf.Fixture)
	_, err := cf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: closer, ChallengeId: id, SlashFraction: dec("1"), ResolutionSummary: "abusive"})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	require.Equal(t, before, cf.Bank.Balances)
	require.Equal(t, burned, cf.Bank.Burned)
	_, err = cf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: closer, ChallengeId: id, ResolutionSummary: "abusive"})
	require.NoError(t, err)
	require.Equal(t, before[cf.challenger].AmountOf("stake").AddRaw(1_000).String(), cf.Bank.Balance(cf.challenger, "stake").Amount.String())
	require.Equal(t, burned, cf.Bank.Burned)
	require.Equal(t, stake(0), *challengeOf(t, cf.Fixture, id).SlashedAmount)
}

// A claim is paid through the module account and never touches the bond
// account: on a chain holding open challenges' bonds, a claim pays the
// recipient and distro_bonds is unchanged.
func TestClaimLeavesBondAccount(t *testing.T) {
	p := populatedChain(t)
	held := p.Bank.BondBalance()
	require.False(t, held.IsZero(), "open challenges' bonds are held")
	before := balance(p.Fixture, p.held)
	_, err := p.claim(t, "2026-11-23T03:00:00Z", p.trees["2026-11-15"].claim(p.held, 1))
	require.NoError(t, err)
	require.Equal(t, before.AddRaw(20).String(), balance(p.Fixture, p.held).String())
	require.Equal(t, held, p.Bank.BondBalance())
	requireBondsHeld(t, p.Fixture)
}

// InitGenesis turns whatever account is stored at the bond account's
// address into the bond account, keeping its account number and its
// balance, and never fails for it: an ordinary account with coins, a
// vesting account, and a module account of another name. One already
// stored is kept; with none stored it is created.
func TestGenesisTurnsAccountIntoBondAccount(t *testing.T) {
	addr := keepertest.ModuleAddress(types.BondAccountName)
	gs := func(f *keepertest.Fixture) *types.GenesisState {
		g := types.DefaultGenesis()
		g.Params = validParams()
		withTypes(f, g, distType("network"))
		return g
	}
	base := func() *authtypes.BaseAccount { return authtypes.NewBaseAccount(addr, nil, 41, 3) }
	vesting, err := vestingtypes.NewContinuousVestingAccount(base(), sdk.NewCoins(stake(60)), 1, 2_000_000_000)
	require.NoError(t, err)
	for name, acc := range map[string]sdk.AccountI{
		"ordinary account":             base(),
		"vesting account":              vesting,
		"another module's":             authtypes.NewModuleAccount(base(), "other", authtypes.Minter),
		"distro_bonds, no permissions": authtypes.NewModuleAccount(base(), types.BondAccountName),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.Accounts.Stored[addr.String()] = acc
			f.Bank.Fund(addr.String(), stake(60))
			require.NotPanics(t, func() { require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs(f))) })
			macc, ok := f.Accounts.Stored[addr.String()].(sdk.ModuleAccountI)
			require.True(t, ok)
			require.Equal(t, types.BondAccountName, macc.GetName())
			require.Equal(t, uint64(41), macc.GetAccountNumber(), "the account number is kept")
			require.Equal(t, addr, macc.GetAddress())
			require.Equal(t, sdk.NewCoins(stake(60)), f.Bank.BondBalance(), "the balance is kept")
			if name == "distro_bonds, no permissions" {
				require.Same(t, acc, f.Accounts.Stored[addr.String()], "the bond account already stored is kept as it is")
				return
			}
			require.Equal(t, []string{authtypes.Burner}, macc.GetPermissions(), "with the app's permissions")
			require.Equal(t, uint64(3), macc.GetSequence())
		})
	}

	f := newFixture(t)
	require.Nil(t, f.Accounts.Stored[addr.String()])
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs(f)))
	macc, ok := f.Accounts.Stored[addr.String()].(sdk.ModuleAccountI)
	require.True(t, ok)
	require.Equal(t, types.BondAccountName, macc.GetName())
}

// The bonds of open challenges are checked against distro_bonds alone,
// whatever the module account holds: genesis refuses them, the audit
// reports bonds_not_covered, and ReplaceEarlierModule refuses.
func TestBondsReadFromBondAccount(t *testing.T) {
	cf := challengesInEveryState(t)
	gs, err := cf.Keeper.ExportGenesis(cf.Ctx)
	require.NoError(t, err)
	held := heldBonds(t, cf.Fixture)
	require.False(t, held.IsZero())
	module := keepertest.ModuleAddress(types.ModuleName).String()

	_, err = cf.ImportFresh(t, gs, nil, func(g *keepertest.Fixture) { g.Bank.Fund(module, held...) })
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.ErrorContains(t, err, types.BondAccountName)
	_, err = cf.ImportFresh(t, gs, held)
	require.NoError(t, err)

	bonds := keepertest.ModuleAddress(types.BondAccountName).String()
	cf.Bank.Fund(module, held...)
	cf.Bank.Balances[bonds] = held.Sub(stake(1))
	problems, err := cf.Keeper.Audit(cf.Ctx)
	require.NoError(t, err)
	require.Len(t, problems, 1)
	require.Equal(t, types.AuditBondsNotCovered, problems[0].Code)
	require.ErrorIs(t, cf.Keeper.UpgradeAudit(cf.Ctx), types.ErrRecordMismatch)

	p := populatedChain(t)
	pgs, err := p.Keeper.ExportGenesis(p.Ctx)
	require.NoError(t, err)
	f := earlierModule(t, p)
	f.Bank.Fund(module, f.Bank.BondBalance()...)
	f.Bank.Balances[bonds] = nil
	err = f.Keeper.ReplaceEarlierModule(f.Ctx, pgs)
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.ErrorContains(t, err, types.BondAccountName)
}

// A filing's bond must be exactly challenges.bond: a higher, lower,
// missing or other bond fails with ErrWrongChallengeBond, giving the
// current bond, and moves no coin; so does a message signed before
// governance changed the bond. The exact bond is taken.
func TestFileChallengeBondMismatch(t *testing.T) {
	cf := newChallengeFixture(t)
	ms := keeper.NewMsgServerImpl(cf.Keeper)
	file := func(ctx sdk.Context, bond sdk.Coin) error {
		_, err := ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network",
			Date: "2026-11-02", Bond: bond, Summary: "the rewards tree double counts a node"})
		return err
	}
	refused := func(ctx sdk.Context, bond sdk.Coin, current string) {
		t.Helper()
		before, burned := balances(cf.Fixture)
		seq, err := cf.Keeper.ChallengeSeq.Peek(cf.Ctx)
		require.NoError(t, err)
		err = file(ctx, bond)
		require.ErrorIs(t, err, types.ErrWrongChallengeBond, "%s", bond)
		require.ErrorContains(t, err, "challenges.bond, is "+current)
		require.Equal(t, before, cf.Bank.Balances)
		require.Equal(t, burned, cf.Bank.Burned)
		after, err := cf.Keeper.ChallengeSeq.Peek(cf.Ctx)
		require.NoError(t, err)
		require.Equal(t, seq, after, "no challenge is filed")
		require.Empty(t, ctx.EventManager().Events())
	}
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	for _, bond := range []sdk.Coin{stake(1_001), stake(999), stake(0), {}, sdk.NewInt64Coin("atom", 1_000)} {
		refused(cf.tx(t, "2026-11-10T00:30:00Z"), bond, "1000stake")
	}
	err := file(cf.tx(t, "2026-11-10T00:30:00Z"), sdk.Coin{})
	require.ErrorContains(t, err, "the message's bond is none")

	require.NoError(t, file(ctx, stake(1_000)))
	require.Equal(t, stake(9_000), cf.Bank.Balance(cf.challenger, "stake"))
	require.Equal(t, sdk.NewCoins(stake(1_000)), cf.Bank.BondBalance())

	// Signed for 1,000; governance raises the bond to 2,000 before it lands.
	signed := stake(1_000)
	p, err := cf.Keeper.GetParams(cf.Ctx)
	require.NoError(t, err)
	p.Challenges.Bond = stake(2_000)
	_, err = cf.ms.UpdateParams(cf.Ctx, &types.MsgUpdateParams{Authority: cf.Authority, Params: p})
	require.NoError(t, err)
	refused(cf.tx(t, "2026-11-10T00:31:00Z"), signed, "2000stake")
	require.NoError(t, file(cf.tx(t, "2026-11-10T00:31:00Z"), stake(2_000)))
	require.Equal(t, stake(7_000), cf.Bank.Balance(cf.challenger, "stake"))
	require.Equal(t, sdk.NewCoins(stake(3_000)), cf.Bank.BondBalance())
	requireBondsHeld(t, cf.Fixture)
}

// Each of the seven messages about a challenge names the challenged
// distribution, its type and date: right, the message goes through; a
// wrong or missing type or a wrong date fails with
// ErrChallengeDistributionMismatch, whose text gives the challenge's own
// type and date, and a missing or malformed date with ErrInvalidDate,
// changing nothing: no coin, no record, no event. The check comes after the
// challenge is read, so a missing type on a challenge that does not exist
// is ErrChallengeNotFound, and before the signer's grant.
func TestChallengeDistributionNamed(t *testing.T) {
	type send func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error
	supporter := sample.AccAddress()
	msgs := map[string]struct {
		review bool // the challenge must be under review
		send   send
	}{
		"add evidence": {send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: cf.challenger, ChallengeId: id,
				DistributionType: typ, Date: date, Evidence: &types.EvidenceInput{Summary: "more"}})
			return err
		}},
		"support": {send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: supporter, ChallengeId: id, DistributionType: typ, Date: date})
			return err
		}},
		"withdraw support": {send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.WithdrawChallengeSupport(ctx, &types.MsgWithdrawChallengeSupport{Supporter: cf.challenger, ChallengeId: id,
				DistributionType: typ, Date: date})
			return err
		}},
		"review": {send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: cf.reviewer, ChallengeId: id, DistributionType: typ, Date: date})
			return err
		}},
		"uphold": {review: true, send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id, DistributionType: typ, Date: date,
				ResolutionSummary: "found"})
			return err
		}},
		"reject": {review: true, send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.reviewer, ChallengeId: id, DistributionType: typ, Date: date,
				SlashFraction: dec("0.5"), ResolutionSummary: "fine"})
			return err
		}},
		"close": {review: true, send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: cf.reviewer, ChallengeId: id, DistributionType: typ, Date: date,
				ResolutionSummary: "withdrawn"})
			return err
		}},
	}
	wrong := []struct {
		typ, date string
		want      error
	}{
		{"staking", "2026-11-02", types.ErrChallengeDistributionMismatch},
		{"", "2026-11-02", types.ErrChallengeDistributionMismatch},
		{"network", "2026-11-03", types.ErrChallengeDistributionMismatch},
		{"network", "", types.ErrInvalidDate},
		{"network", "2026-11-2", types.ErrInvalidDate},
		{"network", "2026-02-30", types.ErrInvalidDate},
	}
	for name, m := range msgs {
		t.Run(name, func(t *testing.T) {
			cf := newChallengeFixture(t)
			ms := keeper.NewMsgServerImpl(cf.Keeper)
			ctx := cf.tx(t, "2026-11-10T00:30:00Z")
			cf.file(t, ctx, "2026-11-03")
			id := cf.file(t, ctx, "2026-11-02")
			if m.review {
				cf.review(t, ctx, id)
			}
			before, burned := balances(cf.Fixture)
			c := challengeOf(t, cf.Fixture, id)
			supporters := len(supportersOf(t, cf.Fixture, id))
			for _, w := range wrong {
				ctx := cf.tx(t, "2026-11-10T00:40:00Z")
				err := m.send(ms, ctx, cf, id, w.typ, w.date)
				require.ErrorIs(t, err, w.want, "%q %q", w.typ, w.date)
				if w.want == types.ErrChallengeDistributionMismatch {
					// The text gives the challenge's own type and date, a
					// missing type included.
					require.ErrorContains(t, err, "challenge "+strconv.FormatUint(id, 10)+" is on network 2026-11-02")
				}
				require.Equal(t, c, challengeOf(t, cf.Fixture, id))
				require.Equal(t, before, cf.Bank.Balances)
				require.Equal(t, burned, cf.Bank.Burned)
				require.Len(t, supportersOf(t, cf.Fixture, id), supporters)
				require.Empty(t, ctx.EventManager().Events())
			}
			// A missing type on a challenge that does not exist: the
			// challenge is read first.
			err := m.send(ms, cf.tx(t, "2026-11-10T00:40:30Z"), cf, 999, "", "2026-11-02")
			require.ErrorIs(t, err, types.ErrChallengeNotFound)
			require.NotErrorIs(t, err, types.ErrChallengeDistributionMismatch)
			require.NoError(t, m.send(ms, cf.tx(t, "2026-11-10T00:41:00Z"), cf, id, "network", "2026-11-02"))
		})
	}

	// The distribution is checked before the grant: a signer with no grant
	// naming the wrong distribution is told the distribution is wrong.
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	_, err := keeper.NewMsgServerImpl(cf.Keeper).ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: cf.challenger, ChallengeId: id,
		DistributionType: "network", Date: "2026-11-03"})
	require.ErrorIs(t, err, types.ErrChallengeDistributionMismatch)
}

// The rulings and adding evidence check the named distribution before who
// the signer is: a signer with no grant, or an account that is not the
// challenger, naming the wrong type or date is told the distribution is
// wrong, not that it may not act. Naming the right one, it is refused for
// who it is.
func TestChallengeDistributionBeforeSigner(t *testing.T) {
	stranger := sample.AccAddress()
	msgs := map[string]struct {
		review bool
		want   error // the error naming the right distribution
		send   func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error
	}{
		"add evidence": {want: types.ErrNotChallenger, send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: stranger, ChallengeId: id,
				DistributionType: typ, Date: date, Evidence: &types.EvidenceInput{Summary: "more"}})
			return err
		}},
		"uphold": {review: true, want: types.ErrUnauthorized, send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.challenger, ChallengeId: id, DistributionType: typ, Date: date,
				ResolutionSummary: "found"})
			return err
		}},
		"reject": {review: true, want: types.ErrUnauthorized, send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.challenger, ChallengeId: id, DistributionType: typ, Date: date,
				SlashFraction: dec("0.5"), ResolutionSummary: "fine"})
			return err
		}},
		"close": {review: true, want: types.ErrUnauthorized, send: func(ms types.MsgServer, ctx sdk.Context, cf *challengeFixture, id uint64, typ, date string) error {
			_, err := ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: cf.challenger, ChallengeId: id, DistributionType: typ, Date: date,
				ResolutionSummary: "withdrawn"})
			return err
		}},
	}
	for name, m := range msgs {
		t.Run(name, func(t *testing.T) {
			cf := newChallengeFixture(t)
			ms := keeper.NewMsgServerImpl(cf.Keeper)
			ctx := cf.tx(t, "2026-11-10T00:30:00Z")
			cf.file(t, ctx, "2026-11-03")
			id := cf.file(t, ctx, "2026-11-02")
			if m.review {
				cf.review(t, ctx, id)
			}
			c := challengeOf(t, cf.Fixture, id)
			for _, w := range [][2]string{{"staking", "2026-11-02"}, {"network", "2026-11-03"}} {
				ctx := cf.tx(t, "2026-11-10T00:40:00Z")
				err := m.send(ms, ctx, cf, id, w[0], w[1])
				require.ErrorIs(t, err, types.ErrChallengeDistributionMismatch, "%q %q", w[0], w[1])
				require.NotErrorIs(t, err, m.want)
				require.Equal(t, c, challengeOf(t, cf.Fixture, id))
				require.Empty(t, ctx.EventManager().Events())
			}
			err := m.send(ms, cf.tx(t, "2026-11-10T00:41:00Z"), cf, id, "network", "2026-11-02")
			require.ErrorIs(t, err, m.want)
			require.Equal(t, c, challengeOf(t, cf.Fixture, id))
		})
	}
}

// supportersOf lists a challenge's supporters.
func supportersOf(t *testing.T, f *keepertest.Fixture, id uint64) []types.ChallengeSupporterItem {
	t.Helper()
	res, err := queryServer(f).ChallengeSupporters(f.Ctx, &types.QueryChallengeSupportersRequest{ChallengeId: id})
	require.NoError(t, err)
	return res.Supporters
}

// A challenge has its own summary, kept apart from the evidence, which is
// optional at filing: filed without evidence, none is stored; with it, it
// is entry 0. The Challenge query returns both, and genesis keeps both.
func TestChallengeSummaryAndOptionalEvidence(t *testing.T) {
	cf := tallyChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-18T00:30:00Z")
	res, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network",
		Date: voteDate, Summary: "node X is paid twice"})
	require.NoError(t, err)
	bare := res.ChallengeId
	res, err = cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network",
		Date: voteDate, Summary: "node Y is missing", Evidence: &types.EvidenceInput{Summary: "the tree", Uri: "ipfs://" + cidV1}})
	require.NoError(t, err)
	with := res.ChallengeId

	c := challengeOf(t, cf.Fixture, bare)
	require.Equal(t, "node X is paid twice", c.Summary)
	require.Empty(t, c.Evidence)
	c = challengeOf(t, cf.Fixture, with)
	require.Equal(t, "node Y is missing", c.Summary)
	require.Len(t, c.Evidence, 1)
	require.Equal(t, "the tree", c.Evidence[0].Summary)
	require.Equal(t, "ipfs://"+cidV1, c.Evidence[0].Uri)
	require.Equal(t, ctx.BlockHeight(), c.Evidence[0].Height)

	q := queryServer(cf.Fixture)
	got, err := q.Challenge(cf.Ctx, &types.QueryChallengeRequest{ChallengeId: bare})
	require.NoError(t, err)
	require.Equal(t, "node X is paid twice", got.Challenge.Summary)
	require.Empty(t, got.Challenge.Evidence)
	got, err = q.Challenge(cf.Ctx, &types.QueryChallengeRequest{ChallengeId: with})
	require.NoError(t, err)
	require.Equal(t, "node Y is missing", got.Challenge.Summary)
	require.Len(t, got.Challenge.Evidence, 1)
	require.Equal(t, "the tree", got.Challenge.Evidence[0].Summary)

	gs, err := cf.Keeper.ExportGenesis(cf.Ctx)
	require.NoError(t, err)
	g, err := cf.ImportFresh(t, gs, cf.Bank.BondBalance())
	require.NoError(t, err)
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs.Challenges, again.Challenges)
	require.Equal(t, "node X is paid twice", challengeOf(t, g, bare).Summary)
	require.Empty(t, challengeOf(t, g, bare).Evidence)
	require.Equal(t, "the tree", challengeOf(t, g, with).Evidence[0].Summary)
}

// Filing with evidence emits challenge_filed, the challenger's
// challenge_supported, then challenge_evidence_added with evidence_index
// 0; filing without evidence emits no challenge_evidence_added. Evidence
// added later takes the next index, given in the response, in the event,
// and as its position in the query. challenge_filed has the challenge's own
// summary and no link; each challenge_evidence_added, at filing or later,
// has that entry's summary and link, the link empty when it has none.
func TestEvidenceEventsAndIndex(t *testing.T) {
	cf := newChallengeFixture(t)
	types_ := func(ctx sdk.Context) []string {
		var out []string
		for _, e := range ctx.EventManager().Events() {
			out = append(out, e.Type)
		}
		return out
	}
	noText := func(t *testing.T, ctx sdk.Context) {
		t.Helper()
		for _, e := range ctx.EventManager().Events() {
			for _, a := range e.Attributes {
				require.NotContains(t, []string{"uri", "reason", "entry"}, a.Key, e.Type)
			}
			if e.Type == types.EventTypeChallengeFiled {
				requireKeys(t, e, eventFields[types.EventTypeChallengeFiled]...)
			}
		}
	}
	add := func(id uint64, summary, uri string) uint32 {
		ctx := cf.tx(t, "2026-11-10T00:35:00Z")
		res, err := cf.ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: cf.challenger, ChallengeId: id,
			Evidence: &types.EvidenceInput{Summary: summary, Uri: uri}})
		require.NoError(t, err)
		ev := eventsOf(ctx, types.EventTypeChallengeEvidenceAdded)
		require.Len(t, ev, 1)
		require.Equal(t, strconv.FormatUint(uint64(res.EvidenceIndex), 10), attr(t, ev[0], types.AttributeKeyEvidenceIndex))
		require.Equal(t, summary, attr(t, ev[0], types.AttributeKeyEvidenceSummary))
		require.Equal(t, uri, attr(t, ev[0], types.AttributeKeyEvidenceURI), "empty when the entry has no link")
		require.Equal(t, summary, challengeOf(t, cf.Fixture, id).Evidence[res.EvidenceIndex].Summary)
		got, err := queryServer(cf.Fixture).Challenge(cf.Ctx, &types.QueryChallengeRequest{ChallengeId: id})
		require.NoError(t, err)
		require.Equal(t, summary, got.Challenge.Evidence[res.EvidenceIndex].Summary)
		noText(t, ctx)
		return res.EvidenceIndex
	}

	// Filed with evidence: the challenge's summary and the evidence's differ,
	// so each event is seen to give its own.
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	res, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network", Date: "2026-11-02",
		Summary: "the rewards tree double counts a node", Evidence: &types.EvidenceInput{Summary: "node 7 appears in leaves 3 and 9", Uri: "ipfs://" + cidV1}})
	require.NoError(t, err)
	with := res.ChallengeId
	require.Equal(t, []string{types.EventTypeChallengeFiled, types.EventTypeChallengeSupported, types.EventTypeChallengeEvidenceAdded}, types_(ctx))
	ev := eventsOf(ctx, types.EventTypeChallengeEvidenceAdded)[0]
	require.Equal(t, "0", attr(t, ev, types.AttributeKeyEvidenceIndex))
	require.Equal(t, cf.challenger, attr(t, ev, types.AttributeKeyChallenger))
	require.Equal(t, strconv.FormatUint(with, 10), attr(t, ev, types.AttributeKeyChallengeID))
	requireKeys(t, ev, eventFields[types.EventTypeChallengeEvidenceAdded]...)
	require.Equal(t, "node 7 appears in leaves 3 and 9", attr(t, ev, types.AttributeKeyEvidenceSummary), "the evidence's summary")
	require.Equal(t, "ipfs://"+cidV1, attr(t, ev, types.AttributeKeyEvidenceURI))
	filed := eventsOf(ctx, types.EventTypeChallengeFiled)[0]
	requireKeys(t, filed, eventFields[types.EventTypeChallengeFiled]...)
	require.Equal(t, "the rewards tree double counts a node", attr(t, filed, types.AttributeKeySummary), "the challenge's own summary")
	noText(t, ctx)

	// Filed without evidence: the challenge's summary, and no evidence event.
	ctx = cf.tx(t, "2026-11-10T00:30:00Z")
	res, err = cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network",
		Date: "2026-11-02", Summary: "no evidence yet"})
	require.NoError(t, err)
	bare := res.ChallengeId
	require.Equal(t, []string{types.EventTypeChallengeFiled, types.EventTypeChallengeSupported}, types_(ctx))
	require.Equal(t, "no evidence yet", attr(t, eventsOf(ctx, types.EventTypeChallengeFiled)[0], types.AttributeKeySummary))
	noText(t, ctx)

	// Filed with evidence that has no link: evidence_uri is empty.
	ctx = cf.tx(t, "2026-11-10T00:30:00Z")
	_, err = cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network", Date: "2026-11-02",
		Summary: "a reward is missing", Evidence: &types.EvidenceInput{Summary: "operator 4 has no leaf"}})
	require.NoError(t, err)
	ev = eventsOf(ctx, types.EventTypeChallengeEvidenceAdded)[0]
	require.Equal(t, "a reward is missing", attr(t, eventsOf(ctx, types.EventTypeChallengeFiled)[0], types.AttributeKeySummary))
	require.Equal(t, "operator 4 has no leaf", attr(t, ev, types.AttributeKeyEvidenceSummary))
	require.Equal(t, "", attr(t, ev, types.AttributeKeyEvidenceURI), "present, and empty")
	noText(t, ctx)

	require.Equal(t, uint32(1), add(with, "second", ""))
	require.Equal(t, uint32(2), add(with, "third", "ipfs://"+cidV0))
	require.Equal(t, uint32(0), add(bare, "first", ""))
	require.Equal(t, uint32(1), add(bare, "second", "ipfs://"+cidV1+"/more.pdf"))
}

// A review takes no reason: it puts the challenge under review at the
// block's height and time, and its event has the challenge and the signer
// only.
func TestReviewHasNoReason(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	ctx = cf.tx(t, "2026-11-10T00:45:00Z")
	_, err := keeper.NewMsgServerImpl(cf.Keeper).ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: cf.reviewer, ChallengeId: id,
		DistributionType: "network", Date: "2026-11-02"})
	require.NoError(t, err)
	c := challengeOf(t, cf.Fixture, id)
	require.Equal(t, types.ChallengeUnderReview, c.Status)
	require.Equal(t, ctx.BlockHeight(), c.ReviewedHeight)
	require.Equal(t, at(t, "2026-11-10T00:45:00Z"), c.ReviewedTime.UTC())
	ev := eventsOf(ctx, types.EventTypeChallengeUnderReview)
	require.Len(t, ev, 1)
	var keys []string
	for _, a := range ev[0].Attributes {
		keys = append(keys, a.Key)
	}
	require.Equal(t, []string{types.AttributeKeyChallengeID, types.AttributeKeyDistributionType, types.AttributeKeyDate,
		types.AttributeKeyRound, types.AttributeKeySigner}, keys)
}
