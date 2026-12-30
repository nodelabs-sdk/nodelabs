package keeper_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// rulingAt files and reviews a challenge on date of a challengeFixture
// whose date is in status: APPROVED (Nov 2), VOTING (Nov 5) or STALE (Nov
// 3, made stale by upholding another challenge on it first). It returns
// the challenge to rule on.
func rulingAt(t *testing.T, cf *challengeFixture, status types.DistributionStatus) (uint64, string) {
	t.Helper()
	ctx := cf.tx(t, "2026-11-10T00:20:00Z")
	date := map[types.DistributionStatus]string{
		types.StatusApproved: "2026-11-02", types.StatusVoting: "2026-11-05", types.StatusStale: "2026-11-03",
	}[status]
	if status == types.StatusStale {
		first := cf.file(t, ctx, date)
		cf.review(t, ctx, first)
		_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: first})
		require.NoError(t, err)
	}
	id := cf.file(t, ctx, date)
	cf.review(t, ctx, id)
	require.Equal(t, status, statusOf(t, cf.Fixture, "network", date))
	return id, date
}

// ruleWith sends a rejection (slashing half the bond) or a close with the
// given least time, or none.
func ruleWith(cf *challengeFixture, ctx sdk.Context, close bool, id uint64, remaining *time.Duration) error {
	if close {
		_, err := cf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: cf.reviewer, ChallengeId: id, MinChallengePeriodRemaining: remaining})
		return err
	}
	_, err := cf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.reviewer, ChallengeId: id, SlashFraction: dec("0.5"),
		MinChallengePeriodRemaining: remaining})
	return err
}

// A rejection's or a close's min_challenge_period_remaining is at least
// extensions.challenge.min (6 hours) and at most a limit that depends on
// the distribution's status: extensions.challenge.max (30 days) on an
// APPROVED one, finalization.challenge_period (72 hours here) on a VOTING
// or STALE one. Outside them it fails with ErrInvalidDuration, naming the
// limit, and moves no coin, writes nothing and emits nothing. Only an
// APPROVED date's end moves, to the latest of its end, now + the minimum
// and now + the time given, with challenge_period_extended; on a VOTING or
// STALE date nothing moves and no event is emitted.
func TestRulingTimeLimitsByStatus(t *testing.T) {
	const now = "2026-11-10T00:30:00Z"
	type outcome struct {
		err   string        // the limit named, or "" for success
		moved time.Duration // the new end, from now; 0 when it does not move
	}
	cases := map[types.DistributionStatus]map[string]struct {
		remaining *time.Duration
		want      outcome
	}{
		types.StatusApproved: {
			"no time":   {nil, outcome{moved: 6 * time.Hour}},
			"below min": {dur(6*time.Hour - time.Second), outcome{err: "extensions.challenge.min"}},
			"at limit":  {dur(30 * types.Day), outcome{moved: 30 * types.Day}},
			"above":     {dur(30*types.Day + time.Second), outcome{err: "extensions.challenge.max"}},
		},
		types.StatusVoting: {
			"no time":   {nil, outcome{}},
			"below min": {dur(6*time.Hour - time.Second), outcome{err: "extensions.challenge.min"}},
			"at limit":  {dur(72 * time.Hour), outcome{}},
			"above":     {dur(72*time.Hour + time.Second), outcome{err: "finalization.challenge_period"}},
		},
		types.StatusStale: {
			"no time":   {nil, outcome{}},
			"below min": {dur(6*time.Hour - time.Second), outcome{err: "extensions.challenge.min"}},
			"at limit":  {dur(72 * time.Hour), outcome{}},
			"above":     {dur(72*time.Hour + time.Second), outcome{err: "finalization.challenge_period"}},
		},
	}
	for status, byTime := range cases {
		for name, c := range byTime {
			for _, close := range []bool{false, true} {
				kind := map[bool]string{false: "reject", true: "close"}[close]
				t.Run(status.ShortName()+" "+kind+" "+name, func(t *testing.T) {
					cf := newChallengeFixture(t)
					setFinalization(t, cf.Fixture, 72*time.Hour, 0)
					id, date := rulingAt(t, cf, status)
					before, burned := balances(cf.Fixture)
					d := distributionOf(t, cf.Fixture, "network", date)
					ch := challengeOf(t, cf.Fixture, id)
					ctx := cf.tx(t, now)
					err := ruleWith(cf, ctx, close, id, c.remaining)
					if c.want.err != "" {
						require.ErrorIs(t, err, types.ErrInvalidDuration)
						require.ErrorContains(t, err, c.want.err)
						require.Equal(t, before, cf.Bank.Balances, "no coin moves")
						require.Equal(t, burned, cf.Bank.Burned)
						require.Equal(t, d, distributionOf(t, cf.Fixture, "network", date))
						require.Equal(t, ch, challengeOf(t, cf.Fixture, id))
						require.Empty(t, ctx.EventManager().Events())
						return
					}
					require.NoError(t, err)
					after := distributionOf(t, cf.Fixture, "network", date)
					extended := eventsOf(ctx, types.EventTypeChallengePeriodExtended)
					if c.want.moved == 0 {
						require.Equal(t, d.ChallengePeriodEndTime, after.ChallengePeriodEndTime, "nothing moves")
						require.Empty(t, extended)
						return
					}
					end := at(t, now).Add(c.want.moved)
					requireTime(t, end, after.ChallengePeriodEndTime)
					require.Len(t, extended, 1)
					cause := map[bool]string{false: types.CauseRejection, true: types.CauseClose}[close]
					requireAttrs(t, extended[0], [][2]string{
						{types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, date}, {types.AttributeKeyRound, "1"},
						{types.AttributeKeyCause, cause}, {types.AttributeKeyChallengeID, attr(t, extended[0], types.AttributeKeyChallengeID)},
						{types.AttributeKeySigner, cf.reviewer}, {types.AttributeKeyChallengePeriodEnd, end.Format(time.RFC3339Nano)},
					})
					require.Equal(t, strconv.FormatUint(id, 10), attr(t, extended[0], types.AttributeKeyChallengeID))
				})
			}
		}
	}
}

// On a chain whose finalization.challenge_period (0 here) is shorter than
// extensions.challenge.min (6 hours), as a local test chain may set, a
// rejection or a close that gives no time works on a VOTING, an APPROVED
// and a STALE date.
func TestRulingWithNoTimeOnShortChallengePeriod(t *testing.T) {
	for _, status := range []types.DistributionStatus{types.StatusVoting, types.StatusApproved, types.StatusStale} {
		for _, close := range []bool{false, true} {
			cf := newChallengeFixture(t)
			p, err := cf.Keeper.GetParams(cf.Ctx)
			require.NoError(t, err)
			require.Zero(t, p.Finalization.ChallengePeriod)
			require.Greater(t, cf.Config.Extensions.Challenge.Min, p.Finalization.ChallengePeriod)
			id, _ := rulingAt(t, cf, status)
			require.NoError(t, ruleWith(cf, cf.tx(t, "2026-11-10T00:30:00Z"), close, id, nil), "%s close=%t", status.ShortName(), close)
			require.True(t, types.IsResolved(challengeOf(t, cf.Fixture, id).Status))
		}
	}
}

// A rejection and a close that move no time still succeed: with more than
// the time asked for already left, nothing moves and nothing is emitted
// but the ruling's own event.
func TestRulingSucceedsWhenNoTimeMoves(t *testing.T) {
	for _, close := range []bool{false, true} {
		cf := newChallengeFixture(t)
		id, date := rulingAt(t, cf, types.StatusApproved)
		d := distributionOf(t, cf.Fixture, "network", date)
		d.ChallengePeriodEndTime = types.TimeRef(at(t, "2026-11-12T00:00:00Z"))
		setDistribution(t, cf.Fixture, d)
		ctx := cf.tx(t, "2026-11-10T00:30:00Z")
		require.NoError(t, ruleWith(cf, ctx, close, id, dur(24*time.Hour)))
		requireTime(t, at(t, "2026-11-12T00:00:00Z"), distributionOf(t, cf.Fixture, "network", date).ChallengePeriodEndTime)
		require.Empty(t, eventsOf(ctx, types.EventTypeChallengePeriodExtended))
	}
}

// challenge_closed has the challenge's id, distribution and round, the
// signer, returned_amount and the ruling's resolution_summary and
// resolution_uri, and no other field; a close that moves the
// end also emits challenge_period_extended with cause close, after it.
func TestChallengeClosedEventFields(t *testing.T) {
	cf := newChallengeFixture(t)
	id, date := rulingAt(t, cf, types.StatusApproved)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	_, err := cf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: cf.reviewer, ChallengeId: id, MinChallengePeriodRemaining: dur(24 * time.Hour),
		ResolutionSummary: "a duplicate", ResolutionUri: "ipfs://" + cidV0})
	require.NoError(t, err)
	closed := eventsOf(ctx, types.EventTypeChallengeClosed)
	require.Len(t, closed, 1)
	idText := attr(t, closed[0], types.AttributeKeyChallengeID)
	requireAttrs(t, closed[0], [][2]string{
		{types.AttributeKeyChallengeID, idText}, {types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, date},
		{types.AttributeKeyRound, "1"}, {types.AttributeKeySigner, cf.reviewer}, {types.AttributeKeyReturnedAmount, "1000stake"},
		{types.AttributeKeyResolutionSummary, "a duplicate"}, {types.AttributeKeyResolutionURI, "ipfs://" + cidV0},
	})
	extended := eventsOf(ctx, types.EventTypeChallengePeriodExtended)
	require.Len(t, extended, 1)
	requireAttrs(t, extended[0], [][2]string{
		{types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, date}, {types.AttributeKeyRound, "1"},
		{types.AttributeKeyCause, types.CauseClose}, {types.AttributeKeyChallengeID, idText}, {types.AttributeKeySigner, cf.reviewer},
		{types.AttributeKeyChallengePeriodEnd, "2026-11-11T00:30:00Z"},
	})
	requireEventOrder(t, ctx, types.EventTypeChallengeClosed, types.EventTypeChallengePeriodExtended)
	require.Empty(t, eventsOf(ctx, types.EventTypeChallengeRejected))
	require.Empty(t, eventsOf(ctx, types.EventTypeChallengeUpheld))
	requireNoRetiredEvents(t, ctx)
}

// challenge_rejected gives slash_destination as the destination's name
// alone and slash_recipient beside it: the recipient's address only when
// something was slashed to SLASH_DESTINATION_RECIPIENT. When nothing was
// slashed both are empty, whatever the destination. It has no other field.
func TestChallengeRejectedSlashFields(t *testing.T) {
	recipient := sample.AccAddress()
	destinations := map[string]types.Slashing{
		"burn":           {Destination: types.SlashDestination_SLASH_DESTINATION_BURN},
		"community pool": {Destination: types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL},
		"recipient":      {Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: recipient},
	}
	for name, s := range destinations {
		for _, fraction := range []string{"0.25", "0"} {
			t.Run(name+" "+fraction, func(t *testing.T) {
				cf := newChallengeFixture(t)
				p, err := cf.Keeper.GetParams(cf.Ctx)
				require.NoError(t, err)
				p.Challenges.Slashing = s
				_, err = cf.ms.UpdateParams(cf.Ctx, &types.MsgUpdateParams{Authority: cf.Authority, Params: p})
				require.NoError(t, err)
				id, date := rulingAt(t, cf, types.StatusVoting)
				ctx := cf.tx(t, "2026-11-10T00:30:00Z")
				require.NoError(t, cf.reject(ctx, id, fraction, nil))
				ev := eventsOf(ctx, types.EventTypeChallengeRejected)
				require.Len(t, ev, 1)
				slashed, returned, destination, to := "0stake", "1000stake", "", ""
				if fraction != "0" {
					slashed, returned, destination = "250stake", "750stake", s.Destination.String()
					if s.Destination == types.SlashDestination_SLASH_DESTINATION_RECIPIENT {
						to = recipient
					}
				}
				requireAttrs(t, ev[0], [][2]string{
					{types.AttributeKeyChallengeID, attr(t, ev[0], types.AttributeKeyChallengeID)}, {types.AttributeKeyDistributionType, "network"},
					{types.AttributeKeyDate, date}, {types.AttributeKeyRound, "1"}, {types.AttributeKeySigner, cf.reviewer},
					{types.AttributeKeySlashedAmount, slashed}, {types.AttributeKeySlashDestination, destination},
					{types.AttributeKeySlashRecipient, to}, {types.AttributeKeyReturnedAmount, returned},
					{types.AttributeKeyResolutionSummary, "the tree is correct"}, {types.AttributeKeyResolutionURI, ""},
				})
				require.NotContains(t, attr(t, ev[0], types.AttributeKeySlashDestination), ":", "the name alone")
				requireNoRetiredEvents(t, ctx)
			})
		}
	}
}

// A genesis file that still gives a distribution's
// min_challenge_period_end_time fails to import: the field is gone, and
// genesis takes the new names only. One without it imports.
func TestGenesisWithMinChallengePeriodEndRefused(t *testing.T) {
	cf := newChallengeFixture(t)
	gs, err := cf.Keeper.ExportGenesis(cf.Ctx)
	require.NoError(t, err)
	bz, err := cf.Cdc.MarshalJSON(gs)
	require.NoError(t, err)
	require.NotContains(t, string(bz), "min_challenge_period_end_time")
	old := strings.Replace(string(bz), `"challenge_period_end_time":`, `"min_challenge_period_end_time":"2026-11-12T00:00:00Z","challenge_period_end_time":`, 1)
	require.NotEqual(t, string(bz), old)
	var out types.GenesisState
	require.ErrorContains(t, cf.Cdc.UnmarshalJSON([]byte(old), &out), "min_challenge_period_end_time")
	var back types.GenesisState
	require.NoError(t, cf.Cdc.UnmarshalJSON(bz, &back))
	again, err := cf.Cdc.MarshalJSON(&back)
	require.NoError(t, err)
	require.JSONEq(t, string(bz), string(again))
}

// extensions.challenge.min is from 0 to 24 hours, so it is never more than
// the shortest challenge period a network sets; extensions.challenge.max
// keeps its range.
func TestExtensionsChallengeMinRange(t *testing.T) {
	c := keepertest.TestConfig()
	for _, ok := range []time.Duration{0, 6 * time.Hour, 24 * time.Hour} {
		c.Extensions.Challenge.Min = ok
		require.NoError(t, c.Validate(), ok)
	}
	// Config durations are whole minutes, checked before the range, so the
	// first value the range itself refuses is 24 hours and 1 minute; the
	// error names the range, not the whole-minutes rule.
	c.Extensions.Challenge.Min = 24*time.Hour + time.Minute
	err := c.Validate()
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, "extensions.challenge.min 24h1m0s outside 0s-24h0m0s")
	// Anything between 24 hours and the next minute fails the whole-minutes
	// rule.
	c.Extensions.Challenge.Min = 24*time.Hour + time.Nanosecond
	err = c.Validate()
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, "extensions.challenge.min 24h0m0.000000001s is not a whole number of minutes")
}
