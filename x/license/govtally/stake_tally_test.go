package govtally

// Stage 0 of docs/gov-license-threshold-plan.md: prove, against a real gov
// keeper, that
//
//   (a) the copied stake tally and stake checks decide exactly as stock gov
//       does, across randomized validator sets, delegations, votes and params,
//       including a gov quorum of zero; and
//   (b) returning the true results with forcedRejectionTotal makes gov reject
//       a proposal that stake alone would pass, refund its deposits and store
//       the true stake tally as final_tally_result, for regular and expedited
//       proposals.
//
// These tests must be re-run on every SDK bump, together with a diff of
// stake_tally.go against x/gov/keeper/tally.go.

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/gov"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

const proposalID uint64 = 1

// scenario is one randomized tally input: a validator set with delegations,
// the votes cast, gov params, and whether the proposal is expedited.
type scenario struct {
	sk        *fakeStakingKeeper
	votes     []v1.Vote
	params    v1.Params
	expedited bool
	quorum0   bool
}

func randAddr(r *rand.Rand) sdk.AccAddress {
	b := make([]byte, 20)
	r.Read(b)
	return b
}

// decFromUnit returns x in [0,1] as a LegacyDec with three decimals.
func decFromUnit(x float64) math.LegacyDec {
	return math.LegacyNewDecWithPrec(int64(x*1000), 3)
}

func randOptions(r *rand.Rand) v1.WeightedVoteOptions {
	pick := func() v1.VoteOption {
		// Yes-heavy so a good share of trials pass and reach the later checks.
		switch n := r.Intn(10); {
		case n < 5:
			return v1.OptionYes
		case n < 7:
			return v1.OptionNo
		case n < 9:
			return v1.OptionAbstain
		default:
			return v1.OptionNoWithVeto
		}
	}
	if r.Intn(10) < 7 {
		return v1.NewNonSplitVoteOption(pick())
	}
	// Weighted: split across two or three distinct options summing to 1.
	opts := []v1.VoteOption{v1.OptionYes, v1.OptionNo, v1.OptionAbstain, v1.OptionNoWithVeto}
	r.Shuffle(len(opts), func(i, j int) { opts[i], opts[j] = opts[j], opts[i] })
	n := 2 + r.Intn(2)
	remaining := math.LegacyOneDec()
	var out v1.WeightedVoteOptions
	for i := 0; i < n; i++ {
		w := remaining
		if i < n-1 {
			w = math.LegacyNewDecWithPrec(int64(1+r.Intn(98)), 2).Mul(remaining)
			if !w.IsPositive() || w.GTE(remaining) {
				continue
			}
		}
		remaining = remaining.Sub(w)
		out = append(out, &v1.WeightedVoteOption{Option: opts[i], Weight: w.String()})
	}
	return out
}

func randScenario(r *rand.Rand, trial int) scenario {
	sk := &fakeStakingKeeper{delegations: map[string][]stakingtypes.Delegation{}, totalBonded: math.ZeroInt()}

	type valState struct {
		acc       sdk.AccAddress
		remaining math.LegacyDec // shares not yet assigned to a delegation
	}
	nVals := r.Intn(6)
	vals := make([]*valState, 0, nVals)
	for i := 0; i < nVals; i++ {
		acc := randAddr(r)
		tokens := math.NewInt(int64(1 + r.Intn(1_000_000))).Mul(math.NewInt(1_000_000_000_000))
		shares := math.LegacyNewDecFromInt(tokens)
		if r.Intn(2) == 0 {
			// Shares differ from tokens after slashing; exercise the ratio.
			shares = shares.Mul(math.LegacyNewDecWithPrec(int64(50+r.Intn(150)), 2))
		}
		status := stakingtypes.Bonded
		if r.Intn(8) == 0 {
			status = stakingtypes.Unbonded
		}
		valAddr, _ := valCodec.BytesToString(acc)
		sk.validators = append(sk.validators, stakingtypes.Validator{
			OperatorAddress: valAddr,
			Tokens:          tokens,
			DelegatorShares: shares,
			Status:          status,
		})
		if status == stakingtypes.Bonded {
			sk.totalBonded = sk.totalBonded.Add(tokens)
		}
		vs := &valState{acc: acc, remaining: shares}
		// Self-delegation: a random part of the validator's shares.
		self := shares.Mul(math.LegacyNewDecWithPrec(int64(r.Intn(101)), 2))
		if self.IsPositive() {
			sk.delegations[acc.String()] = append(sk.delegations[acc.String()], stakingtypes.Delegation{
				DelegatorAddress: acc.String(), ValidatorAddress: valAddr, Shares: self,
			})
			vs.remaining = vs.remaining.Sub(self)
		}
		vals = append(vals, vs)
	}

	// Occasionally the bonded pool holds more than the iterated set, as when
	// the bonded set is read mid-transition; it only moves the quorum ratio.
	if r.Intn(5) == 0 {
		sk.totalBonded = sk.totalBonded.Add(math.NewInt(int64(r.Intn(1_000_000))).Mul(math.NewInt(1_000_000_000_000)))
	}

	var voters []sdk.AccAddress
	for _, v := range vals {
		voters = append(voters, v.acc)
	}
	nDels := r.Intn(12)
	for i := 0; i < nDels; i++ {
		del := randAddr(r)
		voters = append(voters, del)
		for _, v := range vals {
			if r.Intn(2) == 0 || !v.remaining.IsPositive() {
				continue
			}
			s := v.remaining.Mul(math.LegacyNewDecWithPrec(int64(1+r.Intn(100)), 2))
			if !s.IsPositive() {
				continue
			}
			v.remaining = v.remaining.Sub(s)
			valAddr, _ := valCodec.BytesToString(v.acc)
			sk.delegations[del.String()] = append(sk.delegations[del.String()], stakingtypes.Delegation{
				DelegatorAddress: del.String(), ValidatorAddress: valAddr, Shares: s,
			})
		}
	}
	// Some voters hold no stake at all.
	for i := r.Intn(3); i > 0; i-- {
		voters = append(voters, randAddr(r))
	}

	var votes []v1.Vote
	for _, voter := range voters {
		if r.Intn(10) < 6 {
			votes = append(votes, v1.NewVote(proposalID, voter, randOptions(r), ""))
		}
	}

	params := v1.DefaultParams()
	quorum0 := trial%4 == 0
	if quorum0 {
		params.Quorum = math.LegacyZeroDec().String()
	} else {
		params.Quorum = decFromUnit(r.Float64() * 0.6).String()
	}
	threshold := 0.1 + r.Float64()*0.7
	params.Threshold = decFromUnit(threshold).String()
	params.ExpeditedThreshold = decFromUnit(threshold + 0.01 + r.Float64()*(0.99-threshold-0.01)).String()
	params.VetoThreshold = decFromUnit(0.1 + r.Float64()*0.5).String()
	params.BurnVoteQuorum = r.Intn(2) == 0
	params.BurnVoteVeto = r.Intn(2) == 0

	return scenario{sk: sk, votes: votes, params: params, expedited: r.Intn(3) == 0, quorum0: quorum0}
}

// load writes the scenario's proposal, params and votes into a fixture.
func (f *govFixture) load(t *testing.T, sc scenario) v1.Proposal {
	t.Helper()
	require.NoError(t, f.keeper.Params.Set(f.ctx, sc.params))
	prop := v1.Proposal{Id: proposalID, Status: v1.StatusVotingPeriod, Expedited: sc.expedited}
	require.NoError(t, f.keeper.Proposals.Set(f.ctx, proposalID, prop))
	for _, v := range sc.votes {
		voter, err := accCodec.StringToBytes(v.Voter)
		require.NoError(t, err)
		require.NoError(t, f.keeper.Votes.Set(f.ctx, collections.Join(proposalID, sdk.AccAddress(voter)), v))
	}
	return prop
}

func (f *govFixture) voteCount(t *testing.T) int {
	t.Helper()
	n := 0
	require.NoError(t, f.keeper.Votes.Walk(f.ctx, collections.NewPrefixedPairRange[uint64, sdk.AccAddress](proposalID),
		func(collections.Pair[uint64, sdk.AccAddress], v1.Vote) (bool, error) { n++; return false, nil }))
	return n
}

// prototypeTallyFn is the stage 0 prototype of the license tally function:
// the copied stake tally, the copied stake checks, and the forced rejection
// whenever licenseFails reports true and stake passes. lastStake records the
// decision the copied checks made, so it can be compared with gov's.
func prototypeTallyFn(sk StakingKeeper, licenseFails func() bool, lastStake *stakeOutcome) govkeeper.CalculateVoteResultsAndVotingPowerFn {
	return func(ctx context.Context, k govkeeper.Keeper, proposal v1.Proposal, validators map[string]v1.ValidatorGovInfo) (math.LegacyDec, map[v1.VoteOption]math.LegacyDec, error) {
		total, results, err := stakeTally(ctx, k, proposal, validators, sk, accCodec)
		if err != nil {
			return total, results, err
		}
		out, err := stakeChecks(ctx, k, sk, proposal, total, results)
		if err != nil {
			return total, results, err
		}
		if lastStake != nil {
			*lastStake = out
		}
		if !out.passes || !licenseFails() {
			return total, results, nil
		}
		params, err := k.Params.Get(ctx)
		if err != nil {
			return total, results, err
		}
		threshold, err := govThreshold(params, proposal)
		if err != nil {
			return total, results, err
		}
		return forcedRejectionTotal(results, threshold), results, nil
	}
}

func never() bool  { return false }
func always() bool { return true }

// TestStage0CopiedStakeTallyMatchesStock is stage 0 (a): over randomized
// inputs, a gov keeper running the copied stake tally reaches the same pass,
// burn and tally results as a stock gov keeper, deletes the same votes, and
// the copied stake checks predict gov's decision exactly.
func TestStage0CopiedStakeTallyMatchesStock(t *testing.T) {
	const trials = 3000
	r := rand.New(rand.NewSource(20261123))

	var passed, burned, quorumZero, quorumZeroPassed, expedited, noVotes int
	for trial := 0; trial < trials; trial++ {
		sc := randScenario(r, trial)

		stock := newGovFixture(t, sc.sk, nil)
		var predicted stakeOutcome
		custom := newGovFixture(t, sc.sk, prototypeTallyFn(sc.sk, never, &predicted))

		propA := stock.load(t, sc)
		propB := custom.load(t, sc)

		passA, burnA, resA, errA := stock.keeper.Tally(stock.ctx, propA)
		passB, burnB, resB, errB := custom.keeper.Tally(custom.ctx, propB)

		require.NoError(t, errA, "trial %d", trial)
		require.NoError(t, errB, "trial %d", trial)
		require.Equal(t, passA, passB, "trial %d: passes", trial)
		require.Equal(t, burnA, burnB, "trial %d: burn", trial)
		require.Equal(t, resA, resB, "trial %d: tally results", trial)
		require.Equal(t, stakeOutcome{passA, burnA}, predicted, "trial %d: copied stake checks disagree with gov", trial)
		require.Zero(t, stock.voteCount(t), "trial %d: stock left votes", trial)
		require.Zero(t, custom.voteCount(t), "trial %d: copy left votes", trial)

		if passA {
			passed++
		}
		if burnA {
			burned++
		}
		if sc.quorum0 {
			quorumZero++
			if passA {
				quorumZeroPassed++
			}
		}
		if sc.expedited {
			expedited++
		}
		if len(sc.votes) == 0 {
			noVotes++
		}
	}
	t.Logf("trials=%d passed=%d burned=%d quorum0=%d quorum0Passed=%d expedited=%d noVotes=%d",
		trials, passed, burned, quorumZero, quorumZeroPassed, expedited, noVotes)

	// The comparison is only meaningful if every branch was reached.
	require.Greater(t, passed, trials/20)
	require.Greater(t, burned, trials/20)
	require.Greater(t, quorumZeroPassed, 0)
	require.Greater(t, noVotes, 0)
}

// TestStage0ForcedRejectionOnTally is stage 0 (b) at the Keeper.Tally level,
// over the same randomized inputs: when stake passes, the forced rejection
// makes gov return passes=false and burn=false with the true results
// untouched; when stake fails, gov's decision is exactly stock.
func TestStage0ForcedRejectionOnTally(t *testing.T) {
	const trials = 3000
	r := rand.New(rand.NewSource(1123))

	var forced int
	for trial := 0; trial < trials; trial++ {
		sc := randScenario(r, trial)

		stock := newGovFixture(t, sc.sk, nil)
		custom := newGovFixture(t, sc.sk, prototypeTallyFn(sc.sk, always, nil))

		passA, burnA, resA, err := stock.keeper.Tally(stock.ctx, stock.load(t, sc))
		require.NoError(t, err)
		passB, burnB, resB, err := custom.keeper.Tally(custom.ctx, custom.load(t, sc))
		require.NoError(t, err)

		require.Equal(t, resA, resB, "trial %d: results must stay the true stake tally", trial)
		if passA {
			forced++
			require.False(t, passB, "trial %d: forced rejection passed", trial)
			require.False(t, burnB, "trial %d: forced rejection burned", trial)
		} else {
			require.Equal(t, passA, passB, "trial %d", trial)
			require.Equal(t, burnA, burnB, "trial %d", trial)
		}
	}
	t.Logf("trials=%d forced=%d", trials, forced)
	require.Greater(t, forced, trials/20)
}

// TestStage0ForcedRejectionThresholdEdges checks the forced rejection at the
// thresholds where rounding is tightest: the extremes gov's validation allows
// (1e-18 and 1), and yes/abstain amounts from one base unit up to beyond any
// real supply.
func TestStage0ForcedRejectionThresholdEdges(t *testing.T) {
	thresholds := []math.LegacyDec{
		math.LegacySmallestDec(),
		math.LegacyNewDecWithPrec(1, 3),
		math.LegacyNewDecWithPrec(334, 3),
		math.LegacyNewDecWithPrec(5, 1),
		math.LegacyNewDecWithPrec(667, 3),
		math.LegacyMustNewDecFromStr("0.999999999999999999"),
		math.LegacyOneDec(),
	}
	amounts := []math.LegacyDec{
		math.LegacySmallestDec(),
		math.LegacyOneDec(),
		math.LegacyMustNewDecFromStr("123456789.123456789123456789"),
		math.LegacyNewDecFromInt(math.NewIntWithDecimal(1, 36)),
	}
	for _, th := range thresholds {
		for _, yes := range amounts {
			for _, abstain := range append([]math.LegacyDec{math.LegacyZeroDec()}, amounts...) {
				results := map[v1.VoteOption]math.LegacyDec{
					v1.OptionYes: yes, v1.OptionAbstain: abstain,
					v1.OptionNo: math.LegacyZeroDec(), v1.OptionNoWithVeto: math.LegacyZeroDec(),
				}
				total := forcedRejectionTotal(results, th)
				nonAbstain := total.Sub(abstain)
				require.True(t, nonAbstain.IsPositive())
				// Exactly gov's threshold comparison.
				require.False(t, yes.Quo(nonAbstain).GT(th), "threshold %s yes %s abstain %s", th, yes, abstain)
			}
		}
	}
}

// TestStage0ForcedRejectionEndBlocker is stage 0 (b) end to end through gov's
// EndBlocker: proposal status, deposit refund or burn, and final_tally_result,
// with the forced rejection against stock gov on identical inputs.
func TestStage0ForcedRejectionEndBlocker(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	valAcc := randAddr(r)
	valAddr, _ := valCodec.BytesToString(valAcc)
	tokens := math.NewInt(1_000_000)
	newStaking := func() *fakeStakingKeeper {
		return &fakeStakingKeeper{
			validators: []stakingtypes.Validator{{
				OperatorAddress: valAddr, Tokens: tokens,
				DelegatorShares: math.LegacyNewDecFromInt(tokens), Status: stakingtypes.Bonded,
			}},
			delegations: map[string][]stakingtypes.Delegation{
				valAcc.String(): {{DelegatorAddress: valAcc.String(), ValidatorAddress: valAddr, Shares: math.LegacyNewDecFromInt(tokens)}},
			},
			totalBonded: tokens,
		}
	}

	type tallyStep struct {
		licenseFails bool
		vote         v1.VoteOption
		// expected after this tally
		status    v1.ProposalStatus
		expedited bool
	}
	cases := []struct {
		name      string
		expedited bool
		steps     []tallyStep
		burned    bool
	}{
		{
			name:  "regular, licenses pass: passes as stock",
			steps: []tallyStep{{licenseFails: false, vote: v1.OptionYes, status: v1.StatusPassed}},
		},
		{
			name:  "regular, licenses fail: rejected and refunded",
			steps: []tallyStep{{licenseFails: true, vote: v1.OptionYes, status: v1.StatusRejected}},
		},
		{
			name:      "expedited, licenses fail twice: converted, then rejected and refunded",
			expedited: true,
			steps: []tallyStep{
				{licenseFails: true, vote: v1.OptionYes, status: v1.StatusVotingPeriod, expedited: false},
				{licenseFails: true, vote: v1.OptionYes, status: v1.StatusRejected},
			},
		},
		{
			name:      "expedited, licenses fail then pass: converted, then passes",
			expedited: true,
			steps: []tallyStep{
				{licenseFails: true, vote: v1.OptionYes, status: v1.StatusVotingPeriod, expedited: false},
				{licenseFails: false, vote: v1.OptionYes, status: v1.StatusPassed},
			},
		},
		{
			name:   "regular, stake vetoed: burned as stock whatever licenses say",
			steps:  []tallyStep{{licenseFails: true, vote: v1.OptionNoWithVeto, status: v1.StatusRejected}},
			burned: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			licenseFails := false
			stock := newGovFixture(t, newStaking(), nil)
			sk := newStaking()
			custom := newGovFixture(t, sk, prototypeTallyFn(sk, func() bool { return licenseFails }, nil))

			proposer := randAddr(r)
			depositor := randAddr(r)
			params := v1.DefaultParams()
			deposit := sdk.NewCoins(params.MinDeposit...)
			if tc.expedited {
				deposit = sdk.NewCoins(params.ExpeditedMinDeposit...)
			}
			for _, f := range []*govFixture{stock, custom} {
				f.bank.accounts[depositor.String()] = deposit
				p, err := f.keeper.SubmitProposal(f.ctx, nil, "", "title", "summary", proposer, tc.expedited)
				require.NoError(t, err)
				require.Equal(t, proposalID, p.Id)
				activated, err := f.keeper.AddDeposit(f.ctx, proposalID, depositor, deposit)
				require.NoError(t, err)
				require.True(t, activated)
			}

			for i, step := range tc.steps {
				licenseFails = step.licenseFails
				// Stock gov ignores licenses, so once it has decided a proposal
				// the custom keeper may still be voting on it (the expedited
				// conversion). Stock is only advanced while it is still voting.
				fixtures := []*govFixture{custom}
				stockVoting := false
				if p, err := stock.keeper.Proposals.Get(stock.ctx, proposalID); err == nil && p.Status == v1.StatusVotingPeriod {
					fixtures = append(fixtures, stock)
					stockVoting = true
				}
				var stockProp v1.Proposal
				for _, f := range fixtures {
					require.NoError(t, f.keeper.AddVote(f.ctx, proposalID, valAcc, v1.NewNonSplitVoteOption(step.vote), ""))
					p, err := f.keeper.Proposals.Get(f.ctx, proposalID)
					require.NoError(t, err)
					f.ctx = f.ctx.WithBlockTime(p.VotingEndTime.Add(time.Second)).WithBlockHeight(f.ctx.BlockHeight() + 1)
					require.NoError(t, gov.EndBlocker(f.ctx, f.keeper))
					if f == stock {
						stockProp, err = f.keeper.Proposals.Get(f.ctx, proposalID)
						require.NoError(t, err)
					}
				}

				got, err := custom.keeper.Proposals.Get(custom.ctx, proposalID)
				require.NoError(t, err)
				require.Equal(t, step.status, got.Status, "step %d status", i)
				require.Equal(t, step.expedited, got.Expedited, "step %d expedited", i)
				// final_tally_result is the true stake tally: all of the
				// validator's power on the option it voted, and identical to
				// stock's wherever stock tallied the same votes.
				require.NotNil(t, got.FinalTallyResult)
				want := map[v1.VoteOption]math.LegacyDec{
					v1.OptionYes: math.LegacyZeroDec(), v1.OptionAbstain: math.LegacyZeroDec(),
					v1.OptionNo: math.LegacyZeroDec(), v1.OptionNoWithVeto: math.LegacyZeroDec(),
				}
				want[step.vote] = math.LegacyNewDecFromInt(tokens)
				wantTally := v1.NewTallyResultFromMap(want)
				require.Equal(t, &wantTally, got.FinalTallyResult, "step %d final_tally_result", i)
				if stockVoting {
					require.Equal(t, stockProp.FinalTallyResult, got.FinalTallyResult, "step %d final_tally_result vs stock", i)
					if !step.licenseFails {
						require.Equal(t, stockProp.Status, got.Status, "step %d: same as stock when licenses pass", i)
					}
				}

				if step.status == v1.StatusVotingPeriod {
					// Converted expedited proposal: deposits stay with gov.
					require.Equal(t, deposit, custom.bank.modules["gov"], "step %d: deposits must be held", i)
					require.True(t, custom.bank.accounts[depositor.String()].IsZero())
				}
			}

			if tc.burned {
				require.Equal(t, deposit, custom.bank.burned)
				require.Equal(t, stock.bank.burned, custom.bank.burned)
				require.True(t, custom.bank.accounts[depositor.String()].IsZero())
			} else {
				require.True(t, custom.bank.burned.IsZero(), "nothing burned")
				require.Equal(t, deposit, custom.bank.accounts[depositor.String()], "deposit refunded")
				require.True(t, custom.bank.modules["gov"].IsZero())
			}
		})
	}
}
