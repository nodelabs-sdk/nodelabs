package keeper_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// logLine is one line the keeper wrote to the node's log, as the JSON
// logger the test fixture gives it writes it.
type logLine struct {
	Level            string `json:"level"`
	Message          string `json:"message"`
	Step             string `json:"step"`
	DistributionType string `json:"distribution_type"`
	Date             string `json:"date"`
	Round            uint32 `json:"round"`
	Record           string `json:"record"`
	Key              string `json:"key"`
	Fields           string `json:"fields"`
	Reasons          string `json:"reasons"`
	Detail           string `json:"detail"`
}

// logLines are the lines logged since f.Logs was last reset whose message
// is msg, in order.
func logLines(t *testing.T, f *keepertest.Fixture, msg string) []logLine {
	t.Helper()
	var out []logLine
	for _, line := range strings.Split(f.Logs.String(), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var l logLine
		require.NoError(t, json.Unmarshal([]byte(line), &l), line)
		if l.Message == msg {
			out = append(out, l)
		}
	}
	return out
}

// mismatchLogs are the lines written for a step skipped because of a stored
// record (keeper.LogRecordMismatch) since f.Logs was last reset.
func mismatchLogs(t *testing.T, f *keepertest.Fixture) []logLine {
	t.Helper()
	return logLines(t, f, keeper.LogRecordMismatch)
}

// blockedLogs are the lines written for a blocked distribution
// (keeper.LogDistributionBlocked) since f.Logs was last reset.
func blockedLogs(t *testing.T, f *keepertest.Fixture) []logLine {
	t.Helper()
	return logLines(t, f, keeper.LogDistributionBlocked)
}

// blockedLogsAt are blockedLogs of one step.
func blockedLogsAt(t *testing.T, f *keepertest.Fixture, step string) []logLine {
	t.Helper()
	var out []logLine
	for _, l := range blockedLogs(t, f) {
		if l.Step == step {
			out = append(out, l)
		}
	}
	return out
}

// requireMismatchLog checks that lines holds exactly one record mismatch
// line, at step, naming the distribution typ and date and the record, and
// that it is an error.
func requireMismatchLog(t *testing.T, lines []logLine, step, typ, date, record, fields string) logLine {
	t.Helper()
	require.Len(t, lines, 1, "%+v", lines)
	l := lines[0]
	require.Equal(t, "error", l.Level)
	require.Equal(t, step, l.Step)
	require.Equal(t, typ, l.DistributionType)
	require.Equal(t, date, l.Date)
	require.Equal(t, record, l.Record)
	require.Equal(t, fields, l.Fields)
	require.NotEmpty(t, l.Key)
	return l
}

// blockedDetails are the details of the blocked lines at step for the
// network distribution of date since f.Logs was last reset.
func blockedDetails(t *testing.T, f *keepertest.Fixture, step, date string) []string {
	t.Helper()
	var out []string
	for _, l := range blockedLogsAt(t, f, step) {
		if l.DistributionType == "network" && l.Date == date {
			out = append(out, l.Detail)
		}
	}
	return out
}

// removedEvents are the event types the module no longer emits: a skipped
// step and claim chunks kept are written to the node's log instead.
var removedEvents = []string{"record_mismatch", "claim_chunks_kept"}

// upgradeEvents are the events the module emitted for what a software
// upgrade or genesis set, and no longer emits (D-79): the records are read
// after it instead.
var upgradeEvents = []string{"distribution_type_added", "distribution_type_start_moved", "snapshot_seeded", "snapshot_corrected"}

// requireNoUpgradeEvents checks that ctx holds none of upgradeEvents.
func requireNoUpgradeEvents(t *testing.T, ctx sdk.Context) {
	t.Helper()
	for _, e := range upgradeEvents {
		require.Empty(t, eventsOf(ctx, e), e)
	}
}

// A distribution's life with nothing wrong, from creation through voting,
// finalization, claims, closing and pruning, writes no line of either kind
// to the node's log.
func TestNothingBlockedNothingLogged(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	lc.setConfig(func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.Interval = true, 1 })
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	lc.run(t, at(t, "2026-11-22T11:00:00Z"), at(t, "2026-11-23T11:00:00Z"), time.Hour, nil)
	pr, err := lc.Keeper.DistributionPruning.Get(lc.Ctx, collections.Join("network", day(t, "2026-11-14")))
	require.NoError(t, err)
	require.NotNil(t, pr.ClaimChunks, "its claim chunks were pruned")
	require.Empty(t, blockedLogs(t, lc.Fixture))
	require.Empty(t, mismatchLogs(t, lc.Fixture))
}

// A closing that a check blocks writes one line to the node's log, at the
// claim that tried it, with the event's reasons and what explains each: the
// claimed total against the summary's, with the reward denom.
func TestClosingBlockedLogged(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
	editApprovedSummary(t, lc.Fixture, "network", "2026-11-14", func(s *types.DistributionSummary) { s.RewardTotal = math.NewInt(13) })
	mt, err := lc.Keeper.GetModuleTotals(lc.Ctx)
	require.NoError(t, err)
	mt.FinalizedTotal = mt.FinalizedTotal.AddRaw(1)
	require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, mt))
	lc.Logs.Reset()
	ctx := lc.tx(t, "2026-11-22T10:00:00Z")
	_, err = lc.ms.Claim(ctx, tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	blocked := eventsOf(ctx, types.EventTypeClosingBlocked)
	require.Len(t, blocked, 1)
	lines := blockedLogsAt(t, lc.Fixture, keeper.LogStepClosing)
	require.Len(t, lines, 1)
	l := lines[0]
	require.Equal(t, logLine{Level: "error", Message: keeper.LogDistributionBlocked, Step: keeper.LogStepClosing,
		DistributionType: "network", Date: "2026-11-14", Round: 1, Reasons: types.ClosingClaimedTotalMismatch,
		Detail: "claimed_reward_total is 12" + keepertest.TestRewardDenom + ", and its summary's reward_total is 13" + keepertest.TestRewardDenom,
	}, l)
	require.Equal(t, attr(t, blocked[0], types.AttributeKeyReasons), l.Reasons)
	require.Empty(t, mismatchLogs(t, lc.Fixture))
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
}

// TestLogTexts pins the log messages and step names to their text: the
// other tests compare with the constants, so only this test fails if a
// constant's text changes, and an operator's log search keeps working.
func TestLogTexts(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{keeper.LogDistributionBlocked, "distribution blocked"},
		{keeper.LogRecordMismatch, "record mismatch"},
		{keeper.LogStepCreation, "creation"},
		{keeper.LogStepOpening, "opening"},
		{keeper.LogStepTally, "tally"},
		{keeper.LogStepFinalization, "finalization"},
		{keeper.LogStepClosing, "closing"},
		{keeper.LogStepPruning, "pruning"},
	} {
		require.Equal(t, c.want, c.got)
	}
}

// The closing line's detail says what each failed check found: a claims
// record whose claimed_reward_count is not R gives the count and R, and a
// distribution with no record under its key, met by the block that closes
// the dates queued for closing, names the record as missing.
func TestClosingBlockedDetails(t *testing.T) {
	start := func(t *testing.T) (*liveChain, sdk.Context) {
		r := sample.AccAddress()
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
		ctx := lc.tx(t, "2026-11-22T10:00:00Z")
		_, err := plainClaim(lc, ctx, tr.claim(r, 0, 1, 2))
		require.NoError(t, err)
		require.Equal(t, []string{"network 2026-11-14"}, toClose(t, ctx, lc))
		lc.Ctx = ctx
		return lc, ctx
	}
	key := collections.Join("network", day(t, "2026-11-14"))

	t.Run("claimed_reward_count", func(t *testing.T) {
		lc, ctx := start(t)
		c := lc.claims(t, "2026-11-14")
		c.ClaimedRewardCount = 2
		require.NoError(t, lc.Keeper.DistributionClaims.Set(ctx, key, c))
		lc.Logs.Reset()
		require.NoError(t, lc.Keeper.EndBlock(ctx))
		lines := blockedLogsAt(t, lc.Fixture, keeper.LogStepClosing)
		require.Len(t, lines, 1)
		require.Equal(t, types.ClosingRecordMismatch, lines[0].Reasons)
		require.Equal(t, "distribution_claims network/2026-11-14: claimed_reward_count is 2, and it has 3 rewards", lines[0].Detail)
	})
	t.Run("distribution missing", func(t *testing.T) {
		lc, ctx := start(t)
		require.NoError(t, lc.Keeper.Distributions.Remove(ctx, key))
		lc.Logs.Reset()
		require.NoError(t, lc.Keeper.EndBlock(ctx))
		lines := blockedLogsAt(t, lc.Fixture, keeper.LogStepClosing)
		require.Len(t, lines, 1)
		require.Equal(t, "network", lines[0].DistributionType)
		require.Equal(t, "2026-11-14", lines[0].Date)
		require.Equal(t, "distribution network/2026-11-14: missing", lines[0].Detail)
	})
}
