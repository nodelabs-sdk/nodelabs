package types

import (
	"crypto/sha256"
	"fmt"
	"math/bits"
	"sort"
	"strings"
)

// CountedType is a license type whose active licenses carry governance
// voting weight, and the weight in units each license carries.
type CountedType struct {
	ID     string
	Weight uint64
}

// VotingConfig is the part of license-weighted governance that is fixed in
// code: which license types count, what each license weighs, and the most
// units one holder can vote with. It is passed to the keeper by the chain's
// app and never stored, so no transaction or proposal can change it. Type ids
// differ between chains, which is why it lives in each app rather than here.
//
// Only a fingerprint is stored (see Fingerprint), so a binary that changes
// these values without an upgrade that rebuilds the capped total is caught
// rather than leaving the total silently wrong.
type VotingConfig struct {
	CountedTypes []CountedType
	// Cap is the per-holder limit on units, across all counted types.
	Cap uint64
}

// Validate rejects a configuration the capped total cannot be kept for.
func (c VotingConfig) Validate() error {
	if len(c.CountedTypes) == 0 {
		return fmt.Errorf("voting config: no counted license types")
	}
	if c.Cap == 0 {
		return fmt.Errorf("voting config: cap must be positive")
	}
	seen := make(map[string]bool, len(c.CountedTypes))
	for _, ct := range c.CountedTypes {
		if ct.ID == "" {
			return fmt.Errorf("voting config: empty license type id")
		}
		if seen[ct.ID] {
			return fmt.Errorf("voting config: duplicate license type %q", ct.ID)
		}
		seen[ct.ID] = true
		if ct.Weight == 0 {
			return fmt.Errorf("voting config: license type %q has zero weight", ct.ID)
		}
	}
	return nil
}

// Counts reports whether typeID is a counted license type.
func (c VotingConfig) Counts(typeID string) bool {
	for _, ct := range c.CountedTypes {
		if ct.ID == typeID {
			return true
		}
	}
	return false
}

// CappedUnits returns the units a holder with the given active-license counts
// votes with: the weighted sum over counted types, limited to Cap. Types not
// counted are ignored. The sum saturates at Cap, so no count can overflow it.
func (c VotingConfig) CappedUnits(counts map[string]uint64) uint64 {
	var units uint64
	for _, ct := range c.CountedTypes {
		hi, lo := bits.Mul64(ct.Weight, counts[ct.ID])
		if hi != 0 || lo >= c.Cap {
			return c.Cap
		}
		units += lo
		if units >= c.Cap {
			return c.Cap
		}
	}
	return units
}

// Fingerprint identifies the configuration. It is stored beside the capped
// total when the total is built, and compared with the running binary's
// configuration by the invariants, the startup guard and the upgrade handler.
// Counted types are sorted so the order they are listed in does not matter.
func (c VotingConfig) Fingerprint() []byte {
	types := append([]CountedType(nil), c.CountedTypes...)
	sort.Slice(types, func(i, j int) bool { return types[i].ID < types[j].ID })
	var b strings.Builder
	b.WriteString("license-voting-config/v1\n")
	for _, ct := range types {
		fmt.Fprintf(&b, "type %q weight %d\n", ct.ID, ct.Weight)
	}
	fmt.Fprintf(&b, "cap %d\n", c.Cap)
	sum := sha256.Sum256([]byte(b.String()))
	return sum[:]
}
