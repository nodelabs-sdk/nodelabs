package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// votedFixture has three voters: a and b voted (b twice), c's grant is
// revoked after it voted, and a's vote went through admission.
func votedFixture(t *testing.T) (*votingFixture, voter, voter, voter) {
	t.Helper()
	vf := newVotingFixture(t)
	a, b, c := vf.newVoter(t), vf.newVoter(t), vf.newVoter(t)
	first := a.vote("one")
	require.NoError(t, vf.Keeper.AdmitFeeExempt(vf.Ctx, first))
	for _, m := range []*types.MsgVote{first, b.vote("one"), b.vote("two"), c.vote("three")} {
		_, err := vf.ms.Vote(vf.Ctx, m)
		require.NoError(t, err)
	}
	_, err := vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: c.operator, Node: c.agent})
	require.NoError(t, err)
	require.NoError(t, vf.Keeper.CheckInvariants(vf.Ctx))
	return vf, a, b, c
}

// importInto imports gs into a fresh fixture with vf's limit rules.
func importInto(t *testing.T, vf *votingFixture, gs *types.GenesisState) *keepertest.Fixture {
	t.Helper()
	f := keepertest.NewFixture(t)
	f.Rules.BaseDecimals = vf.Rules.BaseDecimals
	f.Rules.Types = vf.Rules.Types
	f.SetTypes(vf.Types...)
	f.Ctx = f.Ctx.WithChainID(voteChain)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	return f
}

// Export then import gives identical state, with agents, votes, root
// summaries and counters present, and the indexes rebuilt.
func TestGenesisRoundTripWithVoting(t *testing.T) {
	vf, a, _, c := votedFixture(t)
	exported, err := vf.Keeper.ExportGenesis(vf.Ctx)
	require.NoError(t, err)
	require.Len(t, exported.VotingAgentGrants, 3)
	require.Len(t, exported.Votes, 3)
	require.Len(t, exported.RootSummaries, 3)
	require.Len(t, exported.VoteCounters, 1)
	require.Equal(t, uint64(4), exported.GrantSeq)
	require.NoError(t, exported.Validate())

	f := importInto(t, vf, exported)
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// The indexes work after import: a's grant is found, c's is not active,
	// and a new grant takes the next id.
	q := queryServer(f)
	got, err := q.VotingAgent(f.Ctx, &types.QueryVotingAgentRequest{Node: a.agent})
	require.NoError(t, err)
	require.Equal(t, a.grant, got.Grant.GrantId)
	_, err = q.VotingAgent(f.Ctx, &types.QueryVotingAgentRequest{Node: c.agent})
	require.ErrorIs(t, err, types.ErrGrantNotFound)
	f.Network.Activate(sdk.MustAccAddressFromBech32(a.agent), sdk.MustAccAddressFromBech32(a.operator))
	_, err = newMsgServer(f).Vote(f.Ctx, a.vote("one"))
	require.ErrorIs(t, err, types.ErrDuplicateVote)
}

// Genesis accepts only what the handlers can write: each case breaks one
// rule and is refused with that rule's message.
func TestGenesisVotingValidation(t *testing.T) {
	vf, a, _, c := votedFixture(t)
	base, err := vf.Keeper.ExportGenesis(vf.Ctx)
	require.NoError(t, err)
	fresh := func() *types.GenesisState {
		gs := *base
		gs.VotingAgentGrants = append([]types.VotingAgentGrant{}, base.VotingAgentGrants...)
		gs.Votes = append([]types.Vote{}, base.Votes...)
		gs.RootSummaries = append([]types.RootSummary{}, base.RootSummaries...)
		for i := range gs.RootSummaries {
			s := gs.RootSummaries[i].Summary
			s.RewardTypeTotals = append([]types.RewardTypeAmount{}, s.RewardTypeTotals...)
			gs.RootSummaries[i].Summary = s
		}
		gs.VoteCounters = append([]types.VoteCounter{}, base.VoteCounters...)
		gs.Distributions = append([]types.Distribution{}, base.Distributions...)
		last := *base.LastBlock
		gs.LastBlock = &last
		return &gs
	}
	voteOf := func(gs *types.GenesisState, operator string) *types.Vote {
		for i := range gs.Votes {
			if gs.Votes[i].Operator == operator {
				return &gs.Votes[i]
			}
		}
		t.Fatalf("no vote of %s", operator)
		return nil
	}
	grantOf := func(gs *types.GenesisState, id uint64) *types.VotingAgentGrant {
		for i := range gs.VotingAgentGrants {
			if gs.VotingAgentGrants[i].GrantId == id {
				return &gs.VotingAgentGrants[i]
			}
		}
		t.Fatalf("no grant %d", id)
		return nil
	}
	network := func(gs *types.GenesisState) *types.Distribution {
		for i := range gs.Distributions {
			if d := &gs.Distributions[i]; d.DistributionType == "network" && d.Day == day(t, voteDate) {
				return d
			}
		}
		t.Fatal("no network distribution")
		return nil
	}
	// later moves last_block an hour on, so a record can be dated after
	// the others without passing it.
	later := func(gs *types.GenesisState) { gs.LastBlock.Time = gs.LastBlock.Time.Add(time.Hour) }
	require.Equal(t, types.GrantActive, grantOf(base, a.grant).Status)
	require.Equal(t, types.GrantDisabled, grantOf(base, c.grant).Status)
	require.True(t, voteOf(base, c.operator).Time.Equal(grantOf(base, c.grant).RevokedTime), "c voted in the block of its revocation")

	for name, tc := range map[string]struct {
		edit func(gs *types.GenesisState)
		want string
	}{
		"grant id at seq":  {func(gs *types.GenesisState) { gs.GrantSeq = 3 }, "voting-agent grant id 3 must be from 1 to below grant_seq 3"},
		"grant id 0":       {func(gs *types.GenesisState) { gs.VotingAgentGrants[0].GrantId = 0 }, "voting-agent grant id 0 must be from 1"},
		"grant twice":      {func(gs *types.GenesisState) { gs.VotingAgentGrants[1].GrantId = gs.VotingAgentGrants[0].GrantId }, "listed twice"},
		"grant bad node":   {func(gs *types.GenesisState) { gs.VotingAgentGrants[0].Node = "nope" }, "grant node"},
		"grant height 0":   {func(gs *types.GenesisState) { grantOf(gs, a.grant).GrantedHeight = 0 }, "granted_height must be at least 1"},
		"grant time unset": {func(gs *types.GenesisState) { grantOf(gs, a.grant).GrantedTime = time.Time{} }, "granted_time set and not after last_block"},
		"grant after last block": {func(gs *types.GenesisState) {
			g := grantOf(gs, a.grant)
			g.GrantedTime = gs.LastBlock.Time.Add(time.Second)
		}, "granted_time set and not after last_block"},
		"two active per node": {func(gs *types.GenesisState) {
			g := *grantOf(gs, a.grant)
			g.GrantId, g.Operator = 4, sample.AccAddress()
			gs.VotingAgentGrants = append(gs.VotingAgentGrants, g)
			gs.GrantSeq = 5
		}, "has two ACTIVE grants"},
		"active with revoke": {func(gs *types.GenesisState) { grantOf(gs, a.grant).RevokedHeight = 5 }, "is ACTIVE with revocation fields"},
		"disabled no revoke": {func(gs *types.GenesisState) { grantOf(gs, c.grant).RevokedHeight = 0 }, "is DISABLED with no valid revocation"},
		"revoked before granted": {func(gs *types.GenesisState) {
			g := grantOf(gs, c.grant)
			g.RevokedTime = g.GrantedTime.Add(-time.Second)
		}, "is DISABLED with no valid revocation"},
		"revoked after last block": {func(gs *types.GenesisState) {
			grantOf(gs, c.grant).RevokedTime = gs.LastBlock.Time.Add(time.Second)
		}, "is DISABLED with no valid revocation"},
		"unspecified status": {func(gs *types.GenesisState) { grantOf(gs, a.grant).Status = 0 }, "has status"},

		"vote without grant": {func(gs *types.GenesisState) { voteOf(gs, a.operator).Agent = sample.AccAddress() },
			"is not the operator's grant to agent"},
		"vote by another operator's agent": {func(gs *types.GenesisState) { voteOf(gs, a.operator).Agent = voteOf(gs, c.operator).Agent },
			"is not the operator's grant to agent"},
		"vote before its grant": {func(gs *types.GenesisState) {
			later(gs)
			grantOf(gs, a.grant).GrantedTime = voteOf(gs, a.operator).Time.Add(time.Second)
		}, "is not the operator's grant to agent"},
		"vote after its revocation": {func(gs *types.GenesisState) {
			later(gs)
			v := voteOf(gs, c.operator)
			v.Time = grantOf(gs, c.grant).RevokedTime.Add(time.Second)
		}, "is not the operator's grant to agent"},
		"vote height 0": {func(gs *types.GenesisState) { voteOf(gs, a.operator).Height = 0 },
			"height must be at least 1 and time from the distribution's opening to last_block"},
		"vote before opening": {func(gs *types.GenesisState) {
			voteOf(gs, a.operator).Time = network(gs).OpenedTime.Add(-time.Second)
		}, "height must be at least 1 and time from the distribution's opening to last_block"},
		"vote after last block": {func(gs *types.GenesisState) {
			voteOf(gs, a.operator).Time = gs.LastBlock.Time.Add(time.Second)
		}, "height must be at least 1 and time from the distribution's opening to last_block"},
		"vote short root":         {func(gs *types.GenesisState) { voteOf(gs, a.operator).Root = make([]byte, 31) }, "root is 31 bytes, not 32"},
		"vote without summary":    {func(gs *types.GenesisState) { gs.RootSummaries = gs.RootSummaries[1:] }, "no root summary for its root"},
		"vote in another round":   {func(gs *types.GenesisState) { voteOf(gs, a.operator).Round = 2 }, "is for round 2, not the current round 1"},
		"vote listed twice":       {func(gs *types.GenesisState) { gs.Votes = append(gs.Votes, gs.Votes[0]) }, "listed twice"},
		"vote wrong version":      {func(gs *types.GenesisState) { voteOf(gs, c.operator).AlgorithmVersion = 2 }, "version 2 is not the one active for its day"},
		"vote bad implementation": {func(gs *types.GenesisState) { voteOf(gs, c.operator).Implementation.Id = "" }, "implementation id"},
		"vote on no distribution": {func(gs *types.GenesisState) {
			voteOf(gs, a.operator).Day = day(t, voteDate) + 1
		}, "no such distribution"},
		"records on a WAITING distribution": {func(gs *types.GenesisState) {
			d := network(gs)
			d.Status, d.Round, d.OpenedHeight, d.OpenedTime, d.ApproveAfter = types.StatusWaiting, 0, 0, time.Time{}, time.Time{}
		}, "the distribution is DISTRIBUTION_STATUS_WAITING, not VOTING"},

		"summary root mismatch": {func(gs *types.GenesisState) { gs.RootSummaries[0].RewardsRoot = make([]byte, 32) },
			"the join of summary_root and rewards_root is not the root"},
		"summary listed twice": {func(gs *types.GenesisState) { gs.RootSummaries = append(gs.RootSummaries, gs.RootSummaries[0]) }, "listed twice"},
		"summary totals":       {func(gs *types.GenesisState) { gs.RootSummaries[0].Summary.TotalAmount = math.NewInt(1) }, "reward-type totals add up to 1000, the total is 1"},
		"summary unknown type": {func(gs *types.GenesisState) {
			gs.RootSummaries[0].Summary.RewardTypeTotals[0].RewardType = "staking.standard"
		}, `reward type "staking.standard" is not one of "network"'s reward types for this date`},
		"summary wrong version": {func(gs *types.GenesisState) { gs.RootSummaries[0].Summary.AlgorithmVersion = 2 },
			"version 2 is not the one active for its day"},
		"summary over the allocation": {func(gs *types.GenesisState) { network(gs).Allocation = math.NewInt(999) },
			"total 1000 is over the allocation 999"},
		"summary over a reward-type limit": {func(gs *types.GenesisState) {
			network(gs).RewardTypeLimits = []types.RewardTypeLimitAmount{
				{Id: "trust", Amount: math.NewInt(699), RewardTypes: []string{"network.node.trust"}},
			}
		}, `reward-type limit "trust": totals 700 are over its amount 699`},

		"counter unused":        {func(gs *types.GenesisState) { gs.VoteCounters[0].Used = 0 }, "has used 0"},
		"counter without grant": {func(gs *types.GenesisState) { gs.VoteCounters[0].Agent = sample.AccAddress() }, "the agent has no grant"},
		"counter other round":   {func(gs *types.GenesisState) { gs.VoteCounters[0].Round = 2 }, "is for round 2, not the current round 1"},
	} {
		t.Run(name, func(t *testing.T) {
			gs := fresh()
			tc.edit(gs)
			require.ErrorContains(t, gs.Validate(), tc.want)
		})
	}
	require.NoError(t, base.Validate(), "the edits did not change the base")
}

// Grants, votes and root summaries need last_block: without one they are
// refused, not dereferenced.
func TestGenesisVotingNeedsLastBlock(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.GrantSeq = 2
	gs.VotingAgentGrants = []types.VotingAgentGrant{{
		GrantId: 1, Operator: sample.AccAddress(), Node: sample.AccAddress(), Status: types.GrantActive,
		GrantedHeight: 1, GrantedTime: at(t, "2026-11-15T00:00:02Z"),
	}}
	require.ErrorContains(t, gs.Validate(), "need last_block")
}

// After a restart from an export at a lower height, heights no longer
// follow the order of events: a revocation or a vote can have a lower
// height than the grant or the opening before it. Genesis accepts that.
func TestGenesisVotingAcceptsRestartHeights(t *testing.T) {
	vf, a, _, c := votedFixture(t)
	gs, err := vf.Keeper.ExportGenesis(vf.Ctx)
	require.NoError(t, err)
	for i := range gs.VotingAgentGrants {
		if g := &gs.VotingAgentGrants[i]; g.GrantId == c.grant {
			require.Greater(t, g.GrantedHeight, int64(1))
			g.RevokedHeight = 1
		}
	}
	for i := range gs.Votes {
		if v := &gs.Votes[i]; v.Operator == a.operator {
			v.Height = 1
		}
	}
	require.NoError(t, gs.Validate())
}

// Each invariant fails on state that breaks it.
func TestVotingInvariants(t *testing.T) {
	for name, c := range map[string]struct {
		breakIt func(t *testing.T, vf *votingFixture, a, b voter)
		want    string
	}{
		"active index entry missing": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			require.NoError(t, vf.Keeper.ActiveGrantByNode.Remove(vf.Ctx, a.agent))
		}, "active grant index"},
		"active index points elsewhere": {func(t *testing.T, vf *votingFixture, a, b voter) {
			require.NoError(t, vf.Keeper.ActiveGrantByNode.Set(vf.Ctx, a.agent, b.grant))
		}, "active grant index"},
		"operator index entry missing": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			require.NoError(t, vf.Keeper.GrantsByOperator.Remove(vf.Ctx, collections.Join(a.operator, a.grant)))
		}, "operator grant index"},
		"stray operator index entry": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			require.NoError(t, vf.Keeper.GrantsByOperator.Set(vf.Ctx, collections.Join(a.operator, uint64(99))))
		}, "operator grant index"},
		"active operator index entry missing": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			require.NoError(t, vf.Keeper.ActiveGrantsByOperator.Remove(vf.Ctx, collections.Join(a.operator, a.grant)))
		}, "operator active grant index"},
		"stray active operator index entry": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			require.NoError(t, vf.Keeper.ActiveGrantsByOperator.Set(vf.Ctx, collections.Join(a.operator, uint64(99))))
		}, "operator active grant index"},
		"operator node index entry missing": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			require.NoError(t, vf.Keeper.NodesGrantedByOperator.Remove(vf.Ctx, collections.Join(a.operator, a.agent)))
		}, "operator node index"},
		"stray operator node index entry": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			require.NoError(t, vf.Keeper.NodesGrantedByOperator.Set(vf.Ctx, collections.Join(a.operator, sample.AccAddress())))
		}, "operator node index"},
		"grant sequence behind": {func(t *testing.T, vf *votingFixture, _, _ voter) {
			require.NoError(t, vf.Keeper.GrantSeq.Set(vf.Ctx, 2))
		}, "grant sequence"},
		"vote under another key": {func(t *testing.T, vf *votingFixture, a, b voter) {
			v, err := vf.Keeper.Votes.Get(vf.Ctx, collections.Join3("network", day(t, voteDate), a.operator))
			require.NoError(t, err)
			require.NoError(t, vf.Keeper.Votes.Set(vf.Ctx, collections.Join3("network", day(t, voteDate), sample.AccAddress()), v))
		}, "is stored under"},
		"vote without root summary": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			v, err := vf.Keeper.Votes.Get(vf.Ctx, collections.Join3("network", day(t, voteDate), a.operator))
			require.NoError(t, err)
			require.NoError(t, vf.Keeper.RootSummaries.Remove(vf.Ctx, collections.Join4("network", v.Day, v.Round, v.Root)))
		}, "no root summary"},
		"vote from another round": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			key := collections.Join3("network", day(t, voteDate), a.operator)
			v, err := vf.Keeper.Votes.Get(vf.Ctx, key)
			require.NoError(t, err)
			v.Round = 0
			require.NoError(t, vf.Keeper.Votes.Set(vf.Ctx, key, v))
		}, "not the current round"},
	} {
		t.Run(name, func(t *testing.T) {
			vf, a, b, _ := votedFixture(t)
			c.breakIt(t, vf, a, b)
			require.ErrorContains(t, vf.Keeper.CheckInvariants(vf.Ctx), c.want)
		})
	}
}

// The voting-records invariant validates the exported state with the
// network's coded types, as InitGenesis would. A reward type dropped from
// code while root summaries still name it passes the plain validation,
// which knows only that the id starts with its type's, and is reported.
func TestVotingRecordsInvariantUsesCodedTypes(t *testing.T) {
	vf, _, _, _ := votedFixture(t)
	ts := append([]types.DistributionType(nil), vf.Types...)
	network := ts[0]
	require.Equal(t, "network.node.lite", network.RewardTypes[1].Id)
	network.RewardTypes = network.RewardTypes[:1]
	ts[0] = network
	vf.SetTypes(ts...)

	exported, err := vf.Keeper.ExportGenesis(vf.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate(), "the plain validation misses it")
	err = vf.Keeper.CheckInvariants(vf.Ctx)
	require.ErrorIs(t, err, types.ErrUnknownRewardType)
	require.ErrorContains(t, err, `reward type "network.node.lite" is not one of "network"'s reward types`)
}
