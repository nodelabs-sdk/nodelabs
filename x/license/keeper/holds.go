package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// HoldReleased reports whether the hold on holder's licenseType licenses for
// holdDay (a Unix day, days since 1970-01-01 UTC) has been released, and the
// block height of the release. It is what x/distro asks before paying a
// reward that names a hold.
//
// The height is the one recorded at release, on the chain that executed the
// release. A genesis export and restart carries it over unchanged, so it may
// be above the new chain's current height: a caller must not compare it with
// the current height (for example to order the release against other
// events).
//
// An unknown hold reads as not released, height 0, so a reward naming a hold
// that does not exist cannot be claimed. A hold not yet released also reads as
// (false, 0). One store read.
func (k Keeper) HoldReleased(ctx context.Context, holder sdk.AccAddress, licenseType string, holdDay uint32) (bool, int64, error) {
	h, found, err := k.GetLicenseHold(ctx, holder.String(), licenseType, holdDay)
	if err != nil || !found {
		return false, 0, err
	}
	return h.Released, h.ReleasedHeight, nil
}

// GetLicenseHold returns the hold keyed (holder, license type, hold day) and
// whether it exists. holder must be the canonical bech32 string, the form
// every write path stores; any other spelling reads as not found. As with
// GetLicense, only a missing record is reported as not found.
func (k Keeper) GetLicenseHold(ctx context.Context, holder, typeID string, holdDay uint32) (types.LicenseHold, bool, error) {
	h, err := k.LicenseHolds.Get(ctx, collections.Join3(holder, typeID, holdDay))
	if errors.Is(err, collections.ErrNotFound) {
		return types.LicenseHold{}, false, nil
	}
	if err != nil {
		return types.LicenseHold{}, false, err
	}
	return h, true, nil
}

// heldEntryHold is a hold an issue message is about to add licenses to, as
// read before anything was issued and then as the message has written it.
// found reports whether it is stored.
type heldEntryHold struct {
	hold  types.LicenseHold
	found bool
}

// readHoldToJoin reads the hold (holder, typeID, holdDay) that licenses are
// about to join and checks that it may be joined. A hold not yet stored is
// returned with found false, ready to be created.
func (k Keeper) readHoldToJoin(ctx context.Context, holder, typeID string, holdDay uint32) (heldEntryHold, error) {
	h, found, err := k.GetLicenseHold(ctx, holder, typeID, holdDay)
	if err != nil {
		return heldEntryHold{}, err
	}
	if !found {
		h = types.LicenseHold{Holder: holder, LicenseTypeId: typeID, HoldDay: holdDay}
	}
	if err := checkHoldJoinable(h); err != nil {
		return heldEntryHold{}, err
	}
	return heldEntryHold{hold: h, found: found}, nil
}

// checkHoldJoinable is the one statement of the rule that a released hold is
// final: licenses cannot be held under it again. It fails with
// ErrHoldAlreadyReleased for a released hold and passes any other.
func checkHoldJoinable(h types.LicenseHold) error {
	if h.Released {
		return types.ErrHoldAlreadyReleased.Wrapf("hold %s was released at height %d and cannot be held again", types.HoldKeyString(h.Holder, h.LicenseTypeId, h.HoldDay), h.ReleasedHeight)
	}
	return nil
}

// addToHold records count more licenses under e, a hold read by
// readHoldToJoin (or returned by an earlier addToHold in the same message),
// creating it and its unreleased-index entry if it is not stored, and returns
// it as stored. It does not read the store: one write, plus one index write
// when the hold is new.
func (k Keeper) addToHold(ctx context.Context, e heldEntryHold, count uint64) (heldEntryHold, error) {
	h := e.hold
	if err := checkHoldJoinable(h); err != nil {
		return heldEntryHold{}, err
	}
	if h.Count+count < h.Count {
		return heldEntryHold{}, types.ErrInvalidCount.Wrapf("hold %s count overflows", types.HoldKeyString(h.Holder, h.LicenseTypeId, h.HoldDay))
	}
	if !e.found {
		if err := k.UnreleasedLicenseHolds.Set(ctx, collections.Join3(h.HoldDay, h.Holder, h.LicenseTypeId)); err != nil {
			return heldEntryHold{}, err
		}
	}
	h.Count += count
	if err := k.LicenseHolds.Set(ctx, collections.Join3(h.Holder, h.LicenseTypeId, h.HoldDay), h); err != nil {
		return heldEntryHold{}, err
	}
	return heldEntryHold{hold: h, found: true}, nil
}

// emitPlaceLicenseHold emits the place_license_hold event for count licenses,
// ids firstID to lastID, that have just joined h (as addToHold returned it).
func emitPlaceLicenseHold(sdkCtx sdk.Context, h types.LicenseHold, count, firstID, lastID uint64) {
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypePlaceLicenseHold,
		sdk.NewAttribute(types.AttributeKeyLicenseTypeID, h.LicenseTypeId),
		sdk.NewAttribute(types.AttributeKeyHolder, h.Holder),
		sdk.NewAttribute(types.AttributeKeyHoldDate, types.HoldDate(h.HoldDay)),
		sdk.NewAttribute(types.AttributeKeyCount, fmt.Sprintf("%d", count)),
		sdk.NewAttribute(types.AttributeKeyHoldCount, fmt.Sprintf("%d", h.Count)),
		sdk.NewAttribute(types.AttributeKeyFirstLicenseID, fmt.Sprintf("%d", firstID)),
		sdk.NewAttribute(types.AttributeKeyLastLicenseID, fmt.Sprintf("%d", lastID)),
		sdk.NewAttribute(types.AttributeKeyHeight, fmt.Sprintf("%d", sdkCtx.BlockHeight())),
	))
}

// releaseHold marks the hold released at the current block's height and time,
// by releaser, and drops it from the unreleased index. An unknown hold fails
// with ErrHoldNotFound, a released one with ErrHoldAlreadyReleased, one whose
// hold day is after the block's UTC day with ErrHoldNotReleasable (a hold
// is released on or after its hold day, which for a type with a hold period
// may be in the future), and one whose count is not expectedCount with
// ErrHoldCountMismatch.
func (k Keeper) releaseHold(ctx context.Context, releaser, holder, typeID string, holdDay uint32, expectedCount uint64) (types.LicenseHold, error) {
	h, found, err := k.GetLicenseHold(ctx, holder, typeID, holdDay)
	if err != nil {
		return types.LicenseHold{}, err
	}
	if !found {
		return types.LicenseHold{}, types.ErrHoldNotFound.Wrapf("no hold %s", types.HoldKeyString(holder, typeID, holdDay))
	}
	if h.Released {
		return types.LicenseHold{}, types.ErrHoldAlreadyReleased.Wrapf("hold %s was released at height %d", types.HoldKeyString(holder, typeID, holdDay), h.ReleasedHeight)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	today, err := types.HoldDayOf(sdkCtx.BlockTime())
	if err != nil {
		return types.LicenseHold{}, err
	}
	if today < h.HoldDay {
		return types.LicenseHold{}, types.ErrHoldNotReleasable.Wrapf("hold %s cannot be released before %s; the block's date is %s",
			types.HoldKeyString(holder, typeID, holdDay), types.HoldDate(h.HoldDay), types.HoldDate(today))
	}
	// The releaser names the count it reviewed, so licenses that joined the
	// hold since are not released with it unseen.
	if h.Count != expectedCount {
		return types.LicenseHold{}, types.ErrHoldCountMismatch.Wrapf("hold %s: expected count %d, stored count %d", types.HoldKeyString(holder, typeID, holdDay), expectedCount, h.Count)
	}

	// Height 0 is what HoldReleased reports for a hold not released, so a
	// release must record a real block height.
	if sdkCtx.BlockHeight() < 1 {
		return types.LicenseHold{}, types.ErrInvalidReleaseHeight.Wrapf("cannot release at block height %d", sdkCtx.BlockHeight())
	}
	h.Released = true
	h.ReleasedHeight = sdkCtx.BlockHeight()
	h.ReleasedUnixTime = sdkCtx.BlockTime().Unix()
	h.ReleasedBy = releaser
	if err := k.LicenseHolds.Set(ctx, collections.Join3(holder, typeID, holdDay), h); err != nil {
		return types.LicenseHold{}, err
	}
	if err := k.UnreleasedLicenseHolds.Remove(ctx, collections.Join3(holdDay, holder, typeID)); err != nil {
		return types.LicenseHold{}, err
	}
	return h, nil
}
