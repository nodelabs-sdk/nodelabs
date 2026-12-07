package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// GetVoteSettings returns the license vote weights and the per-holder cap.
// Unset settings read as DefaultVoteSettings: no weights and no cap.
func (k Keeper) GetVoteSettings(ctx context.Context) (types.VoteSettings, error) {
	s, err := k.VoteSettings.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return types.DefaultVoteSettings(), nil
	}
	if err != nil {
		return types.VoteSettings{}, err
	}
	if s.Weights == nil {
		s.Weights = []types.LicenseTypeVoteWeight{}
	}
	return s, nil
}

// SetVoteSettings validates and stores new vote settings, then recomputes
// every holder's vote weight and the capped total from the stored counts, in
// the same transaction. Every weighted license type must exist.
//
// The rebuild walks every (holder, license type) count, so its cost grows with
// the number of holders; it runs only from governance (MsgUpdateVoteSettings)
// and genesis.
func (k Keeper) SetVoteSettings(ctx context.Context, s types.VoteSettings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	for i, w := range s.Weights {
		has, err := k.HasLicenseType(ctx, w.LicenseTypeId)
		if err != nil {
			return err
		}
		if !has {
			return types.ErrLicenseTypeNotFound.Wrapf("weight %d: license type %s not found", i, w.LicenseTypeId)
		}
	}
	if err := k.VoteSettings.Set(ctx, s); err != nil {
		return err
	}
	return k.RebuildVoteWeights(ctx)
}

// GetHolderVoteWeight returns a holder's vote weight before the cap: the sum
// over license types of the holder's active count times that type's weight.
// One store read. holder must be the canonical bech32 string, the form every
// write path stores; any other spelling reads as zero.
func (k Keeper) GetHolderVoteWeight(ctx context.Context, holder string) (uint64, error) {
	w, err := k.HolderVoteWeights.Get(ctx, holder)
	if errors.Is(err, collections.ErrNotFound) {
		return 0, nil
	}
	return w, err
}

// GetHolderCappedVoteWeight returns a holder's vote weight capped at the
// per-holder cap. Two store reads: the holder's weight, then the vote settings
// for the cap (skipped when the holder has no weight). With no weights set it
// is zero.
func (k Keeper) GetHolderCappedVoteWeight(ctx context.Context, holder string) (uint64, error) {
	w, err := k.GetHolderVoteWeight(ctx, holder)
	if err != nil || w == 0 {
		return 0, err
	}
	s, err := k.GetVoteSettings(ctx)
	if err != nil {
		return 0, err
	}
	return s.Capped(w), nil
}

// CappedVoteWeightReader reads the vote settings once and returns a function
// giving a holder's capped vote weight in one store read each: the holder's
// weight, capped by the settings read here. Each figure equals
// GetHolderCappedVoteWeight's for as long as the settings are unchanged, so a
// caller that reads many holders in one block, as x/distro's tally does,
// reads the settings once rather than once per holder. The cap rule stays
// here, with the capped total it is summed into. holder is the canonical
// bech32 string, as for GetHolderVoteWeight.
func (k Keeper) CappedVoteWeightReader(ctx context.Context) (func(ctx context.Context, holder string) (uint64, error), error) {
	s, err := k.GetVoteSettings(ctx)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, holder string) (uint64, error) {
		w, err := k.GetHolderVoteWeight(ctx, holder)
		if err != nil {
			return 0, err
		}
		return s.Capped(w), nil
	}, nil
}

// GetTotalCappedVoteWeight returns the sum over every holder of their capped
// vote weight. One store read. With no weights set it is zero.
func (k Keeper) GetTotalCappedVoteWeight(ctx context.Context) (uint64, error) {
	t, err := k.TotalCappedVoteWeight.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return 0, nil
	}
	return t, err
}

// adjustHolderVoteWeight moves a holder's vote weight by one license of
// typeID — up when add is true, down otherwise — and moves the capped total
// by the change in the holder's capped weight. It is called after every write
// to ActiveLicenseCounts, so the weights follow the counts on every issue and
// revoke path, the precompile's included.
//
// s is the current vote settings, read by the caller once per message. Cost
// when typeID carries no weight: nothing. Otherwise two reads and up to two
// writes; the total is not written when the holder's capped weight does not
// move (a holder above the cap).
func (k Keeper) adjustHolderVoteWeight(ctx context.Context, s types.VoteSettings, holder, typeID string, add bool) error {
	w := s.WeightOf(typeID)
	if w == 0 {
		return nil
	}

	before, err := k.GetHolderVoteWeight(ctx, holder)
	if err != nil {
		return err
	}
	var after uint64
	if add {
		if after, err = types.AddVoteWeight(before, w); err != nil {
			return err
		}
	} else {
		// The holder's weight includes this license, so it is at least w;
		// anything less means the stored weights have drifted from the
		// counts.
		if before < w {
			return types.ErrVoteWeightOutOfRange.Wrapf("holder %s: weight %d is below the weight %d of the %s license being removed", holder, before, w, typeID)
		}
		after = before - w
	}
	if after == 0 {
		err = k.HolderVoteWeights.Remove(ctx, holder)
	} else {
		err = k.HolderVoteWeights.Set(ctx, holder, after)
	}
	if err != nil {
		return err
	}

	cappedBefore, cappedAfter := s.Capped(before), s.Capped(after)
	if cappedBefore == cappedAfter {
		return nil
	}
	total, err := k.GetTotalCappedVoteWeight(ctx)
	if err != nil {
		return err
	}
	if cappedAfter > cappedBefore {
		if total, err = types.AddVoteWeight(total, cappedAfter-cappedBefore); err != nil {
			return err
		}
	} else {
		diff := cappedBefore - cappedAfter
		if total < diff {
			return types.ErrVoteWeightOutOfRange.Wrapf("capped total %d is below the %d being removed for holder %s", total, diff, holder)
		}
		total -= diff
	}
	return k.TotalCappedVoteWeight.Set(ctx, total)
}

// holderVoteWeight is one holder's weight before the cap.
type holderVoteWeight struct {
	holder string
	weight uint64
}

// computeVoteWeights derives every non-zero holder weight, in holder key
// order, and the capped total from ActiveLicenseCounts and the given
// settings. It reads state only.
func (k Keeper) computeVoteWeights(ctx context.Context, s types.VoteSettings) ([]holderVoteWeight, uint64, error) {
	weights := s.WeightMap()
	if len(weights) == 0 {
		return nil, 0, nil
	}

	var (
		out   []holderVoteWeight
		cur   holderVoteWeight
		total uint64
	)
	flush := func() error {
		if cur.weight == 0 {
			return nil
		}
		out = append(out, cur)
		var err error
		total, err = types.AddVoteWeight(total, s.Capped(cur.weight))
		return err
	}
	// ActiveLicenseCounts is keyed (holder, license type), so one holder's
	// entries are adjacent and each holder is finished before the next starts.
	if err := k.ActiveLicenseCounts.Walk(ctx, nil, func(key collections.Pair[string, string], n uint64) (bool, error) {
		if key.K1() != cur.holder {
			if err := flush(); err != nil {
				return true, err
			}
			cur = holderVoteWeight{holder: key.K1()}
		}
		w, ok := weights[key.K2()]
		if !ok {
			return false, nil
		}
		add, err := types.MulVoteWeight(n, w)
		if err != nil {
			return true, err
		}
		if cur.weight, err = types.AddVoteWeight(cur.weight, add); err != nil {
			return true, err
		}
		return false, nil
	}); err != nil {
		return nil, 0, err
	}
	if err := flush(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// RebuildVoteWeights recomputes every holder's vote weight and the capped
// total from ActiveLicenseCounts and the stored vote settings, replacing what
// is stored. Only entries that change are written. With no weights set it
// reads no counts: it removes any stored holder weights and sets the total to
// zero.
//
// Cost: one walk of ActiveLicenseCounts (one entry per holder and license
// type held), one walk of HolderVoteWeights, and a write for each holder whose
// weight changed.
func (k Keeper) RebuildVoteWeights(ctx context.Context) error {
	s, err := k.GetVoteSettings(ctx)
	if err != nil {
		return err
	}
	want, total, err := k.computeVoteWeights(ctx, s)
	if err != nil {
		return err
	}

	// Read what is stored before writing anything, so no store iterator is
	// open while the collection is written.
	var stored []holderVoteWeight
	if err := k.HolderVoteWeights.Walk(ctx, nil, func(holder string, w uint64) (bool, error) {
		stored = append(stored, holderVoteWeight{holder, w})
		return false, nil
	}); err != nil {
		return err
	}

	// Both lists are in holder key order: merge them.
	i, j := 0, 0
	for i < len(want) || j < len(stored) {
		switch {
		case j == len(stored) || (i < len(want) && want[i].holder < stored[j].holder):
			if err := k.HolderVoteWeights.Set(ctx, want[i].holder, want[i].weight); err != nil {
				return err
			}
			i++
		case i == len(want) || stored[j].holder < want[i].holder:
			if err := k.HolderVoteWeights.Remove(ctx, stored[j].holder); err != nil {
				return err
			}
			j++
		default:
			if want[i].weight != stored[j].weight {
				if err := k.HolderVoteWeights.Set(ctx, want[i].holder, want[i].weight); err != nil {
					return err
				}
			}
			i++
			j++
		}
	}

	return k.TotalCappedVoteWeight.Set(ctx, total)
}
