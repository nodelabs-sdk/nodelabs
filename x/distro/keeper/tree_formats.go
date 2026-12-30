package keeper

import (
	"context"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// SDK Tree Format versions (D-172, D-173, D-151). Which version a date uses
// is in the network's list (types.TreeFormats); which versions the running
// code supports is merkle.SupportedFormatVersions. Votes and the tally use
// the date's version under the running code; claims use the version stored
// with the approved summary and never read the list.

// treeFormatVersion returns the SDK Tree Format version the network's list
// gives day: the one with the latest effective date on or before it, or 0
// for a date before the first, which has none. A vote for a date with none
// fails with ErrUnsupportedFormatVersion, and a tally approves nothing for
// it.
func (k Keeper) treeFormatVersion(day uint32) uint32 {
	return k.treeFormats.VersionForDay(day)
}

// TreeFormats returns every SDK Tree Format version in the network's list,
// in date order, each with its effective date as text (D-173). The list is
// fixed in code and validated when the keeper is built, so it is never
// empty.
func (q Querier) TreeFormats(_ context.Context, req *types.QueryTreeFormatsRequest) (*types.QueryTreeFormatsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	out := make([]types.TreeFormatView, 0, len(q.treeFormats))
	for _, f := range q.treeFormats {
		out = append(out, types.NewTreeFormatView(f))
	}
	return &types.QueryTreeFormatsResponse{TreeFormats: out}, nil
}
