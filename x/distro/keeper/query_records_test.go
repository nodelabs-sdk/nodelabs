package keeper_test

import (
	"slices"
	"testing"

	"cosmossdk.io/collections"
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
	require.Equal(t, types.DistributionTypeView{Id: "network", LastFinalizedDate: "2026-11-13"}, dt.DistributionType,
		"nothing finalized: the day before its first date, worked out from the algorithms")
	_, err = q.DistributionType(f.Ctx, &types.QueryDistributionTypeRequest{Id: "other"})
	requireRegistered(t, err, types.ErrUnknownDistributionType)
	dts, err := q.DistributionTypes(f.Ctx, &types.QueryDistributionTypesRequest{})
	require.NoError(t, err)
	require.Len(t, dts.DistributionTypes, 2)
	require.Equal(t, "network", dts.DistributionTypes[0].Id)
	require.Equal(t, "staking", dts.DistributionTypes[1].Id)

	av, err := q.Algorithm(f.Ctx, &types.QueryAlgorithmRequest{Number: 1})
	require.NoError(t, err)
	require.Equal(t, uint32(1), av.Algorithm.Number)
	require.Equal(t, "2026-11-14", av.Algorithm.EffectiveDate)
	_, err = q.Algorithm(f.Ctx, &types.QueryAlgorithmRequest{Number: 2})
	requireRegistered(t, err, types.ErrAlgorithmNotFound)
	avs, err := q.Algorithms(f.Ctx, &types.QueryAlgorithmsRequest{})
	require.NoError(t, err)
	require.Len(t, avs.Algorithms, 1)

	al, err := q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: "2026-11-14"})
	require.NoError(t, err)
	require.Equal(t, uint32(1), al.Algorithm)
	require.Equal(t, "2026-11-14", al.Date)
	require.Len(t, al.Allocations, 2)
	require.Equal(t, "network", al.Allocations[0].DistributionType)
	require.Equal(t, "staking", al.Allocations[1].DistributionType)
	_, err = q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: "2026-11-13"})
	requireRegistered(t, err, types.ErrAlgorithmNotFound) // before the first algorithm
	_, err = q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: "nope"})
	requireRegistered(t, err, types.ErrInvalidDate)

	snap, err := q.Snapshot(f.Ctx, &types.QuerySnapshotRequest{Date: "2026-11-15"})
	require.NoError(t, err)
	require.Equal(t, types.SnapshotView{Date: "2026-11-15", Height: 11}, snap.Snapshot)
	_, err = q.Snapshot(f.Ctx, &types.QuerySnapshotRequest{Date: "2026-11-13"})
	requireRegistered(t, err, sdkerrors.ErrNotFound)
	snaps, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{})
	require.NoError(t, err)
	require.Len(t, snaps.Snapshots, 3)
	snaps, err = q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "2026-11-15", ToDate: "2026-11-15"})
	require.NoError(t, err)
	require.Len(t, snaps.Snapshots, 1)
	require.Equal(t, "2026-11-15", snaps.Snapshots[0].Date)
	_, err = q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "15/11/2026"})
	requireRegistered(t, err, types.ErrInvalidDate)
	_, err = q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "2026-11-16", ToDate: "2026-11-15"})
	requireRegistered(t, err, types.ErrInvalidDate)

	d, err := q.Distribution(f.Ctx, &types.QueryDistributionRequest{DistributionType: "staking", Date: "2026-11-16"})
	require.NoError(t, err)
	require.Equal(t, types.StatusVoting, d.Distribution.Status)
	require.False(t, d.Distribution.Paused)
	require.Equal(t, "2026-11-16", d.Distribution.Date)
	_, err = q.Distribution(f.Ctx, &types.QueryDistributionRequest{DistributionType: "staking", Date: "2026-11-17"})
	requireRegistered(t, err, types.ErrDistributionNotFound)

	count := func(req *types.QueryDistributionsRequest) int {
		res, err := q.Distributions(f.Ctx, req)
		require.NoError(t, err)
		return len(res.Distributions)
	}
	require.Equal(t, 6, count(&types.QueryDistributionsRequest{}))
	require.Equal(t, 3, count(&types.QueryDistributionsRequest{DistributionType: "network"}))
	require.Equal(t, 2, count(&types.QueryDistributionsRequest{DistributionType: "network", Status: []types.DistributionStatus{types.StatusVoting}}))
	require.Equal(t, 1, count(&types.QueryDistributionsRequest{DistributionType: "network", Status: []types.DistributionStatus{types.StatusApproved}}))
	require.Equal(t, 5, count(&types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusVoting}}))
	require.Equal(t, 2, count(&types.QueryDistributionsRequest{FromDate: "2026-11-16"}))
	require.Equal(t, 1, count(&types.QueryDistributionsRequest{DistributionType: "network", Status: []types.DistributionStatus{types.StatusVoting}, ToDate: "2026-11-15"}))
	require.Equal(t, 6, count(&types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusVoting, types.StatusApproved}}), "several statuses")
	require.Equal(t, 0, count(&types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusFinalized}}))
	// Refused before anything is read: an unknown type, a status that is not
	// a real one, and a to_date before from_date.
	_, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: "other"})
	requireRegistered(t, err, types.ErrUnknownDistributionType)
	for _, bad := range []types.DistributionStatus{types.DistributionStatus_DISTRIBUTION_STATUS_UNSPECIFIED, 99} {
		_, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusVoting, bad}})
		require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "status %d", bad)
	}
	_, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{FromDate: "2026-11-16", ToDate: "2026-11-15"})
	requireRegistered(t, err, types.ErrInvalidDate)

	ud, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{})
	require.NoError(t, err)
	require.Len(t, ud.Distributions, 6, "every date not finalized, whatever its status")
	ud, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network"})
	require.NoError(t, err)
	nd := ud.Distributions
	require.Len(t, nd, 3)
	var votingDate string
	for _, u := range nd {
		require.Equal(t, "network", u.DistributionType)
		if u.Status == types.StatusVoting {
			votingDate = u.Date
			break
		}
	}
	require.Equal(t, "2026-11-15", votingDate)
	require.Equal(t, int64(11), nd[1].SnapshotHeight)
	for _, u := range nd {
		if u.Status != types.StatusApproved {
			require.Empty(t, u.Root, "only an approved date carries its root")
		}
	}
	_, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "other"})
	requireRegistered(t, err, types.ErrUnknownDistributionType)
	// Paged one at a time.
	page, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network",
		Pagination: &query.PageRequest{Limit: 1}})
	require.NoError(t, err)
	require.Len(t, page.Distributions, 1)
	for i := 1; i < 3; i++ {
		page, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network",
			Pagination: &query.PageRequest{Limit: 1, Key: page.Pagination.NextKey}})
		require.NoError(t, err)
		require.Len(t, page.Distributions, 1)
		require.Equal(t, nd[i].Date, page.Distributions[0].Date)
	}
	require.Empty(t, page.Pagination.NextKey)
	// A key is one store key and nothing more: a real key with a byte after
	// it is refused.
	first, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network",
		Pagination: &query.PageRequest{Limit: 1}})
	require.NoError(t, err)
	require.NotEmpty(t, first.Pagination.NextKey)
	_, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network",
		Pagination: &query.PageRequest{Limit: 1, Key: append(slices.Clone(first.Pagination.NextKey), 0)}})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "a key with a byte after it")

	// Every handler that reads its request refuses a nil one.
	for name, call := range map[string]func() error{
		"DistributionType":         func() error { _, err := q.DistributionType(f.Ctx, nil); return err },
		"DistributionTypes":        func() error { _, err := q.DistributionTypes(f.Ctx, nil); return err },
		"Algorithm":                func() error { _, err := q.Algorithm(f.Ctx, nil); return err },
		"Algorithms":               func() error { _, err := q.Algorithms(f.Ctx, nil); return err },
		"Allocations":              func() error { _, err := q.Allocations(f.Ctx, nil); return err },
		"TreeFormats":              func() error { _, err := q.TreeFormats(f.Ctx, nil); return err },
		"Actions":                  func() error { _, err := q.Actions(f.Ctx, nil); return err },
		"TrustedOperators":         func() error { _, err := q.TrustedOperators(f.Ctx, nil); return err },
		"DistributionRound":        func() error { _, err := q.DistributionRound(f.Ctx, nil); return err },
		"DistributionRounds":       func() error { _, err := q.DistributionRounds(f.Ctx, nil); return err },
		"VotingAgent":              func() error { _, err := q.VotingAgent(f.Ctx, nil); return err },
		"VotingAgents":             func() error { _, err := q.VotingAgents(f.Ctx, nil); return err },
		"Vote":                     func() error { _, err := q.Vote(f.Ctx, nil); return err },
		"Votes":                    func() error { _, err := q.Votes(f.Ctx, nil); return err },
		"VoteAllowance":            func() error { _, err := q.VoteAllowance(f.Ctx, nil); return err },
		"CandidateRoots":           func() error { _, err := q.CandidateRoots(f.Ctx, nil); return err },
		"Tally":                    func() error { _, err := q.Tally(f.Ctx, nil); return err },
		"RootTallies":              func() error { _, err := q.RootTallies(f.Ctx, nil); return err },
		"Challenge":                func() error { _, err := q.Challenge(f.Ctx, nil); return err },
		"Challenges":               func() error { _, err := q.Challenges(f.Ctx, nil); return err },
		"ChallengeSupporters":      func() error { _, err := q.ChallengeSupporters(f.Ctx, nil); return err },
		"GranteeGrants":            func() error { _, err := q.GranteeGrants(f.Ctx, nil); return err },
		"Snapshot":                 func() error { _, err := q.Snapshot(f.Ctx, nil); return err },
		"Snapshots":                func() error { _, err := q.Snapshots(f.Ctx, nil); return err },
		"Distribution":             func() error { _, err := q.Distribution(f.Ctx, nil); return err },
		"Distributions":            func() error { _, err := q.Distributions(f.Ctx, nil); return err },
		"UnfinalizedDistributions": func() error { _, err := q.UnfinalizedDistributions(f.Ctx, nil); return err },
		"ClaimedRewards":           func() error { _, err := q.ClaimedRewards(f.Ctx, nil); return err },
	} {
		require.Equal(t, codes.InvalidArgument, status.Code(call()), name)
	}
}

// Snapshots reads only its range: from from_date, stopping after to_date,
// in date order, paged as the SDK's collection pagination pages, forward
// and in reverse, with count_total counting the whole range.
func TestSnapshotsRangePaging(t *testing.T) {
	f := keepertest.NewFixture(t)
	first := day(t, "2026-11-01")
	for i := uint32(0); i < 10; i++ {
		require.NoError(t, f.Keeper.Snapshots.Set(f.Ctx, first+i, types.Snapshot{Day: first + i, Height: int64(100 + i)}))
	}
	q := queryServer(f)
	dates := func(ss []types.SnapshotView) []string {
		out := []string{}
		for _, s := range ss {
			out = append(out, s.Date)
		}
		return out
	}
	res, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "2026-11-03", ToDate: "2026-11-06"})
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06"}, dates(res.Snapshots))
	require.Zero(t, res.Pagination.Total, "not counted unless asked")
	require.Empty(t, res.Pagination.NextKey)
	res, err = q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "2026-11-03", ToDate: "2026-11-06", Pagination: &query.PageRequest{CountTotal: true}})
	require.NoError(t, err)
	require.Equal(t, uint64(4), res.Pagination.Total, "counted when asked")

	// In reverse the first page is the range's newest dates, newest first,
	// and the page from its key continues downwards.
	newest, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "2026-11-02", ToDate: "2026-11-08",
		Pagination: &query.PageRequest{Limit: 3, Reverse: true}})
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-08", "2026-11-07", "2026-11-06"}, dates(newest.Snapshots))
	older, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "2026-11-02", ToDate: "2026-11-08",
		Pagination: &query.PageRequest{Key: newest.Pagination.NextKey, Limit: 3, Reverse: true}})
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-05", "2026-11-04", "2026-11-03"}, dates(older.Snapshots))

	for _, reverse := range []bool{false, true} {
		var got []string
		var key []byte
		for pages := 0; ; pages++ {
			require.Less(t, pages, 10)
			page, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "2026-11-02", ToDate: "2026-11-08",
				Pagination: &query.PageRequest{Key: key, Limit: 3, CountTotal: true, Reverse: reverse}})
			require.NoError(t, err)
			if key == nil {
				require.Equal(t, uint64(7), page.Pagination.Total)
			} else {
				require.Zero(t, page.Pagination.Total, "no total after a key")
			}
			got = append(got, dates(page.Snapshots)...)
			if len(page.Pagination.NextKey) == 0 {
				break
			}
			key = page.Pagination.NextKey
		}
		want := []string{"2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06", "2026-11-07", "2026-11-08"}
		if reverse {
			slices.Reverse(want)
		}
		require.Equal(t, want, got, "reverse %v", reverse)
	}
	page, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{Pagination: &query.PageRequest{Offset: 8}})
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-09", "2026-11-10"}, dates(page.Snapshots))
	_, err = q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{Pagination: &query.PageRequest{Offset: 1, Key: []byte{0, 0, 0, 1}}})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	_, err = q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{Pagination: &query.PageRequest{Key: []byte{1}}})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	// A key is one store key and nothing more: a real key with a byte after
	// it is refused.
	_, err = q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{Pagination: &query.PageRequest{Key: append(slices.Clone(newest.Pagination.NextKey), 0)}})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "a key with a byte after it")
	empty, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "2027-01-01"})
	require.NoError(t, err)
	require.Empty(t, empty.Snapshots)

	// The read starts at from_date and stops after to_date.
	r := storeReads(t, f, func() {
		_, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{FromDate: "2026-11-04", ToDate: "2026-11-05"})
		require.NoError(t, err)
	})
	require.LessOrEqual(t, r.Entries, 3, "the two dates in range, and at most one key past it")
}

// A known type that has not started, with no type record yet: Distributions
// and UnfinalizedDistributions give empty lists, not an error, whether the
// type is named or not.
func TestQueriesOfATypeNotStarted(t *testing.T) {
	f := typedFixture(t, "2026-11-20")
	_, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.ErrorIs(t, err, collections.ErrNotFound)
	q := queryServer(f)
	for _, typ := range []string{"network", ""} {
		ds, err := q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: typ})
		require.NoError(t, err, typ)
		require.Empty(t, ds.Distributions, typ)
		ud, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: typ})
		require.NoError(t, err, typ)
		require.Empty(t, ud.Distributions, typ)
	}
}

// UnfinalizedDistributions with nothing unfinalized: a type started whose
// last finalized date is its last date gives an empty list.
func TestUnfinalizedDistributionsNothingUnfinalized(t *testing.T) {
	f := typedFixture(t, "2026-11-20")
	for _, typ := range []string{"network", "staking"} {
		require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, typ, types.DistributionType{Id: typ, LastFinalizedDay: day(t, "2026-11-19")}))
	}
	q := queryServer(f)
	for _, typ := range []string{"network", ""} {
		ud, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: typ})
		require.NoError(t, err, typ)
		require.Empty(t, ud.Distributions, typ)
	}
}

// UnfinalizedDistributions gives a date in round 0 with no round opened,
// and a date in a later round with that round's opened height and time,
// not its first round's.
func TestUnfinalizedDistributionsRounds(t *testing.T) {
	lc := recordsChain(t)
	ctx := lc.tx(t, "2026-12-08T10:00:05Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-12-03"))
	resetAndReopen(t, lc, at(t, "2026-12-08T11:00:00Z"))
	// Dec 7 is put back to round 0, never opened.
	d7 := lc.dist(t, "2026-12-07")
	d7.Status, d7.Round, d7.NextTallyTime = types.StatusWaiting, 0, nil
	setDistribution(t, lc.Fixture, d7)

	ud, err := queryServer(lc.Fixture).UnfinalizedDistributions(lc.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network"})
	require.NoError(t, err)
	byDate := map[string]types.UnfinalizedDistribution{}
	for _, u := range ud.Distributions {
		byDate[u.Date] = u
	}
	r1, r2 := lc.round(t, "2026-12-03", 1), lc.round(t, "2026-12-03", 2)
	require.NotEqual(t, r1.OpenedHeight, r2.OpenedHeight)
	later := byDate["2026-12-03"]
	require.Equal(t, uint32(2), later.Round)
	require.Equal(t, types.StatusVoting, later.Status)
	require.Equal(t, r2.OpenedHeight, later.RoundOpenedHeight)
	require.NotNil(t, later.RoundOpenedTime)
	require.Equal(t, r2.OpenedTime, *later.RoundOpenedTime)

	waiting, ok := byDate["2026-12-07"]
	require.True(t, ok)
	require.Equal(t, types.StatusWaiting, waiting.Status)
	require.Zero(t, waiting.Round)
	require.Zero(t, waiting.RoundOpenedHeight)
	require.Nil(t, waiting.RoundOpenedTime)
}
