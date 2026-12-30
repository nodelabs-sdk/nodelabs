package keeper_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/log"

	"github.com/cosmos/cosmos-sdk/client"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/server/api"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// The Actions query over REST, through the gRPC gateway the node's REST
// server runs (server/api, with its JSON marshaler): every action in
// ascending order of id, scope_type "license_type" for issue and revoke and
// null for type.create, and no unscoped field.
func TestQueryActionsOverREST(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	srv := api.New(client.Context{}.WithInterfaceRegistry(codectypes.NewInterfaceRegistry()), log.NewNopLogger(), nil)
	require.NoError(t, types.RegisterQueryHandlerServer(context.Background(), srv.GRPCGatewayRouter, keeper.NewQuerier(f.Keeper)))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/nodelabs/license/actions", nil)
	srv.GRPCGatewayRouter.ServeHTTP(rec, req.WithContext(context.WithValue(req.Context(), sdk.SdkContextKey, f.Ctx)))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	require.Equal(t, map[string]any{"actions": []any{
		map[string]any{"id": "issue", "scope_type": "license_type"},
		map[string]any{"id": "revoke", "scope_type": "license_type"},
		map[string]any{"id": "type.create", "scope_type": nil},
	}}, body)
}
