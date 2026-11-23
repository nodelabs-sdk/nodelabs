package govtally

import (
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	licensekeeper "github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	licensetestutil "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// TestLicenseCheckRows covers every row of the plan's license check (4.2),
// its order, and gov's comparison conventions.
func TestLicenseCheckRows(t *testing.T) {
	params := licensetypes.ParsedVotingParams{
		Quorum:             math.LegacyMustNewDecFromStr("0.334"),
		Threshold:          math.LegacyMustNewDecFromStr("0.5"),
		ExpeditedThreshold: math.LegacyMustNewDecFromStr("0.667"),
	}
	res := func(y, a, n, v int64) map[v1.VoteOption]math.LegacyDec {
		return map[v1.VoteOption]math.LegacyDec{
			v1.OptionYes: math.LegacyNewDec(y), v1.OptionAbstain: math.LegacyNewDec(a),
			v1.OptionNo: math.LegacyNewDec(n), v1.OptionNoWithVeto: math.LegacyNewDec(v),
		}
	}
	cases := []struct {
		name            string
		results         map[v1.VoteOption]math.LegacyDec
		voted, eligible uint64
		expedited       bool
		want            licensetypes.LicenseTallyOutcome
	}{
		{"1: no eligible weight", res(0, 0, 0, 0), 0, 0, false, licensetypes.OutcomeNoEligibleLicenses},
		{"1 before 2: no eligible weight beats quorum", res(0, 0, 0, 0), 0, 0, true, licensetypes.OutcomeNoEligibleLicenses},
		{"2: quorum strictly below fails", res(333, 0, 0, 0), 333, 1000, false, licensetypes.OutcomeQuorumNotMet},
		{"2: quorum exactly met passes", res(334, 0, 0, 0), 334, 1000, false, licensetypes.OutcomePassed},
		{"2 before 3: quorum fails before all-abstain", res(0, 100, 0, 0), 100, 1000, false, licensetypes.OutcomeQuorumNotMet},
		{"3: all abstained", res(0, 500, 0, 0), 500, 1000, false, licensetypes.OutcomeAllAbstained},
		{"4: threshold exactly met fails", res(250, 500, 250, 0), 1000, 1000, false, licensetypes.OutcomeThresholdNotMet},
		{"4: threshold just above passes", res(251, 500, 249, 0), 1000, 1000, false, licensetypes.OutcomePassed},
		{"4: abstain is excluded from the threshold", res(300, 600, 100, 0), 1000, 1000, false, licensetypes.OutcomePassed},
		{"4: no-with-veto counts as no, no veto", res(400, 0, 0, 600), 1000, 1000, false, licensetypes.OutcomeThresholdNotMet},
		{"4: a veto minority does not block", res(600, 0, 0, 400), 1000, 1000, false, licensetypes.OutcomePassed},
		{"4: expedited uses the expedited threshold", res(600, 0, 400, 0), 1000, 1000, true, licensetypes.OutcomeThresholdNotMet},
		{"4: expedited passes above it", res(700, 0, 300, 0), 1000, 1000, true, licensetypes.OutcomePassed},
		{"all checks pass", res(1000, 0, 0, 0), 1000, 1000, false, licensetypes.OutcomePassed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := licensetypes.EvaluateLicenseTally(9, tc.expedited, tc.results, tc.voted, tc.eligible, params)
			require.Equal(t, tc.want, got.Outcome)
			require.Equal(t, tc.voted, got.VotedWeight)
			require.Equal(t, tc.eligible, got.EligibleWeight)
			if tc.expedited {
				require.Equal(t, params.ExpeditedThreshold.String(), got.Threshold)
			} else {
				require.Equal(t, params.Threshold.String(), got.Threshold)
			}
		})
	}
}

// TestRealTallyFnDifferential is the stage 0 differential test run against
// the real tally function. Each randomized scenario gets one license holder
// with no stake. When that holder votes yes the license check passes and the
// outcome must be exactly stock gov's; when it does not vote the license
// quorum fails, and every proposal stake would pass must be rejected without
// burning, with the true stake results.
func TestRealTallyFnDifferential(t *testing.T) {
	const trials = 1500
	r := rand.New(rand.NewSource(99))
	licensee := holderAddr("differential-holder")

	var passed, forced int
	for trial := 0; trial < trials; trial++ {
		sc := randScenario(r, trial)
		licenseVotes := trial%2 == 0

		stock := newGovFixture(t, sc.sk, nil)
		real := newLicensedFixture(t, sc.sk)
		real.issue(t, licensee, trustType, 10)

		passA, burnA, resA, err := stock.keeper.Tally(stock.ctx, stock.load(t, sc))
		require.NoError(t, err)
		prop := real.load(t, sc)
		if licenseVotes {
			require.NoError(t, real.keeper.Votes.Set(real.ctx, collections.Join(proposalID, licensee), v1.NewVote(proposalID, licensee, yes(), "")))
		}
		passB, burnB, resB, err := real.keeper.Tally(real.ctx, prop)
		require.NoError(t, err)

		require.Equal(t, resA, resB, "trial %d: results", trial)
		require.Zero(t, real.votes(t, proposalID), "trial %d: votes left", trial)
		rec := real.record(t, proposalID)
		require.Equal(t, passA, rec.StakePassed, "trial %d: recorded stake outcome", trial)
		if licenseVotes {
			require.Equal(t, licensetypes.OutcomePassed, rec.Outcome)
			require.Equal(t, passA, passB, "trial %d: passes", trial)
			require.Equal(t, burnA, burnB, "trial %d: burn", trial)
			if passA {
				passed++
			}
			continue
		}
		require.Equal(t, licensetypes.OutcomeQuorumNotMet, rec.Outcome)
		if passA {
			forced++
			require.False(t, passB, "trial %d: forced rejection passed", trial)
			require.False(t, burnB, "trial %d: forced rejection burned", trial)
		} else {
			require.Equal(t, passA, passB, "trial %d", trial)
			require.Equal(t, burnA, burnB, "trial %d", trial)
		}
	}
	t.Logf("trials=%d passedWithLicenses=%d forcedRejections=%d", trials, passed, forced)
	require.Greater(t, passed, trials/40)
	require.Greater(t, forced, trials/40)
}

// TestLiveLicenseTallyQuery: during the voting period the query computes the
// license tally from the votes without changing them; after the tally it
// serves the stored record. A converted expedited proposal is live again.
func TestLiveLicenseTallyQuery(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 10)
	f.issue(t, holderB, trustType, 5)
	q := licensekeeper.NewQuerier(f.lk).WithGovKeeper(f.keeper)

	id, _, _ := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, yes())
	f.vote(t, id, holderB, no())

	for i := 0; i < 2; i++ {
		res, err := q.LicenseTally(f.ctx, &licensetypes.QueryLicenseTallyRequest{ProposalId: id})
		require.NoError(t, err)
		require.True(t, res.Live)
		require.Equal(t, math.LegacyNewDec(200), res.Tally.Yes)
		require.Equal(t, math.LegacyNewDec(100), res.Tally.No)
		require.Equal(t, uint64(300), res.Tally.EligibleWeight)
		require.Equal(t, licensetypes.OutcomePassed, res.Tally.Outcome)
		require.Equal(t, 3, f.votes(t, id), "the live query must not delete votes")
		has, err := f.lk.LicenseTallies.Has(f.ctx, id)
		require.NoError(t, err)
		require.False(t, has, "the live query must not write a record")
	}

	p := f.endVoting(t, id)
	require.Equal(t, v1.StatusPassed, p.Status)
	res, err := q.LicenseTally(f.ctx, &licensetypes.QueryLicenseTallyRequest{ProposalId: id})
	require.NoError(t, err)
	require.False(t, res.Live)
	require.Equal(t, f.record(t, id), res.Tally)
	require.True(t, res.Tally.StakePassed)
}

// TestGovTallyResultQueryDiscardsWrites: gov's TallyResult query runs the
// tally function, which deletes votes and writes a record. On the query path
// those writes land in a context that is discarded, as baseapp does for
// queries; the voting state is untouched.
func TestGovTallyResultQueryDiscardsWrites(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 10)
	id, _, _ := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, yes())

	queryCtx, _ := f.ctx.CacheContext() // never written back
	res, err := govkeeper.NewQueryServer(f.keeper).TallyResult(queryCtx, &v1.QueryTallyResultRequest{ProposalId: id})
	require.NoError(t, err)
	require.Equal(t, stakeTallyOf(s, v1.OptionYes), res.Tally)

	require.Equal(t, 2, f.votes(t, id))
	has, err := f.lk.LicenseTallies.Has(f.ctx, id)
	require.NoError(t, err)
	require.False(t, has)
}

// TestHookFailureDoesNotChangeOutcome: with every hook call failing, gov logs
// and ignores the error; the outcome, deposits and status are unchanged and
// only failed_reason keeps gov's stock text.
func TestHookFailureDoesNotChangeOutcome(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk, fixtureOpts{brokenHooks: true})
	f.issue(t, holderA, trustType, 10)
	f.issue(t, holderB, trustType, 30)

	id, deposit, depositor := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, yes())
	p := f.endVoting(t, id)

	require.Equal(t, v1.StatusRejected, p.Status)
	require.Equal(t, stockRejectedReason, p.FailedReason)
	requireRefunded(t, f, deposit, depositor)
	require.Equal(t, licensetypes.OutcomeQuorumNotMet, f.record(t, id).Outcome)
}

// TestNoVotingConfigIsStockTally: a license keeper without a voting
// configuration makes the tally function the stock stake tally, writing
// nothing to x/license.
func TestNoVotingConfigIsStockTally(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	for trial := 0; trial < 300; trial++ {
		sc := randScenario(r, trial)

		licKey := storetypes.NewKVStoreKey("license")
		encCfg := moduletestutil.MakeTestEncodingConfig()
		licensetypes.RegisterInterfaces(encCfg.InterfaceRegistry)
		lk := licensekeeper.NewKeeper(encCfg.Codec, runtime.NewKVStoreService(licKey), log.NewNopLogger(), govAuthority, licensetestutil.NewFakeAccountKeeper())
		licCtx := testutil.DefaultContext(licKey, storetypes.NewTransientStoreKey("t"))

		stock := newGovFixture(t, sc.sk, nil)
		plain := newGovFixture(t, sc.sk, NewTallyFn(lk, sc.sk, accCodec))
		passA, burnA, resA, err := stock.keeper.Tally(stock.ctx, stock.load(t, sc))
		require.NoError(t, err)
		passB, burnB, resB, err := plain.keeper.Tally(plain.ctx, plain.load(t, sc))
		require.NoError(t, err)
		require.Equal(t, passA, passB)
		require.Equal(t, burnA, burnB)
		require.Equal(t, resA, resB)

		has, err := lk.LicenseTallies.Has(licCtx, proposalID)
		require.NoError(t, err)
		require.False(t, has)
	}
}

func TestFmtUnits(t *testing.T) {
	cases := []struct{ in, want string }{
		{"0", "0"},
		{"999", "999"},
		{"1000", "1,000"},
		{"1234567", "1,234,567"},
		{"1000.25", "1,000.25"},
		{"2.333333", "2.333"},
		{"100.0004", "100"},
		{"12.9999", "13"},
		{"999.9995", "1,000"},
		{"0.0005", "0.001"},
		{"0.0004", "0"},
		{"1.5", "1.5"},
		{"1.050", "1.05"},
		{"80040.000000000000000001", "80,040"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			require.Equal(t, tc.want, fmtUnits(math.LegacyMustNewDecFromStr(tc.in)))
		})
	}
}

func TestLicenseFailureReasonFormatting(t *testing.T) {

	tally := licensetypes.LicenseTally{
		Outcome: licensetypes.OutcomeQuorumNotMet, VotedWeight: 120000, EligibleWeight: 1000000,
		Quorum: "0.334", Yes: math.LegacyZeroDec(), Abstain: math.LegacyZeroDec(),
	}
	// The plan's own example text.
	require.Equal(t, "license quorum not met: 120,000 of 1,000,000 eligible units voted, 334,000 required", LicenseFailureReason(tally))
	tally.Outcome = licensetypes.OutcomeAllAbstained
	require.Equal(t, "license check failed: all 120,000 voted units abstained", LicenseFailureReason(tally))
	tally.Outcome = licensetypes.OutcomeThresholdNotMet
	tally.Expedited, tally.Threshold, tally.Yes = true, "0.667", math.LegacyNewDec(70000)
	require.Equal(t, "expedited license threshold not met: 70,000 of 120,000 non-abstaining units voted yes, more than 80,040 required", LicenseFailureReason(tally))
}

// TestTallyRunsOnParamsTheCurrentRulesReject: stored voting params that the
// running binary's validation rejects (as after a later binary raises the
// LG-1 floors above them) do not halt gov's EndBlocker; the tally decodes and
// applies them as stored. The startup guard, which runs at upgrades and
// genesis, still reports them. The floors themselves cannot be raised from
// outside x/license/types, so stored values below the current floors (a zero
// quorum, an expedited threshold below the threshold) stand in for that case;
// types.TestRaisedFloorsDoNotBreakDecode raises the floors directly.
func TestTallyRunsOnParamsTheCurrentRulesReject(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	f.issue(t, holderA, trustType, 10)
	f.issue(t, holderB, trustType, 30)
	stale := licensetypes.VotingParams{Quorum: "0", Threshold: "0.5", ExpeditedThreshold: "0.4"}
	require.Error(t, stale.Validate())
	require.NoError(t, f.lk.VotingParams.Set(f.ctx, stale))

	id, _, _ := f.submit(t, false)
	f.vote(t, id, s.validator, yes())
	f.vote(t, id, holderA, yes())
	p := f.endVoting(t, id) // fails the test if gov's EndBlocker returns an error

	require.Equal(t, v1.StatusPassed, p.Status, "200 of 800 units is enough at a stored quorum of 0")
	r := f.record(t, id)
	require.Equal(t, licensetypes.OutcomePassed, r.Outcome)
	require.Equal(t, "0.000000000000000000", r.Quorum)
	require.ErrorContains(t, f.lk.CheckGovernanceStartup(f.ctx), "voting params")
}

// TestLiveLicenseTallyWithoutVotingConfig: on a chain whose license keeper has
// no voting configuration the live query refuses rather than report an
// outcome for a check the chain never applies.
func TestLiveLicenseTallyWithoutVotingConfig(t *testing.T) {
	s := newStakeSet()
	f := newLicensedFixture(t, s.sk)
	id, _, _ := f.submit(t, false)
	f.vote(t, id, s.validator, yes())

	licKey := storetypes.NewKVStoreKey("license-unconfigured")
	encCfg := moduletestutil.MakeTestEncodingConfig()
	licensetypes.RegisterInterfaces(encCfg.InterfaceRegistry)
	plain := licensekeeper.NewKeeper(encCfg.Codec, runtime.NewKVStoreService(licKey), log.NewNopLogger(), govAuthority, licensetestutil.NewFakeAccountKeeper())

	_, err := licensekeeper.NewQuerier(plain).WithGovKeeper(f.keeper).LicenseTally(f.ctx, &licensetypes.QueryLicenseTallyRequest{ProposalId: id})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	require.ErrorContains(t, err, "license voting is not configured on this chain")
}
