package keeper

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// BeginBlock is the module's start-of-block step. It runs in any position
// among the app's BeginBlockers and needs nothing from an upgrade handler
// (D-8): a snapshot is only the previous block's height and time, which
// LastBlock holds, so in an upgrade block the migrations that ran before it
// change nothing it records. The steps, in the Technical reference's order:
//
//  0. At the first block after the process starts, run the start-up checks
//     (runStartupChecks). In every block, create the state record of any
//     type new in code (addTypeStates).
//  1. If midnight has passed since LastBlock, record snapshots and create
//     distributions (D-5).
//  2. For each distribution type, walk its dates (D-125).
//  3. Prune, up to max_prune_per_block: stage 5.
//  4. Write LastBlock (D-8).
//
// An error here stops the chain. Every stored input it reads was validated
// when it entered state, by a message handler or by genesis validation. The
// network's limit rules are an input that is not stored: they are code, a
// software upgrade can change them, and they are checked only for the dates
// they are asked about. allocationFor checks what they give each time a
// distribution is created, and a failure there stops the chain until the
// rules are fixed.
func (k Keeper) BeginBlock(ctx context.Context) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()

	if !k.startup.checked {
		if err := k.runStartupChecks(ctx); err != nil {
			return err
		}
		k.startup.checked = true
	}
	// Not behind the flag: the flag is set by the first execution of a block
	// in this process, and that execution's writes may be discarded
	// (optimistic execution), so the kept one must write the records itself.
	if err := k.addTypeStates(ctx); err != nil {
		return err
	}
	if err := k.recordDueSnapshots(ctx); err != nil {
		return err
	}
	if err := k.walkTypes(ctx); err != nil {
		return err
	}
	// 3. Pruning: stage 5.
	return k.LastBlock.Set(ctx, types.LastBlock{Height: sdkCtx.BlockHeight(), Time: now})
}

// recordDueSnapshots is step 1: when one or more midnights have passed since
// the last recorded day, it records a snapshot for each day ended, with
// LastBlock's height and time, and creates that day's distributions, WAITING
// at round 0. Otherwise it does nothing.
func (k Keeper) recordDueSnapshots(ctx context.Context) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	current := types.DayOf(now)
	// Days are uint32 Unix days. A block time outside them has no day to
	// record; this keeps the conversions below exact.
	if current < 1 || current > math.MaxUint32 {
		return nil
	}
	last, err := k.LastSnapshotDay.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		// The module's first block: nothing earlier is backfilled.
		return k.LastSnapshotDay.Set(ctx, types.LastSnapshotDay{Day: uint32(current - 1)})
	}
	if err != nil {
		return err
	}
	if int64(last.Day) >= current-1 {
		return nil
	}
	lastBlock, err := k.LastBlock.Get(ctx)
	if err != nil {
		return err
	}
	distTypes := k.defs.List()
	// After a halt every missed day gets the same snapshot: the last block
	// before the halt (D-5).
	for d := last.Day + 1; int64(d) <= current-1; d++ {
		snap := types.Snapshot{Day: d, Date: types.DateFromDay(d), SnapshotHeight: lastBlock.Height, SnapshotTime: lastBlock.Time}
		if err := k.Snapshots.Set(ctx, d, snap); err != nil {
			return err
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeSnapshotRecorded,
			sdk.NewAttribute(types.AttributeKeyDay, snap.Date),
			sdk.NewAttribute(types.AttributeKeySnapshotHeight, strconv.FormatInt(snap.SnapshotHeight, 10)),
			sdk.NewAttribute(types.AttributeKeySnapshotTime, formatTime(snap.SnapshotTime))))
		for _, t := range distTypes {
			if !types.CreatesDistributionFor(t, d) {
				continue
			}
			if err := k.createDistribution(ctx, t.Id, d); err != nil {
				return err
			}
		}
	}
	return k.LastSnapshotDay.Set(ctx, types.LastSnapshotDay{Day: uint32(current - 1)})
}

// createDistribution creates a type's distribution for day: WAITING, round 0,
// with the allocation and reward-type limit amounts from the network's limit
// rules, stored so a later change to the rules never changes them (D-63). It
// opens in the walk, step 2 of the same block, unless an earlier date of its
// type is stale.
func (k Keeper) createDistribution(ctx context.Context, typeID string, day uint32) error {
	alloc, limitAmounts, err := k.allocationFor(ctx, typeID, day)
	if err != nil {
		return err
	}
	d := types.Distribution{
		DistributionType: typeID,
		Day:              day,
		Status:           types.StatusWaiting,
		Round:            0,
		Summary:          types.Summary{TotalAmount: sdkmath.ZeroInt()},
		Allocation:       alloc,
		RewardTypeLimits: limitAmounts,
		AmountPaid:       sdkmath.ZeroInt(),
	}
	if err := k.Distributions.Set(ctx, collections.Join(typeID, day), d); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionCreated,
		sdk.NewAttribute(types.AttributeKeyDistributionType, d.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDay, types.DateFromDay(d.Day)),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(d.Round), 10)),
		sdk.NewAttribute(types.AttributeKeyStatus, d.Status.String()),
		sdk.NewAttribute(types.AttributeKeyAllocation, d.Allocation.String())))
	return nil
}

// allocationFor asks the network's limit rules for a type's figures on a
// date, at the precision of the algorithm version active for that date, and
// checks them: the rules are written for the stored base_decimals, the
// allocation is truncated to that precision, and the reward-type limits are
// well formed. It returns the allocation and each limit's amount,
// trunc_p(allocation x share). The start-up checks call it for each type's
// start date, so a node whose rules do not cover a type does not start.
func (k Keeper) allocationFor(ctx context.Context, typeID string, day uint32) (sdkmath.Int, []types.RewardTypeLimitAmount, error) {
	es, err := k.GetEmissionSettings(ctx)
	if err != nil {
		return sdkmath.Int{}, nil, err
	}
	if err := k.checkRuleDecimals(es.BaseDecimals); err != nil {
		return sdkmath.Int{}, nil, err
	}
	version, found, err := k.activeAlgorithmVersion(ctx, day)
	if err != nil {
		return sdkmath.Int{}, nil, err
	}
	if !found {
		return sdkmath.Int{}, nil, types.ErrAlgorithmVersionNotFound.Wrapf("no algorithm version covers %s", types.DateFromDay(day))
	}
	alloc, err := k.limitRules.Allocation(ctx, typeID, day, version.Precision)
	if err != nil {
		return sdkmath.Int{}, nil, types.ErrInvalidLimitRule.Wrapf("allocation for %q on %s: %v", typeID, types.DateFromDay(day), err)
	}
	if err := types.ValidateAllocation(alloc, es.BaseDecimals, version.Precision); err != nil {
		return sdkmath.Int{}, nil, err
	}
	rtl, err := k.limitRules.RewardTypeLimits(ctx, typeID, day)
	if err != nil {
		return sdkmath.Int{}, nil, types.ErrInvalidLimitRule.Wrapf("reward-type limits for %q on %s: %v", typeID, types.DateFromDay(day), err)
	}
	if err := types.ValidateRewardTypeLimits(rtl); err != nil {
		return sdkmath.Int{}, nil, err
	}
	amounts := make([]types.RewardTypeLimitAmount, 0, len(rtl))
	for _, l := range rtl {
		a, err := limits.ApplyShare(alloc, l.Share, es.BaseDecimals, version.Precision)
		if err != nil {
			return sdkmath.Int{}, nil, types.ErrInvalidLimitRule.Wrapf("reward-type limit %q: %v", l.ID, err)
		}
		amounts = append(amounts, types.RewardTypeLimitAmount{
			Id: l.ID, Amount: a, RewardTypes: append([]string(nil), l.RewardTypes...),
		})
	}
	return alloc, amounts, nil
}

// checkRuleDecimals requires the app's limit rules and the decimals they are
// written in: an amount in base units of other decimals than the stored
// base_decimals is a different number of tokens, and truncation to a
// precision cannot tell when the figure happens to be round.
func (k Keeper) checkRuleDecimals(baseDecimals uint32) error {
	if k.limitRules == nil {
		return types.ErrInvalidLimitRule.Wrap("the app supplied no limit rules")
	}
	if d := k.limitRules.Decimals(); d != baseDecimals {
		return types.ErrInvalidLimitRule.Wrapf("the limit rules are written for %d base decimals but the module's base_decimals is %d; they must be equal", d, baseDecimals)
	}
	return nil
}

// walkTypes is step 2: for each type with a state record, ended ones
// included, since their existing dates continue, walk its dates in order from the day after
// last_finalized_day (D-125):
//
//   - the first date, if APPROVED: finalize it if due (stage 5);
//   - the first date that is not APPROVED, if VOTING: tally it if due. A
//     date approved in this block is not followed by a tally of the next
//     date in the same block, so a type has at most one approval per block;
//   - any WAITING date: open it;
//   - a STALE date: stop. Nothing after a stale date can open, be tallied
//     or be finalized.
//
// A paused date cannot be tallied or finalized, but the walk continues past
// it, so a paused date still opens. Until finalization exists (stage 5)
// last_finalized_day never moves, and the walk reads every date of a type
// each block; stage 5 bounds it.
//
// The settings are read once for the block, and every tally in it shares
// one read of each voter's weights (P-19).
func (k Keeper) walkTypes(ctx context.Context) error {
	states, err := values(ctx, k.DistributionTypeStates)
	if err != nil {
		return err
	}
	params, err := k.GetParams(ctx)
	if err != nil {
		return err
	}
	weights := newBlockWeights(k, params)
	for _, s := range states {
		if err := k.walkType(ctx, s, params, weights); err != nil {
			return err
		}
	}
	return nil
}

func (k Keeper) walkType(ctx context.Context, s types.DistributionTypeState, p types.Params, weights *blockWeights) error {
	now := sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	// Read first, then write: a collection is not changed while it is being
	// iterated.
	rng := collections.NewPrefixedPairRange[string, uint32](s.DistributionType).StartInclusive(s.LastFinalizedDay + 1)
	it, err := k.Distributions.Iterate(ctx, rng)
	if err != nil {
		return err
	}
	dists, err := it.Values()
	if err != nil {
		return err
	}
	// reachedUnapproved is set at the first date that is not APPROVED: only
	// that date may be tallied (D-11). It stays set after that date is
	// approved, so a type has at most one approval per block: the next date
	// is tallied in a later block, at the earliest when its catch-up term
	// ends (D-13), and with approval.min_interval 0 in the next block.
	reachedUnapproved := false
	for i := range dists {
		d := &dists[i]
		// The previous date's record, for the catch-up term of approve_after.
		var prev *types.Distribution
		if i > 0 {
			prev = &dists[i-1]
		}
		switch d.Status {
		case types.StatusStale:
			return nil
		case types.StatusWaiting:
			if err := k.openDistribution(ctx, d, p, prev); err != nil {
				return err
			}
		}
		if d.Status == types.StatusApproved || reachedUnapproved {
			// Finalization of the first date, if due: stage 5.
			continue
		}
		reachedUnapproved = true
		if d.Status != types.StatusVoting || now.Before(d.ApproveAfter) || types.IsPaused(s, d.Day) {
			continue
		}
		approved, err := k.tallyDistribution(ctx, weights, d)
		if err != nil {
			return err
		}
		if !approved {
			continue
		}
		// The next date is now the first that is not approved, but it is not
		// tallied in this block. Approvals of a type are spaced by
		// approval.min_interval (D-13): a next date already voting may not
		// be approved before then. One that opens later in this walk gets
		// the same term from its opening.
		if i+1 < len(dists) && dists[i+1].Day == d.Day+1 && dists[i+1].Status == types.StatusVoting {
			next := &dists[i+1]
			if catchup := now.Add(p.Approval.MinInterval); catchup.After(next.ApproveAfter) {
				next.ApproveAfter = catchup
				if err := k.Distributions.Set(ctx, collections.Join(next.DistributionType, next.Day), *next); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// openDistribution opens voting on a WAITING date (D-117, D-118): round + 1,
// VOTING, opened in this block, and approve_after from three terms (D-12,
// D-13, D-35). prev is the date before it in the walk, if any; the catch-up
// term counts only when that is the previous day and is already approved. A
// reopened date gets a full voting period from reopening. Lockstep, which is
// deferred and must be off in the config, would add a condition here (Q-4).
func (k Keeper) openDistribution(ctx context.Context, d *types.Distribution, p types.Params, prev *types.Distribution) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()

	var prevApproved *time.Time
	switch {
	case prev != nil:
		if prev.Day+1 == d.Day && approvedOrLater(prev.Status) {
			prevApproved = &prev.ApprovedTime
		}
	case d.Day > 0:
		// The previous date is before the walk's start, so finalized, if it
		// exists.
		pd, err := k.Distributions.Get(ctx, collections.Join(d.DistributionType, d.Day-1))
		switch {
		case err == nil:
			if approvedOrLater(pd.Status) {
				prevApproved = &pd.ApprovedTime
			}
		case !errors.Is(err, collections.ErrNotFound):
			return err
		}
	}

	d.Status = types.StatusVoting
	d.Round++
	d.OpenedHeight = sdkCtx.BlockHeight()
	d.OpenedTime = now
	d.ApproveAfter = types.ApproveAfterAtOpening(d.Day, now, p.Approval, k.config.Approval.VotingPeriodTolerance, prevApproved)
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionOpened,
		sdk.NewAttribute(types.AttributeKeyDistributionType, d.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDay, types.DateFromDay(d.Day)),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(d.Round), 10)),
		sdk.NewAttribute(types.AttributeKeyApproveAfter, formatTime(d.ApproveAfter))))
	return nil
}

// approvedOrLater reports whether a date is approved, finalized or closed:
// the statuses that carry an approved_time.
func approvedOrLater(s types.DistributionStatus) bool {
	return s == types.StatusApproved || s == types.StatusFinalized || s == types.StatusClosed
}

// formatTime is the event form of a time: RFC 3339 in UTC.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}
