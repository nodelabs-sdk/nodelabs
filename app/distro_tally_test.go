package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/crypto/keys/ed25519"
	cryptotypes "github.com/cosmos/cosmos-sdk/crypto/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	licensetest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	networkkeeper "github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// testLicenseType is the license type the app tests seed and weigh.
const testLicenseType = "nodelabs.node.trust"

// useDistroGroups changes the voter groups of the apps the test builds
// after it: they are code (D-178), so a test sets them before NewApp.
func useDistroGroups(t *testing.T, change func(*distrotypes.VoterGroups)) {
	t.Helper()
	prev := distroConfig
	t.Cleanup(func() { distroConfig = prev })
	distroConfig = func() distrotypes.Config {
		c := prev()
		change(&c.Voting.Groups)
		return c
	}
}

// useTestLicenseWeights weighs each testLicenseType license at 1, in place
// of the app's own weights, for the apps the test builds after it (D-176).
func useTestLicenseWeights(t *testing.T) {
	t.Helper()
	useDistroGroups(t, func(g *distrotypes.VoterGroups) {
		g.License.Weights = []distrotypes.LicenseWeight{{LicenseType: testLicenseType, Weight: math.LegacyOneDec()}}
	})
}

// powerTokens is the bonded tokens worth power units of consensus power.
func (f *appFixture) powerTokens(power int64) math.Int {
	return sdk.TokensFromConsensusPower(power, f.app.StakingKeeper.PowerReduction(f.queryCtx()))
}

// fundBond gives addr amount of the bond denom.
func (f *appFixture) fundBond(t *testing.T, addr sdk.AccAddress, amount math.Int) {
	t.Helper()
	ctx := f.uncachedCtx()
	denom, err := f.app.StakingKeeper.BondDenom(ctx)
	require.NoError(t, err)
	coins := sdk.NewCoins(sdk.NewCoin(denom, amount))
	require.NoError(t, f.app.BankKeeper.MintCoins(ctx, minttypes.ModuleName, coins))
	require.NoError(t, f.app.BankKeeper.SendCoinsFromModuleToAccount(ctx, minttypes.ModuleName, addr, coins))
}

// makeValidator makes operator's account a validator self-bonded with power
// units of tokens. Staking bonds it at the end of the next block.
func (f *appFixture) makeValidator(t *testing.T, operator sdk.AccAddress, power int64) {
	t.Helper()
	tokens := f.powerTokens(power)
	f.fundBond(t, operator, tokens)
	ctx := f.uncachedCtx()
	denom, err := f.app.StakingKeeper.BondDenom(ctx)
	require.NoError(t, err)
	valoper, err := f.app.StakingKeeper.ValidatorAddressCodec().BytesToString(operator)
	require.NoError(t, err)
	msg, err := stakingtypes.NewMsgCreateValidator(valoper, testValidatorConsKey(), sdk.NewCoin(denom, tokens),
		stakingtypes.NewDescription("v", "", "", "", ""),
		stakingtypes.NewCommissionRates(math.LegacyZeroDec(), math.LegacyZeroDec(), math.LegacyZeroDec()), math.OneInt())
	require.NoError(t, err)
	_, err = stakingkeeper.NewMsgServerImpl(f.app.StakingKeeper).CreateValidator(ctx, msg)
	require.NoError(t, err)
	f.nextBlock(t)
	v, err := f.app.StakingKeeper.GetValidator(f.queryCtx(), sdk.ValAddress(operator))
	require.NoError(t, err)
	require.True(t, v.IsBonded())
}

// testValidatorConsKey is a new consensus key for a validator a test
// creates, from testKeys when they are set.
func testValidatorConsKey() cryptotypes.PubKey {
	if seed := nextTestKeySeed(); seed != nil {
		return ed25519.GenPrivKeyFromSecret(seed).PubKey()
	}
	return ed25519.GenPrivKey().PubKey()
}

// delegate delegates power units of tokens from delegator to operator's
// validator.
func (f *appFixture) delegate(t *testing.T, delegator, operator sdk.AccAddress, power int64) {
	t.Helper()
	tokens := f.powerTokens(power)
	f.fundBond(t, delegator, tokens)
	ctx := f.uncachedCtx()
	denom, err := f.app.StakingKeeper.BondDenom(ctx)
	require.NoError(t, err)
	valoper, err := f.app.StakingKeeper.ValidatorAddressCodec().BytesToString(operator)
	require.NoError(t, err)
	_, err = stakingkeeper.NewMsgServerImpl(f.app.StakingKeeper).Delegate(ctx,
		stakingtypes.NewMsgDelegate(delegator.String(), valoper, sdk.NewCoin(denom, tokens)))
	require.NoError(t, err)
	f.nextBlock(t)
}

// setDistroParams changes the distro settings as governance would.
func (f *appFixture) setDistroParams(t *testing.T, change func(*distrotypes.Params)) {
	t.Helper()
	ctx := f.uncachedCtx()
	p, err := f.app.DistroKeeper.Params.Get(ctx)
	require.NoError(t, err)
	change(&p)
	require.NoError(t, p.Validate())
	require.NoError(t, f.app.DistroKeeper.Params.Set(ctx, p))
	f.nextBlock(t)
}

// blockAt produces an empty block at tm.
func (f *appFixture) blockAt(t *testing.T, tm time.Time) {
	t.Helper()
	require.True(t, f.time.Before(tm.Add(-5*time.Second)))
	f.time = tm.Add(-5 * time.Second)
	f.nextBlock(t)
	require.Equal(t, tm, f.time)
}

func (f *appFixture) tallyRecord(t *testing.T, date string) (distrotypes.Tally, bool) {
	t.Helper()
	d := f.distribution(t, "network", date)
	r, err := f.app.DistroKeeper.Tallies.Get(f.queryCtx(), collections.Join3("network", d.Day, d.Round))
	if err != nil {
		require.ErrorIs(t, err, collections.ErrNotFound)
		return r, false
	}
	return r, true
}

func (f *appFixture) rootTally(t *testing.T, date string, root []byte) distrotypes.RootTally {
	t.Helper()
	d := f.distribution(t, "network", date)
	rt, err := f.app.DistroKeeper.RootTallies.Get(f.queryCtx(), collections.Join4("network", d.Day, d.Round, root))
	require.NoError(t, err)
	return rt
}

// TestDistroTally runs the app-level tally tests on one chain, in order.
// Its voters are validators whose operator accounts are licensed, with an
// active node each authorized as their voting agent.
func TestDistroTally(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	// Trusted operators must all vote; the stakeholder group is on so the
	// second step can compare it with governance's tally.
	useDistroGroups(t, func(g *distrotypes.VoterGroups) {
		g.TrustedOperator = &distrotypes.VoterGroup{Enabled: true, Threshold: math.LegacyOneDec()}
		g.Stakeholder = &distrotypes.VoterGroup{Enabled: true, Threshold: DistroThreshold}
	})
	f := newVotingAppFixture(t)
	s := &tallyState{}
	steps := []struct {
		name string
		run  func(*testing.T, *appFixture, *tallyState)
	}{
		{"ScenarioValidatorVotingAccountNeedsALicense", testScenarioValidatorNeedsLicense},
		{"StakeholdersMatchGovernance", testStakeholdersMatchGovernance},
		{"GenesisExportImport", func(t *testing.T, f *appFixture, _ *tallyState) { testDistroGenesisExportImport(t, f) }},
	}
	for _, step := range steps {
		if !t.Run(step.name, func(t *testing.T) { step.run(t, f, s) }) {
			t.FailNow()
		}
	}
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(f.queryCtx()))
}

// tallyState carries the voters from one step to the next.
type tallyState struct {
	validators []appVoter
	blue       appVoter
}

// testScenarioValidatorNeedsLicense is "A validator's voting account needs
// a license", through the tally: validator Blue, a trusted operator with 6
// units of power, holds no license, so it cannot activate a node to vote
// with, and the first tally finds trusted 4 / 5. Once licensed it
// activates a node, authorizes it and votes, and the next tally approves,
// counting Blue's validator power, its trusted membership and its license
// weight.
func testScenarioValidatorNeedsLicense(t *testing.T, f *appFixture, s *tallyState) {
	for i := 0; i < 4; i++ {
		v := f.newVoter(t, keyTypes[i%len(keyTypes)], 10)
		f.makeValidator(t, v.operator.addr, 23)
		s.validators = append(s.validators, v)
	}
	blue := newTestAccount()
	ctx := f.uncachedCtx()
	f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, blue.addr))
	f.nextBlock(t)
	f.makeValidator(t, blue.addr, 6)
	f.fund(t, blue.addr)
	members := []string{blue.addr.String()}
	for _, v := range s.validators {
		members = append(members, v.operator.addr.String())
	}
	ctx = f.uncachedCtx()
	_, err := distrokeeper.NewMsgServerImpl(f.app.DistroKeeper).AddTrustedOperators(ctx,
		&distrotypes.MsgAddTrustedOperators{Signer: f.app.DistroKeeper.GetAuthority(), Operators: members})
	require.NoError(t, err)

	// Blue cannot authorize another operator's node, nor activate one of
	// its own without a license.
	res := f.paid(t, blue, &distrotypes.MsgAuthorizeVotingAgent{Operator: blue.addr.String(), Agent: s.validators[0].agent.addr.String()})
	requireCode(t, distrotypes.ErrNodeNotOwned, res.Code, res.Codespace, res.Log)
	key := newTestAccount()
	ctx = f.uncachedCtx()
	f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, key.addr))
	_, err = networkkeeper.NewMsgServerImpl(f.app.NetworkKeeper).AuthorizeActivationKey(ctx, &networktypes.MsgAuthorizeActivationKey{
		Operator: blue.addr.String(), ActivationAddress: key.addr.String()})
	require.NoError(t, err)
	f.nextBlock(t)
	node := newTestAccount()
	res = f.zeroFee(t, key, &networktypes.MsgActivateNode{ActivationAddress: key.addr.String(), Operator: blue.addr.String(),
		NodeAddress: node.addr.String(), NodeType: f.nodeType})
	require.NotZero(t, res.Code, "an unlicensed operator activates no node")
	require.Equal(t, networktypes.ModuleName, res.Codespace, res.Log)

	for _, v := range s.validators {
		r := f.zeroFee(t, v.agent, f.vote(t, v, voteDate, "R"))
		require.Zero(t, r.Code, r.Log)
	}
	root := f.vote(t, s.validators[0], voteDate, "R").Root
	tallyAt := f.distribution(t, "network", voteDate).NextTallyTime
	f.blockAt(t, *tallyAt)
	rec, ok := f.tallyRecord(t, voteDate)
	require.True(t, ok)
	require.False(t, rec.Approved)
	require.Equal(t, "5", rec.VoterGroups.TrustedOperator.TotalEligibleWeight.String())
	totalPower, err := f.app.StakingKeeper.GetLastTotalPower(f.queryCtx())
	require.NoError(t, err)
	require.Equal(t, totalPower.String(), rec.VoterGroups.Validator.TotalEligibleWeight.String())
	// Every license is a testLicenseType license weighing 1, uncapped: the
	// eligible weight is their count.
	var licenses uint64
	require.NoError(t, f.app.LicenseKeeper.IterateActiveCounts(f.queryCtx(), func(_, licenseType string, n uint64) bool {
		if licenseType == testLicenseType {
			licenses += n
		}
		return false
	}))
	require.Equal(t, math.LegacyNewDec(int64(licenses)).String(), rec.VoterGroups.License.TotalEligibleWeight.String())
	rt := f.rootTally(t, voteDate, root)
	require.Equal(t, "4", rt.TrustedOperatorWeight.String())
	require.Equal(t, "92", rt.ValidatorWeight.String())
	require.Equal(t, "40.000000000000000000", rt.LicenseWeight.String())

	// Blue is licensed, activates a node and authorizes it, and votes.
	ctx = f.uncachedCtx()
	licensetest.SeedActiveLicenses(t, f.app.LicenseKeeper, ctx, blue.addr.String(), testLicenseType, 1)
	f.nextBlock(t)
	agent := f.activate(t, keyTypes[0], key, blue)
	res = f.paid(t, blue, &distrotypes.MsgAuthorizeVotingAgent{Operator: blue.addr.String(), Agent: agent.addr.String()})
	require.Zero(t, res.Code, res.Log)
	s.blue = appVoter{operator: blue, agent: agent}
	res = f.zeroFee(t, agent, f.vote(t, s.blue, voteDate, "R"))
	require.Zero(t, res.Code, res.Log)

	f.blockAt(t, *f.distribution(t, "network", voteDate).NextTallyTime)
	d := f.distribution(t, "network", voteDate)
	require.Equal(t, distrotypes.StatusApproved, d.Status)
	rt = f.rootTally(t, voteDate, root)
	require.Equal(t, "5", rt.TrustedOperatorWeight.String())
	require.Equal(t, "98", rt.ValidatorWeight.String())
	require.Equal(t, "41.000000000000000000", rt.LicenseWeight.String())
	r, err := f.app.DistroKeeper.DistributionRounds.Get(f.queryCtx(), collections.Join3("network", d.Day, d.Round))
	require.NoError(t, err)
	require.Equal(t, root, r.ApprovedRoot)
	rec, err = f.app.DistroKeeper.Tallies.Get(f.queryCtx(), collections.Join3("network", d.Day, d.Round))
	require.NoError(t, err)
	require.Equal(t, int64(len(members)), rec.VoterGroups.TrustedOperator.TotalEligibleWeight.Int64())
}

// testStakeholdersMatchGovernance: with the stakeholder group enabled, the
// stake each root gets is what x/gov's tally gives the same split of the
// same voters, Yes for one root and No for the other, apart from
// truncation: governance truncates each option's sum, the stakeholder group
// each delegation's tokens (P-4), so it is lower by less than one token per
// delegation counted. One validator is slashed so shares and tokens differ.
func testStakeholdersMatchGovernance(t *testing.T, f *appFixture, s *tallyState) {
	const date = "2026-01-06"
	v1, v2, v3 := s.validators[0], s.validators[1], s.validators[2]
	dee := f.newVoter(t, keyTypes[0], 1)
	eve := f.newVoter(t, keyTypes[1], 1)
	hal := newTestAccount()
	f.delegate(t, dee.operator.addr, v1.operator.addr, 7)
	f.delegate(t, dee.operator.addr, v2.operator.addr, 3)
	f.delegate(t, eve.operator.addr, v2.operator.addr, 5)
	f.delegate(t, hal.addr, v2.operator.addr, 11)
	f.delegate(t, v3.operator.addr, v2.operator.addr, 2)

	ctx := f.uncachedCtx()
	val2, err := f.app.StakingKeeper.GetValidator(ctx, sdk.ValAddress(v2.operator.addr))
	require.NoError(t, err)
	cons, err := val2.GetConsAddr()
	require.NoError(t, err)
	_, err = f.app.StakingKeeper.Slash(ctx, cons, f.height, val2.ConsensusPower(f.app.StakingKeeper.PowerReduction(ctx)),
		math.LegacyMustNewDecFromStr("0.123456789012345679"))
	require.NoError(t, err)
	f.nextBlock(t)

	split := map[string][]appVoter{"X": {v1, v2, eve, s.blue}, "Y": {dee, v3}}
	for label, vs := range split {
		for _, v := range vs {
			res := f.zeroFee(t, v.agent, f.vote(t, v, date, label))
			require.Zero(t, res.Code, res.Log)
		}
	}
	f.blockAt(t, *f.distribution(t, "network", date).NextTallyTime)
	rec, ok := f.tallyRecord(t, date)
	require.True(t, ok)
	x := f.rootTally(t, date, f.vote(t, v1, date, "X").Root)
	y := f.rootTally(t, date, f.vote(t, v1, date, "Y").Root)

	// Governance's tally of the same voters, on the same state.
	ctx, _ = f.uncachedCtx().CacheContext()
	bonded, err := f.app.StakingKeeper.TotalBondedTokens(ctx)
	require.NoError(t, err)
	require.Equal(t, bonded.String(), rec.VoterGroups.Stakeholder.TotalEligibleWeight.String())
	proposal, err := f.app.GovKeeper.SubmitProposal(ctx, nil, "", "compare", "the same split", f.operator.addr, false)
	require.NoError(t, err)
	require.NoError(t, f.app.GovKeeper.ActivateVotingPeriod(ctx, proposal))
	options := map[string]govv1.VoteOption{"X": govv1.OptionYes, "Y": govv1.OptionNo}
	for label, vs := range split {
		for _, v := range vs {
			require.NoError(t, f.app.GovKeeper.AddVote(ctx, proposal.Id, v.operator.addr, govv1.NewNonSplitVoteOption(options[label]), ""))
		}
	}
	proposal, err = f.app.GovKeeper.Proposals.Get(ctx, proposal.Id)
	require.NoError(t, err)
	_, _, gov, err := f.app.GovKeeper.Tally(ctx, proposal)
	require.NoError(t, err)

	for _, c := range []struct {
		root        distrotypes.RootTally
		govCount    string
		delegations int64
	}{
		// X: v1's and v2's own remainders, eve's delegation; Blue's
		// self-bond. Y: dee's two delegations and v3's own validator plus
		// its delegation to v2.
		{x, gov.YesCount, 4},
		{y, gov.NoCount, 4},
	} {
		want, ok := math.NewIntFromString(c.govCount)
		require.True(t, ok)
		require.True(t, c.root.StakeholderWeight.LTE(want), "stake %s, governance %s", c.root.StakeholderWeight, want)
		require.True(t, want.Sub(c.root.StakeholderWeight).LT(math.NewInt(c.delegations)), "stake %s, governance %s", c.root.StakeholderWeight, want)
		require.True(t, c.root.StakeholderWeight.IsPositive())
		t.Logf("stakeholder group %s, governance %s", c.root.StakeholderWeight, want)
	}
}
