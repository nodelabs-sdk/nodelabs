package keeper

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"cosmossdk.io/collections"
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
