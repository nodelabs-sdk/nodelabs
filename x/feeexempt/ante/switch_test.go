package ante_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"

	"cosmossdk.io/log"
	"cosmossdk.io/store"
	"cosmossdk.io/store/metrics"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"

	feeexemptante "github.com/nodelabs-sdk/nodelabs/x/feeexempt/ante"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

// countingSettings counts the settings reads.
type countingSettings struct {
	params types.Params
	reads  int
}

func (s *countingSettings) FeeExemptSettings(context.Context) (types.Params, error) {
	s.reads++
	return s.params, nil
}

// ptrTx is a fakeTx behind a pointer, like the SDK's own transaction type: a
// comparable value, so the gate can tell one transaction from another.
type ptrTx struct{ fakeTx }

func twoMsgGate(t *testing.T, settings feeexemptante.Settings, adm feeexemptante.Admission) *feeexemptante.Gate {
	t.Helper()
	g, err := feeexemptante.NewGate(settings, feeexemptante.Registration{
		Messages:  []types.Message{listed(exemptMsg), listed(otherExemptMsg)},
		Admission: adm,
	})
	require.NoError(t, err)
	return g
}

// TestOffSwitch: a msg in disabled_messages is not fee-exempt. A transaction
// holding it, alone or beside a listed msg, takes the ordinary path: the fee
// checker delegates, the fee-floor decorator runs, no caps apply and no
// admission check (and so no quota) is used. Other listed msgs are
// unaffected, and taking the entry out restores the msg.
func TestOffSwitch(t *testing.T) {
	adm := &recordingAdmission{}
	settings := &countingSettings{params: defaultCaps}
	settings.params.DisabledMessages = []string{sdk.MsgTypeURL(exemptMsg)}
	g := twoMsgGate(t, settings, adm)

	off := fakeTx{msgs: []sdk.Msg{exemptMsg}, gas: 1 << 40}
	mixed := fakeTx{msgs: []sdk.Msg{otherExemptMsg, exemptMsg}}
	on := fakeTx{msgs: []sdk.Msg{otherExemptMsg}}

	require.False(t, g.IsZeroFee(bareCtx(), off))
	require.False(t, g.IsZeroFee(bareCtx(), mixed))
	require.True(t, g.IsZeroFee(bareCtx(), on))

	delegated := fmt.Errorf("delegated")
	checker := g.FeeChecker(func(sdk.Context, sdk.Tx) (sdk.Coins, int64, error) { return nil, 0, delegated })
	for _, tx := range []sdk.Tx{off, mixed} {
		_, _, err := checker(bareCtx(), tx)
		require.ErrorIs(t, err, delegated)
		_, err = g.SkipIfZeroFee(failingDecorator{}).AnteHandle(bareCtx(), tx, false, passthrough)
		require.ErrorContains(t, err, "wrapped decorator ran")
		_, err = g.CapsDecorator().AnteHandle(bareCtx().WithTxBytes(make([]byte, 1<<20)), tx, false, passthrough)
		require.NoError(t, err, "caps do not apply to an ordinary transaction")
		_, err = g.AdmissionDecorator().AnteHandle(bareCtx(), tx, false, passthrough)
		require.NoError(t, err)
	}
	require.Empty(t, adm.seen, "no admission check, so no quota, for a switched-off msg")

	// Switched back on.
	settings.params.DisabledMessages = nil
	require.True(t, g.IsZeroFee(bareCtx(), off))
	require.True(t, g.IsZeroFee(bareCtx(), mixed))
}

// chain runs the gate's four uses in the app's order: caps, then the
// fee-floor skip, then the fee checker, then admission.
func chain(g *feeexemptante.Gate, onFeeCheck func(sdk.Context, sdk.Tx)) sdk.AnteHandler {
	feeCheck := g.FeeChecker(func(sdk.Context, sdk.Tx) (sdk.Coins, int64, error) { return nil, 0, nil })
	return sdk.ChainAnteDecorators(
		g.CapsDecorator(),
		g.SkipIfZeroFee(passDecorator{}),
		decoratorFunc(func(ctx sdk.Context, tx sdk.Tx) error {
			_, _, err := feeCheck(ctx, tx)
			if onFeeCheck != nil {
				onFeeCheck(ctx, tx)
			}
			return err
		}),
		g.AdmissionDecorator(),
	)
}

type passDecorator struct{}

func (passDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	return next(ctx, tx, simulate)
}

type decoratorFunc func(sdk.Context, sdk.Tx) error

func (f decoratorFunc) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if err := f(ctx, tx); err != nil {
		return ctx, err
	}
	return next(ctx, tx, simulate)
}

// TestSettingsReadOnce: in the app's order, the caps decorator reads the
// settings once and the three later uses take its answer. The answer is
// bound to its transaction: a different transaction in the same context is
// decided afresh, and a transaction type that cannot be compared is always
// decided afresh (correctly, at the cost of the extra reads).
func TestSettingsReadOnce(t *testing.T) {
	settings := &countingSettings{params: defaultCaps}
	adm := &recordingAdmission{}
	g := twoMsgGate(t, settings, adm)

	tx := &ptrTx{fakeTx{msgs: []sdk.Msg{exemptMsg}}}
	_, err := chain(g, nil)(bareCtx(), tx, false)
	require.NoError(t, err)
	require.Equal(t, 1, settings.reads)
	require.Len(t, adm.seen, 1)

	// Inside the chain, a different transaction is not given tx's answer.
	settings.reads = 0
	other := &ptrTx{fakeTx{msgs: []sdk.Msg{exemptMsg}, fee: sdk.NewCoins(sdk.NewInt64Coin("stake", 1))}}
	var otherZeroFee, sameZeroFee bool
	_, err = chain(g, func(ctx sdk.Context, _ sdk.Tx) {
		otherZeroFee = g.IsZeroFee(ctx, other)
		sameZeroFee = g.IsZeroFee(ctx, tx)
	})(bareCtx(), tx, false)
	require.NoError(t, err)
	require.False(t, otherZeroFee, "the recorded answer belongs to tx only")
	require.True(t, sameZeroFee)

	// A value type that cannot be compared is decided at every use.
	settings.reads = 0
	_, err = chain(g, nil)(bareCtx(), fakeTx{msgs: []sdk.Msg{exemptMsg}}, false)
	require.NoError(t, err)
	require.Equal(t, 4, settings.reads)

	// A paid transaction never reads the settings.
	settings.reads = 0
	_, err = chain(g, nil)(bareCtx(), fakeTx{msgs: []sdk.Msg{paidMsg}}, false)
	require.NoError(t, err)
	require.Zero(t, settings.reads)
}

// storeKeeper is a real settings keeper on an in-memory store, for gas and
// timing measurements.
func storeKeeper(t testing.TB, disabled int) (keeper.Keeper, sdk.Context, *feeexemptante.Gate, []types.Message) {
	key := storetypes.NewKVStoreKey(types.StoreKey)
	db := dbm.NewMemDB()
	ms := store.NewCommitMultiStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	ms.MountStoreWithDB(key, storetypes.StoreTypeIAVL, db)
	require.NoError(t, ms.LoadLatestVersion())
	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())

	msgs := []types.Message{listed(exemptMsg)}
	for i := 0; i < disabled; i++ {
		msgs = append(msgs, types.Message{TypeURL: fmt.Sprintf("/nodelabs.example.v1.MsgSwitchedOffNumber%03d", i), MaxGas: 1, MaxBytes: 1})
	}
	k := keeper.NewKeeper(cdc, runtime.NewKVStoreService(key), log.NewNopLogger(), "", msgs)
	ctx := sdk.NewContext(ms, cmtproto.Header{Height: 1}, false, log.NewNopLogger())
	p := types.DefaultParams()
	for _, m := range msgs[1:] {
		p.DisabledMessages = append(p.DisabledMessages, m.TypeURL)
	}
	require.NoError(t, k.SetParams(ctx, p))

	regs := []feeexemptante.Registration{{Messages: msgs, Admission: &recordingAdmission{}}}
	g, err := feeexemptante.NewGate(k, regs...)
	require.NoError(t, err)
	return k, ctx, g, msgs
}

// TestSettingsReadGas measures, with the SDK's default store gas costs, what
// reading the settings costs a transaction: once per use (four uses) against
// once in all. The caps decorator runs before SetUpContextDecorator, so its
// read is charged to no transaction; the three later reads would be.
func TestSettingsReadGas(t *testing.T) {
	for _, disabled := range []int{0, types.MaxDisabledMessages} {
		k, ctx, _, _ := storeKeeper(t, disabled)
		meter := storetypes.NewInfiniteGasMeter()
		_, err := k.FeeExemptSettings(ctx.WithGasMeter(meter))
		require.NoError(t, err)
		one := meter.GasConsumed()
		t.Logf("settings with %d disabled entries: one read %d gas; three reads after SetUpContextDecorator %d gas", disabled, one, 3*one)
		require.Greater(t, one, uint64(1000))
	}
}

// BenchmarkIsZeroFee compares deciding a zero-fee transaction from the
// store with taking the answer the caps decorator recorded.
func BenchmarkIsZeroFee(b *testing.B) {
	for _, disabled := range []int{0, types.MaxDisabledMessages} {
		_, ctx, g, _ := storeKeeper(b, disabled)
		tx := &ptrTx{fakeTx{msgs: []sdk.Msg{exemptMsg}}}
		b.Run(fmt.Sprintf("read/disabled=%d", disabled), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if !g.IsZeroFee(ctx, tx) {
					b.Fatal("not zero-fee")
				}
			}
		})
		var recorded sdk.Context
		_, err := g.CapsDecorator().AnteHandle(ctx, tx, false, func(c sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
			recorded = c
			return c, nil
		})
		require.NoError(b, err)
		b.Run(fmt.Sprintf("recorded/disabled=%d", disabled), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if !g.IsZeroFee(recorded, tx) {
					b.Fatal("not zero-fee")
				}
			}
		})
	}
}
