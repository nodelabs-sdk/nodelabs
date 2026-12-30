package app

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/log"

	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/baseapp"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The node reads its distro query options from app.toml: not set, they are
// the defaults; set, the keeper has them; a largest page below 100, or the
// audit query's old option still on, stops the node with the reason, and the
// old option off is ignored.
func TestDistroQueryOptionsFromAppOptions(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	useDistroStartDate(t, testDistroStartDate)
	build := func(opts simtestutil.AppOptionsMap) *NodelabsApp {
		opts["home"] = t.TempDir()
		return NewApp(log.NewNopLogger(), dbm.NewMemDB(), nil, true, opts, baseapp.SetChainID(testChainID))
	}
	require.Equal(t, distrotypes.DefaultQueryOptions(), build(simtestutil.AppOptionsMap{}).DistroKeeper.QueryOptions())
	got := build(simtestutil.AppOptionsMap{
		distrotypes.QueryOptionMaxPageSize:       int64(250),
		distrotypes.QueryOptionModuleAudit:       true,
		distrotypes.QueryOptionDistributionAudit: true,
		distrotypes.QueryOptionChallengeSupport:  "true",
		"distro.queries.audit":                   false,
	}).DistroKeeper.QueryOptions()
	require.Equal(t, distrotypes.QueryOptions{MaxPageSize: 250, ModuleAudit: true, DistributionAudit: true, ChallengeSupport: true}, got)
	require.PanicsWithValue(t,
		"distro: the node cannot start: distro.queries.max-page-size is 99 in app.toml, but it must be at least 100: every node answers pages of 100 entries, the page a request with no limit gets",
		func() { build(simtestutil.AppOptionsMap{distrotypes.QueryOptionMaxPageSize: int64(99)}) })
	// The audit query's option before it was renamed, still on.
	require.PanicsWithValue(t,
		"distro: the node cannot start: distro.queries.audit = true in app.toml is no longer read: it was renamed distro.queries.module-audit; set distro.queries.module-audit = true instead and remove distro.queries.audit",
		func() { build(simtestutil.AppOptionsMap{"distro.queries.audit": true}) })
}

// The ModuleAudit query through the node's ABCI query, as a client asks it: off
// by default; on, at the latest height and at an earlier one, each audited
// as it was; and with a query gas limit below what it needs, it fails with
// out of gas and no list.
func TestDistroAuditOverABCI(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	start := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	audit := func(c *distroChain, height int64) *abci.ResponseQuery {
		bz, err := (&distrotypes.QueryModuleAuditRequest{}).Marshal()
		require.NoError(t, err)
		out, err := c.app.Query(context.Background(), &abci.RequestQuery{Path: "/distro.v2.Query/ModuleAudit", Data: bz, Height: height})
		require.NoError(t, err)
		return out
	}
	c := newDistroChainWith(t, start, simtestutil.AppOptionsMap{distrotypes.QueryOptionModuleAudit: true})
	c.blockAt(t, start.Add(time.Hour))
	require.True(t, c.app.DistroKeeper.QueryOptions().ModuleAudit)

	// Off: the same node restarted without the option.
	require.NoError(t, c.app.DistroKeeper.SetQueryOptions(distrotypes.DefaultQueryOptions()))
	out := audit(c, c.height)
	// An ABCI query gives a handler's error by its gRPC code (baseapp's
	// gRPCErrorToSDKError), so the module's code is in the log only.
	require.NotZero(t, out.Code)
	require.Contains(t, out.Log, "query disabled on this node")
	require.Contains(t, out.Log, distrotypes.QueryOptionModuleAudit+" = true")
	require.Empty(t, out.Value)
	require.NoError(t, c.app.DistroKeeper.SetQueryOptions(distrotypes.QueryOptions{MaxPageSize: 1000, ModuleAudit: true}))
	clean := c.height
	// A supporter of a challenge that does not exist, written straight to
	// the store, and committed with the next block.
	ctx := c.app.NewUncachedContext(false, cmtproto.Header{ChainID: testChainID, Height: c.height, Time: c.time})
	supporter := newTestAccount().addr.String()
	require.NoError(t, c.app.DistroKeeper.ChallengeSupporters.Set(ctx, collections.Join(uint64(77), supporter),
		distrotypes.ChallengeSupporter{ChallengeId: 77, Address: supporter, SupportedHeight: 1, SupportedTime: start}))
	c.blockAt(t, start.Add(2*time.Hour))

	for height, want := range map[int64]uint64{clean: 0, c.height: 1} {
		out := audit(c, height)
		require.Zero(t, out.Code, out.Log)
		var res distrotypes.QueryModuleAuditResponse
		require.NoError(t, res.Unmarshal(out.Value))
		require.Equal(t, height, res.Height)
		require.Equal(t, want, res.ProblemCount, "height %d", height)
		require.Len(t, res.Problems, int(want))
	}

	// The node's query gas limit (app.toml query-gas-limit), set as the
	// node sets it when it starts.
	baseapp.SetQueryGasLimit(2_000)(c.app.BaseApp)
	out = audit(c, c.height)
	require.NotZero(t, out.Code)
	require.Contains(t, out.Log, "query gas limit 2000 reached")
	require.Contains(t, out.Log, sdkerrors.ErrOutOfGas.Error())
	require.Empty(t, out.Value, "no list")
}

// The new queries over REST, through the gateway: off by default, with the
// option named; on, each path answers in its JSON form; a page above the
// largest fails with ErrPageTooLarge.
func TestDistroNodeQueriesOverREST(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newAppFixture(t)
	k := f.app.DistroKeeper
	ctx := f.uncachedCtx()
	day, err := distrotypes.DayFromDate("2026-01-10")
	require.NoError(t, err)
	at := time.Date(2026, 1, 11, 1, 0, 0, 0, time.UTC)
	require.NoError(t, k.Distributions.Set(ctx, collections.Join("network", day),
		distrotypes.Distribution{DistributionType: "network", Day: day, Status: distrotypes.StatusVoting, Round: 1}))
	require.NoError(t, k.DistributionRounds.Set(ctx, collections.Join3("network", day, uint32(1)),
		distrotypes.DistributionRound{DistributionType: "network", Day: day, Round: 1, OpenedHeight: 5, OpenedTime: at}))
	require.NoError(t, k.Snapshots.Set(ctx, day, distrotypes.Snapshot{Day: day, Height: 40}))
	operator := f.operator.addr.String()
	root := make([]byte, 32)
	root[0] = 9
	require.NoError(t, k.Votes.Set(ctx, collections.Join4("network", day, uint32(1), operator),
		distrotypes.Vote{DistributionType: "network", Day: day, Round: 1, Operator: operator, Agent: f.key.addr.String(), Root: root, Height: 41, Time: at}))
	require.NoError(t, k.Challenges.Set(ctx, 1, distrotypes.Challenge{Id: 1, DistributionType: "network", Day: day, Round: 1,
		Challenger: operator, Status: distrotypes.ChallengeOpen, FiledHeight: 9, FiledTime: at}))
	require.NoError(t, k.ChallengesByDistribution.Set(ctx, collections.Join3("network", day, uint64(1))))
	require.NoError(t, k.ChallengeSupporters.Set(ctx, collections.Join(uint64(1), operator),
		distrotypes.ChallengeSupporter{ChallengeId: 1, Address: operator, SupportedHeight: 9, SupportedTime: at}))
	h := restGateway(t, f)

	paths := map[string]string{
		"/nodelabs/distro/distributions/network/2026-01-10/tally_preview": distrotypes.QueryOptionTallyPreview,
		"/nodelabs/distro/challenges/1/support":                           distrotypes.QueryOptionChallengeSupport,
		"/nodelabs/distro/audit":                                          distrotypes.QueryOptionModuleAudit,
		"/nodelabs/distro/distributions/network/2026-01-10/audit":         distrotypes.QueryOptionDistributionAudit,
	}
	for path, option := range paths {
		code, body := get(t, h, path)
		require.NotEqual(t, http.StatusOK, code, path)
		require.Contains(t, body["message"], "query disabled on this node", path)
		require.Contains(t, body["message"], option+" = true", path)
	}
	code, body := get(t, h, "/nodelabs/distro/snapshots?pagination.limit=1001")
	require.NotEqual(t, http.StatusOK, code)
	require.Contains(t, body["message"], "this node returns at most 1000 entries a page")
	require.Contains(t, body["message"], "page too large")

	// FinalizationPreview is always on; the date is VOTING, not APPROVED.
	code, body = get(t, h, "/nodelabs/distro/distributions/network/2026-01-10/finalization_preview")
	require.NotEqual(t, http.StatusOK, code)
	require.Contains(t, body["message"], "distribution not approved: network 2026-01-10 is VOTING")

	require.NoError(t, k.SetQueryOptions(distrotypes.QueryOptions{MaxPageSize: 2000, ModuleAudit: true, DistributionAudit: true, TallyPreview: true, ChallengeSupport: true}))
	code, body = get(t, h, "/nodelabs/distro/snapshots?pagination.limit=1001")
	require.Equal(t, http.StatusOK, code, body)

	// VoteSummary is always on.
	code, body = get(t, h, "/nodelabs/distro/distributions/network/2026-01-10/rounds/1/vote_summary")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, "2026-01-10", body["date"])
	roots := body["roots"].([]any)
	require.Len(t, roots, 1)
	r := roots[0].(map[string]any)
	require.EqualValues(t, 1, r["vote_count"])
	require.Equal(t, []any{operator}, r["operators"])
	require.NotEmpty(t, r["root"])

	code, body = get(t, h, "/nodelabs/distro/distributions/network/2026-01-10/tally_preview")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, "2026-01-10", body["date"])
	require.Equal(t, "network", body["distribution_type"])
	require.EqualValues(t, 1, body["round"])
	require.Contains(t, body, "voter_groups")
	require.Contains(t, body, "root_tallies")

	code, body = get(t, h, "/nodelabs/distro/challenges/1/support")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, "1", body["challenge_id"])
	require.Equal(t, "2026-01-10", body["date"])
	require.Contains(t, body, "supporter_count")
	require.Contains(t, body, "license_weight")

	code, body = get(t, h, "/nodelabs/distro/audit")
	require.Equal(t, http.StatusOK, code, body)
	require.Contains(t, body, "problem_count")
	require.IsType(t, []any{}, body["problems"])
	require.Equal(t, http.StatusOK, code)

	code, body = get(t, h, "/nodelabs/distro/distributions/network/2026-01-10/audit")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, "network", body["distribution_type"])
	require.Equal(t, "2026-01-10", body["date"])
	require.Contains(t, body, "problem_count")
	counts := body["record_counts"].(map[string]any)
	require.Equal(t, "1", counts["round_count"])
	require.Equal(t, "1", counts["vote_count"])
	require.Equal(t, "1", counts["challenge_count"])
	require.Equal(t, map[string]any{"votes": nil, "vote_counters": nil, "claim_chunks": nil}, body["pruning"])

	code, body = get(t, h, "/nodelabs/distro/challenges/2/support")
	require.NotEqual(t, http.StatusOK, code)
	require.Contains(t, body["message"], "challenge not found")
}
