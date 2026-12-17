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

// RewardType returns a reward type as an algorithm in the running code
// defines it (FB-6, D-192), with the distribution type it belongs to. The
// algorithm is required (0 is an invalid request). An algorithm the code
// does not define is ErrAlgorithmNotFound; a reward type it does not list is
// ErrUnknownRewardType.
func (q Querier) RewardType(_ context.Context, req *types.QueryRewardTypeRequest) (*types.QueryRewardTypeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := q.requireAlgorithm(req.Algorithm); err != nil {
		return nil, err
	}
	rt, typeID, ok := q.defs.RewardType(req.Algorithm, req.Id)
	if !ok {
		return nil, types.ErrUnknownRewardType.Wrapf("algorithm %d lists no reward type %q", req.Algorithm, req.Id)
	}
	return &types.QueryRewardTypeResponse{DistributionType: typeID, RewardType: rt}, nil
}

// RewardTypes returns the reward types an algorithm in the running code
// defines (FB-6, D-192), in id order, optionally of one distribution type.
// The algorithm is required, as in RewardType.
func (q Querier) RewardTypes(_ context.Context, req *types.QueryRewardTypesRequest) (*types.QueryRewardTypesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := q.requireAlgorithm(req.Algorithm); err != nil {
		return nil, err
	}
	if req.DistributionType != "" && !q.defs.Has(req.DistributionType) {
		return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", req.DistributionType)
	}
	out, _ := q.defs.RewardTypes(req.Algorithm, req.DistributionType)
	return &types.QueryRewardTypesResponse{RewardTypes: out}, nil
}

// requireAlgorithm checks a requested algorithm number: ErrInvalidRequest
// for 0 and ErrAlgorithmNotFound for one the running code does not define.
func (q Querier) requireAlgorithm(n uint32) error {
	if n == 0 {
		return sdkerrors.ErrInvalidRequest.Wrap("algorithm is required")
	}
	if !q.defs.HasAlgorithm(n) {
		return types.ErrAlgorithmNotFound.Wrapf("the running code does not define algorithm %d", n)
	}
	return nil
}

// AlgorithmsInUse returns the algorithms used by distributions that are not
// closed, each once, ascending, and whether the running code defines each.
// A distribution with an approved summary stored (summary_root set:
// APPROVED, FINALIZED, or STALE after approval) counts under the algorithm
// its summary names, whose definitions its claims use; one with none yet
// counts under the algorithm the code gives its date, which its votes
// need, if one does.
//
// It walks every distribution, as TreeFormatVersionsInUse does: there is no
// status index (D-125), and it adds no state. It is meant for release
// checks, not for apps to poll.
//
// It reads nothing from the request, so a nil request is accepted, like the
// other such queries.
func (q Querier) AlgorithmsInUse(ctx context.Context, _ *types.QueryAlgorithmsInUseRequest) (*types.QueryAlgorithmsInUseResponse, error) {
	seen := map[uint32]struct{}{}
	err := q.Keeper.Distributions.Walk(ctx, nil, func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		if d.Status == types.StatusClosed {
			return false, nil
		}
		if len(d.SummaryRoot) != 0 {
			seen[d.Summary.Algorithm] = struct{}{}
			return false, nil
		}
		if n, ok := q.defs.AlgorithmFor(d.Day); ok {
			seen[n] = struct{}{}
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]types.AlgorithmInUse, 0, len(seen))
	for n := range seen {
		out = append(out, types.AlgorithmInUse{Algorithm: n, Defined: q.defs.HasAlgorithm(n)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Algorithm < out[j].Algorithm })
	return &types.QueryAlgorithmsInUseResponse{Algorithms: out}, nil
}

// Algorithm returns an algorithm from the running code (D-192) with whether
// the limit rules support it (algorithmEntry); ErrAlgorithmNotFound for one
// the code does not define.
func (q Querier) Algorithm(ctx context.Context, req *types.QueryAlgorithmRequest) (*types.QueryAlgorithmResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if err := q.requireAlgorithm(req.Number); err != nil {
		return nil, err
	}
	e, err := q.algorithmEntry(ctx, req.Number)
	if err != nil {
		return nil, err
	}
	return &types.QueryAlgorithmResponse{Entry: e}, nil
}

// Algorithms returns every algorithm in the running code, in number order,
// each with whether the limit rules support it. The list is fixed in code
// and bounded, so it is not paginated.
func (q Querier) Algorithms(ctx context.Context, req *types.QueryAlgorithmsRequest) (*types.QueryAlgorithmsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	nums := q.defs.Numbers()
	out := make([]types.AlgorithmEntry, 0, len(nums))
	for _, n := range nums {
		e, err := q.algorithmEntry(ctx, n)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return &types.QueryAlgorithmsResponse{Entries: out}, nil
}

// ActiveAlgorithm returns the algorithm the running code gives a date (the
// one with the latest effective date on or before it); ErrAlgorithmNotFound
// for a date before the first algorithm.
func (q Querier) ActiveAlgorithm(ctx context.Context, req *types.QueryActiveAlgorithmRequest) (*types.QueryActiveAlgorithmResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	day, err := types.DayFromDate(req.Day)
	if err != nil {
		return nil, err
	}
	n, found := q.defs.AlgorithmFor(day)
	if !found {
		return nil, types.ErrAlgorithmNotFound.Wrapf("the running code gives no algorithm for %s", req.Day)
	}
	e, err := q.algorithmEntry(ctx, n)
	if err != nil {
		return nil, err
	}
	return &types.QueryActiveAlgorithmResponse{Entry: e}, nil
}

// Limits returns a date's limits as the network's code gives them now
// (readLimits, D-148): the maximum and each reward-type group with its
// share, reward types and amount, for the algorithm the code gives the
// date. They are what a vote, the approving tally and finalization would
// check against if they ran in this block; a finalized date's claims are
// bound only by its approved total. Limits that cannot be read fail with
// ErrUnsupportedAlgorithm or ErrLimitUnavailable (D-150). A date
// outside the type's first and last dates in code never has a distribution:
// ErrDistributionNotFound.
func (q Querier) Limits(ctx context.Context, req *types.QueryLimitsRequest) (*types.QueryLimitsResponse, error) {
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
	if !types.CreatesDistributionFor(t, day) {
		return nil, types.ErrDistributionNotFound.Wrapf("%s has no distribution for %s and will not get one", t.Id, req.Day)
	}
	lim, err := q.readLimits(ctx, t.Id, day)
	if err != nil {
		return nil, err
	}
	return &types.QueryLimitsResponse{Allocation: lim.Allocation, RewardTypeLimits: lim.RewardTypeLimits, Algorithm: lim.Algorithm}, nil
}

// algorithmEntry is one algorithm the code defines, with whether the
// network's limit rules support it (D-149, D-150). An algorithm names no
// tree format (D-173): TreeFormatVersion and TreeFormatVersionsInUse report
// on those. The rules are asked through readLimitsAt, as a vote would ask
// them, for each distribution type the algorithm lists, in id order, on the
// algorithm's effective date, which is one of that type's dates: a type an
// algorithm lists has started by its effective date and has not ended. An
// algorithm that lists no type is reported as supported, since nothing
// would ask the rules for it. The first failure is reported, with its
// reason (unsupported_algorithm, error or panic), its detail, and the type
// and date it was found on.
func (q Querier) algorithmEntry(ctx context.Context, n uint32) (types.AlgorithmEntry, error) {
	a, _ := q.defs.Algorithm(n)
	e := types.AlgorithmEntry{Algorithm: a, LimitsSupported: true}
	if len(a.DistributionTypes) == 0 {
		return e, nil
	}
	es, err := q.GetEmissionSettings(ctx)
	if err != nil {
		return e, err
	}
	for _, t := range a.DistributionTypes {
		_, err := q.readLimitsAt(ctx, t.Id, a.EffectiveDay, n, es)
		if err == nil {
			continue
		}
		le, ok := types.AsLimitError(err)
		if !ok {
			return e, err
		}
		e.LimitsSupported = false
		e.LimitsReason, e.LimitsDetail = le.Reason, le.Detail
		e.LimitsDistributionType, e.LimitsDay = t.Id, types.DateFromDay(a.EffectiveDay)
		break
	}
	return e, nil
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

// maxUnfinalizedLimit is the most distributions one page of
// Query/UnfinalizedDistributions returns.
const maxUnfinalizedLimit = 1000

// UnfinalizedDistributions returns, for each type or the one named, its
// last_finalized_day, its pause, and every distribution after
// last_finalized_day with its status, round, snapshot height,
// next_tally_time, approved root and challenge period end. Dates finalize in
// order, so these are every distribution that can still change; no date to
// a type's last_finalized_day is read.
//
// The page runs over the distributions in (type, day) order. Its key is a
// distribution's store key, as next_key gives it; limit defaults to 100
// and may not pass 1,000; count_total counts every distribution the query
// selects. offset and reverse are refused. A type the page reaches is listed
// even with no distribution on it.
func (q Querier) UnfinalizedDistributions(ctx context.Context, req *types.QueryUnfinalizedDistributionsRequest) (*types.QueryUnfinalizedDistributionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	page := query.PageRequest{}
	if req.Pagination != nil {
		page = *req.Pagination
	}
	if page.Offset != 0 || page.Reverse {
		return nil, sdkerrors.ErrInvalidRequest.Wrap("offset and reverse are not supported")
	}
	if page.Limit == 0 {
		page.Limit = query.DefaultLimit
	}
	if page.Limit > maxUnfinalizedLimit {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("limit %d is above %d", page.Limit, maxUnfinalizedLimit)
	}
	codec := q.Keeper.Distributions.KeyCodec()
	var from []byte
	if len(page.Key) != 0 {
		n, k, err := codec.Decode(page.Key)
		if err != nil || n != len(page.Key) {
			return nil, sdkerrors.ErrInvalidRequest.Wrap("invalid pagination key")
		}
		if req.DistributionType != "" && k.K1() != req.DistributionType {
			return nil, sdkerrors.ErrInvalidRequest.Wrap("pagination key is of another type")
		}
		from = page.Key
	}

	var states []types.DistributionTypeState
	if req.DistributionType != "" {
		s, err := q.Keeper.DistributionTypeStates.Get(ctx, req.DistributionType)
		switch {
		case errors.Is(err, collections.ErrNotFound):
		case err != nil:
			return nil, err
		default:
			states = append(states, s)
		}
	} else {
		var err error
		if states, err = values(ctx, q.Keeper.DistributionTypeStates); err != nil {
			return nil, err
		}
	}

	resp := &types.QueryUnfinalizedDistributionsResponse{}
	var (
		count   uint64
		nextKey []byte
		full    bool
	)
	for _, s := range states {
		if s.LastFinalizedDay == ^uint32(0) {
			continue
		}
		startDay := s.LastFinalizedDay + 1
		if from != nil {
			_, k, _ := codec.Decode(from)
			if k.K1() > s.DistributionType {
				continue
			}
			if k.K1() == s.DistributionType && k.K2() > startDay {
				startDay = k.K2()
			}
		}
		rng := collections.NewPrefixedPairRange[string, uint32](s.DistributionType).StartInclusive(startDay)
		var entry *types.UnfinalizedType
		if !full {
			resp.Types = append(resp.Types, types.UnfinalizedType{
				DistributionType: s.DistributionType,
				LastFinalizedDay: s.LastFinalizedDay,
				Pause:            s.Pause,
				Distributions:    []types.UnfinalizedDistribution{},
			})
			entry = &resp.Types[len(resp.Types)-1]
		}
		err := q.Keeper.Distributions.Walk(ctx, rng, func(k collections.Pair[string, uint32], d types.Distribution) (bool, error) {
			if full {
				if nextKey == nil {
					buf := make([]byte, codec.Size(k))
					if _, err := codec.Encode(buf, k); err != nil {
						return true, err
					}
					nextKey = buf
				}
				if !page.CountTotal {
					return true, nil
				}
				count++
				return false, nil
			}
			u, err := q.unfinalized(ctx, s, d)
			if err != nil {
				return true, err
			}
			entry.Distributions = append(entry.Distributions, u)
			count++
			if count == page.Limit {
				full = true
			}
			return false, nil
		})
		if err != nil {
			return nil, err
		}
		if full && nextKey != nil && !page.CountTotal {
			break
		}
	}
	resp.Pagination = &query.PageResponse{NextKey: nextKey}
	if page.CountTotal {
		resp.Pagination.Total = count
		if from != nil {
			// As the SDK's key pagination: no total after a key.
			resp.Pagination.Total = 0
		}
	}
	return resp, nil
}

// unfinalized is one distribution's entry in Query/UnfinalizedDistributions.
func (q Querier) unfinalized(ctx context.Context, s types.DistributionTypeState, d types.Distribution) (types.UnfinalizedDistribution, error) {
	u := types.UnfinalizedDistribution{
		Day:                    d.Day,
		Status:                 d.Status,
		Round:                  d.Round,
		NextTallyTime:          d.NextTallyTime,
		ChallengePeriodEndTime: d.ChallengePeriodEndTime,
		Paused:                 types.IsPaused(s, d.Day),
	}
	snap, err := q.Keeper.Snapshots.Get(ctx, d.Day)
	switch {
	case errors.Is(err, collections.ErrNotFound):
	case err != nil:
		return u, err
	default:
		u.SnapshotHeight = snap.Height
	}
	if d.Round > 0 && (d.Status == types.StatusApproved) {
		r, err := q.Keeper.DistributionRounds.Get(ctx, collections.Join3(d.DistributionType, d.Day, d.Round))
		if err != nil && !errors.Is(err, collections.ErrNotFound) {
			return u, err
		}
		u.ApprovedRoot = r.ApprovedRoot
	}
	return u, nil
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
