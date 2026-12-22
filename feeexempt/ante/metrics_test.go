package ante_test

import (
	"errors"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-metrics"
	"github.com/stretchr/testify/require"

	errorsmod "cosmossdk.io/errors"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"

	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
)

// newMetricsSink sends every metric to a new in-memory sink until the test
// ends.
func newMetricsSink(t *testing.T) *metrics.InmemSink {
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

func gateCounters(sink *metrics.InmemSink) map[string]float64 {
	out := map[string]float64{}
	for _, iv := range sink.Data() {
		for k, c := range iv.Counters {
			if strings.HasPrefix(k, feeexemptante.MetricNamespace+".") {
				out[k] += c.Sum
			}
		}
		for k := range iv.Gauges {
			if strings.HasPrefix(k, feeexemptante.MetricNamespace+".") {
				out[k] = -1 // the gate records no gauges
			}
		}
	}
	return out
}

func admittedKey(mode, msgType string) string {
	return feeexemptante.MetricNamespace + "." + feeexemptante.MetricAdmitted +
		";" + feeexemptante.LabelMode + "=" + mode + ";" + feeexemptante.LabelMsgType + "=" + msgType
}

func refusedKey(mode, reason, msgType string, err error) string {
	codespace, code, _ := errorsmod.ABCIInfo(err, false)
	return feeexemptante.MetricNamespace + "." + feeexemptante.MetricRefused +
		";" + feeexemptante.LabelMode + "=" + mode + ";" + feeexemptante.LabelReason + "=" + reason +
		";" + feeexemptante.LabelMsgType + "=" + msgType +
		";" + feeexemptante.LabelCodespace + "=" + codespace + ";" + feeexemptante.LabelCode + "=" + strconv.FormatUint(uint64(code), 10)
}

// runGate sends, in ctx's mode, one admitted zero-fee transaction of two
// messages, one with too many messages of its type, one over its gas limit
// and one an admission check refuses, plus one paid transaction, checking
// each outcome.
func runGate(t *testing.T, mode func(sdk.Context) sdk.Context, simulate bool) {
	t.Helper()
	adm := &admitOn{n: 3} // the third admission call fails: the last tx
	g := newGate(t, defaultOpts, adm)
	caps, admission := g.CapsDecorator(), g.AdmissionDecorator()

	two := []sdk.Msg{exemptMsg, exemptMsg}
	_, err := caps.AnteHandle(mode(txCtx(t, two, 0)), fakeTx{msgs: two, gas: 200_000}, simulate, passthrough)
	require.NoError(t, err)
	_, err = admission.AnteHandle(mode(txCtx(t, two, 0)), fakeTx{msgs: two}, simulate, passthrough)
	require.NoError(t, err)

	_, err = caps.AnteHandle(mode(txCtx(t, msgsOf(11), 0)), fakeTx{msgs: msgsOf(11)}, simulate, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTooManySignatures)

	_, err = caps.AnteHandle(mode(txCtx(t, msgsOf(1), 0)), fakeTx{msgs: msgsOf(1), gas: 150_001}, simulate, passthrough)
	require.ErrorIs(t, err, errortypes.ErrInvalidGasLimit)

	_, err = admission.AnteHandle(mode(txCtx(t, msgsOf(1), 0)), fakeTx{msgs: msgsOf(1)}, simulate, passthrough)
	require.ErrorContains(t, err, "quota exceeded")

	// A paid transaction passes both decorators uncounted.
	paid := fakeTx{msgs: []sdk.Msg{paidMsg}, fee: sdk.NewCoins(sdk.NewInt64Coin("stake", 1))}
	_, err = caps.AnteHandle(mode(txCtx(t, paid.msgs, 0)), paid, simulate, passthrough)
	require.NoError(t, err)
	_, err = admission.AnteHandle(mode(txCtx(t, paid.msgs, 0)), paid, simulate, passthrough)
	require.NoError(t, err)
}

// TestMetricsGate: the gate counts admitted messages and refused
// transactions at CheckTx, at ReCheckTx and in block execution, each once
// and with its mode, and counts nothing under simulation.
func TestMetricsGate(t *testing.T) {
	sink := newMetricsSink(t)
	telemetry.EnableTelemetry()

	modes := []struct {
		name string
		ctx  func(sdk.Context) sdk.Context
	}{
		{feeexemptante.ModeCheck, func(c sdk.Context) sdk.Context { return c.WithExecMode(sdk.ExecModeCheck) }},
		// As baseapp marks ReCheckTx (getContextForTx): WithIsReCheckTx,
		// which sets sdk.ExecModeReCheck too.
		{feeexemptante.ModeRecheck, func(c sdk.Context) sdk.Context { return c.WithIsReCheckTx(true) }},
		{feeexemptante.ModeFinalize, func(c sdk.Context) sdk.Context { return c.WithExecMode(sdk.ExecModeFinalize) }},
	}

	// Simulation, and modes the gate does not count in, record nothing.
	for _, m := range modes {
		runGate(t, m.ctx, true)
	}
	for _, mode := range []sdk.ExecMode{sdk.ExecModeSimulate, sdk.ExecModePrepareProposal, sdk.ExecModeProcessProposal, sdk.ExecModeVoteExtension} {
		runGate(t, func(c sdk.Context) sdk.Context { return c.WithExecMode(mode) }, false)
	}
	require.Empty(t, gateCounters(sink))

	for _, m := range modes {
		runGate(t, m.ctx, false)
	}

	exemptURL := sdk.MsgTypeURL(exemptMsg)
	want := map[string]float64{}
	for _, m := range modes {
		want[admittedKey(m.name, exemptURL)] = 2
		want[refusedKey(m.name, feeexemptante.RefusedTooManyMsgs, exemptURL, errortypes.ErrTooManySignatures)] = 1
		want[refusedKey(m.name, feeexemptante.RefusedGasLimit, "", errortypes.ErrInvalidGasLimit)] = 1
		want[refusedKey(m.name, feeexemptante.RefusedAdmission, exemptURL, errors.New("quota exceeded"))] = 1
	}
	got := gateCounters(sink)
	require.Equal(t, want, got, "keys: %v", sortedKeys(got))
}

func sortedKeys(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestMetricsOffRecordsNothing: with telemetry off, as it is unless app.toml
// turns it on, the gate records nothing. Telemetry cannot be turned off once
// on, so the test runs in a child process that never turns it on.
func TestMetricsOffRecordsNothing(t *testing.T) {
	if os.Getenv("NODELABS_FEEEXEMPT_METRICS_OFF_TEST") == "1" {
		require.False(t, telemetry.IsTelemetryEnabled())
		sink := newMetricsSink(t)
		runGate(t, func(c sdk.Context) sdk.Context { return c.WithExecMode(sdk.ExecModeFinalize) }, false)
		runGate(t, func(c sdk.Context) sdk.Context { return c.WithExecMode(sdk.ExecModeCheck) }, false)
		require.Empty(t, gateCounters(sink))
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMetricsOffRecordsNothing$", "-test.count=1")
	cmd.Env = append(os.Environ(), "NODELABS_FEEEXEMPT_METRICS_OFF_TEST=1")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	require.Contains(t, string(out), "PASS")
}
