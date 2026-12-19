package ante_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
)

// The legacy exception's tests list exemptMsg as the message old node
// software sends and otherExemptMsg as a fee-exempt message it does not
// (as x/distro's vote is in an app). With listed()'s figures and
// defaultOpts, one message's normal gas limit is 150,000, two 250,000,
// three 350,000, four 450,000, and ten the 700,000 ceiling.
const legacyGas = 400_000

func legacyOpts() feeexemptante.Options {
	o := defaultOpts
	o.LegacyGas = legacyGas
	o.LegacyTypeURLs = []string{sdk.MsgTypeURL(exemptMsg)}
	return o
}

// legacyRegs lists exemptMsg and otherExemptMsg with listed()'s figures.
func legacyRegs() []feeexemptante.Registration {
	return []feeexemptante.Registration{{
		Messages:  []feeexempt.Message{listed(exemptMsg), listed(otherExemptMsg)},
		Admission: &recordingAdmission{},
	}}
}

func legacyGate(t *testing.T, opts feeexemptante.Options) *feeexemptante.Gate {
	t.Helper()
	g, err := feeexemptante.NewGate(opts, legacyRegs()...)
	require.NoError(t, err)
	return g
}

// TestLegacyOffByDefault: options without the exception give the limits the
// other tests pin (TestCapsDecoratorBoundaries), and never set Legacy.
func TestLegacyOffByDefault(t *testing.T) {
	g := legacyGate(t, defaultOpts)
	require.Zero(t, g.Options().LegacyGas)
	require.Nil(t, g.Options().LegacyTypeURLs)

	for _, tc := range []struct {
		msgs       []sdk.Msg
		gas, bytes uint64
	}{
		{nil, 50_000, 200},
		{msgsOf(1), 150_000, 1_200},
		{msgsOf(3), 350_000, 3_200},
		{msgsOf(10), 700_000, 10_200},
		{[]sdk.Msg{otherExemptMsg}, 150_000, 1_200},
		{[]sdk.Msg{exemptMsg, otherExemptMsg}, 250_000, 2_200},
	} {
		l := g.LimitsFor(tc.msgs)
		require.Equal(t, tc.gas, l.Gas, "%d msgs", len(tc.msgs))
		require.Equal(t, tc.bytes, l.Bytes, "%d msgs", len(tc.msgs))
		require.False(t, l.Legacy)
	}

	// Declaring the figure the exception would allow is rejected.
	msgs := msgsOf(1)
	_, err := g.CapsDecorator().AnteHandle(txCtx(t, msgs, 0), fakeTx{msgs: msgs, gas: legacyGas}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrInvalidGasLimit)
	require.ErrorContains(t, err, "its limit is 150000: base gas 50000 + max gas 100000 of its 1 msgs")
	require.NotContains(t, err.Error(), "legacy")
}

// TestLegacyGasLimit: with the exception on, a transaction made only of
// legacy messages may declare exactly the legacy figure and not one more;
// any other transaction keeps its normal limit; the legacy figure never
// lowers a higher limit; the size limit never changes.
func TestLegacyGasLimit(t *testing.T) {
	on := legacyGate(t, legacyOpts())
	off := legacyGate(t, defaultOpts)
	d := on.CapsDecorator()
	e, o := exemptMsg, otherExemptMsg

	tests := []struct {
		name   string
		msgs   []sdk.Msg
		gas    uint64
		legacy bool
		why    string
	}{
		{"one legacy msg", []sdk.Msg{e}, legacyGas, true,
			"its limit is 400000: the legacy gas for old node software (base gas 50000 + max gas 100000 of its 1 msgs is smaller)"},
		{"three legacy msgs", []sdk.Msg{e, e, e}, legacyGas, true,
			"its limit is 400000: the legacy gas for old node software (base gas 50000 + max gas 300000 of its 3 msgs is smaller)"},
		{"legacy and non-legacy", []sdk.Msg{e, o}, 250_000, false,
			"its limit is 250000: base gas 50000 + max gas 200000 of its 2 msgs"},
		{"non-legacy and legacy", []sdk.Msg{o, e}, 250_000, false,
			"its limit is 250000: base gas 50000 + max gas 200000 of its 2 msgs"},
		{"non-legacy alone", []sdk.Msg{o}, 150_000, false,
			"its limit is 150000: base gas 50000 + max gas 100000 of its 1 msgs"},
		{"legacy msgs already above it", []sdk.Msg{e, e, e, e}, 450_000, false,
			"its limit is 450000: base gas 50000 + max gas 400000 of its 4 msgs"},
		{"legacy msgs at the ceiling", msgsOf(10), 700_000, false,
			"its limit is 700000: the chain's ceiling"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l := on.LimitsFor(tc.msgs)
			require.Equal(t, tc.gas, l.Gas)
			require.Equal(t, tc.legacy, l.Legacy)
			// Everything but the gas limit is as without the exception.
			normal := off.LimitsFor(tc.msgs)
			require.Equal(t, normal.MsgGas, l.MsgGas)
			require.Equal(t, normal.Bytes, l.Bytes)
			require.Equal(t, normal.MsgBytes, l.MsgBytes)
			if !tc.legacy {
				require.Equal(t, normal, l)
			}

			_, err := d.AnteHandle(txCtx(t, tc.msgs, 0), fakeTx{msgs: tc.msgs, gas: tc.gas}, false, passthrough)
			require.NoError(t, err)
			_, err = d.AnteHandle(txCtx(t, tc.msgs, 0), fakeTx{msgs: tc.msgs, gas: tc.gas + 1}, false, passthrough)
			require.ErrorIs(t, err, errortypes.ErrInvalidGasLimit)
			require.ErrorContains(t, err, tc.why)
			if !tc.legacy {
				require.NotContains(t, err.Error(), "legacy")
			}
		})
	}

	// An empty transaction is not zero-fee and gets no legacy figure.
	require.Equal(t, off.LimitsFor(nil), on.LimitsFor(nil))
	require.False(t, on.LimitsFor(nil).Legacy)
	_, err := d.AnteHandle(bareCtx(), fakeTx{gas: 1 << 40}, false, passthrough)
	require.NoError(t, err)
	require.False(t, on.IsZeroFee(fakeTx{}))
}

// TestLegacyKeepsOtherLimits: with the exception on, a legacy transaction
// declaring the legacy figure is still rejected by the quantity, message
// size and transaction size limits, as before.
func TestLegacyKeepsOtherLimits(t *testing.T) {
	opts := defaultOpts
	opts.LegacyGas = legacyGas
	opts.LegacyTypeURLs = []string{sdk.MsgTypeURL(exemptMsg)}
	g, err := feeexemptante.NewGate(opts, feeexemptante.Registration{
		Messages: []feeexempt.Message{
			{TypeURL: sdk.MsgTypeURL(exemptMsg), MaxGas: 10_000, MaxBytes: 100, MaxPerTx: 3},
			{TypeURL: sdk.MsgTypeURL(otherExemptMsg), MaxGas: 10_000, MaxBytes: 100, MaxPerTx: 1},
		},
		Admission: &recordingAdmission{},
	})
	require.NoError(t, err)
	d := g.CapsDecorator()
	url := sdk.MsgTypeURL(exemptMsg)

	// Quantity.
	four := []sdk.Msg{sized(10), sized(10), sized(10), sized(10)}
	require.True(t, g.LimitsFor(four).Legacy)
	_, err = d.AnteHandle(txCtx(t, four, 0), fakeTx{msgs: four, gas: legacyGas}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTooManySignatures)
	require.ErrorContains(t, err, "zero-fee tx carries more than 3 "+url+" msgs")

	// Message size.
	big := []sdk.Msg{sized(101)}
	_, err = d.AnteHandle(txCtx(t, big, 0), fakeTx{msgs: big, gas: legacyGas}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
	require.ErrorContains(t, err, "zero-fee tx msg 0 ("+url+") is 101 bytes: max bytes of the type is 100")

	// Transaction size: 200 + 100 bytes for one message.
	one := []sdk.Msg{sized(10)}
	l := g.LimitsFor(one)
	require.Equal(t, uint64(legacyGas), l.Gas)
	require.Equal(t, uint64(300), l.Bytes)
	_, err = d.AnteHandle(txCtx(t, one, 300), fakeTx{msgs: one, gas: legacyGas}, false, passthrough)
	require.NoError(t, err)
	_, err = d.AnteHandle(txCtx(t, one, 301), fakeTx{msgs: one, gas: legacyGas}, false, passthrough)
	require.ErrorIs(t, err, errortypes.ErrTxTooLarge)
	require.ErrorContains(t, err, "zero-fee tx is 301 bytes, its limit is 300: base tx bytes 200 + max bytes 100 of its 1 msgs")
}

// TestNewGateRejectsBadLegacy: NewGate refuses a half-set exception, a type
// URL that is not listed or is named twice, and a legacy figure above the
// gas ceiling.
func TestNewGateRejectsBadLegacy(t *testing.T) {
	e, o := sdk.MsgTypeURL(exemptMsg), sdk.MsgTypeURL(otherExemptMsg)
	with := func(gas, maxGas uint64, urls ...string) feeexemptante.Options {
		opts := defaultOpts
		opts.MaxGas = maxGas
		opts.LegacyGas = gas
		opts.LegacyTypeURLs = urls
		return opts
	}
	tests := []struct {
		name string
		opts feeexemptante.Options
		want string
	}{
		{"gas without type URLs", with(legacyGas, 700_000), "legacy gas 400000 is set but no legacy type URLs: set both or neither"},
		{"gas with an empty list", with(legacyGas, 700_000, []string{}...), "legacy gas 400000 is set but no legacy type URLs"},
		{"type URLs without gas", with(0, 700_000, e), "legacy type URLs are set but legacy gas is zero: set both or neither"},
		{"type URL not listed", with(legacyGas, 700_000, e, sdk.MsgTypeURL(paidMsg)), `legacy type URL "` + sdk.MsgTypeURL(paidMsg) + `" is not a listed fee-exempt message`},
		{"empty type URL", with(legacyGas, 700_000, ""), `legacy type URL "" is not a listed fee-exempt message`},
		{"type URL twice", with(legacyGas, 700_000, e, o, e), "legacy type URL " + e + " is listed twice"},
		{"above the gas ceiling", with(700_001, 700_000, e), "legacy gas 700001 is above max gas 700000"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := feeexemptante.NewGate(tc.opts, legacyRegs()...)
			require.ErrorContains(t, err, tc.want)
		})
	}

	// At the ceiling, and with no ceiling, it is accepted.
	_, err := feeexemptante.NewGate(with(700_000, 700_000, e, o), legacyRegs()...)
	require.NoError(t, err)
	_, err = feeexemptante.NewGate(with(5_000_000, 0, e), legacyRegs()...)
	require.NoError(t, err)
}

// TestLegacyOptionsCopied: the gate keeps its own copy of the legacy list,
// so changing the caller's slice, or the one Options returns, changes
// nothing.
func TestLegacyOptionsCopied(t *testing.T) {
	opts := legacyOpts()
	g := legacyGate(t, opts)
	require.Equal(t, opts, g.Options())

	opts.LegacyTypeURLs[0] = sdk.MsgTypeURL(otherExemptMsg)
	got := g.Options()
	got.LegacyTypeURLs[0] = sdk.MsgTypeURL(otherExemptMsg)

	require.Equal(t, []string{sdk.MsgTypeURL(exemptMsg)}, g.Options().LegacyTypeURLs)
	require.True(t, g.LimitsFor([]sdk.Msg{exemptMsg}).Legacy)
	require.False(t, g.LimitsFor([]sdk.Msg{otherExemptMsg}).Legacy)
}
