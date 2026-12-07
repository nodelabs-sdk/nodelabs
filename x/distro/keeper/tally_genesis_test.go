package keeper_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// tallyGenesis is an export after one approval, with a trusted group, for
// genesis validation cases: network 2026-11-14 is APPROVED for a's root with
// its tally record, root tallies and round record, a the one trusted member
// and b not trusted; staking 2026-11-14 was
// tallied with no votes and is VOTING with a record that approved nothing;
// network 2026-11-15 is VOTING and not yet tallied.
type tallyGenesis struct {
	t    *testing.T
	base *types.GenesisState
	a, b voter
}

func newTallyGenesis(t *testing.T) *tallyGenesis {
	tf := newTallyFixture(t)
	a, b := tf.voterWith(t, 700, 700), tf.voterWith(t, 300, 300)
	tf.govern(t, func(p *types.Params) {
		p.TrustedGroup = types.TrustedGroup{Enabled: true, Threshold: math.LegacyOneDec(), Members: []string{a.operator}}
	})
	tf.cast(t, a, "R")
	tf.cast(t, b, "S")
	tf.blockAt(t, firstTally)
	require.Equal(t, types.StatusApproved, distributionOf(t, tf.Fixture, "network", voteDate).Status)
	base, err := tf.Keeper.ExportGenesis(tf.Ctx)
	require.NoError(t, err)
	require.NoError(t, base.Validate())
	return &tallyGenesis{t: t, base: base, a: a, b: b}
}

// fresh is a deep copy of the base.
func (g *tallyGenesis) fresh() *types.GenesisState {
	bz, err := g.base.Marshal()
	require.NoError(g.t, err)
	var gs types.GenesisState
	require.NoError(g.t, gs.Unmarshal(bz))
	require.NoError(g.t, gs.Validate(), "the copy validates")
	return &gs
}

func (g *tallyGenesis) dist(gs *types.GenesisState, typ, date string) *types.Distribution {
	for i := range gs.Distributions {
		if d := &gs.Distributions[i]; d.DistributionType == typ && d.Day == day(g.t, date) {
			return d
		}
	}
	g.t.Fatalf("no %s %s", typ, date)
	return nil
}

func (g *tallyGenesis) record(gs *types.GenesisState, typ string) *types.TallyRecord {
	for i := range gs.TallyRecords {
		if gs.TallyRecords[i].DistributionType == typ {
			return &gs.TallyRecords[i]
		}
	}
	g.t.Fatalf("no %s record", typ)
	return nil
}

// rootTally is network's root tally for root, by index.
func (g *tallyGenesis) rootTally(gs *types.GenesisState, root []byte) int {
	for i := range gs.RootTallies {
		if bytes.Equal(gs.RootTallies[i].Root, root) {
			return i
		}
	}
	g.t.Fatalf("no root tally %X", root)
	return -1
}

func (g *tallyGenesis) round(gs *types.GenesisState) *types.DistributionRound {
	require.Len(g.t, gs.DistributionRounds, 1)
	return &gs.DistributionRounds[0]
}

// approvedRoot is a's root, which network 2026-11-14 approved.
func (g *tallyGenesis) approvedRoot() []byte { return rootOf(g.a, "R") }

// dropApprovedRootTally removes the approved root's tally and takes it out
// of its record's counts, so the record still adds up.
func (g *tallyGenesis) dropApprovedRootTally(gs *types.GenesisState) {
	i := g.rootTally(gs, g.approvedRoot())
	gs.RootTallies = append(gs.RootTallies[:i], gs.RootTallies[i+1:]...)
	r := g.record(gs, "network")
	r.VotesCounted--
	r.Roots--
}

// setTrusted sets the trusted set and the eligible trusted total in the
// approving record and the round record, with the trusted group recorded
// as disabled, so the approved root still meets every enabled group.
func (g *tallyGenesis) setTrusted(gs *types.GenesisState, members []string) {
	r, rec := g.round(gs), g.record(gs, "network")
	r.TrustedSet = members
	r.Eligible.Trusted, rec.Eligible.Trusted = uint64(len(members)), uint64(len(members))
	r.Groups.TrustedGroup.Enabled, rec.Groups.TrustedGroup.Enabled = false, false
}

// TestGenesisTallyValidation has one case for each rule of the tally state
// in genesis, each asserting that rule's own message.
func TestGenesisTallyValidation(t *testing.T) {
	g := newTallyGenesis(t)
	otherRoot := func() []byte { return bytes.Repeat([]byte{0xab}, 32) }

	for name, c := range map[string]struct {
		edit func(gs *types.GenesisState)
		want string
	}{
		// validateTallies: the distribution and round a record belongs to.
		"tally record for no distribution": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Day += 100
		}, "tally record for staking 2027-02-22: no such distribution"},
		"tally record for a WAITING distribution": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", "2026-11-17")
			d.Status, d.Round, d.OpenedHeight, d.OpenedTime, d.ApproveAfter = types.StatusWaiting, 0, 0, time.Time{}, time.Time{}
			r := *g.record(gs, "staking")
			r.DistributionType, r.Day, r.Round = "network", d.Day, 0
			gs.TallyRecords = append(gs.TallyRecords, r)
		}, "tally record for network 2026-11-17: the distribution is DISTRIBUTION_STATUS_WAITING, not VOTING or APPROVED"},
		"tally record for another round": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Round = 2
		}, "tally record for staking 2026-11-14 is for round 2, not the current round 1"},
		"tally record listed twice": {func(gs *types.GenesisState) {
			gs.TallyRecords = append(gs.TallyRecords, *g.record(gs, "staking"))
		}, "tally record staking 2026-11-14 round 1 listed twice"},

		// validateTallies: root tallies.
		"root tally listed twice": {func(gs *types.GenesisState) {
			gs.RootTallies = append(gs.RootTallies, gs.RootTallies[g.rootTally(gs, g.approvedRoot())])
		}, "listed twice"},
		"root tally for no distribution": {func(gs *types.GenesisState) {
			gs.RootTallies[0].Day += 100
		}, "root tally for network 2027-02-22: no such distribution"},
		"root tally without a record for its round": {func(gs *types.GenesisState) {
			rt := gs.RootTallies[0]
			rt.Day++
			gs.RootTallies = append(gs.RootTallies, rt)
		}, "no tally record for its round"},
		"root tally without a root summary": {func(gs *types.GenesisState) {
			rt := gs.RootTallies[0]
			rt.DistributionType, rt.Root = "staking", otherRoot()
			gs.RootTallies = append(gs.RootTallies, rt)
			r := g.record(gs, "staking")
			r.VotesCounted, r.Roots = rt.Votes, 1
		}, "no root summary for its root"},
		"root tally with no votes": {func(gs *types.GenesisState) {
			gs.RootTallies[0].Votes = 0
		}, "a root tally has at least one counted vote"},
		"root tally with an unset total": {func(gs *types.GenesisState) {
			gs.RootTallies[0].Stake = math.Int{}
		}, "totals must be set and not negative"},
		"root tally with a negative total": {func(gs *types.GenesisState) {
			gs.RootTallies[0].LicenseUnits = math.NewInt(-1)
		}, "totals must be set and not negative"},
		"root tally with more trusted than votes": {func(gs *types.GenesisState) {
			gs.RootTallies[0].Trusted = gs.RootTallies[0].Votes + 1
		}, "more trusted votes than votes"},
		"record counts other votes than its root tallies": {func(gs *types.GenesisState) {
			g.record(gs, "network").VotesCounted++
		}, "tally record network 2026-11-14 round 1 counts 3 votes for 2 roots, its root tallies 2 votes for 2 roots"},
		"record counts other roots than its root tallies": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Roots = 1
		}, "tally record staking 2026-11-14 round 1 counts 0 votes for 1 roots, its root tallies 0 votes for 0 roots"},

		// validateTallies: round records.
		"round record listed twice": {func(gs *types.GenesisState) {
			gs.DistributionRounds = append(gs.DistributionRounds, gs.DistributionRounds[0])
		}, "round record network 2026-11-14 round 1 listed twice"},
		"round record for no distribution": {func(gs *types.GenesisState) {
			r := gs.DistributionRounds[0]
			r.Day += 100
			gs.DistributionRounds = append(gs.DistributionRounds, r)
		}, "round record network 2027-02-22 round 1: no APPROVED distribution in that round"},
		"round record for a VOTING distribution": {func(gs *types.GenesisState) {
			r := gs.DistributionRounds[0]
			r.DistributionType = "staking"
			gs.DistributionRounds = append(gs.DistributionRounds, r)
		}, "round record staking 2026-11-14 round 1: no APPROVED distribution in that round"},
		"round record for another round": {func(gs *types.GenesisState) {
			r := gs.DistributionRounds[0]
			r.Round = 2
			gs.DistributionRounds = append(gs.DistributionRounds, r)
		}, "round record network 2026-11-14 round 2: no APPROVED distribution in that round"},

		// validateTallies: what an APPROVED distribution needs.
		"approved without its tally record": {func(gs *types.GenesisState) {
			var keep []types.TallyRecord
			for _, r := range gs.TallyRecords {
				if r.DistributionType != "network" {
					keep = append(keep, r)
				}
			}
			gs.TallyRecords, gs.RootTallies = keep, nil
		}, "approved distribution network 2026-11-14 has no tally record that approved it"},
		"approved without the root summary of its root": {func(gs *types.GenesisState) {
			root := g.approvedRoot()
			var votes []types.Vote
			for _, v := range gs.Votes {
				if !bytes.Equal(v.Root, root) {
					votes = append(votes, v)
				}
			}
			var summaries []types.RootSummary
			for _, s := range gs.RootSummaries {
				if !bytes.Equal(s.Root, root) {
					summaries = append(summaries, s)
				}
			}
			gs.Votes, gs.RootSummaries = votes, summaries
			g.dropApprovedRootTally(gs)
		}, "approved distribution network 2026-11-14 has no root summary for its root"},
		"approved without its root summary's values": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.ExtraLeafCount++
		}, "approved distribution network 2026-11-14 does not carry its root summary's values"},
		"approved root states another snapshot height": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.SnapshotHeight++
			for i := range gs.RootSummaries {
				if bytes.Equal(gs.RootSummaries[i].Root, g.approvedRoot()) {
					gs.RootSummaries[i].Summary.SnapshotHeight++
				}
			}
		}, "approved distribution network 2026-11-14 states snapshot height 9400001, not the recorded 9400000"},
		"approved without its round record": {func(gs *types.GenesisState) {
			gs.DistributionRounds = nil
		}, "approved distribution network 2026-11-14 has no round record"},
		"approved without the root tally of its root": {func(gs *types.GenesisState) {
			g.dropApprovedRootTally(gs)
		}, "approved distribution network 2026-11-14 has no root tally for its root"},

		// validateTallyRecord.
		"tally record at height 0": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Height = 0
		}, "tally record staking 2026-11-14 round 1: height must be at least 1 and time from the distribution's opening to last_block"},
		"tally record before its distribution opened": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.Time = g.dist(gs, "staking", voteDate).OpenedTime.Add(-time.Second)
		}, "tally record staking 2026-11-14 round 1: height must be at least 1 and time from the distribution's opening to last_block"},
		"tally record after last_block": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.Time = gs.LastBlock.Time.Add(time.Second)
		}, "tally record staking 2026-11-14 round 1: height must be at least 1 and time from the distribution's opening to last_block"},
		"tally record with an unset eligible total": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Eligible.Stake = math.Int{}
		}, "eligible totals must be set and not negative"},
		"tally record with a negative eligible total": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Eligible.ValidatorPower = math.NewInt(-1)
		}, "eligible totals must be set and not negative"},
		"groups_valid false for valid groups": {func(gs *types.GenesisState) {
			g.record(gs, "staking").GroupsValid = false
		}, "groups_valid is false but the recorded groups say true"},
		"groups_valid true for invalid groups": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.Groups = types.VoterGroupsInForce{}
		}, "groups_valid is true but the recorded groups say false"},
		"approved with invalid groups": {func(gs *types.GenesisState) {
			r := g.record(gs, "network")
			r.Groups, r.GroupsValid = types.VoterGroupsInForce{}, false
		}, "approved with invalid groups"},
		"approved, but its distribution is VOTING": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.Approved, r.ApprovedRoot = true, otherRoot()
		}, "approved, but is not its distribution's approval"},
		"approved another root": {func(gs *types.GenesisState) {
			g.record(gs, "network").ApprovedRoot = otherRoot()
		}, "approved, but is not its distribution's approval"},
		"approved at another height": {func(gs *types.GenesisState) {
			g.record(gs, "network").Height--
		}, "approved, but is not its distribution's approval"},
		"approved at another time": {func(gs *types.GenesisState) {
			g.record(gs, "network").Time = g.dist(gs, "network", voteDate).OpenedTime
		}, "approved, but is not its distribution's approval"},
		"approved nothing but names a root": {func(gs *types.GenesisState) {
			g.record(gs, "staking").ApprovedRoot = otherRoot()
		}, "approved nothing but names a root"},
		"approved nothing for an APPROVED distribution": {func(gs *types.GenesisState) {
			r := g.record(gs, "network")
			r.Approved, r.ApprovedRoot = false, nil
		}, "approved nothing, but its distribution is DISTRIBUTION_STATUS_APPROVED"},
		"approved nothing, next tally not after it": {func(gs *types.GenesisState) {
			g.dist(gs, "staking", voteDate).ApproveAfter = g.record(gs, "staking").Time
		}, "approved nothing, but its distribution's next tally is not after it"},

		// validateRoundRecord.
		"round record at another height than the approval": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedHeight++
		}, "does not repeat the distribution's approval"},
		"round record with reset fields": {func(gs *types.GenesisState) {
			g.round(gs).ResetReason = "x"
		}, "carries reset fields, which only a reset sets"},
		"round record with other eligible totals": {func(gs *types.GenesisState) {
			g.round(gs).Eligible.LicenseUnits = math.NewInt(1)
		}, "does not repeat the approving tally's eligible totals and groups"},
		"round record with other groups": {func(gs *types.GenesisState) {
			g.round(gs).Groups.TrustedGroup.Threshold = math.LegacyMustNewDecFromStr("0.6")
		}, "does not repeat the approving tally's eligible totals and groups"},
		"round record with another root tally": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedRootTally.LicenseUnits = math.NewInt(1)
		}, "does not repeat the approved root's tally"},
		"approved root tally short of the groups": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedRootTally.LicenseUnits = math.NewInt(1)
			gs.RootTallies[g.rootTally(gs, g.approvedRoot())].LicenseUnits = math.NewInt(1)
		}, "the approved root's tally does not meet every enabled group"},
		"trusted_set over the maximum": {func(gs *types.GenesisState) {
			members := []string{g.a.operator, g.b.operator}
			for len(members) <= types.MaxTrustedMembers {
				members = append(members, sample.AccAddress())
			}
			g.setTrusted(gs, members)
		}, "trusted_set lists 101 members, more than 100"},
		"trusted_set size is not the eligible total": {func(gs *types.GenesisState) {
			g.round(gs).TrustedSet = append(g.round(gs).TrustedSet, sample.AccAddress())
		}, "trusted_set lists 2 members, the eligible total is 1"},
		"trusted_set member not canonical": {func(gs *types.GenesisState) {
			g.setTrusted(gs, []string{g.a.operator, strings.ToUpper(g.b.operator)})
		}, "trusted_set member"},
		"trusted_set member listed twice": {func(gs *types.GenesisState) {
			g.setTrusted(gs, []string{g.a.operator, g.a.operator})
		}, "trusted_set lists " + g.a.operator + " twice"},
		"trusted_voted names a non-member": {func(gs *types.GenesisState) {
			g.round(gs).TrustedVoted = []string{sample.AccAddress()}
		}, "which is not a member or is listed twice"},
		"trusted_voted names a member twice": {func(gs *types.GenesisState) {
			g.round(gs).TrustedVoted = []string{g.a.operator, g.a.operator}
		}, "which is not a member or is listed twice"},
		"trusted_voted count is not the root's trusted": {func(gs *types.GenesisState) {
			g.round(gs).TrustedVoted = nil
		}, "trusted_voted names 0 members, the root's tally counts 1"},

		// genesis.go: an APPROVED distribution's own fields and date order.
		"approved root of 31 bytes": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", voteDate)
			d.Root = d.Root[:31]
		}, "root, summary_root and rewards_root must be 32 bytes"},
		"approved root not the join of its subtree roots": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Root = otherRoot()
		}, "the join of summary_root and rewards_root is not the root"},
		"approved total over the allocation": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", voteDate)
			d.Summary.TotalAmount = d.Allocation.AddRaw(1)
		}, "the approved total is unset or over the allocation"},
		"approved total unset": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.TotalAmount = math.Int{}
		}, "the approved total is unset or over the allocation"},
		"approved before it opened": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", voteDate)
			d.ApprovedTime = d.OpenedTime.Add(-time.Second)
		}, "approved_time is before it opened or before approve_after, or after last_block"},
		"approved before approve_after": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", voteDate)
			d.ApproveAfter = d.ApprovedTime.Add(time.Second)
		}, "approved_time is before it opened or before approve_after, or after last_block"},
		"approved after last_block": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", voteDate)
			d.ApprovedTime = gs.LastBlock.Time.Add(time.Second)
		}, "approved_time is before it opened or before approve_after, or after last_block"},
		"challenge window ends before the approval": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", voteDate)
			d.ChallengeEndsAt = d.ApprovedTime.Add(-time.Second)
		}, "challenge_ends_at is before approved_time"},
		"approved date after a date not approved": {func(gs *types.GenesisState) {
			first, second := g.dist(gs, "network", voteDate), g.dist(gs, "network", "2026-11-15")
			second.Status, second.Root, second.SummaryRoot, second.RewardsRoot, second.Summary =
				first.Status, first.Root, first.SummaryRoot, first.RewardsRoot, first.Summary
			second.ApprovedHeight, second.ApprovedTime, second.ChallengeEndsAt = first.ApprovedHeight, first.ApprovedTime, first.ChallengeEndsAt
			second.ApproveAfter = second.OpenedTime
			first.Status, first.Root, first.SummaryRoot, first.RewardsRoot, first.Summary = types.StatusVoting, nil, nil, nil, types.Summary{}
			first.ApprovedHeight, first.ApprovedTime, first.ChallengeEndsAt = 0, time.Time{}, time.Time{}
		}, `distribution type "network" has 2026-11-15 approved but not the date before it`},

		// genesis_vote.go: votes and the approval, and the grant a vote names.
		"vote recorded after the approval": {func(gs *types.GenesisState) {
			gs.LastBlock.Time = gs.LastBlock.Time.Add(time.Hour)
			for i := range gs.Votes {
				if gs.Votes[i].DistributionType == "network" && gs.Votes[i].Day == day(t, voteDate) {
					gs.Votes[i].Time = g.dist(gs, "network", voteDate).ApprovedTime.Add(time.Second)
				}
			}
		}, "recorded at or after the distribution's approval"},
		"vote names another grant id": {func(gs *types.GenesisState) {
			for i := range gs.Votes {
				if gs.Votes[i].Operator == g.a.operator {
					gs.Votes[i].GrantId = 99
				}
			}
		}, "grant 99 is not the operator's grant to agent"},
	} {
		t.Run(name, func(t *testing.T) {
			gs := g.fresh()
			c.edit(gs)
			require.ErrorContains(t, gs.Validate(), c.want)
		})
	}
	require.NoError(t, g.base.Validate(), "the edits did not change the base")
}

// Tally state needs last_block: only a block writes it. A tally record with
// no last_block is refused for that before anything else is looked up.
func TestGenesisTallyStateNeedsLastBlock(t *testing.T) {
	g := newTallyGenesis(t)
	for name, edit := range map[string]func(gs *types.GenesisState){
		"tally record": func(gs *types.GenesisState) { gs.TallyRecords = g.base.TallyRecords[:1] },
		"root tally":   func(gs *types.GenesisState) { gs.RootTallies = g.base.RootTallies[:1] },
		"round record": func(gs *types.GenesisState) { gs.DistributionRounds = g.base.DistributionRounds },
	} {
		t.Run(name, func(t *testing.T) {
			gs := types.DefaultGenesis()
			require.NoError(t, gs.Validate())
			edit(gs)
			require.ErrorContains(t, gs.Validate(), "root tallies, tally records and round records need last_block: only a block writes them")
		})
	}
}
