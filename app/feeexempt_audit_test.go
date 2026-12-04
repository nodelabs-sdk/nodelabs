package app

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	abci "github.com/cometbft/cometbft/abci/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	txtypes "github.com/cosmos/cosmos-sdk/types/tx"
	authtx "github.com/cosmos/cosmos-sdk/x/auth/tx"
	"github.com/cosmos/cosmos-sdk/x/authz"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	nodelabsante "github.com/nodelabs-sdk/nodelabs/app/ante"
	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// evmDenom is the fee denom of the test chain.
func evmDenom() string { return NewEVMGenesisState().Params.EvmDenom }

// fund gives addr coins of the fee denom.
func (f *appFixture) fund(t *testing.T, addr sdk.AccAddress) {
	t.Helper()
	ctx := f.uncachedCtx()
	coins := sdk.NewCoins(sdk.NewCoin(evmDenom(), math.NewIntWithDecimal(1, 21)))
	require.NoError(t, f.app.BankKeeper.MintCoins(ctx, minttypes.ModuleName, coins))
	require.NoError(t, f.app.BankKeeper.SendCoinsFromModuleToAccount(ctx, minttypes.ModuleName, addr, coins))
	f.nextBlock(t)
}

// paidFee is a fee for gas well above the base fee.
func (f *appFixture) paidFee(gas uint64) sdk.Coins {
	baseFee := f.app.FeeMarketKeeper.GetParams(f.queryCtx()).BaseFee
	amount := baseFee.MulInt64(int64(gas)).MulInt64(2).Ceil().TruncateInt()
	return sdk.NewCoins(sdk.NewCoin(evmDenom(), amount))
}

// newNode activates a fresh node of the fixture's operator, zero-fee.
func (f *appFixture) newNode(t *testing.T) testAccount {
	t.Helper()
	msg, node := f.activateMsg()
	res := f.nextBlock(t, f.signTx(t, f.key, f.gasLimit(t, msg), nil, msg))
	require.Zero(t, res[0].Code, res[0].Log)
	return node
}

func (f *appFixture) statusCount(t *testing.T, node testAccount) uint64 {
	t.Helper()
	c, err := f.app.NetworkKeeper.NodeStatusCounters.Get(f.queryCtx(), node.addr.String())
	if err != nil {
		return 0
	}
	return c.DailyCount
}

// testWrappedMsgIsNotZeroFee (plan 8): a fee-exempt msg inside an authz
// execution is not zero-fee; with no fee the fee checks reject it.
func testWrappedMsgIsNotZeroFee(t *testing.T, f *appFixture) {
	activate, _ := f.activateMsg()
	exec := authz.NewMsgExec(f.key.addr, []sdk.Msg{activate})
	res := f.nextBlock(t, f.signTx(t, f.key, 300_000, nil, &exec))
	require.Equal(t, sdkerrors.ErrInsufficientFee.ABCICode(), res[0].Code, res[0].Log)
}

// testEthereumTxPathRejectsFeeExemptMsg (plan 8): a transaction that claims
// the Ethereum path (the ExtensionOptionsEthereumTx option) cannot carry a
// fee-exempt msg: the EVM ante handler accepts only MsgEthereumTx.
//
// The transaction is shaped as the Ethereum path requires of its wrapper (no
// signer infos, no signatures, no memo, one extension option), so it passes
// that path's checks on the wrapper and is refused for its message type, in
// a block and at CheckTx.
func testEthereumTxPathRejectsFeeExemptMsg(t *testing.T, f *appFixture) {
	activate, _ := f.activateMsg()
	opt, err := codectypes.NewAnyWithValue(&evmtypes.ExtensionOptionsEthereumTx{})
	require.NoError(t, err)
	b := f.app.GetTxConfig().NewTxBuilder()
	require.NoError(t, b.SetMsgs(activate))
	b.SetGasLimit(f.gasLimit(t, activate))
	b.(authtx.ExtensionOptionsTxBuilder).SetExtensionOptions(opt)
	bz, err := f.app.GetTxConfig().TxEncoder()(b.GetTx())
	require.NoError(t, err)

	check := func(code uint32, codespace, log string) {
		t.Helper()
		require.Equal(t, sdkerrors.ErrUnknownRequest.ABCICode(), code, log)
		require.Equal(t, sdkerrors.RootCodespace, codespace, log)
		require.Contains(t, log, "invalid message type *types.MsgActivateNode, expected *types.MsgEthereumTx")
	}
	res := f.nextBlock(t, bz)
	check(res[0].Code, res[0].Codespace, res[0].Log)
	ct, err := f.app.CheckTx(&abci.RequestCheckTx{Tx: bz, Type: abci.CheckTxType_New})
	require.NoError(t, err)
	check(ct.Code, ct.Codespace, ct.Log)
}

// runAnte runs the app's ante handler on bz in a throwaway branch of the
// state, as CheckTx would.
func (f *appFixture) runAnte(t *testing.T, bz []byte) (sdk.Context, error) {
	t.Helper()
	tx, err := f.app.GetTxConfig().TxDecoder()(bz)
	require.NoError(t, err)
	ctx, _ := f.uncachedCtx().CacheContext()
	ctx = ctx.WithTxBytes(bz).WithIsCheckTx(true).WithConsensusParams(*simtestutil.DefaultConsensusParams)
	return f.app.AnteHandler()(ctx, tx, false)
}

// testZeroFeePriorityIsZero (plan 8): a zero-fee transaction gets priority
// zero; a paid one gets more.
func testZeroFeePriorityIsZero(t *testing.T, f *appFixture) {
	activate, _ := f.activateMsg()
	ctx, err := f.runAnte(t, f.signTx(t, f.key, f.gasLimit(t, activate), nil, activate))
	require.NoError(t, err)
	require.Zero(t, ctx.Priority())

	f.fund(t, f.key.addr)
	ctx, err = f.runAnte(t, f.signTx(t, f.key, 300_000, f.paidFee(300_000), activate))
	require.NoError(t, err)
	require.Positive(t, ctx.Priority())
}

// testQuotaUsedWhenMsgFails (plan 8): admission's counter write is kept when
// the msg handler then fails. Activating an address that is already a node
// passes admission (which does not look at the node) and fails in the
// handler.
func testQuotaUsedWhenMsgFails(t *testing.T, f *appFixture) {
	node := f.newNode(t)
	key := collections.Join3(networktypes.FeeExemptKindActivate, f.key.addr.String(), f.nodeType)
	before, err := f.app.NetworkKeeper.FeeExemptCounters.Get(f.queryCtx(), key)
	require.NoError(t, err)

	again := &networktypes.MsgActivateNode{ActivationAddress: f.key.addr.String(), Operator: f.operator.addr.String(), NodeAddress: node.addr.String(), NodeType: f.nodeType}
	res := f.nextBlock(t, f.signTx(t, f.key, f.gasLimit(t, again), nil, again))
	require.Equal(t, networktypes.ErrNodeExists.ABCICode(), res[0].Code, res[0].Log)

	after, err := f.app.NetworkKeeper.FeeExemptCounters.Get(f.queryCtx(), key)
	require.NoError(t, err)
	require.Equal(t, before.DailyCount+1, after.DailyCount, "the failed msg still used quota")
}

// testOverQuotaRejectedAtCheckTx (plan 8): an over-quota msg is rejected by
// CheckTx, before it reaches a block.
func testOverQuotaRejectedAtCheckTx(t *testing.T, f *appFixture) {
	ctx := f.uncachedCtx()
	saved, err := f.app.NetworkKeeper.GetParams(ctx)
	require.NoError(t, err)
	p := saved
	p.StatusDailyLimit = 1
	require.NoError(t, f.app.NetworkKeeper.Params.Set(ctx, p))
	f.nextBlock(t)
	defer func() {
		require.NoError(t, f.app.NetworkKeeper.Params.Set(f.uncachedCtx(), saved))
		f.nextBlock(t)
	}()

	node := f.newNode(t)
	status := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}
	res := f.nextBlock(t, f.signTx(t, node, f.gasLimit(t, status), nil, status))
	require.Zero(t, res[0].Code, res[0].Log)

	check, err := f.app.CheckTx(&abci.RequestCheckTx{Tx: f.signTx(t, node, f.gasLimit(t, status), nil, status), Type: abci.CheckTxType_New})
	require.NoError(t, err)
	require.Equal(t, networktypes.ErrQuotaExceeded.ABCICode(), check.Code, check.Log)
	require.Equal(t, networktypes.ModuleName, check.Codespace)
}

// testAdmissionAfterSignatureVerification (plan 8, ordering): admission sees
// only transactions whose signatures verified. A deactivated node's status
// update fails admission ("node deactivated"); badly signed, the same update
// must fail signature verification instead, which it can only do if
// signature verification runs first. (A counter left unchanged would prove
// nothing: any failed ante step discards everything the ante chain wrote.)
func testAdmissionAfterSignatureVerification(t *testing.T, f *appFixture) {
	node := f.newNode(t)
	deactivate := &networktypes.MsgDeactivateNode{Signer: f.operator.addr.String(), NodeAddress: node.addr.String()}
	res := f.nextBlock(t, f.signTx(t, f.operator, f.gasLimit(t, deactivate), nil, deactivate))
	require.Zero(t, res[0].Code, res[0].Log)

	status := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}
	good := f.signTx(t, node, f.gasLimit(t, status), nil, status)
	ct, err := f.app.CheckTx(&abci.RequestCheckTx{Tx: good, Type: abci.CheckTxType_New})
	require.NoError(t, err)
	require.Equal(t, networktypes.ErrNodeDeactivated.ABCICode(), ct.Code, ct.Log)
	require.Equal(t, networktypes.ModuleName, ct.Codespace, ct.Log)

	bad := f.signTxWith(t, signOpts{chainID: "some-other-chain"}, node, f.gasLimit(t, status), nil, status)
	check := func(code uint32, codespace, log string) {
		t.Helper()
		require.Equal(t, sdkerrors.ErrUnauthorized.ABCICode(), code, log)
		require.Equal(t, sdkerrors.RootCodespace, codespace, log)
		require.Contains(t, log, "signature verification failed")
		require.NotContains(t, log, "deactivated")
	}
	ct, err = f.app.CheckTx(&abci.RequestCheckTx{Tx: bad, Type: abci.CheckTxType_New})
	require.NoError(t, err)
	check(ct.Code, ct.Codespace, ct.Log)
	res = f.nextBlock(t, bad)
	check(res[0].Code, res[0].Codespace, res[0].Log)
}

// testAnteOrder (plan 8, ordering) fixes the order of the Cosmos ante chain:
// the fee-exemption caps run before SetUpContextDecorator, MinGasPriceDecorator
// is wrapped in the zero-fee skip, and admission runs after signature
// verification and the sequence increment. The distro memo decorator runs
// after the SDK's memo check and before admission, where a refusal is
// cheapest. (A refused vote uses no allowance wherever the decorator sits:
// an ante failure discards every ante write.)
func testAnteOrder(t *testing.T, f *appFixture) {
	opts := f.app.anteHandlerOptions(f.app.GetTxConfig(), 0)
	decs := nodelabsante.CosmosDecorators(f.queryCtx(), opts)
	names := make([]string, len(decs))
	index := map[string]int{}
	for i, d := range decs {
		names[i] = fmt.Sprintf("%T", d)
		if _, dup := index[names[i]]; !dup {
			index[names[i]] = i
		}
	}
	at := func(name string) int {
		i, ok := index[name]
		require.True(t, ok, "%s not in the chain %v", name, names)
		return i
	}
	caps := at("ante.capsDecorator")
	require.Less(t, caps, at("ante.SetUpContextDecorator"), names)
	skip := at("ante.skipIfZeroFeeDecorator")
	require.Equal(t, "cosmos.MinGasPriceDecorator", reflect.ValueOf(decs[skip]).FieldByName("wrapped").Elem().Type().String())
	admission := at("ante.admissionDecorator")
	require.Greater(t, admission, at("ante.SigVerificationDecorator"), names)
	require.Greater(t, admission, at("ante.IncrementSequenceDecorator"), names)
	require.Less(t, caps, skip)
	require.Less(t, caps, at("ante.DeductFeeDecorator"))
	memo := at("ante.MemoDecorator")
	require.Greater(t, memo, at("ante.ValidateMemoDecorator"), names)
	require.Less(t, memo, admission, names)
	t.Logf("cosmos ante chain: %v", names)
}

// testCapsRejectionGasWanted (audit finding 2): a zero-fee transaction the
// caps reject reports gas_wanted 0, not the -1 of baseapp's infinite gas
// meter, in a block and at CheckTx, and it used no gas. An accepted one
// reports the gas it declared.
func testCapsRejectionGasWanted(t *testing.T, f *appFixture) {
	activate, _ := f.activateMsg()
	limit := f.gasLimit(t, activate)
	res := f.nextBlock(t, f.signTx(t, f.key, limit, nil, activate))
	require.Zero(t, res[0].Code, res[0].Log)
	require.Equal(t, int64(limit), res[0].GasWanted)
	require.Positive(t, res[0].GasUsed)

	over, _ := f.activateMsg()
	node := f.newNode(t)
	statusA := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}
	statusB := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String(), Payload: networktypes.NodeStatusPayload{Os: "linux"}}
	full := strings.Repeat("x", networktypes.MaxStatusFieldLen)
	oversized := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String(), Payload: networktypes.NodeStatusPayload{Device: full, Os: full, Hostname: full, NodeInfo: full}}
	for _, tc := range []struct {
		name string
		bz   []byte
		code uint32
	}{
		{"gas over its limit", f.signTx(t, f.key, f.gasLimit(t, over)+1, nil, over), sdkerrors.ErrInvalidGasLimit.ABCICode()},
		{"two status updates", f.signTx(t, node, f.gasLimit(t, statusA, statusB), nil, statusA, statusB), sdkerrors.ErrTooManySignatures.ABCICode()},
		{"msg over its size", f.signTx(t, node, f.gasLimit(t, oversized), nil, oversized), sdkerrors.ErrTxTooLarge.ABCICode()},
	} {
		ct, err := f.app.CheckTx(&abci.RequestCheckTx{Tx: tc.bz, Type: abci.CheckTxType_New})
		require.NoError(t, err)
		require.Equal(t, tc.code, ct.Code, "%s: %s", tc.name, ct.Log)
		require.Zero(t, ct.GasWanted, tc.name)
		require.Zero(t, ct.GasUsed, tc.name)

		res := f.nextBlock(t, tc.bz)
		require.Equal(t, tc.code, res[0].Code, "%s: %s", tc.name, res[0].Log)
		require.Zero(t, res[0].GasWanted, tc.name)
		require.Zero(t, res[0].GasUsed, tc.name)
	}
}

// testZeroFeeTxFields records (FE-4) what current code allows on a zero-fee
// transaction: a memo (within x/auth's max_memo_characters) and a timeout
// height are accepted. A fee granter is accepted only if it has granted the
// signer a fee allowance: x/auth's fee deduction asks x/feegrant to use the
// grant even for a zero fee (the grant is not drawn down), and fails without
// one.
func testZeroFeeTxFields(t *testing.T, f *appFixture) {
	maxMemo := f.app.AccountKeeper.GetParams(f.queryCtx()).MaxMemoCharacters
	memo := make([]byte, maxMemo)
	for i := range memo {
		memo[i] = 'm'
	}
	send := func(o signOpts) *abci.ExecTxResult {
		node := f.newNode(t)
		msg := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}
		return f.nextBlock(t, f.signTxWith(t, o, node, f.gasLimit(t, msg), nil, msg))[0]
	}
	for _, o := range []signOpts{{memo: string(memo)}, {timeoutHeight: uint64(f.height + 100)}} {
		res := send(o)
		require.Zero(t, res.Code, "%+v: %s", o, res.Log)
	}

	res := send(signOpts{granter: f.operator.addr})
	require.Equal(t, sdkerrors.ErrNotFound.ABCICode(), res.Code, res.Log)
	require.Contains(t, res.Log, "fee-grant not found")

	res = send(signOpts{granter: f.operator.addr, grant: true})
	require.Zero(t, res.Code, res.Log)
}

// testDynamicFeeCheckerRequired (second audit, finding 4): the ante handler's
// options are rejected without the dynamic fee checker, which the
// fee-exemption gate delegates paid transactions to. Accepting them would
// panic on every Cosmos transaction.
func testDynamicFeeCheckerRequired(t *testing.T, f *appFixture) {
	opts := f.app.anteHandlerOptions(f.app.GetTxConfig(), 0)
	require.NoError(t, opts.Validate())
	opts.DynamicFeeChecker = false
	require.ErrorIs(t, opts.Validate(), sdkerrors.ErrLogic)
	require.ErrorContains(t, opts.Validate(), "dynamic fee checker is required")
}

// testFeeExemptHandlersChecked (second audit, finding 7): the start-up check
// passes for the app's gate and fails for a gate listing a type URL that has
// no message handler. NewApp panics with its error.
func testFeeExemptHandlersChecked(t *testing.T, f *appFixture) {
	router := f.app.MsgServiceRouter()
	require.NoError(t, checkFeeExemptHandlers(f.app.FeeExemptGate, router))

	msgs := append(networktypes.FeeExemptMessages(), feeexempt.Message{TypeURL: "/network.v1.MsgNoSuchMsg", MaxGas: 1_000, MaxBytes: 64, MaxPerTx: 1})
	g, err := feeexemptante.NewGate(f.app.FeeExemptGate.Options(), feeexemptante.Registration{Messages: msgs, Admission: f.app.NetworkKeeper})
	require.NoError(t, err)
	require.EqualError(t, checkFeeExemptHandlers(g, router), "fee-exempt message /network.v1.MsgNoSuchMsg has no message handler")
}

// msgValuesAsSent returns the value of each message's Any in the
// transaction bytes bz: the message's bytes as sent. It uses the generated
// decoders, which keep an Any's value as it was encoded (the SDK's
// transaction decoder re-encodes it).
func msgValuesAsSent(t *testing.T, bz []byte) [][]byte {
	t.Helper()
	var raw txtypes.TxRaw
	require.NoError(t, raw.Unmarshal(bz))
	var body txtypes.TxBody
	require.NoError(t, body.Unmarshal(raw.BodyBytes))
	values := make([][]byte, len(body.Messages))
	for i, m := range body.Messages {
		values[i] = m.Value
	}
	return values
}

// rawSign signs body and auth info bytes exactly as given (SIGN_MODE_DIRECT,
// as signTx signs) and encodes the transaction.
func (f *appFixture) rawSign(t *testing.T, signer testAccount, bodyBz, authInfoBz []byte) []byte {
	t.Helper()
	acc := f.app.AccountKeeper.GetAccount(f.queryCtx(), signer.addr)
	require.NotNil(t, acc)
	doc := &txtypes.SignDoc{BodyBytes: bodyBz, AuthInfoBytes: authInfoBz, ChainId: testChainID, AccountNumber: acc.GetAccountNumber()}
	signBytes, err := doc.Marshal()
	require.NoError(t, err)
	sig, err := signer.priv.Sign(signBytes)
	require.NoError(t, err)
	bz, err := (&txtypes.TxRaw{BodyBytes: bodyBz, AuthInfoBytes: authInfoBz, Signatures: [][]byte{sig}}).Marshal()
	require.NoError(t, err)
	return bz
}

// padMsg re-signs the transaction bz with message i padded, as sent, to n
// bytes by an unknown non-critical field (number 1024). The SDK's decoder
// accepts such a field and drops it, so the decoded message is unchanged.
func (f *appFixture) padMsg(t *testing.T, signer testAccount, bz []byte, i, n int) []byte {
	t.Helper()
	var raw txtypes.TxRaw
	require.NoError(t, raw.Unmarshal(bz))
	var body txtypes.TxBody
	require.NoError(t, body.Unmarshal(raw.BodyBytes))
	value := body.Messages[i].Value
	for k := 0; ; k++ {
		pad := protowire.AppendTag(nil, 1024, protowire.BytesType)
		pad = protowire.AppendBytes(pad, bytes.Repeat([]byte{'x'}, k))
		if len(value)+len(pad) == n {
			body.Messages[i].Value = append(append([]byte(nil), value...), pad...)
			break
		}
		require.Less(t, len(value)+len(pad), n, "cannot pad msg %d to %d bytes", i, n)
	}
	bodyBz, err := body.Marshal()
	require.NoError(t, err)
	return f.rawSign(t, signer, bodyBz, raw.AuthInfoBytes)
}

// testPaddedMsgRejected (second audit, finding 2): the audit's padded
// activation. The first of ten activations is padded, as sent, with an
// unknown field that fills the transaction to its size limit. Decoded, the
// message is its honest size; as sent it is far over its type's 384 bytes.
// It is rejected at CheckTx and in a block, and the node is not activated.
func testPaddedMsgRejected(t *testing.T, f *appFixture) {
	kt := keyTypes[0]
	op := newMeasureOperator(t, f, kt, kt.gen(t).addr, f.nodeType, "nodelabs.node.trust")
	msgs, nodes := op.activations(10, func() sdk.AccAddress { return kt.gen(t).addr })
	l := f.app.FeeExemptGate.LimitsFor(msgs)
	honest := f.signTx(t, op.key, l.Gas, nil, msgs...)
	first := len(msgValuesAsSent(t, honest)[0])
	// Grow the first message by what the transaction has spare, less a few
	// bytes for the longer length prefixes.
	padded := f.padMsg(t, op.key, honest, 0, first+int(l.Bytes)-len(honest)-8)
	require.LessOrEqual(t, uint64(len(padded)), l.Bytes, "the padded tx is within its size limit")
	sent := uint64(len(msgValuesAsSent(t, padded)[0]))
	a := allowanceOf(t, msgs[0])
	require.Greater(t, sent, a.MaxBytes)

	tx, err := f.app.GetTxConfig().TxDecoder()(padded)
	require.NoError(t, err)
	require.LessOrEqual(t, feeexemptante.MsgSize(tx.GetMsgs()[0]), a.MaxBytes, "decoded, the message is within its size")

	want := fmt.Sprintf("zero-fee tx msg 0 (%s) is %d bytes: max bytes of the type is %d", a.TypeURL, sent, a.MaxBytes)
	ct, err := f.app.CheckTx(&abci.RequestCheckTx{Tx: padded, Type: abci.CheckTxType_New})
	require.NoError(t, err)
	require.Equal(t, sdkerrors.ErrTxTooLarge.ABCICode(), ct.Code, ct.Log)
	require.Contains(t, ct.Log, want)
	res := f.nextBlock(t, padded)
	require.Equal(t, sdkerrors.ErrTxTooLarge.ABCICode(), res[0].Code, res[0].Log)
	require.Contains(t, res[0].Log, want)
	require.Zero(t, res[0].GasUsed)
	_, found, err := f.app.NetworkKeeper.GetNode(f.queryCtx(), nodes[0])
	require.NoError(t, err)
	require.False(t, found)
	t.Logf("padded activation: %d B as sent, %d B decoded, tx %d B of its %d B limit: %s", sent, feeexemptante.MsgSize(tx.GetMsgs()[0]), len(padded), l.Bytes, res[0].Log)
}

// testMsgSizeAsSentBoundary (second audit, finding 2): a status update
// whose message is exactly 2,048 bytes as sent is accepted, and one of 2,049
// bytes as sent is rejected, although both decode to the same small message.
func testMsgSizeAsSentBoundary(t *testing.T, f *appFixture) {
	node := f.newNode(t)
	status := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String(), Payload: networktypes.NodeStatusPayload{Os: "linux"}}
	a := allowanceOf(t, status)
	require.Equal(t, uint64(networktypes.UpdateNodeStatusMaxBytes), a.MaxBytes)
	l := f.app.FeeExemptGate.LimitsFor([]sdk.Msg{status})
	honest := f.signTx(t, node, l.Gas, nil, status)
	require.Less(t, feeexemptante.MsgSize(status), uint64(100))

	over := f.padMsg(t, node, honest, 0, int(a.MaxBytes)+1)
	require.Equal(t, int(a.MaxBytes)+1, len(msgValuesAsSent(t, over)[0]))
	require.LessOrEqual(t, uint64(len(over)), l.Bytes)
	res := f.nextBlock(t, over)
	require.Equal(t, sdkerrors.ErrTxTooLarge.ABCICode(), res[0].Code, res[0].Log)
	require.Contains(t, res[0].Log, "is 2049 bytes: max bytes of the type is 2048")

	at := f.padMsg(t, node, honest, 0, int(a.MaxBytes))
	require.Equal(t, int(a.MaxBytes), len(msgValuesAsSent(t, at)[0]))
	res = f.nextBlock(t, at)
	require.Zero(t, res[0].Code, res[0].Log)
	t.Logf("status update of 2,048 B as sent: tx %d B of its %d B limit, used %d of %d gas", len(at), l.Bytes, res[0].GasUsed, l.Gas)
}

// statusOfSize returns a status update from node whose message is exactly n
// bytes (MsgSize), n between about 1,600 and 2,100: three payload fields at
// their maximum and a fourth that makes up the rest.
func statusOfSize(t *testing.T, node testAccount, n uint64) *networktypes.MsgUpdateNodeStatus {
	t.Helper()
	msg := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}
	msg.Payload.Device = strings.Repeat("d", networktypes.MaxStatusFieldLen)
	msg.Payload.Os = strings.Repeat("o", networktypes.MaxStatusFieldLen)
	msg.Payload.Hostname = strings.Repeat("h", networktypes.MaxStatusFieldLen)
	for k := 0; feeexemptante.MsgSize(msg) < n; k++ {
		msg.Payload.NodeInfo = strings.Repeat("n", k)
	}
	require.Equal(t, n, feeexemptante.MsgSize(msg))
	return msg
}

// testSimulateZeroFeeTakesZeroFeePath (second audit, finding 1) pins how
// simulation treats a transaction of listed messages: with fee 0 it is a
// zero-fee transaction and gets the zero-fee limits and admission, so a
// status update over its type's size is rejected; the same transaction
// simulated with a fee of one unit of the fee denom is a paid one and
// returns a gas estimate, which then carries the paid transaction.
func testSimulateZeroFeeTakesZeroFeePath(t *testing.T, f *appFixture) {
	node := f.newNode(t)
	f.fund(t, node.addr)
	big := statusOfSize(t, node, networktypes.UpdateNodeStatusMaxBytes+1)

	_, _, err := f.app.Simulate(f.signTx(t, node, 0, nil, big))
	require.ErrorIs(t, err, sdkerrors.ErrTxTooLarge)
	require.ErrorContains(t, err, "zero-fee tx msg 0 (/network.v1.MsgUpdateNodeStatus) is 2049 bytes: max bytes of the type is 2048")

	one := sdk.NewCoins(sdk.NewInt64Coin(evmDenom(), 1))
	gi, _, err := f.app.Simulate(f.signTx(t, node, 0, one, big))
	require.NoError(t, err)
	require.Positive(t, gi.GasUsed)

	gas := gi.GasUsed * 13 / 10
	res := f.nextBlock(t, f.signTx(t, node, gas, f.paidFee(gas), big))
	require.Zero(t, res[0].Code, res[0].Log)
	t.Logf("simulated with a one-unit fee: estimate %d gas; paid with %d declared, used %d", gi.GasUsed, gas, res[0].GasUsed)
}
