package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/log"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// supportFormats sets the SDK Tree Format versions the running code
// supports until the test ends.
func supportFormats(t *testing.T, vs ...uint32) {
	t.Helper()
	old := merkle.SupportedFormatVersions
	merkle.SupportedFormatVersions = vs
	t.Cleanup(func() { merkle.SupportedFormatVersions = old })
}

// untilTally runs hourly blocks from from, before to, until one runs a
// tally of the network date, and returns whether that tally approved.
func (lc *liveChain) untilTally(t *testing.T, from, to, date string) bool {
	t.Helper()
	for now := at(t, from); now.Before(at(t, to)); now = now.Add(time.Hour) {
		ctx := lc.blockAt(t, now)
		if runs := eventsFor(t, ctx, types.EventTypeTallyRun, date); len(runs) > 0 {
			require.Len(t, runs, 1)
			return attr(t, runs[0], types.AttributeKeyApproved) == "true"
		}
	}
	t.Fatalf("no tally of %s before %s", date, to)
	return false
}

// untilApproved runs hourly blocks from from, before to, until the network
// date is approved, and returns it.
func (lc *liveChain) untilApproved(t *testing.T, from, to, date string) types.Distribution {
	t.Helper()
	for now := at(t, from); now.Before(at(t, to)); now = now.Add(time.Hour) {
		lc.blockAt(t, now)
		if d := lc.dist(t, date); d.Status == types.StatusApproved || d.Status == types.StatusFinalized {
			return d
		}
	}
	t.Fatalf("%s not approved before %s", date, to)
	return types.Distribution{}
}

func inUse(t *testing.T, f *keepertest.Fixture) []types.TreeFormatVersionInUse {
	t.Helper()
	res, err := queryServer(f).TreeFormatVersionsInUse(f.Ctx, &types.QueryTreeFormatVersionsInUseRequest{})
	require.NoError(t, err)
	return res.Versions
}

func formatOf(t *testing.T, f *keepertest.Fixture, date string) *types.QueryTreeFormatVersionResponse {
	t.Helper()
	res, err := queryServer(f).TreeFormatVersion(f.Ctx, &types.QueryTreeFormatVersionRequest{Day: date})
	require.NoError(t, err)
	return res
}

// A vote must state the date's version, else ErrWrongFormatVersion; a vote
// that states it when the running code does not support it fails with
// ErrUnsupportedFormatVersion.
func TestVoteTreeFormatVersion(t *testing.T) {
	supportFormats(t, 1, 2)
	lc := limitChain(t, 10)
	lc.noVotes = true
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-15T03:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
	height := snapshotOf(t, lc.Fixture, "2026-11-14").Height
	// An agent has a limit of votes per round, so the last checks are by a
	// second voter.
	v := lc.voters[0]
	vote := func(format uint32, label string) error {
		m := votetest.New(v.agent, "network", "2026-11-14", 1, 1, height, label, totalsOf(7, 3)...)
		m.Summary.TreeFormatVersion = format
		_, err := lc.ms.Vote(lc.Ctx, votetest.Seal(m, voteChain, 3))
		return err
	}
	require.ErrorIs(t, vote(2, "a"), types.ErrWrongFormatVersion, "version 2 is supported but not the date's")
	require.NoError(t, vote(1, "b"))

	lc.Formats.ByDay[day(t, "2026-11-14")] = 2
	require.ErrorIs(t, vote(1, "c"), types.ErrWrongFormatVersion, "the date's version changed")
	require.NoError(t, vote(2, "d"))

	lc.Formats.ByDay[day(t, "2026-11-14")] = 3
	v = lc.voters[1]
	require.ErrorIs(t, vote(3, "e"), types.ErrUnsupportedFormatVersion, "the date's version, not supported")
	require.ErrorIs(t, vote(1, "f"), types.ErrWrongFormatVersion, "the version stated is compared first")
}

// A tally where the network's version for the date changed after the votes
// were cast: the roots voted in the old version never qualify, the date
// stays VOTING, and votes in the new version approve it with the new
// version stored in its summary.
func TestTallyAfterTreeFormatChange(t *testing.T) {
	supportFormats(t, 1, 2)
	lc := limitChain(t, 10)
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-17T23:00:02Z"), time.Hour, nil)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, len(lc.voters), lc.votesOn(t, "2026-11-14"))

	// An upgrade moves every date from Nov 14 to version 2.
	lc.Formats.Override = types.TreeFormatSchedule{{FirstDay: 0, Version: 1}, {FirstDay: day(t, "2026-11-14"), Version: 2}}
	lc.noVotes = true
	require.False(t, lc.untilTally(t, "2026-11-17T23:00:02Z", "2026-11-20T00:00:00Z", "2026-11-14"))
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, len(lc.voters), lc.votesOn(t, "2026-11-14"), "the old votes stand but do not count")
	require.Equal(t, []types.TreeFormatVersionInUse{{TreeFormatVersion: 2, Supported: true}}, inUse(t, lc.Fixture))
	_, err := lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "again", totalsOf(7, 3)...)
	require.ErrorIs(t, err, types.ErrWrongFormatVersion)

	// The voters vote again in version 2.
	lc.format, lc.voted, lc.noVotes = 2, map[string]bool{}, false
	next := lc.Ctx.BlockTime().Add(time.Hour).UTC().Format(time.RFC3339)
	d := lc.untilApproved(t, next, "2026-11-23T00:00:00Z", "2026-11-14")
	require.Equal(t, uint32(2), d.Summary.TreeFormatVersion)
	require.NoError(t, lc.Keeper.CheckInvariants(lc.Ctx))
	lc.roundTrip(t)
}

// The network's method answering 0, or panicking, gives the date no usable
// version: nothing halts, votes fail with ErrUnsupportedFormatVersion, the
// queries report version 0 as not supported, and the tally approves
// nothing. Once the method answers again, the standing votes approve.
func TestTreeFormatNoUsableVersion(t *testing.T) {
	for name, set := range map[string]func(f *keepertest.Formats){
		"zero":  func(f *keepertest.Formats) { f.Default = 0 },
		"panic": func(f *keepertest.Formats) { f.Before = func(uint32) { panic("the network's formats broke") } },
	} {
		t.Run(name, func(t *testing.T) {
			lc := limitChain(t, 10)
			lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-17T23:00:02Z"), time.Hour, nil)
			require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
			set(lc.Formats)
			lc.noVotes = true

			require.Equal(t, &types.QueryTreeFormatVersionResponse{TreeFormatVersion: 0, Supported: false},
				formatOf(t, lc.Fixture, "2026-11-14"))
			require.Equal(t, []types.TreeFormatVersionInUse{{TreeFormatVersion: 0, Supported: false}}, inUse(t, lc.Fixture))
			_, err := lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "other", totalsOf(7, 3)...)
			require.ErrorIs(t, err, types.ErrUnsupportedFormatVersion)

			var approved bool
			require.NotPanics(t, func() {
				approved = lc.untilTally(t, "2026-11-17T23:00:02Z", "2026-11-20T00:00:00Z", "2026-11-14")
			})
			require.False(t, approved)
			require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
			require.NoError(t, lc.Keeper.CheckInvariants(lc.Ctx))

			lc.Formats.Default, lc.Formats.Before = 1, nil
			lc.noVotes = false
			next := lc.Ctx.BlockTime().Add(time.Hour).UTC().Format(time.RFC3339)
			d := lc.untilApproved(t, next, "2026-11-23T00:00:00Z", "2026-11-14")
			require.Equal(t, uint32(1), d.Summary.TreeFormatVersion)
		})
	}
}

// A claim uses the version stored with the approved summary and never asks
// the network's code: a stored version the running code no longer supports
// fails with ErrUnsupportedFormatVersion, and one it supports succeeds
// whatever the network's code now gives the date.
func TestClaimUsesStoredTreeFormatVersion(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	require.Equal(t, uint32(1), lc.dist(t, "2026-11-14").Summary.TreeFormatVersion)
	next := func() string { return lc.Ctx.BlockTime().Add(time.Minute).UTC().Format(time.RFC3339) }

	old := merkle.SupportedFormatVersions
	merkle.SupportedFormatVersions = []uint32{2}
	_, err := lc.claim(t, next(), tr.claim(r, 0))
	merkle.SupportedFormatVersions = old
	require.ErrorIs(t, err, types.ErrUnsupportedFormatVersion)
	require.Equal(t, []bool{false, false, false}, claimStatus(t, lc, "2026-11-14", 0, 1, 2))

	// The network's code now gives the date version 9, or panics; the claim
	// never asks it.
	lc.Formats.Default = 9
	calls := lc.Formats.Calls
	_, err = lc.claim(t, next(), tr.claim(r, 0))
	require.NoError(t, err)
	lc.Formats.Before = func(uint32) { panic("never asked") }
	_, err = lc.claim(t, next(), tr.claim(r, 1))
	require.NoError(t, err)
	require.Equal(t, calls, lc.Formats.Calls)
	require.Equal(t, []bool{true, true, false}, claimStatus(t, lc, "2026-11-14", 0, 1, 2))
}

// TreeFormatVersion reports the network's code's answer for a date and
// whether it is supported; TreeFormatVersionsInUse reports each version in
// use by a distribution that is not closed: the stored version once a
// summary is approved, otherwise the date's.
func TestTreeFormatQueries(t *testing.T) {
	f := keepertest.NewFixture(t)
	q := queryServer(f)
	_, err := q.TreeFormatVersion(f.Ctx, nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	for _, bad := range []string{"", "2026-13-01", "20261114"} {
		_, err = q.TreeFormatVersion(f.Ctx, &types.QueryTreeFormatVersionRequest{Day: bad})
		require.Error(t, err, bad)
	}
	res, err := q.TreeFormatVersionsInUse(f.Ctx, nil)
	require.NoError(t, err, "it reads nothing from the request")
	require.Empty(t, res.Versions, "no distributions")
	require.Equal(t, &types.QueryTreeFormatVersionResponse{TreeFormatVersion: 1, Supported: true}, formatOf(t, f, "2026-11-14"))

	f.Formats.ByDay[day(t, "2026-11-16")] = 2
	summary := func(v uint32) types.DistributionSummary { return types.DistributionSummary{TreeFormatVersion: v} }
	root := []byte{1}
	for _, d := range []types.Distribution{
		{DistributionType: "network", Day: day(t, "2026-11-14"), Status: types.StatusClosed, SummaryRoot: root, Summary: summary(7)},
		{DistributionType: "network", Day: day(t, "2026-11-15"), Status: types.StatusFinalized, SummaryRoot: root, Summary: summary(5)},
		{DistributionType: "network", Day: day(t, "2026-11-16"), Status: types.StatusVoting},
		{DistributionType: "network", Day: day(t, "2026-11-17"), Status: types.StatusWaiting},
		{DistributionType: "staking", Day: day(t, "2026-11-15"), Status: types.StatusStale, SummaryRoot: root, Summary: summary(1)},
		{DistributionType: "staking", Day: day(t, "2026-11-16"), Status: types.StatusStale},
	} {
		setDistribution(t, f, d)
	}
	require.Equal(t, &types.QueryTreeFormatVersionResponse{TreeFormatVersion: 2, Supported: false}, formatOf(t, f, "2026-11-16"))
	require.Equal(t, []types.TreeFormatVersionInUse{
		{TreeFormatVersion: 1, Supported: true},
		{TreeFormatVersion: 2, Supported: false},
		{TreeFormatVersion: 5, Supported: false},
	}, inUse(t, f), "the closed date's version 7 is not in use")

	f.Formats.ByDay[day(t, "2026-11-17")] = 0
	require.Equal(t, &types.QueryTreeFormatVersionResponse{TreeFormatVersion: 0, Supported: false}, formatOf(t, f, "2026-11-17"))
	require.Equal(t, []types.TreeFormatVersionInUse{
		{TreeFormatVersion: 0, Supported: false},
		{TreeFormatVersion: 1, Supported: true},
		{TreeFormatVersion: 2, Supported: false},
		{TreeFormatVersion: 5, Supported: false},
	}, inUse(t, f))

	f.Formats.Before = func(uint32) { panic("broke") }
	require.Equal(t, &types.QueryTreeFormatVersionResponse{TreeFormatVersion: 0, Supported: false}, formatOf(t, f, "2026-11-14"))
	require.Equal(t, []types.TreeFormatVersionInUse{
		{TreeFormatVersion: 0, Supported: false},
		{TreeFormatVersion: 1, Supported: true},
		{TreeFormatVersion: 5, Supported: false},
	}, inUse(t, f), "stored versions are still read")
}

// NewKeeper refuses nil tree formats, and a schedule that fails its own
// validation.
func TestNewKeeperTreeFormats(t *testing.T) {
	build := func(formats types.TreeFormats) {
		keeper.NewKeeper(codec.NewProtoCodec(codectypes.NewInterfaceRegistry()),
			runtime.NewKVStoreService(storetypes.NewKVStoreKey("tree_formats")), runtime.NewTransientStoreService(storetypes.NewTransientStoreKey("transient_tree_formats")), log.NewNopLogger(), sample.AccAddress(),
			nil, nil, nil, bondKeepers(),
			keepertest.TestConfig(), []types.Algorithm{keepertest.NoTypesAlgorithm()}, keepertest.NewRules(), types.NoSummaryCheck{}, nil, nil, formats)
	}
	require.NotPanics(t, func() { build(types.OneTreeFormat(1)) })
	require.NotPanics(t, func() { build(keepertest.NewFormats()) })
	require.Panics(t, func() { build(nil) })
	require.Panics(t, func() { build(types.TreeFormatSchedule(nil)) })
	require.Panics(t, func() { build(types.OneTreeFormat(0)) })
	require.Panics(t, func() {
		build(types.TreeFormatSchedule{{FirstDay: 10, Version: 1}, {FirstDay: 10, Version: 2}})
	})
}
