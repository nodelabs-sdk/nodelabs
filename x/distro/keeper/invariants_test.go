package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// importGenesis imports gs into a fresh node of lc's chain whose module
// account holds lc's module balance, as roundTrip does.
func importGenesis(t *testing.T, lc *liveChain, gs *types.GenesisState) *keepertest.Fixture {
	t.Helper()
	f, err := lc.ImportFresh(t, gs, lc.Bank.BondBalance())
	require.NoError(t, err)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	return f
}

// invariantCase breaks one invariant of Technical reference 13 in a node's
// stored state.
type invariantCase struct {
	name string
	// genesis reports whether genesis can express the broken state: if so,
	// the export of the broken state must fail ValidateWithTypes.
	genesis bool
	// want is in the error CheckInvariants reports, and in the genesis
	// error unless wantGenesis is set.
	want        string
	wantGenesis string
	breakIt     func(t *testing.T, f *keepertest.Fixture)
}

func getDist(t *testing.T, f *keepertest.Fixture, date string) types.Distribution {
	t.Helper()
	return distributionOf(t, f, "network", date)
}

func putDist(t *testing.T, f *keepertest.Fixture, d types.Distribution) {
	t.Helper()
	require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, collections.Join(d.DistributionType, d.Day), d))
}

// Each of the 14 invariants of Technical reference 13 has a check in
// CheckInvariants: breaking exactly that invariant in stored state, from a
// fully populated chain that passes them all, makes CheckInvariants report
// it, and, where genesis can express the broken state, its export fails
// genesis validation. Invariant 2 is broken on its own chain, as the
// populated chain has no approved date whose previous date can be made
// unapproved without breaking another.
func TestEveryInvariantIsChecked(t *testing.T) {
	p := populatedChain(t)
	gs, err := p.Keeper.ExportGenesis(p.Ctx)
	require.NoError(t, err)

	cases := []invariantCase{
		{name: "1 last_finalized_day run", genesis: true, want: "last_finalized_day",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				s, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
				require.NoError(t, err)
				s.LastFinalizedDay = day(t, "2026-11-14")
				require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, "network", s))
			}},
		{name: "3 voting after stale", genesis: true, want: "after a STALE",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				d := getDist(t, f, "2026-11-18")
				require.Equal(t, types.StatusStale, d.Status)
				d.Status = types.StatusVoting
				d.NextTallyTime = types.TimeRef(at(t, "2026-11-25T00:00:00Z"))
				d.ChallengePeriodEndTime = nil
				putDist(t, f, d)
			}},
		{name: "4 missing round record", genesis: true, want: "round",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				require.NoError(t, f.Keeper.DistributionRounds.Remove(f.Ctx, collections.Join3("network", day(t, "2026-11-16"), uint32(1))))
			}},
		{name: "4 round 0 that was opened", genesis: true, want: "round",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				d := getDist(t, f, "2026-11-20")
				require.Equal(t, types.StatusWaiting, d.Status)
				d.Round = 1
				putDist(t, f, d)
			}},
		{name: "5 claimed_reward_count against the bits", genesis: true, want: "claim chunks have",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				c := claimsOf(t, f, "network", "2026-11-15")
				c.ClaimedRewardCount++
				require.NoError(t, f.Keeper.DistributionClaims.Set(f.Ctx, collections.Join(c.DistributionType, c.Day), c))
			}},
		{name: "6 claimed_reward_total above reward_total", genesis: true, want: "claimed_reward_total", wantGenesis: "minted_total",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				d := getDist(t, f, "2026-11-15")
				c := claimsOf(t, f, "network", "2026-11-15")
				extra := d.Summary.RewardTotal.Sub(c.ClaimedRewardTotal).AddRaw(1)
				c.ClaimedRewardTotal = c.ClaimedRewardTotal.Add(extra)
				require.NoError(t, f.Keeper.DistributionClaims.Set(f.Ctx, collections.Join(c.DistributionType, c.Day), c))
				// The minted total moves with it, so only this invariant breaks.
				mt, err := f.Keeper.GetModuleTotals(f.Ctx)
				require.NoError(t, err)
				mt.MintedTotal = mt.MintedTotal.Add(extra)
				require.NoError(t, f.Keeper.ModuleTotals.Set(f.Ctx, mt))
			}},

		{name: "7 roots do not join to the approved root", genesis: true, want: "the distribution's roots don't match its approved root",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				d := getDist(t, f, "2026-11-16")
				d.RewardsRoot = append([]byte(nil), d.RewardsRoot...)
				d.RewardsRoot[0] ^= 1
				putDist(t, f, d)
			}},
		{name: "8 approved tally below the thresholds", genesis: true, want: "does not meet every threshold of its tally",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				key := collections.Join3("network", day(t, "2026-11-16"), uint32(2))
				r, err := f.Keeper.DistributionRounds.Get(f.Ctx, key)
				require.NoError(t, err)
				rec, err := f.Keeper.Tallies.Get(f.Ctx, key)
				require.NoError(t, err)
				rec.VoterGroups.License.TotalEligibleWeight = rec.VoterGroups.License.TotalEligibleWeight.MulInt64(100)
				rec.VoterGroups.Validator.TotalEligibleWeight = rec.VoterGroups.Validator.TotalEligibleWeight.MulRaw(100)
				require.NoError(t, f.Keeper.Tallies.Set(f.Ctx, key, rec))
				require.NoError(t, f.Keeper.DistributionRounds.Set(f.Ctx, key, r))
			}},
		{name: "9 voter-group rule in a recorded tally", genesis: true, want: "invalid_voter_groups is not given, but its voter groups break the voter-group rule",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				key := collections.Join3("network", day(t, "2026-11-16"), uint32(2))
				rec, err := f.Keeper.Tallies.Get(f.Ctx, key)
				require.NoError(t, err)
				rec.VoterGroups.License.Threshold = math.LegacyMustNewDecFromStr("0.5")
				rec.VoterGroups.Validator.Threshold = math.LegacyMustNewDecFromStr("0.5")
				require.NoError(t, f.Keeper.Tallies.Set(f.Ctx, key, rec))
			}},
		{name: "10 bonds above the module balance", genesis: false, want: "bonds",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				require.NoError(t, f.Bank.SendCoinsFromModuleToAccount(f.Ctx, types.BondAccountName,
					sdk.MustAccAddressFromBech32(sample.AccAddress()), sdk.NewCoins(stake(1))))
			}},
		{name: "11 operator index", genesis: false, want: "operator agent index",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				require.NoError(t, f.Keeper.AgentsByOperator.Set(f.Ctx, collections.Join(sample.AccAddress(), sample.AccAddress())))
			}},
		{name: "12 a claim chunk under another key", genesis: false, want: "a faulty chunk: true",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				key := collections.Join3("network", day(t, "2026-11-15"), uint64(0))
				c, err := f.Keeper.ClaimChunks.Get(f.Ctx, key)
				require.NoError(t, err)
				require.NoError(t, f.Keeper.ClaimChunks.Remove(f.Ctx, key))
				require.NoError(t, f.Keeper.ClaimChunks.Set(f.Ctx, collections.Join3("network", c.Day, uint64(1)), c))
			}},
		{name: "13 open challenge on a finalized date", genesis: true, want: "FINALIZED",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				id := p.challenges["review"]
				c := challengeOf(t, f, id)
				require.Equal(t, types.ChallengeUnderReview, c.Status)
				from, to := getDist(t, f, "2026-11-17"), getDist(t, f, "2026-11-15")
				require.NoError(t, f.Keeper.ChallengesByDistribution.Remove(f.Ctx, collections.Join3("network", c.Day, id)))
				c.Day = to.Day
				require.NoError(t, f.Keeper.Challenges.Set(f.Ctx, id, c))
				require.NoError(t, f.Keeper.ChallengesByDistribution.Set(f.Ctx, collections.Join3("network", c.Day, id)))
				from.OpenChallengeCount--
				to.OpenChallengeCount++
				putDist(t, f, from)
				putDist(t, f, to)
			}},
		{name: "14 finalized with no finalized_height", genesis: true, want: "finalized_height",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				d := getDist(t, f, "2026-11-15")
				d.FinalizedHeight = 0
				putDist(t, f, d)
			}},
		{name: "14 approved with a finalized_height", genesis: true, want: "carries finalization fields",
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				d := getDist(t, f, "2026-11-16")
				require.Equal(t, types.StatusApproved, d.Status)
				d.FinalizedHeight = 5
				putDist(t, f, d)
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := importGenesis(t, p.liveChain, gs)
			tc.breakIt(t, f)
			checkBroken(t, f, tc.genesis, tc.want, tc.wantGenesis)
		})
	}

	t.Run("2 approved after an unapproved date", func(t *testing.T) {
		lc := newLiveChain(t, "2026-11-14", 1)
		lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-19T01:00:00Z"), time.Hour, nil)
		require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-15").Status)
		ctx := lc.tx(t, "2026-11-19T01:00:00Z")
		lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-14"))
		require.NoError(t, lc.reset(ctx, "2026-11-14"))
		require.Equal(t, types.StatusWaiting, lc.dist(t, "2026-11-14").Status)
		require.Equal(t, types.StatusStale, lc.dist(t, "2026-11-15").Status)
		require.NoError(t, lc.Keeper.CheckInvariants(lc.Ctx))
		// Back to APPROVED with the approval the uphold cleared from it.
		d := lc.dist(t, "2026-11-15")
		r := roundOf(t, lc.Fixture, "network", "2026-11-15", d.Round)
		vr, err := lc.Keeper.CandidateRoots.Get(lc.Ctx, collections.Join4("network", d.Day, d.Round, r.ApprovedRoot))
		require.NoError(t, err)
		d.Status = types.StatusApproved
		d.Root, d.SummaryRoot, d.RewardsRoot, d.Summary = r.ApprovedRoot, vr.SummaryRoot, vr.RewardsRoot, &vr.Summary
		putDist(t, lc.Fixture, d)
		checkBroken(t, lc.Fixture, true, "approved but not the date before it")
	})

	t.Run("10 genesis with too little in the module account", func(t *testing.T) {
		_, err := p.ImportFresh(t, gs, p.Bank.BondBalance().Sub(stake(1)))
		require.ErrorContains(t, err, "bond")
	})
}

// checkBroken asserts CheckInvariants reports want and, when the broken
// state is expressible in genesis, that its export fails validation.
func checkBroken(t *testing.T, f *keepertest.Fixture, inGenesis bool, want string, wantGenesis ...string) {
	t.Helper()
	err := f.Keeper.CheckInvariants(f.Ctx)
	require.Error(t, err)
	// The audit and genesis validation each report the fault, and the audit
	// may name more than one record it touches.
	require.ErrorContains(t, err, want)

	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	verr := exported.ValidateWithTypes(f.Keeper.TypeDefinitions())
	if inGenesis {
		require.Error(t, verr, "genesis refuses the broken state")
		if len(wantGenesis) > 0 && wantGenesis[0] != "" {
			want = wantGenesis[0]
		}
		require.ErrorContains(t, verr, want)
	} else {
		require.NoError(t, verr, "genesis cannot express this break")
	}
}
