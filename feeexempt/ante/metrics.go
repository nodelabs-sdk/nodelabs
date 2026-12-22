package ante

import (
	"strconv"

	errorsmod "cosmossdk.io/errors"

	"github.com/hashicorp/go-metrics"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Metrics. The gate records them through the Cosmos SDK's telemetry package;
// a node serves them at /metrics?format=prometheus when telemetry is on in
// app.toml. Prometheus shows them as feeexempt_<name>.
//
// Unlike the modules' metrics, the gate counts at mempool admission too
// (CheckTx and ReCheckTx) as well as in block execution, because most
// refusals happen at CheckTx and never reach a block. It never counts gas
// simulation, nor the ante runs of PrepareProposal and ProcessProposal.
// Counting reads nothing but the transaction and the gate's own lists, and
// changes nothing the gate decides or the order it decides it in.
const (
	// MetricNamespace is the first part of every key.
	MetricNamespace = "feeexempt"
	// MetricAdmitted counts the messages of zero-fee transactions every one
	// of whose messages passed its admission check.
	MetricAdmitted = "admitted"
	// MetricRefused counts zero-fee transactions the gate refused.
	MetricRefused = "refused"
)

// Label keys.
const (
	LabelMode      = "mode"
	LabelReason    = "reason"
	LabelMsgType   = "msg_type"
	LabelCodespace = "codespace"
	LabelCode      = "code"
)

// Values of LabelMode.
const (
	ModeCheck    = "check"
	ModeRecheck  = "recheck"
	ModeFinalize = "finalize"
)

// Values of LabelReason: which of the gate's checks refused the transaction.
const (
	// RefusedTxDecode: its messages could not be read as sent (ErrTxDecode).
	RefusedTxDecode = "tx_decode"
	// RefusedTooManyMsgs: more messages of a type than its MaxPerTx.
	RefusedTooManyMsgs = "too_many_msgs"
	// RefusedMsgTooLarge: a message over its type's MaxBytes.
	RefusedMsgTooLarge = "msg_too_large"
	// RefusedGasLimit: declared gas over the transaction's gas limit.
	RefusedGasLimit = "gas_limit"
	// RefusedTxTooLarge: the transaction over its size limit.
	RefusedTxTooLarge = "tx_too_large"
	// RefusedAdmission: a module's admission check refused a message.
	RefusedAdmission = "admission"
	// RefusedNoRoute: a message with no admission check; unreachable. Its
	// msg_type is "": an unlisted type URL is not from a fixed set.
	RefusedNoRoute = "no_route"
)

// metricMode returns the mode label for ctx, and false when the gate does not
// count in it: telemetry off, simulation, or any mode but CheckTx, ReCheckTx
// and block execution.
func metricMode(ctx sdk.Context, simulate bool) (string, bool) {
	if simulate || !telemetry.IsTelemetryEnabled() {
		return "", false
	}
	// baseapp marks ReCheckTx with WithIsReCheckTx, which also sets
	// sdk.ExecModeReCheck, so the mode alone tells the two apart.
	switch ctx.ExecMode() {
	case sdk.ExecModeCheck:
		return ModeCheck, true
	case sdk.ExecModeReCheck:
		return ModeRecheck, true
	case sdk.ExecModeFinalize:
		return ModeFinalize, true
	}
	return "", false
}

func label(name, value string) metrics.Label { return telemetry.NewLabel(name, value) }

// recordAdmitted counts each message of an admitted zero-fee transaction by
// its type URL: every one is a listed fee-exempt message.
func recordAdmitted(ctx sdk.Context, simulate bool, msgs []sdk.Msg) {
	mode, ok := metricMode(ctx, simulate)
	if !ok {
		return
	}
	for _, msg := range msgs {
		telemetry.IncrCounterWithLabels([]string{MetricNamespace, MetricAdmitted}, 1, []metrics.Label{
			label(LabelMode, mode), label(LabelMsgType, sdk.MsgTypeURL(msg)),
		})
	}
}

// refuse counts a refusal of a zero-fee transaction and returns what the
// caller returns, unchanged: newCtx and err. msgType is the type URL of the
// message that caused it, or "" when the refusal is of the whole
// transaction.
func refuse(ctx sdk.Context, simulate bool, reason, msgType string, newCtx sdk.Context, err error) (sdk.Context, error) {
	if mode, ok := metricMode(ctx, simulate); ok {
		codespace, code, _ := errorsmod.ABCIInfo(err, false)
		telemetry.IncrCounterWithLabels([]string{MetricNamespace, MetricRefused}, 1, []metrics.Label{
			label(LabelMode, mode), label(LabelReason, reason), label(LabelMsgType, msgType),
			label(LabelCodespace, codespace), label(LabelCode, strconv.FormatUint(uint64(code), 10)),
		})
	}
	return newCtx, err
}
