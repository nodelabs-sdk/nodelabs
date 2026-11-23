package keeper

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"

	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// VotingConfig returns the keeper's governance voting configuration and
// whether it has one. Without one, license-weighted governance is off.
func (k Keeper) VotingConfig() (types.VotingConfig, bool) {
	if k.voting == nil {
		return types.VotingConfig{}, false
	}
	cfg := *k.voting
	cfg.CountedTypes = append([]types.CountedType(nil), cfg.CountedTypes...)
	return cfg, true
}

// holderCountedCounts reads holder's active-license count for each counted
// type. override, when set, replaces the stored count of one type: the
// maintenance path uses it for the count being written, so the before and
// after units come from one set of reads.
func (k Keeper) holderCountedCounts(ctx context.Context, holder string, overrideType string, override uint64) (map[string]uint64, error) {
	counts := make(map[string]uint64, len(k.voting.CountedTypes))
	for _, ct := range k.voting.CountedTypes {
		if ct.ID == overrideType {
			counts[ct.ID] = override
			continue
		}
		n, err := k.getActiveLicenseCount(ctx, holder, ct.ID)
		if err != nil {
			return nil, err
		}
		counts[ct.ID] = n
	}
	return counts, nil
}

// CappedUnits returns the units holder votes with: their weighted active
// counted licenses, limited to the cap. It is zero for every holder when the
// keeper has no voting configuration. holder must be in the canonical bech32
// form licenses are stored under.
func (k Keeper) CappedUnits(ctx context.Context, holder string) (uint64, error) {
	if k.voting == nil {
		return 0, nil
	}
	counts, err := k.holderCountedCounts(ctx, holder, "", 0)
	if err != nil {
		return 0, err
	}
	return k.voting.CappedUnits(counts), nil
}

// GetCappedVotingTotal returns the stored sum of every holder's capped units,
// the eligible weight of the license tally. An unset total reads as zero.
func (k Keeper) GetCappedVotingTotal(ctx context.Context) (uint64, error) {
	total, err := k.CappedVotingTotal.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return 0, nil
	}
	return total, err
}

// adjustCappedVotingTotal applies the change in holder's capped units caused
// by their count of typeID moving from oldCount to newCount. It is called by
// AddActiveLicenses and removeActiveLicenses after the count is written, once
// per (holder, type) batch. Those two are the incremental writers of
// ActiveLicenseCounts; the only other writer, RebuildActiveLicenseCounts,
// rebuilds the total from scratch afterwards, so the total cannot drift from
// the counts. Only the other counted types' counts are read: one extra read
// per batch with two counted types.
func (k Keeper) adjustCappedVotingTotal(ctx context.Context, holder, typeID string, oldCount, newCount uint64) error {
	if k.voting == nil || !k.voting.Counts(typeID) {
		return nil
	}
	counts, err := k.holderCountedCounts(ctx, holder, typeID, oldCount)
	if err != nil {
		return err
	}
	before := k.voting.CappedUnits(counts)
	counts[typeID] = newCount
	after := k.voting.CappedUnits(counts)
	if before == after {
		// A holder at the cap gains or loses nothing until they cross it.
		return nil
	}

	total, err := k.GetCappedVotingTotal(ctx)
	if err != nil {
		return err
	}
	if after < before {
		if d := before - after; d > total {
			// The holder's units are part of the total, so this is drift. Fail
			// the write rather than wrap around to a huge eligible weight.
			return fmt.Errorf("capped voting total %d is less than the %d units being removed for %s", total, d, holder)
		}
		return k.CappedVotingTotal.Set(ctx, total-(before-after))
	}
	return k.CappedVotingTotal.Set(ctx, total+(after-before))
}

// computeCappedVotingTotal recomputes the capped total from
// ActiveLicenseCounts. The counts are keyed (holder, type), so one walk visits
// each holder's types together.
func (k Keeper) computeCappedVotingTotal(ctx context.Context) (uint64, error) {
	var (
		total   uint64
		holder  string
		counts  map[string]uint64
		started bool
	)
	flush := func() {
		if started {
			total += k.voting.CappedUnits(counts)
		}
	}
	err := k.ActiveLicenseCounts.Walk(ctx, nil, func(key collections.Pair[string, string], n uint64) (bool, error) {
		if !started || key.K1() != holder {
			flush()
			holder, counts, started = key.K1(), make(map[string]uint64), true
		}
		if k.voting.Counts(key.K2()) {
			counts[key.K2()] = n
		}
		return false, nil
	})
	if err != nil {
		return 0, err
	}
	flush()
	return total, nil
}

// RebuildCappedVotingTotal recomputes the capped total from the stored counts
// and records the fingerprint of the configuration it was built under. It is
// the store migration that introduced the total, and is what an upgrade that
// changes the voting configuration must run. Without a voting configuration
// it removes both, so a total built under some earlier configuration is not
// left behind to be read.
func (k Keeper) RebuildCappedVotingTotal(ctx context.Context) error {
	if k.voting == nil {
		if err := k.CappedVotingTotal.Remove(ctx); err != nil {
			return err
		}
		return k.VotingConfigFingerprint.Remove(ctx)
	}
	total, err := k.computeCappedVotingTotal(ctx)
	if err != nil {
		return err
	}
	if err := k.CappedVotingTotal.Set(ctx, total); err != nil {
		return err
	}
	return k.VotingConfigFingerprint.Set(ctx, k.voting.Fingerprint())
}

// CheckVotingConfigFingerprint fails when the capped total was built under a
// different voting configuration than the keeper's (LG-3): the counted types,
// weights or cap were changed in code without an upgrade that ran
// RebuildCappedVotingTotal. It passes trivially without a voting
// configuration.
func (k Keeper) CheckVotingConfigFingerprint(ctx context.Context) error {
	if k.voting == nil {
		return nil
	}
	stored, err := k.VotingConfigFingerprint.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return errorsmod.Wrap(types.ErrVotingConfigMismatch, "no fingerprint is stored: the capped total was never built")
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(stored, k.voting.Fingerprint()) {
		return errorsmod.Wrapf(types.ErrVotingConfigMismatch,
			"stored fingerprint %X, configured %X: the voting configuration changed without a rebuild", stored, k.voting.Fingerprint())
	}
	return nil
}
