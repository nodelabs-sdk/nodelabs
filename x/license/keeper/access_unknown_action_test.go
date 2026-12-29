package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// removeFrom sends MsgRevokeAccess from the owner, or MsgRenounceAccess from
// grantee itself, for the listed pairs.
func removeFrom(ms types.MsgServer, f *keepertest.LicenseFixture, route, grantee string, pairs []accesstypes.ActionScope, all bool) error {
	if route == "revoke" {
		_, err := ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: f.Owner, Grantee: grantee, Actions: pairs, All: all})
		return err
	}
	_, err := ms.RenounceAccess(f.Ctx, &types.MsgRenounceAccess{Grantee: grantee, Actions: pairs, All: all})
	return err
}

// A revoke or renounce that names an action the module does not have and
// the account does not hold fails with Module Access's ErrInvalidAction, as
// it is (codespace access, code 1100): alone, or beside a real action, which
// is then not removed either, and no event is emitted. An action the
// account holds is removed even when the module no longer has it, and a
// real action the account does not hold is still ignored. The list's own
// checks come first, each ErrInvalidRequest.
func TestRemoveUnknownAction(t *testing.T) {
	issueNode := accesstypes.ActionScope{Action: types.ActionIssue, Scope: "node.license"}
	for _, route := range []string{"revoke", "renounce"} {
		t.Run(route+": a mistyped action alone fails", func(t *testing.T) {
			f, ms, _, bystander := removalSetup(t)
			before := exportGrants(t, f)
			f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
			err := removeFrom(ms, f, route, bystander, []accesstypes.ActionScope{{Action: "isue", Scope: "node.license"}}, false)
			require.ErrorIs(t, err, accesstypes.ErrInvalidAction)
			codespace, code, _ := errorsmod.ABCIInfo(err, false)
			require.Equal(t, accesstypes.Codespace, codespace)
			require.Equal(t, accesstypes.ErrInvalidAction.ABCICode(), code)
			require.Equal(t, before, exportGrants(t, f))
			require.Empty(t, f.Ctx.EventManager().Events())
		})

		t.Run(route+": a mistyped action beside a real one fails and removes nothing", func(t *testing.T) {
			f, ms, _, bystander := removalSetup(t)
			before := exportGrants(t, f)
			f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
			err := removeFrom(ms, f, route, bystander, []accesstypes.ActionScope{issueNode, {Action: "isue", Scope: "node.license"}}, false)
			require.ErrorIs(t, err, accesstypes.ErrInvalidAction)
			require.Equal(t, before, exportGrants(t, f))
			require.Empty(t, f.Ctx.EventManager().Events())
		})

		t.Run(route+": a held action the module no longer has is removed", func(t *testing.T) {
			f, ms, _, bystander := removalSetup(t)
			f.Grant(t, bystander, "retired.action", "node.license")
			f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
			require.NoError(t, removeFrom(ms, f, route, bystander,
				[]accesstypes.ActionScope{{Action: "retired.action", Scope: "node.license"}, issueNode}, false))
			require.Empty(t, heldBy(t, f, bystander))
			require.Equal(t, []string{bystander}, revokeEventGrantees(f.Ctx))
		})

		t.Run(route+": a real action not held is ignored", func(t *testing.T) {
			f, ms, _, bystander := removalSetup(t)
			before := exportGrants(t, f)
			f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
			require.NoError(t, removeFrom(ms, f, route, bystander,
				[]accesstypes.ActionScope{{Action: types.ActionRevoke, Scope: "node.license"}, {Action: types.ActionCreateType}}, false))
			require.Equal(t, before, exportGrants(t, f))
			require.Empty(t, f.Ctx.EventManager().Events())
		})

		t.Run(route+": the list's own checks", func(t *testing.T) {
			f, ms, _, bystander := removalSetup(t)
			before := exportGrants(t, f)
			tooMany := make([]accesstypes.ActionScope, accesstypes.MaxGrants+1)
			for i := range tooMany {
				tooMany[i] = issueNode
			}
			for name, c := range map[string]struct {
				pairs []accesstypes.ActionScope
				all   bool
			}{
				"neither entries nor all": {nil, false},
				"entries with all":        {[]accesstypes.ActionScope{issueNode}, true},
				"over 100 entries":        {tooMany, false},
				"an empty name":           {[]accesstypes.ActionScope{{Scope: "node.license"}}, false},
				"an upper-case name":      {[]accesstypes.ActionScope{{Action: "Issue", Scope: "node.license"}}, false},
			} {
				require.ErrorIs(t, removeFrom(ms, f, route, bystander, c.pairs, c.all), sdkerrors.ErrInvalidRequest, name)
			}
			require.Equal(t, before, exportGrants(t, f))
		})
	}
}
