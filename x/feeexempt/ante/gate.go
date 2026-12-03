// Package ante is the fee-exemption gate: the pieces an app's Cosmos ante
// chain needs to admit listed messages in a zero-fee transaction.
//
// An app builds one Gate from the registrations of every module that has
// fee-exempt messages, and takes all of its decorators from that one object.
// The EVM ante path is untouched: a fee-exempt message never arrives as an
// Ethereum transaction.
package ante

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/auth/ante"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

// Admission is implemented by a module keeper that vets its own fee-exempt
// messages. The check verifies the signer's standing and rolls and
// increments the relevant daily counter. It runs in the ante chain, so its
// writes are committed even when the message handler later fails (a failing
// transaction still uses quota), and an over-quota message is rejected at
// CheckTx before it reaches a block. Handlers re-read the counters and never
// increment them again.
type Admission interface {
	AdmitFeeExempt(ctx context.Context, msg sdk.Msg) error
}

// Registration is what one module contributes to the gate: its fee-exempt
// messages and the admission check that vets them.
type Registration struct {
	Messages  []types.Message
	Admission Admission
}

// Settings is the source of the fee-exemption settings.
type Settings interface {
	FeeExemptSettings(ctx context.Context) (types.Params, error)
}

// route is one listed message and the admission check it is sent to.
type route struct {
	message   types.Message
	admission Admission
}

// Gate decides which transactions are zero-fee and provides the decorators
// and the fee checker that treat them so. Build it with NewGate.
type Gate struct {
	settings Settings
	// messages is the merged list, sorted by type URL.
	messages []types.Message
	// routes is used for lookups only and is never iterated, so its order
	// cannot reach state or errors.
	routes map[string]route
}

// MergeMessages validates registrations and returns their merged message
// list, sorted by type URL. It fails if a message is listed twice, if a
// message has an empty type URL or a zero allowance, or if a registration
// lists no messages or has no admission check. NewGate applies the same
// rules, so the list it returns is the list a gate built from the same
// registrations serves.
func MergeMessages(regs ...Registration) ([]types.Message, error) {
	seen := make(map[string]int)
	var merged []types.Message
	for i, reg := range regs {
		if reg.Admission == nil {
			return nil, fmt.Errorf("fee-exempt registration %d has no admission check", i)
		}
		if len(reg.Messages) == 0 {
			return nil, fmt.Errorf("fee-exempt registration %d lists no messages", i)
		}
		for _, msg := range reg.Messages {
			if err := msg.Validate(); err != nil {
				return nil, fmt.Errorf("fee-exempt registration %d: %w", i, err)
			}
			if prev, dup := seen[msg.TypeURL]; dup {
				return nil, fmt.Errorf("fee-exempt message %s is listed twice (registrations %d and %d)", msg.TypeURL, prev, i)
			}
			seen[msg.TypeURL] = i
			merged = append(merged, msg)
		}
	}
	sort.Slice(merged, func(a, b int) bool { return merged[a].TypeURL < merged[b].TypeURL })
	return merged, nil
}

// NewGate builds the gate from the settings source and every module's
// registration. Every listed message therefore has an admission route by
// construction. See MergeMessages for the rules a registration must meet.
func NewGate(settings Settings, regs ...Registration) (*Gate, error) {
	if settings == nil {
		return nil, fmt.Errorf("fee-exempt gate requires a settings source")
	}
	merged, err := MergeMessages(regs...)
	if err != nil {
		return nil, err
	}
	routes := make(map[string]route, len(merged))
	for _, reg := range regs {
		for _, msg := range reg.Messages {
			routes[msg.TypeURL] = route{message: msg, admission: reg.Admission}
		}
	}
	return &Gate{settings: settings, messages: merged, routes: routes}, nil
}

// Messages returns the merged list of fee-exempt messages, sorted by type
// URL. The caller owns the returned slice.
func (g *Gate) Messages() []types.Message {
	return append([]types.Message(nil), g.messages...)
}

// decisionKey is the context key under which the first decorator of the
// chain records its answer for the transaction it is checking. The type is
// unexported, so nothing outside this package can set the value.
type decisionKey struct{}

// decision is the gate's answer for one transaction: whether it is zero-fee
// and, if it is, the settings it was decided under.
type decision struct {
	// tx is the transaction the answer belongs to. A lookup for any other
	// transaction ignores it.
	tx       sdk.Tx
	zeroFee  bool
	params   types.Params
	paramErr error
}

// IsZeroFee reports whether tx is admitted as a zero-fee transaction: it
// carries at least one message, every message is listed and none is switched
// off by disabled_messages, and the declared fee is exactly zero. Requiring
// all of it stops a paid message riding in a free transaction and the
// reverse; a transaction that mixes listed and other messages, or that holds
// a switched-off message, is an ordinary transaction and pays.
//
// Only the top-level messages are inspected, so a listed message wrapped in
// an authz or group execution is not fee-exempt: the wrapper is not listed.
//
// If the settings cannot be read the answer is false: the gate fails closed.
// In an ante chain the caps decorator, which reads the settings first,
// rejects such a transaction with ErrSettingsUnavailable, so it never reaches
// the fee checks.
func (g *Gate) IsZeroFee(ctx context.Context, tx sdk.Tx) bool {
	return g.decide(ctx, tx).zeroFee
}

// decide returns the answer for tx. When the chain's first gate decorator
// (CapsDecorator) has already recorded one for this same transaction in ctx,
// that answer is used, so a zero-fee transaction reads the settings once,
// before any gas meter is handed out, rather than once per decorator.
func (g *Gate) decide(ctx context.Context, tx sdk.Tx) decision {
	if d, ok := ctx.Value(decisionKey{}).(decision); ok && sameTx(d.tx, tx) {
		return d
	}
	return g.compute(ctx, tx)
}

// sameTx reports whether a and b are the same transaction: pointers of the
// same type to the same value. Comparing pointers cannot panic, unlike
// comparing values, which panics when a value holds an uncomparable field
// behind an interface. A transaction passed by value never matches, so its
// answer is computed afresh at every use; the SDK's decoded transaction is a
// pointer.
func sameTx(a, b sdk.Tx) bool {
	if a == nil || b == nil {
		return false
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	if ta != tb || ta.Kind() != reflect.Pointer {
		return false
	}
	return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
}

func (g *Gate) compute(ctx context.Context, tx sdk.Tx) decision {
	d := decision{tx: tx}
	msgs := tx.GetMsgs()
	if len(msgs) == 0 {
		return d
	}
	for _, msg := range msgs {
		if _, ok := g.routes[sdk.MsgTypeURL(msg)]; !ok {
			return d
		}
	}
	feeTx, ok := tx.(sdk.FeeTx)
	if !ok || !feeTx.GetFee().IsZero() {
		return d
	}
	// Only a transaction that would otherwise be zero-fee reads the
	// settings, so an ordinary paid transaction never does.
	params, err := g.settings.FeeExemptSettings(ctx)
	if err != nil {
		d.paramErr = err
		return d
	}
	for _, msg := range msgs {
		if isDisabled(params.DisabledMessages, sdk.MsgTypeURL(msg)) {
			return d
		}
	}
	d.zeroFee = true
	d.params = params
	return d
}

// isDisabled reports whether url is in disabled. It scans the list, which
// holds at most types.MaxDisabledMessages entries, so the answer does not
// depend on the list being sorted.
func isDisabled(disabled []string, url string) bool {
	return slices.Contains(disabled, url)
}

// FeeChecker wraps a TxFeeChecker: zero-fee transactions clear with no fee
// and zero priority, and everything else goes to the delegate (for example
// evmante.NewDynamicFeeChecker). The delegate must not be nil.
func (g *Gate) FeeChecker(delegate ante.TxFeeChecker) ante.TxFeeChecker {
	if delegate == nil {
		panic("fee-exempt FeeChecker requires a non-nil delegate")
	}
	return func(ctx sdk.Context, tx sdk.Tx) (sdk.Coins, int64, error) {
		if g.IsZeroFee(ctx, tx) {
			return nil, 0, nil
		}
		return delegate(ctx, tx)
	}
}

// SkipIfZeroFee returns a decorator that runs wrapped only for transactions
// that are not zero-fee. It is for fee-floor decorators, such as
// MinGasPriceDecorator, that would reject a zero fee.
func (g *Gate) SkipIfZeroFee(wrapped sdk.AnteDecorator) sdk.AnteDecorator {
	return skipIfZeroFeeDecorator{gate: g, wrapped: wrapped}
}

type skipIfZeroFeeDecorator struct {
	gate    *Gate
	wrapped sdk.AnteDecorator
}

func (d skipIfZeroFeeDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if d.gate.IsZeroFee(ctx, tx) {
		return next(ctx, tx, simulate)
	}
	return d.wrapped.AnteHandle(ctx, tx, simulate, next)
}

// Limits are the limits on one zero-fee transaction (plan section 5.3), with
// how each was reached.
type Limits struct {
	// MaxMsgs is the max_msgs setting.
	MaxMsgs uint64
	// Gas is the smaller of MaxGas and BaseGas + AllowedGas.
	Gas uint64
	// MaxGas, BaseGas and AllowedGas are its parts: the max_gas cap, the
	// base_gas setting and the sum of the messages' gas allowances.
	MaxGas, BaseGas, AllowedGas uint64
	// Bytes is the smaller of MaxTxBytes and BaseTxBytes + AllowedBytes.
	Bytes uint64
	// MaxTxBytes, BaseTxBytes and AllowedBytes are its parts.
	MaxTxBytes, BaseTxBytes, AllowedBytes uint64
}

// LimitsFor computes the limits on a zero-fee transaction carrying msgs
// under params. Sums saturate at the largest uint64 rather than wrap. A
// message that is not listed adds nothing; IsZeroFee admits none.
func (g *Gate) LimitsFor(params types.Params, msgs []sdk.Msg) Limits {
	l := Limits{
		MaxMsgs:     params.MaxMsgs,
		MaxGas:      params.MaxGas,
		BaseGas:     params.BaseGas,
		MaxTxBytes:  params.MaxTxBytes,
		BaseTxBytes: params.BaseTxBytes,
	}
	for _, msg := range msgs {
		r := g.routes[sdk.MsgTypeURL(msg)]
		l.AllowedGas = addSat(l.AllowedGas, r.message.MaxGas)
		l.AllowedBytes = addSat(l.AllowedBytes, r.message.MaxBytes)
	}
	l.Gas = min(l.MaxGas, addSat(l.BaseGas, l.AllowedGas))
	l.Bytes = min(l.MaxTxBytes, addSat(l.BaseTxBytes, l.AllowedBytes))
	return l
}

// addSat adds a and b, saturating at the largest uint64.
func addSat(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

// gasReason says how the gas limit was reached, for an error message.
func (l Limits) gasReason(n int) string {
	if l.Gas == l.MaxGas && l.MaxGas < addSat(l.BaseGas, l.AllowedGas) {
		return fmt.Sprintf("the max_gas cap (base_gas %d + allowances %d of its %d msgs is larger)", l.BaseGas, l.AllowedGas, n)
	}
	return fmt.Sprintf("base_gas %d + allowances %d of its %d msgs (the max_gas cap %d is larger)", l.BaseGas, l.AllowedGas, n, l.MaxGas)
}

// bytesReason says how the size limit was reached, for an error message.
func (l Limits) bytesReason(n int) string {
	if l.Bytes == l.MaxTxBytes && l.MaxTxBytes < addSat(l.BaseTxBytes, l.AllowedBytes) {
		return fmt.Sprintf("the max_tx_bytes cap (base_tx_bytes %d + allowances %d of its %d msgs is larger)", l.BaseTxBytes, l.AllowedBytes, n)
	}
	return fmt.Sprintf("base_tx_bytes %d + allowances %d of its %d msgs (the max_tx_bytes cap %d is larger)", l.BaseTxBytes, l.AllowedBytes, n, l.MaxTxBytes)
}

// CapsDecorator returns the decorator that rejects a zero-fee transaction
// over its limits: message count, declared gas and encoded size (see
// LimitsFor). It must run before SetUpContextDecorator hands out a gas
// meter. With the fee forced to zero nothing else bounds declared gas, and a
// single zero-fee transaction declaring the block's max gas would crowd paid
// transactions out of the proposer's block at no cost.
//
// It must also be the first of the gate's decorators in the chain: it
// records the gate's answer for the transaction in the context it passes
// on, so the decorators after it do not read the settings again. Its own
// settings read happens before any gas meter is handed out and is not
// charged to the transaction.
func (g *Gate) CapsDecorator() sdk.AnteDecorator {
	return capsDecorator{gate: g}
}

type capsDecorator struct {
	gate *Gate
}

func (d capsDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	dec := d.gate.compute(ctx, tx)
	if dec.paramErr != nil {
		// Could the settings be read, the transaction might be zero-fee;
		// it is not admitted as one without them.
		return rejected(ctx, simulate), errorsmod.Wrap(types.ErrSettingsUnavailable, dec.paramErr.Error())
	}
	ctx = ctx.WithValue(decisionKey{}, dec)
	if !dec.zeroFee {
		return next(ctx, tx, simulate)
	}

	feeTx, ok := tx.(sdk.FeeTx)
	if !ok {
		return rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrInvalidType, "invalid transaction type %T, expected sdk.FeeTx", tx)
	}
	msgs := tx.GetMsgs()
	l := d.gate.LimitsFor(dec.params, msgs)
	if uint64(len(msgs)) > l.MaxMsgs {
		return rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrTooManySignatures, "zero-fee tx carries %d msgs, the max_msgs cap is %d", len(msgs), l.MaxMsgs)
	}
	if feeTx.GetGas() > l.Gas {
		return rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrInvalidGasLimit, "zero-fee tx declares %d gas, its limit is %d: %s", feeTx.GetGas(), l.Gas, l.gasReason(len(msgs)))
	}
	// TxBytes can be empty under simulation; the size limit only applies to
	// real transactions.
	if size := uint64(len(ctx.TxBytes())); size > l.Bytes {
		return rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrTxTooLarge, "zero-fee tx is %d bytes, its limit is %d: %s", size, l.Bytes, l.bytesReason(len(msgs)))
	}

	return next(ctx, tx, simulate)
}

// rejected is the context the caps decorator returns with an error. It runs
// before SetUpContextDecorator, so ctx still holds baseapp's infinite gas
// meter, and baseapp reports the returned meter's limit as the result's
// gas_wanted (-1 for the infinite meter). Like SetUpContextDecorator on its
// own early errors, it sets a gas meter with a limit of zero (the SDK's
// SetGasMeter: unmetered under simulation and at height zero).
func rejected(ctx sdk.Context, simulate bool) sdk.Context {
	return ante.SetGasMeter(simulate, ctx, 0)
}

// AdmissionDecorator returns the decorator that sends every message of a
// zero-fee transaction to its module's admission check. It runs after
// signature verification, so the checks see authenticated signers.
func (g *Gate) AdmissionDecorator() sdk.AnteDecorator {
	return admissionDecorator{gate: g}
}

type admissionDecorator struct {
	gate *Gate
}

func (d admissionDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if !d.gate.IsZeroFee(ctx, tx) {
		return next(ctx, tx, simulate)
	}

	for _, msg := range tx.GetMsgs() {
		url := sdk.MsgTypeURL(msg)
		r, ok := d.gate.routes[url]
		if !ok {
			// Unreachable: IsZeroFee admits only routed messages. Kept so a
			// future change to IsZeroFee fails closed rather than open.
			return ctx, errorsmod.Wrapf(errortypes.ErrUnknownRequest, "no fee-exempt admission registered for %s", url)
		}
		if err := r.admission.AdmitFeeExempt(ctx, msg); err != nil {
			return ctx, err
		}
	}

	return next(ctx, tx, simulate)
}
