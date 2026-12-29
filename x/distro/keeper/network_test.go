package keeper_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// TestModulePrefixesBelowNetworkRange: every collection the module keeps,
// in its store and in its transient store, has a one-byte prefix below
// FirstNetworkPrefix, which is 100: prefixes 100 to 255 of the module's
// store are left to a network's own collections (Technical reference 2,
// Network implementation guide 8.1).
func TestModulePrefixesBelowNetworkRange(t *testing.T) {
	require.Equal(t, 100, types.FirstNetworkPrefix)
	f := keepertest.NewFixture(t)
	colls := f.Keeper.Schema.ListCollections()
	require.NotEmpty(t, colls)
	transient := keeper.TransientSchemaForTest(f.Keeper).ListCollections()
	require.Len(t, transient, 2)
	require.Equal(t, "distributions_to_close", transient[0].GetName())
	require.Equal(t, "free_claim_rewards", transient[1].GetName())

	for _, c := range append(colls, transient...) {
		p := c.GetPrefix()
		require.Len(t, p, 1, c.GetName())
		require.Less(t, p[0], byte(types.FirstNetworkPrefix), c.GetName())
	}
}

// A network's own actions (D-182, D-183) are checked when the keeper is
// built: NewKeeper panics with ErrInvalidTypeConfig naming the action.
func TestNetworkActionsRefused(t *testing.T) {
	cases := map[string][]types.NetworkAction{
		"one part":                     {{Name: "example"}},
		"an empty part":                {{Name: "example..release"}},
		"a trailing dot":               {{Name: "example.release."}},
		"an upper-case letter":         {{Name: "example.Release"}},
		"a space":                      {{Name: "example.re lease"}},
		"a colon":                      {{Name: "example:release"}},
		"the module's own action":      {{Name: types.ActionTrustedAdd}},
		"a module category, distro":    {{Name: "distribution.example"}},
		"a module category, claim":     {{Name: "claim.release"}},
		"a module category, trusted":   {{Name: "trusted.example.add"}},
		"a module category, challenge": {{Name: "challenge.example"}},
		"repeated":                     {{Name: "example.release"}, {Name: "example.release"}},
	}
	for name, as := range cases {
		f := keepertest.NewFixture(t)
		var got any
		func() {
			defer func() { got = recover() }()
			f.SetNetworkActions(as...)
		}()
		err, ok := got.(error)
		require.True(t, ok, "%s: NewKeeper must panic with an error, got %v", name, got)
		require.ErrorIs(t, err, types.ErrInvalidTypeConfig, name)
		require.Contains(t, err.Error(), as[len(as)-1].Name, name)
	}
}

// A network's own actions join the module's vocabulary: the Actions query
// lists them after the module's own, in the order the network's code lists
// them, the owner grants them like the module's own, module-wide with no
// scope, RequireAction checks them, and genesis exports and imports their
// grants. A grant of an action neither defines, or with a scope, is
// refused.
func TestNetworkActionsGrantedLikeTheModules(t *testing.T) {
	f, _, owner := setup(t)
	f.SetNetworkActions(
		types.NetworkAction{Name: "example.rewards.release"},
		types.NetworkAction{Name: "example.node_2.flag-1"},
	)
	ms := newMsgServer(f)
	q := keeper.NewQuerier(f.Keeper)
	a, err := q.Actions(f.Ctx, &types.QueryActionsRequest{})
	require.NoError(t, err)
	want := append(append([]string(nil), types.ValidActions...), "example.rewards.release", "example.node_2.flag-1")
	require.Equal(t, want, f.Keeper.TypeDefinitions().ActionList())
	var ids []string
	for _, act := range a.Actions {
		ids = append(ids, act.Id)
		require.Nil(t, act.ScopeType, "no action is scoped")
	}
	require.Equal(t, want, ids, "the module's own, then the network's in its order")

	grantee := sample.AccAddress()
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: []accesstypes.ActionScopes{
		{Action: "example.rewards.release"},
	}})
	require.NoError(t, err)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, "example.rewards.release"))
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, "example.node_2.flag-1"), types.ErrUnauthorized)
	held, err := q.GranteeGrants(f.Ctx, &types.QueryGranteeGrantsRequest{Grantee: grantee})
	require.NoError(t, err)
	require.Equal(t, []accesstypes.Grant{{Grantee: grantee, Action: "example.rewards.release"}}, held.Grants)

	// A network action with a scope, a type's id or not, is refused; an
	// undefined action is refused.
	for _, scope := range []string{"network", "nosuch"} {
		_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
			Grants: []accesstypes.ActionScopes{{Action: "example.node_2.flag-1", Scopes: []string{scope}}}})
		require.ErrorIs(t, err, accesstypes.ErrInvalidScope, scope)
	}
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, "example.node_2.flag-1"), types.ErrUnauthorized)
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: "example.node_2.flag-1"}}})
	require.NoError(t, err)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, "example.node_2.flag-1"))
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: "example.other"}}})
	require.Error(t, err)

	// Genesis carries the grants; validated with the network's definitions
	// they pass, and without them, or on a keeper without the actions, a
	// grant of a network action is refused.
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, gs.ValidateWithTypes(f.Keeper.TypeDefinitions()))
	require.Error(t, gs.Validate(), "without the network's definitions the action is unknown")
	g := keepertest.NewFixture(t)
	g.SetTypes(f.Types...)
	g.SetNetworkActions(f.NetworkActions...)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	require.NoError(t, g.Keeper.RequireAction(g.Ctx, grantee, "example.rewards.release"))
	h := keepertest.NewFixture(t)
	h.SetTypes(f.Types...)
	require.Error(t, h.Keeper.InitGenesis(h.Ctx, gs), "a keeper without the network's actions refuses their grants")
}

// The module's own action names pass the rule a network's must (D-183),
// and each starts with one of the module's categories.
func TestModuleActionNamesPassTheRule(t *testing.T) {
	for _, a := range types.ValidActions {
		require.NoError(t, types.ValidateActionName(a), a)
		first := a[:strings.IndexByte(a, '.')]
		require.Contains(t, types.ModuleActionCategories, first, a)
		require.NoError(t, accesstypes.ValidateAction(a), a)
	}
	// The access library accepts a network's names: several dots, digits,
	// '_' and '-'.
	require.NoError(t, accesstypes.ValidateAction("example.node_2.flag-1"))
}

// The start-up check logs each weighted license type the License Module
// does not have, once per start, and a failed read the same way; it never
// stops the node (Technical reference 5.3). With no license keeper it is
// skipped.
func TestStartupLogsMissingLicenseTypes(t *testing.T) {
	f := recorded(t)
	c := f.Config
	c.Voting.Groups.License.Weights = []types.LicenseWeight{
		{LicenseType: keepertest.TestLicenseType, Weight: math.LegacyOneDec()},
		{LicenseType: "missing", Weight: math.LegacyOneDec()},
	}
	f.SetConfig(c)
	f.Logs.Reset()
	require.NoError(t, restart(t, f))
	logs := f.Logs.String()
	require.Equal(t, 1, strings.Count(logs, "names a license type the License Module does not have"), logs)
	require.Contains(t, logs, `"license_type":"missing"`)
	require.NotContains(t, logs, `"license_type":"`+keepertest.TestLicenseType+`"`)

	f.License.Err = errors.New("store down")
	f.SetConfig(c)
	f.Logs.Reset()
	require.NoError(t, restart(t, f))
	require.Contains(t, f.Logs.String(), "could not read whether a license type")
	f.License.Err = nil

	f.DropLicense()
	f.Logs.Reset()
	require.NoError(t, restart(t, f))
	require.NotContains(t, f.Logs.String(), "license type")
}
