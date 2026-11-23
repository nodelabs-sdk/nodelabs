package govtally

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"cosmossdk.io/core/address"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/baseapp"
	addresscodec "github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// The fakes below stand in for the keepers a real gov keeper is built with.
// They are plain map-backed structs rather than gomock mocks so randomized
// tests can describe a validator set and its delegations as data, and so
// deposit refunds and burns can be read back as balances.

var (
	accCodec = addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix())
	valCodec = addresscodec.NewBech32Codec(sdk.GetConfig().GetBech32ValidatorAddrPrefix())
)

type fakeAccountKeeper struct{}

func (fakeAccountKeeper) AddressCodec() address.Codec { return accCodec }
func (fakeAccountKeeper) GetAccount(context.Context, sdk.AccAddress) sdk.AccountI {
	return nil
}

func (fakeAccountKeeper) GetModuleAddress(name string) sdk.AccAddress {
	return authtypes.NewModuleAddress(name)
}

func (fakeAccountKeeper) GetModuleAccount(_ context.Context, name string) sdk.ModuleAccountI {
	return authtypes.NewEmptyModuleAccount(name)
}
func (fakeAccountKeeper) SetModuleAccount(context.Context, sdk.ModuleAccountI) {}

// fakeBankKeeper tracks account and module balances and what was burned.
type fakeBankKeeper struct {
	accounts map[string]sdk.Coins
	modules  map[string]sdk.Coins
	burned   sdk.Coins
}

func newFakeBankKeeper() *fakeBankKeeper {
	return &fakeBankKeeper{accounts: map[string]sdk.Coins{}, modules: map[string]sdk.Coins{}}
}

func (b *fakeBankKeeper) GetAllBalances(_ context.Context, addr sdk.AccAddress) sdk.Coins {
	return b.accounts[addr.String()]
}

func (b *fakeBankKeeper) GetBalance(_ context.Context, addr sdk.AccAddress, denom string) sdk.Coin {
	return sdk.NewCoin(denom, b.accounts[addr.String()].AmountOf(denom))
}
func (b *fakeBankKeeper) LockedCoins(context.Context, sdk.AccAddress) sdk.Coins { return nil }
func (b *fakeBankKeeper) SpendableCoins(ctx context.Context, addr sdk.AccAddress) sdk.Coins {
	return b.GetAllBalances(ctx, addr)
}

func (b *fakeBankKeeper) SendCoinsFromModuleToAccount(_ context.Context, module string, rcpt sdk.AccAddress, amt sdk.Coins) error {
	bal, neg := b.modules[module].SafeSub(amt...)
	if neg {
		return fmt.Errorf("module %s: insufficient funds", module)
	}
	b.modules[module] = bal
	b.accounts[rcpt.String()] = b.accounts[rcpt.String()].Add(amt...)
	return nil
}

func (b *fakeBankKeeper) SendCoinsFromAccountToModule(_ context.Context, sender sdk.AccAddress, module string, amt sdk.Coins) error {
	bal, neg := b.accounts[sender.String()].SafeSub(amt...)
	if neg {
		return fmt.Errorf("account %s: insufficient funds", sender)
	}
	b.accounts[sender.String()] = bal
	b.modules[module] = b.modules[module].Add(amt...)
	return nil
}

func (b *fakeBankKeeper) BurnCoins(_ context.Context, module string, amt sdk.Coins) error {
	bal, neg := b.modules[module].SafeSub(amt...)
	if neg {
		return fmt.Errorf("module %s: insufficient funds to burn", module)
	}
	b.modules[module] = bal
	b.burned = b.burned.Add(amt...)
	return nil
}

type fakeDistrKeeper struct{}

func (fakeDistrKeeper) FundCommunityPool(context.Context, sdk.Coins, sdk.AccAddress) error {
	return nil
}

// fakeStakingKeeper serves a fixed validator set and delegations. Only
// validators with bonded status are iterated, as the real keeper does.
type fakeStakingKeeper struct {
	validators  []stakingtypes.Validator
	delegations map[string][]stakingtypes.Delegation // keyed by delegator bech32
	totalBonded math.Int
}

func (s *fakeStakingKeeper) ValidatorAddressCodec() address.Codec { return valCodec }

func (s *fakeStakingKeeper) IterateBondedValidatorsByPower(_ context.Context, fn func(int64, stakingtypes.ValidatorI) bool) error {
	var i int64
	for _, v := range s.validators {
		if !v.IsBonded() {
			continue
		}
		if fn(i, v) {
			break
		}
		i++
	}
	return nil
}

func (s *fakeStakingKeeper) TotalBondedTokens(context.Context) (math.Int, error) {
	return s.totalBonded, nil
}

func (s *fakeStakingKeeper) IterateDelegations(_ context.Context, delegator sdk.AccAddress, fn func(int64, stakingtypes.DelegationI) bool) error {
	for i, d := range s.delegations[delegator.String()] {
		if fn(int64(i), d) {
			break
		}
	}
	return nil
}

// govFixture is a real gov keeper over its own store, built with the fakes.
type govFixture struct {
	keeper  *govkeeper.Keeper
	ctx     sdk.Context
	bank    *fakeBankKeeper
	staking *fakeStakingKeeper
}

// newGovFixture builds a gov keeper. A nil tallyFn keeps gov's default.
func newGovFixture(t *testing.T, sk *fakeStakingKeeper, tallyFn govkeeper.CalculateVoteResultsAndVotingPowerFn) *govFixture {
	t.Helper()

	key := storetypes.NewKVStoreKey(govtypes.StoreKey)
	testCtx := testutil.DefaultContextWithDB(t, key, storetypes.NewTransientStoreKey("transient_test"))
	ctx := testCtx.Ctx.WithBlockHeader(cmtproto.Header{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Height: 1})

	encCfg := moduletestutil.MakeTestEncodingConfig()
	v1.RegisterInterfaces(encCfg.InterfaceRegistry)

	bank := newFakeBankKeeper()
	var opts []govkeeper.InitOption
	if tallyFn != nil {
		opts = append(opts, govkeeper.WithCustomCalculateVoteResultsAndVotingPowerFn(tallyFn))
	}
	k := govkeeper.NewKeeper(
		encCfg.Codec, runtime.NewKVStoreService(key), fakeAccountKeeper{}, bank, sk, fakeDistrKeeper{},
		baseapp.NewMsgServiceRouter(), govtypes.DefaultConfig(), authtypes.NewModuleAddress(govtypes.ModuleName).String(),
		opts...,
	)
	require.NoError(t, k.ProposalID.Set(ctx, 1))
	require.NoError(t, k.Params.Set(ctx, v1.DefaultParams()))
	require.NoError(t, k.Constitution.Set(ctx, "constitution"))

	return &govFixture{keeper: k, ctx: ctx, bank: bank, staking: sk}
}
