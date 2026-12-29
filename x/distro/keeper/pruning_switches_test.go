package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Pruning's settings (Technical reference 8.6, D-169, D-188, D-222): each
// kind is off unless the network turns it on; pruning.interval and
// pruning.max_records_per_block bound when and how much.

// finalizedVotes is a chain with five voters whose Nov 14 to Nov 17 are
// finalized with pruning off: 5 votes and 5 counters each. Its next blocks
// are a second apart, so only pruning has work in them.
func finalizedVotes(t *testing.T) *liveChain {
	t.Helper()
	lc := newLiveChain(t, "2026-11-14", 5)
	lc.run(t, at(t, "2026-11-14T23:00:02Z"), at(t, "2026-11-24T01:00:00Z"), time.Hour, nil)
	require.Equal(t, day(t, "2026-11-17"), lc.state(t).LastFinalizedDay)
	lc.noVotes = true
	return lc
}

// nextBlocks runs n blocks a second apart from 2026-11-24 00:30, or after
// the chain's last block if later.
func nextBlocks(t *testing.T, lc *liveChain, n int) {
	t.Helper()
	now := at(t, "2026-11-24T00:30:00Z")
	if last := lc.Ctx.BlockTime(); !last.Before(now) {
		now = last.Add(time.Second)
	}
	for i := 0; i < n; i++ {
		lc.blockAt(t, now)
		now = now.Add(time.Second)
	}
}

// countersOnDate counts network's vote counters on date.
func countersOnDate(t *testing.T, lc *liveChain, date string) int {
	t.Helper()
	n := 0
	require.NoError(t, lc.Keeper.VoteCounters.Walk(lc.Ctx, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, string]("network", day(t, date)),
		func(collections.Quad[string, uint32, uint32, string], types.VoteCounter) (bool, error) {
			n++
			return false, nil
		}))
	return n
}

// By default nothing is pruned, a finalized date's votes are still
// returned and its counters kept; a network that leaves the whole group out (every
// field zero) is the same, and its node starts.
func TestPruningOffByDefault(t *testing.T) {
	require.False(t, types.DefaultConfig().Pruning.Any())
	require.Equal(t, uint32(10), types.DefaultConfig().Pruning.Interval)
	require.Equal(t, uint32(500), types.DefaultConfig().Pruning.MaxRecordsPerBlock)
	for name, edit := range map[string]func(c *types.Config){
		"default":            func(*types.Config) {},
		"group left out":     func(c *types.Config) { c.Pruning = types.PruningConfig{} },
		"limits but no kind": func(c *types.Config) { c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = 1, 1 },
	} {
		t.Run(name, func(t *testing.T) {
			lc := newLiveChain(t, "2026-11-14", 5)
			lc.setConfig(edit)
			lc.run(t, at(t, "2026-11-14T23:00:02Z"), at(t, "2026-11-24T01:00:00Z"), time.Hour, nil)
			nextBlocks(t, lc, 20)
			require.Empty(t, pruningRecords(t, lc))
			q := queryServer(lc.Fixture)
			for _, date := range dates(t, "2026-11-14", "2026-11-17") {
				require.Equal(t, types.StatusFinalized, lc.dist(t, date).Status)
				res, err := q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: date, Round: 1})
				require.NoError(t, err)
				require.Len(t, res.Votes, 5, date)
				_, err = q.Vote(lc.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: date, Round: 1, Operator: lc.voters[0].operator})
				require.NoError(t, err)
				_, err = q.VoteAllowance(lc.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Date: date, Agent: lc.voters[0].agent})
				require.ErrorIs(t, err, types.ErrDistributionNotVoting, "a finalized date gives no allowance")
				require.Equal(t, 5, countersOnDate(t, lc, date))
			}
			lc.roundTrip(t)
		})
	}
}

// With a kind on, an interval or a limit of 0, or one out of range, stops
// the node when the keeper is built; with every kind off they are not
// checked.
func TestPruningLimitsCheckedAtStartup(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(p *types.PruningConfig)
		ok   bool
	}{
		"interval 0, votes on":          {func(p *types.PruningConfig) { p.Votes, p.Interval = true, 0 }, false},
		"limit 0, counters on":          {func(p *types.PruningConfig) { p.VoteCounters, p.MaxRecordsPerBlock = true, 0 }, false},
		"interval 1001, chunks on":      {func(p *types.PruningConfig) { p.ClaimChunks, p.Interval = true, 1001 }, false},
		"limit 10001, votes on":         {func(p *types.PruningConfig) { p.Votes, p.MaxRecordsPerBlock = true, 10001 }, false},
		"interval and limit 0, all off": {func(p *types.PruningConfig) { p.Interval, p.MaxRecordsPerBlock = 0, 0 }, true},
		"bounds, votes on":              {func(p *types.PruningConfig) { p.Votes, p.Interval, p.MaxRecordsPerBlock = true, 1000, 10000 }, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := keepertest.NewFixture(t)
			cfg := f.Config
			c.edit(&cfg.Pruning)
			if c.ok {
				require.NotPanics(t, func() { f.SetConfig(cfg) })
				return
			}
			var got any
			func() {
				defer func() { got = recover() }()
				f.SetConfig(cfg)
			}()
			err, ok := got.(error)
			require.True(t, ok, "the node stops: %v", got)
			require.ErrorIs(t, err, types.ErrInvalidConfig)
			require.ErrorContains(t, err, "pruning.")
		})
	}
}

// Each switch on by itself prunes its kind and nothing else: votes, vote
// counters, claim chunks. Votes alone leaves the counters; counters alone
// leaves the votes (Votes still answers).
func TestPruningEachSwitch(t *testing.T) {
	t.Run("votes", func(t *testing.T) {
		lc := finalizedVotes(t)
		lc.setConfig(func(c *types.Config) { c.Pruning.Votes, c.Pruning.Interval = true, 1 })
		nextBlocks(t, lc, 2)
		q := queryServer(lc.Fixture)
		for _, date := range dates(t, "2026-11-14", "2026-11-17") {
			require.Zero(t, lc.votesOn(t, date), date)
			require.Equal(t, 5, countersOnDate(t, lc, date), "counters left after the votes are gone")
			p := pruningOf(t, lc.Fixture, "network", date)
			require.Positive(t, p.Votes.FinishedHeight)
			require.Nil(t, p.VoteCounters)
			_, err := q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: date, Round: 1})
			require.ErrorIs(t, err, types.ErrRecordsPruned)
		}
		lc.roundTrip(t)
	})
	t.Run("vote counters", func(t *testing.T) {
		lc := finalizedVotes(t)
		lc.setConfig(func(c *types.Config) { c.Pruning.VoteCounters, c.Pruning.Interval = true, 1 })
		nextBlocks(t, lc, 2)
		q := queryServer(lc.Fixture)
		for _, date := range dates(t, "2026-11-14", "2026-11-17") {
			require.Equal(t, 5, lc.votesOn(t, date), date)
			require.Zero(t, countersOnDate(t, lc, date))
			p := pruningOf(t, lc.Fixture, "network", date)
			require.Nil(t, p.Votes)
			require.Positive(t, p.VoteCounters.FinishedHeight)
			res, err := q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: date, Round: 1})
			require.NoError(t, err)
			require.Len(t, res.Votes, 5)
			_, err = q.VoteAllowance(lc.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Date: date, Agent: lc.voters[0].agent})
			require.ErrorIs(t, err, types.ErrDistributionNotVoting, "the pruned counters are never read")
		}
		lc.roundTrip(t)
	})
	t.Run("claim chunks", func(t *testing.T) {
		r := sample.AccAddress()
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(300, r, "network.node.lite", 1))
		lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
		votes, counters := lc.votesOn(t, "2026-11-14"), countersOnDate(t, lc, "2026-11-14")
		require.Positive(t, votes)
		require.Positive(t, counters)
		claimAll(t, lc, tr, r, 300, "2026-11-22T10:00:00Z")
		require.True(t, queuedToPrune(t, lc.Fixture, "2026-11-14"))
		lc.blockAtString(t, "2026-11-22T10:00:01Z")
		_, ok := chunkOf(t, lc, "network", "2026-11-14", 0)
		require.False(t, ok)
		p := pruningOf(t, lc.Fixture, "network", "2026-11-14")
		require.Positive(t, p.ClaimChunks.FinishedHeight)
		require.Nil(t, p.Votes)
		require.Nil(t, p.VoteCounters)
		require.Equal(t, votes, lc.votesOn(t, "2026-11-14"), "votes kept")
		require.Equal(t, counters, countersOnDate(t, lc, "2026-11-14"), "vote counters kept")
		res := claimedRewards(t, lc.Fixture, "network", "2026-11-14")
		require.Nil(t, res.Bits)
		require.Equal(t, uint64(300), res.ClaimedRewardCount)
		lc.roundTrip(t)
	})
}

// pruning.claim_chunks off, with votes, vote counters or both on: a CLOSED
// date's claim chunks stay through many pruning blocks, the date stays in
// ClaimChunksToPrune with no claim-chunk pruning started, and ClaimedRewards
// still gives its bits; the kinds that are on are pruned in those blocks.
func TestClaimChunksKeptWithOtherKindsOn(t *testing.T) {
	for _, on := range []struct {
		name            string
		votes, counters bool
	}{{"votes", true, false}, {"vote counters", false, true}, {"votes and vote counters", true, true}} {
		t.Run(on.name, func(t *testing.T) {
			r := sample.AccAddress()
			lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(300, r, "network.node.lite", 1))
			lc.setConfig(func(c *types.Config) {
				c.Pruning.Votes, c.Pruning.VoteCounters, c.Pruning.ClaimChunks = on.votes, on.counters, false
				c.Pruning.Interval = 1
			})
			votes, counters := lc.votesOn(t, "2026-11-14"), countersOnDate(t, lc, "2026-11-14")
			require.Positive(t, votes)
			require.Positive(t, counters)
			claimAll(t, lc, tr, r, 300, "2026-11-22T10:00:00Z")
			require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
			require.True(t, queued(t, lc, "2026-11-14"))
			require.Equal(t, 2, chunks(t, lc, "network", "2026-11-14"))

			events := runBlocks(t, lc, "2026-11-22T10:01:00Z", 6)
			require.Equal(t, 2, chunks(t, lc, "network", "2026-11-14"), "claim chunks kept")
			require.True(t, queued(t, lc, "2026-11-14"), "still listed")
			require.Empty(t, ofType(events, types.EventTypeClaimChunksKept))
			p := pruningOf(t, lc.Fixture, "network", "2026-11-14")
			require.Nil(t, p.ClaimChunks, "no claim-chunk pruning progress")
			require.NotNil(t, claimedRewards(t, lc.Fixture, "network", "2026-11-14").Bits)
			if on.votes {
				require.Zero(t, lc.votesOn(t, "2026-11-14"))
				require.Positive(t, p.Votes.FinishedHeight)
			} else {
				require.Equal(t, votes, lc.votesOn(t, "2026-11-14"))
				require.Nil(t, p.Votes)
			}
			if on.counters {
				require.Zero(t, countersOnDate(t, lc, "2026-11-14"))
				require.Positive(t, p.VoteCounters.FinishedHeight)
			} else {
				require.Equal(t, counters, countersOnDate(t, lc, "2026-11-14"))
				require.Nil(t, p.VoteCounters)
			}
			lc.roundTrip(t)
		})
	}
}

// A pruning record's progress of each kind is checked in genesis: on a chain
// whose Nov 14 had its votes, vote counters and claim chunks all pruned, an
// export with one kind's started_height below 1, or its finished_height
// before its started_height, fails validation and import, naming the record
// and the kind.
func TestGenesisPruningProgressChecked(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(300, r, "network.node.lite", 1))
	lc.setConfig(func(c *types.Config) {
		c.Pruning.Votes, c.Pruning.VoteCounters, c.Pruning.ClaimChunks, c.Pruning.Interval = true, true, true, 1
	})
	claimAll(t, lc, tr, r, 300, "2026-11-22T10:00:00Z")
	runBlocks(t, lc, "2026-11-22T10:01:00Z", 2)
	p := pruningOf(t, lc.Fixture, "network", "2026-11-14")
	for _, pr := range []*types.PruningProgress{p.Votes, p.VoteCounters, p.ClaimChunks} {
		require.NotNil(t, pr)
		require.Positive(t, pr.FinishedHeight)
	}
	lc.roundTrip(t)
	for _, kind := range []string{"votes", "vote_counters", "claim_chunks"} {
		for _, c := range []struct {
			name string
			edit func(*types.PruningProgress)
			want string
		}{
			{"started_height 0", func(p *types.PruningProgress) { p.StartedHeight = 0 }, "started_height 0 is below 1"},
			{"finished before started", func(p *types.PruningProgress) { p.StartedHeight = p.FinishedHeight + 1 }, "is before started_height"},
		} {
			t.Run(kind+" "+c.name, func(t *testing.T) {
				gs, err := lc.Keeper.ExportGenesis(lc.Ctx)
				require.NoError(t, err)
				found := false
				for i := range gs.DistributionPruning {
					rec := &gs.DistributionPruning[i]
					if rec.DistributionType != "network" || rec.Day != day(t, "2026-11-14") {
						continue
					}
					pr := map[string]*types.PruningProgress{"votes": rec.Votes, "vote_counters": rec.VoteCounters, "claim_chunks": rec.ClaimChunks}[kind]
					c.edit(pr)
					found = true
				}
				require.True(t, found)
				err = gs.ValidateWithTypes(lc.Keeper.TypeDefinitions())
				require.ErrorContains(t, err, "pruning record of network 2026-11-14: "+kind+": ")
				require.ErrorContains(t, err, c.want)
				_, err = lc.ImportFresh(t, gs, lc.Bank.ModuleBalance())
				require.ErrorContains(t, err, c.want)
			})
		}
	}
}

// claimAll claims a date's n rewards for r, 50 a message (the test
// config's most), one message a
// block a second apart from when.
func claimAll(t *testing.T, lc *liveChain, tr *rewardTree, r string, n int, when string) {
	t.Helper()
	now := at(t, when)
	for first := 0; first < n; first += 50 {
		var idx []int
		for i := first; i < n && i < first+50; i++ {
			idx = append(idx, i)
		}
		_, err := lc.ms.Claim(lc.tx(t, now.Format(time.RFC3339)), tr.claim(r, idx...))
		require.NoError(t, err)
		now = now.Add(time.Second)
	}
}

// prunable counts the votes and counters of network's finalized dates,
// Nov 14 to Nov 17.
func prunable(t *testing.T, lc *liveChain) int {
	t.Helper()
	n := 0
	for _, date := range dates(t, "2026-11-14", "2026-11-17") {
		n += lc.votesOn(t, date) + countersOnDate(t, lc, date)
	}
	return n
}

// With an interval of 10, only blocks whose height is a multiple of 10
// prune, and the blocks between read and write nothing for it; with 1,
// every block does.
func TestPruningInterval(t *testing.T) {
	for _, interval := range []uint32{1, 10} {
		lc := finalizedVotes(t)
		lc.setConfig(func(c *types.Config) {
			c.Pruning.Votes, c.Pruning.VoteCounters = true, true
			c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = interval, 4
		})
		total := prunable(t, lc)
		require.Equal(t, 40, total)
		now := at(t, "2026-11-24T00:30:00Z")
		pruned, multiples := 0, 0
		for i := 0; i < 25; i++ {
			before := prunable(t, lc)
			r := storeReads(t, lc.Fixture, func() { lc.blockAt(t, now) })
			after := prunable(t, lc)
			if lc.height%int64(interval) != 0 {
				require.Equal(t, before, after, "height %d", lc.height)
				require.Zero(t, r.Writes, "height %d", lc.height)
			} else {
				multiples++
				if before > 0 {
					require.Equal(t, min(4, before), before-after, "height %d", lc.height)
					pruned++
				}
			}
			now = now.Add(time.Second)
		}
		if interval == 1 {
			require.Equal(t, 10, pruned, "40 records, 4 a block")
		} else {
			require.Equal(t, multiples, pruned, "every multiple of 10 in 25 blocks")
			require.GreaterOrEqual(t, pruned, 2)
			require.Equal(t, total-4*pruned, prunable(t, lc))
		}
		lc.roundTrip(t)
	}
}

// The limit, for each kind: exactly as many records as the limit finishes a
// distribution in one block; one more leaves it started, not finished, and
// the next block finishes it and starts the next. Before a distribution is
// started its votes are returned; once started, partly or wholly, Votes
// and VoteSummary fail with ErrRecordsPruned. No query reads vote counters of a finalized
// date.
func TestPruningLimitAndProgress(t *testing.T) {
	for _, kind := range []string{"votes", "vote counters"} {
		t.Run(kind+" exactly the limit", func(t *testing.T) {
			lc := finalizedVotes(t)
			lc.setConfig(func(c *types.Config) {
				c.Pruning.Votes, c.Pruning.VoteCounters = kind == "votes", kind == "vote counters"
				c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = 1, 5
			})
			nextBlocks(t, lc, 1)
			p := progressOf(t, lc, kind, "2026-11-14")
			require.Equal(t, p.StartedHeight, p.FinishedHeight, "five records, limit five: finished in one block")
			require.Nil(t, progressOf(t, lc, kind, "2026-11-15"), "not started: the next key was read, nothing deleted")
		})
		t.Run(kind+" one more than the limit", func(t *testing.T) {
			lc := finalizedVotes(t)
			lc.setConfig(func(c *types.Config) {
				c.Pruning.Votes, c.Pruning.VoteCounters = kind == "votes", kind == "vote counters"
				c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = 1, 4
			})
			q := queryServer(lc.Fixture)
			queryFails := func(date string) error {
				if kind == "votes" {
					_, err := q.Votes(lc.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: date, Round: 1})
					// VoteSummary reads the same votes and fails the same way.
					res, serr := q.VoteSummary(lc.Ctx, &types.QueryVoteSummaryRequest{DistributionType: "network", Date: date, Round: 1})
					if err == nil {
						require.NoError(t, serr)
						require.Len(t, res.Roots, 1)
						require.Equal(t, uint32(5), res.Roots[0].VoteCount, "five voters, one root")
					} else {
						require.Nil(t, res)
						require.ErrorIs(t, serr, types.ErrRecordsPruned)
						require.Equal(t, err.Error(), serr.Error())
					}
					return err
				}
				// No query reads a finalized date's counters; read whether
				// their pruning has started from its record.
				p := progressOf(t, lc, kind, date)
				if p != nil {
					return types.ErrRecordsPruned
				}
				return nil
			}
			require.NoError(t, queryFails("2026-11-14"), "not started")
			nextBlocks(t, lc, 1)
			p := progressOf(t, lc, kind, "2026-11-14")
			require.NotNil(t, p)
			require.Zero(t, p.FinishedHeight, "one left: partly pruned")
			require.ErrorIs(t, queryFails("2026-11-14"), types.ErrRecordsPruned, "partly pruned")
			require.NoError(t, queryFails("2026-11-15"), "not started")
			lc.roundTrip(t) // part-pruned export and import
			// The next block finishes Nov 14 and starts Nov 15 (1 + 3).
			nextBlocks(t, lc, 1)
			p = progressOf(t, lc, kind, "2026-11-14")
			require.Equal(t, lc.height, p.FinishedHeight)
			p15 := progressOf(t, lc, kind, "2026-11-15")
			require.Equal(t, lc.height, p15.StartedHeight)
			require.Zero(t, p15.FinishedHeight)
			require.ErrorIs(t, queryFails("2026-11-14"), types.ErrRecordsPruned, "finished")
			lc.roundTrip(t)
		})
	}
}

// progressOf is a date's pruning progress of the kind.
func progressOf(t *testing.T, lc *liveChain, kind, date string) *types.PruningProgress {
	t.Helper()
	p := pruningOf(t, lc.Fixture, "network", date)
	if kind == "votes" {
		return p.Votes
	}
	return p.VoteCounters
}

// Pruning turned off partway leaves a distribution partly pruned, its
// record as it was, through blocks and an export and import; turned on
// again it goes on from where it stopped and finishes.
func TestPruningOffPartwayAndOnAgain(t *testing.T) {
	lc := finalizedVotes(t)
	on := func(c *types.Config) {
		c.Pruning.Votes, c.Pruning.VoteCounters, c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = true, true, 1, 7
	}
	lc.setConfig(on)
	nextBlocks(t, lc, 1)
	// The type's votes go before its counters: Nov 14's 5 votes and 2 of
	// Nov 15's.
	p14 := pruningOf(t, lc.Fixture, "network", "2026-11-14")
	require.Positive(t, p14.Votes.FinishedHeight)
	require.Nil(t, p14.VoteCounters)
	p15 := pruningOf(t, lc.Fixture, "network", "2026-11-15")
	require.Zero(t, p15.Votes.FinishedHeight)
	require.Equal(t, 3, lc.votesOn(t, "2026-11-15"))
	lc.setConfig(func(c *types.Config) { c.Pruning.Votes, c.Pruning.VoteCounters = false, false })
	nextBlocks(t, lc, 5)
	require.Equal(t, p14, pruningOf(t, lc.Fixture, "network", "2026-11-14"))
	require.Equal(t, p15, pruningOf(t, lc.Fixture, "network", "2026-11-15"))
	require.Equal(t, 3, lc.votesOn(t, "2026-11-15"))
	lc.roundTrip(t)
	lc.setConfig(on)
	nextBlocks(t, lc, 6)
	for _, date := range dates(t, "2026-11-14", "2026-11-17") {
		p := pruningOf(t, lc.Fixture, "network", date)
		require.Positive(t, p.Votes.FinishedHeight, date)
		require.Positive(t, p.VoteCounters.FinishedHeight, date)
	}
	require.Zero(t, countersOnDate(t, lc, "2026-11-14"))
	lc.roundTrip(t)
}

// Claim-chunk pruning turned on after distributions have closed prunes
// every one of them, whatever order they closed in: Nov 16 closed before
// Nov 15. With a limit below a date's chunks it is partly pruned, and the
// export and import of that state round-trips.
func TestClaimChunkPruningTurnedOnLater(t *testing.T) {
	r := sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	defs := lc.Keeper.TypeDefinitions()
	t15 := newRewardTree(t, defs, "network", "2026-11-15", fill(600, r, "network.node.lite", 1))
	t16 := newRewardTree(t, defs, "network", "2026-11-16", fill(300, r, "network.node.lite", 1))
	lc.trees["2026-11-15"], lc.trees["2026-11-16"] = t15, t16
	finalizeOn(t, lc, "2026-11-16")
	claimAll(t, lc, t16, r, 300, "2026-11-25T10:00:00Z")
	claimAll(t, lc, t15, r, 600, "2026-11-25T11:00:00Z")
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-15").Status)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-16").Status)
	require.Less(t, lc.dist(t, "2026-11-16").ClosedHeight, lc.dist(t, "2026-11-15").ClosedHeight)
	runBlocks(t, lc, "2026-11-25T12:00:00Z", 3)
	require.Equal(t, 2, queuedCount(t, lc.Fixture), "kept while pruning is off")
	lc.setConfig(func(c *types.Config) {
		c.Pruning.ClaimChunks, c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = true, 1, 2
	})
	// Nov 15 has 3 chunks, Nov 16 2: the first block takes 2 of Nov 15's.
	runBlocks(t, lc, "2026-11-25T13:00:00Z", 1)
	p := pruningOf(t, lc.Fixture, "network", "2026-11-15").ClaimChunks
	require.NotNil(t, p)
	require.Zero(t, p.FinishedHeight)
	require.True(t, queuedToPrune(t, lc.Fixture, "2026-11-15"))
	require.Nil(t, claimedRewards(t, lc.Fixture, "network", "2026-11-15").Bits, "partly pruned: null")
	require.NotNil(t, claimedRewards(t, lc.Fixture, "network", "2026-11-16").Bits, "not started")
	lc.roundTrip(t)
	runBlocks(t, lc, "2026-11-25T14:00:00Z", 2)
	for _, date := range []string{"2026-11-15", "2026-11-16"} {
		require.Positive(t, pruningOf(t, lc.Fixture, "network", date).ClaimChunks.FinishedHeight, date)
		require.False(t, queuedToPrune(t, lc.Fixture, date))
	}
	lc.roundTrip(t)
}
