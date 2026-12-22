package keeper_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-metrics"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/network/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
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

// nodeLife authorizes a key, activates two nodes with it, updates one's
// status, deactivates the other, deauthorizes the key and sends one
// activation that fails because the key is disabled, all in mode.
func nodeLife(t *testing.T, mode sdk.ExecMode) string {
	t.Helper()
	f, ms := setup(t)
	ctx := f.Ctx.WithExecMode(mode)
	operator := sample.AccAddress()
	f.IssueLicenses(t, operator, 5)
	key := authorizeKey(t, f, ms, ctx, operator)
	a := activateNode(t, f, ms, ctx, key, operator)
	b := activateNode(t, f, ms, ctx, key, operator)
	_, err := ms.UpdateNodeStatus(ctx, &types.MsgUpdateNodeStatus{NodeAddress: a})
	require.NoError(t, err)
	_, err = ms.DeactivateNode(ctx, &types.MsgDeactivateNode{Signer: operator, NodeAddress: b})
	require.NoError(t, err)
	_, err = ms.DeauthorizeActivationKey(ctx, &types.MsgDeauthorizeActivationKey{Operator: operator, ActivationAddress: key})
	require.NoError(t, err)
	_, err = ms.ActivateNode(ctx, &types.MsgActivateNode{ActivationAddress: key, Operator: operator,
		NodeAddress: sample.AccAddress(), NodeType: f.NodeType})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	return f.NodeType
}

// In block execution every handler is counted once with its result, and
// nodes by type; in gas simulation and CheckTx nothing is recorded.
func TestMetricsNodes(t *testing.T) {
	sink := useMetricsSink(t)
	for _, mode := range []sdk.ExecMode{sdk.ExecModeSimulate, sdk.ExecModeCheck} {
		nodeLife(t, mode)
	}
	require.Empty(t, keysWithPrefix(sink, types.ModuleName+"."))

	nodeType := nodeLife(t, sdk.ExecModeFinalize)
	nt := []string{keeper.LabelNodeType, nodeType}
	require.Equal(t, 2.0, counterValue(sink, metricKey(keeper.MetricNodeActivated, nt...)))
	require.Equal(t, 1.0, counterValue(sink, metricKey(keeper.MetricNodeDeactivated, nt...)))
	require.Equal(t, 1.0, counterValue(sink, metricKey(keeper.MetricNodeStatusUpdated, nt...)))
	require.Equal(t, 1.0, counterValue(sink, metricKey(keeper.MetricKeyAuthorized)))
	require.Equal(t, 1.0, counterValue(sink, metricKey(keeper.MetricKeyDeauthorized)))
	require.Equal(t, 2.0, counterValue(sink, msgKey("ActivateNode", keeper.ResultOK, "", "0")))
	require.Equal(t, uint32(1101), types.ErrUnauthorized.ABCICode())
	require.Equal(t, 1.0, counterValue(sink, msgKey("ActivateNode", keeper.ResultError, types.ModuleName, "1101")))
	var want []string
	for _, m := range []string{"AuthorizeActivationKey", "ActivateNode", "UpdateNodeStatus", "DeactivateNode", "DeauthorizeActivationKey"} {
		want = append(want, msgKey(m, keeper.ResultOK, "", "0"), metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, m))
	}
	want = append(want, msgKey("ActivateNode", keeper.ResultError, types.ModuleName, "1101"),
		metricKey(keeper.MetricNodeActivated, nt...), metricKey(keeper.MetricNodeDeactivated, nt...),
		metricKey(keeper.MetricNodeStatusUpdated, nt...), metricKey(keeper.MetricKeyAuthorized), metricKey(keeper.MetricKeyDeauthorized))
	require.ElementsMatch(t, want, keysWithPrefix(sink, types.ModuleName+"."))
}

const metricsOffChildEnv = "NODELABS_NETWORK_METRICS_OFF_TEST"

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
	nodeLife(t, sdk.ExecModeFinalize)
	require.Empty(t, keysWithPrefix(sink, ""))
}
