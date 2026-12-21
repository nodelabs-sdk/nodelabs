package keeper_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// removalSetup is a module with an owner, two license types, a holder of
// issue and revoke for both and of type.create, and a bystander holding
// issue for one type.
func removalSetup(t *testing.T) (*keepertest.LicenseFixture, types.MsgServer, string, string) {
	t.Helper()
	f, ms, _, _ := setupWithOwner(t)
	seedType(t, f, "node.license")
	seedType(t, f, "validator.license")
	holder, bystander := sample.AccAddress(), sample.AccAddress()
	for _, lt := range []string{"node.license", "validator.license"} {
		f.Grant(t, holder, types.ActionIssue, lt)
		f.Grant(t, holder, types.ActionRevoke, lt)
	}
	f.Grant(t, holder, types.ActionCreateType, "")
	f.Grant(t, bystander, types.ActionIssue, "node.license")
	return f, ms, holder, bystander
}

func heldBy(t *testing.T, f *keepertest.LicenseFixture, grantee string) []accesstypes.Grant {
	t.Helper()
	all, err := f.Keeper.Grants.Export(f.Ctx)
	require.NoError(t, err)
	var out []accesstypes.Grant
	for _, g := range all {
		if g.Grantee == grantee {
			out = append(out, g)
		}
	}
	return out
}

func exportGrants(t *testing.T, f *keepertest.LicenseFixture) []accesstypes.Grant {
	t.Helper()
	all, err := f.Keeper.Grants.Export(f.Ctx)
	require.NoError(t, err)
	return all
}

// revokeEventGrantees returns the grantee of each revoke_access event on ctx.
func revokeEventGrantees(ctx sdk.Context) []string {
	var out []string
	for _, ev := range ctx.EventManager().Events() {
		if ev.Type != accesstypes.EventTypeRevokeAccess {
			continue
		}
		for _, a := range ev.Attributes {
			if a.Key == accesstypes.AttributeKeyGrantee {
				out = append(out, a.Value)
			}
		}
	}
	return out
}

func issueOne(ms types.MsgServer, ctx sdk.Context, issuer string) error {
	_, err := ms.IssueLicenses(ctx, &types.MsgIssueLicenses{
		Issuer: issuer,
		Entries: []types.IssueLicenseEntry{
			{LicenseTypeId: "node.license", Holder: sample.AccAddress(), StartDate: "2025-01-01", Count: 1},
		},
	})
	return err
}

func TestRevokeAccessAll(t *testing.T) {
	f, ms, holder, bystander := removalSetup(t)
	// A grant of an action the vocabulary no longer has goes too.
	f.Grant(t, holder, "retired.action", "node.license")
	bystanderBefore := heldBy(t, f, bystander)

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err := ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: f.Owner, Grantee: holder, All: true})
	require.NoError(t, err)

	require.Empty(t, heldBy(t, f, holder))
	require.Equal(t, bystanderBefore, heldBy(t, f, bystander))
	require.Equal(t, []string{holder}, revokeEventGrantees(f.Ctx))
	require.ErrorIs(t, issueOne(ms, f.Ctx, holder), types.ErrUnauthorized)
}

func TestRevokeAccessAllRefused(t *testing.T) {
	f, ms, holder, _ := removalSetup(t)
	before := exportGrants(t, f)

	for _, signer := range []string{holder, f.Authority, sample.AccAddress()} {
		_, err := ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: signer, Grantee: holder, All: true})
		require.ErrorIs(t, err, types.ErrUnauthorized, signer)
	}

	pair := []accesstypes.ActionScope{{Action: types.ActionIssue, Scope: "node.license"}}
	for _, msg := range []*types.MsgRevokeAccess{
		{Owner: f.Owner, Grantee: holder, Actions: pair, All: true},
		{Owner: f.Owner, Grantee: holder},
	} {
		require.ErrorIs(t, msg.ValidateBasic(), sdkerrors.ErrInvalidRequest)
		_, err := ms.RevokeAccess(f.Ctx, msg)
		require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	}
	require.Equal(t, before, exportGrants(t, f))
}

func TestClearAccess(t *testing.T) {
	f, ms, holder, bystander := removalSetup(t)

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err := ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: f.Owner})
	require.NoError(t, err)

	require.Empty(t, exportGrants(t, f))
	// One event per account in key order: the owner's type.create grant of
	// the fixture, the holder's and the bystander's.
	want := []string{f.Owner, holder, bystander}
	sort.Strings(want)
	require.Equal(t, want, revokeEventGrantees(f.Ctx))
	require.Empty(t, f.Keeper.ExportGenesis(f.Ctx).Grants)

	// A former holder is refused, and works again once granted.
	require.ErrorIs(t, issueOne(ms, f.Ctx, holder), types.ErrUnauthorized)
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: f.Owner, Grantee: holder,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionIssue, Scopes: []string{"node.license"}}}})
	require.NoError(t, err)
	require.NoError(t, issueOne(ms, f.Ctx, holder))

	// An empty store clears without an event.
	_, err = ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: f.Owner})
	require.NoError(t, err)
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: f.Owner})
	require.NoError(t, err)
	require.Empty(t, revokeEventGrantees(f.Ctx))
}

func TestClearAccessRefused(t *testing.T) {
	f, ms, holder, _ := removalSetup(t)
	before := exportGrants(t, f)

	// The holder holds every action of the module; that is no route to it.
	for _, a := range types.ValidActions {
		if a == types.ActionCreateType {
			continue
		}
		has, err := f.Keeper.Grants.HasGrant(f.Ctx, holder, a, "node.license")
		require.NoError(t, err)
		require.True(t, has, a)
	}
	for _, signer := range []string{holder, f.Authority, sample.AccAddress()} {
		_, err := ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: signer})
		require.ErrorIs(t, err, types.ErrUnauthorized, signer)
	}
	require.Equal(t, before, exportGrants(t, f))
	require.ErrorIs(t, (&types.MsgClearAccess{Owner: "nope"}).ValidateBasic(), types.ErrInvalidSigner)

	// With no owner set it fails closed.
	require.NoError(t, f.Keeper.Params.Set(f.Ctx, types.Params{}))
	_, err := ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: f.Owner})
	require.ErrorIs(t, err, types.ErrOwnerNotSet)
	require.Equal(t, before, exportGrants(t, f))
}

func TestRenounceAccess(t *testing.T) {
	f, ms, holder, bystander := removalSetup(t)
	bystanderBefore := heldBy(t, f, bystander)

	_, err := ms.RenounceAccess(f.Ctx, &types.MsgRenounceAccess{Grantee: holder, Actions: []accesstypes.ActionScope{
		{Action: types.ActionIssue, Scope: "node.license"},
		{Action: types.ActionCreateType},
	}})
	require.NoError(t, err)
	require.Equal(t, []accesstypes.Grant{
		{Grantee: holder, Action: types.ActionIssue, Scope: "validator.license"},
		{Grantee: holder, Action: types.ActionRevoke, Scope: "node.license"},
		{Grantee: holder, Action: types.ActionRevoke, Scope: "validator.license"},
	}, heldBy(t, f, holder))
	require.Equal(t, bystanderBefore, heldBy(t, f, bystander))
	require.ErrorIs(t, issueOne(ms, f.Ctx, holder), types.ErrUnauthorized)
	require.NoError(t, issueOne(ms, f.Ctx, bystander))

	_, err = ms.RenounceAccess(f.Ctx, &types.MsgRenounceAccess{Grantee: holder, All: true})
	require.NoError(t, err)
	require.Empty(t, heldBy(t, f, holder))
	require.Equal(t, bystanderBefore, heldBy(t, f, bystander))

	// An account holding nothing succeeds and changes nothing.
	before := exportGrants(t, f)
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	for _, msg := range []*types.MsgRenounceAccess{
		{Grantee: holder, All: true},
		{Grantee: sample.AccAddress(), Actions: []accesstypes.ActionScope{{Action: types.ActionIssue, Scope: "node.license"}}},
	} {
		_, err = ms.RenounceAccess(f.Ctx, msg)
		require.NoError(t, err)
	}
	require.Equal(t, before, exportGrants(t, f))
	require.Empty(t, revokeEventGrantees(f.Ctx))
}

func TestRenounceAccessRefused(t *testing.T) {
	f, ms, holder, _ := removalSetup(t)
	before := exportGrants(t, f)

	pair := []accesstypes.ActionScope{{Action: types.ActionIssue, Scope: "node.license"}}
	for _, msg := range []*types.MsgRenounceAccess{
		{Grantee: holder, Actions: pair, All: true},
		{Grantee: holder},
	} {
		require.ErrorIs(t, msg.ValidateBasic(), sdkerrors.ErrInvalidRequest)
		_, err := ms.RenounceAccess(f.Ctx, msg)
		require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	}
	alias := &types.MsgRenounceAccess{Grantee: strings.ToUpper(holder), All: true}
	require.ErrorContains(t, alias.ValidateBasic(), "not in canonical form")
	_, err := ms.RenounceAccess(f.Ctx, alias)
	require.ErrorIs(t, err, types.ErrInvalidSigner)
	require.ErrorContains(t, err, "not in canonical form")
	require.Equal(t, before, exportGrants(t, f))
}
