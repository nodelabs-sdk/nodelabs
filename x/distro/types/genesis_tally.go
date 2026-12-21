package types

import (
	"bytes"
	"fmt"

	"cosmossdk.io/math"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// validateTallies checks the root tallies, tally records and round records
// against the distributions, votes and voted roots, as the tally writes them:
//
//   - a tally record and its root tallies belong to a round from 1 to its
//     distribution's current one (a reset keeps the ended round's, Q-46),
//     no earlier than the round opened and no later than it was reset; the
//     root tallies are those of the record (one per root it counted, their
//     votes adding up to the votes it counted) and each root has a voted
//     root;
//   - a record that approved is its round's approval: the same height and
//     time as the round record's; a round that was approved has one. One
//     that did not approve belongs to a round not approved, and if that is
//     the current round of a VOTING distribution, its next tally is after
//     it;
//   - every round that was approved, an ended one included, has its
//     approving record and the voted root of its approved root, which
//     states the date's recorded snapshot height while the approval stands
//     (the current round of a date APPROVED or later), and repeats in its
//     approved tally
//     the approving record, the approved root's tally, which meets every
//     enabled group (D-22), and the trusted members with those who voted
//     for the root; a distribution that carries its current round's
//     approval (APPROVED or later, or STALE from APPROVED) carries the voted
//     root's values. Which rounds have records is checked by
//     validateRoundRecords.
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
	voted := map[roundKey]map[string]VotedRoot{}
	for _, r := range gs.VotedRoots {
		k := roundKey{r.DistributionType, r.Day, r.Round}
		if voted[k] == nil {
			voted[k] = map[string]VotedRoot{}
		}
		voted[k][string(r.Root)] = r
	}

	records := map[roundKey]TallyRecord{}
	for _, r := range gs.TallyRecords {
		k := roundKey{r.DistributionType, r.Day, r.Round}
		if _, dup := records[k]; dup {
			return fmt.Errorf("tally record %s %s round %d listed twice", r.DistributionType, DateFromDay(r.Day), r.Round)
		}
		records[k] = r
		d, err := current("tally record", r.DistributionType, r.Day, r.Round)
		if err != nil {
			return err
		}
		if err := validateTallyRecord(r, d, rounds[k]); err != nil {
			return fmt.Errorf("tally record %s %s round %d: %w", r.DistributionType, DateFromDay(r.Day), r.Round, err)
		}
	}

	type tallyKey struct {
		roundKey
		root string
	}
	tallies := map[tallyKey]RootTally{}
	votesByRound := map[roundKey]uint64{}
	rootsByRound := map[roundKey]uint64{}
	for _, t := range gs.RootTallies {
		rk := roundKey{t.DistributionType, t.Day, t.Round}
		k := tallyKey{rk, string(t.Root)}
		if _, dup := tallies[k]; dup {
			return fmt.Errorf("root tally %s %s round %d root %X listed twice", t.DistributionType, DateFromDay(t.Day), t.Round, t.Root)
		}
		tallies[k] = t
		if _, err := current("root tally", t.DistributionType, t.Day, t.Round); err != nil {
			return err
		}
		if _, ok := records[rk]; !ok {
			return fmt.Errorf("root tally %s %s round %d root %X: no tally record for its round", t.DistributionType, DateFromDay(t.Day), t.Round, t.Root)
		}
		if _, ok := voted[rk][string(t.Root)]; !ok {
			return fmt.Errorf("root tally %s %s round %d root %X: no voted root for its root", t.DistributionType, DateFromDay(t.Day), t.Round, t.Root)
		}
		if err := validateRootTallyAmounts(t); err != nil {
			return fmt.Errorf("root tally %s %s root %X: %w", t.DistributionType, DateFromDay(t.Day), t.Root, err)
		}
		votesByRound[rk] += t.Votes
		rootsByRound[rk]++
	}
	for k, r := range records {
		if r.VotesCounted != votesByRound[k] || r.Roots != rootsByRound[k] {
			return fmt.Errorf("tally record %s %s round %d counts %d votes for %d roots, its root tallies %d votes for %d roots",
				k.typ, DateFromDay(k.day), k.round, r.VotesCounted, r.Roots, votesByRound[k], rootsByRound[k])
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
		// approval's fields. A record of this round that approved nothing
		// was refused above.
		rec, ok := records[k]
		if !ok {
			return fmt.Errorf("%s has no tally record that approved it", where)
		}
		s, ok := voted[k][string(r.ApprovedRoot)]
		if !ok {
			return fmt.Errorf("%s has no voted root for its approved root", where)
		}
		if r.Round == d.Round && carriesApproval(d, r) {
			if !bytes.Equal(s.SummaryRoot, d.SummaryRoot) || !bytes.Equal(s.RewardsRoot, d.RewardsRoot) || !summaryEqual(s.Summary, d.Summary) {
				return fmt.Errorf("%s does not carry its voted root's values", where)
			}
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
		t, ok := tallies[tallyKey{k, string(r.ApprovedRoot)}]
		if !ok {
			return fmt.Errorf("%s has no root tally for its root", where)
		}
		if err := validateApprovedTally(*r.ApprovedTally, rec, t); err != nil {
			return fmt.Errorf("round record of %s: %w", where, err)
		}
	}
	return nil
}

// validateTallyRecord checks a tally record against its distribution and the
// round record of its round.
func validateTallyRecord(r TallyRecord, d Distribution, round DistributionRound) error {
	if r.Height < 1 || r.Time.Before(round.OpenedTime) {
		return fmt.Errorf("height must be at least 1 and time no earlier than the round opened")
	}
	if round.ResetHeight != 0 && r.Time.After(round.ResetTime) {
		return fmt.Errorf("recorded after its round was reset")
	}
	if err := validateEligible(r.Eligible()); err != nil {
		return err
	}
	// Every tally records all four groups: the configuration it read has
	// them all (D-202), and so did every earlier one, whose groups were
	// always written. A record without one is refused before anything reads
	// its groups.
	if err := r.Groups.CheckDefined(); err != nil {
		return fmt.Errorf("its groups: %w", err)
	}
	if got := ValidateVoterGroupSettings(r.Groups) == nil; got != r.GroupsValid {
		return fmt.Errorf("groups_valid is %t but the recorded groups say %t", r.GroupsValid, got)
	}
	if r.Approved {
		if !r.GroupsValid {
			return fmt.Errorf("approved with invalid groups")
		}
		// A distribution that is not APPROVED has a round record with
		// approved_height 0, and the record's height is at least 1, so the
		// height covers its status.
		if r.Height != round.ApprovedHeight || !r.Time.Equal(round.ApprovedTime) {
			return fmt.Errorf("approved, but is not its round's approval")
		}
		return nil
	}
	if roundApprovalSet(round) {
		return fmt.Errorf("approved nothing, but its round was approved")
	}
	if r.Round != d.Round || d.Status != StatusVoting {
		// An ended round, or one an uphold made stale: its next tally is no
		// longer due.
		return nil
	}
	// A tally that approves nothing sets the next tally at least a minute
	// later.
	if !d.NextTallyTime.After(r.Time) {
		return fmt.Errorf("approved nothing, but its distribution's next tally is not after it")
	}
	return nil
}

// validateApprovedTally checks a round record's approved tally against the
// approving tally record and the approved root's tally.
func validateApprovedTally(a ApprovedTally, rec TallyRecord, t RootTally) error {
	if !tallyRecordEqual(a.Tally, rec) {
		return fmt.Errorf("does not repeat the approving tally record")
	}
	if !rootTallyEqual(a.RootTally, t) {
		return fmt.Errorf("does not repeat the approved root's tally")
	}
	if !RootMeetsGroups(a.RootTally, a.Tally.Eligible(), a.Tally.Groups) {
		return fmt.Errorf("the approved root's tally does not meet every enabled group")
	}
	if uint64(len(a.TrustedMembers)) != a.Tally.TrustedMemberCount {
		return fmt.Errorf("trusted_members lists %d members, the eligible total is %d", len(a.TrustedMembers), a.Tally.TrustedMemberCount)
	}
	set := make(map[string]bool, len(a.TrustedMembers))
	for _, m := range a.TrustedMembers {
		if err := accesstypes.ValidateCanonicalAddress("trusted_members member", m); err != nil {
			return err
		}
		if set[m] {
			return fmt.Errorf("trusted_members lists %s twice", m)
		}
		set[m] = true
	}
	seen := map[string]bool{}
	for _, m := range a.TrustedVoters {
		if !set[m] || seen[m] {
			return fmt.Errorf("trusted_voters names %s, which is not a member or is listed twice", m)
		}
		seen[m] = true
	}
	if uint64(len(a.TrustedVoters)) != a.RootTally.TrustedVotes {
		return fmt.Errorf("trusted_voters names %d members, the root's tally counts %d", len(a.TrustedVoters), a.RootTally.TrustedVotes)
	}
	return nil
}

func validateEligible(e EligibleTotals) error {
	if e.LicenseWeight.IsNil() || e.LicenseWeight.IsNegative() {
		return fmt.Errorf("eligible totals must be set and not negative")
	}
	for _, a := range []math.Int{e.ValidatorPower, e.Stake} {
		if a.IsNil() || a.IsNegative() {
			return fmt.Errorf("eligible totals must be set and not negative")
		}
	}
	return nil
}

func validateRootTallyAmounts(t RootTally) error {
	if t.Votes == 0 {
		return fmt.Errorf("a root tally has at least one counted vote")
	}
	if t.LicenseWeight.IsNil() || t.LicenseWeight.IsNegative() {
		return fmt.Errorf("totals must be set and not negative")
	}
	for _, a := range []math.Int{t.ValidatorPower, t.Stake} {
		if a.IsNil() || a.IsNegative() {
			return fmt.Errorf("totals must be set and not negative")
		}
	}
	if t.TrustedVotes > t.Votes {
		return fmt.Errorf("more trusted votes than votes")
	}
	return nil
}

func intEqual(a, b math.Int) bool {
	if a.IsNil() || b.IsNil() {
		return a.IsNil() == b.IsNil()
	}
	return a.Equal(b)
}

func decEqual(a, b math.LegacyDec) bool {
	if a.IsNil() || b.IsNil() {
		return (a.IsNil() || a.IsZero()) && (b.IsNil() || b.IsZero())
	}
	return a.Equal(b)
}

func groupEqual(a, b *VoterGroup) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Enabled == b.Enabled && decEqual(a.Threshold, b.Threshold)
}

func groupsEqual(a, b VoterGroups) bool {
	if a.License == nil || b.License == nil {
		return a.License == nil && b.License == nil &&
			groupEqual(a.Validator, b.Validator) && groupEqual(a.Trusted, b.Trusted) && groupEqual(a.Stakeholder, b.Stakeholder)
	}
	la, lb := a.License.LicenseGroupSettings(), b.License.LicenseGroupSettings()
	if !groupEqual(&la, &lb) ||
		!decEqual(a.License.MaxWeightPerHolder, b.License.MaxWeightPerHolder) || len(a.License.Weights) != len(b.License.Weights) {
		return false
	}
	for i := range a.License.Weights {
		if a.License.Weights[i].LicenseType != b.License.Weights[i].LicenseType || !decEqual(a.License.Weights[i].Weight, b.License.Weights[i].Weight) {
			return false
		}
	}
	return groupEqual(a.Validator, b.Validator) && groupEqual(a.Trusted, b.Trusted) && groupEqual(a.Stakeholder, b.Stakeholder)
}

func tallyRecordEqual(a, b TallyRecord) bool {
	return a.DistributionType == b.DistributionType && a.Day == b.Day && a.Round == b.Round && a.Height == b.Height &&
		a.Time.Equal(b.Time) && decEqual(a.EligibleLicenseWeight, b.EligibleLicenseWeight) &&
		intEqual(a.EligibleValidatorPower, b.EligibleValidatorPower) && intEqual(a.EligibleStake, b.EligibleStake) &&
		a.TrustedMemberCount == b.TrustedMemberCount && groupsEqual(a.Groups, b.Groups) && a.Approved == b.Approved &&
		a.GroupsValid == b.GroupsValid && a.Roots == b.Roots && a.VotesCounted == b.VotesCounted && a.VotesSkipped == b.VotesSkipped
}

func rootTallyEqual(a, b RootTally) bool {
	return a.DistributionType == b.DistributionType && a.Day == b.Day && a.Round == b.Round && bytes.Equal(a.Root, b.Root) &&
		a.Votes == b.Votes && a.TrustedVotes == b.TrustedVotes && decEqual(a.LicenseWeight, b.LicenseWeight) &&
		intEqual(a.ValidatorPower, b.ValidatorPower) && intEqual(a.Stake, b.Stake)
}

// summaryEqual reports whether two summaries carry the same values, the
// reward denomination included: an approved distribution carries its voted
// root's denomination, and an unapproved one none (summaryUnset). Genesis
// does not compare a record's denomination with the coded reward_denom,
// because an upgrade that changes the denomination leaves earlier records in
// the old one, and a claim on them fails (D-146, ErrRewardDenomMismatch).
func summaryEqual(a, b DistributionSummary) bool {
	if a.RewardCount != b.RewardCount || a.RewardDenom != b.RewardDenom || !intEqual(a.RewardTotal, b.RewardTotal) ||
		a.Algorithm != b.Algorithm || a.SnapshotHeight != b.SnapshotHeight || a.TreeFormatVersion != b.TreeFormatVersion ||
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
