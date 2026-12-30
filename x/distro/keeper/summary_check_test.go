package keeper_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// summaryReasons are the reasons the tests' summary check lists.
var summaryReasons = []string{"example.summary.over", "example.summary.other"}

// withSummaryCheck gives lc's keeper the fixture's summary check listing
// summaryReasons, answering with check, with no call recorded yet.
func withSummaryCheck(lc *liveChain, check func(string, uint32, *types.DistributionSummary) ([]string, error)) {
	lc.Summary.List = summaryReasons
	lc.Summary.Check = check
	lc.Summary.Calls = nil
	lc.SetSummaryCheck(lc.Summary)
	lc.ms = newMsgServer(lc.Fixture)
}

// refuseAll is a summary check that gives every listed reason.
func refuseAll(string, uint32, *types.DistributionSummary) ([]string, error) {
	return summaryReasons, nil
}

// failingChecks are summary checks that fail, each way one can, with the
// limit reason and detail the module records.
func failingChecks() map[string]struct {
	check  func(string, uint32, *types.DistributionSummary) ([]string, error)
	reason string
	detail string
} {
	return map[string]struct {
		check  func(string, uint32, *types.DistributionSummary) ([]string, error)
		reason string
		detail string
	}{
		"error": {func(string, uint32, *types.DistributionSummary) ([]string, error) {
			return nil, errors.New("check broken")
		},
			types.LimitReasonError, "check broken"},
		"panic": {func(string, uint32, *types.DistributionSummary) ([]string, error) { panic("secret from the check") },
			types.LimitReasonPanic, ""},
		"unlisted reason": {func(string, uint32, *types.DistributionSummary) ([]string, error) {
			return []string{"example.summary.unlisted"}, nil
		}, types.LimitReasonError, `it gave the reason "example.summary.unlisted", which it does not list`},
		"reason twice": {func(string, uint32, *types.DistributionSummary) ([]string, error) {
			return []string{"example.summary.over", "example.summary.over"}, nil
		}, types.LimitReasonError, `it gave the reason "example.summary.over" twice`},
	}
}

// At a vote, after the allocation check, the network's summary check is
// asked about the vote's type, date and summary (D-198). Reasons fail the
// vote with ErrSummaryCheckFailed naming every reason; a summary over the
// allocation fails with ErrAllocationExceeded before the check is asked;
// a check that fails, by an error, a panic, an unlisted reason or a reason
// given twice, fails the vote with ErrSummaryCheckUnavailable from the
// summary check, never ErrLimitUnavailable, which is the limit rules' own;
// and the check cannot change the summary the module stores.
func TestVoteSummaryCheck(t *testing.T) {
	lc := limitChain(t, 10)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	lc.noVotes = true

	withSummaryCheck(lc, refuseAll)
	m, err := lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "refused", totalsOf(7, 3)...)
	require.ErrorIs(t, err, types.ErrSummaryCheckFailed)
	require.NotErrorIs(t, err, types.ErrLimitUnavailable)
	for _, r := range summaryReasons {
		require.ErrorContains(t, err, r)
	}
	require.ErrorContains(t, err, "the network's summary check gives network 2026-11-14: example.summary.over, example.summary.other")
	require.Len(t, lc.Summary.Calls, 1)
	require.Equal(t, keepertest.SummaryCheckCall{DistributionType: "network", Day: day(t, "2026-11-14"), Summary: m.Summary}, lc.Summary.Calls[0])

	// Over the allocation: the allocation check comes first, and the check
	// is not asked.
	_, err = lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "over", totalsOf(8, 3)...)
	require.ErrorIs(t, err, types.ErrAllocationExceeded)
	require.Len(t, lc.Summary.Calls, 1, "not asked over the allocation")

	for name, c := range failingChecks() {
		// Each agent has five votes a round: these use the second voter's.
		lc.Summary.Check = c.check
		_, err := lc.voteFor(t, lc.Ctx, lc.voters[1], "2026-11-14", "failing", totalsOf(7, 3)...)
		require.ErrorIs(t, err, types.ErrSummaryCheckUnavailable, name)
		require.NotErrorIs(t, err, types.ErrLimitUnavailable, name)
		require.NotErrorIs(t, err, types.ErrSummaryCheckFailed, name)
		le, ok := types.AsLimitError(err)
		require.True(t, ok, name)
		require.Equal(t, types.LimitSourceSummaryCheck, le.Source, name)
		require.Equal(t, c.reason, le.Reason, name)
		require.Equal(t, c.detail, le.Detail, name)
		require.NotContains(t, err.Error(), "secret", name)
	}

	// A check that changes the summary it is given changes nothing the
	// module keeps.
	lc.Summary.Check = func(_ string, _ uint32, s *types.DistributionSummary) ([]string, error) {
		s.RewardTotal = math.NewInt(1)
		s.RewardTypeTotals[0].Amount = math.NewInt(1)
		s.RewardTypeTotals[1].RewardType = "network.node.none"
		s.RewardCount = 99
		return nil, nil
	}
	m, err = lc.voteFor(t, lc.Ctx, lc.voters[2], "2026-11-14", "kept", totalsOf(7, 3)...)
	require.NoError(t, err)
	vr, err := lc.Keeper.CandidateRoots.Get(lc.Ctx, collections.Join4("network", day(t, "2026-11-14"), uint32(1), m.Root))
	require.NoError(t, err)
	require.Equal(t, m.Summary, vr.Summary)
	require.Equal(t, totalsOf(7, 3), m.Summary.RewardTypeTotals, "the message's own summary too")
}

// An out-of-gas panic in the summary check on a transaction's path, which
// has a gas limit, is not recovered, as for the limit rules; any other
// panic is.
func TestVoteSummaryCheckOutOfGasPropagates(t *testing.T) {
	lc := limitChain(t, 10)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	lc.noVotes = true
	v := storetypes.ErrorOutOfGas{Descriptor: "check"}
	withSummaryCheck(lc, func(string, uint32, *types.DistributionSummary) ([]string, error) { panic(v) })
	limited := func() sdk.Context { return lc.Ctx.WithGasMeter(storetypes.NewGasMeter(50_000_000)) }
	require.PanicsWithValue(t, v, func() {
		_, _ = lc.voteFor(t, limited(), lc.voters[0], "2026-11-14", "other", totalsOf(6, 3)...)
	})
	lc.Summary.Check = func(string, uint32, *types.DistributionSummary) ([]string, error) { panic("other") }
	_, err := lc.voteFor(t, limited(), lc.voters[0], "2026-11-14", "other", totalsOf(6, 3)...)
	require.ErrorIs(t, err, types.ErrSummaryCheckUnavailable)
}

// At the approving tally the summary check is asked only about the root
// that meets every enabled group, after its allocation check and whatever
// that gives: its reasons mean the root does not qualify and nothing is
// approved (limit_check summary_check), the reasons themselves are listed
// in blocked_reasons, in the stored tally, the event and the query, in the
// order the check gave them, and the date is tallied again after the
// interval; a failing check approves nothing, gives
// summary_check_unavailable, writes its error to the node's log and emits
// no event of its own, and the date is tallied again after the interval.
// Once the check passes, the root is approved.
func TestTallySummaryCheck(t *testing.T) {
	newChain := func(t *testing.T) (*liveChain, []byte) {
		lc := newLiveChain(t, "2026-11-14", 4)
		lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(10))}
		lc.noVotes = true
		lc.blockAtString(t, "2026-11-15T00:00:02Z")
		// Three of four voters vote root A, which meets every group; the
		// fourth votes root B, which meets none.
		var a *types.MsgVote
		for _, v := range lc.voters[:3] {
			var err error
			a, err = lc.voteFor(t, lc.Ctx, v, "2026-11-14", "a", totalsOf(7, 3)...)
			require.NoError(t, err)
		}
		_, err := lc.voteFor(t, lc.Ctx, lc.voters[3], "2026-11-14", "b", totalsOf(6, 3)...)
		require.NoError(t, err)
		return lc, a.Root
	}
	tallyAt := func(t *testing.T, lc *liveChain) sdk.Context {
		lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:02Z"), time.Hour, nil)
		lc.Logs.Reset()
		return lc.blockAtString(t, "2026-11-18T00:00:02Z")
	}
	// requireBlockedReasons checks the tally's blocked_reasons in the event
	// of ctx's tally, the stored tally and the Tally query.
	requireBlockedReasons := func(t *testing.T, lc *liveChain, ctx sdk.Context, want []string) {
		t.Helper()
		runs := eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
		require.Len(t, runs, 1)
		require.Equal(t, strings.Join(want, ","), attr(t, runs[0], types.AttributeKeyBlockedReasons))
		tally, err := lc.Keeper.Tallies.Get(lc.Ctx, collections.Join3("network", day(t, "2026-11-14"), uint32(1)))
		require.NoError(t, err)
		require.Equal(t, want, tally.BlockedReasons)
		res, err := queryServer(lc.Fixture).Tally(lc.Ctx, &types.QueryTallyRequest{DistributionType: "network", Date: "2026-11-14", Round: 1})
		require.NoError(t, err)
		require.Equal(t, want, res.Tally.BlockedReasons)
		require.Empty(t, eventsOf(ctx, removedLimitUnavailableEvent))
	}

	t.Run("a reason", func(t *testing.T) {
		lc, root := newChain(t)
		withSummaryCheck(lc, func(string, uint32, *types.DistributionSummary) ([]string, error) {
			return []string{"example.summary.other"}, nil
		})
		ctx := tallyAt(t, lc)
		require.Len(t, lc.Summary.Calls, 1, "asked only about the root that meets every group")
		require.Equal(t, "network", lc.Summary.Calls[0].DistributionType)
		require.Equal(t, day(t, "2026-11-14"), lc.Summary.Calls[0].Day)
		require.Equal(t, totalsOf(7, 3), lc.Summary.Calls[0].Summary.RewardTypeTotals, "root A's summary")
		runs := eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
		require.Len(t, runs, 1)
		require.Equal(t, "false", attr(t, runs[0], types.AttributeKeyApproved))
		require.Equal(t, types.LimitCheckSummaryCheck, attr(t, runs[0], types.AttributeKeyLimitCheck))
		require.Equal(t, fmt.Sprintf("%x", root), attr(t, runs[0], types.AttributeKeyBlockedRoot))
		requireBlockedReasons(t, lc, ctx, []string{"example.summary.other"})
		require.Empty(t, tallyFaultLogs(t, lc.Fixture))
		d := lc.dist(t, "2026-11-14")
		require.Equal(t, types.StatusVoting, d.Status)
		requireTime(t, at(t, "2026-11-18T01:00:02Z"), d.NextTallyTime, "tallied again after the interval")

		lc.Summary.Check = nil
		ctx = lc.blockAtString(t, "2026-11-18T01:00:02Z")
		approved := eventsFor(t, ctx, types.EventTypeDistributionApproved, "2026-11-14")
		require.Len(t, approved, 1)
		require.Equal(t, fmt.Sprintf("%x", root), attr(t, approved[0], types.AttributeKeyRoot))
		require.Equal(t, units(10).String(), attr(t, approved[0], types.AttributeKeyDistributionTypeAllocation))
	})

	// Several reasons: each is listed, in the order the check gave them,
	// which need not be the order it lists them in.
	t.Run("several reasons", func(t *testing.T) {
		lc, _ := newChain(t)
		withSummaryCheck(lc, func(string, uint32, *types.DistributionSummary) ([]string, error) {
			return []string{summaryReasons[1], summaryReasons[0]}, nil
		})
		ctx := tallyAt(t, lc)
		requireBlockedReasons(t, lc, ctx, []string{summaryReasons[1], summaryReasons[0]})
		require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
	})

	// Every check that can be run is run, so the tally lists each reason:
	// a root over the allocation is still put to the summary check, and the
	// module's reason comes before the network's.
	t.Run("over the allocation: asked too", func(t *testing.T) {
		lc, root := newChain(t)
		withSummaryCheck(lc, refuseAll)
		lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
		ctx := tallyAt(t, lc)
		require.Len(t, lc.Summary.Calls, 1)
		runs := eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
		require.Len(t, runs, 1)
		require.Equal(t, types.LimitCheckOver, attr(t, runs[0], types.AttributeKeyLimitCheck))
		require.Equal(t, fmt.Sprintf("%x", root), attr(t, runs[0], types.AttributeKeyBlockedRoot))
		requireBlockedReasons(t, lc, ctx, append([]string{types.TallyAllocationExceeded}, summaryReasons...))
		tally, err := lc.Keeper.Tallies.Get(lc.Ctx, collections.Join3("network", day(t, "2026-11-14"), uint32(1)))
		require.NoError(t, err)
		require.Equal(t, root, tally.BlockedRoot)
		require.False(t, tally.Approved)
		require.Empty(t, tally.ApprovedRoot)
	})

	for name, c := range failingChecks() {
		t.Run(name, func(t *testing.T) {
			lc, _ := newChain(t)
			withSummaryCheck(lc, c.check)
			ctx := tallyAt(t, lc)
			runs := eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
			require.Len(t, runs, 1)
			require.Equal(t, "false", attr(t, runs[0], types.AttributeKeyApproved))
			require.Equal(t, types.LimitCheckUnavailable, attr(t, runs[0], types.AttributeKeyLimitCheck))
			requireBlockedReasons(t, lc, ctx, []string{"summary_check_unavailable"})
			logged := tallyFaultLogs(t, lc.Fixture)
			require.Len(t, logged, 1)
			require.Equal(t, tallyFaultLog{Level: "error", DistributionType: "network", Date: "2026-11-14", Round: 1,
				Source: types.LimitSourceSummaryCheck, Reason: c.reason, Error: tallyFaultText(c.reason, c.detail)}, logged[0].withoutMessage())
			require.Contains(t, logged[0].Message, "summary check failed at a tally")
			require.NotContains(t, lc.Logs.String(), "secret")
			d := lc.dist(t, "2026-11-14")
			require.Equal(t, types.StatusVoting, d.Status)
			requireTime(t, at(t, "2026-11-18T01:00:02Z"), d.NextTallyTime, "tallied again after the interval")

			// Logged again at every tally where it happens.
			lc.Logs.Reset()
			lc.blockAtString(t, "2026-11-18T01:00:02Z")
			require.Len(t, tallyFaultLogs(t, lc.Fixture), 1, "logged again at the next tally")

			lc.Summary.Check = nil
			lc.Logs.Reset()
			lc.blockAtString(t, "2026-11-18T02:00:02Z")
			require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
			require.Empty(t, tallyFaultLogs(t, lc.Fixture))
		})
	}

	// The limit rules and the summary check both failing at one tally, each
	// by an error or a panic: both reasons are listed, the limit rules'
	// first, each failure is logged, and nothing emits limit_unavailable.
	for _, rules := range []string{"error", "panic"} {
		for _, check := range []string{"error", "panic"} {
			t.Run("limit rules "+rules+" and summary check "+check, func(t *testing.T) {
				lc, _ := newChain(t)
				c := failingChecks()[check]
				withSummaryCheck(lc, c.check)
				ruleFault := failWith(errors.New("rules broken"))
				if rules == "panic" {
					ruleFault = panicWith("secret from the rules")
				}
				// The vote that sets the chain up is already in; the rules
				// fail from here on.
				lc.Rules.Before = ruleFault
				ctx := tallyAt(t, lc)
				runs := eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
				require.Len(t, runs, 1)
				require.Equal(t, "false", attr(t, runs[0], types.AttributeKeyApproved))
				requireBlockedReasons(t, lc, ctx, []string{"limit_unavailable", "summary_check_unavailable"})
				logged := tallyFaultLogs(t, lc.Fixture)
				require.Len(t, logged, 2)
				ruleReason := types.LimitReasonError
				if rules == "panic" {
					ruleReason = types.LimitReasonPanic
				}
				require.Equal(t, types.LimitSourceRules, logged[0].Source)
				require.Equal(t, ruleReason, logged[0].Reason)
				if rules == "panic" {
					require.Equal(t, "it panicked", logged[0].Error)
				} else {
					require.Contains(t, logged[0].Error, "rules broken")
				}
				require.Equal(t, types.LimitSourceSummaryCheck, logged[1].Source)
				require.Equal(t, c.reason, logged[1].Reason)
				require.Equal(t, tallyFaultText(c.reason, c.detail), logged[1].Error)
				require.NotContains(t, lc.Logs.String(), "secret")
				d := lc.dist(t, "2026-11-14")
				require.Equal(t, types.StatusVoting, d.Status)
				requireTime(t, at(t, "2026-11-18T01:00:02Z"), d.NextTallyTime, "tallied again after the interval")
			})
		}
	}
}

// At finalization the summary check is asked about the approved summary,
// after the allocation check (D-198): reasons block the date once, with
// reason summary_check and the reasons, and it finalizes in a later block
// once the check gives none, with no reset. A failing check blocks it with
// summary_check_unavailable, and it is tried again.
func TestFinalizationSummaryCheck(t *testing.T) {
	t.Run("reasons", func(t *testing.T) {
		lc := approvedLimitChain(t)
		withSummaryCheck(lc, refuseAll)
		blocked := lc.runCollect(t, "2026-11-18T01:00:02Z", "2026-11-21T06:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
		require.Len(t, blocked, 1, "reported once")
		require.Equal(t, types.BlockedSummaryCheck, attr(t, blocked[0], types.AttributeKeyReason))
		require.Equal(t, strings.Join(summaryReasons, ","), attr(t, blocked[0], types.AttributeKeySummaryCheckReasons))
		require.Equal(t, units(10).String(), attr(t, blocked[0], types.AttributeKeyRewardTotal))
		require.Equal(t, units(10).String(), attr(t, blocked[0], types.AttributeKeyDistributionTypeAllocation))
		_, hasForDay := blocked[0].GetAttribute(types.AttributeKeyAllocationForDate)
		require.True(t, hasForDay)
		d := lc.dist(t, "2026-11-14")
		require.Equal(t, types.StatusApproved, d.Status)
		require.True(t, d.FinalizationBlocked)
		last := lc.Summary.Calls[len(lc.Summary.Calls)-1]
		require.Equal(t, keepertest.SummaryCheckCall{DistributionType: "network", Day: d.Day, Summary: *d.Summary}, last)

		lc.Summary.Check = nil
		ctx := lc.blockAtString(t, "2026-11-21T06:00:02Z")
		require.Len(t, eventsFor(t, ctx, types.EventTypeDistributionFinalized, "2026-11-14"), 1)
		d = lc.dist(t, "2026-11-14")
		require.Equal(t, types.StatusFinalized, d.Status)
		require.Equal(t, uint32(1), d.Round, "no reset")
		require.False(t, d.FinalizationBlocked)
	})

	t.Run("over the allocation: not asked", func(t *testing.T) {
		lc := approvedLimitChain(t)
		withSummaryCheck(lc, refuseAll)
		lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
		blocked := lc.runCollect(t, "2026-11-18T01:00:02Z", "2026-11-21T06:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
		require.Len(t, blocked, 1)
		require.Equal(t, types.BlockedAllocationExceeded, attr(t, blocked[0], types.AttributeKeyReason))
		_, hasReasons := blocked[0].GetAttribute(types.AttributeKeySummaryCheckReasons)
		require.False(t, hasReasons)
		require.Empty(t, lc.Summary.Calls)
	})

	for name, c := range failingChecks() {
		t.Run(name, func(t *testing.T) {
			lc := approvedLimitChain(t)
			withSummaryCheck(lc, c.check)
			blocked := lc.runCollect(t, "2026-11-18T01:00:02Z", "2026-11-21T06:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
			require.Len(t, blocked, 1, "reported once")
			require.Equal(t, "summary_check_unavailable", attr(t, blocked[0], types.AttributeKeyReason))
			require.Equal(t, types.LimitSourceSummaryCheck, attr(t, blocked[0], types.AttributeKeyLimitSource))
			require.Equal(t, c.reason, attr(t, blocked[0], types.AttributeKeyLimitReason))
			require.Equal(t, c.detail, attr(t, blocked[0], types.AttributeKeyLimitDetail))
			calls := len(lc.Summary.Calls)
			require.Greater(t, calls, 1, "tried again in later blocks")
			require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)

			lc.Summary.Check = nil
			ctx := lc.blockAtString(t, "2026-11-21T06:00:02Z")
			require.Len(t, eventsFor(t, ctx, types.EventTypeDistributionFinalized, "2026-11-14"), 1)
			require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
		})
	}
}

// A claim never asks the summary check (D-198): a check that panics on
// every call changes nothing, and claims pay.
func TestClaimNeverAsksSummaryCheck(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(2, r, "network.node.lite", 5))
	withSummaryCheck(lc, func(string, uint32, *types.DistributionSummary) ([]string, error) { panic("not asked") })
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0))
	require.NoError(t, err)
	_, err = lc.claim(t, "2026-11-22T10:01:00Z", tr.claim(r, 1))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	require.Empty(t, lc.Summary.Calls, "claims never ask the summary check")
}

// badReasons is a summary check listing reasons that break the rules.
type badReasons []string

func (b badReasons) Reasons() []string { return b }
func (badReasons) CheckSummary(string, uint32, types.DistributionSummary) ([]string, error) {
	return nil, nil
}

// NewKeeper refuses to build without the network's parts: no algorithm, no
// limit rules, no summary check, no tree formats, or a summary check whose
// reasons break the rules (badly named, too long, starting with "claim",
// listed twice). Each refusal is ErrInvalidConfig, but tree formats',
// which keep their own text.
func TestNewKeeperRefusesMissingParts(t *testing.T) {
	type parts struct {
		algorithms []types.Algorithm
		rules      types.LimitRules
		check      types.SummaryCheck
		formats    types.TreeFormats
	}
	good := func() parts {
		return parts{[]types.Algorithm{keepertest.NoTypesAlgorithm()}, keepertest.NewRules(), types.NoSummaryCheck{}, keepertest.DefaultTreeFormats()}
	}
	build := func(p parts) {
		keeper.NewKeeper(codec.NewProtoCodec(codectypes.NewInterfaceRegistry()),
			runtime.NewKVStoreService(storetypes.NewKVStoreKey("parts")), runtime.NewTransientStoreService(storetypes.NewTransientStoreKey("transient_parts")), log.NewNopLogger(), sample.AccAddress(),
			nil, nil, nil, bondKeepers(),
			keepertest.TestConfig(), p.algorithms, p.rules, p.check, nil, nil, p.formats)
	}
	require.NotPanics(t, func() { build(good()) })
	require.NotPanics(t, func() {
		p := good()
		p.check = badReasons{"example.a", "example.b"}
		build(p)
	})
	for name, edit := range map[string]func(*parts){
		"nil algorithms":       func(p *parts) { p.algorithms = nil },
		"empty algorithms":     func(p *parts) { p.algorithms = []types.Algorithm{} },
		"nil limit rules":      func(p *parts) { p.rules = nil },
		"nil summary check":    func(p *parts) { p.check = nil },
		"badly named reason":   func(p *parts) { p.check = badReasons{"Example.a"} },
		"one-part reason":      func(p *parts) { p.check = badReasons{"example"} },
		"reason too long":      func(p *parts) { p.check = badReasons{"example." + strings.Repeat("a", types.MaxSkipReasonBytes)} },
		"claim reason":         func(p *parts) { p.check = badReasons{"claim.example"} },
		"reason listed twice":  func(p *parts) { p.check = badReasons{"example.a", "example.a"} },
		"nil tree formats":     func(p *parts) { p.formats = nil },
		"invalid tree formats": func(p *parts) { p.formats = types.TreeFormats{{Number: 0, EffectiveDay: 0}} },
	} {
		p := good()
		edit(&p)
		r := func() (r any) {
			defer func() { r = recover() }()
			build(p)
			return nil
		}()
		require.NotNil(t, r, name)
		if strings.Contains(name, "tree formats") {
			continue
		}
		err, ok := r.(error)
		require.True(t, ok, name)
		require.ErrorIs(t, err, types.ErrInvalidConfig, name)
	}
}
