package keeper

import (
	"context"

	"cosmossdk.io/collections"

	"github.com/cosmos/cosmos-sdk/types/query"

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

// Config returns the network's coded config, as the app passed it in.
func (q Querier) Config(_ context.Context, req *types.QueryConfigRequest) (*types.QueryConfigResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	return &types.QueryConfigResponse{Config: q.config}, nil
}

// TrustedMembers returns the trusted voter group's members, in address
// order. Their count is the page response's total, counted in the same walk
// as the page: by default, or on request (count_total) for a first page with
// a limit.
func (q Querier) TrustedMembers(ctx context.Context, req *types.QueryTrustedMembersRequest) (*types.QueryTrustedMembersResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	members, page, err := query.CollectionPaginate(ctx, q.Keeper.TrustedMembers, req.Pagination,
		func(m string, _ collections.NoValue) (string, error) { return m, nil })
	if err != nil {
		return nil, err
	}
	return &types.QueryTrustedMembersResponse{Members: members, Pagination: page}, nil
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
