package keeper

import (
	"context"
	"strconv"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// Keeper entry points for a network's upgrade handlers. This repository's
// app ships no handler; a chain's own handler calls these. Nothing here is
// reachable through a message, a query or the CLI, and nothing checks a
// signer or a grant: only Go code in an upgrade handler calls them.

// LicensesOfType returns every license of licenseType, active and revoked, in
// ascending id order. An unknown license type fails with
// ErrLicenseTypeNotFound, so a misspelt type is not read as one with no
// licenses.
//
// The ids are read from the by-type index first and the licenses after, and
// the result is a slice, so no iterator is open when the caller goes on to
// write (with HoldExistingLicense, for instance). It reads every license of
// the type at once: meant for an upgrade handler over a type of modest size,
// not for a transaction.
func (k Keeper) LicensesOfType(ctx context.Context, licenseType string) ([]types.License, error) {
	found, err := k.HasLicenseType(ctx, licenseType)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, types.ErrLicenseTypeNotFound.Wrapf("license type %s not found", licenseType)
	}
	var ids []uint64
	if err := k.LicensesByType.Walk(ctx, collections.NewPrefixedPairRange[string, uint64](licenseType), func(key collections.Pair[string, uint64]) (bool, error) {
		ids = append(ids, key.K2())
		return false, nil
	}); err != nil {
		return nil, err
	}
	licenses := make([]types.License, 0, len(ids))
	for _, id := range ids {
		l, err := k.Licenses.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		licenses = append(licenses, l)
	}
	return licenses, nil
}

// HoldExistingLicense puts an already issued license on hold under the hold
// (its holder, its license type, holdDay), for a network that starts holding
// licenses it issued before holds existed. The license ends exactly as if it
// had been issued held on holdDay, in an issue of one license:
//
//   - it joins the hold for that key, which is created if it is not stored,
//     its count rising by one, by the same helpers a held issue uses
//     (readHoldToJoin, addToHold), so the record, its count and the
//     unreleased index follow the same rules;
//   - its hold_day is set to holdDay;
//   - the place_license_hold event a held issue emits is emitted, with count 1
//     and the license's id as both first and last id.
//
// Its holder's license counts, vote weight and the capped total, and its
// license type's counts, are not touched: holds change none of them.
//
// It refuses, writing nothing and emitting nothing:
//
//   - holdDay 0 (no hold) or after MaxHoldDay, with ErrInvalidHoldDate.
//     holdDay may be after the current block's UTC day, as a held issue's
//     day is for a type with a hold period (HoldDayForStart dates a license
//     that way): the hold then cannot be released before that day
//     (ErrHoldNotReleasable), so it is never released before its hold day,
//     which genesis requires of a released hold;
//   - an unknown license id, with ErrLicenseNotFound;
//   - a license that is not active, with ErrLicenseNotActive. A revoked
//     license is refused rather than skipped or held, so a caller cannot hold
//     one without meaning to, nor believe it held one it did not. A caller
//     holding every active license of a type filters out the revoked ones
//     first (LicensesOfType returns both);
//   - a license already held (hold_day not zero), with ErrLicenseAlreadyHeld,
//     whatever day it is held on: a license is under one hold for good;
//   - a license whose stored holder is not the canonical bech32 string of
//     its address, with ErrEmptyHolder: HoldReleased reads holds by the
//     canonical string, so a hold keyed by another spelling would never
//     read as released;
//   - a hold for the key that is already released, with
//     ErrHoldAlreadyReleased, as a held issue on that day would be.
//
// On a store error a write may already have been made; as for every message,
// the caller fails the upgrade, which discards it.
func (k Keeper) HoldExistingLicense(ctx context.Context, licenseID uint64, holdDay uint32) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	if holdDay == 0 {
		return types.ErrInvalidHoldDate.Wrap("hold day 0 is no hold")
	}
	if holdDay > types.MaxHoldDay {
		return types.ErrInvalidHoldDate.Wrapf("hold day %d is after %d (%s)", holdDay, types.MaxHoldDay, types.HoldDate(types.MaxHoldDay))
	}

	l, found, err := k.GetLicense(ctx, licenseID)
	if err != nil {
		return err
	}
	if !found {
		return types.ErrLicenseNotFound.Wrapf("license %d not found", licenseID)
	}
	if l.Status != types.StatusActive {
		return types.ErrLicenseNotActive.Wrapf("license %d is %s", licenseID, l.Status.String())
	}
	if l.HoldDay != 0 {
		return types.ErrLicenseAlreadyHeld.Wrapf("license %d is held under %s", licenseID, types.HoldKeyString(l.Holder, l.Type, l.HoldDay))
	}

	// The hold is keyed by the holder string as stored, and HoldReleased
	// reads it by the canonical bech32 string: a hold under any other
	// spelling would never read as released. Every issue path stores the
	// canonical string, but genesis validation in v0.3.1 and earlier
	// accepted any spelling that decodes, so a license imported then may
	// carry another.
	if err := accesstypes.ValidateCanonicalAddress("holder", l.Holder); err != nil {
		return types.ErrEmptyHolder.Wrapf("license %d: its stored holder is not a canonical address, and a hold keyed by it could not be read: %s", licenseID, err)
	}

	e, err := k.readHoldToJoin(ctx, l.Holder, l.Type, holdDay)
	if err != nil {
		return err
	}
	e, err = k.addToHold(ctx, e, 1)
	if err != nil {
		return err
	}
	l.HoldDay = holdDay
	if err := k.Licenses.Set(ctx, l.Id, l); err != nil {
		return err
	}
	emitPlaceLicenseHold(sdkCtx, e.hold, 1, l.Id, l.Id)
	return nil
}

// HoldDayForStart returns the hold day a license of licenseType starting on
// startDate is issued under: the day of startDate plus the type's hold_days
// (types.HoldDayFromStart), with the same checks a held issue makes. An
// upgrade handler holding existing licenses (HoldExistingLicense) uses it to
// date them as new issues are dated. It fails for an unknown type
// (ErrLicenseTypeNotFound), a type with no hold period
// (ErrInvalidHoldDays: its licenses are dated by the issuing block, not by
// their start date), a start_date that is not a canonical date on or after
// 1970-01-01, and a day after MaxHoldDay (ErrInvalidHoldDate). It reads one
// license type and writes nothing.
func (k Keeper) HoldDayForStart(ctx context.Context, licenseType, startDate string) (uint32, error) {
	lt, found, err := k.GetLicenseType(ctx, licenseType)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, types.ErrLicenseTypeNotFound.Wrapf("license type %s not found", licenseType)
	}
	return types.HoldDayFromStart(startDate, lt.HoldDays)
}

// SetLicenseTypeHoldDays sets an existing license type's hold period, for an
// upgrade handler: no message changes hold_days after the type is created.
// It changes only how licenses issued afterwards are dated. Licenses already
// issued, and their holds, keep their hold day, and a license issued without
// a hold stays unheld (HoldExistingLicense holds one). It refuses an unknown
// type (ErrLicenseTypeNotFound) and a value above MaxHoldDays
// (ErrInvalidHoldDays), writing nothing, and otherwise writes the type and
// emits update_license_type with hold_days.
func (k Keeper) SetLicenseTypeHoldDays(ctx context.Context, licenseType string, holdDays uint32) error {
	if err := types.ValidateHoldDays(holdDays); err != nil {
		return err
	}
	lt, found, err := k.GetLicenseType(ctx, licenseType)
	if err != nil {
		return err
	}
	if !found {
		return types.ErrLicenseTypeNotFound.Wrapf("license type %s not found", licenseType)
	}
	lt.HoldDays = holdDays
	if err := k.LicenseTypes.Set(ctx, licenseType, lt); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypeUpdateLicenseType,
		sdk.NewAttribute(types.AttributeKeyLicenseTypeID, licenseType),
		sdk.NewAttribute(types.AttributeKeyHoldDays, strconv.FormatUint(uint64(holdDays), 10)),
	))
	return nil
}
