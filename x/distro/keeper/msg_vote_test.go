package keeper_test

import (
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/feeexempt/counter"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

const (
	voteChain = "distro-vote-test"
	voteDate  = "2026-11-14"
	// voteSnapshot is the snapshot height votingFixture records for voteDate.
	voteSnapshot = int64(9_400_000)
)

// voter is an operator with one node authorized as its voting agent.
type voter struct{ operator, agent string }

// votingFixture is lifecycle, the types starting on 2026-11-14, with
// network and staking VOTING for 2026-11-14 in round 1, with the reward
// types of tscType: network.node.trust and network.node.lite for network,
// staking.standard and staking.extended for staking.
type votingFixture struct {
	*keepertest.Fixture
	ms types.MsgServer
}

func newVotingFixture(t testing.TB) *votingFixture {
	t.Helper()
	f := lifecycleFrom(t, voteDate)
	f.Ctx = f.Ctx.WithChainID(voteChain)
	block(t, f, 9_399_999, at(t, "2026-11-14T23:59:52Z"))
	block(t, f, 9_400_000, at(t, "2026-11-14T23:59:57Z"))
	f.Ctx = block(t, f, 9_400_001, at(t, "2026-11-15T00:00:02Z"))
	vf := &votingFixture{Fixture: f, ms: newMsgServer(f)}
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", voteDate).Status)
	return vf
}

// newVoter activates a node under a new operator and authorizes it.
func (vf *votingFixture) newVoter(t testing.TB) voter {
	t.Helper()
	operator, agent := sample.AccAddress(), sample.AccAddress()
	vf.Network.Activate(sdk.MustAccAddressFromBech32(agent), sdk.MustAccAddressFromBech32(operator))
	_, err := vf.ms.AuthorizeVotingAgent(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: agent})
	require.NoError(t, err)
	return voter{operator: operator, agent: agent}
}

// newZeroFeeVoter is newVoter with the authorization sent without a fee,
// through fee-exempt admission, so it counts against the operator's daily
// limit.
func (vf *votingFixture) newZeroFeeVoter(t testing.TB) voter {
	t.Helper()
	operator, agent := sample.AccAddress(), sample.AccAddress()
	vf.Network.Activate(sdk.MustAccAddressFromBech32(agent), sdk.MustAccAddressFromBech32(operator))
	msg := &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: agent}
	ctx, err := admit(t, gate(t, vf.Fixture, true), vf.Ctx, msg)
	require.NoError(t, err)
	_, err = vf.ms.AuthorizeVotingAgent(ctx, msg)
	require.NoError(t, err)
	return voter{operator: operator, agent: agent}
}

// setAgentParams sets voting.agents.
func (vf *votingFixture) setAgentParams(t testing.TB, edit func(a *types.VotingAgentParams)) {
	t.Helper()
	p, err := vf.Keeper.Params.Get(vf.Ctx)
	require.NoError(t, err)
	edit(&p.Voting.Agents)
	require.NoError(t, vf.Keeper.Params.Set(vf.Ctx, p))
}

// vote is a valid network vote of v for 2026-11-14, round 1, labelled.
func (v voter) vote(label string) *types.MsgVote {
	return votetest.Seal(votetest.New(v.agent, "network", voteDate, 1, 1, voteSnapshot, label,
		votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3)
}

// An operator authorizes its own active nodes up to
// voting.agents.max_per_operator, and revokes them; each refusal has its
// own error. A revoke deletes the voting agent.
func TestAuthorizeAndRevokeVotingAgents(t *testing.T) {
	vf := newVotingFixture(t)
	ctx := vf.Ctx.WithEventManager(checkedEvents(t))
	operator, other := sample.AccAddress(), sample.AccAddress()
	nodes := make([]string, 4)
	for i := range nodes {
		nodes[i] = sample.AccAddress()
		vf.Network.Activate(sdk.MustAccAddressFromBech32(nodes[i]), sdk.MustAccAddressFromBech32(operator))
	}
	othersNode, inactive, unknown := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	vf.Network.Activate(sdk.MustAccAddressFromBech32(othersNode), sdk.MustAccAddressFromBech32(other))
	vf.Network.Activate(sdk.MustAccAddressFromBech32(inactive), sdk.MustAccAddressFromBech32(operator))
	vf.Network.Deactivate(sdk.MustAccAddressFromBech32(inactive))
	vf.setAgentParams(t, func(a *types.VotingAgentParams) { a.MaxPerOperator, a.MaxChangesPerDay = 2, 100 })

	authorize := func(node string) error {
		_, err := vf.ms.AuthorizeVotingAgent(ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: node})
		return err
	}
	revoke := func(signer, node string) error {
		_, err := vf.ms.RevokeVotingAgent(ctx, &types.MsgRevokeVotingAgent{Operator: signer, Agent: node})
		return err
	}

	require.ErrorIs(t, authorize(unknown), types.ErrNodeNotActive)
	require.ErrorIs(t, authorize(othersNode), types.ErrNodeNotOwned)
	require.ErrorIs(t, authorize(inactive), types.ErrNodeNotActive)

	require.NoError(t, authorize(nodes[0]))
	require.ErrorIs(t, authorize(nodes[0]), types.ErrVotingAgentAlreadyAuthorized)
	require.NoError(t, authorize(nodes[1]))
	require.ErrorIs(t, authorize(nodes[2]), types.ErrTooManyVotingAgents)

	require.ErrorIs(t, revoke(other, nodes[0]), types.ErrNotVotingAgentOperator)
	require.ErrorIs(t, revoke(operator, nodes[3]), types.ErrVotingAgentNotFound)
	require.NoError(t, revoke(operator, nodes[0]))
	require.ErrorIs(t, revoke(operator, nodes[0]), types.ErrVotingAgentNotFound, "a revoked voting agent is gone")

	// The revoke freed a slot; the revoked node can be authorized again.
	require.NoError(t, authorize(nodes[0]))

	authorized := eventsOf(ctx, types.EventTypeVotingAgentAuthorized)
	require.Len(t, authorized, 3)
	require.Equal(t, nodes[0], attr(t, authorized[0], types.AttributeKeyAgent))
	require.Equal(t, operator, attr(t, authorized[0], types.AttributeKeyOperator))
	revoked := eventsOf(ctx, types.EventTypeVotingAgentRevoked)
	require.Len(t, revoked, 1)
	require.Equal(t, nodes[0], attr(t, revoked[0], types.AttributeKeyAgent))
	require.Equal(t, operator, attr(t, revoked[0], types.AttributeKeyOperator))

	q := queryServer(vf.Fixture)
	got, err := q.VotingAgent(ctx, &types.QueryVotingAgentRequest{Agent: nodes[0]})
	require.NoError(t, err)
	require.Equal(t, types.VotingAgent{Agent: nodes[0], Operator: operator, AuthorizedHeight: 9_400_001, AuthorizedTime: at(t, "2026-11-15T00:00:02Z")},
		got.VotingAgent)
	_, err = q.VotingAgent(ctx, &types.QueryVotingAgentRequest{Agent: nodes[2]})
	require.ErrorIs(t, err, types.ErrVotingAgentNotFound)
	all, err := q.VotingAgents(ctx, &types.QueryVotingAgentsRequest{Operator: operator})
	require.NoError(t, err)
	require.Len(t, all.VotingAgents, 2)
	require.Less(t, all.VotingAgents[0].Agent, all.VotingAgents[1].Agent, "in agent order")
	require.Equal(t, uint32(0), agentChangesUsed(t, vf.Fixture, ctx, operator), "paid changes are not counted")
	require.NoError(t, vf.Keeper.CheckInvariants(ctx))
}

// Only zero-fee voting agent changes count against
// voting.agents.max_changes_per_day, 5 by default (D-142). An operator
// makes more than 5 paid changes in a day without its count moving; its
// sixth zero-fee change of the UTC day fails at admission with
// ErrVotingAgentChangeLimitReached, and the same change with a fee then works; a
// zero-fee change that passes admission but fails at handling still uses
// one; and the count starts again the next UTC day.
func TestAgentChangeDailyLimit(t *testing.T) {
	vf := newVotingFixture(t) // block time 2026-11-15T00:00:02Z
	p, err := vf.Keeper.GetParams(vf.Ctx)
	require.NoError(t, err)
	require.Equal(t, uint32(5), p.Voting.Agents.MaxChangesPerDay, "the default")
	g := gate(t, vf.Fixture, true)
	operator := sample.AccAddress()
	op := sdk.MustAccAddressFromBech32(operator)
	nodes := make([]string, 6)
	for i := range nodes {
		nodes[i] = sample.AccAddress()
		vf.Network.Activate(sdk.MustAccAddressFromBech32(nodes[i]), op)
	}
	used := func(ctx sdk.Context) uint32 { return agentChangesUsed(t, vf.Fixture, ctx, operator) }
	authorize := &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: nodes[0]}
	revoke := &types.MsgRevokeVotingAgent{Operator: operator, Agent: nodes[0]}
	paid := func(ctx sdk.Context, msg sdk.Msg) error {
		require.False(t, feeexempt.Admitted(ctx))
		var err error
		switch m := msg.(type) {
		case *types.MsgAuthorizeVotingAgent:
			_, err = vf.ms.AuthorizeVotingAgent(ctx, m)
		case *types.MsgRevokeVotingAgent:
			_, err = vf.ms.RevokeVotingAgent(ctx, m)
		}
		return err
	}
	zeroFee := func(ctx sdk.Context, msg sdk.Msg) error {
		ctx, err := admit(t, g, ctx, msg)
		if err != nil {
			return err
		}
		require.True(t, feeexempt.Admitted(ctx))
		switch m := msg.(type) {
		case *types.MsgAuthorizeVotingAgent:
			_, err = vf.ms.AuthorizeVotingAgent(ctx, m)
		case *types.MsgRevokeVotingAgent:
			_, err = vf.ms.RevokeVotingAgent(ctx, m)
		}
		return err
	}

	// Twelve paid changes in one day: none is counted.
	for i := 0; i < 6; i++ {
		require.NoError(t, paid(vf.Ctx, authorize), i)
		require.NoError(t, paid(vf.Ctx, revoke), i)
	}
	require.Equal(t, uint32(0), used(vf.Ctx), "paid changes are never counted")

	// Five zero-fee changes use the day's five.
	for i := 0; i < 2; i++ {
		require.NoError(t, zeroFee(vf.Ctx, authorize), i)
		require.NoError(t, zeroFee(vf.Ctx, revoke), i)
	}
	require.NoError(t, zeroFee(vf.Ctx, authorize))
	require.Equal(t, uint32(5), used(vf.Ctx))
	// The sixth fails at admission, uses nothing, and changes nothing; the
	// same change with a fee works, and is not counted.
	require.ErrorIs(t, zeroFee(vf.Ctx, revoke), types.ErrVotingAgentChangeLimitReached)
	require.ErrorIs(t, zeroFee(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: nodes[1]}), types.ErrVotingAgentChangeLimitReached)
	has, err := vf.Keeper.VotingAgents.Has(vf.Ctx, nodes[0])
	require.NoError(t, err)
	require.True(t, has, "the refused revoke changed nothing")
	require.Equal(t, uint32(5), used(vf.Ctx))
	require.NoError(t, paid(vf.Ctx, revoke))
	require.NoError(t, paid(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: nodes[1]}))
	require.Equal(t, uint32(5), used(vf.Ctx))
	// A change refused for another reason at admission uses nothing.
	late := vf.Ctx.WithBlockTime(at(t, "2026-11-15T23:59:59Z"))
	require.ErrorIs(t, zeroFee(late, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: nodes[1]}), types.ErrVotingAgentAlreadyAuthorized)
	require.ErrorIs(t, zeroFee(late, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: nodes[2]}), types.ErrVotingAgentChangeLimitReached,
		"still refused late the same UTC day")

	// The next UTC day starts again. A zero-fee change that passes
	// admission but fails at handling, here because its node was
	// deactivated in between, still uses one.
	next := vf.Ctx.WithBlockTime(at(t, "2026-11-16T00:00:00Z"))
	require.Equal(t, uint32(0), used(next))
	admitted, err := admit(t, g, next, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: nodes[3]})
	require.NoError(t, err)
	require.Equal(t, uint32(1), used(next))
	vf.Network.Deactivate(sdk.MustAccAddressFromBech32(nodes[3]))
	_, err = vf.ms.AuthorizeVotingAgent(admitted, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: nodes[3]})
	require.ErrorIs(t, err, types.ErrNodeNotActive)
	require.Equal(t, uint32(1), used(next), "the use stays")
	require.NoError(t, zeroFee(next, &types.MsgRevokeVotingAgent{Operator: operator, Agent: nodes[1]}))
	require.Equal(t, uint32(2), used(next))
	require.NoError(t, vf.Keeper.CheckInvariants(next))
}

// A deactivated node stays a voting agent, which still counts toward its
// operator's voting.agents.max_per_operator until revoked.
func TestDeactivatedAgentCountsTowardLimit(t *testing.T) {
	vf := newVotingFixture(t)
	vf.setAgentParams(t, func(a *types.VotingAgentParams) { a.MaxPerOperator = 2 })
	operator := sample.AccAddress()
	op := sdk.MustAccAddressFromBech32(operator)
	nodes := []string{sample.AccAddress(), sample.AccAddress(), sample.AccAddress()}
	for _, n := range nodes {
		vf.Network.Activate(sdk.MustAccAddressFromBech32(n), op)
	}
	authorize := func(node string) error {
		_, err := vf.ms.AuthorizeVotingAgent(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: node})
		return err
	}
	require.NoError(t, authorize(nodes[0]))
	require.NoError(t, authorize(nodes[1]))
	vf.Network.Deactivate(sdk.MustAccAddressFromBech32(nodes[0]))
	require.ErrorIs(t, authorize(nodes[2]), types.ErrTooManyVotingAgents, "the deactivated node still counts as a voting agent")
	_, err := vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: operator, Agent: nodes[0]})
	require.NoError(t, err, "a deactivated node can be revoked as a voting agent")
	require.NoError(t, authorize(nodes[2]))
}

// A vote is recorded for the operator, with the root's summary stored once
// for the round; a second vote replaces the first.
func TestVoteRecorded(t *testing.T) {
	vf := newVotingFixture(t)
	a, b := vf.newVoter(t), vf.newVoter(t)
	ctx := vf.Ctx.WithEventManager(checkedEvents(t))

	first := a.vote("one")
	_, err := vf.ms.Vote(ctx, first)
	require.NoError(t, err)
	same := b.vote("one")
	require.Equal(t, first.Root, same.Root)
	_, err = vf.ms.Vote(ctx, same)
	require.NoError(t, err)

	key := collections.Join4("network", day(t, voteDate), uint32(1), a.operator)
	got, err := vf.Keeper.Votes.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, types.Vote{DistributionType: "network", Day: day(t, voteDate), Operator: a.operator, Agent: a.agent,
		Round: 1, Root: first.Root, Implementation: *first.Implementation,
		Height: 9_400_001, Time: at(t, "2026-11-15T00:00:02Z")}, got)
	summary, err := vf.Keeper.CandidateRoots.Get(ctx, collections.Join4("network", day(t, voteDate), uint32(1), first.Root))
	require.NoError(t, err)
	require.Equal(t, first.Summary, summary.Summary, "the summary is stored exactly as sent")
	require.Equal(t, uint32(1), summary.Summary.Algorithm, "the vote's algorithm is in its candidate root")
	require.Equal(t, first.RewardsRoot, summary.RewardsRoot)

	// EventVoteRecorded has the distribution, the operator, the agent and the root,
	// and no other field: the algorithm is in the candidate root's summary
	// and the implementation in the stored vote, both checked above.
	votes := eventsOf(ctx, types.EventTypeVoteRecorded)
	require.Len(t, votes, 2)
	require.Len(t, ctx.EventManager().Events(), 2, "only EventVoteRecorded")
	requireAttrs(t, votes[0], voteEventAttrs(voteDate, 1, a.operator, a.agent, first.Root))
	requireAttrs(t, votes[1], voteEventAttrs(voteDate, 1, b.operator, b.agent, first.Root))

	// A changed vote replaces the first. Its event has the same fields, and
	// does not name the root it replaced: the operator's earlier EventVoteRecorded
	// does.
	ctx = ctx.WithEventManager(checkedEvents(t))
	second := a.vote("two")
	_, err = vf.ms.Vote(ctx, second)
	require.NoError(t, err)
	got, err = vf.Keeper.Votes.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, second.Root, got.Root)
	require.Equal(t, *second.Implementation, got.Implementation, "the implementation is in the stored vote")
	require.Len(t, ctx.EventManager().Events(), 1)
	requireAttrs(t, eventsOf(ctx, types.EventTypeVoteRecorded)[0], voteEventAttrs(voteDate, 1, a.operator, a.agent, second.Root))
	replaced, err := vf.Keeper.CandidateRoots.Get(ctx, collections.Join4("network", day(t, voteDate), uint32(1), second.Root))
	require.NoError(t, err)
	require.Equal(t, second.Summary.Algorithm, replaced.Summary.Algorithm, "the algorithm is in the root's summary")

	q := queryServer(vf.Fixture)
	// An operator with no vote, and a distribution that does not exist, are
	// two different errors.
	_, err = q.Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Date: voteDate, Round: 1, Operator: sample.AccAddress()})
	require.Equal(t, codes.NotFound, status.Code(err), "%v", err)
	require.ErrorContains(t, err, "has not voted on network "+voteDate)
	require.NotErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Date: "2026-11-20", Round: 1, Operator: a.operator})
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Date: voteDate, Operator: a.operator})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "round 0")
	_, err = q.Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Date: voteDate, Round: 2, Operator: a.operator})
	require.Equal(t, codes.NotFound, status.Code(err), "a round not yet opened")
	one, err := q.Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Date: voteDate, Round: 1, Operator: a.operator})
	require.NoError(t, err)
	require.Equal(t, second.Root, one.Vote.Root)
	require.Equal(t, voteDate, one.Vote.Date)
	require.Equal(t, uint32(1), one.Vote.Round)
	all, err := q.Votes(ctx, &types.QueryVotesRequest{DistributionType: "network", Date: voteDate, Round: 1})
	require.NoError(t, err)
	require.Len(t, all.Votes, 2)
	require.Equal(t, "network", all.DistributionType)
	require.Equal(t, voteDate, all.Date)
	require.Equal(t, uint32(1), all.Round)
	require.Less(t, all.Votes[0].Operator, all.Votes[1].Operator, "in operator order")
	_, err = q.Votes(ctx, &types.QueryVotesRequest{DistributionType: "network", Date: voteDate})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "round 0")
	_, err = q.Votes(ctx, &types.QueryVotesRequest{DistributionType: "network", Date: voteDate, Round: 2})
	require.Equal(t, codes.NotFound, status.Code(err), "a round not yet opened")
	sums, err := q.CandidateRoots(ctx, &types.QueryCandidateRootsRequest{DistributionType: "network", Date: voteDate, Round: 1})
	require.NoError(t, err)
	require.Equal(t, uint32(1), sums.Round)
	require.Equal(t, voteDate, sums.Date)
	require.Len(t, sums.CandidateRoots, 2, "the replaced root stays")
	_, err = q.CandidateRoots(ctx, &types.QueryCandidateRootsRequest{DistributionType: "network", Date: voteDate})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "round 0")
	_, err = q.CandidateRoots(ctx, &types.QueryCandidateRootsRequest{DistributionType: "network", Date: voteDate, Round: 2})
	require.Equal(t, codes.NotFound, status.Code(err), "a round not yet opened")
	require.NoError(t, vf.Keeper.CheckInvariants(ctx))
}

// A vote stating another snapshot height is recorded, with EventVoteRecorded and
// no other event. The height it states is in the root's stored summary, and
// distro_vote_snapshot_mismatch counts the vote (D-5).
func TestVoteSnapshotHeightMismatch(t *testing.T) {
	vf := newVotingFixture(t)
	inBlockExecution(vf.Fixture)
	sink := useMetricsSink(t)
	a := vf.newVoter(t)
	ctx := vf.Ctx.WithEventManager(checkedEvents(t))
	m := votetest.Seal(votetest.New(a.agent, "network", voteDate, 1, 1, voteSnapshot-1, "x",
		votetest.Total("network.node.trust", 1)), voteChain, 0)
	_, err := vf.ms.Vote(ctx, m)
	require.NoError(t, err)
	has, err := vf.Keeper.Votes.Has(ctx, collections.Join4("network", day(t, voteDate), uint32(1), a.operator))
	require.NoError(t, err)
	require.True(t, has)
	require.Len(t, ctx.EventManager().Events(), 1, "only EventVoteRecorded")
	requireAttrs(t, eventsOf(ctx, types.EventTypeVoteRecorded)[0], voteEventAttrs(voteDate, 1, a.operator, a.agent, m.Root))
	stored, err := vf.Keeper.CandidateRoots.Get(ctx, collections.Join4("network", day(t, voteDate), uint32(1), m.Root))
	require.NoError(t, err)
	require.Equal(t, int64(9_399_999), stored.Summary.SnapshotHeight, "the stored summary states the vote's height")
	require.Equal(t, int64(9_400_000), snapshotOf(t, vf.Fixture, voteDate).Height)
	requireCounter(t, sink, 1, keeper.MetricVoteSnapshotMismatch, net...)
}

// voteEventAttrs is EventVoteRecorded's every field, in order.
func voteEventAttrs(date string, round uint32, operator, agent string, root []byte) [][2]string {
	return [][2]string{
		{types.AttributeKeyDistributionType, "network"},
		{types.AttributeKeyDate, date},
		{types.AttributeKeyRound, strconv.FormatUint(uint64(round), 10)},
		{types.AttributeKeyOperator, operator},
		{types.AttributeKeyAgent, agent},
		{types.AttributeKeyRoot, hex.EncodeToString(root)},
	}
}

// Every rule of a vote, each with its error, from the handler. The shared
// checks give the same error from admission.
func TestVoteRules(t *testing.T) {
	vf := newVotingFixture(t)
	a := vf.newVoter(t)
	revoked := vf.newVoter(t)
	_, err := vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: revoked.operator, Agent: revoked.agent})
	require.NoError(t, err)
	gone := vf.newVoter(t)
	vf.Network.Deactivate(sdk.MustAccAddressFromBech32(gone.agent))
	_, err = vf.ms.Vote(vf.Ctx, a.vote("current"))
	require.NoError(t, err)

	// Distributions in the other statuses, as later stages leave them.
	for date, status := range map[string]types.DistributionStatus{
		"2026-11-10": types.StatusWaiting, "2026-11-11": types.StatusStale, "2026-11-12": types.StatusApproved,
	} {
		d := distributionOf(t, vf.Fixture, "network", voteDate)
		d.Day, d.Status = day(t, date), status
		setDistribution(t, vf.Fixture, d)
	}
	staking := func(standard, extended math.Int) *types.MsgVote {
		m := votetest.New(a.agent, "staking", voteDate, 1, 1, voteSnapshot, "s",
			types.RewardTypeTotal{RewardType: "staking.standard", Amount: standard}, types.RewardTypeTotal{RewardType: "staking.extended", Amount: extended})
		return votetest.Seal(m, voteChain, 1)
	}
	stakingAlloc := allocationNow(t, vf.Fixture, "staking", voteDate)
	half := stakingAlloc.QuoRaw(2)
	networkAlloc := allocationNow(t, vf.Fixture, "network", voteDate)

	resealed := func(edit func(m *types.MsgVote)) *types.MsgVote {
		m := votetest.New(a.agent, "network", voteDate, 1, 1, voteSnapshot, "r",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300))
		edit(m)
		return votetest.Seal(m, voteChain, 2)
	}
	sealedThen := func(edit func(m *types.MsgVote)) *types.MsgVote {
		m := a.vote("sealed")
		edit(m)
		return m
	}
	shared := map[string]struct {
		msg  *types.MsgVote
		want error
	}{
		"revoked":                 {revoked.vote("x"), types.ErrNotVotingAgent},
		"never authorized":        {voter{agent: sample.AccAddress()}.vote("x"), types.ErrNotVotingAgent},
		"node not active":         {gone.vote("x"), types.ErrNodeNotActive},
		"unknown type":            {resealed(func(m *types.MsgVote) { m.DistributionType = "nosuch" }), types.ErrUnknownDistributionType},
		"no distribution":         {resealed(func(m *types.MsgVote) { m.Date = "2026-11-20" }), types.ErrDistributionNotFound},
		"waiting":                 {resealed(func(m *types.MsgVote) { m.Date = "2026-11-10" }), types.ErrDistributionNotVoting},
		"stale":                   {resealed(func(m *types.MsgVote) { m.Date = "2026-11-11" }), types.ErrDistributionNotVoting},
		"approved":                {resealed(func(m *types.MsgVote) { m.Date = "2026-11-12" }), types.ErrDistributionApproved},
		"round ahead":             {resealed(func(m *types.MsgVote) { m.Round = 2 }), types.ErrWrongRound},
		"round behind":            {resealed(func(m *types.MsgVote) { m.Round = 0 }), types.ErrWrongRound},
		"duplicate":               {a.vote("current"), types.ErrDuplicateVote},
		"malformed root":          {sealedThen(func(m *types.MsgVote) { m.Root = m.Root[:31] }), types.ErrInvalidVote},
		"short proof":             {sealedThen(func(m *types.MsgVote) { m.SummaryProof = m.SummaryProof[:1] }), types.ErrInvalidSummaryProof},
		"bad implementation":      {sealedThen(func(m *types.MsgVote) { m.Implementation.Id = "Bad Id" }), types.ErrInvalidImplementation},
		"empty implementation id": {sealedThen(func(m *types.MsgVote) { m.Implementation = &types.Implementation{} }), types.ErrInvalidImplementation},
		"implementation id of 33": {sealedThen(func(m *types.MsgVote) { m.Implementation.Id = strings.Repeat("a", 33) }), types.ErrInvalidImplementation},
		"tree format version 0":   {sealedThen(func(m *types.MsgVote) { m.Summary.TreeFormat = 0 }), types.ErrInvalidVote},
		"summary leaf count 0":    {sealedThen(func(m *types.MsgVote) { m.Summary.SummaryLeafCount = 0 }), types.ErrInvalidSummaryProof},
		"duplicate total ids":     {sealedThen(func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "network.node.trust" }), types.ErrInvalidVote},
		"no denomination":         {sealedThen(func(m *types.MsgVote) { m.Summary.RewardDenom = "" }), types.ErrInvalidVote},
		"denomination of 33":      {sealedThen(func(m *types.MsgVote) { m.Summary.RewardDenom = strings.Repeat("a", 33) }), types.ErrInvalidVote},
	}
	handlerOnly := map[string]struct {
		msg  *types.MsgVote
		want error
	}{
		"undefined algorithm": {resealed(func(m *types.MsgVote) { m.Summary.Algorithm = 2 }), types.ErrUnsupportedAlgorithm},
		"algorithm 0":         {resealed(func(m *types.MsgVote) { m.Summary.Algorithm = 0 }), types.ErrUnsupportedAlgorithm},
		"leaf count changed":  {sealedThen(func(m *types.MsgVote) { m.Summary.SummaryLeafCount = 3 }), types.ErrRootMismatch},
		"wrong denomination":  {resealed(func(m *types.MsgVote) { m.Summary.RewardDenom = "utsc" }), types.ErrWrongRewardDenom},
		"denom not resealed":  {sealedThen(func(m *types.MsgVote) { m.Summary.RewardDenom = "atoken2" }), types.ErrWrongRewardDenom},
		"tampered aunt":       {sealedThen(func(m *types.MsgVote) { m.SummaryProof[0] = votetest.Word("other") }), types.ErrRootMismatch},
		"tampered summary":    {sealedThen(func(m *types.MsgVote) { m.Summary.RewardCount++ }), types.ErrRootMismatch},
		"other chain":         {votetest.Seal(a.vote("c"), "other-chain", 3), types.ErrRootMismatch},
		"totals do not add":   {resealed(func(m *types.MsgVote) { m.Summary.RewardTotal = math.NewInt(999) }), types.ErrSummaryTotalsMismatch},
		"unknown reward type": {resealed(func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "network.node.none" }), types.ErrUnknownRewardType},
		"other type's reward": {resealed(func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "staking.standard" }), types.ErrUnknownRewardType},
		"over allocation": {resealed(func(m *types.MsgVote) {
			m.Summary.RewardTypeTotals = []types.RewardTypeTotal{{RewardType: "network.node.trust", Amount: networkAlloc.AddRaw(1)}}
			m.Summary.RewardTotal = networkAlloc.AddRaw(1)
		}), types.ErrAllocationExceeded},
		"over the staking allocation": {staking(half.AddRaw(1), stakingAlloc.Sub(half)), types.ErrAllocationExceeded},
	}
	for name, c := range shared {
		t.Run("shared/"+name, func(t *testing.T) {
			ctx, _ := vf.Ctx.CacheContext()
			_, err := vf.ms.Vote(ctx, c.msg)
			require.ErrorIs(t, err, c.want, "handler")
			ctx, _ = vf.Ctx.CacheContext()
			require.ErrorIs(t, vf.Keeper.AdmitFeeExempt(ctx, c.msg), c.want, "admission")
		})
	}
	for name, c := range handlerOnly {
		t.Run("handler/"+name, func(t *testing.T) {
			ctx, _ := vf.Ctx.CacheContext()
			_, err := vf.ms.Vote(ctx, c.msg)
			require.ErrorIs(t, err, c.want)
		})
	}
	// Within the allocation, at it exactly, is accepted.
	ctx, _ := vf.Ctx.CacheContext()
	_, err = vf.ms.Vote(ctx, staking(half, stakingAlloc.Sub(half)))
	require.NoError(t, err)
	ctx, _ = vf.Ctx.CacheContext()
	_, err = vf.ms.Vote(ctx, resealed(func(m *types.MsgVote) {
		m.Summary.RewardTypeTotals = []types.RewardTypeTotal{{RewardType: "network.node.trust", Amount: networkAlloc}}
		m.Summary.RewardTotal = networkAlloc
	}))
	require.NoError(t, err)
}

// An agent's votes are counted per distribution and round, up to
// voting.agents.max_votes_per_round: a zero-fee vote at admission, a paid
// vote in the handler, each once (D-142). A refused vote uses none, and a
// use stays when the handler then fails. Only the module's messages are
// admitted.
func TestVoteAllowance(t *testing.T) {
	vf := newVotingFixture(t)
	a := vf.newVoter(t)
	vf.setAgentParams(t, func(a *types.VotingAgentParams) { a.MaxVotesPerRound = 3 })
	g := gate(t, vf.Fixture, false)
	used := func() uint32 {
		res, err := queryServer(vf.Fixture).VoteAllowance(vf.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Date: voteDate, Agent: a.agent})
		require.NoError(t, err)
		require.Equal(t, uint32(3), res.VoteLimit)
		return res.VoteCount
	}

	// A zero-fee vote is counted once: at admission, not again in the
	// handler, which sees the transaction marked as admitted.
	first := a.vote("one")
	ctx, err := admit(t, g, vf.Ctx, first)
	require.NoError(t, err)
	require.True(t, feeexempt.Admitted(ctx))
	require.Equal(t, uint32(1), used())
	_, err = vf.ms.Vote(ctx, first)
	require.NoError(t, err)
	require.Equal(t, uint32(1), used(), "the handler does not count an admitted vote again")

	// The same vote again: refused at admission, nothing used.
	_, err = admit(t, g, vf.Ctx, a.vote("one"))
	require.ErrorIs(t, err, types.ErrDuplicateVote)
	require.Equal(t, uint32(1), used())

	// Admitted, then refused by the handler: the use stays.
	bad := a.vote("two")
	bad.SummaryProof[0] = votetest.Word("tampered")
	ctx, err = admit(t, g, vf.Ctx, bad)
	require.NoError(t, err)
	_, err = vf.ms.Vote(ctx, bad)
	require.ErrorIs(t, err, types.ErrRootMismatch)
	require.Equal(t, uint32(2), used())

	// A paid vote skips admission and is counted by the handler.
	_, err = vf.ms.Vote(vf.Ctx, a.vote("three"))
	require.NoError(t, err)
	require.Equal(t, uint32(3), used())

	// Past the allowance a paid vote fails in the handler, as a zero-fee
	// one fails at admission, and neither uses more.
	_, err = vf.ms.Vote(vf.Ctx, a.vote("four"))
	require.ErrorIs(t, err, types.ErrVoteLimitReached)
	_, err = admit(t, g, vf.Ctx, a.vote("four"))
	require.ErrorIs(t, err, types.ErrVoteLimitReached)
	require.Equal(t, uint32(3), used())

	send := &banktypes.MsgSend{FromAddress: a.agent, ToAddress: a.operator}
	require.ErrorIs(t, vf.Keeper.AdmitFeeExempt(vf.Ctx, send), types.ErrUnauthorized)
	require.NoError(t, vf.Keeper.CheckInvariants(vf.Ctx))
}

// A paid transaction may carry several votes, each counted (P-15); a
// zero-fee one carries one (D-131).
func TestPaidVotesEachCounted(t *testing.T) {
	vf := newVotingFixture(t)
	a := vf.newVoter(t)
	vf.setAgentParams(t, func(p *types.VotingAgentParams) { p.MaxVotesPerRound = 5 })
	for _, label := range []string{"one", "two", "three"} {
		_, err := vf.ms.Vote(vf.Ctx, a.vote(label))
		require.NoError(t, err)
	}
	res, err := queryServer(vf.Fixture).VoteAllowance(vf.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Date: voteDate, Agent: a.agent})
	require.NoError(t, err)
	require.Equal(t, uint32(3), res.VoteCount)
	for _, m := range types.RequiredFeeExemptMessages() {
		require.Equal(t, uint64(1), m.MaxPerTx)
	}
}

// A vote reads the same records whatever the operator holds: the keeper
// reads nothing of the operator's licenses, and x/network is asked only
// whether the node is active under the operator. Two voters cost the same
// gas.
func TestVoteGasSameForEveryVoter(t *testing.T) {
	vf := newVotingFixture(t)
	a, b := vf.newVoter(t), vf.newVoter(t)
	gas := func(v voter) uint64 {
		ctx := vf.Ctx.WithGasMeter(storeGasMeter())
		before := vf.Network.Reads
		_, err := vf.ms.Vote(ctx, v.vote("same"))
		require.NoError(t, err)
		require.Equal(t, 1, vf.Network.Reads-before, "one x/network read per vote")
		return ctx.GasMeter().GasConsumed()
	}
	gas(vf.newVoter(t)) // the first vote writes the candidate root
	require.Equal(t, gas(a), gas(b))
}

func storeGasMeter() storetypes.GasMeter { return storetypes.NewInfiniteGasMeter() }

// Authorizing and revoking cost the same gas however many voting agents
// the operator has had: a revoke deletes the voting agent, and the operator's agents
// (at most voting.agents.max_per_operator are walked) are counted from
// their own index.
func TestAgentChangeGasIndependentOfEarlierAgents(t *testing.T) {
	type costs struct{ authorize, revoke, revokeUnknown uint64 }
	measure := func(earlier int) costs {
		vf := newVotingFixture(t)
		vf.setAgentParams(t, func(a *types.VotingAgentParams) { a.MaxChangesPerDay = 1000 })
		operator := sample.AccAddress()
		op := sdk.MustAccAddressFromBech32(operator)
		// earlier voting agents, each authorized and revoked.
		for range earlier {
			node := sample.AccAddress()
			vf.Network.Activate(sdk.MustAccAddressFromBech32(node), op)
			_, err := vf.ms.AuthorizeVotingAgent(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: node})
			require.NoError(t, err)
			_, err = vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: operator, Agent: node})
			require.NoError(t, err)
		}

		gas := func(fn func(ctx sdk.Context) error, want error) uint64 {
			ctx := vf.Ctx.WithGasMeter(storeGasMeter())
			err := fn(ctx)
			if want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, want)
			}
			return ctx.GasMeter().GasConsumed()
		}
		node := sample.AccAddress()
		vf.Network.Activate(sdk.MustAccAddressFromBech32(node), op)
		var c costs
		c.authorize = gas(func(ctx sdk.Context) error {
			_, err := vf.ms.AuthorizeVotingAgent(ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: node})
			return err
		}, nil)
		c.revoke = gas(func(ctx sdk.Context) error {
			_, err := vf.ms.RevokeVotingAgent(ctx, &types.MsgRevokeVotingAgent{Operator: operator, Agent: node})
			return err
		}, nil)
		c.revokeUnknown = gas(func(ctx sdk.Context) error {
			_, err := vf.ms.RevokeVotingAgent(ctx, &types.MsgRevokeVotingAgent{Operator: operator, Agent: sample.AccAddress()})
			return err
		}, types.ErrVotingAgentNotFound)
		require.NoError(t, vf.Keeper.CheckInvariants(vf.Ctx))
		return c
	}
	none, many := measure(0), measure(200)
	t.Logf("store gas with 0 earlier voting agents %+v; with 200 %+v", none, many)
	// The daily counter's count grows with the earlier changes, and a larger
	// count is a longer varint in the record written; allow for those bytes
	// only.
	const slack = 100
	for _, c := range []struct {
		name string
		a, b uint64
	}{{"authorize", none.authorize, many.authorize}, {"revoke", none.revoke, many.revoke},
		{"revoke of a node never authorized", none.revokeUnknown, many.revokeUnknown}} {
		require.InDelta(t, float64(c.a), float64(c.b), slack, c.name)
	}
}

// The implementation is optional (Q-27). A vote that sends none is
// recorded with an empty implementation, and its event is the same as any
// vote's; one
// that sends an implementation without an id, or with a bad id, fails and
// records nothing.
func TestVoteImplementationOptional(t *testing.T) {
	vf := newVotingFixture(t)
	a := vf.newVoter(t)
	ctx := vf.Ctx.WithEventManager(checkedEvents(t))

	m := a.vote("none")
	m.Implementation = nil
	noneRoot := m.Root
	_, err := vf.ms.Vote(ctx, m)
	require.NoError(t, err)
	got, err := vf.Keeper.Votes.Get(ctx, collections.Join4("network", day(t, voteDate), uint32(1), a.operator))
	require.NoError(t, err)
	require.Equal(t, types.Implementation{}, got.Implementation)
	votes := eventsOf(ctx, types.EventTypeVoteRecorded)
	require.Len(t, votes, 1)
	requireAttrs(t, votes[0], voteEventAttrs(voteDate, 1, a.operator, a.agent, noneRoot))
	// The record exports and validates as genesis.
	gs, err := vf.Keeper.ExportGenesis(ctx)
	require.NoError(t, err)
	require.NoError(t, gs.ValidateWithTypes(vf.Keeper.TypeDefinitions()))

	for name, c := range map[string]struct {
		impl *types.Implementation
		want string
	}{
		"empty id":       {&types.Implementation{Major: 2}, `implementation id ""`},
		"capital":        {&types.Implementation{Id: "Distributor"}, `implementation id "Distributor"`},
		"over the limit": {&types.Implementation{Id: strings.Repeat("a", 33)}, "more than limits.max_implementation_id_bytes 32"},
	} {
		t.Run(name, func(t *testing.T) {
			m := a.vote("bad/" + name)
			m.Implementation = c.impl
			_, err := vf.ms.Vote(ctx, m)
			require.ErrorIs(t, err, types.ErrInvalidImplementation)
			require.ErrorContains(t, err, c.want)
			got, err := vf.Keeper.Votes.Get(ctx, collections.Join4("network", day(t, voteDate), uint32(1), a.operator))
			require.NoError(t, err)
			require.Equal(t, noneRoot, got.Root, "the failed vote is not recorded")
		})
	}
}

// agentChangesUsed is how many voting agent changes the operator's counter
// holds for the UTC day of ctx's block, as the daily limit reads it.
func agentChangesUsed(t *testing.T, f *keepertest.Fixture, ctx sdk.Context, operator string) uint32 {
	t.Helper()
	c, err := f.Keeper.AgentChangeCounters.Get(ctx, operator)
	if errors.Is(err, collections.ErrNotFound) {
		return 0
	}
	require.NoError(t, err)
	return uint32(counter.Current(uint64(c.Count), c.LastTime, ctx.BlockTime()))
}
