package keeper

import (
	"context"

	sdkmath "cosmossdk.io/math"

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

// TrustedOperators returns every account in the trusted operator group, in
// address order, in one answer (D-154). The list is short and kept by
// whoever holds trusted.operators.add and trusted.operators.remove, so it is
// not paged.
func (q Querier) TrustedOperators(ctx context.Context, req *types.QueryTrustedOperatorsRequest) (*types.QueryTrustedOperatorsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	members := []string{}
	err := q.Keeper.TrustedOperators.Walk(ctx, nil, func(m string) (bool, error) {
		members = append(members, m)
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	return &types.QueryTrustedOperatorsResponse{Operators: members}, nil
}

// Actions returns every action that can be granted, in one list: the
// module's own, in the order of the Technical reference (distribution,
// challenge, then trusted), then the network's, in the order its code lists
// them (D-182). No action takes a scope, so scope_type is unset (null) for
// each.
func (q Querier) Actions(_ context.Context, req *types.QueryActionsRequest) (*types.QueryActionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	names := q.defs.ActionList()
	actions := make([]types.Action, 0, len(names))
	for _, n := range names {
		actions = append(actions, types.Action{Id: n})
	}
	return &types.QueryActionsResponse{Actions: actions}, nil
}

// Grants returns every grant, in order of grantee and then action, a page
// at a time (page).
func (q Querier) Grants(ctx context.Context, req *types.QueryGrantsRequest) (*types.QueryGrantsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	pageReq, err := q.page(req.Pagination)
	if err != nil {
		return nil, err
	}
	g, page, err := accesskeeper.PaginateAll(ctx, q.Keeper.Grants, &pageReq)
	if err != nil {
		return nil, err
	}
	return &types.QueryGrantsResponse{Grants: g, Pagination: page}, nil
}

// GranteeGrants returns one address's grants, a page at a time (page). A
// malformed address fails with ErrInvalidAddress, checked before the page;
// a valid one with no grants has an empty list.
func (q Querier) GranteeGrants(ctx context.Context, req *types.QueryGranteeGrantsRequest) (*types.QueryGranteeGrantsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := types.ValidateAddress("grantee", req.Grantee); err != nil {
		return nil, err
	}
	pageReq, err := q.page(req.Pagination)
	if err != nil {
		return nil, err
	}
	g, page, err := accesskeeper.PaginateByGrantee(ctx, q.Keeper.Grants, req.Grantee, &pageReq)
	if err != nil {
		return nil, err
	}
	return &types.QueryGranteeGrantsResponse{Grants: g, Pagination: page}, nil
}

// Totals returns the module's running totals and the figures a paying
// claim checks them against at this block (D-164, D-166): mint_limit, the
// schedule's total from the earliest type's start date through yesterday,
// which minted_total may not pass; the reward coin's supply and
// supply_limit, the schedule's total from its own first day through
// yesterday (AllocationThroughDay, D-164), both always set; and
// supply.max_supply when it is set (D-189), unset (null) otherwise. A
// schedule the rules cannot give fails the query with ErrLimitUnavailable
// (D-150), as it fails a paying claim.
func (q Querier) Totals(ctx context.Context, _ *types.QueryTotalsRequest) (*types.QueryTotalsResponse, error) {
	t, err := q.GetModuleTotals(ctx)
	if err != nil {
		return nil, err
	}
	resp := &types.QueryTotalsResponse{
		MintedTotal:    t.MintedTotal,
		FinalizedTotal: t.FinalizedTotal,
		MintLimit:      sdkmath.ZeroInt(),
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
		resp.ThroughDate = types.DateFromDay(uint32(y))
	}
	if start, ok := q.defs.EarliestFirstDay(); ok {
		resp.StartDate = types.DateFromDay(start)
	}
	supplyLimit := sdkmath.ZeroInt()
	if throughY != nil {
		through, err := q.scheduleThrough(ctx, throughY)
		if err != nil {
			return nil, err
		}
		supplyLimit = through
	}
	fromStart, err := q.scheduledFromStart(ctx, y, throughY)
	if err != nil {
		return nil, err
	}
	resp.MintLimit = fromStart
	supply := q.bonds.Bank.GetSupply(ctx, q.config.RewardDenom).Amount
	if supply.IsNil() {
		supply = sdkmath.ZeroInt()
	}
	resp.Supply = &supply
	// The supply's limit is the schedule's total through yesterday, with
	// nothing added (D-164).
	resp.SupplyLimit = &supplyLimit
	return resp, nil
}
