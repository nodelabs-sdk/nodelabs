package keeper_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// staleDec2To5 is a live chain from Dec 1 where a challenge on Dec 2,
// upheld at Dec 6 10:00, made Dec 2 (approved) and Dec 3–5 (voting) stale,
// and the block at Dec 7 00:00:02 created Dec 6 in waiting.
func staleDec2To5(t *testing.T) *liveChain {
	t.Helper()
	lc := newLiveChain(t, "2026-12-01", 1)
	lc.run(t, at(t, "2026-12-01T23:00:02Z"), at(t, "2026-12-06T10:00:00Z"), time.Hour, nil)
	ctx := lc.blockAtString(t, "2026-12-06T10:00:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-12-02"))
	lc.run(t, at(t, "2026-12-06T11:00:02Z"), at(t, "2026-12-07T01:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-12-01").Status)
	return lc
}

// statusRounds describes each date as status/round, status short.
func statusRounds(t *testing.T, lc *liveChain, ds []string) []string {
	t.Helper()
	var out []string
	for _, date := range ds {
		d := lc.dist(t, date)
		out = append(out, strings.ToLower(strings.TrimPrefix(d.Status.String(), "DISTRIBUTION_STATUS_"))+"/"+itoa(d.Round))
	}
	return out
}

func itoa(n uint32) string { return math.NewInt(int64(n)).String() }

// "Stale dates reset out of order": Dec 2–5 stale and Dec 6 waiting; the
// resets of Dec 4, Dec 2, Dec 3 and Dec 5, each followed by a block, give the
// scenario's table, and the end state is the in-order one's.
func TestScenarioStaleDatesResetOutOfOrder(t *testing.T) {
	ds := dates(t, "2026-12-02", "2026-12-06")
	outOfOrder := func(order []string) ([][]string, *liveChain) {
		lc := staleDec2To5(t)
		steps := [][]string{statusRounds(t, lc, ds)}
		now := at(t, "2026-12-07T10:00:00Z")
		for _, date := range order {
			ctx := lc.tx(t, now.Format(time.RFC3339))
			require.NoError(t, lc.reset(ctx, date))
			lc.blockAt(t, now.Add(5*time.Second))
			steps = append(steps, statusRounds(t, lc, ds))
			lc.roundTrip(t)
			now = now.Add(time.Hour)
		}
		return steps, lc
	}
	steps, lc := outOfOrder([]string{"2026-12-04", "2026-12-02", "2026-12-03", "2026-12-05"})
	require.Equal(t, [][]string{
		{"stale/1", "stale/1", "stale/1", "stale/1", "waiting/0"},
		{"stale/1", "stale/1", "waiting/1", "stale/1", "waiting/0"},
		{"voting/2", "stale/1", "waiting/1", "stale/1", "waiting/0"},
		{"voting/2", "voting/2", "voting/2", "stale/1", "waiting/0"},
		{"voting/2", "voting/2", "voting/2", "voting/2", "voting/1"},
	}, steps)
	// Each reopened date gets a full voting period from its reopening.
	requireTime(t, at(t, "2026-12-07T11:00:05Z").Add(72*time.Hour-10*time.Minute), lc.dist(t, "2026-12-02").NextTallyTime)

	inOrder, _ := outOfOrder([]string{"2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05"})
	require.Equal(t, steps[len(steps)-1], inOrder[len(inOrder)-1], "the end state is the same in any order")
}

// A reset is refused on a date that is not STALE (WAITING, VOTING,
// APPROVED: ErrNotStale; FINALIZED: ErrDistributionFinalized), with a
// challenge OPEN or UNDER_REVIEW on it (ErrChallengesOpen), with a claims
// record (set by hand: ErrRecordMismatch), without the grant, and on a
// round record already reset. A refused reset changes nothing.
func TestResetRefusals(t *testing.T) {
	lc := newLiveChain(t, "2026-12-01", 1)
	lc.run(t, at(t, "2026-12-01T23:00:02Z"), at(t, "2026-12-08T10:00:00Z"), time.Hour, nil)
	// Dec 1 finalized Dec 8 00:00:02, Dec 2–3 approved, Dec 4–6 voting.
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-12-01").Status)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-12-03").Status)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-12-05").Status)
	ctx := lc.tx(t, "2026-12-08T10:00:00Z")
	for date, want := range map[string]error{
		"2026-12-01": types.ErrDistributionFinalized,
		"2026-12-03": types.ErrNotStale,
		"2026-12-05": types.ErrNotStale,
		"2026-12-30": types.ErrDistributionNotFound,
	} {
		require.ErrorIs(t, lc.reset(ctx, date), want, date)
	}

	// Two challenges on Dec 3 and one on Dec 5; the first is upheld.
	first, second, later := lc.file(t, ctx, "2026-12-03"), lc.file(t, ctx, "2026-12-03"), lc.file(t, ctx, "2026-12-05")
	lc.uphold(t, ctx, first)
	for _, date := range dates(t, "2026-12-03", "2026-12-07") {
		require.Equal(t, types.StatusStale, lc.dist(t, date).Status, date)
	}
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-12-02").Status)
	require.Equal(t, uint64(1), lc.dist(t, "2026-12-03").OpenChallengeCount, "the other challenge stays open")
	require.Equal(t, uint64(1), lc.dist(t, "2026-12-05").OpenChallengeCount)
	lc.roundTrip(t)

	require.ErrorIs(t, lc.reset(ctx, "2026-12-03"), types.ErrChallengesOpen, "OPEN")
	_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: second})
	require.NoError(t, err)
	require.ErrorIs(t, lc.reset(ctx, "2026-12-03"), types.ErrChallengesOpen, "UNDER_REVIEW")
	_, err = lc.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: lc.owner, ChallengeId: second, SlashFraction: dec("0"), ResolutionSummary: "duplicate"})
	require.NoError(t, err)
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-12-03").Status, "a rejection on a stale date leaves it stale")
	require.ErrorIs(t, lc.reset(ctx, "2026-12-05"), types.ErrChallengesOpen)
	require.Equal(t, types.ChallengeOpen, challengeOf(t, lc.Fixture, later).Status)

	// A claims record, set by hand: only finalizing creates one, so a stale
	// date with one is a record fault (D-222).
	{
		cctx, _ := ctx.CacheContext()
		require.NoError(t, lc.Keeper.DistributionClaims.Set(cctx, collections.Join("network", day(t, "2026-12-04")),
			types.NewDistributionClaims("network", day(t, "2026-12-04"))))
		_, err := lc.ms.ResetDistribution(cctx, &types.MsgResetDistribution{Signer: lc.owner, DistributionType: "network", Date: "2026-12-04"})
		require.ErrorIs(t, err, types.ErrRecordMismatch)
		require.ErrorContains(t, err, "distribution_claims")
	}

	stranger := sample.AccAddress()
	_, err = lc.ms.ResetDistribution(ctx, &types.MsgResetDistribution{Signer: stranger, DistributionType: "network", Date: "2026-12-04"})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = lc.ms.ResetDistribution(ctx, &types.MsgResetDistribution{Signer: lc.owner, DistributionType: "nope", Date: "2026-12-04"})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)
	{
		cctx, _ := ctx.CacheContext()
		r := lc.round(t, "2026-12-04", 1)
		r.ResetHeight, r.ResetTime = 5, types.TimeRef(ctx.BlockTime())
		require.NoError(t, lc.Keeper.DistributionRounds.Set(cctx, collections.Join3("network", day(t, "2026-12-04"), uint32(1)), r))
		_, err := lc.ms.ResetDistribution(cctx, &types.MsgResetDistribution{Signer: lc.owner, DistributionType: "network", Date: "2026-12-04"})
		require.ErrorIs(t, err, types.ErrRecordMismatch)
	}
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionReset), "nothing was reset")
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-12-04").Status)

	// Once the open challenge on Dec 5 is ruled on, every date resets.
	_, err = lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: later})
	require.NoError(t, err)
	_, err = lc.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: lc.owner, ChallengeId: later, ResolutionSummary: "moot"})
	require.NoError(t, err)
	for _, date := range dates(t, "2026-12-03", "2026-12-07") {
		require.NoError(t, lc.reset(ctx, date), date)
	}
	require.ErrorIs(t, lc.reset(ctx, "2026-12-03"), types.ErrNotStale, "already WAITING")
	lc.roundTrip(t)
	lc.blockAtString(t, "2026-12-08T10:00:05Z")
	for _, date := range dates(t, "2026-12-03", "2026-12-07") {
		d := lc.dist(t, date)
		require.Equal(t, types.StatusVoting, d.Status, date)
		require.Equal(t, uint32(2), d.Round, date)
	}
	lc.roundTrip(t)
}

// A reset writes only reset_height and reset_time on the round's record;
// its event names the type, date, ended round and signer, with no root and
// no reason.
// The reset round's tally record and root tallies stay, and stay after the
// next round is approved; genesis with the approved and the reset round
// exports and imports unchanged.
func TestResetKeepsTheRoundsTally(t *testing.T) {
	lc := staleDec2To5(t)
	before := lc.round(t, "2026-12-02", 1)
	require.NotEmpty(t, before.ApprovedRoot)
	key := collections.Join3("network", day(t, "2026-12-02"), uint32(1))
	rec, err := lc.Keeper.Tallies.Get(lc.Ctx, key)
	require.NoError(t, err)
	rootKey := collections.Join4("network", day(t, "2026-12-02"), uint32(1), before.ApprovedRoot)
	rt, err := lc.Keeper.RootTallies.Get(lc.Ctx, rootKey)
	require.NoError(t, err)

	ctx := lc.tx(t, "2026-12-07T10:00:00Z")
	require.NoError(t, lc.reset(ctx, "2026-12-02"))
	after := lc.round(t, "2026-12-02", 1)
	want := before
	want.ResetHeight, want.ResetTime = ctx.BlockHeight(), types.TimeRef(ctx.BlockTime())
	require.Equal(t, want, after, "only reset_height and reset_time change")
	ev := eventsOf(ctx, types.EventTypeDistributionReset)
	require.Len(t, ev, 1)
	requireAttrs(t, ev[0], [][2]string{{types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, "2026-12-02"},
		{types.AttributeKeyRound, "1"}, {types.AttributeKeyStatus, lc.dist(t, "2026-12-02").Status.String()}, {types.AttributeKeySigner, lc.owner}})
	require.Equal(t, types.StatusWaiting, lc.dist(t, "2026-12-02").Status)
	require.NotEmpty(t, after.ApprovedRoot, "the round record keeps its approved root")
	lc.roundTrip(t)

	// Round 2 opens, is voted on and approved; round 1's tally stays.
	lc.run(t, at(t, "2026-12-07T11:00:02Z"), at(t, "2026-12-11T12:00:00Z"), time.Hour, nil)
	d := lc.dist(t, "2026-12-02")
	require.Equal(t, uint32(2), d.Round)
	require.NotEmpty(t, lc.round(t, "2026-12-02", 2).ApprovedRoot, "round 2 is approved")
	gotRec, err := lc.Keeper.Tallies.Get(lc.Ctx, key)
	require.NoError(t, err)
	require.Equal(t, rec, gotRec)
	gotRT, err := lc.Keeper.RootTallies.Get(lc.Ctx, rootKey)
	require.NoError(t, err)
	require.Equal(t, rt, gotRT)
	require.Equal(t, after, lc.round(t, "2026-12-02", 1))
	lc.roundTrip(t)
}

// An uphold on a date with other unresolved challenges, on a type with 30
// or 365 later dates, all VOTING: every later date goes STALE, the other
// challenges and their counts stay, and the state is valid genesis that
// round-trips. The uphold's reads grow with the dates it makes stale: one
// iteration step per date, and its gas is logged (run with -v).
func TestUpholdAtScale(t *testing.T) {
	type cost struct {
		gas     uint64
		reads   readCount
		entries int
	}
	measure := func(n int) cost {
		lc := newLiveChain(t, "2026-10-01", 0)
		lc.noVotes = true
		start := day(t, "2026-10-01")
		now := types.StartOfDay(start + uint32(n)).Add(time.Hour)
		lc.blockAt(t, now)
		require.Equal(t, types.StatusVoting, lc.dist(t, types.DateFromDay(start+uint32(n)-1)).Status)
		ctx := lc.tx(t, now.Add(time.Minute).Format(time.RFC3339))
		first := types.DateFromDay(start)
		a, b, c := lc.file(t, ctx, first), lc.file(t, ctx, first), lc.file(t, ctx, types.DateFromDay(start+5))
		_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: b})
		require.NoError(t, err)
		_, err = lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: a})
		require.NoError(t, err)

		ctx = lc.tx(t, now.Add(2*time.Minute).Format(time.RFC3339))
		gctx := ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		var res cost
		res.reads = storeReads(t, lc.Fixture, func() {
			_, err = lc.ms.UpholdChallenge(gctx, &types.MsgUpholdChallenge{Signer: lc.owner, ChallengeId: a, ResolutionSummary: "found"})
		})
		require.NoError(t, err)
		res.gas = gctx.GasMeter().GasConsumed()
		res.entries = len(eventsOf(gctx, types.EventTypeDistributionMarkedStale))
		require.Equal(t, n, res.entries)
		for d := start; d < start+uint32(n); d++ {
			dist := lc.dist(t, types.DateFromDay(d))
			require.Equal(t, types.StatusStale, dist.Status)
			require.False(t, dist.FinalizationBlocked)
		}
		require.Equal(t, uint64(1), lc.dist(t, first).OpenChallengeCount, "challenge b, under review")
		require.Equal(t, uint64(1), lc.dist(t, types.DateFromDay(start+5)).OpenChallengeCount, "challenge c, open")
		require.Equal(t, types.ChallengeUnderReview, challengeOf(t, lc.Fixture, b).Status)
		require.Equal(t, types.ChallengeOpen, challengeOf(t, lc.Fixture, c).Status)
		lc.roundTrip(t)
		// The staking type is untouched.
		require.Equal(t, types.StatusVoting, distributionOf(t, lc.Fixture, "staking", first).Status)
		return res
	}
	small, large := measure(30), measure(365)
	t.Logf("uphold at  30 dates: gas %d, %s", small.gas, small.reads)
	t.Logf("uphold at 365 dates: gas %d, %s", large.gas, large.reads)
	require.Equal(t, 30, small.reads.DistributionsIterated)
	require.Equal(t, 365, large.reads.DistributionsIterated)
}

// A ruling on a challenge whose date is not VOTING, APPROVED or STALE (a
// state fault: an unresolved challenge holds back finalization and reset)
// fails with ErrRecordMismatch before any coin moves.
func TestRulingRefusedOnUnchallengeableDate(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	d := distributionOf(t, cf.Fixture, "network", "2026-11-02")
	d.Status = types.StatusFinalized
	setDistribution(t, cf.Fixture, d)
	held := cf.Bank.BondBalance()
	_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "found"})
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.Equal(t, held, cf.Bank.BondBalance(), "no coin moved")
	require.Equal(t, types.ChallengeUnderReview, challengeOf(t, cf.Fixture, id).Status)
}

// Genesis accepts the states staleness, reset and pruning produce, and
// refuses the ones the handlers cannot: a VOTING date after a STALE one, a
// STALE date that never opened, an ended round with no reset, a reset with a
// height and no time, at height 0, before its round opened or before its
// approval, or a partial approval, a missing round record, a round opened
// before the last was reset, an UPHELD challenge in the current round of an
// APPROVED date, finalization_blocked on a STALE date, votes pruned on an
// unfinalized date, a WAITING date after a reset with a next tally, a
// pruning record of no distribution, a tally record after its round was
// reset, and a vote at its round's approval or after its reset.
func TestGenesisStaleAndResetValidation(t *testing.T) {
	lc := staleDec2To5(t)
	ctx := lc.tx(t, "2026-12-07T10:00:00Z")
	require.NoError(t, lc.reset(ctx, "2026-12-04"))
	require.NoError(t, lc.reset(ctx, "2026-12-02"))
	lc.blockAtString(t, "2026-12-07T10:00:05Z")
	require.NoError(t, lc.pause(t, lc.owner, "2026-12-07T11:00:00Z", "2026-12-05"))
	// Dec 2 voting round 2 (round 1 approved, reset), Dec 3 stale (from
	// voting), Dec 4 waiting round 1, Dec 5 stale, Dec 6 waiting round 0.
	require.Equal(t, []string{"voting/2", "stale/1", "waiting/1", "stale/1", "waiting/0"},
		statusRounds(t, lc, dates(t, "2026-12-02", "2026-12-06")))
	base := lc.roundTrip(t)
	defs := lc.Keeper.TypeDefinitions()

	dist := func(gs *types.GenesisState, date string) *types.Distribution {
		for i := range gs.Distributions {
			if gs.Distributions[i].DistributionType == "network" && gs.Distributions[i].Day == day(t, date) {
				return &gs.Distributions[i]
			}
		}
		t.Fatalf("no network %s", date)
		return nil
	}
	round := func(gs *types.GenesisState, date string, r uint32) *types.DistributionRound {
		for i := range gs.DistributionRounds {
			x := &gs.DistributionRounds[i]
			if x.DistributionType == "network" && x.Day == day(t, date) && x.Round == r {
				return x
			}
		}
		t.Fatalf("no round %d of network %s", r, date)
		return nil
	}
	for name, c := range map[string]struct {
		mutate func(gs *types.GenesisState)
		want   string
	}{
		"VOTING after STALE": {func(gs *types.GenesisState) {
			d := dist(gs, "2026-12-05")
			d.Status = types.StatusVoting
			d.NextTallyTime = types.TimeRef(at(t, "2026-12-20T00:00:00Z"))
			d.ChallengePeriodEndTime = nil
		}, "after a STALE date"},
		"STALE never opened": {func(gs *types.GenesisState) {
			d := dist(gs, "2026-12-06")
			d.Status = types.StatusStale
		}, "has opened, in round 1 or later, got round 0"},
		"ended round not reset": {func(gs *types.GenesisState) {
			r := round(gs, "2026-12-02", 1)
			r.ResetHeight, r.ResetTime = 0, nil
		}, "round 1: an ended round was reset"},
		"WAITING round not reset": {func(gs *types.GenesisState) {
			r := round(gs, "2026-12-04", 1)
			r.ResetHeight, r.ResetTime = 0, nil
		}, "round 1: an ended round was reset"},
		"ended round reset with a height and no time": {func(gs *types.GenesisState) {
			round(gs, "2026-12-02", 1).ResetTime = nil
		}, "round 1: an ended round was reset"},
		"ended round with a partial approval": {func(gs *types.GenesisState) {
			round(gs, "2026-12-02", 1).ApprovedRoot = nil
		}, "an approved round was approved at a height of at least 1"},
		"round record missing": {func(gs *types.GenesisState) {
			var keep []types.DistributionRound
			for _, r := range gs.DistributionRounds {
				if !(r.DistributionType == "network" && r.Day == day(t, "2026-12-02") && r.Round == 1) {
					keep = append(keep, r)
				}
			}
			gs.DistributionRounds = keep
		}, "is in round 2 but has 1 round records"},
		"UPHELD in the current round of an APPROVED date": {func(gs *types.GenesisState) {
			gs.Challenges[0].Day = day(t, "2026-12-01")
		}, "an UPHELD challenge in the current round 1 of a APPROVED"},
		"STALE date blocked": {func(gs *types.GenesisState) {
			dist(gs, "2026-12-03").FinalizationBlocked = true
		}, "only an APPROVED one can be blocked"},
		"votes pruned on an unfinalized date": {func(gs *types.GenesisState) {
			gs.DistributionPruning = append(gs.DistributionPruning, types.DistributionPruning{DistributionType: "network", Day: day(t, "2026-12-03"),
				Votes: &types.PruningProgress{StartedHeight: 1}})
		}, "they are pruned only once it is finalized"},
		"WAITING after reset with a next tally": {func(gs *types.GenesisState) {
			dist(gs, "2026-12-04").NextTallyTime = types.TimeRef(at(t, "2026-12-09T00:00:00Z"))
		}, "next_tally_time is set exactly while VOTING, but it is WAITING and next_tally_time is set"},
		"pruning record of no distribution": {func(gs *types.GenesisState) {
			gs.DistributionPruning = append(gs.DistributionPruning, types.DistributionPruning{DistributionType: "network", Day: day(t, "2025-01-01"),
				Votes: &types.PruningProgress{StartedHeight: 1}})
		}, "no such distribution"},

		"reset before it opened": {func(gs *types.GenesisState) {
			r := round(gs, "2026-12-02", 1)
			r.ResetTime = types.TimeRef(r.OpenedTime.Add(-time.Second))
		}, "round 1: an ended round was reset at a height of at least 1, no earlier than it opened"},
		"reset at height 0": {func(gs *types.GenesisState) {
			round(gs, "2026-12-02", 1).ResetHeight = 0
		}, "round 1: an ended round was reset at a height of at least 1, no earlier than it opened"},
		"round opened before the last was reset": {func(gs *types.GenesisState) {
			round(gs, "2026-12-02", 2).OpenedTime = round(gs, "2026-12-02", 1).ResetTime.Add(-time.Second)
		}, "round 2: opened before round 1 was reset"},
		"reset before its approval": {func(gs *types.GenesisState) {
			r := round(gs, "2026-12-02", 1)
			r.ResetTime = types.TimeRef(r.ApprovedTime.Add(-time.Second))
		}, "reset before it was approved"},
		"tally record after its round was reset": {func(gs *types.GenesisState) {
			// Dec 2's round 1, approved at its only tally, was reset.
			reset := round(gs, "2026-12-02", 1).ResetTime
			for i := range gs.Tallies {
				r := &gs.Tallies[i]
				if r.Day == day(t, "2026-12-02") && r.Round == 1 {
					r.Time = reset.Add(time.Second)
					return
				}
			}
			t.Fatal("no round-1 tally record of Dec 2")
		}, "recorded after its round was reset"},
		"vote at its round's approval": {func(gs *types.GenesisState) {
			// Dec 2's round-1 votes were replaced in round 2; Dec 1 is
			// APPROVED in round 1.
			approved := round(gs, "2026-12-01", 1).ApprovedTime
			for i := range gs.Votes {
				if gs.Votes[i].Day == day(t, "2026-12-01") {
					gs.Votes[i].Time = *approved
				}
			}
		}, "recorded at or after its round's approval"},
		"vote after its round was reset": {func(gs *types.GenesisState) {
			for i := range gs.Votes {
				if gs.Votes[i].Day == day(t, "2026-12-04") {
					gs.Votes[i].Time = at(t, "2026-12-07T10:30:00Z")
				}
			}
		}, "recorded after its round was reset"},
	} {
		gs := cloneGenesis(t, lc.Fixture, base)
		c.mutate(gs)
		require.ErrorContains(t, gs.ValidateWithTypes(defs), c.want, name)
	}

	// An unresolved challenge left in an ended round.
	gs := cloneGenesis(t, lc.Fixture, base)
	gs.Challenges[0].Status = types.ChallengeOpen
	gs.Challenges[0].ReviewedHeight, gs.Challenges[0].ReviewedTime = 0, nil
	gs.Challenges[0].ResolvedHeight, gs.Challenges[0].ResolvedTime = 0, nil
	gs.Challenges[0].ResolutionSummary, gs.Challenges[0].ResolutionUri, gs.Challenges[0].SlashedAmount = "", "", nil
	dist(gs, "2026-12-02").OpenChallengeCount = 1
	require.ErrorContains(t, gs.ValidateWithTypes(defs), "a reset needs every challenge ruled on")
}
