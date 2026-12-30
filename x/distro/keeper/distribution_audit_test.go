package keeper_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// distributionAudits runs AuditDistribution on every distribution stored in
// ctx, by its key.
func distributionAudits(t *testing.T, f *keepertest.Fixture, ctx context.Context) map[string][]types.AuditProblem {
	t.Helper()
	out := map[string][]types.AuditProblem{}
	require.NoError(t, f.Keeper.Distributions.Walk(ctx, nil, func(key collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		problems, counts, err := f.Keeper.AuditDistribution(ctx, key, d)
		require.NoError(t, err)
		require.Equal(t, recordCounts(t, f, ctx, key.K1(), key.K2()), counts, "%s %s", key.K1(), types.DateFromDay(key.K2()))
		out[key.K1()+" "+types.DateFromDay(key.K2())] = problems
		return false, nil
	}))
	return out
}

// moduleOnly reports whether a problem of the module audit about one
// distribution needs more than that distribution to find: the order of its
// type's dates, or its type record.
func moduleOnly(p types.AuditProblem) bool {
	return p.Code == types.AuditApprovalOrderInvalid || p.Code == types.AuditStaleOrderInvalid ||
		strings.Contains(p.Detail, "has no type record") || strings.Contains(p.Detail, "its type's last_finalized_day")
}

// requireSameProblems checks that each distribution's audit gives the module
// audit's problems about that distribution, those that need only it: every
// problem the distribution audit gives is the module audit's, and every
// problem of the module audit whose detail starts with the distribution is
// the distribution audit's, but for moduleOnly ones.
func requireSameProblems(t *testing.T, module []types.AuditProblem, perDist map[string][]types.AuditProblem) {
	t.Helper()
	left := map[types.AuditProblem]int{}
	for _, p := range module {
		left[p]++
	}
	for where, problems := range perDist {
		var want []types.AuditProblem
		for _, p := range module {
			if (strings.HasPrefix(p.Detail, where+" ") || strings.HasPrefix(p.Detail, where+":")) && !moduleOnly(p) {
				want = append(want, p)
			}
		}
		for _, p := range problems {
			require.Positive(t, left[p], "%s: %v is not the module audit's", where, p)
			left[p]--
		}
		for _, p := range want {
			require.Contains(t, problems, p, where)
		}
	}
}

// recordCounts counts the records stored under a type and date by walking
// every record of each kind.
func recordCounts(t *testing.T, f *keepertest.Fixture, ctx context.Context, typ string, day uint32) types.DistributionRecordCounts {
	t.Helper()
	k := f.Keeper
	var n types.DistributionRecordCounts
	is := func(a string, b uint32) bool { return a == typ && b == day }
	require.NoError(t, k.DistributionRounds.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint32], _ types.DistributionRound) (bool, error) {
		if is(key.K1(), key.K2()) {
			n.RoundCount++
		}
		return false, nil
	}))
	require.NoError(t, k.CandidateRoots.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, []byte], _ types.CandidateRoot) (bool, error) {
		if is(key.K1(), key.K2()) {
			n.CandidateRootCount++
		}
		return false, nil
	}))
	require.NoError(t, k.Votes.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, string], _ types.Vote) (bool, error) {
		if is(key.K1(), key.K2()) {
			n.VoteCount++
		}
		return false, nil
	}))
	require.NoError(t, k.VoteCounters.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, string], _ types.VoteCounter) (bool, error) {
		if is(key.K1(), key.K2()) {
			n.VoteCounterCount++
		}
		return false, nil
	}))
	require.NoError(t, k.Tallies.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint32], _ types.Tally) (bool, error) {
		if is(key.K1(), key.K2()) {
			n.TallyCount++
		}
		return false, nil
	}))
	require.NoError(t, k.RootTallies.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, []byte], _ types.RootTally) (bool, error) {
		if is(key.K1(), key.K2()) {
			n.RootTallyCount++
		}
		return false, nil
	}))
	require.NoError(t, k.ChallengesByDistribution.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint64]) (bool, error) {
		if is(key.K1(), key.K2()) {
			n.ChallengeCount++
		}
		return false, nil
	}))
	require.NoError(t, k.ClaimChunks.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint64], _ types.ClaimChunk) (bool, error) {
		if is(key.K1(), key.K2()) {
			n.ClaimChunkCount++
		}
		return false, nil
	}))
	return n
}

// The module audit and each distribution's audit share their checks of one
// distribution: on populatedChain's state, clean and with each damage of
// auditDamages, a distribution's audit gives exactly the module audit's
// problems about it, but for those that need more than one distribution,
// and the damage made to one distribution is reported by that
// distribution's audit. Each distribution's record counts are the records
// stored under its type and date.
func TestDistributionAuditIsModuleAudit(t *testing.T) {
	p := populatedChain(t)
	gs, err := p.Keeper.ExportGenesis(p.Ctx)
	require.NoError(t, err)

	module, err := p.Keeper.Audit(p.Ctx)
	require.NoError(t, err)
	require.Empty(t, module)
	for where, problems := range distributionAudits(t, p.Fixture, p.Ctx) {
		require.Empty(t, problems, where)
	}

	// The distribution each damage is made to, when it is one.
	damaged := map[string]string{
		"distribution under another key":                                       "network 2026-11-15",
		"a lost claim chunk":                                                   "network 2026-11-15",
		"claims record removed":                                                "network 2026-11-15",
		"claims record on a voting date":                                       "staking 2026-11-15",
		"claims record count":                                                  "network 2026-11-15",
		"pruning record removed":                                               "network 2026-11-14",
		"pruning record finished too early":                                    "network 2026-11-14",
		"ClaimChunksToPrune entry of a FINALIZED date":                         "network 2026-11-15",
		"round record removed":                                                 "network 2026-11-15",
		"tally removed":                                                        "network 2026-11-15",
		"candidate root under another key":                                     "network 2026-11-15",
		"vote counter under another key":                                       "network 2026-11-15",
		"challenge index entry with no challenge":                              "network 2026-11-15",
		"open_challenge_count too high":                                        "network 2026-11-15",
		"open_challenge_count too low":                                         "network 2026-11-17",
		"challenge OPEN on a FINALIZED date":                                   "network 2026-11-15",
		"challenge OPEN on a FINALIZED date, with another id":                  "network 2026-11-15",
		"challenge UNDER_REVIEW on a CLOSED date":                              "network 2026-11-14",
		"CLOSED with claim chunks left, not in ClaimChunksToPrune":             "network 2026-11-14",
		"claims record under another key, on a STALE date":                     "network 2026-11-17",
		"claims record under another key, of a distribution under another key": "network 2026-11-15",
	}
	// The damages to records of a date with no distribution: only the
	// module audit finds them.
	moduleOnlyDamages := map[string]bool{
		"approved round with no distribution and no tally": true,
		"round with no distribution under another key":     true,
		"vote with no distribution under another key":      true,
	}
	for _, c := range auditDamages() {
		t.Run(c.name, func(t *testing.T) {
			f := importGenesis(t, p.liveChain, gs)
			ctx, _ := f.Ctx.CacheContext()
			c.damage(t, f, ctx)
			module, err := f.Keeper.Audit(ctx)
			require.NoError(t, err)
			require.NotEmpty(t, module)
			perDist := distributionAudits(t, f, ctx)
			requireSameProblems(t, module, perDist)
			if where, ok := damaged[c.name]; ok {
				found := false
				for _, p := range perDist[where] {
					found = found || (p.Code == c.code && strings.Contains(p.Detail, c.record))
				}
				require.True(t, found, "%s's audit: %v", where, perDist[where])
			}
			if moduleOnlyDamages[c.name] {
				for where, problems := range perDist {
					for _, p := range problems {
						require.False(t, p.Code == c.code && strings.Contains(p.Detail, c.record), "%s's audit: %v", where, p)
					}
				}
				found := false
				for _, p := range module {
					found = found || (p.Code == c.code && strings.Contains(p.Detail, c.record))
				}
				require.True(t, found, "the module audit: %v", module)
			}
			if c.name == "vote under another key" {
				found := false
				for _, problems := range perDist {
					for _, p := range problems {
						found = found || (p.Code == types.AuditRecordMismatch && strings.HasPrefix(p.Detail, "vote of "))
					}
				}
				require.True(t, found, "a distribution's audit reports the vote")
			}
		})
	}
}

// The DistributionAudit query: for each of populatedChain's distributions,
// the height, the type and date, no problem, the records stored under its
// type and date, counted, and its pruning record as stored, null kinds for
// none. The chain has pruning not started, in part and finished. A damaged
// distribution's problems are listed, sorted, with their count. A date with
// no distribution fails with ErrDistributionNotFound.
func TestDistributionAuditQuery(t *testing.T) {
	p := populatedChain(t)
	q := onQuerier(p.Fixture)
	seen := map[string]bool{}
	state := func(pr *types.PruningProgress) string {
		switch {
		case pr == nil:
			return "not started"
		case pr.FinishedHeight == 0:
			return "partial"
		default:
			return "finished"
		}
	}
	checkAll := func() {
		t.Helper()
		require.NoError(t, p.Keeper.Distributions.Walk(p.Ctx, nil, func(key collections.Pair[string, uint32], d types.Distribution) (bool, error) {
			date := types.DateFromDay(key.K2())
			res, err := q.DistributionAudit(p.Ctx, &types.QueryDistributionAuditRequest{DistributionType: key.K1(), Date: date})
			require.NoError(t, err)
			require.Equal(t, p.Ctx.BlockHeight(), res.Height)
			require.Equal(t, key.K1(), res.DistributionType)
			require.Equal(t, date, res.Date)
			require.Zero(t, res.ProblemCount, "%s %s: %v", key.K1(), date, res.Problems)
			require.NotNil(t, res.Problems)
			require.Empty(t, res.Problems)
			require.Equal(t, recordCounts(t, p.Fixture, p.Ctx, key.K1(), key.K2()), res.RecordCounts)
			want := types.DistributionPruningProgress{}
			if pr, err := p.Keeper.DistributionPruning.Get(p.Ctx, key); err == nil {
				want = types.DistributionPruningProgress{Votes: pr.Votes, VoteCounters: pr.VoteCounters, ClaimChunks: pr.ClaimChunks}
			}
			require.Equal(t, want, res.Pruning)
			for _, pr := range []*types.PruningProgress{res.Pruning.Votes, res.Pruning.VoteCounters, res.Pruning.ClaimChunks} {
				seen[state(pr)] = true
			}
			if res.Pruning.Votes != nil && res.Pruning.Votes.FinishedHeight > 0 {
				require.Zero(t, res.RecordCounts.VoteCount, "votes pruned")
			}
			return false, nil
		}))
	}
	checkAll()
	require.Equal(t, map[string]bool{"not started": true, "partial": true}, seen)
	// Later blocks finish pruning what has started.
	for i := 0; i < 48 && !seen["finished"]; i++ {
		p.blockAt(t, p.Ctx.BlockTime().Add(time.Hour))
		checkAll()
	}
	require.True(t, seen["finished"])

	// A damaged distribution: a lost claim chunk and a removed tally.
	ctx, _ := p.Ctx.CacheContext()
	d15 := day(t, "2026-11-15")
	require.NoError(t, p.Keeper.ClaimChunks.Remove(ctx, collections.Join3("network", d15, uint64(0))))
	require.NoError(t, p.Keeper.Tallies.Remove(ctx, collections.Join3("network", d15, uint32(1))))
	res, err := q.DistributionAudit(ctx, &types.QueryDistributionAuditRequest{DistributionType: "network", Date: "2026-11-15"})
	require.NoError(t, err)
	require.Equal(t, uint64(len(res.Problems)), res.ProblemCount)
	require.Equal(t, []string{types.AuditClaimChunksMismatch, types.AuditTallyMismatch}, []string{res.Problems[0].Code, res.Problems[len(res.Problems)-1].Code})
	module, err := p.Keeper.Audit(ctx)
	require.NoError(t, err)
	for _, pr := range res.Problems {
		require.Contains(t, module, pr)
	}

	_, err = q.DistributionAudit(p.Ctx, &types.QueryDistributionAuditRequest{DistributionType: "network", Date: "2027-06-01"})
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.DistributionAudit(p.Ctx, &types.QueryDistributionAuditRequest{DistributionType: "network", Date: "June"})
	require.ErrorIs(t, err, types.ErrInvalidDate)
}

// A CLOSED distribution whose claim chunk pruning has not started has
// exactly as many bits set as it has rewards: a lost chunk is
// claim_chunks_mismatch, from either audit. Once pruning of its chunks has
// started, chunks may be gone, and the bits are not counted.
func TestClosedDistributionLostClaimChunk(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusClosed, d.Status)
	key := collections.Join("network", d.Day)
	has, err := lc.Keeper.DistributionPruning.Has(lc.Ctx, key)
	require.NoError(t, err)
	require.False(t, has, "pruning has not started")
	q := onQuerier(lc.Fixture)
	res, err := q.DistributionAudit(lc.Ctx, &types.QueryDistributionAuditRequest{DistributionType: "network", Date: "2026-11-14"})
	require.NoError(t, err)
	require.Empty(t, res.Problems)
	require.Equal(t, uint64(1), res.RecordCounts.ClaimChunkCount)

	lost, _ := lc.Ctx.CacheContext()
	require.NoError(t, lc.Keeper.ClaimChunks.Remove(lost, collections.Join3("network", d.Day, uint64(0))))
	want := types.AuditProblem{Code: types.AuditClaimChunksMismatch,
		Detail: "network 2026-11-14: its claim chunks have 0 bits set below its 3 rewards (a faulty chunk: false), its claims record 3"}
	res, err = q.DistributionAudit(lost, &types.QueryDistributionAuditRequest{DistributionType: "network", Date: "2026-11-14"})
	require.NoError(t, err)
	require.Contains(t, res.Problems, want)
	require.Zero(t, res.RecordCounts.ClaimChunkCount)
	module, err := lc.Keeper.Audit(lost)
	require.NoError(t, err)
	require.Contains(t, module, want)

	// Pruning of its chunks started: the bits are not counted.
	started, _ := lost.CacheContext()
	require.NoError(t, lc.Keeper.DistributionPruning.Set(started, key, types.DistributionPruning{DistributionType: "network", Day: d.Day,
		ClaimChunks: &types.PruningProgress{StartedHeight: lc.Ctx.BlockHeight()}}))
	problems, _, err := lc.Keeper.AuditDistribution(started, key, d)
	require.NoError(t, err)
	for _, p := range problems {
		require.NotEqual(t, types.AuditClaimChunksMismatch, p.Code, "%v", p)
	}
}

// The audits only read, and stop with the context's error once it is
// cancelled.
func TestDistributionAuditReadsOnly(t *testing.T) {
	p := populatedChain(t)
	key := collections.Join("network", day(t, "2026-11-14"))
	d, err := p.Keeper.Distributions.Get(p.Ctx, key)
	require.NoError(t, err)
	require.Empty(t, storeOps(t, p.Fixture, func() {
		_, _, err := p.Keeper.AuditDistribution(p.Ctx, key, d)
		require.NoError(t, err)
		_, err = p.Keeper.Audit(p.Ctx)
		require.NoError(t, err)
	}))
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := p.Ctx.WithContext(parent)
	_, _, err = p.Keeper.AuditDistribution(ctx, key, d)
	require.ErrorIs(t, err, context.Canceled)
	_, err = p.Keeper.Audit(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

// The DistributionAudit query gives the distribution's pruning record as
// stored, each of its three parts its own: votes, vote counters and claim
// chunks, here each different.
func TestDistributionAuditPruningParts(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	d := lc.dist(t, "2026-11-14")
	ctx, _ := lc.Ctx.CacheContext()
	pr := types.DistributionPruning{DistributionType: "network", Day: d.Day,
		Votes:        &types.PruningProgress{StartedHeight: 11, FinishedHeight: 12},
		VoteCounters: &types.PruningProgress{StartedHeight: 13},
		ClaimChunks:  &types.PruningProgress{StartedHeight: 14, FinishedHeight: 15},
	}
	require.NoError(t, lc.Keeper.DistributionPruning.Set(ctx, collections.Join("network", d.Day), pr))
	res, err := onQuerier(lc.Fixture).DistributionAudit(ctx, &types.QueryDistributionAuditRequest{DistributionType: "network", Date: "2026-11-14"})
	require.NoError(t, err)
	require.Equal(t, types.DistributionPruningProgress{Votes: pr.Votes, VoteCounters: pr.VoteCounters, ClaimChunks: pr.ClaimChunks}, res.Pruning)
}

// A CLOSED distribution's claim chunks, while their pruning has not
// started, are compared with its reward count R, not with its claims
// record: a claims record that says fewer than R claimed, with exactly that
// many bits set, is still claim_chunks_mismatch.
func TestClosedDistributionChunksComparedWithR(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusClosed, d.Status)
	key := collections.Join("network", d.Day)
	has, err := lc.Keeper.DistributionPruning.Has(lc.Ctx, key)
	require.NoError(t, err)
	require.False(t, has, "pruning has not started")

	ctx, _ := lc.Ctx.CacheContext()
	c := lc.claims(t, "2026-11-14")
	c.ClaimedRewardCount = 2
	require.NoError(t, lc.Keeper.DistributionClaims.Set(ctx, key, c))
	chunk, ok := chunkOf(t, lc, "network", "2026-11-14", 0)
	require.True(t, ok)
	chunk.Bits = append([]byte(nil), chunk.Bits...)
	_, i, mask := types.ChunkOf(2)
	chunk.Bits[i] &^= mask
	require.NoError(t, lc.Keeper.ClaimChunks.Set(ctx, collections.Join3("network", d.Day, uint64(0)), chunk))

	want := types.AuditProblem{Code: types.AuditClaimChunksMismatch,
		Detail: "network 2026-11-14: its claim chunks have 2 bits set below its 3 rewards (a faulty chunk: false), its claims record 2"}
	problems, _, err := lc.Keeper.AuditDistribution(ctx, key, d)
	require.NoError(t, err)
	require.Contains(t, problems, want)
	module, err := lc.Keeper.Audit(ctx)
	require.NoError(t, err)
	require.Contains(t, module, want)
}

// A distribution stored under another date's key gets only the checks of
// its keys: its own fields cannot be trusted, so they are not judged. Here
// its fields are also wrong for its status, its open challenges and its
// tally time, and the only problem is the key's.
func TestDistributionUnderWrongKeyOnlyKeyChecked(t *testing.T) {
	p := populatedChain(t)
	ctx, _ := p.Ctx.CacheContext()
	key := collections.Join("network", day(t, "2026-11-15"))
	d, err := p.Keeper.Distributions.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, types.StatusFinalized, d.Status)
	d.Day++
	d.ClosedHeight = 9
	d.FinalizationBlocked = true
	d.OpenChallengeCount = 3
	d.NextTallyTime = types.TimeRef(at(t, "2026-11-30T00:00:00Z"))
	require.NoError(t, p.Keeper.Distributions.Set(ctx, key, d))

	problems, _, err := p.Keeper.AuditDistribution(ctx, key, d)
	require.NoError(t, err)
	require.Len(t, problems, 1, "%v", problems)
	require.Equal(t, types.AuditRecordMismatch, problems[0].Code)
	require.Contains(t, problems[0].Detail, fmt.Sprintf("distribution network/%d is stored under network/%d", d.Day, key.K2()))

	res, err := onQuerier(p.Fixture).DistributionAudit(ctx, &types.QueryDistributionAuditRequest{DistributionType: "network", Date: "2026-11-15"})
	require.NoError(t, err)
	require.Equal(t, problems, res.Problems)
}
