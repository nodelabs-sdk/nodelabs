// Package ante is the fee-exemption gate: the pieces an app's Cosmos ante
// chain needs to admit listed messages in a zero-fee transaction.
//
// An app builds one Gate from its Options and the registrations of every
// module that has fee-exempt messages, and takes all of its decorators from
// that one object. The gate reads no stored state. The EVM ante path is
// untouched: a fee-exempt message never arrives as an Ethereum transaction.
package ante

import (
	"context"
	"fmt"
	"math"
	"sort"

	errorsmod "cosmossdk.io/errors"

	gogoproto "github.com/cosmos/gogoproto/proto"

	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/auth/ante"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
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
	Messages  []feeexempt.Message
	Admission Admission
}

// Options are the figures a chain passes when it builds the gate. The base
// figures depend on the chain's key type and x/auth settings, so the chain
// passes them; feeexempt.DefaultBaseGas and feeexempt.DefaultBaseTxBytes are the
// values measured on this repository's app.
type Options struct {
	// BaseGas is the gas a transaction costs before any message runs.
	// Required.
	BaseGas uint64
	// BaseTxBytes is the encoded size of a transaction with no messages.
	// Required.
	BaseTxBytes uint64
	// MaxGas is a ceiling on the declared gas of any zero-fee transaction.
	// Zero means none.
	MaxGas uint64
	// MaxTxBytes is a ceiling on the encoded size of any zero-fee
	// transaction. Zero means none.
	MaxTxBytes uint64
}

// Validate checks that both base figures are set.
func (o Options) Validate() error {
	if o.BaseGas == 0 {
		return fmt.Errorf("fee-exempt options: base gas must be positive")
	}
	if o.BaseTxBytes == 0 {
		return fmt.Errorf("fee-exempt options: base tx bytes must be positive")
	}
	return nil
}

// route is one listed message and the admission check it is sent to.
type route struct {
	message   feeexempt.Message
	admission Admission
}

// Gate decides which transactions are zero-fee and provides the decorators
// and the fee checker that treat them so. Build it with NewGate.
type Gate struct {
	opts Options
	// messages is the merged list, sorted by type URL.
	messages []feeexempt.Message
	// routes is used for lookups only and is never iterated, so its order
	// cannot reach state or errors.
	routes map[string]route
}

// NewGate builds the gate from the chain's options and every module's
// registration. It fails if a base figure is zero, if a message is listed
// twice, if a message has an empty type URL or a zero MaxGas, MaxBytes or
// MaxPerTx, or if a registration lists no messages or has no admission
// check. Every listed message therefore has an admission check by
// construction.
func NewGate(opts Options, regs ...Registration) (*Gate, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	routes := make(map[string]route)
	seen := make(map[string]int)
	var merged []feeexempt.Message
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
			routes[msg.TypeURL] = route{message: msg, admission: reg.Admission}
		}
	}
	sort.Slice(merged, func(a, b int) bool { return merged[a].TypeURL < merged[b].TypeURL })
	return &Gate{opts: opts, messages: merged, routes: routes}, nil
}

// Options returns the options the gate was built with.
func (g *Gate) Options() Options { return g.opts }

// Messages returns the merged list of fee-exempt messages, sorted by type
// URL. The caller owns the returned slice.
func (g *Gate) Messages() []feeexempt.Message {
	return append([]feeexempt.Message(nil), g.messages...)
}

// IsZeroFee reports whether tx is admitted as a zero-fee transaction: it
// carries at least one message, every message is listed, and the declared
// fee is exactly zero. Requiring all of it stops a paid message riding in a
// free transaction and the reverse; a transaction that mixes listed and
// other messages is an ordinary transaction and pays.
//
// Only the top-level messages are inspected, so a listed message wrapped in
// an authz or group execution is not fee-exempt: the wrapper is not listed.
// It reads no stored state.
func (g *Gate) IsZeroFee(_ context.Context, tx sdk.Tx) bool {
	msgs := tx.GetMsgs()
	if len(msgs) == 0 {
		return false
	}
	for _, msg := range msgs {
		if _, ok := g.routes[sdk.MsgTypeURL(msg)]; !ok {
			return false
		}
	}
	feeTx, ok := tx.(sdk.FeeTx)
	return ok && feeTx.GetFee().IsZero()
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

// Limits are the gas and size limits on one zero-fee transaction, with how
// each was reached.
type Limits struct {
	// Gas is BaseGas + MsgGas, or Options.MaxGas if that is set and smaller.
	Gas uint64
	// MsgGas is the sum of the messages' MaxGas.
	MsgGas uint64
	// Bytes is BaseTxBytes + MsgBytes, or Options.MaxTxBytes if that is set
	// and smaller.
	Bytes uint64
	// MsgBytes is the sum of the messages' MaxBytes.
	MsgBytes uint64
}

// LimitsFor computes the gas and size limits on a zero-fee transaction
// carrying msgs. Sums saturate at the largest uint64 rather than wrap. A
// message that is not listed adds nothing; IsZeroFee admits none.
func (g *Gate) LimitsFor(msgs []sdk.Msg) Limits {
	var l Limits
	for _, msg := range msgs {
		r := g.routes[sdk.MsgTypeURL(msg)]
		l.MsgGas = addSat(l.MsgGas, r.message.MaxGas)
		l.MsgBytes = addSat(l.MsgBytes, r.message.MaxBytes)
	}
	l.Gas = ceiling(addSat(g.opts.BaseGas, l.MsgGas), g.opts.MaxGas)
	l.Bytes = ceiling(addSat(g.opts.BaseTxBytes, l.MsgBytes), g.opts.MaxTxBytes)
	return l
}

// addSat adds a and b, saturating at the largest uint64.
func addSat(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

// ceiling applies an optional ceiling to v: zero means none.
func ceiling(v, max uint64) uint64 {
	if max != 0 && max < v {
		return max
	}
	return v
}

// gasReason says how the gas limit was reached, for an error message.
func (g *Gate) gasReason(l Limits, n int) string {
	sum := addSat(g.opts.BaseGas, l.MsgGas)
	if g.opts.MaxGas != 0 && g.opts.MaxGas < sum {
		return fmt.Sprintf("the chain's ceiling (base gas %d + max gas %d of its %d msgs is larger)", g.opts.BaseGas, l.MsgGas, n)
	}
	return fmt.Sprintf("base gas %d + max gas %d of its %d msgs", g.opts.BaseGas, l.MsgGas, n)
}

// bytesReason says how the size limit was reached, for an error message.
func (g *Gate) bytesReason(l Limits, n int) string {
	sum := addSat(g.opts.BaseTxBytes, l.MsgBytes)
	if g.opts.MaxTxBytes != 0 && g.opts.MaxTxBytes < sum {
		return fmt.Sprintf("the chain's ceiling (base tx bytes %d + max bytes %d of its %d msgs is larger)", g.opts.BaseTxBytes, l.MsgBytes, n)
	}
	return fmt.Sprintf("base tx bytes %d + max bytes %d of its %d msgs", g.opts.BaseTxBytes, l.MsgBytes, n)
}

// MsgSize is the size the message size limit is checked against: the length
// of the message's own protobuf encoding as this binary encodes the decoded
// message (gogoproto's Size). It does not count the Any that wraps the
// message in the transaction body (the type URL and the field tags), and a
// field the decoder dropped is not counted either. The transaction size
// limit, in contrast, is checked against the raw transaction bytes as sent.
func MsgSize(msg sdk.Msg) uint64 {
	return uint64(gogoproto.Size(msg))
}

// CapsDecorator returns the decorator that rejects a zero-fee transaction
// over any of its four limits:
//
//   - quantity: for each message type, the number of messages of that type
//     is at most its MaxPerTx;
//   - message size: each message's size (MsgSize) is at most its type's
//     MaxBytes;
//   - transaction gas: the declared gas is at most LimitsFor(msgs).Gas;
//   - transaction size: the transaction bytes are at most
//     LimitsFor(msgs).Bytes. This check is skipped when the transaction
//     bytes are empty, as under simulation.
//
// The first two are checked message by message in the transaction's order,
// so the first message over a limit is the one reported. Every rejection
// names the limit exceeded and its value.
//
// It must run before SetUpContextDecorator hands out a gas meter. With the
// fee forced to zero nothing else bounds declared gas, and a single zero-fee
// transaction declaring the block's max gas would crowd paid transactions
// out of the proposer's block at no cost.
func (g *Gate) CapsDecorator() sdk.AnteDecorator {
	return capsDecorator{gate: g}
}

type capsDecorator struct {
	gate *Gate
}

func (d capsDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if !d.gate.IsZeroFee(ctx, tx) {
		return next(ctx, tx, simulate)
	}
	// IsZeroFee is true only for an sdk.FeeTx.
	feeTx := tx.(sdk.FeeTx)
	msgs := tx.GetMsgs()

	// counts is used for lookups only and is never iterated; the messages
	// are walked in order, so the order of a map cannot reach an error.
	counts := make(map[string]uint64)
	for i, msg := range msgs {
		url := sdk.MsgTypeURL(msg)
		m := d.gate.routes[url].message
		counts[url]++
		if counts[url] > m.MaxPerTx {
			return rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrTooManySignatures, "zero-fee tx carries more than %d %s msgs: max per tx of the type is %d", m.MaxPerTx, url, m.MaxPerTx)
		}
		if size := MsgSize(msg); size > m.MaxBytes {
			return rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrTxTooLarge, "zero-fee tx msg %d (%s) is %d bytes: max bytes of the type is %d", i, url, size, m.MaxBytes)
		}
	}

	l := d.gate.LimitsFor(msgs)
	if feeTx.GetGas() > l.Gas {
		return rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrInvalidGasLimit, "zero-fee tx declares %d gas, its limit is %d: %s", feeTx.GetGas(), l.Gas, d.gate.gasReason(l, len(msgs)))
	}
	// TxBytes can be empty under simulation; the size limit only applies to
	// real transactions.
	if size := uint64(len(ctx.TxBytes())); size > l.Bytes {
		return rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrTxTooLarge, "zero-fee tx is %d bytes, its limit is %d: %s", size, l.Bytes, d.gate.bytesReason(l, len(msgs)))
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
