package keeper_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func (lc *liveChain) pause(t testing.TB, signer, when, from string) error {
	t.Helper()
	_, err := lc.ms.PauseDistributions(lc.tx(t, when), &types.MsgPauseDistributions{Signer: signer, DistributionType: "network",
		FromDate: from})
	return err
}

// resume releases network's dates through through, or every date with
// resume_all when through is empty, asking for remaining, if given, as
// both min_voting_period_remaining and min_challenge_period_remaining.
func (lc *liveChain) resume(t testing.TB, when, through string, remaining *time.Duration) error {
	t.Helper()
	_, err := lc.ms.ResumeDistributions(lc.tx(t, when), &types.MsgResumeDistributions{Signer: lc.owner, DistributionType: "network",
		ThroughDate: through, ResumeAll: through == "", MinVotingPeriodRemaining: remaining, MinChallengePeriodRemaining: remaining})
	return err
}

// pausedAttrs is EventDistributionsPaused's every field, in order.
func pausedAttrs(typ, from, signer string) [][2]string {
	return [][2]string{
		{types.AttributeKeyDistributionType, typ},
		{types.AttributeKeyFromDate, from},
		{types.AttributeKeySigner, signer},
	}
}

// resumedAttrs is network's EventDistributionsResumed's every field, in
// order.
func resumedAttrs(through string, all bool, signer string) [][2]string {
	return [][2]string{
		{types.AttributeKeyDistributionType, "network"},
		{types.AttributeKeyThroughDate, through},
		{types.AttributeKeyResumeAll, strconv.FormatBool(all)},
		{types.AttributeKeySigner, signer},
	}
}

// storedType is a type's stored record as bytes, to show that a message
// left it exactly as it was.
func storedType(t testing.TB, f *keepertest.Fixture, ctx sdk.Context, typ string) []byte {
	t.Helper()
	s, err := f.Keeper.DistributionTypes.Get(ctx, typ)
	require.NoError(t, err)
	bz, err := s.Marshal()
	require.NoError(t, err)
	return bz
}

// "Pausing and resuming", parts (a) and (b), on one chain from Nov 19.
//
// (a) Kim, holding only distribution.pause, pauses network from Nov 20 at
// Nov 23 15:10. Nov 20's earliest approval passes at Nov 24 00:00 and it is
// not tallied; votes go on. Kim cannot resume. The resume of everything at
// Nov 24 09:00 with a min_voting_period_remaining of 6 hours moves Nov 20's
// next tally from 00:00 to 15:00 and leaves Nov 21's at Nov 25 00:00; Nov
// 20 is approved at 15:00:03, and Nov 21's next tally becomes Nov 25
// 03:00:03.
//
// (b) Nov 20's challenge period ends Nov 27 15:00:03 and Nov 21's Nov 28
// 03:00:03. Paused from Nov 20 at Nov 27 10:00. At Nov 28 08:00 a resume
// asking for 2 hours of challenge period fails, below the 6-hour minimum,
// and changes nothing; one asking for no time moves both ends to Nov 28
// 14:00, the minimum. Nov 20 is finalized at the first block from 14:00,
// Nov 21 12 hours later. Nov 19, before the pause's date, is finalized
// while the type is paused.
func TestScenarioPausingAndResuming(t *testing.T) {
	lc := newLiveChain(t, "2026-11-19", 1)
	kim := sample.AccAddress()
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, kim, []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause}}))
	lc.run(t, at(t, "2026-11-19T23:00:02Z"), at(t, "2026-11-23T16:00:00Z"), time.Hour, func(ctx sdk.Context) {
		if ctx.BlockTime().Equal(at(t, "2026-11-23T15:00:02Z")) {
			require.NoError(t, lc.pause(t, kim, "2026-11-23T15:10:00Z", "2026-11-20"))
		}
	})
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-19").Status, "unaffected")
	requireTime(t, at(t, "2026-11-24T00:00:00Z"), lc.dist(t, "2026-11-20").NextTallyTime)
	requireTime(t, at(t, "2026-11-25T00:00:00Z"), lc.dist(t, "2026-11-21").NextTallyTime)
	s := lc.state(t)
	require.Equal(t, day(t, "2026-11-20"), s.Pause.FromDay)
	require.Equal(t, kim, s.Pause.UpdatedBy)
	res, err := queryServer(lc.Fixture).UnfinalizedDistributions(lc.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network"})
	require.NoError(t, err)
	for _, v := range res.Distributions {
		require.Equal(t, v.Date >= "2026-11-20", v.Paused, v.Date)
	}
	typ, err := queryServer(lc.Fixture).DistributionType(lc.Ctx, &types.QueryDistributionTypeRequest{Id: "network"})
	require.NoError(t, err)
	require.Equal(t, "2026-11-20", *typ.DistributionType.Pause.FromDate)

	ctx := lc.blockAtString(t, "2026-11-24T00:00:02Z")
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-20").Status, "not tallied: paused")
	for _, e := range eventsOf(ctx, types.EventTypeDistributionTallied) {
		require.NotEqual(t, "network", attr(t, e, types.AttributeKeyDistributionType))
	}
	// Votes go on: another operator votes at 03:00.
	lc.voters = append(lc.voters, lc.newVoter(t, 10))
	lc.blockAtString(t, "2026-11-24T03:00:02Z")
	require.Equal(t, 2, lc.votesOn(t, "2026-11-20"))

	_, err = lc.ms.ResumeDistributions(lc.tx(t, "2026-11-24T08:00:00Z"), &types.MsgResumeDistributions{Signer: kim, DistributionType: "network", ResumeAll: true})
	require.ErrorIs(t, err, types.ErrUnauthorized, "Kim holds only the pause action")
	ctx = lc.tx(t, "2026-11-24T09:00:00Z")
	_, err = lc.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: lc.owner, DistributionType: "network", ResumeAll: true,
		MinVotingPeriodRemaining: dur(6 * time.Hour)})
	require.NoError(t, err)
	require.Nil(t, lc.state(t).Pause)
	requireTime(t, at(t, "2026-11-24T15:00:00Z"), lc.dist(t, "2026-11-20").NextTallyTime, "00:00 to 15:00")
	requireTime(t, at(t, "2026-11-25T00:00:00Z"), lc.dist(t, "2026-11-21").NextTallyTime, "unchanged")
	ev := eventsOf(ctx, types.EventTypeDistributionsResumed)
	require.Len(t, ev, 1)
	requireAttrs(t, ev[0], resumedAttrs("", true, lc.owner))
	lc.roundTrip(t)

	lc.blockAtString(t, "2026-11-24T14:00:02Z")
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-20").Status)
	lc.blockAtString(t, "2026-11-24T15:00:03Z")
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-20").Status)
	requireTime(t, at(t, "2026-11-24T15:00:03Z"), lc.round(t, "2026-11-20", 1).ApprovedTime)
	requireTime(t, at(t, "2026-11-25T00:00:00Z"), lc.dist(t, "2026-11-21").NextTallyTime, "an approval moves no other date")
	lc.run(t, at(t, "2026-11-24T16:00:02Z"), at(t, "2026-11-25T03:00:00Z"), time.Hour, nil)
	requireTime(t, at(t, "2026-11-25T03:00:03Z"), lc.dist(t, "2026-11-21").NextTallyTime, "held when due: Nov 20's approval + 12 h")
	lc.blockAtString(t, "2026-11-25T03:00:03Z")
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-21").Status)

	// (b)
	requireTime(t, at(t, "2026-11-27T15:00:03Z"), lc.dist(t, "2026-11-20").ChallengePeriodEndTime)
	requireTime(t, at(t, "2026-11-28T03:00:03Z"), lc.dist(t, "2026-11-21").ChallengePeriodEndTime)
	finalized := map[string]time.Time{}
	lc.run(t, at(t, "2026-11-25T04:00:02Z"), at(t, "2026-11-29T04:00:00Z"), time.Hour, func(ctx sdk.Context) {
		for _, e := range eventsOf(ctx, types.EventTypeDistributionFinalized) {
			if attr(t, e, types.AttributeKeyDistributionType) == "network" {
				finalized[attr(t, e, types.AttributeKeyDate)] = ctx.BlockTime()
			}
		}
		switch ctx.BlockTime() {
		case at(t, "2026-11-27T09:00:02Z"):
			require.NoError(t, lc.pause(t, kim, "2026-11-27T10:00:00Z", "2026-11-20"))
		case at(t, "2026-11-28T07:00:02Z"):
			// The APPROVED dates as the resume will find them, on a branch
			// of the state at the resume's block.
			branch, _ := lc.Ctx.CacheContext()
			branch = branch.WithBlockHeight(lc.height + 1).WithBlockTime(at(t, "2026-11-28T08:00:00Z")).WithEventManager(checkedEvents(t))
			var approved []types.Distribution
			require.NoError(t, lc.Keeper.Distributions.Walk(branch, collections.NewPrefixedPairRange[string, uint32]("network"),
				func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
					if d.Status == types.StatusApproved {
						approved = append(approved, d)
					}
					return false, nil
				}))
			before := storedType(t, lc.Fixture, lc.Ctx, "network")
			err := lc.resume(t, "2026-11-28T08:00:00Z", "", dur(2*time.Hour))
			require.ErrorIs(t, err, types.ErrInvalidDuration, "below extensions.resume.min")
			require.ErrorContains(t, err, "less than extensions.resume.min 6h0m0s")
			require.Equal(t, before, storedType(t, lc.Fixture, lc.Ctx, "network"), "still paused")
			require.NoError(t, lc.resume(t, "2026-11-28T08:00:00Z", "", nil))
			// The resume's challenge_period_extended events are the ones a
			// ruling's hold of the same length emits with cause resume: one
			// builder, the same attributes in the same order.
			for i := range approved {
				require.NoError(t, keeper.ExtendChallengePeriodForTest(branch, lc.Keeper, &approved[i], branch.BlockTime().Add(6*time.Hour), types.CauseResume, "", lc.owner))
			}
			require.Len(t, eventsOf(branch, types.EventTypeChallengePeriodExtended), 2)
			require.Equal(t, eventsOf(branch, types.EventTypeChallengePeriodExtended), eventsOf(lc.Ctx, types.EventTypeChallengePeriodExtended))
			requireTime(t, at(t, "2026-11-28T14:00:00Z"), lc.dist(t, "2026-11-20").ChallengePeriodEndTime)
			requireTime(t, at(t, "2026-11-28T14:00:00Z"), lc.dist(t, "2026-11-21").ChallengePeriodEndTime)
			// One challenge_period_extended per APPROVED date whose end moved,
			// in date order, then the resume's own event.
			ends := []string{"2026-11-20", "2026-11-21"}
			ext := eventsOf(lc.Ctx, types.EventTypeChallengePeriodExtended)
			require.Len(t, ext, len(ends))
			requireEventOrder(t, lc.Ctx, types.EventTypeChallengePeriodExtended, types.EventTypeChallengePeriodExtended, types.EventTypeDistributionsResumed)
			requireAttrs(t, eventsOf(lc.Ctx, types.EventTypeDistributionsResumed)[0], resumedAttrs("", true, lc.owner))
			for i, e := range ext {
				require.Equal(t, ends[i], attr(t, e, types.AttributeKeyDate))
				require.Equal(t, types.CauseResume, attr(t, e, types.AttributeKeyCause))
				require.Equal(t, "", attr(t, e, types.AttributeKeyChallengeID))
				require.Equal(t, lc.owner, attr(t, e, types.AttributeKeySigner))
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

// A valid pause always succeeds (D-127). On a type paused from Nov 22: a
// pause from an earlier date moves it there, with this block and signer,
// and emits EventDistributionsPaused with exactly its type, from_date and
// signer; a pause from the same date or a later one succeeds and leaves the
// stored pause byte for byte as it was, with no event; a pause of every
// date moves it to every date. On a type with every date paused, a pause
// from any date, or of every date, changes nothing. A pause never moves to
// a later date. An invalid pause still fails.
func TestPauseAlwaysSucceeds(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 0)
	lc.blockAtString(t, "2026-11-30T01:00:00Z")
	kim := sample.AccAddress()
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, kim, []accesstypes.ActionScopes{{Action: types.ActionDistributionPause}}))
	pause := func(signer, date string) (sdk.Context, error) {
		ctx := lc.tx(t, "2026-11-30T02:00:00Z")
		_, err := lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: signer, DistributionType: "network", FromDate: date})
		return ctx, err
	}
	requirePause := func(ctx sdk.Context, from uint32, signer string) {
		t.Helper()
		p := lc.state(t).Pause
		require.NotNil(t, p)
		require.Equal(t, types.DistributionTypePause{FromDay: from, UpdatedHeight: ctx.BlockHeight(), UpdatedTime: ctx.BlockTime().UTC(), UpdatedBy: signer}, *p)
		ev := eventsOf(ctx, types.EventTypeDistributionsPaused)
		require.Len(t, ev, 1)
		requireAttrs(t, ev[0], pausedAttrs("network", optionalDateOf(from), signer))
	}
	unchanged := func(signer, date string) {
		t.Helper()
		before := storedType(t, lc.Fixture, lc.Ctx, "network")
		ctx, err := pause(signer, date)
		require.NoError(t, err, date)
		require.Equal(t, before, storedType(t, lc.Fixture, ctx, "network"), "%q changes nothing", date)
		require.Empty(t, ctx.EventManager().Events(), "%q emits nothing", date)
	}

	// The pause starts.
	ctx, err := pause(lc.owner, "2026-11-22")
	require.NoError(t, err)
	requirePause(ctx, day(t, "2026-11-22"), lc.owner)
	// An earlier date moves it, with Kim's block and signer.
	ctx, err = pause(kim, "2026-11-19")
	require.NoError(t, err)
	requirePause(ctx, day(t, "2026-11-19"), kim)
	// The same date and a later one change nothing.
	unchanged(lc.owner, "2026-11-19")
	unchanged(lc.owner, "2026-11-25")
	require.Equal(t, day(t, "2026-11-19"), lc.state(t).Pause.FromDay, "never moved later")
	// Every date: it moves to every date.
	ctx, err = pause(lc.owner, "")
	require.NoError(t, err)
	requirePause(ctx, 0, lc.owner)
	// With every date paused, nothing changes it.
	for _, date := range []string{"2026-11-01", "2026-11-19", "2027-12-31", ""} {
		unchanged(kim, date)
	}
	lc.roundTrip(t)

	// An invalid pause still fails.
	ctx = lc.tx(t, "2026-11-30T04:00:00Z")
	_, err = lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: sample.AccAddress(), DistributionType: "network"})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "nope"})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)
	_, err = lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "network", FromDate: "2026-13-01"})
	require.ErrorIs(t, err, types.ErrInvalidDate)
	_, err = lc.ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: "nope", DistributionType: "network"})
	require.ErrorIs(t, err, types.ErrInvalidAddress)
}

// optionalDateOf is a pause's from_date as its event gives it: empty for
// every date.
func optionalDateOf(day uint32) string {
	if day == 0 {
		return ""
	}
	return types.DateFromDay(day)
}

// One transaction pauses every type, though staking is already paused from
// every date: it succeeds, network is paused, staking is left exactly as it
// was, and only network's pause emits an event.
func TestPauseEveryTypeInOneTransaction(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 0)
	lc.blockAtString(t, "2026-11-30T01:00:00Z")
	_, err := lc.ms.PauseDistributions(lc.tx(t, "2026-11-30T01:30:00Z"), &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "staking"})
	require.NoError(t, err)
	staking := storedType(t, lc.Fixture, lc.Ctx, "staking")

	ctx := lc.tx(t, "2026-11-30T02:00:00Z")
	txCtx, write := ctx.CacheContext()
	for _, typ := range []string{"network", "staking"} {
		_, err := lc.ms.PauseDistributions(txCtx, &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: typ})
		require.NoError(t, err, typ)
	}
	write()
	require.NotNil(t, lc.state(t).Pause)
	require.Equal(t, uint32(0), lc.state(t).Pause.FromDay)
	require.Equal(t, staking, storedType(t, lc.Fixture, ctx, "staking"))
	ev := eventsOf(txCtx, types.EventTypeDistributionsPaused)
	require.Len(t, ev, 1)
	requireAttrs(t, ev[0], pausedAttrs("network", "", lc.owner))
	lc.roundTrip(t)
}

// A resume names the last date it releases, through_date, or ends the pause
// with resume_all; it must give exactly one of them (D-37). Through the
// first paused date releases that date, and the date after stays paused;
// through a later date the pause starts the day after it, every later date
// included; through a date before the first paused one fails with
// ErrInvalidResumeDate. Giving both, or neither, fails the same way. A
// failing resume changes nothing. resume_all ends only its own type's
// pause. EventDistributionsResumed has exactly its type, through_date,
// resume_all and signer.
func TestResumeThroughDate(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 0)
	lc.blockAtString(t, "2026-11-30T01:00:00Z")
	resume := func(through string, all bool) (sdk.Context, error) {
		ctx := lc.tx(t, "2026-11-30T03:00:00Z")
		_, err := lc.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: lc.owner, DistributionType: "network",
			ThroughDate: through, ResumeAll: all})
		return ctx, err
	}
	fails := func(through string, all bool, want error) {
		t.Helper()
		before := storedType(t, lc.Fixture, lc.Ctx, "network")
		ctx, err := resume(through, all)
		require.ErrorIs(t, err, want, "%q %v", through, all)
		require.Equal(t, before, storedType(t, lc.Fixture, ctx, "network"), "%q %v changes nothing", through, all)
	}
	released := func(ctx sdk.Context, through string, from uint32) {
		t.Helper()
		s := lc.state(t)
		require.Equal(t, types.DistributionTypePause{FromDay: from, UpdatedHeight: ctx.BlockHeight(), UpdatedTime: ctx.BlockTime().UTC(), UpdatedBy: lc.owner}, *s.Pause)
		require.False(t, types.IsPaused(s, day(t, through)), "%s is released", through)
		require.True(t, types.IsPaused(s, day(t, through)+1), "the date after %s stays paused", through)
		require.True(t, types.IsPaused(s, day(t, "2099-12-31")), "dates not yet created stay paused")
		ev := eventsOf(ctx, types.EventTypeDistributionsResumed)
		require.Len(t, ev, 1)
		requireAttrs(t, ev[0], resumedAttrs(through, false, lc.owner))
	}

	fails("2026-11-21", false, types.ErrNotPaused)
	fails("", true, types.ErrNotPaused)
	require.NoError(t, lc.pause(t, lc.owner, "2026-11-30T02:00:00Z", "2026-11-19"))

	// Before the first paused date, both given, neither given: each fails.
	fails("2026-11-18", false, types.ErrInvalidResumeDate)
	fails("2026-11-20", true, types.ErrInvalidResumeDate)
	fails("", false, types.ErrInvalidResumeDate)
	fails("2026-11-31", false, types.ErrInvalidDate)
	// Through the first paused date.
	ctx, err := resume("2026-11-19", false)
	require.NoError(t, err)
	released(ctx, "2026-11-19", day(t, "2026-11-20"))
	// Through a later date.
	ctx, err = resume("2026-11-24", false)
	require.NoError(t, err)
	released(ctx, "2026-11-24", day(t, "2026-11-25"))
	// A date already released is before the first paused date now.
	fails("2026-11-24", false, types.ErrInvalidResumeDate)
	// From a pause of every date, through a date.
	require.NoError(t, lc.pause(t, lc.owner, "2026-11-30T04:00:00Z", ""))
	ctx, err = resume("2026-11-21", false)
	require.NoError(t, err)
	released(ctx, "2026-11-21", day(t, "2026-11-22"))
	lc.roundTrip(t)

	// resume_all ends network's pause and leaves staking's.
	_, err = lc.ms.PauseDistributions(lc.tx(t, "2026-11-30T05:00:00Z"), &types.MsgPauseDistributions{Signer: lc.owner, DistributionType: "staking", FromDate: "2026-11-20"})
	require.NoError(t, err)
	staking := storedType(t, lc.Fixture, lc.Ctx, "staking")
	ctx, err = resume("", true)
	require.NoError(t, err)
	require.Nil(t, lc.state(t).Pause)
	require.Equal(t, staking, storedType(t, lc.Fixture, ctx, "staking"))
	ev := eventsOf(ctx, types.EventTypeDistributionsResumed)
	require.Len(t, ev, 1)
	requireAttrs(t, ev[0], resumedAttrs("", true, lc.owner))
	fails("", true, types.ErrNotPaused)
	lc.roundTrip(t)

	// The handler's other refusals.
	ctx = lc.tx(t, "2026-11-30T06:00:00Z")
	_, err = lc.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: sample.AccAddress(), DistributionType: "staking", ResumeAll: true})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = lc.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: lc.owner, DistributionType: "nope", ResumeAll: true})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)
}

// A resume through a date records itself on the pause that remains: paused
// by the owner at one block, resumed through a date by Lee, who holds only
// distribution.resume, at a later block and time, the stored pause has
// Lee's signer, block height and block time, each unlike the pause's.
func TestResumeThroughDateRecordsItself(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 0)
	lc.blockAtString(t, "2026-11-30T01:00:00Z")
	lee := sample.AccAddress()
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, lee, []accesstypes.ActionScopes{{Action: types.ActionDistributionResume}}))
	require.NoError(t, lc.pause(t, lc.owner, "2026-11-30T02:00:00Z", "2026-11-19"))
	paused := *lc.state(t).Pause
	require.Equal(t, lc.owner, paused.UpdatedBy)

	lc.blockAtString(t, "2026-11-30T03:00:00Z")
	ctx := lc.tx(t, "2026-11-30T04:00:00Z")
	_, err := lc.ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: lee, DistributionType: "network", ThroughDate: "2026-11-21"})
	require.NoError(t, err)
	p := lc.state(t).Pause
	require.NotNil(t, p)
	require.Equal(t, day(t, "2026-11-22"), p.FromDay)
	require.Equal(t, lee, p.UpdatedBy)
	require.Equal(t, ctx.BlockHeight(), p.UpdatedHeight)
	require.Equal(t, at(t, "2026-11-30T04:00:00Z"), p.UpdatedTime)
	require.NotEqual(t, paused.UpdatedBy, p.UpdatedBy)
	require.NotEqual(t, paused.UpdatedHeight, p.UpdatedHeight)
	require.NotEqual(t, paused.UpdatedTime, p.UpdatedTime)
	ev := eventsOf(ctx, types.EventTypeDistributionsResumed)
	require.Len(t, ev, 1)
	requireAttrs(t, ev[0], resumedAttrs("2026-11-21", false, lee))
	lc.roundTrip(t)
}

// A pause covers its date and later ones only. With network paused from
// Nov 3: Nov 1 and Nov 2 finalize, Nov 3 (approved, period over) does not,
// no later date is tallied, and a date created while paused still opens.
// Ending the pause holds the released dates until now +
// extensions.resume.min once: the next blocks finalize Nov 3 at that time,
// and the extension is not stored or applied again.
func TestPauseCoversItsDatesAndResumeExtendsOnce(t *testing.T) {
	cf := newChallengeFixture(t)
	grantPauseActions(t, cf)
	ms := cf.ms
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	_, err := ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: cf.reviewer, DistributionType: "network", FromDate: "2026-11-03"})
	require.NoError(t, err)
	ctx = cf.block(t, "2026-11-10T02:00:00Z")
	require.Equal(t, []string{"network/2026-11-01", "network/2026-11-02"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	require.Equal(t, types.StatusApproved, statusOf(t, cf.Fixture, "network", "2026-11-03"), "paused")
	for _, e := range eventsOf(ctx, types.EventTypeDistributionTallied) {
		require.NotEqual(t, "network", attr(t, e, types.AttributeKeyDistributionType))
	}
	ctx = cf.block(t, "2026-11-11T00:00:05Z")
	require.Contains(t, eventDays(t, eventsOf(ctx, types.EventTypeDistributionOpened)), "network/2026-11-10", "paused dates still open")

	ctx = cf.tx(t, "2026-11-11T01:00:00Z")
	_, err = ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: cf.reviewer, DistributionType: "network", ResumeAll: true})
	require.NoError(t, err)
	held := at(t, "2026-11-11T07:00:00Z")
	requireTime(t, held, distributionOf(t, cf.Fixture, "network", "2026-11-03").ChallengePeriodEndTime, "extensions.resume.min")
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
		{Action: types.ActionDistributionPause},
		{Action: types.ActionDistributionResume},
		{Action: types.ActionDistributionReset},
	}))
}
