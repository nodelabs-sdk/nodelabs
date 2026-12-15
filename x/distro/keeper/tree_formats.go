package keeper

import (
	"context"
	"sort"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// SDK Tree Format versions (D-172, D-173, D-151). Which version a date uses
// is the network's code's answer (types.TreeFormats); which versions the
// running code supports is merkle.SupportedFormatVersions. Votes and the
// tally use the date's version under the running code; claims use the
// version stored with the approved summary and never ask the network's
// code.

// treeFormatVersion returns the SDK Tree Format version the network's code
// gives day, or 0 when it gives no usable version.
//
// The design gives TreeFormatVersionForDate no error return. This rule is
// ours, not the design's: an answer of 0, or a panic in the network's
// method, means the date has no usable version, so a vote for it fails with
// ErrUnsupportedFormatVersion, a tally approves nothing for it, and the
// queries report version 0 as not supported. The method takes no context
// and so reads no state and uses no gas; a panic in it is recovered like a
// panic in the limit rules (D-150), so it can never halt the chain.
func (k Keeper) treeFormatVersion(day uint32) (v uint32) {
	defer func() {
		if r := recover(); r != nil {
			v = 0
		}
	}()
	return k.treeFormats.TreeFormatVersionForDate(day)
}

// TreeFormatVersion returns the SDK Tree Format version the network's code
// gives a date and whether the running code supports it (D-173). A date
// with no usable version reads version 0, not supported.
func (q Querier) TreeFormatVersion(_ context.Context, req *types.QueryTreeFormatVersionRequest) (*types.QueryTreeFormatVersionResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	day, err := types.DayFromDate(req.Day)
	if err != nil {
		return nil, err
	}
	v := q.treeFormatVersion(day)
	return &types.QueryTreeFormatVersionResponse{TreeFormatVersion: v, Supported: merkle.IsSupportedFormat(v)}, nil
}

// TreeFormatVersionsInUse returns the SDK Tree Format versions used by
// distributions that are not closed, each once, ascending, and whether the
// running code supports each (D-151). A distribution with an approved
// summary stored (summary_root set: APPROVED, FINALIZED, or STALE after
// approval) counts under the version stored with it, which its claims use;
// one with none yet counts under the version the network's code gives its
// date, which its votes need. A date with no usable version counts under 0.
//
// It walks every distribution: there is no status index (D-125), and it
// adds no state. It is meant for release checks, not for apps to poll.
//
// It reads nothing from the request, so a nil request is accepted, like the
// other such queries.
func (q Querier) TreeFormatVersionsInUse(ctx context.Context, _ *types.QueryTreeFormatVersionsInUseRequest) (*types.QueryTreeFormatVersionsInUseResponse, error) {
	seen := map[uint32]struct{}{}
	err := q.Keeper.Distributions.Walk(ctx, nil, func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		if d.Status == types.StatusClosed {
			return false, nil
		}
		if len(d.SummaryRoot) != 0 {
			seen[d.Summary.TreeFormatVersion] = struct{}{}
		} else {
			seen[q.treeFormatVersion(d.Day)] = struct{}{}
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]types.TreeFormatVersionInUse, 0, len(seen))
	for v := range seen {
		out = append(out, types.TreeFormatVersionInUse{TreeFormatVersion: v, Supported: merkle.IsSupportedFormat(v)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TreeFormatVersion < out[j].TreeFormatVersion })
	return &types.QueryTreeFormatVersionsInUseResponse{Versions: out}, nil
}
