package ante_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	protov2 "google.golang.org/protobuf/proto"

	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/testutil/testdata"
	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
)

// fakeTx is a minimal sdk.FeeTx for exercising the gate.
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
			{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: adm},
			{Messages: []feeexempt.Message{listed(exemptMsg)}, Admission: &recordingAdmission{}},
		}, "listed twice"},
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
			require.Equal(t, tc.want, g.IsZeroFee(bareCtx(), tc.tx))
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
			_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: msgs, gas: tc.gas}, false, passthrough)
			require.NoError(t, err)
			_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: msgs, gas: tc.gas + 1}, false, passthrough)
			require.ErrorIs(t, err, errortypes.ErrInvalidGasLimit)
			require.ErrorContains(t, err, tc.gasWhy)

			// Size: at the limit, one over.
			_, err = d.AnteHandle(bareCtx().WithTxBytes(make([]byte, tc.bytes)), fakeTx{msgs: msgs}, false, passthrough)
			require.NoError(t, err)
			_, err = d.AnteHandle(bareCtx().WithTxBytes(make([]byte, tc.bytes+1)), fakeTx{msgs: msgs}, false, passthrough)
			require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
			require.ErrorContains(t, err, tc.bytesWhy)
		})
	}

	d := newGate(t, defaultOpts, &recordingAdmission{}).CapsDecorator()

	// Empty tx bytes (simulation) skip the size check.
	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: msgsOf(1)}, false, passthrough)
	require.NoError(t, err)

	// A paid tx is not limited at all.
	_, err = d.AnteHandle(bareCtx().WithTxBytes(make([]byte, 1_000_000)), fakeTx{msgs: []sdk.Msg{paidMsg}, gas: 1 << 40}, false, passthrough)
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
			_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: tc.msgs}, false, passthrough)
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

	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{sized(100)}}, false, passthrough)
	require.NoError(t, err)
	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{sized(101)}}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
	require.ErrorContains(t, err, "zero-fee tx msg 0 ("+url+") is 101 bytes: max bytes of the type is 100")

	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{sized(10), sized(100), sized(100)}}, false, passthrough)
	require.NoError(t, err)

	// The transaction's size limit is 200 + 3 x 100 = 500 bytes. The second
	// message takes 101 of them in a transaction of 300 bytes, well under
	// 500, and is still rejected.
	l := quantityGate(t).LimitsFor([]sdk.Msg{sized(10), sized(101), sized(10)})
	require.Equal(t, uint64(500), l.Bytes)
	_, err = d.AnteHandle(bareCtx().WithTxBytes(make([]byte, 300)), fakeTx{msgs: []sdk.Msg{sized(10), sized(101), sized(10)}}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
	require.ErrorContains(t, err, "zero-fee tx msg 1 ("+url+") is 101 bytes: max bytes of the type is 100")

	// The message size check applies under simulation too, when the
	// transaction bytes are empty.
	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{sized(101)}}, true, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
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
	_, err = g.CapsDecorator().AnteHandle(bareCtx(), fakeTx{msgs: msgsOf(3), gas: math.MaxUint64}, false, passthrough)
	require.NoError(t, err)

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
	block := func() sdk.Context {
		return bareCtx().WithBlockHeight(5).WithGasMeter(storetypes.NewInfiniteGasMeter())
	}
	tests := []struct {
		name string
		ctx  sdk.Context
		tx   sdk.Tx
		want error
	}{
		{"too many of a type", block(), fakeTx{msgs: msgsOf(11)}, errortypes.ErrTooManySignatures},
		{"msg over its size", block(), fakeTx{msgs: []sdk.Msg{&testdata.TestMsg{Signers: []string{strings.Repeat("s", 1_000)}}}}, errortypes.ErrTxTooLarge},
		{"gas over its limit", block(), fakeTx{msgs: msgsOf(1), gas: 150_001}, errortypes.ErrInvalidGasLimit},
		{"size over its limit", block().WithTxBytes(make([]byte, 1_201)), fakeTx{msgs: msgsOf(1)}, errortypes.ErrTxTooLarge},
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
	ctx, err := g.CapsDecorator().AnteHandle(block(), notFeeTx{fakeTx{msgs: msgsOf(1)}}, false, passthrough)
	require.NoError(t, err)
	require.Equal(t, uint64(math.MaxUint64), ctx.GasMeter().Limit())

	// An accepted transaction keeps the context's gas meter.
	ctx, err = g.CapsDecorator().AnteHandle(block(), fakeTx{msgs: msgsOf(1), gas: 150_000}, false, passthrough)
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
