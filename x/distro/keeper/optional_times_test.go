package keeper_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/gogoproto/proto"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// jsonTimes returns the named fields of msg's JSON form, as the REST
// gateway gives it (field names as in the proto file, unset fields
// included), under path: "null" for a time that is not set.
func jsonTimes(t *testing.T, msg proto.Message, path []string, fields ...string) map[string]string {
	t.Helper()
	bz, err := codec.ProtoMarshalJSON(msg, nil)
	require.NoError(t, err)
	var obj map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(bz, &obj))
	for _, p := range path {
		require.Contains(t, obj, p, string(bz))
		var next map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(obj[p], &next))
		obj = next
	}
	out := map[string]string{}
	for _, f := range fields {
		v, ok := obj[f]
		require.True(t, ok, "%s is in the JSON form: %s", f, bz)
		out[f] = string(v)
	}
	return out
}

// requireJSONTimes checks which of a JSON form's times are null and which
// are set.
func requireJSONTimes(t *testing.T, got map[string]string, set []string, name string) {
	t.Helper()
	isSet := map[string]bool{}
	for _, f := range set {
		isSet[f] = true
	}
	for f, v := range got {
		if isSet[f] {
			require.NotEqual(t, "null", v, "%s: %s is set", name, f)
			require.NotContains(t, v, "0001-01-01", "%s: %s", name, f)
		} else {
			require.Equal(t, "null", v, "%s: %s is null", name, f)
		}
	}
}

var distributionTimes = []string{"next_tally_time", "challenge_period_end_time", "finalized_time", "closed_time"}

// A time that is not set is stored as nothing and returned as null, over
// gRPC (a nil field) and REST (null), never as 0001-01-01: for a
// distribution in each status, a round before approval, approved and reset,
// and a challenge before review, under review and resolved. Genesis exports
// and imports them unset.
func TestUnsetTimesAreNull(t *testing.T) {
	lc := newLiveChain(t, "2026-12-01", 1)
	lc.run(t, at(t, "2026-12-01T23:00:02Z"), at(t, "2026-12-08T10:00:00Z"), time.Hour, nil)
	// Dec 1 FINALIZED, Dec 2–4 APPROVED, Dec 5–7 VOTING.
	ctx := lc.tx(t, "2026-12-08T10:00:00Z")
	open := lc.file(t, ctx, "2026-12-05")
	review := lc.file(t, ctx, "2026-12-05")
	_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: review})
	require.NoError(t, err)
	upheld := lc.file(t, ctx, "2026-12-06")
	lc.uphold(t, ctx, upheld)
	// Dec 6–7 on STALE; Dec 5 stays VOTING with two challenges.
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-12-05").Status)
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-12-06").Status)
	lc.roundTrip(t)

	// Dec 7 is reset to WAITING; it waits behind the stale Dec 6.
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-12-07").Status)
	require.NoError(t, lc.reset(ctx, "2026-12-07"))
	require.Equal(t, types.StatusWaiting, lc.dist(t, "2026-12-07").Status)

	q := queryServer(lc.Fixture)
	for date, c := range map[string]struct {
		status types.DistributionStatus
		set    []string
	}{
		"2026-12-01": {types.StatusFinalized, []string{"challenge_period_end_time", "finalized_time"}},
		"2026-12-02": {types.StatusApproved, []string{"challenge_period_end_time"}},
		"2026-12-05": {types.StatusVoting, []string{"next_tally_time"}},
		"2026-12-06": {types.StatusStale, nil},
		"2026-12-07": {types.StatusWaiting, nil},
	} {
		res, err := q.Distribution(lc.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: date})
		require.NoError(t, err)
		d := res.Distribution
		require.Equal(t, c.status, d.Status, date)
		requireJSONTimes(t, jsonTimes(t, res, []string{"distribution"}, distributionTimes...), c.set, date)
		got := map[string]*time.Time{
			"next_tally_time": d.NextTallyTime, "challenge_period_end_time": d.ChallengePeriodEndTime,
			"finalized_time": d.FinalizedTime, "closed_time": d.ClosedTime,
		}
		for _, f := range distributionTimes {
			_, want := got[f]
			require.True(t, want)
		}
		for f, v := range got {
			require.Equal(t, containsString(c.set, f), v != nil, "%s %s over gRPC", date, f)
		}
		list, err := q.Distributions(lc.Ctx, &types.QueryDistributionsRequest{DistributionType: "network", FromDate: date, ToDate: date})
		require.NoError(t, err)
		require.Len(t, list.Distributions, 1)
		requireJSONTimes(t, jsonTimes(t, &list.Distributions[0], nil, distributionTimes...), c.set, date+" in Distributions")
	}

	// A CLOSED date has both finalization times. Written by hand on a
	// copy of the store: the query reads the record as it is.
	cctx, _ := lc.Ctx.CacheContext()
	d := lc.dist(t, "2026-12-01")
	d.Status, d.ClosedHeight, d.ClosedTime = types.StatusClosed, d.FinalizedHeight, d.FinalizedTime
	require.NoError(t, lc.Keeper.Distributions.Set(cctx, collections.Join("network", d.Day), d))
	res, err := q.Distribution(cctx, &types.QueryDistributionRequest{DistributionType: "network", Date: "2026-12-01"})
	require.NoError(t, err)
	requireJSONTimes(t, jsonTimes(t, res, []string{"distribution"}, distributionTimes...),
		[]string{"challenge_period_end_time", "finalized_time", "closed_time"}, "CLOSED")

	// UnfinalizedDistributions gives the next tally only while VOTING.
	un, err := q.UnfinalizedDistributions(lc.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network"})
	require.NoError(t, err)
	for _, u := range un.Distributions {
		var set []string
		if u.Status == types.StatusVoting {
			set = append(set, "next_tally_time")
		}
		if u.Status == types.StatusApproved {
			set = append(set, "challenge_period_end_time")
		}
		requireJSONTimes(t, jsonTimes(t, &u, nil, "next_tally_time", "challenge_period_end_time"), set, "unfinalized "+u.Date)
	}

	// Rounds: before approval, approved, reset before approval (Dec 7, never
	// approved), and approved then reset (Dec 4, upheld and reset on a copy
	// of the store).
	rctx, _ := lc.Ctx.CacheContext()
	lc.uphold(t, rctx, lc.file(t, rctx, "2026-12-04"))
	require.NoError(t, lc.reset(rctx, "2026-12-04"))
	for date, set := range map[string][]string{
		"2026-12-05": nil,
		"2026-12-02": {"approved_time"},
		"2026-12-07": {"reset_time"},
		"2026-12-04": {"approved_time", "reset_time"},
	} {
		rr, err := q.DistributionRounds(rctx, &types.QueryDistributionRoundsRequest{DistributionType: "network", Date: date})
		require.NoError(t, err)
		require.Len(t, rr.DistributionRounds, 1)
		r := rr.DistributionRounds[0]
		requireJSONTimes(t, jsonTimes(t, &r, nil, "approved_time", "reset_time"), set, "round of "+date)
		require.Equal(t, containsString(set, "approved_time"), r.ApprovedTime != nil, date)
		require.Equal(t, containsString(set, "approved_time"), r.ApprovedHeight != 0, date)
		require.Equal(t, containsString(set, "approved_time"), len(r.ApprovedRoot) != 0, date)
		require.Equal(t, containsString(set, "reset_time"), r.ResetTime != nil, date)
		require.Equal(t, containsString(set, "reset_time"), r.ResetHeight != 0, date)
	}

	// Challenges: before review, under review, and resolved.
	for id, set := range map[uint64][]string{
		open:   nil,
		review: {"reviewed_time"},
		upheld: {"reviewed_time", "resolved_time"},
	} {
		res, err := q.Challenge(lc.Ctx, &types.QueryChallengeRequest{ChallengeId: id})
		require.NoError(t, err)
		requireJSONTimes(t, jsonTimes(t, res, []string{"challenge"}, "reviewed_time", "resolved_time"), set, "challenge")
		c := res.Challenge
		require.Equal(t, containsString(set, "reviewed_time"), c.ReviewedTime != nil)
		require.Equal(t, containsString(set, "resolved_time"), c.ResolvedTime != nil)
	}

	// Genesis exports the unset times as unset, and imports them so.
	gs := lc.roundTrip(t)
	for _, d := range gs.Distributions {
		require.NoError(t, d.ValidateTimes())
	}
	bz, err := codec.ProtoMarshalJSON(gs, nil)
	require.NoError(t, err)
	require.NotContains(t, string(bz), "0001-01-01", "no time is exported as the zero time")

	// One with a zero time fails.
	for name, set := range map[string]func(gs *types.GenesisState){
		"reviewed_time": func(gs *types.GenesisState) {
			for i := range gs.Challenges {
				if gs.Challenges[i].Id == open {
					gs.Challenges[i].ReviewedTime = &time.Time{}
				}
			}
		},
		"resolved_time": func(gs *types.GenesisState) {
			for i := range gs.Challenges {
				if gs.Challenges[i].Id == review {
					gs.Challenges[i].ResolvedTime = &time.Time{}
				}
			}
		},
		"next_tally_time": func(gs *types.GenesisState) {
			for i := range gs.Distributions {
				if gs.Distributions[i].Status == types.StatusWaiting {
					gs.Distributions[i].NextTallyTime = &time.Time{}
				}
			}
		},
	} {
		bad := lc.roundTrip(t)
		set(bad)
		require.ErrorContains(t, bad.ValidateWithTypes(lc.Keeper.TypeDefinitions()), name+" is the zero time", name)
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// A time a date needs in its status that is missing is a mismatch between
// records: the block writes it to the node's log, naming the
// field, and leaves the date, without a panic. A VOTING date without a
// next tally is not tallied; an APPROVED one without a challenge period
// end is not finalized.
func TestMissingRequiredTimeIsAMismatch(t *testing.T) {
	lc := newLiveChain(t, "2026-12-01", 1)
	lc.run(t, at(t, "2026-12-01T23:00:02Z"), at(t, "2026-12-05T10:00:00Z"), time.Hour, nil)
	voting, approved := "", ""
	for _, date := range dates(t, "2026-12-01", "2026-12-04") {
		switch lc.dist(t, date).Status {
		case types.StatusVoting:
			if voting == "" {
				voting = date
			}
		case types.StatusApproved:
			if approved == "" {
				approved = date
			}
		}
	}
	require.NotEmpty(t, voting)
	require.NotEmpty(t, approved)

	d := lc.dist(t, voting)
	d.NextTallyTime = nil
	require.NoError(t, lc.Keeper.Distributions.Set(lc.Ctx, collections.Join("network", d.Day), d))
	a := lc.dist(t, approved)
	a.ChallengePeriodEndTime = nil
	require.NoError(t, lc.Keeper.Distributions.Set(lc.Ctx, collections.Join("network", a.Day), a))

	var ctx = lc.Ctx
	lc.Logs.Reset()
	require.NotPanics(t, func() { ctx = lc.blockAt(t, at(t, "2026-12-30T00:00:00Z")) })
	requireMismatchLog(t, mismatchLogs(t, lc.Fixture), keeper.LogStepTally, "network", voting, "distribution", "next_tally_time")
	// Finalizing reports its date with EventFinalizationBlocked, reason
	// record_mismatch, once.
	blocked := map[string]sdk.Event{}
	for _, e := range eventsOf(ctx, types.EventTypeFinalizationBlocked) {
		blocked[attr(t, e, types.AttributeKeyDate)] = e
	}
	require.Contains(t, blocked, approved)
	require.Equal(t, types.BlockedRecordMismatch, attr(t, blocked[approved], types.AttributeKeyReasons))
	requireBlockedKeys(t, blocked[approved])
	var detail []string
	for _, l := range blockedLogsAt(t, lc.Fixture, keeper.LogStepFinalization) {
		if l.Date == approved {
			detail = append(detail, l.Detail)
		}
	}
	require.Len(t, detail, 1)
	require.Contains(t, detail[0], "challenge_period_end_time", "the log line names the field")
	require.Equal(t, types.StatusVoting, lc.dist(t, voting).Status, "not tallied")
	require.Equal(t, types.StatusApproved, lc.dist(t, approved).Status, "not finalized")
}

// An APPROVED date without a challenge period end is a mismatch between
// records that is refused rather than repaired. An extension fails with
// ErrRecordMismatch, run as a transaction runs it (on a cached context
// written only on success), and leaves the date as it was. A rejection and
// a close of a challenge under review on it fail the same way before the
// bond is settled: no coin moves, even in the in-memory test bank, which a
// failed transaction does not reach, and the records are unchanged. An
// uphold, which applies no least time, still succeeds.
func TestApprovedWithoutChallengeEndRefusesExtensionAndRuling(t *testing.T) {
	lc := newLiveChain(t, "2026-12-01", 1)
	lc.run(t, at(t, "2026-12-01T23:00:02Z"), at(t, "2026-12-08T10:00:00Z"), time.Hour, nil)
	ctx := lc.tx(t, "2026-12-08T10:00:00Z")
	date := "2026-12-04"
	require.Equal(t, types.StatusApproved, lc.dist(t, date).Status)
	id := lc.file(t, ctx, date)
	_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: id})
	require.NoError(t, err)

	d := lc.dist(t, date)
	require.Equal(t, types.StatusApproved, d.Status)
	require.NotNil(t, d.ChallengePeriodEndTime)
	d.ChallengePeriodEndTime = nil
	require.NoError(t, lc.Keeper.Distributions.Set(ctx, collections.Join("network", d.Day), d))
	before := lc.dist(t, date)
	challenge := challengeOf(t, lc.Fixture, id)
	require.Equal(t, types.ChallengeUnderReview, challenge.Status)
	require.False(t, challenge.Bond.IsZero())

	// The extension.
	txCtx, write := ctx.CacheContext()
	_, err = lc.ms.ExtendChallengePeriod(txCtx, &types.MsgExtendChallengePeriod{Signer: lc.owner, DistributionType: "network",
		Date: date, MinChallengePeriodRemaining: 30 * types.Day})
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.ErrorContains(t, err, "APPROVED with no challenge_period_end_time")
	if err == nil {
		write()
	}
	require.Equal(t, before, lc.dist(t, date))

	// The rejection and the close, each as a transaction.
	module := keepertest.ModuleAddress(types.BondAccountName).String()
	for name, rule := range map[string]func(ctx sdk.Context) error{
		"reject": func(ctx sdk.Context) error { return lcReject(lc, ctx, id) },
		"close": func(ctx sdk.Context) error {
			_, err := lc.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: lc.owner, ChallengeId: id,
				ResolutionSummary: "withdrawn"})
			return err
		},
	} {
		challengerBalance, moduleBalance := lc.Bank.Balances[lc.challenger], lc.Bank.Balances[module]
		sends := lc.Bank.Sends
		txCtx, write := ctx.CacheContext()
		err := rule(txCtx)
		require.ErrorIs(t, err, types.ErrRecordMismatch, name)
		require.ErrorContains(t, err, "APPROVED with no challenge_period_end_time", name)
		require.Equal(t, challengerBalance, lc.Bank.Balances[lc.challenger], "%s moves no coin", name)
		require.Equal(t, moduleBalance, lc.Bank.Balances[module], "%s moves no coin", name)
		require.Equal(t, sends, lc.Bank.Sends, name)
		if err == nil {
			write()
		}
		require.Equal(t, before, lc.dist(t, date), name)
		require.Equal(t, challenge, challengeOf(t, lc.Fixture, id), name)
		requireBondsHeld(t, lc.Fixture)
	}

	// An uphold applies no least time: it succeeds and the date goes STALE.
	_, err = lc.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: lc.owner, ChallengeId: id, ResolutionSummary: "the fault is confirmed"})
	require.NoError(t, err)
	require.Equal(t, types.ChallengeUpheld, challengeOf(t, lc.Fixture, id).Status)
	require.Equal(t, types.StatusStale, lc.dist(t, date).Status)
	requireBondsHeld(t, lc.Fixture)
}
