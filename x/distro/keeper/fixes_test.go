package keeper_test

import (
	"cosmossdk.io/collections"
	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// staleFromApproved is a live chain from Dec 1 run to Dec 8 10:00, with two
// challenges filed on Dec 3 (APPROVED) and the first upheld, so Dec 3 is
// STALE from APPROVED with its challenge period end kept. It returns the
// second challenge, OPEN.
func staleFromApproved(t *testing.T) (*liveChain, uint64) {
	t.Helper()
	lc := newLiveChain(t, "2026-12-01", 1)
	lc.run(t, at(t, "2026-12-01T23:00:02Z"), at(t, "2026-12-08T10:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-12-03").Status)
	ctx := lc.tx(t, "2026-12-08T10:00:00Z")
	first, second := lc.file(t, ctx, "2026-12-03"), lc.file(t, ctx, "2026-12-03")
	lc.uphold(t, ctx, first)
	d := lc.dist(t, "2026-12-03")
	require.Equal(t, types.StatusStale, d.Status)
	require.NotNil(t, d.ChallengePeriodEndTime, "the end is kept")
	return lc, second
}

// resetAndReopen resets Dec 3 to Dec 7, reopens them in the next block, and
// round-trips at each step.
func resetAndReopen(t *testing.T, lc *liveChain, when time.Time) {
	t.Helper()
	ctx := lc.tx(t, when.Format(time.RFC3339))
	for _, date := range dates(t, "2026-12-03", "2026-12-07") {
		require.NoError(t, lc.reset(ctx, date), date)
	}
	d := lc.dist(t, "2026-12-03")
	require.Nil(t, d.ChallengePeriodEndTime)
	lc.roundTrip(t)
	lc.blockAt(t, when.Add(5*time.Second))
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-12-03").Status)
	require.Equal(t, uint32(2), lc.dist(t, "2026-12-03").Round)
	lc.roundTrip(t)
}

// A rejection on a date STALE from APPROVED moves no time: the end it kept
// stays as it was and nothing else is stored, so no
// challenge_period_extended is emitted; the state is valid genesis, and a
// reset clears the end.
func TestRejectionOnStaleApprovedDate(t *testing.T) {
	lc, second := staleFromApproved(t)
	ctx := lc.tx(t, "2026-12-20T10:00:00Z")
	_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: second})
	require.NoError(t, err)
	before := lc.dist(t, "2026-12-03")
	require.NoError(t, lcReject(lc, ctx, second))
	d := lc.dist(t, "2026-12-03")
	require.Equal(t, types.StatusStale, d.Status)
	before.OpenChallengeCount--
	require.Equal(t, before, d, "only the open count changes")
	require.Empty(t, eventsOf(ctx, types.EventTypeChallengePeriodExtended))
	lc.roundTrip(t)
	resetAndReopen(t, lc, at(t, "2026-12-20T11:00:00Z"))
}

// A challenge filed in a later round: ChallengeSupporters names its type,
// date, round and id from the challenge, so its round is the round it was
// filed in, 2 here, and its supporters are its own.
func TestChallengeSupportersOfALaterRound(t *testing.T) {
	lc, second := staleFromApproved(t)
	ctx := lc.tx(t, "2026-12-20T10:00:00Z")
	_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: second})
	require.NoError(t, err)
	require.NoError(t, lcReject(lc, ctx, second))
	resetAndReopen(t, lc, at(t, "2026-12-20T11:00:00Z"))

	id := lc.file(t, lc.tx(t, "2026-12-20T11:00:10Z"), "2026-12-03")
	c, err := lc.Keeper.Challenges.Get(lc.Ctx, id)
	require.NoError(t, err)
	require.Equal(t, uint32(2), c.Round, "filed in the reopened round")
	res, err := queryServer(lc.Fixture).ChallengeSupporters(lc.Ctx, &types.QueryChallengeSupportersRequest{ChallengeId: id})
	require.NoError(t, err)
	require.Equal(t, "network", res.DistributionType)
	require.Equal(t, "2026-12-03", res.Date)
	require.Equal(t, uint32(2), res.Round)
	require.Equal(t, id, res.ChallengeId)
	require.Len(t, res.Supporters, 1, "the challenger, who supports their own challenge")
	require.Equal(t, lc.challenger, res.Supporters[0].Address)
}

// Audit item 1, under D-50 reworded: an extension an hour after the uphold
// fails with ErrChallengePeriodNotExtendable and changes nothing, since a
// reset would clear it; the other challenge is still ruled on, and the
// reset reopens the date.
func TestExtensionOnStaleApprovedDate(t *testing.T) {
	lc, second := staleFromApproved(t)
	before := lc.dist(t, "2026-12-03")
	ctx := lc.tx(t, "2026-12-08T11:00:00Z")
	var err error
	writes := storeOps(t, lc.Fixture, func() {
		_, err = lc.ms.ExtendChallengePeriod(ctx, &types.MsgExtendChallengePeriod{Signer: lc.owner, DistributionType: "network",
			Date: "2026-12-03", MinChallengePeriodRemaining: 30 * types.Day})
	})
	require.ErrorIs(t, err, types.ErrChallengePeriodNotExtendable)
	require.ErrorContains(t, err, "is STALE")
	require.Empty(t, writes)
	require.Equal(t, before, lc.dist(t, "2026-12-03"))
	// The other challenge must be ruled on before the reset.
	_, err = lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: second})
	require.NoError(t, err)
	require.NoError(t, lcReject(lc, ctx, second))
	resetAndReopen(t, lc, at(t, "2026-12-08T12:00:00Z"))
}

func lcReject(lc *liveChain, ctx sdk.Context, id uint64) error {
	_, err := lc.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: lc.owner, ChallengeId: id, SlashFraction: dec("0"), ResolutionSummary: "duplicate"})
	return err
}

// Audit item 2: a resume through a date before the first unfinalized one
// releases only finalized dates: the pause moves and no time moves. Through
// exactly the last finalized date works too.
func TestResumeToFinalizedDates(t *testing.T) {
	lc := newLiveChain(t, "2026-11-19", 1)
	lc.run(t, at(t, "2026-11-19T23:00:02Z"), at(t, "2026-12-10T01:00:00Z"), time.Hour, nil)
	lfd := lc.state(t).LastFinalizedDay
	require.GreaterOrEqual(t, lfd, day(t, "2026-12-03"))
	require.NoError(t, lc.pause(t, lc.owner, "2026-12-10T02:00:00Z", "2026-11-20"))
	unfinalized := func() []types.Distribution {
		var out []types.Distribution
		require.NoError(t, lc.Keeper.Distributions.Walk(lc.Ctx, collections.NewPrefixedPairRange[string, uint32]("network").StartInclusive(lfd+1),
			func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
				out = append(out, d)
				return false, nil
			}))
		return out
	}
	before := unfinalized()
	require.NoError(t, lc.resume(t, "2026-12-10T03:00:00Z", "2026-11-24", nil))
	require.Equal(t, day(t, "2026-11-25"), lc.state(t).Pause.FromDay)
	ev := eventsOf(lc.Ctx, types.EventTypeDistributionsResumed)
	require.Len(t, ev, 1)
	requireAttrs(t, ev[0], resumedAttrs("2026-11-24", false, lc.owner))
	require.Empty(t, eventsOf(lc.Ctx, types.EventTypeChallengePeriodExtended))
	require.Equal(t, before, unfinalized(), "no time moved")

	require.NoError(t, lc.resume(t, "2026-12-10T04:00:00Z", types.DateFromDay(lfd), nil))
	require.Equal(t, lfd+1, lc.state(t).Pause.FromDay)
	require.Empty(t, eventsOf(lc.Ctx, types.EventTypeChallengePeriodExtended))
	require.Equal(t, before, unfinalized(), "no time moved")
	lc.roundTrip(t)
}

// Audit item 4: an operator's first vote in a reopened round is a new
// record of that round, and leaves its vote of the ended round in place; a
// second vote in the same round replaces the first of that round only.
// EventVoteRecorded does not say whether a vote replaced another: the stored votes
// do.
func TestVoteAfterResetKeepsEndedRound(t *testing.T) {
	lc := staleDec2To5(t)
	ctx := lc.tx(t, "2026-12-07T10:00:00Z")
	require.NoError(t, lc.reset(ctx, "2026-12-02"))
	v := lc.voters[0]
	round1, err := lc.Keeper.Votes.Get(ctx, collections.Join4("network", day(t, "2026-12-02"), uint32(1), v.operator))
	require.NoError(t, err)
	ctx = lc.blockAtString(t, "2026-12-07T10:00:05Z") // reopens and votes
	var found bool
	for _, e := range eventsOf(ctx, types.EventTypeVoteRecorded) {
		if attr(t, e, types.AttributeKeyDate) == "2026-12-02" {
			found = true
			require.Equal(t, "2", attr(t, e, types.AttributeKeyRound))
		}
	}
	require.True(t, found)
	s, err := lc.Keeper.Snapshots.Get(ctx, day(t, "2026-12-02"))
	require.NoError(t, err)
	first := votetest.Seal(votetest.New(v.agent, "network", "2026-12-02", 2, 1, s.Height, "root/2026-12-02",
		votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3)
	round2Key := collections.Join4("network", day(t, "2026-12-02"), uint32(2), v.operator)
	got, err := lc.Keeper.Votes.Get(ctx, round2Key)
	require.NoError(t, err)
	require.Equal(t, first.Root, got.Root)
	kept, err := lc.Keeper.Votes.Get(ctx, collections.Join4("network", day(t, "2026-12-02"), uint32(1), v.operator))
	require.NoError(t, err)
	require.Equal(t, round1, kept, "the ended round's vote stays as it was")

	changed := votetest.Seal(votetest.New(v.agent, "network", "2026-12-02", 2, 1, s.Height, "changed",
		votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3)
	ctx = lc.tx(t, "2026-12-07T10:10:00Z")
	_, err = lc.ms.Vote(ctx, changed)
	require.NoError(t, err)
	ev := eventsOf(ctx, types.EventTypeVoteRecorded)
	require.Len(t, ev, 1)
	requireAttrs(t, ev[0], voteEventAttrs("2026-12-02", 2, v.operator, v.agent, changed.Root))
	got, err = lc.Keeper.Votes.Get(ctx, round2Key)
	require.NoError(t, err)
	require.Equal(t, changed.Root, got.Root, "the second vote replaces the first of round 2")
	kept, err = lc.Keeper.Votes.Get(ctx, collections.Join4("network", day(t, "2026-12-02"), uint32(1), v.operator))
	require.NoError(t, err)
	require.Equal(t, round1, kept)
}

// Audit item 7a: a round-1 vote left on a date reopened in round 2, with
// nobody voting again, does not count: the date stays VOTING through its
// tallies, and the state round-trips.
func TestEndedRoundVoteDoesNotCount(t *testing.T) {
	lc := staleDec2To5(t)
	ctx := lc.tx(t, "2026-12-07T10:00:00Z")
	require.NoError(t, lc.reset(ctx, "2026-12-02"))
	lc.noVotes = true
	lc.blockAtString(t, "2026-12-07T10:00:05Z")
	require.Equal(t, 1, lc.votesOn(t, "2026-12-02"), "the round-1 vote is kept")
	tallied := 0
	lc.run(t, at(t, "2026-12-07T11:00:02Z"), at(t, "2026-12-12T00:00:00Z"), time.Hour, func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeDistributionTallied) {
			if attr(t, e, types.AttributeKeyDistributionType) == "network" && attr(t, e, types.AttributeKeyDate) == "2026-12-02" {
				tallied++
				require.Equal(t, "false", attr(t, e, types.AttributeKeyApproved))
				require.Empty(t, rootTalliesOf(t, ctx, lc.Fixture, "network", "2026-12-02", lc.dist(t, "2026-12-02").Round), "no vote counted")
			}
		}
	})
	require.Positive(t, tallied)
	d := lc.dist(t, "2026-12-02")
	require.Equal(t, types.StatusVoting, d.Status)
	require.Equal(t, uint32(2), d.Round)
	lc.roundTrip(t)
}

// Audit item 7b: resets sent while the type is paused. The dates return to
// WAITING, reopen while paused and are not tallied; a resume with 12 hours
// holds them, and they then approve at the usual 12-hour spacing.
func TestResetsWhilePaused(t *testing.T) {
	lc := staleDec2To5(t)
	require.NoError(t, lc.pause(t, lc.owner, "2026-12-07T09:30:00Z", "2026-12-02"))
	ctx := lc.tx(t, "2026-12-07T10:00:00Z")
	for _, date := range dates(t, "2026-12-02", "2026-12-05") {
		require.NoError(t, lc.reset(ctx, date))
		require.Equal(t, types.StatusWaiting, lc.dist(t, date).Status)
	}
	lc.roundTrip(t)
	lc.blockAtString(t, "2026-12-07T10:00:05Z")
	require.Equal(t, []string{"voting/2", "voting/2", "voting/2", "voting/2", "voting/1"},
		statusRounds(t, lc, dates(t, "2026-12-02", "2026-12-06")), "reopened while paused")
	lc.run(t, at(t, "2026-12-07T11:00:02Z"), at(t, "2026-12-11T10:00:00Z"), time.Hour, func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeDistributionTallied) {
			require.NotEqual(t, "network", attr(t, e, types.AttributeKeyDistributionType), "paused: not tallied")
		}
	})
	require.True(t, lc.dist(t, "2026-12-02").NextTallyTime.Before(at(t, "2026-12-11T10:00:00Z")), "due, but paused")
	lc.roundTrip(t)
	require.NoError(t, lc.resume(t, "2026-12-11T10:00:00Z", "", dur(12*time.Hour)))
	requireTime(t, at(t, "2026-12-11T22:00:00Z"), lc.dist(t, "2026-12-02").NextTallyTime)
	lc.roundTrip(t)
	approved := map[string]time.Time{}
	lc.run(t, at(t, "2026-12-11T11:00:02Z"), at(t, "2026-12-14T00:00:00Z"), time.Hour, func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeDistributionApproved) {
			if attr(t, e, types.AttributeKeyDistributionType) == "network" {
				approved[attr(t, e, types.AttributeKeyDate)] = ctx.BlockTime()
			}
		}
	})
	require.Equal(t, at(t, "2026-12-11T22:00:02Z"), approved["2026-12-02"])
	require.Equal(t, at(t, "2026-12-12T10:00:02Z"), approved["2026-12-03"])
	require.Equal(t, at(t, "2026-12-12T22:00:02Z"), approved["2026-12-04"])
	require.Equal(t, at(t, "2026-12-13T10:00:02Z"), approved["2026-12-05"])
	lc.roundTrip(t)
}

// A resume holds only the dates it releases, and never shortens a time: a
// partial resume leaves its new pause date's time as it is, an APPROVED
// date whose end is past the hold keeps its end (and gets no extension
// event), and an extension event gives the date's new end. The event names
// the last date released.
func TestResumeHoldsOnlyReleasedDatesAndNeverShortens(t *testing.T) {
	lc := newLiveChain(t, "2026-11-19", 1)
	lc.run(t, at(t, "2026-11-19T23:00:02Z"), at(t, "2026-11-22T01:00:00Z"), time.Hour, nil)
	early := ""
	for _, date := range dates(t, "2026-11-20", "2026-11-21") {
		if early == "" && lc.dist(t, date).Status == types.StatusVoting {
			early = date
		}
	}
	require.NotEmpty(t, early)
	lc.run(t, at(t, "2026-11-22T02:00:02Z"), at(t, "2026-11-26T01:00:00Z"), time.Hour, nil)
	var approved, voting []string
	for _, date := range dates(t, "2026-11-19", "2026-11-25") {
		switch lc.dist(t, date).Status {
		case types.StatusApproved:
			approved = append(approved, date)
		case types.StatusVoting:
			voting = append(voting, date)
		}
	}
	require.GreaterOrEqual(t, len(approved), 2, "%v", approved)
	require.GreaterOrEqual(t, len(voting), 1)
	require.Contains(t, approved, early)
	late, held := approved[len(approved)-1], voting[0]
	require.NotEqual(t, early, late)
	require.NoError(t, lc.pause(t, lc.owner, "2026-11-26T01:00:00Z", ""))
	ctx := lc.tx(t, "2026-11-26T01:10:00Z")
	for _, x := range []struct {
		date string
		min  time.Duration
	}{{late, 30 * types.Day}} {
		_, err := lc.ms.ExtendChallengePeriod(ctx, &types.MsgExtendChallengePeriod{Signer: lc.owner, DistributionType: "network",
			Date: x.date, MinChallengePeriodRemaining: x.min})
		require.NoError(t, err)
	}
	lateEnd, heldTally := lc.dist(t, late).ChallengePeriodEndTime, lc.dist(t, held).NextTallyTime
	requireTime(t, at(t, "2026-12-26T01:10:00Z"), lateEnd)

	// m = 02:00 + 29 days: before late's end, after early's and held's.
	// The resume releases every date before held, which stays paused.
	require.NoError(t, lc.resume(t, "2026-11-26T02:00:00Z", types.DateFromDay(day(t, held)-1), dur(29*types.Day)))
	m := at(t, "2026-12-25T02:00:00Z")
	requireTime(t, m, lc.dist(t, early).ChallengePeriodEndTime)
	requireTime(t, lateEnd, lc.dist(t, late).ChallengePeriodEndTime, "never shortened")
	requireTime(t, heldTally, lc.dist(t, held).NextTallyTime, "still paused: not held")
	require.True(t, heldTally.Before(m))
	require.Equal(t, day(t, held), lc.state(t).Pause.FromDay)
	ev := eventsOf(lc.Ctx, types.EventTypeDistributionsResumed)
	require.Len(t, ev, 1)
	requireAttrs(t, ev[0], resumedAttrs(types.DateFromDay(day(t, held)-1), false, lc.owner))
	var extended []string
	for _, e := range eventsOf(lc.Ctx, types.EventTypeChallengePeriodExtended) {
		extended = append(extended, attr(t, e, types.AttributeKeyDate))
		if attr(t, e, types.AttributeKeyDate) == early {
			requireAttrs(t, e, [][2]string{
				{types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, early}, {types.AttributeKeyRound, "1"},
				{types.AttributeKeyCause, types.CauseResume}, {types.AttributeKeyChallengeID, ""}, {types.AttributeKeySigner, lc.owner},
				{types.AttributeKeyChallengePeriodEnd, m.UTC().Format(time.RFC3339Nano)},
			})
		}
	}
	require.Contains(t, extended, early)
	require.NotContains(t, extended, late)
	lc.roundTrip(t)
}

// A resume may ask for exactly extensions.resume.max for both times.
func TestResumeAtMax(t *testing.T) {
	lc := newLiveChain(t, "2026-11-19", 1)
	lc.run(t, at(t, "2026-11-19T23:00:02Z"), at(t, "2026-11-23T01:00:00Z"), time.Hour, nil)
	require.NoError(t, lc.pause(t, lc.owner, "2026-11-23T01:00:00Z", ""))
	require.NoError(t, lc.resume(t, "2026-11-23T02:00:00Z", "", dur(lc.Config.Extensions.Resume.Max)))
	lc.roundTrip(t)
}

// A reset needs distribution.reset: distribution.resume is not enough. A
// current round record that does not match its key refuses it.
func TestResetGrantAndRoundRecordKey(t *testing.T) {
	lc := staleDec2To5(t)
	other := sample.AccAddress()
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, other, []accesstypes.ActionScopes{
		{Action: types.ActionDistributionResume}}))
	ctx := lc.tx(t, "2026-12-07T10:00:00Z")
	_, err := lc.ms.ResetDistribution(ctx, &types.MsgResetDistribution{Signer: other, DistributionType: "network", Date: "2026-12-04"})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	key := collections.Join3("network", day(t, "2026-12-04"), uint32(1))
	r, err := lc.Keeper.DistributionRounds.Get(ctx, key)
	require.NoError(t, err)
	r.Day++
	require.NoError(t, lc.Keeper.DistributionRounds.Set(ctx, key, r))
	err = lc.reset(ctx, "2026-12-04")
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.ErrorContains(t, err, "day")
}

// A date reset and approved again with a different root: the state
// round-trips, though round 1's candidate root no longer matches the date; an
// uphold in round 2 names the round in its distribution_marked_stale.
func TestReapprovalWithAnotherRoot(t *testing.T) {
	lc := staleDec2To5(t)
	lc.rootSuffix = "/r2"
	ctx := lc.tx(t, "2026-12-07T10:00:00Z")
	for _, date := range dates(t, "2026-12-02", "2026-12-05") {
		require.NoError(t, lc.reset(ctx, date))
	}
	lc.run(t, at(t, "2026-12-07T10:00:05Z"), at(t, "2026-12-13T00:00:00Z"), time.Hour, nil)
	d := lc.dist(t, "2026-12-02")
	require.Equal(t, types.StatusApproved, d.Status)
	require.Equal(t, uint32(2), d.Round)
	require.NotEqual(t, lc.round(t, "2026-12-02", 1).ApprovedRoot, lc.round(t, "2026-12-02", 2).ApprovedRoot)
	lc.roundTrip(t)

	ctx = lc.tx(t, "2026-12-13T01:00:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-12-02"))
	ev := eventsOf(ctx, types.EventTypeDistributionMarkedStale)
	require.NotEmpty(t, ev)
	require.Equal(t, "2026-12-02", attr(t, ev[0], types.AttributeKeyDate))
	require.Equal(t, "2", attr(t, ev[0], types.AttributeKeyRound), "the round it is in")
	lc.roundTrip(t)
}

// Genesis: a date STALE from APPROVED keeps its approval in its round
// record only: its root, halves and summary were cleared by the uphold, and
// one carrying them is refused. An approved or finalized date's summary
// must be its candidate root's.
func TestGenesisStaleFromApproved(t *testing.T) {
	lc, _ := staleFromApproved(t)
	base := lc.roundTrip(t)
	defs := lc.Keeper.TypeDefinitions()
	find := func(gs *types.GenesisState, date string) *types.Distribution {
		for i := range gs.Distributions {
			if gs.Distributions[i].DistributionType == "network" && gs.Distributions[i].Day == day(t, date) {
				return &gs.Distributions[i]
			}
		}
		t.Fatalf("no network %s", date)
		return nil
	}
	require.Equal(t, types.StatusStale, find(base, "2026-12-04").Status)
	require.Empty(t, find(base, "2026-12-04").SummaryRoot, "stale from APPROVED: cleared")
	require.Nil(t, find(base, "2026-12-04").Summary)
	require.NotNil(t, find(base, "2026-12-04").ChallengePeriodEndTime, "its challenge period stays")

	gs := cloneGenesis(t, lc.Fixture, base)
	find(gs, "2026-12-04").SummaryRoot = find(gs, "2026-12-02").SummaryRoot
	require.ErrorContains(t, gs.ValidateWithTypes(defs), "carries approval fields")

	gs = cloneGenesis(t, lc.Fixture, base)
	require.NotNil(t, find(gs, "2026-12-02").Summary, "approved or later")
	find(gs, "2026-12-02").Summary.RewardTotal = find(gs, "2026-12-02").Summary.RewardTotal.AddRaw(1)
	require.ErrorContains(t, gs.ValidateWithTypes(defs), "does not match its approved root (summary)")

}

// Pruning's per-block cap is shared by the types: what one type deletes
// the next cannot.
func TestPruneCapAcrossTypes(t *testing.T) {
	lc := newLiveChain(t, "2026-11-19", 1)
	lc.setConfig(func(c *types.Config) { c.Pruning.Votes, c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = true, 1, 3 })
	lc.Ctx = lc.Ctx.WithBlockHeight(7)
	d := day(t, "2026-11-20")
	states := []types.DistributionType{
		{Id: "a", LastFinalizedDay: d},
		{Id: "b", LastFinalizedDay: d},
	}
	put := func(typ string, n int) {
		for i := 0; i < n; i++ {
			op := sample.AccAddress()
			require.NoError(t, lc.Keeper.Votes.Set(lc.Ctx, collections.Join4(typ, d, uint32(1), op),
				types.Vote{DistributionType: typ, Day: d, Operator: op, Round: 1}))
		}
	}
	put("a", 2)
	put("b", 3)
	require.NoError(t, keeper.PruneForTest(lc.Ctx, lc.Keeper, states))
	left := map[string]int{}
	require.NoError(t, lc.Keeper.Votes.Walk(lc.Ctx, nil, func(k collections.Quad[string, uint32, uint32, string], _ types.Vote) (bool, error) {
		left[k.K1()]++
		return false, nil
	}))
	require.Equal(t, map[string]int{"b": 2}, left)
	a, err := lc.Keeper.DistributionPruning.Get(lc.Ctx, collections.Join("a", d))
	require.NoError(t, err)
	require.Equal(t, &types.PruningProgress{StartedHeight: 7, FinishedHeight: 7}, a.Votes, "a has none left")
	b, err := lc.Keeper.DistributionPruning.Get(lc.Ctx, collections.Join("b", d))
	require.NoError(t, err)
	require.Equal(t, &types.PruningProgress{StartedHeight: 7}, b.Votes, "b has two left")
	require.Nil(t, b.VoteCounters)
}
