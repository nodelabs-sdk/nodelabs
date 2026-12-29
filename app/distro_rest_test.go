package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/log"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/server/api"
	sdk "github.com/cosmos/cosmos-sdk/types"

	distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// restGateway is the distro query service behind the gRPC gateway the
// node's REST server runs (server/api, with its JSON marshaler), each
// request answered from f's state.
func restGateway(t *testing.T, f *appFixture) http.Handler {
	t.Helper()
	srv := api.New(client.Context{}.WithInterfaceRegistry(f.app.InterfaceRegistry()), log.NewNopLogger(), nil)
	require.NoError(t, distrotypes.RegisterQueryHandlerServer(context.Background(), srv.GRPCGatewayRouter,
		distrokeeper.NewQuerier(f.app.DistroKeeper)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), sdk.SdkContextKey, f.uncachedCtx())
		srv.GRPCGatewayRouter.ServeHTTP(w, r.WithContext(ctx))
	})
}

// get sends a GET for path and returns the status and the JSON body.
func get(t *testing.T, h http.Handler, path string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	return rec.Code, body
}

// The queries over REST, as the gateway really emits them: dates are
// YYYY-MM-DD text in paths, parameters and responses; a pause of every
// date has a null from_date and an action a null scope_type; status may be
// repeated, by name; a malformed date fails with ErrInvalidDate, and a
// status that is not a real one with ErrInvalidRequest.
func TestDistroQueriesOverREST(t *testing.T) {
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
	pausedAt := time.Date(2026, 1, 9, 8, 0, 0, 0, time.UTC)
	require.NoError(t, k.DistributionTypes.Set(ctx, "network", distrotypes.DistributionType{Id: "network", LastFinalizedDay: day("2026-01-09"),
		Pause: &distrotypes.DistributionTypePause{FromDay: 0, UpdatedHeight: 7, UpdatedTime: pausedAt, UpdatedBy: f.operator.addr.String(), Reason: "every date"}}))
	require.NoError(t, k.DistributionTypes.Set(ctx, "staking", distrotypes.DistributionType{Id: "staking", LastFinalizedDay: day("2026-01-09")}))
	for _, d := range []distrotypes.Distribution{
		{DistributionType: "network", Day: day("2026-01-10"), Status: distrotypes.StatusVoting, Round: 1},
		{DistributionType: "network", Day: day("2026-01-11"), Status: distrotypes.StatusWaiting},
		{DistributionType: "staking", Day: day("2026-01-10"), Status: distrotypes.StatusApproved, Round: 1, Root: []byte{1, 2, 3}},
	} {
		require.NoError(t, k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d))
	}
	require.NoError(t, k.Snapshots.Set(ctx, day("2026-01-10"), distrotypes.Snapshot{Day: day("2026-01-10"), Height: 40}))
	for id, st := range map[uint64]distrotypes.ChallengeStatus{1: distrotypes.ChallengeOpen, 2: distrotypes.ChallengeUnderReview, 3: distrotypes.ChallengeRejected} {
		require.NoError(t, k.Challenges.Set(ctx, id, distrotypes.Challenge{Id: id, DistributionType: "network", Day: day("2026-01-10"), Round: 1,
			Challenger: f.operator.addr.String(), Status: st, FiledHeight: 9, FiledTime: pausedAt}))
		require.NoError(t, k.ChallengesByDistribution.Set(ctx, collections.Join3("network", day("2026-01-10"), id)))
	}
	h := restGateway(t, f)

	// A pause of every date: from_date is null, not 1970-01-01.
	code, body := get(t, h, "/nodelabs/distro/distribution_types/network")
	require.Equal(t, http.StatusOK, code, body)
	typ := body["distribution_type"].(map[string]any)
	require.Equal(t, "2026-01-09", typ["last_finalized_date"])
	pause := typ["pause"].(map[string]any)
	require.Contains(t, pause, "from_date")
	require.Nil(t, pause["from_date"])
	require.Equal(t, "every date", pause["reason"])
	code, body = get(t, h, "/nodelabs/distro/distribution_types/staking")
	require.Equal(t, http.StatusOK, code, body)
	require.Nil(t, body["distribution_type"].(map[string]any)["pause"], "null when not paused")

	// Every action has a null scope_type.
	code, body = get(t, h, "/nodelabs/distro/actions")
	require.Equal(t, http.StatusOK, code, body)
	actions := body["actions"].([]any)
	require.NotEmpty(t, actions)
	for _, a := range actions {
		require.Contains(t, a, "scope_type")
		require.Nil(t, a.(map[string]any)["scope_type"])
	}

	// A date as text in a path and in the response.
	code, body = get(t, h, "/nodelabs/distro/distributions/network/2026-01-10")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, "2026-01-10", body["distribution"].(map[string]any)["date"])
	require.Equal(t, true, body["distribution"].(map[string]any)["paused"])
	require.Nil(t, body["distribution"].(map[string]any)["root"], "no root yet")
	require.Nil(t, body["distribution"].(map[string]any)["finalized_time"], "not finalized")

	// A date not yet approved has no rewards and null bits.
	code, body = get(t, h, "/nodelabs/distro/distributions/network/2026-01-10/claimed_rewards")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, "DISTRIBUTION_STATUS_VOTING", body["status"])
	require.Equal(t, "0", body["reward_count"])
	require.Contains(t, body, "bits")
	require.Nil(t, body["bits"])

	// A round above the current one is not found (404).
	code, _ = get(t, h, "/nodelabs/distro/distributions/network/2026-01-10/rounds/2")
	require.Equal(t, http.StatusNotFound, code)

	code, body = get(t, h, "/nodelabs/distro/snapshots/2026-01-10")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, map[string]any{"date": "2026-01-10", "height": "40"}, body["snapshot"])

	// Repeated status, by name, and dates as parameters.
	dates := func(body map[string]any, field string) []string {
		var out []string
		for _, e := range body[field].([]any) {
			m := e.(map[string]any)
			out = append(out, m["distribution_type"].(string)+" "+m["date"].(string))
		}
		return out
	}
	code, body = get(t, h, "/nodelabs/distro/distributions?status=DISTRIBUTION_STATUS_VOTING&status=DISTRIBUTION_STATUS_APPROVED")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, []string{"network 2026-01-10", "staking 2026-01-10"}, dates(body, "distributions"))
	code, body = get(t, h, "/nodelabs/distro/distributions?status=DISTRIBUTION_STATUS_WAITING")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, []string{"network 2026-01-11"}, dates(body, "distributions"))
	code, body = get(t, h, "/nodelabs/distro/distributions?from_date=2026-01-11&to_date=2026-01-11")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, []string{"network 2026-01-11"}, dates(body, "distributions"))
	code, body = get(t, h, "/nodelabs/distro/unfinalized_distributions")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, []string{"network 2026-01-10", "network 2026-01-11", "staking 2026-01-10"}, dates(body, "distributions"))

	challengeIDs := func(path string) []string {
		t.Helper()
		code, body := get(t, h, path)
		require.Equal(t, http.StatusOK, code, body)
		var out []string
		for _, c := range body["challenges"].([]any) {
			m := c.(map[string]any)
			require.Equal(t, "2026-01-10", m["date"])
			out = append(out, m["id"].(string))
		}
		return out
	}
	require.Equal(t, []string{"1", "2", "3"}, challengeIDs("/nodelabs/distro/distributions/network/2026-01-10/challenges"))
	require.Equal(t, []string{"2"}, challengeIDs("/nodelabs/distro/distributions/network/2026-01-10/challenges?status=CHALLENGE_STATUS_UNDER_REVIEW"))
	require.Equal(t, []string{"1", "3"}, challengeIDs(
		"/nodelabs/distro/distributions/network/2026-01-10/challenges?status=CHALLENGE_STATUS_OPEN&status=CHALLENGE_STATUS_REJECTED"))

	// Failures: a malformed date, a status that is not a real one, and the
	// vote allowance of a node that is not a voting agent, at its path.
	for path, want := range map[string]string{
		"/nodelabs/distro/distributions/network/2026-13-01":                                                "invalid date",
		"/nodelabs/distro/snapshots/2026-1-10":                                                             "invalid date",
		"/nodelabs/distro/distributions?from_date=10/01/2026":                                              "invalid date",
		"/nodelabs/distro/allocations/20260110":                                                            "invalid date",
		"/nodelabs/distro/distributions?status=DISTRIBUTION_STATUS_UNSPECIFIED":                            "invalid request",
		"/nodelabs/distro/distributions/network/2026-01-10/challenges?status=CHALLENGE_STATUS_UNSPECIFIED": "invalid request",
		"/nodelabs/distro/distributions/network/2026-01-10/vote_allowance/" + f.key.addr.String():          "voting agent not found",
	} {
		code, body := get(t, h, path)
		require.NotEqual(t, http.StatusOK, code, path)
		require.Contains(t, body["message"], want, path)
	}
}
