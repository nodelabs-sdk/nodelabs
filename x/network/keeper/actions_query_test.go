package keeper_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"

	"cosmossdk.io/log"

	"github.com/cosmos/cosmos-sdk/client"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/server/api"
	sdk "github.com/cosmos/cosmos-sdk/types"
	gogoproto "github.com/cosmos/gogoproto/proto"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/network/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// The Actions query over REST, through the gRPC gateway the node's REST
// server runs (server/api, with its JSON marshaler): both actions in
// ascending order of id, each with a null scope_type.
func TestQueryActionsOverREST(t *testing.T) {
	f, _ := setupAccess(t)
	srv := api.New(client.Context{}.WithInterfaceRegistry(codectypes.NewInterfaceRegistry()), log.NewNopLogger(), nil)
	require.NoError(t, types.RegisterQueryHandlerServer(context.Background(), srv.GRPCGatewayRouter, keeper.NewQuerier(f.Keeper)))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/nodelabs/network/actions", nil)
	srv.GRPCGatewayRouter.ServeHTTP(rec, req.WithContext(context.WithValue(req.Context(), sdk.SdkContextKey, f.Ctx)))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	require.Equal(t, map[string]any{"actions": []any{
		map[string]any{"id": "nodetype.create", "scope_type": nil},
		map[string]any{"id": "wallet.create", "scope_type": nil},
	}}, body)
}

// The null scope_type the query gives each action is what the grant path
// accepts: the empty scope, and never a named one.
func TestQueryActionsScopeTypeIsWhatGrantsAccept(t *testing.T) {
	f, ms := setupAccess(t)
	res, err := keeper.NewQuerier(f.Keeper).Actions(f.Ctx, &types.QueryActionsRequest{})
	require.NoError(t, err)
	require.Len(t, res.Actions, len(types.ValidActions))
	grant := func(action string, scopes ...string) error {
		_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{
			Owner:   f.Owner,
			Grantee: sample.AccAddress(),
			Grants:  []accesstypes.ActionScopes{{Action: action, Scopes: scopes}},
		})
		return err
	}
	for _, a := range res.Actions {
		require.Nil(t, a.ScopeType, a.Id)
		require.NoError(t, grant(a.Id), "%s with the empty scope", a.Id)
		require.ErrorIs(t, grant(a.Id, f.NodeType), accesstypes.ErrInvalidScope, "%s with a scope", a.Id)
	}
}

// The response's wire form: actions is field 2, the old field 1 is
// reserved, and an Action is id 1, scope_type 2.
func TestQueryActionsFieldNumbers(t *testing.T) {
	d, err := gogoproto.HybridResolver.FindDescriptorByName("network.v1.QueryActionsResponse")
	require.NoError(t, err)
	msg := d.(protoreflect.MessageDescriptor)
	require.Equal(t, 1, msg.Fields().Len(), "actions is the only field")
	require.EqualValues(t, 2, msg.Fields().ByName("actions").Number())
	require.True(t, msg.ReservedRanges().Has(1), "field 1 is reserved")

	d, err = gogoproto.HybridResolver.FindDescriptorByName("network.v1.Action")
	require.NoError(t, err)
	act := d.(protoreflect.MessageDescriptor)
	require.EqualValues(t, 1, act.Fields().ByName("id").Number())
	require.EqualValues(t, 2, act.Fields().ByName("scope_type").Number())
	require.Equal(t, protoreflect.FullName("google.protobuf.StringValue"), act.Fields().ByName("scope_type").Message().FullName())

	// The encoded form carries the list under tag 2.
	bz, err := (&types.QueryActionsResponse{Actions: []types.Action{{Id: "wallet.create"}}}).Marshal()
	require.NoError(t, err)
	require.Equal(t, byte(2<<3|2), bz[0])
}
