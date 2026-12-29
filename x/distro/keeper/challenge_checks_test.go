package keeper_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/log"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The BURN destination is judged by the module account stored at the
// distro_bonds address, which the bank keeper's BurnCoins loads, not by the app's
// permission map: with the map giving Burner but the stored account
// lacking it, the settings and a slashing ruling are refused with
// ErrSlashDestinationUnavailable, and the mock bank, which panics as the
// SDK's does, is never reached. A ruling that slashes nothing still goes
// through. An account stored there that is not a module account makes every
// destination unavailable.
func TestSlashDestinationReadsStoredModuleAccount(t *testing.T) {
	burn := types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_BURN}
	pool := types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL}
	setDestination := func(cf *challengeFixture, s types.Slashing) error {
		p, err := cf.Keeper.GetParams(cf.Ctx)
		require.NoError(t, err)
		p.Challenges.Slashing = s
		_, err = cf.ms.UpdateParams(cf.Ctx, &types.MsgUpdateParams{Authority: cf.Authority, Params: p})
		return err
	}

	cf := newChallengeFixture(t)
	require.NoError(t, setDestination(cf, burn))
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	require.Contains(t, cf.Accounts.Permissions[types.BondAccountName], authtypes.Burner, "the app's map gives Burner")
	cf.Accounts.StoreModuleAccount(types.BondAccountName, authtypes.Minter)

	err := setDestination(cf, burn)
	require.ErrorIs(t, err, types.ErrSlashDestinationUnavailable)
	require.ErrorContains(t, err, "stored")
	require.NotPanics(t, func() { err = cf.reject(ctx, id, "0.5", nil) })
	require.ErrorIs(t, err, types.ErrSlashDestinationUnavailable)
	require.Equal(t, types.ChallengeUnderReview, challengeOf(t, cf.Fixture, id).Status)
	require.Equal(t, stake(9_000), cf.Bank.Balance(cf.challenger, "stake"))
	requireBondsHeld(t, cf.Fixture)
	require.True(t, cf.Bank.Burned.IsZero())
	// The mock bank panics as the SDK's does.
	require.Panics(t, func() { _ = cf.Bank.BurnCoins(ctx, types.BondAccountName, sdk.NewCoins(stake(1))) })

	require.NoError(t, cf.reject(ctx, id, "0", nil), "a ruling that slashes nothing sends nothing to the destination")
	require.Equal(t, stake(10_000), cf.Bank.Balance(cf.challenger, "stake"))
	requireBondsHeld(t, cf.Fixture)

	// With Burner on the stored account the slash is burned, even if the
	// map no longer gives it.
	cf.Accounts.StoreModuleAccount(types.BondAccountName, authtypes.Minter, authtypes.Burner)
	cf.Accounts.Permissions[types.BondAccountName] = []string{authtypes.Minter}
	id = cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	require.NoError(t, setDestination(cf, burn))
	require.NoError(t, cf.reject(ctx, id, "0.5", nil))
	require.Equal(t, sdk.NewCoins(stake(500)), cf.Bank.Burned)
	requireBondsHeld(t, cf.Fixture)

	// An account stored at the distro_bonds address that is not a module account:
	// no destination is available, the community pool included.
	module := keepertest.ModuleAddress(types.BondAccountName)
	id = cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	cf.Accounts.Stored[module.String()] = authtypes.NewBaseAccountWithAddress(module)
	for _, s := range []types.Slashing{burn, pool, {Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: sample.AccAddress()}} {
		err := setDestination(cf, s)
		require.ErrorIs(t, err, types.ErrSlashDestinationUnavailable, s.Destination.String())
		require.ErrorContains(t, err, "not a module account", s.Destination.String())
	}
	require.NotPanics(t, func() { err = cf.reject(ctx, id, "0.5", nil) })
	require.ErrorIs(t, err, types.ErrSlashDestinationUnavailable)
	require.Equal(t, types.ChallengeUnderReview, challengeOf(t, cf.Fixture, id).Status)
	requireBondsHeld(t, cf.Fixture)

	// InitGenesis reads it too.
	f := keepertest.NewFixture(t)
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	withTypes(f, gs, distType("network"))
	gs.Params.Challenges.Slashing = burn
	f.Accounts.StoreModuleAccount(types.BondAccountName, authtypes.Minter)
	g, _ := f.Ctx.CacheContext()
	require.ErrorIs(t, f.Keeper.InitGenesis(g, gs), types.ErrSlashDestinationUnavailable)
	f.Accounts.StoreModuleAccount(types.BondAccountName, authtypes.Burner)
	g, _ = f.Ctx.CacheContext()
	require.NoError(t, f.Keeper.InitGenesis(g, gs))
}

// NewKeeper refuses to build when the account keeper's permission map has
// no entry for the module or for its bond account, distro_bonds, rather than leaving the bank keeper to panic at
// the first filing.
func TestNewKeeperNeedsModuleAccountPermissions(t *testing.T) {
	build := func(accounts *keepertest.Accounts, bank *keepertest.Bank) {
		registry := codectypes.NewInterfaceRegistry()
		keeper.NewKeeper(codec.NewProtoCodec(registry), runtime.NewKVStoreService(storetypes.NewKVStoreKey("macc_perms")), runtime.NewTransientStoreService(storetypes.NewTransientStoreKey("transient_macc_perms")), log.NewNopLogger(), "",
			nil, nil, nil, types.BondKeepers{Bank: bank, Account: accounts},
			keepertest.TestConfig(), []types.Algorithm{keepertest.NoTypesAlgorithm()}, keepertest.NewRules(), types.NoSummaryCheck{}, nil, nil, keepertest.DefaultTreeFormats())
	}
	bank := keepertest.NewBank()
	require.NotPanics(t, func() { build(keepertest.NewAccounts(bank), bank) })
	for _, name := range []string{types.ModuleName, types.BondAccountName} {
		accounts := keepertest.NewAccounts(bank)
		delete(accounts.Permissions, name)
		r := func() (r any) {
			defer func() { r = recover() }()
			build(accounts, bank)
			return nil
		}()
		require.NotNil(t, r, "NewKeeper must refuse a missing entry for %s", name)
		require.Contains(t, fmt.Sprint(r), "maccPerms")
		require.Contains(t, fmt.Sprint(r), name)
	}
}

// A ruling makes every check before it moves a coin: with its date's
// open_challenge_count forced to 0, a reject that slashes and an uphold fail
// with ErrRecordMismatch, the bond stays in the module account, nothing
// reaches the community pool or the challenger, and the challenge is
// unchanged.
func TestRulingChecksBeforeMovingCoins(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	before := challengeOf(t, cf.Fixture, id)
	d := distributionOf(t, cf.Fixture, "network", "2026-11-02")
	d.OpenChallengeCount = 0
	setDistribution(t, cf.Fixture, d)

	require.ErrorIs(t, cf.reject(ctx, id, "0.5", nil), types.ErrRecordMismatch)
	_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "found"})
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.Equal(t, before, challengeOf(t, cf.Fixture, id))
	require.Equal(t, stake(9_000), cf.Bank.Balance(cf.challenger, "stake"))
	require.Equal(t, sdk.NewCoins(stake(1_000)), cf.Bank.BondBalance())
	require.True(t, cf.Pool.Balance().IsZero())
	require.Zero(t, distributionOf(t, cf.Fixture, "network", "2026-11-02").OpenChallengeCount)
}

// The handlers apply the text rule with the configured limits: a summary
// with a line feed is filed, one with a carriage return, NUL, ESC or
// U+202E is refused with ErrInvalidText, and a resolution summary of one
// zero-width space does not make a ruling.
func TestChallengeHandlersTextRule(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	file := func(summary string) error {
		_, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network", Date: "2026-11-02",
			Summary: summary})
		return err
	}
	for _, bad := range []string{"a\rb", "a\x00b", "a\x1bb", "a\u202eb"} {
		err := file(bad)
		require.ErrorIs(t, err, types.ErrInvalidText, "%q", bad)
		require.ErrorContains(t, err, "summary has the character U+", "%q", bad)
	}
	require.ErrorIs(t, file("\u200b"), types.ErrInvalidChallenge)
	require.Equal(t, stake(10_000), cf.Bank.Balance(cf.challenger, "stake"))
	require.NoError(t, file("node X is paid twice\nsee the tree"))
	id := uint64(1)
	_, err := cf.ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: cf.challenger, ChallengeId: id, Evidence: &types.EvidenceInput{Summary: "\u2066x"}})
	require.ErrorIs(t, err, types.ErrInvalidText)
	cf.review(t, ctx, id)
	_, err = cf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "\u200b"})
	require.ErrorIs(t, err, types.ErrInvalidResolution)
	_, err = cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "ok\u202e"})
	require.ErrorIs(t, err, types.ErrInvalidText)
	_, err = cf.ms.ExtendChallengePeriod(ctx, &types.MsgExtendChallengePeriod{Signer: cf.reviewer, DistributionType: "network", Date: "2026-11-02",
		MinRemaining: time.Hour, Reason: "\x00"})
	require.ErrorIs(t, err, types.ErrInvalidText)
	require.Equal(t, types.ChallengeUnderReview, challengeOf(t, cf.Fixture, id).Status)
}

// With the stakeholder group enabled, a challenge's support totals count
// the stake the tally would count for each supporter now, the delegations
// to bonded validators only, without walking every bonded validator.
func TestSupportStakeReadsOnlyOwnValidators(t *testing.T) {
	cf := newChallengeFixture(t)
	cf.SetVoterGroups(func(g *types.VoterGroups) {
		g.Stakeholder = &types.VoterGroup{Enabled: true, Threshold: keepertest.TestThreshold}
	})
	cf.ms = newMsgServer(cf.Fixture)

	var vals []sdk.AccAddress
	for i := 0; i < 6; i++ {
		v := sdk.MustAccAddressFromBech32(sample.AccAddress())
		// Tokens and shares differ, so each delegation's tokens are
		// truncated.
		cf.Staking.SetValidator(v, math.NewInt(int64(1000+7*i)), math.LegacyNewDec(int64(997+3*i)), int64(10+i), i != 2)
		vals = append(vals, v)
	}
	supporter := sdk.MustAccAddressFromBech32(sample.AccAddress())
	cf.Staking.Delegate(supporter, vals[0], math.LegacyMustNewDecFromStr("333.3"))
	cf.Staking.Delegate(supporter, vals[2], math.LegacyNewDec(500)) // not bonded: counts for no one
	cf.Staking.Delegate(supporter, vals[4], math.LegacyMustNewDecFromStr("77.77"))
	cf.Staking.Delegate(supporter, sdk.MustAccAddressFromBech32(sample.AccAddress()), math.LegacyNewDec(9)) // no validator

	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	// Only the supporter supports it: the challenger withdraws.
	_, err := cf.ms.WithdrawChallengeSupport(ctx, &types.MsgWithdrawChallengeSupport{Supporter: cf.challenger, ChallengeId: id})
	require.NoError(t, err)
	walks := cf.Staking.BondedWalks
	_, err = cf.ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: supporter.String(), ChallengeId: id})
	require.NoError(t, err)
	got := supportOf(t, cf.Fixture, ctx, id)
	require.Equal(t, walks, cf.Staking.BondedWalks, "the totals walk no bonded validators")

	license, power, tallyStake, err := keeper.TallyWeightsForTest(ctx, cf.Keeper, supporter.String())
	require.NoError(t, err)
	require.True(t, tallyStake.IsPositive())
	require.Equal(t, tallyStake, got.StakeholderWeight, "the stake a tally counts")
	require.Equal(t, license, got.LicenseWeight)
	require.Equal(t, math.NewInt(power), got.ValidatorWeight)
	want := math.LegacyMustNewDecFromStr("333.3").MulInt(math.NewInt(1000)).QuoTruncate(math.LegacyNewDec(997)).TruncateInt().
		Add(math.LegacyMustNewDecFromStr("77.77").MulInt(math.NewInt(1028)).QuoTruncate(math.LegacyNewDec(1009)).TruncateInt())
	require.Equal(t, want, got.StakeholderWeight)
}

// When several dates have a wrong open_challenge_count, genesis validation
// names the same one, the first in genesis order, every time.
func TestGenesisOpenCountErrorIsStable(t *testing.T) {
	cf := challengesInEveryState(t)
	gs, err := cf.Keeper.ExportGenesis(cf.Ctx)
	require.NoError(t, err)
	require.Greater(t, len(gs.Distributions), 3)
	for i := range gs.Distributions {
		if gs.Distributions[i].OpenChallengeCount > 0 {
			gs.Distributions[i].OpenChallengeCount += 5
		}
	}
	// Dates with no challenge that may hold one: VOTING or APPROVED.
	extra := 0
	for i := range gs.Distributions {
		if s := gs.Distributions[i].Status; gs.Distributions[i].OpenChallengeCount == 0 && types.IsChallengeable(s) {
			gs.Distributions[i].OpenChallengeCount = 3
			extra++
		}
	}
	require.Positive(t, extra)
	first := gs.Validate()
	require.ErrorContains(t, first, "open_challenge_count")
	for i := 0; i < 100; i++ {
		require.Equal(t, first.Error(), gs.Validate().Error())
	}
}

// Genesis refuses a challenge with an evidence entry added before it was
// filed, and one filed before its round opened.
func TestGenesisChallengeFilingChecks(t *testing.T) {
	cf := challengesInEveryState(t)
	fresh := func() *types.GenesisState {
		gs, err := cf.Keeper.ExportGenesis(cf.Ctx)
		require.NoError(t, err)
		require.NoError(t, gs.Validate())
		return gs
	}
	gs := fresh()
	gs.Challenges[0].Evidence[0].Time = gs.Challenges[0].FiledTime.Add(-time.Second)
	require.ErrorContains(t, gs.Validate(), "evidence entry 0 was added before the challenge was filed")

	gs = fresh()
	c := &gs.Challenges[0]
	require.Equal(t, types.ChallengeOpen, c.Status)
	var opened time.Time
	for _, r := range gs.DistributionRounds {
		if r.DistributionType == c.DistributionType && r.Day == c.Day && r.Round == c.Round {
			opened = r.OpenedTime
		}
	}
	require.False(t, opened.IsZero())
	early := opened.Add(-time.Second)
	c.FiledTime, c.Evidence[0].Time = early, early
	for i := range gs.ChallengeSupporters {
		if gs.ChallengeSupporters[i].ChallengeId == c.Id {
			gs.ChallengeSupporters[i].SupportedTime = early
		}
	}
	require.ErrorContains(t, gs.Validate(), "before its round 1 opened")

	// Genesis applies the text rule too.
	gs = fresh()
	gs.Challenges[0].Evidence[0].Summary = "a\x1bb"
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidText)
	gs = fresh()
	for i := range gs.Challenges {
		if types.IsResolved(gs.Challenges[i].Status) {
			gs.Challenges[i].ResolutionSummary = "\u200b"
		}
	}
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidResolution)
	require.True(t, strings.Contains(gs.Validate().Error(), "no visible character"))
}

// Genesis refuses a reviewed challenge whose last evidence entry was added
// after its review, and takes a reviewed challenge with no evidence at all.
func TestGenesisChallengeEvidenceAfterReview(t *testing.T) {
	cf := challengesInEveryState(t)
	fresh := func() *types.GenesisState {
		gs, err := cf.Keeper.ExportGenesis(cf.Ctx)
		require.NoError(t, err)
		require.NoError(t, gs.Validate())
		return gs
	}
	reviewed := func(gs *types.GenesisState) []int {
		var out []int
		for i, c := range gs.Challenges {
			if c.Status != types.ChallengeOpen && len(c.Evidence) > 0 {
				out = append(out, i)
			}
		}
		require.NotEmpty(t, out)
		return out
	}
	for _, i := range reviewed(fresh()) {
		gs := fresh()
		c := &gs.Challenges[i]
		c.Evidence[len(c.Evidence)-1].Time = c.ReviewedTime.Add(time.Second)
		require.ErrorContains(t, gs.Validate(), "evidence was added after the challenge was reviewed", "%s", c.Status.ShortName())

		// Added in the review's own block is not after it.
		gs = fresh()
		c = &gs.Challenges[i]
		c.Evidence[len(c.Evidence)-1].Time = *c.ReviewedTime
		require.NoError(t, gs.Validate(), "%s", c.Status.ShortName())

		gs = fresh()
		c = &gs.Challenges[i]
		c.Evidence = nil
		require.NotPanics(t, func() { require.NoError(t, gs.Validate(), "%s", c.Status.ShortName()) })
	}
}
