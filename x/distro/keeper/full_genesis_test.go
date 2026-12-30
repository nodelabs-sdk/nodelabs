package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// populated is a live chain holding every kind of state genesis carries
// (Technical reference 12), with the challenges it filed by name.
type populated struct {
	*liveChain
	challenges map[string]uint64
	held       string
}

// populatedChain builds, on one live chain from Nov 14 with one voter:
//
//   - network Nov 14 with a tree of 300 leaves (two claim chunks), every
//     leaf claimed, so CLOSED, and one of its two chunks pruned;
//   - network Nov 15 with a tree of 3 leaves, one claimed, one for a
//     wallet that has not claimed: FINALIZED with one claim chunk;
//   - challenge "rejected" on Nov 17, rejected; challenge "upheld" on Nov
//     16, upheld, making Nov 16 to Nov 18 STALE; Nov 16 reset and reopened
//     in round 2 with another root, and APPROVED there;
//   - on stale Nov 17, challenge "open" left OPEN with a supporter's
//     support, challenge "review" UNDER_REVIEW, and challenge "closed"
//     closed;
//   - network Nov 19 onwards WAITING behind the stale dates, at round 0;
//   - staking dates VOTING (no one votes on them) and staking paused;
//   - votes, candidate roots, root tallies, tally records and vote counters of
//     every network date voted; voting agents, one authorized without a
//     fee, and its operator's change counter;
//     two trusted operators; snapshots
//     for every date.
func populatedChain(t *testing.T) *populated {
	t.Helper()
	filler, a := sample.AccAddress(), sample.AccAddress()
	held := sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	lc.rootSuffix = "/fixed"
	lc.setConfig(func(c *types.Config) {
		c.Pruning.MaxRecordsPerBlock = 1
		c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1
		c.Limits.MaxClaimsPerMsg = 300
	})
	defs := lc.Keeper.TypeDefinitions()
	tr14 := newRewardTree(t, defs, "network", "2026-11-14", fill(300, filler, "network.node.lite", 2))
	tr15 := newRewardTree(t, defs, "network", "2026-11-15", []leafSpec{
		{recipient: a, rewardType: "network.node.trust", amount: math.NewInt(70)},
		{recipient: held, rewardType: "network.node.lite", amount: math.NewInt(20)},
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(10)},
	})
	lc.trees["2026-11-14"], lc.trees["2026-11-15"] = tr14, tr15
	p := &populated{liveChain: lc, challenges: map[string]uint64{}, held: held}

	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-19T10:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-15").Status)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-16").Status)

	// Rulings: one rejected on Nov 17, one upheld on Nov 16.
	ctx := lc.tx(t, "2026-11-19T10:00:00Z")
	p.challenges["rejected"] = lc.file(t, ctx, "2026-11-17")
	_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: p.challenges["rejected"]})
	require.NoError(t, err)
	_, err = lc.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: lc.owner, ChallengeId: p.challenges["rejected"],
		SlashFraction: dec("0.5"), ResolutionSummary: "the tree is correct"})
	require.NoError(t, err)
	p.challenges["upheld"] = lc.file(t, ctx, "2026-11-16")
	lc.uphold(t, ctx, p.challenges["upheld"])
	for _, date := range dates(t, "2026-11-16", "2026-11-18") {
		require.Equal(t, types.StatusStale, lc.dist(t, date).Status, date)
	}
	require.NoError(t, lc.reset(ctx, "2026-11-16"))

	// Challenges left on stale Nov 17: open with a support, under review,
	// and closed.
	supporter := sample.AccAddress()
	lc.License.Set(supporter, 300)
	p.challenges["open"] = lc.file(t, ctx, "2026-11-17")
	_, err = lc.ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: supporter, ChallengeId: p.challenges["open"]})
	require.NoError(t, err)
	p.challenges["review"] = lc.file(t, ctx, "2026-11-17")
	_, err = lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: p.challenges["review"]})
	require.NoError(t, err)
	p.challenges["closed"] = lc.file(t, ctx, "2026-11-17")
	_, err = lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: p.challenges["closed"]})
	require.NoError(t, err)
	_, err = lc.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: lc.owner, ChallengeId: p.challenges["closed"], ResolutionSummary: "duplicate"})
	require.NoError(t, err)

	// Staking paused from Nov 20; two trusted operators.
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, lc.owner, []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause}}))
	_, err = lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "staking",
		FromDate: "2026-11-20"})
	require.NoError(t, err)
	_, err = lc.ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: lc.Authority,
		Operators: []string{sample.AccAddress(), sample.AccAddress()}})
	require.NoError(t, err)
	// A second voting agent for the first operator, authorized without a
	// fee, so the operator has a change counter: only zero-fee changes are
	// counted.
	second := sample.AccAddress()
	lc.Network.Activate(sdk.MustAccAddressFromBech32(second), sdk.MustAccAddressFromBech32(lc.voters[0].operator))
	authorize := &types.MsgAuthorizeVotingAgent{Operator: lc.voters[0].operator, Agent: second}
	admitted, err := admit(t, gate(t, lc.Fixture, true), ctx, authorize)
	require.NoError(t, err)
	_, err = lc.ms.AuthorizeVotingAgent(admitted, authorize)
	require.NoError(t, err)

	lc.run(t, at(t, "2026-11-19T11:00:02Z"), at(t, "2026-11-23T01:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-15").Status)

	// Nov 15: one leaf claimed, the other wallet's leaf not.
	_, err = lc.claim(t, "2026-11-23T02:00:00Z", tr15.claim(a, 0))
	require.NoError(t, err)

	// Nov 14: every leaf claimed, then one block prunes one of its chunks.
	all := make([]int, 300)
	for i := range all {
		all[i] = i
	}
	_, err = lc.claim(t, "2026-11-23T02:01:00Z", tr14.claim(filler, all...))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	lc.noVotes = true
	now := at(t, "2026-11-23T02:10:00Z")
	for i := 0; i < 20; i++ {
		lc.blockAt(t, now)
		if chunks(t, lc, "network", "2026-11-14") == 1 {
			break
		}
		now = now.Add(time.Second)
	}
	lc.noVotes = false
	require.Equal(t, 1, chunks(t, lc, "network", "2026-11-14"), "one of two chunks pruned")
	return p
}

// chunks counts a date's claim chunks.
func chunks(t testing.TB, lc *liveChain, typ, date string) int {
	t.Helper()
	n := 0
	require.NoError(t, lc.Keeper.ClaimChunks.Walk(lc.Ctx, collections.NewSuperPrefixedTripleRange[string, uint32, uint64](typ, day(t, date)),
		func(collections.Triple[string, uint32, uint64], types.ClaimChunk) (bool, error) {
			n++
			return false, nil
		}))
	return n
}

// A chain holding every kind of state genesis carries (Technical reference
// 12) exports, validates, imports into a fresh node and exports the same
// state, and passes every invariant on both nodes (roundTrip). The test
// first checks that each kind of state is present in the export.
func TestGenesisRoundTripFullyPopulated(t *testing.T) {
	p := populatedChain(t)
	lc := p.liveChain
	byStatus := map[types.DistributionStatus][]string{}
	for _, typ := range []string{"network", "staking"} {
		require.NoError(t, lc.Keeper.Distributions.Walk(lc.Ctx, collections.NewPrefixedPairRange[string, uint32](typ),
			func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
				byStatus[d.Status] = append(byStatus[d.Status], typ+"/"+types.DateFromDay(d.Day))
				return false, nil
			}))
	}
	for _, s := range []types.DistributionStatus{types.StatusWaiting, types.StatusVoting, types.StatusApproved,
		types.StatusFinalized, types.StatusClosed, types.StatusStale} {
		require.NotEmpty(t, byStatus[s], "a distribution %s", s)
	}
	d16 := lc.dist(t, "2026-11-16")
	require.Equal(t, uint32(2), d16.Round, "reset and reopened")
	require.Contains(t, []types.DistributionStatus{types.StatusApproved, types.StatusFinalized}, d16.Status, "approved in round 2")
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-15").Status)
	require.Equal(t, uint32(0), lc.dist(t, "2026-11-20").Round, "behind the stale dates")

	statuses := map[types.ChallengeStatus]bool{}
	for _, id := range p.challenges {
		statuses[challengeOf(t, lc.Fixture, id).Status] = true
	}
	for _, s := range []types.ChallengeStatus{types.ChallengeOpen, types.ChallengeUnderReview, types.ChallengeUpheld,
		types.ChallengeRejected, types.ChallengeClosed} {
		require.True(t, statuses[s], "a challenge %s", s)
	}

	exported := lc.roundTrip(t)
	require.NotEmpty(t, exported.Snapshots)
	require.NotEmpty(t, exported.Votes)
	require.NotEmpty(t, exported.CandidateRoots)
	require.NotEmpty(t, exported.RootTallies)
	require.NotEmpty(t, exported.Tallies)
	require.NotEmpty(t, exported.VoteCounters)
	require.NotEmpty(t, exported.DistributionRounds)
	require.NotEmpty(t, exported.VotingAgents)
	require.NotEmpty(t, exported.AgentChangeCounters)
	require.NotEmpty(t, exported.ChallengeSupporters)
	require.Len(t, exported.TrustedOperators, 2)
	require.Equal(t, uint64(len(p.challenges)), exported.ChallengeSeq)
	require.NotEmpty(t, exported.Grants)
	var chunkDates []string
	for _, c := range exported.ClaimChunks {
		chunkDates = append(chunkDates, types.DateFromDay(c.Day))
	}
	require.ElementsMatch(t, []string{"2026-11-14", "2026-11-15"}, chunkDates, "one chunk left of Nov 14, one of Nov 15")
	var paused bool
	for _, s := range exported.DistributionTypes {
		if s.Id == "staking" {
			paused = s.Pause != nil
		}
	}
	require.True(t, paused, "staking is paused")
	// Every approved summary, and every candidate root's summary, carries its
	// SDK Tree Format version through the round trip.
	var summaries int
	for _, d := range exported.Distributions {
		if len(d.SummaryRoot) != 0 {
			require.Equal(t, uint32(1), d.Summary.TreeFormat, "%s %d", d.DistributionType, d.Day)
			summaries++
		}
	}
	require.NotZero(t, summaries)
	for _, vr := range exported.CandidateRoots {
		require.Equal(t, uint32(1), vr.Summary.TreeFormat)
	}
}
