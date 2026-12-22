package ante_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// metricsPromChildEnv names the test a child process runs with the SDK's
// telemetry and its Prometheus output on.
const metricsPromChildEnv = "NODELABS_FEEEXEMPT_METRICS_PROM_TEST"

// The Prometheus output the SDK serves, with telemetry on as app.toml turns
// it on: the gate's two counters appear under the names, types and label
// keys the README gives. The gate records no gauge and no timing. The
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
	runGate(t, func(c sdk.Context) sdk.Context { return c.WithExecMode(sdk.ExecModeFinalize) }, false)

	gr, err := m.Gather(telemetry.FormatPrometheus)
	require.NoError(t, err)
	text := string(gr.Metrics)
	families := requirePrometheusDocumented(t, text)
	for _, name := range []string{"feeexempt_admitted", "feeexempt_refused"} {
		f, ok := families[name]
		require.True(t, ok, "%s is not in the output:\n%s", name, text)
		require.Equal(t, "counter", f.typ, name)
	}
	url := sdk.MsgTypeURL(exemptMsg)
	for _, line := range []string{
		`feeexempt_admitted{mode="finalize",msg_type="` + url + `"} 2`,
		`feeexempt_refused{code="41",codespace="sdk",mode="finalize",msg_type="",reason="gas_limit"} 1`,
	} {
		require.True(t, strings.Contains(text, line), "%s not in:\n%s", line, text)
	}
}
