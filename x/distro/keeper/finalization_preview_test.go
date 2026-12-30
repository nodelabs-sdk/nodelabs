package keeper_test

import (
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// previewOf asks FinalizationPreview for a date of network, and checks that
// asking writes, emits and logs nothing.
func previewOf(t *testing.T, f *keepertest.Fixture, date string) *types.QueryFinalizationPreviewResponse {
	t.Helper()
	var res *types.QueryFinalizationPreviewResponse
	logged := f.Logs.Len()
	ctx := f.Ctx.WithEventManager(checkedEvents(t))
	require.Empty(t, storeOps(t, f, func() {
		var err error
		res, err = queryServer(f).FinalizationPreview(ctx, &types.QueryFinalizationPreviewRequest{DistributionType: "network", Date: date})
		require.NoError(t, err)
	}), "the preview writes nothing")
	require.Empty(t, ctx.EventManager().Events(), "the preview emits nothing")
	require.Equal(t, logged, f.Logs.Len(), "the preview logs nothing")
	require.Equal(t, "network", res.DistributionType)
	require.Equal(t, date, res.Date)
	require.Equal(t, f.Ctx.BlockHeight(), res.Height)
	require.Equal(t, distributionOf(t, f, "network", date).Round, res.Round)
	return res
}

// previewReasons are a preview's reasons, in order.
func previewReasons(res *types.QueryFinalizationPreviewResponse) []string {
	out := make([]string, 0, len(res.Problems))
	for _, p := range res.Problems {
		out = append(out, p.Reason)
	}
	return out
}

// requirePreviewIsFinalization checks that what a block did with a date is
// what the preview asked just before it gave: with no problem, the date was
// finalized; else it was blocked with one finalization_blocked event and one
// line in the node's log, whose reasons are the preview's and whose detail
// is the preview's details joined.
func requirePreviewIsFinalization(t *testing.T, f *keepertest.Fixture, ctx sdk.Context, date string, res *types.QueryFinalizationPreviewResponse) {
	t.Helper()
	var lines []logLine
	for _, l := range blockedLogsAt(t, f, keeper.LogStepFinalization) {
		if l.Date == date {
			lines = append(lines, l)
		}
	}
	var blocked, finalized []sdk.Event
	for _, e := range eventsOf(ctx, types.EventTypeFinalizationBlocked) {
		if attr(t, e, types.AttributeKeyDate) == date {
			blocked = append(blocked, e)
		}
	}
	for _, e := range eventsOf(ctx, types.EventTypeDistributionFinalized) {
		if attr(t, e, types.AttributeKeyDate) == date {
			finalized = append(finalized, e)
		}
	}
	if len(res.Problems) == 0 {
		require.Empty(t, lines)
		require.Empty(t, blocked)
		require.Len(t, finalized, 1, "a preview with no problem: it finalizes")
		return
	}
	require.Empty(t, finalized)
	require.Len(t, lines, 1)
	require.Len(t, blocked, 1)
	reasons := strings.Join(previewReasons(res), ",")
	require.Equal(t, reasons, lines[0].Reasons)
	require.Equal(t, reasons, attr(t, blocked[0], types.AttributeKeyReasons))
	details := make([]string, 0, len(res.Problems))
	for _, p := range res.Problems {
		require.NotEmpty(t, p.Detail, p.Reason)
		details = append(details, p.Detail)
	}
	require.Equal(t, strings.Join(details, "; "), lines[0].Detail)
	require.Equal(t, res.Round, lines[0].Round)
}

// previewEachBlock runs lc hourly from from until a block finalizes or
// blocks network date, asking FinalizationPreview before every block, and
// checks the block against the last preview (requirePreviewIsFinalization).
// It returns that preview.
func previewEachBlock(t *testing.T, lc *liveChain, from time.Time, date string) *types.QueryFinalizationPreviewResponse {
	t.Helper()
	for now := from; now.Before(from.Add(14 * 24 * time.Hour)); now = now.Add(time.Hour) {
		res := previewOf(t, lc.Fixture, date)
		lc.Logs.Reset()
		ctx := lc.blockAt(t, now)
		if len(eventsFor(t, ctx, types.EventTypeFinalizationBlocked, date))+len(eventsFor(t, ctx, types.EventTypeDistributionFinalized, date)) > 0 {
			requirePreviewIsFinalization(t, lc.Fixture, ctx, date, res)
			return res
		}
	}
	t.Fatalf("network %s neither finalized nor blocked", date)
	return nil
}

// FinalizationPreview gives what would stop an approved date from being
// finalized: the reasons finalization itself gives, in the same order, each
// once, with what explains it. Asked before each block, its answer is what
// the block that finds the date due does: finalized when the list is empty,
// else blocked with the same reasons, and the node's log line carries the
// preview's details. It covers each reason, several at once and none.
func TestFinalizationPreviewIsFinalization(t *testing.T) {
	maxUint256 := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	// The whole finalized_total_overflow detail: the module's
	// finalized_total and the date's reward_total, each with the denom.
	overflowDetail := "the module's finalized_total, " + maxUint256.String() + keepertest.TestRewardDenom +
		", with reward_total " + units(10).String() + keepertest.TestRewardDenom + " added would not fit in 256 bits"
	for name, c := range map[string]struct {
		change  func(t *testing.T, lc *liveChain)
		reasons []string
		details []string // a part of each problem's detail
	}{
		"none": {func(*testing.T, *liveChain) {}, nil, nil},
		"allocation_exceeded": {func(t *testing.T, lc *liveChain) {
			lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
		}, []string{types.BlockedAllocationExceeded}, []string{
			"reward_total " + units(10).String() + keepertest.TestRewardDenom + " is over the type's allocation, " + units(9).String() + keepertest.TestRewardDenom,
		}},
		"limit_unavailable": {func(t *testing.T, lc *liveChain) {
			lc.Rules.Before = failWith(errors.New("rules broken"))
		}, []string{types.BlockedLimitUnavailable}, []string{"the network's limit rules (the type's allocation) failed: rules broken"}},
		"summary_check": {func(t *testing.T, lc *liveChain) {
			withSummaryCheck(lc, refuseAll)
		}, summaryReasons, summaryReasonDetails(summaryReasons)},
		// The SDK's own reason and the network's together: each once, in the
		// checks' order, in the event, the log line and the preview alike.
		"record_mismatch and summary_check": {func(t *testing.T, lc *liveChain) {
			withSummaryCheck(lc, refuseAll)
			d := lc.dist(t, "2026-11-14")
			d.FinalizedHeight = 7
			setDistribution(t, lc.Fixture, d)
		}, append([]string{types.BlockedRecordMismatch}, summaryReasons...),
			append([]string{"distribution network/2026-11-14: finalized_height"}, summaryReasonDetails(summaryReasons)...)},
		"summary_check_unavailable": {func(t *testing.T, lc *liveChain) {
			withSummaryCheck(lc, failingChecks()["panic"].check)
		}, []string{types.BlockedSummaryCheckUnavailable}, []string{"the network's summary check panicked"}},
		"approved_root_mismatch": {func(t *testing.T, lc *liveChain) {
			r := roundOf(t, lc.Fixture, "network", "2026-11-14", 1)
			r.ApprovedRoot = votetest.Word("other")
			require.NoError(t, lc.Keeper.DistributionRounds.Set(lc.Ctx, collections.Join3("network", r.Day, uint32(1)), r))
		}, []string{types.BlockedApprovedRootMismatch}, []string{"it does not match its round's approved root"}},
		"record_mismatch: round record missing": {func(t *testing.T, lc *liveChain) {
			require.NoError(t, lc.Keeper.DistributionRounds.Remove(lc.Ctx, collections.Join3("network", day(t, "2026-11-14"), uint32(1))))
		}, []string{types.BlockedRecordMismatch}, []string{"round network/2026-11-14/1: missing"}},
		"record_mismatch: claims record": {func(t *testing.T, lc *liveChain) {
			require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, collections.Join("network", day(t, "2026-11-14")),
				types.DistributionClaims{DistributionType: "network", Day: day(t, "2026-11-14"), ClaimedRewardTotal: math.ZeroInt()}))
		}, []string{types.BlockedRecordMismatch}, []string{"distribution_claims network/2026-11-14: already_exists"}},
		// A claim chunk found is told apart from a claims record found.
		"record_mismatch: a claim chunk": {func(t *testing.T, lc *liveChain) {
			d := day(t, "2026-11-14")
			require.NoError(t, lc.Keeper.ClaimChunks.Set(lc.Ctx, collections.Join3("network", d, uint64(0)),
				types.ClaimChunk{DistributionType: "network", Day: d, Chunk: 0, Bits: make([]byte, types.ChunkBytes)}))
		}, []string{types.BlockedRecordMismatch}, []string{"claim_chunk network/2026-11-14: already_exists"}},
		// Two checks give record_mismatch: the reason is listed once, and
		// its detail joins what each check found, in the checks' order.
		"record_mismatch: two checks": {func(t *testing.T, lc *liveChain) {
			d := lc.dist(t, "2026-11-14")
			d.FinalizedHeight = 7
			setDistribution(t, lc.Fixture, d)
			require.NoError(t, lc.Keeper.DistributionRounds.Remove(lc.Ctx, collections.Join3("network", d.Day, uint32(1))))
		}, []string{types.BlockedRecordMismatch}, []string{"distribution network/2026-11-14: finalized_height; round network/2026-11-14/1: missing"}},
		"record_mismatch: an open challenge not counted": {func(t *testing.T, lc *liveChain) {
			d := lc.dist(t, "2026-11-14")
			require.NoError(t, lc.Keeper.Challenges.Set(lc.Ctx, 41, types.Challenge{Id: 41, DistributionType: "network", Day: d.Day, Round: 1,
				Status: types.ChallengeOpen, FiledHeight: 1, FiledTime: lc.Ctx.BlockTime()}))
			require.NoError(t, lc.Keeper.ChallengesByDistribution.Set(lc.Ctx, collections.Join3("network", d.Day, uint64(41))))
		}, []string{types.BlockedRecordMismatch}, []string{"challenge 41 on it is OPEN, but its open_challenge_count is 0"}},
		"daily_allocation_exceeded": {func(t *testing.T, lc *liveChain) {
			lc.Rules.Emission.CycleAmount = lc.Rules.Emission.CycleAmount.QuoRaw(10)
		}, []string{types.BlockedDailyAllocationExceeded}, []string{"over the date's allocation"}},
		"finalized_total_overflow": {func(t *testing.T, lc *liveChain) {
			totals, err := lc.Keeper.GetModuleTotals(lc.Ctx)
			require.NoError(t, err)
			totals.FinalizedTotal = math.NewIntFromBigInt(maxUint256)
			require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, totals))
		}, []string{types.BlockedFinalizedTotalOverflow}, []string{overflowDetail}},
		"several": {func(t *testing.T, lc *liveChain) {
			r := roundOf(t, lc.Fixture, "network", "2026-11-14", 1)
			r.ApprovedRoot = votetest.Word("other")
			require.NoError(t, lc.Keeper.DistributionRounds.Set(lc.Ctx, collections.Join3("network", r.Day, uint32(1)), r))
			lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
			totals, err := lc.Keeper.GetModuleTotals(lc.Ctx)
			require.NoError(t, err)
			totals.FinalizedTotal = math.NewIntFromBigInt(maxUint256)
			require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, totals))
		}, []string{types.BlockedApprovedRootMismatch, types.BlockedAllocationExceeded, types.BlockedFinalizedTotalOverflow}, []string{
			"it does not match its round's approved root", "is over the type's allocation", "would not fit in 256 bits",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			lc := approvedLimitChain(t)
			lc.run(t, at(t, "2026-11-18T01:00:02Z"), at(t, "2026-11-20T23:00:02Z"), time.Hour, nil)
			c.change(t, lc)
			res := previewEachBlock(t, lc, at(t, "2026-11-20T23:00:02Z"), "2026-11-14")
			require.Equal(t, len(c.reasons), len(res.Problems), "%+v", res.Problems)
			for i, want := range c.reasons {
				require.Equal(t, want, res.Problems[i].Reason)
				require.Contains(t, res.Problems[i].Detail, c.details[i])
			}
			if name == "finalized_total_overflow" {
				// Pinned whole, in the preview and in the block's log line.
				require.Equal(t, overflowDetail, res.Problems[0].Detail)
				lines := blockedLogsAt(t, lc.Fixture, keeper.LogStepFinalization)
				require.Len(t, lines, 1)
				require.Equal(t, types.BlockedFinalizedTotalOverflow, lines[0].Reasons)
				require.Equal(t, overflowDetail, lines[0].Detail)
			}
			if len(c.reasons) == 0 {
				require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
				return
			}
			d := lc.dist(t, "2026-11-14")
			require.Equal(t, types.StatusApproved, d.Status)
			require.True(t, d.FinalizationBlocked)
			// Once flagged, the preview still gives every reason, and does
			// not change the flag.
			again := previewOf(t, lc.Fixture, "2026-11-14")
			require.Equal(t, res.Problems, again.Problems)
			require.True(t, lc.dist(t, "2026-11-14").FinalizationBlocked)
		})
	}

	// wrong_algorithm: the code gives the approved date another algorithm.
	// The start-up checks would stop such a node, so the test marks them
	// run.
	t.Run("wrong_algorithm", func(t *testing.T) {
		lc := algorithmChain(t, "2026-11-16")
		runUntil(t, lc, "2026-11-16", types.StatusApproved)
		a1, a2 := twoAlgorithms(t, lc.Types, "2026-11-16")
		a2.EffectiveDay = day(t, "2026-11-17")
		lc.SetAlgorithms(a1, a2)
		lc.ms = newMsgServer(lc.Fixture)
		keeper.MarkStartupCheckedForTest(lc.Keeper)
		lc.noVotes = true
		res := previewEachBlock(t, lc, lc.Ctx.BlockTime().Add(time.Hour), "2026-11-16")
		require.Contains(t, previewReasons(res), types.BlockedWrongAlgorithm)
	})
}

// The preview leaves out whether the date is due: in its challenge period
// it answers with no problem, though the next block does not finalize it,
// and with the problems that would block it, though no block reports them
// yet.
func TestFinalizationPreviewNotDue(t *testing.T) {
	lc := approvedLimitChain(t)
	d := lc.dist(t, "2026-11-14")
	require.True(t, lc.Ctx.BlockTime().Before(*d.ChallengePeriodEndTime))
	require.Empty(t, previewOf(t, lc.Fixture, "2026-11-14").Problems)
	lc.Logs.Reset()
	ctx := lc.blockAtString(t, "2026-11-18T01:00:02Z")
	require.Empty(t, eventsFor(t, ctx, types.EventTypeDistributionFinalized, "2026-11-14"))
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)

	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
	require.Equal(t, []string{types.BlockedAllocationExceeded}, previewReasons(previewOf(t, lc.Fixture, "2026-11-14")))
	ctx = lc.blockAtString(t, "2026-11-18T02:00:02Z")
	require.Empty(t, eventsFor(t, ctx, types.EventTypeFinalizationBlocked, "2026-11-14"))
	require.Empty(t, blockedLogs(t, lc.Fixture))
	require.False(t, lc.dist(t, "2026-11-14").FinalizationBlocked)

	// Open challenges counted: not due, and the challenges themselves are
	// not checked.
	d = lc.dist(t, "2026-11-14")
	d.OpenChallengeCount = 1
	setDistribution(t, lc.Fixture, d)
	require.NoError(t, lc.Keeper.Challenges.Set(lc.Ctx, 41, types.Challenge{Id: 41, DistributionType: "network", Day: d.Day, Round: 1,
		Status: types.ChallengeOpen, FiledHeight: 1, FiledTime: lc.Ctx.BlockTime()}))
	require.NoError(t, lc.Keeper.ChallengesByDistribution.Set(lc.Ctx, collections.Join3("network", d.Day, uint64(41))))
	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(10))}
	require.Empty(t, previewOf(t, lc.Fixture, "2026-11-14").Problems)
}

// The preview fails with ErrDistributionNotFound for a date with no
// distribution, and with ErrDistributionNotApproved, giving the status, for
// one that is not APPROVED; a bad date is refused as by every query.
func TestFinalizationPreviewErrors(t *testing.T) {
	lc := approvedLimitChain(t)
	q := queryServer(lc.Fixture)
	_, err := q.FinalizationPreview(lc.Ctx, &types.QueryFinalizationPreviewRequest{DistributionType: "network", Date: "2027-06-01"})
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.FinalizationPreview(lc.Ctx, &types.QueryFinalizationPreviewRequest{DistributionType: "nothing", Date: "2026-11-14"})
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.FinalizationPreview(lc.Ctx, &types.QueryFinalizationPreviewRequest{DistributionType: "network", Date: "14 Nov"})
	require.ErrorIs(t, err, types.ErrInvalidDate)
	_, err = q.FinalizationPreview(lc.Ctx, nil)
	require.Error(t, err)

	voting := lc.dist(t, "2026-11-15")
	require.Equal(t, types.StatusVoting, voting.Status)
	_, err = q.FinalizationPreview(lc.Ctx, &types.QueryFinalizationPreviewRequest{DistributionType: "network", Date: "2026-11-15"})
	require.ErrorIs(t, err, types.ErrDistributionNotApproved)
	require.EqualError(t, err, "network 2026-11-15 is VOTING: distribution not approved")

	lc.run(t, at(t, "2026-11-18T01:00:02Z"), at(t, "2026-11-21T01:00:02Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	_, err = q.FinalizationPreview(lc.Ctx, &types.QueryFinalizationPreviewRequest{DistributionType: "network", Date: "2026-11-14"})
	require.ErrorIs(t, err, types.ErrDistributionNotApproved)
	require.ErrorContains(t, err, "is FINALIZED")
}

// A date further on than the one after the type's last finalized date reads
// no date before it: the preview of the second of two APPROVED dates does
// not read the first, which, not finalized, would give a fault if it were
// read as the date before.
func TestFinalizationPreviewReadsNoEarlierDate(t *testing.T) {
	f := approvedChain(t, 0)
	approved := at(t, "2026-11-10T00:00:05Z")
	end := at(t, "2026-11-20T00:00:00Z")
	approveByHand(t, f, "network", "2026-11-01", approved, end, 1)
	approveByHand(t, f, "network", "2026-11-02", approved, end, 1)
	require.Equal(t, day(t, "2026-10-31"), lastFinalizedDay(t, f, "network"))
	first := distributionOf(t, f, "network", "2026-11-01")
	require.Nil(t, first.FinalizedTime, "read as the date before, it would give a fault")

	res := previewOf(t, f, "2026-11-02")
	require.Empty(t, res.Problems)
	// The date right after the last finalized one is checked as usual.
	require.Empty(t, previewOf(t, f, "2026-11-01").Problems)
}

// A type with no type record gives ErrRecordMismatch, not
// ErrDistributionNotFound: its distribution is there.
func TestFinalizationPreviewMissingTypeRecord(t *testing.T) {
	lc := approvedLimitChain(t)
	require.NoError(t, lc.Keeper.DistributionTypes.Remove(lc.Ctx, "network"))
	_, err := queryServer(lc.Fixture).FinalizationPreview(lc.Ctx, &types.QueryFinalizationPreviewRequest{DistributionType: "network", Date: "2026-11-14"})
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.NotErrorIs(t, err, types.ErrDistributionNotFound)
	require.ErrorContains(t, err, "distribution type network has no type record")
}

// A distribution stored under another date's or type's key gives one
// problem, record_mismatch, naming the key and its wrong fields, whatever
// the record's status, as the Distribution query returns the record as it
// is; nothing else is checked.
func TestFinalizationPreviewWrongKey(t *testing.T) {
	approved := at(t, "2026-11-10T00:00:05Z")
	end := at(t, "2026-11-20T00:00:00Z")
	key := collections.Join("network", day(t, "2026-11-02"))
	for name, c := range map[string]struct {
		misfile func(t *testing.T, f *keepertest.Fixture) types.Distribution
		fields  string
	}{
		"its own record with a wrong day": {func(t *testing.T, f *keepertest.Fixture) types.Distribution {
			approveByHand(t, f, "network", "2026-11-02", approved, end, 1)
			d := distributionOf(t, f, "network", "2026-11-02")
			d.Day = day(t, "2026-11-03")
			// Other faults too, which are not checked.
			d.FinalizedHeight = 7
			d.Summary.RewardTotal = math.NewInt(1)
			return d
		}, "day"},
		"another date's record, VOTING": {func(t *testing.T, f *keepertest.Fixture) types.Distribution {
			d := distributionOf(t, f, "network", "2026-11-05")
			require.Equal(t, types.StatusVoting, d.Status)
			return d
		}, "day"},
		"another type's record of the date": {func(t *testing.T, f *keepertest.Fixture) types.Distribution {
			approveByHand(t, f, "staking", "2026-11-02", approved, end, 1)
			return distributionOf(t, f, "staking", "2026-11-02")
		}, "distribution_type"},
	} {
		t.Run(name, func(t *testing.T) {
			f := approvedChain(t, 0)
			wrong := c.misfile(t, f)
			require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, key, wrong))
			got, err := queryServer(f).Distribution(f.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: "2026-11-02"})
			require.NoError(t, err)
			// The Distribution query returns the record as it is.
			require.Equal(t, wrong.DistributionType, got.Distribution.DistributionType)
			require.Equal(t, types.DateFromDay(wrong.Day), got.Distribution.Date)
			require.Equal(t, wrong.Status, got.Distribution.Status)
			res := previewOf(t, f, "2026-11-02")
			require.Equal(t, []types.FinalizationProblem{{Reason: types.BlockedRecordMismatch,
				Detail: "distribution network/2026-11-02: " + c.fields}}, res.Problems)
			require.Equal(t, wrong.Round, res.Round)
		})
	}
}
