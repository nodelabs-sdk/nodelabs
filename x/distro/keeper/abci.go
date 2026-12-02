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

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// PreBlocker is the module's start-of-block step (DV2.F6). The app registers
// it immediately after x/upgrade's, so nothing has changed state since the
// previous block when it runs (DV2.R52). The steps run in the order DV2.R60
// gives; when nothing is due it reads NextDueTime and LastBlock and writes
// only LastBlock (DV2.R55).
//
// An error here stops the chain. Every input it reads was validated when it
// entered state, by a message handler or by genesis validation.
func (k Keeper) PreBlocker(ctx context.Context) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()

	due, err := k.isDue(ctx, now)
	if err != nil {
		return err
	}
	if due {
		// 1. Snapshots and new distributions.
		if err := k.RecordDueSnapshots(ctx); err != nil {
			return err
		}
		// 2. Lockstep opening: not built. Lockstep is deferred and params
		//    validation keeps the setting false, so nothing is ever WAITING.
		// 3. Tallies and approval, per type: stage 4.
		// 4. Finalization, per type: stage 5.
		// 5. Pruning: stage 5.
		// 6. Recompute NextDueTime.
		if err := k.NextDueTime.Set(ctx, nextDueTime(now)); err != nil {
			return err
		}
	}
	// 7. Write LastBlock (DV2.R48).
	return k.LastBlock.Set(ctx, types.LastBlock{Height: sdkCtx.BlockHeight(), Time: now})
}

// isDue reports whether any start-of-block work is due: block time at or
// after NextDueTime, or a midnight passed since LastBlock (DV2.R55). Before
// the module's first block neither is set and work is due.
func (k Keeper) isDue(ctx context.Context, now time.Time) (bool, error) {
	next, err := k.NextDueTime.Get(ctx)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return true, nil
	case err != nil:
		return false, err
	case !now.Before(next):
		return true, nil
	}
	last, err := k.LastBlock.Get(ctx)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return true, nil
	case err != nil:
		return false, err
	}
	return types.DayOf(now) != types.DayOf(last.Time), nil
}

// nextDueTime is the earliest time start-of-block work is next due
// (DV2.R56). It may be early, never late (I-12). Its terms, as each stage
// adds the step that consumes them:
//
//   - the next midnight (this stage);
//   - per type, the earliest VOTING distribution's approve_after and both
//     resume_not_before values (stage 4, with tallies);
//   - per type, the earliest APPROVED distribution's challenge_ends_at and
//     both resume_not_before values (stage 5, with finalization);
//   - now, while a pruning backlog remains (stage 5, Q-3).
//
// A term is added only with the step that acts on it: a due time that no
// step consumes would stay in the past and make every later block do the
// full work.
func nextDueTime(now time.Time) time.Time {
	return time.Unix((types.DayOf(now)+1)*types.SecondsPerDay, 0).UTC()
}

// RecordDueSnapshots is step 1 of block processing (DV2.R54): when one or
// more midnights have passed since the last recorded day, it records a
// snapshot for each day ended, with LastBlock's height and time, and creates
// that day's distributions; otherwise it does nothing. Calling it again in
// the same block does nothing.
//
// Every upgrade handler calls it before running migrations (DV2.R284), so an
// upgrade whose block is the first after midnight records the state the
// previous block left rather than the migrated one.
func (k Keeper) RecordDueSnapshots(ctx context.Context) error {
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
		// The module's first block: nothing earlier is backfilled (DV2.R50).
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
	params, err := k.GetParams(ctx)
	if err != nil {
		return err
	}
	es, err := k.GetEmissionSettings(ctx)
	if err != nil {
		return err
	}
	distTypes, err := values(ctx, k.DistributionTypes)
	if err != nil {
		return err
	}
	// After a halt every missed day gets the same snapshot: the last block
	// before the halt (DV2.R51).
	for d := last.Day + 1; int64(d) <= current-1; d++ {
		snap := types.Snapshot{Day: d, Date: types.DateFromDay(d), SnapshotHeight: lastBlock.Height, SnapshotTime: lastBlock.Time}
		if err := k.Snapshots.Set(ctx, d, snap); err != nil {
			return err
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeSnapshotRecorded,
			sdk.NewAttribute(types.AttributeKeyDay, snap.Date),
			sdk.NewAttribute(types.AttributeKeySnapshotHeight, strconv.FormatInt(snap.SnapshotHeight, 10)),
			sdk.NewAttribute(types.AttributeKeySnapshotTime, formatTime(snap.SnapshotTime))))
		// Registration and genesis require a version covering every type's
		// start day (Q-4); versions are never removed, so one covers every
		// day a distribution is created for.
		version, found, err := k.activeAlgorithmVersion(ctx, d)
		if err != nil {
			return err
		}
		for _, t := range distTypes {
			// DV2.R24, DV2.R61, DV2.R236 AC1.
			if !t.Enabled || d < t.StartDay {
				continue
			}
			if !found {
				return types.ErrAlgorithmVersionNotFound.Wrapf("no algorithm version covers %s", snap.Date)
			}
			if err := k.createDistribution(ctx, t, d, params, es.BaseDecimals, version.Precision); err != nil {
				return err
			}
		}
	}
	return k.LastSnapshotDay.Set(ctx, types.LastSnapshotDay{Day: uint32(current - 1)})
}

// createDistribution creates type t's distribution for day (DV2.R61): VOTING
// (lockstep is deferred), round 1, opened in this block, approve_after per
// DV2.R130, the thresholds copied from params (D-207), the allocation from
// the type's limit rules at the precision of the version active for the day
// (DV2.R35, DV2.R33), and stale while the type has a stale distribution
// (DV2.R62). No eligible totals or caps are set (DV2.R61 AC2).
func (k Keeper) createDistribution(ctx context.Context, t types.DistributionType, day uint32, p types.Params, baseDecimals, precision uint32) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()

	alloc, err := types.ComputeAllocation(t.LimitRules, day, baseDecimals, precision)
	if err != nil {
		return err
	}
	state, err := k.TypeStates.Get(ctx, t.Id)
	if err != nil {
		return err
	}
	var prevApproved *time.Time
	if day > 0 {
		prev, err := k.Distributions.Get(ctx, collections.Join(t.Id, day-1))
		switch {
		case err == nil:
			// APPROVED, FINALIZED and CLOSED follow VOTING in the enum.
			if prev.Status >= types.StatusApproved {
				prevApproved = &prev.ApprovedTime
			}
		case !errors.Is(err, collections.ErrNotFound):
			return err
		}
	}

	d := types.Distribution{
		DistributionType: t.Id,
		Day:              day,
		Status:           types.StatusVoting,
		Stale:            state.StaleCount > 0,
		Round:            1,
		OpenedHeight:     sdkCtx.BlockHeight(),
		OpenedTime:       now,
		ApproveAfter:     types.ApproveAfterAtCreation(day, now, p, prevApproved),
		Thresholds:       types.ThresholdsFromParams(p),
		Eligible: types.EligibleTotals{
			LicenseUnits: sdkmath.ZeroInt(), ValidatorPower: sdkmath.ZeroInt(), Stake: sdkmath.ZeroInt(),
		},
		Summary:          types.Summary{TotalAmount: sdkmath.ZeroInt()},
		Allocation:       alloc.Amount,
		RewardTypeLimits: alloc.RewardTypeLimits,
		AmountPaid:       sdkmath.ZeroInt(),
	}
	if err := k.Distributions.Set(ctx, collections.Join(t.Id, day), d); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionCreated,
		sdk.NewAttribute(types.AttributeKeyDistributionType, d.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDay, types.DateFromDay(d.Day)),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(d.Round), 10)),
		sdk.NewAttribute(types.AttributeKeyStatus, d.Status.String()),
		sdk.NewAttribute(types.AttributeKeyStale, strconv.FormatBool(d.Stale)),
		sdk.NewAttribute(types.AttributeKeyApproveAfter, formatTime(d.ApproveAfter)),
		sdk.NewAttribute(types.AttributeKeyAllocation, d.Allocation.String())))
	return nil
}

// formatTime is the event form of a time: RFC 3339 in UTC.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}
