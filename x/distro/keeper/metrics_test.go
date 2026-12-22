package keeper_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-metrics"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// useMetricsSink turns telemetry on and sends every metric to a new
// in-memory sink, which it returns. Telemetry stays on for the rest of the
// process: the telemetry package has no way to turn it off. When the test
// ends, metrics go to a sink that keeps nothing. Tests in this package do
// not run in parallel, so no other test records into the sink meanwhile;
// and the module records nothing outside sdk.ExecModeFinalize, which the
// other tests' contexts are not in.
func useMetricsSink(t *testing.T) *metrics.InmemSink {
	t.Helper()
	sink := metrics.NewInmemSink(time.Hour, 2*time.Hour)
	cfg := metrics.DefaultConfig("")
	cfg.EnableHostname, cfg.EnableRuntimeMetrics = false, false
	_, err := metrics.NewGlobal(cfg, sink)
	require.NoError(t, err)
	telemetry.EnableTelemetry()
	t.Cleanup(func() { _, _ = metrics.NewGlobal(cfg, &metrics.BlackholeSink{}) })
	// Whatever the test records must be what the README documents.
	t.Cleanup(func() { requireSeriesDocumented(t, sink) })
	return sink
}

// metricKey is the in-memory sink's key for a metric of this module: the
// name and each label, in the order the module gives them.
func metricKey(name string, labels ...string) string {
	key := types.ModuleName + "." + name
	for i := 0; i+1 < len(labels); i += 2 {
		key += ";" + labels[i] + "=" + labels[i+1]
	}
	return key
}

// counterValue is a counter's total across the sink's intervals.
func counterValue(sink *metrics.InmemSink, key string) float64 {
	var v float64
	for _, iv := range sink.Data() {
		if c, ok := iv.Counters[key]; ok {
			v += c.Sum
		}
	}
	return v
}

// gaugeValue is a gauge's last value, and whether it was set.
func gaugeValue(sink *metrics.InmemSink, key string) (float32, bool) {
	var v float32
	found := false
	for _, iv := range sink.Data() {
		if g, ok := iv.Gauges[key]; ok {
			v, found = g.Value, true
		}
	}
	return v, found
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

// keysWithPrefix lists every counter, gauge and sample key of the sink that
// starts with prefix.
func keysWithPrefix(sink *metrics.InmemSink, prefix string) []string {
	var keys []string
	for _, iv := range sink.Data() {
		for k := range iv.Counters {
			if strings.HasPrefix(k, prefix) {
				keys = append(keys, k)
			}
		}
		for k := range iv.Gauges {
			if strings.HasPrefix(k, prefix) {
				keys = append(keys, k)
			}
		}
		for k := range iv.Samples {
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

// A handler run in block execution is counted once, with ok or with the
// error's codespace and code, and timed; the same handler in gas simulation
// or CheckTx is not counted at all.
func TestMetricsMsgCountedInBlockExecutionOnly(t *testing.T) {
	f, ms, owner := setup(t)
	sink := useMetricsSink(t)
	grant := func(mode sdk.ExecMode, signer string) error {
		_, err := ms.GrantAccess(f.Ctx.WithExecMode(mode), &types.MsgGrantAccess{Owner: signer, Grantee: sample.AccAddress(),
			Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
		return err
	}
	stranger := sample.AccAddress()
	for _, mode := range []sdk.ExecMode{sdk.ExecModeSimulate, sdk.ExecModeCheck, sdk.ExecModeReCheck} {
		require.NoError(t, grant(mode, owner))
		require.ErrorIs(t, grant(mode, stranger), types.ErrUnauthorized)
	}
	require.Empty(t, keysWithPrefix(sink, types.ModuleName+"."), "nothing is recorded outside block execution")

	require.NoError(t, grant(sdk.ExecModeFinalize, owner))
	require.ErrorIs(t, grant(sdk.ExecModeFinalize, stranger), types.ErrUnauthorized)
	require.Equal(t, 1.0, counterValue(sink, msgKey("GrantAccess", keeper.ResultOK, "", "0")))
	require.Equal(t, 1.0, counterValue(sink, msgKey("GrantAccess", keeper.ResultError, types.ModuleName, "1100")))
	require.Equal(t, uint32(1100), types.ErrUnauthorized.ABCICode())
	require.Equal(t, 2, sampleCount(sink, metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "GrantAccess")))
	// Exactly these keys: the label sets are the documented ones.
	require.ElementsMatch(t, []string{
		msgKey("GrantAccess", keeper.ResultOK, "", "0"),
		msgKey("GrantAccess", keeper.ResultError, types.ModuleName, "1100"),
		metricKey(keeper.MetricMsgDuration, keeper.LabelMsg, "GrantAccess"),
	}, keysWithPrefix(sink, types.ModuleName+"."))
}

// metricsOn never panics, whatever the context, and is false for one that
// is not a block's execution.
func TestMetricsOnAnyContext(t *testing.T) {
	useMetricsSink(t)
	f := keepertest.NewFixture(t)
	var none context.Context
	require.False(t, keeper.MetricsOnForTest(none))                 // no context at all
	require.False(t, keeper.MetricsOnForTest(context.Background())) // not an SDK context
	require.False(t, keeper.MetricsOnForTest(sdk.Context{}))        // the zero value: CheckTx's mode
	require.False(t, keeper.MetricsOnForTest(f.Ctx))                // a plain test context
	finalize := f.Ctx.WithExecMode(sdk.ExecModeFinalize)
	require.True(t, keeper.MetricsOnForTest(finalize))
	require.True(t, keeper.MetricsOnForTest(context.WithValue(context.Background(), sdk.SdkContextKey, finalize)))
}

// finalizeBlock is block in sdk.ExecModeFinalize, as a node runs a block.
func finalizeBlock(t *testing.T, f *keepertest.Fixture, height int64, when time.Time) sdk.Context {
	t.Helper()
	ctx := f.Ctx.WithBlockHeight(height).WithBlockTime(when).WithEventManager(sdk.NewEventManager()).WithExecMode(sdk.ExecModeFinalize)
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	return ctx
}

// The block step's gauges and counters in a small scenario: the first
// midnight creates and opens each type's date, and a block after its tally
// time tallies it with no votes.
func TestMetricsBeginBlock(t *testing.T) {
	f := lifecycle(t)
	sink := useMetricsSink(t)
	// A block run outside block execution records nothing.
	block(t, f, 9_399_999, at(t, "2026-11-14T23:59:52Z"))
	require.Empty(t, keysWithPrefix(sink, types.ModuleName+"."))
	require.Zero(t, sampleCount(sink, "begin_blocker;module=distro"))

	finalizeBlock(t, f, 9_400_000, at(t, "2026-11-14T23:59:57Z"))
	finalizeBlock(t, f, 9_400_001, at(t, "2026-11-15T00:00:02Z"))
	require.Equal(t, 2, sampleCount(sink, "begin_blocker;module=distro"))
	require.Equal(t, 1.0, counterValue(sink, metricKey(keeper.MetricSnapshotRecorded)))
	gaugeIs := func(want float32, name string, labels ...string) {
		t.Helper()
		v, ok := gaugeValue(sink, metricKey(name, labels...))
		require.True(t, ok, "%s %v is not set", name, labels)
		require.Equal(t, want, v, "%s %v", name, labels)
	}
	for _, typ := range []string{"network", "staking"} {
		tl := []string{keeper.LabelDistributionType, typ}
		require.Equal(t, 1.0, counterValue(sink, metricKey(keeper.MetricDistributionCreated, tl...)), typ)
		require.Equal(t, 1.0, counterValue(sink, metricKey(keeper.MetricDistributionOpened, tl...)), typ)
		gaugeIs(float32(day(t, "2026-11-13")), keeper.MetricLastFinalizedDay, tl...)
		gaugeIs(1, keeper.MetricDaysBehind, tl...)
		gaugeIs(0, keeper.MetricTypePaused, tl...)
		gaugeIs(1, keeper.MetricFirstOpenRound, tl...)
		gaugeIs(0, keeper.MetricFirstOpenBlocked, tl...)
		for status, want := range map[string]float32{"WAITING": 0, "VOTING": 1, "APPROVED": 0, "STALE": 0, keeper.FirstOpenNone: 0} {
			gaugeIs(want, keeper.MetricFirstOpenStatus, append(tl, keeper.LabelStatus, status)...)
		}
	}

	// Each date's tally is due at 2026-11-18T00:00:00Z. With no vote no
	// root meets the groups; the dates of 11-15 to 11-17 are opened too.
	f.Ctx = finalizeBlock(t, f, 9_500_000, at(t, "2026-11-18T00:00:05Z"))
	for _, typ := range []string{"network", "staking"} {
		tl := []string{keeper.LabelDistributionType, typ}
		require.Equal(t, 1.0, counterValue(sink, metricKey(keeper.MetricTallyRun, append(tl, keeper.LabelResult, keeper.TallyNoRoot)...)), typ)
		require.Equal(t, 4.0, counterValue(sink, metricKey(keeper.MetricDistributionCreated, tl...)), typ)
		gaugeIs(4, keeper.MetricDaysBehind, tl...)
		gaugeIs(1, keeper.MetricFirstOpenStatus, append(tl, keeper.LabelStatus, "VOTING")...)
	}
	require.Equal(t, 4.0, counterValue(sink, metricKey(keeper.MetricSnapshotRecorded)))
	require.Len(t, eventsOf(f.Ctx, types.EventTypeTallyRun), 2)

	// A pause shows on its type only.
	s, err := f.Keeper.DistributionTypeStates.Get(f.Ctx, "network")
	require.NoError(t, err)
	s.Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-17")}
	require.NoError(t, f.Keeper.DistributionTypeStates.Set(f.Ctx, "network", s))
	finalizeBlock(t, f, 9_500_001, at(t, "2026-11-18T00:00:10Z"))
	gaugeIs(1, keeper.MetricTypePaused, keeper.LabelDistributionType, "network")
	gaugeIs(0, keeper.MetricTypePaused, keeper.LabelDistributionType, "staking")
}

// metricsOffChildEnv names the test a child process runs with telemetry off.
const metricsOffChildEnv = "NODELABS_DISTRO_METRICS_OFF_TEST"

// With telemetry off, the default, a handler and a block in block execution
// record nothing and nothing panics. The telemetry package cannot turn
// telemetry off once on, so this runs in a child process of the test binary
// that never turns it on.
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
	sink := metrics.NewInmemSink(time.Hour, 2*time.Hour)
	cfg := metrics.DefaultConfig("")
	cfg.EnableHostname, cfg.EnableRuntimeMetrics = false, false
	_, err := metrics.NewGlobal(cfg, sink)
	require.NoError(t, err)

	f, ms, owner := setup(t)
	ctx := f.Ctx.WithExecMode(sdk.ExecModeFinalize)
	_, err = ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: owner, Grantee: sample.AccAddress(),
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	require.NoError(t, err)
	_, err = ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: sample.AccAddress(), Grantee: sample.AccAddress(),
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	require.Error(t, err)
	lf := lifecycle(t)
	finalizeBlock(t, lf, 9_400_000, at(t, "2026-11-14T23:59:57Z"))
	finalizeBlock(t, lf, 9_400_001, at(t, "2026-11-15T00:00:02Z"))
	require.Empty(t, keysWithPrefix(sink, ""))
}
