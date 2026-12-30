package keeper_test

import (
	"testing"

	gogoproto "github.com/cosmos/gogoproto/proto"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

func TestQueryParams(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	q := keeper.NewQuerier(f.Keeper)

	res, err := q.Params(f.Ctx, &types.QueryParamsRequest{})
	require.NoError(t, err)
	require.Equal(t, f.Owner, res.Params.Owner)
}

// An owner that was never set reads back empty rather than erroring: "no owner
// configured yet" is a legitimate chain state, not a failure.
func TestQueryParamsWithNoOwnerSet(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	require.NoError(t, f.Keeper.Params.Set(f.Ctx, types.Params{}))
	q := keeper.NewQuerier(f.Keeper)

	res, err := q.Params(f.Ctx, &types.QueryParamsRequest{})
	require.NoError(t, err)
	require.Empty(t, res.Params.Owner)
}

// Every action, in ascending order of id, with scope_type license_type for
// the actions granted per license type and unset for type.create.
func TestQueryActions(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	q := keeper.NewQuerier(f.Keeper)

	res, err := q.Actions(f.Ctx, &types.QueryActionsRequest{})
	require.NoError(t, err)
	licenseType := "license_type"
	require.Equal(t, []types.Action{
		{Id: "issue", ScopeType: &licenseType},
		{Id: "revoke", ScopeType: &licenseType},
		{Id: "type.create"},
	}, res.Actions)
}

// The scope_type the query gives each action is what the grant path accepts:
// an action with license_type takes an existing license type id and refuses
// the empty scope; an action with none takes only the empty scope.
func TestQueryActionsScopeTypeIsWhatGrantsAccept(t *testing.T) {
	f, ms, ctx, owner := setupWithOwner(t)
	seedType(t, f, "node.license")

	res, err := keeper.NewQuerier(f.Keeper).Actions(ctx, &types.QueryActionsRequest{})
	require.NoError(t, err)
	require.Len(t, res.Actions, len(types.ValidActions))
	grant := func(action string, scopes ...string) error {
		_, err := ms.GrantAccess(ctx, &types.MsgGrantAccess{
			Owner:   owner,
			Grantee: sample.AccAddress(),
			Grants:  []accesstypes.ActionScopes{{Action: action, Scopes: scopes}},
		})
		return err
	}
	for _, a := range res.Actions {
		if a.ScopeType != nil {
			require.Equal(t, types.ScopeTypeLicenseType, *a.ScopeType, a.Id)
			require.NoError(t, grant(a.Id, "node.license"), "%s with a license type", a.Id)
			require.ErrorIs(t, grant(a.Id), accesstypes.ErrInvalidScope, "%s with the empty scope", a.Id)
			continue
		}
		require.NoError(t, grant(a.Id), "%s with the empty scope", a.Id)
		require.ErrorIs(t, grant(a.Id, "node.license"), accesstypes.ErrInvalidScope, "%s with a license type", a.Id)
	}
}

// The response's wire form: actions is field 3, the old fields 1 and 2 and
// the name unscoped are reserved, and an Action is id 1, scope_type 2.
func TestQueryActionsFieldNumbers(t *testing.T) {
	d, err := gogoproto.HybridResolver.FindDescriptorByName("license.v1.QueryActionsResponse")
	require.NoError(t, err)
	msg := d.(protoreflect.MessageDescriptor)
	require.Equal(t, 1, msg.Fields().Len(), "actions is the only field")
	require.Nil(t, msg.Fields().ByName("unscoped"), "unscoped is removed")
	require.EqualValues(t, 3, msg.Fields().ByName("actions").Number())
	for _, n := range []protoreflect.FieldNumber{1, 2} {
		require.True(t, msg.ReservedRanges().Has(n), "field %d is reserved", n)
	}
	require.True(t, msg.ReservedNames().Has("unscoped"), "the name unscoped is reserved")

	d, err = gogoproto.HybridResolver.FindDescriptorByName("license.v1.Action")
	require.NoError(t, err)
	act := d.(protoreflect.MessageDescriptor)
	require.EqualValues(t, 1, act.Fields().ByName("id").Number())
	require.EqualValues(t, 2, act.Fields().ByName("scope_type").Number())
	require.Equal(t, protoreflect.FullName("google.protobuf.StringValue"), act.Fields().ByName("scope_type").Message().FullName())

	// The encoded form carries the list under tag 3.
	bz, err := (&types.QueryActionsResponse{Actions: []types.Action{{Id: "issue"}}}).Marshal()
	require.NoError(t, err)
	require.Equal(t, byte(3<<3|2), bz[0])
}

// seedGrants sets up two license types and a spread of grants across two
// grantees, returning both addresses.
func seedGrants(t testing.TB, f *keepertest.LicenseFixture) (string, string) {
	t.Helper()
	seedType(t, f, "node.license")
	seedType(t, f, "validator.license")

	a, b := sample.AccAddress(), sample.AccAddress()
	f.Grant(t, a, types.ActionIssue, "node.license")
	f.Grant(t, a, types.ActionIssue, "validator.license")
	f.Grant(t, a, types.ActionCreateType, "")
	f.Grant(t, b, types.ActionRevoke, "node.license")
	return a, b
}

func TestQueryGrants(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	a, b := seedGrants(t, f)
	q := keeper.NewQuerier(f.Keeper)

	res, err := q.Grants(f.Ctx, &types.QueryGrantsRequest{})
	require.NoError(t, err)
	require.Subset(t, res.Grants, []accesstypes.Grant{
		{Grantee: a, Action: types.ActionIssue, Scope: "node.license"},
		{Grantee: a, Action: types.ActionIssue, Scope: "validator.license"},
		{Grantee: a, Action: types.ActionCreateType},
		{Grantee: b, Action: types.ActionRevoke, Scope: "node.license"},
	})
}

func TestQueryGrantsByGrantee(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	a, b := seedGrants(t, f)
	q := keeper.NewQuerier(f.Keeper)

	res, err := q.GrantsByGrantee(f.Ctx, &types.QueryGrantsByGranteeRequest{Grantee: b})
	require.NoError(t, err)
	require.Equal(t, []accesstypes.Grant{
		{Grantee: b, Action: types.ActionRevoke, Scope: "node.license"},
	}, res.Grants)

	res, err = q.GrantsByGrantee(f.Ctx, &types.QueryGrantsByGranteeRequest{Grantee: a})
	require.NoError(t, err)
	require.Len(t, res.Grants, 3)
}

func TestQueryGrantsByScope(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	a, b := seedGrants(t, f)
	q := keeper.NewQuerier(f.Keeper)

	res, err := q.GrantsByScope(f.Ctx, &types.QueryGrantsByScopeRequest{Scope: "node.license"})
	require.NoError(t, err)
	require.ElementsMatch(t, []accesstypes.Grant{
		{Grantee: a, Action: types.ActionIssue, Scope: "node.license"},
		{Grantee: b, Action: types.ActionRevoke, Scope: "node.license"},
	}, res.Grants)

	res, err = q.GrantsByScope(f.Ctx, &types.QueryGrantsByScopeRequest{
		Scope:  "node.license",
		Action: types.ActionIssue,
	})
	require.NoError(t, err)
	require.Equal(t, []accesstypes.Grant{
		{Grantee: a, Action: types.ActionIssue, Scope: "node.license"},
	}, res.Grants)
}

func TestQueryCan(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	a, _ := seedGrants(t, f)
	q := keeper.NewQuerier(f.Keeper)

	for _, tc := range []struct {
		action, scope string
		want          bool
	}{
		{types.ActionIssue, "node.license", true},
		{types.ActionRevoke, "node.license", false},
		{types.ActionCreateType, "", true},
		// A module-wide grant is filed under the empty scope only, so looking
		// it up under a real license type must miss.
		{types.ActionCreateType, "node.license", false},
	} {
		res, err := q.Can(f.Ctx, &types.QueryCanRequest{Grantee: a, Action: tc.action, Scope: tc.scope})
		require.NoError(t, err)
		require.Equal(t, tc.want, res.Can, "%s/%s", tc.action, tc.scope)
	}
}
