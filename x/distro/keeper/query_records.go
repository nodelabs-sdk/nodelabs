package keeper

import (
	"context"
	"errors"
	"sort"

	"cosmossdk.io/collections"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// DistributionType returns a type defined in code with its state record.
func (q Querier) DistributionType(ctx context.Context, req *types.QueryDistributionTypeRequest) (*types.QueryDistributionTypeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	t, ok := q.defs.Get(req.Id)
	if !ok {
		return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", req.Id)
	}
	entry, err := q.typeEntry(ctx, t)
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionTypeResponse{Entry: entry}, nil
}

// DistributionTypes returns every type defined in code, in id order, with
// its state record.
func (q Querier) DistributionTypes(ctx context.Context, req *types.QueryDistributionTypesRequest) (*types.QueryDistributionTypesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	list := q.defs.List()
	entries := make([]types.DistributionTypeEntry, 0, len(list))
	for _, t := range list {
		e, err := q.typeEntry(ctx, t)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return &types.QueryDistributionTypesResponse{Entries: entries}, nil
}

// typeEntry pairs a definition with its state record, unset until the
// module has seen the type.
func (q Querier) typeEntry(ctx context.Context, t types.DistributionType) (types.DistributionTypeEntry, error) {
	s, err := q.DistributionTypeStates.Get(ctx, t.Id)
	if errors.Is(err, collections.ErrNotFound) {
		return types.DistributionTypeEntry{DistributionType: t}, nil
	}
	if err != nil {
		return types.DistributionTypeEntry{}, err
	}
	return types.DistributionTypeEntry{DistributionType: t, State: &s}, nil
}

// RewardType returns a reward type defined in code, with the distribution
// type it belongs to.
func (q Querier) RewardType(_ context.Context, req *types.QueryRewardTypeRequest) (*types.QueryRewardTypeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	rt, typeID, ok := q.defs.RewardType(req.Id)
	if !ok {
		return nil, types.ErrUnknownRewardType.Wrapf("reward type %q", req.Id)
	}
	return &types.QueryRewardTypeResponse{DistributionType: typeID, RewardType: rt}, nil
}

// RewardTypes returns the reward types defined in code, in id order,
// optionally of one distribution type.
func (q Querier) RewardTypes(_ context.Context, req *types.QueryRewardTypesRequest) (*types.QueryRewardTypesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	var out []types.RewardType
	if req.DistributionType != "" {
		t, ok := q.defs.Get(req.DistributionType)
		if !ok {
			return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", req.DistributionType)
		}
		out = t.RewardTypes
	} else {
		for _, t := range q.defs.List() {
			out = append(out, t.RewardTypes...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	if out == nil {
		out = []types.RewardType{}
	}
	return &types.QueryRewardTypesResponse{RewardTypes: out}, nil
}

// AlgorithmVersion returns a version.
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

// AlgorithmVersions returns every version.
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
// precision; ErrAlgorithmVersionNotFound when none covers it.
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
// future day would get from the network's limit rules today. A day that has
// passed without a distribution, one before the type's first date and one
// after its last date never get one: ErrDistributionNotFound.
func (q Querier) Allocation(ctx context.Context, req *types.QueryAllocationRequest) (*types.QueryAllocationResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	day, err := types.DayFromDate(req.Day)
	if err != nil {
		return nil, err
	}
	t, ok := q.defs.Get(req.DistributionType)
	if !ok {
		return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", req.DistributionType)
	}
	d, err := q.Keeper.Distributions.Get(ctx, collections.Join(t.Id, day))
	if err == nil {
		return &types.QueryAllocationResponse{Allocation: d.Allocation, RewardTypeLimits: d.RewardTypeLimits}, nil
	}
	if !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	// Every date up to the newest snapshot has had its distributions created.
	newest, found, err := q.edgeSnapshotDay(ctx, true)
	if err != nil {
		return nil, err
	}
	if (found && day <= newest) || !types.CreatesDistributionFor(t, day) {
		return nil, types.ErrDistributionNotFound.Wrapf("%s has no distribution for %s and will not get one", t.Id, req.Day)
	}
	alloc, limitAmounts, err := q.allocationFor(ctx, t.Id, day)
	if err != nil {
		return nil, err
	}
	return &types.QueryAllocationResponse{Allocation: alloc, RewardTypeLimits: limitAmounts, Prospective: true}, nil
}

// Snapshot returns a day's snapshot record.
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

// Snapshots returns the snapshot records within an optional day range.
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

// Distribution returns a distribution's full record, its current round
// record once it has one, and whether it is paused, worked out from its type
// (D-127).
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
	paused, err := q.isPaused(ctx, d)
	if err != nil {
		return nil, err
	}
	resp := &types.QueryDistributionResponse{Distribution: d, Paused: paused}
	if d.Round > 0 {
		r, err := q.Keeper.DistributionRounds.Get(ctx, collections.Join3(d.DistributionType, d.Day, d.Round))
		if err != nil && !errors.Is(err, collections.ErrNotFound) {
			return nil, err
		}
		if err == nil {
			resp.CurrentRound = &r
		}
	}
	return resp, nil
}

// Distributions returns distributions, optionally of one type, in one status
// and within a day range, in (type, day) order. There is no status index
// (D-125): it scans the type's dates, or all of them.
func (q Querier) Distributions(ctx context.Context, req *types.QueryDistributionsRequest) (*types.QueryDistributionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	r, err := parseDayRange(req.FromDay, req.ToDay)
	if err != nil {
		return nil, err
	}
	ds, page, err := paginateDistributions(ctx, q, req.DistributionType, req.Status, r, req.Pagination,
		func(d types.Distribution) (types.Distribution, error) { return d, nil })
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionsResponse{Distributions: ds, Pagination: page}, nil
}

// VotingDistributions returns every VOTING distribution, optionally of one
// type, with its round, snapshot height, next_tally_time and whether it is
// paused.
func (q Querier) VotingDistributions(ctx context.Context, req *types.QueryVotingDistributionsRequest) (*types.QueryVotingDistributionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	vds, page, err := paginateDistributions(ctx, q, req.DistributionType, types.StatusVoting, dayRange{}, req.Pagination,
		func(d types.Distribution) (types.VotingDistribution, error) {
			s, err := q.Keeper.Snapshots.Get(ctx, d.Day)
			if err != nil {
				return types.VotingDistribution{}, err
			}
			paused, err := q.isPaused(ctx, d)
			if err != nil {
				return types.VotingDistribution{}, err
			}
			return types.VotingDistribution{Distribution: d, SnapshotHeight: s.Height, Paused: paused}, nil
		})
	if err != nil {
		return nil, err
	}
	return &types.QueryVotingDistributionsResponse{Distributions: vds, Pagination: page}, nil
}

// paginateDistributions pages through the distributions of one type, or of
// all types, keeping those in status (any, when UNSPECIFIED) and in r.
func paginateDistributions[T any](ctx context.Context, q Querier, distributionType string, status types.DistributionStatus, r dayRange,
	pageReq *query.PageRequest, transform func(types.Distribution) (T, error),
) ([]T, *query.PageResponse, error) {
	var opts []func(*query.CollectionsPaginateOptions[collections.Pair[string, uint32]])
	if distributionType != "" {
		opts = append(opts, query.WithCollectionPaginationPairPrefix[string, uint32](distributionType))
	}
	return query.CollectionFilteredPaginate(ctx, q.Keeper.Distributions, pageReq,
		func(k collections.Pair[string, uint32], d types.Distribution) (bool, error) {
			statusOK := status == types.DistributionStatus_DISTRIBUTION_STATUS_UNSPECIFIED || d.Status == status
			return statusOK && r.contains(k.K2()), nil
		},
		func(_ collections.Pair[string, uint32], d types.Distribution) (T, error) {
			return transform(d)
		},
		opts...)
}

// isPaused reports whether a distribution's date is paused under its type.
func (q Querier) isPaused(ctx context.Context, d types.Distribution) (bool, error) {
	s, err := q.DistributionTypeStates.Get(ctx, d.DistributionType)
	if err != nil {
		return false, err
	}
	return types.IsPaused(s, d.Day), nil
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
