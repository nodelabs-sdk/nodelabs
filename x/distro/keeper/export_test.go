package keeper

import (
	"context"

	sdkmath "cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// UpholdHookForTest stands in for stage 5 part 3's staleness: while it is
// in place, an uphold calls hook and reports the distributions it returns
// as made stale. It returns a function that puts the hook back; pass it to
// t.Cleanup. Tests in this package do not run in parallel.
func UpholdHookForTest(hook func(c types.Challenge, d *types.Distribution) []string) (restore func()) {
	before := onChallengeUpheld
	onChallengeUpheld = func(_ context.Context, _ Keeper, c types.Challenge, d *types.Distribution) ([]string, error) {
		return hook(c, d), nil
	}
	return func() { onChallengeUpheld = before }
}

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
