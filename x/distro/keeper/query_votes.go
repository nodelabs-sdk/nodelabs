package keeper

import (
	"bytes"
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// VotingAgent returns a voting agent and its operator, or
// ErrVotingAgentNotFound.
func (q Querier) VotingAgent(ctx context.Context, req *types.QueryVotingAgentRequest) (*types.QueryVotingAgentResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	g, err := q.Keeper.VotingAgents.Get(ctx, req.Agent)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrVotingAgentNotFound.Wrapf("agent %s is not a voting agent", req.Agent)
	}
	if err != nil {
		return nil, err
	}
	return &types.QueryVotingAgentResponse{VotingAgent: g}, nil
}

// VotingAgents returns an operator's voting agents, in agent order.
func (q Querier) VotingAgents(ctx context.Context, req *types.QueryVotingAgentsRequest) (*types.QueryVotingAgentsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := types.ValidateAddress("operator", req.Operator); err != nil {
		return nil, err
	}
	agents, page, err := query.CollectionPaginate(ctx, q.AgentsByOperator, req.Pagination,
		func(key collections.Pair[string, string], _ collections.NoValue) (types.VotingAgent, error) {
			return q.Keeper.VotingAgents.Get(ctx, key.K2())
		}, query.WithCollectionPaginationPairPrefix[string, string](req.Operator))
	if err != nil {
		return nil, err
	}
	return &types.QueryVotingAgentsResponse{VotingAgents: agents, Pagination: page}, nil
}

// AgentChanges returns how many authorize and revoke messages an operator
// has sent on the UTC day of the block, paid or not, and the daily limit
// (D-142).
func (q Querier) AgentChanges(ctx context.Context, req *types.QueryAgentChangesRequest) (*types.QueryAgentChangesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := types.ValidateAddress("operator", req.Operator); err != nil {
		return nil, err
	}
	used, err := q.agentChangesUsed(ctx, req.Operator)
	if err != nil {
		return nil, err
	}
	p, err := q.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	return &types.QueryAgentChangesResponse{Used: used, Limit: p.Voting.Agents.MaxChangesPerDay}, nil
}

// queryDistribution returns the distribution a request names by type and
// YYYY-MM-DD date.
func (q Querier) queryDistribution(ctx context.Context, typ, date string) (types.Distribution, uint32, error) {
	day, err := types.DayFromDate(date)
	if err != nil {
		return types.Distribution{}, 0, err
	}
	d, err := q.Keeper.Distributions.Get(ctx, collections.Join(typ, day))
	if errors.Is(err, collections.ErrNotFound) {
		return d, day, types.ErrDistributionNotFound.Wrapf("%s %s", typ, date)
	}
	return d, day, err
}

// Vote returns an operator's latest vote in a round of a distribution, the
// current round when none is given (D-168), and whether that round is stale
// or was reset. A vote in the current round counts at a tally whatever
// happened to its agent since (D-221). An unknown distribution is
// ErrDistributionNotFound; once pruning of its votes has started, finished
// or not, it fails with ErrRecordsPruned, whether or not pruning is on now
// (recordsPruned, D-222); a round the operator has not voted in is a gRPC
// NotFound of its own.
func (q Querier) Vote(ctx context.Context, req *types.QueryVoteRequest) (*types.QueryVoteResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	round := req.Round
	if round == 0 {
		round = d.Round
	}
	if round > d.Round {
		return nil, status.Errorf(codes.NotFound, "%s %s is in round %d, not yet in round %d", req.DistributionType, req.Day, d.Round, round)
	}
	if err := q.recordsPruned(ctx, req.DistributionType, req.Day, day, votesKind); err != nil {
		return nil, err
	}
	v, err := q.Keeper.Votes.Get(ctx, collections.Join4(req.DistributionType, day, round, req.Operator))
	if errors.Is(err, collections.ErrNotFound) {
		return nil, status.Errorf(codes.NotFound, "operator %s has not voted on %s %s in round %d", req.Operator, req.DistributionType, req.Day, round)
	}
	if err != nil {
		return nil, err
	}
	resp := &types.QueryVoteResponse{Vote: v, CurrentRound: d.Round, Round: round}
	resp.Stale = round == d.Round && d.Status == types.StatusStale
	if round < d.Round {
		resp.Reset_ = true // a new round opens only after a reset
	} else {
		r, err := q.Keeper.DistributionRounds.Get(ctx, collections.Join3(req.DistributionType, day, round))
		switch {
		case err == nil:
			resp.Reset_ = r.ResetHeight != 0
		case !errors.Is(err, collections.ErrNotFound):
			return nil, err
		}
	}
	return resp, nil
}

// The kinds of a distribution's records recordsPruned checks.
const (
	votesKind        = "votes"
	voteCountersKind = "vote counters"
)

// recordsPruned fails with ErrRecordsPruned once pruning of a distribution's
// votes, or of its vote counters, has started, finished or not, by its
// DistributionPruning record (Technical reference 8.6, D-222). It does not
// look at whether pruning is on: a query never answers from records that may
// be missing. A finalized date pruning has not reached keeps its records and
// answers from them.
func (q Querier) recordsPruned(ctx context.Context, typeID, date string, day uint32, kind string) error {
	pick := func(p types.DistributionPruning) *types.PruningProgress { return p.Votes }
	if kind == voteCountersKind {
		pick = func(p types.DistributionPruning) *types.PruningProgress { return p.VoteCounters }
	}
	started, err := q.Keeper.pruningStarted(ctx, collections.Join(typeID, day), pick)
	if err != nil {
		return err
	}
	if started {
		return types.ErrRecordsPruned.Wrapf("the %s of %s %s have been pruned", kind, typeID, date)
	}
	return nil
}

// Votes returns a distribution's vote records in (round, operator) order,
// every round's when round is 0 (D-168), filtered by root and
// implementation id when given. A round given selects its range of keys.
// Once pruning of its votes has started, finished or not, it fails with
// ErrRecordsPruned rather than answer from the records pruning has left
// (recordsPruned).
func (q Querier) Votes(ctx context.Context, req *types.QueryVotesRequest) (*types.QueryVotesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	_, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	if err := q.recordsPruned(ctx, req.DistributionType, req.Day, day, votesKind); err != nil {
		return nil, err
	}
	filter := func(_ collections.Quad[string, uint32, uint32, string], v types.Vote) (bool, error) {
		return (len(req.Root) == 0 || bytes.Equal(v.Root, req.Root)) &&
			(req.ImplementationId == "" || v.Implementation.Id == req.ImplementationId), nil
	}
	prefix := collections.QuadSuperPrefix[string, uint32, uint32, string](req.DistributionType, day)
	if req.Round != 0 {
		prefix = collections.QuadSuperPrefix3[string, uint32, uint32, string](req.DistributionType, day, req.Round)
	}
	votes, page, err := query.CollectionFilteredPaginate(ctx, q.Keeper.Votes, req.Pagination, filter,
		func(_ collections.Quad[string, uint32, uint32, string], v types.Vote) (types.Vote, error) {
			return v, nil
		},
		withPrefix(prefix))
	if err != nil {
		return nil, err
	}
	return &types.QueryVotesResponse{Votes: votes, Pagination: page}, nil
}

// VotedRoots returns the roots voted for in a round of a distribution, with
// their summaries, its current round when none is given, in root order.
func (q Querier) VotedRoots(ctx context.Context, req *types.QueryVotedRootsRequest) (*types.QueryVotedRootsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	round := req.Round
	if round == 0 {
		round = d.Round
	}
	voted, page, err := query.CollectionPaginate(ctx, q.Keeper.VotedRoots, req.Pagination,
		func(_ collections.Quad[string, uint32, uint32, []byte], r types.VotedRoot) (types.VotedRoot, error) {
			return r, nil
		},
		withPrefix(collections.QuadSuperPrefix3[string, uint32, uint32, []byte](req.DistributionType, day, round)))
	if err != nil {
		return nil, err
	}
	return &types.QueryVotedRootsResponse{Round: round, VotedRoots: voted, Pagination: page}, nil
}

// VoteAllowance returns how much of its allowance an agent has used on a
// distribution in its current round, zero-fee and paid votes together, and
// the limit (D-20, D-142). Once pruning of its vote counters has started,
// finished or not, it fails with ErrRecordsPruned (recordsPruned).
func (q Querier) VoteAllowance(ctx context.Context, req *types.QueryVoteAllowanceRequest) (*types.QueryVoteAllowanceResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	if err := q.recordsPruned(ctx, req.DistributionType, req.Day, day, voteCountersKind); err != nil {
		return nil, err
	}
	p, err := q.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	c, err := q.VoteCounters.Get(ctx, collections.Join4(req.DistributionType, day, d.Round, req.Agent))
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	return &types.QueryVoteAllowanceResponse{Round: d.Round, Used: c.Used, Limit: p.Voting.Agents.MaxVotesPerRound}, nil
}

// withPrefix limits a paginated query to the keys under a partial key.
func withPrefix[K any](prefix K) func(*query.CollectionsPaginateOptions[K]) {
	return func(o *query.CollectionsPaginateOptions[K]) { o.Prefix = &prefix }
}

// RootTallies returns a round's root tallies from its latest tally, in root
// order, as RootTallyItem entries under the distribution's type, date and
// round, for the distribution's current round when none is given. A round
// not yet tallied has none, and a root whose votes have no weight in any
// enabled group is not listed. A round the distribution has not opened is a
// gRPC NotFound.
func (q Querier) RootTallies(ctx context.Context, req *types.QueryRootTalliesRequest) (*types.QueryRootTalliesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	round := req.Round
	if round == 0 {
		round = d.Round
	}
	if round > d.Round {
		return nil, status.Errorf(codes.NotFound, "%s %s is in round %d, not yet in round %d", req.DistributionType, req.Day, d.Round, round)
	}
	items, page, err := query.CollectionPaginate(ctx, q.Keeper.RootTallies, req.Pagination,
		func(_ collections.Quad[string, uint32, uint32, []byte], t types.RootTally) (types.RootTallyItem, error) {
			return rootTallyItem(t), nil
		},
		withPrefix(collections.QuadSuperPrefix3[string, uint32, uint32, []byte](req.DistributionType, day, round)))
	if err != nil {
		return nil, err
	}
	return &types.QueryRootTalliesResponse{
		DistributionType: req.DistributionType, Day: day, Round: round, RootTallies: items, Pagination: page,
	}, nil
}

// rootTallyItem is a root tally without its type, date and round.
func rootTallyItem(t types.RootTally) types.RootTallyItem {
	return types.RootTallyItem{
		Root: t.Root, VoteCount: t.VoteCount, LicenseWeight: t.LicenseWeight, ValidatorWeight: t.ValidatorWeight,
		StakeholderWeight: t.StakeholderWeight, TrustedOperatorWeight: t.TrustedOperatorWeight,
	}
}

// Tally returns a round's latest tally, null while the round is open and
// not yet tallied, with the approved root's root tally, null when it
// approved none. An unknown distribution is ErrDistributionNotFound, round 0
// is ErrInvalidRequest, and a round the distribution has not opened is a
// gRPC NotFound.
func (q Querier) Tally(ctx context.Context, req *types.QueryTallyRequest) (*types.QueryTallyResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	if req.Round == 0 {
		return nil, sdkerrors.ErrInvalidRequest.Wrap("round is counted from 1")
	}
	if req.Round > d.Round {
		return nil, status.Errorf(codes.NotFound, "%s %s is in round %d, not yet in round %d", req.DistributionType, req.Day, d.Round, req.Round)
	}
	res := &types.QueryTallyResponse{}
	t, err := q.Keeper.Tallies.Get(ctx, collections.Join3(req.DistributionType, day, req.Round))
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return res, nil
	case err != nil:
		return nil, err
	}
	res.Tally = &t
	if !t.Approved {
		return res, nil
	}
	rt, err := q.Keeper.RootTallies.Get(ctx, collections.Join4(req.DistributionType, day, req.Round, t.ApprovedRoot))
	switch {
	case errors.Is(err, collections.ErrNotFound):
		// The invariant reports an approved tally without it.
	case err != nil:
		return nil, err
	default:
		res.ApprovedRootTally = &rt
	}
	return res, nil
}

// DistributionRounds returns a distribution's round records in round order.
func (q Querier) DistributionRounds(ctx context.Context, req *types.QueryDistributionRoundsRequest) (*types.QueryDistributionRoundsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	_, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	rounds := []types.DistributionRound{}
	err = q.Keeper.DistributionRounds.Walk(ctx, collections.NewSuperPrefixedTripleRange[string, uint32, uint32](req.DistributionType, day),
		func(_ collections.Triple[string, uint32, uint32], r types.DistributionRound) (bool, error) {
			rounds = append(rounds, r)
			return false, nil
		})
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionRoundsResponse{Rounds: rounds}, nil
}
