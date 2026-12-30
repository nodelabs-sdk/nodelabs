package keeper_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// voteSummary is VoteSummary of network voteDate in a round.
func voteSummary(f *keepertest.Fixture, ctx sdk.Context, date string, round uint32) (*types.QueryVoteSummaryResponse, error) {
	return queryServer(f).VoteSummary(ctx, &types.QueryVoteSummaryRequest{DistributionType: "network", Date: date, Round: round})
}

// requireSummaryMatchesVotes checks a round's summary against its Votes:
// each root's count and operators are its votes', and the counts add up.
func requireSummaryMatchesVotes(t *testing.T, f *keepertest.Fixture, date string, round uint32, s *types.QueryVoteSummaryResponse) {
	t.Helper()
	votes, err := queryServer(f).Votes(f.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: date, Round: round,
		Pagination: &query.PageRequest{Limit: 1000}})
	require.NoError(t, err)
	byRoot := map[string][]string{}
	for _, v := range votes.Votes {
		byRoot[string(v.Root)] = append(byRoot[string(v.Root)], v.Operator)
	}
	require.Len(t, s.Roots, len(byRoot))
	total := uint32(0)
	for _, r := range s.Roots {
		require.Equal(t, byRoot[string(r.Root)], r.Operators, "root %x", r.Root)
		require.Equal(t, uint32(len(r.Operators)), r.VoteCount)
		require.True(t, slices.IsSorted(r.Operators), "operators in order")
		total += r.VoteCount
	}
	require.Equal(t, uint32(len(votes.Votes)), total)
}

// VoteSummary groups a round's current votes by root: no votes is an empty
// list; roots come by vote count, highest first, then by root; each lists
// its operators in order; an operator that changed its vote counts once,
// for its new root; a vote counts whatever its operator's weight. Round 0,
// a round that has not opened and an unknown date fail as Votes does.
func TestVoteSummary(t *testing.T) {
	tf := newTallyFixture(t)
	f := tf.Fixture

	res, err := voteSummary(f, f.Ctx, voteDate, 1)
	require.NoError(t, err)
	require.Equal(t, &types.QueryVoteSummaryResponse{DistributionType: "network", Date: voteDate, Round: 1, Roots: []types.RootVoteSummary{}}, res, "no votes")

	_, err = voteSummary(f, f.Ctx, voteDate, 0)
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	_, err = voteSummary(f, f.Ctx, voteDate, 2)
	require.Equal(t, codes.NotFound, status.Code(err), "a round that has not opened: %v", err)
	_, err = voteSummary(f, f.Ctx, "2026-12-30", 1)
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = voteSummary(f, f.Ctx, "2026-11-1", 1)
	require.ErrorIs(t, err, types.ErrInvalidDate)

	// One root, from a voter with weight.
	a := tf.voterWith(t, 600, 600)
	tf.cast(t, a, "A")
	res, err = voteSummary(f, f.Ctx, voteDate, 1)
	require.NoError(t, err)
	require.Equal(t, []types.RootVoteSummary{{Root: rootOf(a, "A"), VoteCount: 1, Operators: []string{a.operator}}}, res.Roots)
	requireSummaryMatchesVotes(t, f, voteDate, 1, res)

	// Several, and two with the same count; c and d have no weight.
	b, c, d := tf.voterWith(t, 400, 400), tf.newVoter(t), tf.newVoter(t)
	tf.cast(t, b, "A")
	tf.cast(t, c, "B")
	tf.cast(t, d, "C")
	res, err = voteSummary(f, f.Ctx, voteDate, 1)
	require.NoError(t, err)
	require.Len(t, res.Roots, 3)
	require.Equal(t, rootOf(a, "A"), res.Roots[0].Root)
	require.Equal(t, uint32(2), res.Roots[0].VoteCount)
	require.Equal(t, uint32(1), res.Roots[1].VoteCount)
	require.Equal(t, uint32(1), res.Roots[2].VoteCount)
	require.Negative(t, bytes.Compare(res.Roots[1].Root, res.Roots[2].Root), "the same count: by root")
	require.ElementsMatch(t, [][]byte{rootOf(c, "B"), rootOf(d, "C")}, [][]byte{res.Roots[1].Root, res.Roots[2].Root})
	requireSummaryMatchesVotes(t, f, voteDate, 1, res)

	// a changes its vote to C: A has b alone, C has a and d.
	tf.cast(t, a, "C")
	res, err = voteSummary(f, f.Ctx, voteDate, 1)
	require.NoError(t, err)
	require.Equal(t, rootOf(a, "C"), res.Roots[0].Root)
	require.Equal(t, uint32(2), res.Roots[0].VoteCount)
	require.ElementsMatch(t, []string{a.operator, d.operator}, res.Roots[0].Operators)
	requireSummaryMatchesVotes(t, f, voteDate, 1, res)
	for _, r := range res.Roots {
		if bytes.Equal(r.Root, rootOf(a, "A")) {
			require.Equal(t, []string{b.operator}, r.Operators, "a counts once, for its new root")
		}
	}

	// It is the same at a later block, and the same as a vote with no
	// weight would give to a tally: a vote counts in the summary whatever
	// its weight.
	tf.License.Set(b.operator, 0)
	res2, err := voteSummary(f, f.Ctx, voteDate, 1)
	require.NoError(t, err)
	require.Equal(t, res, res2)
}

// VoteSummary of an earlier round: network Nov 14 is approved in round 1,
// made STALE by an upheld challenge, reset and approved again in round 2
// with another root. Each round's summary has its own votes.
func TestVoteSummaryEarlierRound(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 2)
	lc.rootSuffix = "/again"
	lc.untilApproved(t, "2026-11-15T00:00:02Z", "2026-11-19T00:00:00Z", "2026-11-14")
	ctx := lc.tx(t, "2026-11-18T02:00:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-14"))
	require.NoError(t, lc.reset(ctx, "2026-11-14"))
	d := lc.untilApproved(t, "2026-11-18T03:00:02Z", "2026-11-24T00:00:00Z", "2026-11-14")
	require.Equal(t, uint32(2), d.Round)

	for round := uint32(1); round <= 2; round++ {
		res, err := voteSummary(lc.Fixture, lc.Ctx, "2026-11-14", round)
		require.NoError(t, err)
		require.Len(t, res.Roots, 1, "round %d", round)
		require.Equal(t, uint32(2), res.Roots[0].VoteCount)
		require.Equal(t, round, res.Round)
		requireSummaryMatchesVotes(t, lc.Fixture, "2026-11-14", round, res)
	}
	one, err := voteSummary(lc.Fixture, lc.Ctx, "2026-11-14", 1)
	require.NoError(t, err)
	two, err := voteSummary(lc.Fixture, lc.Ctx, "2026-11-14", 2)
	require.NoError(t, err)
	require.NotEqual(t, one.Roots[0].Root, two.Roots[0].Root, "each round's own root")
	_, err = voteSummary(lc.Fixture, lc.Ctx, "2026-11-14", 3)
	require.Equal(t, codes.NotFound, status.Code(err))
}

// previewThenTally previews network date's tally on a node with every
// query on, checks that the preview wrote nothing and emitted nothing, then
// runs the chain to its real tally with tally and checks that the tally
// found what the preview did: the passing or blocked root, every reason,
// the voter groups with their eligible totals and every root's tally.
func previewThenTally(t *testing.T, f *keepertest.Fixture, date string, tally func()) *types.QueryTallyPreviewResponse {
	t.Helper()
	require.NoError(t, f.Keeper.SetQueryOptions(allOn))
	before := storeDump(t, f, f.Ctx)
	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	prev, err := keeper.NewQuerier(f.Keeper).TallyPreview(ctx, &types.QueryTallyPreviewRequest{DistributionType: "network", Date: date})
	require.NoError(t, err)
	require.Empty(t, ctx.EventManager().Events(), "a preview emits nothing")
	require.Equal(t, before, storeDump(t, f, f.Ctx), "a preview writes nothing")
	require.Equal(t, f.Ctx.BlockHeight(), prev.Height)
	require.Equal(t, "network", prev.DistributionType)
	require.Equal(t, date, prev.Date)
	require.NotNil(t, prev.BlockedReasons)
	require.True(t, slices.IsSortedFunc(prev.RootTallies, func(a, b types.RootTallyItem) int {
		if a.VoteCount != b.VoteCount {
			return int(b.VoteCount) - int(a.VoteCount)
		}
		return bytes.Compare(a.Root, b.Root)
	}), "by vote count, then root")

	f.Logs.Reset()
	tally()
	rec, err := f.Keeper.Tallies.Get(f.Ctx, collections.Join3("network", day(t, date), prev.Round))
	require.NoError(t, err, "the round was tallied")
	// A tally with blocked reasons writes one line to the node's log, with
	// those reasons and what explains them; one with none writes none.
	var lines []logLine
	for _, l := range blockedLogsAt(t, f, keeper.LogStepTally) {
		if l.Date == date {
			lines = append(lines, l)
		}
	}
	if len(rec.BlockedReasons) == 0 {
		require.Empty(t, lines)
	} else {
		require.NotEmpty(t, lines)
		l := lines[len(lines)-1]
		require.Equal(t, "error", l.Level)
		require.Equal(t, strings.Join(rec.BlockedReasons, ","), l.Reasons)
		require.Equal(t, rec.Round, l.Round)
		require.NotEmpty(t, l.Detail)
		if len(rec.BlockedRoot) > 0 {
			require.True(t, strings.HasPrefix(l.Detail, "blocked_root "+hex.EncodeToString(rec.BlockedRoot)), l.Detail)
		}
	}
	if rec.Approved {
		require.Equal(t, rec.ApprovedRoot, prev.PassingRoot)
	} else {
		require.Empty(t, prev.PassingRoot)
	}
	require.Equal(t, rec.BlockedRoot, prev.BlockedRoot)
	require.Equal(t, append([]string{}, rec.BlockedReasons...), prev.BlockedReasons)
	require.Equal(t, rec.VoterGroups, prev.VoterGroups)
	rts, err := queryServer(f).RootTallies(f.Ctx, &types.QueryRootTalliesRequest{DistributionType: "network", Date: date, Round: prev.Round,
		Pagination: &query.PageRequest{Limit: 1000}})
	require.NoError(t, err)
	byRoot := slices.Clone(prev.RootTallies)
	slices.SortFunc(byRoot, func(a, b types.RootTallyItem) int { return bytes.Compare(a.Root, b.Root) })
	require.Equal(t, rts.RootTallies, byRoot)
	return prev
}

// previewChain is a live chain from 2026-11-14 whose network allocation is
// 10 units, with four voters of equal weight voting network Nov 14 in the
// block at Nov 15 00:00:02: label gives each voter's root label, and
// totalsOf(7, 3) its totals.
func previewChain(t *testing.T, labels ...string) *liveChain {
	t.Helper()
	lc := newLiveChain(t, "2026-11-14", 4)
	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(10))}
	lc.noVotes = true
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	for i, label := range labels {
		_, err := lc.voteFor(t, lc.Ctx, lc.voters[i], "2026-11-14", label, totalsOf(7, 3)...)
		require.NoError(t, err)
	}
	return lc
}

// runToTally runs the chain to network Nov 14's first tally.
func (lc *liveChain) runToTally(t *testing.T) func() {
	return func() {
		lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:02Z"), time.Hour, nil)
		lc.blockAtString(t, "2026-11-18T00:00:02Z")
	}
}

// TallyPreview finds what the real tally then finds, in each case: no root
// with enough support; one that passes; one blocked for each reason. The
// preview is made in the voting period, days before the tally is due.
func TestTallyPreviewMatchesTally(t *testing.T) {
	t.Run("no root with enough support", func(t *testing.T) {
		lc := previewChain(t, "a", "a", "b", "b")
		prev := previewThenTally(t, lc.Fixture, "2026-11-14", lc.runToTally(t))
		require.Empty(t, prev.PassingRoot)
		require.Empty(t, prev.BlockedRoot)
		require.Empty(t, prev.BlockedReasons)
		require.Len(t, prev.RootTallies, 2)
	})
	t.Run("passes", func(t *testing.T) {
		lc := previewChain(t, "a", "a", "a", "b")
		prev := previewThenTally(t, lc.Fixture, "2026-11-14", lc.runToTally(t))
		require.Len(t, prev.PassingRoot, 32)
		require.Empty(t, prev.BlockedReasons)
		require.Equal(t, uint32(3), prev.RootTallies[0].VoteCount)
		require.Equal(t, prev.PassingRoot, prev.RootTallies[0].Root)
		require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
	})

	// Each reason is written as the text an indexer reads; previewThenTally
	// checks the preview's reasons are the stored tally's.
	for name, c := range map[string]struct {
		reason string
		change func(t *testing.T, lc *liveChain)
	}{
		"allocation_exceeded": {"allocation_exceeded", func(t *testing.T, lc *liveChain) {
			lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
		}},
		"limit_unavailable": {"limit_unavailable", func(t *testing.T, lc *liveChain) {
			lc.Rules.Before = failWith(errors.New("rules broken"))
		}},
		"summary_check_unavailable": {"summary_check_unavailable", func(t *testing.T, lc *liveChain) {
			withSummaryCheck(lc, failingChecks()["error"].check)
		}},
		// The network's own reasons, as its summary check gave them.
		"a network's reason": {summaryReasons[1], func(t *testing.T, lc *liveChain) {
			withSummaryCheck(lc, refuseAll)
		}},
		"wrong_tree_format": {"wrong_tree_format", func(t *testing.T, lc *liveChain) {
			supportFormats(t, 1, 2)
			lc.SetTreeFormats(types.TreeFormats{{Number: 1, EffectiveDay: 0}, {Number: 2, EffectiveDay: day(t, "2026-11-14")}})
			lc.ms = newMsgServer(lc.Fixture)
		}},
		"invalid_voter_groups": {"invalid_voter_groups", func(t *testing.T, lc *liveChain) {
			g := keepertest.TestVoterGroups()
			g.License.Threshold = math.LegacyMustNewDecFromStr("0.5")
			g.Validator.Threshold = math.LegacyMustNewDecFromStr("0.5")
			lc.Keeper = keeper.WithVoterGroupsForTest(lc.Keeper, g)
			lc.ms = newMsgServer(lc.Fixture)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			lc := previewChain(t, "a", "a", "a", "b")
			c.change(t, lc)
			prev := previewThenTally(t, lc.Fixture, "2026-11-14", lc.runToTally(t))
			require.Empty(t, prev.PassingRoot)
			require.Contains(t, prev.BlockedReasons, c.reason)
			if c.reason != "invalid_voter_groups" {
				require.Len(t, prev.BlockedRoot, 32)
			}
			require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
		})
	}

	// Network Nov 15 is voted under algorithm 2, which the code gives it
	// from Nov 15; then an upgrade moves algorithm 2 to Nov 16, so the code
	// gives Nov 15 algorithm 1. The start-up checks would stop such a node,
	// so the test marks them run.
	t.Run("wrong_algorithm", func(t *testing.T) {
		lc := algorithmChain(t, "2026-11-15")
		runUntil(t, lc, "2026-11-15", types.StatusVoting)
		lc.noVotes = true
		require.Positive(t, lc.votesOn(t, "2026-11-15"))
		a1, a2 := twoAlgorithms(t, lc.Types, "2026-11-15")
		a2.EffectiveDay = day(t, "2026-11-16")
		lc.SetAlgorithms(a1, a2)
		lc.ms = newMsgServer(lc.Fixture)
		keeper.MarkStartupCheckedForTest(lc.Keeper)
		prev := previewThenTally(t, lc.Fixture, "2026-11-15", func() {
			now := lc.Ctx.BlockTime()
			for i := 0; i < 24*14 && !lc.hasTallyRecord(t, "2026-11-15"); i++ {
				now = now.Add(time.Hour)
				lc.blockAt(t, now)
			}
		})
		require.Empty(t, prev.PassingRoot)
		require.Contains(t, prev.BlockedReasons, "wrong_algorithm")
	})
	t.Run("wrong_snapshot_height", func(t *testing.T) {
		tf := newTallyFixture(t)
		a := tf.voterWith(t, 1000, 1000)
		tf.castMsg(t, votetest.Seal(votetest.New(a.agent, "network", voteDate, 1, 1, voteSnapshot+1, "R",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3))
		prev := previewThenTally(t, tf.Fixture, voteDate, func() { tf.blockAt(t, firstTally) })
		require.Equal(t, []string{"wrong_snapshot_height"}, prev.BlockedReasons)
	})
	t.Run("candidate_root_mismatch", func(t *testing.T) {
		tf := newTallyFixture(t)
		a := tf.voterWith(t, 1000, 1000)
		tf.cast(t, a, "R")
		key := collections.Join4("network", day(t, voteDate), uint32(1), rootOf(a, "R"))
		vr, err := tf.Keeper.CandidateRoots.Get(tf.Ctx, key)
		require.NoError(t, err)
		vr.SummaryRoot = votetest.Word("another summary root")
		require.NoError(t, tf.Keeper.CandidateRoots.Set(tf.Ctx, key, vr))

		// In a block, where the tally counts the mismatch as a metric, a
		// preview counts nothing.
		inBlockExecution(tf.Fixture)
		sink := useMetricsSink(t)
		_, err = onQuerier(tf.Fixture).TallyPreview(tf.Ctx, &types.QueryTallyPreviewRequest{DistributionType: "network", Date: voteDate})
		require.NoError(t, err)
		require.Empty(t, keysWithPrefix(sink, types.ModuleName+"."), "a preview in a block moves no metric")

		prev := previewThenTally(t, tf.Fixture, voteDate, func() { tf.blockAt(t, firstTally) })
		require.Equal(t, rootOf(a, "R"), prev.BlockedRoot)
		require.Equal(t, []string{types.TallyCandidateRootMismatch}, prev.BlockedReasons)
		requireCounter(t, sink, 1, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "candidate_root")...)
	})
}

// A root whose votes have no weight in any enabled group is not in a
// preview's root_tallies, next to one that has weight; VoteSummary still
// lists it, with its vote.
func TestTallyPreviewLeavesOutRootsWithNoWeight(t *testing.T) {
	tf := newTallyFixture(t)
	a, c := tf.voterWith(t, 1000, 1000), tf.newVoter(t)
	tf.cast(t, a, "R")
	tf.cast(t, c, "Z")

	prev, err := onQuerier(tf.Fixture).TallyPreview(tf.Ctx, &types.QueryTallyPreviewRequest{DistributionType: "network", Date: voteDate})
	require.NoError(t, err)
	require.Len(t, prev.RootTallies, 1, "the root with no weight is not listed")
	require.Equal(t, rootOf(a, "R"), prev.RootTallies[0].Root)
	require.Equal(t, rootOf(a, "R"), prev.PassingRoot)

	s, err := voteSummary(tf.Fixture, tf.Ctx, voteDate, 1)
	require.NoError(t, err)
	require.Len(t, s.Roots, 2)
	require.ElementsMatch(t, [][]byte{rootOf(a, "R"), rootOf(c, "Z")}, [][]byte{s.Roots[0].Root, s.Roots[1].Root})
}

// A preview answers for a VOTING date whose tally is not due: one in its
// voting period, a paused one, and one waiting on an earlier date. Every
// other status, an unknown date and an unknown type fail. A preview moves
// no metric, even in a block, where a tally does.
func TestTallyPreviewStatuses(t *testing.T) {
	tf := newTallyFixture(t)
	f := tf.Fixture
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	q := onQuerier(f)
	preview := func(ctx sdk.Context, date string) (*types.QueryTallyPreviewResponse, error) {
		return q.TallyPreview(ctx, &types.QueryTallyPreviewRequest{DistributionType: "network", Date: date})
	}

	// In its voting period: the earliest approval is Nov 18.
	require.True(t, f.Ctx.BlockTime().Before(at(t, firstTally)))
	prev, err := preview(f.Ctx, voteDate)
	require.NoError(t, err)
	require.Equal(t, rootOf(a, "R"), prev.PassingRoot)

	// Paused.
	s, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.NoError(t, err)
	paused := s
	paused.Pause = &types.DistributionTypePause{FromDay: day(t, voteDate), UpdatedHeight: 1, UpdatedTime: at(t, "2026-11-15T00:00:00Z"), UpdatedBy: sample.AccAddress()}
	require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, "network", paused))
	prev, err = preview(f.Ctx, voteDate)
	require.NoError(t, err)
	require.Equal(t, rootOf(a, "R"), prev.PassingRoot, "a paused date is previewed as if it were not")
	tf.blockAt(t, firstTally)
	require.False(t, tf.hasRecord(t, "network", voteDate, 1), "the paused date is not tallied")
	require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, "network", s))

	// Nov 15 is VOTING while Nov 14 is: a vote for it passes in a preview,
	// but Nov 15 waits for Nov 14.
	require.Equal(t, types.StatusVoting, statusOf(t, f, "network", voteDate))
	require.Equal(t, types.StatusVoting, statusOf(t, f, "network", "2026-11-15"))
	tf.castMsg(t, votetest.Seal(votetest.New(a.agent, "network", "2026-11-15", 1, 1, snapshotOf(t, f, "2026-11-15").Height, "R15",
		votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3))
	prev, err = preview(f.Ctx, "2026-11-15")
	require.NoError(t, err)
	require.Len(t, prev.PassingRoot, 32)
	require.Equal(t, "2026-11-15", prev.Date)

	// No metric from a preview in a block; the tally that follows records
	// its own.
	sink := useMetricsSink(t)
	inBlock := f.Ctx.WithExecMode(sdk.ExecModeFinalize)
	_, err = preview(inBlock, voteDate)
	require.NoError(t, err)
	require.Empty(t, keysWithPrefix(sink, types.ModuleName+"."), "a preview moves no metric")
	f.Ctx = inBlock
	tf.blockAt(t, "2026-11-18T00:00:07Z")
	require.Equal(t, types.StatusApproved, statusOf(t, f, "network", voteDate))
	require.NotEmpty(t, keysWithPrefix(sink, types.ModuleName+"."), "the tally does")

	// Every other status.
	for _, st := range []types.DistributionStatus{types.StatusWaiting, types.StatusApproved, types.StatusStale, types.StatusFinalized, types.StatusClosed} {
		cache, _ := f.Ctx.CacheContext()
		d := distributionOf(t, f, "network", voteDate)
		d.Status = st
		require.NoError(t, f.Keeper.Distributions.Set(cache, collections.Join("network", d.Day), d))
		_, err := preview(cache, voteDate)
		require.ErrorIs(t, err, types.ErrDistributionNotVoting, st.String())
		require.ErrorContains(t, err, "is "+st.ShortName())
	}
	_, err = preview(f.Ctx, "2026-12-30")
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.TallyPreview(f.Ctx, &types.QueryTallyPreviewRequest{DistributionType: "nope", Date: voteDate})
	require.Error(t, err)
}

// ChallengeSupport: a challenge only its challenger supports, with no
// weight, has count 0 and every weight 0, as does one nobody supports;
// stake moved from one supporter to another counts once; an earlier height
// gives the supporters then; under review is answered; each resolved status
// fails with ErrChallengeResolved; an unknown id is ErrChallengeNotFound.
// (TestSupportChallenge covers each group, weight changes, a license moved
// and a disabled group.)
func TestChallengeSupportQuery(t *testing.T) {
	cf := newChallengeFixture(t)
	f := cf.Fixture
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	zero := func(t *testing.T, got *types.QueryChallengeSupportResponse) {
		t.Helper()
		require.Zero(t, got.SupporterCount)
		require.True(t, got.LicenseWeight.IsZero())
		require.True(t, got.ValidatorWeight.IsZero())
		require.True(t, got.StakeholderWeight.IsZero())
		require.True(t, got.TrustedOperatorWeight.IsZero())
	}
	got := supportOf(t, f, f.Ctx, id)
	zero(t, got)
	require.Equal(t, f.Ctx.BlockHeight(), got.Height)
	require.Equal(t, id, got.ChallengeId)
	require.Equal(t, "network", got.DistributionType)
	require.Equal(t, "2026-11-02", got.Date)
	require.Equal(t, uint32(1), got.Round)

	_, err := cf.ms.WithdrawChallengeSupport(ctx, &types.MsgWithdrawChallengeSupport{Supporter: cf.challenger, ChallengeId: id})
	require.NoError(t, err)
	zero(t, supportOf(t, f, f.Ctx, id))

	// Stake moved between two supporting delegators counts once.
	cf.SetVoterGroups(func(g *types.VoterGroups) {
		g.Stakeholder = &types.VoterGroup{Enabled: true, Threshold: keepertest.TestThreshold}
	})
	cf.ms = newMsgServer(f)
	val, d1, d2 := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	valAcc := sdk.MustAccAddressFromBech32(val)
	cf.Staking.SetValidator(valAcc, math.NewInt(500), math.LegacyNewDec(500), 5, true)
	cf.Staking.Delegate(sdk.MustAccAddressFromBech32(d1), valAcc, math.LegacyNewDec(200))
	for _, who := range []string{d1, d2} {
		_, err := cf.ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: who, ChallengeId: id})
		require.NoError(t, err)
	}
	got = supportOf(t, f, f.Ctx, id)
	require.Equal(t, uint32(1), got.SupporterCount)
	require.Equal(t, math.NewInt(200), got.StakeholderWeight)
	delete(cf.Staking.Delegations, d1)
	cf.Staking.Delegate(sdk.MustAccAddressFromBech32(d2), valAcc, math.LegacyNewDec(200))
	got = supportOf(t, f, f.Ctx, id)
	require.Equal(t, uint32(1), got.SupporterCount, "the stake is counted once, where it is")
	require.Equal(t, math.NewInt(200), got.StakeholderWeight)

	// An earlier height: committed with d1 and d2, then a license holder
	// supports it. The earlier state has two supporters, one with weight.
	f.Store.Commit()
	old := f.Store.LastCommitID().Version
	holder := sample.AccAddress()
	cf.License.Set(holder, 30)
	ctx = cf.tx(t, "2026-11-10T00:40:00Z")
	_, err = cf.ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: holder, ChallengeId: id})
	require.NoError(t, err)
	f.Store.Commit()
	require.Equal(t, uint32(2), supportOf(t, f, f.Ctx, id).SupporterCount)
	ms, err := f.Store.CacheMultiStoreWithVersion(old)
	require.NoError(t, err)
	then := supportOf(t, f, f.Ctx.WithMultiStore(ms).WithBlockHeight(old), id)
	require.Equal(t, uint32(1), then.SupporterCount)
	require.True(t, then.LicenseWeight.IsZero())
	require.Equal(t, old, then.Height)

	_, err = onQuerier(f).ChallengeSupport(f.Ctx, &types.QueryChallengeSupportRequest{ChallengeId: 99})
	require.ErrorIs(t, err, types.ErrChallengeNotFound)

	every := challengesInEveryState(t)
	for id, st := range map[uint64]types.ChallengeStatus{1: types.ChallengeOpen, 2: types.ChallengeUnderReview, 3: types.ChallengeUpheld, 4: types.ChallengeRejected, 5: types.ChallengeClosed} {
		require.Equal(t, st, challengeOf(t, every.Fixture, id).Status)
		got, err := onQuerier(every.Fixture).ChallengeSupport(every.Ctx, &types.QueryChallengeSupportRequest{ChallengeId: id})
		if types.IsUnresolved(st) {
			require.NoError(t, err, st.String())
			require.Equal(t, uint32(1), got.SupporterCount, "the supporter with a license")
			require.Equal(t, math.LegacyNewDec(12), got.LicenseWeight)
		} else {
			require.ErrorIs(t, err, types.ErrChallengeResolved, st.String())
			require.ErrorContains(t, err, "is "+st.ShortName())
			require.Nil(t, got)
		}
	}
}

// The ModuleAudit query: none on a sound state; several problems listed, sorted
// by code and detail, as the audit gives them; more than 100 counted, with
// the first 100 listed; an earlier height audited as it was then.
func TestAuditQuery(t *testing.T) {
	cf := challengesInEveryState(t)
	f := cf.Fixture
	q := onQuerier(f)
	res, err := q.ModuleAudit(f.Ctx, &types.QueryModuleAuditRequest{})
	require.NoError(t, err)
	require.Equal(t, &types.QueryModuleAuditResponse{Height: f.Ctx.BlockHeight(), Problems: []types.AuditProblem{}}, res)
	f.Store.Commit()
	clean := f.Store.LastCommitID().Version

	orphan := func(n int) {
		for i := 0; i < n; i++ {
			s := sample.AccAddress()
			require.NoError(t, f.Keeper.ChallengeSupporters.Set(f.Ctx, collections.Join(uint64(900), s),
				types.ChallengeSupporter{ChallengeId: 900, Address: s, SupportedHeight: 1, SupportedTime: at(t, "2026-11-18T00:30:00Z")}))
		}
	}
	orphan(3)
	res, err = q.ModuleAudit(f.Ctx, &types.QueryModuleAuditRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(3), res.ProblemCount)
	require.Len(t, res.Problems, 3)
	want, err := f.Keeper.Audit(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, want, res.Problems)
	for _, p := range res.Problems {
		require.Equal(t, types.AuditSupporterWithoutChallenge, p.Code)
	}
	require.True(t, slices.IsSortedFunc(res.Problems, func(a, b types.AuditProblem) int {
		if a.Code != b.Code {
			return bytes.Compare([]byte(a.Code), []byte(b.Code))
		}
		return bytes.Compare([]byte(a.Detail), []byte(b.Detail))
	}))

	orphan(147)
	res, err = q.ModuleAudit(f.Ctx, &types.QueryModuleAuditRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(150), res.ProblemCount)
	require.Len(t, res.Problems, keeper.AuditQueryProblems)
	want, err = f.Keeper.Audit(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, want[:100], res.Problems, "the first 100")

	f.Store.Commit()
	ms, err := f.Store.CacheMultiStoreWithVersion(clean)
	require.NoError(t, err)
	res, err = q.ModuleAudit(f.Ctx.WithMultiStore(ms).WithBlockHeight(clean), &types.QueryModuleAuditRequest{})
	require.NoError(t, err)
	require.Zero(t, res.ProblemCount, "the earlier height had none")
	require.Equal(t, clean, res.Height)
}
