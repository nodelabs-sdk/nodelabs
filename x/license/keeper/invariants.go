package keeper

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// CheckInvariants runs every consistency check over the module's denormalized
// state and reports all problems rather than stopping at the first.
//
// Like x/network's checks, these are plain error-returning methods rather
// than sdk.Invariant: that machinery is deprecated along with x/crisis.
func (k Keeper) CheckInvariants(ctx context.Context) error {
	var problems []string
	for _, check := range []func(context.Context) error{
		k.CheckActiveLicenseCounts,
		k.CheckVoteWeights,
		k.CheckLicenseHolds,
		k.CheckUnreleasedLicenseHolds,
	} {
		if err := check(ctx); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}

// CheckVoteWeights recomputes every holder's vote weight and the capped total
// from ActiveLicenseCounts and the vote settings, and compares them with what
// is stored: each holder's weight, no stored weight for a holder that should
// have none (zero weights are not stored), and the total. These are what
// x/distro reads as the license group's voting weight.
func (k Keeper) CheckVoteWeights(ctx context.Context) error {
	s, err := k.GetVoteSettings(ctx)
	if err != nil {
		return fmt.Errorf("vote weights: reading settings: %w", err)
	}
	computed, wantTotal, err := k.computeVoteWeights(ctx, s)
	if err != nil {
		return fmt.Errorf("vote weights: recomputing: %w", err)
	}
	want := make(map[string]uint64, len(computed))
	for _, hw := range computed {
		want[hw.holder] = hw.weight
	}

	var problems []string
	if err := k.HolderVoteWeights.Walk(ctx, nil, func(holder string, got uint64) (bool, error) {
		if exp, ok := want[holder]; !ok || got != exp {
			problems = append(problems, fmt.Sprintf("\t%s: stored weight %d, counts give %d\n", holder, got, exp))
		}
		delete(want, holder)
		return false, nil
	}); err != nil {
		return fmt.Errorf("vote weights: walking weights: %w", err)
	}
	missing := make([]string, 0, len(want))
	for holder, exp := range want {
		missing = append(missing, fmt.Sprintf("\t%s: no stored weight, counts give %d\n", holder, exp))
	}
	sort.Strings(missing)
	problems = append(problems, missing...)

	gotTotal, err := k.GetTotalCappedVoteWeight(ctx)
	if err != nil {
		return fmt.Errorf("vote weights: reading total: %w", err)
	}
	if gotTotal != wantTotal {
		problems = append(problems, fmt.Sprintf("\ttotal capped vote weight: stored %d, counts give %d\n", gotTotal, wantTotal))
	}

	if len(problems) > 0 {
		return fmt.Errorf("vote weights: %d problem(s):\n%s", len(problems), strings.Join(problems, ""))
	}
	return nil
}

// CheckActiveLicenseCounts verifies every ActiveLicenseCounts entry equals the
// number of ActiveLicensesByHolder entries under its (holder, license type)
// prefix, and that no prefix with entries lacks a count. The counts are what
// x/network's activation limits read, so drift here admits or refuses
// activations wrongly.
func (k Keeper) CheckActiveLicenseCounts(ctx context.Context) error {
	type holderType struct{ holder, typeID string }
	want := make(map[holderType]uint64)
	if err := k.ActiveLicensesByHolder.Walk(ctx, nil, func(key collections.Triple[string, string, uint64]) (bool, error) {
		want[holderType{key.K1(), key.K2()}]++
		return false, nil
	}); err != nil {
		return fmt.Errorf("active license counts: walking index: %w", err)
	}

	var problems []string
	if err := k.ActiveLicenseCounts.Walk(ctx, nil, func(key collections.Pair[string, string], got uint64) (bool, error) {
		ht := holderType{key.K1(), key.K2()}
		if exp := want[ht]; got != exp {
			problems = append(problems, fmt.Sprintf("\t%s/%s: stored count %d, index holds %d\n", ht.holder, ht.typeID, got, exp))
		}
		delete(want, ht)
		return false, nil
	}); err != nil {
		return fmt.Errorf("active license counts: walking counts: %w", err)
	}

	missing := make([]string, 0, len(want))
	for ht, exp := range want {
		missing = append(missing, fmt.Sprintf("\t%s/%s: no stored count, index holds %d\n", ht.holder, ht.typeID, exp))
	}
	sort.Strings(missing)
	problems = append(problems, missing...)

	if len(problems) > 0 {
		return fmt.Errorf("active license counts: %d problem(s):\n%s", len(problems), strings.Join(problems, ""))
	}
	return nil
}

// holdKey is a license hold's key, (holder, license type, hold day), as the
// hold invariants tally it.
type holdKey struct {
	holder, typeID string
	day            uint32
}

// CheckLicenseHolds verifies the hold records against the licenses: every
// hold is well formed and stored under its own (holder, license type, hold
// day), its count equals the number of licenses, active or revoked, carrying
// that key, and every license with a hold day has its hold. HoldReleased reads
// these records, so a missing or wrong one would let a held reward be claimed
// or keep a released one locked.
func (k Keeper) CheckLicenseHolds(ctx context.Context) error {
	want := make(map[holdKey]uint64)
	if err := k.Licenses.Walk(ctx, nil, func(_ uint64, l types.License) (bool, error) {
		if l.HoldDay != 0 {
			want[holdKey{l.Holder, l.Type, l.HoldDay}]++
		}
		return false, nil
	}); err != nil {
		return fmt.Errorf("license holds: walking licenses: %w", err)
	}

	var problems []string
	if err := k.LicenseHolds.Walk(ctx, nil, func(sk collections.Triple[string, string, uint32], h types.LicenseHold) (bool, error) {
		kk := holdKey{sk.K1(), sk.K2(), sk.K3()}
		name := types.HoldKeyString(kk.holder, kk.typeID, kk.day)
		if h.Holder != kk.holder || h.LicenseTypeId != kk.typeID || h.HoldDay != kk.day {
			problems = append(problems, fmt.Sprintf("\t%s: record names %s\n", name, types.HoldKeyString(h.Holder, h.LicenseTypeId, h.HoldDay)))
		}
		if err := types.ValidateLicenseHold(h); err != nil {
			problems = append(problems, fmt.Sprintf("\t%s: %s\n", name, err))
		}
		if exp := want[kk]; h.Count != exp {
			problems = append(problems, fmt.Sprintf("\t%s: stored count %d, licenses hold %d\n", name, h.Count, exp))
		}
		delete(want, kk)
		return false, nil
	}); err != nil {
		return fmt.Errorf("license holds: walking holds: %w", err)
	}

	missing := make([]string, 0, len(want))
	for kk, exp := range want {
		missing = append(missing, fmt.Sprintf("\t%s: no hold, %d license(s) carry it\n", types.HoldKeyString(kk.holder, kk.typeID, kk.day), exp))
	}
	sort.Strings(missing)
	problems = append(problems, missing...)

	if len(problems) > 0 {
		return fmt.Errorf("license holds: %d problem(s):\n%s", len(problems), strings.Join(problems, ""))
	}
	return nil
}

// CheckUnreleasedLicenseHolds verifies the unreleased index holds exactly the
// holds not released: no entry for a released or missing hold, and no
// unreleased hold without an entry.
func (k Keeper) CheckUnreleasedLicenseHolds(ctx context.Context) error {
	want := make(map[holdKey]struct{})
	if err := k.LicenseHolds.Walk(ctx, nil, func(sk collections.Triple[string, string, uint32], h types.LicenseHold) (bool, error) {
		if !h.Released {
			want[holdKey{sk.K1(), sk.K2(), sk.K3()}] = struct{}{}
		}
		return false, nil
	}); err != nil {
		return fmt.Errorf("unreleased license holds: walking holds: %w", err)
	}

	var problems []string
	if err := k.UnreleasedLicenseHolds.Walk(ctx, nil, func(ik collections.Triple[uint32, string, string]) (bool, error) {
		kk := holdKey{ik.K2(), ik.K3(), ik.K1()}
		if _, ok := want[kk]; !ok {
			problems = append(problems, fmt.Sprintf("\t%s: indexed, but no unreleased hold\n", types.HoldKeyString(kk.holder, kk.typeID, kk.day)))
		}
		delete(want, kk)
		return false, nil
	}); err != nil {
		return fmt.Errorf("unreleased license holds: walking index: %w", err)
	}

	missing := make([]string, 0, len(want))
	for kk := range want {
		missing = append(missing, fmt.Sprintf("\t%s: unreleased, but not indexed\n", types.HoldKeyString(kk.holder, kk.typeID, kk.day)))
	}
	sort.Strings(missing)
	problems = append(problems, missing...)

	if len(problems) > 0 {
		return fmt.Errorf("unreleased license holds: %d problem(s):\n%s", len(problems), strings.Join(problems, ""))
	}
	return nil
}
