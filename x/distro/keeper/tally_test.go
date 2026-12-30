package keeper_test

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// firstTally is the first block at or after network 2026-11-14's earliest
// approval, 2026-11-18 00:00:00, in the votingFixture.
const firstTally = "2026-11-18T00:00:02Z"

// tallyFixture is votingFixture with blocks after it and license and staking
// weights set by the test.
type tallyFixture struct {
	*votingFixture
	height int64
}

func newTallyFixture(t *testing.T) *tallyFixture {
	t.Helper()
	return &tallyFixture{votingFixture: newVotingFixture(t), height: 9_400_001}
}

// weigh gives operator license weight and, when power is positive, a bonded
// validator with that power and as many tokens and shares.
func (tf *tallyFixture) weigh(operator string, license uint64, power int64) {
	tf.License.Set(operator, license)
	if power > 0 {
		tf.Staking.SetValidator(sdk.MustAccAddressFromBech32(operator), math.NewInt(power), math.LegacyNewDec(power), power, true)
	}
}

// voterWith is a new voter with license weight and validator power.
func (tf *tallyFixture) voterWith(t *testing.T, license uint64, power int64) voter {
	t.Helper()
	v := tf.newVoter(t)
	tf.weigh(v.operator, license, power)
	return v
}

// secondAgent activates and authorizes another node of v's operator.
func (tf *tallyFixture) secondAgent(t *testing.T, v voter) voter {
	t.Helper()
	agent := sample.AccAddress()
	tf.Network.Activate(sdk.MustAccAddressFromBech32(agent), sdk.MustAccAddressFromBech32(v.operator))
	_, err := tf.ms.AuthorizeVotingAgent(tf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: v.operator, Agent: agent})
	require.NoError(t, err)
	return voter{operator: v.operator, agent: agent}
}

func (tf *tallyFixture) cast(t *testing.T, v voter, label string) {
	t.Helper()
	_, err := tf.ms.Vote(tf.Ctx, v.vote(label))
	require.NoError(t, err)
}

func (tf *tallyFixture) castMsg(t *testing.T, m *types.MsgVote) {
	t.Helper()
	_, err := tf.ms.Vote(tf.Ctx, m)
	require.NoError(t, err)
}

// groups changes the voter groups in code, as a software upgrade would: the
// keeper is rebuilt over the same store with the changed config (D-178), and
// the change applies from the next tally (D-120).
func (tf *tallyFixture) groups(t *testing.T, change func(*types.VoterGroups)) {
	t.Helper()
	tf.SetVoterGroups(change)
	tf.ms = newMsgServer(tf.Fixture)
}

// edit changes the stored settings directly, so a test can also store
// settings the handler would refuse.
func (tf *tallyFixture) edit(t *testing.T, change func(*types.Params)) {
	t.Helper()
	p, err := tf.Keeper.Params.Get(tf.Ctx)
	require.NoError(t, err)
	change(&p)
	require.NoError(t, tf.Keeper.Params.Set(tf.Ctx, p))
}

// govern changes the settings through MsgUpdateParams.
func (tf *tallyFixture) govern(t *testing.T, change func(*types.Params)) {
	t.Helper()
	p, err := tf.Keeper.Params.Get(tf.Ctx)
	require.NoError(t, err)
	change(&p)
	_, err = tf.ms.UpdateParams(tf.Ctx, &types.MsgUpdateParams{Authority: tf.Authority, Params: p})
	require.NoError(t, err)
}

// blockAt runs the next block's start at when and makes it the fixture's
// context, so votes after it are sent in that block.
func (tf *tallyFixture) blockAt(t *testing.T, when string) sdk.Context {
	t.Helper()
	return tf.blockAtTime(t, at(t, when))
}

func (tf *tallyFixture) blockAtTime(t *testing.T, when time.Time) sdk.Context {
	t.Helper()
	tf.height++
	ctx := block(t, tf.Fixture, tf.height, when)
	tf.Ctx = ctx
	return ctx
}

func (tf *tallyFixture) record(t *testing.T, typ, date string, round uint32) tallyView {
	t.Helper()
	r, err := tf.Keeper.Tallies.Get(tf.Ctx, collections.Join3(typ, day(t, date), round))
	require.NoError(t, err)
	return viewTally(t, tf.Keeper, tf.Ctx, r)
}

func (tf *tallyFixture) hasRecord(t *testing.T, typ, date string, round uint32) bool {
	t.Helper()
	ok, err := tf.Keeper.Tallies.Has(tf.Ctx, collections.Join3(typ, day(t, date), round))
	require.NoError(t, err)
	return ok
}

func (tf *tallyFixture) rootTally(t *testing.T, typ, date string, round uint32, root []byte) types.RootTally {
	t.Helper()
	r, err := tf.Keeper.RootTallies.Get(tf.Ctx, collections.Join4(typ, day(t, date), round, root))
	require.NoError(t, err)
	return r
}

// requireNoRootTally checks that root has no root tally in the round: a
// root with no weight in any enabled group is left out.
func (tf *tallyFixture) requireNoRootTally(t *testing.T, typ, date string, round uint32, root []byte) {
	t.Helper()
	has, err := tf.Keeper.RootTallies.Has(tf.Ctx, collections.Join4(typ, day(t, date), round, root))
	require.NoError(t, err)
	require.False(t, has, "a root with no weight in an enabled group has no root tally")
}

func (tf *tallyFixture) roundRecord(t *testing.T, typ, date string, round uint32) types.DistributionRound {
	t.Helper()
	r, err := tf.Keeper.DistributionRounds.Get(tf.Ctx, collections.Join3(typ, day(t, date), round))
	require.NoError(t, err)
	return r
}

// approvedRootTally returns the root tally of a round's approved root.
func (tf *tallyFixture) approvedRootTally(t *testing.T, typ, date string, round uint32) types.RootTally {
	t.Helper()
	r := tf.roundRecord(t, typ, date, round)
	require.NotEmpty(t, r.ApprovedRoot)
	return tf.rootTally(t, typ, date, round, r.ApprovedRoot)
}

// listAttr splits a comma-joined event attribute into its entries.
func listAttr(t *testing.T, e sdk.Event, key string) []string {
	t.Helper()
	v := attr(t, e, key)
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

func rootOf(v voter, label string) []byte { return v.vote(label).Root }

// requireRoot checks a root tally's totals: votes, license units, validator
// power, trusted operators and stake.
func requireRoot(t *testing.T, rt types.RootTally, votes uint64, license, power int64, trusted uint64, stake int64) {
	t.Helper()
	require.Equal(t, votes, uint64(rt.VoteCount), "votes")
	require.Equal(t, math.LegacyNewDec(license).String(), rt.LicenseWeight.String(), "license weight")
	require.Equal(t, math.NewInt(power).String(), rt.ValidatorWeight.String(), "validator power")
	require.Equal(t, math.NewIntFromUint64(trusted).String(), rt.TrustedOperatorWeight.String(), "trusted votes")
	require.Equal(t, math.NewInt(stake).String(), rt.StakeholderWeight.String(), "stake")
}

// scenarioGroups sets the scenarios' groups: licenses and validators at
// 2/3, trusted at 100% with members, stakeholders disabled.
func (tf *tallyFixture) scenarioGroups(t *testing.T, members ...string) {
	t.Helper()
	setTrusted(t, tf.Fixture, members...)
	tf.groups(t, func(g *types.VoterGroups) {
		g.License.Enabled, g.License.Threshold = true, math.LegacyMustNewDecFromStr("0.667")
		g.Validator = &types.VoterGroup{Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.666666666666666666")}
		g.TrustedOperator = &types.VoterGroup{Enabled: true, Threshold: math.LegacyOneDec()}
	})
}

// "One voter group meets its threshold, another doesn't", case A: licenses
// 900 / 1,200 and validators 7,400,000 / 10,000,000 are met, trusted 4 / 5
// is not, so nothing is approved and the date is tallied again an hour
// later. Each fix works at the next tally: V5 votes, or governance removes
// V5. An enabled trusted group with no members is never met (D-7), and
// disabling it works at the next tally (D-120).
func TestScenarioOneGroupShortCaseA(t *testing.T) {
	setup := func(t *testing.T) (*tallyFixture, []voter) {
		tf := newTallyFixture(t)
		vs := make([]voter, 5)
		for i := 0; i < 4; i++ {
			vs[i] = tf.voterWith(t, 225, 1_850_000)
		}
		vs[4] = tf.voterWith(t, 0, 0)
		tf.weigh(sample.AccAddress(), 300, 2_600_000)
		members := make([]string, 5)
		for i, v := range vs {
			members[i] = v.operator
		}
		tf.scenarioGroups(t, members...)
		for _, v := range vs[:4] {
			tf.cast(t, v, "R20")
		}

		// Not yet due: no tally.
		tf.blockAt(t, "2026-11-17T23:59:57Z")
		require.False(t, tf.hasRecord(t, "network", voteDate, 1))

		ctx := tf.blockAt(t, firstTally)
		rec := tf.record(t, "network", voteDate, 1)
		require.False(t, rec.Approved)
		require.True(t, rec.GroupsValid)
		// The stakeholder group is disabled: it is not in the tally's
		// groups, so its total reads as 0.
		require.Equal(t, fmt.Sprint(types.EligibleTotals{LicenseWeight: math.LegacyNewDec(1200), ValidatorPower: math.NewInt(10_000_000),
			TrustedOperatorCount: 5, Stake: math.ZeroInt()}), fmt.Sprint(rec.Eligible()))
		require.Nil(t, rec.VoterGroups.Stakeholder)
		require.Equal(t, uint64(4), rec.VotesCounted)
		require.Equal(t, uint64(1), rec.Roots)
		requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(vs[0], "R20")), 4, 900, 7_400_000, 4, 0)
		d := distributionOf(t, tf.Fixture, "network", voteDate)
		require.Equal(t, types.StatusVoting, d.Status)
		requireTime(t, at(t, "2026-11-18T01:00:02Z"), d.NextTallyTime)
		ev := eventsOf(ctx, types.EventTypeDistributionTallied)
		require.Len(t, ev, 2, "network and staking are both tallied")
		require.Equal(t, "false", attr(t, ev[0], types.AttributeKeyApproved))
		require.Equal(t, "2026-11-18T01:00:02Z", attr(t, ev[0], types.AttributeKeyNextTallyTime))
		requireKeys(t, ev[0], tallyKeys...)
		// The groups and thresholds used are in the stored tally, which the
		// Tally query gives at the event's height.
		require.Equal(t, "1.000000000000000000", rec.VoterGroups.TrustedOperator.Threshold.String())
		require.Empty(t, eventsOf(ctx, types.EventTypeDistributionApproved))
		// Network 2026-11-15 waits behind it.
		require.False(t, tf.hasRecord(t, "network", "2026-11-15", 1))
		return tf, vs
	}

	t.Run("V5 votes", func(t *testing.T) {
		tf, vs := setup(t)
		tf.cast(t, vs[4], "R20")
		// Between tallies nothing is tallied.
		tf.blockAt(t, "2026-11-18T00:30:00Z")
		require.Equal(t, at(t, firstTally), tf.record(t, "network", voteDate, 1).Time)

		ctx := tf.blockAt(t, "2026-11-18T01:00:02Z")
		root := rootOf(vs[0], "R20")
		d := distributionOf(t, tf.Fixture, "network", voteDate)
		require.Equal(t, types.StatusApproved, d.Status)
		r := tf.roundRecord(t, "network", voteDate, 1)
		require.Equal(t, root, r.ApprovedRoot)
		requireTime(t, at(t, "2026-11-18T01:00:02Z"), r.ApprovedTime)
		require.Equal(t, tf.height, r.ApprovedHeight)
		requireTime(t, at(t, "2026-11-21T01:00:02Z"), d.ChallengePeriodEndTime, "the challenge window is 72 hours")
		summary := vs[0].vote("R20")
		require.Equal(t, summary.Summary, *d.Summary)
		require.Equal(t, summary.RewardsRoot, d.RewardsRoot)
		require.Equal(t, root, d.Root, "the root is stored on the distribution")
		require.Nil(t, d.NextTallyTime, "approval clears next_tally_time")
		approvedTally := tf.record(t, "network", voteDate, 1)
		require.True(t, approvedTally.Approved)
		require.Equal(t, root, approvedTally.ApprovedRoot, "the same root in the tally and the round")
		require.Empty(t, approvedTally.BlockedRoot)
		require.Empty(t, approvedTally.BlockedReasons)

		ev := eventsOf(ctx, types.EventTypeDistributionApproved)
		require.Len(t, ev, 1)
		requireKeys(t, ev[0], approvedKeys...)
		requireRoot(t, tf.rootTally(t, "network", voteDate, 1, r.ApprovedRoot), 5, 900, 7_400_000, 5, 0)
		require.Equal(t, uint64(5), tf.record(t, "network", voteDate, 1).TrustedOperatorCount)
		require.Equal(t, hex.EncodeToString(root), attr(t, ev[0], types.AttributeKeyRoot))
		require.Equal(t, "2026-11-21T01:00:02Z", attr(t, ev[0], types.AttributeKeyChallengePeriodEnd))
		require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
	})

	t.Run("governance removes V5", func(t *testing.T) {
		tf, vs := setup(t)
		_, err := tf.ms.RemoveTrustedOperators(tf.Ctx, &types.MsgRemoveTrustedOperators{Signer: tf.Authority, Operators: []string{vs[4].operator}})
		require.NoError(t, err)
		ctx := tf.blockAt(t, "2026-11-18T01:00:02Z")
		require.Equal(t, types.StatusApproved, distributionOf(t, tf.Fixture, "network", voteDate).Status)
		rec := tf.record(t, "network", voteDate, 1)
		require.Equal(t, uint64(4), rec.TrustedOperatorCount)
		ev := eventsOf(ctx, types.EventTypeDistributionApproved)
		require.Len(t, ev, 1)
		requireKeys(t, ev[0], approvedKeys...)
		r := tf.roundRecord(t, "network", voteDate, 1)
		require.Equal(t, int64(4), tf.rootTally(t, "network", voteDate, 1, r.ApprovedRoot).TrustedOperatorWeight.Int64())
	})

	// A member added by a holder of trusted.operators.add, or removed by a holder of
	// trusted.operators.remove, is read at the next tally exactly as one governance
	// adds or removes: the same tally either way. The tally reads the group as
	// changed: the removed V5, which voted for the root, is neither a member
	// nor a trusted voter of it, and the added member is both, its vote
	// making the difference between 4 and 5 trusted voters.
	t.Run("grantees change the group as governance does", func(t *testing.T) {
		type outcome struct {
			approved        bool
			members, voters int
			counted         uint64
			eligible        types.EligibleTotals
		}
		run := func(t *testing.T, byGrant, newVotes bool) outcome {
			tf, vs := setup(t)
			adder, remover := tf.Authority, tf.Authority
			if byGrant {
				adder, remover = sample.AccAddress(), sample.AccAddress()
				require.NoError(t, tf.Keeper.Grants.GrantTo(tf.Ctx, adder, []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}))
				require.NoError(t, tf.Keeper.Grants.GrantTo(tf.Ctx, remover, []accesstypes.ActionScopes{{Action: types.ActionTrustedRemove}}))
			}
			tf.cast(t, vs[4], "R20")
			w := tf.voterWith(t, 0, 0)
			if newVotes {
				tf.cast(t, w, "R20")
			}
			_, err := tf.ms.AddTrustedOperators(tf.Ctx, &types.MsgAddTrustedOperators{Signer: adder, Operators: []string{w.operator}})
			require.NoError(t, err)
			_, err = tf.ms.RemoveTrustedOperators(tf.Ctx, &types.MsgRemoveTrustedOperators{Signer: remover, Operators: []string{vs[4].operator}})
			require.NoError(t, err)
			tf.blockAt(t, "2026-11-18T01:00:02Z")
			rec := tf.record(t, "network", voteDate, 1)
			return outcome{approved: rec.Approved, counted: rec.VotesCounted, eligible: rec.Eligible(),
				members: int(rec.TrustedOperatorCount),
				voters:  int(tf.rootTally(t, "network", voteDate, 1, rootOf(vs[0], "R20")).TrustedOperatorWeight.Int64())}
		}
		gov := run(t, false, true)
		require.True(t, gov.approved, "the four voters and the added member are every member")
		require.Equal(t, 5, gov.members, "V1 to V4 and the added member: not V5")
		require.Equal(t, 5, gov.voters, "V5's vote is not a trusted one")
		require.Equal(t, gov, run(t, true, true))

		without := run(t, false, false)
		require.False(t, without.approved)
		require.Equal(t, 5, without.members)
		require.Equal(t, 4, without.voters, "the added member's vote is the fifth")
		require.Equal(t, without, run(t, true, false))
	})

	t.Run("an enabled group with no members is never met", func(t *testing.T) {
		tf, _ := setup(t)
		setTrusted(t, tf.Fixture)
		tf.blockAt(t, "2026-11-18T01:00:02Z")
		rec := tf.record(t, "network", voteDate, 1)
		require.False(t, rec.Approved)
		require.True(t, rec.GroupsValid)
		require.Zero(t, rec.TrustedOperatorCount)

		tf.groups(t, func(g *types.VoterGroups) { g.TrustedOperator = &types.VoterGroup{} })
		tf.blockAt(t, "2026-11-18T02:00:02Z")
		require.True(t, tf.record(t, "network", voteDate, 1).Approved)
		require.Equal(t, types.StatusApproved, distributionOf(t, tf.Fixture, "network", voteDate).Status)
	})
}

// Case B: licenses 760 / 1,200 is short, however strong the validators
// (90%) and trusted (5 / 5): no single group decides alone.
func TestScenarioOneGroupShortCaseB(t *testing.T) {
	tf := newTallyFixture(t)
	vs := make([]voter, 5)
	members := make([]string, 5)
	for i := range vs {
		vs[i] = tf.voterWith(t, 152, 1_800_000)
		members[i] = vs[i].operator
	}
	tf.weigh(sample.AccAddress(), 440, 1_000_000)
	tf.scenarioGroups(t, members...)
	for _, v := range vs {
		tf.cast(t, v, "R20")
	}
	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.False(t, rec.Approved)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(vs[0], "R20")), 5, 760, 9_000_000, 5, 0)
	require.Equal(t, types.StatusVoting, distributionOf(t, tf.Fixture, "network", voteDate).Status)
}

// The comparison is exact (D-22): a share equal to the threshold meets it,
// one unit less does not. 2,001,000 of 3,000,000 validator power and 667 of
// 1,000 license units meet the default 0.667; one unit less of either does
// not.
func TestTallyThresholdIsExact(t *testing.T) {
	for _, c := range []struct {
		name    string
		license uint64
		power   int64
		want    bool
	}{
		{"both exactly at the threshold", 667, 2_001_000, true},
		{"one license unit short", 666, 2_001_000, false},
		{"one unit of power short", 667, 2_000_999, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			tf := newTallyFixture(t)
			v := tf.voterWith(t, c.license, c.power)
			tf.weigh(sample.AccAddress(), 1000-c.license, 3_000_000-c.power)
			tf.cast(t, v, "R")
			tf.blockAt(t, firstTally)
			require.Equal(t, c.want, tf.record(t, "network", voteDate, 1).Approved)
		})
	}
}

// With no license weights in force (P-6) the license group has no eligible
// weight and is never met, however the validators vote (D-7). Disabling the
// group applies at the next tally (D-120).
func TestTallyNoLicenseWeightsNeverMet(t *testing.T) {
	tf := newTallyFixture(t)
	a, b := tf.voterWith(t, 0, 600), tf.voterWith(t, 0, 400)
	tf.cast(t, a, "R")
	tf.cast(t, b, "R")
	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.False(t, rec.Approved)
	require.True(t, rec.EligibleLicenseWeight.IsZero())
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(a, "R")), 2, 0, 1000, 0, 0)

	tf.groups(t, func(g *types.VoterGroups) { *g.License = types.LicenseVoterGroup{Threshold: math.LegacyZeroDec()} })
	tf.blockAt(t, "2026-11-18T01:00:02Z")
	require.True(t, tf.record(t, "network", voteDate, 1).Approved)
}

// A root whose summary states another snapshot height never qualifies
// (D-5), however much weight it has; the same voters' root with the
// recorded height is approved.
func TestTallyOtherSnapshotHeightNeverQualifies(t *testing.T) {
	tf := newTallyFixture(t)
	a, b := tf.voterWith(t, 600, 600), tf.voterWith(t, 400, 400)
	wrong := func(v voter) *types.MsgVote {
		return votetest.Seal(votetest.New(v.agent, "network", voteDate, 1, 1, voteSnapshot-1, "wrong",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3)
	}
	tf.castMsg(t, wrong(a))
	tf.castMsg(t, wrong(b))
	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.False(t, rec.Approved)
	rt := tf.rootTally(t, "network", voteDate, 1, wrong(a).Root)
	require.True(t, rec.VoterGroups.RootMeets(rt), "the root meets every group")

	tf.cast(t, a, "right")
	tf.cast(t, b, "right")
	tf.blockAt(t, "2026-11-18T01:00:02Z")
	require.Equal(t, rootOf(a, "right"), tf.roundRecord(t, "network", voteDate, 1).ApprovedRoot)
}

// Voter groups that break the voter-group rule are refused when the keeper
// is built, so a node never starts with them (D-121, D-178): NewKeeper
// panics with ErrInvalidConfig.
func TestTallyInvalidGroupsRefused(t *testing.T) {
	tf := newTallyFixture(t)
	require.PanicsWithError(t, types.ErrInvalidConfig.Wrap("voting.groups: no enabled voter group has a threshold above 0.5").Error(), func() {
		tf.groups(t, func(g *types.VoterGroups) {
			g.License.Threshold = math.LegacyMustNewDecFromStr("0.5")
			g.Validator.Threshold = math.LegacyMustNewDecFromStr("0.5")
		})
	})
}

// A paused date is not tallied; the other type is. Once resumed it is
// tallied at the next block.
func TestTallyNotWhilePaused(t *testing.T) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	s, err := tf.Keeper.DistributionTypes.Get(tf.Ctx, "network")
	require.NoError(t, err)
	s.Pause = &types.DistributionTypePause{FromDay: day(t, voteDate), UpdatedHeight: 1, UpdatedTime: at(t, "2026-11-15T00:00:00Z"), UpdatedBy: sample.AccAddress()}
	require.NoError(t, tf.Keeper.DistributionTypes.Set(tf.Ctx, "network", s))
	tf.blockAt(t, firstTally)
	require.False(t, tf.hasRecord(t, "network", voteDate, 1))
	require.True(t, tf.hasRecord(t, "staking", voteDate, 1))

	s.Pause = nil
	require.NoError(t, tf.Keeper.DistributionTypes.Set(tf.Ctx, "network", s))
	tf.blockAt(t, "2026-11-18T00:00:07Z")
	require.True(t, tf.record(t, "network", voteDate, 1).Approved)
}

// "Weights change while a date is voting": Mallory's mistaken licenses
// keep the honest root short (70,000 / 110,415); once they are revoked
// the next tally reads the new weights, in her vote and in the eligible
// total, and approves it (70,000 / 100,415). Units are hundredths.
func TestScenarioWeightsChangeWhileVoting(t *testing.T) {
	tf := newTallyFixture(t)
	honest := tf.voterWith(t, 70_000, 9_000)
	mallory := tf.voterWith(t, 10_415, 0)
	tf.weigh(sample.AccAddress(), 30_000, 1_000)
	tf.cast(t, honest, "R20")
	tf.cast(t, mallory, "R20M")

	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.False(t, rec.Approved)
	require.Equal(t, "110415.000000000000000000", rec.EligibleLicenseWeight.String())
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(mallory, "R20M")), 1, 10_415, 0, 0, 0)

	tf.License.Set(mallory.operator, 415)
	tf.blockAt(t, "2026-11-18T01:00:02Z")
	rec = tf.record(t, "network", voteDate, 1)
	require.True(t, rec.Approved)
	require.Equal(t, "100415.000000000000000000", rec.EligibleLicenseWeight.String())
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(mallory, "R20M")), 1, 415, 0, 0, 0)
	require.Equal(t, rootOf(honest, "R20"), tf.roundRecord(t, "network", voteDate, 1).ApprovedRoot)
}

// "Settings work the same way": a threshold lowered by governance between
// tallies applies at the next tally of a date already voting (D-120).
func TestTallyThresholdChangeAppliesAtNextTally(t *testing.T) {
	tf := newTallyFixture(t)
	honest := tf.voterWith(t, 70_000, 9_000)
	tf.weigh(sample.AccAddress(), 40_415, 1_000)
	tf.cast(t, honest, "R20")
	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.False(t, rec.Approved, "63.4% is short of 0.667")
	require.Equal(t, "0.667000000000000000", rec.VoterGroups.License.Threshold.String())

	tf.groups(t, func(g *types.VoterGroups) { g.License.Threshold = math.LegacyMustNewDecFromStr("0.6") })
	tf.blockAt(t, "2026-11-18T01:00:02Z")
	rec = tf.record(t, "network", voteDate, 1)
	require.True(t, rec.Approved)
	require.Equal(t, "0.600000000000000000", rec.VoterGroups.License.Threshold.String())
	require.Equal(t, rec.VoterGroups, tf.record(t, "network", voteDate, 1).VoterGroups)
	require.Equal(t, tf.roundRecord(t, "network", voteDate, 1).ApprovedHeight, rec.Height, "the approving tally is the round's record")
}

// "A late vote fails": Xavi's vote in the last block before the
// earliest approval counts; at the start of the next block the tally
// approves, and Yara's vote in that block fails as already approved, using
// none of her allowance. In the variant the tally falls short and Yara's
// vote counts at the next one.
func TestScenarioLateVote(t *testing.T) {
	t.Run("approved", func(t *testing.T) {
		tf := newTallyFixture(t)
		xavi, yara := tf.voterWith(t, 700, 700), tf.voterWith(t, 300, 300)
		tf.blockAt(t, "2026-11-17T23:59:57Z")
		tf.cast(t, xavi, "R14")
		tf.blockAt(t, firstTally)
		require.Equal(t, types.StatusApproved, distributionOf(t, tf.Fixture, "network", voteDate).Status)

		late := yara.vote("R14")
		require.ErrorIs(t, tf.Keeper.AdmitFeeExempt(tf.Ctx, late), types.ErrDistributionApproved)
		_, err := tf.ms.Vote(tf.Ctx, late)
		require.ErrorIs(t, err, types.ErrDistributionApproved)
		_, err = queryServer(tf.Fixture).VoteAllowance(tf.Ctx, &types.QueryVoteAllowanceRequest{
			DistributionType: "network", Date: voteDate, Agent: yara.agent})
		require.ErrorIs(t, err, types.ErrDistributionNotVoting, "an APPROVED date gives no allowance")
		require.Zero(t, voteCountOf(t, tf.Fixture, voteDate, 1, yara.agent), "the refused vote used nothing")
		requireRoot(t, tf.approvedRootTally(t, "network", voteDate, 1), 1, 700, 700, 0, 0)
	})
	t.Run("the tally falls short", func(t *testing.T) {
		tf := newTallyFixture(t)
		xavi, yara := tf.voterWith(t, 600, 600), tf.voterWith(t, 400, 400)
		tf.blockAt(t, "2026-11-17T23:59:57Z")
		tf.cast(t, xavi, "R14")
		tf.blockAt(t, firstTally)
		require.False(t, tf.record(t, "network", voteDate, 1).Approved)
		tf.cast(t, yara, "R14")
		tf.blockAt(t, "2026-11-18T01:00:02Z")
		requireRoot(t, tf.approvedRootTally(t, "network", voteDate, 1), 2, 1000, 1000, 0, 0)
	})
}

// "Stakeholders vote their own stake": V7 has 1,000,000 bonded, 500,000
// its own, 200,000 from Dee, who votes, and 300,000 from Hal, who does
// not; all bonded stake is 10,000,000. V7 votes X and Dee votes Y: X has
// 800,000 and Y 200,000 in the stakeholder group, and X has V7's whole
// 1,000,000 in the validator group (D-122, D-123). Both votes count even
// after their agents are revoked or their nodes deactivated (D-221).
func TestScenarioStakeholders(t *testing.T) {
	setup := func(t *testing.T) (*tallyFixture, voter, voter) {
		tf := newTallyFixture(t)
		tf.groups(t, func(g *types.VoterGroups) {
			g.Stakeholder = &types.VoterGroup{Enabled: true, Threshold: keepertest.TestThreshold}
		})
		v7, dee := tf.newVoter(t), tf.newVoter(t)
		v7acc := sdk.MustAccAddressFromBech32(v7.operator)
		tf.Staking.SetValidator(v7acc, math.NewInt(1_000_000), math.LegacyNewDec(1_000_000), 1_000_000, true)
		tf.Staking.Delegate(v7acc, v7acc, math.LegacyNewDec(500_000))
		tf.Staking.Delegate(sdk.MustAccAddressFromBech32(dee.operator), v7acc, math.LegacyNewDec(200_000))
		tf.Staking.Delegate(sdk.MustAccAddressFromBech32(sample.AccAddress()), v7acc, math.LegacyNewDec(300_000))
		big := sdk.MustAccAddressFromBech32(sample.AccAddress())
		tf.Staking.SetValidator(big, math.NewInt(9_000_000), math.LegacyNewDec(9_000_000), 9_000_000, true)
		tf.Staking.Delegate(big, big, math.LegacyNewDec(9_000_000))
		tf.License.Set(sample.AccAddress(), 1)
		tf.cast(t, v7, "X")
		tf.cast(t, dee, "Y")
		return tf, v7, dee
	}
	t.Run("both count", func(t *testing.T) {
		tf, v7, dee := setup(t)
		tf.blockAt(t, firstTally)
		rec := tf.record(t, "network", voteDate, 1)
		require.Equal(t, "10000000", rec.EligibleStake.String())
		requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(v7, "X")), 1, 0, 1_000_000, 0, 800_000)
		requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(dee, "Y")), 1, 0, 0, 0, 200_000)
	})
	t.Run("agents revoked or deactivated", func(t *testing.T) {
		tf, v7, dee := setup(t)
		tf.Network.Deactivate(sdk.MustAccAddressFromBech32(dee.agent))
		_, err := tf.ms.RevokeVotingAgent(tf.Ctx, &types.MsgRevokeVotingAgent{Operator: v7.operator, Agent: v7.agent})
		require.NoError(t, err)
		tf.blockAt(t, firstTally)
		rec := tf.record(t, "network", voteDate, 1)
		require.Equal(t, uint64(2), rec.VotesCounted)
		requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(v7, "X")), 1, 0, 1_000_000, 0, 800_000)
		requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(dee, "Y")), 1, 0, 0, 0, 200_000)
	})
}

// Each delegation's tokens are truncated on their own (P-4): a validator
// slashed to 970 tokens for 1,000 shares, with delegations of 333, 333 and
// its own 334, all voting one root, counts 323 + 323 + 323 = 969, where
// governance, which truncates the sum, counts 970.
func TestTallyStakeTruncatedPerDelegation(t *testing.T) {
	tf := newTallyFixture(t)
	tf.groups(t, func(g *types.VoterGroups) {
		g.Stakeholder = &types.VoterGroup{Enabled: true, Threshold: keepertest.TestThreshold}
	})
	val, a, b := tf.newVoter(t), tf.newVoter(t), tf.newVoter(t)
	valAcc := sdk.MustAccAddressFromBech32(val.operator)
	tf.Staking.SetValidator(valAcc, math.NewInt(970), math.LegacyNewDec(1000), 1, true)
	tf.Staking.Delegate(valAcc, valAcc, math.LegacyNewDec(334))
	tf.Staking.Delegate(sdk.MustAccAddressFromBech32(a.operator), valAcc, math.LegacyNewDec(333))
	tf.Staking.Delegate(sdk.MustAccAddressFromBech32(b.operator), valAcc, math.LegacyNewDec(333))
	for _, v := range []voter{val, a, b} {
		tf.cast(t, v, "R")
	}
	tf.blockAt(t, firstTally)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(val, "R")), 3, 0, 1, 0, 969)
}

// A vote keeps counting at a tally whatever happens to the agent that cast
// it (D-221): its agent revoked, its node deactivated or moved to another
// operator, or revoked and authorized again in a later block. The vote is
// counted with the operator's weight at the tally, and the root approved as
// it would be had nothing changed. The same root again is then a duplicate.
func TestTallyVoteKeepsCountingWhenItsAgentChanges(t *testing.T) {
	setup := func(t *testing.T) (*tallyFixture, voter) {
		tf := newTallyFixture(t)
		big := tf.voterWith(t, 400, 400)
		for _, v := range []voter{big, tf.voterWith(t, 300, 300), tf.voterWith(t, 300, 300)} {
			tf.cast(t, v, "R")
		}
		return tf, big
	}
	full := func(t *testing.T, tf *tallyFixture, big voter) {
		t.Helper()
		tf.blockAt(t, firstTally)
		rec := tf.record(t, "network", voteDate, 1)
		require.True(t, rec.Approved)
		require.Equal(t, uint64(3), rec.VotesCounted)
		requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(big, "R")), 3, 1000, 1000, 0, 0)
	}
	cases := map[string]func(t *testing.T, tf *tallyFixture, big voter){
		"unchanged": func(*testing.T, *tallyFixture, voter) {},
		"agent revoked": func(t *testing.T, tf *tallyFixture, big voter) {
			_, err := tf.ms.RevokeVotingAgent(tf.Ctx, &types.MsgRevokeVotingAgent{Operator: big.operator, Agent: big.agent})
			require.NoError(t, err)
		},
		"node deactivated": func(_ *testing.T, tf *tallyFixture, big voter) {
			tf.Network.Deactivate(sdk.MustAccAddressFromBech32(big.agent))
		},
		"node moved to another operator": func(_ *testing.T, tf *tallyFixture, big voter) {
			tf.Network.Activate(sdk.MustAccAddressFromBech32(big.agent), sdk.MustAccAddressFromBech32(sample.AccAddress()))
		},
		"revoked and authorized again in a later block": func(t *testing.T, tf *tallyFixture, big voter) {
			ctx := tf.blockAt(t, "2026-11-15T00:30:00Z")
			_, err := tf.ms.RevokeVotingAgent(ctx, &types.MsgRevokeVotingAgent{Operator: big.operator, Agent: big.agent})
			require.NoError(t, err)
			_, err = tf.ms.AuthorizeVotingAgent(ctx, &types.MsgAuthorizeVotingAgent{Operator: big.operator, Agent: big.agent})
			require.NoError(t, err)
			_, err = tf.ms.Vote(ctx, big.vote("R"))
			require.ErrorIs(t, err, types.ErrDuplicateVote, "the standing vote counts")
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			tf, big := setup(t)
			change(t, tf, big)
			full(t, tf, big)
			_, err := tf.Keeper.Votes.Get(tf.Ctx, collections.Join4("network", day(t, voteDate), uint32(1), big.operator))
			require.NoError(t, err, "the vote record is kept")
		})
	}
}

// A vote for the root the operator already holds in the round is always a
// duplicate (D-221), from any of the operator's agents, refused at
// admission with no allowance used, even after the agent that sent the
// standing vote was revoked or its node deactivated.
func TestDuplicateVoteAlwaysFails(t *testing.T) {
	used := func(t *testing.T, tf *tallyFixture, v voter) uint32 {
		t.Helper()
		return voteCountOf(t, tf.Fixture, voteDate, distributionOf(t, tf.Fixture, "network", voteDate).Round, v.agent)
	}
	t.Run("valid standing vote: duplicate from any agent", func(t *testing.T) {
		tf := newTallyFixture(t)
		n1 := tf.newVoter(t)
		n2 := tf.secondAgent(t, n1)
		tf.cast(t, n1, "A") // paid: counted once
		for _, v := range []voter{n1, n2} {
			before := used(t, tf, v)
			m := v.vote("A")
			require.ErrorIs(t, tf.Keeper.AdmitFeeExempt(tf.Ctx, m), types.ErrDuplicateVote)
			_, err := tf.ms.Vote(tf.Ctx, m)
			require.ErrorIs(t, err, types.ErrDuplicateVote)
			require.Equal(t, before, used(t, tf, v), "a duplicate uses no allowance")
		}
	})
	for name, invalidate := range map[string]func(t *testing.T, tf *tallyFixture, n1 voter){
		"agent revoked": func(t *testing.T, tf *tallyFixture, n1 voter) {
			_, err := tf.ms.RevokeVotingAgent(tf.Ctx, &types.MsgRevokeVotingAgent{Operator: n1.operator, Agent: n1.agent})
			require.NoError(t, err)
		},
		"node deactivated": func(_ *testing.T, tf *tallyFixture, n1 voter) {
			tf.Network.Deactivate(sdk.MustAccAddressFromBech32(n1.agent))
		},
	} {
		t.Run(name+": another agent's vote for the same root is a duplicate", func(t *testing.T) {
			tf := newTallyFixture(t)
			n1 := tf.newVoter(t)
			n2 := tf.secondAgent(t, n1)
			tf.cast(t, n1, "A")
			invalidate(t, tf, n1)
			m := n2.vote("A")
			require.ErrorIs(t, tf.Keeper.AdmitFeeExempt(tf.Ctx, m), types.ErrDuplicateVote)
			_, err := tf.ms.Vote(tf.Ctx, m)
			require.ErrorIs(t, err, types.ErrDuplicateVote)
			require.Zero(t, used(t, tf, n2), "a duplicate uses no allowance")
			got, err := tf.Keeper.Votes.Get(tf.Ctx, collections.Join4("network", day(t, voteDate), uint32(1), n1.operator))
			require.NoError(t, err)
			require.Equal(t, n1.agent, got.Agent, "the standing vote stays")
		})
	}
}

// "A backlog clears at the catch-up pace": trusted operator V3 is away, so
// network 2026-11-14 is tallied hourly and never approved, and later dates
// wait behind it. When V3 votes on every date, 11-14 is approved at the
// next tally, and each later date 12 hours after the one before (D-13),
// until the calendar term is later: 11-19's is 11-23 00:00, back on
// schedule. Finalizations follow in date order, each 72 hours after its
// approval (finalization.challenge_period) and at least 12 hours after the
// one before (finalization.min_interval), as the Scenarios document states:
// here the approvals are at least 12 hours apart, so each date finalizes in
// the first block at or after its challenge period's end. Blocks run every
// hour at :00:02.
func TestScenarioBacklogClearsAtCatchupPace(t *testing.T) {
	tf := newTallyFixture(t)
	vs := make([]voter, 5)
	members := make([]string, 5)
	for i := range vs {
		vs[i] = tf.voterWith(t, 200, 200)
		members[i] = vs[i].operator
	}
	tf.scenarioGroups(t, members...)
	dates := []string{"2026-11-14", "2026-11-15", "2026-11-16", "2026-11-17", "2026-11-18", "2026-11-19"}
	voted := map[string]map[int]bool{}
	voteOpen := func(t *testing.T, who []int) {
		for _, date := range dates {
			d, err := tf.Keeper.Distributions.Get(tf.Ctx, collections.Join("network", day(t, date)))
			if err != nil || d.Status != types.StatusVoting {
				continue
			}
			if voted[date] == nil {
				voted[date] = map[int]bool{}
			}
			for _, i := range who {
				if voted[date][i] {
					continue
				}
				v := vs[i]
				tf.castMsg(t, votetest.Seal(votetest.New(v.agent, "network", date, 1, 1, snapshotOf(t, tf.Fixture, date).Height, "R",
					votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3))
				voted[date][i] = true
			}
		}
	}
	others := []int{0, 1, 3, 4}
	voteOpen(t, others)

	approvedAt, finalizedAt := map[string]time.Time{}, map[string]time.Time{}
	var finalizedOrder []string
	now := at(t, "2026-11-15T01:00:02Z")
	end := at(t, "2026-11-26T00:00:02Z")
	for ; !now.After(end); now = now.Add(time.Hour) {
		ctx := tf.blockAtTime(t, now)
		for _, e := range eventsOf(ctx, types.EventTypeDistributionFinalized) {
			date := attr(t, e, types.AttributeKeyDate)
			finalizedAt[date] = now
			finalizedOrder = append(finalizedOrder, date)
		}
		if now.Equal(at(t, "2026-11-20T10:00:02Z")) {
			voteOpen(t, []int{0, 1, 2, 3, 4})
		} else if now.Before(at(t, "2026-11-20T10:00:02Z")) {
			voteOpen(t, others)
		}
		for _, date := range dates {
			if _, seen := approvedAt[date]; seen {
				continue
			}
			d, err := tf.Keeper.Distributions.Get(tf.Ctx, collections.Join("network", day(t, date)))
			if err == nil && d.Status == types.StatusApproved {
				approvedAt[date] = *tf.roundRecord(t, "network", date, 1).ApprovedTime
			}
		}
	}
	require.Equal(t, map[string]time.Time{
		"2026-11-14": at(t, "2026-11-20T11:00:02Z"),
		"2026-11-15": at(t, "2026-11-20T23:00:02Z"),
		"2026-11-16": at(t, "2026-11-21T11:00:02Z"),
		"2026-11-17": at(t, "2026-11-21T23:00:02Z"),
		"2026-11-18": at(t, "2026-11-22T11:00:02Z"),
		"2026-11-19": at(t, "2026-11-23T00:00:02Z"),
	}, approvedAt)
	// Finalizations at 72 hours after each approval, in date order, at
	// least 12 hours apart.
	require.Equal(t, map[string]time.Time{
		"2026-11-14": at(t, "2026-11-23T11:00:02Z"),
		"2026-11-15": at(t, "2026-11-23T23:00:02Z"),
		"2026-11-16": at(t, "2026-11-24T11:00:02Z"),
		"2026-11-17": at(t, "2026-11-24T23:00:02Z"),
		"2026-11-18": at(t, "2026-11-25T11:00:02Z"),
		"2026-11-19": at(t, "2026-11-26T00:00:02Z"),
	}, finalizedAt)
	require.Equal(t, dates, finalizedOrder)
	for i, date := range dates {
		require.Equal(t, approvedAt[date].Add(72*time.Hour), finalizedAt[date], date)
		requireTime(t, finalizedAt[date], distributionOf(t, tf.Fixture, "network", date).FinalizedTime, date)
		if i > 0 {
			require.GreaterOrEqual(t, finalizedAt[date].Sub(finalizedAt[dates[i-1]]), 12*time.Hour, date)
		}
	}
	require.Equal(t, day(t, "2026-11-19"), lastFinalizedDay(t, tf.Fixture, "network"))
	require.Equal(t, types.StatusVoting, statusOf(t, tf.Fixture, "network", "2026-11-20"))
	// The first date was tallied hourly while short; later dates were not
	// tallied before the one before them was approved.
	require.True(t, tf.record(t, "network", "2026-11-14", 1).Approved)
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
}

// A tally rewrites the current round's root tallies, so a root no voter
// still supports disappears, and leaves an earlier round's root tallies
// and record alone (Q-16).
func TestTallyRewritesCurrentRoundOnly(t *testing.T) {
	tf := newTallyFixture(t)
	a, b := tf.voterWith(t, 500, 500), tf.voterWith(t, 500, 500)
	tf.cast(t, a, "A")
	tf.cast(t, b, "B")
	tf.blockAt(t, firstTally)
	require.Equal(t, uint64(2), tf.record(t, "network", voteDate, 1).Roots)

	tf.cast(t, b, "A")
	tf.groups(t, func(g *types.VoterGroups) { g.License.Threshold = math.LegacyOneDec() })
	tf.Staking.SetValidator(sdk.MustAccAddressFromBech32(sample.AccAddress()), math.NewInt(9000), math.LegacyNewDec(9000), 9000, true)
	tf.blockAt(t, "2026-11-18T01:00:02Z")
	rec := tf.record(t, "network", voteDate, 1)
	require.False(t, rec.Approved)
	require.Equal(t, uint64(1), rec.Roots)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(a, "A")), 2, 1000, 1000, 0, 0)
	_, err := tf.Keeper.RootTallies.Get(tf.Ctx, collections.Join4("network", day(t, voteDate), uint32(1), rootOf(b, "B")))
	require.ErrorIs(t, err, collections.ErrNotFound)

	// A later round, as a reset would leave it, opened with its own round
	// record: round 1's records stay.
	d := distributionOf(t, tf.Fixture, "network", voteDate)
	d.Round = 2
	setDistribution(t, tf.Fixture, d)
	require.NoError(t, tf.Keeper.DistributionRounds.Set(tf.Ctx, collections.Join3("network", d.Day, uint32(2)), types.DistributionRound{
		DistributionType: "network", Day: d.Day, Round: 2, OpenedHeight: tf.height, OpenedTime: at(t, "2026-11-15T00:00:02Z"),
	}))
	round2 := func(v voter) *types.MsgVote {
		return votetest.Seal(votetest.New(v.agent, "network", voteDate, 2, 1, voteSnapshot, "C",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3)
	}
	tf.castMsg(t, round2(a))
	tf.blockAt(t, "2026-11-18T02:00:02Z")
	requireRoot(t, tf.rootTally(t, "network", voteDate, 2, round2(a).Root), 1, 500, 500, 0, 0)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(a, "A")), 2, 1000, 1000, 0, 0)
	require.Equal(t, at(t, "2026-11-18T01:00:02Z"), tf.record(t, "network", voteDate, 1).Time)
	require.Equal(t, uint64(1), tf.record(t, "network", voteDate, 2).VotesCounted)

	q := queryServer(tf.Fixture)
	res, err := q.RootTallies(tf.Ctx, &types.QueryRootTalliesRequest{DistributionType: "network", Date: voteDate, Round: 2})
	require.NoError(t, err)
	require.Equal(t, uint32(2), res.Round)
	require.Len(t, res.RootTallies, 1)
	require.Equal(t, round2(a).Root, res.RootTallies[0].Root, "round 2's root tally, not round 1's")
	require.Equal(t, "network", res.DistributionType)
	require.Equal(t, voteDate, res.Date)
	_, err = q.RootTallies(tf.Ctx, &types.QueryRootTalliesRequest{DistributionType: "network", Date: voteDate})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "round 0")
	_, err = q.RootTallies(tf.Ctx, &types.QueryRootTalliesRequest{DistributionType: "network", Date: voteDate, Round: 3})
	require.Equal(t, codes.NotFound, status.Code(err), "a round not yet opened")
	res, err = q.RootTallies(tf.Ctx, &types.QueryRootTalliesRequest{DistributionType: "network", Date: voteDate, Round: 1})
	require.NoError(t, err)
	require.Len(t, res.RootTallies, 1)
	require.Equal(t, rootOf(a, "A"), res.RootTallies[0].Root, "round 1's root tally, not round 2's")
	require.Equal(t, uint32(1), res.Round)

	// The candidate roots of each round are that round's alone: A and B in
	// round 1, C in round 2.
	candidates := func(round uint32) [][]byte {
		res, err := q.CandidateRoots(tf.Ctx, &types.QueryCandidateRootsRequest{DistributionType: "network", Date: voteDate, Round: round})
		require.NoError(t, err)
		require.Equal(t, round, res.Round)
		var roots [][]byte
		for _, r := range res.CandidateRoots {
			roots = append(roots, r.Root)
		}
		return roots
	}
	require.Equal(t, [][]byte{round2(a).Root}, candidates(2), "round 2's candidate roots")
	require.ElementsMatch(t, [][]byte{rootOf(a, "A"), rootOf(b, "B")}, candidates(1), "round 1's candidate roots")
}

// P-19: the types tallied in one block share one read of each voter's
// weights and the eligible totals, and each type's figures are those of
// tallying it alone.
func TestTallySharedPassMatchesTallyingAlone(t *testing.T) {
	tf := newTallyFixture(t)
	tf.groups(t, func(g *types.VoterGroups) {
		g.Stakeholder = &types.VoterGroup{Enabled: true, Threshold: keepertest.TestThreshold}
	})
	var vs []voter
	for i := int64(1); i <= 4; i++ {
		v := tf.voterWith(t, uint64(100*i), 1000*i)
		acc := sdk.MustAccAddressFromBech32(v.operator)
		tf.Staking.Delegate(acc, acc, math.LegacyNewDec(1000*i))
		vs = append(vs, v)
	}
	stakingVote := func(v voter, label string) *types.MsgVote {
		return votetest.Seal(votetest.New(v.agent, "staking", voteDate, 1, 1, voteSnapshot, label,
			votetest.Total("staking.standard", 100), votetest.Total("staking.extended", 100)), voteChain, 3)
	}
	for i, v := range vs {
		tf.cast(t, v, []string{"A", "A", "B", "A"}[i])
		tf.castMsg(t, stakingVote(v, []string{"S", "T", "T", "T"}[i]))
	}
	_, err := tf.ms.RevokeVotingAgent(tf.Ctx, &types.MsgRevokeVotingAgent{Operator: vs[3].operator, Agent: vs[3].agent})
	require.NoError(t, err)

	type outcome struct {
		records map[string]types.Tally
		counted map[string]uint64
		tallies map[string][]types.RootTally
		reads   int
	}
	run := func(t *testing.T, pause string) outcome {
		ctx, _ := tf.Ctx.CacheContext()
		if pause != "" {
			s, err := tf.Keeper.DistributionTypes.Get(ctx, pause)
			require.NoError(t, err)
			s.Pause = &types.DistributionTypePause{FromDay: day(t, voteDate), UpdatedHeight: 1, UpdatedTime: at(t, "2026-11-15T00:00:00Z"), UpdatedBy: sample.AccAddress()}
			require.NoError(t, tf.Keeper.DistributionTypes.Set(ctx, pause, s))
		}
		lr, sr := tf.License.Reads+tf.License.Walks, tf.Staking.Reads
		ctx = ctx.WithBlockHeight(tf.height + 1).WithBlockTime(at(t, firstTally)).WithEventManager(checkedEvents(t))
		require.NoError(t, tf.Keeper.BeginBlock(ctx))
		o := outcome{records: map[string]types.Tally{}, counted: map[string]uint64{}, tallies: map[string][]types.RootTally{},
			reads: tf.License.Reads + tf.License.Walks - lr + tf.Staking.Reads - sr}
		for _, typ := range []string{"network", "staking"} {
			if r, err := tf.Keeper.Tallies.Get(ctx, collections.Join3(typ, day(t, voteDate), uint32(1))); err == nil {
				o.records[typ] = r
				o.counted[typ] = viewTally(t, tf.Keeper, ctx, r).VotesCounted
			}
			require.NoError(t, tf.Keeper.RootTallies.Walk(ctx, collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, []byte](typ, day(t, voteDate), 1),
				func(_ collections.Quad[string, uint32, uint32, []byte], rt types.RootTally) (bool, error) {
					o.tallies[typ] = append(o.tallies[typ], rt)
					return false, nil
				}))
		}
		return o
	}
	both, networkOnly, stakingOnly := run(t, ""), run(t, "staking"), run(t, "network")
	require.Len(t, both.records, 2)
	require.Equal(t, networkOnly.records["network"], both.records["network"])
	require.Equal(t, networkOnly.tallies["network"], both.tallies["network"])
	require.Equal(t, stakingOnly.records["staking"], both.records["staking"])
	require.Equal(t, stakingOnly.tallies["staking"], both.tallies["staking"])
	require.Equal(t, uint64(4), both.counted["staking"], "the revoked agent's vote counts")
	require.Equal(t, networkOnly.reads, both.reads, "the second type reads nothing more")
	// Four voters, each read once: license count (one weighted type), power
	// and delegations; and once per block: the walk of the license counts,
	// total power, bonded tokens and the bonded validators.
	require.Equal(t, 4*3+4, both.reads)
}

// Export after an approval, with root tallies, tally records and the round
// records, imports and exports identically, and validates.
func TestGenesisRoundTripWithTallies(t *testing.T) {
	tf := newTallyFixture(t)
	a, b := tf.voterWith(t, 700, 700), tf.voterWith(t, 300, 300)
	tf.cast(t, a, "R")
	tf.cast(t, b, "S")
	tf.blockAt(t, firstTally)
	require.Equal(t, types.StatusApproved, distributionOf(t, tf.Fixture, "network", voteDate).Status)
	exported, err := tf.Keeper.ExportGenesis(tf.Ctx)
	require.NoError(t, err)
	require.Len(t, exported.RootTallies, 2)
	require.Len(t, exported.Tallies, 2, "network approved, staking tallied")
	require.Len(t, exported.DistributionRounds, 8, "one for each date opened, the approved one included")
	require.NoError(t, exported.Validate())

	f := importInto(t, tf.votingFixture, exported)
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	res, err := queryServer(f).DistributionRounds(f.Ctx, &types.QueryDistributionRoundsRequest{DistributionType: "network", Date: voteDate})
	require.NoError(t, err)
	require.Len(t, res.DistributionRounds, 1)
	require.Equal(t, rootOf(a, "R"), res.DistributionRounds[0].ApprovedRoot)
}

// The invariants check tally state's keys.
func TestTallyInvariants(t *testing.T) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	tf.blockAt(t, firstTally)
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
	for name, breakIt := range map[string]func(ctx sdk.Context){
		"root tally under another key": func(ctx sdk.Context) {
			rt := tf.rootTally(t, "network", voteDate, 1, rootOf(a, "R"))
			require.NoError(t, tf.Keeper.RootTallies.Set(ctx, collections.Join4("staking", rt.Day, rt.Round, rt.Root), rt))
		},
		"tally record under another key": func(ctx sdk.Context) {
			r := tf.record(t, "network", voteDate, 1)
			require.NoError(t, tf.Keeper.Tallies.Set(ctx, collections.Join3("network", r.Day, uint32(7)), r.Tally))
		},
		"round record under another key": func(ctx sdk.Context) {
			r := tf.roundRecord(t, "network", voteDate, 1)
			require.NoError(t, tf.Keeper.DistributionRounds.Set(ctx, collections.Join3("network", r.Day+1, r.Round), r))
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, _ := tf.Ctx.CacheContext()
			breakIt(ctx)
			require.ErrorContains(t, tf.Keeper.CheckInvariants(ctx), "stored under")
		})
	}
}

// voteCountOf is how many votes an agent's counter holds for a round of a
// network date, 0 with no counter.
func voteCountOf(t *testing.T, f *keepertest.Fixture, date string, round uint32, agent string) uint32 {
	t.Helper()
	c, err := f.Keeper.VoteCounters.Get(f.Ctx, collections.Join4("network", day(t, date), round, agent))
	if errors.Is(err, collections.ErrNotFound) {
		return 0
	}
	require.NoError(t, err)
	return c.Used
}
