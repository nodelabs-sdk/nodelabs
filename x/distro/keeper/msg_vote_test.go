package keeper_test

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"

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

// voter is an operator with one node authorised as its voting agent.
type voter struct {
	operator, agent string
	grant           uint64
}

// votingFixture is lifecycle, the types starting on 2026-11-14, with
// network and staking VOTING for 2026-11-14
// in round 1 and reward types registered: network.node.trust and
// network.node.lite for network, staking.standard and staking.extended for
// staking, whose limits are half the allocation each.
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
	for _, rt := range []struct{ id, typ string }{
		{"network.node.trust", "network"}, {"network.node.lite", "network"},
		{"staking.standard", "staking"}, {"staking.extended", "staking"},
	} {
		_, err := vf.ms.RegisterRewardType(f.Ctx, &types.MsgRegisterRewardType{Authority: f.Authority,
			Id: rt.id, DistributionType: rt.typ, ClaimRule: noneRule()})
		require.NoError(t, err)
	}
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", voteDate).Status)
	return vf
}

// newVoter activates a node under a new operator and authorises it.
func (vf *votingFixture) newVoter(t testing.TB) voter {
	t.Helper()
	operator, agent := sample.AccAddress(), sample.AccAddress()
	vf.Network.Activate(sdk.MustAccAddressFromBech32(agent), sdk.MustAccAddressFromBech32(operator))
	res, err := vf.ms.AuthorizeVotingAgent(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Node: agent})
	require.NoError(t, err)
	return voter{operator: operator, agent: agent, grant: res.GrantId}
}

// vote is a valid network vote of v for 2026-11-14, round 1, labelled.
func (v voter) vote(label string) *types.MsgVote {
	return votetest.Seal(votetest.New(v.agent, "network", voteDate, 1, 1, voteSnapshot, label,
		votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3)
}

// An operator authorises its own active nodes up to max_voting_agents, and
// revokes them; each refusal has its own error.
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
	p, err := vf.Keeper.Params.Get(ctx)
	require.NoError(t, err)
	p.MaxVotingAgents = 2
	require.NoError(t, vf.Keeper.Params.Set(ctx, p))

	authorize := func(node string) (uint64, error) {
		res, err := vf.ms.AuthorizeVotingAgent(ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Node: node})
		if err != nil {
			return 0, err
		}
		return res.GrantId, nil
	}
	revoke := func(signer, node string) error {
		_, err := vf.ms.RevokeVotingAgent(ctx, &types.MsgRevokeVotingAgent{Operator: signer, Node: node})
		return err
	}

	_, err = authorize(unknown)
	require.ErrorIs(t, err, types.ErrNodeNotActive)
	_, err = authorize(othersNode)
	require.ErrorIs(t, err, types.ErrNodeNotOwned)
	_, err = authorize(inactive)
	require.ErrorIs(t, err, types.ErrNodeNotActive)

	id, err := authorize(nodes[0])
	require.NoError(t, err)
	require.Equal(t, uint64(1), id, "grant ids start at 1")
	_, err = authorize(nodes[0])
	require.ErrorIs(t, err, types.ErrAgentAlreadyAuthorized)
	id, err = authorize(nodes[1])
	require.NoError(t, err)
	require.Equal(t, uint64(2), id)
	_, err = authorize(nodes[2])
	require.ErrorIs(t, err, types.ErrTooManyVotingAgents)

	require.ErrorIs(t, revoke(other, nodes[0]), types.ErrNotGrantOwner)
	require.ErrorIs(t, revoke(operator, nodes[3]), types.ErrGrantNotFound)
	require.NoError(t, revoke(operator, nodes[0]))
	require.ErrorIs(t, revoke(operator, nodes[0]), types.ErrGrantAlreadyDisabled)

	// The revoke freed a slot; the revoked node can be authorised again as a
	// new grant.
	id, err = authorize(nodes[0])
	require.NoError(t, err)
	require.Equal(t, uint64(3), id)

	authorized := eventsOf(ctx, types.EventTypeVotingAgentAuthorized)
	require.Len(t, authorized, 3)
	require.Equal(t, nodes[0], attr(t, authorized[0], types.AttributeKeyNode))
	require.Equal(t, operator, attr(t, authorized[0], types.AttributeKeyOperator))
	require.Equal(t, "1", attr(t, authorized[0], types.AttributeKeyGrantID))
	revoked := eventsOf(ctx, types.EventTypeVotingAgentRevoked)
	require.Len(t, revoked, 1)
	require.Equal(t, "1", attr(t, revoked[0], types.AttributeKeyGrantID))

	q := queryServer(vf.Fixture)
	got, err := q.VotingAgent(ctx, &types.QueryVotingAgentRequest{Node: nodes[0]})
	require.NoError(t, err)
	require.Equal(t, uint64(3), got.Grant.GrantId)
	_, err = q.VotingAgent(ctx, &types.QueryVotingAgentRequest{Node: nodes[2]})
	require.ErrorIs(t, err, types.ErrGrantNotFound)
	all, err := q.VotingAgents(ctx, &types.QueryVotingAgentsRequest{Operator: operator})
	require.NoError(t, err)
	require.Len(t, all.Grants, 3)
	require.Equal(t, types.GrantDisabled, all.Grants[0].Status)
	require.Equal(t, int64(9_400_001), all.Grants[0].RevokedHeight)
	require.Equal(t, types.GrantActive, all.Grants[2].Status)
	require.NoError(t, vf.Keeper.CheckInvariants(ctx))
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

	key := collections.Join3("network", day(t, voteDate), a.operator)
	got, err := vf.Keeper.Votes.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, types.Vote{DistributionType: "network", Day: day(t, voteDate), Operator: a.operator, Agent: a.agent,
		Round: 1, Root: first.Root, AlgorithmVersion: 1, Implementation: first.Implementation,
		Height: 9_400_001, Time: at(t, "2026-11-15T00:00:02Z"), GrantId: a.grant}, got)
	summary, err := vf.Keeper.RootSummaries.Get(ctx, collections.Join4("network", day(t, voteDate), uint32(1), first.Root))
	require.NoError(t, err)
	require.Equal(t, first.StoredSummary(), summary.Summary)
	require.Equal(t, first.RewardsRoot, summary.RewardsRoot)

	votes := eventsOf(ctx, types.EventTypeVote)
	require.Len(t, votes, 2)
	require.Equal(t, hex.EncodeToString(first.Root), attr(t, votes[0], types.AttributeKeyRoot))
	require.Equal(t, "", attr(t, votes[0], types.AttributeKeyPreviousRoot))
	require.Equal(t, "nodelabs.distributor", attr(t, votes[0], types.AttributeKeyImplementationID))
	require.Equal(t, "1.2.3", attr(t, votes[0], types.AttributeKeyImplementationVersion))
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
	sums, err := q.RootSummaries(ctx, &types.QueryRootSummariesRequest{DistributionType: "network", Day: voteDate})
	require.NoError(t, err)
	require.Equal(t, uint32(1), sums.Round)
	require.Len(t, sums.RootSummaries, 2, "the replaced root's summary stays")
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
	has, err := vf.Keeper.Votes.Has(ctx, collections.Join3("network", day(t, voteDate), a.operator))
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
	_, err := vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: revoked.operator, Node: revoked.agent})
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
		m := votetest.New(a.agent, "staking", voteDate, 1, 1, voteSnapshot, "s")
		m.Summary.RewardTypeTotals = []types.RewardTypeAmount{{RewardType: "staking.standard", Amount: standard}, {RewardType: "staking.extended", Amount: extended}}
		m.Summary.TotalAmount = standard.Add(extended)
		return votetest.Seal(m, voteChain, 1)
	}
	stakingAlloc := distributionOf(t, vf.Fixture, "staking", voteDate).Allocation
	half := stakingAlloc.QuoRaw(2)
	networkAlloc := distributionOf(t, vf.Fixture, "network", voteDate).Allocation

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
		"no grant":            {revoked.vote("x"), types.ErrNotVotingAgent},
		"never authorised":    {voter{agent: sample.AccAddress()}.vote("x"), types.ErrNotVotingAgent},
		"node not active":     {gone.vote("x"), types.ErrNodeNotActive},
		"unknown type":        {resealed(func(m *types.MsgVote) { m.DistributionType = "nosuch" }), types.ErrUnknownDistributionType},
		"no distribution":     {resealed(func(m *types.MsgVote) { m.Day = "2026-11-20" }), types.ErrDistributionNotFound},
		"waiting":             {resealed(func(m *types.MsgVote) { m.Day = "2026-11-10" }), types.ErrDistributionNotVoting},
		"stale":               {resealed(func(m *types.MsgVote) { m.Day = "2026-11-11" }), types.ErrDistributionNotVoting},
		"approved":            {resealed(func(m *types.MsgVote) { m.Day = "2026-11-12" }), types.ErrDistributionApproved},
		"round ahead":         {resealed(func(m *types.MsgVote) { m.Round = 2 }), types.ErrWrongRound},
		"round behind":        {resealed(func(m *types.MsgVote) { m.Round = 0 }), types.ErrWrongRound},
		"duplicate":           {a.vote("current"), types.ErrDuplicateVote},
		"malformed root":      {sealedThen(func(m *types.MsgVote) { m.Root = m.Root[:31] }), types.ErrInvalidVote},
		"short proof":         {sealedThen(func(m *types.MsgVote) { m.SummaryProof = m.SummaryProof[:1] }), types.ErrInvalidSummaryProof},
		"bad implementation":  {sealedThen(func(m *types.MsgVote) { m.Implementation.Id = "Bad Id" }), types.ErrInvalidImplementation},
		"bad input hash":      {sealedThen(func(m *types.MsgVote) { m.Summary.InputHash = nil }), types.ErrInvalidVote},
		"too many extra":      {sealedThen(func(m *types.MsgVote) { m.Summary.ExtraLeafCount = types.MaxExtraLeafCount + 1 }), types.ErrInvalidVote},
		"duplicate total ids": {sealedThen(func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "network.node.trust" }), types.ErrInvalidVote},
	}
	handlerOnly := map[string]struct {
		msg  *types.MsgVote
		want error
	}{
		"inactive version":    {resealed(func(m *types.MsgVote) { m.AlgorithmVersion = 2 }), types.ErrWrongAlgorithmVersion},
		"tampered aunt":       {sealedThen(func(m *types.MsgVote) { m.SummaryProof[0] = votetest.Word("other") }), types.ErrRootMismatch},
		"tampered summary":    {sealedThen(func(m *types.MsgVote) { m.Summary.RewardCount++ }), types.ErrRootMismatch},
		"other chain":         {votetest.Seal(a.vote("c"), "other-chain", 3), types.ErrRootMismatch},
		"totals do not add":   {resealed(func(m *types.MsgVote) { m.Summary.TotalAmount = math.NewInt(999) }), types.ErrSummaryTotalsMismatch},
		"unknown reward type": {resealed(func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "network.node.none" }), types.ErrUnknownRewardType},
		"other type's reward": {resealed(func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "staking.standard" }), types.ErrUnknownRewardType},
		"over allocation": {resealed(func(m *types.MsgVote) {
			m.Summary.RewardTypeTotals = []types.RewardTypeAmount{{RewardType: "network.node.trust", Amount: networkAlloc.AddRaw(1)}}
			m.Summary.TotalAmount = networkAlloc.AddRaw(1)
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
		m.Summary.TotalAmount = networkAlloc
	}))
	require.NoError(t, err)
}

// Admission counts an agent's votes per distribution and round, up to
// vote_limit_per_round; a refused vote uses none, and a use stays when the
// handler then fails. Only votes are admitted.
func TestVoteAdmissionAllowance(t *testing.T) {
	vf := newVotingFixture(t)
	a := vf.newVoter(t)
	p, err := vf.Keeper.Params.Get(vf.Ctx)
	require.NoError(t, err)
	p.VoteLimitPerRound = 2
	require.NoError(t, vf.Keeper.Params.Set(vf.Ctx, p))
	used := func() uint32 {
		res, err := queryServer(vf.Fixture).VoteAllowance(vf.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Day: voteDate, Agent: a.agent})
		require.NoError(t, err)
		require.Equal(t, uint32(2), res.Limit)
		return res.Used
	}

	first := a.vote("one")
	require.NoError(t, vf.Keeper.AdmitFeeExempt(vf.Ctx, first))
	_, err = vf.ms.Vote(vf.Ctx, first)
	require.NoError(t, err)
	require.Equal(t, uint32(1), used())

	// The same vote again: refused at admission, nothing used.
	require.ErrorIs(t, vf.Keeper.AdmitFeeExempt(vf.Ctx, a.vote("one")), types.ErrDuplicateVote)
	require.Equal(t, uint32(1), used())

	// Admitted, then refused by the handler: the use stays.
	bad := a.vote("two")
	bad.SummaryProof[0] = votetest.Word("tampered")
	require.NoError(t, vf.Keeper.AdmitFeeExempt(vf.Ctx, bad))
	_, err = vf.ms.Vote(vf.Ctx, bad)
	require.ErrorIs(t, err, types.ErrRootMismatch)
	require.Equal(t, uint32(2), used())

	require.ErrorIs(t, vf.Keeper.AdmitFeeExempt(vf.Ctx, a.vote("three")), types.ErrVoteLimitReached)
	require.Equal(t, uint32(2), used())
	// A vote that pays skips admission and is not counted.
	_, err = vf.ms.Vote(vf.Ctx, a.vote("three"))
	require.NoError(t, err)
	require.Equal(t, uint32(2), used())

	send := &banktypes.MsgSend{FromAddress: a.agent, ToAddress: a.operator}
	require.ErrorIs(t, vf.Keeper.AdmitFeeExempt(vf.Ctx, send), types.ErrUnauthorized)
	require.NoError(t, vf.Keeper.CheckInvariants(vf.Ctx))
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
	gas(vf.newVoter(t)) // the first vote writes the root summary
	require.Equal(t, gas(a), gas(b))
}

func storeGasMeter() storetypes.GasMeter { return storetypes.NewInfiniteGasMeter() }

// Authorising and revoking cost the same gas however many grants the
// operator has had: the operator's ACTIVE grants (at most
// max_voting_agents) are counted from their own index, and a revoke tells a
// disabled grant from none by a keyed lookup.
func TestGrantGasIndependentOfEarlierGrants(t *testing.T) {
	type costs struct{ authorize, revoke, revokeUnknown, revokeDisabled uint64 }
	measure := func(earlier int) costs {
		vf := newVotingFixture(t)
		operator := sample.AccAddress()
		op := sdk.MustAccAddressFromBech32(operator)
		// earlier grants, each authorised and revoked.
		for range earlier {
			node := sample.AccAddress()
			vf.Network.Activate(sdk.MustAccAddressFromBech32(node), op)
			_, err := vf.ms.AuthorizeVotingAgent(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Node: node})
			require.NoError(t, err)
			_, err = vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: operator, Node: node})
			require.NoError(t, err)
		}
		// One node revoked before the measurement, for the disabled case.
		disabled := sample.AccAddress()
		vf.Network.Activate(sdk.MustAccAddressFromBech32(disabled), op)
		_, err := vf.ms.AuthorizeVotingAgent(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Node: disabled})
		require.NoError(t, err)
		_, err = vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: operator, Node: disabled})
		require.NoError(t, err)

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
			_, err := vf.ms.AuthorizeVotingAgent(ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Node: node})
			return err
		}, nil)
		c.revoke = gas(func(ctx sdk.Context) error {
			_, err := vf.ms.RevokeVotingAgent(ctx, &types.MsgRevokeVotingAgent{Operator: operator, Node: node})
			return err
		}, nil)
		c.revokeUnknown = gas(func(ctx sdk.Context) error {
			_, err := vf.ms.RevokeVotingAgent(ctx, &types.MsgRevokeVotingAgent{Operator: operator, Node: sample.AccAddress()})
			return err
		}, types.ErrGrantNotFound)
		c.revokeDisabled = gas(func(ctx sdk.Context) error {
			_, err := vf.ms.RevokeVotingAgent(ctx, &types.MsgRevokeVotingAgent{Operator: operator, Node: disabled})
			return err
		}, types.ErrGrantAlreadyDisabled)
		require.NoError(t, vf.Keeper.CheckInvariants(vf.Ctx))
		return c
	}
	none, many := measure(0), measure(200)
	t.Logf("store gas with 0 earlier grants %+v; with 200 %+v", none, many)
	// Grant ids grow with the earlier grants, and a larger id is a longer
	// varint in the records and keys written; allow for those bytes only.
	const slack = 200
	for _, c := range []struct {
		name string
		a, b uint64
	}{{"authorize", none.authorize, many.authorize}, {"revoke", none.revoke, many.revoke},
		{"revoke of a node never authorised", none.revokeUnknown, many.revokeUnknown},
		{"revoke of a disabled grant", none.revokeDisabled, many.revokeDisabled}} {
		require.InDelta(t, float64(c.a), float64(c.b), slack, c.name)
	}
}
