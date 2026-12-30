package keeper

import (
	"context"
	"time"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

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

// PruneForTest runs the pruning step, votes then claim chunks, on the
// given type states.
func PruneForTest(ctx context.Context, k Keeper, states []types.DistributionType) error {
	return k.prune(ctx, states)
}

// RunStartupChecksForTest runs the start-up checks as InitGenesis
// (atGenesis true) or the first block after a process start (false) runs
// them.
func RunStartupChecksForTest(ctx context.Context, k Keeper, atGenesis bool) error {
	return k.runStartupChecks(ctx, atGenesis)
}

// ExtendChallengePeriodForTest moves d's challenge period end to least, as
// a ruling does, and emits challenge_period_extended when it moved, as a
// test of the event needs.
func ExtendChallengePeriodForTest(ctx context.Context, k Keeper, d *types.Distribution, least time.Time,
	cause, challengeID, signer string,
) error {
	moved, err := k.extendChallengePeriod(ctx, d, least)
	if err != nil || !moved {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(challengePeriodExtendedEvent(*d, cause, challengeID, signer))
	return nil
}

// MarkStartupCheckedForTest marks the start-up checks as run in this
// process, as after a first block, so a test can reach a defensive check
// the start-up checks would otherwise stop the node before.
func MarkStartupCheckedForTest(k Keeper) { k.startup.checked = true }

// TransientSchemaForTest returns the transient store's schema.
func TransientSchemaForTest(k Keeper) collections.Schema { return k.transientSchema }

// FreeClaimRewardForTest reports whether a reward is in FreeClaimRewards,
// the rewards zero-fee self-claims have admitted in the current block.
func FreeClaimRewardForTest(ctx context.Context, k Keeper, typ string, day uint32, index uint64) (bool, error) {
	return k.freeClaimRewards.Has(ctx, collections.Join3(typ, day, index))
}

// ChallengeWindowEndForTest is challengeWindowEnd.
func ChallengeWindowEndForTest(p types.Params, day uint32, now time.Time) time.Time {
	return challengeWindowEnd(p, day, now)
}

// MetricsOnForTest is metricsOn: whether the module records metrics in ctx.
func MetricsOnForTest(ctx context.Context) bool { return metricsOn(ctx) }

// WithVoterGroupsForTest returns k with its voter groups replaced, without
// the check NewKeeper makes, so a test can reach the tally's guard against
// settings that break the voter-group rule, which a keeper built by
// NewKeeper never has.
func WithVoterGroupsForTest(k Keeper, g types.VoterGroups) Keeper {
	k.config.Voting.Groups = g
	return k
}

// DistributionsToCloseForTest lists the distributions in the transient
// DistributionsToClose, in key order.
func DistributionsToCloseForTest(ctx context.Context, k Keeper) ([]collections.Pair[string, uint32], error) {
	var out []collections.Pair[string, uint32]
	err := k.distributionsToClose.Walk(ctx, nil, func(key collections.Pair[string, uint32]) (bool, error) {
		out = append(out, key)
		return false, nil
	})
	return out, err
}

// AddToCloseForTest adds a distribution to DistributionsToClose, as a claim
// paying its last reward does.
func AddToCloseForTest(ctx context.Context, k Keeper, typ string, day uint32) error {
	return k.distributionsToClose.Set(ctx, collections.Join(typ, day))
}

// ClosingReasonsForTest runs the six closing checks on a distribution and
// returns the reasons it cannot close, as closing_blocked gives them, and
// the checks that failed, as the metric counts them.
func ClosingReasonsForTest(ctx context.Context, k Keeper, typ string, day uint32) (reasons, checks []string, err error) {
	c, err := k.closingChecks(ctx, collections.Join(typ, day))
	for _, f := range c.failed {
		checks = append(checks, f.metric)
	}
	return c.failed.reasons(), checks, err
}

// TallyOutcomeForTest is the result MetricTallyRun records for a tally that
// approved a root or not, with the given blocked reasons.
func TallyOutcomeForTest(approved bool, reasons []string) string {
	return tallyOutcome(tallyResult{tally: types.Tally{Approved: approved, BlockedReasons: reasons}})
}
