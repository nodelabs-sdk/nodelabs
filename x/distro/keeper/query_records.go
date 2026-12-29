package keeper

import (
	"context"
	"errors"
	"math"
	"slices"

	"cosmossdk.io/collections"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// DistributionType returns a type an algorithm in code lists: its id, its
// last finalized date and its pause (typeView).
func (q Querier) DistributionType(ctx context.Context, req *types.QueryDistributionTypeRequest) (*types.QueryDistributionTypeResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	t, ok := q.defs.Get(req.Id)
	if !ok {
		return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", req.Id)
	}
	v, err := q.typeView(ctx, t)
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionTypeResponse{DistributionType: v}, nil
}

// DistributionTypes returns every type an algorithm in code lists, in id
// order, each as DistributionType gives it.
func (q Querier) DistributionTypes(ctx context.Context, req *types.QueryDistributionTypesRequest) (*types.QueryDistributionTypesResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	list := q.defs.List()
	out := make([]types.DistributionTypeView, 0, len(list))
	for _, t := range list {
		v, err := q.typeView(ctx, t)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return &types.QueryDistributionTypesResponse{DistributionTypes: out}, nil
}

// typeView is a type's entry: its record's last finalized date and pause,
// with their dates as text. A type the module has not started yet has no
// record: its entry has the day before its first date in code, which is
// what the record starts with, and no pause.
func (q Querier) typeView(ctx context.Context, t types.TypeDates) (types.DistributionTypeView, error) {
	s, err := q.Keeper.DistributionTypes.Get(ctx, t.Id)
	if errors.Is(err, collections.ErrNotFound) {
		return types.NewDistributionTypeView(t.Id, t.FirstDay-1, nil), nil
	}
	if err != nil {
		return types.DistributionTypeView{}, err
	}
	return types.NewDistributionTypeView(t.Id, s.LastFinalizedDay, s.Pause), nil
}

// Algorithm returns an algorithm from the running code (D-192), with its
// distribution types, their reward types and each reward type's attribute
// fields; ErrAlgorithmNotFound for a number the code does not define.
func (q Querier) Algorithm(_ context.Context, req *types.QueryAlgorithmRequest) (*types.QueryAlgorithmResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	a, ok := q.defs.Algorithm(req.Number)
	if !ok {
		return nil, types.ErrAlgorithmNotFound.Wrapf("the running code does not define algorithm %d", req.Number)
	}
	return &types.QueryAlgorithmResponse{Algorithm: types.NewAlgorithmView(a)}, nil
}

// Algorithms returns every algorithm in the running code, in number order.
// The list is fixed in code and bounded, so it is not paginated.
func (q Querier) Algorithms(_ context.Context, req *types.QueryAlgorithmsRequest) (*types.QueryAlgorithmsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	all := q.defs.Algorithms()
	out := make([]types.AlgorithmView, 0, len(all))
	for _, a := range all {
		out = append(out, types.NewAlgorithmView(a))
	}
	return &types.QueryAlgorithmsResponse{Algorithms: out}, nil
}

// Allocations returns the most every distribution type together can pay
// for a date (AllocationForDay, D-165), and the most each type the date's
// algorithm lists can pay, in id order (DistributionTypeAllocationForDay,
// D-197), as the network's code gives them now. Nothing is read from state,
// so it answers for future dates too; it is for checks and audits, and a
// date already approved may have been checked against another amount by an
// earlier release. A malformed date is ErrInvalidDate, a date before the
// first algorithm ErrAlgorithmNotFound, and limit rules that fail or panic,
// for the date or for any of its types, ErrLimitUnavailable (D-150): it
// never returns part of an answer.
func (q Querier) Allocations(ctx context.Context, req *types.QueryAllocationsRequest) (*types.QueryAllocationsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	day, err := types.DayFromDate(req.Date)
	if err != nil {
		return nil, err
	}
	n, ok := q.defs.AlgorithmFor(day)
	if !ok {
		return nil, types.ErrAlgorithmNotFound.Wrapf("the running code gives no algorithm for %s", req.Date)
	}
	a, _ := q.defs.Algorithm(n)
	limit, err := q.readAllocationForDay(ctx, day)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(a.DistributionTypes))
	for _, t := range a.DistributionTypes {
		ids = append(ids, t.Id)
	}
	slices.Sort(ids)
	allocations := make([]types.DistributionTypeAllocation, 0, len(ids))
	for _, id := range ids {
		l, err := q.readAllocation(ctx, id, day)
		if err != nil {
			return nil, err
		}
		allocations = append(allocations, types.DistributionTypeAllocation{DistributionType: id, Limit: l})
	}
	return &types.QueryAllocationsResponse{Date: req.Date, Algorithm: n, Limit: limit, Allocations: allocations}, nil
}

// Snapshot returns a date's snapshot height (D-5), or NotFound when none
// is recorded for it.
func (q Querier) Snapshot(ctx context.Context, req *types.QuerySnapshotRequest) (*types.QuerySnapshotResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	day, err := types.DayFromDate(req.Date)
	if err != nil {
		return nil, err
	}
	s, err := q.Keeper.Snapshots.Get(ctx, day)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, sdkerrors.ErrNotFound.Wrapf("no snapshot is recorded for %s", req.Date)
	}
	if err != nil {
		return nil, err
	}
	return &types.QuerySnapshotResponse{Snapshot: types.NewSnapshotView(s)}, nil
}

// Snapshots returns the snapshot heights from from_date to to_date, both
// optional, in date order. The read starts at from_date and stops after
// to_date, so a date outside the range is never read. A to_date before
// from_date fails with ErrInvalidDate.
//
// The page works as the SDK's collection pagination does: key is the store
// key of the first snapshot to return, as next_key gives it; limit defaults
// to 100, and with no limit count_total is on; count_total counts every
// snapshot in the range, given only with no key; offset skips that many and
// may not be given with a key; reverse walks the range from its end, from
// the key down when one is given.
func (q Querier) Snapshots(ctx context.Context, req *types.QuerySnapshotsRequest) (*types.QuerySnapshotsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	r, err := parseDayRange(req.FromDate, req.ToDate)
	if err != nil {
		return nil, err
	}
	page, err := pageRequest(req.Pagination)
	if err != nil {
		return nil, err
	}
	lo, hi := r.bounds()
	codec := q.Keeper.Snapshots.KeyCodec()
	if page.Key != nil {
		n, k, err := codec.Decode(page.Key)
		if err != nil || n != len(page.Key) {
			return nil, sdkerrors.ErrInvalidRequest.Wrap("invalid pagination key")
		}
		if page.Reverse {
			hi = min(hi, k)
		} else {
			lo = max(lo, k)
		}
	}
	out := []types.SnapshotView{}
	resp := &query.PageResponse{}
	if lo > hi {
		return &types.QuerySnapshotsResponse{Snapshots: out, Pagination: resp}, nil
	}
	rng := new(collections.Range[uint32]).StartInclusive(lo).EndInclusive(hi)
	if page.Reverse {
		rng = rng.Descending()
	}
	var selected uint64
	skip := page.Offset
	err = q.Keeper.Snapshots.Walk(ctx, rng, func(day uint32, s types.Snapshot) (bool, error) {
		selected++
		switch {
		case skip > 0:
			skip--
		case uint64(len(out)) < page.Limit:
			out = append(out, types.NewSnapshotView(s))
		case resp.NextKey == nil:
			buf := make([]byte, codec.Size(day))
			if _, err := codec.Encode(buf, day); err != nil {
				return true, err
			}
			resp.NextKey = buf
			return !page.CountTotal, nil
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	if page.CountTotal && page.Key == nil {
		resp.Total = selected
	}
	return &types.QuerySnapshotsResponse{Snapshots: out, Pagination: resp}, nil
}

// pageRequest is a request's page with the SDK's defaults: limit 100 when
// none is given, which also turns count_total on, as the SDK's collection
// pagination does. An empty key is no key. offset with a key is
// ErrInvalidRequest.
func pageRequest(req *query.PageRequest) (query.PageRequest, error) {
	page := query.PageRequest{}
	if req != nil {
		page = *req
	}
	if len(page.Key) == 0 {
		page.Key = nil
	}
	if page.Limit == 0 {
		page.Limit = query.DefaultLimit
		page.CountTotal = true
	}
	if page.Offset > 0 && page.Key != nil {
		return page, sdkerrors.ErrInvalidRequest.Wrap("either offset or key is expected, got both")
	}
	return page, nil
}

// Distribution returns one distribution, the same entry as Distributions
// gives for it (distributionView): every field of its record with its date
// as text, whether it is paused, and its claimed count and total. A
// finalized distribution with no claims record fails with
// ErrRecordMismatch. When its rounds opened and were approved is in
// DistributionRounds and DistributionRound.
func (q Querier) Distribution(ctx context.Context, req *types.QueryDistributionRequest) (*types.QueryDistributionResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	d, _, err := q.queryDistribution(ctx, req.DistributionType, req.Date)
	if err != nil {
		return nil, err
	}
	paused, err := q.isPaused(ctx, d)
	if err != nil {
		return nil, err
	}
	v, err := q.distributionView(ctx, d, paused)
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionResponse{Distribution: v}, nil
}

// distributionView is a distribution's entry in Distributions and
// Distribution, the one function that fills it: every field of its record,
// its date as text, paused, and its claimed count and total from its claims
// record (claimedOf).
func (q Querier) distributionView(ctx context.Context, d types.Distribution, paused bool) (types.DistributionView, error) {
	count, total, err := q.claimedOf(ctx, d)
	if err != nil {
		return types.DistributionView{}, err
	}
	return types.NewDistributionView(d, paused, count, total), nil
}

// Distributions returns distributions, optionally of one type, in some
// statuses and within a range of dates, in (type, date) order, each as
// Distribution gives it (pagedDistributions). Before anything is read, an
// unknown type fails with ErrUnknownDistributionType, a status that is not
// a real one with ErrInvalidRequest, and a to_date before from_date with
// ErrInvalidDate. A known type that has nothing to list, one the module has
// not started included, gives an empty list.
func (q Querier) Distributions(ctx context.Context, req *types.QueryDistributionsRequest) (*types.QueryDistributionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if req.DistributionType != "" && !q.defs.Has(req.DistributionType) {
		return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", req.DistributionType)
	}
	statuses, err := distributionStatuses(req.Status)
	if err != nil {
		return nil, err
	}
	r, err := parseDayRange(req.FromDate, req.ToDate)
	if err != nil {
		return nil, err
	}
	ds, page, err := q.pagedDistributions(ctx, req.DistributionType, statuses, r, req.Pagination)
	if err != nil {
		return nil, err
	}
	return &types.QueryDistributionsResponse{Distributions: ds, Pagination: page}, nil
}

// distributionStatuses checks the statuses a request asks for and returns
// them as a set, nil for none, which selects every status.
// DISTRIBUTION_STATUS_UNSPECIFIED, or a number that is not a status, is
// ErrInvalidRequest.
func distributionStatuses(in []types.DistributionStatus) (map[types.DistributionStatus]bool, error) {
	if len(in) == 0 {
		return nil, nil
	}
	set := make(map[types.DistributionStatus]bool, len(in))
	for _, st := range in {
		if _, ok := types.DistributionStatus_name[int32(st)]; !ok || st == types.DistributionStatus_DISTRIBUTION_STATUS_UNSPECIFIED {
			return nil, sdkerrors.ErrInvalidRequest.Wrapf("status %d is not a distribution status", int32(st))
		}
		set[st] = true
	}
	return set, nil
}

// maxUnfinalizedLimit is the most distributions one page of
// Query/UnfinalizedDistributions returns.
const maxUnfinalizedLimit = 1000

// UnfinalizedDistributions returns every distribution after its type's last
// finalized date, of every type or the one named, in one flat list by type
// then date, each with what an app needs to calculate and vote
// (unfinalized). Dates finalize in order, so these are every distribution
// that can still change; no date to a type's last_finalized_day is read. A
// type with nothing unfinalized has no entries; its last finalized date and
// pause are in DistributionTypes. An unknown type fails with
// ErrUnknownDistributionType before anything is read; a known one the
// module has not started gives an empty list.
//
// The page runs over the distributions in (type, date) order. Its key is a
// distribution's store key, as next_key gives it; limit defaults to 100
// and may not pass 1,000; count_total counts every distribution the query
// selects. offset and reverse are refused.
func (q Querier) UnfinalizedDistributions(ctx context.Context, req *types.QueryUnfinalizedDistributionsRequest) (*types.QueryUnfinalizedDistributionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if req.DistributionType != "" && !q.defs.Has(req.DistributionType) {
		return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", req.DistributionType)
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
	var from *collections.Pair[string, uint32]
	if len(page.Key) != 0 {
		n, k, err := codec.Decode(page.Key)
		if err != nil || n != len(page.Key) {
			return nil, sdkerrors.ErrInvalidRequest.Wrap("invalid pagination key")
		}
		if req.DistributionType != "" && k.K1() != req.DistributionType {
			return nil, sdkerrors.ErrInvalidRequest.Wrap("pagination key is of another type")
		}
		from = &k
	}

	states, err := q.typeRecords(ctx, req.DistributionType)
	if err != nil {
		return nil, err
	}
	resp := &types.QueryUnfinalizedDistributionsResponse{Distributions: []types.UnfinalizedDistribution{}}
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
			if from.K1() > s.Id {
				continue
			}
			if from.K1() == s.Id && from.K2() > startDay {
				startDay = from.K2()
			}
		}
		rng := collections.NewPrefixedPairRange[string, uint32](s.Id).StartInclusive(startDay)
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
			resp.Distributions = append(resp.Distributions, u)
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
	if page.CountTotal && from == nil {
		// As the SDK's key pagination: no total after a key.
		resp.Pagination.Total = count
	}
	return resp, nil
}

// typeRecords returns the type record of the one type named, or every type
// record in id order when none is named. A known type the module has not
// started yet has no record, so it gives none.
func (q Querier) typeRecords(ctx context.Context, distributionType string) ([]types.DistributionType, error) {
	if distributionType == "" {
		return values(ctx, q.Keeper.DistributionTypes)
	}
	s, err := q.Keeper.DistributionTypes.Get(ctx, distributionType)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return []types.DistributionType{s}, nil
}

// unfinalized is one distribution's entry in Query/UnfinalizedDistributions:
// its snapshot height, when its current round opened, from the round's
// record (not set in round 0), and its stored root while it is APPROVED.
func (q Querier) unfinalized(ctx context.Context, s types.DistributionType, d types.Distribution) (types.UnfinalizedDistribution, error) {
	u := types.UnfinalizedDistribution{
		DistributionType:       d.DistributionType,
		Date:                   types.DateFromDay(d.Day),
		Status:                 d.Status,
		Round:                  d.Round,
		ChallengePeriodEndTime: d.ChallengePeriodEndTime,
		Paused:                 types.IsPaused(s, d.Day),
	}
	// The next tally is given only while VOTING: the record keeps the
	// time of the tally that approved it, which is not a next tally.
	if d.Status == types.StatusVoting {
		u.NextTallyTime = d.NextTallyTime
	}
	// The root is the distribution's stored one, never worked out here.
	if d.Status == types.StatusApproved {
		u.Root = d.Root
	}
	snap, err := q.Keeper.Snapshots.Get(ctx, d.Day)
	switch {
	case errors.Is(err, collections.ErrNotFound):
	case err != nil:
		return u, err
	default:
		u.SnapshotHeight = snap.Height
	}
	if d.Round > 0 {
		r, err := q.Keeper.DistributionRounds.Get(ctx, collections.Join3(d.DistributionType, d.Day, d.Round))
		switch {
		case errors.Is(err, collections.ErrNotFound):
			// The record check reports a round with no record.
		case err != nil:
			return u, err
		default:
			u.RoundOpenedHeight = r.OpenedHeight
			opened := r.OpenedTime
			u.RoundOpenedTime = &opened
		}
	}
	return u, nil
}

// isPaused reports whether a distribution's date is paused under its type.
func (q Querier) isPaused(ctx context.Context, d types.Distribution) (bool, error) {
	s, err := q.Keeper.DistributionTypes.Get(ctx, d.DistributionType)
	if err != nil {
		return false, err
	}
	return types.IsPaused(s, d.Day), nil
}

// dayRange is an optional inclusive range of days from a request.
type dayRange struct{ from, to *uint32 }

// parseDayRange reads a request's from_date and to_date, either of them
// empty for no bound. A malformed date, or a to_date before from_date, is
// ErrInvalidDate.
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
	if r.from != nil && r.to != nil && *r.from > *r.to {
		return dayRange{}, types.ErrInvalidDate.Wrapf("from_date %s is after to_date %s", from, to)
	}
	return r, nil
}

// bounds returns the range's first and last days, 0 and the largest day for
// an open end.
func (r dayRange) bounds() (uint32, uint32) {
	lo, hi := uint32(0), uint32(math.MaxUint32)
	if r.from != nil {
		lo = *r.from
	}
	if r.to != nil {
		hi = *r.to
	}
	return lo, hi
}
