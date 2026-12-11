package types

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math/big"
	"sort"
	"strings"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// GroupsInForce returns the voter groups and thresholds the parameters hold:
// what a tally reads and records (D-120). The trusted group is recorded by
// its enabled flag and threshold; its members' number is its eligible total.
func GroupsInForce(g VoterGroups) VoterGroupsInForce {
	return VoterGroupsInForce{
		LicenseGroup:     g.License,
		ValidatorGroup:   g.Validator,
		TrustedGroup:     g.Trusted,
		StakeholderGroup: g.Stakeholder,
	}
}

// EligibleTotals are each voter group's eligible total at a tally, as the
// tally record stores them.
type EligibleTotals struct {
	LicenseWeight, ValidatorPower, Stake math.Int
	TrustedMemberCount                   uint64
}

// Eligible returns the record's eligible totals.
func (r TallyRecord) Eligible() EligibleTotals {
	return EligibleTotals{
		LicenseWeight: r.EligibleLicenseWeight, ValidatorPower: r.EligibleValidatorPower,
		Stake: r.EligibleStake, TrustedMemberCount: r.TrustedMemberCount,
	}
}

// SetEligible stores e as the record's eligible totals.
func (r *TallyRecord) SetEligible(e EligibleTotals) {
	r.EligibleLicenseWeight, r.EligibleValidatorPower = e.LicenseWeight, e.ValidatorPower
	r.EligibleStake, r.TrustedMemberCount = e.Stake, e.TrustedMemberCount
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
// threshold against the eligible totals (D-22). An enabled group whose
// threshold is outside (0.5, 1], 0 included, is never met: it stays
// enabled and blocks the root (D-155). It does not look at the snapshot
// height or at whether the groups are otherwise valid; the tally checks
// those first.
func RootMeetsGroups(rt RootTally, eligible EligibleTotals, g VoterGroupsInForce) bool {
	return groupMet(g.LicenseGroup, rt.LicenseWeight, eligible.LicenseWeight) &&
		groupMet(g.ValidatorGroup, rt.ValidatorPower, eligible.ValidatorPower) &&
		groupMet(g.TrustedGroup, math.NewIntFromUint64(rt.TrustedVotes), math.NewIntFromUint64(eligible.TrustedMemberCount)) &&
		groupMet(g.StakeholderGroup, rt.Stake, eligible.Stake)
}

// groupMet reports whether one group lets a root through: a disabled group
// always does; an enabled one only with a threshold in (0.5, 1] (D-155) that
// total meets against eligible.
func groupMet(g VoterGroup, total, eligible math.Int) bool {
	if !g.Enabled {
		return true
	}
	return ThresholdInRange(g.Threshold) && MeetsThreshold(total, eligible, g.Threshold)
}

// ValidateGroupsInForce checks recorded groups as the parameters would have
// had them: the voter-group rule and each group's threshold, in (0.5, 1]
// while enabled and 0 while disabled (D-156). A tally records the result as
// groups_valid, so the two agree. The trusted members are not part of the
// record.
func ValidateGroupsInForce(g VoterGroupsInForce) error {
	return ValidateVoterGroupSettings(VoterGroups{
		License: g.LicenseGroup, Validator: g.ValidatorGroup,
		Stakeholder: g.StakeholderGroup, Trusted: g.TrustedGroup,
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
	return fmt.Sprintf("%s:votes=%d,license_weight=%s,validator_power=%s,trusted_votes=%d,stake=%s",
		hex.EncodeToString(rt.Root), rt.Votes, rt.LicenseWeight, rt.ValidatorPower, rt.TrustedVotes, rt.Stake)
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
	rest := RootTally{LicenseWeight: math.ZeroInt(), ValidatorPower: math.ZeroInt(), Stake: math.ZeroInt()}
	for _, r := range s[MaxEventRoots:] {
		rest.Votes += r.Votes
		rest.TrustedVotes += r.TrustedVotes
		rest.LicenseWeight = rest.LicenseWeight.Add(r.LicenseWeight)
		rest.ValidatorPower = rest.ValidatorPower.Add(r.ValidatorPower)
		rest.Stake = rest.Stake.Add(r.Stake)
	}
	return strings.Join(parts, ";"), fmt.Sprintf("others(%d):votes=%d,license_weight=%s,validator_power=%s,trusted_votes=%d,stake=%s",
		len(s)-MaxEventRoots, rest.Votes, rest.LicenseWeight, rest.ValidatorPower, rest.TrustedVotes, rest.Stake)
}

// JoinsTo reports whether summaryRoot and rewardsRoot are 32-byte words whose
// join is root.
func JoinsTo(summaryRoot, rewardsRoot, root []byte) bool {
	if len(summaryRoot) != HashBytes || len(rewardsRoot) != HashBytes || len(root) != HashBytes {
		return false
	}
	var sr, rr merkle.Word
	copy(sr[:], summaryRoot)
	copy(rr[:], rewardsRoot)
	j := merkle.Join(sr, rr)
	return bytes.Equal(j[:], root)
}

// VotedRootMismatch names the fields of a voted root that differ from the
// key it is stored under (type, date, round, root), plus "join" when its
// summary and rewards roots do not join to the root, or returns "".
func VotedRootMismatch(distributionType string, day, round uint32, root []byte, r VotedRoot) string {
	var fields []string
	if r.DistributionType != distributionType {
		fields = append(fields, "distribution_type")
	}
	if r.Day != day {
		fields = append(fields, "day")
	}
	if r.Round != round {
		fields = append(fields, "round")
	}
	if !bytes.Equal(r.Root, root) {
		fields = append(fields, "root")
	}
	if !JoinsTo(r.SummaryRoot, r.RewardsRoot, root) {
		fields = append(fields, "join")
	}
	return strings.Join(fields, ",")
}
