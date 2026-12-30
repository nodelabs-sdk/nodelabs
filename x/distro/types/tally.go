package types

import (
	"bytes"
	"math/big"
	"strings"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// EligibleTotals are each voter group's total eligible weight at a tally,
// as the tally works them out before storing the enabled ones in its
// TallyVoterGroups.
type EligibleTotals struct {
	// LicenseWeight is a decimal: license weights are (D-176).
	LicenseWeight         math.LegacyDec
	ValidatorPower, Stake math.Int
	TrustedOperatorCount  uint64
}

// The reasons a tally lists in blocked_reasons (Technical reference 3,
// Tally; Error reference 4): why the root that met every enabled group's
// threshold was not approved, or that the voter groups were invalid. Besides
// these, blocked_reasons holds the reasons the network's summary check gave,
// which have at least two parts separated by dots and should start with the
// network's name (D-198). A reason and an error for the same problem have
// the same name: "wrong" is a value that differs from one the module knows
// is right.
const (
	// TallyInvalidVoterGroups: the voter groups in coded configuration break
	// the voter-group rule (D-121). No root is blocked by name. Renamed from
	// voter_groups_invalid.
	TallyInvalidVoterGroups = "invalid_voter_groups"
	// TallyCandidateRootMismatch: the root's CandidateRoots record is missing, or
	// does not match its key, the current round or the root. Given alone,
	// since the record's summary cannot be trusted.
	TallyCandidateRootMismatch = "candidate_root_mismatch"
	// TallyWrongSnapshotHeight: the root's summary states a snapshot height
	// other than the recorded one (D-5). Renamed from snapshot_mismatch.
	TallyWrongSnapshotHeight = "wrong_snapshot_height"
	// TallyWrongTreeFormat: its summary states an SDK Tree Format version
	// other than the date's under the running code, or the date has none the
	// running code supports (D-173). Renamed from tree_format_mismatch.
	TallyWrongTreeFormat = "wrong_tree_format"
	// TallyWrongAlgorithm: its summary names an algorithm other than the
	// code's for the date (D-194). Renamed from algorithm_mismatch.
	TallyWrongAlgorithm = "wrong_algorithm"
	// TallyAllocationExceeded: its total is over the distribution type's
	// allocation for the date (D-148), as ErrAllocationExceeded. Renamed from
	// over_allocation.
	TallyAllocationExceeded = "allocation_exceeded"
	// TallyLimitUnavailable: the network's limit rules failed or panicked, so
	// there is no allocation to compare with (D-150).
	TallyLimitUnavailable = "limit_unavailable"
	// TallySummaryCheckUnavailable: the network's summary check failed,
	// panicked or gave a reason it does not list, so the root could not be
	// checked (D-150). With TallyLimitUnavailable, both are listed when both
	// fail.
	TallySummaryCheckUnavailable = "summary_check_unavailable"
)

// NewTallyVoterGroups is what a tally stores of the voter groups it used:
// each enabled group with its threshold and total eligible weight, from e.
// A disabled group, or one left out, is unset (nil), never a group of zeros.
func NewTallyVoterGroups(g VoterGroups, e EligibleTotals) TallyVoterGroups {
	var out TallyVoterGroups
	if l := g.License; l != nil && l.Enabled {
		weights := append([]LicenseWeight{}, l.Weights...)
		out.License = &TallyLicenseVoterGroup{
			Threshold: decOrZero(l.Threshold), TotalEligibleWeight: decOrZero(e.LicenseWeight),
			MaxWeightPerHolder: decOrZero(l.MaxWeightPerHolder), Weights: weights,
		}
	}
	group := func(v *VoterGroup, total math.Int) *TallyVoterGroup {
		if v == nil || !v.Enabled {
			return nil
		}
		return &TallyVoterGroup{Threshold: decOrZero(v.Threshold), TotalEligibleWeight: intOrZero(total)}
	}
	out.Validator = group(g.Validator, e.ValidatorPower)
	out.Stakeholder = group(g.Stakeholder, e.Stake)
	out.TrustedOperator = group(g.TrustedOperator, math.NewIntFromUint64(e.TrustedOperatorCount))
	return out
}

// Any reports whether any group is set: an enabled group at the tally.
func (g TallyVoterGroups) Any() bool {
	return g.License != nil || g.Validator != nil || g.Stakeholder != nil || g.TrustedOperator != nil
}

// RootMeets reports whether a root's weights meet the threshold of every
// group set in g, each against that group's total eligible weight (D-22),
// compared exactly. A group whose threshold is outside (0.5, 1], 0 included,
// is never met (D-155), nor is one whose total eligible weight is 0 (D-7).
// With no group set, nothing is met. A disabled group is not set, so it
// does not hold a root back.
func (g TallyVoterGroups) RootMeets(rt RootTally) bool {
	if !g.Any() {
		return false
	}
	if l := g.License; l != nil && !(ThresholdInRange(l.Threshold) && MeetsDecThreshold(rt.LicenseWeight, l.TotalEligibleWeight, l.Threshold)) {
		return false
	}
	for _, c := range []struct {
		g     *TallyVoterGroup
		total math.Int
	}{{g.Validator, rt.ValidatorWeight}, {g.Stakeholder, rt.StakeholderWeight}, {g.TrustedOperator, rt.TrustedOperatorWeight}} {
		if c.g != nil && !(ThresholdInRange(c.g.Threshold) && MeetsThreshold(c.total, c.g.TotalEligibleWeight, c.g.Threshold)) {
			return false
		}
	}
	return true
}

// HasWeight reports whether a root has weight in any group set in g. A root
// with none is left out of the tally's root tallies: it could never be
// approved.
func (g TallyVoterGroups) HasWeight(rt RootTally) bool {
	return (g.License != nil && rt.LicenseWeight.IsPositive()) ||
		(g.Validator != nil && rt.ValidatorWeight.IsPositive()) ||
		(g.Stakeholder != nil && rt.StakeholderWeight.IsPositive()) ||
		(g.TrustedOperator != nil && rt.TrustedOperatorWeight.IsPositive())
}

func decOrZero(d math.LegacyDec) math.LegacyDec {
	if d.IsNil() {
		return math.LegacyZeroDec()
	}
	return d
}

func intOrZero(a math.Int) math.Int {
	if a.IsNil() {
		return math.ZeroInt()
	}
	return a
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
	return scaledMeets(total.BigInt(), eligible.BigInt(), threshold)
}

// MeetsDecThreshold is MeetsThreshold for decimal totals, such as license
// weights (D-176), compared as exactly: with each decimal's integer form
// (the value × 10^18), total >= threshold × eligible is
// total × 10^18 >= threshold × eligible on those integers, in whole numbers
// with no rounding. A zero or nil eligible total is never met (D-7), and
// neither is a nil or non-positive threshold.
func MeetsDecThreshold(total, eligible, threshold math.LegacyDec) bool {
	if eligible.IsNil() || !eligible.IsPositive() || threshold.IsNil() || !threshold.IsPositive() || total.IsNil() {
		return false
	}
	return scaledMeets(total.BigInt(), eligible.BigInt(), threshold)
}

// scaledMeets is the comparison of MeetsThreshold and MeetsDecThreshold:
// total × 10^18 >= threshold's integer form × eligible.
func scaledMeets(total, eligible *big.Int, threshold math.LegacyDec) bool {
	lhs := new(big.Int).Mul(total, decimalScale)
	rhs := new(big.Int).Mul(threshold.BigInt(), eligible)
	return lhs.Cmp(rhs) >= 0
}

// JoinsTo reports whether summaryRoot and rewardsRoot are 32-byte words whose
// join is root.
func JoinsTo(summaryRoot, rewardsRoot, root []byte) bool {
	if len(summaryRoot) != merkle.WordSize || len(rewardsRoot) != merkle.WordSize || len(root) != merkle.WordSize {
		return false
	}
	var sr, rr merkle.Word
	copy(sr[:], summaryRoot)
	copy(rr[:], rewardsRoot)
	j := merkle.Join(sr, rr)
	return bytes.Equal(j[:], root)
}

// CandidateRootMismatch names the fields of a candidate root that differ from the
// key it is stored under (type, date, round, root), plus "join" when its
// summary and rewards roots do not join to the root, or returns "".
func CandidateRootMismatch(distributionType string, day, round uint32, root []byte, r CandidateRoot) string {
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
