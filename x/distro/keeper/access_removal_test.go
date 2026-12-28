package keeper_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The network's own actions used in these tests.
const (
	netRelease = "example.rewards.release"
	netFlag    = "example.node_2.flag-1"
)

// removalFixture is a module with an owner, the network's own actions, a
// holder of several actions (the network's included) across both types, and
// a bystander holding grants of its own.
type removalFixture struct {
	f                        *keepertest.Fixture
	ms                       types.MsgServer
	owner, holder, bystander string
}

func newRemovalFixture(t *testing.T) *removalFixture {
	t.Helper()
	f, _, owner := setup(t)
	f.SetNetworkActions(types.NetworkAction{Name: netRelease}, types.NetworkAction{Name: netFlag})
	r := &removalFixture{f: f, ms: newMsgServer(f), owner: owner, holder: sample.AccAddress(), bystander: sample.AccAddress()}
	r.grant(t, r.holder, []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause},
		{Action: types.ActionChallengeReview},
		{Action: types.ActionTrustedAdd},
		{Action: netRelease},
		{Action: netFlag},
	})
	r.grant(t, r.bystander, []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause},
		{Action: types.ActionTrustedAdd},
		{Action: netRelease},
	})
	return r
}

func (r *removalFixture) grant(t *testing.T, grantee string, grants []accesstypes.ActionScopes) {
	t.Helper()
	_, err := r.ms.GrantAccess(r.f.Ctx, &types.MsgGrantAccess{Owner: r.owner, Grantee: grantee, Grants: grants})
	require.NoError(t, err)
}

// held returns grantee's grants, as "action/scope" in key order.
func (r *removalFixture) held(t *testing.T, grantee string) []string {
	t.Helper()
	all, err := r.f.Keeper.Grants.Export(r.f.Ctx)
	require.NoError(t, err)
	var out []string
	for _, g := range all {
		if g.Grantee == grantee {
			out = append(out, g.Action+"/"+g.Scope)
		}
	}
	return out
}

func (r *removalFixture) export(t *testing.T) []accesstypes.Grant {
	t.Helper()
	all, err := r.f.Keeper.Grants.Export(r.f.Ctx)
	require.NoError(t, err)
	return all
}

// freshEvents gives the fixture's context a new event manager, so a test
// sees only the events of what it does next.
func (r *removalFixture) freshEvents() {
	r.f.Ctx = r.f.Ctx.WithEventManager(sdk.NewEventManager())
}

// revokes returns the revoke_access events emitted since freshEvents, each
// as "grantee actions scopes".
func (r *removalFixture) revokes() []string {
	var out []string
	for _, ev := range r.f.Ctx.EventManager().Events() {
		if ev.Type != accesstypes.EventTypeRevokeAccess {
			continue
		}
		attrs := map[string]string{}
		for _, a := range ev.Attributes {
			attrs[a.Key] = a.Value
		}
		out = append(out, strings.Join([]string{attrs[accesstypes.AttributeKeyGrantee], attrs[accesstypes.AttributeKeyActions],
			attrs[accesstypes.AttributeKeyScopes]}, " "))
	}
	return out
}

// addTrusted sends the protected AddTrustedOperators from signer.
func (r *removalFixture) addTrusted(signer string) error {
	_, err := r.ms.AddTrustedOperators(r.f.Ctx, &types.MsgAddTrustedOperators{Signer: signer, Operators: []string{sample.AccAddress()}})
	return err
}

// MsgRevokeAccess with all removes every grant the grantee holds: the
// module's actions, the network's own, one the vocabulary no longer has and
// a grant an earlier build stored with a scope. Nothing of anyone else's
// changes (D-205).
func TestRevokeAccessAll(t *testing.T) {
	r := newRemovalFixture(t)
	require.NoError(t, r.f.Keeper.Grants.Set(r.f.Ctx, r.holder, "retired.action", "network"))
	require.NoError(t, r.f.Keeper.Grants.Set(r.f.Ctx, r.holder, types.ActionDistributionPause, "network"))
	bystander := r.held(t, r.bystander)

	r.freshEvents()
	_, err := r.ms.RevokeAccess(r.f.Ctx, &types.MsgRevokeAccess{Owner: r.owner, Grantee: r.holder, All: true})
	require.NoError(t, err)

	require.Empty(t, r.held(t, r.holder))
	require.Equal(t, bystander, r.held(t, r.bystander))
	require.Equal(t, []string{r.holder + " " +
		"challenge.review,distribution.pause,distribution.pause,example.node_2.flag-1,example.rewards.release,retired.action,trusted.operators.add " +
		",,network,,,network,"}, r.revokes())
	require.ErrorIs(t, r.addTrusted(r.holder), types.ErrUnauthorized)

	// Sent again, it succeeds and emits nothing.
	r.freshEvents()
	_, err = r.ms.RevokeAccess(r.f.Ctx, &types.MsgRevokeAccess{Owner: r.owner, Grantee: r.holder, All: true})
	require.NoError(t, err)
	require.Empty(t, r.revokes())
}

// Only the owner may revoke, all or not; and a revoke lists pairs or sets
// all, never both and never neither, in ValidateBasic and in the handler.
func TestRevokeAccessAllRefused(t *testing.T) {
	r := newRemovalFixture(t)
	before := r.export(t)

	for _, signer := range []string{r.holder, r.f.Authority, sample.AccAddress()} {
		_, err := r.ms.RevokeAccess(r.f.Ctx, &types.MsgRevokeAccess{Owner: signer, Grantee: r.holder, All: true})
		require.ErrorIs(t, err, types.ErrUnauthorized, signer)
	}

	pair := []accesstypes.ActionScope{{Action: types.ActionTrustedAdd}}
	both := &types.MsgRevokeAccess{Owner: r.owner, Grantee: r.holder, Actions: pair, All: true}
	neither := &types.MsgRevokeAccess{Owner: r.owner, Grantee: r.holder}
	for _, msg := range []*types.MsgRevokeAccess{both, neither} {
		requireRegistered(t, msg.ValidateBasic(), sdkerrors.ErrInvalidRequest)
		_, err := r.ms.RevokeAccess(r.f.Ctx, msg)
		requireRegistered(t, err, sdkerrors.ErrInvalidRequest)
	}
	// A pair that gives a scope is refused, the others in it too.
	scoped := &types.MsgRevokeAccess{Owner: r.owner, Grantee: r.holder, Actions: []accesstypes.ActionScope{
		{Action: types.ActionTrustedAdd}, {Action: types.ActionDistributionPause, Scope: "network"}}}
	require.NoError(t, scoped.ValidateBasic())
	_, err := r.ms.RevokeAccess(r.f.Ctx, scoped)
	requireRegistered(t, err, accesstypes.ErrInvalidScope)
	require.Equal(t, before, r.export(t))
}

// MsgClearAccess removes every grant in the module, the network's own
// actions included, with one revoke event per account in key order. After
// it nobody can send a protected message until the owner grants again
// (D-206).
func TestClearAccess(t *testing.T) {
	r := newRemovalFixture(t)
	first, second := r.holder, r.bystander
	if second < first {
		first, second = second, first
	}
	wantEvents := []string{}
	for _, a := range []string{first, second} {
		var actions, scopes []string
		for _, h := range r.held(t, a) {
			as := strings.SplitN(h, "/", 2)
			actions, scopes = append(actions, as[0]), append(scopes, as[1])
		}
		wantEvents = append(wantEvents, a+" "+strings.Join(actions, ",")+" "+strings.Join(scopes, ","))
	}

	r.freshEvents()
	_, err := r.ms.ClearAccess(r.f.Ctx, &types.MsgClearAccess{Owner: r.owner})
	require.NoError(t, err)
	require.Empty(t, r.export(t))
	require.Equal(t, wantEvents, r.revokes())
	gs, err := r.f.Keeper.ExportGenesis(r.f.Ctx)
	require.NoError(t, err)
	require.Empty(t, gs.Grants)

	// A former holder is refused, and works again once granted.
	require.ErrorIs(t, r.addTrusted(r.holder), types.ErrUnauthorized)
	r.grant(t, r.holder, []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}})
	require.NoError(t, r.addTrusted(r.holder))

	// Clearing an empty store succeeds and emits nothing.
	_, err = r.ms.ClearAccess(r.f.Ctx, &types.MsgClearAccess{Owner: r.owner})
	require.NoError(t, err)
	r.freshEvents()
	_, err = r.ms.ClearAccess(r.f.Ctx, &types.MsgClearAccess{Owner: r.owner})
	require.NoError(t, err)
	require.Empty(t, r.revokes())
}

// Only the owner may clear: not the module authority while it is not the
// owner, not a holder of every action, not anyone else.
func TestClearAccessRefused(t *testing.T) {
	r := newRemovalFixture(t)
	var every []accesstypes.ActionScopes
	for _, a := range r.f.Keeper.Grants.Spec().SortedActions() {
		every = append(every, accesstypes.ActionScopes{Action: a})
	}
	r.grant(t, r.holder, every)
	before := r.export(t)

	require.NotEqual(t, r.owner, r.f.Authority)
	for _, signer := range []string{r.f.Authority, r.holder, sample.AccAddress()} {
		_, err := r.ms.ClearAccess(r.f.Ctx, &types.MsgClearAccess{Owner: signer})
		require.ErrorIs(t, err, types.ErrUnauthorized, signer)
	}
	require.Equal(t, before, r.export(t))
	requireRegistered(t, (&types.MsgClearAccess{Owner: "nope"}).ValidateBasic(), types.ErrInvalidAddress)

	// Governance takes over as the existing modules do: it sets itself as
	// owner, then it may clear.
	_, err := r.ms.SetOwner(r.f.Ctx, &types.MsgSetOwner{Authority: r.f.Authority, Owner: r.f.Authority})
	require.NoError(t, err)
	_, err = r.ms.ClearAccess(r.f.Ctx, &types.MsgClearAccess{Owner: r.f.Authority})
	require.NoError(t, err)
	require.Empty(t, r.export(t))
}

// A holder gives up its own grants, listed or all, without the owner, and
// never touches anyone else's (D-207).
func TestRenounceAccess(t *testing.T) {
	r := newRemovalFixture(t)
	bystander := r.held(t, r.bystander)

	// Listed pairs go, a pair not held is ignored, the rest stay.
	r.freshEvents()
	_, err := r.ms.RenounceAccess(r.f.Ctx, &types.MsgRenounceAccess{Grantee: r.holder, Actions: []accesstypes.ActionScope{
		{Action: types.ActionTrustedAdd},
		{Action: types.ActionDistributionPause},
		{Action: types.ActionDistributionResume},
	}})
	require.NoError(t, err)
	require.Equal(t, []string{
		types.ActionChallengeReview + "/", netFlag + "/", netRelease + "/",
	}, r.held(t, r.holder))
	require.Equal(t, []string{r.holder + " trusted.operators.add,distribution.pause ,"}, r.revokes())
	require.Equal(t, bystander, r.held(t, r.bystander))
	require.ErrorIs(t, r.addTrusted(r.holder), types.ErrUnauthorized)
	require.NoError(t, r.addTrusted(r.bystander))

	// All goes, the network's own actions included.
	_, err = r.ms.RenounceAccess(r.f.Ctx, &types.MsgRenounceAccess{Grantee: r.holder, All: true})
	require.NoError(t, err)
	require.Empty(t, r.held(t, r.holder))
	require.Equal(t, bystander, r.held(t, r.bystander))

	// An account holding nothing succeeds and changes nothing.
	before := r.export(t)
	r.freshEvents()
	for _, msg := range []*types.MsgRenounceAccess{
		{Grantee: sample.AccAddress(), All: true},
		{Grantee: r.holder, All: true},
		{Grantee: sample.AccAddress(), Actions: []accesstypes.ActionScope{{Action: types.ActionTrustedAdd}}},
	} {
		_, err = r.ms.RenounceAccess(r.f.Ctx, msg)
		require.NoError(t, err)
	}
	require.Equal(t, before, r.export(t))
	require.Empty(t, r.revokes())
}

// A renounce lists pairs or sets all, never both and never neither, and its
// grantee, the signer, is a canonical address.
func TestRenounceAccessRefused(t *testing.T) {
	r := newRemovalFixture(t)
	before := r.export(t)

	pair := []accesstypes.ActionScope{{Action: types.ActionTrustedAdd}}
	for _, msg := range []*types.MsgRenounceAccess{
		{Grantee: r.holder, Actions: pair, All: true},
		{Grantee: r.holder},
		{Grantee: r.holder, Actions: []accesstypes.ActionScope{{Action: "Not An Action"}}},
	} {
		requireRegistered(t, msg.ValidateBasic(), sdkerrors.ErrInvalidRequest)
		_, err := r.ms.RenounceAccess(r.f.Ctx, msg)
		requireRegistered(t, err, sdkerrors.ErrInvalidRequest)
	}
	// A pair that gives a scope is refused, the others in it too.
	scoped := &types.MsgRenounceAccess{Grantee: r.holder, Actions: []accesstypes.ActionScope{
		{Action: types.ActionTrustedAdd}, {Action: types.ActionChallengeReview, Scope: "network"}}}
	require.NoError(t, scoped.ValidateBasic())
	_, err := r.ms.RenounceAccess(r.f.Ctx, scoped)
	requireRegistered(t, err, accesstypes.ErrInvalidScope)
	alias := &types.MsgRenounceAccess{Grantee: strings.ToUpper(r.holder), All: true}
	requireRegistered(t, alias.ValidateBasic(), types.ErrInvalidAddress)
	_, err = r.ms.RenounceAccess(r.f.Ctx, alias)
	requireRegistered(t, err, types.ErrInvalidAddress)
	require.Equal(t, before, r.export(t))
}
