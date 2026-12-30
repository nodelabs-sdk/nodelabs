package keeper_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// approvedChain is a chain whose types start on 2026-11-01 and whose first
// block ran at 2026-11-10 00:00:05, creating and opening Nov 1 to Nov 9 of
// each type; none is due for a tally before 2026-11-12 23:50:05. The
// challenge period parameter is 0, so the end each test stores decides, and
// finalization.min_interval is minInterval.
func approvedChain(t *testing.T, minInterval time.Duration) *keepertest.Fixture {
	t.Helper()
	f := lifecycleFrom(t, "2026-11-01")
	block(t, f, 100, at(t, "2026-11-10T00:00:05Z"))
	setFinalization(t, f, 0, minInterval)
	return f
}

// setFinalization sets the finalization parameters through MsgUpdateParams.
func setFinalization(t *testing.T, f *keepertest.Fixture, challengePeriod, minInterval time.Duration) {
	t.Helper()
	p, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	p.Finalization.ChallengePeriod, p.Finalization.MinInterval = challengePeriod, minInterval
	_, err = newMsgServer(f).UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)
}

// approveByHand makes a VOTING date APPROVED as a tally would: its root and
// subtree roots, which join to the approved root written in its round record
// and in a candidate root with the same summary, a summary with rewards leaves and a total within its limits, approved
// at approved, with its challenge period ending at end.
func approveByHand(t *testing.T, f *keepertest.Fixture, typ, date string, approved, end time.Time, rewards uint64) {
	t.Helper()
	d := distributionOf(t, f, typ, date)
	require.Equal(t, types.StatusVoting, d.Status)
	var sr, rr merkle.Word
	copy(sr[:], votetest.Word("summary/"+date))
	copy(rr[:], votetest.Word("rewards/"+date))
	d.Status = types.StatusApproved
	root := merkle.Join(sr, rr).Bytes()
	d.Root, d.SummaryRoot, d.RewardsRoot = root, sr.Bytes(), rr.Bytes()
	summary := types.DistributionSummary{RewardCount: rewards, RewardTotal: math.NewInt(int64(rewards) * 100), RewardDenom: keepertest.TestRewardDenom,
		Algorithm: 1, TreeFormat: 1, SummaryLeafCount: 1}
	d.Summary = &summary
	d.ChallengePeriodEndTime = types.TimeRef(end)
	d.NextTallyTime = nil
	setDistribution(t, f, d)
	r := roundOf(t, f, typ, date, 1)
	r.ApprovedRoot = root
	r.ApprovedHeight, r.ApprovedTime = 100, types.TimeRef(approved)
	require.NoError(t, f.Keeper.DistributionRounds.Set(f.Ctx, collections.Join3(typ, d.Day, d.Round), r))
	require.NoError(t, f.Keeper.CandidateRoots.Set(f.Ctx, collections.Join4(typ, d.Day, d.Round, root), types.CandidateRoot{
		DistributionType: typ, Day: d.Day, Round: d.Round, Root: root, SummaryRoot: sr.Bytes(), RewardsRoot: rr.Bytes(), Summary: summary,
	}))
}

func statusOf(t *testing.T, f *keepertest.Fixture, typ, date string) types.DistributionStatus {
	t.Helper()
	return distributionOf(t, f, typ, date).Status
}

// eventDays lists events' distribution types and dates, as type/date.
func eventDays(t *testing.T, events []sdk.Event) []string {
	t.Helper()
	var out []string
	for _, e := range events {
		out = append(out, attr(t, e, types.AttributeKeyDistributionType)+"/"+attr(t, e, types.AttributeKeyDate))
	}
	return out
}

// An approved date finalizes at the first block at or after the end of its
// challenge period, never ahead of the date before it, and the next date no
// sooner than finalization.min_interval after the one before it. Blocks
// between write nothing.
func TestFinalizeAfterChallengePeriodInDateOrderWithSpacing(t *testing.T) {
	f := approvedChain(t, 12*time.Hour)
	approved := at(t, "2026-11-10T00:00:05Z")
	approveByHand(t, f, "network", "2026-11-01", approved, at(t, "2026-11-10T08:00:00Z"), 2)
	// Nov 2's challenge period ends first, but it waits for Nov 1.
	approveByHand(t, f, "network", "2026-11-02", approved, at(t, "2026-11-10T01:00:00Z"), 2)

	ctx := block(t, f, 101, at(t, "2026-11-10T07:59:59Z"))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-02"), "not ahead of Nov 1")
	require.Equal(t, day(t, "2026-10-31"), lastFinalizedDay(t, f, "network"))

	ctx = block(t, f, 102, at(t, "2026-11-10T08:00:00Z"))
	require.Equal(t, []string{"network/2026-11-01"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	d := distributionOf(t, f, "network", "2026-11-01")
	require.Equal(t, types.StatusFinalized, d.Status)
	require.Equal(t, int64(102), d.FinalizedHeight)
	requireTime(t, at(t, "2026-11-10T08:00:00Z"), d.FinalizedTime)
	require.Nil(t, d.ClosedTime)
	require.Equal(t, day(t, "2026-11-01"), lastFinalizedDay(t, f, "network"))
	require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-02"), "spacing")
	e := eventsOf(ctx, types.EventTypeDistributionFinalized)[0]
	require.Equal(t, "1", attr(t, e, types.AttributeKeyRound))
	require.Equal(t, "2", attr(t, e, types.AttributeKeyRewardCount))
	require.Equal(t, "200", attr(t, e, types.AttributeKeyRewardTotal))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionClosed))

	// Waiting on the spacing writes nothing.
	var idle = ctx
	require.Empty(t, storeOps(t, f, func() { idle = block(t, f, 103, at(t, "2026-11-10T19:59:59Z")) }))
	require.Empty(t, idle.EventManager().Events())
	ctx = block(t, f, 104, at(t, "2026-11-10T20:00:00Z"))
	require.Equal(t, []string{"network/2026-11-02"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	require.Equal(t, day(t, "2026-11-02"), lastFinalizedDay(t, f, "network"))

	// With finalized dates and nothing due, a block writes nothing.
	require.Empty(t, storeOps(t, f, func() { idle = block(t, f, 105, at(t, "2026-11-10T20:00:05Z")) }))
	require.Empty(t, idle.EventManager().Events())
}

// finalization.min_interval is read when a date is checked, so a raised
// value holds back the next date and a lowered one applies at once: the
// spacing is worked out from the date before's finalized_time, not stored
// (Technical reference 8.5).
func TestFinalizationSpacingFollowsParameter(t *testing.T) {
	f := approvedChain(t, 12*time.Hour)
	approved := at(t, "2026-11-10T00:00:05Z")
	for _, date := range []string{"2026-11-01", "2026-11-02", "2026-11-03"} {
		approveByHand(t, f, "network", date, approved, at(t, "2026-11-10T01:00:00Z"), 1)
	}
	block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
	require.Equal(t, types.StatusFinalized, statusOf(t, f, "network", "2026-11-01"))

	setFinalization(t, f, 0, 24*time.Hour)
	block(t, f, 102, at(t, "2026-11-10T13:00:00Z"))
	require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-02"), "raised: not 12 hours after")
	block(t, f, 103, at(t, "2026-11-11T01:00:00Z"))
	require.Equal(t, types.StatusFinalized, statusOf(t, f, "network", "2026-11-02"))

	setFinalization(t, f, 0, time.Hour)
	block(t, f, 104, at(t, "2026-11-11T02:00:00Z"))
	require.Equal(t, types.StatusFinalized, statusOf(t, f, "network", "2026-11-03"), "lowered: applies at once")
}

// With finalization.min_interval 0 a backlog of due dates finalizes in date
// order, at most performance.max_finalizations_per_block per type per
// block, the rest in the blocks after.
func TestFinalizationsPerBlockLimit(t *testing.T) {
	f := approvedChain(t, 0)
	c := f.Config
	c.Performance.MaxFinalizationsPerBlock = 3
	f.SetConfig(c)
	approved := at(t, "2026-11-10T00:00:05Z")
	dates := []string{"2026-11-01", "2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06", "2026-11-07"}
	for _, date := range dates {
		approveByHand(t, f, "network", date, approved, at(t, "2026-11-10T01:00:00Z"), 1)
		approveByHand(t, f, "staking", date, approved, at(t, "2026-11-10T01:00:00Z"), 1)
	}
	for i, want := range [][]string{dates[0:3], dates[3:6], dates[6:7]} {
		ctx := block(t, f, int64(101+i), at(t, "2026-11-10T01:00:00Z").Add(time.Duration(i)*time.Second))
		var network, staking []string
		for _, date := range want {
			network = append(network, "network/"+date)
			staking = append(staking, "staking/"+date)
		}
		require.Equal(t, append(network, staking...), eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)), "block %d", i)
		require.Equal(t, day(t, want[len(want)-1]), lastFinalizedDay(t, f, "network"))
		require.Equal(t, day(t, want[len(want)-1]), lastFinalizedDay(t, f, "staking"))
	}
	require.Equal(t, types.StatusVoting, statusOf(t, f, "network", "2026-11-08"))
}

// finalization.challenge_period is read when a date is approved: approval
// stores the end of the date's challenge period, and finalization waits for
// that stored end (Technical reference 8.4, 8.5). So a change to the
// parameter applies to dates approved after it. Raised after Nov 14 is
// approved, it does not delay Nov 14; lowered, it does not bring Nov 14
// forward; and Nov 15, approved after the change, gets the new period. No
// block moves a stored end or emits EventChallengePeriodExtended.
func TestChallengePeriodChangeAppliesToLaterApprovals(t *testing.T) {
	for name, period := range map[string]time.Duration{"raised": 96 * time.Hour, "lowered": time.Hour} {
		t.Run(name, func(t *testing.T) {
			tf := newTallyFixture(t)
			a := tf.voterWith(t, 1000, 1000)
			tf.cast(t, a, "R")
			var extended []sdk.Event
			run := func(when time.Time) sdk.Context {
				ctx := tf.blockAtTime(t, when)
				extended = append(extended, eventsOf(ctx, types.EventTypeChallengePeriodExtended)...)
				return ctx
			}
			// Daily blocks, so Nov 15 opens on Nov 16 and is due for a tally
			// on Nov 19.
			run(at(t, "2026-11-16T00:00:02Z"))
			run(at(t, "2026-11-17T00:00:02Z"))
			run(at(t, firstTally))
			end14 := at(t, "2026-11-21T00:00:02Z")
			requireTime(t, end14, distributionOf(t, tf.Fixture, "network", voteDate).ChallengePeriodEndTime, "72 hours")

			tf.govern(t, func(p *types.Params) { p.Finalization.ChallengePeriod = period })
			tf.castMsg(t, votetest.Seal(votetest.New(a.agent, "network", "2026-11-15", 1, 1, snapshotOf(t, tf.Fixture, "2026-11-15").Height, "R15",
				votetest.Total("network.node.trust", 700)), voteChain, 3))
			// Hourly blocks until Nov 15 is tallied and approved.
			for when := at(t, "2026-11-18T01:00:02Z"); statusOf(t, tf.Fixture, "network", "2026-11-15") != types.StatusApproved; when = when.Add(time.Hour) {
				require.True(t, when.Before(at(t, "2026-11-20T00:00:00Z")), "Nov 15 not approved")
				run(when)
			}
			d15 := distributionOf(t, tf.Fixture, "network", "2026-11-15")
			approved15 := tf.roundRecord(t, "network", "2026-11-15", 1).ApprovedTime
			requireTime(t, approved15.Add(period), d15.ChallengePeriodEndTime, "approved after the change: the new period")

			ctx := run(end14.Add(-time.Second))
			require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized), "not brought forward")
			ctx = run(end14)
			require.Equal(t, []string{"network/" + voteDate}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)), "not delayed")
			requireTime(t, end14, distributionOf(t, tf.Fixture, "network", voteDate).ChallengePeriodEndTime)

			// Nov 15 finalizes at its own end, and no sooner than
			// finalization.min_interval (12 hours) after Nov 14.
			due15 := d15.ChallengePeriodEndTime
			if spacing := end14.Add(12 * time.Hour); spacing.After(*due15) {
				due15 = types.TimeRef(spacing)
			}
			ctx = run(due15.Add(-time.Second))
			require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
			ctx = run(*due15)
			require.Equal(t, []string{"network/2026-11-15"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
			requireTime(t, approved15.Add(period), distributionOf(t, tf.Fixture, "network", "2026-11-15").ChallengePeriodEndTime)
			require.Empty(t, extended)
			require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
		})
	}
}

// A date that fails a check at finalization does not finalize, holds back
// the dates after it, and reports EventFinalizationBlocked once, however
// many blocks find it due: its finalization_blocked flag marks that it was
// reported (P-13). Once the record is repaired, it finalizes, the flag is
// cleared, and the dates behind it follow.
func TestFinalizationBlockedReportedOnce(t *testing.T) {
	for name, c := range map[string]struct {
		breakIt, repair func(t *testing.T, f *keepertest.Fixture)
		reason          string
	}{
		"roots do not join to the approved root": {
			breakIt: func(t *testing.T, f *keepertest.Fixture) { setApprovedRoot(t, f, votetest.Word("other")) },
			repair:  func(t *testing.T, f *keepertest.Fixture) { setApprovedRoot(t, f, nil) },
			reason:  types.BlockedApprovedRootMismatch,
		},
		"total over the allocation": {
			breakIt: func(t *testing.T, f *keepertest.Fixture) { setTotal(t, f, 1) },
			repair:  func(t *testing.T, f *keepertest.Fixture) { setTotal(t, f, -1) },
			reason:  types.BlockedAllocationExceeded,
		},
		"limit lowered under the total, then raised": {
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				f.Rules.Types["network"] = []keepertest.Rule{fixedRule(math.ZeroInt())}
			},
			repair: func(t *testing.T, f *keepertest.Fixture) {
				f.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(1))}
			},
			reason: types.BlockedAllocationExceeded,
		},
		"limits unavailable": {
			breakIt: func(t *testing.T, f *keepertest.Fixture) { f.Rules.Before = failWith(errors.New("rules broken")) },
			repair:  func(t *testing.T, f *keepertest.Fixture) { f.Rules.Before = nil },
			reason:  types.BlockedLimitUnavailable,
		},
		"both": {
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				setApprovedRoot(t, f, votetest.Word("other"))
				setTotal(t, f, 1)
			},
			repair: func(t *testing.T, f *keepertest.Fixture) { setApprovedRoot(t, f, nil); setTotal(t, f, -1) },
			reason: types.BlockedApprovedRootMismatch + "," + types.BlockedAllocationExceeded,
		},
		"round record missing": {
			breakIt: func(t *testing.T, f *keepertest.Fixture) {
				require.NoError(t, f.Keeper.DistributionRounds.Remove(f.Ctx, collections.Join3("network", day(t, "2026-11-01"), uint32(1))))
			},
			repair: func(t *testing.T, f *keepertest.Fixture) {
				approved := at(t, "2026-11-10T00:00:05Z")
				require.NoError(t, f.Keeper.DistributionRounds.Set(f.Ctx, collections.Join3("network", day(t, "2026-11-01"), uint32(1)), types.DistributionRound{
					DistributionType: "network", Day: day(t, "2026-11-01"), Round: 1, OpenedHeight: 100, OpenedTime: approved,
					ApprovedHeight: 100, ApprovedTime: types.TimeRef(approved),
				}))
				setApprovedRoot(t, f, nil)
			},
			reason: types.BlockedRecordMismatch,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := approvedChain(t, 0)
			approved := at(t, "2026-11-10T00:00:05Z")
			approveByHand(t, f, "network", "2026-11-01", approved, at(t, "2026-11-10T01:00:00Z"), 2)
			approveByHand(t, f, "network", "2026-11-02", approved, at(t, "2026-11-10T01:00:00Z"), 2)
			c.breakIt(t, f)

			var blocked []sdk.Event
			when := at(t, "2026-11-10T01:00:00Z")
			f.Logs.Reset()
			for i := 0; i < 6; i++ {
				ctx := block(t, f, int64(101+i), when.Add(time.Duration(i)*time.Hour))
				blocked = append(blocked, eventsOf(ctx, types.EventTypeFinalizationBlocked)...)
				require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
			}
			require.Len(t, blocked, 1, "reported once")
			require.Empty(t, mismatchLogs(t, f), "a blocked finalization is not a skipped step")
			logged := blockedLogsAt(t, f, keeper.LogStepFinalization)
			require.Len(t, logged, 1, "logged once, with the event")
			require.Equal(t, c.reason, logged[0].Reasons)
			require.Equal(t, "2026-11-01", logged[0].Date)
			require.Equal(t, "2026-11-01", attr(t, blocked[0], types.AttributeKeyDate))
			require.Equal(t, c.reason, attr(t, blocked[0], types.AttributeKeyReason))
			require.True(t, distributionOf(t, f, "network", "2026-11-01").FinalizationBlocked)
			require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-01"))
			require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-02"), "held back")
			require.False(t, distributionOf(t, f, "network", "2026-11-02").FinalizationBlocked)
			require.Equal(t, day(t, "2026-10-31"), lastFinalizedDay(t, f, "network"))
			// Staking is not held back by network.
			require.Equal(t, types.StatusVoting, statusOf(t, f, "staking", "2026-11-01"))

			c.repair(t, f)
			ctx := block(t, f, 120, when.Add(10*time.Hour))
			require.Equal(t, []string{"network/2026-11-01", "network/2026-11-02"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
			require.Empty(t, eventsOf(ctx, types.EventTypeFinalizationBlocked))
			require.False(t, distributionOf(t, f, "network", "2026-11-01").FinalizationBlocked)
			require.Equal(t, day(t, "2026-11-02"), lastFinalizedDay(t, f, "network"))
		})
	}
}

// setApprovedRoot sets network 2026-11-01's round's approved root to root,
// or, when root is nil, to the join of the distribution's halves.
func setApprovedRoot(t *testing.T, f *keepertest.Fixture, root []byte) {
	t.Helper()
	d := distributionOf(t, f, "network", "2026-11-01")
	if root == nil {
		var sr, rr merkle.Word
		copy(sr[:], d.SummaryRoot)
		copy(rr[:], d.RewardsRoot)
		root = merkle.Join(sr, rr).Bytes()
	}
	r := roundOf(t, f, "network", "2026-11-01", 1)
	r.ApprovedRoot = root
	require.NoError(t, f.Keeper.DistributionRounds.Set(f.Ctx, collections.Join3("network", d.Day, uint32(1)), r))
}

// setTotal sets network 2026-11-01's total to its allocation, read now,
// plus over when over is positive, else to 200.
func setTotal(t *testing.T, f *keepertest.Fixture, over int64) {
	t.Helper()
	total := math.NewInt(200)
	if over > 0 {
		total = allocationNow(t, f, "network", "2026-11-01").AddRaw(over)
	}
	editApprovedSummary(t, f, "network", "2026-11-01", func(s *types.DistributionSummary) { s.RewardTotal = total })
}

// A date with nothing to pay (R = 0) is closed in the block that finalizes
// it, with its closed fields and both events, and the spacing for the next
// date counts from it.
func TestNothingToPayClosesWhenFinalized(t *testing.T) {
	f := approvedChain(t, time.Hour)
	approved := at(t, "2026-11-10T00:00:05Z")
	approveByHand(t, f, "network", "2026-11-01", approved, at(t, "2026-11-10T01:00:00Z"), 0)
	approveByHand(t, f, "network", "2026-11-02", approved, at(t, "2026-11-10T01:00:00Z"), 3)

	ctx := block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
	d := distributionOf(t, f, "network", "2026-11-01")
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, int64(101), d.FinalizedHeight)
	require.Equal(t, d.FinalizedHeight, d.ClosedHeight)
	requireTime(t, d.FinalizedTime, d.ClosedTime)
	require.True(t, types.IsFinalized(d))
	require.Equal(t, []string{"network/2026-11-01"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	closed := eventsOf(ctx, types.EventTypeDistributionClosed)
	require.Equal(t, []string{"network/2026-11-01"}, eventDays(t, closed))
	require.Equal(t, "0", attr(t, closed[0], types.AttributeKeyRewardCount))
	require.Equal(t, day(t, "2026-11-01"), lastFinalizedDay(t, f, "network"))

	block(t, f, 102, at(t, "2026-11-10T01:59:59Z"))
	require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-02"))
	ctx = block(t, f, 103, at(t, "2026-11-10T02:00:00Z"))
	require.Equal(t, types.StatusFinalized, statusOf(t, f, "network", "2026-11-02"))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionClosed))
}

// What the later parts of stage 5 add holds a date back where the finalize
// walk already looks: a paused date (D-127, the type's pause, which exists
// now), a STALE date (not APPROVED, so the walk stops at it), and an open
// or reviewed challenge (part 2's hook, stood in for here). Each holds back
// the dates after it, and earlier dates still finalize.
func TestFinalizationHeldBackByPauseStaleAndChallenge(t *testing.T) {
	setup := func(t *testing.T) *keepertest.Fixture {
		f := approvedChain(t, 0)
		approved := at(t, "2026-11-10T00:00:05Z")
		for _, date := range []string{"2026-11-01", "2026-11-02", "2026-11-03"} {
			approveByHand(t, f, "network", date, approved, at(t, "2026-11-10T01:00:00Z"), 1)
		}
		return f
	}
	check := func(t *testing.T, f *keepertest.Fixture, height int64, when string, want ...types.DistributionStatus) {
		t.Helper()
		block(t, f, height, at(t, when))
		for i, date := range []string{"2026-11-01", "2026-11-02", "2026-11-03"} {
			require.Equal(t, want[i], statusOf(t, f, "network", date), date)
		}
	}
	fin, app := types.StatusFinalized, types.StatusApproved

	t.Run("paused", func(t *testing.T) {
		f := setup(t)
		s, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
		require.NoError(t, err)
		s.Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-02"), UpdatedHeight: 100, UpdatedTime: at(t, "2026-11-10T00:30:00Z"),
			UpdatedBy: f.Authority}
		require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, "network", s))
		check(t, f, 101, "2026-11-10T01:00:00Z", fin, app, app)
		check(t, f, 102, "2026-11-10T05:00:00Z", fin, app, app)
		// Lifted (part 3 adds the message, and its resume extension).
		s, err = f.Keeper.DistributionTypes.Get(f.Ctx, "network")
		require.NoError(t, err)
		s.Pause = nil
		require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, "network", s))
		check(t, f, 103, "2026-11-10T05:00:01Z", fin, fin, fin)
	})
	t.Run("stale", func(t *testing.T) {
		f := setup(t)
		d := distributionOf(t, f, "network", "2026-11-02")
		d.Status = types.StatusStale
		setDistribution(t, f, d)
		check(t, f, 101, "2026-11-10T01:00:00Z", fin, types.StatusStale, app)
		require.Equal(t, day(t, "2026-11-01"), lastFinalizedDay(t, f, "network"))
	})
	t.Run("challenge open or under review", func(t *testing.T) {
		// The walk reads only the date's open_challenge_count count, which
		// filing and the rulings keep (challenge_test.go files and rules
		// real challenges).
		f := setup(t)
		setOpen := func(n uint64) {
			d := distributionOf(t, f, "network", "2026-11-02")
			d.OpenChallengeCount = n
			setDistribution(t, f, d)
		}
		setOpen(2)
		check(t, f, 101, "2026-11-10T01:00:00Z", fin, app, app)
		check(t, f, 102, "2026-11-10T09:00:00Z", fin, app, app)
		setOpen(0)
		check(t, f, 103, "2026-11-10T09:00:01Z", fin, fin, fin)
	})
}

// "A normal day, end to end", to finalization: Network Nov 14 is approved at
// Nov 18 00:00:02, its 72-hour challenge period ends at Nov 21 00:00:02, it
// is not finalized a second before and is finalized at the first block
// after. The queries show it, and the invariants hold.
func TestScenarioNormalDayFinalized(t *testing.T) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	tf.blockAt(t, firstTally)
	d := distributionOf(t, tf.Fixture, "network", voteDate)
	require.Equal(t, types.StatusApproved, d.Status)
	requireTime(t, at(t, "2026-11-21T00:00:02Z"), d.ChallengePeriodEndTime)

	ctx := tf.blockAt(t, "2026-11-21T00:00:01Z")
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	ctx = tf.blockAt(t, "2026-11-21T00:00:04Z")
	require.Equal(t, []string{"network/" + voteDate}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	require.Equal(t, types.StatusFinalized, statusOf(t, tf.Fixture, "network", voteDate))

	q := queryServer(tf.Fixture)
	res, err := q.Distribution(tf.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: voteDate})
	require.NoError(t, err)
	require.Equal(t, types.StatusFinalized, res.Distribution.Status)
	requireTime(t, at(t, "2026-11-21T00:00:04Z"), res.Distribution.FinalizedTime)
	typ, err := q.DistributionType(tf.Ctx, &types.QueryDistributionTypeRequest{Id: "network"})
	require.NoError(t, err)
	require.Equal(t, voteDate, typ.DistributionType.LastFinalizedDate)
	list, err := q.Distributions(tf.Ctx, &types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusFinalized}})
	require.NoError(t, err)
	require.Len(t, list.Distributions, 1)
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
}

// With a challenge period of 0 (allowed for local testing) a date approved
// in a block is finalized in a later block, not in the one that approved
// it: the finalize walk runs before the approve walk, so a distribution
// moves at most one step per block.
func TestChallengePeriodZeroFinalizesInNextBlock(t *testing.T) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.govern(t, func(p *types.Params) { p.Finalization.ChallengePeriod = 0 })
	tf.cast(t, a, "R")
	ctx := tf.blockAt(t, firstTally)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionApproved), 1)
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	d := distributionOf(t, tf.Fixture, "network", voteDate)
	require.Equal(t, types.StatusApproved, d.Status)
	requireTime(t, at(t, firstTally), d.ChallengePeriodEndTime, "the challenge period ends as it starts")

	// The next block, even at the same time.
	ctx = tf.blockAt(t, firstTally)
	require.Equal(t, []string{"network/" + voteDate}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	require.Equal(t, types.StatusFinalized, statusOf(t, tf.Fixture, "network", voteDate))
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
}

// A type whose dates are finalized is not taken for one whose first date
// moved: its last_finalized_day is after the day before its first date, a
// restart passes the start-up checks, and the block step tells it from a
// moved type by the read of its distribution for yesterday, which creating
// distributions makes anyway, without seeking the type's first or newest
// distribution. The read count here catches a seek. The start-up checks of
// the first block after the restart seek by design, so the block after it is
// counted.
func TestTypeWithFinalizedDatesNotTakenForMoved(t *testing.T) {
	f := approvedChain(t, 0)
	approved := at(t, "2026-11-10T00:00:05Z")
	for _, date := range []string{"2026-11-01", "2026-11-02"} {
		approveByHand(t, f, "network", date, approved, at(t, "2026-11-10T01:00:00Z"), 1)
	}
	block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
	require.Equal(t, day(t, "2026-11-02"), lastFinalizedDay(t, f, "network"))
	f.SetTypes(f.Types...) // a restart
	ctx := block(t, f, 102, at(t, "2026-11-10T01:00:05Z"))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionTypeStartMoved))
	before, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-11-02"), before.LastFinalizedDay)

	r := storeReads(t, f, func() { ctx = block(t, f, 103, at(t, "2026-11-10T01:00:10Z")) })
	require.Zero(t, r.DistributionsIterated, "no seek for the type's first distribution")
	require.Zero(t, r.Writes)
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionTypeStartMoved))
	after, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.NoError(t, err)
	require.Equal(t, before, after)
}

// finalizedChain runs the tally fixture to a state with every status this
// stage reaches, and returns its export: network Nov 14 FINALIZED (two
// leaves), Nov 15 CLOSED (nothing to pay), Nov 16 APPROVED in its challenge
// period, Nov 17 to Nov 20 VOTING, and Nov 21 WAITING. The last is set by
// hand in the export: a date is created WAITING and opens in the same
// block, so only a stale date before it (part 3) leaves one WAITING in
// state, and this stage does not import STALE.
func finalizedChain(t *testing.T) (*tallyFixture, *types.GenesisState) {
	t.Helper()
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	voteOn := func(date, label string, totals ...types.RewardTypeAmount) {
		tf.castMsg(t, votetest.Seal(votetest.New(a.agent, "network", date, 1, 1, snapshotOf(t, tf.Fixture, date).Height, label, totals...), voteChain, 3))
	}
	two := []types.RewardTypeAmount{votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)}
	voteOn("2026-11-14", "R14", two...)
	tf.blockAt(t, "2026-11-16T00:00:02Z")
	voteOn("2026-11-15", "E15")
	tf.blockAt(t, "2026-11-17T00:00:02Z")
	voteOn("2026-11-16", "R16", two...)
	for _, when := range []string{"2026-11-18T00:00:02Z", "2026-11-19T00:00:02Z", "2026-11-20T00:00:02Z", "2026-11-21T00:00:02Z", "2026-11-22T00:00:02Z"} {
		tf.blockAt(t, when)
	}
	want := map[string]types.DistributionStatus{
		"2026-11-14": types.StatusFinalized, "2026-11-15": types.StatusClosed, "2026-11-16": types.StatusApproved,
		"2026-11-17": types.StatusVoting, "2026-11-20": types.StatusVoting, "2026-11-21": types.StatusVoting,
	}
	for date, s := range want {
		require.Equal(t, s, statusOf(t, tf.Fixture, "network", date), date)
	}
	require.Equal(t, day(t, "2026-11-15"), lastFinalizedDay(t, tf.Fixture, "network"))
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))

	gs, err := tf.Keeper.ExportGenesis(tf.Ctx)
	require.NoError(t, err)
	newest := day(t, "2026-11-21")
	for i, d := range gs.Distributions {
		if d.DistributionType == "network" && d.Day == newest {
			d.Status, d.Round, d.NextTallyTime = types.StatusWaiting, 0, nil
			gs.Distributions[i] = d
		}
	}
	var rounds []types.DistributionRound
	for _, r := range gs.DistributionRounds {
		if r.DistributionType != "network" || r.Day != newest {
			rounds = append(rounds, r)
		}
	}
	gs.DistributionRounds = rounds
	return tf, gs
}

// Export then import gives identical state with waiting, voting, approved,
// finalized and closed dates, a type state whose last_finalized_day has
// moved, and the votes, tallies and rounds of the finalized dates; the
// invariants hold on the imported state, and the next block carries on.
func TestGenesisRoundTripWithFinalizedDates(t *testing.T) {
	tf, gs := finalizedChain(t)
	require.NoError(t, gs.ValidateWithTypes(tf.Keeper.TypeDefinitions()))
	seen := map[types.DistributionStatus]bool{}
	for _, d := range gs.Distributions {
		seen[d.Status] = true
	}
	for _, s := range []types.DistributionStatus{types.StatusWaiting, types.StatusVoting, types.StatusApproved, types.StatusFinalized, types.StatusClosed} {
		require.True(t, seen[s], s.String())
	}

	f := importInto(t, tf.votingFixture, gs)
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// The imported chain opens the WAITING date and finalizes Nov 16 when
	// its challenge period ends.
	ctx := block(t, f, 20, at(t, "2026-11-23T00:00:03Z"))
	require.Equal(t, types.StatusVoting, statusOf(t, f, "network", "2026-11-21"))
	require.Equal(t, []string{"network/2026-11-16"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// Genesis validation, and so the invariant that validates an export,
// refuses a type state whose last_finalized_day disagrees with its dates,
// and finalized or closed dates that finalization does not write.
func TestGenesisFinalizationValidation(t *testing.T) {
	tf, base := finalizedChain(t)
	defs := tf.Keeper.TypeDefinitions()
	dist := func(gs *types.GenesisState, date string) *types.Distribution {
		for i := range gs.Distributions {
			if gs.Distributions[i].DistributionType == "network" && gs.Distributions[i].Day == day(t, date) {
				return &gs.Distributions[i]
			}
		}
		t.Fatalf("no network %s", date)
		return nil
	}
	state := func(gs *types.GenesisState) *types.DistributionType {
		for i := range gs.DistributionTypes {
			if gs.DistributionTypes[i].Id == "network" {
				return &gs.DistributionTypes[i]
			}
		}
		t.Fatal("no network state")
		return nil
	}
	for name, c := range map[string]struct {
		mutate func(gs *types.GenesisState)
		want   string
	}{
		"last_finalized_day before a finalized date": {func(gs *types.GenesisState) {
			state(gs).LastFinalizedDay = day(t, "2026-11-14")
		},
			`has last_finalized_day 2026-11-14, but 2026-11-15 after it is finalized`},
		"last_finalized_day at the day before the start": {func(gs *types.GenesisState) {
			state(gs).LastFinalizedDay = day(t, "2026-11-13")
		},
			`has last_finalized_day 2026-11-13, but 2026-11-14 after it is finalized`},
		"last_finalized_day on an approved date": {func(gs *types.GenesisState) { state(gs).LastFinalizedDay = day(t, "2026-11-16") },
			`has last_finalized_day 2026-11-16, but 2026-11-16 is APPROVED: every date to it is FINALIZED or CLOSED`},
		"last_finalized_day past the newest date": {func(gs *types.GenesisState) { state(gs).LastFinalizedDay = day(t, "2026-11-30") },
			`has last_finalized_day 2026-11-30, but no distribution for 2026-11-22`},
		"last_finalized_day before the day before the start": {func(gs *types.GenesisState) {
			state(gs).LastFinalizedDay = day(t, "2026-11-12")
		},
			`has last_finalized_day 2026-11-12, before the day before its first date 2026-11-14`},
		"FINALIZED with nothing to pay": {func(gs *types.GenesisState) { dist(gs, "2026-11-15").Status = types.StatusFinalized },
			"FINALIZED with no reward leaves"},
		"CLOSED with leaves to pay": {func(gs *types.GenesisState) {
			d := dist(gs, "2026-11-14")
			d.Status, d.ClosedHeight, d.ClosedTime = types.StatusClosed, d.FinalizedHeight, d.FinalizedTime
		}, "CLOSED with 0 of 2 rewards"},
		"CLOSED in another block than finalized": {func(gs *types.GenesisState) { dist(gs, "2026-11-15").ClosedHeight++ },
			"closes in the block that finalizes it"},
		"CLOSED at another time than finalized": {func(gs *types.GenesisState) {
			d := dist(gs, "2026-11-15")
			d.ClosedTime = types.TimeRef(d.FinalizedTime.Add(time.Second))
		}, "closes in the block that finalizes it"},
		"FINALIZED with closed fields": {func(gs *types.GenesisState) { dist(gs, "2026-11-14").ClosedHeight = 5 },
			"a FINALIZED distribution carries closed fields"},
		"FINALIZED with no finalized_height": {func(gs *types.GenesisState) { dist(gs, "2026-11-14").FinalizedHeight = 0 },
			"has a finalized_height of at least 1"},
		"finalized before its challenge period ended": {func(gs *types.GenesisState) {
			d := dist(gs, "2026-11-14")
			d.FinalizedTime = types.TimeRef(d.ChallengePeriodEndTime.Add(-time.Second))
		}, "finalized before its challenge period ended"},
		"finalized after the date after it": {func(gs *types.GenesisState) {
			dist(gs, "2026-11-14").FinalizedTime = types.TimeRef(dist(gs, "2026-11-15").FinalizedTime.Add(time.Second))
		}, `has 2026-11-15 finalized before the date before it`},
		"finalized_height on an APPROVED date": {func(gs *types.GenesisState) { dist(gs, "2026-11-16").FinalizedHeight = 5 },
			"carries finalization fields, but it is APPROVED"},
		"finalization_blocked on a FINALIZED date": {func(gs *types.GenesisState) { dist(gs, "2026-11-14").FinalizationBlocked = true },
			"only an APPROVED one can be blocked"},
		"approved date whose roots do not join": {func(gs *types.GenesisState) { dist(gs, "2026-11-16").RewardsRoot = votetest.Word("other") },
			"distribution network 2026-11-16 does not match its approved root (join)"},
	} {
		gs := cloneGenesis(t, tf.Fixture, base)
		c.mutate(gs)
		require.ErrorContains(t, gs.ValidateWithTypes(defs), c.want, name)
	}
	// The flag on an APPROVED date is accepted: the next block finalizes
	// the date if its checks pass, and clears it.
	gs := cloneGenesis(t, tf.Fixture, base)
	dist(gs, "2026-11-16").FinalizationBlocked = true
	require.NoError(t, gs.ValidateWithTypes(defs))
	require.ErrorIs(t, func() error {
		gs := cloneGenesis(t, tf.Fixture, base)
		dist(gs, "2026-11-16").RewardsRoot = votetest.Word("other")
		return gs.ValidateWithTypes(defs)
	}(), types.ErrApprovedRootMismatch)
}

// cloneGenesis returns a deep copy of gs.
func cloneGenesis(t *testing.T, f *keepertest.Fixture, gs *types.GenesisState) *types.GenesisState {
	t.Helper()
	bz, err := f.Cdc.MarshalJSON(gs)
	require.NoError(t, err)
	var out types.GenesisState
	require.NoError(t, f.Cdc.UnmarshalJSON(bz, &out))
	return &out
}

// A distribution record read by the walk is checked against the key it was
// read from. One stored under another date's key, whatever its status, is
// not finalized, approved or opened; no date after it moves; the type's
// last_finalized_day does not pass it; and the block writes it once to the
// node's log (record distribution), though three walks reach it.
// The date before it still finalizes, and the other type carries on.
func TestDistributionRecordUnderWrongKeyEndsWalk(t *testing.T) {
	approved := at(t, "2026-11-10T00:00:05Z")
	due := at(t, "2026-11-13T00:00:00Z") // after every date's tally is due
	for name, misfile := range map[string]func(t *testing.T, f *keepertest.Fixture) types.Distribution{
		"approved and due": func(t *testing.T, f *keepertest.Fixture) types.Distribution {
			approveByHand(t, f, "network", "2026-11-02", approved, due, 1)
			return distributionOf(t, f, "network", "2026-11-02")
		},
		"voting and due for a tally": func(t *testing.T, f *keepertest.Fixture) types.Distribution {
			return distributionOf(t, f, "network", "2026-11-02")
		},
		"waiting": func(t *testing.T, f *keepertest.Fixture) types.Distribution {
			d := distributionOf(t, f, "network", "2026-11-02")
			d.Status, d.Round, d.NextTallyTime = types.StatusWaiting, 0, nil
			return d
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := approvedChain(t, 0)
			approveByHand(t, f, "network", "2026-11-01", approved, due, 1)
			// Nov 3 is WAITING, so the open walk would open it if it got there.
			d3 := distributionOf(t, f, "network", "2026-11-03")
			d3.Status, d3.Round, d3.NextTallyTime = types.StatusWaiting, 0, nil
			setDistribution(t, f, d3)
			wrong := misfile(t, f)
			wrong.Day = day(t, "2026-11-03")
			key := collections.Join("network", day(t, "2026-11-02"))
			require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, key, wrong))

			later := map[string]types.Distribution{}
			for d := day(t, "2026-11-03"); d <= day(t, "2026-11-09"); d++ {
				later[types.DateFromDay(d)] = distributionOf(t, f, "network", types.DateFromDay(d))
			}

			f.Logs.Reset()
			ctx := block(t, f, 101, due)
			require.Equal(t, []string{"network/2026-11-01"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
			require.Equal(t, day(t, "2026-11-01"), lastFinalizedDay(t, f, "network"))
			got, err := f.Keeper.Distributions.Get(f.Ctx, key)
			require.NoError(t, err)
			require.Equal(t, wrong, got, "not finalized, approved or opened")
			for date, d := range later {
				require.Equal(t, d, distributionOf(t, f, "network", date), "%s does not move", date)
			}
			var networkTallies, stakingTallies []string
			for _, e := range eventsOf(ctx, types.EventTypeTallyRun) {
				if attr(t, e, types.AttributeKeyDistributionType) == "network" {
					networkTallies = append(networkTallies, attr(t, e, types.AttributeKeyDate))
				} else {
					stakingTallies = append(stakingTallies, attr(t, e, types.AttributeKeyDate))
				}
			}
			require.Empty(t, networkTallies)
			require.Equal(t, []string{"2026-11-01"}, stakingTallies, "the other type carries on")
			// The block creates Nov 10 to Nov 12 of each type; only staking's
			// open.
			for _, e := range eventsOf(ctx, types.EventTypeDistributionOpened) {
				require.Equal(t, "staking", attr(t, e, types.AttributeKeyDistributionType))
			}
			require.Equal(t, types.StatusWaiting, statusOf(t, f, "network", "2026-11-12"))
			require.Empty(t, eventsOf(ctx, removedEvents[0]))
			l := requireMismatchLog(t, mismatchLogs(t, f), keeper.LogStepFinalization, "network", "2026-11-02", "distribution", "day")
			require.Equal(t, "network/2026-11-02", l.Key, "logged once in the block")
		})
	}
}

// A chain with a blocked approved date exports, and the export does not
// import: genesis accepts only states that satisfy the invariants, and a
// blocked date is a fault to repair (finalizationFaults). For each reason
// the date is blocked, the block reports it, export succeeds, and both
// genesis validation and import refuse it with the error that names the
// fault; the invariants report it too.
func TestBlockedDateExportsAndDoesNotImport(t *testing.T) {
	for name, c := range map[string]struct {
		breakIt func(t *testing.T, tf *tallyFixture)
		reason  string
		want    string
		is      error
	}{
		"roots do not join to the approved root": {
			breakIt: func(t *testing.T, tf *tallyFixture) {
				d := distributionOf(t, tf.Fixture, "network", "2026-11-16")
				d.RewardsRoot = votetest.Word("other")
				setDistribution(t, tf.Fixture, d)
			},
			reason: types.BlockedApprovedRootMismatch,
			want:   "distribution network 2026-11-16 does not match its approved root (join)",
			is:     types.ErrApprovedRootMismatch,
		},
		"round record unusable": {
			breakIt: func(t *testing.T, tf *tallyFixture) {
				require.NoError(t, tf.Keeper.DistributionRounds.Remove(tf.Ctx, collections.Join3("network", day(t, "2026-11-16"), uint32(1))))
			},
			reason: types.BlockedRecordMismatch,
			want:   "no round record for its round 1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			tf, _ := finalizedChain(t)
			c.breakIt(t, tf)
			// Nov 16's challenge period has ended, and Nov 15 was finalized
			// more than finalization.min_interval before.
			ctx := tf.blockAt(t, "2026-11-23T00:00:03Z")
			blocked := eventsOf(ctx, types.EventTypeFinalizationBlocked)
			require.Len(t, blocked, 1)
			require.Equal(t, "2026-11-16", attr(t, blocked[0], types.AttributeKeyDate))
			require.Equal(t, c.reason, attr(t, blocked[0], types.AttributeKeyReason))
			require.True(t, distributionOf(t, tf.Fixture, "network", "2026-11-16").FinalizationBlocked)

			gs, err := tf.Keeper.ExportGenesis(tf.Ctx)
			require.NoError(t, err, "export succeeds")
			err = gs.ValidateWithTypes(tf.Keeper.TypeDefinitions())
			require.ErrorContains(t, err, c.want)
			if c.is != nil {
				require.ErrorIs(t, err, c.is)
			}
			_, err = tf.ImportFresh(t, gs, nil)
			require.ErrorContains(t, err, c.want, "import is refused")
			require.ErrorContains(t, tf.Keeper.CheckInvariants(tf.Ctx), c.want)
		})
	}
}

// A total exactly equal to the allocation is within it: the date finalizes
// (D-64 refuses only a total over the allocation).
func TestFinalizeTotalEqualToAllocation(t *testing.T) {
	f := approvedChain(t, 0)
	approveByHand(t, f, "network", "2026-11-01", at(t, "2026-11-10T00:00:05Z"), at(t, "2026-11-10T01:00:00Z"), 2)
	total := allocationNow(t, f, "network", "2026-11-01")
	editApprovedSummary(t, f, "network", "2026-11-01", func(s *types.DistributionSummary) { s.RewardTotal = total })

	ctx := block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
	require.Equal(t, []string{"network/2026-11-01"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	require.Empty(t, eventsOf(ctx, types.EventTypeFinalizationBlocked))
	require.Equal(t, types.StatusFinalized, statusOf(t, f, "network", "2026-11-01"))
}

// In one block a type's first unfinalized date finalizes and the next,
// VOTING and due, is tallied: the approve walk starts after the dates the
// finalize walk finalized, not at the type's first unfinalized date as it
// stood before the block (which is FINALIZED by then and would stop it).
func TestFinalizeAndTallyInOneBlock(t *testing.T) {
	f := approvedChain(t, 0)
	when := at(t, "2026-11-13T00:00:00Z") // Nov 2's tally is due
	approveByHand(t, f, "network", "2026-11-01", at(t, "2026-11-10T00:00:05Z"), when, 1)

	ctx := block(t, f, 101, when)
	require.Equal(t, []string{"network/2026-11-01"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	var network []string
	for _, e := range eventsOf(ctx, types.EventTypeTallyRun) {
		if attr(t, e, types.AttributeKeyDistributionType) == "network" {
			network = append(network, attr(t, e, types.AttributeKeyDate))
		}
	}
	require.Equal(t, []string{"2026-11-02"}, network)
	_, err := f.Keeper.Tallies.Get(f.Ctx, collections.Join3("network", day(t, "2026-11-02"), uint32(1)))
	require.NoError(t, err)
}

// The finalize walk starts after last_finalized_day and reads the type's
// last finalized date as the date before. If that date is missing, or is
// not FINALIZED or CLOSED, the state breaks the rule on last_finalized_day:
// the type's next date is held, last_finalized_day stays, and the block
// reports the date once with EventFinalizationBlocked, reason
// record_mismatch, naming the record distribution.
func TestFinalizeHeldWhenLastFinalizedDateIsWrong(t *testing.T) {
	for name, c := range map[string]struct {
		breakIt func(t *testing.T, f *keepertest.Fixture)
		fields  string
	}{
		"missing": {func(t *testing.T, f *keepertest.Fixture) {
			require.NoError(t, f.Keeper.Distributions.Remove(f.Ctx, collections.Join("network", day(t, "2026-11-01"))))
		}, "missing"},
		"not finalized": {func(t *testing.T, f *keepertest.Fixture) {
			d := distributionOf(t, f, "network", "2026-11-01")
			d.Status, d.FinalizedHeight, d.FinalizedTime = types.StatusApproved, 0, nil
			setDistribution(t, f, d)
		}, "status"},
	} {
		t.Run(name, func(t *testing.T) {
			f := approvedChain(t, 0)
			approved := at(t, "2026-11-10T00:00:05Z")
			approveByHand(t, f, "network", "2026-11-01", approved, at(t, "2026-11-10T01:00:00Z"), 1)
			approveByHand(t, f, "network", "2026-11-02", approved, at(t, "2026-11-10T02:00:00Z"), 1)
			block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
			require.Equal(t, day(t, "2026-11-01"), lastFinalizedDay(t, f, "network"))
			c.breakIt(t, f)

			// FinalizationPreview reads the date before as the walk does.
			res := previewOf(t, f, "2026-11-02")
			f.Logs.Reset()
			ctx := block(t, f, 102, at(t, "2026-11-10T02:00:00Z"))
			requirePreviewIsFinalization(t, f, ctx, "2026-11-02", res)
			require.Equal(t, "distribution network/2026-11-01: "+c.fields, res.Problems[0].Detail)
			require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
			require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-02"), "held")
			require.Equal(t, day(t, "2026-11-01"), lastFinalizedDay(t, f, "network"))
			require.Empty(t, mismatchLogs(t, f), "a blocked finalization is not a skipped step")
			require.Len(t, blockedLogsAt(t, f, keeper.LogStepFinalization), 1)
			mm := eventsOf(ctx, types.EventTypeFinalizationBlocked)
			require.Len(t, mm, 1)
			require.Equal(t, types.BlockedRecordMismatch, attr(t, mm[0], types.AttributeKeyReason))
			require.Equal(t, "distribution", attr(t, mm[0], types.AttributeKeyRecord))
			require.Equal(t, "network/2026-11-01", attr(t, mm[0], types.AttributeKeyKey))
			require.Equal(t, c.fields, attr(t, mm[0], types.AttributeKeyFields))
			require.Equal(t, "2026-11-02", attr(t, mm[0], types.AttributeKeyDate))
		})
	}
}

// Genesis requires of a FINALIZED or CLOSED date the approving records an
// APPROVED date needs: its round record's approval, the tally record that
// approved it, and the candidate root of its approved root. A vote recorded at
// or after the approval is refused on a finalized or closed date as on an
// approved one.
func TestGenesisFinalizedDatesNeedApprovingRecords(t *testing.T) {
	tf, base := finalizedChain(t)
	defs := tf.Keeper.TypeDefinitions()
	for _, date := range []string{"2026-11-14", "2026-11-15"} { // FINALIZED, CLOSED
		dd := day(t, date)
		isRound := func(typ string, d, round uint32) bool { return typ == "network" && d == dd && round == 1 }
		for name, c := range map[string]struct {
			mutate func(gs *types.GenesisState)
			want   string
		}{
			"round record without its approval": {func(gs *types.GenesisState) {
				for i, r := range gs.DistributionRounds {
					if isRound(r.DistributionType, r.Day, r.Round) {
						r.ApprovedRoot, r.ApprovedHeight, r.ApprovedTime = nil, 0, nil
						gs.DistributionRounds[i] = r
					}
				}
			}, "approved_height 0 is less than 1"},
			"no tally record that approved it": {func(gs *types.GenesisState) {
				var recs []types.Tally
				for _, r := range gs.Tallies {
					if !isRound(r.DistributionType, r.Day, r.Round) {
						recs = append(recs, r)
					}
				}
				var rts []types.RootTally
				for _, r := range gs.RootTallies {
					if !isRound(r.DistributionType, r.Day, r.Round) {
						rts = append(rts, r)
					}
				}
				gs.Tallies, gs.RootTallies = recs, rts
			}, "has no tally that approved it"},
			"no candidate root for its approved root": {func(gs *types.GenesisState) {
				var kept []types.CandidateRoot
				for _, v := range gs.CandidateRoots {
					if !isRound(v.DistributionType, v.Day, v.Round) {
						kept = append(kept, v)
					}
				}
				require.Less(t, len(kept), len(gs.CandidateRoots))
				gs.CandidateRoots = kept
			}, "no candidate root for its root"},
			// Pruning finished the finalized date's votes; one left behind
			// is refused.
			"vote left on a pruned date": {func(gs *types.GenesisState) {
				var kept []types.Vote
				for _, v := range gs.Votes {
					if v.DistributionType != "network" || v.Day != dd {
						kept = append(kept, v)
					}
				}
				gs.Votes = append(kept, types.Vote{DistributionType: "network", Day: dd, Round: 1,
					Operator: sample.AccAddress(), Agent: sample.AccAddress()})
				gs.DistributionPruning = append(gs.DistributionPruning, types.DistributionPruning{DistributionType: "network", Day: dd,
					Votes: &types.PruningProgress{StartedHeight: 1, FinishedHeight: 1}})
			}, "finished_height 1, but 1 of them are left"},
		} {
			gs := cloneGenesis(t, tf.Fixture, base)
			c.mutate(gs)
			require.ErrorContains(t, gs.ValidateWithTypes(defs), c.want, "%s: %s", date, name)
		}
	}
}

// The walk that first reads a distribution stored under a wrong key names
// itself in the node's log: when the finalize walk stops at a date whose
// challenge period has not ended, the tally walk is the one that reads the
// next date, and its line says step=tally.
func TestWrongKeyMetByTallyWalkLogsTally(t *testing.T) {
	approved := at(t, "2026-11-10T00:00:05Z")
	due := at(t, "2026-11-13T00:00:00Z") // after every date's tally is due
	f := approvedChain(t, 0)
	approveByHand(t, f, "network", "2026-11-01", approved, at(t, "2026-11-20T00:00:00Z"), 1)
	wrong := distributionOf(t, f, "network", "2026-11-02")
	require.Equal(t, types.StatusVoting, wrong.Status)
	wrong.Day = day(t, "2026-11-03")
	require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, collections.Join("network", day(t, "2026-11-02")), wrong))

	f.Logs.Reset()
	ctx := block(t, f, 101, due)
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	l := requireMismatchLog(t, mismatchLogs(t, f), keeper.LogStepTally, "network", "2026-11-02", "distribution", "day")
	require.Equal(t, "tally", l.Step)
}
