package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// FinalizationPreview gives what would stop an APPROVED distribution from
// being finalized if it were checked now: the checks finalization itself
// makes (finalizationChecksFor, checks 5 to 10 of finalizeIfDue), with every
// check that can be made, each reason once with what explains it, in the
// order of the checks. An empty list means every check passes, not that the
// date is due: whether its challenge period has ended, it has open
// challenges, it is paused or the time between finalizations has passed is
// left out, and so are its open challenges themselves while its
// open_challenge_count is above 0.
//
// The date before it is the type's last finalized date when the date comes
// right after it, read and checked as the finalize walk reads it
// (previousFinalized); a date further on waits for the dates before it, and
// none is read. It writes, emits and logs nothing, and does not change
// finalization_blocked. It is always on: it reads the distribution, its type
// record, its round and candidate root, the date's other distributions and,
// when every other check passes, its challenges and its claims records.
//
// A record stored under another type's or date's key gives one problem,
// record_mismatch, naming the record and its wrong fields, whatever its
// status, and nothing else is checked. It fails with ErrDistributionNotFound
// when there is no distribution for the type and date, and with
// ErrDistributionNotApproved when it is not APPROVED.
func (q Querier) FinalizationPreview(ctx context.Context, req *types.QueryFinalizationPreviewRequest) (*types.QueryFinalizationPreviewResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Date)
	if err != nil {
		return nil, err
	}
	// A record stored under another type's or date's key: the Distribution
	// query returns it as it is, and the finalize walk ends at it and
	// finalizes nothing. Its fields cannot be trusted, so the preview gives
	// that one problem and makes no other check.
	key := collections.Join(req.DistributionType, day)
	if fields := distributionKeyMismatch(key, d); fields != "" {
		f := recordFault{"distribution", distributionKeyString(key), fields}
		return &types.QueryFinalizationPreviewResponse{
			Height:           sdk.UnwrapSDKContext(ctx).BlockHeight(),
			DistributionType: req.DistributionType,
			Date:             types.DateFromDay(day),
			Round:            d.Round,
			Problems:         []types.FinalizationProblem{{Reason: types.BlockedRecordMismatch, Detail: f.detail()}},
		}, nil
	}
	if d.Status != types.StatusApproved {
		return nil, types.ErrDistributionNotApproved.Wrapf("%s %s is %s", req.DistributionType, types.DateFromDay(day), d.Status.ShortName())
	}
	s, err := q.Keeper.DistributionTypes.Get(ctx, req.DistributionType)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrRecordMismatch.Wrapf("distribution type %s has no type record", req.DistributionType)
	} else if err != nil {
		return nil, err
	}
	var pd *types.Distribution
	var prevFault *recordFault
	if first, ok := q.defs.FirstDay(req.DistributionType); ok && d.Day > first && d.Day-1 <= s.LastFinalizedDay {
		if pd, prevFault, err = q.previousFinalized(ctx, d); err != nil {
			return nil, err
		}
	}
	res, err := q.finalizationChecksFor(ctx, s, d, pd, prevFault, false)
	if err != nil {
		return nil, err
	}
	return &types.QueryFinalizationPreviewResponse{
		Height:           sdk.UnwrapSDKContext(ctx).BlockHeight(),
		DistributionType: req.DistributionType,
		Date:             types.DateFromDay(day),
		Round:            d.Round,
		Problems:         res.failed.problems(),
	}, nil
}
