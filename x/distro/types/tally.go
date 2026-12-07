package types

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"sort"
	"strings"

	"cosmossdk.io/math"
)

// GroupsInForce returns the voter groups and thresholds the settings hold:
// what a tally reads and records (D-120). The trusted group is recorded by
// its enabled flag and threshold; its members' number is its eligible total.
func GroupsInForce(p Params) VoterGroupsInForce {
	return VoterGroupsInForce{
		LicenseGroup:     p.LicenseGroup,
		ValidatorGroup:   p.ValidatorGroup,
		TrustedGroup:     VoterGroup{Enabled: p.TrustedGroup.Enabled, Threshold: p.TrustedGroup.Threshold},
		StakeholderGroup: p.StakeholderGroup,
	}
}

// decimalScale is 10^18, the scale of a LegacyDec's integer form.
var decimalScale = new(big.Int).Exp(big.NewInt(10), big.NewInt(math.LegacyPrecision), nil)

// MeetsThreshold reports whether total meets threshold × eligible, compared
// exactly: a LegacyDec threshold is an integer t over 10^18, so the test is
// total × 10^18 >= t × eligible, in whole numbers with no rounding. A group
// whose eligible total is zero is never met (D-7), and neither is one with
// no threshold.
func MeetsThreshold(total, eligible math.Int, threshold math.LegacyDec) bool {
	if eligible.IsNil() || !eligible.IsPositive() || threshold.IsNil() || !threshold.IsPositive() || total.IsNil() {
		return false
	}
	lhs := new(big.Int).Mul(total.BigInt(), decimalScale)
	rhs := new(big.Int).Mul(threshold.BigInt(), eligible.BigInt())
	return lhs.Cmp(rhs) >= 0
}

// RootMeetsGroups reports whether a root's totals meet every enabled group's
// threshold against the eligible totals (D-22). It does not look at the
// snapshot height or at whether the groups are valid; the tally checks
// those first.
func RootMeetsGroups(rt RootTally, eligible EligibleTotals, g VoterGroupsInForce) bool {
	if g.LicenseGroup.Enabled && !MeetsThreshold(rt.LicenseUnits, eligible.LicenseUnits, g.LicenseGroup.Threshold) {
		return false
	}
	if g.ValidatorGroup.Enabled && !MeetsThreshold(rt.ValidatorPower, eligible.ValidatorPower, g.ValidatorGroup.Threshold) {
		return false
	}
	if g.TrustedGroup.Enabled && !MeetsThreshold(math.NewIntFromUint64(rt.Trusted), math.NewIntFromUint64(eligible.Trusted), g.TrustedGroup.Threshold) {
		return false
	}
	if g.StakeholderGroup.Enabled && !MeetsThreshold(rt.Stake, eligible.Stake, g.StakeholderGroup.Threshold) {
		return false
	}
	return true
}

// ValidateGroupsInForce checks recorded groups as the settings would have
// had them: the voter-group rule and each threshold's range. The trusted
// members are not part of the record.
func ValidateGroupsInForce(g VoterGroupsInForce) error {
	return ValidateVoterGroupSettings(Params{
		LicenseGroup: g.LicenseGroup, ValidatorGroup: g.ValidatorGroup,
		TrustedGroup:     TrustedGroup{Enabled: g.TrustedGroup.Enabled, Threshold: g.TrustedGroup.Threshold},
		StakeholderGroup: g.StakeholderGroup,
	})
}

// GroupSetting is a group's setting as an event shows it: its threshold
// when enabled, "disabled" otherwise.
func GroupSetting(g VoterGroup) string {
	if !g.Enabled {
		return "disabled"
	}
	if g.Threshold.IsNil() {
		return "enabled"
	}
	return g.Threshold.String()
}

// MaxEventRoots is how many roots a tally or approval event lists by name;
// the rest are summed (D-81).
const MaxEventRoots = 10

// RootTotalsString is one root's totals as an event shows them.
func RootTotalsString(rt RootTally) string {
	return fmt.Sprintf("%s:votes=%d,license_units=%s,validator_power=%s,trusted=%d,stake=%s",
		hex.EncodeToString(rt.Root), rt.Votes, rt.LicenseUnits, rt.ValidatorPower, rt.Trusted, rt.Stake)
}

// TopRoots orders roots by votes, most first, then by root bytes, and
// returns the first MaxEventRoots as text, separated by ";", and the rest
// summed in the same form with the root "others" (empty when there are
// none).
func TopRoots(tallies []RootTally) (top, others string) {
	s := append([]RootTally(nil), tallies...)
	sort.SliceStable(s, func(i, j int) bool {
		if s[i].Votes != s[j].Votes {
			return s[i].Votes > s[j].Votes
		}
		return string(s[i].Root) < string(s[j].Root)
	})
	parts := make([]string, 0, min(len(s), MaxEventRoots))
	for i := 0; i < len(s) && i < MaxEventRoots; i++ {
		parts = append(parts, RootTotalsString(s[i]))
	}
	if len(s) <= MaxEventRoots {
		return strings.Join(parts, ";"), ""
	}
	rest := RootTally{LicenseUnits: math.ZeroInt(), ValidatorPower: math.ZeroInt(), Stake: math.ZeroInt()}
	for _, r := range s[MaxEventRoots:] {
		rest.Votes += r.Votes
		rest.Trusted += r.Trusted
		rest.LicenseUnits = rest.LicenseUnits.Add(r.LicenseUnits)
		rest.ValidatorPower = rest.ValidatorPower.Add(r.ValidatorPower)
		rest.Stake = rest.Stake.Add(r.Stake)
	}
	return strings.Join(parts, ";"), fmt.Sprintf("others(%d):votes=%d,license_units=%s,validator_power=%s,trusted=%d,stake=%s",
		len(s)-MaxEventRoots, rest.Votes, rest.LicenseUnits, rest.ValidatorPower, rest.Trusted, rest.Stake)
}
