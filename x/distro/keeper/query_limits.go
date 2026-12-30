package keeper

import (
	"context"
	"errors"

	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/status"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// What a node's operator limits (Technical reference 9): the largest page of
// a paged query, and whether the node answers the queries that can read a
// lot. Both come from the node's query options (SetQueryOptions), which only
// the query service reads.

// page is the one page check every paged query of the module makes first,
// before it reads anything, the grant queries included: a limit above the
// node's max-page-size fails with ErrPageTooLarge, which gives the maximum;
// the answer is never cut short instead. A request with no limit gets
// types.DefaultPageSize entries. Unlike the SDK's own paging, no limit does
// not turn count_total on: a list is counted only when the request sets
// count_total. An empty key is no key, and offset with a key is
// ErrInvalidRequest, as in the SDK's paging.
//
// The page it returns is what the query pages with: the SDK's
// query.CollectionPaginate, given a limit, keeps count_total as the request
// set it.
func (q Querier) page(req *query.PageRequest) (query.PageRequest, error) {
	page := query.PageRequest{}
	if req != nil {
		page = *req
	}
	if limit := q.wiring.queries.MaxPageSize; page.Limit > limit {
		return page, types.ErrPageTooLarge.Wrapf("pagination.limit is %d, but this node returns at most %d entries a page: ask for %d or fewer",
			page.Limit, limit, limit)
	}
	if len(page.Key) == 0 {
		page.Key = nil
	}
	if page.Limit == 0 {
		page.Limit = types.DefaultPageSize
	}
	if page.Offset > 0 && page.Key != nil {
		return page, sdkerrors.ErrInvalidRequest.Wrap("either offset or key is expected, got both")
	}
	return page, nil
}

// requireOn fails with ErrQueryDisabled, naming the option that turns the
// query on, unless the node's operator has turned it on. Each query that
// can read a lot calls it first, before it reads anything.
func requireOn(on bool, name, option string) error {
	if on {
		return nil
	}
	return types.ErrQueryDisabled.Wrapf("this node does not answer %s: its operator turns it on with %s = true in the node's app.toml", name, option)
}

// boundedQuery runs a query that can read a lot (ModuleAudit,
// DistributionAudit, TallyPreview, ChallengeSupport, VoteSummary) so that it stops, and fails, when its caller
// gives up or the node's query gas limit is reached. It never returns what
// it had found so far as if it had finished.
//
// Both are checked at every store read, through the query's gas meter: every
// read the query makes, in this module or in a keeper it calls, goes through
// the gas-metered store of the sdk.Context and consumes gas on it.
//
//   - The query gas limit is the SDK's: baseapp gives every query context a
//     gas meter with the node's query-gas-limit from app.toml (unlimited by
//     default), and that meter panics with ErrorOutOfGas once a read passes
//     it. boundedQuery turns the panic into ErrOutOfGas, the error the SDK's
//     gRPC server gives for it.
//   - The caller's context is ctx: over gRPC, and over REST through the gRPC
//     gateway, it is the request's context, done when the caller disconnects
//     or its deadline passes. The run gets a context whose gas meter checks
//     ctx before each read, and stops the run with ctx's error as a gRPC
//     status (Canceled or DeadlineExceeded).
//
// The run's own reads are counted against the query's meter as before:
// nothing is charged twice, and nothing is written.
func boundedQuery[T any](ctx context.Context, run func(ctx context.Context) (*T, error)) (resp *T, err error) {
	if err := ctx.Err(); err != nil {
		return nil, stoppedError(err)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	meter := sdkCtx.GasMeter()
	inner := context.WithValue(ctx, sdk.SdkContextKey, sdkCtx.WithGasMeter(stoppingGasMeter{GasMeter: meter, caller: ctx}))
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		switch p := r.(type) {
		case queryStopped:
			resp, err = nil, stoppedError(p.err)
		case storetypes.ErrorOutOfGas:
			resp, err = nil, sdkerrors.ErrOutOfGas.Wrapf("query gas limit %d reached, out of gas in location: %s", meter.Limit(), p.Descriptor)
		default:
			panic(r)
		}
	}()
	resp, err = run(inner)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, stoppedError(err)
	}
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// queryStopped is what a stoppingGasMeter panics with once its caller's
// context is done.
type queryStopped struct{ err error }

// stoppingGasMeter is a query's gas meter that first checks whether the
// caller has given up: each read consumes gas, so each read checks.
type stoppingGasMeter struct {
	storetypes.GasMeter
	caller context.Context
}

func (m stoppingGasMeter) ConsumeGas(amount storetypes.Gas, descriptor string) {
	if err := m.caller.Err(); err != nil {
		panic(queryStopped{err})
	}
	m.GasMeter.ConsumeGas(amount, descriptor)
}

// stoppedError is a context's error as the gRPC status a caller expects:
// Canceled or DeadlineExceeded.
func stoppedError(err error) error {
	return status.FromContextError(err).Err()
}
