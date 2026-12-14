package keeper

import (
	"context"

	sdkmath "cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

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
