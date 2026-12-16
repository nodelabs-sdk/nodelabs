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
			if kept != nil && kept.ChallengeId == key.K3() {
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

// ChallengeSupports returns a challenge's support records in supporter
// order.
func (q Querier) ChallengeSupports(ctx context.Context, req *types.QueryChallengeSupportsRequest) (*types.QueryChallengeSupportsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if _, err := q.getChallenge(ctx, req.ChallengeId); err != nil {
		return nil, err
	}
	supports, page, err := query.CollectionPaginate(ctx, q.Keeper.ChallengeSupports, req.Pagination,
		func(_ collections.Pair[uint64, string], s types.ChallengeSupport) (types.ChallengeSupport, error) {
			return s, nil
		},
		query.WithCollectionPaginationPairPrefix[uint64, string](req.ChallengeId))
	if err != nil {
		return nil, err
	}
	return &types.QueryChallengeSupportsResponse{Supports: supports, Pagination: page}, nil
}

// withSupport sums a challenge's support records.
func (k Keeper) withSupport(ctx context.Context, c types.Challenge) (types.ChallengeWithSupport, error) {
	t := types.ChallengeSupportTotals{
		LicenseWeight: sdkmath.LegacyZeroDec(), ValidatorPower: sdkmath.ZeroInt(), Stake: sdkmath.ZeroInt(),
	}
	err := k.ChallengeSupports.Walk(ctx, collections.NewPrefixedPairRange[uint64, string](c.ChallengeId),
		func(_ collections.Pair[uint64, string], s types.ChallengeSupport) (bool, error) {
			t.Supporters++
			if !s.LicenseWeight.IsNil() {
				t.LicenseWeight = t.LicenseWeight.Add(s.LicenseWeight)
			}
			t.ValidatorPower = t.ValidatorPower.Add(sdkmath.NewInt(s.ValidatorPower))
			t.Stake = t.Stake.Add(s.Stake)
			if s.Trusted {
				t.Trusted++
			}
			return false, nil
		})
	return types.ChallengeWithSupport{Challenge: c, Support: t}, err
}
