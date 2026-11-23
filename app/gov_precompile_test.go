package app

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	cmn "github.com/cosmos/evm/precompiles/common"
	govprecompile "github.com/cosmos/evm/precompiles/gov"
	"github.com/cosmos/evm/x/vm/statedb"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/address"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/baseapp"
	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	"github.com/cosmos/cosmos-sdk/types/query"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/govtally"
	licensekeeper "github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	licensetestutil "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// Fakes for the keepers gov is built with. Only what these tests reach.

type fakeAccountKeeper struct{ codec address.Codec }

func (f fakeAccountKeeper) AddressCodec() address.Codec                           { return f.codec }
func (fakeAccountKeeper) GetAccount(context.Context, sdk.AccAddress) sdk.AccountI { return nil }
func (fakeAccountKeeper) GetModuleAddress(name string) sdk.AccAddress {
	return authtypes.NewModuleAddress(name)
}

func (fakeAccountKeeper) GetModuleAccount(_ context.Context, name string) sdk.ModuleAccountI {
	return authtypes.NewEmptyModuleAccount(name)
}
func (fakeAccountKeeper) SetModuleAccount(context.Context, sdk.ModuleAccountI) {}

type fakeBankKeeper struct{ balances map[string]sdk.Coins }

func (b *fakeBankKeeper) GetAllBalances(_ context.Context, a sdk.AccAddress) sdk.Coins {
	return b.balances[a.String()]
}

func (b *fakeBankKeeper) GetBalance(_ context.Context, a sdk.AccAddress, d string) sdk.Coin {
	return sdk.NewCoin(d, b.balances[a.String()].AmountOf(d))
}
func (b *fakeBankKeeper) LockedCoins(context.Context, sdk.AccAddress) sdk.Coins { return nil }
func (b *fakeBankKeeper) SpendableCoins(ctx context.Context, a sdk.AccAddress) sdk.Coins {
	return b.GetAllBalances(ctx, a)
}

func (b *fakeBankKeeper) move(from, to string, amt sdk.Coins) error {
	bal, neg := b.balances[from].SafeSub(amt...)
	if neg {
		return fmt.Errorf("%s: insufficient funds", from)
	}
	b.balances[from] = bal
	b.balances[to] = b.balances[to].Add(amt...)
	return nil
}

func (b *fakeBankKeeper) SendCoinsFromModuleToAccount(_ context.Context, m string, to sdk.AccAddress, amt sdk.Coins) error {
	return b.move("module:"+m, to.String(), amt)
}

func (b *fakeBankKeeper) SendCoinsFromAccountToModule(_ context.Context, from sdk.AccAddress, m string, amt sdk.Coins) error {
	return b.move(from.String(), "module:"+m, amt)
}

func (b *fakeBankKeeper) BurnCoins(_ context.Context, m string, amt sdk.Coins) error {
	return b.move("module:"+m, "burned", amt)
}

type fakeDistrKeeper struct{}

func (fakeDistrKeeper) FundCommunityPool(context.Context, sdk.Coins, sdk.AccAddress) error {
	return nil
}

// fakeStakingKeeper has no validators or delegations: the tests are about
// what a tally writes and deletes, not about stake weights.
type fakeStakingKeeper struct{ codec address.Codec }

func (s fakeStakingKeeper) ValidatorAddressCodec() address.Codec { return s.codec }
func (fakeStakingKeeper) IterateBondedValidatorsByPower(context.Context, func(int64, stakingtypes.ValidatorI) bool) error {
	return nil
}

func (fakeStakingKeeper) TotalBondedTokens(context.Context) (math.Int, error) {
	return math.NewInt(1_000_000), nil
}

func (fakeStakingKeeper) IterateDelegations(context.Context, sdk.AccAddress, func(int64, stakingtypes.DelegationI) bool) error {
	return nil
}

// fakeEVMKeeper is the statedb keeper. The precompile calls in these tests
// touch no EVM accounts or storage, so only the store keys matter: the
// statedb snapshots exactly these stores around a precompile call.
type fakeEVMKeeper struct {
	keys map[string]*storetypes.KVStoreKey
}

func (fakeEVMKeeper) GetAccount(sdk.Context, common.Address) *statedb.Account { return nil }
func (fakeEVMKeeper) GetState(sdk.Context, common.Address, common.Hash) common.Hash {
	return common.Hash{}
}
func (fakeEVMKeeper) GetCode(sdk.Context, common.Hash) []byte             { return nil }
func (fakeEVMKeeper) GetCodeHash(sdk.Context, common.Address) common.Hash { return common.Hash{} }
func (fakeEVMKeeper) ForEachStorage(sdk.Context, common.Address, func(common.Hash, common.Hash) bool) {
}
func (fakeEVMKeeper) SetAccount(sdk.Context, common.Address, statedb.Account) error { return nil }
func (fakeEVMKeeper) DeleteState(sdk.Context, common.Address, common.Hash)          {}
func (fakeEVMKeeper) SetState(sdk.Context, common.Address, common.Hash, []byte)     {}
func (fakeEVMKeeper) DeleteCode(sdk.Context, []byte)                                {}
func (fakeEVMKeeper) SetCode(sdk.Context, []byte, []byte)                           {}
func (fakeEVMKeeper) DeleteAccount(sdk.Context, common.Address) error               { return nil }
func (k fakeEVMKeeper) KVStoreKeys() map[string]*storetypes.KVStoreKey              { return k.keys }

// govPrecompileFixture is a real gov keeper running the license tally
// function over a real license keeper, the stock gov precompile on it, and
// the wrapper the app registers in its place.
type govPrecompileFixture struct {
	ctx     sdk.Context
	keys    map[string]*storetypes.KVStoreKey
	gk      *govkeeper.Keeper
	lk      licensekeeper.Keeper
	bank    *fakeBankKeeper
	stock   *govprecompile.Precompile
	wrapped vm.PrecompiledContract
}

const testDenom = "stake"

func newGovPrecompileFixture(t *testing.T) *govPrecompileFixture {
	t.Helper()
	keys := map[string]*storetypes.KVStoreKey{
		govtypes.StoreKey:     storetypes.NewKVStoreKey(govtypes.StoreKey),
		licensetypes.StoreKey: storetypes.NewKVStoreKey(licensetypes.StoreKey),
	}
	ctx := testutil.DefaultContextWithKeys(keys, map[string]*storetypes.TransientStoreKey{"t": storetypes.NewTransientStoreKey("t")}, nil).
		WithBlockHeader(cmtproto.Header{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Height: 10})

	encCfg := moduletestutil.MakeTestEncodingConfig()
	v1.RegisterInterfaces(encCfg.InterfaceRegistry)
	licensetypes.RegisterInterfaces(encCfg.InterfaceRegistry)
	accCodec := addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	sk := fakeStakingKeeper{codec: addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32ValidatorAddrPrefix())}
	authority := authtypes.NewModuleAddress(govtypes.ModuleName).String()

	lk := licensekeeper.NewKeeper(encCfg.Codec, runtime.NewKVStoreService(keys[licensetypes.StoreKey]), log.NewNopLogger(), authority,
		licensetestutil.NewFakeAccountKeeper(), licensekeeper.WithVotingConfig(LicenseVotingConfig()))
	gen := licensetypes.DefaultGenesis()
	gen.Params.Owner = sdk.AccAddress(make([]byte, 20)).String()
	for _, id := range []string{LicenseTypeFullNode, LicenseTypeNanoNode} {
		gen.LicenseTypes = append(gen.LicenseTypes, licensetypes.LicenseType{
			Id: id, MaxSupply: math.NewInt(1000), IssuedCount: math.ZeroInt(), ActiveCount: math.ZeroInt(), RevokedCount: math.ZeroInt(),
		})
	}
	require.NoError(t, lk.InitGenesis(ctx, gen))

	msr := baseapp.NewMsgServiceRouter()
	msr.SetInterfaceRegistry(encCfg.InterfaceRegistry)
	bank := &fakeBankKeeper{balances: map[string]sdk.Coins{}}
	gk := govkeeper.NewKeeper(encCfg.Codec, runtime.NewKVStoreService(keys[govtypes.StoreKey]), fakeAccountKeeper{codec: accCodec}, bank, sk,
		fakeDistrKeeper{}, msr, govtypes.DefaultConfig(), authority,
		govkeeper.WithCustomCalculateVoteResultsAndVotingPowerFn(govtally.NewTallyFn(lk, sk, accCodec)))
	gk.SetHooks(govtypes.NewMultiGovHooks(govtally.NewHooks(lk, gk)))
	require.NoError(t, gk.ProposalID.Set(ctx, 1))
	require.NoError(t, gk.Params.Set(ctx, v1.DefaultParams()))
	require.NoError(t, gk.Constitution.Set(ctx, "constitution"))

	stock := govprecompile.NewPrecompile(govkeeper.NewMsgServerImpl(gk), govkeeper.NewQueryServer(gk), nil, encCfg.Codec, accCodec)
	return &govPrecompileFixture{
		ctx: ctx, keys: keys, gk: gk, lk: lk, bank: bank,
		stock: stock, wrapped: readOnlyQueryGovPrecompile{stock},
	}
}

// call runs one precompile call the way an EVM transaction does: on a
// StateDB over the block context, then committed back to it. It returns the
// output, the error and the cosmos events the call left on the context.
func (f *govPrecompileFixture) call(t *testing.T, p vm.PrecompiledContract, caller common.Address, method string, args ...interface{}) ([]byte, error, sdk.Events) {
	t.Helper()
	input, err := govprecompile.ABI.Pack(method, args...)
	require.NoError(t, err)

	ctx := f.ctx.WithEventManager(sdk.NewEventManager()).WithGasMeter(storetypes.NewInfiniteGasMeter())
	sdb := statedb.New(ctx, fakeEVMKeeper{keys: f.keys}, statedb.NewEmptyTxConfig())
	evm := vm.NewEVM(vm.BlockContext{BlockNumber: big.NewInt(ctx.BlockHeight()), Time: uint64(ctx.BlockTime().Unix())}, sdb, params.TestChainConfig, vm.Config{})
	contract := vm.NewContract(caller, p.Address(), uint256.NewInt(0), 50_000_000, nil)
	contract.Input = input

	out, runErr := p.Run(evm, contract, false)
	if runErr == nil {
		// A successful transaction commits everything the call wrote.
		require.NoError(t, sdb.Commit())
	}
	return out, runErr, ctx.EventManager().Events()
}

func (f *govPrecompileFixture) votes(t *testing.T, id uint64) []v1.Vote {
	t.Helper()
	var out []v1.Vote
	require.NoError(t, f.gk.Votes.Walk(f.ctx, collections.NewPrefixedPairRange[uint64, sdk.AccAddress](id),
		func(_ collections.Pair[uint64, sdk.AccAddress], v v1.Vote) (bool, error) {
			out = append(out, v)
			return false, nil
		}))
	return out
}

func hasEvent(events sdk.Events, typ string) bool {
	for _, e := range events {
		if e.Type == typ {
			return true
		}
	}
	return false
}

func ethAddr(name string) common.Address {
	var a common.Address
	copy(a[:], name)
	return a
}

// openProposal submits, funds and votes a proposal through the wrapper's
// transaction methods, so they are exercised too. Two holders vote; one holds
// a counted license so the license tally has something to record.
func (f *govPrecompileFixture) openProposal(t *testing.T) uint64 {
	t.Helper()
	proposer, depositor := ethAddr("proposer"), ethAddr("depositor")
	voterA, voterB := ethAddr("voter-a"), ethAddr("voter-b")
	f.bank.balances[sdk.AccAddress(proposer.Bytes()).String()] = sdk.NewCoins(sdk.NewInt64Coin(testDenom, 6_000_000))
	f.bank.balances[sdk.AccAddress(depositor.Bytes()).String()] = sdk.NewCoins(sdk.NewInt64Coin(testDenom, 6_000_000))

	ms := licensekeeper.NewMsgServerImpl(f.lk)
	owner := sdk.AccAddress(make([]byte, 20)).String()
	require.NoError(t, f.lk.Grants.Set(f.ctx, owner, licensetypes.ActionIssue, LicenseTypeFullNode))
	_, err := ms.IssueLicenses(f.ctx, &licensetypes.MsgIssueLicenses{Issuer: owner, Entries: []licensetypes.IssueLicenseEntry{
		{LicenseTypeId: LicenseTypeFullNode, Holder: sdk.AccAddress(voterA.Bytes()).String(), StartDate: "2026-01-01", Count: 1},
	}})
	require.NoError(t, err)

	proposal := []byte(`{"messages":[],"metadata":"ipfs://lg8","title":"lg8","summary":"regression"}`)
	half := []cmn.Coin{{Denom: testDenom, Amount: big.NewInt(5_000_000)}}
	_, err, _ = f.call(t, f.wrapped, proposer, govprecompile.SubmitProposalMethod, proposer, proposal, half)
	require.NoError(t, err, "submitProposal through the wrapper")
	p, err := f.gk.Proposals.Get(f.ctx, 1)
	require.NoError(t, err)
	require.Equal(t, v1.StatusDepositPeriod, p.Status)

	_, err, _ = f.call(t, f.wrapped, depositor, govprecompile.DepositMethod, depositor, uint64(1), half)
	require.NoError(t, err, "deposit through the wrapper")
	p, err = f.gk.Proposals.Get(f.ctx, 1)
	require.NoError(t, err)
	require.Equal(t, v1.StatusVotingPeriod, p.Status, "the deposit reached the minimum")

	_, err, _ = f.call(t, f.wrapped, voterA, govprecompile.VoteMethod, voterA, uint64(1), uint8(v1.OptionYes), "")
	require.NoError(t, err, "vote through the wrapper")
	_, err, _ = f.call(t, f.wrapped, voterB, govprecompile.VoteMethod, voterB, uint64(1), uint8(v1.OptionNo), "")
	require.NoError(t, err, "vote through the wrapper")
	require.Len(t, f.votes(t, 1), 2)
	return 1
}

// TestGovPrecompileQueriesCannotWrite is the LG-8 regression test: a
// getTallyResult call from a transaction leaves the proposal's votes, the
// license tally records and the events unchanged, as do the other query
// methods, while the transaction methods still work.
func TestGovPrecompileQueriesCannotWrite(t *testing.T) {
	f := newGovPrecompileFixture(t)
	id := f.openProposal(t)
	caller := ethAddr("anyone")
	votesBefore := f.votes(t, id)
	propBefore, err := f.gk.Proposals.Get(f.ctx, id)
	require.NoError(t, err)

	out, err, events := f.call(t, f.wrapped, caller, govprecompile.GetTallyResultMethod, id)
	require.NoError(t, err)
	require.NotEmpty(t, out, "the query still answers")

	require.Equal(t, votesBefore, f.votes(t, id), "votes unchanged")
	has, err := f.lk.LicenseTallies.Has(f.ctx, id)
	require.NoError(t, err)
	require.False(t, has, "no license tally record written")
	require.False(t, hasEvent(events, licensetypes.EventTypeLicenseTally), "no license tally event")
	require.Empty(t, events, "no events at all")
	propAfter, err := f.gk.Proposals.Get(f.ctx, id)
	require.NoError(t, err)
	require.Equal(t, propBefore, propAfter)

	// Every other query method is read-only too.
	for _, q := range []struct {
		method string
		args   []interface{}
	}{
		{govprecompile.GetVotesMethod, []interface{}{id, query.PageRequest{Limit: 10}}},
		{govprecompile.GetVoteMethod, []interface{}{id, ethAddr("voter-a")}},
		{govprecompile.GetProposalMethod, []interface{}{id}},
		{govprecompile.GetDepositsMethod, []interface{}{id, query.PageRequest{Limit: 10}}},
		{govprecompile.GetParamsMethod, nil},
		{govprecompile.GetConstitutionMethod, nil},
	} {
		_, err, events := f.call(t, f.wrapped, caller, q.method, q.args...)
		require.NoError(t, err, q.method)
		require.Empty(t, events, q.method)
		require.Equal(t, votesBefore, f.votes(t, id), q.method)
	}

	// The real tally at the end of the voting period still sees the votes.
	require.Len(t, f.votes(t, id), 2)
}

// TestStockGovPrecompileTallyQueryErasesVotes pins the bug the wrapper
// closes: the same call through the unwrapped stock precompile, committed as
// a transaction, deletes the votes and writes the license tally record and
// event. If this ever stops failing in the stock precompile, the wrapper is
// no longer needed.
func TestStockGovPrecompileTallyQueryErasesVotes(t *testing.T) {
	f := newGovPrecompileFixture(t)
	id := f.openProposal(t)

	_, err, events := f.call(t, f.stock, ethAddr("anyone"), govprecompile.GetTallyResultMethod, id)
	require.NoError(t, err)
	require.Empty(t, f.votes(t, id), "stock: votes erased by a query")
	has, err := f.lk.LicenseTallies.Has(f.ctx, id)
	require.NoError(t, err)
	require.True(t, has, "stock: license tally record written by a query")
	require.True(t, hasEvent(events, licensetypes.EventTypeLicenseTally), "stock: license tally event emitted by a query")
}

// TestGovPrecompileWrapperKeepsTransactionWrites: a transaction method's
// writes and events still commit through the wrapper.
func TestGovPrecompileWrapperKeepsTransactionWrites(t *testing.T) {
	f := newGovPrecompileFixture(t)
	id := f.openProposal(t)
	voter := ethAddr("voter-c")
	_, err, events := f.call(t, f.wrapped, voter, govprecompile.VoteMethod, voter, id, uint8(v1.OptionAbstain), "")
	require.NoError(t, err)
	require.Len(t, f.votes(t, id), 3)
	require.True(t, hasEvent(events, govtypes.EventTypeProposalVote))
}
