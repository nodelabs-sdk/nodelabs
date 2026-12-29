package keeper

import (
	"context"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Challenge returns a challenge record with its date as text, or
// ErrChallengeNotFound. Its supporters are in ChallengeSupporters.
func (q Querier) Challenge(ctx context.Context, req *types.QueryChallengeRequest) (*types.QueryChallengeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	c, err := q.getChallenge(ctx, req.ChallengeId)
	if err != nil {
		return nil, err
	}
	return &types.QueryChallengeResponse{Challenge: types.NewChallengeView(c)}, nil
}

// Challenges returns a distribution's challenges in id order, each as
// Challenge gives it, in the statuses asked for, every status when none is.
// A status that is not a real one is ErrInvalidRequest.
func (q Querier) Challenges(ctx context.Context, req *types.QueryChallengesRequest) (*types.QueryChallengesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	pageReq, err := q.page(req.Pagination)
	if err != nil {
		return nil, err
	}
	statuses, err := challengeStatuses(req.Status)
	if err != nil {
		return nil, err
	}
	_, day, err := q.queryDistribution(ctx, req.DistributionType, req.Date)
	if err != nil {
		return nil, err
	}
	// With a status filter the filter reads each challenge and keeps the
	// last one it read; the pagination calls transform right after a filter
	// that passed, for the same key, so a matching challenge is read once.
	var kept *types.Challenge
	var filter func(collections.Triple[string, uint32, uint64], collections.NoValue) (bool, error)
	if statuses != nil {
		filter = func(key collections.Triple[string, uint32, uint64], _ collections.NoValue) (bool, error) {
			c, err := q.Keeper.Challenges.Get(ctx, key.K3())
			if err != nil {
				return false, err
			}
			kept = &c
			return statuses[c.Status], nil
		}
	}
	out, page, err := query.CollectionFilteredPaginate(ctx, q.Keeper.ChallengesByDistribution, &pageReq, filter,
		func(key collections.Triple[string, uint32, uint64], _ collections.NoValue) (types.ChallengeView, error) {
			if kept != nil && kept.Id == key.K3() {
				return types.NewChallengeView(*kept), nil
			}
			c, err := q.Keeper.Challenges.Get(ctx, key.K3())
			if err != nil {
				return types.ChallengeView{}, err
			}
			return types.NewChallengeView(c), nil
		},
		withPrefix(collections.TripleSuperPrefix[string, uint32, uint64](req.DistributionType, day)))
	if err != nil {
		return nil, err
	}
	return &types.QueryChallengesResponse{Challenges: out, Pagination: page}, nil
}

// challengeStatuses checks the statuses a request asks for and returns them
// as a set, nil for none, which selects every status.
// CHALLENGE_STATUS_UNSPECIFIED, or a number that is not a status, is
// ErrInvalidRequest.
func challengeStatuses(in []types.ChallengeStatus) (map[types.ChallengeStatus]bool, error) {
	if len(in) == 0 {
		return nil, nil
	}
	set := make(map[types.ChallengeStatus]bool, len(in))
	for _, st := range in {
		if _, ok := types.ChallengeStatus_name[int32(st)]; !ok || st == types.ChallengeStatus(0) {
			return nil, sdkerrors.ErrInvalidRequest.Wrapf("status %d is not a challenge status", int32(st))
		}
		set[st] = true
	}
	return set, nil
}

// ChallengeSupporters returns a challenge's supporters in address order,
// with no weights (D-223), under the challenge's distribution type, date,
// round and id.
func (q Querier) ChallengeSupporters(ctx context.Context, req *types.QueryChallengeSupportersRequest) (*types.QueryChallengeSupportersResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	pageReq, err := q.page(req.Pagination)
	if err != nil {
		return nil, err
	}
	c, err := q.getChallenge(ctx, req.ChallengeId)
	if err != nil {
		return nil, err
	}
	supporters, page, err := query.CollectionPaginate(ctx, q.Keeper.ChallengeSupporters, &pageReq,
		func(_ collections.Pair[uint64, string], s types.ChallengeSupporter) (types.ChallengeSupporterItem, error) {
			return types.NewChallengeSupporterItem(s), nil
		},
		query.WithCollectionPaginationPairPrefix[uint64, string](req.ChallengeId))
	if err != nil {
		return nil, err
	}
	return &types.QueryChallengeSupportersResponse{
		DistributionType: c.DistributionType,
		Date:             types.DateFromDay(c.Day),
		Round:            c.Round,
		ChallengeId:      c.Id,
		Supporters:       supporters,
		Pagination:       page,
	}, nil
}

// ChallengeSupport returns how much weight supports an unresolved challenge
// now, in each voter group (supportTotals, D-223), with the height it was
// read at and the challenge's distribution type, date, round and id. Each
// weight is read as a tally would read it, from current state; a disabled
// group's is 0. supporter_count counts only supporters with weight in an
// enabled group.
//
// It is off unless the node's operator turns it on
// (distro.queries.challenge-support): while it is off it fails with
// ErrQueryDisabled before reading anything. An unknown id is
// ErrChallengeNotFound, and a resolved challenge ErrChallengeResolved, since
// later weights say nothing about it; at an earlier height, while the
// challenge was open or under review, it answers. It stops when the caller
// gives up or the node's query gas limit is reached (boundedQuery).
func (q Querier) ChallengeSupport(ctx context.Context, req *types.QueryChallengeSupportRequest) (*types.QueryChallengeSupportResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := requireOn(q.wiring.queries.ChallengeSupport, "ChallengeSupport", types.QueryOptionChallengeSupport); err != nil {
		return nil, err
	}
	return boundedQuery(ctx, func(ctx context.Context) (*types.QueryChallengeSupportResponse, error) {
		c, err := q.getChallenge(ctx, req.ChallengeId)
		if err != nil {
			return nil, err
		}
		if !types.IsUnresolved(c.Status) {
			return nil, types.ErrChallengeResolved.Wrapf("challenge %d is %s: its support is weighed only while it is OPEN or UNDER_REVIEW; ask a node that keeps older state for a height before it was resolved",
				c.Id, c.Status.ShortName())
		}
		t, err := q.Keeper.supportTotals(ctx, c.Id)
		if err != nil {
			return nil, err
		}
		return &types.QueryChallengeSupportResponse{
			Height:                sdk.UnwrapSDKContext(ctx).BlockHeight(),
			DistributionType:      c.DistributionType,
			Date:                  types.DateFromDay(c.Day),
			Round:                 c.Round,
			ChallengeId:           c.Id,
			SupporterCount:        t.supporters,
			LicenseWeight:         t.license,
			ValidatorWeight:       t.power,
			StakeholderWeight:     t.stake,
			TrustedOperatorWeight: t.trusted,
		}, nil
	})
}
