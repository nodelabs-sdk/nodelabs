package keeper_test

import (
	"fmt"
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

// inflationChain is the chain of "A license inflation attack, and
// recovery": Network and Staking from Nov 23; five honest operators, each
// with 200 license units and 1,820,000 validator power, all trusted
// members; one more holder with 200 units and 900,000 power who does not
// vote. The eligible totals are 1,200 license units, 10,000,000 power and 5
// trusted members; licenses at 0.667, validators at 2/3 and trusted at 1.
// Mallory is an operator with a voting agent and no weight yet. The License
// Module's issuing and revoking are simulated by setting Mallory's weight
// in the fake license keeper, which the tally reads.
type inflationChain struct {
	*liveChain
	mallory voter
	// honest gives the honest voters' vote on a date; mallory Mallory's, or
	// nil for none.
	honest, mallory_ func(d types.Distribution, height int64) func(agent string) *types.MsgVote
	voted            map[string]bool
	approved         map[string]time.Time
}

func newInflationChain(t *testing.T, groups func(p *types.Params)) *inflationChain {
	t.Helper()
	lc := newLiveChainWith(t, "2026-11-23", 5, lifecycleTypes(t, "2026-11-23"))
	lc.noVotes = true
	ic := &inflationChain{liveChain: lc, voted: map[string]bool{}, approved: map[string]time.Time{}}
	members := make([]string, len(lc.voters))
	for i, v := range lc.voters {
		lc.License.Set(v.operator, 200)
		lc.Staking.SetValidator(sdk.MustAccAddressFromBech32(v.operator), math.NewInt(1_820_000), math.LegacyNewDec(1_820_000), 1_820_000, true)
		members[i] = v.operator
	}
	other := sample.AccAddress()
	lc.License.Set(other, 200)
	lc.Staking.SetValidator(sdk.MustAccAddressFromBech32(other), math.NewInt(900_000), math.LegacyNewDec(900_000), 900_000, true)
	setTrusted(t, lc.Fixture, members...)
	p, err := lc.Keeper.Params.Get(lc.Ctx)
	require.NoError(t, err)
	p.Voting.Groups.License = types.VoterGroup{Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.667")}
	p.Voting.Groups.Validator = types.VoterGroup{Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.666666666666666666")}
	p.Voting.Groups.Trusted = types.VoterGroup{Enabled: true, Threshold: math.LegacyOneDec()}
	if groups != nil {
		groups(&p)
	}
	_, err = lc.ms.UpdateParams(lc.Ctx, &types.MsgUpdateParams{Authority: lc.Authority, Params: p})
	require.NoError(t, err)

	ic.mallory = voter{operator: sample.AccAddress(), agent: sample.AccAddress()}
	lc.Network.Activate(sdk.MustAccAddressFromBech32(ic.mallory.agent), sdk.MustAccAddressFromBech32(ic.mallory.operator))
	_, err = lc.ms.AuthorizeVotingAgent(lc.Ctx.WithBlockHeight(1).WithBlockTime(at(t, "2026-11-23T00:00:00Z")),
		&types.MsgAuthorizeVotingAgent{Operator: ic.mallory.operator, Agent: ic.mallory.agent})
	require.NoError(t, err)

	ic.honest = func(d types.Distribution, height int64) func(string) *types.MsgVote {
		return labelled(d, height, "RH")
	}
	return ic
}

// labelled is a vote for d with a root named label.
func labelled(d types.Distribution, height int64, label string) func(string) *types.MsgVote {
	totals := []types.RewardTypeAmount{votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)}
	if d.DistributionType == "staking" {
		totals = []types.RewardTypeAmount{votetest.Total("staking.standard", 60), votetest.Total("staking.extended", 40)}
	}
	date := types.DateFromDay(d.Day)
	return func(agent string) *types.MsgVote {
		return votetest.Seal(votetest.New(agent, d.DistributionType, date, d.Round, 1, height,
			fmt.Sprintf("%s/%s/%s", label, d.DistributionType, date), totals...), voteChain, 3)
	}
}

// rootFor is the root of label's vote on typ's date in round 1, at the
// recorded snapshot height.
func rootFor(t testing.TB, ic *inflationChain, typ, date, label string) []byte {
	t.Helper()
	h := snapshotOf(t, ic.Fixture, date).Height
	return labelled(types.Distribution{DistributionType: typ, Day: day(t, date), Round: 1}, h, label)(ic.voters[0].agent).Root
}

// step runs a block at when; then every honest voter, and Mallory where
// she votes, votes once a round on every VOTING date of both types.
func (ic *inflationChain) step(t *testing.T, when time.Time) sdk.Context {
	t.Helper()
	ctx := ic.blockAt(t, when)
	for _, e := range eventsOf(ctx, types.EventTypeDistributionApproved) {
		ic.approved[attr(t, e, types.AttributeKeyDistributionType)+"/"+attr(t, e, types.AttributeKeyDay)] = when
	}
	for _, typ := range []string{"network", "staking"} {
		var due []types.Distribution
		require.NoError(t, ic.Keeper.Distributions.Walk(ctx, collections.NewPrefixedPairRange[string, uint32](typ),
			func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
				if d.Status == types.StatusVoting {
					due = append(due, d)
				}
				return false, nil
			}))
		for _, d := range due {
			s, err := ic.Keeper.Snapshots.Get(ctx, d.Day)
			require.NoError(t, err)
			cast := func(v voter, m func(string) *types.MsgVote) {
				key := fmt.Sprintf("%s/%d/%d/%s", typ, d.Day, d.Round, v.operator)
				if ic.voted[key] {
					return
				}
				_, err := ic.ms.Vote(ctx, m(v.agent))
				require.NoError(t, err, key)
				ic.voted[key] = true
			}
			for _, v := range ic.voters {
				cast(v, ic.honest(d, s.Height))
			}
			if ic.mallory_ != nil {
				if m := ic.mallory_(d, s.Height); m != nil {
					cast(ic.mallory, m)
				}
			}
		}
	}
	return ctx
}

func (ic *inflationChain) run(t *testing.T, from, to string) {
	t.Helper()
	for now := at(t, from); now.Before(at(t, to)); now = now.Add(time.Hour) {
		ic.step(t, now)
	}
}

// issue simulates the License Module issuing (or, with 0, revoking)
// Mallory's licenses at when, in a transaction.
func (ic *inflationChain) issue(t *testing.T, when string, units uint64) {
	t.Helper()
	ic.tx(t, when)
	ic.License.Set(ic.mallory.operator, units)
}

// "A license inflation attack, and recovery", as far as this module goes.
// At Nov 26 10:00 Mallory is issued 500,000 licenses and votes RM for
// Network Nov 26. Every tally after that reads 501,200 eligible license
// units: Network and Staking Nov 23's first tallies, at Nov 27 00:00:02,
// fail, though RH has 91% of the power and 5 of 5 trusted members. At Nov 27
// 09:00 the licenses are revoked; Nov 23 of each type is approved at its
// 09:00:02 tally, Nov 24 and 25 follow at their own times, and Network Nov
// 26 is approved with RH at its first tally, Nov 30 00:00:02. RM is never
// approved. Mallory's wallet is then held: Network Nov 26 is finalized,
// every other leaf is claimed, and the date stays FINALIZED, not CLOSED,
// while the hold stands.
func TestScenarioLicenseInflationAttack(t *testing.T) {
	ic := newInflationChain(t, nil)
	honest := sample.AccAddress()
	tr := newRewardTree(t, ic.Keeper.TypeDefinitions(), "network", "2026-11-26", []leafSpec{
		{recipient: honest, rewardType: "network.node.trust", amount: math.NewInt(700)},
		{recipient: ic.mallory.operator, rewardType: "network.node.lite", amount: math.NewInt(300)},
	})
	ic.honest = func(d types.Distribution, height int64) func(string) *types.MsgVote {
		if d.DistributionType == "network" && d.Day == day(t, "2026-11-26") {
			return func(agent string) *types.MsgVote { return tr.vote(agent, d.Round, height) }
		}
		return labelled(d, height, "RH")
	}
	ic.run(t, "2026-11-23T00:00:02Z", "2026-11-26T10:00:00Z")
	ic.issue(t, "2026-11-26T10:00:00Z", 500_000)
	ic.mallory_ = func(d types.Distribution, height int64) func(string) *types.MsgVote {
		if d.DistributionType == "network" && d.Day == day(t, "2026-11-26") {
			return labelled(d, height, "RM")
		}
		return nil
	}
	ic.run(t, "2026-11-26T10:00:02Z", "2026-11-27T01:00:00Z")
	for _, typ := range []string{"network", "staking"} {
		rec := tallyRecordOf(t, ic.liveChain, typ, "2026-11-23", 1)
		require.Equal(t, at(t, "2026-11-27T00:00:02Z"), rec.Time, typ)
		require.False(t, rec.Approved, "%s Nov 23's first tally fails", typ)
		require.Equal(t, math.NewInt(501_200), rec.EligibleLicenseWeight)
		require.Equal(t, math.NewInt(10_000_000), rec.EligibleValidatorPower)
		rt := rootTallyOf(t, ic.liveChain, typ, "2026-11-23", 1, rootFor(t, ic, typ, "2026-11-23", "RH"))
		require.Equal(t, math.NewInt(1000), rt.LicenseWeight, "0.2% of the license weight")
		require.Equal(t, math.NewInt(9_100_000), rt.ValidatorPower, "91% of the power")
		require.Equal(t, uint64(5), rt.TrustedVotes)
	}
	require.Empty(t, ic.approved)

	ic.run(t, "2026-11-27T01:00:02Z", "2026-11-27T09:00:00Z")
	require.Empty(t, ic.approved, "every hourly tally fails until the revoke")
	ic.issue(t, "2026-11-27T09:00:00Z", 0)
	ic.run(t, "2026-11-27T09:00:02Z", "2026-11-30T01:00:00Z")
	for _, typ := range []string{"network", "staking"} {
		require.Equal(t, at(t, "2026-11-27T09:00:02Z"), ic.approved[typ+"/2026-11-23"], "%s Nov 23 at its 09:00 tally", typ)
		require.Equal(t, math.NewInt(1_200), tallyRecordOf(t, ic.liveChain, typ, "2026-11-23", 1).EligibleLicenseWeight)
		require.Equal(t, at(t, "2026-11-28T00:00:02Z"), ic.approved[typ+"/2026-11-24"], typ)
		require.Equal(t, at(t, "2026-11-29T00:00:02Z"), ic.approved[typ+"/2026-11-25"], typ)
	}
	require.Equal(t, at(t, "2026-11-30T00:00:02Z"), ic.approved["network/2026-11-26"], "on schedule")
	r := roundOf(t, ic.Fixture, "network", "2026-11-26", 1)
	require.Equal(t, tr.vote(ic.voters[0].agent, 1, snapshotOf(t, ic.Fixture, "2026-11-26").Height).Root, r.ApprovedRoot, "RH is approved, RM never")
	ic.roundTrip(t)

	// Mallory's wallet is held: her leaf is not paid, and Nov 26 stays
	// FINALIZED after every other leaf is claimed.
	require.NoError(t, ic.hold(t, "2026-11-30T09:00:00Z", ic.warden(t), "licenses issued with a compromised key", ic.mallory.operator))
	ic.run(t, "2026-11-30T10:00:02Z", "2026-12-03T02:00:00Z")
	require.Equal(t, types.StatusFinalized, ic.dist(t, "2026-11-26").Status)
	_, err := ic.claim(t, "2026-12-03T03:00:00Z", tr.claim(honest, 1))
	require.ErrorIs(t, err, types.ErrWalletOnHold)
	_, err = ic.claim(t, "2026-12-03T03:01:00Z", tr.claim(honest, 0))
	require.NoError(t, err)
	d := ic.dist(t, "2026-11-26")
	require.Equal(t, types.StatusFinalized, d.Status, "kept open while the hold stands")
	require.Equal(t, uint64(1), d.LeavesClaimed)
	ic.roundTrip(t)
}

// The scenario's variants. With a per-holder cap of 200 (simulated by
// giving Mallory 200 units), the eligible total is 1,400, RH has 71.4%, and
// every date is approved at its first tally with no action. If the license
// group were the only enabled group, Mallory's RM, voted on every Network
// date from Nov 26 10:00, would be approved: Network Nov 23 at its first
// tally.
func TestScenarioLicenseInflationVariants(t *testing.T) {
	t.Run("per-holder cap", func(t *testing.T) {
		ic := newInflationChain(t, nil)
		ic.run(t, "2026-11-23T00:00:02Z", "2026-11-26T10:00:00Z")
		ic.issue(t, "2026-11-26T10:00:00Z", 200)
		ic.mallory_ = func(d types.Distribution, height int64) func(string) *types.MsgVote {
			if d.DistributionType == "network" && d.Day == day(t, "2026-11-26") {
				return labelled(d, height, "RM")
			}
			return nil
		}
		ic.run(t, "2026-11-26T10:00:02Z", "2026-11-30T01:00:00Z")
		require.Equal(t, math.NewInt(1_400), tallyRecordOf(t, ic.liveChain, "network", "2026-11-23", 1).EligibleLicenseWeight)
		for _, typ := range []string{"network", "staking"} {
			require.Equal(t, at(t, "2026-11-27T00:00:02Z"), ic.approved[typ+"/2026-11-23"], typ)
		}
		require.Equal(t, at(t, "2026-11-30T00:00:02Z"), ic.approved["network/2026-11-26"])
		require.Equal(t, rootFor(t, ic, "network", "2026-11-26", "RH"), roundOf(t, ic.Fixture, "network", "2026-11-26", 1).ApprovedRoot)
	})

	t.Run("license group alone", func(t *testing.T) {
		ic := newInflationChain(t, func(p *types.Params) {
			p.Voting.Groups.Validator = types.VoterGroup{}
			p.Voting.Groups.Trusted = types.VoterGroup{}
		})
		ic.run(t, "2026-11-23T00:00:02Z", "2026-11-26T10:00:00Z")
		ic.issue(t, "2026-11-26T10:00:00Z", 500_000)
		ic.mallory_ = func(d types.Distribution, height int64) func(string) *types.MsgVote {
			if d.DistributionType == "network" {
				return labelled(d, height, "RM")
			}
			return nil
		}
		ic.run(t, "2026-11-26T10:00:02Z", "2026-11-27T01:00:00Z")
		require.Equal(t, at(t, "2026-11-27T00:00:02Z"), ic.approved["network/2026-11-23"])
		require.Equal(t, rootFor(t, ic, "network", "2026-11-23", "RM"), roundOf(t, ic.Fixture, "network", "2026-11-23", 1).ApprovedRoot,
			"Mallory's root is approved")
		require.Empty(t, ic.approved["staking/2026-11-23"], "she did not vote on staking, and RH is short there")
	})
}

func tallyRecordOf(t testing.TB, lc *liveChain, typ, date string, round uint32) types.TallyRecord {
	t.Helper()
	r, err := lc.Keeper.TallyRecords.Get(lc.Ctx, collections.Join3(typ, day(t, date), round))
	require.NoError(t, err)
	return r
}

func rootTallyOf(t testing.TB, lc *liveChain, typ, date string, round uint32, root []byte) types.RootTally {
	t.Helper()
	r, err := lc.Keeper.RootTallies.Get(lc.Ctx, collections.Join4(typ, day(t, date), round, root))
	require.NoError(t, err)
	return r
}
