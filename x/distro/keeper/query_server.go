package keeper

import (
	"context"
	"errors"
	"math/big"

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

// Totals returns the module's minted and finalized totals and the limits a
// claim checks them against at this block (D-164, D-166): the schedule's
// emission from the earliest type's start date through yesterday and, when
// supply.check is on, the reward coin's supply and supply.base plus the
// schedule's total through yesterday; and supply.max_supply when it is set
// (D-189). A schedule the rules cannot answer is reported in
// schedule_error, with its amounts unset, not as an error.
// supply_limit is worked out in big.Int and left unset when it does not fit
// in 256 bits, so no configuration or answer can make the query panic.
func (q Querier) Totals(ctx context.Context, _ *types.QueryTotalsRequest) (*types.QueryTotalsResponse, error) {
	t, err := q.GetModuleTotals(ctx)
	if err != nil {
		return nil, err
	}
	resp := &types.QueryTotalsResponse{
		MintedTotal:    t.MintedTotal,
		FinalizedTotal: t.FinalizedTotal,
		SupplyCheck:    q.config.Supply.Check,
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
	y := lastEndedDay(ctx)
	if y > int64(^uint32(0)) {
		y = int64(^uint32(0))
	}
	if y >= 0 {
		resp.ThroughDay = types.DateFromDay(uint32(y))
	}
	start, hasStart := q.defs.EarliestStartDay()
	if hasStart {
		resp.StartDay = types.DateFromDay(start)
	}
	unreadable := func(err error) bool {
		if errors.Is(err, types.ErrLimitUnavailable) {
			resp.ScheduleError = err.Error()
			return true
		}
		return false
	}
	scheduled := sdkmath.ZeroInt()
	if hasStart && y >= int64(start) {
		s, err := q.scheduleSince(ctx, start, uint32(y))
		if err != nil {
			if unreadable(err) {
				return resp, nil
			}
			return nil, err
		}
		scheduled = s
	}
	resp.ScheduledEmission = &scheduled
	if !resp.SupplyCheck {
		return resp, nil
	}
	supply := q.bonds.Bank.GetSupply(ctx, q.config.RewardDenom).Amount
	if supply.IsNil() {
		supply = sdkmath.ZeroInt()
	}
	resp.Supply = &supply
	through := sdkmath.ZeroInt()
	if y >= 0 {
		s, err := q.readSchedule(ctx, uint32(y), true)
		if err != nil {
			if unreadable(err) {
				resp.ScheduledEmission = nil
				return resp, nil
			}
			return nil, err
		}
		through = s
	}
	sum := new(big.Int).Set(through.BigInt())
	if !q.config.Supply.Base.IsNil() {
		sum.Add(sum, q.config.Supply.Base.BigInt())
	}
	if sum.BitLen() <= sdkmath.MaxBitLen {
		limit := sdkmath.NewIntFromBigInt(sum)
		resp.SupplyLimit = &limit
	}
	return resp, nil
}
