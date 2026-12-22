package keeper

import (
	"context"
	"strconv"
	"time"

	errorsmod "cosmossdk.io/errors"

	"github.com/hashicorp/go-metrics"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// Metrics. The module records them through the Cosmos SDK's telemetry
// package; a node serves them at /metrics?format=prometheus when telemetry is
// on in app.toml. Each name below is the second part of its key, after the
// module name, so Prometheus shows it as network_<name>.
//
// A metric never changes the outcome of anything: it is recorded once the
// result is known, from values the handler already holds, and it never reads
// or writes a store, uses gas, returns an error or panics. Everything is
// recorded only while telemetry is on and the context is a block's execution
// (sdk.ExecModeFinalize). Label values come from fixed sets: message names,
// results, error codespaces and codes, and node type IDs.
const (
	// MetricMsg counts the module's messages by handler and result.
	MetricMsg = "msg"
	// MetricMsgDuration times the module's message handlers.
	MetricMsgDuration = "msg_duration"
	// MetricNodeActivated, MetricNodeDeactivated and MetricNodeStatusUpdated
	// count nodes activated, deactivated and status updates, by node type.
	MetricNodeActivated     = "node_activated"
	MetricNodeDeactivated   = "node_deactivated"
	MetricNodeStatusUpdated = "node_status_updated"
	// MetricKeyAuthorized and MetricKeyDeauthorized count activation keys
	// authorized and deauthorized.
	MetricKeyAuthorized   = "activation_key_authorized"
	MetricKeyDeauthorized = "activation_key_deauthorized"
)

// Label keys.
const (
	LabelMsg       = "msg"
	LabelResult    = "result"
	LabelCodespace = "codespace"
	LabelCode      = "code"
	LabelNodeType  = "node_type"
)

// Values of LabelResult: the handler returned no error, returned one, or
// panicked (an out-of-gas panic is the usual cause).
const (
	ResultOK    = "ok"
	ResultError = "error"
	ResultPanic = "panic"
)

// metricsOn reports whether ctx is a block's execution with telemetry on. It
// never panics, whatever ctx is.
func metricsOn(ctx context.Context) bool {
	if !telemetry.IsTelemetryEnabled() || ctx == nil {
		return false
	}
	sdkCtx, ok := ctx.(sdk.Context)
	if !ok {
		sdkCtx, ok = ctx.Value(sdk.SdkContextKey).(sdk.Context)
	}
	return ok && sdkCtx.ExecMode() == sdk.ExecModeFinalize
}

func metricKey(name string) []string { return []string{types.ModuleName, name} }

func label(name, value string) metrics.Label { return telemetry.NewLabel(name, value) }

// trackMsg is how every handler of the module's Msg service is measured. A
// handler names its results and defers what trackMsg returns:
//
//	defer trackMsg(ctx, "ActivateNode", &resp, &rerr)()
//
// When the handler returns it counts the message in MetricMsg, with
// ResultOK, ResultError (with the error's codespace and code) or ResultPanic
// (no response and no error), and records its time in MetricMsgDuration.
func trackMsg[R any](ctx context.Context, name string, resp **R, rerr *error) func() {
	if !metricsOn(ctx) {
		return func() {}
	}
	start := time.Now()
	return func() { recordMsg(name, start, *resp != nil, *rerr) }
}

func recordMsg(name string, start time.Time, answered bool, err error) {
	result, codespace, code := ResultOK, "", "0"
	switch {
	case err != nil:
		var c uint32
		codespace, c, _ = errorsmod.ABCIInfo(err, false)
		result, code = ResultError, strconv.FormatUint(uint64(c), 10)
	case !answered:
		result = ResultPanic
	}
	telemetry.IncrCounterWithLabels(metricKey(MetricMsg), 1, []metrics.Label{
		label(LabelMsg, name), label(LabelResult, result), label(LabelCodespace, codespace), label(LabelCode, code),
	})
	// go-metrics' own timing: the node's global labels are not added to it.
	metrics.MeasureSinceWithLabels(metricKey(MetricMsgDuration), start.UTC(), []metrics.Label{label(LabelMsg, name)})
}

// recordNode counts one node event (MetricNodeActivated,
// MetricNodeDeactivated or MetricNodeStatusUpdated) of nodeType.
func recordNode(ctx context.Context, name, nodeType string) {
	if metricsOn(ctx) {
		telemetry.IncrCounterWithLabels(metricKey(name), 1, []metrics.Label{label(LabelNodeType, nodeType)})
	}
}

// recordKey counts one activation key event (MetricKeyAuthorized or
// MetricKeyDeauthorized).
func recordKey(ctx context.Context, name string) {
	if metricsOn(ctx) {
		telemetry.IncrCounterWithLabels(metricKey(name), 1, nil)
	}
}
