package keeper

import (
	"context"
	"time"

	sdkmath "cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// TallyWeightsForTest returns voter's weights as a tally in this block reads
// them, every bonded validator read first: license weight, validator power
// and stake. A test compares a support's recorded weights with them.
func TallyWeightsForTest(ctx context.Context, k Keeper, voter string) (sdkmath.LegacyDec, int64, sdkmath.Int, error) {
	b := newBlockWeights(k)
	if _, err := b.eligibleTotals(ctx); err != nil {
		return sdkmath.LegacyDec{}, 0, sdkmath.Int{}, err
	}
	w, err := b.weights(ctx, voter)
	if err != nil {
		return sdkmath.LegacyDec{}, 0, sdkmath.Int{}, err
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

// RunStartupChecksForTest runs the start-up checks as InitGenesis
// (atGenesis true) or the first block after a process start (false) runs
// them.
func RunStartupChecksForTest(ctx context.Context, k Keeper, atGenesis bool) error {
	return k.runStartupChecks(ctx, atGenesis)
}

// ApplyMinRemainingForTest runs a ruling's or a close's challenge-period
// hold on d, as a test of the event it emits needs.
func ApplyMinRemainingForTest(ctx context.Context, k Keeper, d *types.Distribution, minRemaining time.Duration,
	cause, challengeID, signer string,
) error {
	return k.applyMinRemaining(ctx, d, minRemaining, cause, challengeID, signer)
}

// MarkStartupCheckedForTest marks the start-up checks as run in this
// process, as after a first block, so a test can reach a defensive check
// the start-up checks would otherwise stop the node before.
func MarkStartupCheckedForTest(k Keeper) { k.startup.checked = true }
