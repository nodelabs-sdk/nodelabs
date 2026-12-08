package types

import (
	"bytes"
	"fmt"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// validateVoting checks the voting agents, the daily counts of grant
// changes, votes, voted roots and vote counters: exactly what stages 3 to 5
// can produce. Votes, voted roots and counters belong to a VOTING, APPROVED,
// FINALIZED or CLOSED distribution and its current round (no reset exists
// yet, so no earlier round; pruning, which will remove a finalized date's
// votes, is part 3 of stage 5), and every check a vote's handler makes on
// what it stores holds for them. A vote is no earlier than its round
// opened, and a vote on a distribution approved or later was recorded
// before the block that approved it, since votes are refused from that
// block on.
func (gs GenesisState) validateVoting(rewardTypeOf func(distributionType, rewardType string, day uint32) bool, rounds map[roundKey]DistributionRound) error {
	if err := gs.validateVotingAgents(); err != nil {
		return err
	}
	if err := gs.validateGrantChangeCounters(); err != nil {
		return err
	}
	dists := map[string]map[uint32]Distribution{}
	for _, d := range gs.Distributions {
		if dists[d.DistributionType] == nil {
			dists[d.DistributionType] = map[uint32]Distribution{}
		}
		dists[d.DistributionType][d.Day] = d
	}
	// voting returns the distribution a record names, which has opened and
	// is not WAITING, checking the record is for its current round.
	voting := func(what, typ string, day, round uint32) (Distribution, error) {
		d, ok := dists[typ][day]
		if !ok {
			return d, fmt.Errorf("%s for %s %s: no such distribution", what, typ, DateFromDay(day))
		}
		if d.Status != StatusVoting && !approvedOrLater(d.Status) {
			return d, fmt.Errorf("%s for %s %s: the distribution is %s, not VOTING, APPROVED, FINALIZED or CLOSED", what, typ, DateFromDay(day), d.Status)
		}
		if round != d.Round {
			return d, fmt.Errorf("%s for %s %s is for round %d, not the current round %d", what, typ, DateFromDay(day), round, d.Round)
		}
		return d, nil
	}

	type summaryKey struct {
		typ        string
		day, round uint32
		root       string
	}
	summaries := make(map[summaryKey]struct{}, len(gs.VotedRoots))
	for _, r := range gs.VotedRoots {
		k := summaryKey{r.DistributionType, r.Day, r.Round, string(r.Root)}
		if _, dup := summaries[k]; dup {
			return fmt.Errorf("voted root %s %s round %d root %X listed twice", r.DistributionType, DateFromDay(r.Day), r.Round, r.Root)
		}
		summaries[k] = struct{}{}
		d, err := voting("voted root", r.DistributionType, r.Day, r.Round)
		if err != nil {
			return err
		}
		if err := gs.validateVotedRoot(r, d, rewardTypeOf); err != nil {
			return fmt.Errorf("voted root %s %s root %X: %w", r.DistributionType, DateFromDay(r.Day), r.Root, err)
		}
	}

	type voteKey struct {
		typ      string
		day      uint32
		operator string
	}
	votes := make(map[voteKey]struct{}, len(gs.Votes))
	for _, v := range gs.Votes {
		k := voteKey{v.DistributionType, v.Day, v.Operator}
		if _, dup := votes[k]; dup {
			return fmt.Errorf("vote of %s on %s %s listed twice", v.Operator, v.DistributionType, DateFromDay(v.Day))
		}
		votes[k] = struct{}{}
		d, err := voting("vote", v.DistributionType, v.Day, v.Round)
		if err != nil {
			return err
		}
		if err := gs.validateVote(v, d, rounds[roundKey{d.DistributionType, d.Day, d.Round}]); err != nil {
			return fmt.Errorf("vote of %s on %s %s: %w", v.Operator, v.DistributionType, DateFromDay(v.Day), err)
		}
		if _, ok := summaries[summaryKey{v.DistributionType, v.Day, v.Round, string(v.Root)}]; !ok {
			return fmt.Errorf("vote of %s on %s %s: no voted root for its root", v.Operator, v.DistributionType, DateFromDay(v.Day))
		}
	}

	type counterKey struct {
		typ        string
		day, round uint32
		agent      string
	}
	counters := make(map[counterKey]struct{}, len(gs.VoteCounters))
	for _, c := range gs.VoteCounters {
		k := counterKey{c.DistributionType, c.Day, c.Round, c.Agent}
		if _, dup := counters[k]; dup {
			return fmt.Errorf("vote counter of %s on %s %s listed twice", c.Agent, c.DistributionType, DateFromDay(c.Day))
		}
		counters[k] = struct{}{}
		if _, err := voting("vote counter", c.DistributionType, c.Day, c.Round); err != nil {
			return err
		}
		if err := ValidateAddress("vote counter agent", c.Agent); err != nil {
			return err
		}
		// The agent need not hold a grant now: a revoke deletes the grant
		// and keeps the counter, so authorising the agent again does not
		// reset its allowance.
		if c.Used == 0 {
			return fmt.Errorf("vote counter of %s on %s %s has used 0: a counter is written by a use", c.Agent, c.DistributionType, DateFromDay(c.Day))
		}
	}
	return nil
}

// validateVotingAgents checks the voting agents: one record per agent,
// canonical addresses, a granted height of at least 1 and a granted time.
// AgentsByOperator is rebuilt from them, so an operator's count is the
// number of its records.
//
// That an agent was an active node of its operator when authorised, and
// whether it still is, cannot be checked at import: validation sees only
// this module's genesis, not x/network's. The handlers check it on every
// authorisation, and the tally on every vote. Nor is the operator's count
// checked against voting.agents.max_per_operator: lowering the parameter
// does not remove grants, so an operator can hold more.
func (gs GenesisState) validateVotingAgents() error {
	seen := make(map[string]struct{}, len(gs.VotingAgents))
	for _, g := range gs.VotingAgents {
		if err := ValidateAddress("voting agent", g.Agent); err != nil {
			return err
		}
		if _, dup := seen[g.Agent]; dup {
			return fmt.Errorf("voting agent %s listed twice", g.Agent)
		}
		seen[g.Agent] = struct{}{}
		if err := ValidateAddress("voting agent operator", g.Operator); err != nil {
			return fmt.Errorf("voting agent %s: %w", g.Agent, err)
		}
		if g.GrantedHeight < 1 || g.GrantedTime.IsZero() {
			return fmt.Errorf("voting agent %s: granted_height must be at least 1 and granted_time set", g.Agent)
		}
	}
	return nil
}

// validateGrantChangeCounters checks the daily counts of grant changes: one
// per operator, a canonical address, a count of at least 1 (a counter is
// written by a change) and a time. A count from an earlier day is kept as
// it is: the next change starts the day again.
func (gs GenesisState) validateGrantChangeCounters() error {
	seen := make(map[string]struct{}, len(gs.GrantChangeCounters))
	for _, c := range gs.GrantChangeCounters {
		if err := ValidateAddress("grant change counter operator", c.Operator); err != nil {
			return err
		}
		if _, dup := seen[c.Operator]; dup {
			return fmt.Errorf("grant change counter of %s listed twice", c.Operator)
		}
		seen[c.Operator] = struct{}{}
		if c.Counter.Count == 0 || c.Counter.LastTime.IsZero() {
			return fmt.Errorf("grant change counter of %s: count must be at least 1 and last_time set", c.Operator)
		}
	}
	return nil
}

// validateVote checks a vote record against its distribution: canonical
// addresses, a height of at least 1 and a time no earlier than its round
// opened, a 32-byte root, the version active for the day and a valid
// implementation. Its agent need not hold a grant now: a revoke deletes the
// grant and keeps the vote, which then does not count (P-20).
func (gs GenesisState) validateVote(v Vote, d Distribution, round DistributionRound) error {
	if err := ValidateAddress("vote operator", v.Operator); err != nil {
		return err
	}
	if err := ValidateAddress("vote agent", v.Agent); err != nil {
		return err
	}
	// Its height is not compared with the distribution's opened_height, for
	// the reason below.
	if v.Height < 1 || v.Time.Before(round.OpenedTime) {
		return fmt.Errorf("height must be at least 1 and time no earlier than its round opened")
	}
	if approvedOrLater(d.Status) && !v.Time.Before(round.ApprovedTime) {
		return fmt.Errorf("recorded at or after the distribution's approval")
	}
	if len(v.Root) != HashBytes {
		return fmt.Errorf("root is %d bytes, not %d", len(v.Root), HashBytes)
	}
	if !activeVersionIn(gs.AlgorithmVersions, v.AlgorithmVersion, v.Day) {
		return ErrWrongAlgorithmVersion.Wrapf("version %d is not the one active for its day", v.AlgorithmVersion)
	}
	if err := ValidateImplementation(v.Implementation); err != nil {
		return err
	}
	return nil
}

// validateVotedRoot checks a voted root as the vote that wrote it was
// checked: 32-byte roots whose join is the root, a valid summary for the
// version active for the day, totals that add up, reward types of the
// distribution's type usable on its date (with the definitions: defined for
// it and not past their last date; without them, only named for it), and a
// total within the allocation and each reward-type limit. The summary root cannot be rebuilt without the vote's
// proof.
func (gs GenesisState) validateVotedRoot(r VotedRoot, d Distribution, rewardTypeOf func(distributionType, rewardType string, day uint32) bool) error {
	if len(r.Root) != HashBytes || len(r.SummaryRoot) != HashBytes || len(r.RewardsRoot) != HashBytes {
		return fmt.Errorf("root, summary_root and rewards_root must be %d bytes", HashBytes)
	}
	var sr, rr merkle.Word
	copy(sr[:], r.SummaryRoot)
	copy(rr[:], r.RewardsRoot)
	if j := merkle.Join(sr, rr); !bytes.Equal(j[:], r.Root) {
		return ErrRootMismatch.Wrap("the join of summary_root and rewards_root is not the root")
	}
	s := r.Summary
	if err := ValidateVoteSummary(VoteSummary{
		RewardCount: s.RewardCount, ExtraLeafCount: s.ExtraLeafCount, TotalAmount: s.TotalAmount,
		RewardTypeTotals: s.RewardTypeTotals, SnapshotHeight: s.SnapshotHeight, InputHash: s.InputHash,
		RewardDenom: s.RewardDenom,
	}); err != nil {
		return err
	}
	if !activeVersionIn(gs.AlgorithmVersions, s.AlgorithmVersion, r.Day) {
		return ErrWrongAlgorithmVersion.Wrapf("version %d is not the one active for its day", s.AlgorithmVersion)
	}
	return CheckSummaryAmounts(r.DistributionType, s.TotalAmount, s.RewardTypeTotals, d.Allocation, d.RewardTypeLimits,
		func(rewardType string) (bool, error) { return rewardTypeOf(r.DistributionType, rewardType, r.Day), nil })
}

// activeVersionIn reports whether version is the one active for day among
// versions, which are in version order with increasing effective days.
func activeVersionIn(versions []AlgorithmVersion, version, day uint32) bool {
	for i, v := range versions {
		if v.Version != version {
			continue
		}
		var next *AlgorithmVersion
		if i+1 < len(versions) {
			next = &versions[i+1]
		}
		return VersionActiveFor(v, next, day)
	}
	return false
}
