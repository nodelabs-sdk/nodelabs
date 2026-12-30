package keeper_test

import (
	"context"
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
		m.Summary.TreeFormat = format
		_, err := lc.ms.Vote(lc.Ctx, votetest.Seal(m, voteChain, 3))
		return err
	}
	require.ErrorIs(t, vote(2, "a"), types.ErrWrongFormatVersion, "version 2 is supported but not the date's")
	require.NoError(t, vote(1, "b"))

	lc.SetTreeFormats(types.TreeFormats{{Number: 1, EffectiveDay: 0}, {Number: 2, EffectiveDay: day(t, "2026-11-14")}})
	lc.ms = newMsgServer(lc.Fixture)
	require.ErrorIs(t, vote(1, "c"), types.ErrWrongFormatVersion, "the date's version changed")
	require.NoError(t, vote(2, "d"))

	lc.SetTreeFormats(types.TreeFormats{{Number: 1, EffectiveDay: 0}, {Number: 3, EffectiveDay: day(t, "2026-11-14")}})
	lc.ms = newMsgServer(lc.Fixture)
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
	lc.SetTreeFormats(types.TreeFormats{{Number: 1, EffectiveDay: 0}, {Number: 2, EffectiveDay: day(t, "2026-11-14")}})
	lc.ms = newMsgServer(lc.Fixture)
	lc.noVotes = true
	require.False(t, lc.untilTally(t, "2026-11-17T23:00:02Z", "2026-11-20T00:00:00Z", "2026-11-14"))
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, len(lc.voters), lc.votesOn(t, "2026-11-14"), "the old votes stand but do not count")
	_, err := lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "again", totalsOf(7, 3)...)
	require.ErrorIs(t, err, types.ErrWrongFormatVersion)

	// The voters vote again in version 2.
	lc.format, lc.voted, lc.noVotes = 2, map[string]bool{}, false
	next := lc.Ctx.BlockTime().Add(time.Hour).UTC().Format(time.RFC3339)
	d := lc.untilApproved(t, next, "2026-11-23T00:00:00Z", "2026-11-14")
	require.Equal(t, uint32(2), d.Summary.TreeFormat)
	require.NoError(t, lc.Keeper.CheckInvariants(lc.Ctx))
	lc.roundTrip(t)
}

// A date before the network's first version has none: nothing halts,
// votes fail with ErrUnsupportedFormatVersion and the tally approves
// nothing. Once an upgrade lists a version for it, the standing votes
// approve.
func TestTreeFormatDateBeforeFirst(t *testing.T) {
	lc := limitChain(t, 10)
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-17T23:00:02Z"), time.Hour, nil)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
	lc.SetTreeFormats(types.TreeFormats{{Number: 1, EffectiveDay: day(t, "2026-11-15")}})
	lc.ms = newMsgServer(lc.Fixture)
	lc.noVotes = true

	_, err := lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "other", totalsOf(7, 3)...)
	require.ErrorIs(t, err, types.ErrUnsupportedFormatVersion)

	var approved bool
	require.NotPanics(t, func() {
		approved = lc.untilTally(t, "2026-11-17T23:00:02Z", "2026-11-20T00:00:00Z", "2026-11-14")
	})
	require.False(t, approved)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-14").Status)
	require.NoError(t, lc.Keeper.CheckInvariants(lc.Ctx))

	lc.SetTreeFormats(keepertest.DefaultTreeFormats())
	lc.ms = newMsgServer(lc.Fixture)
	lc.noVotes = false
	next := lc.Ctx.BlockTime().Add(time.Hour).UTC().Format(time.RFC3339)
	d := lc.untilApproved(t, next, "2026-11-23T00:00:00Z", "2026-11-14")
	require.Equal(t, uint32(1), d.Summary.TreeFormat)
}

// A claim uses the version stored with the approved summary and never asks
// the network's code: a stored version the running code no longer supports
// fails with ErrUnsupportedFormatVersion, and one it supports succeeds
// whatever the network's code now gives the date.
func TestClaimUsesStoredTreeFormat(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	require.Equal(t, uint32(1), lc.dist(t, "2026-11-14").Summary.TreeFormat)
	next := func() string { return lc.Ctx.BlockTime().Add(time.Minute).UTC().Format(time.RFC3339) }

	old := merkle.SupportedFormatVersions
	merkle.SupportedFormatVersions = []uint32{2}
	_, err := lc.claim(t, next(), tr.claim(r, 0))
	merkle.SupportedFormatVersions = old
	require.ErrorIs(t, err, types.ErrUnsupportedFormatVersion)
	require.Equal(t, []bool{false, false, false}, claimedAt(t, lc, "2026-11-14", 0, 1, 2))

	// The network's list now gives the date version 9, or none at all; the
	// claim never reads it.
	lc.SetTreeFormats(types.TreeFormats{{Number: 9, EffectiveDay: 0}})
	lc.ms = newMsgServer(lc.Fixture)
	_, err = lc.claim(t, next(), tr.claim(r, 0))
	require.NoError(t, err)
	lc.SetTreeFormats(types.TreeFormats{{Number: 1, EffectiveDay: day(t, "2026-11-15")}})
	lc.ms = newMsgServer(lc.Fixture)
	_, err = lc.claim(t, next(), tr.claim(r, 1))
	require.NoError(t, err)
	require.Equal(t, []bool{true, true, false}, claimedAt(t, lc, "2026-11-14", 0, 1, 2))
}

// TreeFormats returns the network's list in date order, each entry with its
// effective date as text: a list of one version and a list of two.
func TestTreeFormatsQuery(t *testing.T) {
	f := keepertest.NewFixture(t)
	q := queryServer(f)
	_, err := q.TreeFormats(f.Ctx, nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	res, err := q.TreeFormats(f.Ctx, &types.QueryTreeFormatsRequest{})
	require.NoError(t, err)
	require.Equal(t, []types.TreeFormatView{{Number: 1, EffectiveDate: "1970-01-01"}}, res.TreeFormats)

	f.SetTreeFormats(types.TreeFormats{{Number: 1, EffectiveDay: day(t, "2027-01-01")}, {Number: 2, EffectiveDay: day(t, "2028-01-01")}})
	res, err = queryServer(f).TreeFormats(f.Ctx, &types.QueryTreeFormatsRequest{})
	require.NoError(t, err)
	require.Equal(t, []types.TreeFormatView{
		{Number: 1, EffectiveDate: "2027-01-01"},
		{Number: 2, EffectiveDate: "2028-01-01"},
	}, res.TreeFormats)
}

// NewKeeper refuses an empty or badly ordered list, which stops the node at
// start-up, and keeps its own copy of the list it is given.
func TestNewKeeperRefusesInvalidTreeFormats(t *testing.T) {
	build := func(formats types.TreeFormats) keeper.Keeper {
		return keeper.NewKeeper(codec.NewProtoCodec(codectypes.NewInterfaceRegistry()),
			runtime.NewKVStoreService(storetypes.NewKVStoreKey("tree_formats")), runtime.NewTransientStoreService(storetypes.NewTransientStoreKey("transient_tree_formats")), log.NewNopLogger(), sample.AccAddress(),
			nil, nil, nil, bondKeepers(),
			keepertest.TestConfig(), []types.Algorithm{keepertest.NoTypesAlgorithm()}, keepertest.NewRules(), types.NoSummaryCheck{}, nil, nil, formats)
	}
	require.NotPanics(t, func() { build(keepertest.DefaultTreeFormats()) })
	require.NotPanics(t, func() { build(types.TreeFormats{{Number: 9, EffectiveDay: 0}}) }, "an unsupported version never stops a node")
	require.Panics(t, func() { build(nil) })
	require.Panics(t, func() { build(types.TreeFormats{}) })
	require.Panics(t, func() { build(types.TreeFormats{{Number: 0, EffectiveDay: 0}}) })
	require.Panics(t, func() { build(types.TreeFormats{{Number: 1, EffectiveDay: 10}, {Number: 2, EffectiveDay: 10}}) })
	require.Panics(t, func() { build(types.TreeFormats{{Number: 1, EffectiveDay: 10}, {Number: 2, EffectiveDay: 5}}) })

	list := types.TreeFormats{{Number: 1, EffectiveDay: 0}}
	k := build(list)
	list[0].Number = 5
	res, err := keeper.NewQuerier(k).TreeFormats(context.Background(), &types.QueryTreeFormatsRequest{})
	require.NoError(t, err)
	require.Equal(t, uint32(1), res.TreeFormats[0].Number, "the keeper keeps its own copy")
}
