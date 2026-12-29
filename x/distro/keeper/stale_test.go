package keeper_test

import (
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// "An upheld challenge makes Nov 1–11 stale", with its dates and figures:
// Oct 31 approved Nov 4 and finalized Nov 7; each later date D approved at
// D+4 00:00. Hana challenges Nov 1 on Nov 6 at 14:00; on Nov 12 at 10:00 it
// is reviewed and upheld in one transaction, making Nov 1–8 (approved) and
// Nov 9–11 (voting) stale. Nov 12 is created waiting and cannot open. The
// eleven resets at Nov 13 16:00 return each to waiting in round 1, and the
// next block reopens them in round 2 and opens Nov 12 in round 1, each with
// a full voting period. Approvals follow every 12 hours from Nov 16 15:50
// until the calendar term takes over at Nov 25. Ivan's later challenge on
// Nov 1, rejected with the 6-hour minimum, holds back Nov 1 to Nov 21 04:00
// and the dates behind it. Blocks come every hour at :00:02 until the
// resets, then at :00:02 and :50:05; the scenario's times are those blocks'.
// The state is valid genesis and round-trips at each step.
func TestScenarioUpheldChallengeMakesNov1To11Stale(t *testing.T) {
	lc := newLiveChain(t, "2026-10-31", 1)
	// Pruning on in every block, so finalized dates' votes go at once.
	lc.setConfig(func(c *types.Config) { c.Pruning.Votes, c.Pruning.VoteCounters, c.Pruning.Interval = true, true, 1 })
	approved := map[string]time.Time{}
	finalized := map[string]time.Time{}
	watch := func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeDistributionApproved) {
			if attr(t, e, types.AttributeKeyDistributionType) == "network" {
				approved[attr(t, e, types.AttributeKeyDate)+"/"+attr(t, e, types.AttributeKeyRound)] = ctx.BlockTime()
			}
		}
		for _, e := range eventsOf(ctx, types.EventTypeDistributionFinalized) {
			if attr(t, e, types.AttributeKeyDistributionType) == "network" {
				finalized[attr(t, e, types.AttributeKeyDate)] = ctx.BlockTime()
			}
		}
	}
	var hana uint64
	lc.run(t, at(t, "2026-10-31T23:00:02Z"), at(t, "2026-11-12T10:00:00Z"), time.Hour, func(ctx sdk.Context) {
		watch(ctx)
		if ctx.BlockTime().Equal(at(t, "2026-11-06T14:00:02Z")) {
			hana = lc.file(t, ctx, "2026-11-01")
		}
	})
	require.Equal(t, at(t, "2026-11-04T00:00:02Z"), approved["2026-10-31/1"])
	require.Equal(t, at(t, "2026-11-07T00:00:02Z"), finalized["2026-10-31"])
	for _, date := range dates(t, "2026-11-01", "2026-11-08") {
		require.Equal(t, types.StartOfDay(day(t, date)+4).Add(2*time.Second), approved[date+"/1"], date)
	}
	require.Equal(t, 0, lc.votesOn(t, "2026-10-31"), "Oct 31's votes are pruned at its finalization")
	require.Positive(t, pruningOf(t, lc.Fixture, "network", "2026-10-31").Votes.FinishedHeight)

	// State on Nov 12 at 10:00, before the ruling.
	ctx := lc.blockAtString(t, "2026-11-12T10:00:00Z")
	d1 := lc.dist(t, "2026-11-01")
	require.Equal(t, types.StatusApproved, d1.Status)
	requireTime(t, at(t, "2026-11-08T00:00:02Z"), d1.ChallengePeriodEndTime, "ended Nov 8")
	require.Equal(t, uint64(1), d1.OpenChallengeCount)
	for _, date := range dates(t, "2026-11-02", "2026-11-08") {
		require.Equal(t, types.StatusApproved, lc.dist(t, date).Status, date)
	}
	require.True(t, lc.dist(t, "2026-11-05").ChallengePeriodEndTime.Before(ctx.BlockTime()), "Nov 2–5: challenge periods ended")
	require.True(t, lc.dist(t, "2026-11-06").ChallengePeriodEndTime.After(ctx.BlockTime()), "Nov 6–8: still running")
	for _, date := range dates(t, "2026-11-09", "2026-11-11") {
		require.Equal(t, types.StatusVoting, lc.dist(t, date).Status, date)
	}
	require.Equal(t, day(t, "2026-10-31"), lc.state(t).LastFinalizedDay)
	before := lc.Bank.Balance(lc.challenger, "stake")

	lc.uphold(t, ctx, hana)
	var want []string
	for _, date := range dates(t, "2026-11-01", "2026-11-11") {
		d := lc.dist(t, date)
		require.Equal(t, types.StatusStale, d.Status, date)
		require.Equal(t, uint32(1), d.Round, date)
		want = append(want, "network/"+date+"/1")
	}
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-10-31").Status, "untouched")
	require.Equal(t, before.Add(stake(1000)), lc.Bank.Balance(lc.challenger, "stake"), "bond returned")
	ms := eventsOf(ctx, types.EventTypeDistributionsMarkedStale)
	require.Len(t, ms, 1)
	require.Equal(t, strings.Join(want, ","), attr(t, ms[0], types.AttributeKeyStaleDistributions))
	require.Equal(t, strconv.FormatUint(hana, 10), attr(t, ms[0], types.AttributeKeyChallengeID))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionReset), "nothing is reset")
	lc.roundTrip(t)

	// Stale dates refuse votes and are not tallied, approved or finalized.
	s, err := lc.Keeper.Snapshots.Get(ctx, day(t, "2026-11-09"))
	require.NoError(t, err)
	_, err = lc.ms.Vote(ctx, votetest.Seal(votetest.New(lc.voters[0].agent, "network", "2026-11-09", 1, 1, s.Height, "other",
		votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3))
	require.ErrorIs(t, err, types.ErrDistributionNotVoting)

	lc.run(t, at(t, "2026-11-12T11:00:02Z"), at(t, "2026-11-13T16:00:00Z"), time.Hour, func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeTallyRun) {
			require.NotEqual(t, "network", attr(t, e, types.AttributeKeyDistributionType), "no network tally while Nov 1 is stale")
		}
		if ctx.BlockTime().Equal(at(t, "2026-11-13T00:00:02Z")) {
			created := eventsOf(ctx, types.EventTypeDistributionCreated)
			require.Contains(t, eventDays(t, created), "network/2026-11-12")
			for _, e := range eventsOf(ctx, types.EventTypeDistributionOpened) {
				require.NotEqual(t, "network", attr(t, e, types.AttributeKeyDistributionType), "Nov 12 can't open while an earlier date is stale")
			}
		}
	})
	d12 := lc.dist(t, "2026-11-12")
	require.Equal(t, types.StatusWaiting, d12.Status)
	require.Equal(t, uint32(0), d12.Round)

	// Nov 13 16:00: eleven resets, each citing Hana's challenge.
	ctx = lc.tx(t, "2026-11-13T16:00:00Z")
	for _, date := range dates(t, "2026-11-01", "2026-11-11") {
		require.NoError(t, lc.reset(ctx, date), date)
		d := lc.dist(t, date)
		require.Equal(t, types.StatusWaiting, d.Status, date)
		require.Equal(t, uint32(1), d.Round, "round unchanged")
		require.Empty(t, d.SummaryRoot)
		require.Nil(t, d.ChallengePeriodEndTime)
		require.Nil(t, d.NextTallyTime)
		r := lc.round(t, date, 1)
		requireTime(t, at(t, "2026-11-13T16:00:00Z"), r.ResetTime)
	}
	// Round 1's root and tally stay in its record.
	r1 := lc.round(t, "2026-11-01", 1)
	require.NotEmpty(t, r1.ApprovedRoot)
	_, err = lc.Keeper.Tallies.Get(lc.Ctx, collections.Join3("network", day(t, "2026-11-01"), uint32(1)))
	require.NoError(t, err, "round 1's tally record is kept")
	resets := eventsOf(ctx, types.EventTypeDistributionReset)
	require.Len(t, resets, 11)
	require.Equal(t, "1", attr(t, resets[0], types.AttributeKeyRound))
	require.Equal(t, hex.EncodeToString(r1.ApprovedRoot), attr(t, resets[0], types.AttributeKeyRoot))
	require.Equal(t, "", attr(t, resets[10], types.AttributeKeyRoot), "Nov 11 was never approved")
	require.Equal(t, types.ChallengeUpheld, challengeOf(t, lc.Fixture, hana).Status, "a reset never changes a challenge")
	lc.roundTrip(t)

	// 16:00:05: Nov 1–11 reopen in round 2, and Nov 12 opens in round 1.
	ctx = lc.blockAtString(t, "2026-11-13T16:00:05Z")
	var opened []string
	for _, e := range eventsOf(ctx, types.EventTypeDistributionOpened) {
		if attr(t, e, types.AttributeKeyDistributionType) == "network" {
			opened = append(opened, attr(t, e, types.AttributeKeyDate)+"/"+attr(t, e, types.AttributeKeyRound))
		}
	}
	var wantOpened []string
	for _, date := range dates(t, "2026-11-01", "2026-11-11") {
		wantOpened = append(wantOpened, date+"/2")
	}
	require.Equal(t, append(wantOpened, "2026-11-12/1"), opened)
	requireTime(t, at(t, "2026-11-16T15:50:05Z"), lc.dist(t, "2026-11-01").NextTallyTime, "reopening + 71 h 50 min")
	lc.roundTrip(t)

	// Blocks at :00:02 and :50:05 until Nov 29 01:00. Ivan challenges Nov 1
	// (round 2) at Nov 19 06:00; it is reviewed and rejected at Nov 20
	// 22:00, which leaves the 6-hour minimum (D-52).
	var ivan uint64
	for h := at(t, "2026-11-13T16:00:00Z"); h.Before(at(t, "2026-11-29T01:00:00Z")); h = h.Add(time.Hour) {
		for _, when := range []time.Time{h.Add(2 * time.Second), h.Add(50*time.Minute + 5*time.Second)} {
			if !when.After(at(t, "2026-11-13T16:00:05Z")) {
				continue
			}
			ctx := lc.blockAt(t, when)
			watch(ctx)
			switch {
			case when.Equal(at(t, "2026-11-14T00:00:02Z")):
				require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-13").Status, "Nov 13 is created and opens at once")
			case when.Equal(at(t, "2026-11-19T06:00:02Z")):
				ivan = lc.file(t, ctx, "2026-11-01")
				require.Equal(t, uint32(2), challengeOf(t, lc.Fixture, ivan).Round)
			case when.Equal(at(t, "2026-11-19T15:50:05Z")):
				require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-01").Status, "not finalized: Ivan's challenge is open")
			case when.Equal(at(t, "2026-11-20T22:00:02Z")):
				_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: ivan})
				require.NoError(t, err)
				_, err = lc.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: lc.owner, ChallengeId: ivan,
					SlashFraction: dec("0"), ResolutionSummary: "the round 2 tree is correct"})
				require.NoError(t, err)
				requireTime(t, at(t, "2026-11-21T04:00:02Z"), lc.dist(t, "2026-11-01").ChallengePeriodEndTime)
			}
		}
	}
	for k, date := range dates(t, "2026-11-01", "2026-11-11") {
		require.Equal(t, at(t, "2026-11-16T15:50:05Z").Add(time.Duration(k)*12*time.Hour), approved[date+"/2"], date)
	}
	require.Equal(t, at(t, "2026-11-17T03:50:05Z"), approved["2026-11-02/2"])
	require.Equal(t, at(t, "2026-11-22T03:50:05Z"), approved["2026-11-12/1"])
	require.Equal(t, at(t, "2026-11-22T15:50:05Z"), approved["2026-11-13/1"])
	require.Equal(t, at(t, "2026-11-28T03:50:05Z"), approved["2026-11-24/1"])
	require.Equal(t, at(t, "2026-11-29T00:00:02Z"), approved["2026-11-25/1"], "calendar term; back on schedule")
	require.Equal(t, at(t, "2026-11-21T04:00:02Z"), finalized["2026-11-01"])
	require.Equal(t, at(t, "2026-11-21T16:00:02Z"), finalized["2026-11-02"])
	require.Equal(t, at(t, "2026-11-22T04:00:02Z"), finalized["2026-11-03"])
	require.Equal(t, types.ChallengeRejected, challengeOf(t, lc.Fixture, ivan).Status)
	// Round 2 votes replaced round 1's, and finalized dates' votes are gone.
	require.Equal(t, 0, lc.votesOn(t, "2026-11-01"))
	last := types.DateFromDay(lc.state(t).LastFinalizedDay)
	require.Positive(t, pruningOf(t, lc.Fixture, "network", last).Votes.FinishedHeight)

	require.Equal(t, 1, lc.votesOn(t, "2026-11-20"))
	lc.roundTrip(t)
}
