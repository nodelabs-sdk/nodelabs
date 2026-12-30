package keeper_test

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// counterCount counts every vote counter.
func counterCount(t *testing.T, lc *liveChain) int {
	t.Helper()
	n := 0
	require.NoError(t, lc.Keeper.VoteCounters.Walk(lc.Ctx, nil, func(collections.Quad[string, uint32, uint32, string], types.VoteCounter) (bool, error) {
		n++
		return false, nil
	}))
	return n
}

// counterCountTo counts the vote counters of network's dates to last.
func counterCountTo(t *testing.T, lc *liveChain, last string) int {
	t.Helper()
	n := 0
	require.NoError(t, lc.Keeper.VoteCounters.Walk(lc.Ctx, nil, func(k collections.Quad[string, uint32, uint32, string], _ types.VoteCounter) (bool, error) {
		if k.K1() == "network" && k.K2() <= day(t, last) {
			n++
		}
		return false, nil
	}))
	return n
}

// voteCount counts every vote record.
func voteCount(t *testing.T, lc *liveChain) int {
	t.Helper()
	n := 0
	require.NoError(t, lc.Keeper.Votes.Walk(lc.Ctx, nil, func(collections.Quad[string, uint32, uint32, string], types.Vote) (bool, error) {
		n++
		return false, nil
	}))
	return n
}

// pruningRecords lists every pruning record, by distribution.
func pruningRecords(t testing.TB, lc *liveChain) map[string]types.DistributionPruning {
	t.Helper()
	out := map[string]types.DistributionPruning{}
	require.NoError(t, lc.Keeper.DistributionPruning.Walk(lc.Ctx, nil, func(k collections.Pair[string, uint32], p types.DistributionPruning) (bool, error) {
		out[k.K1()+"/"+types.DateFromDay(k.K2())] = p
		return false, nil
	}))
	return out
}

// changed counts the records of after that differ from before's.
func changed(before, after map[string]types.DistributionPruning) int {
	n := 0
	for k, p := range after {
		if b, ok := before[k]; !ok || !reflect.DeepEqual(b, p) {
			n++
		}
	}
	return n
}

// Pruning (Technical reference 8.6; D-169, D-188, D-222) removes the votes
// and vote counters of finalized dates and nothing else, at most
// pruning.max_records_per_block per block, over several blocks, the votes of
// a type before its counters in each block. Each date pruned has a pruning
// record, written once in each block that changes it, with the block its
// pruning of each kind started and finished. Candidate roots, root tallies,
// tally records and round records of the pruned dates stay, as do every vote
// and counter of an unfinalized date. An export in the middle of pruning
// round-trips. Afterwards queries, tallies, finalization, export, import and
// the invariants work, a block with nothing to prune writes nothing, and
// pruning emits no event.
func TestPruningRemovesFinalizedVotesInBatches(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 5)
	lc.run(t, at(t, "2026-11-14T23:00:02Z"), at(t, "2026-11-24T01:00:00Z"), time.Hour, nil)
	s := lc.state(t)
	require.Equal(t, day(t, "2026-11-17"), s.LastFinalizedDay, "Nov 14–17 finalized")
	require.Empty(t, pruningRecords(t, lc), "nothing pruned by default")
	for _, date := range dates(t, "2026-11-14", "2026-11-22") {
		require.Equal(t, 5, lc.votesOn(t, date), date)
	}
	// A finalized date pruning has not reached still answers.
	q := queryServer(lc.Fixture)
	votes, err := q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: "2026-11-14", Round: 1})
	require.NoError(t, err)
	require.Len(t, votes.Votes, 5, "finalized, not pruned: its votes are listed")
	kept := func() (int, int, int, int) {
		var voted, tallies, records, rounds int
		require.NoError(t, lc.Keeper.CandidateRoots.Walk(lc.Ctx, nil, func(collections.Quad[string, uint32, uint32, []byte], types.CandidateRoot) (bool, error) {
			voted++
			return false, nil
		}))
		require.NoError(t, lc.Keeper.RootTallies.Walk(lc.Ctx, nil, func(collections.Quad[string, uint32, uint32, []byte], types.RootTally) (bool, error) {
			tallies++
			return false, nil
		}))
		require.NoError(t, lc.Keeper.Tallies.Walk(lc.Ctx, nil, func(collections.Triple[string, uint32, uint32], types.Tally) (bool, error) {
			records++
			return false, nil
		}))
		require.NoError(t, lc.Keeper.DistributionRounds.Walk(lc.Ctx, nil, func(collections.Triple[string, uint32, uint32], types.DistributionRound) (bool, error) {
			rounds++
			return false, nil
		}))
		return voted, tallies, records, rounds
	}
	v0, t0, r0, d0 := kept()
	require.Equal(t, 20, counterCountTo(t, lc, "2026-11-17"), "one counter per voter and finalized date")

	// 20 votes and 20 vote counters on the four finalized dates, 3 records
	// per block: 14 blocks, each a second apart so no other work falls
	// due. A type's votes go before its counters in each block (D-169).
	lc.setConfig(func(c *types.Config) {
		c.Pruning.Votes, c.Pruning.VoteCounters, c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = true, true, 1, 3
	})
	lc.noVotes = true
	total := voteCount(t, lc) + counterCount(t, lc)
	now := at(t, "2026-11-24T00:30:00Z")
	for i := 0; i < 14; i++ {
		before := pruningRecords(t, lc)
		var ctx sdk.Context
		r := storeReads(t, lc.Fixture, func() { ctx = lc.blockAt(t, now) })
		after := voteCount(t, lc) + counterCount(t, lc)
		require.LessOrEqual(t, total-after, 3, "at most max_records_per_block")
		require.Positive(t, total-after)
		// The deletes, and each pruning record changed, once.
		require.Equal(t, total-after+changed(before, pruningRecords(t, lc)), r.Writes, i)
		total = after
		require.Empty(t, ctx.EventManager().Events(), "pruning emits nothing")
		now = now.Add(time.Second)
		if i == 8 {
			// An export in the middle of pruning imports, validates and
			// queries.
			lc.roundTrip(t)
		}
	}
	for _, date := range dates(t, "2026-11-14", "2026-11-17") {
		require.Zero(t, lc.votesOn(t, date), date)
		p := pruningRecords(t, lc)["network/"+date]
		require.NotNil(t, p.Votes, date)
		require.NotNil(t, p.VoteCounters, date)
		require.Positive(t, p.Votes.FinishedHeight, date)
		require.Positive(t, p.VoteCounters.FinishedHeight, date)
		require.LessOrEqual(t, p.Votes.StartedHeight, p.Votes.FinishedHeight, date)
		require.Nil(t, p.ClaimChunks, date)
	}
	require.Len(t, pruningRecords(t, lc), 4, "only the finalized dates")
	require.Zero(t, counterCountTo(t, lc, "2026-11-17"))
	for _, date := range dates(t, "2026-11-18", "2026-11-22") {
		require.Equal(t, 5, lc.votesOn(t, date), date)
	}
	v1, t1, r1, d1 := kept()
	require.Equal(t, []int{v0, t0, r0, d0}, []int{v1, t1, r1, d1}, "candidate roots, root tallies, tally records and rounds are kept")

	// A block with nothing to prune writes nothing.
	r := storeReads(t, lc.Fixture, func() { lc.blockAt(t, now) })
	require.Zero(t, r.Writes)
	now = now.Add(time.Second)

	// Queries on a pruned date.
	_, err = q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: "2026-11-14", Round: 1, Operator: lc.voters[0].operator})
	require.ErrorIs(t, err, types.ErrRecordsPruned)
	// Votes answers as Vote does, not with an empty list.
	_, err = q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: "2026-11-14", Round: 1})
	require.Equal(t, codes.NotFound, status.Code(err))
	require.ErrorContains(t, err, "the votes of network 2026-11-14 have been pruned")
	votes, err = q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: "2026-11-18", Round: 1})
	require.NoError(t, err)
	require.Len(t, votes.Votes, 5, "a date not finalized lists its votes")
	rounds, err := q.DistributionRounds(lc.Ctx, &types.QueryDistributionRoundsRequest{DistributionType: "network", Date: "2026-11-14"})
	require.NoError(t, err)
	require.Len(t, rounds.DistributionRounds, 1)
	require.NotEmpty(t, rounds.DistributionRounds[0].ApprovedRoot)
	got, err := q.Distribution(lc.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: "2026-11-14"})
	require.NoError(t, err)
	require.Equal(t, types.StatusFinalized, got.Distribution.Status)
	lc.roundTrip(t)

	// Tallies and finalization go on; each newly finalized date's votes go
	// in the blocks after.
	lc.noVotes = false
	lc.run(t, at(t, "2026-11-24T01:00:02Z"), at(t, "2026-11-26T01:00:00Z"), time.Hour, nil)
	s = lc.state(t)
	require.Equal(t, day(t, "2026-11-19"), s.LastFinalizedDay)
	// Nov 19 was finalized in the last block, which pruned 3 of its 5
	// votes; the next blocks prune the rest, then its counters.
	require.Equal(t, 2, lc.votesOn(t, "2026-11-19"))
	p19 := pruningRecords(t, lc)["network/2026-11-19"]
	require.NotNil(t, p19.Votes)
	require.Zero(t, p19.Votes.FinishedHeight, "partly pruned")
	// On the partly pruned date every operator is told its votes are
	// pruned, whether its own is gone or not: a query never answers from
	// what pruning has left.
	for _, v := range lc.voters {
		_, err := q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: "2026-11-19", Round: 1, Operator: v.operator})
		require.ErrorIs(t, err, types.ErrRecordsPruned)
	}
	_, err = q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: "2026-11-19", Round: 1})
	require.Equal(t, codes.NotFound, status.Code(err))
	votes, err = q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: "2026-11-20", Round: 1})
	require.NoError(t, err)
	require.Len(t, votes.Votes, 5)
	lc.blockAtString(t, "2026-11-26T00:30:00Z")
	lc.blockAtString(t, "2026-11-26T00:30:01Z")
	lc.blockAtString(t, "2026-11-26T00:30:02Z")
	p19 = pruningRecords(t, lc)["network/2026-11-19"]
	require.Positive(t, p19.Votes.FinishedHeight)
	require.Positive(t, p19.VoteCounters.FinishedHeight)
	require.Zero(t, counterCountTo(t, lc, "2026-11-19"))
	require.Zero(t, lc.votesOn(t, "2026-11-19"))
	require.Equal(t, 5, lc.votesOn(t, "2026-11-20"))
	lc.roundTrip(t)
}

// Pruning never passes last_finalized_day, and a type whose finalized dates
// had no votes writes no pruning record.
func TestPruningWithoutVotes(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 0)
	lc.setConfig(func(c *types.Config) { c.Pruning.Votes, c.Pruning.VoteCounters, c.Pruning.Interval = true, true, 1 })
	lc.blockAtString(t, "2026-11-20T01:00:00Z")
	require.Empty(t, pruningRecords(t, lc))
	lc.roundTrip(t)
}
