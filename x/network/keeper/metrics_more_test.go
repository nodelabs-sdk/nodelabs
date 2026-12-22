package keeper_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/hashicorp/go-metrics"
	"github.com/stretchr/testify/require"

	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/network/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// A handler that runs out of gas part-way is counted once as a panic and
// timed once; no ok is counted and nothing else of the module moves. The
// panic is the handler's own and reaches the caller unchanged.
func TestMetricsHandlerPanic(t *testing.T) {
	f, ms := setup(t)
	operator := sample.AccAddress()
	f.IssueLicenses(t, operator, 5)
	run := func(ctx sdk.Context) {
		_, _ = ms.AuthorizeActivationKey(ctx, &types.MsgAuthorizeActivationKey{Operator: operator, ActivationAddress: sample.AccAddress()})
	}
	// The gas the handler uses, measured on a branch that is thrown away.
	measure, _ := f.Ctx.CacheContext()
	measure = measure.WithGasMeter(storetypes.NewInfiniteGasMeter())
	run(measure)
	used := measure.GasMeter().GasConsumed()
	require.Greater(t, used, uint64(2_000))

	sink := useMetricsSink(t)
	ctx := f.Ctx.WithExecMode(sdk.ExecModeFinalize).WithGasMeter(storetypes.NewGasMeter(used / 2))
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		run(ctx)
	}()
	_, outOfGas := recovered.(storetypes.ErrorOutOfGas)
	require.True(t, outOfGas, "the handler's own panic: %v", recovered)
	require.Positive(t, ctx.GasMeter().GasConsumed(), "part-way through")

	require.Equal(t, 1.0, counterValue(sink, msgKey("AuthorizeActivationKey", keeper.ResultPanic, "", "0")))
	require.Equal(t, 1, sampleCount(sink, metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "AuthorizeActivationKey")))
	require.ElementsMatch(t, []string{
		msgKey("AuthorizeActivationKey", keeper.ResultPanic, "", "0"),
		metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "AuthorizeActivationKey"),
	}, keysWithPrefix(sink, types.ModuleName+"."))
}

// metricsPromChildEnv names the test a child process runs with the SDK's
// telemetry and its Prometheus output on.
const metricsPromChildEnv = "NODELABS_NETWORK_METRICS_PROM_TEST"

// The Prometheus output the SDK serves, with telemetry on as app.toml turns
// it on: the module's counters and its summary appear under the names,
// types and label keys the README gives. The module records no gauge. The
// telemetry package registers its Prometheus sink once per process, so
// this runs in a child process.
func TestMetricsPrometheusOutput(t *testing.T) {
	if os.Getenv(metricsPromChildEnv) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMetricsPrometheusOutput$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), metricsPromChildEnv+"=1")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Contains(t, string(out), "--- PASS: TestMetricsPrometheusOutput", "%s", out)
		return
	}
	m, err := telemetry.New(telemetry.Config{Enabled: true, PrometheusRetentionTime: 600})
	require.NoError(t, err)
	nodeType := nodeLife(t, sdk.ExecModeFinalize)

	gr, err := m.Gather(telemetry.FormatPrometheus)
	require.NoError(t, err)
	text := string(gr.Metrics)
	families := requirePrometheusDocumented(t, text)
	for name, typ := range map[string]string{
		"network_msg": "counter", "network_msg_duration": "summary", "network_node_activated": "counter",
		"network_activation_key_authorized": "counter",
	} {
		f, ok := families[name]
		require.True(t, ok, "%s is not in the output:\n%s", name, text)
		require.Equal(t, typ, f.typ, name)
	}
	for _, line := range []string{
		`network_node_activated{node_type="` + nodeType + `"} 2`,
		`network_activation_key_authorized 1`,
		`network_msg{code="1101",codespace="network",msg="ActivateNode",result="error"} 1`,
	} {
		require.True(t, strings.Contains(text, line), "%s not in:\n%s", line, text)
	}
}

// sampleCount is how many samples a timing has across the sink's intervals.
func sampleCount(sink *metrics.InmemSink, key string) int {
	n := 0
	for _, iv := range sink.Data() {
		if s, ok := iv.Samples[key]; ok {
			n += s.Count
		}
	}
	return n
}
