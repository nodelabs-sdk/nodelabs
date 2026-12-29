package keeper_test

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// challengeWindowEnd is the later of now + finalization.challenge_period
// and, when finalization.min_challenge_window is not 0, midnight(day+1) +
// the window (D-201). The last uint32 day does not wrap to 1970.
func TestChallengeWindowEnd(t *testing.T) {
	p := types.DefaultParams() // challenge period 72 h, window off
	d := day(t, "2026-11-14")
	now := at(t, "2026-11-18T00:00:02Z")
	require.Equal(t, at(t, "2026-11-21T00:00:02Z"), keeper.ChallengeWindowEndForTest(p, d, now), "off: now + challenge period")

	p.Finalization.MinChallengeWindow = 7 * types.Day
	require.Equal(t, at(t, "2026-11-22T00:00:00Z"), keeper.ChallengeWindowEndForTest(p, d, now), "midnight(d+1) + 7 d is later")

	p.Finalization.MinChallengeWindow = 6 * types.Day
	require.Equal(t, at(t, "2026-11-21T00:00:02Z"), keeper.ChallengeWindowEndForTest(p, d, now), "now + challenge period is later")

	// Equal: either gives the same time.
	require.Equal(t, at(t, "2026-11-21T00:00:00Z"), keeper.ChallengeWindowEndForTest(p, d, at(t, "2026-11-18T00:00:00Z")))

	// A late approval: the challenge period decides whatever the window.
	p.Finalization.MinChallengeWindow = 60 * types.Day
	late := at(t, "2027-03-01T00:00:00Z")
	require.Equal(t, late.Add(72*time.Hour), keeper.ChallengeWindowEndForTest(p, d, late))

	// The last day a uint32 holds: midnight(day+1) is computed in 64 bits.
	last := uint32(math.MaxUint32)
	want := time.Unix((int64(last)+1)*types.SecondsPerDay, 0).UTC().Add(60 * types.Day)
	require.Equal(t, want, keeper.ChallengeWindowEndForTest(p, last, now))
	require.True(t, want.After(now))
}

// At approval challenge_period_end_time is the later of now +
// finalization.challenge_period and midnight(d+1) + min_challenge_window
// (D-201, D-50). Network 2026-11-14 is approved at its first tally,
// 2026-11-18 00:00:02, by one voter with every license and all the power.
func TestApprovalChallengeWindow(t *testing.T) {
	approve := func(t *testing.T, window time.Duration) types.Distribution {
		tf := newTallyFixture(t)
		tf.edit(t, func(p *types.Params) { p.Finalization.MinChallengeWindow = window })
		v := tf.voterWith(t, 100, 100)
		tf.cast(t, v, "R")
		ctx := tf.blockAt(t, firstTally)
		require.Len(t, eventsOf(ctx, types.EventTypeDistributionApproved), 1)
		d := distributionOf(t, tf.Fixture, "network", voteDate)
		require.Equal(t, types.StatusApproved, d.Status)
		return d
	}
	t.Run("off", func(t *testing.T) {
		requireTime(t, at(t, "2026-11-21T00:00:02Z"), approve(t, 0).ChallengePeriodEndTime)
	})
	t.Run("the window is latest", func(t *testing.T) {
		d := approve(t, 10*types.Day)
		requireTime(t, at(t, "2026-11-25T00:00:00Z"), d.ChallengePeriodEndTime)
	})
	t.Run("the challenge period is latest", func(t *testing.T) {
		d := approve(t, 6*types.Day)
		requireTime(t, at(t, "2026-11-21T00:00:02Z"), d.ChallengePeriodEndTime)
	})
}

// A ruling before approval moves no time and stores nothing: approval
// afterwards still starts a full challenge period, from the approval. Nov
// 14 is VOTING when a challenge on it is rejected leaving the whole
// challenge period, 72 hours, and closed leaving the minimum; it is
// approved at its first tally, and its period ends 72 hours after that.
func TestApprovalAfterRulingStartsFullPeriod(t *testing.T) {
	tf := newTallyFixture(t)
	v := tf.voterWith(t, 100, 100)
	reviewer := sample.AccAddress()
	grantChallengeActions(t, tf.Fixture, reviewer)
	challenger := sample.AccAddress()
	tf.Bank.Fund(challenger, stake(5_000))
	p, err := tf.Keeper.GetParams(tf.Ctx)
	require.NoError(t, err)
	require.Equal(t, 72*time.Hour, p.Finalization.ChallengePeriod)
	ctx := tf.blockAt(t, "2026-11-17T12:00:00Z")
	require.Equal(t, types.StatusVoting, statusOf(t, tf.Fixture, "network", voteDate))
	before := distributionOf(t, tf.Fixture, "network", voteDate)
	for _, close := range []bool{false, true} {
		res, err := tf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: challenger, DistributionType: "network", Date: voteDate, Summary: "wrong"})
		require.NoError(t, err)
		_, err = tf.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: reviewer, ChallengeId: res.ChallengeId})
		require.NoError(t, err)
		if close {
			_, err = tf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: reviewer, ChallengeId: res.ChallengeId})
		} else {
			_, err = tf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: reviewer, ChallengeId: res.ChallengeId,
				SlashFraction: dec("0"), MinChallengePeriodRemaining: dur(72 * time.Hour)})
		}
		require.NoError(t, err)
	}
	require.Empty(t, eventsOf(ctx, types.EventTypeChallengePeriodExtended), "nothing moves before approval")
	after := distributionOf(t, tf.Fixture, "network", voteDate)
	require.Equal(t, before, after, "a ruling before approval stores nothing on the distribution")
	tf.cast(t, v, "R")
	ctx = tf.blockAt(t, firstTally)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionApproved), 1)
	requireTime(t, at(t, firstTally).Add(72*time.Hour), distributionOf(t, tf.Fixture, "network", voteDate).ChallengePeriodEndTime)
}

// MsgUpdateParams refuses a window that is not 0 and shorter than the
// voting period plus the challenge period, and a change to either period
// that leaves the stored window too short, naming the parameter; it accepts
// one at least as long (D-201).
func TestUpdateParamsChallengeWindow(t *testing.T) {
	tf := newTallyFixture(t)
	update := func(change func(*types.Params)) error {
		p, err := tf.Keeper.Params.Get(tf.Ctx)
		require.NoError(t, err)
		change(&p)
		_, err = tf.ms.UpdateParams(tf.Ctx, &types.MsgUpdateParams{Authority: tf.Authority, Params: p})
		return err
	}
	err := update(func(p *types.Params) { p.Finalization.MinChallengeWindow = 6*types.Day - time.Minute })
	require.ErrorIs(t, err, types.ErrInvalidParams)
	require.ErrorContains(t, err, "finalization.min_challenge_window")
	require.NoError(t, update(func(p *types.Params) { p.Finalization.MinChallengeWindow = 6 * types.Day }))
	err = update(func(p *types.Params) { p.Finalization.ChallengePeriod += time.Minute })
	require.ErrorIs(t, err, types.ErrInvalidParams)
	require.ErrorContains(t, err, "finalization.min_challenge_window")
	err = update(func(p *types.Params) { p.Approval.VotingPeriod += time.Minute })
	require.ErrorIs(t, err, types.ErrInvalidParams)
	require.ErrorContains(t, err, "finalization.min_challenge_window")
	require.NoError(t, update(func(p *types.Params) { p.Finalization.MinChallengeWindow = 0; p.Approval.VotingPeriod += time.Minute }))
	stored, err := tf.Keeper.Params.Get(tf.Ctx)
	require.NoError(t, err)
	require.Zero(t, stored.Finalization.MinChallengeWindow)
}

// Parameters stored before the field existed read as 0 (off): finalization
// parameters encoded with fields 1 and 2 only decode with no window and
// are valid.
func TestChallengeWindowMissingReadsZero(t *testing.T) {
	var old []byte
	duration := func(seconds int64) []byte {
		return protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), uint64(seconds))
	}
	old = protowire.AppendTag(old, 1, protowire.BytesType)
	old = protowire.AppendBytes(old, duration(72*3600))
	old = protowire.AppendTag(old, 2, protowire.BytesType)
	old = protowire.AppendBytes(old, duration(12*3600))
	var f types.FinalizationParams
	require.NoError(t, f.Unmarshal(old))
	require.Equal(t, 72*time.Hour, f.ChallengePeriod)
	require.Equal(t, 12*time.Hour, f.MinInterval)
	require.Zero(t, f.MinChallengeWindow)
	p := types.DefaultParams()
	p.Finalization = f
	require.NoError(t, p.Validate())
}

// With finalization.min_challenge_window 10 days, network 2026-11-14 is
// approved at 2026-11-18 00:00:02 with challenge_period_end_time 2026-11-25
// 00:00, midnight(d+1) + 10 days, later than now + 72 hours. A challenge
// upheld makes it STALE; reset and voted again in round 2, it is approved
// with the same end. It does not finalize before it and does after (D-201).
func TestChallengeWindowResetAndFinalize(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 1)
	p, err := lc.Keeper.Params.Get(lc.Ctx)
	require.NoError(t, err)
	p.Finalization.MinChallengeWindow = 10 * types.Day
	require.NoError(t, p.Validate())
	require.NoError(t, lc.Keeper.Params.Set(lc.Ctx, p))
	end := at(t, "2026-11-25T00:00:00Z")

	d := lc.untilApproved(t, "2026-11-15T00:00:02Z", "2026-11-19T00:00:00Z", "2026-11-14")
	requireTime(t, at(t, "2026-11-18T00:00:02Z"), lc.round(t, "2026-11-14", 1).ApprovedTime)
	requireTime(t, end, d.ChallengePeriodEndTime)

	ctx := lc.tx(t, "2026-11-18T02:00:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-14"))
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-11-14").Status)
	require.NoError(t, lc.reset(ctx, "2026-11-14"))
	d = lc.untilApproved(t, "2026-11-18T03:00:02Z", "2026-11-24T00:00:00Z", "2026-11-14")
	require.Equal(t, uint32(2), d.Round)
	approved := lc.round(t, "2026-11-14", 2).ApprovedTime
	require.True(t, approved.Add(p.Finalization.ChallengePeriod).Before(end), "the challenge period alone would end sooner: %s", approved)
	requireTime(t, end, d.ChallengePeriodEndTime, "the second approval has the same window end")

	lc.run(t, approved.Add(time.Hour), end, time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status, "not finalized before the window ends")
	lc.blockAt(t, end.Add(2*time.Second))
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status, "finalized once it has ended")
	lc.roundTrip(t)
}
