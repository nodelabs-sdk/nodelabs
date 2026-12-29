package keeper

import (
	"context"
	"slices"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// pagedDistributions pages through the distributions of one type, or of
// every type, in statuses (any, when nil) and in r, in (type, date) order,
// each as Distribution gives it (distributionView).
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
func (q Querier) pagedDistributions(ctx context.Context, distributionType string, statuses map[types.DistributionStatus]bool, r dayRange,
	pageReq *query.PageRequest,
) ([]types.DistributionView, *query.PageResponse, error) {
	page, err := pageRequest(pageReq)
	if err != nil {
		return nil, nil, err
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

	states, err := q.typeRecords(ctx, distributionType)
	if err != nil {
		return nil, nil, err
	}
	if page.Reverse {
		slices.Reverse(states)
	}

	var (
		out      = []types.DistributionView{}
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
			if statuses != nil && !statuses[d.Status] {
				return false, nil
			}
			selected++
			switch {
			case skip > 0:
				skip--
			case uint64(len(out)) < page.Limit:
				v, err := q.distributionView(ctx, d, types.IsPaused(s, d.Day))
				if err != nil {
					return true, err
				}
				out = append(out, v)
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
	lo, hi := r.bounds()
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
