package keeper

import (
	"context"

	sdkmath "cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// VotingByFullScanForTest pages through the VOTING distributions as
// VotingDistributions did before it skipped finalized dates: a filtered
// scan of every date of the type, or of every type. A test compares the two.
func VotingByFullScanForTest(ctx context.Context, q Querier, distributionType string, pageReq *query.PageRequest) ([]types.Distribution, *query.PageResponse, error) {
	return paginateDistributions(ctx, q, distributionType, types.StatusVoting, dayRange{}, pageReq,
		func(d types.Distribution) (types.Distribution, error) { return d, nil })
}

// TallyWeightsForTest returns voter's weights as a tally in this block reads
// them, every bonded validator read first: license weight, validator power
// and stake. A test compares a support's recorded weights with them.
func TallyWeightsForTest(ctx context.Context, k Keeper, voter string) (uint64, int64, sdkmath.Int, error) {
	p, err := k.GetParams(ctx)
	if err != nil {
		return 0, 0, sdkmath.Int{}, err
	}
	b := newBlockWeights(k, p)
	if _, err := b.eligibleTotals(ctx); err != nil {
		return 0, 0, sdkmath.Int{}, err
	}
	w, err := b.weights(ctx, voter)
	if err != nil {
		return 0, 0, sdkmath.Int{}, err
	}
	stake := sdkmath.ZeroInt()
	for _, d := range w.delegations {
		stake = stake.Add(d.tokens)
	}
	return w.license, w.power, stake, nil
}

// PruneVotesForTest runs the pruning step, votes then claim chunks, on the
// given type states.
func PruneVotesForTest(ctx context.Context, k Keeper, states []types.DistributionTypeState) error {
	return k.prune(ctx, states)
}

// CheckStoredRewardTypesForTest runs the start-up walk over the stored
// voted roots' reward types.
func CheckStoredRewardTypesForTest(ctx context.Context, k Keeper) error {
	return k.checkStoredRewardTypes(ctx)
}
