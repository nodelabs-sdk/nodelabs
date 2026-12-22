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
	"errors"
	"fmt"
	"math"
	"sort"

	"google.golang.org/protobuf/encoding/protowire"

	errorsmod "cosmossdk.io/errors"

	gogoproto "github.com/cosmos/gogoproto/proto"

	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/auth/ante"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/feeexempt/internal/admitted"
)

// Admission is implemented by a module keeper that vets its own fee-exempt
// messages. The check verifies the signer's standing and rolls and
// increments the relevant daily counter. It runs in the ante chain, so its
// writes are committed even when the message handler later fails (a failing
// transaction still uses quota). A message already over quota when CheckTx
// runs is rejected there. CheckTx runs no message handlers, though, so if a
// module also counts paid messages in its handler, paid messages earlier in
// a block can use up the quota after CheckTx: the zero-fee transaction then
// fails admission in the block, paying nothing. For a transaction the gate
// admitted (feeexempt.Admitted), handlers re-read the counters and do not
// increment them again. A paid transaction skips admission; a handler that
// wants it counted counts it itself.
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

	// LegacyGas and LegacyTypeURLs are an exception for node software that
	// still declares one fixed gas figure for every zero-fee transaction, as
	// clients did when the limit was the x/network setting max_gasless_gas.
	// A zero-fee transaction whose every message has a type in
	// LegacyTypeURLs may declare up to LegacyGas, even when its own figures
	// add up to less. Nothing else about it changes: the quantity, message
	// size and transaction size limits and admission apply as to any other.
	//
	// Both are optional and set together: zero and empty mean off, and then
	// the gate behaves as if they did not exist. Each type URL must be a
	// listed fee-exempt message, listed once, and LegacyGas must not exceed
	// MaxGas when MaxGas is set. A chain removes the exception in a later
	// release, once the node software it serves declares gas within each
	// transaction's limit.
	LegacyGas      uint64
	LegacyTypeURLs []string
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

// route is one listed message, the admission check it is sent to, and the
// index of the registration that listed it.
type route struct {
	message   feeexempt.Message
	admission Admission
	reg       int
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
	// legacy is the set of Options.LegacyTypeURLs, empty when the exception
	// is off. Like routes it is used for lookups only.
	legacy map[string]struct{}
}

// NewGate builds the gate from the chain's options and every module's
// registration. It fails if a base figure is zero, if a message is listed
// twice, if a message's type URL is empty or does not start with "/", if a
// message has a zero MaxGas, MaxBytes or MaxPerTx, if a registration lists no
// messages or has no admission check, or if a ceiling is so low that no
// zero-fee transaction could fit it: a non-zero MaxGas below BaseGas plus the
// smallest listed MaxGas, or a non-zero MaxTxBytes below BaseTxBytes plus the
// smallest listed MaxBytes. Every listed message therefore has an admission
// check by construction. It also fails if the legacy exception is half set
// (LegacyGas without LegacyTypeURLs or the reverse), names a type URL that is
// not listed or names one twice, or has a LegacyGas above a non-zero MaxGas.
func NewGate(opts Options, regs ...Registration) (*Gate, error) {
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	routes := make(map[string]route)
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
			if prev, dup := routes[msg.TypeURL]; dup {
				return nil, fmt.Errorf("fee-exempt message %s is listed twice (registrations %d and %d)", msg.TypeURL, prev.reg, i)
			}
			merged = append(merged, msg)
			routes[msg.TypeURL] = route{message: msg, admission: reg.Admission, reg: i}
		}
	}
	sort.Slice(merged, func(a, b int) bool { return merged[a].TypeURL < merged[b].TypeURL })
	if err := checkCeilings(opts, merged); err != nil {
		return nil, err
	}
	legacy, err := legacySet(opts, routes)
	if err != nil {
		return nil, err
	}
	// The gate keeps a copy of the list, so the caller cannot change it
	// after the checks above.
	opts.LegacyTypeURLs = cloneStrings(opts.LegacyTypeURLs)
	return &Gate{opts: opts, messages: merged, routes: routes, legacy: legacy}, nil
}

// legacySet checks the legacy exception of opts and returns its type URLs as
// a set: empty when the exception is off.
func legacySet(opts Options, routes map[string]route) (map[string]struct{}, error) {
	set := make(map[string]struct{}, len(opts.LegacyTypeURLs))
	if opts.LegacyGas == 0 && len(opts.LegacyTypeURLs) == 0 {
		return set, nil
	}
	if opts.LegacyGas == 0 {
		return nil, fmt.Errorf("fee-exempt options: legacy type URLs are set but legacy gas is zero: set both or neither")
	}
	if len(opts.LegacyTypeURLs) == 0 {
		return nil, fmt.Errorf("fee-exempt options: legacy gas %d is set but no legacy type URLs: set both or neither", opts.LegacyGas)
	}
	if opts.MaxGas != 0 && opts.LegacyGas > opts.MaxGas {
		return nil, fmt.Errorf("fee-exempt options: legacy gas %d is above max gas %d", opts.LegacyGas, opts.MaxGas)
	}
	for _, url := range opts.LegacyTypeURLs {
		if _, ok := routes[url]; !ok {
			return nil, fmt.Errorf("fee-exempt options: legacy type URL %q is not a listed fee-exempt message", url)
		}
		if _, dup := set[url]; dup {
			return nil, fmt.Errorf("fee-exempt options: legacy type URL %s is listed twice", url)
		}
		set[url] = struct{}{}
	}
	return set, nil
}

// cloneStrings copies s, keeping nil as nil.
func cloneStrings(s []string) []string {
	if s == nil {
		return nil
	}
	return append([]string{}, s...)
}

// checkCeilings rejects a ceiling that no zero-fee transaction could fit: the
// smallest transaction carries one message of the type with the smallest
// figure.
func checkCeilings(opts Options, msgs []feeexempt.Message) error {
	if len(msgs) == 0 {
		return nil
	}
	minGas, minBytes := msgs[0], msgs[0]
	for _, m := range msgs[1:] {
		if m.MaxGas < minGas.MaxGas {
			minGas = m
		}
		if m.MaxBytes < minBytes.MaxBytes {
			minBytes = m
		}
	}
	if need := addSat(opts.BaseGas, minGas.MaxGas); opts.MaxGas != 0 && opts.MaxGas < need {
		return fmt.Errorf("fee-exempt options: max gas %d is below base gas %d + the smallest listed max gas %d (%s): no zero-fee transaction could fit", opts.MaxGas, opts.BaseGas, minGas.MaxGas, minGas.TypeURL)
	}
	if need := addSat(opts.BaseTxBytes, minBytes.MaxBytes); opts.MaxTxBytes != 0 && opts.MaxTxBytes < need {
		return fmt.Errorf("fee-exempt options: max tx bytes %d is below base tx bytes %d + the smallest listed max bytes %d (%s): no zero-fee transaction could fit", opts.MaxTxBytes, opts.BaseTxBytes, minBytes.MaxBytes, minBytes.TypeURL)
	}
	return nil
}

// Options returns the options the gate was built with. The caller owns the
// returned LegacyTypeURLs.
func (g *Gate) Options() Options {
	o := g.opts
	o.LegacyTypeURLs = cloneStrings(o.LegacyTypeURLs)
	return o
}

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
func (g *Gate) IsZeroFee(tx sdk.Tx) bool {
	msgs := tx.GetMsgs()
	if len(msgs) == 0 {
		return false
	}
	for _, msg := range msgs {
		if !g.IsFeeExempt(sdk.MsgTypeURL(msg)) {
			return false
		}
	}
	feeTx, ok := tx.(sdk.FeeTx)
	return ok && feeTx.GetFee().IsZero()
}

// IsFeeExempt reports whether typeURL is one of the gate's fee-exempt
// message types. A module can use it when the app starts to refuse to run if
// a message it expects to be fee-exempt is not. It reads no stored state.
func (g *Gate) IsFeeExempt(typeURL string) bool {
	_, ok := g.routes[typeURL]
	return ok
}

// FeeChecker wraps a TxFeeChecker: zero-fee transactions clear with no fee
// and zero priority, and everything else goes to the delegate (for example
// evmante.NewDynamicFeeChecker). The delegate must not be nil.
func (g *Gate) FeeChecker(delegate ante.TxFeeChecker) ante.TxFeeChecker {
	if delegate == nil {
		panic("fee-exempt FeeChecker requires a non-nil delegate")
	}
	return func(ctx sdk.Context, tx sdk.Tx) (sdk.Coins, int64, error) {
		if g.IsZeroFee(tx) {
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
	if d.gate.IsZeroFee(tx) {
		return next(ctx, tx, simulate)
	}
	return d.wrapped.AnteHandle(ctx, tx, simulate, next)
}

// Limits are the gas and size limits on one zero-fee transaction, with how
// each was reached.
type Limits struct {
	// Gas is BaseGas + MsgGas, or Options.MaxGas if that is set and smaller.
	// When Legacy is true it is Options.LegacyGas instead, which is larger.
	Gas uint64
	// MsgGas is the sum of the messages' MaxGas.
	MsgGas uint64
	// Legacy is true when the legacy exception raised Gas: every message is
	// of a legacy type and Options.LegacyGas is above the limit the
	// transaction would otherwise have.
	Legacy bool
	// Bytes is BaseTxBytes + MsgBytes, or Options.MaxTxBytes if that is set
	// and smaller.
	Bytes uint64
	// MsgBytes is the sum of the messages' MaxBytes.
	MsgBytes uint64
}

// LimitsFor computes the gas and size limits on a zero-fee transaction
// carrying msgs. Sums saturate at the largest uint64 rather than wrap. A
// message that is not listed adds nothing; IsZeroFee admits none.
//
// With the legacy exception on, a transaction of at least one message whose
// every message is of a legacy type has a gas limit of the larger of its own
// and Options.LegacyGas. Nothing else differs: the size limit is the same for
// every transaction.
func (g *Gate) LimitsFor(msgs []sdk.Msg) Limits {
	var l Limits
	allLegacy := len(msgs) > 0 && len(g.legacy) > 0
	for _, msg := range msgs {
		url := sdk.MsgTypeURL(msg)
		r := g.routes[url]
		l.MsgGas = addSat(l.MsgGas, r.message.MaxGas)
		l.MsgBytes = addSat(l.MsgBytes, r.message.MaxBytes)
		if _, ok := g.legacy[url]; !ok {
			allLegacy = false
		}
	}
	l.Gas = ceiling(addSat(g.opts.BaseGas, l.MsgGas), g.opts.MaxGas)
	if allLegacy && g.opts.LegacyGas > l.Gas {
		l.Gas, l.Legacy = g.opts.LegacyGas, true
	}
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

// limitReason says how a limit was reached, for an error message: the base
// figure plus the messages' figures, or the chain's ceiling when that is set
// and smaller. baseName and msgName name the two figures, e.g. "base gas"
// and "max gas".
func limitReason(baseName, msgName string, base, msgs, max uint64, n int) string {
	sum := fmt.Sprintf("%s %d + %s %d of its %d msgs", baseName, base, msgName, msgs, n)
	if max != 0 && max < addSat(base, msgs) {
		return fmt.Sprintf("the chain's ceiling (%s is larger)", sum)
	}
	return sum
}

// MsgSize is the length of the message's own protobuf encoding as this
// binary re-encodes the decoded message (gogoproto's Size). It does not count
// the Any that wraps the message in the transaction body (the type URL and
// the field tags and lengths).
//
// It is one of the two sizes the message size limit checks. The other is the
// message's bytes as sent (the value of its Any in the transaction bytes),
// which also counts what the decoder drops or shortens: an unknown field, or
// a varint written longer than it needs. A message must be within its type's
// MaxBytes by both.
func MsgSize(msg sdk.Msg) uint64 {
	return uint64(gogoproto.Size(msg))
}

// sentMsg is one message of a transaction as it was sent: the type URL and
// the value of its Any in the transaction body.
type sentMsg struct {
	typeURL string
	value   []byte
}

// Field numbers of TxRaw.body_bytes, TxBody.messages, Any.type_url and
// Any.value (cosmos.tx.v1beta1 and google.protobuf).
const (
	txRawBodyField  = 1
	txBodyMsgsField = 1
	anyTypeURLField = 1
	anyValueField   = 2
)

// msgsAsSent reads the messages of a transaction from its bytes as sent
// (TxRaw), without decoding them. The SDK's decoder re-encodes every message
// when it unpacks it, so the decoded transaction does not hold these bytes.
// It reads the fields the way the generated decoders do: a repeated
// field's occurrences in order, and for a singular field the last occurrence.
func msgsAsSent(txBytes []byte) ([]sentMsg, error) {
	var body []byte
	if err := walkFields(txBytes, func(num protowire.Number, v []byte) {
		if num == txRawBodyField {
			body = v
		}
	}, txRawBodyField); err != nil {
		return nil, fmt.Errorf("tx raw: %w", err)
	}
	var msgs []sentMsg
	var anyErr error
	if err := walkFields(body, func(num protowire.Number, v []byte) {
		if num != txBodyMsgsField || anyErr != nil {
			return
		}
		var m sentMsg
		anyErr = walkFields(v, func(num protowire.Number, v []byte) {
			switch num {
			case anyTypeURLField:
				m.typeURL = string(v)
			case anyValueField:
				m.value = v
			}
		}, anyTypeURLField, anyValueField)
		msgs = append(msgs, m)
	}, txBodyMsgsField); err != nil {
		return nil, fmt.Errorf("tx body: %w", err)
	}
	if anyErr != nil {
		return nil, fmt.Errorf("tx body message: %w", anyErr)
	}
	return msgs, nil
}

// walkFields calls fn with the value of every bytes-typed field of the
// message encoded in bz, in order, and skips the others. A field listed in
// bytesFields that does not have the bytes wire type is an error.
func walkFields(bz []byte, fn func(protowire.Number, []byte), bytesFields ...protowire.Number) error {
	for len(bz) > 0 {
		num, typ, n := protowire.ConsumeTag(bz)
		if n < 0 {
			return protowire.ParseError(n)
		}
		bz = bz[n:]
		if typ != protowire.BytesType {
			for _, f := range bytesFields {
				if f == num {
					return fmt.Errorf("field %d has wire type %d, not bytes", num, typ)
				}
			}
			n = protowire.ConsumeFieldValue(num, typ, bz)
			if n < 0 {
				return protowire.ParseError(n)
			}
			bz = bz[n:]
			continue
		}
		v, n := protowire.ConsumeBytes(bz)
		if n < 0 {
			return protowire.ParseError(n)
		}
		fn(num, v)
		bz = bz[n:]
	}
	return nil
}

// errNoTxBytes is returned when a zero-fee transaction carries no
// transaction bytes to read its messages from.
var errNoTxBytes = errors.New("no transaction bytes")

// CapsDecorator returns the decorator that rejects a zero-fee transaction
// over any of its four limits:
//
//   - quantity: for each message type, the number of messages of that type
//     is at most its MaxPerTx;
//   - message size: each message is at most its type's MaxBytes, both as
//     sent (the value of its Any in the transaction bytes) and as this
//     binary re-encodes it (MsgSize);
//   - transaction gas: the declared gas is at most LimitsFor(msgs).Gas,
//     which the legacy exception (Options.LegacyGas) may raise;
//   - transaction size: the transaction bytes are at most
//     LimitsFor(msgs).Bytes. It applies whenever the transaction bytes are
//     present, which in this SDK includes simulation. A simulated
//     transaction usually lacks its real signature, so one just under the
//     limit in simulation can be over it once signed.
//
// To measure messages as sent it reads them from the transaction bytes. A
// zero-fee transaction whose bytes are missing, cannot be read, or do not
// hold the same messages in the same order as the decoded transaction is
// rejected (ErrTxDecode).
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
	if !d.gate.IsZeroFee(tx) {
		return next(ctx, tx, simulate)
	}
	// IsZeroFee is true only for an sdk.FeeTx.
	feeTx := tx.(sdk.FeeTx)
	msgs := tx.GetMsgs()

	sent, err := sentMsgsFor(ctx.TxBytes(), msgs)
	if err != nil {
		return refuse(ctx, simulate, RefusedTxDecode, "", rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrTxDecode, "zero-fee tx: cannot measure its msgs as sent: %s", err))
	}

	// counts is used for lookups only and is never iterated; the messages
	// are walked in order, so the order of a map cannot reach an error.
	counts := make(map[string]uint64)
	for i, msg := range msgs {
		url := sdk.MsgTypeURL(msg)
		m := d.gate.routes[url].message
		counts[url]++
		if counts[url] > m.MaxPerTx {
			return refuse(ctx, simulate, RefusedTooManyMsgs, url, rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrTooManySignatures, "zero-fee tx carries more than %d %s msgs: max per tx of the type is %d", m.MaxPerTx, url, m.MaxPerTx))
		}
		if size := max(uint64(len(sent[i].value)), MsgSize(msg)); size > m.MaxBytes {
			return refuse(ctx, simulate, RefusedMsgTooLarge, url, rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrTxTooLarge, "zero-fee tx msg %d (%s) is %d bytes: max bytes of the type is %d", i, url, size, m.MaxBytes))
		}
	}

	l := d.gate.LimitsFor(msgs)
	if feeTx.GetGas() > l.Gas {
		why := limitReason("base gas", "max gas", d.gate.opts.BaseGas, l.MsgGas, d.gate.opts.MaxGas, len(msgs))
		if l.Legacy {
			why = fmt.Sprintf("the legacy gas for old node software (%s is smaller)", why)
		}
		return refuse(ctx, simulate, RefusedGasLimit, "", rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrInvalidGasLimit, "zero-fee tx declares %d gas, its limit is %d: %s", feeTx.GetGas(), l.Gas, why))
	}
	// The size limit applies whenever the transaction bytes are present; in
	// this SDK every mode, simulation included, carries them. Empty bytes
	// are never over the limit (and the messages check above has already
	// rejected a zero-fee transaction without them).
	if size := uint64(len(ctx.TxBytes())); size > l.Bytes {
		return refuse(ctx, simulate, RefusedTxTooLarge, "", rejected(ctx, simulate), errorsmod.Wrapf(errortypes.ErrTxTooLarge, "zero-fee tx is %d bytes, its limit is %d: %s", size, l.Bytes,
			limitReason("base tx bytes", "max bytes", d.gate.opts.BaseTxBytes, l.MsgBytes, d.gate.opts.MaxTxBytes, len(msgs))))
	}

	return next(ctx, tx, simulate)
}

// sentMsgsFor reads the messages of txBytes as sent and checks that they are
// msgs: as many, of the same types, in the same order.
func sentMsgsFor(txBytes []byte, msgs []sdk.Msg) ([]sentMsg, error) {
	if len(txBytes) == 0 {
		return nil, errNoTxBytes
	}
	sent, err := msgsAsSent(txBytes)
	if err != nil {
		return nil, err
	}
	if len(sent) != len(msgs) {
		return nil, fmt.Errorf("the tx bytes hold %d msgs, the decoded tx %d", len(sent), len(msgs))
	}
	for i, msg := range msgs {
		if url := sdk.MsgTypeURL(msg); sent[i].typeURL != url {
			return nil, fmt.Errorf("msg %d is %s in the tx bytes and %s decoded", i, sent[i].typeURL, url)
		}
	}
	return sent, nil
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
//
// When every message passes, it marks the context it passes to next, so
// that feeexempt.Admitted is true for the rest of the transaction, message
// handlers included. For any other transaction, one that pays a fee, mixes
// listed and other messages, or that it rejects, it clears the mark on the
// context it passes to next or returns, even if the incoming context
// carried one.
func (g *Gate) AdmissionDecorator() sdk.AnteDecorator {
	return admissionDecorator{gate: g}
}

type admissionDecorator struct {
	gate *Gate
}

func (d admissionDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	// unmarked is ctx with the mark cleared. Everything but an admitted
	// transaction goes on with it, so whether a transaction is marked never
	// depends on the context the caller passed in, and an admission check
	// never sees a mark left on that context.
	unmarked := ctx.WithValue(admitted.Key(), false)
	if !d.gate.IsZeroFee(tx) {
		return next(unmarked, tx, simulate)
	}

	for _, msg := range tx.GetMsgs() {
		url := sdk.MsgTypeURL(msg)
		r, ok := d.gate.routes[url]
		if !ok {
			// Unreachable: IsZeroFee admits only routed messages. Kept so a
			// future change to IsZeroFee fails closed rather than open.
			return refuse(ctx, simulate, RefusedNoRoute, "", unmarked, errorsmod.Wrapf(errortypes.ErrUnknownRequest, "no fee-exempt admission registered for %s", url))
		}
		if err := r.admission.AdmitFeeExempt(unmarked, msg); err != nil {
			return refuse(ctx, simulate, RefusedAdmission, url, unmarked, err)
		}
	}

	// Every message passed its admission check: mark the transaction as
	// admitted for the rest of the ante chain and the message handlers
	// (feeexempt.Admitted). sdk.Context is a value, so the caller's ctx is
	// not changed.
	recordAdmitted(ctx, simulate, tx.GetMsgs())
	return next(unmarked.WithValue(admitted.Key(), true), tx, simulate)
}
