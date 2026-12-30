package keeper_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// tallyGenesis is an export after one approval, with a trusted group, for
// genesis validation cases: network 2026-11-14 is APPROVED for a's root with
// its tally record, root tallies and round record, a the one trusted operator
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
		g.TrustedOperator = &types.VoterGroup{Enabled: true, Threshold: math.LegacyOneDec()}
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

func (g *tallyGenesis) record(gs *types.GenesisState, typ string) *types.Tally {
	for i := range gs.Tallies {
		if gs.Tallies[i].DistributionType == typ {
			return &gs.Tallies[i]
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

// dropApprovedRootTally removes the approved root's tally.
func (g *tallyGenesis) dropApprovedRootTally(gs *types.GenesisState) {
	i := g.rootTally(gs, g.approvedRoot())
	gs.RootTallies = append(gs.RootTallies[:i], gs.RootTallies[i+1:]...)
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
		"tally for no distribution": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Day += 100
		}, "tally for staking 2027-02-22: no such distribution"},
		"tally for a WAITING distribution": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", "2026-11-17")
			d.Status, d.Round, d.NextTallyTime = types.StatusWaiting, 0, nil
			g.dropRound(gs, "network", "2026-11-17")
			r := *g.record(gs, "staking")
			r.DistributionType, r.Day, r.Round = "network", d.Day, 0
			gs.Tallies = append(gs.Tallies, r)
		}, "tally for network 2026-11-17: the distribution has never opened"},
		"tally for another round": {func(gs *types.GenesisState) {
			g.record(gs, "staking").Round = 2
		}, "tally for staking 2026-11-14 is for round 2, but the distribution is in round 1"},
		"tally record listed twice": {func(gs *types.GenesisState) {
			gs.Tallies = append(gs.Tallies, *g.record(gs, "staking"))
		}, "tally staking 2026-11-14 round 1 listed twice"},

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
		}, "no tally for its round"},
		"root tally without a candidate root": {func(gs *types.GenesisState) {
			rt := gs.RootTallies[0]
			rt.DistributionType, rt.Root = "staking", otherRoot()
			gs.RootTallies = append(gs.RootTallies, rt)
		}, "no candidate root for its root"},
		"root tally with no votes": {func(gs *types.GenesisState) {
			gs.RootTallies[0].VoteCount = 0
		}, "a root tally has at least one counted vote"},
		"root tally with an unset total": {func(gs *types.GenesisState) {
			gs.RootTallies[0].StakeholderWeight = math.Int{}
		}, "weights must be set and not negative"},
		"root tally with a negative total": {func(gs *types.GenesisState) {
			gs.RootTallies[0].LicenseWeight = math.LegacyNewDec(-1)
		}, "weights must be set and not negative"},
		"root tally with more trusted than votes": {func(gs *types.GenesisState) {
			gs.RootTallies[0].TrustedOperatorWeight = math.NewInt(int64(gs.RootTallies[0].VoteCount) + 1)
		}, "more trusted operators than votes"},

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
			var keep []types.Tally
			for _, r := range gs.Tallies {
				if r.DistributionType != "network" {
					keep = append(keep, r)
				}
			}
			gs.Tallies, gs.RootTallies = keep, nil
		}, "approved round 1 of network 2026-11-14 has no tally that approved it"},
		"approved without the candidate root of its root": {func(gs *types.GenesisState) {
			root := g.approvedRoot()
			var votes []types.Vote
			for _, v := range gs.Votes {
				if !bytes.Equal(v.Root, root) {
					votes = append(votes, v)
				}
			}
			var voted []types.CandidateRoot
			for _, s := range gs.CandidateRoots {
				if !bytes.Equal(s.Root, root) {
					voted = append(voted, s)
				}
			}
			gs.Votes, gs.CandidateRoots = votes, voted
			g.dropApprovedRootTally(gs)
		}, "approved round 1 of network 2026-11-14 has no candidate root for its approved root"},
		"approved without its candidate root's values": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.SummaryLeafCount++
		}, "distribution network 2026-11-14 does not match its approved root (summary)"},
		"approved in another denomination than its candidate root": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.RewardDenom = "uother"
		}, "distribution network 2026-11-14 does not match its approved root (summary)"},
		"approved root states another snapshot height": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.SnapshotHeight++
			for i := range gs.CandidateRoots {
				if bytes.Equal(gs.CandidateRoots[i].Root, g.approvedRoot()) {
					gs.CandidateRoots[i].Summary.SnapshotHeight++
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
		}, "tally staking 2026-11-14 round 1: height must be at least 1 and time no earlier than the round opened"},
		"tally record before its round opened": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.Time = g.roundOf(gs, "staking", voteDate).OpenedTime.Add(-time.Second)
		}, "tally staking 2026-11-14 round 1: height must be at least 1 and time no earlier than the round opened"},
		"tally with an unset total eligible weight": {func(gs *types.GenesisState) {
			g.record(gs, "staking").VoterGroups.Validator.TotalEligibleWeight = math.Int{}
		}, "voter_groups.validator: threshold and total_eligible_weight must be set and not negative"},
		"tally with a negative total eligible weight": {func(gs *types.GenesisState) {
			g.record(gs, "staking").VoterGroups.License.TotalEligibleWeight = math.LegacyNewDec(-1)
		}, "voter_groups.license: threshold, total_eligible_weight and max_weight_per_holder must be set and not negative"},
		"invalid_voter_groups with another reason": {func(gs *types.GenesisState) {
			g.record(gs, "staking").BlockedReasons = []string{types.TallyInvalidVoterGroups, types.TallyAllocationExceeded}
		}, "invalid_voter_groups is the only reason when it is given"},
		"no invalid_voter_groups for groups that break the rule": {func(gs *types.GenesisState) {
			g.record(gs, "staking").VoterGroups = types.TallyVoterGroups{}
		}, "invalid_voter_groups is not given, but its voter groups break the voter-group rule"},
		"no invalid_voter_groups for a threshold out of range": {func(gs *types.GenesisState) {
			g.record(gs, "staking").VoterGroups.Validator.Threshold = math.LegacyMustNewDecFromStr("0.5")
		}, "invalid_voter_groups is not given, but its voter groups break the voter-group rule"},
		"approved with invalid groups": {func(gs *types.GenesisState) {
			g.record(gs, "network").BlockedReasons = []string{types.TallyInvalidVoterGroups}
		}, "approved, with a blocked root or reason"},
		"blocked reason a tally does not give": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.BlockedRoot, r.BlockedReasons = otherRoot(), []string{"limit_rule"}
		}, `blocked reason "limit_rule" is not one a tally gives`},
		// A network's own reason has its form: parts separated by dots, the
		// first not claim.
		"blocked reason of a network's form with a capital letter": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.BlockedRoot, r.BlockedReasons = otherRoot(), []string{"example.Summary.over"}
		}, `blocked reason "example.Summary.over" is not one a tally gives`},
		"blocked reason in the claim category": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.BlockedRoot, r.BlockedReasons = otherRoot(), []string{"claim.over"}
		}, `blocked reason "claim.over" is not one a tally gives`},
		"a network's blocked reason listed twice": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.BlockedRoot, r.BlockedReasons = otherRoot(), []string{"example.summary.over", types.TallyAllocationExceeded, "example.summary.over"}
		}, `blocked reason "example.summary.over" is listed twice`},
		"blocked reason listed twice": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.BlockedRoot, r.BlockedReasons = otherRoot(), []string{types.TallyAllocationExceeded, types.TallyAllocationExceeded}
		}, `blocked reason "allocation_exceeded" is listed twice`},
		"blocked reason with no blocked root": {func(gs *types.GenesisState) {
			g.record(gs, "staking").BlockedReasons = []string{types.TallyWrongSnapshotHeight}
		}, "blocked_root is set exactly when blocked_reasons has a reason other than invalid_voter_groups"},
		"blocked root with no reason": {func(gs *types.GenesisState) {
			g.record(gs, "staking").BlockedRoot = otherRoot()
		}, "blocked_root is set exactly when blocked_reasons has a reason other than invalid_voter_groups"},
		"blocked root of the wrong length": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.BlockedRoot, r.BlockedReasons = []byte{1}, []string{types.TallyWrongSnapshotHeight}
		}, "approved_root and blocked_root are 32 bytes when set"},
		"approved with no approved root": {func(gs *types.GenesisState) {
			g.record(gs, "network").ApprovedRoot = nil
		}, "approved is set exactly when approved_root is"},
		"approved with a blocked root": {func(gs *types.GenesisState) {
			r := g.record(gs, "network")
			r.BlockedRoot, r.BlockedReasons = otherRoot(), []string{"example.summary.over"}
		}, "approved, with a blocked root or reason"},
		"approved root other than its round's": {func(gs *types.GenesisState) {
			g.record(gs, "network").ApprovedRoot = otherRoot()
		}, "is not its round's approved_root"},
		"approved nothing, but its round was approved": {func(gs *types.GenesisState) {
			r := g.record(gs, "network")
			r.Approved, r.ApprovedRoot = false, nil
		}, "approved nothing, but its round was approved"},
		"root tally with weight in a disabled group": {func(gs *types.GenesisState) {
			gs.RootTallies[0].StakeholderWeight = math.NewInt(1)
		}, "weight in a voter group its tally had disabled"},
		"root tally with no weight in an enabled group": {func(gs *types.GenesisState) {
			rt := &gs.RootTallies[g.rootTally(gs, rootOf(g.b, "S"))]
			rt.LicenseWeight, rt.ValidatorWeight, rt.TrustedOperatorWeight = math.LegacyZeroDec(), math.ZeroInt(), math.ZeroInt()
		}, "no weight in any voter group its tally had enabled"},
		"approved, but its distribution is VOTING": {func(gs *types.GenesisState) {
			r := g.record(gs, "staking")
			r.Approved, r.ApprovedRoot = true, otherRoot()
		}, "approved, but is not its round's approval"},
		"approved at another height": {func(gs *types.GenesisState) {
			g.record(gs, "network").Height--
		}, "approved, but is not its round's approval"},
		"approved at another time": {func(gs *types.GenesisState) {
			g.record(gs, "network").Time = g.round(gs).OpenedTime
		}, "approved, but is not its round's approval"},
		"approved nothing for an APPROVED distribution": {func(gs *types.GenesisState) {
			r := g.record(gs, "network")
			r.Approved, r.ApprovedRoot = false, nil
		}, "approved nothing, but its round was approved"},
		"approved nothing, next tally not after it": {func(gs *types.GenesisState) {
			g.dist(gs, "staking", voteDate).NextTallyTime = types.TimeRef(g.record(gs, "staking").Time)
		}, "approved nothing, but its distribution's next tally is not after it"},

		// An approved round's approval is its tally record and root tally.
		"round record at another height than the approval": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedHeight++
		}, "approved, but is not its round's approval"},
		"round record with reset fields": {func(gs *types.GenesisState) {
			g.round(gs).ResetHeight = 1
		}, "its current round's record carries reset fields"},
		"approved root tally short of the groups": {func(gs *types.GenesisState) {
			gs.RootTallies[g.rootTally(gs, g.approvedRoot())].LicenseWeight = math.LegacyOneDec()
		}, "the approved root's tally does not meet every threshold of its tally"},
		"approved round with no tally for it": {func(gs *types.GenesisState) {
			rec := g.record(gs, "network")
			var records []types.Tally
			for _, r := range gs.Tallies {
				if r.DistributionType != rec.DistributionType || r.Day != rec.Day || r.Round != rec.Round {
					records = append(records, r)
				}
			}
			var roots []types.RootTally
			for _, r := range gs.RootTallies {
				if r.DistributionType != rec.DistributionType || r.Day != rec.Day || r.Round != rec.Round {
					roots = append(roots, r)
				}
			}
			gs.Tallies, gs.RootTallies = records, roots
		}, "has no tally that approved it"},
		"approved round whose tally approved nothing": {func(gs *types.GenesisState) {
			r := g.record(gs, "network")
			r.Approved, r.ApprovedRoot = false, nil
			r.BlockedRoot, r.BlockedReasons = g.approvedRoot(), []string{types.TallyAllocationExceeded}
		}, "approved nothing, but its round was approved"},

		// genesis.go: an APPROVED distribution's own fields and date order.
		"approved summary_root of 31 bytes": {func(gs *types.GenesisState) {
			d := g.dist(gs, "network", voteDate)
			d.SummaryRoot = d.SummaryRoot[:31]
		}, "distribution network 2026-11-14 does not match its approved root (join)"},
		"approved root not the join of its subtree roots": {func(gs *types.GenesisState) {
			g.round(gs).ApprovedRoot = otherRoot()
		}, "is not its round's approved_root"},
		"approved total unset": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).Summary.RewardTotal = math.Int{}
		}, "the approved summary's reward_total is unset"},
		"approved before it opened": {func(gs *types.GenesisState) {
			r := g.round(gs)
			r.ApprovedTime = types.TimeRef(r.OpenedTime.Add(-time.Second))
		}, "approved_time is before the round opened"},
		"APPROVED with a next_tally_time": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).NextTallyTime = types.TimeRef(g.round(gs).ApprovedTime.Add(time.Second))
		}, "next_tally_time"},
		"challenge window ends before the approval": {func(gs *types.GenesisState) {
			g.dist(gs, "network", voteDate).ChallengePeriodEndTime = types.TimeRef(g.round(gs).ApprovedTime.Add(-time.Second))
		}, "challenge_period_end_time is before approved_time"},
		"approved date after a date not approved": {func(gs *types.GenesisState) {
			first, second := g.dist(gs, "network", voteDate), g.dist(gs, "network", "2026-11-15")
			fr, sr := g.round(gs), g.roundOf(gs, "network", "2026-11-15")
			second.Status, second.Root, second.SummaryRoot, second.RewardsRoot, second.Summary, second.ChallengePeriodEndTime =
				first.Status, first.Root, first.SummaryRoot, first.RewardsRoot, first.Summary, first.ChallengePeriodEndTime
			second.NextTallyTime = nil
			sr.ApprovedRoot, sr.ApprovedHeight, sr.ApprovedTime = fr.ApprovedRoot, fr.ApprovedHeight, fr.ApprovedTime
			first.Status, first.Root, first.SummaryRoot, first.RewardsRoot, first.Summary, first.ChallengePeriodEndTime =
				types.StatusVoting, nil, nil, nil, nil, nil
			first.NextTallyTime = types.TimeRef(fr.OpenedTime.Add(24 * time.Hour))
			fr.ApprovedRoot, fr.ApprovedHeight, fr.ApprovedTime = nil, 0, nil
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

	// A tally that lists a network's own reasons, alone or after the
	// module's, is valid: genesis validation does not know the network's
	// list, and accepts any reason of the form a summary check may list.
	for _, reasons := range [][]string{
		{"example.summary.over"},
		{types.TallyAllocationExceeded, "example.summary.other", "example.summary.over"},
		{types.TallyLimitUnavailable, "example.summary.over"},
		{types.TallyLimitUnavailable, types.TallySummaryCheckUnavailable},
	} {
		gs := g.fresh()
		r := g.record(gs, "staking")
		r.BlockedRoot, r.BlockedReasons = otherRoot(), reasons
		require.NoError(t, gs.Validate(), "%v", reasons)
	}
}

// A denomination other than the coded reward_denom is accepted: an upgrade
// that changes the denomination leaves earlier records in the old one, and
// a claim on them fails (D-146, stage 6). A candidate root and its approved
// distribution, and a candidate root that approved nothing, in another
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
		r, err := tf.Keeper.CandidateRoots.Get(tf.Ctx, rootKey)
		require.NoError(t, err)
		r.Summary.RewardDenom = "uother"
		require.NoError(t, tf.Keeper.CandidateRoots.Set(tf.Ctx, rootKey, r))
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
