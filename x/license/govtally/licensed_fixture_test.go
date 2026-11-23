package govtally

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/cosmos/cosmos-sdk/x/gov"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	licensekeeper "github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	licensetestutil "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// The voting configuration nodelabsd runs with.
const (
	trustType = "nodelabs.node.trust"
	nanoType  = "nodelabs.node.nano"
)

var nodelabsVotingConfig = licensetypes.VotingConfig{
	CountedTypes: []licensetypes.CountedType{{ID: trustType, Weight: 20}, {ID: nanoType, Weight: 1}},
	Cap:          4000,
}

var govAuthority = authtypes.NewModuleAddress(govtypes.ModuleName).String()

// licensedFixture is a real gov keeper running NewTallyFn and NewHooks over a
// real license keeper with the voting configuration, both on one store.
type licensedFixture struct {
	*govFixture
	lk    licensekeeper.Keeper
	lms   licensetypes.MsgServer
	owner string
	ids   map[string][]uint64 // issued license ids by holder+type
}

type fixtureOpts struct {
	// brokenHooks points the hooks at a gov keeper over an empty store, so
	// every hook call fails.
	brokenHooks bool
}

func newLicensedFixture(t *testing.T, sk *fakeStakingKeeper, opts ...fixtureOpts) *licensedFixture {
	t.Helper()
	var o fixtureOpts
	if len(opts) > 0 {
		o = opts[0]
	}

	govKey := storetypes.NewKVStoreKey(govtypes.StoreKey)
	licKey := storetypes.NewKVStoreKey(licensetypes.StoreKey)
	emptyKey := storetypes.NewKVStoreKey("empty_gov")
	ctx := testutil.DefaultContextWithKeys(
		map[string]*storetypes.KVStoreKey{govtypes.StoreKey: govKey, licensetypes.StoreKey: licKey, "empty_gov": emptyKey},
		map[string]*storetypes.TransientStoreKey{"transient_test": storetypes.NewTransientStoreKey("transient_test")},
		nil,
	).WithBlockHeader(cmtproto.Header{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Height: 1})

	encCfg := moduletestutil.MakeTestEncodingConfig()
	v1.RegisterInterfaces(encCfg.InterfaceRegistry)
	licensetypes.RegisterInterfaces(encCfg.InterfaceRegistry)

	lk := licensekeeper.NewKeeper(encCfg.Codec, runtime.NewKVStoreService(licKey), log.NewNopLogger(), govAuthority,
		licensetestutil.NewFakeAccountKeeper(), licensekeeper.WithVotingConfig(nodelabsVotingConfig))
	lms := licensekeeper.NewMsgServerImpl(lk)

	msr := baseapp.NewMsgServiceRouter()
	msr.SetInterfaceRegistry(encCfg.InterfaceRegistry)
	licensetypes.RegisterMsgServer(msr, lms)

	bank := newFakeBankKeeper()
	newGov := func(key *storetypes.KVStoreKey) *govkeeper.Keeper {
		return govkeeper.NewKeeper(encCfg.Codec, runtime.NewKVStoreService(key), fakeAccountKeeper{}, bank, sk, fakeDistrKeeper{},
			msr, govtypes.DefaultConfig(), govAuthority, govkeeper.WithCustomCalculateVoteResultsAndVotingPowerFn(NewTallyFn(lk, sk, accCodec)))
	}
	gk := newGov(govKey)
	hooksGov := gk
	if o.brokenHooks {
		hooksGov = newGov(emptyKey)
	}
	gk.SetHooks(NewHooks(lk, hooksGov))
	require.NoError(t, gk.ProposalID.Set(ctx, 1))
	require.NoError(t, gk.Params.Set(ctx, v1.DefaultParams()))

	owner := sdk.AccAddress(make([]byte, 20)).String()
	gen := licensetypes.DefaultGenesis()
	gen.Params.Owner = owner
	for _, id := range []string{trustType, nanoType} {
		gen.LicenseTypes = append(gen.LicenseTypes, licensetypes.LicenseType{
			Id: id, MaxSupply: math.NewInt(1_000_000),
			IssuedCount: math.ZeroInt(), ActiveCount: math.ZeroInt(), RevokedCount: math.ZeroInt(),
		})
	}
	require.NoError(t, lk.InitGenesis(ctx, gen))
	for _, id := range []string{trustType, nanoType} {
		require.NoError(t, lk.Grants.Set(ctx, owner, licensetypes.ActionIssue, id))
		require.NoError(t, lk.Grants.Set(ctx, owner, licensetypes.ActionRevoke, id))
	}

	return &licensedFixture{
		govFixture: &govFixture{keeper: gk, ctx: ctx, bank: bank, staking: sk},
		lk:         lk, lms: lms, owner: owner, ids: map[string][]uint64{},
	}
}

func (f *licensedFixture) issue(t *testing.T, holder sdk.AccAddress, typeID string, n uint64) {
	t.Helper()
	res, err := f.lms.IssueLicenses(f.ctx, &licensetypes.MsgIssueLicenses{
		Issuer:  f.owner,
		Entries: []licensetypes.IssueLicenseEntry{{LicenseTypeId: typeID, Holder: holder.String(), StartDate: "2026-01-01", Count: n}},
	})
	require.NoError(t, err)
	f.ids[holder.String()+typeID] = append(f.ids[holder.String()+typeID], res.Ids...)
}

func (f *licensedFixture) revokeAll(t *testing.T, holder sdk.AccAddress, typeID string) {
	t.Helper()
	ids := f.ids[holder.String()+typeID]
	for len(ids) > 0 {
		n := min(len(ids), licensetypes.MaxRevokeBatchSize)
		_, err := f.lms.RevokeLicenses(f.ctx, &licensetypes.MsgRevokeLicenses{Revoker: f.owner, LicenseTypeId: typeID, LicenseIds: ids[:n]})
		require.NoError(t, err)
		ids = ids[n:]
	}
	delete(f.ids, holder.String()+typeID)
}

func (f *licensedFixture) setVotingParams(t *testing.T, p licensetypes.VotingParams) {
	t.Helper()
	_, err := f.lms.UpdateVotingParams(f.ctx, &licensetypes.MsgUpdateVotingParams{Authority: govAuthority, Params: p})
	require.NoError(t, err)
}

// submit creates a proposal with msgs, funds and deposits its minimum
// deposit, and returns its id with the deposit and depositor.
func (f *licensedFixture) submit(t *testing.T, expedited bool, msgs ...sdk.Msg) (uint64, sdk.Coins, sdk.AccAddress) {
	t.Helper()
	params, err := f.keeper.Params.Get(f.ctx)
	require.NoError(t, err)
	deposit := sdk.NewCoins(params.MinDeposit...)
	if expedited {
		deposit = sdk.NewCoins(params.ExpeditedMinDeposit...)
	}
	depositor := holderAddr(fmt.Sprintf("depositor-%d", len(f.bank.accounts)))
	f.bank.accounts[depositor.String()] = deposit
	p, err := f.keeper.SubmitProposal(f.ctx, msgs, "", "title", "summary", depositor, expedited)
	require.NoError(t, err)
	activated, err := f.keeper.AddDeposit(f.ctx, p.Id, depositor, deposit)
	require.NoError(t, err)
	require.True(t, activated)
	return p.Id, deposit, depositor
}

func (f *licensedFixture) vote(t *testing.T, id uint64, voter sdk.AccAddress, opts v1.WeightedVoteOptions) {
	t.Helper()
	require.NoError(t, f.keeper.AddVote(f.ctx, id, voter, opts, ""))
}

// endVoting advances past the proposal's voting end and runs gov's
// EndBlocker, returning the proposal as gov left it.
func (f *licensedFixture) endVoting(t *testing.T, id uint64) v1.Proposal {
	t.Helper()
	p, err := f.keeper.Proposals.Get(f.ctx, id)
	require.NoError(t, err)
	f.ctx = f.ctx.WithBlockTime(p.VotingEndTime.Add(time.Second)).WithBlockHeight(f.ctx.BlockHeight() + 1).
		WithEventManager(sdk.NewEventManager())
	require.NoError(t, gov.EndBlocker(f.ctx, f.keeper))
	p, err = f.keeper.Proposals.Get(f.ctx, id)
	require.NoError(t, err)
	return p
}

func (f *licensedFixture) record(t *testing.T, id uint64) licensetypes.LicenseTally {
	t.Helper()
	r, err := f.lk.LicenseTallies.Get(f.ctx, id)
	require.NoError(t, err)
	return r
}

func (f *licensedFixture) votes(t *testing.T, id uint64) int {
	t.Helper()
	n := 0
	require.NoError(t, f.keeper.Votes.Walk(f.ctx, collections.NewPrefixedPairRange[uint64, sdk.AccAddress](id),
		func(collections.Pair[uint64, sdk.AccAddress], v1.Vote) (bool, error) { n++; return false, nil }))
	return n
}

// stakeSet is one bonded validator holding all stake through its
// self-delegation, plus a delegator, so stake outcomes are set by the
// validator's vote alone and the delegator can be used to show delegators'
// licenses do not ride on the validator's vote.
type stakeSet struct {
	sk        *fakeStakingKeeper
	validator sdk.AccAddress
	delegator sdk.AccAddress
	tokens    math.Int
}

func newStakeSet() stakeSet {
	val := sdk.AccAddress([]byte("validator-operator-1"))
	del := sdk.AccAddress([]byte("delegator-account-01"))
	valAddr, _ := valCodec.BytesToString(val)
	tokens := math.NewInt(1_000_000)
	shares := math.LegacyNewDecFromInt(tokens)
	return stakeSet{
		sk: &fakeStakingKeeper{
			validators: []stakingtypes.Validator{{OperatorAddress: valAddr, Tokens: tokens, DelegatorShares: shares, Status: stakingtypes.Bonded}},
			delegations: map[string][]stakingtypes.Delegation{
				val.String(): {{DelegatorAddress: val.String(), ValidatorAddress: valAddr, Shares: shares.QuoInt64(2)}},
				del.String(): {{DelegatorAddress: del.String(), ValidatorAddress: valAddr, Shares: shares.QuoInt64(2)}},
			},
			totalBonded: tokens,
		},
		validator: val, delegator: del, tokens: tokens,
	}
}

func yes() v1.WeightedVoteOptions     { return v1.NewNonSplitVoteOption(v1.OptionYes) }
func no() v1.WeightedVoteOptions      { return v1.NewNonSplitVoteOption(v1.OptionNo) }
func abstain() v1.WeightedVoteOptions { return v1.NewNonSplitVoteOption(v1.OptionAbstain) }
func veto() v1.WeightedVoteOptions    { return v1.NewNonSplitVoteOption(v1.OptionNoWithVeto) }

func holderAddr(name string) sdk.AccAddress {
	b := make([]byte, 20)
	copy(b, name)
	return b
}
