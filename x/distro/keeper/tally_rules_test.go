package keeper_test

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The stakeholder group decides an approval (D-22, D-122): with the license
// and validator groups met, a root short of the stakeholder threshold is not
// approved, and is approved once its stake reaches it, exactly at the
// threshold included.
func TestTallyStakeholderGroupDecides(t *testing.T) {
	tf := newTallyFixture(t)
	tf.govern(t, func(p *types.Params) {
		p.Voting.Groups.Stakeholder = types.VoterGroup{Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.75")}
	})
	a := tf.newVoter(t)
	tf.License.Set(a.operator, 1000)
	tf.Staking.SetValidator(sdk.MustAccAddressFromBech32(a.operator), math.NewInt(750), math.LegacyNewDec(750), 900, true)
	other := sdk.MustAccAddressFromBech32(sample.AccAddress())
	// 750 of 1,001 is short of 0.75.
	tf.Staking.SetValidator(other, math.NewInt(251), math.LegacyNewDec(251), 100, true)
	tf.cast(t, a, "R")

	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	rt := tf.rootTally(t, "network", voteDate, 1, rootOf(a, "R"))
	require.False(t, rec.Approved)
	require.Equal(t, "1001", rec.EligibleStake.String())
	requireRoot(t, rt, 1, 1000, 900, 0, 750)
	require.True(t, types.MeetsThreshold(rt.LicenseWeight, rec.EligibleLicenseWeight, rec.Groups.LicenseGroup.Threshold), "licenses are met")
	require.True(t, types.MeetsThreshold(rt.ValidatorPower, rec.EligibleValidatorPower, rec.Groups.ValidatorGroup.Threshold), "validators are met")
	require.Equal(t, types.StatusVoting, distributionOf(t, tf.Fixture, "network", voteDate).Status)

	// 750 of 1,000 is exactly 0.75: met.
	tf.Staking.SetValidator(other, math.NewInt(250), math.LegacyNewDec(250), 100, true)
	tf.blockAt(t, "2026-11-18T01:00:02Z")
	rec = tf.record(t, "network", voteDate, 1)
	require.Equal(t, "1000", rec.EligibleStake.String())
	require.True(t, rec.Approved)
	require.Equal(t, types.StatusApproved, distributionOf(t, tf.Fixture, "network", voteDate).Status)
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
}

// Delegations to a validator that is not bonded count for no root, as in
// governance, and the eligible stake is the bonded pool alone. The voter's
// delegation to a bonded validator still counts.
func TestTallyUnbondedValidatorCountsNoStake(t *testing.T) {
	tf := newTallyFixture(t)
	tf.govern(t, func(p *types.Params) {
		p.Voting.Groups.Stakeholder = types.VoterGroup{Enabled: true, Threshold: types.DefaultValidatorThreshold}
	})
	u, d := tf.newVoter(t), tf.newVoter(t)
	uAcc, dAcc := sdk.MustAccAddressFromBech32(u.operator), sdk.MustAccAddressFromBech32(d.operator)
	tf.Staking.SetValidator(uAcc, math.NewInt(500), math.LegacyNewDec(500), 0, false)
	tf.Staking.Delegate(uAcc, uAcc, math.LegacyNewDec(300))
	tf.Staking.Delegate(dAcc, uAcc, math.LegacyNewDec(200))
	bonded := sdk.MustAccAddressFromBech32(sample.AccAddress())
	tf.Staking.SetValidator(bonded, math.NewInt(1000), math.LegacyNewDec(1000), 1000, true)
	tf.Staking.Delegate(dAcc, bonded, math.LegacyNewDec(100))
	tf.cast(t, u, "R")
	tf.cast(t, d, "S")

	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.Equal(t, "1000", rec.EligibleStake.String(), "the bonded pool only")
	require.Equal(t, uint64(2), rec.VotesCounted)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(u, "R")), 1, 0, 0, 0, 0)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(d, "S")), 1, 0, 0, 0, 100)
}

// Trusted members are counted, in the root tally's trusted and the round
// record's trusted_voted, only while the trusted group is enabled. The
// round record lists the trusted set, and the tally the trusted group's
// eligible total, only while it is enabled too: while it is disabled the
// members are not read, however many there are (D-154 sets no limit).
func TestTallyTrustedCountedOnlyWhileEnabled(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[enabled], func(t *testing.T) {
			tf := newTallyFixture(t)
			a := tf.voterWith(t, 1000, 1000)
			setTrusted(t, tf.Fixture, a.operator)
			tf.govern(t, func(p *types.Params) {
				p.Voting.Groups.Trusted = types.VoterGroup{}
				if enabled {
					p.Voting.Groups.Trusted = types.VoterGroup{Enabled: true, Threshold: math.LegacyOneDec()}
				}
			})
			tf.cast(t, a, "R")
			ctx := tf.blockAt(t, firstTally)
			r := tf.roundRecord(t, "network", voteDate, 1)
			ev := eventsOf(ctx, types.EventTypeDistributionApproved)
			require.Len(t, ev, 1, "network; staking has no vote")
			if enabled {
				require.Equal(t, []string{a.operator}, r.ApprovedTally.TrustedMembers)
				require.Equal(t, uint64(1), r.ApprovedTally.Tally.TrustedMemberCount)
				require.Equal(t, uint64(1), r.ApprovedTally.RootTally.TrustedVotes)
				require.Equal(t, []string{a.operator}, r.ApprovedTally.TrustedVoters)
				require.Equal(t, a.operator, attr(t, ev[0], types.AttributeKeyTrustedMembers))
				require.Equal(t, "1", attr(t, ev[0], types.AttributeKeyTrustedMemberCount))
			} else {
				require.Empty(t, r.ApprovedTally.TrustedMembers)
				require.Zero(t, r.ApprovedTally.Tally.TrustedMemberCount)
				require.Zero(t, r.ApprovedTally.RootTally.TrustedVotes)
				require.Empty(t, r.ApprovedTally.TrustedVoters)
				require.Equal(t, "", attr(t, ev[0], types.AttributeKeyTrustedMembers))
				require.Equal(t, "0", attr(t, ev[0], types.AttributeKeyTrustedMemberCount))
			}
			require.Equal(t, r.ApprovedTally.Tally, tf.record(t, "network", voteDate, 1))
			require.Equal(t, r.ApprovedTally.RootTally, tf.rootTally(t, "network", voteDate, 1, rootOf(a, "R")))
			require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
		})
	}
}

// While the trusted group is disabled a tally does not walk its members:
// with members in the store, the block's tallies read no member key, record
// an eligible trusted total of 0, and the approval records no trusted set.
// Enabling the group brings the members back at the next tally, which
// counts them and lists them in the round record and the approval event.
func TestTallyDisabledTrustedGroupReadsNoMembers(t *testing.T) {
	tf := newTallyFixture(t)
	// a has all the weight; it and four voters with none are the members.
	vs := []voter{tf.voterWith(t, 1000, 1000)}
	for range 4 {
		vs = append(vs, tf.newVoter(t))
	}
	a := vs[0]
	var members []string
	for _, v := range vs {
		members = append(members, v.operator)
	}
	setTrusted(t, tf.Fixture, members...)
	sort.Strings(members)
	tf.govern(t, func(p *types.Params) {
		p.Voting.Groups.Trusted = types.VoterGroup{}
	})
	tf.cast(t, a, "R")

	// Network is approved and staking, with no vote, is not.
	var ctx sdk.Context
	reads := trustedMemberReads(t, tf, func() { ctx = tf.blockAt(t, firstTally) })
	require.Zero(t, reads, "no trusted member is read while the group is disabled")
	r := tf.roundRecord(t, "network", voteDate, 1)
	require.Empty(t, r.ApprovedTally.TrustedMembers)
	require.Zero(t, r.ApprovedTally.Tally.TrustedMemberCount)
	require.Zero(t, tf.record(t, "staking", voteDate, 1).TrustedMemberCount)
	ev := eventsOf(ctx, types.EventTypeDistributionApproved)
	require.Len(t, ev, 1)
	require.Equal(t, "", attr(t, ev[0], types.AttributeKeyTrustedMembers))
	require.Equal(t, "0", attr(t, ev[0], types.AttributeKeyTrustedMemberCount))
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))

	// Enabled, staking's next tally reads, counts and lists the members.
	tf.govern(t, func(p *types.Params) {
		p.Voting.Groups.Trusted = types.VoterGroup{Enabled: true, Threshold: math.LegacyOneDec()}
	})
	for _, v := range vs {
		tf.castMsg(t, votetest.Seal(votetest.New(v.agent, "staking", voteDate, 1, 1, voteSnapshot, "S",
			votetest.Total("staking.standard", 100), votetest.Total("staking.extended", 100)), voteChain, 3))
	}
	reads = trustedMemberReads(t, tf, func() { ctx = tf.blockAt(t, "2026-11-18T01:00:02Z") })
	require.Positive(t, reads)
	r = tf.roundRecord(t, "staking", voteDate, 1)
	require.Equal(t, members, r.ApprovedTally.TrustedMembers)
	require.Equal(t, uint64(len(members)), r.ApprovedTally.Tally.TrustedMemberCount)
	require.ElementsMatch(t, members, r.ApprovedTally.TrustedVoters)
	ev = eventsOf(ctx, types.EventTypeDistributionApproved)
	require.Len(t, ev, 1)
	require.Equal(t, strings.Join(members, ","), attr(t, ev[0], types.AttributeKeyTrustedMembers))
	require.Equal(t, "5", attr(t, ev[0], types.AttributeKeyTrustedMemberCount))
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
}

// trustedMemberReads runs fn with the store traced and counts the
// operations on a trusted member's key.
func trustedMemberReads(t *testing.T, tf *tallyFixture, fn func()) int {
	t.Helper()
	var trace bytes.Buffer
	tf.Store.SetTracer(&trace)
	fn()
	tf.Store.SetTracer(nil)
	n := 0
	dec := json.NewDecoder(&trace)
	for dec.More() {
		var o struct {
			Key []byte `json:"key"`
		}
		require.NoError(t, dec.Decode(&o))
		if bytes.HasPrefix(o.Key, types.TrustedMembersPrefix.Bytes()) {
			n++
		}
	}
	return n
}

// Shares are worth nothing when the validator has no delegator shares, or
// when there are none to value: a validator with zero shares, and a
// validator whose counted delegators hold more shares than it has (which
// leaves it a negative remainder), add no stake and do not fail the tally.
func TestTallyZeroSharesCountNoStake(t *testing.T) {
	tf := newTallyFixture(t)
	tf.govern(t, func(p *types.Params) {
		p.Voting.Groups.Stakeholder = types.VoterGroup{Enabled: true, Threshold: types.DefaultValidatorThreshold}
	})
	empty, toEmpty := tf.newVoter(t), tf.newVoter(t)
	emptyAcc := sdk.MustAccAddressFromBech32(empty.operator)
	tf.Staking.SetValidator(emptyAcc, math.NewInt(100), math.LegacyZeroDec(), 10, true)
	tf.Staking.Delegate(sdk.MustAccAddressFromBech32(toEmpty.operator), emptyAcc, math.LegacyNewDec(50))

	over, overDelegator := tf.newVoter(t), tf.newVoter(t)
	overAcc := sdk.MustAccAddressFromBech32(over.operator)
	tf.Staking.SetValidator(overAcc, math.NewInt(100), math.LegacyNewDec(100), 10, true)
	tf.Staking.Delegate(sdk.MustAccAddressFromBech32(overDelegator.operator), overAcc, math.LegacyNewDec(150))

	tf.cast(t, empty, "E")
	tf.cast(t, toEmpty, "F")
	tf.cast(t, over, "O")
	tf.cast(t, overDelegator, "P")
	tf.blockAt(t, firstTally)
	require.Equal(t, uint64(4), tf.record(t, "network", voteDate, 1).VotesCounted)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(empty, "E")), 1, 0, 10, 0, 0)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(toEmpty, "F")), 1, 0, 0, 0, 0)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(over, "O")), 1, 0, 10, 0, 0)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(overDelegator, "P")), 1, 0, 0, 0, 150)
}

// backlogFixture has six dates of network and staking, 2026-11-14 to
// 2026-11-19, all due and voted for by the one voter with weight, so every
// one would be approved at its next tally; approval.min_interval is 0.
func backlogFixture(t *testing.T) (*tallyFixture, []string) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.govern(t, func(p *types.Params) { p.Approval.MinInterval = 0 })
	dates := []string{"2026-11-14", "2026-11-15", "2026-11-16", "2026-11-17", "2026-11-18", "2026-11-19"}
	// One block after each midnight creates and opens the next date. Nobody
	// has voted, so 2026-11-14 is tallied and approves nothing.
	for _, m := range []string{"2026-11-16T00:00:02Z", "2026-11-17T00:00:02Z", "2026-11-18T00:00:02Z", "2026-11-19T00:00:02Z", "2026-11-20T00:00:02Z", "2026-11-23T00:00:02Z"} {
		tf.blockAt(t, m)
	}
	for _, date := range dates {
		require.Equal(t, types.StatusVoting, distributionOf(t, tf.Fixture, "network", date).Status, date)
		snap := snapshotOf(t, tf.Fixture, date).Height
		tf.castMsg(t, votetest.Seal(votetest.New(a.agent, "network", date, 1, 1, snap, "R",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3))
		tf.castMsg(t, votetest.Seal(votetest.New(a.agent, "staking", date, 1, 1, snap, "S",
			votetest.Total("staking.standard", 100), votetest.Total("staking.extended", 100)), voteChain, 3))
	}
	return tf, dates
}

// approvedIn counts the dates of typ approved in the fixture's last block.
func approvedIn(t *testing.T, tf *tallyFixture, typ string, dates []string) int {
	t.Helper()
	n := 0
	for _, date := range dates {
		d := distributionOf(t, tf.Fixture, typ, date)
		if d.Status == types.StatusApproved && tf.roundRecord(t, typ, date, 1).ApprovedHeight == tf.height {
			n++
		}
	}
	return n
}

// A type approves at most one date per block (D-11, D-13): with
// approval.min_interval 0 a backlog of six fully voted dates takes six
// blocks to clear, one date of each type in each, and each block tallies
// one date of each type. Network and staking each approve a date in the
// same block.
func TestTallyOneApprovalPerTypePerBlock(t *testing.T) {
	tf, dates := backlogFixture(t)
	when := at(t, "2026-11-23T01:00:03Z")
	for i, date := range dates {
		ctx := tf.blockAtTime(t, when)
		tallies := map[string]int{}
		for _, e := range eventsOf(ctx, types.EventTypeTallyRun) {
			tallies[attr(t, e, types.AttributeKeyDistributionType)]++
		}
		require.Equal(t, map[string]int{"network": 1, "staking": 1}, tallies, "block %d", i)
		require.Len(t, eventsOf(ctx, types.EventTypeDistributionApproved), 2, "block %d", i)
		for _, typ := range []string{"network", "staking"} {
			require.Equal(t, 1, approvedIn(t, tf, typ, dates), "%s in block %d", typ, i)
			d := distributionOf(t, tf.Fixture, typ, date)
			require.Equal(t, types.StatusApproved, d.Status, "%s %s", typ, date)
			require.Equal(t, when, tf.roundRecord(t, typ, date, 1).ApprovedTime)
			if i+1 < len(dates) {
				next := distributionOf(t, tf.Fixture, typ, dates[i+1])
				require.Equal(t, types.StatusVoting, next.Status, "%s %s waits for the next block", typ, dates[i+1])
				require.False(t, next.NextTallyTime.After(when), "with catch-up 0 the next date is due at once")
			}
		}
		require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
		when = when.Add(15 * time.Second)
	}
	// Cleared: 2026-11-20 is not due before 2026-11-24.
	ctx := tf.blockAtTime(t, when)
	require.Empty(t, eventsOf(ctx, types.EventTypeTallyRun))
	require.Equal(t, types.StatusVoting, distributionOf(t, tf.Fixture, "network", "2026-11-20").Status)
}

// The Vote query's counts is whether the vote would count at a tally now:
// a current-round vote from a voting agent that is an active node of the
// operator does; one whose voting agent was revoked, one whose node was
// deactivated, and one from an earlier round do not, and the tally skips or
// ignores each.
func TestVoteQueryCountsIsTallyValidity(t *testing.T) {
	tf := newTallyFixture(t)
	valid, revoked, deactivated, earlier := tf.voterWith(t, 100, 100), tf.voterWith(t, 100, 100), tf.voterWith(t, 100, 100), tf.voterWith(t, 100, 100)
	for _, v := range []voter{valid, revoked, deactivated, earlier} {
		tf.cast(t, v, "R")
	}
	counts := func(v voter) bool {
		t.Helper()
		res, err := queryServer(tf.Fixture).Vote(tf.Ctx, &types.QueryVoteRequest{DistributionType: "network", Day: voteDate, Operator: v.operator})
		require.NoError(t, err)
		return res.Counts
	}
	for _, v := range []voter{valid, revoked, deactivated, earlier} {
		require.True(t, counts(v))
	}

	_, err := tf.ms.RevokeVotingAgent(tf.Ctx, &types.MsgRevokeVotingAgent{Operator: revoked.operator, Agent: revoked.agent})
	require.NoError(t, err)
	tf.Network.Deactivate(sdk.MustAccAddressFromBech32(deactivated.agent))
	require.True(t, counts(valid))
	require.False(t, counts(revoked), "voting agent revoked")
	require.False(t, counts(deactivated), "node deactivated")

	// The tally agrees: two counted, two skipped.
	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.Equal(t, uint64(2), rec.VotesCounted)
	require.Equal(t, uint64(2), rec.VotesSkipped)

	// A vote from a round below the distribution's does not count, though
	// its voting agent and node are valid. No reset exists yet, so the round is
	// moved directly.
	ctx, _ := tf.Ctx.CacheContext()
	d := distributionOf(t, tf.Fixture, "network", voteDate)
	d.Round = 2
	require.NoError(t, tf.Keeper.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d))
	_, err = queryServer(tf.Fixture).Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Day: voteDate, Operator: earlier.operator})
	require.Error(t, err, "no vote in the current round, 2 (D-168)")
	res, err := queryServer(tf.Fixture).Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Day: voteDate, Operator: earlier.operator, Round: 1})
	require.NoError(t, err)
	require.False(t, res.Counts, "earlier round")
	require.True(t, res.Reset_, "an earlier round was reset")
	require.Equal(t, uint32(1), res.Round)
	require.Equal(t, uint32(2), res.CurrentRound)
}

// License weights are read once per block (P-19): the license settings once,
// the first time a tally needs a license weight, the capped total once, and
// each counted voter's weight once, however many types are tallied. With the
// license group disabled the settings and the voters' weights are not read.
func TestTallyLicenseReadsPerBlock(t *testing.T) {
	setup := func(t *testing.T, license bool) *tallyFixture {
		tf := newTallyFixture(t)
		if !license {
			tf.govern(t, func(p *types.Params) { p.Voting.Groups.License = types.VoterGroup{} })
		}
		for i := 0; i < 3; i++ {
			v := tf.voterWith(t, 100, 100)
			tf.cast(t, v, "R")
			tf.castMsg(t, votetest.Seal(votetest.New(v.agent, "staking", voteDate, 1, 1, voteSnapshot, "S",
				votetest.Total("staking.standard", 100), votetest.Total("staking.extended", 100)), voteChain, 3))
		}
		return tf
	}
	t.Run("license group enabled", func(t *testing.T) {
		tf := setup(t, true)
		reads, settings := tf.License.Reads, tf.License.SettingsReads
		ctx := tf.blockAt(t, firstTally)
		require.Len(t, eventsOf(ctx, types.EventTypeTallyRun), 2, "network and staking are both tallied")
		require.Equal(t, 1, tf.License.SettingsReads-settings)
		require.Equal(t, 3+1+1, tf.License.Reads-reads, "three voters, the settings and the total")
	})
	t.Run("license group disabled", func(t *testing.T) {
		tf := setup(t, false)
		reads, settings := tf.License.Reads, tf.License.SettingsReads
		ctx := tf.blockAt(t, firstTally)
		require.Len(t, eventsOf(ctx, types.EventTypeTallyRun), 2)
		require.Zero(t, tf.License.SettingsReads-settings)
		require.Equal(t, 1, tf.License.Reads-reads, "the total only, for the record's eligible totals")
	})
}
