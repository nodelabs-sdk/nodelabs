package keeper

import (
	"context"
	"errors"
	"strconv"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Keeper entry points for a network's upgrade handlers. This repository's
// app ships no handler (plan section 3); a chain's own handler calls these.

// ReplaceEarlierModule replaces an earlier module stored under the same
// name and store key with this one, started from gs (Technical reference
// 12, plan section 10):
//
//  1. it validates gs with the network's coded types (ValidateWithTypes),
//     and gs's snapshots with SeedSnapshots' rules for a seed into an
//     empty store: dates that have ended, in order with no gap, at heights
//     below this block's and not decreasing, the last on yesterday. Neither
//     reads the store, so an invalid genesis costs no walk of the old
//     store;
//  2. on a cached copy of the store, it deletes every key in the distro
//     store, whatever its prefix, those of collections this module uses
//     included, and prefix 0, which this module never uses;
//  3. on the same copy, it runs InitGenesis with gs, which validates it
//     again and also runs the start-up checks and the checks that need
//     other modules (the bond account, distro_bonds, holds the open
//     challenges' bonds,
//     and the slash destination is available);
//  4. on the same copy, the audit (UpgradeAudit), as the last step of every
//     upgrade that changes the module's state (Technical reference 13). A
//     handler that does more to the module's state after this call runs
//     UpgradeAudit again at its end.
//
// The copy is written only when steps 2 to 4 succeed. On any error nothing
// is written and nothing is emitted: the earlier module's state is left
// exactly as it was, and the error is returned for the handler to fail the
// upgrade with.
//
// Clearing holds every key of the old store in memory at once: clearStore
// lists them all before deleting any, and the cached copy then holds a
// delete for each until it is written. Memory in the upgrade block grows
// with the number and length of the old module's keys, so a handler
// replacing a module with a very large store needs every validator to have
// that memory to spare, or must clear most of the old state beforehand by
// its own means (an earlier upgrade, for instance).
//
// It does not touch the version map: the handler sets this module's entry
// to its consensus version itself, so RunMigrations skips it. Snapshots for
// past first dates are carried by gs or seeded after this call
// (SeedSnapshots), and the module account's permissions are the handler's
// to rewrite before this call where an earlier module left an account
// without them (plan section 10).
func (k Keeper) ReplaceEarlierModule(ctx context.Context, gs *types.GenesisState) error {
	if gs == nil {
		return types.ErrInvalidConfig.Wrap("ReplaceEarlierModule needs a genesis state")
	}
	if err := gs.ValidateWithTypes(k.defs); err != nil {
		return err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	if len(gs.Snapshots) > 0 {
		// The store is empty once cleared, so gs's snapshots are a seed
		// into an empty store (SeedSnapshots).
		if err := checkSeed(sdkCtx, gs.Snapshots, types.SnapshotRun{}); err != nil {
			return err
		}
	}
	cacheCtx, write := sdkCtx.CacheContext()
	if err := k.clearStore(cacheCtx); err != nil {
		return err
	}
	if err := k.InitGenesis(cacheCtx, gs); err != nil {
		return err
	}
	// The audit, last, as every upgrade that changes the module's state
	// runs it (Technical reference 13): nothing is kept if it finds a
	// problem.
	if err := k.UpgradeAudit(cacheCtx); err != nil {
		return err
	}
	write()
	return nil
}

// clearStore deletes every key in the module's store. The keys are listed
// first and deleted after, so no iterator is open while the store changes.
func (k Keeper) clearStore(ctx context.Context) error {
	store := k.storeService.OpenKVStore(ctx)
	it, err := store.Iterator(nil, nil)
	if err != nil {
		return err
	}
	var keys [][]byte
	for ; it.Valid(); it.Next() {
		keys = append(keys, append([]byte(nil), it.Key()...))
	}
	if err := it.Close(); err != nil {
		return err
	}
	for _, key := range keys {
		if err := store.Delete(key); err != nil {
			return err
		}
	}
	return nil
}

// CorrectSnapshot rewrites one date's recorded snapshot height, for an
// upgrade handler whose release fixes a fault that recorded a wrong one
// (plan P-10; the scenario "A wrong snapshot height, fixed by an upgrade").
// The usual course is: the wrong height is found from the votes flagged as
// mismatched (D-5), the affected dates are challenged and the challenges
// upheld, so they are STALE; the upgrade fixes the code and calls this; the
// dates are then reset, and reopen at the corrected height.
//
// The rules, each refused with ErrInvalidSnapshotCorrection and nothing
// written:
//
//   - the date has a snapshot: a correction never adds a date, so the
//     snapshots stay one unbroken run (SeedSnapshots adds dates);
//   - the height is from 0 to below this block's height, and differs from
//     the one recorded;
//   - heights stay in order: at least the previous date's recorded height
//     and at most the next date's, where those dates have one, as
//     SeedSnapshots requires of its neighbours;
//   - every distribution of the date, of every type in code, is WAITING or
//     STALE. A VOTING date's votes, an APPROVED date's approval and a
//     finalized date's claims rest on the recorded height, which must not
//     change under them; a STALE date refuses votes and is approved and
//     finalized no more until it is reset and reopened, and a WAITING one
//     has no round open, so its next round, the first that reads the new
//     height, opens after it. A date of no type, or of a type that has not
//     started, may be corrected. Later dates need nothing more: each has its
//     own snapshot, and none after a STALE date is VOTING or APPROVED
//     (Technical reference 13).
//
// It emits EventSnapshotCorrected with the date, the new height and the one
// it replaced. Records written at the old height are kept as they are: a
// STALE date that was approved keeps its approval in its round record, and
// an ended round its own; once reset, the date reopens in a new round voted
// at the corrected height. Genesis compares the recorded height only with
// an approval that still stands (types.GenesisState validation).
func (k Keeper) CorrectSnapshot(ctx context.Context, s types.Snapshot) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	date := types.DateFromDay(s.Day)
	old, err := k.Snapshots.Get(ctx, s.Day)
	if errors.Is(err, collections.ErrNotFound) {
		return types.ErrInvalidSnapshotCorrection.Wrapf("%s has no snapshot to correct", date)
	}
	if err != nil {
		return err
	}
	if s.Height < 0 || s.Height >= sdkCtx.BlockHeight() {
		return types.ErrInvalidSnapshotCorrection.Wrapf("%s: height %d is not from 0 to below this block's height %d", date, s.Height, sdkCtx.BlockHeight())
	}
	if s.Height == old.Height {
		return types.ErrInvalidSnapshotCorrection.Wrapf("%s already has height %d", date, s.Height)
	}
	if s.Day > 0 {
		prev, err := k.Snapshots.Get(ctx, s.Day-1)
		switch {
		case err == nil && s.Height < prev.Height:
			return types.ErrInvalidSnapshotCorrection.Wrapf("%s: height %d is below %s's recorded %d", date, s.Height, types.DateFromDay(prev.Day), prev.Height)
		case err != nil && !errors.Is(err, collections.ErrNotFound):
			return err
		}
	}
	next, err := k.Snapshots.Get(ctx, s.Day+1)
	switch {
	case err == nil && s.Height > next.Height:
		return types.ErrInvalidSnapshotCorrection.Wrapf("%s: height %d is above %s's recorded %d", date, s.Height, types.DateFromDay(next.Day), next.Height)
	case err != nil && !errors.Is(err, collections.ErrNotFound):
		return err
	}
	for _, t := range k.defs.List() {
		d, err := k.Distributions.Get(ctx, collections.Join(t.Id, s.Day))
		if errors.Is(err, collections.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if d.Status != types.StatusWaiting && d.Status != types.StatusStale {
			return types.ErrInvalidSnapshotCorrection.Wrapf("%s %s is %s: only a date whose every distribution is WAITING or STALE can have its snapshot corrected",
				t.Id, date, d.Status.ShortName())
		}
	}
	if err := k.Snapshots.Set(ctx, s.Day, types.Snapshot{Day: s.Day, Height: s.Height}); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeSnapshotCorrected,
		sdk.NewAttribute(types.AttributeKeyDate, date),
		sdk.NewAttribute(types.AttributeKeySnapshotHeight, strconv.FormatInt(s.Height, 10)),
		sdk.NewAttribute(types.AttributeKeyPreviousSnapshotHeight, strconv.FormatInt(old.Height, 10))))
	return nil
}
