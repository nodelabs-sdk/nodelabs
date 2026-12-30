package keeper

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// AuditQueryProblems is the most problems the Audit query lists; it gives
// the count of all of them.
const AuditQueryProblems = 100

// Audit runs the module's audit (Keeper.Audit, the same call an upgrade
// runs last) on the state at the query's height, which may be an earlier
// height the node still has, and returns that height, how many problems it
// found and the first AuditQueryProblems of them, sorted by code and then
// detail. Problems are not a failure: the query succeeds and lists them.
//
// It is off unless the node's operator turns it on (distro.queries.audit):
// while it is off it fails with ErrQueryDisabled before reading anything.
// It stops when the caller gives up or the node's query gas limit is
// reached, and then fails with no list (boundedQuery): an answer always
// covers everything.
func (q Querier) Audit(ctx context.Context, req *types.QueryAuditRequest) (*types.QueryAuditResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := requireOn(q.wiring.queries.Audit, "Audit", types.QueryOptionAudit); err != nil {
		return nil, err
	}
	return boundedQuery(ctx, func(ctx context.Context) (*types.QueryAuditResponse, error) {
		problems, err := q.Keeper.Audit(ctx)
		if err != nil {
			return nil, err
		}
		listed := make([]types.AuditProblem, 0, min(len(problems), AuditQueryProblems))
		listed = append(listed, problems[:min(len(problems), AuditQueryProblems)]...)
		return &types.QueryAuditResponse{
			Height:       sdk.UnwrapSDKContext(ctx).BlockHeight(),
			ProblemCount: uint64(len(problems)),
			Problems:     listed,
		}, nil
	})
}
