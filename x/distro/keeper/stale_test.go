package keeper_test

import (
	"strconv"
	"testing"
	"time"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"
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
	ms := eventsOf(ctx, types.EventTypeDistributionMarkedStale)
	require.Len(t, ms, len(want))
	for i, e := range ms {
		require.Equal(t, want[i], attr(t, e, types.AttributeKeyDistributionType)+"/"+attr(t, e, types.AttributeKeyDate)+"/"+attr(t, e, types.AttributeKeyRound))
		require.Equal(t, strconv.FormatUint(hana, 10), attr(t, e, types.AttributeKeyChallengeID))
	}
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionReset), "nothing is reset")
	lc.roundTrip(t)

	// Stale dates refuse votes and are not tallied, approved or finalized.
	s, err := lc.Keeper.Snapshots.Get(ctx, day(t, "2026-11-09"))
	require.NoError(t, err)
	_, err = lc.ms.Vote(ctx, votetest.Seal(votetest.New(lc.voters[0].agent, "network", "2026-11-09", 1, 1, s.Height, "other",
		votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3))
	require.ErrorIs(t, err, types.ErrDistributionNotVoting)

	lc.run(t, at(t, "2026-11-12T11:00:02Z"), at(t, "2026-11-13T16:00:00Z"), time.Hour, func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeDistributionTallied) {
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
	// Each event has the five fields only, whether the round was approved
	// (Nov 1) or never was (Nov 11); the round record keeps its approved
	// root. Its status is the stored one.
	for i, date := range dates(t, "2026-11-01", "2026-11-11") {
		requireAttrs(t, resets[i], [][2]string{{types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, date},
			{types.AttributeKeyRound, "1"}, {types.AttributeKeyStatus, lc.dist(t, date).Status.String()}, {types.AttributeKeySigner, lc.owner}})
	}
	require.Empty(t, lc.round(t, "2026-11-11", 1).ApprovedRoot, "Nov 11 was never approved")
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

// allDistributions is every stored distribution, in key order.
func allDistributions(t *testing.T, cf *challengeFixture) []types.Distribution {
	t.Helper()
	var all []types.Distribution
	require.NoError(t, cf.Keeper.Distributions.Walk(cf.Ctx, nil, func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		all = append(all, d)
		return false, nil
	}))
	return all
}

// setStatus sets a challengeFixture date's status by hand, with the fields
// that status carries: a WAITING or STALE date has no next_tally_time.
func setStatus(t *testing.T, cf *challengeFixture, date string, s types.DistributionStatus) {
	t.Helper()
	d := distributionOf(t, cf.Fixture, "network", date)
	d.Status = s
	if s != types.StatusVoting {
		d.NextTallyTime = nil
	}
	setDistribution(t, cf.Fixture, d)
}

// An uphold makes four checks on the challenged date and on every later
// date of its type, before anything changes: its status is WAITING, VOTING,
// APPROVED or STALE; its finalized_height is 0; its date is after the
// type's last_finalized_day; and it has no DistributionClaims record. Each
// fails the uphold with ErrRecordMismatch naming the date and what does not
// agree, on a later date that is VOTING, WAITING or already STALE, and when
// the challenged date is itself STALE; a status never set, or one this code
// does not know, fails the same way. A failed uphold moves no coin, writes
// nothing and emits nothing.
func TestUpholdChecksEveryLaterDate(t *testing.T) {
	faults := map[string]func(t *testing.T, cf *challengeFixture, date string) (key, what string){
		"finalized_height": func(t *testing.T, cf *challengeFixture, date string) (string, string) {
			d := distributionOf(t, cf.Fixture, "network", date)
			d.FinalizedHeight = 7
			setDistribution(t, cf.Fixture, d)
			return "network/" + date, "finalized_height"
		},
		"last_finalized_day": func(t *testing.T, cf *challengeFixture, date string) (string, string) {
			s, err := cf.Keeper.DistributionTypes.Get(cf.Ctx, "network")
			require.NoError(t, err)
			s.LastFinalizedDay = day(t, date)
			require.NoError(t, cf.Keeper.DistributionTypes.Set(cf.Ctx, "network", s))
			// The challenged date, earlier, is not after it either, and is
			// read first.
			return "network", "last_finalized_day"
		},
		"claims record": func(t *testing.T, cf *challengeFixture, date string) (string, string) {
			require.NoError(t, cf.Keeper.DistributionClaims.Set(cf.Ctx, collections.Join("network", day(t, date)),
				types.DistributionClaims{DistributionType: "network", Day: day(t, date), ClaimedRewardTotal: sdkmath.ZeroInt()}))
			return "network/" + date, "distribution_claims"
		},
	}
	statuses := map[string]types.DistributionStatus{
		"FINALIZED": types.StatusFinalized, "CLOSED": types.StatusClosed,
		"never set": types.DistributionStatus_DISTRIBUTION_STATUS_UNSPECIFIED, "unknown": types.DistributionStatus(99),
	}
	for name, s := range statuses {
		faults["status "+name] = func(t *testing.T, cf *challengeFixture, date string) (string, string) {
			setStatus(t, cf, date, s)
			return "network/" + date, "status"
		}
	}
	// where the fault goes: a later VOTING, WAITING or STALE date, or a
	// later date when the challenged one is already STALE.
	wheres := map[string]func(t *testing.T, cf *challengeFixture) (challenge uint64, date string){
		"later VOTING": func(t *testing.T, cf *challengeFixture) (uint64, string) {
			return 0, "2026-11-05"
		},
		"later WAITING": func(t *testing.T, cf *challengeFixture) (uint64, string) {
			setStatus(t, cf, "2026-11-06", types.StatusWaiting)
			return 0, "2026-11-06"
		},
		"later STALE": func(t *testing.T, cf *challengeFixture) (uint64, string) {
			setStatus(t, cf, "2026-11-07", types.StatusStale)
			return 0, "2026-11-07"
		},
		"challenged STALE": func(t *testing.T, cf *challengeFixture) (uint64, string) {
			ctx := cf.tx(t, "2026-11-10T00:20:00Z")
			first, second := cf.file(t, ctx, "2026-11-02"), cf.file(t, ctx, "2026-11-02")
			cf.review(t, ctx, first)
			cf.review(t, ctx, second)
			_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: first})
			require.NoError(t, err)
			require.Equal(t, types.StatusStale, statusOf(t, cf.Fixture, "network", "2026-11-02"))
			return second, "2026-11-05"
		},
	}
	for wname, where := range wheres {
		for fname, fault := range faults {
			t.Run(wname+", "+fname, func(t *testing.T) {
				cf := newChallengeFixture(t)
				id, date := where(t, cf)
				if id == 0 {
					ctx := cf.tx(t, "2026-11-10T00:20:00Z")
					id = cf.file(t, ctx, "2026-11-02")
					cf.review(t, ctx, id)
				}
				key, what := fault(t, cf, date)
				before, burned := balances(cf.Fixture)
				dists, c := allDistributions(t, cf), challengeOf(t, cf.Fixture, id)
				ctx := cf.tx(t, "2026-11-10T00:30:00Z")
				_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id})
				require.ErrorIs(t, err, types.ErrRecordMismatch)
				require.ErrorContains(t, err, key)
				require.ErrorContains(t, err, what)
				require.Equal(t, before, cf.Bank.Balances, "no coin moves")
				require.Equal(t, burned, cf.Bank.Burned)
				require.Equal(t, dists, allDistributions(t, cf), "nothing written")
				require.Equal(t, c, challengeOf(t, cf.Fixture, id))
				require.Empty(t, ctx.EventManager().Events())
			})
		}
	}
}

// An uphold makes every later VOTING or APPROVED date stale, one after a
// STALE date included, and leaves WAITING and STALE dates as they are, so
// that afterwards every later date is WAITING or STALE. It emits
// challenge_upheld, then distribution_marked_stale only for the dates it
// changed, in date order.
func TestUpholdMakesVotingAfterStaleStale(t *testing.T) {
	cf := newChallengeFixture(t)
	setStatus(t, cf, "2026-11-05", types.StatusStale)
	setStatus(t, cf, "2026-11-08", types.StatusWaiting)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	ctx = cf.tx(t, "2026-11-10T00:31:00Z")
	_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id})
	require.NoError(t, err)
	var marked []string
	for _, e := range eventsOf(ctx, types.EventTypeDistributionMarkedStale) {
		marked = append(marked, attr(t, e, types.AttributeKeyDate))
	}
	require.Equal(t, []string{"2026-11-02", "2026-11-03", "2026-11-04", "2026-11-06", "2026-11-07", "2026-11-09"}, marked,
		"Nov 6 and 7, VOTING after the STALE Nov 5, become stale; Nov 5 and the WAITING Nov 8 emit nothing")
	require.Len(t, eventsOf(ctx, types.EventTypeChallengeUpheld), 1)
	for _, date := range dates(t, "2026-11-02", "2026-11-09") {
		s := statusOf(t, cf.Fixture, "network", date)
		if date == "2026-11-08" {
			require.Equal(t, types.StatusWaiting, s, date)
			continue
		}
		require.Equal(t, types.StatusStale, s, date)
	}
	require.Equal(t, types.StatusApproved, statusOf(t, cf.Fixture, "network", "2026-11-01"), "the date before is untouched")
}

// An uphold on a date with two later VOTING dates emits three
// distribution_marked_stale, in date order, after challenge_upheld; with
// the date between them WAITING it emits two.
func TestUpholdEmitsOneStaleEventPerDate(t *testing.T) {
	for _, waiting := range []bool{false, true} {
		cf := newChallengeFixture(t)
		if waiting {
			setStatus(t, cf, "2026-11-08", types.StatusWaiting)
		}
		ctx := cf.tx(t, "2026-11-10T00:30:00Z")
		id := cf.file(t, ctx, "2026-11-07")
		cf.review(t, ctx, id)
		ctx = cf.tx(t, "2026-11-10T00:31:00Z")
		_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id})
		require.NoError(t, err)
		want := []string{"2026-11-07", "2026-11-08", "2026-11-09"}
		if waiting {
			want = []string{"2026-11-07", "2026-11-09"}
		}
		ms := eventsOf(ctx, types.EventTypeDistributionMarkedStale)
		require.Len(t, ms, len(want))
		for i, e := range ms {
			requireAttrs(t, e, [][2]string{
				{types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, want[i]}, {types.AttributeKeyRound, "1"},
				{types.AttributeKeyStatus, statusOf(t, cf.Fixture, "network", want[i]).String()},
				{types.AttributeKeyChallengeID, strconv.FormatUint(id, 10)},
			})
		}
		order := []string{types.EventTypeChallengeUpheld}
		for range want {
			order = append(order, types.EventTypeDistributionMarkedStale)
		}
		requireEventOrder(t, ctx, order...)
		requireNoRetiredEvents(t, ctx)
	}
}
