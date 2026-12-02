package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	modulev2 "github.com/nodelabs-sdk/nodelabs/api/distro/module/v2"
	"github.com/nodelabs-sdk/nodelabs/x/distro"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func validParams() types.Params {
	p := types.DefaultParams()
	p.ChallengeBond = sdk.NewInt64Coin("stake", 1000)
	p.RewardDenom = "atoken"
	return p
}

func distType(id string) types.DistributionType {
	return types.DistributionType{Id: id, StartDay: 20500, Enabled: true, LimitRules: []types.LimitRule{{
		FromDay: 20500, Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr("0.5")},
		Base: types.BaseSchedule{OriginDay: 20500, CycleAmount: math.NewInt(1_000_000), CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2},
	}}}
}

// withTypes sets the distribution types and the state record each must have,
// and, when there is none, an algorithm version covering their start days.
func withTypes(gs *types.GenesisState, ts ...types.DistributionType) {
	gs.DistributionTypes = ts
	gs.TypeStates = nil
	for _, t := range ts {
		gs.TypeStates = append(gs.TypeStates, types.TypeState{DistributionType: t.Id})
	}
	if len(gs.AlgorithmVersions) == 0 {
		gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, ActivationDay: 20000}}
	}
}

func newMsgServer(f *keepertest.Fixture) types.MsgServer { return keeper.NewMsgServerImpl(f.Keeper) }

func queryServer(f *keepertest.Fixture) keeper.Querier { return keeper.NewQuerier(f.Keeper) }

// setup returns a fixture with an owner set and the types network and staking
// registered, as genesis would leave them.
func setup(t *testing.T) (*keepertest.Fixture, types.MsgServer, string) {
	f := keepertest.NewFixture(t)
	owner := sample.AccAddress()
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.Params.Owner = owner
	withTypes(gs, distType("network"), distType("staking"))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	return f, keeper.NewMsgServerImpl(f.Keeper), owner
}

func TestNoOwnerRejectsEveryGrant(t *testing.T) { // DV2.R2
	f := keepertest.NewFixture(t)
	ms := keeper.NewMsgServerImpl(f.Keeper)
	anyone := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: anyone, Grantee: anyone,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	can, err := f.Keeper.HasAction(f.Ctx, anyone, types.ActionWalletHold, "")
	require.NoError(t, err)
	require.False(t, can)
}

func TestGrantRevokeTransfer(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()

	// Scoped grants list several distribution types (DV2.R3 AC1).
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause, Scopes: []string{"network", "staking"}},
		{Action: types.ActionOperatorCapSet},
	}})
	require.NoError(t, err)
	for _, s := range []string{"network", "staking"} {
		require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, s))
	}
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionOperatorCapSet, ""))

	// Holding pause does not allow resume; cap.set does not allow cap.remove (DV2.R6 AC3).
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionResume, "network"), types.ErrUnauthorized)
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionOperatorCapRemove, ""), types.ErrUnauthorized)

	// An unregistered type as scope (DV2.R3 AC2), a scope on an unscoped
	// action (AC3), and no scope on a scoped action are rejected.
	// Each is a registered error, so clients get a real codespace and code.
	for _, c := range []struct {
		grants []accesstypes.ActionScopes
		want   *errorsmod.Error
	}{
		{[]accesstypes.ActionScopes{{Action: types.ActionDistributionReset, Scopes: []string{"nosuchtype"}}}, accesstypes.ErrInvalidScope},
		{[]accesstypes.ActionScopes{{Action: types.ActionWalletHold, Scopes: []string{"network"}}}, accesstypes.ErrInvalidScope},
		{[]accesstypes.ActionScopes{{Action: types.ActionDistributionReset}}, accesstypes.ErrInvalidScope},
		{[]accesstypes.ActionScopes{{Action: "not.an.action"}}, accesstypes.ErrInvalidAction},
		{nil, sdkerrors.ErrInvalidRequest},
	} {
		_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: c.grants})
		requireRegistered(t, err, c.want)
	}
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: "not-an-address",
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}})
	requireRegistered(t, err, types.ErrInvalidAddress)

	// Revoke does not check pairs against the vocabulary: a pair that cannot
	// be held is ignored like any other pair not held (DV2.R4 AC2). Its
	// malformed requests are registered errors too.
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee, Actions: []accesstypes.ActionScope{
		{Action: "not.an.action"},
		{Action: types.ActionWalletHold, Scope: "network"},
	}})
	require.NoError(t, err)
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee,
		Actions: []accesstypes.ActionScope{{Action: "Not An Action"}}})
	requireRegistered(t, err, sdkerrors.ErrInvalidRequest)
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: "not-an-address",
		Actions: []accesstypes.ActionScope{{Action: types.ActionWalletHold}}})
	requireRegistered(t, err, types.ErrInvalidAddress)
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee})
	requireRegistered(t, err, sdkerrors.ErrInvalidRequest)

	// A non-owner cannot grant (DV2.R3 AC4).
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: grantee, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// Revoke removes listed pairs and ignores pairs not held (DV2.R4).
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee, Actions: []accesstypes.ActionScope{
		{Action: types.ActionDistributionPause, Scope: "network"},
		{Action: types.ActionWalletRelease, Scope: ""},
	}})
	require.NoError(t, err)
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, "network"), types.ErrUnauthorized)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, "staking"))

	// Transfer replaces only the owner; grants stay (DV2.R5).
	before, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	newOwner := sample.AccAddress()
	_, err = ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: grantee, NewOwner: newOwner})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: owner, NewOwner: "not-an-address"})
	requireRegistered(t, err, types.ErrInvalidAddress)
	_, err = ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: owner, NewOwner: newOwner})
	require.NoError(t, err)
	after, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	before.Owner = newOwner
	require.Equal(t, before, after)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, "staking"))
}

func TestOwnerAndGovernanceHoldNoAction(t *testing.T) { // DV2.R7
	f, _, owner := setup(t)
	for _, a := range types.ValidActions {
		scope := "network"
		if f.Keeper.Grants.Spec().IsUnscoped(a) {
			scope = ""
		}
		require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, owner, a, scope), types.ErrUnauthorized, a)
		require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, f.Authority, a, scope), types.ErrUnauthorized, a)
	}
	grants, err := f.Keeper.Grants.Export(f.Ctx)
	require.NoError(t, err)
	require.Empty(t, grants)
}

func TestUpdateParams(t *testing.T) { // DV2.R10
	f, ms, owner := setup(t)
	p := validParams()
	p.Owner = owner
	p.TallyIntervalMinutes = 30
	p.VotingPeriodHours = 24

	_, err := ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: owner, Params: p})
	require.ErrorIs(t, err, types.ErrUnauthorized, "AC1")

	bad := p
	bad.TallyIntervalMinutes = 1441
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: bad})
	require.ErrorIs(t, err, types.ErrInvalidParams, "AC2")
	cur, _ := f.Keeper.GetParams(f.Ctx)
	require.Equal(t, uint32(60), cur.TallyIntervalMinutes, "nothing changed")

	stake := p
	stake.StakeholderGroup = types.VoterGroup{Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.7")}
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: stake})
	require.ErrorIs(t, err, types.ErrInvalidParams, "DV2.R14")

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, p, cur)

	// AC3: EventParamsUpdated lists each changed setting with old and new values and the signer.
	evs := f.Ctx.EventManager().Events()
	require.Len(t, evs, 1)
	require.Equal(t, types.EventTypeParamsUpdated, evs[0].Type)
	attrs := map[string][]string{}
	for _, a := range evs[0].Attributes {
		attrs[a.Key] = append(attrs[a.Key], a.Value)
	}
	require.Equal(t, []string{f.Authority}, attrs["signer"])
	require.Equal(t, []string{"tally_interval_minutes", "voting_period_hours"}, attrs["setting"])
	require.Equal(t, []string{"60", "72"}, attrs["old_value"])
	require.Equal(t, []string{"30", "24"}, attrs["new_value"])
}

// DV2.R8: governance sets the owner (with MsgSetOwner), grants itself, then acts; if the last
// message fails, everything is rolled back. Stage 1 has no permissioned
// handler yet, so the third step is RequireAction on a cached context that is
// discarded, as the SDK discards a failed proposal's writes.
func TestGovernanceTakeover(t *testing.T) {
	f, ms, _ := setup(t)
	gov := f.Authority
	cache, _ := f.Ctx.CacheContext()
	_, err := ms.SetOwner(cache, &types.MsgSetOwner{Authority: gov, Owner: gov})
	require.NoError(t, err)
	_, err = ms.GrantAccess(cache, &types.MsgGrantAccess{Owner: gov, Grantee: gov,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionDistributionReset, Scopes: []string{"network"}}}})
	require.NoError(t, err)
	require.NoError(t, f.Keeper.RequireAction(cache, gov, types.ActionDistributionReset, "network"))
	// Not written back: the original context is unchanged.
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, gov, types.ActionDistributionReset, "network"), types.ErrUnauthorized)
	cur, _ := f.Keeper.GetParams(f.Ctx)
	require.NotEqual(t, gov, cur.Owner)
}

func TestUpdateEmissionSettings(t *testing.T) { // DV2.R44
	f, ms, owner := setup(t)
	totals, _ := f.Keeper.GetModuleTotals(f.Ctx)
	totals.MintedTotal = math.NewInt(40)
	require.NoError(t, f.Keeper.ModuleTotals.Set(f.Ctx, totals))

	capv := math.NewInt(100)
	_, err := ms.UpdateEmissionSettings(f.Ctx, &types.MsgUpdateEmissionSettings{Authority: owner, SupplyCap: &capv, EmittedBefore: math.NewInt(60)})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	low := math.NewInt(99)
	_, err = ms.UpdateEmissionSettings(f.Ctx, &types.MsgUpdateEmissionSettings{Authority: f.Authority, SupplyCap: &low, EmittedBefore: math.NewInt(60)})
	require.ErrorIs(t, err, types.ErrInvalidEmissionSettings, "AC1")

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateEmissionSettings(f.Ctx, &types.MsgUpdateEmissionSettings{Authority: f.Authority, SupplyCap: &capv, EmittedBefore: math.NewInt(60)})
	require.NoError(t, err)
	es, _ := f.Keeper.GetEmissionSettings(f.Ctx)
	require.Equal(t, "100", es.SupplyCap.String())
	require.Equal(t, types.EventTypeEmissionSettingsUpdated, f.Ctx.EventManager().Events()[0].Type)

	q := keeper.NewQuerier(f.Keeper)
	resp, err := q.EmissionSettings(f.Ctx, &types.QueryEmissionSettingsRequest{})
	require.NoError(t, err)
	require.Equal(t, "60", resp.EmissionSettings.EmittedBefore.String())
}

func TestQueries(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionChallengeUphold, Scopes: []string{"staking"}}}})
	require.NoError(t, err)
	q := keeper.NewQuerier(f.Keeper)

	a, err := q.Actions(f.Ctx, &types.QueryActionsRequest{})
	require.NoError(t, err)
	require.Len(t, a.Actions, 15)
	require.Len(t, a.Unscoped, 4)

	can, err := q.Can(f.Ctx, &types.QueryCanRequest{Grantee: grantee, Action: types.ActionChallengeUphold, Scope: "staking"})
	require.NoError(t, err)
	require.True(t, can.Can)
	byScope, err := q.GrantsByScope(f.Ctx, &types.QueryGrantsByScopeRequest{Scope: "staking"})
	require.NoError(t, err)
	require.Len(t, byScope.Grants, 1)
	byGrantee, err := q.GrantsByGrantee(f.Ctx, &types.QueryGrantsByGranteeRequest{Grantee: grantee})
	require.NoError(t, err)
	require.Len(t, byGrantee.Grants, 1)
	pr, err := q.Params(f.Ctx, &types.QueryParamsRequest{})
	require.NoError(t, err)
	require.Equal(t, owner, pr.Params.Owner)
}

func TestGenesisRoundTrip(t *testing.T) {
	f, ms, owner := setup(t)
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: owner,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}})
	require.NoError(t, err)
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())

	g := keepertest.NewFixture(t)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, exported))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)

	// A lifecycle collection this stage cannot import is refused, not dropped.
	exported.Votes = []types.Vote{{}}
	require.Error(t, exported.Validate())
	// A scoped grant naming a type absent from genesis is refused.
	bad := types.DefaultGenesis()
	bad.Params = validParams()
	bad.Grants = []accesstypes.Grant{{Grantee: owner, Action: types.ActionDistributionPause, Scope: "network"}}
	require.Error(t, bad.Validate())
}

// A configured authority is used. With none configured the wiring passes ""
// and the keeper, the one place the default lives, uses the governance module
// account.
func TestAuthorityDefault(t *testing.T) {
	custom := sample.AccAddress()
	require.Equal(t, custom, distro.Authority(&modulev2.Module{Authority: custom}))
	require.Equal(t, "", distro.Authority(&modulev2.Module{}))
	require.Equal(t, "", distro.Authority(nil))

	gov := authtypes.NewModuleAddress(govtypes.ModuleName).String()
	f := keepertest.NewFixture(t)
	require.Equal(t, f.Authority, f.Keeper.GetAuthority())
	registry := codectypes.NewInterfaceRegistry()
	defaulted := keeper.NewKeeper(codec.NewProtoCodec(registry),
		runtime.NewKVStoreService(storetypes.NewKVStoreKey("authority_default")), log.NewNopLogger(), distro.Authority(nil))
	require.Equal(t, gov, defaulted.GetAuthority())
}

// A nil request is an InvalidArgument error, not a crash.
func TestQueriesRejectNilRequest(t *testing.T) {
	f, _, _ := setup(t)
	q := keeper.NewQuerier(f.Keeper)
	_, err := q.Grants(f.Ctx, nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = q.GrantsByGrantee(f.Ctx, nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = q.GrantsByScope(f.Ctx, nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = q.Can(f.Ctx, nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	// The handlers that read nothing from the request accept nil.
	_, err = q.Params(f.Ctx, nil)
	require.NoError(t, err)
	_, err = q.Actions(f.Ctx, nil)
	require.NoError(t, err)
	_, err = q.EmissionSettings(f.Ctx, nil)
	require.NoError(t, err)
}

// The keeper's action vocabulary is its own copy: writing to the exported
// lists after the keeper is built changes nothing it checks.
func TestSpecDoesNotShareActionLists(t *testing.T) {
	f, _, _ := setup(t)
	original := types.ValidActions[0]
	originalUnscoped := types.UnscopedActions[0]
	defer func() {
		types.ValidActions[0] = original
		types.UnscopedActions[0] = originalUnscoped
	}()
	types.ValidActions[0] = "injected.action"
	types.UnscopedActions[0] = "injected.unscoped"

	spec := f.Keeper.Grants.Spec()
	require.True(t, spec.HasAction(original))
	require.False(t, spec.HasAction("injected.action"))
	require.True(t, spec.IsUnscoped(originalUnscoped))
	require.False(t, spec.IsUnscoped("injected.unscoped"))
}

// requireRegistered checks err is the registered error want and reaches a
// client with that error's codespace and code, not as "undefined", code 1.
func requireRegistered(t *testing.T, err error, want *errorsmod.Error) {
	t.Helper()
	require.ErrorIs(t, err, want)
	codespace, code, _ := errorsmod.ABCIInfo(err, false)
	require.Equal(t, want.Codespace(), codespace, "codespace of %v", err)
	require.Equal(t, want.ABCICode(), code, "code of %v", err)
}

// MsgUpdateParams never changes the owner, whatever its params carry.
func TestUpdateParamsLeavesOwner(t *testing.T) {
	f, ms, owner := setup(t)
	newOwner := sample.AccAddress()

	// A settings change is drafted while owner is the owner...
	drafted := validParams()
	drafted.Owner = owner
	drafted.TallyIntervalMinutes = 30
	// ...ownership moves during voting...
	_, err := ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: owner, NewOwner: newOwner})
	require.NoError(t, err)
	// ...and the change executes. The transfer is not undone.
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: drafted})
	require.NoError(t, err)
	cur, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, newOwner, cur.Owner)
	require.Equal(t, uint32(30), cur.TallyIntervalMinutes)
	for _, a := range f.Ctx.EventManager().Events()[0].Attributes {
		require.NotEqual(t, "owner", a.Value, "the event lists no owner change")
	}

	// A message that leaves the owner out does not clear it.
	noOwner := validParams()
	noOwner.TallyIntervalMinutes = 45
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: noOwner})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, newOwner, cur.Owner)
	require.Equal(t, uint32(45), cur.TallyIntervalMinutes)

	// Nor does one naming a third address set it.
	other := validParams()
	other.Owner = sample.AccAddress()
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: other})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, newOwner, cur.Owner)
}

func TestSetOwner(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}})
	require.NoError(t, err)
	before, _ := f.Keeper.GetParams(f.Ctx)
	next := sample.AccAddress()

	// Only the authority: not the owner, not anyone else.
	for _, signer := range []string{owner, grantee} {
		_, err = ms.SetOwner(f.Ctx, &types.MsgSetOwner{Authority: signer, Owner: next})
		require.ErrorIs(t, err, types.ErrUnauthorized)
	}
	_, err = ms.SetOwner(f.Ctx, &types.MsgSetOwner{Authority: f.Authority, Owner: "not-an-address"})
	requireRegistered(t, err, types.ErrInvalidAddress)
	cur, _ := f.Keeper.GetParams(f.Ctx)
	require.Equal(t, owner, cur.Owner, "nothing changed")

	// It replaces only the owner, without the current owner's cooperation,
	// and emits the ownership event.
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.SetOwner(f.Ctx, &types.MsgSetOwner{Authority: f.Authority, Owner: next})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	before.Owner = next
	require.Equal(t, before, cur)
	evs := f.Ctx.EventManager().Events()
	require.Len(t, evs, 1)
	require.Equal(t, accesstypes.EventTypeTransferOwnership, evs[0].Type)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionWalletHold, ""), "grants are unchanged")
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletRelease}}})
	require.ErrorIs(t, err, types.ErrUnauthorized, "the previous owner can no longer grant")

	// An empty owner clears it: nobody can grant until one is set again.
	_, err = ms.SetOwner(f.Ctx, &types.MsgSetOwner{Authority: f.Authority, Owner: ""})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, "", cur.Owner)
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: next, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletRelease}}})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// It is also how the first owner is set on a module that has none.
	g := keepertest.NewFixture(t)
	gms := keeper.NewMsgServerImpl(g.Keeper)
	_, err = gms.SetOwner(g.Ctx, &types.MsgSetOwner{Authority: g.Authority, Owner: next})
	require.NoError(t, err)
	gp, _ := g.Keeper.GetParams(g.Ctx)
	require.Equal(t, next, gp.Owner)

	require.NoError(t, (&types.MsgSetOwner{Authority: f.Authority}).ValidateBasic())
	require.Error(t, (&types.MsgSetOwner{Authority: f.Authority, Owner: "nope"}).ValidateBasic())
}

// challenge_bond and reward_denom have no default. They may stay unset only
// while no distribution type exists.
func TestRequiredSettingsAndDistributionTypes(t *testing.T) {
	// With a type registered, they can change but not be unset.
	f, ms, _ := setup(t)
	for name, mutate := range map[string]func(*types.Params){
		"bond unset":  func(p *types.Params) { p.ChallengeBond = sdk.Coin{} },
		"denom unset": func(p *types.Params) { p.RewardDenom = "" },
	} {
		p := validParams()
		mutate(&p)
		_, err := ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
		require.ErrorIs(t, err, types.ErrInvalidParams, name)
	}
	changed := validParams()
	changed.ChallengeBond = sdk.NewInt64Coin("stake", 5)
	changed.RewardDenom = "another"
	_, err := ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: changed})
	require.NoError(t, err)

	// With none, the module can be left unconfigured, configured, and
	// unconfigured again.
	g := keepertest.NewFixture(t)
	gms := keeper.NewMsgServerImpl(g.Keeper)
	has, err := g.Keeper.HasDistributionTypes(g.Ctx)
	require.NoError(t, err)
	require.False(t, has)
	for _, p := range []types.Params{types.DefaultParams(), validParams(), types.DefaultParams()} {
		_, err = gms.UpdateParams(g.Ctx, &types.MsgUpdateParams{Authority: g.Authority, Params: p})
		require.NoError(t, err)
	}
	has, err = f.Keeper.HasDistributionTypes(f.Ctx)
	require.NoError(t, err)
	require.True(t, has)
}

func TestDefaultGenesisIsValidAndInert(t *testing.T) {
	gs := types.DefaultGenesis()
	require.NoError(t, gs.Validate())
	f := keepertest.NewFixture(t)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	require.False(t, exported.Params.Configured())
	require.Empty(t, exported.DistributionTypes)

	// A distribution type cannot come in while the module is unconfigured.
	withTypes(gs, distType("network"))
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidParams)
	gs.Params = validParams()
	require.NoError(t, gs.Validate())
}

func TestGenesisValidation(t *testing.T) {
	base := func() *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		gs.EmissionSettings.BaseDecimals = 18
		return gs
	}
	require.NoError(t, base().Validate())

	// base_decimals has a range, and no version's precision may exceed it.
	gs := base()
	gs.EmissionSettings.BaseDecimals = types.MaxBaseDecimals + 1
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidEmissionSettings)

	version := types.AlgorithmVersion{Version: 1, ActivationDay: 20500, Precision: 8}
	gs = base()
	gs.AlgorithmVersions = []types.AlgorithmVersion{version}
	require.NoError(t, gs.Validate())
	gs.EmissionSettings.BaseDecimals = 8
	require.NoError(t, gs.Validate(), "precision equal to base_decimals")
	gs.EmissionSettings.BaseDecimals = 7
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidPrecision)
	gs.EmissionSettings.BaseDecimals = 0
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidPrecision, "base_decimals left at its default")

	// Genesis applies the rule the messages apply, no stricter: a limit may
	// name a reward type that is not registered, because a running chain can
	// be in that state and its export must validate. A reward type that
	// belongs to another distribution type is still refused.
	limited := distType("network")
	limited.LimitRules[0].RewardTypeLimits = []types.RewardTypeLimit{{
		Id: "trust", Share: math.LegacyMustNewDecFromStr("0.5"), RewardTypes: []string{"network.node.trust"},
	}}
	gs = base()
	withTypes(gs, limited, distType("staking"))
	require.NoError(t, gs.Validate(), "not registered yet")
	rewardType := types.RewardType{Id: "network.node.trust", DistributionType: "network", Enabled: true,
		ClaimRule: types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_NONE}}
	gs.RewardTypes = []types.RewardType{rewardType}
	require.NoError(t, gs.Validate(), "registered under the same type")
	elsewhere := rewardType
	elsewhere.DistributionType = "staking"
	gs.RewardTypes = []types.RewardType{elsewhere}
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidLimitRule, "registered under another type")
}

// The module-wide grants are stored under the empty scope and can be listed
// by it.
func TestGrantsByEmptyScope(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: []accesstypes.ActionScopes{
		{Action: types.ActionWalletHold},
		{Action: types.ActionOperatorCapSet},
		{Action: types.ActionDistributionPause, Scopes: []string{"network"}},
	}})
	require.NoError(t, err)
	q := keeper.NewQuerier(f.Keeper)
	wide, err := q.GrantsByScope(f.Ctx, &types.QueryGrantsByScopeRequest{})
	require.NoError(t, err)
	require.Len(t, wide.Grants, 2)
	for _, g := range wide.Grants {
		require.Equal(t, "", g.Scope)
	}
	can, err := q.Can(f.Ctx, &types.QueryCanRequest{Grantee: grantee, Action: types.ActionWalletHold})
	require.NoError(t, err)
	require.True(t, can.Can)
}

// NextDueTime uses the SDK's time codec; the value round-trips through the
// store and through genesis.
func TestNextDueTimeRoundTrip(t *testing.T) {
	f, _, _ := setup(t)
	due := time.Date(2026, 11, 17, 12, 34, 56, 123456789, time.UTC)
	lastBlock := types.LastBlock{Height: 10, Time: time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)}
	require.NoError(t, f.Keeper.LastBlock.Set(f.Ctx, lastBlock))
	require.NoError(t, f.Keeper.LastSnapshotDay.Set(f.Ctx, types.LastSnapshotDay{Day: uint32(types.DayOf(lastBlock.Time) - 1)}))
	require.NoError(t, f.Keeper.NextDueTime.Set(f.Ctx, due))
	got, err := f.Keeper.NextDueTime.Get(f.Ctx)
	require.NoError(t, err)
	require.True(t, due.Equal(got))
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NotNil(t, exported.NextDueTime)
	g := keepertest.NewFixture(t)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, exported))
	again, err := g.Keeper.NextDueTime.Get(g.Ctx)
	require.NoError(t, err)
	require.True(t, due.Equal(again))
}

// Every distribution type has exactly one state record: block processing
// reads it for every type and would stop the chain if it were missing.
func TestGenesisRequiresTypeStatePerType(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	withTypes(gs, distType("network"), distType("staking"))
	require.NoError(t, gs.Validate())

	missing := *gs
	missing.TypeStates = gs.TypeStates[:1]
	require.ErrorIs(t, missing.Validate(), types.ErrInvalidDistributionType)
	require.ErrorContains(t, missing.Validate(), `"staking" has no type state`)

	none := *gs
	none.TypeStates = nil
	require.ErrorIs(t, none.Validate(), types.ErrInvalidDistributionType)

	twice := *gs
	twice.TypeStates = append(append([]types.TypeState{}, gs.TypeStates...), gs.TypeStates[0])
	require.Error(t, twice.Validate())

	orphan := *gs
	orphan.TypeStates = append(append([]types.TypeState{}, gs.TypeStates...), types.TypeState{DistributionType: "other"})
	require.ErrorIs(t, orphan.Validate(), types.ErrUnknownDistributionType)

	// The keeper refuses it too, and a valid one round-trips with its records.
	f := keepertest.NewFixture(t)
	require.Error(t, f.Keeper.InitGenesis(f.Ctx, &missing))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Len(t, exported.TypeStates, 2)
	require.NoError(t, exported.Validate())
}

// When several lifecycle lists are non-empty, the error names the same one
// every time.
func TestGenesisLifecycleErrorIsStable(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.ClaimBitmaps = []types.ClaimBitmapChunk{{}}
	gs.Votes = []types.Vote{{}}
	gs.RootTallies = []types.RootTally{{}}
	gs.WalletHolds = []types.WalletHold{{}}
	for i := 0; i < 50; i++ {
		require.ErrorContains(t, gs.Validate(), "genesis votes:")
	}
}

// Every address in a message is checked the same way and fails with the same
// registered error, signer or not.
func TestMessageAddressesUseOneError(t *testing.T) {
	good := sample.AccAddress()
	for name, msg := range map[string]interface{ ValidateBasic() error }{
		"update params authority":     &types.MsgUpdateParams{Authority: "nope", Params: validParams()},
		"set owner authority":         &types.MsgSetOwner{Authority: "nope", Owner: good},
		"set owner owner":             &types.MsgSetOwner{Authority: good, Owner: "nope"},
		"transfer owner":              &types.MsgTransferOwnership{Owner: "nope", NewOwner: good},
		"transfer new owner":          &types.MsgTransferOwnership{Owner: good, NewOwner: "nope"},
		"grant owner":                 &types.MsgGrantAccess{Owner: "nope", Grantee: good},
		"grant grantee":               &types.MsgGrantAccess{Owner: good, Grantee: "nope"},
		"revoke owner":                &types.MsgRevokeAccess{Owner: "nope", Grantee: good},
		"revoke grantee":              &types.MsgRevokeAccess{Owner: good, Grantee: "nope"},
		"emission settings authority": &types.MsgUpdateEmissionSettings{Authority: "nope", EmittedBefore: math.ZeroInt()},
		"register type authority":     &types.MsgRegisterDistributionType{Authority: "nope"},
		"update type authority":       &types.MsgUpdateDistributionType{Authority: "nope"},
		"disable type authority":      &types.MsgDisableDistributionType{Authority: "nope"},
		"add limit rule authority":    &types.MsgAddLimitRule{Authority: "nope"},
		"register reward authority":   &types.MsgRegisterRewardType{Authority: "nope"},
		"update reward authority":     &types.MsgUpdateRewardType{Authority: "nope"},
		"register version authority":  &types.MsgRegisterAlgorithmVersion{Authority: "nope"},
	} {
		requireRegistered(t, msg.ValidateBasic(), types.ErrInvalidAddress)
		_ = name
	}
}
