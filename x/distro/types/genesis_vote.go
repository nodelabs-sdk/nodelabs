package types

import (
	"bytes"
	"fmt"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// validateVoting checks the voting-agent grants, votes, root summaries and
// vote counters: exactly what stages 3 and 4 can produce. Grants, votes and
// counters are written by transactions, which run only after the module's
// first block, so they need last_block, and none is dated after it. Votes,
// root summaries and counters belong to a VOTING or APPROVED distribution
// and its current round (no reset exists yet, so no earlier round), and
// every check a vote's handler makes on what it stores holds for them. A
// vote on an APPROVED distribution was recorded before the block that
// approved it, since votes are refused from that block on.
func (gs GenesisState) validateVoting(rewardTypeOf func(distributionType, rewardType string, day uint32) bool) error {
	if gs.LastBlock == nil && (len(gs.VotingAgentGrants) > 0 || len(gs.Votes) > 0 || len(gs.RootSummaries) > 0 || len(gs.VoteCounters) > 0) {
		return fmt.Errorf("voting-agent grants, votes, root summaries and vote counters need last_block: only a transaction writes them")
	}
	grantsByNode, err := gs.validateGrants()
	if err != nil {
		return err
	}
	dists := map[string]map[uint32]Distribution{}
	for _, d := range gs.Distributions {
		if dists[d.DistributionType] == nil {
			dists[d.DistributionType] = map[uint32]Distribution{}
		}
		dists[d.DistributionType][d.Day] = d
	}
	// voting returns the VOTING or APPROVED distribution a record names,
	// checking the record is for its current round.
	voting := func(what, typ string, day, round uint32) (Distribution, error) {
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

	type summaryKey struct {
		typ        string
		day, round uint32
		root       string
	}
	summaries := make(map[summaryKey]struct{}, len(gs.RootSummaries))
	for _, r := range gs.RootSummaries {
		k := summaryKey{r.DistributionType, r.Day, r.Round, string(r.Root)}
		if _, dup := summaries[k]; dup {
			return fmt.Errorf("root summary %s %s round %d root %X listed twice", r.DistributionType, DateFromDay(r.Day), r.Round, r.Root)
		}
		summaries[k] = struct{}{}
		d, err := voting("root summary", r.DistributionType, r.Day, r.Round)
		if err != nil {
			return err
		}
		if err := gs.validateRootSummary(r, d, rewardTypeOf); err != nil {
			return fmt.Errorf("root summary %s %s root %X: %w", r.DistributionType, DateFromDay(r.Day), r.Root, err)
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
		if err := gs.validateVote(v, d, grantsByNode); err != nil {
			return fmt.Errorf("vote of %s on %s %s: %w", v.Operator, v.DistributionType, DateFromDay(v.Day), err)
		}
		if _, ok := summaries[summaryKey{v.DistributionType, v.Day, v.Round, string(v.Root)}]; !ok {
			return fmt.Errorf("vote of %s on %s %s: no root summary for its root", v.Operator, v.DistributionType, DateFromDay(v.Day))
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
		// Admission counts only an agent with an ACTIVE grant, and grants
		// are never removed.
		if len(grantsByNode[c.Agent]) == 0 {
			return fmt.Errorf("vote counter of %s: the agent has no grant", c.Agent)
		}
		if c.Used == 0 {
			return fmt.Errorf("vote counter of %s on %s %s has used 0: a counter is written by a use", c.Agent, c.DistributionType, DateFromDay(c.Day))
		}
	}
	return nil
}

// validateGrants checks the voting-agent grants and returns them by node:
// ids from 1 and below grant_seq, unique; canonical addresses; ACTIVE with
// no revocation, or DISABLED with one no earlier than the grant; at most one
// ACTIVE grant per node (D-16).
//
// revoked_time is ordered against granted_time but revoked_height is not
// ordered against granted_height: after a restart from an export at a lower
// height, a revocation can have a lower height than its grant.
//
// That a grant's node was an active node of its operator when granted, and
// whether it still is, cannot be checked at import: validation sees only
// this module's genesis, not x/network's. The handlers check it on every
// authorisation and vote.
func (gs GenesisState) validateGrants() (map[string][]VotingAgentGrant, error) {
	byNode := map[string][]VotingAgentGrant{}
	ids := make(map[uint64]struct{}, len(gs.VotingAgentGrants))
	for _, g := range gs.VotingAgentGrants {
		if g.GrantId == 0 || g.GrantId >= gs.GrantSeq {
			return nil, fmt.Errorf("voting-agent grant id %d must be from 1 to below grant_seq %d", g.GrantId, gs.GrantSeq)
		}
		if _, dup := ids[g.GrantId]; dup {
			return nil, fmt.Errorf("voting-agent grant %d listed twice", g.GrantId)
		}
		ids[g.GrantId] = struct{}{}
		if err := ValidateAddress("grant operator", g.Operator); err != nil {
			return nil, fmt.Errorf("voting-agent grant %d: %w", g.GrantId, err)
		}
		if err := ValidateAddress("grant node", g.Node); err != nil {
			return nil, fmt.Errorf("voting-agent grant %d: %w", g.GrantId, err)
		}
		if g.GrantedHeight < 1 || g.GrantedTime.IsZero() || g.GrantedTime.After(gs.LastBlock.Time) {
			return nil, fmt.Errorf("voting-agent grant %d: granted_height must be at least 1 and granted_time set and not after last_block", g.GrantId)
		}
		switch g.Status {
		case GrantActive:
			if g.RevokedHeight != 0 || !g.RevokedTime.IsZero() {
				return nil, fmt.Errorf("voting-agent grant %d is ACTIVE with revocation fields", g.GrantId)
			}
			for _, other := range byNode[g.Node] {
				if other.Status == GrantActive {
					return nil, fmt.Errorf("node %s has two ACTIVE grants, %d and %d", g.Node, other.GrantId, g.GrantId)
				}
			}
		case GrantDisabled:
			if g.RevokedHeight < 1 || g.RevokedTime.Before(g.GrantedTime) || g.RevokedTime.After(gs.LastBlock.Time) {
				return nil, fmt.Errorf("voting-agent grant %d is DISABLED with no valid revocation", g.GrantId)
			}
		default:
			return nil, fmt.Errorf("voting-agent grant %d has status %s", g.GrantId, g.Status)
		}
		byNode[g.Node] = append(byNode[g.Node], g)
	}
	return byNode, nil
}

// validateVote checks a vote record against its distribution and the
// grants: canonical addresses, a height of at least 1 and a time from when
// the distribution opened to last_block, an agent the operator had
// authorised at that time under the grant the vote names (the grant may
// since have been revoked: the vote record is kept, but counts at a tally
// only while its grant is ACTIVE and its node an active node of the
// operator), a 32-byte root, the version active for the day and a valid
// implementation.
func (gs GenesisState) validateVote(v Vote, d Distribution, grantsByNode map[string][]VotingAgentGrant) error {
	if err := ValidateAddress("vote operator", v.Operator); err != nil {
		return err
	}
	if err := ValidateAddress("vote agent", v.Agent); err != nil {
		return err
	}
	// Its height is not compared with the distribution's opened_height, for
	// the reason below.
	if v.Height < 1 || v.Time.Before(d.OpenedTime) || v.Time.After(gs.LastBlock.Time) {
		return fmt.Errorf("height must be at least 1 and time from the distribution's opening to last_block")
	}
	if d.Status == StatusApproved && !v.Time.Before(d.ApprovedTime) {
		return fmt.Errorf("recorded at or after the distribution's approval")
	}
	// The handler stores a vote only from an agent with an ACTIVE grant of
	// the operator, and records that grant, so the grant the vote names is
	// the operator's to the agent, made no later than the vote and, if it
	// has been revoked, revoked no earlier.
	// Times, not heights: after a restart from an export at a lower height,
	// a later grant, revocation or vote can have a lower height than an
	// earlier one, while block times move only forward, as every check
	// against last_block's time here assumes.
	if !votedWhileGranted(v, grantsByNode[v.Agent]) {
		return fmt.Errorf("grant %d is not the operator's grant to agent %s in force at the vote's time", v.GrantId, v.Agent)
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

// votedWhileGranted reports whether the grant v names, one of grants (the
// agent's grants, so each is to v's agent), is v's operator's and was in
// force at v's time: granted no later, and ACTIVE or revoked no earlier. A
// vote and a revocation in one block share a time.
func votedWhileGranted(v Vote, grants []VotingAgentGrant) bool {
	for _, g := range grants {
		if g.GrantId == v.GrantId && g.Operator == v.Operator && !g.GrantedTime.After(v.Time) &&
			(g.Status == GrantActive || !g.RevokedTime.Before(v.Time)) {
			return true
		}
	}
	return false
}

// validateRootSummary checks a root summary as the vote that wrote it was
// checked: 32-byte roots whose join is the root, a valid summary for the
// version active for the day, totals that add up, reward types of the
// distribution's type usable on its date (with the definitions: defined for
// it and not past their last date; without them, only named for it), and a
// total within the allocation and each reward-type limit. The summary root cannot be rebuilt without the vote's
// proof.
func (gs GenesisState) validateRootSummary(r RootSummary, d Distribution, rewardTypeOf func(distributionType, rewardType string, day uint32) bool) error {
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
// versions, which are in version order with increasing activation days.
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
