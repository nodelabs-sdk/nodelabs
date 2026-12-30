package keeper_test

import (
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// recordsChain is a live chain on 2026-12-08 10:00: Dec 1 FINALIZED, Dec 2
// to 4 APPROVED, Dec 5 to 7 VOTING.
func recordsChain(t *testing.T) *liveChain {
	t.Helper()
	lc := newLiveChain(t, "2026-12-01", 1)
	lc.run(t, at(t, "2026-12-01T23:00:02Z"), at(t, "2026-12-08T10:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-12-01").Status)
	for _, date := range dates(t, "2026-12-02", "2026-12-04") {
		require.Equal(t, types.StatusApproved, lc.dist(t, date).Status, date)
	}
	for _, date := range dates(t, "2026-12-05", "2026-12-07") {
		require.Equal(t, types.StatusVoting, lc.dist(t, date).Status, date)
	}
	return lc
}

// requireApprovedRoot checks that a date carries its root, both halves and
// its summary, the root being its round's approved root; or, when want is
// false, none of them.
func requireApprovedRoot(t *testing.T, lc *liveChain, date string, want bool) {
	t.Helper()
	d := lc.dist(t, date)
	if !want {
		require.Empty(t, d.Root, date)
		require.Empty(t, d.SummaryRoot, date)
		require.Empty(t, d.RewardsRoot, date)
		require.Nil(t, d.Summary, date)
		return
	}
	require.True(t, d.HasApprovedRoot(), date)
	require.Equal(t, lc.round(t, date, d.Round).ApprovedRoot, d.Root, date)
	require.True(t, types.JoinsTo(d.SummaryRoot, d.RewardsRoot, d.Root), date)
}

// The root and summary are stored only with an approved root: waiting,
// voting and stale dates carry none of them; approved and finalized dates
// all four. An uphold clears them on every date it makes stale, the round
// keeping its approved root; after a reset the new round's approval writes
// them again. next_tally_time is set only while VOTING. Each state exports
// and imports with the same fields set.
func TestApprovedRootOnlyWithApproval(t *testing.T) {
	lc := recordsChain(t)
	requireApprovedRoot(t, lc, "2026-12-01", true)
	for _, date := range dates(t, "2026-12-02", "2026-12-04") {
		requireApprovedRoot(t, lc, date, true)
		d := lc.dist(t, date)
		require.Nil(t, d.NextTallyTime, date)
		require.NotNil(t, d.ChallengePeriodEndTime, date)
	}
	for _, date := range dates(t, "2026-12-05", "2026-12-07") {
		requireApprovedRoot(t, lc, date, false)
		require.NotNil(t, lc.dist(t, date).NextTallyTime, date)
	}
	require.Nil(t, lc.dist(t, "2026-12-01").NextTallyTime)
	lc.roundTrip(t)

	// Uphold on Dec 3: Dec 3 and 4 from APPROVED, Dec 5 to 7 from VOTING.
	ctx := lc.tx(t, "2026-12-08T10:00:05Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-12-03"))
	requireApprovedRoot(t, lc, "2026-12-02", true)
	for _, date := range dates(t, "2026-12-03", "2026-12-07") {
		d := lc.dist(t, date)
		require.Equal(t, types.StatusStale, d.Status, date)
		requireApprovedRoot(t, lc, date, false)
		require.Nil(t, d.NextTallyTime, date)
	}
	require.NotEmpty(t, lc.round(t, "2026-12-03", 1).ApprovedRoot, "the round keeps its approved root")
	require.NotNil(t, lc.dist(t, "2026-12-03").ChallengePeriodEndTime, "kept until a reset")
	lc.roundTrip(t)

	// The next round's approval writes the root and summary again.
	resetAndReopen(t, lc, at(t, "2026-12-08T11:00:00Z"))
	requireApprovedRoot(t, lc, "2026-12-03", false)
	lc.run(t, at(t, "2026-12-08T12:00:02Z"), at(t, "2026-12-15T00:00:00Z"), time.Hour, nil)
	d := lc.dist(t, "2026-12-03")
	require.Equal(t, uint32(2), d.Round)
	require.True(t, d.Status.ApprovedOrLater(), d.Status.ShortName())
	requireApprovedRoot(t, lc, "2026-12-03", true)
	lc.roundTrip(t)

	// A CLOSED date keeps all four.
	r := sample.AccAddress()
	cc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	_, err := cc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, cc.dist(t, "2026-11-14").Status)
	requireApprovedRoot(t, cc, "2026-11-14", true)
}

// An APPROVED date whose summary is removed directly in state is not
// finalized, and nothing panics: the blocks past its challenge period keep
// it APPROVED, with one finalization_blocked giving
// approved_root_mismatch.
func TestApprovedDateWithoutSummaryNotFinalized(t *testing.T) {
	lc := recordsChain(t)
	d := lc.dist(t, "2026-12-02")
	end := *d.ChallengePeriodEndTime
	d.Summary = nil
	require.NoError(t, lc.Keeper.Distributions.Set(lc.Ctx, collections.Join("network", d.Day), d))
	var blocked []sdk.Event
	require.NotPanics(t, func() {
		lc.run(t, at(t, "2026-12-08T10:00:02Z"), end.Add(3*time.Hour), time.Hour, func(ctx sdk.Context) {
			blocked = append(blocked, eventsFor(t, ctx, types.EventTypeFinalizationBlocked, "2026-12-02")...)
		})
	})
	require.Len(t, blocked, 1)
	require.Equal(t, types.BlockedApprovedRootMismatch, attr(t, blocked[0], types.AttributeKeyReasons))
	// Every field is there; with no summary, its count and total are empty.
	requireBlockedKeys(t, blocked[0])
	require.Empty(t, attr(t, blocked[0], types.AttributeKeyRewardCount))
	require.Empty(t, attr(t, blocked[0], types.AttributeKeyRewardTotal))
	require.Equal(t, hex.EncodeToString(lc.round(t, "2026-12-02", d.Round).ApprovedRoot), attr(t, blocked[0], types.AttributeKeyRoot))
	after := lc.dist(t, "2026-12-02")
	require.Equal(t, types.StatusApproved, after.Status)
	require.Nil(t, after.Summary)
	require.Equal(t, day(t, "2026-12-01"), lc.state(t).LastFinalizedDay)
}

// Before approval there is no challenge period to extend: an extension on
// a VOTING date fails and stores nothing, and approval then starts a full
// challenge period, finalization.challenge_period from the approval, and
// clears next_tally_time.
func TestApprovalStartsFullChallengePeriod(t *testing.T) {
	lc := newLiveChain(t, "2026-12-01", 1)
	lc.noVotes = true
	lc.blockAt(t, at(t, "2026-12-02T00:00:02Z"))
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-12-01").Status)
	before := lc.dist(t, "2026-12-01")
	ctx := lc.tx(t, "2026-12-02T00:00:03Z")
	_, err := lc.ms.ExtendChallengePeriod(ctx, &types.MsgExtendChallengePeriod{Signer: lc.owner, DistributionType: "network",
		Date: "2026-12-01", MinChallengePeriodRemaining: 25 * types.Day})
	require.ErrorIs(t, err, types.ErrChallengePeriodNotExtendable)
	require.Equal(t, before, lc.dist(t, "2026-12-01"))
	lc.noVotes = false
	var approvedAt time.Time
	lc.run(t, at(t, "2026-12-02T01:00:02Z"), at(t, "2026-12-08T00:00:00Z"), time.Hour, func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeDistributionApproved) {
			if attr(t, e, types.AttributeKeyDate) == "2026-12-01" {
				approvedAt = ctx.BlockTime()
			}
		}
	})
	d := lc.dist(t, "2026-12-01")
	require.Equal(t, types.StatusApproved, d.Status)
	require.Nil(t, d.NextTallyTime)
	p, err := lc.Keeper.GetParams(lc.Ctx)
	require.NoError(t, err)
	require.False(t, approvedAt.IsZero())
	requireTime(t, approvedAt.Add(p.Finalization.ChallengePeriod), d.ChallengePeriodEndTime)
	res, err := queryServer(lc.Fixture).Distribution(lc.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: "2026-12-01"})
	require.NoError(t, err)
	require.Nil(t, res.Distribution.NextTallyTime)
	lc.roundTrip(t)
}

// setFinalizedHeight writes a finalized_height on a date that is not
// finalized: a record that contradicts its status.
func setFinalizedHeight(t *testing.T, lc *liveChain, date string, h int64) types.Distribution {
	t.Helper()
	d := lc.dist(t, date)
	saved := cloneDist(d)
	d.FinalizedHeight = h
	setDistribution(t, lc.Fixture, d)
	return saved
}

// setLastFinalizedDay moves the type's last_finalized_day and returns a
// function that puts it back.
func setLastFinalizedDay(t *testing.T, lc *liveChain, date string) func() {
	t.Helper()
	s := lc.state(t)
	saved := s
	s.LastFinalizedDay = day(t, date)
	require.NoError(t, lc.Keeper.DistributionTypes.Set(lc.Ctx, "network", s))
	return func() { require.NoError(t, lc.Keeper.DistributionTypes.Set(lc.Ctx, "network", saved)) }
}

// setClaimsRecord stores a claims record for a date that has none, and
// returns a function that removes it.
func setClaimsRecord(t *testing.T, lc *liveChain, date string) func() {
	t.Helper()
	key := collections.Join("network", day(t, date))
	has, err := lc.Keeper.DistributionClaims.Has(lc.Ctx, key)
	require.NoError(t, err)
	require.False(t, has, date)
	require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, key, types.NewDistributionClaims("network", key.K2())))
	return func() { require.NoError(t, lc.Keeper.DistributionClaims.Remove(lc.Ctx, key)) }
}

// requireMismatch checks one record mismatch line in the node's log, at
// step, for date, naming record and fields.
func requireMismatch(t *testing.T, lc *liveChain, step, date, record, fields string) {
	t.Helper()
	var mine []logLine
	for _, l := range mismatchLogs(t, lc.Fixture) {
		if l.Date == date {
			mine = append(mine, l)
		}
	}
	requireMismatchLog(t, mine, step, "network", date, record, fields)
}

// Before each step the records must agree with the status: a date that is
// not FINALIZED or CLOSED has a finalized_height of 0, a date after its
// type's last_finalized_day, and no claims record, which only finalizing
// creates. Each step that would otherwise be taken is not:
// a block step skips the date, names the record and carries on; a message
// fails with ErrRecordMismatch before anything changes. Once the record is
// put back, the step goes ahead.
func TestRecordsMustAgreeWithStatus(t *testing.T) {
	t.Run("creating", func(t *testing.T) {
		for name, c := range map[string]struct {
			break_         func(lc *liveChain) func()
			record, fields string
		}{
			"last_finalized_day": {func(lc *liveChain) func() {
				return setLastFinalizedDay(t, lc, "2026-12-08")
			}, "distribution_type", "last_finalized_day"},
			"claims record already there": {func(lc *liveChain) func() {
				return setClaimsRecord(t, lc, "2026-12-08")
			}, "distribution_claims", "already_exists"},
		} {
			t.Run(name, func(t *testing.T) {
				lc := recordsChain(t)
				inBlockExecution(lc.Fixture)
				sink := useMetricsSink(t)
				restore := c.break_(lc)
				lc.Logs.Reset()
				lc.blockAt(t, at(t, "2026-12-09T00:00:02Z"))
				_, err := lc.Keeper.Distributions.Get(lc.Ctx, collections.Join("network", day(t, "2026-12-08")))
				require.ErrorIs(t, err, collections.ErrNotFound, "not created")
				requireMismatch(t, lc, keeper.LogStepCreation, "2026-12-08", c.record, c.fields)
				requireCounter(t, sink, 1, keeper.MetricRecordMismatch, with(keeper.LabelRecord, c.record)...)
				// In every block until the record is corrected, counted each
				// time.
				lc.Logs.Reset()
				lc.blockAt(t, at(t, "2026-12-09T00:00:04Z"))
				requireMismatch(t, lc, keeper.LogStepCreation, "2026-12-08", c.record, c.fields)
				requireCounter(t, sink, 2, keeper.MetricRecordMismatch, with(keeper.LabelRecord, c.record)...)
				restore()
				lc.blockAt(t, at(t, "2026-12-09T00:00:07Z"))
				require.Equal(t, uint32(1), lc.dist(t, "2026-12-08").Round, "created, and opened, once the record is put back")
			})
		}
	})

	t.Run("opening", func(t *testing.T) {
		for name, c := range map[string]struct {
			break_ func(lc *liveChain) func()
			record string
			fields string
		}{
			"finalized_height": {func(lc *liveChain) func() {
				saved := setFinalizedHeight(t, lc, "2026-12-03", 5)
				return func() { setDistribution(t, lc.Fixture, saved) }
			}, "distribution", "finalized_height"},
			// The walks start after last_finalized_day, so the date is not
			// reached at all.
			"last_finalized_day": {func(lc *liveChain) func() {
				return setLastFinalizedDay(t, lc, "2026-12-03")
			}, "", ""},
			"round record already there": {func(lc *liveChain) func() {
				r := lc.round(t, "2026-12-03", 1)
				r.Round = 2
				key := collections.Join3("network", r.Day, uint32(2))
				require.NoError(t, lc.Keeper.DistributionRounds.Set(lc.Ctx, key, r))
				return func() { require.NoError(t, lc.Keeper.DistributionRounds.Remove(lc.Ctx, key)) }
			}, "round", "already_exists"},
			"claims record already there": {func(lc *liveChain) func() {
				return setClaimsRecord(t, lc, "2026-12-03")
			}, "distribution_claims", "already_exists"},
		} {
			t.Run(name, func(t *testing.T) {
				lc := recordsChain(t)
				ctx := lc.tx(t, "2026-12-08T10:00:00Z")
				lc.uphold(t, ctx, lc.file(t, ctx, "2026-12-03"))
				require.NoError(t, lc.reset(ctx, "2026-12-03"))
				require.Equal(t, types.StatusWaiting, lc.dist(t, "2026-12-03").Status)
				inBlockExecution(lc.Fixture)
				sink := useMetricsSink(t)
				restore := c.break_(lc)
				lc.Logs.Reset()
				lc.blockAt(t, at(t, "2026-12-08T10:00:05Z"))
				d := lc.dist(t, "2026-12-03")
				require.Equal(t, types.StatusWaiting, d.Status, "not opened")
				require.Equal(t, uint32(1), d.Round)
				require.Empty(t, d.Root)
				if c.record != "" {
					requireMismatch(t, lc, keeper.LogStepOpening, "2026-12-03", c.record, c.fields)
					requireCounter(t, sink, 1, keeper.MetricRecordMismatch, with(keeper.LabelRecord, c.record)...)
				} else {
					require.Empty(t, mismatchLogs(t, lc.Fixture))
				}
				// In every block until the record is corrected, counted each
				// time.
				lc.Logs.Reset()
				lc.blockAt(t, at(t, "2026-12-08T10:00:07Z"))
				require.Equal(t, types.StatusWaiting, lc.dist(t, "2026-12-03").Status)
				if c.record != "" {
					requireMismatch(t, lc, keeper.LogStepOpening, "2026-12-03", c.record, c.fields)
					requireCounter(t, sink, 2, keeper.MetricRecordMismatch, with(keeper.LabelRecord, c.record)...)
				}
				restore()
				lc.blockAt(t, at(t, "2026-12-08T10:00:10Z"))
				require.Equal(t, types.StatusVoting, lc.dist(t, "2026-12-03").Status, "opened once the record is put back")
				require.Equal(t, uint32(2), lc.dist(t, "2026-12-03").Round)
			})
		}
	})

	t.Run("tallying", func(t *testing.T) {
		for name, c := range map[string]struct {
			break_         func(lc *liveChain) func()
			record, fields string
		}{
			"finalized_height": {func(lc *liveChain) func() {
				saved := setFinalizedHeight(t, lc, "2026-12-05", 9)
				return func() { setDistribution(t, lc.Fixture, saved) }
			}, "distribution", "finalized_height"},
			"claims record already there": {func(lc *liveChain) func() {
				return setClaimsRecord(t, lc, "2026-12-05")
			}, "distribution_claims", "already_exists"},
			// The walks start after last_finalized_day, so the date is not
			// reached at all: it is not tallied and no line is written.
			"last_finalized_day": {func(lc *liveChain) func() {
				return setLastFinalizedDay(t, lc, "2026-12-05")
			}, "", ""},
		} {
			t.Run(name, func(t *testing.T) {
				lc := recordsChain(t)
				before := lc.dist(t, "2026-12-05")
				due := *before.NextTallyTime
				inBlockExecution(lc.Fixture)
				sink := useMetricsSink(t)
				restore := c.break_(lc)
				tallied := false
				mismatched := 0
				lc.Logs.Reset()
				lc.run(t, at(t, "2026-12-08T10:00:02Z"), due.Add(2*time.Hour), time.Hour, func(ctx sdk.Context) {
					if len(eventsFor(t, ctx, types.EventTypeDistributionTallied, "2026-12-05")) > 0 {
						tallied = true
					}
					for _, l := range mismatchLogs(t, lc.Fixture) {
						if l.Date == "2026-12-05" {
							require.Equal(t, keeper.LogStepTally, l.Step)
							require.Equal(t, c.record, l.Record)
							require.Equal(t, c.fields, l.Fields)
							mismatched++
						}
					}
					lc.Logs.Reset()
				})
				require.False(t, tallied, "not tallied")
				if c.record != "" {
					require.GreaterOrEqual(t, mismatched, 2, "in every block while the tally is due")
					requireCounter(t, sink, float64(mismatched), keeper.MetricRecordMismatch, with(keeper.LabelRecord, c.record)...)
				} else {
					require.Zero(t, mismatched)
				}
				d := lc.dist(t, "2026-12-05")
				require.Equal(t, types.StatusVoting, d.Status)
				require.Empty(t, d.Root)
				require.Equal(t, before.Round, d.Round)
				_, err := lc.Keeper.Tallies.Get(lc.Ctx, collections.Join3("network", d.Day, d.Round))
				require.ErrorIs(t, err, collections.ErrNotFound, "no tally written")
				restore()
				lc.run(t, due.Add(2*time.Hour), due.Add(30*time.Hour), time.Hour, nil)
				require.True(t, lc.dist(t, "2026-12-05").Status.ApprovedOrLater(), "tallied once the record is put back")
				lc.roundTrip(t)
			})
		}
	})

	t.Run("finalizing", func(t *testing.T) {
		lc := recordsChain(t)
		d := lc.dist(t, "2026-12-02")
		saved := setFinalizedHeight(t, lc, "2026-12-02", 7)
		var blocked []string
		lc.run(t, at(t, "2026-12-08T10:00:02Z"), d.ChallengePeriodEndTime.Add(3*time.Hour), time.Hour, func(ctx sdk.Context) {
			for _, e := range eventsFor(t, ctx, types.EventTypeFinalizationBlocked, "2026-12-02") {
				blocked = append(blocked, attr(t, e, types.AttributeKeyReasons))
				requireBlockedKeys(t, e)
			}
		})
		require.Equal(t, []string{types.BlockedRecordMismatch}, blocked, "once")
		// The node's log names the record.
		require.Equal(t, []string{"distribution network/2026-12-02: finalized_height"}, blockedDetails(t, lc.Fixture, keeper.LogStepFinalization, "2026-12-02"))
		got := lc.dist(t, "2026-12-02")
		require.Equal(t, types.StatusApproved, got.Status)
		require.Equal(t, d.Root, got.Root)
		require.Equal(t, d.Round, got.Round)
		require.Equal(t, day(t, "2026-12-01"), lc.state(t).LastFinalizedDay)
		saved.FinalizationBlocked = true
		setDistribution(t, lc.Fixture, saved)
		lc.blockAt(t, d.ChallengePeriodEndTime.Add(4*time.Hour))
		require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-12-02").Status, "finalized once the record is put back")
		lc.roundTrip(t)
	})

	// The finalize walk starts after last_finalized_day, so a date at or
	// before it is not reached: it stays APPROVED and is not finalized. The
	// first date the walk reaches is checked against the date before it,
	// which is not finalized, so it is blocked with record_mismatch naming
	// that earlier date's record.
	t.Run("finalizing, last_finalized_day at or past the date", func(t *testing.T) {
		lc := recordsChain(t)
		d2, d3 := lc.dist(t, "2026-12-02"), lc.dist(t, "2026-12-03")
		restore := setLastFinalizedDay(t, lc, "2026-12-02")
		var blocked []sdk.Event
		lc.run(t, at(t, "2026-12-08T10:00:02Z"), d3.ChallengePeriodEndTime.Add(3*time.Hour), time.Hour, func(ctx sdk.Context) {
			require.Empty(t, eventsFor(t, ctx, types.EventTypeDistributionFinalized, "2026-12-02"))
			require.Empty(t, eventsFor(t, ctx, types.EventTypeFinalizationBlocked, "2026-12-02"), "not reached")
			blocked = append(blocked, eventsFor(t, ctx, types.EventTypeFinalizationBlocked, "2026-12-03")...)
		})
		require.Len(t, blocked, 1, "once")
		require.Equal(t, types.BlockedRecordMismatch, attr(t, blocked[0], types.AttributeKeyReasons))
		requireBlockedKeys(t, blocked[0])
		require.Equal(t, []string{"distribution network/2026-12-02: status"}, blockedDetails(t, lc.Fixture, keeper.LogStepFinalization, "2026-12-03"),
			"the node's log names the earlier date's record")
		for date, before := range map[string]types.Distribution{"2026-12-02": d2, "2026-12-03": d3} {
			got := lc.dist(t, date)
			require.Equal(t, types.StatusApproved, got.Status, date)
			require.Equal(t, before.Root, got.Root, date)
			require.Equal(t, before.Round, got.Round, date)
			has, err := lc.Keeper.DistributionClaims.Has(lc.Ctx, collections.Join("network", got.Day))
			require.NoError(t, err)
			require.False(t, has, date)
		}
		require.Equal(t, day(t, "2026-12-02"), lc.state(t).LastFinalizedDay)
		restore()
		lc.run(t, d3.ChallengePeriodEndTime.Add(4*time.Hour), d3.ChallengePeriodEndTime.Add(52*time.Hour), time.Hour, nil)
		require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-12-02").Status, "finalized once the record is put back")
		require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-12-03").Status)
		lc.roundTrip(t)
	})

	// A finalized date set back to WAITING, with last_finalized_day moved
	// back before it too, still contradicts its status: with its
	// finalized_height the line names the distribution, and with that
	// cleared as well, its claims record. It is not opened, its later dates
	// wait, and the chain carries on.
	t.Run("set back to WAITING with last_finalized_day moved back", func(t *testing.T) {
		for name, c := range map[string]struct {
			clearHeight    bool
			record, fields string
		}{
			"finalized_height kept":    {false, "distribution", "finalized_height"},
			"finalized_height cleared": {true, "distribution_claims", "already_exists"},
		} {
			t.Run(name, func(t *testing.T) {
				lc := recordsChain(t)
				before := lc.dist(t, "2026-12-01")
				claims, err := lc.Keeper.DistributionClaims.Get(lc.Ctx, collections.Join("network", before.Day))
				require.NoError(t, err)
				d := cloneDist(before)
				d.Status = types.StatusWaiting
				if c.clearHeight {
					d.FinalizedHeight, d.FinalizedTime = 0, nil
				}
				setDistribution(t, lc.Fixture, d)
				setLastFinalizedDay(t, lc, "2026-11-30")
				for i, when := range []string{"2026-12-08T10:00:02Z", "2026-12-08T10:00:04Z"} {
					lc.Logs.Reset()
					lc.blockAt(t, at(t, when))
					requireMismatch(t, lc, keeper.LogStepOpening, "2026-12-01", c.record, c.fields)
					got := lc.dist(t, "2026-12-01")
					require.Equal(t, types.StatusWaiting, got.Status, "not opened, block %d", i)
					require.Equal(t, before.Round, got.Round)
					require.Equal(t, before.Root, got.Root)
					stored, err := lc.Keeper.DistributionClaims.Get(lc.Ctx, collections.Join("network", before.Day))
					require.NoError(t, err)
					require.Equal(t, claims, stored, "claims record unchanged")
					require.Equal(t, types.StatusApproved, lc.dist(t, "2026-12-02").Status, "later dates wait")
					require.Equal(t, day(t, "2026-11-30"), lc.state(t).LastFinalizedDay)
				}
			})
		}
	})

	t.Run("making stale", func(t *testing.T) {
		for name, date := range map[string]string{"the challenged date": "2026-12-03", "only a later date": "2026-12-05"} {
			t.Run(name, func(t *testing.T) {
				lc := recordsChain(t)
				ctx := lc.tx(t, "2026-12-08T10:00:00Z")
				id := lc.file(t, ctx, "2026-12-03")
				_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: id})
				require.NoError(t, err)
				saved := setFinalizedHeight(t, lc, date, 5)
				before := balance(lc.Fixture, lc.challenger)
				module := lc.Bank.BondBalance()
				_, err = lc.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: lc.owner, ChallengeId: id, ResolutionSummary: "the fault is confirmed"})
				require.ErrorIs(t, err, types.ErrRecordMismatch)
				require.ErrorContains(t, err, "distribution")
				require.ErrorContains(t, err, "network/"+date)
				require.Equal(t, before, balance(lc.Fixture, lc.challenger), "no bond moved")
				require.Equal(t, module, lc.Bank.BondBalance())
				c, err := lc.Keeper.Challenges.Get(lc.Ctx, id)
				require.NoError(t, err)
				require.Equal(t, types.ChallengeStatus_CHALLENGE_STATUS_UNDER_REVIEW, c.Status)
				requireApprovedRoot(t, lc, "2026-12-03", true)
				require.Equal(t, types.StatusApproved, lc.dist(t, "2026-12-03").Status)
				setDistribution(t, lc.Fixture, saved)
				_, err = lc.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: lc.owner, ChallengeId: id, ResolutionSummary: "the fault is confirmed"})
				require.NoError(t, err, "upheld once the record is put back")
				lc.roundTrip(t)
			})
		}
	})

	t.Run("resetting", func(t *testing.T) {
		for name, c := range map[string]struct {
			break_ func(lc *liveChain) func()
			record string
		}{
			"finalized_height": {func(lc *liveChain) func() {
				saved := setFinalizedHeight(t, lc, "2026-12-03", 5)
				return func() { setDistribution(t, lc.Fixture, saved) }
			}, "distribution network/2026-12-03 gives finalized_height"},
			"last_finalized_day": {func(lc *liveChain) func() {
				return setLastFinalizedDay(t, lc, "2026-12-03")
			}, "distribution_type network gives last_finalized_day"},
		} {
			t.Run(name, func(t *testing.T) {
				lc := recordsChain(t)
				ctx := lc.tx(t, "2026-12-08T10:00:00Z")
				lc.uphold(t, ctx, lc.file(t, ctx, "2026-12-03"))
				restore := c.break_(lc)
				err := lc.reset(ctx, "2026-12-03")
				require.ErrorIs(t, err, types.ErrRecordMismatch)
				require.ErrorContains(t, err, c.record)
				d := lc.dist(t, "2026-12-03")
				require.Equal(t, types.StatusStale, d.Status)
				require.Equal(t, uint32(1), d.Round)
				require.Zero(t, lc.round(t, "2026-12-03", 1).ResetHeight)
				restore()
				require.NoError(t, lc.reset(ctx, "2026-12-03"))
				lc.roundTrip(t)
			})
		}
	})
}

// With voter-group settings that break the voter-group rule, a tally
// approves nothing even when a root has every enabled group's whole weight:
// the date stays VOTING, the stored tally has approved false, no approved
// root and blocked_reasons exactly invalid_voter_groups, and each
// distribution_tallied event says the same. NewKeeper refuses such
// settings, so they are put on the keeper directly: the test config's with
// each enabled threshold at 0.5, outside (0.5, 1]. With the coded settings
// back, the same votes approve the root.
func TestInvalidVoterGroupsApproveNothing(t *testing.T) {
	lc := newLiveChain(t, "2026-12-01", 1)
	half := math.LegacyMustNewDecFromStr("0.5")
	g := keepertest.TestVoterGroups()
	g.License.Threshold = half
	g.Validator.Threshold = half
	require.Error(t, types.ValidateVoterGroupSettings(g), "the settings break the rule")
	coded := lc.Keeper
	lc.Keeper = keeper.WithVoterGroupsForTest(coded, g)
	lc.ms = newMsgServer(lc.Fixture)
	var runs []sdk.Event
	lc.run(t, at(t, "2026-12-02T00:00:02Z"), at(t, "2026-12-06T12:00:00Z"), time.Hour, func(ctx sdk.Context) {
		runs = append(runs, eventsFor(t, ctx, types.EventTypeDistributionTallied, "2026-12-01")...)
	})
	require.NotEmpty(t, runs, "tallied")
	for _, e := range runs {
		require.Equal(t, "false", attr(t, e, types.AttributeKeyApproved))
		require.Equal(t, types.TallyInvalidVoterGroups, attr(t, e, types.AttributeKeyBlockedReasons))
		requireKeys(t, e, tallyKeys...)
	}
	d := lc.dist(t, "2026-12-01")
	require.Equal(t, types.StatusVoting, d.Status)
	require.Empty(t, d.Root)
	require.Empty(t, lc.round(t, "2026-12-01", 1).ApprovedRoot)
	tally, err := lc.Keeper.Tallies.Get(lc.Ctx, collections.Join3("network", d.Day, uint32(1)))
	require.NoError(t, err)
	require.False(t, tally.Approved)
	require.Empty(t, tally.ApprovedRoot)
	require.Equal(t, []string{types.TallyInvalidVoterGroups}, tally.BlockedReasons)

	// The root has every enabled group's whole weight: each group's total
	// is its eligible total.
	root := []byte(nil)
	require.NoError(t, lc.Keeper.RootTallies.Walk(lc.Ctx, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, []byte]("network", d.Day),
		func(key collections.Quad[string, uint32, uint32, []byte], rt types.RootTally) (bool, error) {
			root = key.K4()
			require.True(t, rt.LicenseWeight.Equal(tally.VoterGroups.License.TotalEligibleWeight), "license")
			require.True(t, rt.ValidatorWeight.Equal(tally.VoterGroups.Validator.TotalEligibleWeight), "validator")
			return false, nil
		}))
	require.NotEmpty(t, root, "a root was voted")

	// With the coded settings back, the same votes approve that root.
	lc.Keeper = coded
	lc.ms = newMsgServer(lc.Fixture)
	lc.run(t, at(t, "2026-12-06T12:00:02Z"), at(t, "2026-12-08T00:00:00Z"), time.Hour, nil)
	require.True(t, lc.dist(t, "2026-12-01").Status.ApprovedOrLater())
	require.Equal(t, root, lc.dist(t, "2026-12-01").Root)
	lc.roundTrip(t)
}

// A reset clears the root, the two halves and the summary on its own, not
// only because an uphold cleared them before: put back directly on a STALE
// date, they are gone after its reset, and the next round's approval writes
// them again with that round's values.
func TestResetClearsApprovalFields(t *testing.T) {
	lc := recordsChain(t)
	old := lc.dist(t, "2026-12-03")
	ctx := lc.tx(t, "2026-12-08T10:00:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-12-03"))
	for _, date := range dates(t, "2026-12-03", "2026-12-07") {
		requireApprovedRoot(t, lc, date, false)
	}
	d := lc.dist(t, "2026-12-03")
	require.Equal(t, types.StatusStale, d.Status)
	saved := cloneDist(old)
	d.Root, d.SummaryRoot, d.RewardsRoot, d.Summary = saved.Root, saved.SummaryRoot, saved.RewardsRoot, saved.Summary
	setDistribution(t, lc.Fixture, d)

	ctx = lc.tx(t, "2026-12-08T11:00:00Z")
	for _, date := range dates(t, "2026-12-03", "2026-12-07") {
		require.NoError(t, lc.reset(ctx, date), date)
	}
	d = lc.dist(t, "2026-12-03")
	require.Equal(t, types.StatusWaiting, d.Status)
	requireApprovedRoot(t, lc, "2026-12-03", false)

	lc.run(t, at(t, "2026-12-08T11:00:05Z"), at(t, "2026-12-15T00:00:00Z"), time.Hour, nil)
	d = lc.dist(t, "2026-12-03")
	require.Equal(t, uint32(2), d.Round)
	require.True(t, d.Status.ApprovedOrLater(), d.Status.ShortName())
	requireApprovedRoot(t, lc, "2026-12-03", true)
	require.Equal(t, lc.round(t, "2026-12-03", 2).ApprovedRoot, d.Root, "round 2's approved root")
	lc.roundTrip(t)
}
