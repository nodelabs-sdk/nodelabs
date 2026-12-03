package app

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/module"
	authtx "github.com/cosmos/cosmos-sdk/x/auth/tx"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/cosmos/cosmos-sdk/x/authz"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	nodelabsante "github.com/nodelabs-sdk/nodelabs/app/ante"
	feeexemptkeeper "github.com/nodelabs-sdk/nodelabs/x/feeexempt/keeper"
	feeexempttypes "github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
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

func (f *appFixture) setDisabled(t *testing.T, disabled ...string) {
	t.Helper()
	p, err := f.app.FeeExemptKeeper.GetParams(f.queryCtx())
	require.NoError(t, err)
	p.DisabledMessages = disabled
	_, err = feeexemptkeeper.NewMsgServerImpl(f.app.FeeExemptKeeper).UpdateParams(f.uncachedCtx(), &feeexempttypes.MsgUpdateParams{
		Authority: authtypes.NewModuleAddress(govtypes.ModuleName).String(),
		Params:    p,
	})
	require.NoError(t, err)
	f.nextBlock(t)
}

// testOffSwitch (plan 5.5, stage 5): a zero-fee transaction holding a
// switched-off msg is rejected by the fee checks and uses no quota; the same
// msg with a fee succeeds; switching it back on restores it. MsgUpdateParams
// rejects an unknown, duplicate or unsorted entry.
func testOffSwitch(t *testing.T, f *appFixture) {
	statusURL := sdk.MsgTypeURL(&networktypes.MsgUpdateNodeStatus{})
	node := f.newNode(t)
	f.fund(t, node.addr)
	status := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}

	f.setDisabled(t, statusURL)
	before := f.statusCount(t, node)
	res := f.nextBlock(t, f.signTx(t, node, f.gasLimit(t, status), nil, status))
	require.Equal(t, sdkerrors.ErrInsufficientFee.ABCICode(), res[0].Code, res[0].Log)
	require.Equal(t, before, f.statusCount(t, node), "a rejected switched-off msg uses no quota")

	// The Messages query reports it.
	q, err := feeexemptkeeper.NewQuerier(f.app.FeeExemptKeeper).Messages(f.queryCtx(), &feeexempttypes.QueryMessagesRequest{})
	require.NoError(t, err)
	for _, m := range q.Messages {
		require.Equal(t, m.TypeUrl == statusURL, m.Disabled, m.TypeUrl)
	}

	// With a fee it goes through. A paid msg skips admission (FE-3), so it
	// uses no quota either.
	res = f.nextBlock(t, f.signTx(t, node, 200_000, f.paidFee(200_000), status))
	require.Zero(t, res[0].Code, res[0].Log)
	require.Equal(t, before, f.statusCount(t, node))

	// Switched back on, zero-fee works again and is counted.
	f.setDisabled(t)
	res = f.nextBlock(t, f.signTx(t, node, f.gasLimit(t, status), nil, status))
	require.Zero(t, res[0].Code, res[0].Log)
	require.Equal(t, before+1, f.statusCount(t, node))

	// Bad entries are rejected.
	ms := feeexemptkeeper.NewMsgServerImpl(f.app.FeeExemptKeeper)
	activateURL := sdk.MsgTypeURL(&networktypes.MsgActivateNode{})
	for _, bad := range [][]string{
		{"/network.v1.MsgNoSuchThing"},
		{statusURL, statusURL},
		{statusURL, activateURL}, // "/network.v1.MsgUpdateNodeStatus" > "/network.v1.MsgActivateNode"
	} {
		p, err := f.app.FeeExemptKeeper.GetParams(f.queryCtx())
		require.NoError(t, err)
		p.DisabledMessages = bad
		_, err = ms.UpdateParams(f.uncachedCtx(), &feeexempttypes.MsgUpdateParams{Authority: authtypes.NewModuleAddress(govtypes.ModuleName).String(), Params: p})
		require.ErrorIs(t, err, feeexempttypes.ErrInvalidParams, "%v", bad)
	}
	// And by genesis validation, through the module manager (what
	// "nodelabsd genesis validate-genesis" uses).
	basic, ok := f.app.BasicModuleManager[feeexempttypes.ModuleName].(module.HasGenesisBasics)
	require.True(t, ok)
	for _, bad := range []string{`["/network.v1.MsgNoSuchThing"]`, `["` + statusURL + `","` + statusURL + `"]`, `["` + statusURL + `","` + activateURL + `"]`} {
		doc := []byte(`{"params":{"max_gas":"700000","max_msgs":"10","max_tx_bytes":"50000","base_gas":"80000","base_tx_bytes":"256","disabled_messages":` + bad + `}}`)
		require.Error(t, basic.ValidateGenesis(f.app.AppCodec(), f.app.GetTxConfig(), doc), bad)
	}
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

// testAdmissionAfterSignatureVerification (plan 8, ordering): a zero-fee
// transaction with a bad signature is rejected before admission, so it uses
// no quota.
func testAdmissionAfterSignatureVerification(t *testing.T, f *appFixture) {
	node := f.newNode(t)
	status := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}
	before := f.statusCount(t, node)
	bz := f.signTxWith(t, signOpts{chainID: "some-other-chain"}, node, f.gasLimit(t, status), nil, status)
	res := f.nextBlock(t, bz)
	require.Equal(t, sdkerrors.ErrUnauthorized.ABCICode(), res[0].Code, res[0].Log)
	require.Equal(t, before, f.statusCount(t, node))
}

// testAnteOrder (plan 8, ordering) fixes the order of the Cosmos ante chain:
// the fee-exemption caps run before SetUpContextDecorator (and first of the
// gate's decorators, since they record its answer), MinGasPriceDecorator is
// wrapped in the zero-fee skip, and admission runs after signature
// verification and the sequence increment.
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

	caps, err := f.app.FeeExemptKeeper.GetParams(f.queryCtx())
	require.NoError(t, err)
	tooMany := make([]sdk.Msg, caps.MaxMsgs+1)
	for i := range tooMany {
		tooMany[i], _ = f.activateMsg()
	}
	over, _ := f.activateMsg()
	for _, tc := range []struct {
		name string
		bz   []byte
		code uint32
	}{
		{"gas over its limit", f.signTx(t, f.key, f.gasLimit(t, over)+1, nil, over), sdkerrors.ErrInvalidGasLimit.ABCICode()},
		{"too many msgs", f.signTx(t, f.key, caps.MaxGas, nil, tooMany...), sdkerrors.ErrTooManySignatures.ABCICode()},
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

// testSettingsReadBeforeGasMeter (plan 5.5): the gate reads the settings once
// per zero-fee transaction, in the caps decorator, before any gas meter is
// handed out. So the same transaction uses the same gas through the app's
// ante chain whether disabled_messages is empty or holds entries: a read
// charged to the transaction would cost more with the longer list.
func testSettingsReadBeforeGasMeter(t *testing.T, f *appFixture) {
	node := f.newNode(t)
	status := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}
	bz := f.signTx(t, node, f.gasLimit(t, status), nil, status)
	tx, err := f.app.GetTxConfig().TxDecoder()(bz)
	require.NoError(t, err)
	params, err := f.app.FeeExemptKeeper.GetParams(f.queryCtx())
	require.NoError(t, err)

	anteGas := func(disabled ...string) uint64 {
		t.Helper()
		ctx, _ := f.uncachedCtx().CacheContext()
		p := params
		p.DisabledMessages = disabled
		require.NoError(t, f.app.FeeExemptKeeper.SetParams(ctx, p))
		ctx = ctx.WithTxBytes(bz).WithIsCheckTx(true).WithConsensusParams(*simtestutil.DefaultConsensusParams)
		newCtx, err := f.app.AnteHandler()(ctx, tx, false)
		require.NoError(t, err)
		return newCtx.GasMeter().GasConsumed()
	}
	none := anteGas()
	some := anteGas(sdk.MsgTypeURL(&networktypes.MsgActivateNode{}), sdk.MsgTypeURL(&networktypes.MsgDeactivateNode{}))
	require.Positive(t, none)
	require.Equal(t, none, some, "the settings read is charged to no transaction")
	t.Logf("zero-fee status update through the ante chain: %d gas with no disabled entries and with two", none)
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
