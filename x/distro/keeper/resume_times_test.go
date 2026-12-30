package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// networkDistributions is every network date's record as ctx sees it.
func networkDistributions(t testing.TB, cf *challengeFixture, ctx sdk.Context) []types.Distribution {
	t.Helper()
	var out []types.Distribution
	require.NoError(t, cf.Keeper.Distributions.Walk(ctx, collections.NewPrefixedPairRange[string, uint32]("network"),
		func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
			out = append(out, d)
			return false, nil
		}))
	return out
}

// A resume's times: each released VOTING date's next tally becomes the
// latest of its current value, now + extensions.resume.min and now +
// min_voting_period_remaining; each released APPROVED date's challenge
// period end the same with min_challenge_period_remaining, and each end that
// moves is an EventChallengePeriodExtended with cause resume. Not given
// differs from 0: not given means the minimum, an explicit 0 fails unless
// the minimum is 0. A time above extensions.resume.max or below
// extensions.resume.min fails and changes nothing.
//
// network is paused from Nov 3 at Nov 10 00:30, so at Nov 11 01:00 Nov 3 is
// APPROVED with its period over and Nov 4 to Nov 10 are VOTING; each case
// resumes everything in its own branch of that state.
func TestResumeTimes(t *testing.T) {
	cf := newChallengeFixture(t)
	grantPauseActions(t, cf)
	_, err := cf.ms.PauseDistributions(cf.tx(t, "2026-11-10T00:30:00Z"), &types.MsgPauseDistributions{Signer: cf.reviewer, DistributionType: "network", FromDate: "2026-11-03"})
	require.NoError(t, err)
	cf.block(t, "2026-11-10T02:00:00Z")
	cf.block(t, "2026-11-11T00:00:05Z")
	base := cf.tx(t, "2026-11-11T01:00:00Z")
	now := base.BlockTime().UTC()
	nov3 := day(t, "2026-11-03")

	// The state the cases start from has dates of both kinds to move.
	var voting, approved int
	for _, d := range networkDistributions(t, cf, base) {
		if d.Day < nov3 {
			continue
		}
		switch d.Status {
		case types.StatusVoting:
			voting++
		case types.StatusApproved:
			approved++
		}
	}
	require.Equal(t, 1, approved, "Nov 3")
	require.Equal(t, 7, voting, "Nov 4 to Nov 10")

	type tc struct {
		name              string
		voting, challenge *time.Duration
		later             bool // every time starts at now + 40 days
		fails             bool
	}
	run := func(t *testing.T, ms types.MsgServer, least time.Duration, c tc) {
		ctx, _ := base.CacheContext()
		if c.later {
			for _, d := range networkDistributions(t, cf, ctx) {
				switch d.Status {
				case types.StatusVoting:
					d.NextTallyTime = types.TimeRef(now.Add(40 * types.Day))
				case types.StatusApproved:
					d.ChallengePeriodEndTime = types.TimeRef(now.Add(40 * types.Day))
				default:
					continue
				}
				require.NoError(t, cf.Keeper.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d))
			}
		}
		before := networkDistributions(t, cf, ctx)
		beforeType := storedType(t, cf.Fixture, ctx, "network")
		_, err := ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: cf.reviewer, DistributionType: "network", ResumeAll: true,
			MinVotingPeriodRemaining: c.voting, MinChallengePeriodRemaining: c.challenge})
		if c.fails {
			require.ErrorIs(t, err, types.ErrInvalidDuration)
			require.Equal(t, before, networkDistributions(t, cf, ctx), "a failed resume changes nothing")
			require.Equal(t, beforeType, storedType(t, cf.Fixture, ctx, "network"), "a failed resume leaves the pause")
			require.Empty(t, ctx.EventManager().Events())
			return
		}
		require.NoError(t, err)
		until := func(given *time.Duration) time.Time {
			if given != nil && *given > least {
				return now.Add(*given)
			}
			return now.Add(least)
		}
		votingUntil, challengeUntil := until(c.voting), until(c.challenge)
		var moved []string
		after := networkDistributions(t, cf, ctx)
		require.Len(t, after, len(before))
		for i, want := range before {
			if want.Day >= nov3 {
				switch {
				case want.Status == types.StatusVoting && want.NextTallyTime.Before(votingUntil):
					want.NextTallyTime = types.TimeRef(votingUntil)
				case want.Status == types.StatusApproved && want.ChallengePeriodEndTime.Before(challengeUntil):
					want.ChallengePeriodEndTime = types.TimeRef(challengeUntil)
					moved = append(moved, types.DateFromDay(want.Day))
				}
			}
			require.Equal(t, want, after[i], types.DateFromDay(want.Day))
		}
		var extended []string
		for _, e := range eventsOf(ctx, types.EventTypeChallengePeriodExtended) {
			require.Equal(t, types.CauseResume, attr(t, e, types.AttributeKeyCause))
			extended = append(extended, attr(t, e, types.AttributeKeyDate))
		}
		require.Equal(t, moved, extended)
		require.Len(t, eventsOf(ctx, types.EventTypeDistributionsResumed), 1)
		if c.later {
			require.Empty(t, moved, "a resume never moves a time earlier")
		}
	}

	limits := cf.Config.Extensions.Resume
	require.Equal(t, 6*time.Hour, limits.Min)
	require.Equal(t, 30*types.Day, limits.Max)
	for _, c := range []tc{
		{name: "neither given"},
		{name: "both given", voting: dur(10 * time.Hour), challenge: dur(20 * time.Hour)},
		{name: "voting alone", voting: dur(10 * time.Hour)},
		{name: "challenge alone", challenge: dur(20 * time.Hour)},
		{name: "already later", voting: dur(12 * time.Hour), challenge: dur(12 * time.Hour), later: true},
		{name: "voting at max", voting: dur(limits.Max)},
		{name: "challenge at max", challenge: dur(limits.Max)},
		{name: "voting above max", voting: dur(limits.Max + time.Second), fails: true},
		{name: "challenge above max", challenge: dur(limits.Max + time.Second), fails: true},
		{name: "voting at min", voting: dur(limits.Min)},
		{name: "challenge at min", challenge: dur(limits.Min)},
		{name: "voting below min", voting: dur(limits.Min - time.Second), fails: true},
		{name: "challenge below min", challenge: dur(limits.Min - time.Second), fails: true},
		{name: "voting 0", voting: dur(0), fails: true},
		{name: "challenge 0", challenge: dur(0), fails: true},
	} {
		t.Run(c.name, func(t *testing.T) { run(t, cf.ms, limits.Min, c) })
	}

	// With extensions.resume.min 0, an explicit 0 works, as does none; a
	// negative time never does.
	conf := cf.Config
	conf.Extensions.Resume.Min = 0
	cf.SetConfig(conf)
	ms := newMsgServer(cf.Fixture)
	for _, c := range []tc{
		{name: "min 0: both 0", voting: dur(0), challenge: dur(0)},
		{name: "min 0: neither given"},
		{name: "min 0: voting negative", voting: dur(-time.Second), fails: true},
		{name: "min 0: challenge negative", challenge: dur(-time.Second), fails: true},
	} {
		t.Run(c.name, func(t *testing.T) { run(t, ms, 0, c) })
	}
}

// resumeRange runs one resume on a branch of TestResumeTimes's state (network
// paused from Nov 3; at Nov 11 01:00 Nov 3 is APPROVED and Nov 4 to Nov 10
// VOTING, Nov 2 the last finalized date) and checks which dates it moved.
// Before the resume, the stored pause is set to start at pausedFrom when
// that is given, each date in approve is made APPROVED, and every VOTING and
// APPROVED date's time is set to now + 1 hour, sooner than now +
// extensions.resume.min. The dates from lo through hi must then have that
// minimum, every other date must be exactly as it was, and
// challenge_period_extended, with cause resume, must name exactly the
// APPROVED dates moved.
type resumeRange struct {
	through    string // empty: resume_all
	pausedFrom string
	approve    []string
	lo, hi     string
}

func (c resumeRange) run(t *testing.T, cf *challengeFixture, base sdk.Context) {
	t.Helper()
	ctx, _ := base.CacheContext()
	ctx = ctx.WithEventManager(sdk.NewEventManager())
	now := ctx.BlockTime().UTC()
	if c.pausedFrom != "" {
		s, err := cf.Keeper.DistributionTypes.Get(ctx, "network")
		require.NoError(t, err)
		s.Pause.FromDay = day(t, c.pausedFrom)
		require.NoError(t, cf.Keeper.DistributionTypes.Set(ctx, "network", s))
	}
	soon := types.TimeRef(now.Add(time.Hour))
	for _, d := range networkDistributions(t, cf, ctx) {
		for _, date := range c.approve {
			if d.Day == day(t, date) {
				d.Status = types.StatusApproved
			}
		}
		switch d.Status {
		case types.StatusVoting:
			d.NextTallyTime = soon
		case types.StatusApproved:
			d.ChallengePeriodEndTime = soon
		default:
			continue
		}
		require.NoError(t, cf.Keeper.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d))
	}
	s, err := cf.Keeper.DistributionTypes.Get(ctx, "network")
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-11-02"), s.LastFinalizedDay)

	before := networkDistributions(t, cf, ctx)
	_, err = cf.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: cf.reviewer, DistributionType: "network",
		ThroughDate: c.through, ResumeAll: c.through == ""})
	require.NoError(t, err)
	until := types.TimeRef(now.Add(cf.Config.Extensions.Resume.Min))
	lo, hi := day(t, c.lo), day(t, c.hi)
	var moved []string
	after := networkDistributions(t, cf, ctx)
	require.Len(t, after, len(before))
	for i, want := range before {
		if want.Day >= lo && want.Day <= hi {
			switch want.Status {
			case types.StatusVoting:
				want.NextTallyTime = until
			case types.StatusApproved:
				want.ChallengePeriodEndTime = until
				moved = append(moved, types.DateFromDay(want.Day))
			}
		}
		require.Equal(t, want, after[i], types.DateFromDay(want.Day))
	}
	var extended []string
	for _, e := range eventsOf(ctx, types.EventTypeChallengePeriodExtended) {
		require.Equal(t, types.CauseResume, attr(t, e, types.AttributeKeyCause))
		extended = append(extended, attr(t, e, types.AttributeKeyDate))
	}
	require.Equal(t, moved, extended)
}

// resumeBase is TestResumeTimes's state: network paused from Nov 3 at Nov
// 10 00:30, and a block at Nov 11 01:00 with Nov 3 APPROVED and Nov 4 to
// Nov 10 VOTING.
func resumeBase(t *testing.T) (*challengeFixture, sdk.Context) {
	t.Helper()
	cf := newChallengeFixture(t)
	grantPauseActions(t, cf)
	_, err := cf.ms.PauseDistributions(cf.tx(t, "2026-11-10T00:30:00Z"), &types.MsgPauseDistributions{Signer: cf.reviewer, DistributionType: "network", FromDate: "2026-11-03"})
	require.NoError(t, err)
	cf.block(t, "2026-11-10T02:00:00Z")
	cf.block(t, "2026-11-11T00:00:05Z")
	base := cf.tx(t, "2026-11-11T01:00:00Z")
	for _, d := range networkDistributions(t, cf, base) {
		switch date := types.DateFromDay(d.Day); {
		case date == "2026-11-03":
			require.Equal(t, types.StatusApproved, d.Status, date)
		case date >= "2026-11-04":
			require.Equal(t, types.StatusVoting, d.Status, date)
		}
	}
	return cf, base
}

// through_date is itself released: a resume through a VOTING date moves that
// date's next tally, and a resume through an APPROVED date moves its
// challenge period end with challenge_period_extended; the date after
// through_date, VOTING or APPROVED, keeps its time exactly and has no event.
func TestResumeReleasesThroughDate(t *testing.T) {
	cf, base := resumeBase(t)
	for _, c := range []struct {
		name string
		resumeRange
	}{
		{"through a VOTING date, a VOTING date after", resumeRange{through: "2026-11-05", lo: "2026-11-03", hi: "2026-11-05"}},
		{"through a VOTING date, an APPROVED date after", resumeRange{through: "2026-11-05", approve: []string{"2026-11-06"}, lo: "2026-11-03", hi: "2026-11-05"}},
		{"through an APPROVED date, a VOTING date after", resumeRange{through: "2026-11-03", lo: "2026-11-03", hi: "2026-11-03"}},
		{"through an APPROVED date, an APPROVED date after", resumeRange{through: "2026-11-03", approve: []string{"2026-11-04"}, lo: "2026-11-03", hi: "2026-11-03"}},
	} {
		t.Run(c.name, func(t *testing.T) { c.run(t, cf, base) })
	}
}

// A resume moves only the paused dates' times: with network paused from Nov
// 5, Nov 3 (APPROVED) and Nov 4 (VOTING, or made APPROVED) are unfinalized
// and not paused, and a resume of everything or through Nov 5 or a later
// date leaves both exactly as they were, with no challenge_period_extended
// for either.
func TestResumeLeavesDatesBeforeThePause(t *testing.T) {
	cf, base := resumeBase(t)
	for _, c := range []struct {
		name string
		resumeRange
	}{
		{"resume_all", resumeRange{pausedFrom: "2026-11-05", lo: "2026-11-05", hi: "2026-11-10"}},
		{"through the first", resumeRange{pausedFrom: "2026-11-05", through: "2026-11-05", lo: "2026-11-05", hi: "2026-11-05"}},
		{"through a later date", resumeRange{pausedFrom: "2026-11-05", through: "2026-11-07", lo: "2026-11-05", hi: "2026-11-07"}},
		{"resume_all, APPROVED", resumeRange{pausedFrom: "2026-11-05", approve: []string{"2026-11-04"}, lo: "2026-11-05", hi: "2026-11-10"}},
		{"through, APPROVED", resumeRange{pausedFrom: "2026-11-05", approve: []string{"2026-11-04"}, through: "2026-11-06", lo: "2026-11-05", hi: "2026-11-06"}},
	} {
		t.Run(c.name, func(t *testing.T) { c.run(t, cf, base) })
	}
}
