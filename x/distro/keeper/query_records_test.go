package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Every type, version and record query, on a chain that has recorded 2026-11-14
// to 11-16.
func TestRecordQueries(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	block(t, f, 13, at(t, "2026-11-17T00:00:01Z"))
	// One distribution moves on, as a later stage would move it.
	moved := distributionOf(t, f, "network", "2026-11-14")
	moved.Status = types.StatusApproved
	setDistribution(t, f, moved)
	q := queryServer(f)

	dt, err := q.DistributionType(f.Ctx, &types.QueryDistributionTypeRequest{Id: "network"})
	require.NoError(t, err)
	require.Equal(t, "network", dt.Entry.DistributionType.Id)
	require.Equal(t, "network", dt.Entry.State.DistributionType)
	_, err = q.DistributionType(f.Ctx, &types.QueryDistributionTypeRequest{Id: "other"})
	requireRegistered(t, err, types.ErrUnknownDistributionType)
	dts, err := q.DistributionTypes(f.Ctx, &types.QueryDistributionTypesRequest{})
	require.NoError(t, err)
	require.Len(t, dts.Entries, 2)
	require.Equal(t, "network", dts.Entries[0].DistributionType.Id)
	require.Equal(t, "staking", dts.Entries[1].DistributionType.Id)

	fp, ok := f.Keeper.TypeDefinitions().Fingerprint(1)
	require.True(t, ok)
	rt, err := q.RewardType(f.Ctx, &types.QueryRewardTypeRequest{AlgorithmVersion: 1, Id: "network.node.trust"})
	require.NoError(t, err)
	require.Equal(t, "network", rt.DistributionType)
	require.Equal(t, "network.node.trust", rt.RewardType.Id)
	require.Equal(t, fp[:], rt.Fingerprint)
	_, err = q.RewardType(f.Ctx, &types.QueryRewardTypeRequest{AlgorithmVersion: 1, Id: "x"})
	requireRegistered(t, err, types.ErrUnknownRewardType)
	rts, err := q.RewardTypes(f.Ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: 1, DistributionType: "staking"})
	require.NoError(t, err)
	require.Len(t, rts.RewardTypes, 2)
	require.Equal(t, fp[:], rts.Fingerprint)
	rts, err = q.RewardTypes(f.Ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: 1})
	require.NoError(t, err)
	require.Len(t, rts.RewardTypes, 4)
	for i := 1; i < len(rts.RewardTypes); i++ {
		require.Less(t, rts.RewardTypes[i-1].Id, rts.RewardTypes[i].Id, "sorted")
	}
	_, err = q.RewardTypes(f.Ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: 1, DistributionType: "other"})
	requireRegistered(t, err, types.ErrUnknownDistributionType)
	// The version is required, and must be one the code defines.
	_, err = q.RewardType(f.Ctx, &types.QueryRewardTypeRequest{Id: "network.node.trust"})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	_, err = q.RewardTypes(f.Ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: keepertest.FixtureVersions + 1})
	requireRegistered(t, err, types.ErrUnsupportedAlgorithmVersion)

	av, err := q.AlgorithmVersion(f.Ctx, &types.QueryAlgorithmVersionRequest{Version: 1})
	require.NoError(t, err)
	require.Equal(t, uint32(1), av.AlgorithmVersion.Version)
	_, err = q.AlgorithmVersion(f.Ctx, &types.QueryAlgorithmVersionRequest{Version: 2})
	requireRegistered(t, err, types.ErrAlgorithmVersionNotFound)
	avs, err := q.AlgorithmVersions(f.Ctx, &types.QueryAlgorithmVersionsRequest{})
	require.NoError(t, err)
	require.Len(t, avs.AlgorithmVersions, 1)
	active, err := q.ActiveAlgorithmVersion(f.Ctx, &types.QueryActiveAlgorithmVersionRequest{Day: "2026-11-14"})
	require.NoError(t, err)
	require.Equal(t, uint32(1), active.AlgorithmVersion.Version)
	_, err = q.ActiveAlgorithmVersion(f.Ctx, &types.QueryActiveAlgorithmVersionRequest{Day: "2026-09-30"})
	requireRegistered(t, err, types.ErrAlgorithmVersionNotFound)
	_, err = q.ActiveAlgorithmVersion(f.Ctx, &types.QueryActiveAlgorithmVersionRequest{Day: "nope"})
	requireRegistered(t, err, types.ErrInvalidDate)

	_, err = q.Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-13"})
	requireRegistered(t, err, types.ErrDistributionNotFound) // before the type's first date
	_, err = q.Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "other", Day: "2026-11-20"})
	requireRegistered(t, err, types.ErrUnknownDistributionType)
	_, err = q.Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "nope"})
	requireRegistered(t, err, types.ErrInvalidDate)

	snap, err := q.Snapshot(f.Ctx, &types.QuerySnapshotRequest{Day: "2026-11-15"})
	require.NoError(t, err)
	require.Equal(t, int64(11), snap.Snapshot.Height)
	_, err = q.Snapshot(f.Ctx, &types.QuerySnapshotRequest{Day: "2026-11-13"})
	requireRegistered(t, err, sdkerrors.ErrNotFound)
	snaps, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{})
	require.NoError(t, err)
	require.Len(t, snaps.Snapshots, 3)
	snaps, err = q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDay: "2026-11-15", ToDay: "2026-11-15"})
	require.NoError(t, err)
	require.Len(t, snaps.Snapshots, 1)
	require.Equal(t, day(t, "2026-11-15"), snaps.Snapshots[0].Day)
	_, err = q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDay: "15/11/2026"})
	requireRegistered(t, err, types.ErrInvalidDate)

	d, err := q.Distribution(f.Ctx, &types.QueryDistributionRequest{DistributionType: "staking", Day: "2026-11-16"})
	require.NoError(t, err)
	require.Equal(t, types.StatusVoting, d.Distribution.Status)
	require.False(t, d.Paused)
	_, err = q.Distribution(f.Ctx, &types.QueryDistributionRequest{DistributionType: "staking", Day: "2026-11-17"})
	requireRegistered(t, err, types.ErrDistributionNotFound)

	count := func(req *types.QueryDistributionsRequest) int {
		res, err := q.Distributions(f.Ctx, req)
		require.NoError(t, err)
		return len(res.Distributions)
	}
	require.Equal(t, 6, count(&types.QueryDistributionsRequest{}))
	require.Equal(t, 3, count(&types.QueryDistributionsRequest{DistributionType: "network"}))
	require.Equal(t, 2, count(&types.QueryDistributionsRequest{DistributionType: "network", Status: types.StatusVoting}))
	require.Equal(t, 1, count(&types.QueryDistributionsRequest{DistributionType: "network", Status: types.StatusApproved}))
	require.Equal(t, 5, count(&types.QueryDistributionsRequest{Status: types.StatusVoting}))
	require.Equal(t, 2, count(&types.QueryDistributionsRequest{FromDay: "2026-11-16"}))
	require.Equal(t, 1, count(&types.QueryDistributionsRequest{DistributionType: "network", Status: types.StatusVoting, ToDay: "2026-11-15"}))

	ud, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{})
	require.NoError(t, err)
	n := 0
	for _, ut := range ud.Types {
		n += len(ut.Distributions)
	}
	require.Equal(t, 6, n, "every date not finalized, whatever its status")
	ud, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network"})
	require.NoError(t, err)
	require.Len(t, ud.Types, 1)
	nd := ud.Types[0].Distributions
	require.Len(t, nd, 3)
	var votingDay uint32
	for _, u := range nd {
		if u.Status == types.StatusVoting {
			votingDay = u.Day
			break
		}
	}
	require.Equal(t, "2026-11-15", types.DateFromDay(votingDay))
	require.Equal(t, int64(11), nd[1].SnapshotHeight)
	for _, u := range nd {
		if u.Status != types.StatusApproved {
			require.Empty(t, u.ApprovedRoot, "only an approved date carries its approved root")
		}
	}
	// Paged one at a time.
	page, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network",
		Pagination: &query.PageRequest{Limit: 1}})
	require.NoError(t, err)
	require.Len(t, page.Types[0].Distributions, 1)
	for i := 1; i < 3; i++ {
		page, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network",
			Pagination: &query.PageRequest{Limit: 1, Key: page.Pagination.NextKey}})
		require.NoError(t, err)
		require.Len(t, page.Types[0].Distributions, 1)
		require.Equal(t, nd[i].Day, page.Types[0].Distributions[0].Day)
	}
	require.Empty(t, page.Pagination.NextKey)

	// Every handler that reads its request refuses a nil one.
	for name, call := range map[string]func() error{
		"DistributionType":       func() error { _, err := q.DistributionType(f.Ctx, nil); return err },
		"DistributionTypes":      func() error { _, err := q.DistributionTypes(f.Ctx, nil); return err },
		"RewardType":             func() error { _, err := q.RewardType(f.Ctx, nil); return err },
		"RewardTypes":            func() error { _, err := q.RewardTypes(f.Ctx, nil); return err },
		"AlgorithmVersion":       func() error { _, err := q.AlgorithmVersion(f.Ctx, nil); return err },
		"AlgorithmVersions":      func() error { _, err := q.AlgorithmVersions(f.Ctx, nil); return err },
		"ActiveAlgorithmVersion": func() error { _, err := q.ActiveAlgorithmVersion(f.Ctx, nil); return err },
		"Limits":                 func() error { _, err := q.Limits(f.Ctx, nil); return err },
		"SupportedAlgorithmVersions": func() error {
			_, err := q.SupportedAlgorithmVersions(f.Ctx, nil)
			return err
		},
		"TreeFormatVersion":        func() error { _, err := q.TreeFormatVersion(f.Ctx, nil); return err },
		"Snapshot":                 func() error { _, err := q.Snapshot(f.Ctx, nil); return err },
		"Snapshots":                func() error { _, err := q.Snapshots(f.Ctx, nil); return err },
		"Distribution":             func() error { _, err := q.Distribution(f.Ctx, nil); return err },
		"Distributions":            func() error { _, err := q.Distributions(f.Ctx, nil); return err },
		"UnfinalizedDistributions": func() error { _, err := q.UnfinalizedDistributions(f.Ctx, nil); return err },
	} {
		require.Equal(t, codes.InvalidArgument, status.Code(call()), name)
	}
}
