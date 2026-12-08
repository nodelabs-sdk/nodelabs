package keeper

import (
	"context"

	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// HoldFinalizationForTest stands in for stage 5 part 2's challenges: while
// it is in place, a date for which hold returns true is held back as an
// OPEN or UNDER_REVIEW challenge will hold it. It returns a function that
// puts the hook back; pass it to t.Cleanup. Tests in this package do not
// run in parallel.
func HoldFinalizationForTest(hold func(types.Distribution) bool) (restore func()) {
	before := challengesHoldFinalization
	challengesHoldFinalization = func(_ context.Context, _ Keeper, d types.Distribution) (bool, error) {
		return hold(d), nil
	}
	return func() { challengesHoldFinalization = before }
}

// VotingByFullScanForTest pages through the VOTING distributions as
// VotingDistributions did before it skipped finalized dates: a filtered
// scan of every date of the type, or of every type. A test compares the two.
func VotingByFullScanForTest(ctx context.Context, q Querier, distributionType string, pageReq *query.PageRequest) ([]types.Distribution, *query.PageResponse, error) {
	return paginateDistributions(ctx, q, distributionType, types.StatusVoting, dayRange{}, pageReq,
		func(d types.Distribution) (types.Distribution, error) { return d, nil })
}
