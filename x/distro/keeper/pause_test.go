package keeper_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func (lc *liveChain) pause(t testing.TB, signer, when, from string) error {
	t.Helper()
	_, err := lc.ms.PauseDistributions(lc.tx(t, when), &types.MsgPauseDistributions{Signer: signer, DistributionType: "network",
		EffectiveDay: from, Reason: "endpoint misconfiguration"})
	return err
}

func (lc *liveChain) resume(t testing.TB, when, to string, extend time.Duration) error {
	t.Helper()
	_, err := lc.ms.ResumeDistributions(lc.tx(t, when), &types.MsgResumeDistributions{Signer: lc.owner, DistributionType: "network",
		EffectiveDay: to, Extend: extend, Reason: "fixed"})
	return err
}

// "Pausing and resuming", parts (a) and (b), on one chain from Nov 19.
//
// (a) Kim, holding only distribution.pause, pauses network from Nov 20 at
// Nov 23 15:10. Nov 20's earliest approval passes at Nov 24 00:00 and it is
// not tallied; votes go on. Kim cannot resume. The resume at Nov 24 09:00
// with a 6-hour extension moves Nov 20's next tally from 00:00 to 15:00 and
// leaves Nov 21's at Nov 25 00:00; Nov 20 is approved at 15:00:03, and Nov
// 21's next tally becomes Nov 25 03:00:03.
//
// (b) Nov 20's challenge period ends Nov 27 15:00:03 and Nov 21's Nov 28
// 03:00:03. Paused from Nov 20 at Nov 27 10:00 and resumed at Nov 28 08:00
// with 2 hours, both move to Nov 28 14:00, the 6-hour minimum. Nov 20 is
// finalized at the first block from 14:00, Nov 21 12 hours later. Nov 19,
// before the pause's date, is finalized while the type is paused.
func TestScenarioPausingAndResuming(t *testing.T) {
	lc := newLiveChain(t, "2026-11-19", 1)
	kim := sample.AccAddress()
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, kim, []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause, Scopes: []string{"network"}}}))
	lc.run(t, at(t, "2026-11-19T23:00:02Z"), at(t, "2026-11-23T16:00:00Z"), time.Hour, func(ctx sdk.Context) {
		if ctx.BlockTime().Equal(at(t, "2026-11-23T15:00:02Z")) {
			require.NoError(t, lc.pause(t, kim, "2026-11-23T15:10:00Z", "2026-11-20"))
		}
	})
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-19").Status, "unaffected")
	require.Equal(t, at(t, "2026-11-24T00:00:00Z"), lc.dist(t, "2026-11-20").NextTallyTime)
	require.Equal(t, at(t, "2026-11-25T00:00:00Z"), lc.dist(t, "2026-11-21").NextTallyTime)
	s := lc.state(t)
	require.Equal(t, day(t, "2026-11-20"), s.Pause.FromDay)
	require.Equal(t, kim, s.Pause.UpdatedBy)
	res, err := queryServer(lc.Fixture).UnfinalizedDistributions(lc.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network"})
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-11-20"), res.Types[0].Pause.FromDay)
	for _, v := range res.Types[0].Distributions {
		require.Equal(t, v.Day >= day(t, "2026-11-20"), v.Paused, types.DateFromDay(v.Day))
	}

	ctx := lc.blockAtString(t, "2026-11-24T00:00:02Z")
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-20").Status, "not tallied: paused")
	for _, e := range eventsOf(ctx, types.EventTypeTallyRun) {
		require.NotEqual(t, "network", attr(t, e, types.AttributeKeyDistributionType))
	}
	// Votes go on: another operator votes at 03:00.
	lc.voters = append(lc.voters, lc.newVoter(t, 10))
	lc.blockAtString(t, "2026-11-24T03:00:02Z")
	require.Equal(t, 2, lc.votesOn(t, "2026-11-20"))

	_, err = lc.ms.ResumeDistributions(lc.tx(t, "2026-11-24T08:00:00Z"), &types.MsgResumeDistributions{Signer: kim, DistributionType: "network"})
	require.ErrorIs(t, err, types.ErrUnauthorized, "Kim holds only the pause action")
	ctx = lc.tx(t, "2026-11-24T09:00:00Z")
	_, err = lc.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: lc.owner, DistributionType: "network", Extend: 6 * time.Hour})
	require.NoError(t, err)
	require.Nil(t, lc.state(t).Pause)
	require.Equal(t, at(t, "2026-11-24T15:00:00Z"), lc.dist(t, "2026-11-20").NextTallyTime, "00:00 to 15:00")
	require.Equal(t, at(t, "2026-11-25T00:00:00Z"), lc.dist(t, "2026-11-21").NextTallyTime, "unchanged")
	ev := eventsOf(ctx, types.EventTypeDistributionsResumed)
	require.Len(t, ev, 1)
	require.Equal(t, "true", attr(t, ev[0], types.AttributeKeyLifted))
	require.Equal(t, "2026-11-20", attr(t, ev[0], types.AttributeKeyReleasedFrom))
	require.Equal(t, "", attr(t, ev[0], types.AttributeKeyReleasedTo))
	require.Equal(t, "6h0m0s", attr(t, ev[0], types.AttributeKeyExtend))
	require.Equal(t, "2026-11-24T15:00:00Z", attr(t, ev[0], types.AttributeKeyHeldUntil))
	require.Equal(t, "2026-11-20:next_tally_time=2026-11-24T15:00:00Z", attr(t, ev[0], types.AttributeKeyTimesMoved))
	lc.roundTrip(t)

	lc.blockAtString(t, "2026-11-24T14:00:02Z")
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-20").Status)
	lc.blockAtString(t, "2026-11-24T15:00:03Z")
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-20").Status)
	require.Equal(t, at(t, "2026-11-24T15:00:03Z"), lc.round(t, "2026-11-20", 1).ApprovedTime)
	require.Equal(t, at(t, "2026-11-25T03:00:03Z"), lc.dist(t, "2026-11-21").NextTallyTime, "Nov 20's approval + 12 h")
	lc.run(t, at(t, "2026-11-24T16:00:02Z"), at(t, "2026-11-25T03:00:00Z"), time.Hour, nil)
	lc.blockAtString(t, "2026-11-25T03:00:03Z")
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-21").Status)

	// (b)
	require.Equal(t, at(t, "2026-11-27T15:00:03Z"), lc.dist(t, "2026-11-20").ChallengePeriodEndTime)
	require.Equal(t, at(t, "2026-11-28T03:00:03Z"), lc.dist(t, "2026-11-21").ChallengePeriodEndTime)
	finalized := map[string]time.Time{}
	lc.run(t, at(t, "2026-11-25T04:00:02Z"), at(t, "2026-11-29T04:00:00Z"), time.Hour, func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeDistributionFinalized) {
			if attr(t, e, types.AttributeKeyDistributionType) == "network" {
				finalized[attr(t, e, types.AttributeKeyDay)] = ctx.BlockTime()
			}
		}
		switch ctx.BlockTime() {
		case at(t, "2026-11-27T09:00:02Z"):
			require.NoError(t, lc.pause(t, kim, "2026-11-27T10:00:00Z", "2026-11-20"))
		case at(t, "2026-11-28T07:00:02Z"):
			// The APPROVED dates as the resume will find them, on a branch
			// of the state at the resume's block.
			branch, _ := lc.Ctx.CacheContext()
			branch = branch.WithBlockHeight(lc.height + 1).WithBlockTime(at(t, "2026-11-28T08:00:00Z")).WithEventManager(sdk.NewEventManager())
			var approved []types.Distribution
			require.NoError(t, lc.Keeper.Distributions.Walk(branch, collections.NewPrefixedPairRange[string, uint32]("network"),
				func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
					if d.Status == types.StatusApproved {
						approved = append(approved, d)
					}
					return false, nil
				}))
			require.NoError(t, lc.resume(t, "2026-11-28T08:00:00Z", "", 2*time.Hour))
			// The resume's challenge_period_extended events are the ones a
			// ruling's hold of the same length emits with cause resume: one
			// builder, the same attributes in the same order.
			for i := range approved {
				require.NoError(t, keeper.ApplyMinRemainingForTest(branch, lc.Keeper, &approved[i], 6*time.Hour, types.CauseResume, "", lc.owner))
			}
			require.Len(t, eventsOf(branch, types.EventTypeChallengePeriodExtended), 2)
			require.Equal(t, eventsOf(branch, types.EventTypeChallengePeriodExtended), eventsOf(lc.Ctx, types.EventTypeChallengePeriodExtended))
			require.Equal(t, at(t, "2026-11-28T14:00:00Z"), lc.dist(t, "2026-11-20").ChallengePeriodEndTime)
			require.Equal(t, at(t, "2026-11-28T14:00:00Z"), lc.dist(t, "2026-11-21").ChallengePeriodEndTime)
			// One challenge_period_extended per APPROVED date whose end moved.
			moved := strings.Split(attr(t, eventsOf(lc.Ctx, types.EventTypeDistributionsResumed)[0], types.AttributeKeyTimesMoved), ",")
			var ends []string
			for _, m := range moved {
				if strings.Contains(m, ":challenge_period_end_time=") {
					ends = append(ends, strings.SplitN(m, ":", 2)[0])
				}
			}
			require.Equal(t, []string{"2026-11-20", "2026-11-21"}, ends[:2])
			ext := eventsOf(lc.Ctx, types.EventTypeChallengePeriodExtended)
			require.Len(t, ext, len(ends))
			require.Equal(t, "2h0m0s", attr(t, eventsOf(lc.Ctx, types.EventTypeDistributionsResumed)[0], types.AttributeKeyExtend), "as sent, below resume.min")
			for i, e := range ext {
				require.Equal(t, ends[i], attr(t, e, types.AttributeKeyDay))
				require.Equal(t, types.CauseResume, attr(t, e, types.AttributeKeyCause))
				require.Equal(t, "", attr(t, e, types.AttributeKeyChallengeID))
				require.Equal(t, lc.owner, attr(t, e, types.AttributeKeySigner))
				require.Equal(t, "6h0m0s", attr(t, e, types.AttributeKeyMinRemaining), "MAX(2h, resume.min)")
				require.Equal(t, "2026-11-28T14:00:00Z", attr(t, e, types.AttributeKeyChallengePeriodEnd))
			}
			lc.roundTrip(t)
		}
	})
	require.Equal(t, at(t, "2026-11-26T00:00:02Z"), finalized["2026-11-19"], "Nov 19 finalized; before the pause's date")
	require.Equal(t, at(t, "2026-11-28T14:00:02Z"), finalized["2026-11-20"])
	require.Equal(t, at(t, "2026-11-29T02:00:02Z"), finalized["2026-11-21"])
	lc.roundTrip(t)
}

// newVoter authorizes a new operator's node with license weight and power.
func (lc *liveChain) newVoter(t testing.TB, weight int64) voter {
	t.Helper()
	operator, agent := sample.AccAddress(), sample.AccAddress()
	lc.Network.Activate(sdk.MustAccAddressFromBech32(agent), sdk.MustAccAddressFromBech32(operator))
	_, err := lc.ms.AuthorizeVotingAgent(lc.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: agent})
	require.NoError(t, err)
	lc.License.Set(operator, uint64(weight))
	return voter{operator: operator, agent: agent}
}

// "Pausing and resuming", part (d): moving the effective date. Each line
// of the table, in order, on one type.
func TestScenarioMovingThePauseDate(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 0)
	lc.blockAtString(t, "2026-11-30T01:00:00Z")
	from := func() string {
		s := lc.state(t)
		if s.Pause == nil {
			return "none"
		}
		if s.Pause.FromDay == 0 {
			return "every date"
		}
		return types.DateFromDay(s.Pause.FromDay)
	}
	pause := func(date string) error {
		ctx := lc.tx(t, "2026-11-30T02:00:00Z")
		_, err := lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "network", EffectiveDay: date})
		return err
	}
	resume := func(date string) error {
		ctx := lc.tx(t, "2026-11-30T03:00:00Z")
		_, err := lc.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: lc.owner, DistributionType: "network", EffectiveDay: date})
		return err
	}
	require.NoError(t, pause("2026-11-22"))
	require.Equal(t, "2026-11-22", from())
	require.NoError(t, pause("2026-11-19"))
	require.Equal(t, "2026-11-19", from(), "covers more")
	ev := eventsOf(lc.Ctx, types.EventTypeDistributionsPaused)
	require.Len(t, ev, 1)
	require.Equal(t, "2026-11-19", attr(t, ev[0], types.AttributeKeyEffectiveDay))
	require.Equal(t, "2026-11-22", attr(t, ev[0], types.AttributeKeyPreviousEffectiveDay))
	before := lc.state(t)
	require.NoError(t, pause("2026-11-19"))
	require.Equal(t, before, lc.state(t), "no change")
	require.Empty(t, eventsOf(lc.Ctx, types.EventTypeDistributionsPaused), "and no event")
	require.ErrorIs(t, pause("2026-11-25"), types.ErrAlreadyPaused, "would release dates")
	require.NoError(t, pause(""))
	require.Equal(t, "every date", from())
	require.Equal(t, "", attr(t, eventsOf(lc.Ctx, types.EventTypeDistributionsPaused)[0], types.AttributeKeyEffectiveDay))
	require.NoError(t, resume("2026-11-21"))
	require.Equal(t, "2026-11-21", from(), "dates before Nov 21 released")
	ev = eventsOf(lc.Ctx, types.EventTypeDistributionsResumed)
	require.Equal(t, "false", attr(t, ev[0], types.AttributeKeyLifted))
	require.Equal(t, "", attr(t, ev[0], types.AttributeKeyReleasedFrom), "every date before")
	require.Equal(t, "2026-11-20", attr(t, ev[0], types.AttributeKeyReleasedTo))
	require.ErrorIs(t, resume("2026-11-21"), types.ErrInvalidResumeDate, "releases nothing")
	require.NoError(t, resume(""))
	require.Equal(t, "none", from(), "lifted")
	require.ErrorIs(t, resume(""), types.ErrNotPaused)
	lc.roundTrip(t)

	// The handlers' other refusals.
	ctx := lc.tx(t, "2026-11-30T04:00:00Z")
	_, err := lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: sample.AccAddress(), DistributionType: "network"})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "nope"})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)
	_, err = lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "network", EffectiveDay: "2026-13-01"})
	require.ErrorIs(t, err, types.ErrInvalidDate)
	_, err = lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "network", Reason: "a\x00b"})
	require.ErrorIs(t, err, types.ErrInvalidText)
	_, err = lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "network", Reason: string(make([]byte, 513))})
	require.Error(t, err)
	require.NoError(t, pause("2026-11-20"))
	_, err = lc.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: lc.owner, DistributionType: "network", Extend: -time.Second})
	require.ErrorIs(t, err, types.ErrInvalidDuration)
	_, err = lc.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: lc.owner, DistributionType: "network", Extend: 30*types.Day + time.Second})
	require.ErrorIs(t, err, types.ErrInvalidDuration, "above extensions.resume.max")
	require.Equal(t, "2026-11-20", from(), "a refused resume changes nothing")
}

// A pause covers its date and later ones only. With network paused from
// Nov 3: Nov 1 and Nov 2 finalize, Nov 3 (approved, period over) does not,
// no later date is tallied, and a date created while paused still opens.
// Lifting the pause holds the released dates until now +
// extensions.resume.min once: the next blocks finalize Nov 3 at that time,
// and the extension is not stored or applied again.
func TestPauseCoversItsDatesAndResumeExtendsOnce(t *testing.T) {
	cf := newChallengeFixture(t)
	grantPauseActions(t, cf)
	ms := cf.ms
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	_, err := ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: cf.reviewer, DistributionType: "network", EffectiveDay: "2026-11-03"})
	require.NoError(t, err)
	ctx = cf.block(t, "2026-11-10T02:00:00Z")
	require.Equal(t, []string{"network/2026-11-01", "network/2026-11-02"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	require.Equal(t, types.StatusApproved, statusOf(t, cf.Fixture, "network", "2026-11-03"), "paused")
	for _, e := range eventsOf(ctx, types.EventTypeTallyRun) {
		require.NotEqual(t, "network", attr(t, e, types.AttributeKeyDistributionType))
	}
	ctx = cf.block(t, "2026-11-11T00:00:05Z")
	require.Contains(t, eventDays(t, eventsOf(ctx, types.EventTypeDistributionOpened)), "network/2026-11-10", "paused dates still open")

	ctx = cf.tx(t, "2026-11-11T01:00:00Z")
	_, err = ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: cf.reviewer, DistributionType: "network"})
	require.NoError(t, err)
	held := at(t, "2026-11-11T07:00:00Z")
	require.Equal(t, held, distributionOf(t, cf.Fixture, "network", "2026-11-03").ChallengePeriodEndTime, "extensions.resume.min")
	for _, date := range dates(t, "2026-11-04", "2026-11-10") {
		require.False(t, distributionOf(t, cf.Fixture, "network", date).NextTallyTime.Before(held), date)
	}
	ctx = cf.block(t, "2026-11-11T06:59:59Z")
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	ctx = cf.block(t, "2026-11-11T07:00:00Z")
	require.Equal(t, []string{"network/2026-11-03"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	// Not applied again: a later block moves nothing.
	nov4 := distributionOf(t, cf.Fixture, "network", "2026-11-04")
	cf.block(t, "2026-11-11T07:00:05Z")
	require.False(t, distributionOf(t, cf.Fixture, "network", "2026-11-04").NextTallyTime.After(nov4.NextTallyTime.Add(time.Hour)))
}

func grantPauseActions(t *testing.T, cf *challengeFixture) {
	t.Helper()
	require.NoError(t, cf.Keeper.Grants.GrantTo(cf.Ctx, cf.reviewer, []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause, Scopes: []string{"network"}},
		{Action: types.ActionDistributionResume, Scopes: []string{"network"}},
		{Action: types.ActionDistributionReset, Scopes: []string{"network"}},
	}))
}
