package keeper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	"cosmossdk.io/collections"
	storetypes "cosmossdk.io/store/types"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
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

// Limits returns a date's limits as the network's code gives them now
// (readLimits, D-148): the maximum and each reward-type group with its
// share, reward types and amount, for the algorithm version in effect for
// the date. They are what a vote, the approving tally and finalization would
// check against if they ran in this block; a finalized date's claims are
// bound only by its approved total. Limits that cannot be read fail with
// ErrUnsupportedAlgorithmVersion or ErrLimitUnavailable (D-150). A date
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
	return &types.QueryLimitsResponse{Allocation: lim.Allocation, RewardTypeLimits: lim.RewardTypeLimits, AlgorithmVersion: lim.AlgorithmVersion}, nil
}

// SupportedAlgorithmVersions returns, for each registered algorithm version,
// whether this code supports its tree format (D-151) and whether the
// network's limit rules support it (D-149). The rules are asked through
// readLimitsAt, as a vote would ask them, for each type, in id order, on the
// first date that type has under the version: the later of the version's
// effective day and the type's first date, if it is before the next
// version's effective day and not after the type's last date. A type with
// no date under the version is skipped, and a version no type has a date
// under is reported as supported, since nothing would ask the rules for it.
// The first failure is reported, with its reason (unsupported_version,
// error or panic), its detail, and the type and date it was found on.
func (q Querier) SupportedAlgorithmVersions(ctx context.Context, req *types.QuerySupportedAlgorithmVersionsRequest) (*types.QuerySupportedAlgorithmVersionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	es, err := q.GetEmissionSettings(ctx)
	if err != nil {
		return nil, err
	}
	out, page, err := query.CollectionPaginate(ctx, q.Keeper.AlgorithmVersions, req.Pagination,
		func(_ uint32, v types.AlgorithmVersion) (types.AlgorithmVersionSupport, error) {
			return q.versionSupport(ctx, v, es)
		})
	if err != nil {
		return nil, err
	}
	return &types.QuerySupportedAlgorithmVersionsResponse{Versions: out, Pagination: page}, nil
}

// versionSupport is one entry of SupportedAlgorithmVersions.
func (q Querier) versionSupport(ctx context.Context, v types.AlgorithmVersion, es types.EmissionSettings) (types.AlgorithmVersionSupport, error) {
	s := types.AlgorithmVersionSupport{AlgorithmVersion: v, FormatSupported: merkle.IsSupportedFormat(v.FormatVersion), LimitsSupported: true}
	// The day the next version takes effect, which ends this one's dates.
	var nextDay uint32
	hasNext := false
	it, err := q.Keeper.AlgorithmVersions.Iterate(ctx, new(collections.Range[uint32]).StartExclusive(v.Version))
	if err != nil {
		return s, err
	}
	if it.Valid() {
		next, err := it.Value()
		if err != nil {
			it.Close()
			return s, err
		}
		nextDay, hasNext = next.EffectiveDay, true
	}
	it.Close()
	for _, t := range q.defs.List() {
		day := max(v.EffectiveDay, t.StartDay)
		if (t.EndDay != 0 && day > t.EndDay) || (hasNext && day >= nextDay) {
			continue
		}
		_, err := q.readLimitsAt(ctx, t.Id, day, v, es)
		if err == nil {
			continue
		}
		le, ok := types.AsLimitError(err)
		if !ok {
			return s, err
		}
		s.LimitsSupported = false
		s.LimitsReason, s.LimitsDetail = le.Reason, le.Detail
		s.LimitsDistributionType, s.LimitsDay = t.Id, types.DateFromDay(day)
		break
	}
	return s, nil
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
// paused. It reads each type's dates from the day after its
// last_finalized_day only, since a finalized or closed date is never
// VOTING, and pages as a scan of every date would (votingPage).
func (q Querier) VotingDistributions(ctx context.Context, req *types.QueryVotingDistributionsRequest) (*types.QueryVotingDistributionsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	vds, page, err := votingPage(ctx, q, req.DistributionType, req.Pagination,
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

// votingPage pages through the VOTING distributions of one type, or of all
// types, without reading any date to a type's last_finalized_day. For any
// page request it gives the same results, next_key, total and errors as
// paginateDistributions with status VOTING, which scans every date: the
// SDK's filtered pagination (query.CollectionFilteredPaginate) with the
// type as the key prefix.
//
// Every date from a type's first date in code to its last_finalized_day is
// FINALIZED or CLOSED and stored (the walk keeps them so; genesis
// validation and the invariants check it), so none is VOTING and each one's
// key is known without a read. They are still visited, unread, where the
// full scan would meet them, because that pagination's offset counts store
// entries, not results, and its next_key can be the key of any entry after
// a full page (or, with count_total, the last entry it met): an offset
// counts the finalized dates as it did, and a next_key can name one.
func votingPage[T any](ctx context.Context, q Querier, typeID string, pageReq *query.PageRequest,
	transform func(types.Distribution) (T, error),
) ([]T, *query.PageResponse, error) {
	// The SDK's defaults (initPageRequestDefaults).
	req := query.PageRequest{}
	if pageReq != nil {
		req = *pageReq
	}
	if len(req.Key) == 0 {
		req.Key = nil
	}
	if req.Limit == 0 {
		req.Limit = query.DefaultLimit
		req.CountTotal = true
	}
	if req.Offset > 0 && req.Key != nil {
		return nil, nil, fmt.Errorf("invalid request, either offset or key is expected, got both")
	}
	codec := q.Keeper.Distributions.KeyCodec()
	encode := func(k collections.Pair[string, uint32]) ([]byte, error) {
		buf := make([]byte, codec.Size(k))
		_, err := codec.Encode(buf, k)
		return buf, err
	}

	var prefix []byte
	var states []types.DistributionTypeState
	if typeID != "" {
		var err error
		if prefix, err = encode(collections.PairPrefix[string, uint32](typeID)); err != nil {
			return nil, nil, err
		}
		s, err := q.Keeper.DistributionTypeStates.Get(ctx, typeID)
		switch {
		case errors.Is(err, collections.ErrNotFound):
		case err != nil:
			return nil, nil, err
		default:
			states = append(states, s)
		}
	} else {
		var err error
		if states, err = values(ctx, q.Keeper.DistributionTypeStates); err != nil {
			return nil, nil, err
		}
	}

	// The keys the full scan iterates: [lower, upper), nil for no bound.
	lower, upper := prefix, storetypes.PrefixEndBytes(prefix)
	if req.Key != nil {
		full := append(append([]byte{}, prefix...), req.Key...)
		if req.Reverse {
			upper = storetypes.PrefixEndBytes(full)
		} else {
			lower = full
		}
	}

	// Each type's dates in key order: the finalized ones (skipped), then the
	// rest (read).
	type segment struct {
		typ                  string
		typePrefix, from, to []byte // [from, to) is the range read; from is nil when none is
		skipFirst, skipLast  uint32 // the dates skipped, when hasSkipped
		hasSkipped           bool
	}
	segs := make([]segment, 0, len(states))
	for _, s := range states {
		tp, err := encode(collections.PairPrefix[string, uint32](s.DistributionType))
		if err != nil {
			return nil, nil, err
		}
		first, ok := q.defs.StartDay(s.DistributionType)
		if !ok {
			first = s.StartDay
		}
		seg := segment{typ: s.DistributionType, typePrefix: tp, to: storetypes.PrefixEndBytes(tp)}
		if s.LastFinalizedDay >= first {
			seg.skipFirst, seg.skipLast, seg.hasSkipped = first, s.LastFinalizedDay, true
		}
		if s.LastFinalizedDay != ^uint32(0) {
			if seg.from, err = encode(collections.Join(s.DistributionType, s.LastFinalizedDay+1)); err != nil {
				return nil, nil, err
			}
		}
		segs = append(segs, seg)
	}
	sort.Slice(segs, func(i, j int) bool { return bytes.Compare(segs[i].typePrefix, segs[j].typePrefix) < 0 })
	if req.Reverse {
		for i, j := 0, len(segs)-1; i < j; i, j = i+1, j-1 {
			segs[i], segs[j] = segs[j], segs[i]
		}
	}

	// scan calls fn with each key in the full scan's order, and the date
	// when it is read (nil for a skipped one), until fn says stop. Skipped
	// dates are visited only when withSkipped is set: only an offset and a
	// next_key without a request key can involve them.
	scan := func(withSkipped bool, fn func(key []byte, d *types.Distribution) (bool, error)) error {
		visitSkipped := func(seg segment) (bool, error) {
			if !withSkipped || !seg.hasSkipped {
				return false, nil
			}
			for n := uint64(0); n <= uint64(seg.skipLast-seg.skipFirst); n++ {
				day := seg.skipFirst + uint32(n)
				if req.Reverse {
					day = seg.skipLast - uint32(n)
				}
				key, err := encode(collections.Join(seg.typ, day))
				if err != nil {
					return false, err
				}
				if stop, err := fn(key, nil); err != nil || stop {
					return true, err
				}
			}
			return false, nil
		}
		visitRead := func(seg segment) (bool, error) {
			if seg.from == nil {
				return false, nil
			}
			from, to := seg.from, seg.to
			if lower != nil && bytes.Compare(lower, from) > 0 {
				from = lower
			}
			if upper != nil && (to == nil || bytes.Compare(upper, to) < 0) {
				to = upper
			}
			if to != nil && bytes.Compare(from, to) >= 0 {
				return false, nil
			}
			order := collections.OrderAscending
			if req.Reverse {
				order = collections.OrderDescending
			}
			it, err := q.Keeper.Distributions.IterateRaw(ctx, from, to, order)
			if err != nil {
				return false, err
			}
			defer it.Close()
			for ; it.Valid(); it.Next() {
				kv, err := it.KeyValue()
				if err != nil {
					return false, err
				}
				key, err := encode(kv.Key)
				if err != nil {
					return false, err
				}
				d := kv.Value
				if stop, err := fn(key, &d); err != nil || stop {
					return true, err
				}
			}
			return false, nil
		}
		for _, seg := range segs {
			first, second := visitSkipped, visitRead
			if req.Reverse {
				first, second = visitRead, visitSkipped
			}
			if stop, err := first(seg); err != nil || stop {
				return err
			}
			if stop, err := second(seg); err != nil || stop {
				return err
			}
		}
		return nil
	}
	voting := func(d *types.Distribution) bool { return d != nil && d.Status == types.StatusVoting }

	var (
		results []T
		count   uint64
		nextKey []byte
	)
	if req.Key != nil {
		// As the SDK's collFilteredPaginateByKey: a match is transformed
		// before the limit is checked, and next_key is the first match after
		// the page.
		err := scan(false, func(key []byte, d *types.Distribution) (bool, error) {
			if !voting(d) {
				return false, nil
			}
			tr, err := transform(*d)
			if err != nil {
				return false, err
			}
			if count == req.Limit {
				nextKey = key
				return true, nil
			}
			results = append(results, tr)
			count++
			return false, nil
		})
		if err != nil {
			return nil, nil, err
		}
	} else {
		// As the SDK's collFilteredPaginateNoKey: the offset skips entries,
		// matching or not; after a full page next_key is the next entry and,
		// with count_total, every later entry is visited to count the matches,
		// next_key moving on until one matches.
		var skippedForOffset uint64
		err := scan(true, func(key []byte, d *types.Distribution) (bool, error) {
			if skippedForOffset < req.Offset {
				skippedForOffset++
				return false, nil
			}
			switch {
			case count < req.Limit:
				if voting(d) {
					tr, err := transform(*d)
					if err != nil {
						return false, err
					}
					results = append(results, tr)
					count++
				}
			case count == req.Limit:
				nextKey = key
				if !req.CountTotal {
					return true, nil
				}
				if voting(d) {
					count++
				}
			default:
				if voting(d) {
					count++
				}
			}
			return false, nil
		})
		if err != nil {
			return nil, nil, err
		}
		if skippedForOffset < req.Offset {
			// An offset past the last entry: the SDK answers with nothing.
			return nil, new(query.PageResponse), nil
		}
	}
	page := &query.PageResponse{NextKey: nextKey}
	if req.Key == nil && req.CountTotal {
		page.Total = count + req.Offset
	}
	if len(page.NextKey) != 0 && prefix != nil {
		page.NextKey = page.NextKey[len(prefix):]
	}
	return results, page, nil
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
