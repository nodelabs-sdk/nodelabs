package keeper

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// VotingAgent returns a voting agent and its operator, or
// ErrVotingAgentNotFound. A malformed address is ErrInvalidAddress, so it is
// never taken for a node that is not a voting agent.
func (q Querier) VotingAgent(ctx context.Context, req *types.QueryVotingAgentRequest) (*types.QueryVotingAgentResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := types.ValidateAddress("agent", req.Agent); err != nil {
		return nil, err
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

// VotingAgents returns all of an operator's voting agents, in agent order.
// It is not paginated: an operator has at most
// voting.agents.max_per_operator of them.
func (q Querier) VotingAgents(ctx context.Context, req *types.QueryVotingAgentsRequest) (*types.QueryVotingAgentsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := types.ValidateAddress("operator", req.Operator); err != nil {
		return nil, err
	}
	agents := []types.VotingAgent{}
	err := q.AgentsByOperator.Walk(ctx, collections.NewPrefixedPairRange[string, string](req.Operator),
		func(key collections.Pair[string, string]) (bool, error) {
			g, err := q.Keeper.VotingAgents.Get(ctx, key.K2())
			if err != nil {
				return true, err
			}
			agents = append(agents, g)
			return false, nil
		})
	if err != nil {
		return nil, err
	}
	return &types.QueryVotingAgentsResponse{VotingAgents: agents}, nil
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

// openedRound returns the distribution and day a request names, after
// checking its round: 0 is ErrInvalidRequest, and a round the distribution
// has not opened is a gRPC NotFound.
func (q Querier) openedRound(ctx context.Context, typ, date string, round uint32) (types.Distribution, uint32, error) {
	d, day, err := q.queryDistribution(ctx, typ, date)
	if err != nil {
		return d, day, err
	}
	if round == 0 {
		return d, day, sdkerrors.ErrInvalidRequest.Wrap("round is counted from 1")
	}
	if round > d.Round {
		return d, day, status.Errorf(codes.NotFound, "%s %s is in round %d, not yet in round %d", typ, date, d.Round, round)
	}
	return d, day, nil
}

// Vote returns an operator's latest vote in a round of a distribution. A
// vote in the current round counts at a tally whatever happened to its
// agent since (D-221). A malformed operator address is ErrInvalidAddress;
// an unknown distribution is ErrDistributionNotFound; round 0 is
// ErrInvalidRequest; once pruning of its votes has started, finished or
// not, it fails with ErrRecordsPruned, whether or not pruning is on now
// (votesPruned, D-222); a round not yet opened, or one the operator has
// not voted in, is a gRPC NotFound.
func (q Querier) Vote(ctx context.Context, req *types.QueryVoteRequest) (*types.QueryVoteResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := types.ValidateAddress("operator", req.Operator); err != nil {
		return nil, err
	}
	_, day, err := q.openedRound(ctx, req.DistributionType, req.Date, req.Round)
	if err != nil {
		return nil, err
	}
	if err := q.votesPruned(ctx, req.DistributionType, req.Date, day); err != nil {
		return nil, err
	}
	v, err := q.Keeper.Votes.Get(ctx, collections.Join4(req.DistributionType, day, req.Round, req.Operator))
	if errors.Is(err, collections.ErrNotFound) {
		return nil, status.Errorf(codes.NotFound, "operator %s has not voted on %s %s in round %d", req.Operator, req.DistributionType, req.Date, req.Round)
	}
	if err != nil {
		return nil, err
	}
	return &types.QueryVoteResponse{Vote: types.NewVoteView(v)}, nil
}

// votesPruned fails with ErrRecordsPruned once pruning of a distribution's
// votes has started, finished or not, by its DistributionPruning record
// (Technical reference 8.6, D-222). It does not look at whether pruning is
// on: a query never answers from records that may be missing. A finalized
// date pruning has not reached keeps its votes and answers from them. No
// query reads vote counters once they can be pruned: VoteAllowance answers
// only while a distribution is VOTING, and counters are pruned only once it
// is finalized.
func (q Querier) votesPruned(ctx context.Context, typeID, date string, day uint32) error {
	started, err := q.Keeper.pruningStarted(ctx, collections.Join(typeID, day),
		func(p types.DistributionPruning) *types.PruningProgress { return p.Votes })
	if err != nil {
		return err
	}
	if started {
		return types.ErrRecordsPruned.Wrapf("the votes of %s %s have been pruned", typeID, date)
	}
	return nil
}

// Votes returns a round's vote records in operator order, under the
// distribution's type, date and round. Round 0 is ErrInvalidRequest and a
// round not yet opened a gRPC NotFound. Once pruning of its votes has
// started, finished or not, it fails with ErrRecordsPruned rather than
// answer from the records pruning has left (votesPruned).
func (q Querier) Votes(ctx context.Context, req *types.QueryVotesRequest) (*types.QueryVotesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	pageReq, err := q.page(req.Pagination)
	if err != nil {
		return nil, err
	}
	_, day, err := q.openedRound(ctx, req.DistributionType, req.Date, req.Round)
	if err != nil {
		return nil, err
	}
	if err := q.votesPruned(ctx, req.DistributionType, req.Date, day); err != nil {
		return nil, err
	}
	votes, page, err := query.CollectionPaginate(ctx, q.Keeper.Votes, &pageReq,
		func(_ collections.Quad[string, uint32, uint32, string], v types.Vote) (types.VoteItem, error) {
			return types.NewVoteItem(v), nil
		},
		withPrefix(collections.QuadSuperPrefix3[string, uint32, uint32, string](req.DistributionType, day, req.Round)))
	if err != nil {
		return nil, err
	}
	return &types.QueryVotesResponse{
		DistributionType: req.DistributionType, Date: types.DateFromDay(day), Round: req.Round, Votes: votes, Pagination: page,
	}, nil
}

// CandidateRoots returns the roots voted for in a round of a distribution,
// each with its two halves and the summary its votes gave, in root order,
// under the distribution's type, date and round. Round 0 is
// ErrInvalidRequest and a round not yet opened a gRPC NotFound.
func (q Querier) CandidateRoots(ctx context.Context, req *types.QueryCandidateRootsRequest) (*types.QueryCandidateRootsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	pageReq, err := q.page(req.Pagination)
	if err != nil {
		return nil, err
	}
	_, day, err := q.openedRound(ctx, req.DistributionType, req.Date, req.Round)
	if err != nil {
		return nil, err
	}
	roots, page, err := query.CollectionPaginate(ctx, q.Keeper.CandidateRoots, &pageReq,
		func(_ collections.Quad[string, uint32, uint32, []byte], r types.CandidateRoot) (types.CandidateRootItem, error) {
			return types.NewCandidateRootItem(r), nil
		},
		withPrefix(collections.QuadSuperPrefix3[string, uint32, uint32, []byte](req.DistributionType, day, req.Round)))
	if err != nil {
		return nil, err
	}
	return &types.QueryCandidateRootsResponse{
		DistributionType: req.DistributionType, Date: types.DateFromDay(day), Round: req.Round, CandidateRoots: roots, Pagination: page,
	}, nil
}

// VoteAllowance returns how many votes an agent has used on a distribution
// in its current round, zero-fee and paid votes together, and the limit
// (D-20, D-142), with the agent's operator. It answers only while the agent
// can vote on the distribution, by the checks a vote goes through: a
// malformed address is ErrInvalidAddress, a node that is not a voting agent
// ErrVotingAgentNotFound, one whose node is not active under its operator
// ErrNodeNotActive, and a distribution not VOTING ErrDistributionNotVoting.
// An agent that has used every vote is not an error. Vote counters are
// pruned only once a distribution is finalized, which the status check has
// already refused, so it has no check for pruned records.
func (q Querier) VoteAllowance(ctx context.Context, req *types.QueryVoteAllowanceRequest) (*types.QueryVoteAllowanceResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := types.ValidateAddress("agent", req.Agent); err != nil {
		return nil, err
	}
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Date)
	if err != nil {
		return nil, err
	}
	g, err := q.Keeper.VotingAgents.Get(ctx, req.Agent)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrVotingAgentNotFound.Wrapf("agent %s is not a voting agent", req.Agent)
	}
	if err != nil {
		return nil, err
	}
	agent, err := sdk.AccAddressFromBech32(g.Agent)
	if err != nil {
		return nil, types.ErrRecordMismatch.Wrapf("voting agent %s: %s", req.Agent, err)
	}
	operator, err := sdk.AccAddressFromBech32(g.Operator)
	if err != nil {
		return nil, types.ErrRecordMismatch.Wrapf("voting agent %s operator: %s", req.Agent, err)
	}
	active, err := q.networkKeeper.IsActiveNodeOf(ctx, agent, operator)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, types.ErrNodeNotActive.Wrapf("node %s is not active under %s", req.Agent, g.Operator)
	}
	if d.Status != types.StatusVoting {
		return nil, types.ErrDistributionNotVoting.Wrapf("%s %s is %s", req.DistributionType, req.Date, d.Status.ShortName())
	}
	p, err := q.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	c, err := q.VoteCounters.Get(ctx, collections.Join4(req.DistributionType, day, d.Round, req.Agent))
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	return &types.QueryVoteAllowanceResponse{
		DistributionType: req.DistributionType,
		Date:             types.DateFromDay(day),
		Round:            d.Round,
		Agent:            req.Agent,
		Operator:         g.Operator,
		VoteCount:        c.Used,
		VoteLimit:        p.Voting.Agents.MaxVotesPerRound,
	}, nil
}

// withPrefix limits a paginated query to the keys under a partial key.
func withPrefix[K any](prefix K) func(*query.CollectionsPaginateOptions[K]) {
	return func(o *query.CollectionsPaginateOptions[K]) { o.Prefix = &prefix }
}

// RootTallies returns a round's root tallies from its latest tally, in root
// order, as RootTallyItem entries under the distribution's type, date and
// round. A round not yet tallied has none, and a root whose votes have no
// weight in any enabled group is not listed. Round 0 is ErrInvalidRequest
// and a round the distribution has not opened a gRPC NotFound.
func (q Querier) RootTallies(ctx context.Context, req *types.QueryRootTalliesRequest) (*types.QueryRootTalliesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	pageReq, err := q.page(req.Pagination)
	if err != nil {
		return nil, err
	}
	_, day, err := q.openedRound(ctx, req.DistributionType, req.Date, req.Round)
	if err != nil {
		return nil, err
	}
	items, page, err := query.CollectionPaginate(ctx, q.Keeper.RootTallies, &pageReq,
		func(_ collections.Quad[string, uint32, uint32, []byte], t types.RootTally) (types.RootTallyItem, error) {
			return types.NewRootTallyItem(t), nil
		},
		withPrefix(collections.QuadSuperPrefix3[string, uint32, uint32, []byte](req.DistributionType, day, req.Round)))
	if err != nil {
		return nil, err
	}
	return &types.QueryRootTalliesResponse{
		DistributionType: req.DistributionType, Date: types.DateFromDay(day), Round: req.Round, RootTallies: items, Pagination: page,
	}, nil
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
	_, day, err := q.openedRound(ctx, req.DistributionType, req.Date, req.Round)
	if err != nil {
		return nil, err
	}
	res := &types.QueryTallyResponse{}
	t, err := q.Keeper.Tallies.Get(ctx, collections.Join3(req.DistributionType, day, req.Round))
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return res, nil
	case err != nil:
		return nil, err
	}
	tv := types.NewTallyView(t)
	res.Tally = &tv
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
		rtv := types.NewRootTallyView(rt)
		res.ApprovedRootTally = &rtv
	}
	return res, nil
}

// DistributionRounds returns a distribution's round records in round order,
// each with its date as text. It is not paginated: a distribution has few
// rounds.
func (q Querier) DistributionRounds(ctx context.Context, req *types.QueryDistributionRoundsRequest) (*types.QueryDistributionRoundsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	_, day, err := q.queryDistribution(ctx, req.DistributionType, req.Date)
	if err != nil {
		return nil, err
	}
	rounds := []types.DistributionRoundView{}
	err = q.Keeper.DistributionRounds.Walk(ctx, collections.NewSuperPrefixedTripleRange[string, uint32, uint32](req.DistributionType, day),
		func(_ collections.Triple[string, uint32, uint32], r types.DistributionRound) (bool, error) {
			rounds = append(rounds, types.NewDistributionRoundView(r))
			return false, nil
		})
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionRoundsResponse{DistributionRounds: rounds}, nil
}

// DistributionRound returns one round record of a distribution, with its
// date as text. Round 0 is ErrInvalidRequest, and a round the distribution
// has not opened is a gRPC NotFound.
func (q Querier) DistributionRound(ctx context.Context, req *types.QueryDistributionRoundRequest) (*types.QueryDistributionRoundResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	_, day, err := q.openedRound(ctx, req.DistributionType, req.Date, req.Round)
	if err != nil {
		return nil, err
	}
	r, err := q.Keeper.DistributionRounds.Get(ctx, collections.Join3(req.DistributionType, day, req.Round))
	if errors.Is(err, collections.ErrNotFound) {
		return nil, status.Errorf(codes.NotFound, "%s %s has no record of round %d", req.DistributionType, req.Date, req.Round)
	}
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionRoundResponse{DistributionRound: types.NewDistributionRoundView(r)}, nil
}

// VoteSummary returns who voted for what in a round of a distribution: each
// root with at least one current vote, how many operators' votes are for it
// and which ones, in address order. Roots come by vote_count, highest first,
// then by root in byte order. It reads the round's votes once, every one
// whether or not it has weight, and is not paged: each operator has at most
// one vote in a round. An unknown distribution is ErrDistributionNotFound,
// round 0 ErrInvalidRequest and a round not yet opened a gRPC NotFound; once
// pruning of the distribution's votes has started it fails with
// ErrRecordsPruned, as Votes does (votesPruned). It stops when the caller
// gives up or the node's query gas limit is reached (boundedQuery).
func (q Querier) VoteSummary(ctx context.Context, req *types.QueryVoteSummaryRequest) (*types.QueryVoteSummaryResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	return boundedQuery(ctx, func(ctx context.Context) (*types.QueryVoteSummaryResponse, error) {
		_, day, err := q.openedRound(ctx, req.DistributionType, req.Date, req.Round)
		if err != nil {
			return nil, err
		}
		if err := q.votesPruned(ctx, req.DistributionType, req.Date, day); err != nil {
			return nil, err
		}
		byRoot := map[string]*types.RootVoteSummary{}
		err = q.Keeper.Votes.Walk(ctx, collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, string](req.DistributionType, day, req.Round),
			func(key collections.Quad[string, uint32, uint32, string], v types.Vote) (bool, error) {
				r := byRoot[string(v.Root)]
				if r == nil {
					r = &types.RootVoteSummary{Root: v.Root, Operators: []string{}}
					byRoot[string(v.Root)] = r
				}
				r.VoteCount++
				r.Operators = append(r.Operators, key.K4())
				return false, nil
			})
		if err != nil {
			return nil, err
		}
		roots := make([]types.RootVoteSummary, 0, len(byRoot))
		for _, r := range byRoot {
			roots = append(roots, *r)
		}
		slices.SortFunc(roots, func(a, b types.RootVoteSummary) int {
			if a.VoteCount != b.VoteCount {
				return cmp.Compare(b.VoteCount, a.VoteCount)
			}
			return bytes.Compare(a.Root, b.Root)
		})
		return &types.QueryVoteSummaryResponse{
			DistributionType: req.DistributionType, Date: types.DateFromDay(day), Round: req.Round, Roots: roots,
		}, nil
	})
}

// TallyPreview returns what a VOTING distribution's tally would find if it
// ran now, in its current round: the tally's own calculation (computeTally,
// through previewTally) with the round's current votes and everyone's
// current weights, on a copy of state that is thrown away, so it writes
// nothing, approves nothing and emits nothing. Only the checks of whether a
// tally is due are skipped: the voting period, the time between approvals,
// earlier dates and a pause. Root tallies come by vote_count, highest first,
// then by root in byte order.
//
// It is off unless the node's operator turns it on
// (distro.queries.tally-preview): while it is off it fails with
// ErrQueryDisabled before reading anything. An unknown distribution is
// ErrDistributionNotFound, and one not VOTING ErrDistributionNotVoting. It
// stops when the caller gives up or the node's query gas limit is reached
// (boundedQuery).
func (q Querier) TallyPreview(ctx context.Context, req *types.QueryTallyPreviewRequest) (*types.QueryTallyPreviewResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := requireOn(q.wiring.queries.TallyPreview, "TallyPreview", types.QueryOptionTallyPreview); err != nil {
		return nil, err
	}
	return boundedQuery(ctx, func(ctx context.Context) (*types.QueryTallyPreviewResponse, error) {
		d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Date)
		if err != nil {
			return nil, err
		}
		if d.Status != types.StatusVoting {
			return nil, types.ErrDistributionNotVoting.Wrapf("%s %s is %s: a preview is only for a distribution in VOTING; the Tally query has a round's real result",
				req.DistributionType, req.Date, d.Status.ShortName())
		}
		res, err := q.Keeper.previewTally(ctx, d)
		if err != nil {
			return nil, err
		}
		items := make([]types.RootTallyItem, 0, len(res.tallies))
		for _, rt := range res.tallies {
			items = append(items, types.NewRootTallyItem(rt))
		}
		slices.SortFunc(items, func(a, b types.RootTallyItem) int {
			if a.VoteCount != b.VoteCount {
				return cmp.Compare(b.VoteCount, a.VoteCount)
			}
			return bytes.Compare(a.Root, b.Root)
		})
		resp := &types.QueryTallyPreviewResponse{
			Height:           sdk.UnwrapSDKContext(ctx).BlockHeight(),
			DistributionType: d.DistributionType,
			Date:             types.DateFromDay(day),
			Round:            d.Round,
			VoterGroups:      res.tally.VoterGroups,
			BlockedRoot:      res.tally.BlockedRoot,
			BlockedReasons:   append([]string{}, res.tally.BlockedReasons...),
			RootTallies:      items,
		}
		if res.tally.Approved {
			resp.PassingRoot = res.tally.ApprovedRoot
		}
		return resp, nil
	})
}
