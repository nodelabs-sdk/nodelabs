package keeper_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// A handler that runs out of gas part-way is counted once as a panic and
// timed once; no ok is counted and nothing else of the module moves. The
// panic is the handler's own and reaches the caller unchanged.
func TestMetricsHandlerPanic(t *testing.T) {
	f, ms, _, owner := setupWithOwner(t)
	run := func(ctx sdk.Context) {
		_, _ = ms.CreateLicenseType(ctx, &types.MsgCreateLicenseType{Creator: owner, Id: "panic.type", MaxSupply: math.ZeroInt()})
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

	require.Equal(t, 1.0, counterValue(sink, msgKey("CreateLicenseType", keeper.ResultPanic, "", "0")))
	require.Equal(t, 1, sampleCount(sink, metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "CreateLicenseType")))
	require.ElementsMatch(t, []string{
		msgKey("CreateLicenseType", keeper.ResultPanic, "", "0"),
		metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "CreateLicenseType"),
	}, keysWithPrefix(sink, types.ModuleName+"."))
}

// metricsPromChildEnv names the test a child process runs with the SDK's
// telemetry and its Prometheus output on.
const metricsPromChildEnv = "NODELABS_LICENSE_METRICS_PROM_TEST"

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
	issueAndRevoke(t, sdk.ExecModeFinalize)

	gr, err := m.Gather(telemetry.FormatPrometheus)
	require.NoError(t, err)
	text := string(gr.Metrics)
	families := requirePrometheusDocumented(t, text)
	for name, typ := range map[string]string{
		"license_msg": "counter", "license_msg_duration": "summary", "license_issued": "counter", "license_revoked": "counter",
	} {
		f, ok := families[name]
		require.True(t, ok, "%s is not in the output:\n%s", name, text)
		require.Equal(t, typ, f.typ, name)
	}
	for _, line := range []string{
		`license_issued{license_type="metrics.type"} 5`,
		`license_revoked{license_type="metrics.type"} 2`,
		`license_msg{code="1107",codespace="license",msg="IssueLicenses",result="error"} 1`,
	} {
		require.True(t, strings.Contains(text, line), "%s not in:\n%s", line, text)
	}
}
