package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// TestDistroVoteSummaryCheck shows that the app gives the distro keeper its
// own summary check (DistroSummaryCheck): votes delivered through the built
// app on a staking distribution whose standard half, or extended half, is
// one base unit over half of the staking allocation fail with
// ErrSummaryCheckFailed naming the app's reason, and the vote with each half
// exactly at the limit is accepted. Every vote's total is exactly the
// staking allocation, so the allocation check passes and only the summary
// check can refuse them.
func TestDistroVoteSummaryCheck(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newVotingAppFixture(t)
	require.Equal(t, distrotypes.StatusVoting, f.distribution(t, "staking", voteDate).Status)
	allocation, err := DistroTypeAllocationForDay("staking", dayOf(t, voteDate))
	require.NoError(t, err)
	// 2026-01-05 is in the first cycle: the staking allocation and its half,
	// written out.
	require.Equal(t, "1437371663240000000000", allocation.String())
	half := amount("718685831620000000000")
	require.Equal(t, half, DistroStakingHalf(allocation))
	one := math.OneInt()

	v := f.newVoter(t, keyTypes[0], 1)
	stakingVote := func(label string, delegator, extended math.Int) *distrotypes.MsgVote {
		m := votetest.New(v.agent.addr.String(), "staking", voteDate, 1, 1, f.snapshotHeight(t, voteDate), label,
			distrotypes.RewardTypeAmount{RewardType: "staking.delegator", Amount: delegator},
			distrotypes.RewardTypeAmount{RewardType: "staking.extended.delegator", Amount: extended})
		require.Equal(t, allocation, m.Summary.RewardTotal, label)
		return votetest.Seal(f.inAppDenom(m), testChainID, 3)
	}

	for _, c := range []struct {
		name                string
		delegator, extended math.Int
		reason              string
	}{
		{"standard half over", half.Add(one), half.Sub(one), DistroReasonStakingStandardOverHalf},
		{"extended half over", half.Sub(one), half.Add(one), DistroReasonStakingExtendedOverHalf},
	} {
		res := f.zeroFee(t, v.agent, stakingVote(c.name, c.delegator, c.extended))
		requireCode(t, distrotypes.ErrSummaryCheckFailed, res.Code, res.Codespace, c.name+": "+res.Log)
		require.Contains(t, res.Log, c.reason, c.name)
	}

	res := f.zeroFee(t, v.agent, stakingVote("both at the limit", half, half))
	require.Zero(t, res.Code, res.Log)
}
