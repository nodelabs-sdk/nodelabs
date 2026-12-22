package keeper_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"cosmossdk.io/math"
	"github.com/hashicorp/go-metrics"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// useMetricsSink turns telemetry on and sends every metric to a new
// in-memory sink. Telemetry stays on for the rest of the process (the
// telemetry package cannot turn it off); the module records nothing outside
// sdk.ExecModeFinalize, which other tests' contexts are not in, and tests in
// this package do not run in parallel.
func useMetricsSink(t *testing.T) *metrics.InmemSink {
	t.Helper()
	sink := newSink(t)
	telemetry.EnableTelemetry()
	return sink
}

func newSink(t *testing.T) *metrics.InmemSink {
	t.Helper()
	sink := metrics.NewInmemSink(time.Hour, 2*time.Hour)
	cfg := metrics.DefaultConfig("")
	cfg.EnableHostname, cfg.EnableRuntimeMetrics = false, false
	_, err := metrics.NewGlobal(cfg, sink)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = metrics.NewGlobal(cfg, &metrics.BlackholeSink{}) })
	// Whatever the test records must be what the README documents.
	t.Cleanup(func() { requireSeriesDocumented(t, sink) })
	return sink
}

func metricKey(name string, labels ...string) string {
	key := types.ModuleName + "." + name
	for i := 0; i+1 < len(labels); i += 2 {
		key += ";" + labels[i] + "=" + labels[i+1]
	}
	return key
}

func counterValue(sink *metrics.InmemSink, key string) float64 {
	var v float64
	for _, iv := range sink.Data() {
		if c, ok := iv.Counters[key]; ok {
			v += c.Sum
		}
	}
	return v
}

func sampleCount(sink *metrics.InmemSink, key string) int {
	n := 0
	for _, iv := range sink.Data() {
		if s, ok := iv.Samples[key]; ok {
			n += s.Count
		}
	}
	return n
}

func keysWithPrefix(sink *metrics.InmemSink, prefix string) []string {
	var keys []string
	for _, iv := range sink.Data() {
		for _, m := range []map[string]metrics.SampledValue{iv.Counters, iv.Samples} {
			for k := range m {
				if strings.HasPrefix(k, prefix) {
					keys = append(keys, k)
				}
			}
		}
		for k := range iv.Gauges {
			if strings.HasPrefix(k, prefix) {
				keys = append(keys, k)
			}
		}
	}
	return keys
}

func msgKey(name, result, codespace, code string) string {
	return metricKey(keeper.MetricMsg, keeper.LabelMsg, name, keeper.LabelResult, result,
		keeper.LabelCodespace, codespace, keeper.LabelCode, code)
}

// issueAndRevoke creates a license type, issues 3 + 2 licenses of it in one
// message and revokes 2 of them, and then sends one issue that
// fails for want of a grant, all in execution mode mode.
func issueAndRevoke(t *testing.T, mode sdk.ExecMode) {
	t.Helper()
	f, ms, _, owner := setupWithOwner(t)
	ctx := f.Ctx.WithExecMode(mode)
	_, err := ms.CreateLicenseType(ctx, &types.MsgCreateLicenseType{Creator: owner, Id: "metrics.type", MaxSupply: math.ZeroInt()})
	require.NoError(t, err)
	issuer, revoker := sample.AccAddress(), sample.AccAddress()
	f.Grant(t, issuer, types.ActionIssue, "metrics.type")
	f.Grant(t, revoker, types.ActionRevoke, "metrics.type")
	resp, err := ms.IssueLicenses(ctx, &types.MsgIssueLicenses{Issuer: issuer, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "metrics.type", Holder: sample.AccAddress(), StartDate: "2026-01-01", Count: 3},
		{LicenseTypeId: "metrics.type", Holder: sample.AccAddress(), StartDate: "2026-01-01", Count: 2},
	}})
	require.NoError(t, err)
	_, err = ms.RevokeLicenses(ctx, &types.MsgRevokeLicenses{Revoker: revoker, LicenseTypeId: "metrics.type", LicenseIds: resp.Ids[:2]})
	require.NoError(t, err)
	_, err = ms.IssueLicenses(ctx, &types.MsgIssueLicenses{Issuer: sample.AccAddress(), Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "metrics.type", Holder: sample.AccAddress(), StartDate: "2026-01-01", Count: 1},
	}})
	require.ErrorIs(t, err, types.ErrUnauthorized)
}

// In block execution every handler is counted once with its result and
// timed, and licenses are counted by type, as many as the message issued or
// revoked; in gas simulation and CheckTx nothing is recorded.
func TestMetricsLicenses(t *testing.T) {
	sink := useMetricsSink(t)
	for _, mode := range []sdk.ExecMode{sdk.ExecModeSimulate, sdk.ExecModeCheck} {
		issueAndRevoke(t, mode)
	}
	require.Empty(t, keysWithPrefix(sink, types.ModuleName+"."))

	issueAndRevoke(t, sdk.ExecModeFinalize)
	lt := []string{keeper.LabelLicenseType, "metrics.type"}
	require.Equal(t, 5.0, counterValue(sink, metricKey(keeper.MetricIssued, lt...)))
	require.Equal(t, 2.0, counterValue(sink, metricKey(keeper.MetricRevoked, lt...)))
	require.Equal(t, uint32(1107), types.ErrUnauthorized.ABCICode())
	require.ElementsMatch(t, []string{
		msgKey("CreateLicenseType", keeper.ResultOK, "", "0"),
		msgKey("IssueLicenses", keeper.ResultOK, "", "0"),
		msgKey("IssueLicenses", keeper.ResultError, types.ModuleName, "1107"),
		msgKey("RevokeLicenses", keeper.ResultOK, "", "0"),
		metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "CreateLicenseType"),
		metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "IssueLicenses"),
		metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "RevokeLicenses"),
		metricKey(keeper.MetricIssued, lt...),
		metricKey(keeper.MetricRevoked, lt...),
	}, keysWithPrefix(sink, types.ModuleName+"."))
	for _, k := range []string{
		msgKey("CreateLicenseType", keeper.ResultOK, "", "0"),
		msgKey("IssueLicenses", keeper.ResultOK, "", "0"),
		msgKey("IssueLicenses", keeper.ResultError, types.ModuleName, "1107"),
		msgKey("RevokeLicenses", keeper.ResultOK, "", "0"),
	} {
		require.Equal(t, 1.0, counterValue(sink, k), k)
	}
	require.Equal(t, 2, sampleCount(sink, metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "IssueLicenses")))
}

const metricsOffChildEnv = "NODELABS_LICENSE_METRICS_OFF_TEST"

// With telemetry off, the default, nothing is recorded and nothing panics.
// Telemetry cannot be turned off once on, so this runs in a child process
// of the test binary that never turns it on.
func TestMetricsOffRecordsNothing(t *testing.T) {
	if os.Getenv(metricsOffChildEnv) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMetricsOffRecordsNothing$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), metricsOffChildEnv+"=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Contains(t, string(out), "--- PASS: TestMetricsOffRecordsNothing", "%s", out)
		return
	}
	require.False(t, telemetry.IsTelemetryEnabled())
	sink := newSink(t)
	issueAndRevoke(t, sdk.ExecModeFinalize)
	require.Empty(t, keysWithPrefix(sink, ""))
}
