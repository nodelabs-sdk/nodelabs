package keeper_test

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// voteCount counts every vote record.
func voteCount(t *testing.T, lc *liveChain) int {
	t.Helper()
	n := 0
	require.NoError(t, lc.Keeper.Votes.Walk(lc.Ctx, nil, func(collections.Triple[string, uint32, string], types.Vote) (bool, error) {
		n++
		return false, nil
	}))
	return n
}

// Pruning (Technical reference 8.6) removes the vote records of finalized
// dates and nothing else, at most performance.max_prune_per_block per
// block, over several blocks, moving votes_pruned_day as it goes and never
// past last_finalized_day. Voted roots, root tallies, tally records, vote
// counters and round records of the pruned dates stay, as do every vote of
// an unfinalized date. Afterwards queries, tallies, finalization, export,
// import and the invariants work, a block with nothing to prune writes
// nothing, and pruning emits no event.
func TestPruningRemovesFinalizedVotesInBatches(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 5)
	lc.setConfig(func(c *types.Config) { c.Performance.MaxPrunePerBlock = 0 })
	lc.run(t, at(t, "2026-11-14T23:00:02Z"), at(t, "2026-11-24T01:00:00Z"), time.Hour, nil)
	s := lc.state(t)
	require.Equal(t, day(t, "2026-11-17"), s.LastFinalizedDay, "Nov 14–17 finalized")
	require.Equal(t, day(t, "2026-11-13"), s.VotesPrunedDay, "nothing pruned at 0 per block")
	for _, date := range dates(t, "2026-11-14", "2026-11-22") {
		require.Equal(t, 5, lc.votesOn(t, date), date)
	}
	kept := func() (int, int, int, int, int) {
		var voted, tallies, records, counters, rounds int
		require.NoError(t, lc.Keeper.VotedRoots.Walk(lc.Ctx, nil, func(collections.Quad[string, uint32, uint32, []byte], types.VotedRoot) (bool, error) {
			voted++
			return false, nil
		}))
		require.NoError(t, lc.Keeper.RootTallies.Walk(lc.Ctx, nil, func(collections.Quad[string, uint32, uint32, []byte], types.RootTally) (bool, error) {
			tallies++
			return false, nil
		}))
		require.NoError(t, lc.Keeper.TallyRecords.Walk(lc.Ctx, nil, func(collections.Triple[string, uint32, uint32], types.TallyRecord) (bool, error) {
			records++
			return false, nil
		}))
		require.NoError(t, lc.Keeper.VoteCounters.Walk(lc.Ctx, nil, func(collections.Quad[string, uint32, uint32, string], types.VoteCounter) (bool, error) {
			counters++
			return false, nil
		}))
		require.NoError(t, lc.Keeper.DistributionRounds.Walk(lc.Ctx, nil, func(collections.Triple[string, uint32, uint32], types.DistributionRound) (bool, error) {
			rounds++
			return false, nil
		}))
		return voted, tallies, records, counters, rounds
	}
	v0, t0, r0, c0, d0 := kept()

	// 20 votes on the four finalized dates, 3 per block: 7 blocks, each a
	// second apart so no other work falls due.
	lc.setConfig(func(c *types.Config) { c.Performance.MaxPrunePerBlock = 3 })
	lc.noVotes = true
	total := voteCount(t, lc)
	now := at(t, "2026-11-24T00:30:00Z")
	var cursors []string
	for i := 0; i < 7; i++ {
		before := lc.state(t).VotesPrunedDay
		var ctx sdk.Context
		r := storeReads(t, lc.Fixture, func() { ctx = lc.blockAt(t, now) })
		after := voteCount(t, lc)
		require.LessOrEqual(t, total-after, 3, "at most max_prune_per_block")
		require.Positive(t, total-after)
		// The deletes, and the state only when its cursor moved.
		moved := 0
		if lc.state(t).VotesPrunedDay != before {
			moved = 1
		}
		require.Equal(t, total-after+moved, r.Writes)
		total = after
		require.Empty(t, ctx.EventManager().Events(), "pruning emits nothing")
		cursors = append(cursors, types.DateFromDay(lc.state(t).VotesPrunedDay))
		now = now.Add(time.Second)
	}
	// Five votes a date, three a block: after 3, 6, 9, 12, 15, 18 and 20
	// votes the last date with every vote gone is:
	require.Equal(t, []string{"2026-11-13", "2026-11-14", "2026-11-14", "2026-11-15", "2026-11-16", "2026-11-16", "2026-11-17"}, cursors)
	for _, date := range dates(t, "2026-11-14", "2026-11-17") {
		require.Zero(t, lc.votesOn(t, date), date)
	}
	for _, date := range dates(t, "2026-11-18", "2026-11-22") {
		require.Equal(t, 5, lc.votesOn(t, date), date)
	}
	v1, t1, r1, c1, d1 := kept()
	require.Equal(t, []int{v0, t0, r0, c0, d0}, []int{v1, t1, r1, c1, d1}, "voted roots, root tallies, tally records, counters and rounds are kept")

	// A block with nothing to prune writes nothing.
	r := storeReads(t, lc.Fixture, func() { lc.blockAt(t, now) })
	require.Zero(t, r.Writes)
	now = now.Add(time.Second)

	// Queries on a pruned date.
	q := queryServer(lc.Fixture)
	_, err := q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Day: "2026-11-14", Operator: lc.voters[0].operator})
	require.ErrorContains(t, err, "pruned once it is finalized")
	// Votes answers as Vote does, not with an empty list.
	_, err = q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Day: "2026-11-14"})
	require.Equal(t, codes.NotFound, status.Code(err))
	require.ErrorContains(t, err, "the votes on network 2026-11-14 are pruned once it is finalized")
	votes, err := q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Day: "2026-11-18"})
	require.NoError(t, err)
	require.Len(t, votes.Votes, 5, "a date not finalized lists its votes")
	rounds, err := q.DistributionRounds(lc.Ctx, &types.QueryDistributionRoundsRequest{DistributionType: "network", Day: "2026-11-14"})
	require.NoError(t, err)
	require.Len(t, rounds.Rounds, 1)
	require.NotEmpty(t, rounds.Rounds[0].ApprovedRoot)
	got, err := q.Distribution(lc.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Day: "2026-11-14"})
	require.NoError(t, err)
	require.Equal(t, types.StatusFinalized, got.Distribution.Status)
	lc.roundTrip(t)

	// Tallies and finalization go on; each newly finalized date's votes go
	// in the blocks after.
	lc.noVotes = false
	lc.run(t, at(t, "2026-11-24T01:00:02Z"), at(t, "2026-11-26T01:00:00Z"), time.Hour, nil)
	s = lc.state(t)
	// Nov 19 was finalized in the last block, which pruned 3 of its 5
	// votes; the next block prunes the rest.
	require.Equal(t, day(t, "2026-11-19"), s.LastFinalizedDay)
	require.Equal(t, day(t, "2026-11-18"), s.VotesPrunedDay)
	require.Equal(t, 2, lc.votesOn(t, "2026-11-19"))
	// On the partly pruned date an operator whose vote is gone is told it
	// is pruned, not that it has not voted.
	var found, gone int
	for _, v := range lc.voters {
		_, err := q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Day: "2026-11-19", Operator: v.operator})
		if err == nil {
			found++
			continue
		}
		gone++
		require.ErrorContains(t, err, "pruned once it is finalized")
	}
	require.Equal(t, []int{2, 3}, []int{found, gone})
	// Votes does not list the two left: the date is finalized.
	_, err = q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Day: "2026-11-19"})
	require.Equal(t, codes.NotFound, status.Code(err))
	require.ErrorContains(t, err, "pruned once it is finalized")
	votes, err = q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Day: "2026-11-20"})
	require.NoError(t, err)
	require.Len(t, votes.Votes, 5)
	lc.blockAtString(t, "2026-11-26T00:30:00Z")
	s = lc.state(t)
	require.Equal(t, s.LastFinalizedDay, s.VotesPrunedDay)
	require.Zero(t, lc.votesOn(t, "2026-11-19"))
	require.Equal(t, 5, lc.votesOn(t, "2026-11-20"))
	lc.roundTrip(t)
}

// The pruning cursor never passes last_finalized_day, and a type whose
// last finalized date had no votes moves its cursor in one step with one
// empty iteration.
func TestPruningCursorWithoutVotes(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 0)
	lc.blockAtString(t, "2026-11-20T01:00:00Z")
	s := lc.state(t)
	require.Equal(t, s.StartDay-1, s.VotesPrunedDay)
	require.Equal(t, s.LastFinalizedDay, s.VotesPrunedDay, "nothing finalized, nothing to prune")
	lc.roundTrip(t)
}
