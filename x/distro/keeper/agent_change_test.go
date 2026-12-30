package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// An operator with votes in three distributions still voting moves its
// agent to another machine: it deactivates and revokes the old node, then
// activates and authorizes a new one. Each of the three votes keeps its full
// weight at the date's next tally (D-221).
func TestAgentMoveKeepsVotesInEveryDistribution(t *testing.T) {
	tf := newTallyFixture(t)
	op := tf.voterWith(t, 600, 600)
	other := tf.voterWith(t, 400, 400)
	// Nov 15 opens at the first block of Nov 16.
	tf.blockAt(t, "2026-11-16T00:00:02Z")
	require.Equal(t, types.StatusVoting, statusOf(t, tf.Fixture, "network", "2026-11-15"))
	nov15 := func(v voter) *types.MsgVote {
		return votetest.Seal(votetest.New(v.agent, "network", "2026-11-15", 1, 1, snapshotOf(t, tf.Fixture, "2026-11-15").Height, "R",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3)
	}
	staking := func(v voter) *types.MsgVote {
		return votetest.Seal(votetest.New(v.agent, "staking", voteDate, 1, 1, voteSnapshot, "S",
			votetest.Total("staking.standard", 100), votetest.Total("staking.extended", 100)), voteChain, 3)
	}
	for _, v := range []voter{op, other} {
		tf.cast(t, v, "R")
		tf.castMsg(t, staking(v))
		tf.castMsg(t, nov15(v))
	}

	// The move.
	ctx := tf.blockAt(t, "2026-11-16T01:00:02Z")
	tf.Network.Deactivate(sdk.MustAccAddressFromBech32(op.agent))
	_, err := tf.ms.RevokeVotingAgent(ctx, &types.MsgRevokeVotingAgent{Operator: op.operator, Agent: op.agent})
	require.NoError(t, err)
	moved := tf.secondAgent(t, op)
	require.NotEqual(t, op.agent, moved.agent)

	type dist struct{ typ, date, label string }
	dists := []dist{{"network", voteDate, "R"}, {"staking", voteDate, "S"}, {"network", "2026-11-15", "R"}}
	for _, d := range dists {
		require.Equal(t, types.StatusVoting, statusOf(t, tf.Fixture, d.typ, d.date))
		v, err := tf.Keeper.Votes.Get(tf.Ctx, collections.Join4(d.typ, day(t, d.date), uint32(1), op.operator))
		require.NoError(t, err)
		require.Equal(t, op.agent, v.Agent, "the vote is the old agent's")
	}

	tf.blockAt(t, firstTally)
	tf.blockAt(t, "2026-11-19T00:00:02Z")
	for _, d := range dists {
		rec := tf.record(t, d.typ, d.date, 1)
		require.Equal(t, uint64(2), rec.VotesCounted, "%s %s", d.typ, d.date)
		var root []byte
		require.NoError(t, tf.Keeper.Votes.Walk(tf.Ctx, collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, string](d.typ, day(t, d.date), 1),
			func(_ collections.Quad[string, uint32, uint32, string], v types.Vote) (bool, error) {
				root = v.Root
				return true, nil
			}))
		requireRoot(t, tf.rootTally(t, d.typ, d.date, 1, root), 2, 1000, 1000, 0, 0)
		require.True(t, rec.Approved, "%s %s", d.typ, d.date)
	}
}

// A revoked agent sends no new vote (ErrNotVotingAgent), though its earlier
// vote counts. Its node, authorized by another operator, votes for that
// operator, and the first operator's vote still counts for it. A new agent
// of the first operator replaces its earlier vote with a vote for another
// root, and the tally counts the new root only.
func TestRevokedAgentAndItsNode(t *testing.T) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 500, 500)
	b := tf.voterWith(t, 500, 500)
	tf.cast(t, a, "R")
	_, err := tf.ms.RevokeVotingAgent(tf.Ctx, &types.MsgRevokeVotingAgent{Operator: a.operator, Agent: a.agent})
	require.NoError(t, err)

	_, err = tf.ms.Vote(tf.Ctx, a.vote("Q"))
	require.ErrorIs(t, err, types.ErrNotVotingAgent, "a revoked agent's new vote fails")
	require.ErrorIs(t, tf.Keeper.AdmitFeeExempt(tf.Ctx, a.vote("Q")), types.ErrNotVotingAgent)

	// The node moves to a new operator, which authorizes it and votes R.
	newOp := sample.AccAddress()
	tf.weigh(newOp, 100, 100)
	tf.Network.Activate(sdk.MustAccAddressFromBech32(a.agent), sdk.MustAccAddressFromBech32(newOp))
	_, err = tf.ms.AuthorizeVotingAgent(tf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: newOp, Agent: a.agent})
	require.NoError(t, err)
	tf.cast(t, voter{operator: newOp, agent: a.agent}, "R")

	// b's operator replaces its vote through a new agent.
	tf.cast(t, b, "R")
	b2 := tf.secondAgent(t, b)
	tf.cast(t, b2, "Q")
	got, err := tf.Keeper.Votes.Get(tf.Ctx, collections.Join4("network", day(t, voteDate), uint32(1), b.operator))
	require.NoError(t, err)
	require.Equal(t, b2.agent, got.Agent)
	require.Equal(t, rootOf(b, "Q"), got.Root)

	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.Equal(t, uint64(3), rec.VotesCounted)
	// R: a's vote and the new operator's, not b's replaced one.
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(a, "R")), 2, 600, 600, 0, 0)
	requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(b, "Q")), 1, 500, 500, 0, 0)
}
