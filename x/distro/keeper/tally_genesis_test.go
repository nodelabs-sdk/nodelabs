package keeper_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// tallyGenesis is an export after one approval, with a trusted group, for
// genesis validation cases: network 2026-11-14 is APPROVED for a's root with
// its tally record, root tallies and round record, a the one trusted member
// and b not trusted; staking 2026-11-14 was tallied with no votes and is
// VOTING with a record that approved nothing; network 2026-11-15 is VOTING
// and not yet tallied. Every VOTING or APPROVED date has its round record.
type tallyGenesis struct {
	t    *testing.T
	tf   *tallyFixture
	base *types.GenesisState
	a, b voter
}

func newTallyGenesis(t *testing.T) *tallyGenesis {
	tf := newTallyFixture(t)
	a, b := tf.voterWith(t, 700, 700), tf.voterWith(t, 300, 300)
	setTrusted(t, tf.Fixture, a.operator)
	tf.groups(t, func(g *types.VoterGroups) {
		g.Trusted = &types.VoterGroup{Enabled: true, Threshold: math.LegacyOneDec()}
	})
	tf.cast(t, a, "R")
	tf.cast(t, b, "S")
	tf.blockAt(t, firstTally)
	require.Equal(t, types.StatusApproved, distributionOf(t, tf.Fixture, "network", voteDate).Status)
	base, err := tf.Keeper.ExportGenesis(tf.Ctx)
	require.NoError(t, err)
	require.NoError(t, base.Validate())
	return &tallyGenesis{t: t, tf: tf, base: base, a: a, b: b}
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

// roundOf is a date's round 1 record.
func (g *tallyGenesis) roundOf(gs *types.GenesisState, typ, date string) *types.DistributionRound {
	for i := range gs.DistributionRounds {
		if r := &gs.DistributionRounds[i]; r.DistributionType == typ && r.Day == day(g.t, date) && r.Round == 1 {
			return r
		}
	}
	g.t.Fatalf("no round record %s %s", typ, date)
	return nil
}

// round is network 2026-11-14's round record, the approved one.
func (g *tallyGenesis) round(gs *types.GenesisState) *types.DistributionRound {
	return g.roundOf(gs, "network", voteDate)
}

// dropRound removes a date's round 1 record.
func (g *tallyGenesis) dropRound(gs *types.GenesisState, typ, date string) {
	r := g.roundOf(gs, typ, date)
	var kept []types.DistributionRound
	for _, o := range gs.DistributionRounds {
		if o.DistributionType != r.DistributionType || o.Day != r.Day {
			kept = append(kept, o)
		}
	}
	gs.DistributionRounds = kept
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

// setTrusted sets the trusted members and the trusted member count in the
// approving record and the round record's approved tally, with the trusted
// group recorded as disabled, so the approved root still meets every
// enabled group.
func (g *tallyGenesis) setTrusted(gs *types.GenesisState, members []string) {
	a, rec := g.round(gs).ApprovedTally, g.record(gs, "network")
	a.TrustedMembers = members
	a.Tally.TrustedMemberCount, rec.TrustedMemberCount = uint64(len(members)), uint64(len(members))
	a.Tally.Groups.Trusted, rec.Groups.Trusted = &types.VoterGroup{}, &types.VoterGroup{}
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
			d.Status, d.Round, d.NextTallyTime = types.StatusWaiting, 0, time.Time{}
			g.dropRound(gs, "network", "2026-11-17")
			r := *g.record(gs, "staking")
			r.DistributionType, r.Day, r.Round = "network", d.Day, 0
			gs.TallyRecords = append(gs.TallyRecords, r)
		}, "tally record for network 2026-11-17: the distribution has never opened"},
		"tally record for another round": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Round = 2
		}, "tally record for staking 2026-11-14 is for round 2, but the distribution is in round 1"},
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
		"root tally without a voted root": {func(gs *types.GenesisState) {
			rt := gs.RootTallies[0]
			rt.DistributionType, rt.Root = "staking", otherRoot()
			gs.RootTallies = append(gs.RootTallies, rt)
			r := g.record(gs, "staking")
			r.VotesCounted, r.Roots = rt.Votes, 1
		}, "no voted root for its root"},
		"root tally with no votes": {func(gs *types.GenesisState) {
			gs.RootTallies[0].Votes = 0
		}, "a root tally has at least one counted vote"},
		"root tally with an unset total": {func(gs *types.GenesisState) {
			gs.RootTallies[0].Stake = math.Int{}
		}, "totals must be set and not negative"},
		"root tally with a negative total": {func(gs *types.GenesisState) {
			gs.RootTallies[0].LicenseWeight = math.LegacyNewDec(-1)
		}, "totals must be set and not negative"},
		"root tally with more trusted than votes": {func(gs *types.GenesisState) {
			gs.RootTallies[0].TrustedVotes = gs.RootTallies[0].Votes + 1
		}, "more trusted votes than votes"},
		"record counts other votes than its root tallies": {func(gs *types.GenesisState) {
			g.record(gs, "network").VotesCounted++
		}, "tally record network 2026-11-14 round 1 counts 3 votes for 2 roots, its root tallies 2 votes for 2 roots"},
		"record counts other roots than its root tallies": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Roots = 1
		}, "tally record staking 2026-11-14 round 1 counts 0 votes for 1 roots, its root tallies 0 votes for 0 roots"},

		// validateTallies: round records.
		"round record listed twice": {func(gs *types.GenesisState) {
			gs.DistributionRounds = append(gs.DistributionRounds, *g.round(gs))
		}, "round record network 2026-11-14 round 1 listed twice"},
		"round record for no distribution": {func(gs *types.GenesisState) {
			r := *g.round(gs)
			r.Day += 100
			gs.DistributionRounds = append(gs.DistributionRounds, r)
		}, "round record network 2027-02-22 round 1: no such distribution"},
		"round record for another round": {func(gs *types.GenesisState) {
			r := *g.round(gs)
			r.Round = 2
			gs.DistributionRounds = append(gs.DistributionRounds, r)
		}, "round record network 2026-11-14 round 2: the distribution is in round 1"},

		// validateTallies: what an APPROVED distribution needs.
		"approved without its tally record": {func(gs *types.GenesisState) {
			var keep []types.TallyRecord
			for _, r := range gs.TallyRecords {
				if r.DistributionType != "network" {
					keep = append(keep, r)
				}
			}
			gs.TallyRecords, gs.RootTallies = keep, nil
		}, "approved round 1 of network 2026-11-14 has no tally record that approved it"},
		"approved without the voted root of its root": {func(gs *types.GenesisState) {
			root := g.approvedRoot()
			var votes []types.Vote
			for _, v := range gs.Votes {
				if !bytes.Equal(v.Root, root) {
					votes = append(votes, v)
				}
			}
			var voted []types.VotedRoot
			for _, s := range gs.VotedRoots {
				if !bytes.Equal(s.Root, root) {
					voted = append(voted, s)
				}
			}
			gs.Votes, gs.VotedRoots = votes, voted
			g.dropApprovedRootTally(gs)
		}, "approved round 1 of network 2026-11-14 has no voted root for its approved root"},
		"approved without its voted root's values": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.SummaryLeafCount++
		}, "approved round 1 of network 2026-11-14 does not carry its voted root's values"},
		"approved in another denomination than its voted root": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.RewardDenom = "uother"
		}, "approved round 1 of network 2026-11-14 does not carry its voted root's values"},
		"approved root states another snapshot height": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.SnapshotHeight++
			for i := range gs.VotedRoots {
				if bytes.Equal(gs.VotedRoots[i].Root, g.approvedRoot()) {
					gs.VotedRoots[i].Summary.SnapshotHeight++
				}
			}
		}, "approved round 1 of network 2026-11-14 states snapshot height 9400001, not the recorded 9400000"},
		"approved without its round record": {func(gs *types.GenesisState) {
			g.dropRound(gs, "network", voteDate)
		}, "distribution network 2026-11-14: no round record for its round 1"},
		"approved without the root tally of its root": {func(gs *types.GenesisState) {
			g.dropApprovedRootTally(gs)
		}, "approved round 1 of network 2026-11-14 has no root tally for its root"},

		// validateTallyRecord.
		"tally record at height 0": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Height = 0
		}, "tally record staking 2026-11-14 round 1: height must be at least 1 and time no earlier than the round opened"},
		"tally record before its round opened": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.Time = g.roundOf(gs, "staking", voteDate).OpenedTime.Add(-time.Second)
		}, "tally record staking 2026-11-14 round 1: height must be at least 1 and time no earlier than the round opened"},
		"tally record with an unset eligible total": {func(gs *types.GenesisState) {
			g.record(gs, "staking").EligibleStake = math.Int{}
		}, "eligible totals must be set and not negative"},
		"tally record with a negative eligible total": {func(gs *types.GenesisState) {
			g.record(gs, "staking").EligibleValidatorPower = math.NewInt(-1)
		}, "eligible totals must be set and not negative"},
		"groups_valid false for valid groups": {func(gs *types.GenesisState) {
			g.record(gs, "staking").GroupsValid = false
		}, "groups_valid is false but the recorded groups say true"},
		"groups_valid true for invalid groups": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.Groups = allDisabled()
		}, "groups_valid is true but the recorded groups say false"},
		"approved with invalid groups": {func(gs *types.GenesisState) {
			r := g.record(gs, "network")
			r.Groups, r.GroupsValid = allDisabled(), false
		}, "approved with invalid groups"},
		// A record must hold all four groups (D-202): one left out is
		// refused before anything reads it.
		"tally record with an undefined group": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Groups.Trusted = nil
		}, "tally record staking 2026-11-14 round 1: its groups: voting.groups.trusted is not defined"},
		"tally record with no groups": {func(gs *types.GenesisState) {
			g.record(gs, "network").Groups = types.VoterGroups{}
		}, "voting.groups.license is not defined"},
		"approved, but its distribution is VOTING": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Approved = true
		}, "approved, but is not its round's approval"},
		"approved at another height": {func(gs *types.GenesisState) {
			g.record(gs, "network").Height--
		}, "approved, but is not its round's approval"},
		"approved at another time": {func(gs *types.GenesisState) {
			g.record(gs, "network").Time = g.round(gs).OpenedTime
		}, "approved, but is not its round's approval"},
		"approved nothing for an APPROVED distribution": {func(gs *types.GenesisState) {
			r := g.record(gs, "network")
			r.Approved = false
		}, "approved nothing, but its round was approved"},
		"approved nothing, next tally not after it": {func(gs *types.GenesisState) {
			g.dist(gs, "staking", voteDate).NextTallyTime = g.record(gs, "staking").Time
		}, "approved nothing, but its distribution's next tally is not after it"},

		// validateApprovedTally.
		"round record at another height than the approval": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedHeight++
		}, "approved, but is not its round's approval"},
		"round record with reset fields": {func(gs *types.GenesisState) {
			g.round(gs).ResetReason = "x"
		}, "its current round's record carries reset fields"},
		"approved tally with other eligible totals": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedTally.Tally.EligibleLicenseWeight = math.LegacyOneDec()
		}, "does not repeat the approving tally record"},
		"approved tally with other groups": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedTally.Tally.Groups.Trusted.Threshold = math.LegacyMustNewDecFromStr("0.6")
		}, "does not repeat the approving tally record"},
		"approved tally with another root tally": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedTally.RootTally.LicenseWeight = math.LegacyOneDec()
		}, "does not repeat the approved root's tally"},
		"approved root tally short of the groups": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedTally.RootTally.LicenseWeight = math.LegacyOneDec()
			gs.RootTallies[g.rootTally(gs, g.approvedRoot())].LicenseWeight = math.LegacyOneDec()
		}, "the approved root's tally does not meet every enabled group"},
		"approved without its approved tally": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedTally = nil
		}, "its round record has no approved_tally"},
		"trusted_members size is not the member count": {func(gs *types.GenesisState) {
			a := g.round(gs).ApprovedTally
			a.TrustedMembers = append(a.TrustedMembers, sample.AccAddress())
		}, "trusted_members lists 2 members, the eligible total is 1"},
		"trusted_members member not canonical": {func(gs *types.GenesisState) {
			g.setTrusted(gs, []string{g.a.operator, strings.ToUpper(g.b.operator)})
		}, "trusted_members member"},
		"trusted_members member listed twice": {func(gs *types.GenesisState) {
			g.setTrusted(gs, []string{g.a.operator, g.a.operator})
		}, "trusted_members lists " + g.a.operator + " twice"},
		"trusted_voters names a non-member": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedTally.TrustedVoters = []string{sample.AccAddress()}
		}, "which is not a member or is listed twice"},
		"trusted_voters names a member twice": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedTally.TrustedVoters = []string{g.a.operator, g.a.operator}
		}, "which is not a member or is listed twice"},
		"trusted_voters count is not the root's trusted votes": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedTally.TrustedVoters = nil
		}, "trusted_voters names 0 members, the root's tally counts 1"},

		// genesis.go: an APPROVED distribution's own fields and date order.
		"approved summary_root of 31 bytes": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", voteDate)
			d.SummaryRoot = d.SummaryRoot[:31]
		}, "approved_root, summary_root and rewards_root must be 32 bytes"},
		"approved root not the join of its subtree roots": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedRoot = otherRoot()
		}, "the join of summary_root and rewards_root is not the round's approved root"},
		"approved total unset": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.RewardTotal = math.Int{}
		}, "the approved summary's reward_total is unset"},
		"approved before it opened": {func(gs *types.GenesisState) {
			r := g.round(gs)
			r.ApprovedTime = r.OpenedTime.Add(-time.Second)
		}, "approved_time is before the round opened or before next_tally_time"},
		"approved before next_tally_time": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).NextTallyTime = g.round(gs).ApprovedTime.Add(time.Second)
		}, "approved_time is before the round opened or before next_tally_time"},
		"challenge window ends before the approval": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).ChallengePeriodEndTime = g.round(gs).ApprovedTime.Add(-time.Second)
		}, "challenge_period_end_time is before approved_time"},
		"approved date after a date not approved": {func(gs *types.GenesisState) {
			first, second := g.dist(gs, "network", voteDate), g.dist(gs, "network", "2026-11-15")
			fr, sr := g.round(gs), g.roundOf(gs, "network", "2026-11-15")
			second.Status, second.SummaryRoot, second.RewardsRoot, second.Summary, second.ChallengePeriodEndTime =
				first.Status, first.SummaryRoot, first.RewardsRoot, first.Summary, first.ChallengePeriodEndTime
			second.NextTallyTime = sr.OpenedTime
			sr.ApprovedRoot, sr.ApprovedHeight, sr.ApprovedTime, sr.ApprovedTally = fr.ApprovedRoot, fr.ApprovedHeight, fr.ApprovedTime, fr.ApprovedTally
			first.Status, first.SummaryRoot, first.RewardsRoot, first.Summary, first.ChallengePeriodEndTime =
				types.StatusVoting, nil, nil, types.DistributionSummary{RewardTotal: math.ZeroInt()}, time.Time{}
			fr.ApprovedRoot, fr.ApprovedHeight, fr.ApprovedTime, fr.ApprovedTally = nil, 0, time.Time{}, nil
		}, `distribution type "network" has 2026-11-15 approved but not the date before it`},

		// genesis_vote.go: votes and the approval, and the voting agent a vote names.
		"vote recorded after the approval": {func(gs *types.GenesisState) {
			for i := range gs.Votes {
				if gs.Votes[i].DistributionType == "network" && gs.Votes[i].Day == day(t, voteDate) {
					gs.Votes[i].Time = g.round(gs).ApprovedTime.Add(time.Second)
				}
			}
		}, "recorded at or after its round's approval"},
	} {
		t.Run(name, func(t *testing.T) {
			gs := g.fresh()
			c.edit(gs)
			require.ErrorContains(t, gs.Validate(), c.want)
		})
	}
	require.NoError(t, g.base.Validate(), "the edits did not change the base")
}

// A denomination other than the coded reward_denom is accepted: an upgrade
// that changes the denomination leaves earlier records in the old one, and
// a claim on them fails (D-146, stage 6). A voted root and its approved
// distribution, and a voted root that approved nothing, in another
// denomination pass Validate, CheckInvariants and InitGenesis, and export
// then import gives identical state.
func TestGenesisAcceptsAnotherRewardDenom(t *testing.T) {
	g := newTallyGenesis(t)
	tf := g.tf
	require.NotEqual(t, "uother", tf.Keeper.GetConfig().RewardDenom)
	day := day(t, voteDate)
	key := collections.Join("network", day)
	d, err := tf.Keeper.Distributions.Get(tf.Ctx, key)
	require.NoError(t, err)
	require.Equal(t, types.StatusApproved, d.Status)
	d.Summary.RewardDenom = "uother"
	require.NoError(t, tf.Keeper.Distributions.Set(tf.Ctx, key, d))
	for _, root := range [][]byte{g.approvedRoot(), rootOf(g.b, "S")} {
		rootKey := collections.Join4("network", day, uint32(1), root)
		r, err := tf.Keeper.VotedRoots.Get(tf.Ctx, rootKey)
		require.NoError(t, err)
		r.Summary.RewardDenom = "uother"
		require.NoError(t, tf.Keeper.VotedRoots.Set(tf.Ctx, rootKey, r))
	}
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))

	exported, err := tf.Keeper.ExportGenesis(tf.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	f := importInto(t, tf.votingFixture, exported)
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// allDisabled is four defined voter groups, all disabled: groups that break
// the voter-group rule.
func allDisabled() types.VoterGroups {
	return types.VoterGroups{
		License:     &types.LicenseVoterGroup{Threshold: math.LegacyZeroDec()},
		Validator:   &types.VoterGroup{Threshold: math.LegacyZeroDec()},
		Stakeholder: &types.VoterGroup{Threshold: math.LegacyZeroDec()},
		Trusted:     &types.VoterGroup{Threshold: math.LegacyZeroDec()},
	}
}
