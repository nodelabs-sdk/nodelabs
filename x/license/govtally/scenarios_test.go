package govtally

// End-to-end tests through gov's EndBlocker with the real tally function,
// hook and license keeper: every row of the plan's combined-outcome table
// (4.3) and the stage 5 scenarios (section 6), numbered as in the plan.

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// stockRejectedReason is the failed_reason gov writes on every rejection
// (x/gov/abci.go, SDK v0.53.8).
const stockRejectedReason = "proposal did not get enough votes to pass"

var (
	holderA = holderAddr("license-holder-a")
	holderB = holderAddr("license-holder-b")
	holderC = holderAddr("license-holder-c")
)

func requireRefunded(t *testing.T, f *licensedFixture, deposit sdk.Coins, depositor sdk.AccAddress) {
	t.Helper()
	require.True(t, f.bank.burned.IsZero(), "nothing burned")
	require.Equal(t, deposit, f.bank.accounts[depositor.String()], "deposit refunded")
}

func requireBurned(t *testing.T, f *licensedFixture, deposit sdk.Coins, depositor sdk.AccAddress) {
	t.Helper()
	require.Equal(t, deposit, f.bank.burned)
	require.True(t, f.bank.accounts[depositor.String()].IsZero())
}

// stakeTallyOf is the stock final_tally_result when the validator's whole
// power votes opt.
func stakeTallyOf(s stakeSet, opt v1.VoteOption) *v1.TallyResult {
	m := map[v1.VoteOption]math.LegacyDec{
		v1.OptionYes: math.LegacyZeroDec(), v1.OptionAbstain: math.LegacyZeroDec(),
		v1.OptionNo: math.LegacyZeroDec(), v1.OptionNoWithVeto: math.LegacyZeroDec(),
	}
	m[opt] = math.LegacyNewDecFromInt(s.tokens)
	r := v1.NewTallyResultFromMap(m)
	return &r
}

// Scenario 1 and 4.3 row 1: stake and licenses both pass; the proposal
// passes and its message executes.
func TestScenario1BothPassExecutes(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 10)

	newParams := licensetypes.VotingParams{Quorum: "0.4", Threshold: "0.55", ExpeditedThreshold: "0.75"}
	id, deposit, depositor := f.submit(t, false, &licensetypes.MsgUpdateVotingParams{Authority: govAuthority, Params: newParams})
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, yes())
	p := f.endVoting(t, id)

	require.Equal(t, v1.StatusPassed, p.Status, p.FailedReason)
	require.Empty(t, p.FailedReason)
	require.Equal(t, stakeTallyOf(s, v1.OptionYes), p.FinalTallyResult)
	requireRefunded(t, f, deposit, depositor)
	got, err := f.lk.GetVotingParams(f.ctx)
	require.NoError(t, err)
	require.Equal(t, newParams, got, "the proposal's message executed")

	r := f.record(t, id)
	require.Equal(t, licensetypes.OutcomePassed, r.Outcome)
	require.True(t, r.StakePassed)
	require.Equal(t, uint64(200), r.VotedWeight)
	require.Equal(t, uint64(200), r.EligibleWeight)
	require.Equal(t, f.ctx.BlockHeight(), r.Height)
}

// Scenario 2 and 4.3 row 2: stake passes, license quorum not met.
func TestScenario2LicenseQuorumNotMet(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 10) // 200 units, votes
	f.issue(t, holderB, trustType, 30) // 600 units, does not

	id, deposit, depositor := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, yes())
	p := f.endVoting(t, id)

	require.Equal(t, v1.StatusRejected, p.Status)
	require.Equal(t, "license quorum not met: 200 of 800 eligible units voted, 268 required", p.FailedReason)
	require.Equal(t, stakeTallyOf(s, v1.OptionYes), p.FinalTallyResult, "gov's tally stays the true stake tally")
	requireRefunded(t, f, deposit, depositor)
	r := f.record(t, id)
	require.Equal(t, licensetypes.OutcomeQuorumNotMet, r.Outcome)
	require.True(t, r.StakePassed)

	// The license tally event is in the tallying block.
	var found bool
	for _, e := range f.ctx.EventManager().Events() {
		if e.Type == licensetypes.EventTypeLicenseTally {
			found = true
		}
	}
	require.True(t, found)
}

// Scenario 3 and 4.3 row 2: stake passes, license threshold not met.
func TestScenario3LicenseThresholdNotMet(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 10)
	f.issue(t, holderB, trustType, 30)

	id, deposit, depositor := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, yes())
	f.vote(t, id, holderB, no())
	p := f.endVoting(t, id)

	require.Equal(t, v1.StatusRejected, p.Status)
	require.Equal(t, "license threshold not met: 200 of 800 non-abstaining units voted yes, more than 400 required", p.FailedReason)
	requireRefunded(t, f, deposit, depositor)
	require.Equal(t, licensetypes.OutcomeThresholdNotMet, f.record(t, id).Outcome)
}

// Scenario 4 and 4.3 row 3: stake fails with veto; deposits burn as stock
// whatever licenses say, and failed_reason names the license failure too
// when there is one.
func TestScenario4StakeVetoBurns(t *testing.T) {
	cases := []struct {
		name        string
		licenseVote v1.WeightedVoteOptions
		reason      string
	}{
		{"licenses pass", yes(), stockRejectedReason},
		{"licenses fail", no(), stockRejectedReason + "; license threshold not met: 0 of 200 non-abstaining units voted yes, more than 100 required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newStakeSet()
			f := newLicensedFixture(t, s.sk)
			f.issue(t, holderA, trustType, 10)
			id, deposit, depositor := f.submit(t, false)
			f.vote(t, id, s.validator, veto())
			f.vote(t, id, holderA, tc.licenseVote)
			p := f.endVoting(t, id)

			require.Equal(t, v1.StatusRejected, p.Status)
			require.Equal(t, tc.reason, p.FailedReason)
			require.Equal(t, stakeTallyOf(s, v1.OptionNoWithVeto), p.FinalTallyResult)
			requireBurned(t, f, deposit, depositor)
			require.False(t, f.record(t, id).StakePassed)
		})
	}
}

// 4.3 row 3, quorum: stake quorum fails with burn_vote_quorum set; stock burn.
func TestStakeQuorumFailBurnsAsStock(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	params.BurnVoteQuorum = true
	require.NoError(t, f.keeper.Params.Set(f.ctx, params))
	f.issue(t, holderA, trustType, 10)

	id, deposit, depositor := f.submit(t, false)
	f.vote(t, id, holderA, yes()) // no stake votes at all
	p := f.endVoting(t, id)
	require.Equal(t, v1.StatusRejected, p.Status)
	require.Equal(t, stockRejectedReason, p.FailedReason, "licenses passed, so gov's reason stands")
	requireBurned(t, f, deposit, depositor)
	require.Equal(t, licensetypes.OutcomePassed, f.record(t, id).Outcome)
}

// Scenario 5: with no counted licenses, nothing passes.
func TestScenario5NoCountedLicenses(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	id, deposit, depositor := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	p := f.endVoting(t, id)

	require.Equal(t, v1.StatusRejected, p.Status)
	require.Equal(t, "license check failed: no active counted licenses carry voting weight", p.FailedReason)
	requireRefunded(t, f, deposit, depositor)
	r := f.record(t, id)
	require.Equal(t, licensetypes.OutcomeNoEligibleLicenses, r.Outcome)
	require.Zero(t, r.EligibleWeight)
}

// Scenario 6: a holder above the cap votes with the cap, and counts at the
// cap in the eligible weight.
func TestScenario6HolderAboveCap(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 150) // 3,000 units
	f.issue(t, holderA, nanoType, 2000) // +2,000 = 5,000, capped at 4,000
	f.issue(t, holderB, trustType, 10)  // 200 units

	id, _, _ := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, yes())
	f.vote(t, id, holderB, no())
	p := f.endVoting(t, id)

	require.Equal(t, v1.StatusPassed, p.Status, p.FailedReason)
	r := f.record(t, id)
	require.Equal(t, uint64(4200), r.EligibleWeight)
	require.Equal(t, uint64(4200), r.VotedWeight)
	require.Equal(t, math.LegacyNewDec(4000), r.Yes)
	require.Equal(t, math.LegacyNewDec(200), r.No)
}

// Scenario 7: licenses issued or revoked during the voting period count as
// they stand at the tally, for voters and for the eligible weight.
func TestScenario7LicensesChangeDuringVoting(t *testing.T) {
	t.Run("revoked non-voter no longer blocks quorum", func(t *testing.T) {
		s := newStakeSet()
		f := newLicensedFixture(t, s.sk)
		f.issue(t, holderA, trustType, 10)
		f.issue(t, holderB, trustType, 30)
		id, _, _ := f.submit(t, false)
		f.vote(t, id, s.validator, yes())
		f.vote(t, id, holderA, yes())
		f.revokeAll(t, holderB, trustType)
		p := f.endVoting(t, id)
		require.Equal(t, v1.StatusPassed, p.Status, p.FailedReason)
		require.Equal(t, uint64(200), f.record(t, id).EligibleWeight)
	})
	t.Run("license issued to a new holder raises eligible weight", func(t *testing.T) {
		s := newStakeSet()
		f := newLicensedFixture(t, s.sk)
		f.issue(t, holderA, trustType, 10)
		id, _, _ := f.submit(t, false)
		f.vote(t, id, s.validator, yes())
		f.vote(t, id, holderA, yes())
		f.issue(t, holderC, trustType, 100)
		p := f.endVoting(t, id)
		require.Equal(t, v1.StatusRejected, p.Status)
		r := f.record(t, id)
		require.Equal(t, licensetypes.OutcomeQuorumNotMet, r.Outcome)
		require.Equal(t, uint64(2200), r.EligibleWeight)
	})
	t.Run("voter's licenses issued after voting count", func(t *testing.T) {
		s := newStakeSet()
		f := newLicensedFixture(t, s.sk)
		f.issue(t, holderB, trustType, 10) // non-voter, 200
		id, _, _ := f.submit(t, false)
		f.vote(t, id, s.validator, yes())
		f.vote(t, id, holderA, yes()) // holds nothing yet
		f.issue(t, holderA, trustType, 10)
		p := f.endVoting(t, id)
		require.Equal(t, v1.StatusPassed, p.Status, p.FailedReason)
		require.Equal(t, uint64(200), f.record(t, id).VotedWeight)
	})
}

// Scenario 8: a validator votes and its delegator does not: the delegator's
// stake counts with the validator's vote, its licenses do not.
func TestScenario8DelegatorLicensesNotCarried(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, s.delegator, trustType, 100) // 2,000 units, does not vote
	f.issue(t, holderA, trustType, 10)      // 200 units, votes

	id, _, _ := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, yes())
	p := f.endVoting(t, id)

	require.Equal(t, stakeTallyOf(s, v1.OptionYes), p.FinalTallyResult, "the delegator's stake voted with the validator")
	require.Equal(t, v1.StatusRejected, p.Status)
	r := f.record(t, id)
	require.Equal(t, uint64(200), r.VotedWeight)
	require.Equal(t, uint64(2200), r.EligibleWeight)
	require.Equal(t, licensetypes.OutcomeQuorumNotMet, r.Outcome)
}

// Scenario 9: an expedited proposal that clears the regular license
// threshold but not the expedited one converts to regular and is tallied
// again; the second tally uses the regular threshold.
func TestScenario9ExpeditedConverts(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 30) // 600
	f.issue(t, holderB, trustType, 20) // 400

	id, deposit, depositor := f.submit(t, true)
	cast := func() {
		f.vote(t, id, s.validator, yes())
		f.vote(t, id, holderA, yes())
		f.vote(t, id, holderB, no())
	}
	cast()
	p := f.endVoting(t, id)

	require.Equal(t, v1.StatusVotingPeriod, p.Status)
	require.False(t, p.Expedited)
	require.Empty(t, p.FailedReason, "the hook leaves a converted proposal alone")
	r := f.record(t, id)
	require.True(t, r.Expedited)
	require.Equal(t, licensetypes.OutcomeThresholdNotMet, r.Outcome)
	require.Equal(t, "0.667000000000000000", r.Threshold)
	require.Equal(t, deposit, f.bank.modules["gov"], "deposits held through the conversion")
	require.Zero(t, f.votes(t, id), "votes were deleted at the first tally; voters vote again")

	cast()
	p = f.endVoting(t, id)
	require.Equal(t, v1.StatusPassed, p.Status, p.FailedReason)
	r = f.record(t, id)
	require.False(t, r.Expedited)
	require.Equal(t, "0.500000000000000000", r.Threshold)
	requireRefunded(t, f, deposit, depositor)
}

// Scenario 10: a weighted vote splits the voter's license weight across
// options in its proportions.
func TestScenario10WeightedVoteSplits(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 10) // 200

	id, _, _ := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, v1.WeightedVoteOptions{
		{Option: v1.OptionYes, Weight: "0.7"},
		{Option: v1.OptionNo, Weight: "0.2"},
		{Option: v1.OptionAbstain, Weight: "0.1"},
	})
	p := f.endVoting(t, id)

	require.Equal(t, v1.StatusPassed, p.Status, p.FailedReason)
	r := f.record(t, id)
	require.Equal(t, math.LegacyNewDec(140), r.Yes)
	require.Equal(t, math.LegacyNewDec(40), r.No)
	require.Equal(t, math.LegacyNewDec(20), r.Abstain)
	require.Equal(t, uint64(200), r.VotedWeight)
}

// Scenario 11: a proposal that changes the voting params needs license
// approval at the old values, and the next proposal is tallied at the new
// ones.
func TestScenario11VotingParamsChange(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 30) // 600
	f.issue(t, holderB, trustType, 20) // 400

	cast := func(id uint64, a, b v1.WeightedVoteOptions) {
		f.vote(t, id, s.validator, yes())
		f.vote(t, id, holderA, a)
		f.vote(t, id, holderB, b)
	}

	// Lowering the threshold to 0.3 with 40% license yes: judged at the old
	// 0.5, so it fails and the params stay.
	lower := licensetypes.VotingParams{Quorum: "0.334", Threshold: "0.3", ExpeditedThreshold: "0.667"}
	id0, _, _ := f.submit(t, false, &licensetypes.MsgUpdateVotingParams{Authority: govAuthority, Params: lower})
	cast(id0, no(), yes())
	p := f.endVoting(t, id0)
	require.Equal(t, v1.StatusRejected, p.Status)
	got, err := f.lk.GetVotingParams(f.ctx)
	require.NoError(t, err)
	require.Equal(t, licensetypes.DefaultVotingParams(), got)

	// Raising it to 0.8 with 60% license yes: passes at the old 0.5.
	raise := licensetypes.VotingParams{Quorum: "0.334000000000000000", Threshold: "0.800000000000000000", ExpeditedThreshold: "0.900000000000000000"}
	id1, _, _ := f.submit(t, false, &licensetypes.MsgUpdateVotingParams{Authority: govAuthority, Params: raise})
	cast(id1, yes(), no())
	p = f.endVoting(t, id1)
	require.Equal(t, v1.StatusPassed, p.Status, p.FailedReason)
	require.Equal(t, "0.500000000000000000", f.record(t, id1).Threshold)

	// The same 60% now fails at 0.8.
	id2, _, _ := f.submit(t, false)
	cast(id2, yes(), no())
	p = f.endVoting(t, id2)
	require.Equal(t, v1.StatusRejected, p.Status)
	r := f.record(t, id2)
	require.Equal(t, "0.800000000000000000", r.Threshold)
	require.Equal(t, licensetypes.OutcomeThresholdNotMet, r.Outcome)
}
