package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"
	cmtcrypto "github.com/cometbft/cometbft/crypto"
	cmted25519 "github.com/cometbft/cometbft/crypto/ed25519"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	cmttypes "github.com/cometbft/cometbft/types"
	dbm "github.com/cosmos/cosmos-db"

	"cosmossdk.io/log"
	"cosmossdk.io/math"

	"cosmossdk.io/x/feegrant"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	clienttx "github.com/cosmos/cosmos-sdk/client/tx"
	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	cryptotypes "github.com/cosmos/cosmos-sdk/crypto/types"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/module"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
	authsigning "github.com/cosmos/cosmos-sdk/x/auth/signing"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"

	appconfig "github.com/nodelabs-sdk/nodelabs/config"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	licensetest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	networkkeeper "github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

const testChainID = "nodelabs-test"

// TestMain gives the tests the chain's bech32 prefix, as the binary sets it
// in main, so encoded addresses and their costs are the chain's.
func TestMain(m *testing.M) {
	cfg := sdk.GetConfig()
	appconfig.SetBech32Prefixes(cfg)
	cfg.Seal()
	os.Exit(m.Run())
}

// testAccount is a key the tests sign with.
type testAccount struct {
	priv cryptotypes.PrivKey
	addr sdk.AccAddress
}

func newTestAccount() testAccount {
	priv := secp256k1.GenPrivKey()
	if seed := nextTestKeySeed(); seed != nil {
		priv = secp256k1.GenPrivKeyFromSecret(seed)
	}
	return testAccount{priv: priv, addr: sdk.AccAddress(priv.PubKey().Address())}
}

// testKeys, when not nil, makes the keys the tests generate the same in
// every run: each is derived from the next value of the counter instead of
// read from the system's random source. A test that compares two runs of
// one chain sets it (see TestMetricsDoNotChangeTheChain).
var testKeys *uint64

// nextTestKeySeed returns the secret of the next deterministic key, or nil
// when keys are random.
func nextTestKeySeed() []byte {
	if testKeys == nil {
		return nil
	}
	*testKeys++
	return []byte(fmt.Sprintf("nodelabs test key %d", *testKeys))
}

// testConsPubKey is a new consensus key for the genesis validator.
func testConsPubKey() cmtcrypto.PubKey {
	if seed := nextTestKeySeed(); seed != nil {
		return cmted25519.GenPrivKeyFromSecret(seed).PubKey()
	}
	return cmted25519.GenPrivKey().PubKey()
}

// appFixture is a whole app on an in-memory database, past genesis, with
// one operator holding licenses of a registered node type and one authorized
// activation key. Blocks are produced with FinalizeBlock and Commit, so a
// delivered transaction runs the real ante chain.
type appFixture struct {
	app      *NodelabsApp
	height   int64
	time     time.Time
	operator testAccount
	key      testAccount
	nodeType string
	// msgSizes, when set, records the largest message size of each type
	// that deliver sends (the measurement test).
	msgSizes map[string]uint64
}

func newAppFixture(t *testing.T) *appFixture {
	t.Helper()
	return newAppFixtureWith(t, nil)
}

// newAppFixtureWith is newAppFixture with distroGenesis, when it is not nil,
// as the distro module's genesis, and the app's distribution types starting
// on the genesis day, 2026-01-05. With none, the app's own distro genesis
// is used and the types start on testDistroStartDate, after the genesis.
func newAppFixtureWith(t *testing.T, distroGenesis *distrotypes.GenesisState) *appFixture {
	t.Helper()
	if distroGenesis != nil {
		useDistroStartDate(t, "2026-01-05")
	} else {
		useDistroStartDate(t, testDistroStartDate)
	}
	useTestLicenseWeights(t)

	app := NewApp(log.NewNopLogger(), dbm.NewMemDB(), nil, true,
		simtestutil.AppOptionsMap{"home": t.TempDir()}, baseapp.SetChainID(testChainID))

	valSet := cmttypes.NewValidatorSet([]*cmttypes.Validator{cmttypes.NewValidator(testConsPubKey(), 1)})
	valAcc := newTestAccount()
	genAcc := authtypes.NewBaseAccount(valAcc.addr, valAcc.priv.PubKey(), 0, 0)
	balance := banktypes.Balance{
		Address: valAcc.addr.String(),
		Coins:   sdk.NewCoins(sdk.NewCoin(sdk.DefaultBondDenom, math.NewInt(100_000_000_000_000))),
	}
	genesis, err := simtestutil.GenesisStateWithValSet(app.AppCodec(), app.DefaultGenesis(), valSet, []authtypes.GenesisAccount{genAcc}, balance)
	require.NoError(t, err)
	// The EVM module needs metadata for its denom.
	evmGenesis := NewEVMGenesisState()
	var bankGenesis banktypes.GenesisState
	app.AppCodec().MustUnmarshalJSON(genesis[banktypes.ModuleName], &bankGenesis)
	bankGenesis.DenomMetadata = append(bankGenesis.DenomMetadata, banktypes.Metadata{
		Description: "test EVM denom",
		DenomUnits: []*banktypes.DenomUnit{
			{Denom: evmGenesis.Params.EvmDenom, Exponent: 0},
			{Denom: "atom", Exponent: 18},
		},
		Base:    evmGenesis.Params.EvmDenom,
		Display: "atom",
		Name:    "Atom",
		Symbol:  "ATOM",
	})
	genesis[banktypes.ModuleName] = app.AppCodec().MustMarshalJSON(&bankGenesis)
	if distroGenesis != nil {
		genesis[distrotypes.ModuleName] = app.AppCodec().MustMarshalJSON(distroGenesis)
	}
	stateBytes, err := json.Marshal(genesis)
	require.NoError(t, err)

	start := time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC)
	_, err = app.InitChain(&abci.RequestInitChain{
		ChainId:         testChainID,
		Time:            start,
		Validators:      []abci.ValidatorUpdate{},
		ConsensusParams: simtestutil.DefaultConsensusParams,
		AppStateBytes:   stateBytes,
		InitialHeight:   1,
	})
	require.NoError(t, err)

	f := &appFixture{app: app, height: 0, time: start, operator: newTestAccount(), key: newTestAccount(), nodeType: "nodelabs.trust"}
	f.nextBlock(t)

	// Seed the licensing and the key directly in committed state. The paid
	// msgs that would normally do this are not what these tests are about.
	ctx := f.uncachedCtx()
	const licenseType = testLicenseType
	licensetest.SeedActiveLicenses(t, app.LicenseKeeper, ctx, f.operator.addr.String(), licenseType, 10)
	require.NoError(t, app.NetworkKeeper.NodeTypes.Set(ctx, f.nodeType, networktypes.NodeType{Id: f.nodeType, LicenseTypeId: licenseType}))
	require.NoError(t, app.NetworkKeeper.NodeTypeByLicenseType.Set(ctx, licenseType, f.nodeType))
	for _, acc := range []testAccount{f.operator, f.key} {
		app.AccountKeeper.SetAccount(ctx, app.AccountKeeper.NewAccountWithAddress(ctx, acc.addr))
	}
	_, err = networkkeeper.NewMsgServerImpl(app.NetworkKeeper).AuthorizeActivationKey(ctx, &networktypes.MsgAuthorizeActivationKey{
		Operator:          f.operator.addr.String(),
		ActivationAddress: f.key.addr.String(),
	})
	require.NoError(t, err)
	f.nextBlock(t)
	return f
}

func (f *appFixture) header() cmtproto.Header {
	return cmtproto.Header{ChainID: testChainID, Height: f.height, Time: f.time}
}

// uncachedCtx writes straight to the committed stores; the next Commit
// persists the writes.
func (f *appFixture) uncachedCtx() sdk.Context {
	return f.app.NewUncachedContext(false, f.header())
}

// queryCtx reads the last committed state.
func (f *appFixture) queryCtx() sdk.Context {
	return f.app.NewContextLegacy(true, f.header())
}

// onFinalizeBlock, when set, is given every block's FinalizeBlock response
// before the block is committed.
var onFinalizeBlock func(*abci.ResponseFinalizeBlock)

// nextBlock produces a block holding txs and commits it.
func (f *appFixture) nextBlock(t *testing.T, txs ...[]byte) []*abci.ExecTxResult {
	t.Helper()
	f.height++
	f.time = f.time.Add(5 * time.Second)
	res, err := f.app.FinalizeBlock(&abci.RequestFinalizeBlock{Height: f.height, Time: f.time, Txs: txs})
	require.NoError(t, err)
	if onFinalizeBlock != nil {
		onFinalizeBlock(res)
	}
	_, err = f.app.Commit()
	require.NoError(t, err)
	return res.TxResults
}

// signTx builds and signs a transaction with signer's current account number
// and sequence, a zero fee unless fee is given, and the declared gas.
func (f *appFixture) signTx(t *testing.T, signer testAccount, gas uint64, fee sdk.Coins, msgs ...sdk.Msg) []byte {
	t.Helper()
	return f.signTxWith(t, signOpts{}, signer, gas, fee, msgs...)
}

// signOpts changes how signTxWith builds a transaction.
type signOpts struct {
	// chainID, when set, is signed over instead of the chain's, which makes
	// the signature invalid.
	chainID string
	// build, when set, is applied to the builder before signing.
	build func(client.TxBuilder)
	// memo, timeoutHeight and granter are set on the transaction.
	memo          string
	timeoutHeight uint64
	granter       sdk.AccAddress
	// grant, with granter, first has granter grant the signer a basic fee
	grant bool
	// seqOffset is added to the signer's sequence: a transaction meant to
	// follow another not yet in a block.
	seqOffset uint64
}

func (f *appFixture) signTxWith(t *testing.T, o signOpts, signer testAccount, gas uint64, fee sdk.Coins, msgs ...sdk.Msg) []byte {
	t.Helper()
	txCfg := f.app.GetTxConfig()
	acc := f.app.AccountKeeper.GetAccount(f.queryCtx(), signer.addr)
	require.NotNil(t, acc, "account %s does not exist", signer.addr)

	b := txCfg.NewTxBuilder()
	require.NoError(t, b.SetMsgs(msgs...))
	b.SetGasLimit(gas)
	b.SetFeeAmount(fee)
	b.SetMemo(o.memo)
	b.SetTimeoutHeight(o.timeoutHeight)
	if o.granter != nil {
		b.SetFeeGranter(o.granter)
		if o.grant {
			require.NoError(t, f.app.FeeGrantKeeper.GrantAllowance(f.uncachedCtx(), o.granter, signer.addr, &feegrant.BasicAllowance{}))
			f.nextBlock(t)
		}
	}
	if o.build != nil {
		o.build(b)
	}
	chainID := testChainID
	if o.chainID != "" {
		chainID = o.chainID
	}
	mode := signing.SignMode_SIGN_MODE_DIRECT
	require.NoError(t, b.SetSignatures(signing.SignatureV2{
		PubKey:   signer.priv.PubKey(),
		Data:     &signing.SingleSignatureData{SignMode: mode},
		Sequence: acc.GetSequence() + o.seqOffset,
	}))
	sig, err := clienttx.SignWithPrivKey(f.queryCtx(), mode, authsigning.SignerData{
		ChainID:       chainID,
		AccountNumber: acc.GetAccountNumber(),
		Sequence:      acc.GetSequence() + o.seqOffset,
		PubKey:        signer.priv.PubKey(),
		Address:       signer.addr.String(),
	}, b, signer.priv, txCfg, acc.GetSequence()+o.seqOffset)
	require.NoError(t, err)
	require.NoError(t, b.SetSignatures(sig))
	bz, err := txCfg.TxEncoder()(b.GetTx())
	require.NoError(t, err)
	return bz
}

// gasLimit is the gas limit the gate gives a zero-fee transaction carrying
// msgs: the most it may declare.
func (f *appFixture) gasLimit(t *testing.T, msgs ...sdk.Msg) uint64 {
	t.Helper()
	return f.app.FeeExemptGate.LimitsFor(msgs).Gas
}

func (f *appFixture) activateMsg() (*networktypes.MsgActivateNode, testAccount) {
	node := newTestAccount()
	return &networktypes.MsgActivateNode{
		ActivationAddress: f.key.addr.String(),
		Operator:          f.operator.addr.String(),
		NodeAddress:       node.addr.String(),
		NodeType:          f.nodeType,
	}, node
}

// TestFeeExemptApp runs the app-level fee-exemption tests on one chain.
//
// They share a chain because cosmos/evm sets process-wide EVM configuration
// in its InitGenesis and refuses to set it twice outside builds tagged
// "test", which make test does not use. The subtests run in order.
func TestFeeExemptApp(t *testing.T) {
	f := newAppFixture(t)
	steps := []struct {
		name string
		run  func(*testing.T, *appFixture)
	}{
		{"ZeroFeeNetworkMsgsThroughAnteChain", testZeroFeeNetworkMsgsThroughAnteChain},
		{"WrappedMsgIsNotZeroFee", testWrappedMsgIsNotZeroFee},
		{"EthereumTxPathRejectsFeeExemptMsg", testEthereumTxPathRejectsFeeExemptMsg},
		{"ZeroFeePriorityIsZero", testZeroFeePriorityIsZero},
		{"QuotaUsedWhenMsgFails", testQuotaUsedWhenMsgFails},
		{"OverQuotaRejectedAtCheckTx", testOverQuotaRejectedAtCheckTx},
		{"AdmissionAfterSignatureVerification", testAdmissionAfterSignatureVerification},
		{"AnteOrder", testAnteOrder},
		{"DynamicFeeCheckerRequired", testDynamicFeeCheckerRequired},
		{"FeeExemptHandlersChecked", testFeeExemptHandlersChecked},
		{"PaddedMsgRejected", testPaddedMsgRejected},
		{"MsgSizeAsSentBoundary", testMsgSizeAsSentBoundary},
		{"SimulateZeroFeeTakesZeroFeePath", testSimulateZeroFeeTakesZeroFeePath},
		{"AdmittedMarkReachesHandler", testAdmittedMarkReachesHandler},
		{"ZeroFeeTxFields", testZeroFeeTxFields},
		{"CapsRejectionGasWanted", testCapsRejectionGasWanted},
		{"MeasureNetworkMsgs", testMeasureNetworkMsgs},
		{"TenActivationsFitCeiling", testTenActivationsFitCeiling},
		{"OverlongAddressNeedsFee", testOverlongAddressNeedsFee},
		{"MigrationFromV040Alpha2", testMigrationFromV040Alpha2},
		{"GenesisExportImport", testNetworkGenesisExportImport},
	}
	for _, step := range steps {
		if !t.Run(step.name, func(t *testing.T) { step.run(t, f) }) {
			t.FailNow()
		}
	}
}

// testZeroFeeNetworkMsgsThroughAnteChain runs the three x/network fee-exempt
// msgs as real zero-fee transactions through the app's ante chain: each is
// admitted and executed, and a zero-fee transaction over a limit is rejected.
func testZeroFeeNetworkMsgsThroughAnteChain(t *testing.T, f *appFixture) {
	// coinless fails if any of accs holds coins. No step before this one
	// funds an account.
	coinless := func(accs ...testAccount) {
		t.Helper()
		for _, acc := range accs {
			require.True(t, f.app.BankKeeper.GetAllBalances(f.queryCtx(), acc.addr).IsZero(), "%s holds coins", acc.addr)
		}
	}
	coinless(f.key, f.operator)

	// Activation, signed by the activation key.
	activate, node := f.activateMsg()
	res := f.nextBlock(t, f.signTx(t, f.key, f.gasLimit(t, activate), nil, activate))
	require.Len(t, res, 1)
	require.Zero(t, res[0].Code, res[0].Log)
	t.Logf("zero-fee activation: gas used %d", res[0].GasUsed)

	n, found, err := f.app.NetworkKeeper.GetNode(f.queryCtx(), node.addr.String())
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, networktypes.NodeActive, n.Status)

	// Status update, signed by the node.
	status := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String(), Payload: networktypes.NodeStatusPayload{Os: "linux"}}
	res = f.nextBlock(t, f.signTx(t, node, f.gasLimit(t, status), nil, status))
	require.Zero(t, res[0].Code, res[0].Log)
	t.Logf("zero-fee status update: gas used %d", res[0].GasUsed)

	// Deactivation, signed by the operator.
	deactivate := &networktypes.MsgDeactivateNode{Signer: f.operator.addr.String(), NodeAddress: node.addr.String()}
	res = f.nextBlock(t, f.signTx(t, f.operator, f.gasLimit(t, deactivate), nil, deactivate))
	require.Zero(t, res[0].Code, res[0].Log)
	t.Logf("zero-fee deactivation: gas used %d", res[0].GasUsed)

	n, _, err = f.app.NetworkKeeper.GetNode(f.queryCtx(), node.addr.String())
	require.NoError(t, err)
	require.Equal(t, networktypes.NodeDeactivated, n.Status)

	// The activation key, the node and the operator held no coins, and each
	// sent a zero-fee transaction that succeeded: no fee was needed or
	// taken.
	coinless(f.key, node, f.operator)

	// Declared gas one over the transaction's limit.
	activate, _ = f.activateMsg()
	res = f.nextBlock(t, f.signTx(t, f.key, f.gasLimit(t, activate)+1, nil, activate))
	require.Equal(t, sdkerrors.ErrInvalidGasLimit.ABCICode(), res[0].Code, res[0].Log)

	// Eleven activations: one more than the type's quantity.
	eleven := make([]sdk.Msg, 11)
	for i := range eleven {
		eleven[i], _ = f.activateMsg()
	}
	res = f.nextBlock(t, f.signTx(t, f.key, FeeExemptMaxGas, nil, eleven...))
	require.Equal(t, sdkerrors.ErrTooManySignatures.ABCICode(), res[0].Code, res[0].Log)
	require.Contains(t, res[0].Log, "more than 10 /network.v1.MsgActivateNode msgs")

	// Two status updates in one transaction: a status update's quantity is
	// one.
	activate, node = f.activateMsg()
	res = f.nextBlock(t, f.signTx(t, f.key, f.gasLimit(t, activate), nil, activate))
	require.Zero(t, res[0].Code, res[0].Log)
	two := []sdk.Msg{
		&networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()},
		&networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String(), Payload: networktypes.NodeStatusPayload{Os: "linux"}},
	}
	res = f.nextBlock(t, f.signTx(t, node, f.gasLimit(t, two...), nil, two...))
	require.Equal(t, sdkerrors.ErrTooManySignatures.ABCICode(), res[0].Code, res[0].Log)
	require.Contains(t, res[0].Log, "more than 1 /network.v1.MsgUpdateNodeStatus msgs")
	// One alone goes through.
	res = f.nextBlock(t, f.signTx(t, node, f.gasLimit(t, two[0]), nil, two[0]))
	require.Zero(t, res[0].Code, res[0].Log)

	// One message over its type's size in a transaction under its size
	// limit: a status update of 2,049 bytes is rejected although its
	// transaction is under 2,304.
	oversized := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String()}
	oversized.Payload.Device = strings.Repeat("d", networktypes.MaxStatusFieldLen)
	oversized.Payload.Os = strings.Repeat("o", networktypes.MaxStatusFieldLen)
	oversized.Payload.Hostname = strings.Repeat("h", networktypes.MaxStatusFieldLen)
	for n := 0; feeexemptante.MsgSize(oversized) < networktypes.UpdateNodeStatusMaxBytes+1; n++ {
		oversized.Payload.NodeInfo = strings.Repeat("n", n)
	}
	require.Equal(t, uint64(networktypes.UpdateNodeStatusMaxBytes+1), feeexemptante.MsgSize(oversized))
	bz := f.signTx(t, node, f.gasLimit(t, oversized), nil, oversized)
	require.Less(t, uint64(len(bz)), f.app.FeeExemptGate.LimitsFor([]sdk.Msg{oversized}).Bytes)
	res = f.nextBlock(t, bz)
	require.Equal(t, sdkerrors.ErrTxTooLarge.ABCICode(), res[0].Code, res[0].Log)
	require.Contains(t, res[0].Log, "is 2049 bytes: max bytes of the type is 2048")

	// Encoded size over the ceiling: a status update whose payload is valid
	// but larger than the ceiling. Its message is over its type's size as
	// well, which is checked first.
	activate, node = f.activateMsg()
	res = f.nextBlock(t, f.signTx(t, f.key, f.gasLimit(t, activate), nil, activate))
	require.Zero(t, res[0].Code, res[0].Log)
	big := networktypes.NodeStatusPayload{}
	for i := 0; i < networktypes.MaxStatusWorkloads; i++ {
		big.Workloads = append(big.Workloads, strings.Repeat("w", networktypes.MaxStatusFieldLen))
	}
	bigMsg := &networktypes.MsgUpdateNodeStatus{NodeAddress: node.addr.String(), Payload: big}
	tooBig := f.signTx(t, node, f.gasLimit(t, bigMsg), nil, bigMsg)
	require.Greater(t, uint64(len(tooBig)), FeeExemptMaxTxBytes)
	res = f.nextBlock(t, tooBig)
	require.Equal(t, sdkerrors.ErrTxTooLarge.ABCICode(), res[0].Code, res[0].Log)
	require.Contains(t, res[0].Log, "max bytes of the type is 2048")
}

// testNetworkGenesisExportImport: the app's export of the x/network genesis,
// fee-exempt counters included, imported into emptied stores, exports
// identically.
func testNetworkGenesisExportImport(t *testing.T, f *appFixture) {
	modules := []string{networktypes.ModuleName}
	exported, err := f.app.ModuleManager.ExportGenesisForModules(f.queryCtx(), f.app.AppCodec(), modules)
	require.NoError(t, err)

	ctx, _ := f.uncachedCtx().CacheContext()
	for _, name := range modules {
		st := ctx.KVStore(f.app.GetKey(name))
		it := st.Iterator(nil, nil)
		var keys [][]byte
		for ; it.Valid(); it.Next() {
			keys = append(keys, it.Key())
		}
		require.NoError(t, it.Close())
		for _, k := range keys {
			st.Delete(k)
		}
	}
	for _, name := range modules {
		mod, ok := f.app.ModuleManager.Modules[name].(module.HasABCIGenesis)
		require.True(t, ok)
		mod.InitGenesis(ctx, f.app.AppCodec(), exported[name])
	}
	reexported, err := f.app.ModuleManager.ExportGenesisForModules(ctx, f.app.AppCodec(), modules)
	require.NoError(t, err)
	for _, name := range modules {
		require.JSONEq(t, string(exported[name]), string(reexported[name]), name)
	}
}
