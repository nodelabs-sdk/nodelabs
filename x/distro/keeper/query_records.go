package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// DistributionType returns a type with its type state (DV2.R25).
func (q Querier) DistributionType(ctx context.Context, req *types.QueryDistributionTypeRequest) (*types.QueryDistributionTypeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	t, err := q.Keeper.DistributionTypes.Get(ctx, req.Id)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", req.Id)
	}
	if err != nil {
		return nil, err
	}
	entry, err := q.typeEntry(ctx, t)
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionTypeResponse{Entry: entry}, nil
}

// DistributionTypes returns every type with its type state (DV2.R25).
func (q Querier) DistributionTypes(ctx context.Context, req *types.QueryDistributionTypesRequest) (*types.QueryDistributionTypesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	entries, page, err := query.CollectionPaginate(ctx, q.Keeper.DistributionTypes, req.Pagination,
		func(_ string, t types.DistributionType) (types.DistributionTypeEntry, error) {
			return q.typeEntry(ctx, t)
		})
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionTypesResponse{Entries: entries, Pagination: page}, nil
}

func (q Querier) typeEntry(ctx context.Context, t types.DistributionType) (types.DistributionTypeEntry, error) {
	s, err := q.TypeStates.Get(ctx, t.Id)
	if err != nil {
		return types.DistributionTypeEntry{}, err
	}
	return types.DistributionTypeEntry{DistributionType: t, State: s}, nil
}

// RewardType returns a reward type (DV2.R30).
func (q Querier) RewardType(ctx context.Context, req *types.QueryRewardTypeRequest) (*types.QueryRewardTypeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	rt, err := q.Keeper.RewardTypes.Get(ctx, req.Id)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrRewardTypeNotFound.Wrapf("reward type %q", req.Id)
	}
	if err != nil {
		return nil, err
	}
	return &types.QueryRewardTypeResponse{RewardType: rt}, nil
}

// RewardTypes returns the reward types, optionally of one distribution type
// (DV2.R30).
func (q Querier) RewardTypes(ctx context.Context, req *types.QueryRewardTypesRequest) (*types.QueryRewardTypesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	var filter func(string, types.RewardType) (bool, error)
	if req.DistributionType != "" {
		filter = func(_ string, rt types.RewardType) (bool, error) {
			return rt.DistributionType == req.DistributionType, nil
		}
	}
	rts, page, err := query.CollectionFilteredPaginate(ctx, q.Keeper.RewardTypes, req.Pagination, filter,
		func(_ string, rt types.RewardType) (types.RewardType, error) { return rt, nil })
	if err != nil {
		return nil, err
	}
	return &types.QueryRewardTypesResponse{RewardTypes: rts, Pagination: page}, nil
}

// AlgorithmVersion returns a version (DV2.R34).
func (q Querier) AlgorithmVersion(ctx context.Context, req *types.QueryAlgorithmVersionRequest) (*types.QueryAlgorithmVersionResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	v, err := q.Keeper.AlgorithmVersions.Get(ctx, req.Version)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrAlgorithmVersionNotFound.Wrapf("version %d", req.Version)
	}
	if err != nil {
		return nil, err
	}
	return &types.QueryAlgorithmVersionResponse{AlgorithmVersion: v}, nil
}

// AlgorithmVersions returns every version (DV2.R34).
func (q Querier) AlgorithmVersions(ctx context.Context, req *types.QueryAlgorithmVersionsRequest) (*types.QueryAlgorithmVersionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	vs, page, err := query.CollectionPaginate(ctx, q.Keeper.AlgorithmVersions, req.Pagination,
		func(_ uint32, v types.AlgorithmVersion) (types.AlgorithmVersion, error) { return v, nil })
	if err != nil {
		return nil, err
	}
	return &types.QueryAlgorithmVersionsResponse{AlgorithmVersions: vs, Pagination: page}, nil
}

// ActiveAlgorithmVersion returns the version active for a day, with its
// precision; ErrAlgorithmVersionNotFound when none covers it (DV2.R34).
func (q Querier) ActiveAlgorithmVersion(ctx context.Context, req *types.QueryActiveAlgorithmVersionRequest) (*types.QueryActiveAlgorithmVersionResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	day, err := types.DayFromDate(req.Day)
	if err != nil {
		return nil, err
	}
	v, found, err := q.activeAlgorithmVersion(ctx, day)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, types.ErrAlgorithmVersionNotFound.Wrapf("no algorithm version covers %s", req.Day)
	}
	return &types.QueryActiveAlgorithmVersionResponse{AlgorithmVersion: v}, nil
}

// Allocation returns an existing distribution's stored allocation, or what a
// future day would get under the current rules and registry (DV2.R45). A day
// that has passed without a distribution, or one before the type's start
// day, never gets one: ErrDistributionNotFound.
func (q Querier) Allocation(ctx context.Context, req *types.QueryAllocationRequest) (*types.QueryAllocationResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	day, err := types.DayFromDate(req.Day)
	if err != nil {
		return nil, err
	}
	t, err := q.Keeper.DistributionTypes.Get(ctx, req.DistributionType)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", req.DistributionType)
	}
	if err != nil {
		return nil, err
	}
	d, err := q.Keeper.Distributions.Get(ctx, collections.Join(t.Id, day))
	if err == nil {
		return &types.QueryAllocationResponse{Allocation: d.Allocation, RewardTypeLimits: d.RewardTypeLimits}, nil
	}
	if !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	last, err := q.lastSnapshotDay(ctx)
	if err != nil {
		return nil, err
	}
	if int64(day) <= last || day < t.StartDay {
		return nil, types.ErrDistributionNotFound.Wrapf("%s has no distribution for %s and will not get one", t.Id, req.Day)
	}
	v, found, err := q.activeAlgorithmVersion(ctx, day)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, types.ErrAlgorithmVersionNotFound.Wrapf("no algorithm version covers %s", req.Day)
	}
	es, err := q.GetEmissionSettings(ctx)
	if err != nil {
		return nil, err
	}
	a, err := types.ComputeAllocation(t.LimitRules, day, es.BaseDecimals, v.Precision)
	if err != nil {
		return nil, err
	}
	return &types.QueryAllocationResponse{Allocation: a.Amount, RewardTypeLimits: a.RewardTypeLimits, Prospective: true}, nil
}

// Snapshot returns a day's snapshot record (DV2.R49).
func (q Querier) Snapshot(ctx context.Context, req *types.QuerySnapshotRequest) (*types.QuerySnapshotResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	day, err := types.DayFromDate(req.Day)
	if err != nil {
		return nil, err
	}
	s, err := q.Keeper.Snapshots.Get(ctx, day)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, sdkerrors.ErrNotFound.Wrapf("no snapshot is recorded for %s", req.Day)
	}
	if err != nil {
		return nil, err
	}
	return &types.QuerySnapshotResponse{Snapshot: s}, nil
}

// Snapshots returns the snapshot records within an optional day range
// (DV2.R49).
func (q Querier) Snapshots(ctx context.Context, req *types.QuerySnapshotsRequest) (*types.QuerySnapshotsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	r, err := parseDayRange(req.FromDay, req.ToDay)
	if err != nil {
		return nil, err
	}
	var filter func(uint32, types.Snapshot) (bool, error)
	if r.bounded() {
		filter = func(day uint32, _ types.Snapshot) (bool, error) { return r.contains(day), nil }
	}
	snaps, page, err := query.CollectionFilteredPaginate(ctx, q.Keeper.Snapshots, req.Pagination, filter,
		func(_ uint32, s types.Snapshot) (types.Snapshot, error) { return s, nil })
	if err != nil {
		return nil, err
	}
	return &types.QuerySnapshotsResponse{Snapshots: snaps, Pagination: page}, nil
}

// Distribution returns a distribution's full record (DV2.R69).
func (q Querier) Distribution(ctx context.Context, req *types.QueryDistributionRequest) (*types.QueryDistributionResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	day, err := types.DayFromDate(req.Day)
	if err != nil {
		return nil, err
	}
	d, err := q.Keeper.Distributions.Get(ctx, collections.Join(req.DistributionType, day))
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrDistributionNotFound.Wrapf("%s %s", req.DistributionType, req.Day)
	}
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionResponse{Distribution: d}, nil
}

// Distributions returns distributions, optionally of one type, in one status
// and within a day range (DV2.R70). With a type and a status it reads the
// (type, status, day) index; otherwise it walks the distributions of the
// type, or all of them, in (type, day) order.
func (q Querier) Distributions(ctx context.Context, req *types.QueryDistributionsRequest) (*types.QueryDistributionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	r, err := parseDayRange(req.FromDay, req.ToDay)
	if err != nil {
		return nil, err
	}
	var (
		ds   []types.Distribution
		page *query.PageResponse
	)
	if req.DistributionType != "" && req.Status != types.DistributionStatus_DISTRIBUTION_STATUS_UNSPECIFIED {
		ds, page, err = paginateByStatus(ctx, q, req.DistributionType, req.Status, r, req.Pagination,
			func(d types.Distribution) (types.Distribution, error) { return d, nil })
	} else {
		var opts []func(*query.CollectionsPaginateOptions[collections.Pair[string, uint32]])
		if req.DistributionType != "" {
			opts = append(opts, query.WithCollectionPaginationPairPrefix[string, uint32](req.DistributionType))
		}
		ds, page, err = query.CollectionFilteredPaginate(ctx, q.Keeper.Distributions, req.Pagination,
			func(k collections.Pair[string, uint32], d types.Distribution) (bool, error) {
				statusOK := req.Status == types.DistributionStatus_DISTRIBUTION_STATUS_UNSPECIFIED || d.Status == req.Status
				return statusOK && r.contains(k.K2()), nil
			},
			func(_ collections.Pair[string, uint32], d types.Distribution) (types.Distribution, error) {
				return d, nil
			},
			opts...)
	}
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionsResponse{Distributions: ds, Pagination: page}, nil
}

// VotingDistributions returns every VOTING distribution, optionally of one
// type, with its round, snapshot height, approve_after and flags (DV2.R70).
func (q Querier) VotingDistributions(ctx context.Context, req *types.QueryVotingDistributionsRequest) (*types.QueryVotingDistributionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	withHeight := func(d types.Distribution) (types.VotingDistribution, error) {
		s, err := q.Keeper.Snapshots.Get(ctx, d.Day)
		if err != nil {
			return types.VotingDistribution{}, err
		}
		return types.VotingDistribution{Distribution: d, SnapshotHeight: s.SnapshotHeight}, nil
	}
	var (
		vds  []types.VotingDistribution
		page *query.PageResponse
		err  error
	)
	if req.DistributionType != "" {
		vds, page, err = paginateByStatus(ctx, q, req.DistributionType, types.StatusVoting, dayRange{}, req.Pagination, withHeight)
	} else {
		vds, page, err = query.CollectionFilteredPaginate(ctx, q.Keeper.Distributions.Indexes.ByStatus.Keys, req.Pagination,
			func(k collections.Triple[string, int32, uint32], _ collections.NoValue) (bool, error) {
				return k.K2() == int32(types.StatusVoting), nil
			},
			func(k collections.Triple[string, int32, uint32], _ collections.NoValue) (types.VotingDistribution, error) {
				d, err := q.Keeper.Distributions.Get(ctx, collections.Join(k.K1(), k.K3()))
				if err != nil {
					return types.VotingDistribution{}, err
				}
				return withHeight(d)
			})
	}
	if err != nil {
		return nil, err
	}
	return &types.QueryVotingDistributionsResponse{Distributions: vds, Pagination: page}, nil
}

// paginateByStatus pages through one type's distributions in one status, in
// day order, through the (type, status, day) index.
func paginateByStatus[T any](ctx context.Context, q Querier, distributionType string, status types.DistributionStatus, r dayRange,
	pageReq *query.PageRequest, transform func(types.Distribution) (T, error),
) ([]T, *query.PageResponse, error) {
	return query.CollectionFilteredPaginate(ctx, q.Keeper.Distributions.Indexes.ByStatus.Keys, pageReq,
		func(k collections.Triple[string, int32, uint32], _ collections.NoValue) (bool, error) {
			return r.contains(k.K3()), nil
		},
		func(k collections.Triple[string, int32, uint32], _ collections.NoValue) (T, error) {
			d, err := q.Keeper.Distributions.Get(ctx, collections.Join(k.K1(), k.K3()))
			if err != nil {
				var zero T
				return zero, err
			}
			return transform(d)
		},
		func(o *query.CollectionsPaginateOptions[collections.Triple[string, int32, uint32]]) {
			prefix := collections.TripleSuperPrefix[string, int32, uint32](distributionType, int32(status))
			o.Prefix = &prefix
		})
}

// dayRange is an optional inclusive range of days from a request.
type dayRange struct{ from, to *uint32 }

func parseDayRange(from, to string) (dayRange, error) {
	var r dayRange
	for _, b := range []struct {
		date string
		dst  **uint32
	}{{from, &r.from}, {to, &r.to}} {
		if b.date == "" {
			continue
		}
		d, err := types.DayFromDate(b.date)
		if err != nil {
			return dayRange{}, err
		}
		*b.dst = &d
	}
	return r, nil
}

func (r dayRange) bounded() bool { return r.from != nil || r.to != nil }

func (r dayRange) contains(day uint32) bool {
	return (r.from == nil || day >= *r.from) && (r.to == nil || day <= *r.to)
}
