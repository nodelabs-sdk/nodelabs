package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// votesInRound are a network date's votes in one round.
func votesInRound(t *testing.T, lc *liveChain, date string, round uint32) []types.Vote {
	t.Helper()
	var out []types.Vote
	require.NoError(t, lc.Keeper.Votes.Walk(lc.Ctx,
		collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, string]("network", day(t, date), round),
		func(_ collections.Quad[string, uint32, uint32, string], v types.Vote) (bool, error) {
			out = append(out, v)
			return false, nil
		}))
	return out
}

// countersOn counts a network date's vote counters, every round's.
func countersOn(t *testing.T, lc *liveChain, date string) int {
	t.Helper()
	n := 0
	require.NoError(t, lc.Keeper.VoteCounters.Walk(lc.Ctx,
		collections.NewSuperPrefixedQuadRange[string, uint32, uint32, string]("network", day(t, date)),
		func(collections.Quad[string, uint32, uint32, string], types.VoteCounter) (bool, error) {
			n++
			return false, nil
		}))
	return n
}

// Votes are kept per round (D-168): a date that goes stale, is reset and
// reopens keeps its round 1 votes and counters (D-169: nothing is pruned
// before finalization); a round 2 vote is a new record that leaves round
// 1's intact; the tally reads round 2 only; the Vote query answers for
// either round, and DistributionRound says which was reset; and once the date is
// finalized, the votes and counters of both rounds are pruned. The chain
// exports and imports at each step.
func TestVotesPerRoundAndPruneAfterFinalization(t *testing.T) {
	lc := staleDec2To5(t)
	q := queryServer(lc.Fixture)
	op := lc.voters[0].operator
	round1 := votesInRound(t, lc, "2026-12-02", 1)
	require.Len(t, round1, 1)
	require.Equal(t, 1, countersOn(t, lc, "2026-12-02"))

	// STALE: the current round's vote stands, and the round is not reset.
	res, err := q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: "2026-12-02", Operator: op, Round: 1})
	require.NoError(t, err)
	require.Equal(t, uint32(1), res.Vote.Round)
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-12-02").Status)
	resetHeight := func(round uint32) int64 {
		t.Helper()
		r, err := q.DistributionRound(lc.Ctx, &types.QueryDistributionRoundRequest{DistributionType: "network", Date: "2026-12-02", Round: round})
		require.NoError(t, err)
		require.Equal(t, "2026-12-02", r.DistributionRound.Date)
		return r.DistributionRound.ResetHeight
	}
	require.Zero(t, resetHeight(1))

	// The reset deletes nothing.
	ctx := lc.tx(t, "2026-12-07T10:00:00Z")
	require.NoError(t, lc.reset(ctx, "2026-12-02"))
	require.Equal(t, round1, votesInRound(t, lc, "2026-12-02", 1), "a reset deletes no vote")
	require.Equal(t, 1, countersOn(t, lc, "2026-12-02"), "nor a counter")
	_, err = q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: "2026-12-02", Operator: op, Round: 1})
	require.NoError(t, err)
	require.Positive(t, resetHeight(1), "reset, not yet reopened")
	require.Equal(t, types.StatusWaiting, lc.dist(t, "2026-12-02").Status)
	lc.roundTrip(t)

	// Reopened in round 2, with the voter's round 2 vote: a new record.
	lc.blockAt(t, at(t, "2026-12-07T10:00:05Z"))
	d := lc.dist(t, "2026-12-02")
	require.Equal(t, uint32(2), d.Round)
	require.Equal(t, types.StatusVoting, d.Status)
	require.Equal(t, round1, votesInRound(t, lc, "2026-12-02", 1), "round 2 does not overwrite round 1")
	round2 := votesInRound(t, lc, "2026-12-02", 2)
	require.Len(t, round2, 1)
	require.Equal(t, uint32(2), round2[0].Round)
	require.Equal(t, 2, countersOn(t, lc, "2026-12-02"))

	// Vote answers for either round; round 1 was reset and round 2 not; a
	// round not reached is NotFound, and round 0 is refused.
	res, err = q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: "2026-12-02", Operator: op, Round: 2})
	require.NoError(t, err)
	require.Equal(t, types.NewVoteView(round2[0]), res.Vote)
	require.Zero(t, resetHeight(2))
	res, err = q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: "2026-12-02", Operator: op, Round: 1})
	require.NoError(t, err)
	require.Equal(t, types.NewVoteView(round1[0]), res.Vote)
	require.Positive(t, resetHeight(1))
	_, err = q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: "2026-12-02", Operator: op, Round: 3})
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: "2026-12-02", Operator: op})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	// Votes lists one round's votes.
	for round, want := range map[uint32][]types.Vote{1: round1, 2: round2} {
		one, err := q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: "2026-12-02", Round: round})
		require.NoError(t, err)
		require.Equal(t, []types.VoteItem{types.NewVoteItem(want[0])}, one.Votes)
	}
	lc.roundTrip(t)

	// The round 2 tally counts the round 2 vote only: round 1's is not in
	// its range.
	lc.run(t, at(t, "2026-12-07T11:00:02Z"), at(t, "2026-12-11T00:00:00Z"), time.Hour, nil)
	rec := tallyRecordOf(t, lc, "network", "2026-12-02", 2)
	require.Equal(t, uint64(1), rec.VotesCounted)
	require.True(t, rec.Approved)
	require.Equal(t, round1, votesInRound(t, lc, "2026-12-02", 1), "kept while not finalized")
	lc.roundTrip(t)

	// Once finalized, with pruning on, both rounds' votes and counters are
	// pruned.
	lc.setConfig(func(c *types.Config) { c.Pruning.Votes, c.Pruning.VoteCounters, c.Pruning.Interval = true, true, 1 })
	lc.run(t, at(t, "2026-12-11T00:00:00Z"), at(t, "2026-12-16T00:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-12-02").Status)
	require.Empty(t, votesInRound(t, lc, "2026-12-02", 1))
	require.Empty(t, votesInRound(t, lc, "2026-12-02", 2))
	require.Zero(t, countersOn(t, lc, "2026-12-02"))
	_, err = lc.Keeper.Tallies.Get(lc.Ctx, collections.Join3("network", day(t, "2026-12-02"), uint32(1)))
	require.NoError(t, err, "tally records are kept for good")
	_, err = q.VoteAllowance(lc.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Date: "2026-12-02", Agent: lc.voters[0].agent})
	require.ErrorIs(t, err, types.ErrDistributionNotVoting, "a finalized date is not voting, so its pruned counters are never read")
	lc.roundTrip(t)
}

// Genesis refuses a vote counter on a date whose counters pruning has
// finished.
func TestGenesisRefusesCounterOnPrunedDate(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 1)
	lc.setConfig(func(c *types.Config) { c.Pruning.VoteCounters, c.Pruning.Interval = true, 1 })
	lc.run(t, at(t, "2026-11-14T23:00:02Z"), at(t, "2026-11-22T01:00:00Z"), time.Hour, nil)
	gs := lc.roundTrip(t)
	require.Positive(t, pruningOf(t, lc.Fixture, "network", "2026-11-14").VoteCounters.FinishedHeight)
	gs.VoteCounters = append(gs.VoteCounters, types.VoteCounter{DistributionType: "network", Day: day(t, "2026-11-14"), Round: 1,
		Agent: lc.voters[0].agent, Used: 1})
	require.ErrorContains(t, gs.ValidateWithTypes(lc.Keeper.TypeDefinitions()), "of them are left")
}
