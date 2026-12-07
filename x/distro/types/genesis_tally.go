package types

import (
	"bytes"
	"fmt"

	"cosmossdk.io/math"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// validateTallies checks the root tallies, tally records and round records
// against the distributions, votes and root summaries, as the tally writes
// them (stage 4):
//
//   - a tally record and its root tallies belong to a VOTING or APPROVED
//     distribution's current round; the root tallies are those of the
//     record (one per root it counted, their votes adding up to the votes it
//     counted) and each root has a root summary;
//   - a record that approved is the approval of an APPROVED distribution:
//     same root, height and time; one that did not belongs to a VOTING
//     distribution whose next tally is after it;
//   - every APPROVED distribution has its approving record, the root
//     summary of its root, whose values it carries, and a round record;
//   - a round record exists only for an APPROVED distribution's round and
//     repeats its approval, the record's eligible totals and groups, the
//     approved root's tally, which meets every enabled group (D-22), and the
//     trusted set with the members who voted for the root.
func (gs GenesisState) validateTallies() error {
	if gs.LastBlock == nil && (len(gs.TallyRecords) > 0 || len(gs.RootTallies) > 0 || len(gs.DistributionRounds) > 0) {
		return fmt.Errorf("root tallies, tally records and round records need last_block: only a block writes them")
	}
	snapshotHeights := make(map[uint32]int64, len(gs.Snapshots))
	for _, s := range gs.Snapshots {
		snapshotHeights[s.Day] = s.SnapshotHeight
	}
	dists := map[string]map[uint32]Distribution{}
	for _, d := range gs.Distributions {
		if dists[d.DistributionType] == nil {
			dists[d.DistributionType] = map[uint32]Distribution{}
		}
		dists[d.DistributionType][d.Day] = d
	}
	type roundKey struct {
		typ        string
		day, round uint32
	}
	current := func(what, typ string, day, round uint32) (Distribution, error) {
		d, ok := dists[typ][day]
		if !ok {
			return d, fmt.Errorf("%s for %s %s: no such distribution", what, typ, DateFromDay(day))
		}
		if d.Status != StatusVoting && d.Status != StatusApproved {
			return d, fmt.Errorf("%s for %s %s: the distribution is %s, not VOTING or APPROVED", what, typ, DateFromDay(day), d.Status)
		}
		if round != d.Round {
			return d, fmt.Errorf("%s for %s %s is for round %d, not the current round %d", what, typ, DateFromDay(day), round, d.Round)
		}
		return d, nil
	}
	summaries := map[roundKey]map[string]RootSummary{}
	for _, r := range gs.RootSummaries {
		k := roundKey{r.DistributionType, r.Day, r.Round}
		if summaries[k] == nil {
			summaries[k] = map[string]RootSummary{}
		}
		summaries[k][string(r.Root)] = r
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
		if err := gs.validateTallyRecord(r, d); err != nil {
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
		if _, ok := summaries[rk][string(t.Root)]; !ok {
			return fmt.Errorf("root tally %s %s round %d root %X: no root summary for its root", t.DistributionType, DateFromDay(t.Day), t.Round, t.Root)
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

	rounds := map[roundKey]DistributionRound{}
	for _, r := range gs.DistributionRounds {
		k := roundKey{r.DistributionType, r.Day, r.Round}
		if _, dup := rounds[k]; dup {
			return fmt.Errorf("round record %s %s round %d listed twice", r.DistributionType, DateFromDay(r.Day), r.Round)
		}
		rounds[k] = r
		d, ok := dists[r.DistributionType][r.Day]
		if !ok || d.Status != StatusApproved || d.Round != r.Round {
			return fmt.Errorf("round record %s %s round %d: no APPROVED distribution in that round; until reset exists a round record is written only at approval",
				r.DistributionType, DateFromDay(r.Day), r.Round)
		}
	}

	for _, d := range gs.Distributions {
		if d.Status != StatusApproved {
			continue
		}
		k := roundKey{d.DistributionType, d.Day, d.Round}
		where := fmt.Sprintf("approved distribution %s %s", d.DistributionType, DateFromDay(d.Day))
		// A record of this round that approved nothing was refused above:
		// its distribution would have to be VOTING.
		rec, ok := records[k]
		if !ok {
			return fmt.Errorf("%s has no tally record that approved it", where)
		}
		s, ok := summaries[k][string(d.Root)]
		if !ok {
			return fmt.Errorf("%s has no root summary for its root", where)
		}
		if !bytes.Equal(s.SummaryRoot, d.SummaryRoot) || !bytes.Equal(s.RewardsRoot, d.RewardsRoot) || !summaryEqual(s.Summary, d.Summary) {
			return fmt.Errorf("%s does not carry its root summary's values", where)
		}
		// A root whose summary states another snapshot height never
		// qualifies (D-5).
		if s.Summary.SnapshotHeight != snapshotHeights[d.Day] {
			return fmt.Errorf("%s states snapshot height %d, not the recorded %d", where, s.Summary.SnapshotHeight, snapshotHeights[d.Day])
		}
		r, ok := rounds[k]
		if !ok {
			return fmt.Errorf("%s has no round record", where)
		}
		t, ok := tallies[tallyKey{k, string(d.Root)}]
		if !ok {
			return fmt.Errorf("%s has no root tally for its root", where)
		}
		if err := validateRoundRecord(r, d, rec, t); err != nil {
			return fmt.Errorf("round record of %s: %w", where, err)
		}
	}
	return nil
}

// validateTallyRecord checks a tally record against its distribution.
func (gs GenesisState) validateTallyRecord(r TallyRecord, d Distribution) error {
	if r.Height < 1 || r.Time.Before(d.OpenedTime) || r.Time.After(gs.LastBlock.Time) {
		return fmt.Errorf("height must be at least 1 and time from the distribution's opening to last_block")
	}
	if err := validateEligible(r.Eligible); err != nil {
		return err
	}
	if got := ValidateGroupsInForce(r.Groups) == nil; got != r.GroupsValid {
		return fmt.Errorf("groups_valid is %t but the recorded groups say %t", r.GroupsValid, got)
	}
	if r.Approved {
		if !r.GroupsValid {
			return fmt.Errorf("approved with invalid groups")
		}
		// A distribution that is not APPROVED has approved_height 0, and the
		// record's height is at least 1, so the height covers its status.
		if !bytes.Equal(r.ApprovedRoot, d.Root) || r.Height != d.ApprovedHeight || !r.Time.Equal(d.ApprovedTime) {
			return fmt.Errorf("approved, but is not its distribution's approval")
		}
		return nil
	}
	if len(r.ApprovedRoot) != 0 {
		return fmt.Errorf("approved nothing but names a root")
	}
	if d.Status != StatusVoting {
		return fmt.Errorf("approved nothing, but its distribution is %s", d.Status)
	}
	// A tally that approves nothing sets the next tally at least a minute
	// later.
	if !d.ApproveAfter.After(r.Time) {
		return fmt.Errorf("approved nothing, but its distribution's next tally is not after it")
	}
	return nil
}

// validateRoundRecord checks the round record of an APPROVED distribution
// against the distribution, its approving tally record and its root's
// tally.
func validateRoundRecord(r DistributionRound, d Distribution, rec TallyRecord, t RootTally) error {
	if !bytes.Equal(r.ApprovedRoot, d.Root) || r.ApprovedHeight != d.ApprovedHeight || !r.ApprovedTime.Equal(d.ApprovedTime) {
		return fmt.Errorf("does not repeat the distribution's approval")
	}
	if r.ResetHeight != 0 || !r.ResetTime.IsZero() || r.ResetBy != "" || r.ResetReason != "" || len(r.StaleCauseChallengeIds) != 0 {
		return fmt.Errorf("carries reset fields, which only a reset sets")
	}
	if !eligibleEqual(r.Eligible, rec.Eligible) || !groupsEqual(r.Groups, rec.Groups) {
		return fmt.Errorf("does not repeat the approving tally's eligible totals and groups")
	}
	if !rootTallyEqual(r.ApprovedRootTally, t) {
		return fmt.Errorf("does not repeat the approved root's tally")
	}
	if !RootMeetsGroups(r.ApprovedRootTally, r.Eligible, r.Groups) {
		return fmt.Errorf("the approved root's tally does not meet every enabled group")
	}
	if len(r.TrustedSet) > MaxTrustedMembers {
		return fmt.Errorf("trusted_set lists %d members, more than %d", len(r.TrustedSet), MaxTrustedMembers)
	}
	if uint64(len(r.TrustedSet)) != r.Eligible.Trusted {
		return fmt.Errorf("trusted_set lists %d members, the eligible total is %d", len(r.TrustedSet), r.Eligible.Trusted)
	}
	set := make(map[string]bool, len(r.TrustedSet))
	for _, m := range r.TrustedSet {
		if err := accesstypes.ValidateCanonicalAddress("trusted_set member", m); err != nil {
			return err
		}
		if set[m] {
			return fmt.Errorf("trusted_set lists %s twice", m)
		}
		set[m] = true
	}
	seen := map[string]bool{}
	for _, m := range r.TrustedVoted {
		if !set[m] || seen[m] {
			return fmt.Errorf("trusted_voted names %s, which is not a member or is listed twice", m)
		}
		seen[m] = true
	}
	if uint64(len(r.TrustedVoted)) != r.ApprovedRootTally.Trusted {
		return fmt.Errorf("trusted_voted names %d members, the root's tally counts %d", len(r.TrustedVoted), r.ApprovedRootTally.Trusted)
	}
	return nil
}

func validateEligible(e EligibleTotals) error {
	for _, a := range []math.Int{e.LicenseUnits, e.ValidatorPower, e.Stake} {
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
	for _, a := range []math.Int{t.LicenseUnits, t.ValidatorPower, t.Stake} {
		if a.IsNil() || a.IsNegative() {
			return fmt.Errorf("totals must be set and not negative")
		}
	}
	if t.Trusted > t.Votes {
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

func eligibleEqual(a, b EligibleTotals) bool {
	return intEqual(a.LicenseUnits, b.LicenseUnits) && intEqual(a.ValidatorPower, b.ValidatorPower) &&
		a.Trusted == b.Trusted && intEqual(a.Stake, b.Stake)
}

func groupEqual(a, b VoterGroup) bool {
	return a.Enabled == b.Enabled && decEqual(a.Threshold, b.Threshold)
}

func groupsEqual(a, b VoterGroupsInForce) bool {
	return groupEqual(a.LicenseGroup, b.LicenseGroup) && groupEqual(a.ValidatorGroup, b.ValidatorGroup) &&
		groupEqual(a.TrustedGroup, b.TrustedGroup) && groupEqual(a.StakeholderGroup, b.StakeholderGroup)
}

func rootTallyEqual(a, b RootTally) bool {
	return a.DistributionType == b.DistributionType && a.Day == b.Day && a.Round == b.Round && bytes.Equal(a.Root, b.Root) &&
		a.Votes == b.Votes && a.Trusted == b.Trusted && intEqual(a.LicenseUnits, b.LicenseUnits) &&
		intEqual(a.ValidatorPower, b.ValidatorPower) && intEqual(a.Stake, b.Stake)
}

func summaryEqual(a, b Summary) bool {
	if a.RewardCount != b.RewardCount || a.ExtraLeafCount != b.ExtraLeafCount || !intEqual(a.TotalAmount, b.TotalAmount) ||
		a.AlgorithmVersion != b.AlgorithmVersion || a.SnapshotHeight != b.SnapshotHeight || !bytes.Equal(a.InputHash, b.InputHash) ||
		len(a.RewardTypeTotals) != len(b.RewardTypeTotals) {
		return false
	}
	for i := range a.RewardTypeTotals {
		if a.RewardTypeTotals[i].RewardType != b.RewardTypeTotals[i].RewardType || !intEqual(a.RewardTypeTotals[i].Amount, b.RewardTypeTotals[i].Amount) {
			return false
		}
	}
	return true
}
