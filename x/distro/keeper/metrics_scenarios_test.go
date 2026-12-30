package keeper_test

import (
	"errors"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-metrics"
	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// These tests run the module's own scenarios, the ones its event tests use,
// with the fixture's context in block execution, and check every metric the
// scenario records against exact values. The keeper never reads the
// execution mode, so the scenarios run as they do in the event tests.

// inBlockExecution puts the fixture's context, and so every block and
// transaction context the helpers derive from it, in block execution.
func inBlockExecution(f *keepertest.Fixture) {
	f.Ctx = f.Ctx.WithExecMode(sdk.ExecModeFinalize)
}

// requireCounter checks a counter of the module, with labels as pairs.
func requireCounter(t *testing.T, sink *metrics.InmemSink, want float64, name string, labels ...string) {
	t.Helper()
	require.Equal(t, want, counterValue(sink, metricKey(name, labels...)), "%s %v", name, labels)
}

// requireGauge checks a gauge of the module, with labels as pairs.
func requireGauge(t *testing.T, sink *metrics.InmemSink, want float32, name string, labels ...string) {
	t.Helper()
	v, ok := gaugeValue(sink, metricKey(name, labels...))
	require.True(t, ok, "%s %v is not set", name, labels)
	require.Equal(t, want, v, "%s %v", name, labels)
}

// net is the label pair of the network distribution type.
var net = []string{keeper.LabelDistributionType, "network"}

func with(labels ...string) []string { return append(append([]string(nil), net...), labels...) }

// A handler that runs out of gas part-way is counted once as a panic and
// timed once; no ok is counted and nothing else of the module moves. The
// panic is the handler's own and reaches the caller unchanged.
func TestMetricsHandlerPanic(t *testing.T) {
	f, ms, owner := setup(t)
	grant := func(ctx sdk.Context) {
		_, _ = ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: owner, Grantee: sample.AccAddress(),
			Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	}
	// The gas the grant uses, measured on a branch that is thrown away.
	measure, _ := f.Ctx.CacheContext()
	measure = measure.WithGasMeter(storetypes.NewInfiniteGasMeter())
	grant(measure)
	used := measure.GasMeter().GasConsumed()
	require.Greater(t, used, uint64(2_000))

	sink := useMetricsSink(t)
	ctx := f.Ctx.WithExecMode(sdk.ExecModeFinalize).WithGasMeter(storetypes.NewGasMeter(used / 2))
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		grant(ctx)
	}()
	_, outOfGas := recovered.(storetypes.ErrorOutOfGas)
	require.True(t, outOfGas, "the handler's own panic: %v", recovered)
	require.Positive(t, ctx.GasMeter().GasConsumed(), "part-way through")

	require.Equal(t, 1.0, counterValue(sink, msgKey("GrantAccess", keeper.ResultPanic, "", "0")))
	require.Equal(t, 1, sampleCount(sink, metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "GrantAccess")))
	require.ElementsMatch(t, []string{
		msgKey("GrantAccess", keeper.ResultPanic, "", "0"),
		metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "GrantAccess"),
	}, keysWithPrefix(sink, types.ModuleName+"."))
}

// Votes: each accepted vote counts once by type, one with another snapshot
// height also counts as a mismatch, and a vote the network's summary check
// refuses counts each reason at the vote stage, and fails.
func TestMetricsVote(t *testing.T) {
	lc := limitChain(t, 10)
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)
	lc.blockAtString(t, "2026-11-15T00:00:02Z") // the three voters vote 2026-11-14
	lc.noVotes = true
	requireCounter(t, sink, 3, keeper.MetricVoteAccepted, net...)
	requireCounter(t, sink, 0, keeper.MetricVoteSnapshotMismatch, net...)

	other := votetest.Seal(votetest.New(lc.voters[0].agent, "network", "2026-11-14", 1, 1,
		snapshotOf(t, lc.Fixture, "2026-11-14").Height-1, "other", totalsOf(6, 3)...), voteChain, 3)
	_, err := lc.ms.Vote(lc.Ctx, other)
	require.NoError(t, err)
	requireCounter(t, sink, 4, keeper.MetricVoteAccepted, net...)
	requireCounter(t, sink, 1, keeper.MetricVoteSnapshotMismatch, net...)

	withSummaryCheck(lc, refuseAll)
	_, err = lc.voteFor(t, lc.Ctx, lc.voters[1], "2026-11-14", "refused", totalsOf(7, 3)...)
	require.ErrorIs(t, err, types.ErrSummaryCheckFailed)
	for _, r := range summaryReasons {
		requireCounter(t, sink, 1, keeper.MetricSummaryCheckRefused, with(keeper.LabelStage, keeper.StageVote, keeper.LabelReason, r)...)
	}
	requireCounter(t, sink, 4, keeper.MetricVoteAccepted, net...)
	requireCounter(t, sink, 4, keeper.MetricMsg, keeper.LabelMsg, "Vote", keeper.LabelResult, keeper.ResultOK, keeper.LabelCodespace, "", keeper.LabelCode, "0")
	requireCounter(t, sink, 1, keeper.MetricMsg, keeper.LabelMsg, "Vote", keeper.LabelResult, keeper.ResultError,
		keeper.LabelCodespace, types.ModuleName, keeper.LabelCode, fmt.Sprint(types.ErrSummaryCheckFailed.ABCICode()))
	require.Empty(t, keysWithPrefix(sink, metricKey(keeper.MetricSummaryCheckRefused)+";"+keeper.LabelDistributionType+"=network;"+keeper.LabelStage+"="+keeper.StageTally))
}

// tallyChain is TestTallySummaryCheck's chain, in block execution: three of
// four voters vote root A, which meets every group, and the fourth root B.
func tallyChain(t *testing.T) (*liveChain, *metrics.InmemSink) {
	t.Helper()
	lc := newLiveChain(t, "2026-11-14", 4)
	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(10))}
	lc.noVotes = true
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	for _, v := range lc.voters[:3] {
		_, err := lc.voteFor(t, lc.Ctx, v, "2026-11-14", "a", totalsOf(7, 3)...)
		require.NoError(t, err)
	}
	_, err := lc.voteFor(t, lc.Ctx, lc.voters[3], "2026-11-14", "b", totalsOf(6, 3)...)
	require.NoError(t, err)
	return lc, sink
}

// tallyNow runs the chain to the block that tallies 2026-11-14.
func tallyNow(t *testing.T, lc *liveChain) {
	t.Helper()
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:02Z"), time.Hour, nil)
	lc.blockAtString(t, "2026-11-18T00:00:02Z")
}

// Each tally counts once with its result; a summary-check reason counts at
// the tally stage, and a failing summary check or limit rules count as
// limit_unavailable with their source and reason.
func TestMetricsTally(t *testing.T) {
	result := func(r string) []string { return with(keeper.LabelResult, r) }
	unavailable := func(source, reason string) []string {
		return with(keeper.LabelStage, keeper.StageTally, keeper.LabelSource, source, keeper.LabelReason, reason)
	}
	t.Run("approved", func(t *testing.T) {
		lc, sink := tallyChain(t)
		tallyNow(t, lc)
		require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
		requireCounter(t, sink, 1, keeper.MetricTallyRun, result(keeper.TallyApproved)...)
		require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricTallyRun)+";"+keeper.LabelDistributionType+"=network;"), 1)
		requireGauge(t, sink, 1, keeper.MetricFirstOpenStatus, with(keeper.LabelStatus, "APPROVED")...)
	})
	t.Run("summary check reason", func(t *testing.T) {
		lc, sink := tallyChain(t)
		withSummaryCheck(lc, func(string, uint32, *types.DistributionSummary) ([]string, error) {
			return []string{"example.summary.other"}, nil
		})
		tallyNow(t, lc)
		requireCounter(t, sink, 1, keeper.MetricTallyRun, result(keeper.TallyResultSummaryCheck)...)
		requireCounter(t, sink, 1, keeper.MetricSummaryCheckRefused, with(keeper.LabelStage, keeper.StageTally, keeper.LabelReason, "example.summary.other")...)
		requireCounter(t, sink, 0, keeper.MetricTallyRun, result(keeper.TallyApproved)...)
	})
	for name, c := range failingChecks() {
		if name != "error" && name != "panic" {
			continue
		}
		t.Run("summary check "+name, func(t *testing.T) {
			lc, sink := tallyChain(t)
			withSummaryCheck(lc, c.check)
			tallyNow(t, lc)
			requireCounter(t, sink, 1, keeper.MetricTallyRun, result(keeper.TallyResultLimitsUnavailable)...)
			requireCounter(t, sink, 1, keeper.MetricLimitUnavailable, unavailable(types.LimitSourceSummaryCheck, c.reason)...)
		})
	}
	t.Run("limit rules error", func(t *testing.T) {
		lc, sink := tallyChain(t)
		lc.Rules.Before = func(id string, _ uint32) error {
			if id == "network" {
				return errors.New("rules broken")
			}
			return nil
		}
		tallyNow(t, lc)
		requireCounter(t, sink, 1, keeper.MetricTallyRun, result(keeper.TallyResultLimitsUnavailable)...)
		requireCounter(t, sink, 1, keeper.MetricLimitUnavailable, unavailable(types.LimitSourceRules, types.LimitReasonError)...)
	})
	// Both failing: the tally lists both reasons, and the metric counts one
	// failure, the limit rules', as before.
	t.Run("limit rules and summary check", func(t *testing.T) {
		lc, sink := tallyChain(t)
		lc.Rules.Before = func(id string, _ uint32) error {
			if id == "network" {
				return errors.New("rules broken")
			}
			return nil
		}
		withSummaryCheck(lc, failingChecks()["error"].check)
		tallyNow(t, lc)
		tally, err := lc.Keeper.Tallies.Get(lc.Ctx, collections.Join3("network", day(t, "2026-11-14"), uint32(1)))
		require.NoError(t, err)
		require.Equal(t, []string{types.TallyLimitUnavailable, types.TallySummaryCheckUnavailable}, tally.BlockedReasons)
		requireCounter(t, sink, 1, keeper.MetricTallyRun, result(keeper.TallyResultLimitsUnavailable)...)
		requireCounter(t, sink, 1, keeper.MetricLimitUnavailable, unavailable(types.LimitSourceRules, types.LimitReasonError)...)
		requireCounter(t, sink, 0, keeper.MetricLimitUnavailable, unavailable(types.LimitSourceSummaryCheck, types.LimitReasonError)...)
	})
	t.Run("over the allocation", func(t *testing.T) {
		lc, sink := tallyChain(t)
		lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
		tallyNow(t, lc)
		requireCounter(t, sink, 1, keeper.MetricTallyRun, result(keeper.TallyResultOverAllocation)...)
	})
}

// approvedChain2 is approvedLimitChain in block execution: network
// 2026-11-14 APPROVED with its challenge period ending 2026-11-21T00:00:02.
func approvedMetricsChain(t *testing.T) (*liveChain, *metrics.InmemSink) {
	t.Helper()
	lc := limitChain(t, 10)
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	lc.noVotes = true
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:03Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
	return lc, sink
}

// A date blocked at finalization counts once per reason, with the summary
// check's reasons or failure at the finalization stage, however many
// blocks it stays blocked; the gauge shows it while blocked. Once the
// check passes it is finalized and counted.
func TestMetricsFinalizationBlocked(t *testing.T) {
	t.Run("summary check reasons", func(t *testing.T) {
		lc, sink := approvedMetricsChain(t)
		withSummaryCheck(lc, refuseAll)
		blocked := lc.runCollect(t, "2026-11-18T01:00:02Z", "2026-11-21T06:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
		require.Len(t, blocked, 1)
		requireCounter(t, sink, 1, keeper.MetricFinalizationBlocked, with(keeper.LabelReason, keeper.FinalizationCheckSummaryCheck)...)
		require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricFinalizationBlocked)+";"), 1)
		for _, r := range summaryReasons {
			requireCounter(t, sink, 1, keeper.MetricSummaryCheckRefused, with(keeper.LabelStage, keeper.StageFinalization, keeper.LabelReason, r)...)
		}
		requireGauge(t, sink, 1, keeper.MetricFirstOpenBlocked, net...)
		requireCounter(t, sink, 0, keeper.MetricDistributionFinalized, net...)

		lc.Summary.Check = nil
		lc.blockAtString(t, "2026-11-21T06:00:02Z")
		require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
		requireCounter(t, sink, 1, keeper.MetricDistributionFinalized, net...)
		requireCounter(t, sink, 0, keeper.MetricDistributionClosed, net...)
		requireCounter(t, sink, 1, keeper.MetricFinalizationBlocked, with(keeper.LabelReason, keeper.FinalizationCheckSummaryCheck)...)
		requireGauge(t, sink, float32(day(t, "2026-11-14")), keeper.MetricLastFinalizedDay, net...)
	})
	t.Run("summary check error", func(t *testing.T) {
		lc, sink := approvedMetricsChain(t)
		withSummaryCheck(lc, failingChecks()["error"].check)
		lc.runCollect(t, "2026-11-18T01:00:02Z", "2026-11-21T06:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
		// The event gives summary_check_unavailable; the metric keeps its
		// limit_unavailable label.
		requireCounter(t, sink, 1, keeper.MetricFinalizationBlocked, with(keeper.LabelReason, keeper.FinalizationCheckLimitUnavailable)...)
		require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricFinalizationBlocked)+";"), 1)
		requireCounter(t, sink, 1, keeper.MetricLimitUnavailable,
			with(keeper.LabelStage, keeper.StageFinalization, keeper.LabelSource, types.LimitSourceSummaryCheck, keeper.LabelReason, types.LimitReasonError)...)
	})
}

// A date with no leaves is closed when finalized, and counted as both; a
// date with leaves is only finalized.
func TestMetricsClosedAtFinalization(t *testing.T) {
	f := approvedChain(t, time.Hour)
	approved := at(t, "2026-11-10T00:00:05Z")
	approveByHand(t, f, "network", "2026-11-01", approved, at(t, "2026-11-10T01:00:00Z"), 0)
	approveByHand(t, f, "network", "2026-11-02", approved, at(t, "2026-11-10T01:00:00Z"), 3)
	inBlockExecution(f)
	sink := useMetricsSink(t)
	block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
	requireCounter(t, sink, 1, keeper.MetricDistributionFinalized, net...)
	requireCounter(t, sink, 1, keeper.MetricDistributionClosed, net...)
	block(t, f, 102, at(t, "2026-11-10T01:59:59Z"))
	block(t, f, 103, at(t, "2026-11-10T02:00:00Z"))
	require.Equal(t, types.StatusFinalized, statusOf(t, f, "network", "2026-11-02"))
	requireCounter(t, sink, 2, keeper.MetricDistributionFinalized, net...)
	requireCounter(t, sink, 1, keeper.MetricDistributionClosed, net...)
}

// Claims: the rewards paid and their amount by type, a reward skipped as
// already paid by its reason, the claim that pays the last leaf closes the
// date, and with claim-chunk pruning on, the next block prunes its chunk.
func TestMetricsClaims(t *testing.T) {
	alice, bob, service := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	specs := []leafSpec{
		{recipient: alice, rewardType: "network.node.trust", amount: tokens(t, "7.00000001")},
		{recipient: bob, rewardType: "network.node.lite", amount: tokens(t, "3.5")},
		{recipient: alice, rewardType: "network.node.lite", amount: tokens(t, "1.25")},
		{recipient: bob, rewardType: "network.node.trust", amount: tokens(t, "0.00000001")},
		{recipient: alice, rewardType: "network.node.lite", amount: tokens(t, "2")},
	}
	lc := newLiveChainWith(t, "2026-11-14", 1, lifecycleTypes(t, "2026-11-14"))
	lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
	tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", "2026-11-14", specs)
	lc.trees["2026-11-14"] = tr
	finalizeOn(t, lc, "2026-11-14")
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)

	amount := func(idx ...int) float64 {
		sum := 0.0
		for _, i := range idx {
			f, _ := new(big.Float).SetInt(specs[i].amount.BigInt()).Float32()
			sum += float64(f)
		}
		return sum
	}
	paid := func(n float64, idx ...int) {
		t.Helper()
		requireCounter(t, sink, n, keeper.MetricClaimRewardsPaid, net...)
		require.InEpsilon(t, amount(idx...), counterValue(sink, metricKey(keeper.MetricClaimAmountPaid, net...)), 1e-6)
	}

	_, err := lc.claim(t, "2026-11-21T10:00:00Z", tr.claim(alice, 0))
	require.NoError(t, err)
	paid(1, 0)
	_, err = lc.claim(t, "2026-11-21T11:00:00Z", tr.claim(service, 3, 1, 2))
	require.NoError(t, err)
	paid(4, 0, 1, 2, 3)
	requireCounter(t, sink, 0, keeper.MetricDistributionClosed, net...)

	// Already paid: refused without skip, skipped with it.
	_, err = lc.claim(t, "2026-11-21T12:00:00Z", tr.claim(alice, 0))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	_, err = lc.claim(t, "2026-11-21T12:00:00Z", skipPaid(tr.claim(alice, 0, 1)))
	require.NoError(t, err)
	requireCounter(t, sink, 2, keeper.MetricClaimRewardsSkipped, with(keeper.LabelReason, types.ReasonAlreadyPaid)...)
	require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricClaimRewardsSkipped)+";"), 1)
	paid(4, 0, 1, 2, 3)

	// The last leaf closes the date.
	_, err = lc.claim(t, "2026-11-22T09:30:00Z", tr.claim(bob, 4))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	paid(5, 0, 1, 2, 3, 4)
	requireCounter(t, sink, 1, keeper.MetricDistributionClosed, net...)
	requireCounter(t, sink, 4, keeper.MetricMsg, keeper.LabelMsg, "Claim", keeper.LabelResult, keeper.ResultOK, keeper.LabelCodespace, "", keeper.LabelCode, "0")
	requireCounter(t, sink, 1, keeper.MetricMsg, keeper.LabelMsg, "Claim", keeper.LabelResult, keeper.ResultError,
		keeper.LabelCodespace, types.ModuleName, keeper.LabelCode, fmt.Sprint(types.ErrClaimAlreadyPaid.ABCICode()))

	// The next block prunes the date's one chunk.
	lc.blockAtString(t, "2026-11-22T10:00:00Z")
	_, ok := chunkOf(t, lc, "network", "2026-11-14", 0)
	require.False(t, ok)
	requireCounter(t, sink, 1, keeper.MetricPruned, with(keeper.LabelRecord, keeper.PrunedClaimChunk)...)
}

// Challenges: each filing counts, each ruling counts by outcome, a slashed
// bond by its amount, and an uphold by the dates it made stale.
func TestMetricsChallenges(t *testing.T) {
	cf := newChallengeFixture(t)
	inBlockExecution(cf.Fixture)
	sink := useMetricsSink(t)
	outcome := func(o string) []string { return with(keeper.LabelOutcome, o) }

	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-01")
	cf.review(t, ctx, id)
	require.NoError(t, cf.reject(ctx, id, "0.5", nil))
	requireCounter(t, sink, 1, keeper.MetricChallengeFiled, net...)
	requireCounter(t, sink, 1, keeper.MetricChallengeResolved, outcome(types.OutcomeRejected)...)
	requireCounter(t, sink, 500, keeper.MetricChallengeBondSlashed, net...)
	requireCounter(t, sink, 0, keeper.MetricDistributionStale, net...)

	id = cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "double counted"})
	require.NoError(t, err)
	requireCounter(t, sink, 1, keeper.MetricChallengeResolved, outcome(types.OutcomeUpheld)...)
	requireCounter(t, sink, 8, keeper.MetricDistributionStale, net...) // 2026-11-02 to 2026-11-09
	requireCounter(t, sink, 500, keeper.MetricChallengeBondSlashed, net...)

	id = cf.file(t, ctx, "2026-11-01")
	cf.review(t, ctx, id)
	_, err = cf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "withdrawn"})
	require.NoError(t, err)
	requireCounter(t, sink, 1, keeper.MetricChallengeResolved, outcome(types.OutcomeClosed)...)
	requireCounter(t, sink, 3, keeper.MetricChallengeFiled, net...)
	requireCounter(t, sink, 8, keeper.MetricDistributionStale, net...)
	requireCounter(t, sink, 500, keeper.MetricChallengeBondSlashed, net...)
	require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricChallengeResolved)+";"), 3)
}

// Each reset counts once by type.
func TestMetricsReset(t *testing.T) {
	lc := staleDec2To5(t)
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)
	ctx := lc.tx(t, "2026-12-07T10:00:00Z")
	require.NoError(t, lc.reset(ctx, "2026-12-04"))
	require.NoError(t, lc.reset(ctx, "2026-12-02"))
	require.ErrorIs(t, lc.reset(ctx, "2026-12-02"), types.ErrNotStale)
	requireCounter(t, sink, 2, keeper.MetricDistributionReset, net...)
}

// Pruning counts each vote and vote counter it removes: the 20 votes and 20
// counters of four finalized dates, three a block.
func TestMetricsPruned(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 5)
	lc.run(t, at(t, "2026-11-14T23:00:02Z"), at(t, "2026-11-24T01:00:00Z"), time.Hour, nil)
	require.Equal(t, day(t, "2026-11-17"), lc.state(t).LastFinalizedDay)
	lc.setConfig(func(c *types.Config) {
		c.Pruning.Votes, c.Pruning.VoteCounters, c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = true, true, 1, 3
	})

	lc.noVotes = true
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)
	now := at(t, "2026-11-24T00:30:00Z")
	for i := 0; i < 14; i++ {
		lc.blockAt(t, now)
		now = now.Add(time.Second)
	}
	require.Zero(t, counterCountTo(t, lc, "2026-11-17"))
	requireCounter(t, sink, 20, keeper.MetricPruned, with(keeper.LabelRecord, keeper.PrunedVote)...)
	requireCounter(t, sink, 20, keeper.MetricPruned, with(keeper.LabelRecord, keeper.PrunedVoteCounter)...)
	require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricPruned)+";"), 2)
}

// A record found under the wrong key counts once, by its record.
func TestMetricsRecordMismatch(t *testing.T) {
	approved := at(t, "2026-11-10T00:00:05Z")
	due := at(t, "2026-11-13T00:00:00Z")
	f := approvedChain(t, 0)
	approveByHand(t, f, "network", "2026-11-01", approved, due, 1)
	wrong := distributionOf(t, f, "network", "2026-11-02")
	wrong.Status, wrong.Round, wrong.NextTallyTime = types.StatusWaiting, 0, nil
	wrong.Day = day(t, "2026-11-03")
	require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, collections.Join("network", day(t, "2026-11-02")), wrong))
	inBlockExecution(f)
	sink := useMetricsSink(t)
	ctx := block(t, f, 101, due)
	require.Len(t, eventsOf(ctx, types.EventTypeRecordMismatch), 1)
	requireCounter(t, sink, 1, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "distribution")...)
	requireCounter(t, sink, 1, keeper.MetricDistributionFinalized, net...)
}

// The start-up checks of a restarted node: limit rules that fail for a type
// count by type and reason, and a weighted license type the License Module
// does not have, or cannot read, counts by license type and reason.
func TestMetricsStartup(t *testing.T) {
	for name, c := range map[string]struct {
		before func(string, uint32) error
		reason string
	}{
		"error": {func(id string, _ uint32) error {
			if id == "staking" {
				return errors.New("staking: negative")
			}
			return nil
		}, types.LimitReasonError},
		"panic": {func(id string, _ uint32) error {
			if id == "staking" {
				panic("staking rules")
			}
			return nil
		}, types.LimitReasonPanic},
	} {
		t.Run("limit rules "+name, func(t *testing.T) {
			f := recorded(t)
			f.Rules.Before = c.before
			f.SetTypes(lifecycleTypes(t, "2026-11-14")...)
			inBlockExecution(f)
			sink := useMetricsSink(t)
			require.NoError(t, restart(t, f))
			requireCounter(t, sink, 1, keeper.MetricStartupLimitRulesFailed, keeper.LabelDistributionType, "staking", keeper.LabelReason, c.reason)
			require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricStartupLimitRulesFailed)+";"), 1)
		})
	}
	t.Run("license types", func(t *testing.T) {
		f := recorded(t)
		c := f.Config
		c.Voting.Groups.License.Weights = []types.LicenseWeight{
			{LicenseType: keepertest.TestLicenseType, Weight: math.LegacyOneDec()},
			{LicenseType: "missing", Weight: math.LegacyOneDec()},
		}
		f.SetConfig(c)
		inBlockExecution(f)
		sink := useMetricsSink(t)
		require.NoError(t, restart(t, f))
		license := func(lt, reason string) []string {
			return []string{keeper.LabelLicenseType, lt, keeper.LabelReason, reason}
		}
		requireCounter(t, sink, 1, keeper.MetricStartupLicenseType, license("missing", keeper.LicenseTypeMissing)...)
		require.Len(t, keysWithPrefix(sink, metricKey(keeper.MetricStartupLicenseType)+";"), 1)

		f.License.Err = errors.New("store down")
		f.SetConfig(c)
		require.NoError(t, restart(t, f))
		requireCounter(t, sink, 1, keeper.MetricStartupLicenseType, license("missing", keeper.LicenseTypeReadFailed)...)
		requireCounter(t, sink, 1, keeper.MetricStartupLicenseType, license(keepertest.TestLicenseType, keeper.LicenseTypeReadFailed)...)
		requireCounter(t, sink, 1, keeper.MetricStartupLicenseType, license("missing", keeper.LicenseTypeMissing)...)
	})
}

// metricsPromChildEnv names the test a child process runs with the SDK's
// telemetry and its Prometheus output on.
const metricsPromChildEnv = "NODELABS_DISTRO_METRICS_PROM_TEST"

// The Prometheus output the SDK serves, with telemetry on as app.toml turns
// it on: a counter, a summary, the SDK's begin_blocker and the gauges appear
// under the names, types and label keys the README gives. The telemetry
// package registers its Prometheus sink once per process, so this runs in a
// child process.
func TestMetricsPrometheusOutput(t *testing.T) {
	if os.Getenv(metricsPromChildEnv) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMetricsPrometheusOutput$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), metricsPromChildEnv+"=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Contains(t, string(out), "--- PASS: TestMetricsPrometheusOutput", "%s", out)
		return
	}
	m, err := telemetry.New(telemetry.Config{Enabled: true, PrometheusRetentionTime: 600})
	require.NoError(t, err)

	f, ms, owner := setup(t)
	ctx := f.Ctx.WithExecMode(sdk.ExecModeFinalize)
	_, err = ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: owner, Grantee: sample.AccAddress(),
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	require.NoError(t, err)
	lf := lifecycle(t)
	inBlockExecution(lf)
	block(t, lf, 9_400_000, at(t, "2026-11-14T23:59:57Z"))
	block(t, lf, 9_400_001, at(t, "2026-11-15T00:00:02Z"))

	gr, err := m.Gather(telemetry.FormatPrometheus)
	require.NoError(t, err)
	text := string(gr.Metrics)
	families := requirePrometheusDocumented(t, text)
	for name, typ := range map[string]string{
		"distro_msg": "counter", "distro_msg_duration": "summary", "begin_blocker": "summary",
		"distro_days_behind": "gauge", "distro_first_open_status": "gauge", "distro_distribution_created": "counter",
		"distro_snapshot_recorded": "counter",
	} {
		f, ok := families[name]
		require.True(t, ok, "%s is not in the output:\n%s", name, text)
		require.Equal(t, typ, f.typ, name)
	}
	require.Contains(t, text, `distro_msg{code="0",codespace="",msg="GrantAccess",result="ok"} 1`)
	require.Contains(t, text, `distro_days_behind{distribution_type="network"} 1`)
	require.True(t, strings.Contains(text, `begin_blocker_count{module="distro"} 2`), text)
}
