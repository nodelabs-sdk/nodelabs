package ante_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
	protov2 "google.golang.org/protobuf/proto"

	storetypes "cosmossdk.io/store/types"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/testutil/testdata"
	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
	txtypes "github.com/cosmos/cosmos-sdk/types/tx"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
)

// fakeTx is a minimal sdk.FeeTx for exercising the gate. The caps decorator
// also reads a zero-fee transaction's messages from the transaction bytes in
// the context; txCtx and encodeTx give it bytes that hold the same messages.
type fakeTx struct {
	msgs []sdk.Msg
	fee  sdk.Coins
	gas  uint64
}

func (t fakeTx) GetMsgs() []sdk.Msg                    { return t.msgs }
func (t fakeTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }
func (t fakeTx) GetGas() uint64                        { return t.gas }
func (t fakeTx) GetFee() sdk.Coins                     { return t.fee }
func (t fakeTx) FeePayer() []byte                      { return nil }
func (t fakeTx) FeeGranter() []byte                    { return nil }

// The tests use SDK message types so that they do not depend on any module
// of this repository: exemptMsg and otherExemptMsg are listed, paidMsg is
// not.
var (
	exemptMsg      sdk.Msg = &testdata.TestMsg{}
	otherExemptMsg sdk.Msg = &banktypes.MsgMultiSend{}
	paidMsg        sdk.Msg = &banktypes.MsgSend{}
)

func listed(msg sdk.Msg) feeexempt.Message {
	return feeexempt.Message{TypeURL: sdk.MsgTypeURL(msg), MaxGas: 100_000, MaxBytes: 1_000, MaxPerTx: 10}
}

// defaultOpts are the options the tests run under. With listed()'s figures
// (100,000 gas, 1,000 bytes) one msg is limited by the sums (150,000 gas,
// 1,200 bytes) and ten msgs by the gas ceiling (700,000) and the size sum
// (10,200 bytes).
var defaultOpts = feeexemptante.Options{BaseGas: 50_000, BaseTxBytes: 200, MaxGas: 700_000, MaxTxBytes: 50_000}

type recordingAdmission struct {
	seen []string
	err  error
}

func (r *recordingAdmission) AdmitFeeExempt(_ context.Context, msg sdk.Msg) error {
	r.seen = append(r.seen, sdk.MsgTypeURL(msg))
	return r.err
}

func newGate(t *testing.T, opts feeexemptante.Options, adm feeexemptante.Admission) *feeexemptante.Gate {
	t.Helper()
	g, err := feeexemptante.NewGate(opts, feeexemptante.Registration{
		Messages:  []feeexempt.Message{listed(exemptMsg)},
		Admission: adm,
	})
	require.NoError(t, err)
	return g
}

// bareCtx is an empty context for decorators that touch no store.
func bareCtx() sdk.Context { return sdk.Context{}.WithContext(context.Background()) }

func passthrough(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) { return ctx, nil }

// anysOf wraps msgs in Anys as a client does, with their honest encodings.
func anysOf(t *testing.T, msgs []sdk.Msg) []*codectypes.Any {
	t.Helper()
	anys := make([]*codectypes.Any, len(msgs))
	for i, msg := range msgs {
		a, err := codectypes.NewAnyWithValue(msg)
		require.NoError(t, err)
		// A plain Any, so that the bytes encoded are Value as set.
		anys[i] = &codectypes.Any{TypeUrl: a.TypeUrl, Value: a.Value}
	}
	return anys
}

// encodeTx encodes a TxRaw whose body holds anys. With size non-zero it pads
// the TxRaw with signatures so that it is exactly size bytes.
func encodeTx(t *testing.T, anys []*codectypes.Any, size uint64) []byte {
	t.Helper()
	body, err := (&txtypes.TxBody{Messages: anys}).Marshal()
	require.NoError(t, err)
	raw := txtypes.TxRaw{BodyBytes: body}
	bz, err := raw.Marshal()
	require.NoError(t, err)
	if size == 0 {
		return bz
	}
	// A signature of p bytes adds a one-byte tag, its length and p; an
	// empty second signature adds two bytes, which covers the sizes a
	// single signature skips where its length takes one more byte.
	for _, extra := range [][]byte{nil, {}} {
		for p := 0; uint64(len(bz)+1+protowire.SizeBytes(p)) <= size; p++ {
			sigs := [][]byte{make([]byte, p)}
			if extra != nil {
				sigs = append(sigs, extra)
			}
			raw.Signatures = sigs
			if uint64(raw.Size()) == size {
				out, err := raw.Marshal()
				require.NoError(t, err)
				return out
			}
		}
	}
	t.Fatalf("cannot encode a tx of %d bytes from a body of %d", size, len(body))
	return nil
}

// txCtx is a context whose transaction bytes hold msgs, honestly encoded,
// padded to size bytes when size is non-zero.
func txCtx(t *testing.T, msgs []sdk.Msg, size uint64) sdk.Context {
	t.Helper()
	return bareCtx().WithTxBytes(encodeTx(t, anysOf(t, msgs), size))
}

func TestNewGateRejectsBadInput(t *testing.T) {
	adm := &recordingAdmission{}
	url := sdk.MsgTypeURL(exemptMsg)
	noBaseGas, noBaseBytes := defaultOpts, defaultOpts
	noBaseGas.BaseGas, noBaseBytes.BaseTxBytes = 0, 0

	tests := []struct {
		name string
		opts feeexemptante.Options
		regs []feeexemptante.Registration
		want string
	}{
		{"zero base gas", noBaseGas, []feeexemptante.Registration{{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: adm}}, "base gas must be positive"},
		{"zero base tx bytes", noBaseBytes, []feeexemptante.Registration{{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: adm}}, "base tx bytes must be positive"},
		{"no admission check", defaultOpts, []feeexemptante.Registration{{Messages: []feeexempt.Message{listed(exemptMsg)}}}, "no admission check"},
		{"no messages", defaultOpts, []feeexemptante.Registration{{Admission: adm}}, "lists no messages"},
		{"empty type URL", defaultOpts, []feeexemptante.Registration{{Messages: []feeexempt.Message{{MaxGas: 1, MaxBytes: 1, MaxPerTx: 1}}, Admission: adm}}, "empty type URL"},
		{"zero max gas", defaultOpts, []feeexemptante.Registration{{Messages: []feeexempt.Message{{TypeURL: url, MaxBytes: 1, MaxPerTx: 1}}, Admission: adm}}, "max gas must be positive"},
		{"zero max bytes", defaultOpts, []feeexemptante.Registration{{Messages: []feeexempt.Message{{TypeURL: url, MaxGas: 1, MaxPerTx: 1}}, Admission: adm}}, "max bytes must be positive"},
		{"zero max per tx", defaultOpts, []feeexemptante.Registration{{Messages: []feeexempt.Message{{TypeURL: url, MaxGas: 1, MaxBytes: 1}}, Admission: adm}}, "max per tx must be positive"},
		{"listed twice in one registration", defaultOpts, []feeexemptante.Registration{{Messages: []feeexempt.Message{listed(exemptMsg), listed(exemptMsg)}, Admission: adm}}, "listed twice"},
		{"listed by two registrations", defaultOpts, []feeexemptante.Registration{
			{Messages: []feeexempt.Message{listed(otherExemptMsg)}, Admission: adm},
			{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: adm},
			{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: &recordingAdmission{}},
		}, "listed twice (registrations 1 and 2)"},
		{"type URL without a leading slash", defaultOpts, []feeexemptante.Registration{{Messages: []feeexempt.Message{{TypeURL: strings.TrimPrefix(url, "/"), MaxGas: 1, MaxBytes: 1, MaxPerTx: 1}}, Admission: adm}}, `must start with "/"`},
		// listed() gives 100,000 gas and 1,000 bytes; the base figures are
		// 50,000 gas and 200 bytes. The smallest transaction needs 150,000
		// gas and 1,200 bytes.
		{"gas ceiling no tx fits", ceilings(149_999, 0), []feeexemptante.Registration{{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: adm}},
			"max gas 149999 is below base gas 50000 + the smallest listed max gas 100000 (" + url + "): no zero-fee transaction could fit"},
		{"size ceiling no tx fits", ceilings(0, 1_199), []feeexemptante.Registration{{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: adm}},
			"max tx bytes 1199 is below base tx bytes 200 + the smallest listed max bytes 1000 (" + url + "): no zero-fee transaction could fit"},
		// The smallest figure of any listed type is what counts.
		{"gas ceiling below the smallest of two", ceilings(59_999, 0), []feeexemptante.Registration{{Messages: []feeexempt.Message{listed(exemptMsg), small(otherExemptMsg)}, Admission: adm}},
			"the smallest listed max gas 10000 (" + sdk.MsgTypeURL(otherExemptMsg) + ")"},
		{"size ceiling below the smallest of two", ceilings(0, 299), []feeexemptante.Registration{{Messages: []feeexempt.Message{listed(exemptMsg), small(otherExemptMsg)}, Admission: adm}},
			"the smallest listed max bytes 100 (" + sdk.MsgTypeURL(otherExemptMsg) + ")"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := feeexemptante.NewGate(tc.opts, tc.regs...)
			require.ErrorContains(t, err, tc.want)
		})
	}

	// The ceilings are optional.
	_, err := feeexemptante.NewGate(feeexemptante.Options{BaseGas: 1, BaseTxBytes: 1}, feeexemptante.Registration{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: adm})
	require.NoError(t, err)

	// A ceiling that exactly fits the smallest transaction is accepted.
	_, err = feeexemptante.NewGate(ceilings(150_000, 1_200), feeexemptante.Registration{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: adm})
	require.NoError(t, err)
	_, err = feeexemptante.NewGate(ceilings(60_000, 300), feeexemptante.Registration{Messages: []feeexempt.Message{listed(exemptMsg), small(otherExemptMsg)}, Admission: adm})
	require.NoError(t, err)
}

// ceilings is defaultOpts with the given ceilings.
func ceilings(gas, bytes uint64) feeexemptante.Options {
	o := defaultOpts
	o.MaxGas, o.MaxTxBytes = gas, bytes
	return o
}

// small is a listed entry with figures smaller than listed()'s.
func small(msg sdk.Msg) feeexempt.Message {
	return feeexempt.Message{TypeURL: sdk.MsgTypeURL(msg), MaxGas: 10_000, MaxBytes: 100, MaxPerTx: 1}
}

func TestGateMessagesMergedAndSorted(t *testing.T) {
	a, b := &recordingAdmission{}, &recordingAdmission{}
	g, err := feeexemptante.NewGate(defaultOpts,
		feeexemptante.Registration{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: a},
		feeexemptante.Registration{Messages: []feeexempt.Message{listed(otherExemptMsg)}, Admission: b},
	)
	require.NoError(t, err)

	want := []feeexempt.Message{listed(otherExemptMsg), listed(exemptMsg)} // "/cosmos.bank..." < "/testpb..."
	require.Equal(t, want, g.Messages())
	require.Equal(t, defaultOpts, g.Options())

	// The caller owns the returned slice.
	got := g.Messages()
	got[0].MaxGas = 1
	require.Equal(t, want, g.Messages())
}

func TestIsZeroFee(t *testing.T) {
	g := newGate(t, defaultOpts, &recordingAdmission{})
	fee := sdk.NewCoins(sdk.NewInt64Coin("stake", 1))

	tests := []struct {
		name string
		tx   sdk.Tx
		want bool
	}{
		{name: "listed msgs, zero fee", tx: fakeTx{msgs: []sdk.Msg{exemptMsg, exemptMsg}}, want: true},
		{name: "listed msg, non-zero fee", tx: fakeTx{msgs: []sdk.Msg{exemptMsg}, fee: fee}, want: false},
		{name: "unlisted msg, zero fee", tx: fakeTx{msgs: []sdk.Msg{paidMsg}}, want: false},
		{name: "mixed msgs, zero fee", tx: fakeTx{msgs: []sdk.Msg{exemptMsg, paidMsg}}, want: false},
		{name: "no msgs", tx: fakeTx{}, want: false},
		{name: "not a fee tx", tx: notFeeTx{fakeTx{msgs: []sdk.Msg{exemptMsg}}}, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, g.IsZeroFee(tc.tx))
		})
	}
}

func TestFeeChecker(t *testing.T) {
	g := newGate(t, defaultOpts, &recordingAdmission{})
	delegated := errors.New("delegated")
	checker := g.FeeChecker(func(sdk.Context, sdk.Tx) (sdk.Coins, int64, error) {
		return nil, 0, delegated
	})

	// Zero-fee txs clear with no fee and zero priority.
	fee, priority, err := checker(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg}})
	require.NoError(t, err)
	require.True(t, fee.IsZero())
	require.Zero(t, priority)

	// Everything else is delegated.
	_, _, err = checker(bareCtx(), fakeTx{msgs: []sdk.Msg{paidMsg}})
	require.ErrorIs(t, err, delegated)

	// A zero-fee tx with a paid msg is not zero-fee: it is delegated (and
	// will fail the real fee floor).
	_, _, err = checker(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg, paidMsg}})
	require.ErrorIs(t, err, delegated)

	require.Panics(t, func() { g.FeeChecker(nil) })
}

type failingDecorator struct{}

func (failingDecorator) AnteHandle(ctx sdk.Context, _ sdk.Tx, _ bool, _ sdk.AnteHandler) (sdk.Context, error) {
	return ctx, errors.New("wrapped decorator ran")
}

func TestSkipIfZeroFee(t *testing.T) {
	g := newGate(t, defaultOpts, &recordingAdmission{})
	d := g.SkipIfZeroFee(failingDecorator{})

	// Zero-fee txs skip the wrapped decorator.
	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg}}, false, passthrough)
	require.NoError(t, err)

	// Paid txs run it.
	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{paidMsg}}, false, passthrough)
	require.ErrorContains(t, err, "wrapped decorator ran")
}

func msgsOf(n int) []sdk.Msg {
	msgs := make([]sdk.Msg, n)
	for i := range msgs {
		msgs[i] = exemptMsg
	}
	return msgs
}

// TestCapsDecoratorBoundaries: at the limit passes and one over fails, for
// transaction gas and transaction size, for one msg and for ten, with and
// without the chain's ceilings. With defaultOpts one msg is limited by base +
// figures and ten msgs by the gas ceiling (and the size sum); a tight size
// ceiling limits ten msgs' size too. Every way a limit is reached is covered,
// and the error says which one applied.
func TestCapsDecoratorBoundaries(t *testing.T) {
	noCeilings := feeexemptante.Options{BaseGas: defaultOpts.BaseGas, BaseTxBytes: defaultOpts.BaseTxBytes}
	tightBytes := defaultOpts
	tightBytes.MaxTxBytes = 5_000

	tests := []struct {
		name       string
		opts       feeexemptante.Options
		n          int
		gas, bytes uint64
		gasWhy     string
		bytesWhy   string
	}{
		{"one msg", defaultOpts, 1, 150_000, 1_200,
			"its limit is 150000: base gas 50000 + max gas 100000 of its 1 msgs",
			"its limit is 1200: base tx bytes 200 + max bytes 1000 of its 1 msgs"},
		{"ten msgs", defaultOpts, 10, 700_000, 10_200,
			"its limit is 700000: the chain's ceiling (base gas 50000 + max gas 1000000 of its 10 msgs is larger)",
			"its limit is 10200: base tx bytes 200 + max bytes 10000 of its 10 msgs"},
		{"ten msgs, size ceiling", tightBytes, 10, 700_000, 5_000,
			"its limit is 700000: the chain's ceiling",
			"its limit is 5000: the chain's ceiling (base tx bytes 200 + max bytes 10000 of its 10 msgs is larger)"},
		{"one msg, no ceilings", noCeilings, 1, 150_000, 1_200,
			"its limit is 150000: base gas 50000 + max gas 100000 of its 1 msgs",
			"its limit is 1200: base tx bytes 200 + max bytes 1000 of its 1 msgs"},
		{"ten msgs, no ceilings", noCeilings, 10, 1_050_000, 10_200,
			"its limit is 1050000: base gas 50000 + max gas 1000000 of its 10 msgs",
			"its limit is 10200: base tx bytes 200 + max bytes 10000 of its 10 msgs"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := newGate(t, tc.opts, &recordingAdmission{})
			d := g.CapsDecorator()
			msgs := msgsOf(tc.n)
			l := g.LimitsFor(msgs)
			require.Equal(t, tc.gas, l.Gas)
			require.Equal(t, tc.bytes, l.Bytes)

			// Gas: at the limit, one over.
			_, err := d.AnteHandle(txCtx(t, msgs, 0), fakeTx{msgs: msgs, gas: tc.gas}, false, passthrough)
			require.NoError(t, err)
			_, err = d.AnteHandle(txCtx(t, msgs, 0), fakeTx{msgs: msgs, gas: tc.gas + 1}, false, passthrough)
			require.ErrorIs(t, err, errortypes.ErrInvalidGasLimit)
			require.ErrorContains(t, err, tc.gasWhy)

			// Size: at the limit, one over, in either mode: the size check
			// applies whenever the transaction bytes are present,
			// simulation included.
			for _, simulate := range []bool{false, true} {
				_, err = d.AnteHandle(txCtx(t, msgs, tc.bytes), fakeTx{msgs: msgs}, simulate, passthrough)
				require.NoError(t, err)
				_, err = d.AnteHandle(txCtx(t, msgs, tc.bytes+1), fakeTx{msgs: msgs}, simulate, passthrough)
				require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
				require.ErrorContains(t, err, tc.bytesWhy)
			}
		})
	}

	d := newGate(t, defaultOpts, &recordingAdmission{}).CapsDecorator()

	// A paid tx is not limited at all.
	_, err := d.AnteHandle(bareCtx().WithTxBytes(make([]byte, 1_000_000)), fakeTx{msgs: []sdk.Msg{paidMsg}, gas: 1 << 40}, false, passthrough)
	require.NoError(t, err)
}

// sized is a listed message whose own encoding is exactly n bytes (n at
// least 2 and under 130: a one-byte tag, a one-byte length, the signer).
func sized(n int) sdk.Msg {
	return &testdata.TestMsg{Signers: []string{strings.Repeat("s", n-2)}}
}

// quantityGate lists exemptMsg up to three a transaction and otherExemptMsg
// once, with 100-byte messages, so that neither the gas nor the size limit
// is reached by the quantity tests.
func quantityGate(t *testing.T) *feeexemptante.Gate {
	t.Helper()
	g, err := feeexemptante.NewGate(defaultOpts, feeexemptante.Registration{
		Messages: []feeexempt.Message{
			{TypeURL: sdk.MsgTypeURL(exemptMsg), MaxGas: 10_000, MaxBytes: 100, MaxPerTx: 3},
			{TypeURL: sdk.MsgTypeURL(otherExemptMsg), MaxGas: 10_000, MaxBytes: 100, MaxPerTx: 1},
		},
		Admission: &recordingAdmission{},
	})
	require.NoError(t, err)
	return g
}

// TestCapsDecoratorQuantity: for each message type, its MaxPerTx passes and
// one more fails; a transaction mixing types counts each type on its own;
// there is no limit on the total number of messages beyond the types'.
func TestCapsDecoratorQuantity(t *testing.T) {
	d := quantityGate(t).CapsDecorator()
	e, o := sized(10), otherExemptMsg
	exemptURL, otherURL := sdk.MsgTypeURL(exemptMsg), sdk.MsgTypeURL(otherExemptMsg)

	tests := []struct {
		name string
		msgs []sdk.Msg
		want string // empty: accepted
	}{
		{"one type at its limit", []sdk.Msg{e, e, e}, ""},
		{"one type over its limit", []sdk.Msg{e, e, e, e}, "zero-fee tx carries more than 3 " + exemptURL + " msgs: max per tx of the type is 3"},
		{"a type of one at its limit", []sdk.Msg{o}, ""},
		{"a type of one over its limit", []sdk.Msg{o, o}, "zero-fee tx carries more than 1 " + otherURL + " msgs: max per tx of the type is 1"},
		{"mixed, each at its limit", []sdk.Msg{e, o, e, e}, ""},
		{"mixed, one type over", []sdk.Msg{o, e, e, e, e}, "more than 3 " + exemptURL},
		{"mixed, the other type over", []sdk.Msg{e, o, e, o}, "more than 1 " + otherURL},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := d.AnteHandle(txCtx(t, tc.msgs, 0), fakeTx{msgs: tc.msgs}, false, passthrough)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, errortypes.ErrTooManySignatures)
			require.ErrorContains(t, err, tc.want)
		})
	}

	// A paid transaction is not limited.
	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{o, o, o}, fee: sdk.NewCoins(sdk.NewInt64Coin("stake", 1))}, false, passthrough)
	require.NoError(t, err)
}

// TestCapsDecoratorMessageSize: a message of its type's MaxBytes passes and
// one byte more fails, alone and beside others, and one oversized message is
// rejected in a transaction whose total size is under its limit: size is not
// pooled across messages.
func TestCapsDecoratorMessageSize(t *testing.T) {
	d := quantityGate(t).CapsDecorator()
	require.Equal(t, uint64(100), feeexemptante.MsgSize(sized(100)))
	require.Equal(t, uint64(101), feeexemptante.MsgSize(sized(101)))
	url := sdk.MsgTypeURL(exemptMsg)

	one := func(m sdk.Msg) []sdk.Msg { return []sdk.Msg{m} }
	_, err := d.AnteHandle(txCtx(t, one(sized(100)), 0), fakeTx{msgs: one(sized(100))}, false, passthrough)
	require.NoError(t, err)
	_, err = d.AnteHandle(txCtx(t, one(sized(101)), 0), fakeTx{msgs: one(sized(101))}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
	require.ErrorContains(t, err, "zero-fee tx msg 0 ("+url+") is 101 bytes: max bytes of the type is 100")

	three := []sdk.Msg{sized(10), sized(100), sized(100)}
	_, err = d.AnteHandle(txCtx(t, three, 0), fakeTx{msgs: three}, false, passthrough)
	require.NoError(t, err)

	// The transaction's size limit is 200 + 3 x 100 = 500 bytes. The second
	// message takes 101 of them in a transaction of 300 bytes, well under
	// 500, and is still rejected.
	mid := []sdk.Msg{sized(10), sized(101), sized(10)}
	l := quantityGate(t).LimitsFor(mid)
	require.Equal(t, uint64(500), l.Bytes)
	_, err = d.AnteHandle(txCtx(t, mid, 300), fakeTx{msgs: mid}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
	require.ErrorContains(t, err, "zero-fee tx msg 1 ("+url+") is 101 bytes: max bytes of the type is 100")

	// The message size check applies under simulation too.
	_, err = d.AnteHandle(txCtx(t, one(sized(101)), 0), fakeTx{msgs: one(sized(101))}, true, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
}

// TestCapsDecoratorMessageSizeAsSent: a message is measured both by its
// bytes as sent (the value of its Any in the transaction bytes) and by its
// re-encoding, and is rejected if either is over its type's MaxBytes. Bytes
// the decoder drops (an unknown field) or shortens (a varint written longer
// than it needs) count.
func TestCapsDecoratorMessageSizeAsSent(t *testing.T) {
	d := quantityGate(t).CapsDecorator()
	url := sdk.MsgTypeURL(exemptMsg)

	// withValue is a context whose transaction holds msg's Any with value
	// as the message's bytes as sent.
	withValue := func(value []byte) sdk.Context {
		return bareCtx().WithTxBytes(encodeTx(t, []*codectypes.Any{{TypeUrl: url, Value: value}}, 0))
	}
	honest := func(m sdk.Msg) []byte { return anysOf(t, []sdk.Msg{m})[0].Value }
	// pad appends an unknown non-critical field (number 1024, which the
	// SDK's decoder accepts and drops) so that value is n bytes in all.
	pad := func(value []byte, n int) []byte {
		for k := 0; ; k++ {
			p := protowire.AppendTag(nil, 1024, protowire.BytesType)
			p = protowire.AppendBytes(p, make([]byte, k))
			if len(value)+len(p) == n {
				return append(append([]byte(nil), value...), p...)
			}
			require.Less(t, len(value)+len(p), n, "cannot pad to %d", n)
		}
	}

	// A 50-byte message padded to 100 bytes as sent passes; to 101, it is
	// rejected although its re-encoding is 50 bytes.
	msg := sized(50)
	require.Equal(t, uint64(50), feeexemptante.MsgSize(msg))
	_, err := d.AnteHandle(withValue(pad(honest(msg), 100)), fakeTx{msgs: []sdk.Msg{msg}}, false, passthrough)
	require.NoError(t, err)
	_, err = d.AnteHandle(withValue(pad(honest(msg), 101)), fakeTx{msgs: []sdk.Msg{msg}}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
	require.ErrorContains(t, err, "zero-fee tx msg 0 ("+url+") is 101 bytes: max bytes of the type is 100")

	// A 100-byte message whose one length prefix is written in two bytes
	// instead of one is 101 bytes as sent.
	msg = sized(100)
	value := honest(msg)
	require.Equal(t, byte(0x0a), value[0]) // field 1, bytes
	require.Equal(t, byte(98), value[1])   // length 98, one byte
	overlong := append([]byte{0x0a, 98 | 0x80, 0x00}, value[2:]...)
	n, m := protowire.ConsumeVarint(overlong[1:])
	require.Equal(t, uint64(98), n)
	require.Equal(t, 2, m)
	_, err = d.AnteHandle(withValue(value), fakeTx{msgs: []sdk.Msg{msg}}, false, passthrough)
	require.NoError(t, err)
	_, err = d.AnteHandle(withValue(overlong), fakeTx{msgs: []sdk.Msg{msg}}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
	require.ErrorContains(t, err, "is 101 bytes: max bytes of the type is 100")

	// The re-encoding counts too: a message that decodes to more than its
	// bytes as sent is measured by the larger.
	_, err = d.AnteHandle(withValue(honest(sized(10))), fakeTx{msgs: []sdk.Msg{sized(101)}}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
	require.ErrorContains(t, err, "is 101 bytes")
}

// TestCapsDecoratorNeedsMsgsAsSent: a zero-fee transaction whose messages
// cannot be read from its bytes, or whose bytes hold other messages than the
// decoded transaction, is rejected (fail closed), in either mode.
func TestCapsDecoratorNeedsMsgsAsSent(t *testing.T) {
	d := quantityGate(t).CapsDecorator()
	e, o := sized(10), otherExemptMsg
	notBytes := protowire.AppendVarint(protowire.AppendTag(nil, 1, protowire.VarintType), 1)
	bodyNotBytes, err := (&txtypes.TxRaw{BodyBytes: notBytes}).Marshal()
	require.NoError(t, err)

	tests := []struct {
		name string
		ctx  sdk.Context
		msgs []sdk.Msg
		want string
	}{
		{"no tx bytes", bareCtx(), []sdk.Msg{e}, "no transaction bytes"},
		{"bytes that do not parse", bareCtx().WithTxBytes([]byte{0x0a, 0x05, 0x01}), []sdk.Msg{e}, "tx raw"},
		{"a body message field that is not bytes", bareCtx().WithTxBytes(bodyNotBytes), []sdk.Msg{e}, "tx body: field 1 has wire type 0, not bytes"},
		{"fewer msgs in the bytes", txCtx(t, []sdk.Msg{e}, 0), []sdk.Msg{e, e}, "the tx bytes hold 1 msgs, the decoded tx 2"},
		{"more msgs in the bytes", txCtx(t, []sdk.Msg{e, e}, 0), []sdk.Msg{e}, "the tx bytes hold 2 msgs, the decoded tx 1"},
		{"msgs out of order", txCtx(t, []sdk.Msg{o, e}, 0), []sdk.Msg{e, o}, "msg 0 is " + sdk.MsgTypeURL(o) + " in the tx bytes and " + sdk.MsgTypeURL(e) + " decoded"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, simulate := range []bool{false, true} {
				_, err := d.AnteHandle(tc.ctx, fakeTx{msgs: tc.msgs}, simulate, passthrough)
				require.ErrorIs(t, err, errortypes.ErrTxDecode)
				require.ErrorContains(t, err, "zero-fee tx: cannot measure its msgs as sent: "+tc.want)
			}
		})
	}

	// A paid transaction is not read.
	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{e}, fee: sdk.NewCoins(sdk.NewInt64Coin("stake", 1))}, false, passthrough)
	require.NoError(t, err)
}

// TestLimitsSaturate: sums of figures saturate rather than wrap.
func TestLimitsSaturate(t *testing.T) {
	huge := feeexempt.Message{TypeURL: sdk.MsgTypeURL(exemptMsg), MaxGas: math.MaxUint64, MaxBytes: math.MaxUint64, MaxPerTx: math.MaxUint64}
	reg := feeexemptante.Registration{Messages: []feeexempt.Message{huge}, Admission: &recordingAdmission{}}

	g, err := feeexemptante.NewGate(feeexemptante.Options{BaseGas: 1, BaseTxBytes: 1}, reg)
	require.NoError(t, err)
	l := g.LimitsFor(msgsOf(3))
	require.Equal(t, uint64(math.MaxUint64), l.MsgGas)
	require.Equal(t, uint64(math.MaxUint64), l.Gas)
	require.Equal(t, uint64(math.MaxUint64), l.MsgBytes)
	require.Equal(t, uint64(math.MaxUint64), l.Bytes)
	// A wrapped sum would be small and reject this; the saturated one
	// admits it.
	_, err = g.CapsDecorator().AnteHandle(txCtx(t, msgsOf(3), 0), fakeTx{msgs: msgsOf(3), gas: math.MaxUint64}, false, passthrough)
	require.NoError(t, err)

	// With ceilings, a gate needs a type small enough for some transaction
	// to fit them; a saturated sum of the huge type leaves them in force.
	reg.Messages = append(reg.Messages, small(otherExemptMsg))
	g, err = feeexemptante.NewGate(defaultOpts, reg)
	require.NoError(t, err)
	l = g.LimitsFor(msgsOf(3))
	require.Equal(t, defaultOpts.MaxGas, l.Gas, "a saturated sum leaves the ceiling in force")
	require.Equal(t, defaultOpts.MaxTxBytes, l.Bytes)
}

// notFeeTx is a transaction without a fee: not an sdk.FeeTx.
type notFeeTx struct{ fakeTx }

func (notFeeTx) GetFee() {}

// TestCapsRejectionGasMeter: on every rejection the caps decorator returns a
// context whose gas meter has a limit of zero, as SetUpContextDecorator does
// on its own early errors, so the result does not report the infinite gas
// meter's limit as gas_wanted. Under simulation, and at height zero, the
// meter is unmetered, as the SDK's SetGasMeter makes it.
func TestCapsRejectionGasMeter(t *testing.T) {
	g := newGate(t, defaultOpts, &recordingAdmission{})
	block := func(msgs []sdk.Msg, size uint64) sdk.Context {
		return txCtx(t, msgs, size).WithBlockHeight(5).WithGasMeter(storetypes.NewInfiniteGasMeter())
	}
	bigMsg := []sdk.Msg{&testdata.TestMsg{Signers: []string{strings.Repeat("s", 1_000)}}}
	tests := []struct {
		name string
		ctx  sdk.Context
		tx   sdk.Tx
		want error
	}{
		{"too many of a type", block(msgsOf(11), 0), fakeTx{msgs: msgsOf(11)}, errortypes.ErrTooManySignatures},
		{"msg over its size", block(bigMsg, 0), fakeTx{msgs: bigMsg}, errortypes.ErrTxTooLarge},
		{"gas over its limit", block(msgsOf(1), 0), fakeTx{msgs: msgsOf(1), gas: 150_001}, errortypes.ErrInvalidGasLimit},
		{"size over its limit", block(msgsOf(1), 1_201), fakeTx{msgs: msgsOf(1)}, errortypes.ErrTxTooLarge},
		{"msgs not readable as sent", block(msgsOf(1), 0).WithTxBytes(nil), fakeTx{msgs: msgsOf(1)}, errortypes.ErrTxDecode},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, err := g.CapsDecorator().AnteHandle(tc.ctx, tc.tx, false, passthrough)
			require.ErrorIs(t, err, tc.want)
			require.Equal(t, uint64(0), ctx.GasMeter().Limit())
			require.Equal(t, uint64(0), ctx.GasMeter().GasConsumed())

			ctx, err = g.CapsDecorator().AnteHandle(tc.ctx, tc.tx, true, passthrough)
			require.ErrorIs(t, err, tc.want)
			require.Equal(t, uint64(math.MaxUint64), ctx.GasMeter().Limit(), "simulation stays unmetered")
		})
	}

	// A transaction that is not an sdk.FeeTx is never zero-fee, so it passes
	// the caps decorator untouched (its own checks run later in the chain).
	ctx, err := g.CapsDecorator().AnteHandle(block(msgsOf(1), 0), notFeeTx{fakeTx{msgs: msgsOf(1)}}, false, passthrough)
	require.NoError(t, err)
	require.Equal(t, uint64(math.MaxUint64), ctx.GasMeter().Limit())

	// An accepted transaction keeps the context's gas meter.
	ctx, err = g.CapsDecorator().AnteHandle(block(msgsOf(1), 0), fakeTx{msgs: msgsOf(1), gas: 150_000}, false, passthrough)
	require.NoError(t, err)
	require.Equal(t, uint64(math.MaxUint64), ctx.GasMeter().Limit())
}

func TestAdmissionDecorator(t *testing.T) {
	adm := &recordingAdmission{}
	d := newGate(t, defaultOpts, adm).AdmissionDecorator()

	// Every msg of a zero-fee tx is dispatched.
	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg, exemptMsg}}, false, passthrough)
	require.NoError(t, err)
	require.Len(t, adm.seen, 2)

	// Admission failures reject the tx.
	adm.err = errors.New("quota exceeded")
	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg}}, false, passthrough)
	require.ErrorContains(t, err, "quota exceeded")

	// Paid txs are not dispatched.
	adm.seen = nil
	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{paidMsg}}, false, passthrough)
	require.NoError(t, err)
	require.Empty(t, adm.seen)
}

// TestAdmissionRoutesToOwningModule: with two registrations, each message
// reaches its own module's admission check and no other.
func TestAdmissionRoutesToOwningModule(t *testing.T) {
	a, b := &recordingAdmission{}, &recordingAdmission{}
	g, err := feeexemptante.NewGate(defaultOpts,
		feeexemptante.Registration{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: a},
		feeexemptante.Registration{Messages: []feeexempt.Message{listed(otherExemptMsg)}, Admission: b},
	)
	require.NoError(t, err)

	_, err = g.AdmissionDecorator().AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg, otherExemptMsg, exemptMsg}}, false, passthrough)
	require.NoError(t, err)
	require.Equal(t, []string{sdk.MsgTypeURL(exemptMsg), sdk.MsgTypeURL(exemptMsg)}, a.seen)
	require.Equal(t, []string{sdk.MsgTypeURL(otherExemptMsg)}, b.seen)
}

// admitOn is an admission check that fails on its n-th call (counting from
// one) and passes the others. n of zero never fails.
type admitOn struct {
	n, calls int
}

func (a *admitOn) AdmitFeeExempt(context.Context, sdk.Msg) error {
	a.calls++
	if a.calls == a.n {
		return errors.New("quota exceeded")
	}
	return nil
}

// handlerCtx is the context a message server handler receives: baseapp's
// router wraps the sdk.Context it runs the message with (msg_service_router.go).
func handlerCtx(ctx sdk.Context) context.Context {
	return context.WithValue(ctx, sdk.SdkContextKey, ctx)
}

// TestAdmittedMark: the admission decorator marks the context it passes to
// next only for a zero-fee transaction whose every message it admitted, and
// the mark reads the same from the sdk.Context and from the context a
// message handler receives.
func TestAdmittedMark(t *testing.T) {
	fee := sdk.NewCoins(sdk.NewInt64Coin("stake", 1))

	tests := []struct {
		name     string
		tx       sdk.Tx
		failOn   int
		wantErr  bool
		wantMark bool
	}{
		{name: "zero fee, admitted", tx: fakeTx{msgs: []sdk.Msg{exemptMsg, exemptMsg}}, wantMark: true},
		{name: "paid, unlisted msg", tx: fakeTx{msgs: []sdk.Msg{paidMsg}, fee: fee}},
		{name: "paid, listed msg", tx: fakeTx{msgs: []sdk.Msg{exemptMsg}, fee: fee}},
		{name: "paid, listed msgs only", tx: fakeTx{msgs: []sdk.Msg{exemptMsg, exemptMsg}, fee: fee}},
		{name: "zero fee, mixed listed and unlisted", tx: fakeTx{msgs: []sdk.Msg{exemptMsg, paidMsg}}},
		{name: "paid, mixed listed and unlisted", tx: fakeTx{msgs: []sdk.Msg{exemptMsg, paidMsg}, fee: fee}},
		{name: "zero fee, admission fails", tx: fakeTx{msgs: []sdk.Msg{exemptMsg}}, failOn: 1, wantErr: true},
		{name: "zero fee, admission fails on the second msg", tx: fakeTx{msgs: []sdk.Msg{exemptMsg, exemptMsg}}, failOn: 2, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := newGate(t, defaultOpts, &admitOn{n: tc.failOn}).AdmissionDecorator()
			caller := bareCtx()
			reached, inNext, inHandler := false, false, false
			next := func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
				reached = true
				inNext = feeexempt.Admitted(ctx)
				inHandler = feeexempt.Admitted(handlerCtx(ctx))
				return ctx, nil
			}

			out, err := d.AnteHandle(caller, tc.tx, false, next)
			if tc.wantErr {
				require.ErrorContains(t, err, "quota exceeded")
				require.False(t, reached, "next ran for a rejected tx")
			} else {
				require.NoError(t, err)
				require.True(t, reached)
			}
			require.Equal(t, tc.wantMark, inNext, "mark in next")
			require.Equal(t, tc.wantMark, inHandler, "mark in the handler's context")
			// baseapp runs the messages with the context the ante chain returns.
			require.Equal(t, tc.wantMark, feeexempt.Admitted(out), "mark on the returned context")
			require.False(t, feeexempt.Admitted(caller), "the caller's context was changed")
		})
	}
}

// TestAdmittedMarkIsPerTransaction: the mark of one admitted transaction does
// not reach the next. The decorator does not change the context it is given,
// and the next transaction starts from a fresh context, as baseapp gives
// each transaction one built from its block state (getContextForTx).
func TestAdmittedMarkIsPerTransaction(t *testing.T) {
	d := newGate(t, defaultOpts, &admitOn{}).AdmissionDecorator()
	fee := sdk.NewCoins(sdk.NewInt64Coin("stake", 1))
	block := bareCtx()

	var seen []bool
	record := func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
		seen = append(seen, feeexempt.Admitted(ctx))
		return ctx, nil
	}
	for _, tx := range []sdk.Tx{
		fakeTx{msgs: []sdk.Msg{exemptMsg}},
		fakeTx{msgs: []sdk.Msg{exemptMsg}, fee: fee},
		fakeTx{msgs: []sdk.Msg{exemptMsg}},
		fakeTx{msgs: []sdk.Msg{paidMsg}, fee: fee},
	} {
		_, err := d.AnteHandle(block, tx, false, record)
		require.NoError(t, err)
		require.False(t, feeexempt.Admitted(block), "the block's context was marked")
	}
	require.Equal(t, []bool{true, false, true, false}, seen)
}

// markedCtx returns a context an earlier admitted transaction marked: the
// one the admission decorator passed to next for a zero-fee transaction.
func markedCtx(t *testing.T) sdk.Context {
	t.Helper()
	var marked sdk.Context
	d := newGate(t, defaultOpts, &admitOn{}).AdmissionDecorator()
	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg}}, false, func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
		marked = ctx
		return ctx, nil
	})
	require.NoError(t, err)
	require.True(t, feeexempt.Admitted(marked))
	return marked
}

// TestAdmittedMarkClearedWhenNotAdmitted: given a context that already
// carries the mark, the decorator clears it for every transaction it does
// not admit, so a transaction's mark never depends on the context the caller
// passes in. A transaction it does not treat as zero-fee reaches next
// unmarked; a zero-fee one whose admission fails returns an unmarked context,
// and its admission checks do not see the stale mark either.
func TestAdmittedMarkClearedWhenNotAdmitted(t *testing.T) {
	fee := sdk.NewCoins(sdk.NewInt64Coin("stake", 1))

	for _, tc := range []struct {
		name string
		tx   sdk.Tx
	}{
		{name: "paid, listed msg", tx: fakeTx{msgs: []sdk.Msg{exemptMsg}, fee: fee}},
		{name: "paid, unlisted msg", tx: fakeTx{msgs: []sdk.Msg{paidMsg}, fee: fee}},
		{name: "zero fee, mixed listed and unlisted", tx: fakeTx{msgs: []sdk.Msg{exemptMsg, paidMsg}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newGate(t, defaultOpts, &admitOn{}).AdmissionDecorator()
			reached, inNext := false, true
			out, err := d.AnteHandle(markedCtx(t), tc.tx, false, func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
				reached = true
				inNext = feeexempt.Admitted(ctx)
				return ctx, nil
			})
			require.NoError(t, err)
			require.True(t, reached)
			require.False(t, inNext, "mark in next")
			require.False(t, feeexempt.Admitted(out), "mark on the returned context")
		})
	}

	t.Run("zero fee, admission fails", func(t *testing.T) {
		adm := &markSeer{err: errors.New("quota exceeded")}
		d := newGate(t, defaultOpts, adm).AdmissionDecorator()
		out, err := d.AnteHandle(markedCtx(t), fakeTx{msgs: []sdk.Msg{exemptMsg}}, false, func(sdk.Context, sdk.Tx, bool) (sdk.Context, error) {
			t.Fatal("next ran for a rejected tx")
			return sdk.Context{}, nil
		})
		require.ErrorContains(t, err, "quota exceeded")
		require.False(t, feeexempt.Admitted(out), "mark on the returned context")
		require.Equal(t, []bool{false}, adm.seen, "mark seen by the admission check")
	})
}

// markSeer is an admission check that records whether each context it is
// given carries the mark, and returns err.
type markSeer struct {
	err  error
	seen []bool
}

func (a *markSeer) AdmitFeeExempt(ctx context.Context, _ sdk.Msg) error {
	a.seen = append(a.seen, feeexempt.Admitted(ctx))
	return a.err
}

// TestAdmittedZeroValueContext: a zero-value sdk.Context has no base
// context, and its Value method would panic. Admitted reads it as unmarked.
func TestAdmittedZeroValueContext(t *testing.T) {
	require.NotPanics(t, func() {
		require.False(t, feeexempt.Admitted(sdk.Context{}))
	})
}

func TestIsFeeExempt(t *testing.T) {
	g := newGate(t, defaultOpts, &recordingAdmission{})
	tests := []struct {
		name    string
		typeURL string
		want    bool
	}{
		{name: "listed", typeURL: sdk.MsgTypeURL(exemptMsg), want: true},
		{name: "unlisted", typeURL: sdk.MsgTypeURL(paidMsg), want: false},
		{name: "empty", typeURL: "", want: false},
		{name: "listed without the leading slash", typeURL: strings.TrimPrefix(sdk.MsgTypeURL(exemptMsg), "/"), want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, g.IsFeeExempt(tc.typeURL))
		})
	}
}
