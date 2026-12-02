package keeper

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	accesskeeper "github.com/nodelabs-sdk/nodelabs/access/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

var _ types.QueryServer = Querier{}

// errEmptyRequest answers a nil request. gRPC never delivers one, but code in
// the same process can call a handler directly.
var errEmptyRequest = status.Error(codes.InvalidArgument, "empty request")

// Querier serves the Query service.
type Querier struct{ Keeper }

// NewQuerier returns the Query server.
func NewQuerier(k Keeper) Querier { return Querier{Keeper: k} }

// Params returns the params; an unset owner comes back empty.
func (q Querier) Params(ctx context.Context, _ *types.QueryParamsRequest) (*types.QueryParamsResponse, error) {
	p, err := q.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	return &types.QueryParamsResponse{Params: p}, nil
}

// Actions returns the compiled-in vocabulary.
func (q Querier) Actions(_ context.Context, _ *types.QueryActionsRequest) (*types.QueryActionsResponse, error) {
	spec := q.Keeper.Grants.Spec()
	return &types.QueryActionsResponse{Actions: spec.SortedActions(), Unscoped: spec.SortedUnscoped()}, nil
}

// Grants returns every grant.
func (q Querier) Grants(ctx context.Context, req *types.QueryGrantsRequest) (*types.QueryGrantsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	g, page, err := accesskeeper.PaginateAll(ctx, q.Keeper.Grants, req.Pagination)
	if err != nil {
		return nil, err
	}
	return &types.QueryGrantsResponse{Grants: g, Pagination: page}, nil
}

// GrantsByGrantee returns one address's grants.
func (q Querier) GrantsByGrantee(ctx context.Context, req *types.QueryGrantsByGranteeRequest) (*types.QueryGrantsByGranteeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	g, page, err := accesskeeper.PaginateByGrantee(ctx, q.Keeper.Grants, req.Grantee, req.Pagination)
	if err != nil {
		return nil, err
	}
	return &types.QueryGrantsByGranteeResponse{Grants: g, Pagination: page}, nil
}

// GrantsByScope returns the grants for one distribution type.
func (q Querier) GrantsByScope(ctx context.Context, req *types.QueryGrantsByScopeRequest) (*types.QueryGrantsByScopeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	g, page, err := accesskeeper.PaginateByScope(ctx, q.Keeper.Grants, req.Scope, req.Action, req.Pagination)
	if err != nil {
		return nil, err
	}
	return &types.QueryGrantsByScopeResponse{Grants: g, Pagination: page}, nil
}

// Can reports whether a grant is held.
func (q Querier) Can(ctx context.Context, req *types.QueryCanRequest) (*types.QueryCanResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	ok, err := q.HasAction(ctx, req.Grantee, req.Action, req.Scope)
	if err != nil {
		return nil, err
	}
	return &types.QueryCanResponse{Can: ok}, nil
}

// EmissionSettings returns the emission settings.
func (q Querier) EmissionSettings(ctx context.Context, _ *types.QueryEmissionSettingsRequest) (*types.QueryEmissionSettingsResponse, error) {
	e, err := q.GetEmissionSettings(ctx)
	if err != nil {
		return nil, err
	}
	return &types.QueryEmissionSettingsResponse{EmissionSettings: e}, nil
}
