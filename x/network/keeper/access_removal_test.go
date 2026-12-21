package keeper_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/network/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/network/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// removalSetup is the access fixture with a holder of every action and a
// bystander holding wallet.create.
func removalSetup(t *testing.T) (*keepertest.NetworkFixture, types.MsgServer, string, string) {
	t.Helper()
	f, ms := setupAccess(t)
	holder, bystander := sample.AccAddress(), sample.AccAddress()
	for _, a := range types.ValidActions {
		f.GrantNetwork(t, holder, a)
	}
	f.GrantNetwork(t, bystander, types.ActionWalletCreate)
	return f, ms, holder, bystander
}

func networkGrants(t *testing.T, f *keepertest.NetworkFixture, grantee string) []accesstypes.Grant {
	t.Helper()
	all, err := f.Keeper.Grants.Export(f.Ctx)
	require.NoError(t, err)
	if grantee == "" {
		return all
	}
	var out []accesstypes.Grant
	for _, g := range all {
		if g.Grantee == grantee {
			out = append(out, g)
		}
	}
	return out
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

// createNodeType sends the protected CreateNodeType from creator. With
// nodetype.create held it gets past the grant and fails on the binding rule
// instead (the fixture's license types already back node types).
func createNodeType(ms types.MsgServer, f *keepertest.NetworkFixture, creator string) error {
	_, err := ms.CreateNodeType(f.Ctx, &types.MsgCreateNodeType{
		Creator:       creator,
		Id:            "nodelabs.extra",
		LicenseTypeId: f.NanoLicenseType,
	})
	return err
}

func TestRevokeAccessAll(t *testing.T) {
	f, ms, holder, bystander := removalSetup(t)
	// A grant of an action the vocabulary no longer has goes too.
	require.NoError(t, f.Keeper.Grants.Set(f.Ctx, holder, "retired.action", ""))
	bystanderBefore := networkGrants(t, f, bystander)

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err := ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: f.Owner, Grantee: holder, All: true})
	require.NoError(t, err)

	require.Empty(t, networkGrants(t, f, holder))
	require.Equal(t, bystanderBefore, networkGrants(t, f, bystander))
	require.Equal(t, []string{holder}, revokeEventGrantees(f.Ctx))
	require.ErrorIs(t, createNodeType(ms, f, holder), types.ErrUnauthorized)
}

func TestRevokeAccessAllRefused(t *testing.T) {
	f, ms, holder, _ := removalSetup(t)
	before := networkGrants(t, f, "")

	for _, signer := range []string{holder, f.Authority, sample.AccAddress()} {
		_, err := ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: signer, Grantee: holder, All: true})
		require.ErrorIs(t, err, types.ErrUnauthorized, signer)
	}

	pair := []accesstypes.ActionScope{{Action: types.ActionWalletCreate}}
	for _, msg := range []*types.MsgRevokeAccess{
		{Owner: f.Owner, Grantee: holder, Actions: pair, All: true},
		{Owner: f.Owner, Grantee: holder},
	} {
		require.ErrorIs(t, msg.ValidateBasic(), sdkerrors.ErrInvalidRequest)
		_, err := ms.RevokeAccess(f.Ctx, msg)
		require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	}
	require.Equal(t, before, networkGrants(t, f, ""))
}

func TestClearAccess(t *testing.T) {
	f, ms, holder, bystander := removalSetup(t)
	// Whatever the fixture granted besides is cleared too, so the events
	// expected are one per account holding anything, in key order.
	var want []string
	for _, g := range networkGrants(t, f, "") {
		if len(want) == 0 || want[len(want)-1] != g.Grantee {
			want = append(want, g.Grantee)
		}
	}
	require.Contains(t, want, holder)
	require.Contains(t, want, bystander)

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err := ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: f.Owner})
	require.NoError(t, err)

	require.Empty(t, networkGrants(t, f, ""))
	require.Equal(t, want, revokeEventGrantees(f.Ctx))
	require.Empty(t, f.Keeper.ExportGenesis(f.Ctx).Grants)

	// A former holder is refused, and gets past the grant again once
	// granted.
	require.ErrorIs(t, createNodeType(ms, f, holder), types.ErrUnauthorized)
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: f.Owner, Grantee: holder,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionNodeTypeCreate}}})
	require.NoError(t, err)
	require.ErrorIs(t, createNodeType(ms, f, holder), types.ErrLicenseTypeBound)

	// An empty store clears without an event.
	_, err = ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: f.Owner})
	require.NoError(t, err)
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: f.Owner})
	require.NoError(t, err)
	require.Empty(t, revokeEventGrantees(f.Ctx))
}

// Only the owner may clear: not a holder of every action, not the module
// authority while it is not the owner, not anyone else.
func TestClearAccessRefused(t *testing.T) {
	f, ms, holder, _ := removalSetup(t)
	before := networkGrants(t, f, "")

	for _, signer := range []string{holder, f.Authority, sample.AccAddress()} {
		_, err := ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: signer})
		require.ErrorIs(t, err, types.ErrUnauthorized, signer)
	}
	require.Equal(t, before, networkGrants(t, f, ""))
	require.ErrorIs(t, (&types.MsgClearAccess{Owner: "nope"}).ValidateBasic(), types.ErrInvalidAddress)

	params, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	params.Owner = ""
	require.NoError(t, f.Keeper.Params.Set(f.Ctx, params))
	_, err = ms.ClearAccess(f.Ctx, &types.MsgClearAccess{Owner: f.Owner})
	require.ErrorIs(t, err, types.ErrOwnerNotSet)
	require.Equal(t, before, networkGrants(t, f, ""))
}

func TestRenounceAccess(t *testing.T) {
	f, ms, holder, bystander := removalSetup(t)
	bystanderBefore := networkGrants(t, f, bystander)

	_, err := ms.RenounceAccess(f.Ctx, &types.MsgRenounceAccess{Grantee: holder,
		Actions: []accesstypes.ActionScope{{Action: types.ActionNodeTypeCreate}}})
	require.NoError(t, err)
	var rest []accesstypes.Grant
	for _, a := range types.ValidActions {
		if a != types.ActionNodeTypeCreate {
			rest = append(rest, accesstypes.Grant{Grantee: holder, Action: a})
		}
	}
	require.ElementsMatch(t, rest, networkGrants(t, f, holder))
	require.Equal(t, bystanderBefore, networkGrants(t, f, bystander))
	require.ErrorIs(t, createNodeType(ms, f, holder), types.ErrUnauthorized)

	_, err = ms.RenounceAccess(f.Ctx, &types.MsgRenounceAccess{Grantee: holder, All: true})
	require.NoError(t, err)
	require.Empty(t, networkGrants(t, f, holder))
	require.Equal(t, bystanderBefore, networkGrants(t, f, bystander))

	// An account holding nothing succeeds and changes nothing.
	before := networkGrants(t, f, "")
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	for _, msg := range []*types.MsgRenounceAccess{
		{Grantee: holder, All: true},
		{Grantee: sample.AccAddress(), Actions: []accesstypes.ActionScope{{Action: types.ActionWalletCreate}}},
	} {
		_, err = ms.RenounceAccess(f.Ctx, msg)
		require.NoError(t, err)
	}
	require.Equal(t, before, networkGrants(t, f, ""))
	require.Empty(t, revokeEventGrantees(f.Ctx))
}

func TestRenounceAccessRefused(t *testing.T) {
	f, ms, holder, _ := removalSetup(t)
	before := networkGrants(t, f, "")

	pair := []accesstypes.ActionScope{{Action: types.ActionWalletCreate}}
	for _, msg := range []*types.MsgRenounceAccess{
		{Grantee: holder, Actions: pair, All: true},
		{Grantee: holder},
	} {
		require.ErrorIs(t, msg.ValidateBasic(), sdkerrors.ErrInvalidRequest)
		_, err := ms.RenounceAccess(f.Ctx, msg)
		require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	}

	// A scope is refused, as in a revoke: grants here have none.
	_, err := ms.RenounceAccess(f.Ctx, &types.MsgRenounceAccess{Grantee: holder,
		Actions: []accesstypes.ActionScope{{Action: types.ActionWalletCreate, Scope: "anything"}}})
	require.ErrorIs(t, err, accesstypes.ErrInvalidScope)

	alias := &types.MsgRenounceAccess{Grantee: strings.ToUpper(holder), All: true}
	require.ErrorIs(t, alias.ValidateBasic(), types.ErrInvalidAddress)
	_, err = ms.RenounceAccess(f.Ctx, alias)
	require.ErrorIs(t, err, types.ErrInvalidAddress)
	require.Equal(t, before, networkGrants(t, f, ""))
}
