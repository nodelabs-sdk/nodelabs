package keeper

import (
	"context"
	"errors"
	"math"
	"slices"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// pagedDistributions pages through the distributions of one type, or of
// every type, in status (any, when UNSPECIFIED) and in r, in (type, day)
// order, each with whether it is paused.
//
// The types come from their type records, in id order: each type's record
// is read once per request, and gives the pause of all its dates. For each
// type the store is read from (type, from_day) to (type, to_day) only, so a
// date outside the range is never read, for any type. The status filter is
// checked on the dates in the range; there is no status index (D-125).
//
// The page runs over the distributions the query selects, as the SDK's
// collection pagination does: key is the store key (type, day) of the first
// distribution to return, as next_key gives it, so a page continues across
// the boundary between two types; limit defaults to 100, and with no limit
// count_total is on; count_total counts every distribution selected, given
// only with no key; offset skips that many selected distributions and may
// not be given with a key; reverse walks the types and their dates in
// descending order, from the key down when one is given. next_key is the
// key of the next selected distribution, empty when there is none.
func (q Querier) pagedDistributions(ctx context.Context, distributionType string, status types.DistributionStatus, r dayRange,
	pageReq *query.PageRequest,
) ([]types.DistributionInfo, *query.PageResponse, error) {
	page := query.PageRequest{}
	if pageReq != nil {
		page = *pageReq
	}
	if len(page.Key) == 0 {
		page.Key = nil
	}
	if page.Limit == 0 {
		page.Limit = query.DefaultLimit
		page.CountTotal = true
	}
	if page.Offset > 0 && page.Key != nil {
		return nil, nil, sdkerrors.ErrInvalidRequest.Wrap("either offset or key is expected, got both")
	}
	codec := q.Keeper.Distributions.KeyCodec()
	var at *collections.Pair[string, uint32]
	if page.Key != nil {
		n, k, err := codec.Decode(page.Key)
		if err != nil || n != len(page.Key) {
			return nil, nil, sdkerrors.ErrInvalidRequest.Wrap("invalid pagination key")
		}
		if distributionType != "" && k.K1() != distributionType {
			return nil, nil, sdkerrors.ErrInvalidRequest.Wrap("pagination key is of another type")
		}
		at = &k
	}

	var states []types.DistributionType
	if distributionType != "" {
		s, err := q.Keeper.DistributionTypes.Get(ctx, distributionType)
		switch {
		case errors.Is(err, collections.ErrNotFound):
		case err != nil:
			return nil, nil, err
		default:
			states = append(states, s)
		}
	} else {
		var err error
		if states, err = values(ctx, q.Keeper.DistributionTypes); err != nil {
			return nil, nil, err
		}
	}
	if page.Reverse {
		slices.Reverse(states)
	}

	var (
		out      = []types.DistributionInfo{}
		selected uint64
		skip     = page.Offset
		nextKey  []byte
	)
	for _, s := range states {
		rng, ok := distributionRange(s.Id, r, at, page.Reverse)
		if !ok {
			continue
		}
		err := q.Keeper.Distributions.Walk(ctx, rng, func(k collections.Pair[string, uint32], d types.Distribution) (bool, error) {
			if status != types.DistributionStatus_DISTRIBUTION_STATUS_UNSPECIFIED && d.Status != status {
				return false, nil
			}
			selected++
			switch {
			case skip > 0:
				skip--
			case uint64(len(out)) < page.Limit:
				count, total, err := q.claimedOf(ctx, d)
				if err != nil {
					return true, err
				}
				out = append(out, distributionInfo(d, types.IsPaused(s, d.Day), count, total))
			case nextKey == nil:
				buf := make([]byte, codec.Size(k))
				if _, err := codec.Encode(buf, k); err != nil {
					return true, err
				}
				nextKey = buf
				return !page.CountTotal, nil
			}
			return false, nil
		})
		if err != nil {
			return nil, nil, err
		}
		if nextKey != nil && !page.CountTotal {
			break
		}
	}
	resp := &query.PageResponse{NextKey: nextKey}
	if page.CountTotal && page.Key == nil {
		resp.Total = selected
	}
	return out, resp, nil
}

// distributionRange is the store range of one type's dates a page reads:
// the request's day range, narrowed by the page key. A type the key has
// passed, or a range that is empty, gives false.
func distributionRange(distributionType string, r dayRange, at *collections.Pair[string, uint32], reverse bool,
) (*collections.PairRange[string, uint32], bool) {
	lo, hi := uint32(0), uint32(math.MaxUint32)
	if r.from != nil {
		lo = *r.from
	}
	if r.to != nil {
		hi = *r.to
	}
	if at != nil {
		switch {
		case at.K1() == distributionType && reverse:
			hi = min(hi, at.K2())
		case at.K1() == distributionType:
			lo = max(lo, at.K2())
		case reverse && distributionType > at.K1(), !reverse && distributionType < at.K1():
			return nil, false
		}
	}
	if lo > hi {
		return nil, false
	}
	rng := collections.NewPrefixedPairRange[string, uint32](distributionType).StartInclusive(lo).EndInclusive(hi)
	if reverse {
		rng = rng.Descending()
	}
	return rng, true
}

// distributionInfo is a distribution's entry in Query/Distributions: every
// field of its record, paused, and its claimed count and total (claimedOf).
func distributionInfo(d types.Distribution, paused bool, count uint64, total sdkmath.Int) types.DistributionInfo {
	return types.DistributionInfo{
		DistributionType:          d.DistributionType,
		Day:                       d.Day,
		Status:                    d.Status,
		Round:                     d.Round,
		NextTallyTime:             d.NextTallyTime,
		Root:                      d.Root,
		SummaryRoot:               d.SummaryRoot,
		RewardsRoot:               d.RewardsRoot,
		Summary:                   d.Summary,
		ChallengePeriodEndTime:    d.ChallengePeriodEndTime,
		MinChallengePeriodEndTime: d.MinChallengePeriodEndTime,
		FinalizedHeight:           d.FinalizedHeight,
		FinalizedTime:             d.FinalizedTime,
		ClosedHeight:              d.ClosedHeight,
		ClosedTime:                d.ClosedTime,
		ClaimedRewardCount:        count,
		ClaimedRewardTotal:        total,
		FinalizationBlocked:       d.FinalizationBlocked,
		OpenChallengeCount:        d.OpenChallengeCount,
		Paused:                    paused,
	}
}

// claimedOf is how many of a distribution's rewards are claimed and how much,
// from its claims record (Technical reference 9): 0 and 0 for a distribution
// not FINALIZED or CLOSED, which has none. A finalized distribution with no
// claims record, or one stored under another key, fails with
// ErrRecordMismatch: it is never shown as having nothing claimed.
func (q Querier) claimedOf(ctx context.Context, d types.Distribution) (uint64, sdkmath.Int, error) {
	if !types.IsFinalized(d) {
		return 0, sdkmath.ZeroInt(), nil
	}
	key := collections.Join(d.DistributionType, d.Day)
	c, fault, err := q.Keeper.getClaims(ctx, key)
	if err != nil {
		return 0, sdkmath.Int{}, err
	}
	if fault == "" && c.ClaimedRewardTotal.IsNil() {
		fault = "claimed_reward_total unset"
	}
	if fault != "" {
		return 0, sdkmath.Int{}, types.ErrRecordMismatch.Wrapf("%s is %s, but its claims record: %s", claimWhere(key), d.Status.ShortName(), fault)
	}
	return c.ClaimedRewardCount, c.ClaimedRewardTotal, nil
}
