package keeper

import (
	"context"
	"fmt"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// Reads for other modules. The Distro Module's license-group tally adds the
// group's total up at each tally from the current active counts
// (CurrentCount, IterateActiveCounts); this module keeps no vote weights or
// totals. A network's own code reads one holder's licenses with
// IterateActiveLicenses.
//
// Holders are passed and returned as the canonical bech32 string, the form
// the module stores them in, not as sdk.AccAddress: a walk over tens of
// thousands of holders then decodes and encodes no addresses. A caller that
// holds an sdk.AccAddress passes addr.String(). A string that is not the
// canonical form of an address names no holder, so it reads as holding
// nothing.

// CurrentCount returns holder's current number of active licenses of
// licenseType, in one read of ActiveLicenseCounts: 0 when holder holds none,
// and 0 for a license type that does not exist. holder is the canonical bech32
// string (see above). "Active" means not revoked, as for CountActiveLicenses.
func (k Keeper) CurrentCount(ctx context.Context, holder, licenseType string) (uint64, error) {
	return k.getActiveLicenseCount(ctx, holder, licenseType)
}

// IterateActiveCounts calls fn with every holder's current active count for
// each license type, until fn returns true.
//
// Order: ActiveLicenseCounts is keyed (holder, license type) with string keys,
// so entries come in ascending byte order of the holder string, and within one
// holder in ascending byte order of the license type id. Every entry of one
// holder therefore comes in one unbroken run, and the order is the same on
// every node. holder is the canonical bech32 string (see above).
//
// Only counts of at least 1 are passed: the module removes a count when it
// drops to zero, and an entry of 0, should one ever be stored, is skipped.
// fn must not write to this module's state.
func (k Keeper) IterateActiveCounts(ctx context.Context, fn func(holder, licenseType string, count uint64) (stop bool)) error {
	return k.ActiveLicenseCounts.Walk(ctx, nil, func(key collections.Pair[string, string], count uint64) (bool, error) {
		if count == 0 {
			return false, nil
		}
		return fn(key.K1(), key.K2(), count), nil
	})
}

// IterateActiveLicenses calls fn with each of holder's active licenses of
// licenseType, in ascending license id order, until fn returns true. It walks
// the ActiveLicensesByHolder index under (holder, licenseType) and reads each
// License; revoked licenses are not in that index and are never passed. An
// index entry whose License is missing is reported as an error rather than
// skipped. holder is the canonical bech32 string (see above). fn must not
// write to this module's state.
//
// A network's own code uses it to look at the licenses themselves, for
// example whether an operator holds an active license of a type with a given
// start date.
func (k Keeper) IterateActiveLicenses(ctx context.Context, holder, licenseType string, fn func(license types.License) (stop bool)) error {
	rng := collections.NewSuperPrefixedTripleRange[string, string, uint64](holder, licenseType)
	return k.ActiveLicensesByHolder.Walk(ctx, rng, func(key collections.Triple[string, string, uint64]) (bool, error) {
		l, found, err := k.GetLicense(ctx, key.K3())
		if err != nil {
			return true, err
		}
		if !found {
			return true, fmt.Errorf("active license index names license %d of %s held by %s, which is not stored", key.K3(), licenseType, holder)
		}
		return fn(l), nil
	})
}
