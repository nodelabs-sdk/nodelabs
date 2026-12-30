package keeper_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// A date created in a block opens in it and is tallied in a later block,
// even when it is due at once: with a one-hour voting period and a one-hour
// tolerance, dates opened after a halt are due when they open, but the
// approve pass runs before the open pass.
func TestDateCreatedInBlockNotTalliedInIt(t *testing.T) {
	f := lifecycle(t)
	c := f.Config
	c.Approval.VotingPeriodTolerance = time.Hour
	f.SetConfig(c)
	p := validParams()
	p.Approval.VotingPeriod = time.Hour
	_, err := newMsgServer(f).UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))

	restart := at(t, "2026-11-16T09:30:00Z")
	ctx := block(t, f, 11, restart)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionCreated), 4)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionOpened), 4)
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionTallied), "created and opened in this block, so not tallied in it")
	for _, typ := range []string{"network", "staking"} {
		requireTime(t, restart, distributionOf(t, f, typ, "2026-11-14").NextTallyTime, "due at once")
	}

	// The next block tallies the first date of each type, one per type.
	ctx = block(t, f, 12, restart.Add(5*time.Second))
	ran := eventsOf(ctx, types.EventTypeDistributionTallied)
	require.Len(t, ran, 2)
	for _, e := range ran {
		require.Equal(t, "2026-11-14", attr(t, e, types.AttributeKeyDate))
	}
}

// The minimum voting period is checked again before each tally with the
// parameters in force: raising it holds back a date already voting, by
// moving next_tally_time to opened_time + voting_period − tolerance; lowering
// it does not bring one forward.
func TestVotingPeriodChangeAppliesToVotingDate(t *testing.T) {
	opened := at(t, "2026-11-15T00:00:02Z")

	t.Run("raised", func(t *testing.T) {
		tf := newTallyFixture(t)
		requireTime(t, at(t, "2026-11-18T00:00:00Z"), distributionOf(t, tf.Fixture, "network", voteDate).NextTallyTime)
		tf.govern(t, func(p *types.Params) { p.Approval.VotingPeriod = 96 * time.Hour })
		held := opened.Add(96*time.Hour - 10*time.Minute)

		ctx := tf.blockAt(t, firstTally)
		require.Empty(t, eventsOf(ctx, types.EventTypeDistributionTallied), "held back")
		requireTime(t, held, distributionOf(t, tf.Fixture, "network", voteDate).NextTallyTime)
		requireTime(t, held, distributionOf(t, tf.Fixture, "staking", voteDate).NextTallyTime)
		// Held: the next blocks before it write nothing.
		require.Empty(t, storeOps(t, tf.Fixture, func() { tf.blockAt(t, "2026-11-18T12:00:00Z") }))

		ctx = tf.blockAtTime(t, held)
		require.Len(t, eventsOf(ctx, types.EventTypeDistributionTallied), 2)
	})

	t.Run("lowered", func(t *testing.T) {
		tf := newTallyFixture(t)
		tf.govern(t, func(p *types.Params) { p.Approval.VotingPeriod = 24 * time.Hour })
		// The new minimum, Nov 15 23:50:02, has passed, but next_tally_time
		// is not brought forward.
		ctx := tf.blockAt(t, "2026-11-17T00:00:02Z")
		require.Empty(t, eventsOf(ctx, types.EventTypeDistributionTallied))
		requireTime(t, at(t, "2026-11-18T00:00:00Z"), distributionOf(t, tf.Fixture, "network", voteDate).NextTallyTime)
		ctx = tf.blockAt(t, firstTally)
		require.Len(t, eventsOf(ctx, types.EventTypeDistributionTallied), 2)
	})
}

// The approval spacing is checked again before each tally (D-13), and an
// approval moves no other date: the next date keeps its next_tally_time,
// and when that tally comes due before the spacing has passed nothing is
// tallied and the time moves to when it will have. Raising
// approval.min_interval after a date is approved holds the next date back
// further.
func TestMinIntervalChangeAppliesToNextDate(t *testing.T) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	// A short voting period, so 2026-11-15 opens due at Nov 16 01:00 and only
	// the spacing term holds it.
	tf.govern(t, func(p *types.Params) { p.Approval.VotingPeriod = time.Hour })
	tf.blockAt(t, "2026-11-16T00:00:02Z") // creates and opens 2026-11-15
	opened := at(t, "2026-11-16T01:00:00Z")
	requireTime(t, opened, distributionOf(t, tf.Fixture, "network", "2026-11-15").NextTallyTime)
	tf.blockAt(t, firstTally)
	require.Equal(t, types.StatusApproved, distributionOf(t, tf.Fixture, "network", voteDate).Status)
	approved := at(t, firstTally)
	requireTime(t, opened, distributionOf(t, tf.Fixture, "network", "2026-11-15").NextTallyTime, "the approval leaves it")

	// Due, but the spacing has not passed: no tally, and the time moves to
	// now + min_interval.
	ctx := tf.blockAt(t, "2026-11-18T01:00:02Z")
	for _, e := range eventsOf(ctx, types.EventTypeDistributionTallied) {
		require.NotEqual(t, "network", attr(t, e, types.AttributeKeyDistributionType))
	}
	tallied, err := tf.Keeper.Tallies.Has(tf.Ctx, collections.Join3("network", day(t, "2026-11-15"), uint32(1)))
	require.NoError(t, err)
	require.False(t, tallied, "nothing tallied")
	requireTime(t, approved.Add(12*time.Hour), distributionOf(t, tf.Fixture, "network", "2026-11-15").NextTallyTime, "approval + min_interval")

	tf.govern(t, func(p *types.Params) { p.Approval.MinInterval = 30 * time.Hour })
	ctx = tf.blockAtTime(t, approved.Add(12*time.Hour))
	for _, e := range eventsOf(ctx, types.EventTypeDistributionTallied) {
		require.NotEqual(t, "network", attr(t, e, types.AttributeKeyDistributionType))
	}
	requireTime(t, approved.Add(30*time.Hour), distributionOf(t, tf.Fixture, "network", "2026-11-15").NextTallyTime)
}

// With several dates of a type voting and due at once, no two approvals of
// the type are closer together than approval.min_interval: each later
// date is held back by the check before its tally, since an approval
// moves no other date.
func TestApprovalsSpacedWithSeveralVoting(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 3)
	// Nobody votes until four dates are VOTING and past their voting period.
	lc.noVotes = true
	lc.run(t, at(t, "2026-11-14T00:00:02Z"), at(t, "2026-11-20T00:00:02Z"), time.Hour, nil)
	voting := 0
	require.NoError(t, lc.Keeper.Distributions.Walk(lc.Ctx, collections.NewPrefixedPairRange[string, uint32]("network"),
		func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
			if d.Status == types.StatusVoting {
				voting++
			}
			return false, nil
		}))
	require.GreaterOrEqual(t, voting, 4)
	p, err := lc.Keeper.Params.Get(lc.Ctx)
	require.NoError(t, err)
	require.Positive(t, p.Approval.MinInterval)

	lc.noVotes = false
	var approvals []time.Time
	lc.run(t, at(t, "2026-11-20T00:00:02Z"), at(t, "2026-11-23T00:00:02Z"), time.Hour, func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeDistributionApproved) {
			if attr(t, e, types.AttributeKeyDistributionType) == "network" {
				approvals = append(approvals, ctx.BlockTime())
			}
		}
	})
	require.GreaterOrEqual(t, len(approvals), 4, "every waiting date is approved in turn")
	for i := 1; i < len(approvals); i++ {
		require.GreaterOrEqual(t, approvals[i].Sub(approvals[i-1]), p.Approval.MinInterval, "approvals %d and %d", i-1, i)
	}
}

// A vote stored under a key its own fields do not give is not counted, and
// is reported in the node's log, at each tally that skips it, naming the
// distribution whose tally skipped it, and by the invariant.
func TestVoteUnderWrongKeyNotCounted(t *testing.T) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	key := collections.Join4("network", day(t, voteDate), uint32(1), a.operator)
	v, err := tf.Keeper.Votes.Get(tf.Ctx, key)
	require.NoError(t, err)
	wrong := collections.Join4("network", day(t, voteDate), uint32(1), sample.AccAddress())
	require.NoError(t, tf.Keeper.Votes.Remove(tf.Ctx, key))
	require.NoError(t, tf.Keeper.Votes.Set(tf.Ctx, wrong, v))
	err = tf.Keeper.CheckRecordKeys(tf.Ctx)
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.ErrorContains(t, err, "is stored under")

	inBlockExecution(tf.Fixture)
	sink := useMetricsSink(t)
	tf.Logs.Reset()
	ctx := tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.False(t, rec.Approved)
	require.Zero(t, rec.VotesCounted)
	require.Zero(t, rec.Roots)
	for _, e := range removedEvents {
		require.Empty(t, eventsOf(ctx, e))
	}
	l := requireMismatchLog(t, mismatchLogs(t, tf.Fixture), keeper.LogStepTally, "network", voteDate, "vote", "operator")
	require.Equal(t, "network/"+voteDate+"/1/"+wrong.K4(), l.Key)
	require.Equal(t, uint32(1), l.Round)
	requireCounter(t, sink, 1, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "vote")...)

	// Logged and counted again at the next tally that skips it, and not in
	// a block with no tally.
	next := distributionOf(t, tf.Fixture, "network", voteDate).NextTallyTime
	require.NotNil(t, next)
	tf.Logs.Reset()
	tf.blockAtTime(t, next.Add(-time.Second))
	require.Empty(t, mismatchLogs(t, tf.Fixture), "no tally, no line")
	requireCounter(t, sink, 1, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "vote")...)
	tf.blockAtTime(t, *next)
	requireMismatchLog(t, mismatchLogs(t, tf.Fixture), keeper.LogStepTally, "network", voteDate, "vote", "operator")
	requireCounter(t, sink, 2, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "vote")...)
}

// A root whose candidate root does not join to it, or that has none, is not
// approved however its votes stand, and is reported.
func TestCandidateRootMismatchNotApproved(t *testing.T) {
	for name, c := range map[string]struct {
		breakIt func(tf *tallyFixture, key collections.Quad[string, uint32, uint32, []byte])
		fields  string
	}{
		"halves do not join": {func(tf *tallyFixture, key collections.Quad[string, uint32, uint32, []byte]) {
			vr, err := tf.Keeper.CandidateRoots.Get(tf.Ctx, key)
			require.NoError(t, err)
			vr.RewardsRoot = make([]byte, 32)
			require.NoError(t, tf.Keeper.CandidateRoots.Set(tf.Ctx, key, vr))
		}, "join"},
		"stored round differs": {func(tf *tallyFixture, key collections.Quad[string, uint32, uint32, []byte]) {
			vr, err := tf.Keeper.CandidateRoots.Get(tf.Ctx, key)
			require.NoError(t, err)
			vr.Round = 3
			require.NoError(t, tf.Keeper.CandidateRoots.Set(tf.Ctx, key, vr))
		}, "round"},
		"missing": {func(tf *tallyFixture, key collections.Quad[string, uint32, uint32, []byte]) {
			require.NoError(t, tf.Keeper.CandidateRoots.Remove(tf.Ctx, key))
		}, "missing"},
	} {
		t.Run(name, func(t *testing.T) {
			tf := newTallyFixture(t)
			a := tf.voterWith(t, 1000, 1000)
			tf.cast(t, a, "R")
			key := collections.Join4("network", day(t, voteDate), uint32(1), rootOf(a, "R"))
			c.breakIt(tf, key)
			require.Error(t, tf.Keeper.CheckInvariants(tf.Ctx))

			tf.Logs.Reset()
			tf.blockAt(t, firstTally)
			rec := tf.record(t, "network", voteDate, 1)
			require.False(t, rec.Approved)
			require.Equal(t, uint64(1), rec.VotesCounted, "the vote counts; the root cannot be approved")
			require.Equal(t, types.StatusVoting, distributionOf(t, tf.Fixture, "network", voteDate).Status)
			// No line of its own: it is a blocked reason, in the tally's
			// line, with the record and its fields.
			require.Empty(t, mismatchLogs(t, tf.Fixture))
			logged := blockedLogsAt(t, tf.Fixture, keeper.LogStepTally)
			var mine []logLine
			for _, l := range logged {
				if l.DistributionType == "network" && l.Date == voteDate {
					mine = append(mine, l)
				}
			}
			require.Len(t, mine, 1)
			require.Equal(t, types.TallyCandidateRootMismatch, mine[0].Reasons)
			require.Contains(t, mine[0].Detail, "candidate_root network/"+voteDate+"/1/")
			require.True(t, strings.HasSuffix(mine[0].Detail, ": "+c.fields), mine[0].Detail)
		})
	}
}

// A round record that is missing, or stored under a key its own fields do
// not give, does not stop the chain: the date is not tallied, the record is
// named in the node's log in every block, and other dates and types carry
// on.
func TestRoundRecordFaultSkipsDate(t *testing.T) {
	key := collections.Join3("network", day(t, voteDate), uint32(1))
	for name, c := range map[string]struct {
		breakIt func(tf *tallyFixture)
		fields  string
	}{
		"missing": {func(tf *tallyFixture) {
			require.NoError(t, tf.Keeper.DistributionRounds.Remove(tf.Ctx, key))
		}, "missing"},
		"stored round differs": {func(tf *tallyFixture) {
			r := tf.roundRecord(t, "network", voteDate, 1)
			r.Round = 3
			require.NoError(t, tf.Keeper.DistributionRounds.Set(tf.Ctx, key, r))
		}, "round"},
		"stored type and day differ": {func(tf *tallyFixture) {
			r := tf.roundRecord(t, "network", voteDate, 1)
			r.DistributionType, r.Day = "staking", r.Day+1
			require.NoError(t, tf.Keeper.DistributionRounds.Set(tf.Ctx, key, r))
		}, "distribution_type,day"},
	} {
		t.Run(name, func(t *testing.T) {
			tf := newTallyFixture(t)
			a := tf.voterWith(t, 1000, 1000)
			tf.cast(t, a, "R")
			c.breakIt(tf)
			require.Error(t, tf.Keeper.CheckInvariants(tf.Ctx))

			inBlockExecution(tf.Fixture)
			sink := useMetricsSink(t)
			tf.Logs.Reset()
			tf.blockAt(t, firstTally)
			require.False(t, tf.hasRecord(t, "network", voteDate, 1), "not tallied")
			require.Equal(t, types.StatusVoting, distributionOf(t, tf.Fixture, "network", voteDate).Status)
			l := requireMismatchLog(t, mismatchLogs(t, tf.Fixture), keeper.LogStepTally, "network", voteDate, "round", c.fields)
			require.Equal(t, "network/"+voteDate+"/1", l.Key)
			requireCounter(t, sink, 1, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "round")...)
			// The other type is tallied, and the type's later dates open.
			require.True(t, tf.hasRecord(t, "staking", voteDate, 1))
			for _, date := range []string{"2026-11-15", "2026-11-16", "2026-11-17"} {
				require.Equal(t, types.StatusVoting, distributionOf(t, tf.Fixture, "network", date).Status, date)
			}
			// The next block reports it again and still does not tally it.
			tf.Logs.Reset()
			tf.blockAt(t, "2026-11-18T00:00:07Z")
			requireMismatchLog(t, mismatchLogs(t, tf.Fixture), keeper.LogStepTally, "network", voteDate, "round", c.fields)
			requireCounter(t, sink, 2, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "round")...)
			require.False(t, tf.hasRecord(t, "network", voteDate, 1))
		})
	}
}

// The same when the faulty record is the previous date's, read for the
// catch-up term at opening: the date is not opened, and the other type's
// date opens.
func TestPreviousRoundRecordMissingSkipsOpening(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T12:00:00Z"))
	setApprovedDate(t, f, "network", "2026-11-13", types.StatusApproved, at(t, "2026-11-14T20:00:00Z"))
	require.NoError(t, f.Keeper.DistributionRounds.Remove(f.Ctx, collections.Join3("network", day(t, "2026-11-13"), uint32(1))))

	inBlockExecution(f)
	sink := useMetricsSink(t)
	f.Logs.Reset()
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, types.StatusWaiting, distributionOf(t, f, "network", "2026-11-14").Status)
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "staking", "2026-11-14").Status)
	// The line names the date not opened, Nov 14; the key names the
	// record at fault, Nov 13's round.
	l := requireMismatchLog(t, mismatchLogs(t, f), keeper.LogStepOpening, "network", "2026-11-14", "round", "missing")
	require.Equal(t, "network/2026-11-13/1", l.Key)
	require.Equal(t, uint32(0), l.Round)
	requireCounter(t, sink, 1, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "round")...)

	// In every block until it is corrected, counted each time.
	f.Logs.Reset()
	block(t, f, 12, at(t, "2026-11-15T00:00:02Z"))
	requireMismatchLog(t, mismatchLogs(t, f), keeper.LogStepOpening, "network", "2026-11-14", "round", "missing")
	requireCounter(t, sink, 2, keeper.MetricRecordMismatch, with(keeper.LabelRecord, "round")...)
}
