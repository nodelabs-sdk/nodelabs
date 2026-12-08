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
	distrov2 "github.com/nodelabs-sdk/nodelabs/api/distro/v2"
	"github.com/nodelabs-sdk/nodelabs/x/distro"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func validParams() types.Params {
	p := types.DefaultParams()
	p.Challenges.Bond = sdk.NewInt64Coin("stake", 1000)
	return p
}

// distType is a type starting on day 20500. The fixture's limit rules cover
// every type unless a test says otherwise.
func distType(id string) types.DistributionType {
	return types.DistributionType{Id: id, StartDay: 20500}
}

// withTypes rebuilds the fixture's keeper with the given types defined in
// code, sets the state record each has in genesis and, when genesis has
// none, an algorithm version covering their start days.
func withTypes(f *keepertest.Fixture, gs *types.GenesisState, ts ...types.DistributionType) {
	f.SetTypes(ts...)
	gs.TypeStates = nil
	for _, t := range ts {
		gs.TypeStates = append(gs.TypeStates, types.DistributionTypeState{DistributionType: t.Id, StartDay: t.StartDay, LastFinalizedDay: t.StartDay - 1, VotesPrunedDay: t.StartDay - 1})
	}
	if len(gs.AlgorithmVersions) == 0 {
		gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, EffectiveDay: 20000, FormatVersion: 1}}
	}
}

// setTrusted replaces the trusted members with members, in the store.
func setTrusted(t testing.TB, f *keepertest.Fixture, members ...string) {
	t.Helper()
	require.NoError(t, f.Keeper.TrustedMembers.Clear(f.Ctx, nil))
	for _, m := range members {
		require.NoError(t, f.Keeper.TrustedMembers.Set(f.Ctx, m))
	}
}

func newMsgServer(f *keepertest.Fixture) types.MsgServer { return keeper.NewMsgServerImpl(f.Keeper) }

func queryServer(f *keepertest.Fixture) keeper.Querier { return keeper.NewQuerier(f.Keeper) }

// setup returns a fixture with an owner set and the types network and staking
// defined in code, as a node of the chain would be built.
func setup(t *testing.T) (*keepertest.Fixture, types.MsgServer, string) {
	f := keepertest.NewFixture(t)
	owner := sample.AccAddress()
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.Params.Owner = owner
	withTypes(f, gs, distType("network"), distType("staking"))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	return f, keeper.NewMsgServerImpl(f.Keeper), owner
}

func TestNoOwnerRejectsEveryGrant(t *testing.T) {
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

	// Scoped grants list several distribution types.
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause, Scopes: []string{"network", "staking"}},
		{Action: types.ActionWalletRelease},
	}})
	require.NoError(t, err)
	for _, s := range []string{"network", "staking"} {
		require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, s))
	}
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionWalletRelease, ""))

	// Holding pause does not allow resume; wallet.release does not allow
	// wallet.hold.
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionResume, "network"), types.ErrUnauthorized)
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionWalletHold, ""), types.ErrUnauthorized)

	// A type not defined in code as scope, a scope on an unscoped
	// action, and no scope on a scoped action are rejected.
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
	// be held is ignored like any other pair not held. Its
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

	// A non-owner cannot grant.
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: grantee, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// Revoke removes listed pairs and ignores pairs not held.
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee, Actions: []accesstypes.ActionScope{
		{Action: types.ActionDistributionPause, Scope: "network"},
		{Action: types.ActionWalletRelease, Scope: ""},
	}})
	require.NoError(t, err)
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, "network"), types.ErrUnauthorized)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, "staking"))

	// Transfer replaces only the owner; grants stay.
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

func TestOwnerAndGovernanceHoldNoAction(t *testing.T) {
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

func TestUpdateParams(t *testing.T) {
	f, ms, owner := setup(t)
	p := validParams()
	p.Owner = owner
	p.Approval.TallyInterval = 30 * time.Minute
	p.Approval.VotingPeriod = 24 * time.Hour

	_, err := ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: owner, Params: p})
	require.ErrorIs(t, err, types.ErrUnauthorized, "only the governance authority")

	bad := p
	bad.Approval.TallyInterval = 1441 * time.Minute
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: bad})
	require.ErrorIs(t, err, types.ErrInvalidParams, "out of range")
	cur, _ := f.Keeper.GetParams(f.Ctx)
	require.Equal(t, 60*time.Minute, cur.Approval.TallyInterval, "nothing changed")

	stake := p
	stake.Voting.Groups.Stakeholder = types.VoterGroup{Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.7")}
	cached, _ := f.Ctx.CacheContext()
	_, err = ms.UpdateParams(cached, &types.MsgUpdateParams{Authority: f.Authority, Params: stake})
	require.NoError(t, err, "the stakeholder group can be enabled (D-122)")

	// The voter-group rule (D-121) through the message.
	noGroup := p
	noGroup.Voting.Groups.License.Enabled, noGroup.Voting.Groups.Validator.Enabled = false, false
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: noGroup})
	requireRegistered(t, err, types.ErrInvalidVoterGroups)

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, p, cur)

	// EventParamsUpdated lists each changed parameter by its full path, with
	// old and new values and the signer.
	evs := f.Ctx.EventManager().Events()
	require.Len(t, evs, 1)
	require.Equal(t, types.EventTypeParamsUpdated, evs[0].Type)
	attrs := map[string][]string{}
	for _, a := range evs[0].Attributes {
		attrs[a.Key] = append(attrs[a.Key], a.Value)
	}
	require.Equal(t, []string{f.Authority}, attrs["signer"])
	require.Equal(t, []string{"approval.tally_interval", "approval.voting_period"}, attrs["parameter"])
	require.Equal(t, []string{`"3600s"`, `"259200s"`}, attrs["old_value"])
	require.Equal(t, []string{`"1800s"`, `"86400s"`}, attrs["new_value"])
}

// Governance sets the owner (with MsgSetOwner), grants itself, then acts; if the last
// message fails, everything is rolled back. No handler is permissioned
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

// The emission settings are set at genesis only: no message changes them,
// and the query returns what genesis set.
func TestEmissionSettingsGenesisOnly(t *testing.T) {
	for _, m := range distrov2.Msg_ServiceDesc.Methods {
		require.NotContains(t, m.MethodName, "Emission")
		require.NotContains(t, m.MethodName, "LimitRule")
	}
	f := keepertest.NewFixture(t)
	gs := types.DefaultGenesis()
	capv := math.NewInt(1_000_000)
	gs.EmissionSettings = types.EmissionSettings{BaseDecimals: 6, SupplyCap: &capv, EmittedBefore: math.NewInt(60)}
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	resp, err := keeper.NewQuerier(f.Keeper).EmissionSettings(f.Ctx, &types.QueryEmissionSettingsRequest{})
	require.NoError(t, err)
	require.Equal(t, gs.EmissionSettings, resp.EmissionSettings)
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
	require.Len(t, a.Actions, 11)
	require.Len(t, a.Unscoped, 2)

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

	g := keepertest.NewFixtureWithTypes(t, distType("network"), distType("staking"))
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, exported))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)

	// A lifecycle collection this stage cannot import is refused, not dropped.
	exported.Votes = []types.Vote{{}}
	require.Error(t, exported.Validate())
	// A scoped grant naming a type not defined in code is refused.
	bad := types.DefaultGenesis()
	bad.Params = validParams()
	bad.Grants = []accesstypes.Grant{{Grantee: owner, Action: types.ActionDistributionPause, Scope: "network"}}
	require.NoError(t, bad.Validate(), "without the definitions only the scope's form is checked")
	require.Error(t, bad.ValidateWithTypes(types.TypeDefinitions{}))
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
		runtime.NewKVStoreService(storetypes.NewKVStoreKey("authority_default")), log.NewNopLogger(), distro.Authority(nil),
		keepertest.TestConfig(), nil, nil, nil, nil, nil, bondKeepers())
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
	drafted.Approval.TallyInterval = 30 * time.Minute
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
	require.Equal(t, 30*time.Minute, cur.Approval.TallyInterval)
	for _, a := range f.Ctx.EventManager().Events()[0].Attributes {
		require.NotEqual(t, "owner", a.Value, "the event lists no owner change")
	}

	// A message that leaves the owner out does not clear it.
	noOwner := validParams()
	noOwner.Approval.TallyInterval = 45 * time.Minute
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: noOwner})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, newOwner, cur.Owner)
	require.Equal(t, 45*time.Minute, cur.Approval.TallyInterval)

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

// The challenge bond has no default and may be left unset, or unset again,
// whatever types the network defines: a challenge cannot be filed while it
// is unset.
func TestChallengeBondMayBeUnset(t *testing.T) {
	f, ms, _ := setup(t)
	for _, p := range []types.Params{types.DefaultParams(), validParams(), types.DefaultParams()} {
		_, err := ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
		require.NoError(t, err)
		cur, err := f.Keeper.GetParams(f.Ctx)
		require.NoError(t, err)
		require.Equal(t, p.ChallengeBondUnset(), cur.ChallengeBondUnset())
	}
}

func TestDefaultGenesisIsValidAndInert(t *testing.T) {
	gs := types.DefaultGenesis()
	require.NoError(t, gs.Validate())
	require.NoError(t, gs.ValidateWithTypes(types.TypeDefinitions{}))
	f := keepertest.NewFixture(t)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	require.True(t, exported.Params.ChallengeBondUnset())
	require.Empty(t, exported.TypeStates)
	require.Empty(t, exported.TrustedMembers)

	// With a type defined in code, the default genesis has no algorithm
	// version to cover it: a network sets one in its own default genesis.
	g := keepertest.NewFixtureWithTypes(t, distType("network"))
	err = g.Keeper.InitGenesis(g.Ctx, types.DefaultGenesis())
	require.ErrorIs(t, err, types.ErrAlgorithmVersionNotFound)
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

	version := types.AlgorithmVersion{Version: 1, EffectiveDay: 20500, FormatVersion: 1, Precision: 8}
	gs = base()
	gs.AlgorithmVersions = []types.AlgorithmVersion{version}
	require.NoError(t, gs.Validate())
	gs.EmissionSettings.BaseDecimals = 8
	require.NoError(t, gs.Validate(), "precision equal to base_decimals")
	gs.EmissionSettings.BaseDecimals = 7
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidPrecision)
	gs.EmissionSettings.BaseDecimals = 0
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidPrecision, "base_decimals left at its default")

}

// The node refuses to start unless the network's limit rules cover every
// type on its start date, and name only the type's own reward types. With
// no rules at all, a keeper with types is never built.
func TestGenesisLimitRulesCoverage(t *testing.T) {
	gs := func() *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, EffectiveDay: 20000, FormatVersion: 1}}
		return gs
	}
	trust := types.RewardType{Id: "network.node.trust", ClaimRule: noneRule()}
	network := distType("network")
	network.RewardTypes = []types.RewardType{trust}

	f := keepertest.NewFixtureWithTypes(t, network, distType("staking"))
	f.Rules.Uncovered["staking"] = true
	require.NoError(t, gs().ValidateWithTypes(f.Keeper.TypeDefinitions()), "validation has no rules to ask")
	err := f.Keeper.InitGenesis(f.Ctx, gs())
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig, "staking is not covered")
	require.ErrorContains(t, err, `the limit rules do not cover distribution type "staking"`)

	limited := func(f *keepertest.Fixture, rewardType string) {
		r := keepertest.DefaultRule()
		r.RewardTypeLimits = []types.RewardTypeLimit{{ID: "trust", Share: math.LegacyMustNewDecFromStr("0.5"), RewardTypes: []string{rewardType}}}
		f.Rules.Types["network"] = []limits.Rule{r}
	}
	f = keepertest.NewFixtureWithTypes(t, network, distType("staking"))
	limited(f, "network.node.trust")
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs()), "a limit naming the type's own reward type")

	f = keepertest.NewFixtureWithTypes(t, network, distType("staking"))
	limited(f, "network.node.lite")
	err = f.Keeper.InitGenesis(f.Ctx, gs())
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, `names "network.node.lite", which is not one of its reward types`)

	// With no rules at all, a keeper with types is never built.
	g := keepertest.NewFixtureWithRules(t, nil)
	require.Panics(t, func() { g.SetTypes(distType("network")) })
}

// The module-wide grants are stored under the empty scope and can be listed
// by it.
func TestGrantsByEmptyScope(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: []accesstypes.ActionScopes{
		{Action: types.ActionWalletHold},
		{Action: types.ActionWalletRelease},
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

// Every defined type has exactly one state record: block processing reads
// it for every type. InitGenesis creates the record of a type the genesis
// has none for, with last_finalized_day the day before its start day, and
// a state record of a type not defined in code is refused.
func TestGenesisTypeStates(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	f := keepertest.NewFixture(t)
	withTypes(f, gs, distType("network"), distType("staking"))
	defs := f.Keeper.TypeDefinitions()
	require.NoError(t, gs.ValidateWithTypes(defs))

	twice := *gs
	twice.TypeStates = append(append([]types.DistributionTypeState{}, gs.TypeStates...), gs.TypeStates[0])
	require.ErrorContains(t, twice.ValidateWithTypes(defs), "listed twice")

	orphan := *gs
	orphan.TypeStates = append(append([]types.DistributionTypeState{}, gs.TypeStates...),
		types.DistributionTypeState{DistributionType: "other", StartDay: 20500, LastFinalizedDay: 20499, VotesPrunedDay: 20499})
	require.NoError(t, orphan.Validate(), "without the definitions a state's type is not known")
	require.ErrorIs(t, orphan.ValidateWithTypes(defs), types.ErrInvalidTypeConfig)
	require.Error(t, f.Keeper.InitGenesis(f.Ctx, &orphan))

	// One record is missing: InitGenesis creates it and says so.
	missing := *gs
	missing.TypeStates = gs.TypeStates[:1]
	require.NoError(t, missing.ValidateWithTypes(defs))
	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.InitGenesis(ctx, &missing))
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs.TypeStates, exported.TypeStates)
	added := eventsOf(ctx, types.EventTypeDistributionTypeAdded)
	require.Len(t, added, 1)
	require.Equal(t, "staking", attr(t, added[0], types.AttributeKeyID))
	require.Equal(t, types.DateFromDay(20500), attr(t, added[0], types.AttributeKeyStartDay))
	require.Equal(t, "", attr(t, added[0], types.AttributeKeyEndDay))
	require.NoError(t, exported.ValidateWithTypes(defs))
}

// When several lifecycle lists are non-empty, the error names the same one
// every time.
func TestGenesisLifecycleErrorIsStable(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.WalletHoldHistory = []types.WalletHoldHistoryEntry{{}}
	gs.WalletHolds = []types.WalletHold{{}}
	gs.VoteLimitRaises = []types.VoteLimitRaise{{}}
	for i := 0; i < 50; i++ {
		require.ErrorContains(t, gs.Validate(), "genesis vote_limit_raises:")
	}
}

// Every address in a message is checked the same way and fails with the same
// registered error, signer or not.
func TestMessageAddressesUseOneError(t *testing.T) {
	good := sample.AccAddress()
	for name, msg := range map[string]interface{ ValidateBasic() error }{
		"update params authority":    &types.MsgUpdateParams{Authority: "nope", Params: validParams()},
		"set owner authority":        &types.MsgSetOwner{Authority: "nope", Owner: good},
		"set owner owner":            &types.MsgSetOwner{Authority: good, Owner: "nope"},
		"transfer owner":             &types.MsgTransferOwnership{Owner: "nope", NewOwner: good},
		"transfer new owner":         &types.MsgTransferOwnership{Owner: good, NewOwner: "nope"},
		"grant owner":                &types.MsgGrantAccess{Owner: "nope", Grantee: good},
		"grant grantee":              &types.MsgGrantAccess{Owner: good, Grantee: "nope"},
		"revoke owner":               &types.MsgRevokeAccess{Owner: "nope", Grantee: good},
		"revoke grantee":             &types.MsgRevokeAccess{Owner: good, Grantee: "nope"},
		"add trusted authority":      &types.MsgAddTrustedMembers{Authority: "nope", Members: []string{good}},
		"add trusted member":         &types.MsgAddTrustedMembers{Authority: good, Members: []string{"nope"}},
		"remove trusted authority":   &types.MsgRemoveTrustedMembers{Authority: "nope", Members: []string{good}},
		"remove trusted member":      &types.MsgRemoveTrustedMembers{Authority: good, Members: []string{"nope"}},
		"register version authority": &types.MsgRegisterAlgorithmVersion{Authority: "nope"},
	} {
		requireRegistered(t, msg.ValidateBasic(), types.ErrInvalidAddress)
		_ = name
	}
}
