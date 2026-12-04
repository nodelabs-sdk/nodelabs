package types

import (
	"math/bits"
)

// MaxLicenseVoteWeight is the largest vote weight a license type may carry.
//
// Weights, holder weights and the capped total are plain uint64s. A holder's
// weight is at most the number of active licenses times this bound, and the
// capped total is at most the uncapped sum over every active license, so none
// of them can overflow while fewer than 2^64 / 1,000,000 (about 1.8 * 10^13)
// licenses are active chain-wide, far beyond what issuance can reach. The
// arithmetic is checked all the same: an overflow fails the transaction with
// ErrVoteWeightOutOfRange instead of wrapping.
const MaxLicenseVoteWeight uint64 = 1_000_000

// DefaultVoteSettings returns no weights and no cap: no license carries vote
// weight, so every holder's weight and the capped total are zero.
func DefaultVoteSettings() VoteSettings {
	return VoteSettings{Weights: []LicenseTypeVoteWeight{}}
}

// Validate checks the settings without reading state: every entry names a
// license type, each type appears once, and each weight is from 1 to
// MaxLicenseVoteWeight. That the named types exist is checked by the caller,
// against state or against the genesis document.
func (s VoteSettings) Validate() error {
	seen := make(map[string]struct{}, len(s.Weights))
	for i, w := range s.Weights {
		if w.LicenseTypeId == "" {
			return ErrInvalidVoteSettings.Wrapf("weight %d: license type id cannot be empty", i)
		}
		if _, dup := seen[w.LicenseTypeId]; dup {
			return ErrInvalidVoteSettings.Wrapf("weight %d: duplicate entry for license type %s", i, w.LicenseTypeId)
		}
		seen[w.LicenseTypeId] = struct{}{}
		if w.Weight == 0 {
			return ErrInvalidVoteSettings.Wrapf("weight %d: license type %s: weight must be at least 1", i, w.LicenseTypeId)
		}
		if w.Weight > MaxLicenseVoteWeight {
			return ErrInvalidVoteSettings.Wrapf("weight %d: license type %s: weight %d exceeds the maximum of %d", i, w.LicenseTypeId, w.Weight, MaxLicenseVoteWeight)
		}
	}
	return nil
}

// WeightOf returns the vote weight of a license type, 0 if it has no entry.
func (s VoteSettings) WeightOf(licenseTypeID string) uint64 {
	for _, w := range s.Weights {
		if w.LicenseTypeId == licenseTypeID {
			return w.Weight
		}
	}
	return 0
}

// WeightMap returns the weights keyed by license type id.
func (s VoteSettings) WeightMap() map[string]uint64 {
	m := make(map[string]uint64, len(s.Weights))
	for _, w := range s.Weights {
		m[w.LicenseTypeId] = w.Weight
	}
	return m
}

// Capped applies the per-holder cap to a holder's weight.
func (s VoteSettings) Capped(weight uint64) uint64 {
	if s.MaxWeightPerHolder != 0 && weight > s.MaxWeightPerHolder {
		return s.MaxWeightPerHolder
	}
	return weight
}

// AddVoteWeight returns a+b, or ErrVoteWeightOutOfRange.
func AddVoteWeight(a, b uint64) (uint64, error) {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 {
		return 0, ErrVoteWeightOutOfRange.Wrapf("%d + %d", a, b)
	}
	return sum, nil
}

// MulVoteWeight returns a*b, or ErrVoteWeightOutOfRange.
func MulVoteWeight(a, b uint64) (uint64, error) {
	hi, lo := bits.Mul64(a, b)
	if hi != 0 {
		return 0, ErrVoteWeightOutOfRange.Wrapf("%d * %d", a, b)
	}
	return lo, nil
}
