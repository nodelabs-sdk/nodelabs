package app

import (
	"encoding/base64"
	"maps"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The record queries over REST, on state written by hand: the rounds list
// with an approved round that was reset, one reset before approval and a
// current one; DistributionRound for the current round, an earlier one, one
// that has not opened and round 0; a round's votes, one operator's vote,
// its candidate roots and root tallies, each item with every field of its
// stored record; ClaimedRewards for a date approved, finalized with no
// claims, finalized with claims in some chunks and a reward count that is
// not a multiple of 8, closed with its chunks kept and closed with its
// chunks pruned; and the algorithms, both queries and a number the code
// does not define.
func TestDistroRecordQueriesOverREST(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newAppFixture(t)
	k := f.app.DistroKeeper
	ctx := f.uncachedCtx()
	day := func(date string) uint32 {
		d, err := distrotypes.DayFromDate(date)
		require.NoError(t, err)
		return d
	}
	when := func(h int) time.Time { return time.Date(2026, 1, 16, h, 0, 0, 0, time.UTC) }
	word := func(b byte) []byte {
		w := make([]byte, 32)
		for i := range w {
			w[i] = b
		}
		return w
	}
	b64 := func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
	summary := func(r uint64) *distrotypes.DistributionSummary {
		return &distrotypes.DistributionSummary{RewardCount: r, RewardDenom: "atest", RewardTotal: math.NewIntFromUint64(r * 10),
			RewardTypeTotals: []distrotypes.RewardTypeTotal{{RewardType: "network.node.lite", Amount: math.NewIntFromUint64(r * 10)}},
			Algorithm:        1, SnapshotHeight: 40, SummaryLeafCount: 1, TreeFormat: 1}
	}
	require.NoError(t, k.DistributionTypes.Set(ctx, "network", distrotypes.DistributionType{Id: "network", LastFinalizedDay: day("2026-01-13")}))
	dist := func(date string, status distrotypes.DistributionStatus, round uint32, r uint64) {
		d := distrotypes.Distribution{DistributionType: "network", Day: day(date), Status: status, Round: round}
		if r > 0 {
			d.Root, d.SummaryRoot, d.RewardsRoot, d.Summary = word(1), word(2), word(3), summary(r)
		}
		require.NoError(t, k.Distributions.Set(ctx, collections.Join("network", d.Day), d))
	}
	claims := func(date string, n uint64) {
		require.NoError(t, k.DistributionClaims.Set(ctx, collections.Join("network", day(date)), distrotypes.DistributionClaims{
			DistributionType: "network", Day: day(date), ClaimedRewardCount: n, ClaimedRewardTotal: math.NewIntFromUint64(n * 10)}))
	}
	// setBits sets the given rewards' bits in date's chunks.
	setBits := func(date string, idx ...uint64) {
		chunks := map[uint64][]byte{}
		for _, i := range idx {
			c, b, mask := distrotypes.ChunkOf(i)
			if chunks[c] == nil {
				chunks[c] = make([]byte, distrotypes.ChunkBytes)
			}
			chunks[c][b] |= mask
		}
		for c, bits := range chunks {
			require.NoError(t, k.ClaimChunks.Set(ctx, collections.Join3("network", day(date), c),
				distrotypes.ClaimChunk{DistributionType: "network", Day: day(date), Chunk: c, Bits: bits}))
		}
	}
	// wantBits is the bits ClaimedRewards gives for r rewards with idx set.
	wantBits := func(r uint64, idx ...uint64) string {
		out := make([]byte, (r+7)/8)
		for _, i := range idx {
			c, b, mask := distrotypes.ChunkOf(i)
			out[int(c)*distrotypes.ChunkBytes+b] |= mask
		}
		return b64(out)
	}
	all := func(n uint64) []uint64 {
		out := make([]uint64, n)
		for i := range out {
			out[i] = uint64(i)
		}
		return out
	}

	// Claims: Jan 10 CLOSED with its chunks pruned, Jan 11 CLOSED with its
	// chunks kept, Jan 12 FINALIZED with 300 rewards and claims in its
	// second chunk only, Jan 13 FINALIZED with no claims, Jan 14 APPROVED.
	dist("2026-01-10", distrotypes.StatusClosed, 1, 3)
	claims("2026-01-10", 3)
	require.NoError(t, k.DistributionPruning.Set(ctx, collections.Join("network", day("2026-01-10")), distrotypes.DistributionPruning{
		DistributionType: "network", Day: day("2026-01-10"), ClaimChunks: &distrotypes.PruningProgress{StartedHeight: 9, FinishedHeight: 9}}))
	dist("2026-01-11", distrotypes.StatusClosed, 1, 12)
	claims("2026-01-11", 12)
	setBits("2026-01-11", all(12)...)
	dist("2026-01-12", distrotypes.StatusFinalized, 1, 300)
	claims("2026-01-12", 2)
	setBits("2026-01-12", 257, 299)
	dist("2026-01-13", distrotypes.StatusFinalized, 1, 10)
	claims("2026-01-13", 0)
	dist("2026-01-14", distrotypes.StatusApproved, 1, 10)

	// Rounds: Jan 15 in round 2 after round 1 was approved and reset; Jan
	// 16 in round 2 after round 1 was reset before approval.
	dist("2026-01-15", distrotypes.StatusVoting, 2, 0)
	dist("2026-01-16", distrotypes.StatusVoting, 2, 0)
	approved, reset := when(2), when(3)
	rounds := map[string][]distrotypes.DistributionRound{
		"2026-01-15": {
			{DistributionType: "network", Day: day("2026-01-15"), Round: 1, OpenedHeight: 5, OpenedTime: when(1),
				ApprovedRoot: word(9), ApprovedHeight: 6, ApprovedTime: &approved, ResetHeight: 7, ResetTime: &reset},
			{DistributionType: "network", Day: day("2026-01-15"), Round: 2, OpenedHeight: 8, OpenedTime: when(4)},
		},
		"2026-01-16": {
			{DistributionType: "network", Day: day("2026-01-16"), Round: 1, OpenedHeight: 5, OpenedTime: when(1), ResetHeight: 7, ResetTime: &reset},
			{DistributionType: "network", Day: day("2026-01-16"), Round: 2, OpenedHeight: 8, OpenedTime: when(4)},
		},
	}
	for _, rs := range rounds {
		for _, r := range rs {
			require.NoError(t, k.DistributionRounds.Set(ctx, collections.Join3("network", r.Day, r.Round), r))
		}
	}
	// Round 2 of Jan 15: two votes, a candidate root and its root tally.
	operators := []string{sdk.AccAddress(word(0x21)[:20]).String(), sdk.AccAddress(word(0x22)[:20]).String()}
	agents := []string{sdk.AccAddress(word(0x31)[:20]).String(), sdk.AccAddress(word(0x32)[:20]).String()}
	for i, op := range operators {
		v := distrotypes.Vote{DistributionType: "network", Day: day("2026-01-15"), Operator: op, Agent: agents[i], Round: 2, Root: word(5),
			Implementation: distrotypes.Implementation{Id: "dist-app", Major: 1, Minor: 2, Patch: uint32(i)}, Height: int64(10 + i), Time: when(5 + i)}
		require.NoError(t, k.Votes.Set(ctx, collections.Join4("network", v.Day, v.Round, op), v))
	}
	cr := distrotypes.CandidateRoot{DistributionType: "network", Day: day("2026-01-15"), Round: 2, Root: word(5), SummaryRoot: word(6),
		RewardsRoot: word(7), Summary: *summary(4)}
	require.NoError(t, k.CandidateRoots.Set(ctx, collections.Join4("network", cr.Day, cr.Round, cr.Root), cr))
	rt := distrotypes.RootTally{DistributionType: "network", Day: day("2026-01-15"), Round: 2, Root: word(5), VoteCount: 2,
		LicenseWeight: math.LegacyNewDecWithPrec(15, 1), ValidatorWeight: math.NewInt(20), StakeholderWeight: math.NewInt(30),
		TrustedOperatorWeight: math.NewInt(1)}
	require.NoError(t, k.RootTallies.Set(ctx, collections.Join4("network", rt.Day, rt.Round, rt.Root), rt))
	// Round 1 of Jan 15, the earlier round: one vote, for the root it
	// approved, its candidate root and its root tally.
	early := distrotypes.Vote{DistributionType: "network", Day: day("2026-01-15"), Operator: operators[0], Agent: agents[0], Round: 1, Root: word(9),
		Implementation: distrotypes.Implementation{Id: "dist-app", Major: 1, Minor: 1, Patch: 0}, Height: 5, Time: when(1)}
	require.NoError(t, k.Votes.Set(ctx, collections.Join4("network", early.Day, early.Round, early.Operator), early))
	earlyRoot := distrotypes.CandidateRoot{DistributionType: "network", Day: day("2026-01-15"), Round: 1, Root: word(9), SummaryRoot: word(10),
		RewardsRoot: word(11), Summary: *summary(3)}
	require.NoError(t, k.CandidateRoots.Set(ctx, collections.Join4("network", earlyRoot.Day, earlyRoot.Round, earlyRoot.Root), earlyRoot))
	earlyTally := distrotypes.RootTally{DistributionType: "network", Day: day("2026-01-15"), Round: 1, Root: word(9), VoteCount: 1,
		LicenseWeight: math.LegacyNewDec(2), ValidatorWeight: math.NewInt(3), StakeholderWeight: math.NewInt(4),
		TrustedOperatorWeight: math.NewInt(1)}
	require.NoError(t, k.RootTallies.Set(ctx, collections.Join4("network", earlyTally.Day, earlyTally.Round, earlyTally.Root), earlyTally))
	h := restGateway(t, f)
	ok := func(path string) map[string]any {
		t.Helper()
		code, body := get(t, h, path)
		require.Equal(t, http.StatusOK, code, "%s: %v", path, body)
		return body
	}
	const base = "/nodelabs/distro/distributions/network/"

	// The rounds list: an approved round that was reset has its approval
	// and its reset; a round reset before approval has only its reset; the
	// current one has neither.
	roundJSON := func(r distrotypes.DistributionRound) map[string]any {
		m := map[string]any{"distribution_type": "network", "date": distrotypes.DateFromDay(r.Day), "round": float64(r.Round),
			"opened_height": strconv.FormatInt(r.OpenedHeight, 10), "opened_time": r.OpenedTime.Format(time.RFC3339),
			"approved_root": nil, "approved_height": "0", "approved_time": nil, "reset_height": "0", "reset_time": nil}
		if len(r.ApprovedRoot) > 0 {
			m["approved_root"], m["approved_height"], m["approved_time"] = b64(r.ApprovedRoot), strconv.FormatInt(r.ApprovedHeight, 10), r.ApprovedTime.Format(time.RFC3339)
		}
		if r.ResetTime != nil {
			m["reset_height"], m["reset_time"] = strconv.FormatInt(r.ResetHeight, 10), r.ResetTime.Format(time.RFC3339)
		}
		return m
	}
	for date, rs := range rounds {
		body := ok(base + date + "/rounds")
		list := body["distribution_rounds"].([]any)
		require.Len(t, list, 2, date)
		for i, r := range rs {
			require.Equal(t, roundJSON(r), list[i], "%s round %d", date, r.Round)
		}
	}
	// DistributionRound: the current round, an earlier one, one not opened
	// (404) and round 0 (invalid request).
	require.Equal(t, roundJSON(rounds["2026-01-15"][1]), ok(base + "2026-01-15/rounds/2")["distribution_round"])
	require.Equal(t, roundJSON(rounds["2026-01-15"][0]), ok(base + "2026-01-15/rounds/1")["distribution_round"])
	code, _ := get(t, h, base+"2026-01-15/rounds/3")
	require.Equal(t, http.StatusNotFound, code)
	// Round 0 is the SDK's ErrInvalidRequest (code 18), passed on as the
	// gateway passes on any registered error without a gRPC code.
	code, body := get(t, h, base+"2026-01-15/rounds/0")
	require.NotEqual(t, http.StatusOK, code, body)
	require.Contains(t, body["message"], "codespace sdk code 18: invalid request")

	// Votes, one operator's vote, candidate roots and root tallies of round
	// 2: every field of each stored record.
	voteJSON := func(i int) map[string]any {
		return map[string]any{"operator": operators[i], "agent": agents[i], "root": b64(word(5)),
			"implementation": map[string]any{"id": "dist-app", "major": 1.0, "minor": 2.0, "patch": float64(i)},
			"height":         strconv.Itoa(10 + i), "time": when(5 + i).Format(time.RFC3339)}
	}
	body = ok(base + "2026-01-15/rounds/2/votes")
	require.Equal(t, "2026-01-15", body["date"])
	require.Equal(t, 2.0, body["round"])
	votes := body["votes"].([]any)
	require.Len(t, votes, 2)
	got := map[string]any{}
	for _, v := range votes {
		got[v.(map[string]any)["operator"].(string)] = v
	}
	for i, op := range operators {
		require.Equal(t, voteJSON(i), got[op], op)
	}
	// One vote also names its type, date and round.
	body = ok(base + "2026-01-15/rounds/2/votes/" + operators[1])
	one := voteJSON(1)
	one["distribution_type"], one["date"], one["round"] = "network", "2026-01-15", 2.0
	require.Equal(t, one, body["vote"])
	summaryJSON := map[string]any{"reward_count": "4", "reward_denom": "atest", "reward_total": "40",
		"reward_type_totals": []any{map[string]any{"reward_type": "network.node.lite", "amount": "40"}},
		"algorithm":          1.0, "snapshot_height": "40", "summary_leaf_count": 1.0, "tree_format": 1.0}
	body = ok(base + "2026-01-15/rounds/2/candidate_roots")
	require.Equal(t, []any{map[string]any{"root": b64(word(5)), "summary_root": b64(word(6)), "rewards_root": b64(word(7)),
		"summary": summaryJSON}}, body["candidate_roots"])
	body = ok(base + "2026-01-15/rounds/2/root_tallies")
	require.Equal(t, []any{map[string]any{"root": b64(word(5)), "vote_count": 2.0, "license_weight": "1.500000000000000000",
		"validator_weight": "20", "stakeholder_weight": "30", "trusted_operator_weight": "1"}}, body["root_tallies"])

	// The same four queries of the earlier round 1: its own records, not
	// the current round's.
	body = ok(base + "2026-01-15/rounds/1/votes")
	require.Equal(t, 1.0, body["round"])
	earlyJSON := map[string]any{"operator": operators[0], "agent": agents[0], "root": b64(word(9)),
		"implementation": map[string]any{"id": "dist-app", "major": 1.0, "minor": 1.0, "patch": 0.0},
		"height":         "5", "time": when(1).Format(time.RFC3339)}
	require.Equal(t, []any{earlyJSON}, body["votes"])
	body = ok(base + "2026-01-15/rounds/1/votes/" + operators[0])
	earlyOne := maps.Clone(earlyJSON)
	earlyOne["distribution_type"], earlyOne["date"], earlyOne["round"] = "network", "2026-01-15", 1.0
	require.Equal(t, earlyOne, body["vote"])
	code, body = get(t, h, base+"2026-01-15/rounds/1/votes/"+operators[1])
	require.Equal(t, http.StatusNotFound, code, "no vote of this operator in round 1: %v", body)
	body = ok(base + "2026-01-15/rounds/1/candidate_roots")
	require.Equal(t, 1.0, body["round"])
	require.Equal(t, []any{map[string]any{"root": b64(word(9)), "summary_root": b64(word(10)), "rewards_root": b64(word(11)),
		"summary": map[string]any{"reward_count": "3", "reward_denom": "atest", "reward_total": "30",
			"reward_type_totals": []any{map[string]any{"reward_type": "network.node.lite", "amount": "30"}},
			"algorithm":          1.0, "snapshot_height": "40", "summary_leaf_count": 1.0, "tree_format": 1.0}}}, body["candidate_roots"])
	body = ok(base + "2026-01-15/rounds/1/root_tallies")
	require.Equal(t, 1.0, body["round"])
	require.Equal(t, []any{map[string]any{"root": b64(word(9)), "vote_count": 1.0, "license_weight": "2.000000000000000000",
		"validator_weight": "3", "stakeholder_weight": "4", "trusted_operator_weight": "1"}}, body["root_tallies"])

	// Each of the four for a round not opened (404) and round 0 (invalid
	// request), and for an open round with no votes: Jan 16's round 2 gives
	// empty lists, and no vote for an operator (404).
	for _, q := range []struct{ path, list string }{
		{"/votes", "votes"}, {"/votes/" + operators[0], ""}, {"/candidate_roots", "candidate_roots"}, {"/root_tallies", "root_tallies"},
	} {
		code, body = get(t, h, base+"2026-01-15/rounds/3"+q.path)
		require.Equal(t, http.StatusNotFound, code, "%s of a round not opened: %v", q.path, body)
		code, body = get(t, h, base+"2026-01-15/rounds/0"+q.path)
		require.NotEqual(t, http.StatusOK, code, "%s of round 0: %v", q.path, body)
		require.Contains(t, body["message"], "codespace sdk code 18: invalid request", q.path)
		if q.list == "" {
			code, body = get(t, h, base+"2026-01-16/rounds/2"+q.path)
			require.Equal(t, http.StatusNotFound, code, "%s in an open round with no votes: %v", q.path, body)
			continue
		}
		body = ok(base + "2026-01-16/rounds/2" + q.path)
		require.Equal(t, "2026-01-16", body["date"], q.path)
		require.Equal(t, 2.0, body["round"], q.path)
		require.Equal(t, []any{}, body[q.list], "%s in an open round with no votes", q.path)
	}

	// ClaimedRewards.
	for date, want := range map[string]map[string]any{
		"2026-01-14": {"status": "DISTRIBUTION_STATUS_APPROVED", "reward_count": "10", "claimed_reward_count": "0", "bits": wantBits(10)},
		"2026-01-13": {"status": "DISTRIBUTION_STATUS_FINALIZED", "reward_count": "10", "claimed_reward_count": "0", "bits": wantBits(10)},
		"2026-01-12": {"status": "DISTRIBUTION_STATUS_FINALIZED", "reward_count": "300", "claimed_reward_count": "2", "bits": wantBits(300, 257, 299)},
		"2026-01-11": {"status": "DISTRIBUTION_STATUS_CLOSED", "reward_count": "12", "claimed_reward_count": "12", "bits": wantBits(12, all(12)...)},
		"2026-01-10": {"status": "DISTRIBUTION_STATUS_CLOSED", "reward_count": "3", "claimed_reward_count": "3", "bits": nil},
	} {
		require.Equal(t, want, ok(base+date+"/claimed_rewards"), date)
	}

	// The algorithms: the list, each by its number, and a number the code
	// does not define.
	body = ok("/nodelabs/distro/algorithms")
	list := body["algorithms"].([]any)
	require.NotEmpty(t, list)
	for _, a := range list {
		n := a.(map[string]any)["number"]
		require.Equal(t, a, ok("/nodelabs/distro/algorithms/" + strconv.Itoa(int(n.(float64))))["algorithm"], n)
	}
	code, body = get(t, h, "/nodelabs/distro/algorithms/9999")
	require.Equal(t, http.StatusNotFound, code, body)
	require.Contains(t, body["message"], "algorithm not found")
}
