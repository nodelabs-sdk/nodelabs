package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// AuditQueryProblems is the most problems the ModuleAudit and
// DistributionAudit queries list; each gives the count of all of them.
const AuditQueryProblems = 100

// listedProblems is the first AuditQueryProblems of problems, never nil.
func listedProblems(problems []types.AuditProblem) []types.AuditProblem {
	n := min(len(problems), AuditQueryProblems)
	return append(make([]types.AuditProblem, 0, n), problems[:n]...)
}

// ModuleAudit runs the module audit (Keeper.Audit, the same call an upgrade
// runs last) on the state at the query's height, which may be an earlier
// height the node still has, and returns that height, how many problems it
// found and the first AuditQueryProblems of them, sorted by code and then
// detail. Problems are not a failure: the query succeeds and lists them.
//
// It is off unless the node's operator turns it on
// (distro.queries.module-audit): while it is off it fails with
// ErrQueryDisabled before reading anything. It stops when the caller gives
// up or the node's query gas limit is reached, and then fails with no list
// (boundedQuery): an answer always covers everything.
func (q Querier) ModuleAudit(ctx context.Context, req *types.QueryModuleAuditRequest) (*types.QueryModuleAuditResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := requireOn(q.wiring.queries.ModuleAudit, "ModuleAudit", types.QueryOptionModuleAudit); err != nil {
		return nil, err
	}
	return boundedQuery(ctx, func(ctx context.Context) (*types.QueryModuleAuditResponse, error) {
		problems, err := q.Keeper.Audit(ctx)
		if err != nil {
			return nil, err
		}
		return &types.QueryModuleAuditResponse{
			Height:       sdk.UnwrapSDKContext(ctx).BlockHeight(),
			ProblemCount: uint64(len(problems)),
			Problems:     listedProblems(problems),
		}, nil
	})
}

// DistributionAudit runs the module audit's checks of one distribution
// (Keeper.AuditDistribution) on the state at the query's height, and returns
// that height, how many problems it found, the first AuditQueryProblems of
// them, sorted as ModuleAudit's, how many records of each kind are stored
// under the distribution's type and date, counted now, and its pruning
// record as stored (all three kinds null when it has none). It leaves out
// the checks that need more than one distribution.
//
// It is off unless the node's operator turns it on
// (distro.queries.distribution-audit): while it is off it fails with
// ErrQueryDisabled before reading anything. It fails with
// ErrDistributionNotFound when there is no distribution for the type and
// date, and stops as ModuleAudit does (boundedQuery).
func (q Querier) DistributionAudit(ctx context.Context, req *types.QueryDistributionAuditRequest) (*types.QueryDistributionAuditResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := requireOn(q.wiring.queries.DistributionAudit, "DistributionAudit", types.QueryOptionDistributionAudit); err != nil {
		return nil, err
	}
	return boundedQuery(ctx, func(ctx context.Context) (*types.QueryDistributionAuditResponse, error) {
		d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Date)
		if err != nil {
			return nil, err
		}
		key := collections.Join(req.DistributionType, day)
		problems, counts, err := q.Keeper.AuditDistribution(ctx, key, d)
		if err != nil {
			return nil, err
		}
		var pruning types.DistributionPruningProgress
		if p, err := q.Keeper.DistributionPruning.Get(ctx, key); err == nil {
			pruning = types.DistributionPruningProgress{Votes: p.Votes, VoteCounters: p.VoteCounters, ClaimChunks: p.ClaimChunks}
		} else if !errors.Is(err, collections.ErrNotFound) {
			return nil, err
		}
		return &types.QueryDistributionAuditResponse{
			Height:           sdk.UnwrapSDKContext(ctx).BlockHeight(),
			DistributionType: req.DistributionType,
			Date:             types.DateFromDay(day),
			ProblemCount:     uint64(len(problems)),
			Problems:         listedProblems(problems),
			RecordCounts:     counts,
			Pruning:          pruning,
		}, nil
	})
}
