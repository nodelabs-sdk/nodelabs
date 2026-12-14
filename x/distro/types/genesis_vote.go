package types

import (
	"bytes"
	"fmt"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// validateVoting checks the voting agents, the daily counts of
// voting-agent changes, votes, voted roots and vote counters: exactly what stages 3 to 5
// can produce. Votes, voted roots and counters belong to a round from 1 to
// their distribution's current one: votes are kept per round (D-168), a
// reset keeps the ended round's records until the date is finalized
// (D-169), and a distribution not yet reopened, WAITING, keeps its ended
// round's. An operator has at most one vote in each round. Every check a
// vote's handler makes on what it stores holds for them. A vote is no
// earlier than its round opened, and one in a round that was approved was
// recorded before the block that approved it, since votes are refused from
// that block on; one in a round that was reset was recorded no later than
// the reset, since a STALE date refuses votes. No vote and no vote counter,
// of any round, is left for a date up to its type's votes_pruned_day:
// pruning removed them once the date was finalized (Technical reference
// 8.6, D-169). A date after it may have been pruned in part: pruning works
// in batches, so a finalized date's records may be any subset of what it
// had.
func (gs GenesisState) validateVoting(rewardTypeOf func(distributionType, rewardType string, day uint32) bool, rounds map[roundKey]DistributionRound,
	states map[string]DistributionTypeState,
) error {
	if err := gs.validateVotingAgents(); err != nil {
		return err
	}
	if err := gs.validateAgentChangeCounters(); err != nil {
		return err
	}
	dists := map[string]map[uint32]Distribution{}
	for _, d := range gs.Distributions {
		if dists[d.DistributionType] == nil {
			dists[d.DistributionType] = map[uint32]Distribution{}
		}
		dists[d.DistributionType][d.Day] = d
	}
	// voting returns the distribution a record names, checking the record is
	// for one of its rounds.
	voting := func(what, typ string, day, round uint32) (Distribution, error) {
		return roundOfDistribution(dists, what, typ, day, round)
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
		typ        string
		day, round uint32
		operator   string
	}
	votes := make(map[voteKey]struct{}, len(gs.Votes))
	for _, v := range gs.Votes {
		k := voteKey{v.DistributionType, v.Day, v.Round, v.Operator}
		if _, dup := votes[k]; dup {
			return fmt.Errorf("vote of %s on %s %s round %d listed twice", v.Operator, v.DistributionType, DateFromDay(v.Day), v.Round)
		}
		votes[k] = struct{}{}
		d, err := voting("vote", v.DistributionType, v.Day, v.Round)
		if err != nil {
			return err
		}
		if v.Day <= states[v.DistributionType].VotesPrunedDay {
			return fmt.Errorf("vote of %s on %s %s: its type's votes are pruned to %s", v.Operator, v.DistributionType, DateFromDay(v.Day),
				DateFromDay(states[v.DistributionType].VotesPrunedDay))
		}
		if err := gs.validateVote(v, d, rounds[roundKey{v.DistributionType, v.Day, v.Round}]); err != nil {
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
		if c.Day <= states[c.DistributionType].VotesPrunedDay {
			return fmt.Errorf("vote counter of %s on %s %s: its type's votes and counters are pruned to %s", c.Agent, c.DistributionType,
				DateFromDay(c.Day), DateFromDay(states[c.DistributionType].VotesPrunedDay))
		}
		if err := ValidateAddress("vote counter agent", c.Agent); err != nil {
			return err
		}
		// The agent need not be a voting agent now: a revoke deletes the
		// voting agent and keeps the counter, so authorizing it again does not
		// reset its allowance.
		if c.Used == 0 {
			return fmt.Errorf("vote counter of %s on %s %s has used 0: a counter is written by a use", c.Agent, c.DistributionType, DateFromDay(c.Day))
		}
	}
	return nil
}

// validateVotingAgents checks the voting agents: one record per agent,
// canonical addresses, an authorized height of at least 1 and an authorized
// time.
// AgentsByOperator is rebuilt from them, so an operator's count is the
// number of its records.
//
// That an agent was an active node of its operator when authorized, and
// whether it still is, cannot be checked at import: validation sees only
// this module's genesis, not x/network's. The handlers check it on every
// authorization, and the tally on every vote. Nor is the operator's count
// checked against voting.agents.max_per_operator: lowering the parameter
// does not remove voting agents, so an operator can hold more.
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
		if g.AuthorizedHeight < 1 || g.AuthorizedTime.IsZero() {
			return fmt.Errorf("voting agent %s: authorized_height must be at least 1 and authorized_time set", g.Agent)
		}
	}
	return nil
}

// validateAgentChangeCounters checks the daily counts of voting-agent
// changes: one per operator, a canonical address, a count of at least 1 (a counter is
// written by a change) and a time. A count from an earlier day is kept as
// it is: the next change starts the day again.
func (gs GenesisState) validateAgentChangeCounters() error {
	seen := make(map[string]struct{}, len(gs.AgentChangeCounters))
	for _, c := range gs.AgentChangeCounters {
		if err := ValidateAddress("agent change counter operator", c.Operator); err != nil {
			return err
		}
		if _, dup := seen[c.Operator]; dup {
			return fmt.Errorf("agent change counter of %s listed twice", c.Operator)
		}
		seen[c.Operator] = struct{}{}
		if c.Counter.Count == 0 || c.Counter.LastTime.IsZero() {
			return fmt.Errorf("agent change counter of %s: count must be at least 1 and last_time set", c.Operator)
		}
	}
	return nil
}

// validateVote checks a vote record against the record of its round:
// canonical addresses, a height of at least 1 and a time no earlier than its
// round opened, before the round's approval and no later than its reset, a
// 32-byte root, and an implementation that is empty (the vote sent none) or
// valid. Its algorithm version is its voted root's, which validateVotedRoot
// checks. Its agent need not be a voting agent now: a revoke deletes the
// voting agent and keeps the vote, which then does not count (P-20).
func (gs GenesisState) validateVote(v Vote, _ Distribution, round DistributionRound) error {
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
	if round.ApprovedHeight != 0 && !v.Time.Before(round.ApprovedTime) {
		return fmt.Errorf("recorded at or after its round's approval")
	}
	if round.ResetHeight != 0 && v.Time.After(round.ResetTime) {
		return fmt.Errorf("recorded after its round was reset")
	}
	if len(v.Root) != HashBytes {
		return fmt.Errorf("root is %d bytes, not %d", len(v.Root), HashBytes)
	}
	if err := ValidateStoredImplementation(v.Implementation); err != nil {
		return err
	}
	return nil
}

// validateVotedRoot checks a voted root as the vote that wrote it was
// checked: 32-byte roots whose join is the root, a valid summary for the
// version active for the day, totals that add up, reward types of the
// distribution's type usable on its date (with the definitions: defined for
// it and not past their last date; without them, only named for it). The
// limits are not checked: they are not stored, and import never calls the
// network's limit rules (D-148). The summary root cannot be rebuilt without
// the vote's proof.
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
	if err := ValidateDistributionSummary(s); err != nil {
		return err
	}
	if !activeVersionIn(gs.AlgorithmVersions, s.AlgorithmVersion, r.Day) {
		return ErrWrongAlgorithmVersion.Wrapf("version %d is not the one active for its day", s.AlgorithmVersion)
	}
	return CheckSummaryAmounts(r.DistributionType, s.RewardTotal, s.RewardTypeTotals,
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

// roundOfDistribution returns the distribution a vote, voted root, counter,
// tally record or root tally names, checking the record is for a round from
// 1 to the distribution's current one: a round that has opened.
func roundOfDistribution(dists map[string]map[uint32]Distribution, what, typ string, day, round uint32) (Distribution, error) {
	d, ok := dists[typ][day]
	if !ok {
		return d, fmt.Errorf("%s for %s %s: no such distribution", what, typ, DateFromDay(day))
	}
	if d.Round == 0 {
		return d, fmt.Errorf("%s for %s %s: the distribution has never opened", what, typ, DateFromDay(day))
	}
	if round == 0 || round > d.Round {
		return d, fmt.Errorf("%s for %s %s is for round %d, but the distribution is in round %d", what, typ, DateFromDay(day), round, d.Round)
	}
	return d, nil
}
