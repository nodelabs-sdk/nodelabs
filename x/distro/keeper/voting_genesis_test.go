package keeper_test

import (
	"strings"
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

// votedFixture has three voters: a and b voted (b twice, paying), c's grant
// is revoked after it voted, and a's vote was zero-fee, through admission.
// Each operator has a daily count of its grant changes.
func votedFixture(t *testing.T) (*votingFixture, voter, voter, voter) {
	t.Helper()
	vf := newVotingFixture(t)
	a, b, c := vf.newVoter(t), vf.newVoter(t), vf.newVoter(t)
	first := a.vote("one")
	ctx, err := admit(t, gate(t, vf.Fixture, false), vf.Ctx, first)
	require.NoError(t, err)
	_, err = vf.ms.Vote(ctx, first)
	require.NoError(t, err)
	for _, m := range []*types.MsgVote{b.vote("one"), b.vote("two"), c.vote("three")} {
		_, err := vf.ms.Vote(vf.Ctx, m)
		require.NoError(t, err)
	}
	_, err = vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: c.operator, Agent: c.agent})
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

// Export then import gives identical state, with agents, the daily counts
// of grant changes, votes, voted roots and counters present, and the index
// rebuilt.
func TestGenesisRoundTripWithVoting(t *testing.T) {
	vf, a, b, c := votedFixture(t)
	exported, err := vf.Keeper.ExportGenesis(vf.Ctx)
	require.NoError(t, err)
	require.Len(t, exported.VotingAgents, 2, "c's grant was deleted")
	require.Len(t, exported.GrantChangeCounters, 3)
	require.Len(t, exported.Votes, 3)
	require.Len(t, exported.VotedRoots, 3)
	require.Len(t, exported.VoteCounters, 3)
	for _, vc := range exported.VoteCounters {
		want := map[string]uint32{a.agent: 1, b.agent: 2, c.agent: 1}[vc.Agent]
		require.Equal(t, want, vc.Used, "a zero-fee vote and each paid vote counted once")
	}
	for _, gc := range exported.GrantChangeCounters {
		want := map[string]uint32{a.operator: 1, b.operator: 1, c.operator: 2}[gc.Operator]
		require.Equal(t, want, gc.Counter.Count)
	}
	require.NoError(t, exported.Validate())

	f := importInto(t, vf, exported)
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// The index and counters work after import: a's grant is found and
	// counted for its operator, c's is gone, and c's operator's changes are
	// still counted for the day.
	q := queryServer(f)
	got, err := q.VotingAgent(f.Ctx, &types.QueryVotingAgentRequest{Agent: a.agent})
	require.NoError(t, err)
	require.Equal(t, a.operator, got.VotingAgent.Operator)
	agents, err := q.VotingAgents(f.Ctx, &types.QueryVotingAgentsRequest{Operator: a.operator})
	require.NoError(t, err)
	require.Len(t, agents.VotingAgents, 1)
	_, err = q.VotingAgent(f.Ctx, &types.QueryVotingAgentRequest{Agent: c.agent})
	require.ErrorIs(t, err, types.ErrGrantNotFound)
	f.Ctx = f.Ctx.WithBlockTime(vf.Ctx.BlockTime())
	changes, err := q.GrantChanges(f.Ctx, &types.QueryGrantChangesRequest{Operator: c.operator})
	require.NoError(t, err)
	require.Equal(t, uint32(2), changes.Used)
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
		gs.VotingAgents = append([]types.VotingAgent{}, base.VotingAgents...)
		gs.GrantChangeCounters = append([]types.GrantChangeCounter{}, base.GrantChangeCounters...)
		gs.Votes = append([]types.Vote{}, base.Votes...)
		gs.VotedRoots = append([]types.VotedRoot{}, base.VotedRoots...)
		for i := range gs.VotedRoots {
			s := gs.VotedRoots[i].Summary
			s.RewardTypeTotals = append([]types.RewardTypeAmount{}, s.RewardTypeTotals...)
			gs.VotedRoots[i].Summary = s
		}
		gs.VoteCounters = append([]types.VoteCounter{}, base.VoteCounters...)
		gs.Distributions = append([]types.Distribution{}, base.Distributions...)
		gs.DistributionRounds = append([]types.DistributionRound{}, base.DistributionRounds...)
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
	grantOf := func(gs *types.GenesisState, agent string) *types.VotingAgent {
		for i := range gs.VotingAgents {
			if gs.VotingAgents[i].Agent == agent {
				return &gs.VotingAgents[i]
			}
		}
		t.Fatalf("no grant to %s", agent)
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
	networkRound := func(gs *types.GenesisState) *types.DistributionRound {
		for i := range gs.DistributionRounds {
			if r := &gs.DistributionRounds[i]; r.DistributionType == "network" && r.Day == day(t, voteDate) {
				return r
			}
		}
		t.Fatal("no network round record")
		return nil
	}
	require.Len(t, base.VotingAgents, 2)

	for name, tc := range map[string]struct {
		edit func(gs *types.GenesisState)
		want string
	}{
		"agent twice":      {func(gs *types.GenesisState) { gs.VotingAgents[1].Agent = gs.VotingAgents[0].Agent }, "listed twice"},
		"agent bad":        {func(gs *types.GenesisState) { gs.VotingAgents[0].Agent = "nope" }, "voting agent"},
		"operator bad":     {func(gs *types.GenesisState) { gs.VotingAgents[0].Operator = "nope" }, "voting agent operator"},
		"grant height 0":   {func(gs *types.GenesisState) { grantOf(gs, a.agent).GrantedHeight = 0 }, "granted_height must be at least 1"},
		"grant time unset": {func(gs *types.GenesisState) { grantOf(gs, a.agent).GrantedTime = time.Time{} }, "granted_height must be at least 1 and granted_time set"},

		"change counter twice": {func(gs *types.GenesisState) {
			gs.GrantChangeCounters = append(gs.GrantChangeCounters, gs.GrantChangeCounters[0])
		}, "listed twice"},
		"change counter bad operator": {func(gs *types.GenesisState) { gs.GrantChangeCounters[0].Operator = "nope" }, "grant change counter operator"},
		"change counter at 0":         {func(gs *types.GenesisState) { gs.GrantChangeCounters[0].Counter.Count = 0 }, "count must be at least 1"},
		"change counter time unset": {func(gs *types.GenesisState) { gs.GrantChangeCounters[0].Counter.LastTime = time.Time{} },
			"last_time set"},

		"vote height 0": {func(gs *types.GenesisState) { voteOf(gs, a.operator).Height = 0 },
			"height must be at least 1 and time no earlier than its round opened"},
		"vote before opening": {func(gs *types.GenesisState) {
			voteOf(gs, a.operator).Time = networkRound(gs).OpenedTime.Add(-time.Second)
		}, "height must be at least 1 and time no earlier than its round opened"},
		"vote short root":         {func(gs *types.GenesisState) { voteOf(gs, a.operator).Root = make([]byte, 31) }, "root is 31 bytes, not 32"},
		"vote without summary":    {func(gs *types.GenesisState) { gs.VotedRoots = gs.VotedRoots[1:] }, "no voted root for its root"},
		"vote in another round":   {func(gs *types.GenesisState) { voteOf(gs, a.operator).Round = 2 }, "is for round 2, but the distribution is in round 1"},
		"vote listed twice":       {func(gs *types.GenesisState) { gs.Votes = append(gs.Votes, gs.Votes[0]) }, "listed twice"},
		"vote wrong version":      {func(gs *types.GenesisState) { voteOf(gs, c.operator).AlgorithmVersion = 2 }, "version 2 is not the one active for its day"},
		"vote bad implementation": {func(gs *types.GenesisState) { voteOf(gs, c.operator).Implementation.Id = "" }, "implementation id"},
		"vote on no distribution": {func(gs *types.GenesisState) {
			voteOf(gs, a.operator).Day = day(t, voteDate) + 1
		}, "no such distribution"},
		"records on a WAITING distribution": {func(gs *types.GenesisState) {
			d := network(gs)
			d.Status, d.Round, d.NextTallyTime = types.StatusWaiting, 0, time.Time{}
		}, "the distribution has never opened"},

		"summary root mismatch": {func(gs *types.GenesisState) { gs.VotedRoots[0].RewardsRoot = make([]byte, 32) },
			"the join of summary_root and rewards_root is not the root"},
		"summary listed twice": {func(gs *types.GenesisState) { gs.VotedRoots = append(gs.VotedRoots, gs.VotedRoots[0]) }, "listed twice"},
		"summary totals":       {func(gs *types.GenesisState) { gs.VotedRoots[0].Summary.TotalAmount = math.NewInt(1) }, "reward-type totals add up to 1000, the total is 1"},
		"summary unknown type": {func(gs *types.GenesisState) {
			gs.VotedRoots[0].Summary.RewardTypeTotals[0].RewardType = "staking.standard"
		}, `reward type "staking.standard" is not one of "network"'s reward types for this date`},
		"summary wrong version": {func(gs *types.GenesisState) { gs.VotedRoots[0].Summary.AlgorithmVersion = 2 },
			"version 2 is not the one active for its day"},
		"summary over the allocation": {func(gs *types.GenesisState) { network(gs).Allocation = math.NewInt(999) },
			"total 1000 is over the allocation 999"},
		"summary over a reward-type limit": {func(gs *types.GenesisState) {
			network(gs).RewardTypeLimits = []types.RewardTypeLimitAmount{
				{Id: "trust", Amount: math.NewInt(699), RewardTypes: []string{"network.node.trust"}},
			}
		}, `reward-type limit "trust": totals 700 are over its amount 699`},

		"counter unused":      {func(gs *types.GenesisState) { gs.VoteCounters[0].Used = 0 }, "has used 0"},
		"counter other round": {func(gs *types.GenesisState) { gs.VoteCounters[0].Round = 2 }, "is for round 2, but the distribution is in round 1"},
		"summary without denomination": {func(gs *types.GenesisState) { gs.VotedRoots[0].Summary.RewardDenom = "" },
			"reward_denom is 0 bytes"},
		"unapproved distribution with a denomination": {func(gs *types.GenesisState) {
			network(gs).Summary.RewardDenom = keepertest.TestRewardDenom
		}, "carries summary fields, which only approval sets"},
	} {
		t.Run(name, func(t *testing.T) {
			gs := fresh()
			tc.edit(gs)
			require.ErrorContains(t, gs.Validate(), tc.want)
		})
	}
	require.NoError(t, base.Validate(), "the edits did not change the base")

	// A vote and a counter need no grant now: a revoke deletes the grant and
	// keeps both (c's).
	require.Equal(t, c.agent, voteOf(base, c.operator).Agent)
	for _, g := range base.VotingAgents {
		require.NotEqual(t, c.agent, g.Agent)
	}
}

// After a restart from an export at a lower height, heights no longer
// follow the order of events: a vote can have a lower height than the grant
// or the opening before it. Genesis accepts that.
func TestGenesisVotingAcceptsRestartHeights(t *testing.T) {
	vf, a, _, _ := votedFixture(t)
	gs, err := vf.Keeper.ExportGenesis(vf.Ctx)
	require.NoError(t, err)
	for i := range gs.VotingAgents {
		if g := &gs.VotingAgents[i]; g.Agent == a.agent {
			require.Greater(t, g.GrantedHeight, int64(1))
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
		"operator index entry missing": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			require.NoError(t, vf.Keeper.AgentsByOperator.Remove(vf.Ctx, collections.Join(a.operator, a.agent)))
		}, "operator agent index"},
		"stray operator index entry": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			require.NoError(t, vf.Keeper.AgentsByOperator.Set(vf.Ctx, collections.Join(a.operator, sample.AccAddress())))
		}, "operator agent index"},
		"operator index names another operator": {func(t *testing.T, vf *votingFixture, a, b voter) {
			require.NoError(t, vf.Keeper.AgentsByOperator.Remove(vf.Ctx, collections.Join(a.operator, a.agent)))
			require.NoError(t, vf.Keeper.AgentsByOperator.Set(vf.Ctx, collections.Join(b.operator, a.agent)))
		}, "operator agent index"},
		"agent under another key": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			g, err := vf.Keeper.VotingAgents.Get(vf.Ctx, a.agent)
			require.NoError(t, err)
			require.NoError(t, vf.Keeper.VotingAgents.Set(vf.Ctx, sample.AccAddress(), g))
		}, "is stored under"},
		"vote under another key": {func(t *testing.T, vf *votingFixture, a, b voter) {
			v, err := vf.Keeper.Votes.Get(vf.Ctx, collections.Join3("network", day(t, voteDate), a.operator))
			require.NoError(t, err)
			require.NoError(t, vf.Keeper.Votes.Set(vf.Ctx, collections.Join3("network", day(t, voteDate), sample.AccAddress()), v))
		}, "is stored under"},
		"vote without voted root": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			v, err := vf.Keeper.Votes.Get(vf.Ctx, collections.Join3("network", day(t, voteDate), a.operator))
			require.NoError(t, err)
			require.NoError(t, vf.Keeper.VotedRoots.Remove(vf.Ctx, collections.Join4("network", v.Day, v.Round, v.Root)))
		}, "no voted root"},
		"vote from another round": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			key := collections.Join3("network", day(t, voteDate), a.operator)
			v, err := vf.Keeper.Votes.Get(vf.Ctx, key)
			require.NoError(t, err)
			v.Round = 0
			require.NoError(t, vf.Keeper.Votes.Set(vf.Ctx, key, v))
		}, "but the distribution is in round"},

		// The daily counts of grant changes, by genesis validation's rule.
		"grant change counter at 0": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			c, err := vf.Keeper.GrantChangeCounters.Get(vf.Ctx, a.operator)
			require.NoError(t, err)
			c.Count = 0
			require.NoError(t, vf.Keeper.GrantChangeCounters.Set(vf.Ctx, a.operator, c))
		}, "count must be at least 1"},
		"grant change counter time unset": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			c, err := vf.Keeper.GrantChangeCounters.Get(vf.Ctx, a.operator)
			require.NoError(t, err)
			c.LastTime = time.Time{}
			require.NoError(t, vf.Keeper.GrantChangeCounters.Set(vf.Ctx, a.operator, c))
		}, "last_time set"},
		"grant change counter under a non-canonical key": {func(t *testing.T, vf *votingFixture, a, _ voter) {
			c, err := vf.Keeper.GrantChangeCounters.Get(vf.Ctx, a.operator)
			require.NoError(t, err)
			require.NoError(t, vf.Keeper.GrantChangeCounters.Remove(vf.Ctx, a.operator))
			require.NoError(t, vf.Keeper.GrantChangeCounters.Set(vf.Ctx, strings.ToUpper(a.operator), c))
		}, "grant change counter operator"},

		// An unapproved distribution carries no denomination.
		"unapproved distribution with a denomination": {func(t *testing.T, vf *votingFixture, _, _ voter) {
			key := collections.Join("network", day(t, voteDate))
			d, err := vf.Keeper.Distributions.Get(vf.Ctx, key)
			require.NoError(t, err)
			d.Summary.RewardDenom = keepertest.TestRewardDenom
			require.NoError(t, vf.Keeper.Distributions.Set(vf.Ctx, key, d))
		}, "carries summary fields, which only approval sets"},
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
// code while voted roots still name it passes the plain validation,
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
