package keeper_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	errorsmod "cosmossdk.io/errors"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// removalRoutes are MsgRevokeAccess, sent by the owner, and
// MsgRenounceAccess, sent by the holder itself: both remove the listed
// actions from the holder through the same rule.
func (r *removalFixture) removalRoutes() map[string]func(pairs []accesstypes.ActionScope, all bool) error {
	return map[string]func(pairs []accesstypes.ActionScope, all bool) error{
		"revoke": func(pairs []accesstypes.ActionScope, all bool) error {
			_, err := r.ms.RevokeAccess(r.f.Ctx, &types.MsgRevokeAccess{Owner: r.owner, Grantee: r.holder, Actions: pairs, All: all})
			return err
		},
		"renounce": func(pairs []accesstypes.ActionScope, all bool) error {
			_, err := r.ms.RenounceAccess(r.f.Ctx, &types.MsgRenounceAccess{Grantee: r.holder, Actions: pairs, All: all})
			return err
		},
	}
}

func actions(names ...string) []accesstypes.ActionScope {
	out := make([]accesstypes.ActionScope, len(names))
	for i, n := range names {
		out[i] = accesstypes.ActionScope{Action: n}
	}
	return out
}

// A revoke or renounce that names an action the module does not have and
// the account does not hold fails with Module Access's ErrInvalidAction, as
// it is (codespace access, code 1100): alone, or beside a real action, which
// is then not removed either, and no event is emitted. An action the
// account holds is removed even when the module no longer has it, and a
// real action the account does not hold is still ignored.
func TestRemoveUnknownAction(t *testing.T) {
	for _, route := range []string{"revoke", "renounce"} {
		t.Run(route+": a mistyped action alone fails", func(t *testing.T) {
			r := newRemovalFixture(t)
			before := r.export(t)
			r.freshEvents()
			err := r.removalRoutes()[route](actions("distribution.puase"), false)
			require.ErrorIs(t, err, accesstypes.ErrInvalidAction)
			codespace, code, _ := errorsmod.ABCIInfo(err, false)
			require.Equal(t, accesstypes.Codespace, codespace)
			require.Equal(t, accesstypes.ErrInvalidAction.ABCICode(), code)
			require.ErrorContains(t, err, `"distribution.puase" is not an action of module "distro"`)
			require.Equal(t, before, r.export(t))
			require.Empty(t, r.revokes())
		})

		t.Run(route+": a mistyped action beside a real one fails and removes nothing", func(t *testing.T) {
			r := newRemovalFixture(t)
			before := r.export(t)
			r.freshEvents()
			err := r.removalRoutes()[route](actions(types.ActionDistributionPause, "distribution.puase"), false)
			require.ErrorIs(t, err, accesstypes.ErrInvalidAction)
			require.Equal(t, before, r.export(t))
			require.Empty(t, r.revokes())
		})

		t.Run(route+": a held action the module no longer has is removed", func(t *testing.T) {
			r := newRemovalFixture(t)
			require.NoError(t, r.f.Keeper.Grants.Set(r.f.Ctx, r.holder, "distribution.retired", ""))
			r.freshEvents()
			require.NoError(t, r.removalRoutes()[route](actions("distribution.retired", types.ActionDistributionPause), false))
			require.NotContains(t, r.held(t, r.holder), "distribution.retired/")
			require.NotContains(t, r.held(t, r.holder), types.ActionDistributionPause+"/")
			require.Equal(t, []string{r.holder + " distribution.retired," + types.ActionDistributionPause + " ,"}, r.revokes())
		})

		t.Run(route+": a real action not held is ignored", func(t *testing.T) {
			r := newRemovalFixture(t)
			before := r.export(t)
			r.freshEvents()
			require.NoError(t, r.removalRoutes()[route](actions(types.ActionChallengeUphold), false))
			require.Equal(t, before, r.export(t))
			require.Empty(t, r.revokes())
		})

		// The checks before it, in the order the Message reference gives
		// them, each ErrInvalidRequest.
		t.Run(route+": the list's own checks", func(t *testing.T) {
			r := newRemovalFixture(t)
			before := r.export(t)
			tooMany := make([]string, accesstypes.MaxGrants+1)
			for i := range tooMany {
				tooMany[i] = types.ActionDistributionPause
			}
			for name, c := range map[string]struct {
				pairs []accesstypes.ActionScope
				all   bool
			}{
				"neither entries nor all": {nil, false},
				"entries with all":        {actions(types.ActionDistributionPause), true},
				"over 100 entries":        {actions(tooMany...), false},
				"an empty name":           {actions(""), false},
				"an upper-case name":      {actions("Distribution.pause"), false},
				"a name with a space":     {actions("distribution pause"), false},
			} {
				require.ErrorIs(t, r.removalRoutes()[route](c.pairs, c.all), sdkerrors.ErrInvalidRequest, name)
			}
			require.Equal(t, before, r.export(t))
		})
	}
	// all names no action, so it never meets the rule.
	r := newRemovalFixture(t)
	require.NoError(t, r.f.Keeper.Grants.Set(r.f.Ctx, r.holder, "distribution.retired", ""))
	require.NoError(t, r.removalRoutes()["revoke"](nil, true))
	require.Empty(t, r.held(t, r.holder))
	require.False(t, strings.Contains(strings.Join(r.held(t, r.bystander), ","), "retired"))
}
