package types

import (
	"bytes"
	"fmt"
	"slices"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// validateTallies checks the root tallies, tallies and round records against
// the distributions, votes and candidate roots, as the tally writes them:
//
//   - a tally and its root tallies belong to a round from 1 to its
//     distribution's current one (a reset keeps the ended round's, Q-46),
//     no earlier than the round opened and no later than it was reset; each
//     root tally belongs to a round with a tally, has a candidate root, and has
//     weight in a group the tally had enabled (a root with none is left
//     out);
//   - a tally has approved set exactly when its approved_root is set, and
//     exactly when its round's approved_root is set: then the two roots are
//     the same, the tally has its round's approval height and time, and it
//     names no blocked root or reason. blocked_root is set exactly when
//     blocked_reasons has a reason other than invalid_voter_groups, which is
//     then the only reason. A tally that approved nothing on the current
//     round of a VOTING distribution has its next tally after it;
//   - every round that was approved, an ended one included, has its
//     approving tally and the candidate root of its approved root, which states
//     the date's recorded snapshot height while the approval stands (the
//     current round of a date APPROVED or later), and the root tally of its
//     approved root, which meets every threshold of the tally against the
//     tally's total eligible weights (D-22);
//   - a distribution APPROVED or later matches its approved root
//     (ApprovedRootMismatch): its root is the round's approved root, its
//     halves join to it, and its summary is the candidate root's.
//
// Which rounds have records is checked by validateRoundRecords.
func (gs GenesisState) validateTallies(rounds map[roundKey]DistributionRound) error {
	snapshotHeights := make(map[uint32]int64, len(gs.Snapshots))
	for _, s := range gs.Snapshots {
		snapshotHeights[s.Day] = s.Height
	}
	dists := map[string]map[uint32]Distribution{}
	for _, d := range gs.Distributions {
		if dists[d.DistributionType] == nil {
			dists[d.DistributionType] = map[uint32]Distribution{}
		}
		dists[d.DistributionType][d.Day] = d
	}
	current := func(what, typ string, day, round uint32) (Distribution, error) {
		return roundOfDistribution(dists, what, typ, day, round)
	}
	voted := map[roundKey]map[string]CandidateRoot{}
	for _, r := range gs.CandidateRoots {
		k := roundKey{r.DistributionType, r.Day, r.Round}
		if voted[k] == nil {
			voted[k] = map[string]CandidateRoot{}
		}
		voted[k][string(r.Root)] = r
	}

	tallies := map[roundKey]Tally{}
	for _, t := range gs.Tallies {
		k := roundKey{t.DistributionType, t.Day, t.Round}
		if _, dup := tallies[k]; dup {
			return fmt.Errorf("tally %s %s round %d listed twice", t.DistributionType, DateFromDay(t.Day), t.Round)
		}
		tallies[k] = t
		d, err := current("tally", t.DistributionType, t.Day, t.Round)
		if err != nil {
			return err
		}
		if err := validateTally(t, d, rounds[k]); err != nil {
			return fmt.Errorf("tally %s %s round %d: %w", t.DistributionType, DateFromDay(t.Day), t.Round, err)
		}
	}

	type rootKey struct {
		roundKey
		root string
	}
	rootTallies := map[rootKey]RootTally{}
	for _, t := range gs.RootTallies {
		rk := roundKey{t.DistributionType, t.Day, t.Round}
		k := rootKey{rk, string(t.Root)}
		if _, dup := rootTallies[k]; dup {
			return fmt.Errorf("root tally %s %s round %d root %X listed twice", t.DistributionType, DateFromDay(t.Day), t.Round, t.Root)
		}
		rootTallies[k] = t
		if _, err := current("root tally", t.DistributionType, t.Day, t.Round); err != nil {
			return err
		}
		tally, ok := tallies[rk]
		if !ok {
			return fmt.Errorf("root tally %s %s round %d root %X: no tally for its round", t.DistributionType, DateFromDay(t.Day), t.Round, t.Root)
		}
		if _, ok := voted[rk][string(t.Root)]; !ok {
			return fmt.Errorf("root tally %s %s round %d root %X: no candidate root for its root", t.DistributionType, DateFromDay(t.Day), t.Round, t.Root)
		}
		if err := validateRootTallyAmounts(t, tally.VoterGroups); err != nil {
			return fmt.Errorf("root tally %s %s root %X: %w", t.DistributionType, DateFromDay(t.Day), t.Root, err)
		}
	}

	// In genesis order, not the map's, so the error names the same round
	// every time.
	for _, r := range gs.DistributionRounds {
		if !roundApprovalSet(r) {
			continue
		}
		k := roundKey{r.DistributionType, r.Day, r.Round}
		d := dists[r.DistributionType][r.Day]
		where := fmt.Sprintf("approved round %d of %s %s", r.Round, d.DistributionType, DateFromDay(d.Day))
		// validateDistribution and validateRoundRecords checked the
		// approval's fields; validateTally that a tally of this round names
		// the round's approved root.
		tally, ok := tallies[k]
		if !ok || !tally.Approved {
			return fmt.Errorf("%s has no tally that approved it", where)
		}
		s, ok := voted[k][string(r.ApprovedRoot)]
		if !ok {
			return fmt.Errorf("%s has no candidate root for its approved root", where)
		}
		// A root whose summary states another snapshot height never
		// qualifies (D-5). Compared only for an approval that still stands,
		// the current round of a date APPROVED or later: an upgrade may
		// correct the snapshot of a STALE or WAITING date
		// (Keeper.CorrectSnapshot), after which an approval the date's
		// current round kept from before its uphold, or an ended round's,
		// states the height it was approved at. Neither is paid: a STALE
		// date pays nothing, and once reset it reopens in a new round,
		// whose approval is compared again.
		if r.Round == d.Round && d.Status.ApprovedOrLater() && s.Summary.SnapshotHeight != snapshotHeights[d.Day] {
			return fmt.Errorf("%s states snapshot height %d, not the recorded %d", where, s.Summary.SnapshotHeight, snapshotHeights[d.Day])
		}
		t, ok := rootTallies[rootKey{k, string(r.ApprovedRoot)}]
		if !ok {
			return fmt.Errorf("%s has no root tally for its root", where)
		}
		if !tally.VoterGroups.RootMeets(t) {
			return fmt.Errorf("%s: the approved root's tally does not meet every threshold of its tally", where)
		}
	}
	// The distribution's root, halves and summary against the approved root
	// (Technical reference 3, "Matching the approved root").
	for _, d := range gs.Distributions {
		if !d.Status.ApprovedOrLater() {
			continue
		}
		k := roundKey{d.DistributionType, d.Day, d.Round}
		r := rounds[k]
		var vr *CandidateRoot
		if v, ok := voted[k][string(r.ApprovedRoot)]; ok {
			vr = &v
		}
		if fields := ApprovedRootMismatch(d, r, vr); fields != "" {
			return ErrApprovedRootMismatch.Wrapf("distribution %s %s does not match its approved root (%s)", d.DistributionType, DateFromDay(d.Day), fields)
		}
	}
	return nil
}

// CheckTally is the check genesis validation makes of a tally against its
// distribution and the round record of its round (validateTally), for the
// audit (Technical reference 13, tally_mismatch).
func CheckTally(t Tally, d Distribution, round DistributionRound) error {
	return validateTally(t, d, round)
}

// validateTally checks a tally against its distribution and the round
// record of its round.
func validateTally(t Tally, d Distribution, round DistributionRound) error {
	if t.Height < 1 || t.Time.Before(round.OpenedTime) {
		return fmt.Errorf("height must be at least 1 and time no earlier than the round opened")
	}
	if TimeBefore(round.ResetTime, &t.Time) {
		return fmt.Errorf("recorded after its round was reset")
	}
	if err := validateTallyVoterGroups(t.VoterGroups); err != nil {
		return err
	}
	invalid := slices.Contains(t.BlockedReasons, TallyInvalidVoterGroups)
	for i, reason := range t.BlockedReasons {
		if !slices.Contains(tallyBlockedReasons, reason) && !IsSummaryCheckReasonName(reason) {
			return fmt.Errorf("blocked reason %q is not one a tally gives", reason)
		}
		if slices.Contains(t.BlockedReasons[:i], reason) {
			return fmt.Errorf("blocked reason %q is listed twice", reason)
		}
	}
	if invalid && len(t.BlockedReasons) != 1 {
		return fmt.Errorf("%s is the only reason when it is given", TallyInvalidVoterGroups)
	}
	if !invalid && !t.VoterGroups.followRule() {
		return fmt.Errorf("%s is not given, but its voter groups break the voter-group rule: some group enabled, each enabled group's threshold in (0.5, 1]", TallyInvalidVoterGroups)
	}
	if (len(t.ApprovedRoot) != 0 && len(t.ApprovedRoot) != merkle.WordSize) || (len(t.BlockedRoot) != 0 && len(t.BlockedRoot) != merkle.WordSize) {
		return fmt.Errorf("approved_root and blocked_root are %d bytes when set", merkle.WordSize)
	}
	if blocked := len(t.BlockedReasons) > 0 && !invalid; blocked != (len(t.BlockedRoot) != 0) {
		return fmt.Errorf("blocked_root is set exactly when blocked_reasons has a reason other than %s", TallyInvalidVoterGroups)
	}
	if t.Approved != (len(t.ApprovedRoot) != 0) {
		return fmt.Errorf("approved is set exactly when approved_root is")
	}
	if t.Approved {
		if len(t.BlockedRoot) != 0 || len(t.BlockedReasons) != 0 {
			return fmt.Errorf("approved, with a blocked root or reason")
		}
		// A distribution that is not APPROVED has a round record with
		// approved_height 0, and the tally's height is at least 1, so the
		// height covers its status.
		if t.Height != round.ApprovedHeight || round.ApprovedTime == nil || !t.Time.Equal(*round.ApprovedTime) {
			return fmt.Errorf("approved, but is not its round's approval")
		}
		if !bytes.Equal(t.ApprovedRoot, round.ApprovedRoot) {
			return fmt.Errorf("approved_root %X is not its round's approved_root %X", t.ApprovedRoot, round.ApprovedRoot)
		}
		return nil
	}
	if roundApprovalSet(round) {
		return fmt.Errorf("approved nothing, but its round was approved")
	}
	if t.Round != d.Round || d.Status != StatusVoting {
		// An ended round, or one an uphold made stale: its next tally is no
		// longer due.
		return nil
	}
	// A tally that approves nothing sets the next tally at least a minute
	// later.
	if d.NextTallyTime == nil || !d.NextTallyTime.After(t.Time) {
		return fmt.Errorf("approved nothing, but its distribution's next tally is not after it")
	}
	return nil
}

// tallyBlockedReasons are the module's own reasons a tally can list, in
// the order of its checks. The reasons of the network's summary check come
// after TallyLimitUnavailable, in the order the check gave them, in place of
// TallySummaryCheckUnavailable when the check runs (Technical reference
// 8.4).
var tallyBlockedReasons = []string{
	TallyInvalidVoterGroups, TallyCandidateRootMismatch, TallyWrongSnapshotHeight, TallyWrongTreeFormat,
	TallyWrongAlgorithm, TallyAllocationExceeded, TallyLimitUnavailable, TallySummaryCheckUnavailable,
}

// IsTallyBlockedReason reports whether reason is one of the module's own
// reasons a tally gives, and not one of a network's summary check.
func IsTallyBlockedReason(reason string) bool {
	return slices.Contains(tallyBlockedReasons, reason)
}

// validateTallyVoterGroups checks the groups a tally stored: each threshold
// and total eligible weight set and not negative, and the license group's
// cap and weights too.
func validateTallyVoterGroups(g TallyVoterGroups) error {
	if l := g.License; l != nil {
		if !decSetNonNegative(l.Threshold) || !decSetNonNegative(l.TotalEligibleWeight) || !decSetNonNegative(l.MaxWeightPerHolder) {
			return fmt.Errorf("voter_groups.license: threshold, total_eligible_weight and max_weight_per_holder must be set and not negative")
		}
		for _, w := range l.Weights {
			if w.LicenseType == "" || !decSetNonNegative(w.Weight) {
				return fmt.Errorf("voter_groups.license: each weight names a license type and is not negative")
			}
		}
	}
	for _, ng := range []struct {
		name string
		g    *TallyVoterGroup
	}{{"validator", g.Validator}, {"stakeholder", g.Stakeholder}, {"trusted_operator", g.TrustedOperator}} {
		if ng.g == nil {
			continue
		}
		if !decSetNonNegative(ng.g.Threshold) || ng.g.TotalEligibleWeight.IsNil() || ng.g.TotalEligibleWeight.IsNegative() {
			return fmt.Errorf("voter_groups.%s: threshold and total_eligible_weight must be set and not negative", ng.name)
		}
	}
	return nil
}

// followRule reports whether the groups a tally stored follow the parts of
// the voter-group rule (D-121, D-156) a tally keeps: some group is enabled,
// and each enabled group's threshold is in (0.5, 1]. A tally the rule held
// back gives invalid_voter_groups.
func (g TallyVoterGroups) followRule() bool {
	if !g.Any() {
		return false
	}
	if g.License != nil && !ThresholdInRange(g.License.Threshold) {
		return false
	}
	for _, v := range []*TallyVoterGroup{g.Validator, g.Stakeholder, g.TrustedOperator} {
		if v != nil && !ThresholdInRange(v.Threshold) {
			return false
		}
	}
	return true
}

func decSetNonNegative(d math.LegacyDec) bool { return !d.IsNil() && !d.IsNegative() }

// validateRootTallyAmounts checks a root tally's counts and weights: at least
// one vote, every weight set and not negative, no more trusted operators
// than votes, no weight in a group the tally had disabled, and some weight
// in one it had enabled.
func validateRootTallyAmounts(t RootTally, g TallyVoterGroups) error {
	if t.VoteCount == 0 {
		return fmt.Errorf("a root tally has at least one counted vote")
	}
	if t.LicenseWeight.IsNil() || t.LicenseWeight.IsNegative() {
		return fmt.Errorf("weights must be set and not negative")
	}
	for _, a := range []math.Int{t.ValidatorWeight, t.StakeholderWeight, t.TrustedOperatorWeight} {
		if a.IsNil() || a.IsNegative() {
			return fmt.Errorf("weights must be set and not negative")
		}
	}
	if t.TrustedOperatorWeight.GT(math.NewInt(int64(t.VoteCount))) {
		return fmt.Errorf("more trusted operators than votes")
	}
	if (g.License == nil && !t.LicenseWeight.IsZero()) || (g.Validator == nil && !t.ValidatorWeight.IsZero()) ||
		(g.Stakeholder == nil && !t.StakeholderWeight.IsZero()) || (g.TrustedOperator == nil && !t.TrustedOperatorWeight.IsZero()) {
		return fmt.Errorf("weight in a voter group its tally had disabled")
	}
	if !g.HasWeight(t) {
		return fmt.Errorf("no weight in any voter group its tally had enabled: such a root is left out")
	}
	return nil
}

func intEqual(a, b math.Int) bool {
	if a.IsNil() || b.IsNil() {
		return a.IsNil() == b.IsNil()
	}
	return a.Equal(b)
}

// SummaryEqual reports whether two summaries carry the same values, field
// by field, the reward denomination and the order of the reward-type totals
// included: a distribution's summary is copied from its approved root's
// candidate root at approval, so the two are the same. Genesis does not compare
// a record's denomination with the coded reward_denom, because an upgrade
// that changes the denomination leaves earlier records in the old one, and
// a claim on them fails (D-146, ErrWrongRewardDenom).
func SummaryEqual(a, b DistributionSummary) bool {
	if a.RewardCount != b.RewardCount || a.RewardDenom != b.RewardDenom || !intEqual(a.RewardTotal, b.RewardTotal) ||
		a.Algorithm != b.Algorithm || a.SnapshotHeight != b.SnapshotHeight || a.TreeFormat != b.TreeFormat ||
		a.SummaryLeafCount != b.SummaryLeafCount || len(a.RewardTypeTotals) != len(b.RewardTypeTotals) {
		return false
	}
	for i := range a.RewardTypeTotals {
		if a.RewardTypeTotals[i].RewardType != b.RewardTypeTotals[i].RewardType || !intEqual(a.RewardTypeTotals[i].Amount, b.RewardTypeTotals[i].Amount) {
			return false
		}
	}
	return true
}
