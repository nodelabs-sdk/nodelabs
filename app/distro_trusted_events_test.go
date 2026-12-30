package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// eventOperators returns the operator of each event of typ in a
// transaction's result, in order.
func eventOperators(events []abci.Event, typ string) []string {
	var out []string
	for _, ev := range events {
		if ev.Type != typ {
			continue
		}
		for _, a := range ev.Attributes {
			if a.Key == distrotypes.AttributeKeyOperator {
				out = append(out, a.Value)
			}
		}
	}
	return out
}

// In real blocks: adding three trusted operators emits three
// trusted_operator_added events and removing two emits two
// trusted_operator_removed, in the message's order; a transaction whose
// message fails, after some of its operators would have passed, carries
// none of them, and changes nothing. A repeated operator fails with the SDK's
// ErrInvalidRequest. It runs in its own process, as the other block-level
// app tests do.
func TestDistroTrustedOperatorEventsInABlock(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newAppFixture(t)
	holder := newTestAccount()
	f.fund(t, holder.addr)
	ctx := f.uncachedCtx()
	h := holder.addr.String()
	require.NoError(t, f.app.DistroKeeper.Grants.Set(ctx, h, distrotypes.ActionTrustedAdd, ""))
	require.NoError(t, f.app.DistroKeeper.Grants.Set(ctx, h, distrotypes.ActionTrustedRemove, ""))
	f.nextBlock(t)
	ops := []string{newTestAccount().addr.String(), newTestAccount().addr.String(), newTestAccount().addr.String()}
	members := func() []string {
		var out []string
		require.NoError(t, f.app.DistroKeeper.TrustedOperators.Walk(f.queryCtx(), nil, func(m string) (bool, error) {
			out = append(out, m)
			return false, nil
		}))
		return out
	}

	res := f.paid(t, holder, &distrotypes.MsgAddTrustedOperators{Signer: h, Operators: ops})
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, ops, eventOperators(res.Events, distrotypes.EventTypeTrustedOperatorAdded))
	require.Len(t, members(), 3)

	fresh := newTestAccount().addr.String()
	for name, c := range map[string]struct {
		msg  sdk.Msg
		code uint32
	}{
		"add one already trusted": {&distrotypes.MsgAddTrustedOperators{Signer: h, Operators: []string{fresh, ops[0]}},
			distrotypes.ErrAlreadyTrusted.ABCICode()},
		"add one twice": {&distrotypes.MsgAddTrustedOperators{Signer: h, Operators: []string{fresh, fresh}},
			sdkerrors.ErrInvalidRequest.ABCICode()},
		"remove one not trusted": {&distrotypes.MsgRemoveTrustedOperators{Signer: h, Operators: []string{ops[0], fresh}},
			distrotypes.ErrNotTrusted.ABCICode()},
		"remove one twice": {&distrotypes.MsgRemoveTrustedOperators{Signer: h, Operators: []string{ops[0], ops[0]}},
			sdkerrors.ErrInvalidRequest.ABCICode()},
	} {
		before := members()
		res := f.paid(t, holder, c.msg)
		require.Equal(t, c.code, res.Code, "%s: %s", name, res.Log)
		require.Empty(t, eventOperators(res.Events, distrotypes.EventTypeTrustedOperatorAdded), name)
		require.Empty(t, eventOperators(res.Events, distrotypes.EventTypeTrustedOperatorRemoved), name)
		require.Equal(t, before, members(), name)
	}

	res = f.paid(t, holder, &distrotypes.MsgRemoveTrustedOperators{Signer: h, Operators: []string{ops[2], ops[0]}})
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, []string{ops[2], ops[0]}, eventOperators(res.Events, distrotypes.EventTypeTrustedOperatorRemoved))
	require.Equal(t, []string{ops[1]}, members())
}

// In real blocks, each module's revoke of a mistyped action fails with
// Module Access's ErrInvalidAction (codespace access, code 1100) and removes
// nothing; the same revoke of a real action the account doesn't hold
// succeeds.
func TestAccessRevokeUnknownActionInABlock(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newAppFixture(t)
	owner, holder := newTestAccount(), newTestAccount()
	f.fund(t, owner.addr)
	ctx := f.uncachedCtx()
	o, h := owner.addr.String(), holder.addr.String()
	dp, err := f.app.DistroKeeper.GetParams(ctx)
	require.NoError(t, err)
	dp.Owner = o
	require.NoError(t, f.app.DistroKeeper.Params.Set(ctx, dp))
	lp, err := f.app.LicenseKeeper.GetParams(ctx)
	require.NoError(t, err)
	lp.Owner = o
	require.NoError(t, f.app.LicenseKeeper.Params.Set(ctx, lp))
	np, err := f.app.NetworkKeeper.GetParams(ctx)
	require.NoError(t, err)
	np.Owner = o
	require.NoError(t, f.app.NetworkKeeper.Params.Set(ctx, np))
	require.NoError(t, f.app.DistroKeeper.Grants.Set(ctx, h, distrotypes.ActionTrustedAdd, ""))
	require.NoError(t, f.app.LicenseKeeper.Grants.Set(ctx, h, licensetypes.ActionCreateType, ""))
	require.NoError(t, f.app.NetworkKeeper.Grants.Set(ctx, h, networktypes.ActionWalletCreate, ""))
	f.nextBlock(t)
	holds := func() []bool {
		ctx := f.queryCtx()
		return []bool{
			f.app.DistroKeeper.Grants.Can(ctx, h, distrotypes.ActionTrustedAdd, ""),
			f.app.LicenseKeeper.Grants.Can(ctx, h, licensetypes.ActionCreateType, ""),
			f.app.NetworkKeeper.Grants.Can(ctx, h, networktypes.ActionWalletCreate, ""),
		}
	}
	one := func(action string) []accesstypes.ActionScope { return []accesstypes.ActionScope{{Action: action}} }
	for _, msg := range []sdk.Msg{
		&distrotypes.MsgRevokeAccess{Owner: o, Grantee: h, Actions: one("trusted.operators.ad")},
		&licensetypes.MsgRevokeAccess{Owner: o, Grantee: h, Actions: one("type.creat")},
		&networktypes.MsgRevokeAccess{Owner: o, Grantee: h, Actions: one("walet.create")},
	} {
		res := f.paid(t, owner, msg)
		requireCode(t, accesstypes.ErrInvalidAction, res.Code, res.Codespace, res.Log)
	}
	require.Equal(t, []bool{true, true, true}, holds(), "a refused revoke removes nothing")
	for _, msg := range []sdk.Msg{
		&distrotypes.MsgRevokeAccess{Owner: o, Grantee: h, Actions: one(distrotypes.ActionTrustedRemove)},
		&licensetypes.MsgRevokeAccess{Owner: o, Grantee: h, Actions: []accesstypes.ActionScope{{Action: licensetypes.ActionIssue, Scope: "nodelabs.node.trust"}}},
		&networktypes.MsgRevokeAccess{Owner: o, Grantee: h, Actions: one(networktypes.ActionNodeTypeCreate)},
	} {
		res := f.paid(t, owner, msg)
		require.Zero(t, res.Code, "%s: %s", sdk.MsgTypeURL(msg), res.Log)
	}
	require.Equal(t, []bool{true, true, true}, holds())
}
