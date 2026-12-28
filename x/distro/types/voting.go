package types

import (
	"math/big"
	"strconv"

	"cosmossdk.io/math"
)

// The voter groups (D-22, D-121, D-154 to D-156, D-176, D-178) are coded
// configuration, Config.voting.groups: a change takes a software upgrade
// and applies from the next tally of every distribution not yet approved
// (D-120). Config.Validate checks them, so a node does not start with groups
// that break the voter-group rule; the tally keeps the rule as a guard and
// approves nothing while it fails.

// thresholdFloor is 0.5: an enabled group's threshold is above it (D-156).
var thresholdFloor = math.LegacyMustNewDecFromStr("0.5")

// MaxLicenseWeight is the largest weight a license type may have, and the
// largest per-holder cap: 10^18. The design gives no upper bound; this one
// keeps every license weight the tally can add up far inside a LegacyDec. A
// holder's weight is at most its active licenses, fewer than 2^64 in all
// since license ids are 64-bit, times 10^18; so a group total, in the
// LegacyDec's integer form (× 10^18), is below 2^64 × 10^36 < 2^184, well
// under the 316 bits a LegacyDec holds.
var MaxLicenseWeight = math.LegacyNewDecFromInt(math.NewIntWithDecimal(1, 18))

// LicenseGroupSettings returns the license group's enabled flag and
// threshold as a VoterGroup, the form every group's rule reads.
func (g LicenseVoterGroup) LicenseGroupSettings() VoterGroup {
	return VoterGroup{Enabled: g.Enabled, Threshold: g.Threshold}
}

// CheckDefined fails, with ErrInvalidConfig naming the value, unless all
// four groups are defined (D-202). A group left out is a nil pointer, which
// is not the same as a disabled one. Every other check of the groups, and
// everything that reads them, runs only after it passes.
func (g VoterGroups) CheckDefined() error {
	switch {
	case g.License == nil:
		return ErrInvalidConfig.Wrap("voting.groups.license is not defined: every network defines all four voter groups, enabled or disabled")
	case g.Validator == nil:
		return ErrInvalidConfig.Wrap("voting.groups.validator is not defined: every network defines all four voter groups, enabled or disabled")
	case g.Stakeholder == nil:
		return ErrInvalidConfig.Wrap("voting.groups.stakeholder is not defined: every network defines all four voter groups, enabled or disabled")
	case g.TrustedOperator == nil:
		return ErrInvalidConfig.Wrap("voting.groups.trusted_operator is not defined: every network defines all four voter groups, enabled or disabled")
	}
	return nil
}

// namedGroups lists the four groups' enabled flags and thresholds by their
// full config path. g must have passed CheckDefined.
func (g VoterGroups) namedGroups() []struct {
	name string
	g    VoterGroup
} {
	return []struct {
		name string
		g    VoterGroup
	}{
		{"voting.groups.license", g.License.LicenseGroupSettings()},
		{"voting.groups.validator", *g.Validator},
		{"voting.groups.stakeholder", *g.Stakeholder},
		{"voting.groups.trusted_operator", *g.TrustedOperator},
	}
}

// ValidateVoterGroups is the voter-group rule (D-121, D-202): all four
// groups are defined (CheckDefined), at least one of them is enabled, and at
// least one enabled group's threshold is above 50%. Then at most one root
// can meet every enabled threshold.
func ValidateVoterGroups(g VoterGroups) error {
	if err := g.CheckDefined(); err != nil {
		return err
	}
	anyEnabled, anyAboveHalf := false, false
	for _, ng := range g.namedGroups() {
		if !ng.g.Enabled {
			continue
		}
		anyEnabled = true
		if !ng.g.Threshold.IsNil() && ng.g.Threshold.GT(thresholdFloor) {
			anyAboveHalf = true
		}
	}
	if !anyEnabled {
		return ErrInvalidConfig.Wrap("voting.groups: no voter group is enabled")
	}
	if !anyAboveHalf {
		return ErrInvalidConfig.Wrap("voting.groups: no enabled voter group has a threshold above 0.5")
	}
	return nil
}

// ValidateVoterGroupSettings checks the four voter groups: the voter-group
// rule first, then each group's threshold (D-156): in (0.5, 1] while the
// group is enabled, 0 while it is disabled. Every failure wraps
// ErrInvalidConfig and names the value. It is the check the tally guards
// with (D-121) and the one invariant and genesis read on a recorded tally;
// it does not look at the license weights (ValidateLicenseWeights).
func ValidateVoterGroupSettings(g VoterGroups) error {
	if err := ValidateVoterGroups(g); err != nil {
		return err
	}
	for _, ng := range g.namedGroups() {
		if err := validateGroup(ng.name, ng.g); err != nil {
			return err
		}
	}
	return nil
}

// validateGroup checks one group's threshold (D-156): an enabled group's is
// in (0.5, 1], a disabled group's is 0, so enabling a group sets its
// threshold and disabling it clears it. 0 is nil or zero: a nil decimal is
// stored and read back as zero, so the two mean the same.
func validateGroup(name string, g VoterGroup) error {
	if !g.Enabled {
		if !ThresholdUnset(g.Threshold) {
			return ErrInvalidConfig.Wrapf("%s is disabled with threshold %s: a disabled group's threshold is 0", name, g.Threshold)
		}
		return nil
	}
	if ThresholdUnset(g.Threshold) {
		return ErrInvalidConfig.Wrapf("%s is enabled with no threshold", name)
	}
	if !ThresholdInRange(g.Threshold) {
		return ErrInvalidConfig.Wrapf("%s.threshold %s outside (0.5, 1]", name, g.Threshold)
	}
	return nil
}

// ValidateLicenseWeights checks the license group's weights and cap
// (Technical reference 5.2): each license_type set and listed once, each
// weight above 0 and at most MaxLicenseWeight, the cap from 0 to
// MaxLicenseWeight (0 for no cap). While the group is enabled at least one
// weight is required; while it is disabled it has no weights and no cap
// (D-202), so a disabled group is only enabled false. Whether each license type
// exists in the License Module is not checked here: it is in that module's
// state (the start-up check logs one that does not). Every failure wraps
// ErrInvalidConfig and names the value.
func ValidateLicenseWeights(g LicenseVoterGroup) error {
	if g.Enabled && len(g.Weights) == 0 {
		return ErrInvalidConfig.Wrap("voting.groups.license.weights: at least one weight is required while the license group is enabled")
	}
	if !g.Enabled {
		if len(g.Weights) != 0 {
			return ErrInvalidConfig.Wrapf("voting.groups.license.weights: the license group is disabled with %d weight(s): a disabled group has none", len(g.Weights))
		}
		if c := g.MaxWeightPerHolder; !c.IsNil() && !c.IsZero() {
			return ErrInvalidConfig.Wrapf("voting.groups.license.max_weight_per_holder: the license group is disabled with a cap of %s: a disabled group has none", c)
		}
		return nil
	}
	seen := make(map[string]struct{}, len(g.Weights))
	for i, w := range g.Weights {
		name := "voting.groups.license.weights[" + strconv.Itoa(i) + "]"
		if w.LicenseType == "" {
			return ErrInvalidConfig.Wrapf("%s.license_type is required", name)
		}
		if _, dup := seen[w.LicenseType]; dup {
			return ErrInvalidConfig.Wrapf("%s.license_type %q is listed more than once", name, w.LicenseType)
		}
		seen[w.LicenseType] = struct{}{}
		if w.Weight.IsNil() || !w.Weight.IsPositive() {
			return ErrInvalidConfig.Wrapf("%s.weight of %q must be above 0", name, w.LicenseType)
		}
		if w.Weight.GT(MaxLicenseWeight) {
			return ErrInvalidConfig.Wrapf("%s.weight of %q is %s, above %s", name, w.LicenseType, w.Weight, MaxLicenseWeight)
		}
	}
	c := g.MaxWeightPerHolder
	if !c.IsNil() && (c.IsNegative() || c.GT(MaxLicenseWeight)) {
		return ErrInvalidConfig.Wrapf("voting.groups.license.max_weight_per_holder %s outside 0-%s", c, MaxLicenseWeight)
	}
	return nil
}

// ThresholdUnset reports whether a threshold is 0: nil or zero.
func ThresholdUnset(t math.LegacyDec) bool { return t.IsNil() || t.IsZero() }

// ThresholdInRange reports whether a threshold is in (0.5, 1], the range of
// an enabled group's. A tally never counts an enabled group with any other
// threshold, 0 included, as met (D-155).
func ThresholdInRange(t math.LegacyDec) bool {
	return !t.IsNil() && t.GT(thresholdFloor) && t.LTE(math.LegacyOneDec())
}

// LicenseWeights is the license group's weights and cap in the form the
// tally adds them up in: each weight and the cap as the integer form of its
// LegacyDec (the value × 10^18). Built once from the config, when the keeper
// is built, and never changed: its big.Int values are shared and must not
// be written.
type LicenseWeights struct {
	byType map[string]*big.Int
	// capRaw is the cap's integer form, or nil for no cap.
	capRaw *big.Int
}

// NewLicenseWeights builds the tally's form of g's weights and cap. g must
// have passed ValidateLicenseWeights.
func NewLicenseWeights(g LicenseVoterGroup) LicenseWeights {
	lw := LicenseWeights{byType: make(map[string]*big.Int, len(g.Weights))}
	for _, w := range g.Weights {
		lw.byType[w.LicenseType] = new(big.Int).Set(w.Weight.BigInt())
	}
	if c := g.MaxWeightPerHolder; !c.IsNil() && c.IsPositive() {
		lw.capRaw = new(big.Int).Set(c.BigInt())
	}
	return lw
}

// AddCount adds count licenses of licenseType to acc, the integer form of a
// holder's uncapped weight: acc += count × weight. A license type with no
// weight adds nothing. The product is exact: an 18-place weight times a
// whole count needs no rounding.
func (lw LicenseWeights) AddCount(acc *big.Int, licenseType string, count uint64) {
	w, ok := lw.byType[licenseType]
	if !ok || count == 0 {
		return
	}
	acc.Add(acc, new(big.Int).Mul(w, new(big.Int).SetUint64(count)))
}

// Capped applies the per-holder cap to raw, a holder's uncapped weight in
// integer form, in place, and returns it (D-27).
func (lw LicenseWeights) Capped(raw *big.Int) *big.Int {
	if lw.capRaw != nil && raw.Cmp(lw.capRaw) > 0 {
		raw.Set(lw.capRaw)
	}
	return raw
}

// DecFromRaw returns the LegacyDec whose integer form is raw. raw is a sum
// of capped license weights, bounded far inside a LegacyDec
// (MaxLicenseWeight).
func DecFromRaw(raw *big.Int) math.LegacyDec {
	return math.LegacyNewDecFromBigIntWithPrec(new(big.Int).Set(raw), math.LegacyPrecision)
}
