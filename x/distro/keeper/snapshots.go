package keeper

import (
	"context"
	"math"
	"strconv"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Snapshots (D-5, D-135). A snapshot is a date's height: the last block
// before the midnight that ends it. Snapshots run every day from the
// earliest first date of any type in code, whether or not a type needs the
// date, so they are always one unbroken run. Nothing else records midnight:
// a block knows one has passed because yesterday has no snapshot.

// snapshotRun returns the oldest and newest snapshot dates, one seek each.
func (k Keeper) snapshotRun(ctx context.Context) (types.SnapshotRun, error) {
	oldest, found, err := k.edgeSnapshotDay(ctx, false)
	if err != nil || !found {
		return types.SnapshotRun{}, err
	}
	newest, _, err := k.edgeSnapshotDay(ctx, true)
	if err != nil {
		return types.SnapshotRun{}, err
	}
	return types.SnapshotRun{Any: true, Oldest: oldest, Newest: newest}, nil
}

func (k Keeper) edgeSnapshotDay(ctx context.Context, descending bool) (uint32, bool, error) {
	rng := new(collections.Range[uint32])
	if descending {
		rng = rng.Descending()
	}
	it, err := k.Snapshots.Iterate(ctx, rng)
	if err != nil {
		return 0, false, err
	}
	defer it.Close()
	if !it.Valid() {
		return 0, false, nil
	}
	day, err := it.Key()
	return day, err == nil, err
}

// recordDueSnapshots is the first half of step 1 (Technical reference 8.2).
// If yesterday has a snapshot it does nothing: on an ordinary block that is
// one read, and nothing is written. Otherwise it records every date from the
// day after the newest snapshot, or from the earliest start day of any type
// when there is none, to yesterday, each at the previous block's height:
// after a halt across several midnights, the dates missed share it (D-5).
// That is right only if the previous block ran before the first of those
// dates ended, which holds because every write of snapshots reaches the
// yesterday of its block: this function's, a seed appended after the newest
// or into an empty store (SeedSnapshots), and a type new in code or moved
// whose first date has ended is accepted only when its dates are covered
// (CheckStartDaysCovered). A genesis is the exception it cannot check: its
// newest snapshot is taken as the last date that had ended when the
// exporting chain's last block ran.
func (k Keeper) recordDueSnapshots(ctx context.Context) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	yesterday := lastEndedDay(ctx)
	// Days are uint32 Unix days. A block time outside them has no day to
	// record; this keeps the conversions below exact.
	if yesterday < 0 || yesterday > math.MaxUint32 {
		return nil
	}
	has, err := k.Snapshots.Has(ctx, uint32(yesterday))
	if err != nil || has {
		return err
	}
	newest, found, err := k.edgeSnapshotDay(ctx, true)
	if err != nil {
		return err
	}
	var first int64
	if found {
		first = int64(newest) + 1
	} else {
		earliest, ok := k.defs.EarliestFirstDay()
		if !ok {
			return nil
		}
		first = int64(earliest)
	}
	height := sdkCtx.BlockHeight() - 1
	for d := first; d <= yesterday; d++ {
		snap := types.Snapshot{Day: uint32(d), Height: height}
		if err := k.Snapshots.Set(ctx, snap.Day, snap); err != nil {
			return err
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeSnapshotRecorded,
			sdk.NewAttribute(types.AttributeKeyDate, types.DateFromDay(snap.Day)),
			sdk.NewAttribute(types.AttributeKeySnapshotHeight, strconv.FormatInt(snap.Height, 10))))
	}
	recordSnapshots(ctx, int(yesterday-first+1))
	return nil
}

// createDueDistributions is the second half of step 1: for each type in
// code, the dates from the day after its newest distribution, or from its
// first date, to yesterday or its last date, whichever is earlier, are
// created WAITING at round 0. It makes no read of its own to find them: it
// uses the reads addTypeRecords made (typeReads), so on an ordinary block
// that is one read per type, made once. A new type whose first date has
// passed creates its whole backlog in its first block, and the open walk
// opens it in date order.
//
// Before each date is created, the records must agree that it has not been
// finalized (Technical reference 6.1): its date is after its type's
// last_finalized_day, from states. A date that is not is not created, nor is
// any later date of the type, and the node's log names the type's record
// (logRecordMismatch), in every block until it is corrected; other types
// carry on. Only an upgrade can correct the cause.
func (k Keeper) createDueDistributions(ctx context.Context, states []types.DistributionType, reads []typeReads) error {
	lastFinalized := make(map[string]uint32, len(states))
	for _, s := range states {
		lastFinalized[s.Id] = s.LastFinalizedDay
	}
	for _, r := range reads {
		if !r.due || r.hasLast {
			continue
		}
		t := r.def
		from := t.FirstDay
		if r.hasNewest {
			from = r.newest + 1
		}
		for d := from; d >= from && d <= r.last; d++ {
			// The start-up checks guarantee the snapshot; checked all the
			// same, so a date is never created without one.
			if has, err := k.Snapshots.Has(ctx, d); err != nil {
				return err
			} else if !has {
				return types.ErrInvalidConfig.Wrapf("distribution type %q has no snapshot for %s, so its distribution cannot be created", t.Id, types.DateFromDay(d))
			}
			// Every type in code has its record by now (addTypeRecords).
			nd := types.Distribution{DistributionType: t.Id, Day: d}
			if f, err := k.statusFault(ctx, nd, lastFinalized[t.Id]); err != nil {
				return err
			} else if f != nil {
				k.logRecordMismatch(ctx, LogStepCreation, nd, *f)
				break
			}
			if err := k.createDistribution(ctx, t.Id, d); err != nil {
				return err
			}
		}
	}
	return nil
}

// SeedSnapshots records past snapshots, for an upgrade handler whose network
// adds a type whose first date has passed (D-135). Each date's height is the
// last block before its midnight, which the module cannot confirm: an app
// that works it out itself flags a wrong one, as for a chain fault (D-5).
// The snapshots must be in date order with no gap, for dates that have
// ended, with heights not decreasing and below this block's height, none
// already recorded, and they must join the recorded snapshots without a gap:
// ending the day before the oldest, or starting the day after the newest.
// A seed that starts after the newest, or into an empty store, must end on
// yesterday, the last date that has ended at this block: recordDueSnapshots
// would otherwise record the dates left between at the previous block's
// height, which is not the last block before their midnights, and a seed
// could not correct them afterwards. yesterday's height may be this block's
// height less one. A seed that ends the day before the oldest only fills
// earlier dates and may end anywhere the rules above allow. Otherwise
// nothing is written and it returns ErrInvalidSnapshot. Each date
// seeded emits EventSnapshotSeeded.
func (k Keeper) SeedSnapshots(ctx context.Context, snapshots []types.Snapshot) error {
	if len(snapshots) == 0 {
		return types.ErrInvalidSnapshot.Wrap("no snapshots given")
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	run, err := k.snapshotRun(ctx)
	if err != nil {
		return err
	}
	if err := checkSeed(sdkCtx, snapshots, run); err != nil {
		return err
	}
	first, last := snapshots[0], snapshots[len(snapshots)-1]
	if run.Any {
		for _, s := range snapshots {
			if run.Contains(s.Day) {
				return types.ErrInvalidSnapshot.Wrapf("%s already has a snapshot", types.DateFromDay(s.Day))
			}
		}
		var neighbour types.Snapshot
		switch {
		case last.Day+1 == run.Oldest:
			if neighbour, err = k.Snapshots.Get(ctx, run.Oldest); err != nil {
				return err
			}
			if last.Height > neighbour.Height {
				return types.ErrInvalidSnapshot.Wrapf("%s has height %d, above the next date's recorded %d", types.DateFromDay(last.Day), last.Height, neighbour.Height)
			}
		case run.Newest+1 == first.Day:
			if neighbour, err = k.Snapshots.Get(ctx, run.Newest); err != nil {
				return err
			}
			if first.Height < neighbour.Height {
				return types.ErrInvalidSnapshot.Wrapf("%s has height %d, below the previous date's recorded %d", types.DateFromDay(first.Day), first.Height, neighbour.Height)
			}
		default:
			return types.ErrInvalidSnapshot.Wrapf("%s to %s would leave a gap beside the recorded snapshots, %s to %s",
				types.DateFromDay(first.Day), types.DateFromDay(last.Day), types.DateFromDay(run.Oldest), types.DateFromDay(run.Newest))
		}
	}
	for _, s := range snapshots {
		if err := k.Snapshots.Set(ctx, s.Day, types.Snapshot{Day: s.Day, Height: s.Height}); err != nil {
			return err
		}
		emitSnapshotSeeded(sdkCtx, s)
	}
	return nil
}

// checkSeed applies SeedSnapshots' rules that need no stored snapshot
// other than the run's ends: the snapshots are for dates that have ended,
// in order with no gap, at heights from 0 to below this block's and not
// decreasing; and when they start after the run, or the run is empty, they
// end on yesterday. ReplaceEarlierModule applies it, with an empty run, to
// the snapshots of the genesis it is given.
func checkSeed(ctx sdk.Context, snapshots []types.Snapshot, run types.SnapshotRun) error {
	yesterday := lastEndedDay(ctx)
	for i, s := range snapshots {
		date := types.DateFromDay(s.Day)
		if int64(s.Day) > yesterday {
			return types.ErrInvalidSnapshot.Wrapf("%s has not ended", date)
		}
		if s.Height < 0 || s.Height >= ctx.BlockHeight() {
			return types.ErrInvalidSnapshot.Wrapf("%s has height %d, not from 0 to below this block's height %d", date, s.Height, ctx.BlockHeight())
		}
		if i > 0 {
			prev := snapshots[i-1]
			if s.Day != prev.Day+1 {
				return types.ErrInvalidSnapshot.Wrapf("%s follows %s: seeded dates must be in order with no gap", date, types.DateFromDay(prev.Day))
			}
			if s.Height < prev.Height {
				return types.ErrInvalidSnapshot.Wrapf("%s has height %d, below %s's %d", date, s.Height, types.DateFromDay(prev.Day), prev.Height)
			}
		}
	}
	first, last := snapshots[0], snapshots[len(snapshots)-1]
	if (!run.Any || run.Newest+1 == first.Day) && int64(last.Day) != yesterday {
		return types.ErrInvalidSnapshot.Wrapf("%s to %s stops before %s, the last date that has ended: a seed after the recorded snapshots, or with none recorded, must reach it",
			types.DateFromDay(first.Day), types.DateFromDay(last.Day), types.DateFromDay(uint32(yesterday)))
	}
	return nil
}

func emitSnapshotSeeded(ctx sdk.Context, s types.Snapshot) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeSnapshotSeeded,
		sdk.NewAttribute(types.AttributeKeyDate, types.DateFromDay(s.Day)),
		sdk.NewAttribute(types.AttributeKeySnapshotHeight, strconv.FormatInt(s.Height, 10))))
}
