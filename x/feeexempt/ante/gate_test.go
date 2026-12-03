package ante_test

import (
	"context"
	"errors"
	"testing"

	"math"

	"github.com/stretchr/testify/require"
	protov2 "google.golang.org/protobuf/proto"

	errorsmod "cosmossdk.io/errors"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/testutil/testdata"
	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"

	feeexemptante "github.com/nodelabs-sdk/nodelabs/x/feeexempt/ante"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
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

func listed(msg sdk.Msg) types.Message {
	return types.Message{TypeURL: sdk.MsgTypeURL(msg), MaxGas: 100_000, MaxBytes: 1_000}
}

// fakeSettings serves fixed settings, or an error.
type fakeSettings struct {
	params types.Params
	err    error
}

func (s fakeSettings) FeeExemptSettings(context.Context) (types.Params, error) {
	return s.params, s.err
}

// defaultCaps are the settings the tests run under. With listed()'s
// allowances (100,000 gas, 1,000 bytes) one msg is limited by the sums
// (150,000 gas, 1,200 bytes) and ten msgs by the gas cap (700,000) and the
// size sum (10,200 bytes).
var defaultCaps = types.Params{MaxGas: 700_000, MaxMsgs: 10, MaxTxBytes: 50_000, BaseGas: 50_000, BaseTxBytes: 200}

type recordingAdmission struct {
	seen []string
	err  error
}

func (r *recordingAdmission) AdmitFeeExempt(_ context.Context, msg sdk.Msg) error {
	r.seen = append(r.seen, sdk.MsgTypeURL(msg))
	return r.err
}

func newGate(t *testing.T, settings feeexemptante.Settings, adm feeexemptante.Admission) *feeexemptante.Gate {
	t.Helper()
	g, err := feeexemptante.NewGate(settings, feeexemptante.Registration{
		Messages:  []types.Message{listed(exemptMsg)},
		Admission: adm,
	})
	require.NoError(t, err)
	return g
}

// bareCtx is an empty context for decorators that touch no store.
func bareCtx() sdk.Context { return sdk.Context{}.WithContext(context.Background()) }

func passthrough(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) { return ctx, nil }

func TestNewGateRejectsBadRegistrations(t *testing.T) {
	adm := &recordingAdmission{}
	settings := fakeSettings{params: defaultCaps}

	tests := []struct {
		name     string
		settings feeexemptante.Settings
		regs     []feeexemptante.Registration
		want     string
	}{
		{
			name:     "no settings",
			settings: nil,
			regs:     []feeexemptante.Registration{{Messages: []types.Message{listed(exemptMsg)}, Admission: adm}},
			want:     "settings",
		},
		{
			name:     "no admission check",
			settings: settings,
			regs:     []feeexemptante.Registration{{Messages: []types.Message{listed(exemptMsg)}}},
			want:     "no admission check",
		},
		{
			name:     "no messages",
			settings: settings,
			regs:     []feeexemptante.Registration{{Admission: adm}},
			want:     "lists no messages",
		},
		{
			name:     "empty type URL",
			settings: settings,
			regs:     []feeexemptante.Registration{{Messages: []types.Message{{MaxGas: 1, MaxBytes: 1}}, Admission: adm}},
			want:     "empty type URL",
		},
		{
			name:     "zero gas allowance",
			settings: settings,
			regs:     []feeexemptante.Registration{{Messages: []types.Message{{TypeURL: sdk.MsgTypeURL(exemptMsg), MaxBytes: 1}}, Admission: adm}},
			want:     "max gas",
		},
		{
			name:     "zero size allowance",
			settings: settings,
			regs:     []feeexemptante.Registration{{Messages: []types.Message{{TypeURL: sdk.MsgTypeURL(exemptMsg), MaxGas: 1}}, Admission: adm}},
			want:     "max bytes",
		},
		{
			name:     "listed twice in one registration",
			settings: settings,
			regs:     []feeexemptante.Registration{{Messages: []types.Message{listed(exemptMsg), listed(exemptMsg)}, Admission: adm}},
			want:     "listed twice",
		},
		{
			name:     "listed by two registrations",
			settings: settings,
			regs: []feeexemptante.Registration{
				{Messages: []types.Message{listed(exemptMsg)}, Admission: adm},
				{Messages: []types.Message{listed(exemptMsg)}, Admission: &recordingAdmission{}},
			},
			want: "listed twice",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := feeexemptante.NewGate(tc.settings, tc.regs...)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestGateMessagesMergedAndSorted(t *testing.T) {
	a, b := &recordingAdmission{}, &recordingAdmission{}
	regs := []feeexemptante.Registration{
		{Messages: []types.Message{listed(exemptMsg)}, Admission: a},
		{Messages: []types.Message{listed(otherExemptMsg)}, Admission: b},
	}
	g, err := feeexemptante.NewGate(fakeSettings{params: defaultCaps}, regs...)
	require.NoError(t, err)

	want := []types.Message{listed(otherExemptMsg), listed(exemptMsg)} // "/cosmos.bank..." < "/testpb..."
	require.Equal(t, want, g.Messages())

	merged, err := feeexemptante.MergeMessages(regs...)
	require.NoError(t, err)
	require.Equal(t, want, merged)

	// The caller owns the returned slice.
	got := g.Messages()
	got[0].MaxGas = 1
	require.Equal(t, want, g.Messages())
}

func TestIsZeroFee(t *testing.T) {
	g := newGate(t, fakeSettings{params: defaultCaps}, &recordingAdmission{})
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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, g.IsZeroFee(bareCtx(), tc.tx))
		})
	}
}

func TestFeeChecker(t *testing.T) {
	g := newGate(t, fakeSettings{params: defaultCaps}, &recordingAdmission{})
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
	g := newGate(t, fakeSettings{params: defaultCaps}, &recordingAdmission{})
	d := g.SkipIfZeroFee(failingDecorator{})

	// Zero-fee txs skip the wrapped decorator.
	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg}}, false, passthrough)
	require.NoError(t, err)

	// Paid txs run it.
	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{paidMsg}}, false, passthrough)
	require.ErrorContains(t, err, "wrapped decorator ran")
}

func TestCapsDecoratorMsgCount(t *testing.T) {
	g := newGate(t, fakeSettings{params: defaultCaps}, &recordingAdmission{})
	d := g.CapsDecorator()
	msgs := make([]sdk.Msg, defaultCaps.MaxMsgs+1)
	for i := range msgs {
		msgs[i] = exemptMsg
	}
	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: msgs[:defaultCaps.MaxMsgs]}, false, passthrough)
	require.NoError(t, err)
	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: msgs}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTooManySignatures)
	require.ErrorContains(t, err, "carries 11 msgs, the max_msgs cap is 10")
}

func msgsOf(n int) []sdk.Msg {
	msgs := make([]sdk.Msg, n)
	for i := range msgs {
		msgs[i] = exemptMsg
	}
	return msgs
}

// TestCapsDecoratorBoundaries: at the limit passes and one over fails, for
// gas and for size, for one msg and for ten. With defaultCaps one msg is
// limited by base + allowances and ten msgs by the gas cap (and the size
// sum), so both ways a limit is reached are covered, and the error says
// which one applied.
func TestCapsDecoratorBoundaries(t *testing.T) {
	g := newGate(t, fakeSettings{params: defaultCaps}, &recordingAdmission{})
	d := g.CapsDecorator()

	tests := []struct {
		name       string
		n          int
		gas, bytes uint64
		gasWhy     string
		bytesWhy   string
	}{
		{"one msg", 1, 150_000, 1_200,
			"its limit is 150000: base_gas 50000 + allowances 100000 of its 1 msgs (the max_gas cap 700000 is larger)",
			"its limit is 1200: base_tx_bytes 200 + allowances 1000 of its 1 msgs (the max_tx_bytes cap 50000 is larger)"},
		{"ten msgs", 10, 700_000, 10_200,
			"its limit is 700000: the max_gas cap (base_gas 50000 + allowances 1000000 of its 10 msgs is larger)",
			"its limit is 10200: base_tx_bytes 200 + allowances 10000 of its 10 msgs (the max_tx_bytes cap 50000 is larger)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			msgs := msgsOf(tc.n)
			l := g.LimitsFor(defaultCaps, msgs)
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

	// Empty tx bytes (simulation) skip the size check.
	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: msgsOf(1)}, false, passthrough)
	require.NoError(t, err)

	// A paid tx is not limited at all.
	_, err = d.AnteHandle(bareCtx().WithTxBytes(make([]byte, 1_000_000)), fakeTx{msgs: []sdk.Msg{paidMsg}, gas: 1 << 40}, false, passthrough)
	require.NoError(t, err)
}

// TestCapsBelowBase: a cap below the base amount (allowed since an upgrade
// may import such a cap) limits a zero-fee transaction on its own.
func TestCapsBelowBase(t *testing.T) {
	p := defaultCaps
	p.MaxGas, p.MaxTxBytes = p.BaseGas-20_000, p.BaseTxBytes-100
	require.NoError(t, p.Validate())
	g := newGate(t, fakeSettings{params: p}, &recordingAdmission{})
	d := g.CapsDecorator()
	msgs := msgsOf(1)

	_, err := d.AnteHandle(bareCtx(), fakeTx{msgs: msgs, gas: 30_000}, false, passthrough)
	require.NoError(t, err)
	_, err = d.AnteHandle(bareCtx(), fakeTx{msgs: msgs, gas: 30_001}, false, passthrough)
	require.ErrorContains(t, err, "its limit is 30000: the max_gas cap")

	_, err = d.AnteHandle(bareCtx().WithTxBytes(make([]byte, 100)), fakeTx{msgs: msgs}, false, passthrough)
	require.NoError(t, err)
	_, err = d.AnteHandle(bareCtx().WithTxBytes(make([]byte, 101)), fakeTx{msgs: msgs}, false, passthrough)
	require.ErrorContains(t, err, "its limit is 100: the max_tx_bytes cap")
}

// TestLimitsSaturate: sums of allowances saturate rather than wrap.
func TestLimitsSaturate(t *testing.T) {
	huge := types.Message{TypeURL: sdk.MsgTypeURL(exemptMsg), MaxGas: math.MaxUint64, MaxBytes: math.MaxUint64}
	g, err := feeexemptante.NewGate(fakeSettings{params: defaultCaps}, feeexemptante.Registration{Messages: []types.Message{huge}, Admission: &recordingAdmission{}})
	require.NoError(t, err)
	p := defaultCaps
	p.MaxGas, p.MaxTxBytes = math.MaxUint64, math.MaxUint64
	l := g.LimitsFor(p, msgsOf(3))
	require.Equal(t, uint64(math.MaxUint64), l.AllowedGas)
	require.Equal(t, uint64(math.MaxUint64), l.Gas)
	require.Equal(t, uint64(math.MaxUint64), l.Bytes)

	l = g.LimitsFor(defaultCaps, msgsOf(3))
	require.Equal(t, defaultCaps.MaxGas, l.Gas, "a saturated sum leaves the cap in force")
	require.Equal(t, defaultCaps.MaxTxBytes, l.Bytes)
}

func TestCapsDecoratorSettingsFailure(t *testing.T) {
	// A settings read failure rejects a zero-fee tx with this module's
	// registered error and leaves paid txs alone.
	failing := newGate(t, fakeSettings{err: errors.New("store unavailable")}, &recordingAdmission{})
	_, err := failing.CapsDecorator().AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg}}, false, passthrough)
	require.ErrorIs(t, err, types.ErrSettingsUnavailable)
	require.ErrorContains(t, err, "store unavailable")
	codespace, code, _ := errorsmod.ABCIInfo(err, false)
	require.Equal(t, types.ModuleName, codespace)
	require.Equal(t, types.ErrSettingsUnavailable.ABCICode(), code)
	_, err = failing.CapsDecorator().AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{paidMsg}}, false, passthrough)
	require.NoError(t, err)
	// Without settings IsZeroFee fails closed.
	require.False(t, failing.IsZeroFee(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg}}))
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
	ok := newGate(t, fakeSettings{params: defaultCaps}, &recordingAdmission{})
	failing := newGate(t, fakeSettings{err: errors.New("store unavailable")}, &recordingAdmission{})
	block := func() sdk.Context {
		return bareCtx().WithBlockHeight(5).WithGasMeter(storetypes.NewInfiniteGasMeter())
	}
	tests := []struct {
		name string
		gate *feeexemptante.Gate
		ctx  sdk.Context
		tx   sdk.Tx
		want error
	}{
		{"settings unavailable", failing, block(), fakeTx{msgs: msgsOf(1)}, types.ErrSettingsUnavailable},
		{"too many msgs", ok, block(), fakeTx{msgs: msgsOf(int(defaultCaps.MaxMsgs) + 1)}, errortypes.ErrTooManySignatures},
		{"gas over its limit", ok, block(), fakeTx{msgs: msgsOf(1), gas: 150_001}, errortypes.ErrInvalidGasLimit},
		{"size over its limit", ok, block().WithTxBytes(make([]byte, 1_201)), fakeTx{msgs: msgsOf(1)}, errortypes.ErrTxTooLarge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx, err := tc.gate.CapsDecorator().AnteHandle(tc.ctx, tc.tx, false, passthrough)
			require.ErrorIs(t, err, tc.want)
			require.Equal(t, uint64(0), ctx.GasMeter().Limit())
			require.Equal(t, uint64(0), ctx.GasMeter().GasConsumed())

			ctx, err = tc.gate.CapsDecorator().AnteHandle(tc.ctx, tc.tx, true, passthrough)
			require.ErrorIs(t, err, tc.want)
			require.Equal(t, uint64(math.MaxUint64), ctx.GasMeter().Limit(), "simulation stays unmetered")
		})
	}

	// A transaction that is not an sdk.FeeTx is never zero-fee, so it passes
	// the caps decorator untouched (its own checks run later in the chain).
	ctx, err := ok.CapsDecorator().AnteHandle(block(), notFeeTx{fakeTx{msgs: msgsOf(1)}}, false, passthrough)
	require.NoError(t, err)
	require.Equal(t, uint64(math.MaxUint64), ctx.GasMeter().Limit())

	// An accepted transaction keeps the context's gas meter.
	ctx, err = ok.CapsDecorator().AnteHandle(block(), fakeTx{msgs: msgsOf(1), gas: 150_000}, false, passthrough)
	require.NoError(t, err)
	require.Equal(t, uint64(math.MaxUint64), ctx.GasMeter().Limit())
}

func TestAdmissionDecorator(t *testing.T) {
	adm := &recordingAdmission{}
	d := newGate(t, fakeSettings{params: defaultCaps}, adm).AdmissionDecorator()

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
	g, err := feeexemptante.NewGate(fakeSettings{params: defaultCaps},
		feeexemptante.Registration{Messages: []types.Message{listed(exemptMsg)}, Admission: a},
		feeexemptante.Registration{Messages: []types.Message{listed(otherExemptMsg)}, Admission: b},
	)
	require.NoError(t, err)

	_, err = g.AdmissionDecorator().AnteHandle(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg, otherExemptMsg, exemptMsg}}, false, passthrough)
	require.NoError(t, err)
	require.Equal(t, []string{sdk.MsgTypeURL(exemptMsg), sdk.MsgTypeURL(exemptMsg)}, a.seen)
	require.Equal(t, []string{sdk.MsgTypeURL(otherExemptMsg)}, b.seen)
}
