package keeper_test

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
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
// staking.standard and staking.extended for staking, whose limits are half
// the allocation each.
type votingFixture struct {
	*keepertest.Fixture
	ms types.MsgServer
}

func newVotingFixture(t testing.TB) *votingFixture {
	t.Helper()
	f := lifecycleFrom(t, voteDate)
	split := tscRule("0.2")
	split.RewardTypeLimits = []types.RewardTypeLimit{
		{ID: "standard", Share: math.LegacyMustNewDecFromStr("0.5"), RewardTypes: []string{"staking.standard"}},
		{ID: "extended", Share: math.LegacyMustNewDecFromStr("0.5"), RewardTypes: []string{"staking.extended"}},
	}
	f.Rules.Types["staking"] = []limits.Rule{split}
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
	ctx := vf.Ctx.WithEventManager(sdk.NewEventManager())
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
	require.ErrorIs(t, authorize(nodes[0]), types.ErrAgentAlreadyAuthorized)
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
	changes, err := q.AgentChanges(ctx, &types.QueryAgentChangesRequest{Operator: operator})
	require.NoError(t, err)
	require.Equal(t, &types.QueryAgentChangesResponse{Used: 4, Limit: 100}, changes, "three authorizations and a revoke succeeded")
	require.NoError(t, vf.Keeper.CheckInvariants(ctx))
}

// An operator past voting.agents.max_changes_per_day can neither authorize
// nor revoke, paid or zero-fee, until the next UTC day (D-142). A refused
// change uses nothing.
func TestAgentChangeDailyLimit(t *testing.T) {
	vf := newVotingFixture(t) // block time 2026-11-15T00:00:02Z
	vf.setAgentParams(t, func(a *types.VotingAgentParams) { a.MaxPerOperator, a.MaxChangesPerDay = 5, 3 })
	g := gate(t, vf.Fixture, true)
	operator := sample.AccAddress()
	op := sdk.MustAccAddressFromBech32(operator)
	nodes := make([]string, 5)
	for i := range nodes {
		nodes[i] = sample.AccAddress()
		vf.Network.Activate(sdk.MustAccAddressFromBech32(nodes[i]), op)
	}
	used := func(ctx sdk.Context) uint32 {
		res, err := queryServer(vf.Fixture).AgentChanges(ctx, &types.QueryAgentChangesRequest{Operator: operator})
		require.NoError(t, err)
		return res.Used
	}
	paidAuthorize := func(ctx sdk.Context, node string) error {
		_, err := vf.ms.AuthorizeVotingAgent(ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: node})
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

	// A paid authorization, a zero-fee one and a paid revoke: three changes,
	// each counted once.
	require.NoError(t, paidAuthorize(vf.Ctx, nodes[0]))
	require.Equal(t, uint32(1), used(vf.Ctx))
	require.NoError(t, zeroFee(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: nodes[1]}))
	require.Equal(t, uint32(2), used(vf.Ctx), "a zero-fee change is counted at admission only")
	_, err := vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: operator, Agent: nodes[0]})
	require.NoError(t, err)
	require.Equal(t, uint32(3), used(vf.Ctx))

	// At the limit nothing more goes through, paid or zero-fee, authorize or
	// revoke, and nothing is used.
	require.ErrorIs(t, paidAuthorize(vf.Ctx, nodes[2]), types.ErrVotingAgentChangeLimit)
	require.ErrorIs(t, zeroFee(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: nodes[2]}), types.ErrVotingAgentChangeLimit)
	_, err = vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: operator, Agent: nodes[1]})
	require.ErrorIs(t, err, types.ErrVotingAgentChangeLimit)
	require.ErrorIs(t, zeroFee(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: operator, Agent: nodes[1]}), types.ErrVotingAgentChangeLimit)
	require.Equal(t, uint32(3), used(vf.Ctx))
	// A change refused for another reason is refused first and uses nothing.
	require.ErrorIs(t, paidAuthorize(vf.Ctx, nodes[1]), types.ErrAgentAlreadyAuthorized)

	// Late the same UTC day it is still refused; the next UTC day it starts
	// again.
	late := vf.Ctx.WithBlockTime(at(t, "2026-11-15T23:59:59Z"))
	require.ErrorIs(t, paidAuthorize(late, nodes[2]), types.ErrVotingAgentChangeLimit)
	next := vf.Ctx.WithBlockTime(at(t, "2026-11-16T00:00:00Z"))
	require.Equal(t, uint32(0), used(next))
	require.NoError(t, paidAuthorize(next, nodes[2]))
	require.Equal(t, uint32(1), used(next))
	require.NoError(t, zeroFee(next, &types.MsgRevokeVotingAgent{Operator: operator, Agent: nodes[2]}))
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
	ctx := vf.Ctx.WithEventManager(sdk.NewEventManager())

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
	summary, err := vf.Keeper.VotedRoots.Get(ctx, collections.Join4("network", day(t, voteDate), uint32(1), first.Root))
	require.NoError(t, err)
	require.Equal(t, first.Summary, summary.Summary, "the summary is stored exactly as sent")
	require.Equal(t, uint32(1), summary.Summary.AlgorithmVersion, "the vote's algorithm version is in its voted root")
	require.Equal(t, first.RewardsRoot, summary.RewardsRoot)

	votes := eventsOf(ctx, types.EventTypeVote)
	require.Len(t, votes, 2)
	require.Equal(t, hex.EncodeToString(first.Root), attr(t, votes[0], types.AttributeKeyRoot))
	require.Equal(t, "", attr(t, votes[0], types.AttributeKeyPreviousRoot))
	require.Equal(t, "nodelabs.distributor", attr(t, votes[0], types.AttributeKeyImplementationID))
	require.Equal(t, "1.2.3", attr(t, votes[0], types.AttributeKeyImplementationVersion))
	require.Equal(t, "1", attr(t, votes[0], types.AttributeKeyAlgorithmVersion))
	require.Empty(t, eventsOf(ctx, types.EventTypeSnapshotHeightMismatch))

	// A changed vote replaces the first and names the root it replaced.
	ctx = ctx.WithEventManager(sdk.NewEventManager())
	second := a.vote("two")
	_, err = vf.ms.Vote(ctx, second)
	require.NoError(t, err)
	got, err = vf.Keeper.Votes.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, second.Root, got.Root)
	require.Equal(t, hex.EncodeToString(first.Root), attr(t, eventsOf(ctx, types.EventTypeVote)[0], types.AttributeKeyPreviousRoot))

	q := queryServer(vf.Fixture)
	// An operator with no vote, and a distribution that does not exist, are
	// two different errors.
	_, err = q.Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Day: voteDate, Operator: sample.AccAddress()})
	require.Equal(t, codes.NotFound, status.Code(err), "%v", err)
	require.ErrorContains(t, err, "has not voted on network "+voteDate)
	require.NotErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Day: "2026-11-20", Operator: a.operator})
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	one, err := q.Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Day: voteDate, Operator: a.operator})
	require.NoError(t, err)
	require.True(t, one.Counts)
	require.Equal(t, uint32(1), one.CurrentRound)
	all, err := q.Votes(ctx, &types.QueryVotesRequest{DistributionType: "network", Day: voteDate})
	require.NoError(t, err)
	require.Len(t, all.Votes, 2)
	byRoot, err := q.Votes(ctx, &types.QueryVotesRequest{DistributionType: "network", Day: voteDate, Root: first.Root})
	require.NoError(t, err)
	require.Len(t, byRoot.Votes, 1)
	require.Equal(t, b.operator, byRoot.Votes[0].Operator)
	sums, err := q.VotedRoots(ctx, &types.QueryVotedRootsRequest{DistributionType: "network", Day: voteDate})
	require.NoError(t, err)
	require.Equal(t, uint32(1), sums.Round)
	require.Len(t, sums.VotedRoots, 2, "the replaced root stays")
	require.NoError(t, vf.Keeper.CheckInvariants(ctx))
}

// A vote stating another snapshot height is recorded, and flagged with an
// event naming both heights.
func TestVoteSnapshotHeightMismatch(t *testing.T) {
	vf := newVotingFixture(t)
	a := vf.newVoter(t)
	ctx := vf.Ctx.WithEventManager(sdk.NewEventManager())
	m := votetest.Seal(votetest.New(a.agent, "network", voteDate, 1, 1, voteSnapshot-1, "x",
		votetest.Total("network.node.trust", 1)), voteChain, 0)
	_, err := vf.ms.Vote(ctx, m)
	require.NoError(t, err)
	has, err := vf.Keeper.Votes.Has(ctx, collections.Join4("network", day(t, voteDate), uint32(1), a.operator))
	require.NoError(t, err)
	require.True(t, has)
	flagged := eventsOf(ctx, types.EventTypeSnapshotHeightMismatch)
	require.Len(t, flagged, 1)
	require.Equal(t, "9399999", attr(t, flagged[0], types.AttributeKeyVoteSnapshotHeight))
	require.Equal(t, "9400000", attr(t, flagged[0], types.AttributeKeySnapshotHeight))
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
			types.RewardTypeAmount{RewardType: "staking.standard", Amount: standard}, types.RewardTypeAmount{RewardType: "staking.extended", Amount: extended})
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
		"no distribution":         {resealed(func(m *types.MsgVote) { m.Day = "2026-11-20" }), types.ErrDistributionNotFound},
		"waiting":                 {resealed(func(m *types.MsgVote) { m.Day = "2026-11-10" }), types.ErrDistributionNotVoting},
		"stale":                   {resealed(func(m *types.MsgVote) { m.Day = "2026-11-11" }), types.ErrDistributionNotVoting},
		"approved":                {resealed(func(m *types.MsgVote) { m.Day = "2026-11-12" }), types.ErrDistributionApproved},
		"round ahead":             {resealed(func(m *types.MsgVote) { m.Round = 2 }), types.ErrWrongRound},
		"round behind":            {resealed(func(m *types.MsgVote) { m.Round = 0 }), types.ErrWrongRound},
		"duplicate":               {a.vote("current"), types.ErrDuplicateVote},
		"malformed root":          {sealedThen(func(m *types.MsgVote) { m.Root = m.Root[:31] }), types.ErrInvalidVote},
		"short proof":             {sealedThen(func(m *types.MsgVote) { m.SummaryProof = m.SummaryProof[:1] }), types.ErrInvalidSummaryProof},
		"bad implementation":      {sealedThen(func(m *types.MsgVote) { m.Implementation.Id = "Bad Id" }), types.ErrInvalidImplementation},
		"empty implementation id": {sealedThen(func(m *types.MsgVote) { m.Implementation = &types.Implementation{} }), types.ErrInvalidImplementation},
		"implementation id of 33": {sealedThen(func(m *types.MsgVote) { m.Implementation.Id = strings.Repeat("a", 33) }), types.ErrInvalidImplementation},
		"tree format version 0":   {sealedThen(func(m *types.MsgVote) { m.Summary.TreeFormatVersion = 0 }), types.ErrInvalidVote},
		"summary leaf count 0":    {sealedThen(func(m *types.MsgVote) { m.Summary.SummaryLeafCount = 0 }), types.ErrInvalidSummaryProof},
		"duplicate total ids":     {sealedThen(func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "network.node.trust" }), types.ErrInvalidVote},
		"no denomination":         {sealedThen(func(m *types.MsgVote) { m.Summary.RewardDenom = "" }), types.ErrInvalidVote},
		"denomination of 33":      {sealedThen(func(m *types.MsgVote) { m.Summary.RewardDenom = strings.Repeat("a", 33) }), types.ErrInvalidVote},
	}
	handlerOnly := map[string]struct {
		msg  *types.MsgVote
		want error
	}{
		"inactive version":    {resealed(func(m *types.MsgVote) { m.Summary.AlgorithmVersion = 2 }), types.ErrWrongAlgorithmVersion},
		"no version":          {resealed(func(m *types.MsgVote) { m.Summary.AlgorithmVersion = 0 }), types.ErrWrongAlgorithmVersion},
		"leaf count changed":  {sealedThen(func(m *types.MsgVote) { m.Summary.SummaryLeafCount = 3 }), types.ErrRootMismatch},
		"wrong denomination":  {resealed(func(m *types.MsgVote) { m.Summary.RewardDenom = "utsc" }), types.ErrRewardDenomMismatch},
		"denom not resealed":  {sealedThen(func(m *types.MsgVote) { m.Summary.RewardDenom = "atoken2" }), types.ErrRewardDenomMismatch},
		"tampered aunt":       {sealedThen(func(m *types.MsgVote) { m.SummaryProof[0] = votetest.Word("other") }), types.ErrRootMismatch},
		"tampered summary":    {sealedThen(func(m *types.MsgVote) { m.Summary.RewardCount++ }), types.ErrRootMismatch},
		"other chain":         {votetest.Seal(a.vote("c"), "other-chain", 3), types.ErrRootMismatch},
		"totals do not add":   {resealed(func(m *types.MsgVote) { m.Summary.RewardTotal = math.NewInt(999) }), types.ErrSummaryTotalsMismatch},
		"unknown reward type": {resealed(func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "network.node.none" }), types.ErrUnknownRewardType},
		"other type's reward": {resealed(func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "staking.standard" }), types.ErrUnknownRewardType},
		"over allocation": {resealed(func(m *types.MsgVote) {
			m.Summary.RewardTypeTotals = []types.RewardTypeAmount{{RewardType: "network.node.trust", Amount: networkAlloc.AddRaw(1)}}
			m.Summary.RewardTotal = networkAlloc.AddRaw(1)
		}), types.ErrAllocationExceeded},
		"over a limit": {staking(half.AddRaw(1), math.ZeroInt()), types.ErrAllocationExceeded},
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
	// Within the limits, at them exactly, is accepted.
	ctx, _ := vf.Ctx.CacheContext()
	_, err = vf.ms.Vote(ctx, staking(half, stakingAlloc.Sub(half)))
	require.NoError(t, err)
	ctx, _ = vf.Ctx.CacheContext()
	_, err = vf.ms.Vote(ctx, resealed(func(m *types.MsgVote) {
		m.Summary.RewardTypeTotals = []types.RewardTypeAmount{{RewardType: "network.node.trust", Amount: networkAlloc}}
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
		res, err := queryServer(vf.Fixture).VoteAllowance(vf.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Day: voteDate, Agent: a.agent})
		require.NoError(t, err)
		require.Equal(t, uint32(3), res.Limit)
		return res.Used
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
	res, err := queryServer(vf.Fixture).VoteAllowance(vf.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Day: voteDate, Agent: a.agent})
	require.NoError(t, err)
	require.Equal(t, uint32(3), res.Used)
	for _, m := range types.RequiredFeeExemptMessages() {
		require.Equal(t, uint64(1), m.MaxPerTx)
	}
}

// A vote cast by a voting agent that is then revoked does not count, even
// after the agent is authorized again (P-20): the new authorization is later
// than the vote. A new vote after the new authorization counts.
func TestVoteUnderRevokedAgentStaysInvalid(t *testing.T) {
	vf := newVotingFixture(t)
	a := vf.newVoter(t)
	_, err := vf.ms.Vote(vf.Ctx, a.vote("one"))
	require.NoError(t, err)
	q := queryServer(vf.Fixture)
	counts := func(ctx sdk.Context) bool {
		res, err := q.Vote(ctx, &types.QueryVoteRequest{DistributionType: "network", Day: voteDate, Operator: a.operator})
		require.NoError(t, err)
		return res.Counts
	}
	require.True(t, counts(vf.Ctx))

	later := vf.Ctx.WithBlockHeight(9_400_002).WithBlockTime(at(t, "2026-11-15T00:00:07Z"))
	_, err = vf.ms.RevokeVotingAgent(later, &types.MsgRevokeVotingAgent{Operator: a.operator, Agent: a.agent})
	require.NoError(t, err)
	require.False(t, counts(later))
	again := vf.Ctx.WithBlockHeight(9_400_003).WithBlockTime(at(t, "2026-11-15T00:00:12Z"))
	_, err = vf.ms.AuthorizeVotingAgent(again, &types.MsgAuthorizeVotingAgent{Operator: a.operator, Agent: a.agent})
	require.NoError(t, err)
	require.False(t, counts(again), "the vote was cast before the new authorization")

	// The same root again is not a duplicate of a vote that does not count.
	_, err = vf.ms.Vote(again, a.vote("one"))
	require.NoError(t, err)
	require.True(t, counts(again))
}

// The recorded limit of the validity rule (P-20, agentStanding.counts): a
// vote, a revoke and a new authorization of the same agent all at one block
// time leave the vote counting, because the new authorization is no later than the
// vote. Only the agent's own operator can do this, and it gains nothing it
// would not have had by not revoking. A change to the rule that makes this
// vote stop counting fails here, so it is a visible choice.
func TestVoteRevokedAndAuthorizedInItsOwnBlockCounts(t *testing.T) {
	vf := newVotingFixture(t)
	a := vf.newVoter(t)
	block := vf.Ctx.WithBlockHeight(9_400_002).WithBlockTime(at(t, "2026-11-15T00:00:07Z"))
	_, err := vf.ms.Vote(block, a.vote("one"))
	require.NoError(t, err)
	q := queryServer(vf.Fixture)
	counts := func() bool {
		res, err := q.Vote(block, &types.QueryVoteRequest{DistributionType: "network", Day: voteDate, Operator: a.operator})
		require.NoError(t, err)
		return res.Counts
	}
	require.True(t, counts())

	_, err = vf.ms.RevokeVotingAgent(block, &types.MsgRevokeVotingAgent{Operator: a.operator, Agent: a.agent})
	require.NoError(t, err)
	require.False(t, counts(), "revoked: the agent is not a voting agent")
	_, err = vf.ms.AuthorizeVotingAgent(block, &types.MsgAuthorizeVotingAgent{Operator: a.operator, Agent: a.agent})
	require.NoError(t, err)
	require.True(t, counts(), "authorized again in the vote's own block: the new authorization is no later than the vote")

	// The standing vote counts, so the same root again is a duplicate.
	_, err = vf.ms.Vote(block, a.vote("one"))
	require.ErrorIs(t, err, types.ErrDuplicateVote)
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
	gas(vf.newVoter(t)) // the first vote writes the voted root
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
// recorded with an empty implementation, and its event carries none; one
// that sends an implementation without an id, or with a bad id, fails and
// records nothing.
func TestVoteImplementationOptional(t *testing.T) {
	vf := newVotingFixture(t)
	a := vf.newVoter(t)
	ctx := vf.Ctx.WithEventManager(sdk.NewEventManager())

	m := a.vote("none")
	m.Implementation = nil
	noneRoot := m.Root
	_, err := vf.ms.Vote(ctx, m)
	require.NoError(t, err)
	got, err := vf.Keeper.Votes.Get(ctx, collections.Join4("network", day(t, voteDate), uint32(1), a.operator))
	require.NoError(t, err)
	require.Equal(t, types.Implementation{}, got.Implementation)
	votes := eventsOf(ctx, types.EventTypeVote)
	require.Len(t, votes, 1)
	for _, key := range []string{types.AttributeKeyImplementationID, types.AttributeKeyImplementationVersion} {
		_, ok := votes[0].GetAttribute(key)
		require.False(t, ok, "no %s for a vote that sent no implementation", key)
	}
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
