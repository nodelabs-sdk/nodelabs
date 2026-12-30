package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/bech32"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// badAddresses are addresses a query refuses: empty, not bech32, and an
// account address under another chain's prefix.
func badAddresses(t *testing.T) map[string]string {
	t.Helper()
	other, err := bech32.ConvertAndEncode("osmo", sdk.MustAccAddressFromBech32(sample.AccAddress()))
	require.NoError(t, err)
	return map[string]string{"empty": "", "garbage": "not-an-address", "other prefix": other}
}

// Each query that takes an address checks it first, with ErrInvalidAddress.
func TestQueriesRefuseInvalidAddresses(t *testing.T) {
	vf := newVotingFixture(t)
	q := queryServer(vf.Fixture)
	for name, addr := range badAddresses(t) {
		t.Run(name, func(t *testing.T) {
			_, err := q.VotingAgent(vf.Ctx, &types.QueryVotingAgentRequest{Agent: addr})
			requireRegistered(t, err, types.ErrInvalidAddress)
			_, err = q.VotingAgents(vf.Ctx, &types.QueryVotingAgentsRequest{Operator: addr})
			requireRegistered(t, err, types.ErrInvalidAddress)
			_, err = q.Vote(vf.Ctx, &types.QueryVoteRequest{DistributionType: "network", Date: voteDate, Round: 1, Operator: addr})
			requireRegistered(t, err, types.ErrInvalidAddress)
			_, err = q.VoteAllowance(vf.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Date: voteDate, Agent: addr})
			requireRegistered(t, err, types.ErrInvalidAddress)
			_, err = q.GranteeGrants(vf.Ctx, &types.QueryGranteeGrantsRequest{Grantee: addr})
			requireRegistered(t, err, types.ErrInvalidAddress)

			// With another parameter wrong too, the address is still the
			// error: it is checked first. VotingAgent and VotingAgents take
			// nothing else.
			_, err = q.Vote(vf.Ctx, &types.QueryVoteRequest{DistributionType: "nothing", Date: "14 Nov", Round: 99, Operator: addr})
			requireRegistered(t, err, types.ErrInvalidAddress)
			_, err = q.VoteAllowance(vf.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "nothing", Date: "14 Nov", Agent: addr})
			requireRegistered(t, err, types.ErrInvalidAddress)
			_, err = q.GranteeGrants(vf.Ctx, &types.QueryGranteeGrantsRequest{Grantee: addr, Pagination: &query.PageRequest{Limit: 1 << 20}})
			requireRegistered(t, err, types.ErrInvalidAddress)
		})
	}
	// The page alone is refused with ErrPageTooLarge.
	_, err := q.GranteeGrants(vf.Ctx, &types.QueryGranteeGrantsRequest{Grantee: sample.AccAddress(), Pagination: &query.PageRequest{Limit: 1 << 20}})
	require.ErrorIs(t, err, types.ErrPageTooLarge)
}

// VotingAgents lists every agent of an operator, with no paging, from none
// to the most an operator can have.
func TestVotingAgentsEveryAgent(t *testing.T) {
	vf := newVotingFixture(t)
	vf.setAgentParams(t, func(a *types.VotingAgentParams) {
		a.MaxPerOperator = 50
		a.MaxChangesPerDay = 1000
	})
	q := queryServer(vf.Fixture)
	operator := sample.AccAddress()
	count := func() int {
		res, err := q.VotingAgents(vf.Ctx, &types.QueryVotingAgentsRequest{Operator: operator})
		require.NoError(t, err)
		for _, a := range res.VotingAgents {
			require.Equal(t, operator, a.Operator)
		}
		return len(res.VotingAgents)
	}
	require.Zero(t, count())
	for i := 1; i <= 50; i++ {
		agent := sample.AccAddress()
		vf.Network.Activate(sdk.MustAccAddressFromBech32(agent), sdk.MustAccAddressFromBech32(operator))
		_, err := vf.ms.AuthorizeVotingAgent(vf.Ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: agent})
		require.NoError(t, err)
		if i == 1 || i == 50 {
			require.Equal(t, i, count())
		}
	}
}

// VoteAllowance gives the type, date, round, agent, operator, the votes
// used and the limit; it refuses an agent that is not a voting agent, a node
// that is not active and a date that is not voting, and counts a new round
// from zero.
func TestVoteAllowanceCases(t *testing.T) {
	vf := newVotingFixture(t)
	vf.setAgentParams(t, func(a *types.VotingAgentParams) { a.MaxVotesPerRound = 2 })
	a := vf.newVoter(t)
	q := queryServer(vf.Fixture)
	allowance := func(agent string) (*types.QueryVoteAllowanceResponse, error) {
		return q.VoteAllowance(vf.Ctx, &types.QueryVoteAllowanceRequest{DistributionType: "network", Date: voteDate, Agent: agent})
	}

	res, err := allowance(a.agent)
	require.NoError(t, err)
	require.Equal(t, &types.QueryVoteAllowanceResponse{DistributionType: "network", Date: voteDate, Round: 1,
		Agent: a.agent, Operator: a.operator, VoteCount: 0, VoteLimit: 2}, res, "none used")
	for i, label := range []string{"one", "two"} {
		_, err = vf.ms.Vote(vf.Ctx, a.vote(label))
		require.NoError(t, err)
		res, err = allowance(a.agent)
		require.NoError(t, err)
		require.Equal(t, uint32(i+1), res.VoteCount, "some, then all used")
	}

	// A new round counts from zero.
	d := distributionOf(t, vf.Fixture, "network", voteDate)
	day, err := types.DayFromDate(voteDate)
	require.NoError(t, err)
	d.Round = 2
	require.NoError(t, vf.Keeper.Distributions.Set(vf.Ctx, collections.Join("network", day), d))
	res, err = allowance(a.agent)
	require.NoError(t, err)
	require.Equal(t, uint32(2), res.Round)
	require.Zero(t, res.VoteCount)

	// Every status but VOTING is refused.
	for _, s := range []types.DistributionStatus{types.StatusWaiting, types.StatusApproved, types.StatusStale, types.StatusFinalized, types.StatusClosed} {
		other := d
		other.Status = s
		require.NoError(t, vf.Keeper.Distributions.Set(vf.Ctx, collections.Join("network", day), other))
		_, err = allowance(a.agent)
		requireRegistered(t, err, types.ErrDistributionNotVoting)
	}
	require.NoError(t, vf.Keeper.Distributions.Set(vf.Ctx, collections.Join("network", day), d))

	// A node that is no longer active, and an agent that is revoked.
	vf.Network.Deactivate(sdk.MustAccAddressFromBech32(a.agent))
	_, err = allowance(a.agent)
	requireRegistered(t, err, types.ErrNodeNotActive)
	vf.Network.Activate(sdk.MustAccAddressFromBech32(a.agent), sdk.MustAccAddressFromBech32(a.operator))
	_, err = vf.ms.RevokeVotingAgent(vf.Ctx, &types.MsgRevokeVotingAgent{Operator: a.operator, Agent: a.agent})
	require.NoError(t, err)
	_, err = allowance(a.agent)
	requireRegistered(t, err, types.ErrVotingAgentNotFound)
	_, err = allowance(sample.AccAddress())
	requireRegistered(t, err, types.ErrVotingAgentNotFound)
}

// DistributionRound gives NotFound for an opened round with no record, as
// for a round not yet opened, and refuses round 0.
func TestDistributionRoundMissingRecord(t *testing.T) {
	vf := newVotingFixture(t)
	q := queryServer(vf.Fixture)
	get := func(round uint32) error {
		_, err := q.DistributionRound(vf.Ctx, &types.QueryDistributionRoundRequest{DistributionType: "network", Date: voteDate, Round: round})
		return err
	}
	require.NoError(t, get(1))
	require.Equal(t, codes.NotFound, status.Code(get(2)), "not yet opened")
	requireRegistered(t, get(0), sdkerrors.ErrInvalidRequest)
	day, err := types.DayFromDate(voteDate)
	require.NoError(t, err)
	require.NoError(t, vf.Keeper.DistributionRounds.Remove(vf.Ctx, collections.Join3("network", day, uint32(1))))
	require.Equal(t, codes.NotFound, status.Code(get(1)), "no record")
}

// A message with a date refuses a malformed one with ErrInvalidDate.
func TestMessagesRefuseMalformedDates(t *testing.T) {
	signer := sample.AccAddress()
	for _, bad := range []string{"", "2026-11-31", "2026/11/14", "14-11-2026", "2026-11-14T00:00:00Z"} {
		msgs := map[string]sdk.Msg{
			"vote":           &types.MsgVote{Agent: signer, DistributionType: "network", Date: bad},
			"file challenge": &types.MsgFileChallenge{Challenger: signer, Date: bad},
			"extend":         &types.MsgExtendChallengePeriod{Signer: signer, Date: bad},
			"reset":          &types.MsgResetDistribution{Signer: signer, DistributionType: "network", Date: bad},
		}
		for name, m := range msgs {
			err := m.(sdk.HasValidateBasic).ValidateBasic()
			require.ErrorIs(t, err, types.ErrInvalidDate, "%s %q", name, bad)
		}
	}
}

// An open round nobody has voted in: Votes, CandidateRoots and RootTallies
// each answer with the type, date and round and an empty list, not an
// error.
func TestVotingQueriesOfARoundWithNoVotes(t *testing.T) {
	vf := newVotingFixture(t)
	q := queryServer(vf.Fixture)
	d := distributionOf(t, vf.Fixture, "network", voteDate)
	require.Equal(t, types.StatusVoting, d.Status)
	require.Equal(t, uint32(1), d.Round)
	n, err := vf.Keeper.Votes.Iterate(vf.Ctx, nil)
	require.NoError(t, err)
	require.False(t, n.Valid(), "nobody has voted")
	require.NoError(t, n.Close())

	votes, err := q.Votes(vf.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: voteDate, Round: 1})
	require.NoError(t, err)
	require.Equal(t, "network", votes.DistributionType)
	require.Equal(t, voteDate, votes.Date)
	require.Equal(t, uint32(1), votes.Round)
	require.Empty(t, votes.Votes)
	roots, err := q.CandidateRoots(vf.Ctx, &types.QueryCandidateRootsRequest{DistributionType: "network", Date: voteDate, Round: 1})
	require.NoError(t, err)
	require.Equal(t, uint32(1), roots.Round)
	require.Empty(t, roots.CandidateRoots)
	tallies, err := q.RootTallies(vf.Ctx, &types.QueryRootTalliesRequest{DistributionType: "network", Date: voteDate, Round: 1})
	require.NoError(t, err)
	require.Equal(t, uint32(1), tallies.Round)
	require.Empty(t, tallies.RootTallies)
}
