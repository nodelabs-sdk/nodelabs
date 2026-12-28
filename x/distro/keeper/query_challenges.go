package keeper

import (
	"context"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Challenge returns a challenge with its support totals, or
// ErrChallengeNotFound.
func (q Querier) Challenge(ctx context.Context, req *types.QueryChallengeRequest) (*types.QueryChallengeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	c, err := q.getChallenge(ctx, req.ChallengeId)
	if err != nil {
		return nil, err
	}
	withSupport, err := q.withSupport(ctx, c)
	if err != nil {
		return nil, err
	}
	return &types.QueryChallengeResponse{Challenge: withSupport}, nil
}

// Challenges returns a distribution's challenges in id order, with their
// support totals, filtered by status when one is given.
func (q Querier) Challenges(ctx context.Context, req *types.QueryChallengesRequest) (*types.QueryChallengesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	_, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	// With a status filter the filter reads each challenge and keeps the
	// last one it read; the pagination calls transform right after a filter
	// that passed, for the same key, so a matching challenge is read once.
	var kept *types.Challenge
	var filter func(collections.Triple[string, uint32, uint64], collections.NoValue) (bool, error)
	if req.Status != types.ChallengeStatus(0) {
		filter = func(key collections.Triple[string, uint32, uint64], _ collections.NoValue) (bool, error) {
			c, err := q.Keeper.Challenges.Get(ctx, key.K3())
			if err != nil {
				return false, err
			}
			kept = &c
			return c.Status == req.Status, nil
		}
	}
	out, page, err := query.CollectionFilteredPaginate(ctx, q.Keeper.ChallengesByDistribution, req.Pagination, filter,
		func(key collections.Triple[string, uint32, uint64], _ collections.NoValue) (types.ChallengeWithSupport, error) {
			if kept != nil && kept.Id == key.K3() {
				return q.withSupport(ctx, *kept)
			}
			c, err := q.Keeper.Challenges.Get(ctx, key.K3())
			if err != nil {
				return types.ChallengeWithSupport{}, err
			}
			return q.withSupport(ctx, c)
		},
		withPrefix(collections.TripleSuperPrefix[string, uint32, uint64](req.DistributionType, day)))
	if err != nil {
		return nil, err
	}
	return &types.QueryChallengesResponse{Challenges: out, Pagination: page}, nil
}

// ChallengeSupporters returns a challenge's supporters in address order,
// with no weights (D-223).
func (q Querier) ChallengeSupporters(ctx context.Context, req *types.QueryChallengeSupportersRequest) (*types.QueryChallengeSupportersResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if _, err := q.getChallenge(ctx, req.ChallengeId); err != nil {
		return nil, err
	}
	supporters, page, err := query.CollectionPaginate(ctx, q.Keeper.ChallengeSupporters, req.Pagination,
		func(_ collections.Pair[uint64, string], s types.ChallengeSupporter) (types.ChallengeSupporter, error) {
			return s, nil
		},
		query.WithCollectionPaginationPairPrefix[uint64, string](req.ChallengeId))
	if err != nil {
		return nil, err
	}
	return &types.QueryChallengeSupportersResponse{Supporters: supporters, Pagination: page}, nil
}

// withSupport sums the weights each of a challenge's supporters has now in
// each enabled voter group (supporterWeights; D-223). Nothing is stored, so
// the totals follow the supporters' weights: a supporter whose stake or
// licenses moved to another account counts what it has now.
func (k Keeper) withSupport(ctx context.Context, c types.Challenge) (types.ChallengeWithSupport, error) {
	t := types.ChallengeSupportTotals{
		LicenseWeight: sdkmath.LegacyZeroDec(), ValidatorPower: sdkmath.ZeroInt(), Stake: sdkmath.ZeroInt(),
	}
	b := k.newSupportWeights()
	err := k.ChallengeSupporters.Walk(ctx, collections.NewPrefixedPairRange[uint64, string](c.Id),
		func(_ collections.Pair[uint64, string], s types.ChallengeSupporter) (bool, error) {
			w, err := k.supporterWeights(ctx, b, s.Address)
			if err != nil {
				return true, err
			}
			t.Supporters++
			t.LicenseWeight = t.LicenseWeight.Add(w.license)
			t.ValidatorPower = t.ValidatorPower.Add(sdkmath.NewInt(w.power))
			t.Stake = t.Stake.Add(w.stake)
			if w.trusted {
				t.TrustedOperatorWeight++
			}
			return false, nil
		})
	return types.ChallengeWithSupport{Challenge: c, Support: t}, err
}
