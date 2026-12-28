package keeper

import (
	"context"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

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

// TrustedOperators returns the trusted voter group's members, in address
// order. Their count is the page response's total, counted in the same walk
// as the page: by default, or on request (count_total) for a first page with
// a limit.
func (q Querier) TrustedOperators(ctx context.Context, req *types.QueryTrustedOperatorsRequest) (*types.QueryTrustedOperatorsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	members, page, err := query.CollectionPaginate(ctx, q.Keeper.TrustedOperators, req.Pagination,
		func(m string, _ collections.NoValue) (string, error) { return m, nil })
	if err != nil {
		return nil, err
	}
	return &types.QueryTrustedOperatorsResponse{Operators: members, Pagination: page}, nil
}

// Actions returns the compiled-in vocabulary. Every action is module-wide,
// so each is in unscoped too.
func (q Querier) Actions(_ context.Context, _ *types.QueryActionsRequest) (*types.QueryActionsResponse, error) {
	actions := q.Keeper.Grants.Spec().SortedActions()
	return &types.QueryActionsResponse{Actions: actions, Unscoped: append([]string(nil), actions...)}, nil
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
	ok, err := q.Keeper.Grants.HasGrant(ctx, req.Grantee, req.Action, req.Scope)
	if err != nil {
		return nil, err
	}
	return &types.QueryCanResponse{Can: ok}, nil
}

// Totals returns the module's running totals and the figures a paying
// claim checks them against at this block (D-164, D-166): the schedule's
// total through yesterday (AllocationThroughDay) and its part from the
// earliest type's start date, which minted_total may not pass; the reward
// coin's supply and its limit, the schedule's total through yesterday
// (D-164), both always set; and supply.max_supply when it is set (D-189). A
// schedule the rules cannot give fails the query with ErrLimitUnavailable
// (D-150), as it fails a paying claim.
func (q Querier) Totals(ctx context.Context, _ *types.QueryTotalsRequest) (*types.QueryTotalsResponse, error) {
	t, err := q.GetModuleTotals(ctx)
	if err != nil {
		return nil, err
	}
	resp := &types.QueryTotalsResponse{
		MintedTotal:            t.MintedTotal,
		FinalizedTotal:         t.FinalizedTotal,
		AllocationThroughDay:   sdkmath.ZeroInt(),
		AllocationFromStartDay: sdkmath.ZeroInt(),
	}
	if resp.MintedTotal.IsNil() {
		resp.MintedTotal = sdkmath.ZeroInt()
	}
	if resp.FinalizedTotal.IsNil() {
		resp.FinalizedTotal = sdkmath.ZeroInt()
	}
	if m := q.config.Supply.MaxSupply; !m.IsNil() && m.IsPositive() {
		resp.MaxSupply = &m
	}
	// The schedule's total through yesterday, asked of the rules once for
	// every amount that uses it.
	y, throughY := scheduleWindow(ctx)
	if y >= 0 {
		resp.ThroughDay = types.DateFromDay(uint32(y))
	}
	if start, ok := q.defs.EarliestFirstDay(); ok {
		resp.StartDay = types.DateFromDay(start)
	}
	if throughY != nil {
		through, err := q.scheduleThrough(ctx, throughY)
		if err != nil {
			return nil, err
		}
		resp.AllocationThroughDay = through
	}
	fromStart, err := q.scheduledFromStart(ctx, y, throughY)
	if err != nil {
		return nil, err
	}
	resp.AllocationFromStartDay = fromStart
	supply := q.bonds.Bank.GetSupply(ctx, q.config.RewardDenom).Amount
	if supply.IsNil() {
		supply = sdkmath.ZeroInt()
	}
	resp.Supply = &supply
	// The supply's limit is the schedule's total through yesterday, with
	// nothing added (D-164).
	limit := resp.AllocationThroughDay
	resp.SupplyLimit = &limit
	return resp, nil
}
