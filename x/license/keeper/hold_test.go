package keeper_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	corestore "cosmossdk.io/core/store"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// holdDay1 is the Unix day of the vote fixture's block time, 2026-12-01.
const holdDay1 uint32 = 20788

// newHoldFixture is a vote fixture at height 10 on 2026-12-01 whose owner may
// also release holds on every type.
func newHoldFixture(t *testing.T, typeIDs ...string) *voteFixture {
	t.Helper()
	f := newVoteFixture(t, typeIDs...)
	f.Ctx = f.Ctx.WithBlockHeight(10)
	for _, id := range typeIDs {
		f.Grant(t, f.Owner, types.ActionReleaseHold, id)
	}
	return f
}

func (f *voteFixture) issueHeld(t *testing.T, typeID, holder string, count uint64) []uint64 {
	t.Helper()
	resp, err := f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: typeID, Holder: holder, StartDate: "2026-01-01", Count: count, Hold: true},
	}})
	require.NoError(t, err)
	return resp.Ids
}

// release releases the hold expecting the count it has now, as a releaser
// who has just reviewed it would (1 for a hold that does not exist).
func (f *voteFixture) release(holder, typeID string, day uint32) (*types.MsgReleaseLicenseHoldResponse, error) {
	expected := uint64(1)
	if h, found, err := f.Keeper.GetLicenseHold(f.Ctx, holder, typeID, day); err == nil && found {
		expected = h.Count
	}
	return f.releaseExpecting(holder, typeID, day, expected)
}

func (f *voteFixture) releaseExpecting(holder, typeID string, day uint32, expected uint64) (*types.MsgReleaseLicenseHoldResponse, error) {
	return f.ms.ReleaseLicenseHold(f.Ctx, &types.MsgReleaseLicenseHold{Releaser: f.Owner, Holder: holder, LicenseTypeId: typeID, HoldDate: types.HoldDate(day), ExpectedCount: expected})
}

// requireCode asserts err is a registered license error with code's
// codespace and code.
func requireCode(t *testing.T, err error, code *errorsmod.Error) {
	t.Helper()
	require.ErrorIs(t, err, code)
	codespace, c, _ := errorsmod.ABCIInfo(err, false)
	require.Equal(t, types.ModuleName, codespace)
	require.Equal(t, code.ABCICode(), c)
}

func (f *voteFixture) hold(t *testing.T, holder, typeID string, day uint32) (types.LicenseHold, bool) {
	t.Helper()
	h, found, err := f.Keeper.GetLicenseHold(f.Ctx, holder, typeID, day)
	require.NoError(t, err)
	return h, found
}

func (f *voteFixture) holdReleased(t *testing.T, holder, typeID string, day uint32) (bool, int64) {
	t.Helper()
	released, height, err := f.Keeper.HoldReleased(f.Ctx, sdk.MustAccAddressFromBech32(holder), typeID, day)
	require.NoError(t, err)
	return released, height
}

func (f *voteFixture) unreleased(t *testing.T) []collections.Triple[uint32, string, string] {
	t.Helper()
	var keys []collections.Triple[uint32, string, string]
	require.NoError(t, f.Keeper.UnreleasedLicenseHolds.Walk(f.Ctx, nil, func(k collections.Triple[uint32, string, string]) (bool, error) {
		keys = append(keys, k)
		return false, nil
	}))
	return keys
}

func TestHoldDayOfFixtureTime(t *testing.T) {
	f := newHoldFixture(t, "node")
	day, err := types.HoldDayOf(f.Ctx.BlockTime())
	require.NoError(t, err)
	require.Equal(t, holdDay1, day)
}

// TestIssueWithHoldRecordsHold: a held issue records the hold for the block's
// UTC day, its licenses carry that day, it is indexed as unreleased, and an
// event names it.
func TestIssueWithHoldRecordsHold(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()
	// Late in the UTC day: the hold day is still that day.
	f.Ctx = f.Ctx.WithBlockTime(time.Date(2026, 12, 1, 23, 59, 59, 0, time.UTC)).WithEventManager(sdk.NewEventManager())

	ids := f.issueHeld(t, "node", holder, 3)

	h, found := f.hold(t, holder, "node", holdDay1)
	require.True(t, found)
	require.Equal(t, types.LicenseHold{Holder: holder, LicenseTypeId: "node", HoldDay: holdDay1, Count: 3}, h)
	for _, id := range ids {
		l, _, err := f.Keeper.GetLicense(f.Ctx, id)
		require.NoError(t, err)
		require.Equal(t, holdDay1, l.HoldDay)
	}
	require.Equal(t, []collections.Triple[uint32, string, string]{collections.Join3(holdDay1, holder, "node")}, f.unreleased(t))

	ev := findEvent(t, f.Ctx, types.EventTypePlaceLicenseHold)
	require.Equal(t, []string{"node"}, attrs(ev, types.AttributeKeyLicenseTypeID))
	require.Equal(t, []string{holder}, attrs(ev, types.AttributeKeyHolder))
	require.Equal(t, []string{"2026-12-01"}, attrs(ev, types.AttributeKeyHoldDate))
	require.Empty(t, attrs(ev, "hold_day"))
	require.Equal(t, []string{"3"}, attrs(ev, types.AttributeKeyCount))
	require.Equal(t, []string{"3"}, attrs(ev, types.AttributeKeyHoldCount))
	require.Equal(t, []string{"1"}, attrs(ev, types.AttributeKeyFirstLicenseID))
	require.Equal(t, []string{"3"}, attrs(ev, types.AttributeKeyLastLicenseID))
	require.Equal(t, []string{"10"}, attrs(ev, types.AttributeKeyHeight))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// The next UTC day is a different hold.
	f.Ctx = f.Ctx.WithBlockTime(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	f.issueHeld(t, "node", holder, 1)
	h2, found := f.hold(t, holder, "node", holdDay1+1)
	require.True(t, found)
	require.Equal(t, uint64(1), h2.Count)
	h, _ = f.hold(t, holder, "node", holdDay1)
	require.Equal(t, uint64(3), h.Count)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// TestIssueWithoutHoldRecordsNone: an issue without a hold writes no hold, no
// index entry and no event, and its licenses carry hold day 0.
func TestIssueWithoutHoldRecordsNone(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())

	ids := f.issue(t, "node", holder, 2)

	_, found := f.hold(t, holder, "node", holdDay1)
	require.False(t, found)
	require.Empty(t, f.unreleased(t))
	for _, id := range ids {
		l, _, err := f.Keeper.GetLicense(f.Ctx, id)
		require.NoError(t, err)
		require.Zero(t, l.HoldDay)
	}
	for _, e := range f.Ctx.EventManager().Events() {
		require.NotEqual(t, types.EventTypePlaceLicenseHold, e.Type)
	}
	it, err := f.Keeper.LicenseHolds.Iterate(f.Ctx, nil)
	require.NoError(t, err)
	require.False(t, it.Valid())
	it.Close()
}

// TestHoldLeavesCountsAndWeightsUnchanged: the same issues and revokes, held
// in one chain and not in the other, give identical counts, license type
// counters, vote weights and capped totals.
func TestHoldLeavesCountsAndWeightsUnchanged(t *testing.T) {
	plain := newHoldFixture(t, "node", "validator")
	held := newHoldFixture(t, "node", "validator")
	a, b := sample.AccAddress(), sample.AccAddress()
	for _, f := range []*voteFixture{plain, held} {
		f.setSettings(t, 7, "node", 2, "validator", 5)
	}

	plainIDs := append(plain.issue(t, "node", a, 3), plain.issue(t, "validator", b, 2)...)
	heldIDs := append(held.issueHeld(t, "node", a, 3), held.issueHeld(t, "validator", b, 2)...)
	require.Equal(t, plainIDs, heldIDs)
	plain.revoke(t, "node", plainIDs[0])
	held.revoke(t, "node", heldIDs[0])

	for _, holder := range []string{a, b} {
		for _, typ := range []string{"node", "validator"} {
			pc, err := plain.Keeper.CountActiveLicenses(plain.Ctx, holder, []string{typ}, 0)
			require.NoError(t, err)
			hc, err := held.Keeper.CountActiveLicenses(held.Ctx, holder, []string{typ}, 0)
			require.NoError(t, err)
			require.Equal(t, pc, hc, "%s/%s", holder, typ)
		}
		pw, pcap, ptot := plain.figures(t, holder)
		hw, hcap, htot := held.figures(t, holder)
		require.Equal(t, []uint64{pw, pcap, ptot}, []uint64{hw, hcap, htot})
	}
	pw, _, _ := plain.figures(t, a)
	require.Equal(t, uint64(4), pw)
	for _, typ := range []string{"node", "validator"} {
		plt, _, err := plain.Keeper.GetLicenseType(plain.Ctx, typ)
		require.NoError(t, err)
		hlt, _, err := held.Keeper.GetLicenseType(held.Ctx, typ)
		require.NoError(t, err)
		require.Equal(t, plt, hlt)
	}

	// Releasing changes none of them either.
	_, err := held.release(a, "node", holdDay1)
	require.NoError(t, err)
	hw, hcap, htot := held.figures(t, a)
	pw, pcap, ptot := plain.figures(t, a)
	require.Equal(t, []uint64{pw, pcap, ptot}, []uint64{hw, hcap, htot})
	require.NoError(t, held.Keeper.CheckInvariants(held.Ctx))
}

// TestHoldReleased: false with height 0 for an unknown hold and for a hold
// not released; true with the release height after release.
func TestHoldReleased(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()

	released, height := f.holdReleased(t, holder, "node", holdDay1)
	require.False(t, released)
	require.Zero(t, height)

	f.issueHeld(t, "node", holder, 1)
	released, height = f.holdReleased(t, holder, "node", holdDay1)
	require.False(t, released)
	require.Zero(t, height)
	// Unknown neighbours of a real hold.
	for _, c := range []struct {
		holder, typ string
		day         uint32
	}{{holder, "node", holdDay1 - 1}, {holder, "other", holdDay1}, {sample.AccAddress(), "node", holdDay1}} {
		released, height = f.holdReleased(t, c.holder, c.typ, c.day)
		require.False(t, released)
		require.Zero(t, height)
	}

	f.Ctx = f.Ctx.WithBlockHeight(42).WithBlockTime(time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)).WithEventManager(sdk.NewEventManager())
	resp, err := f.release(holder, "node", holdDay1)
	require.NoError(t, err)
	require.Equal(t, int64(42), resp.ReleasedHeight)

	f.Ctx = f.Ctx.WithBlockHeight(50)
	released, height = f.holdReleased(t, holder, "node", holdDay1)
	require.True(t, released)
	require.Equal(t, int64(42), height)

	h, _ := f.hold(t, holder, "node", holdDay1)
	require.Equal(t, types.LicenseHold{
		Holder: holder, LicenseTypeId: "node", HoldDay: holdDay1, Count: 1,
		Released: true, ReleasedHeight: 42, ReleasedUnixTime: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC).Unix(), ReleasedBy: f.Owner,
	}, h)
	require.Empty(t, f.unreleased(t))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// TestReleaseExpectedCount: a release names the count it expects. With the
// stored count it succeeds. A hold that grew between review and release
// fails with ErrHoldCountMismatch, naming both counts, and stays unreleased;
// a second release with the new count succeeds.
func TestReleaseExpectedCount(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder, other := sample.AccAddress(), sample.AccAddress()

	// The right count succeeds.
	f.issueHeld(t, "node", other, 2)
	_, err := f.releaseExpecting(other, "node", holdDay1, 2)
	require.NoError(t, err)
	released, _ := f.holdReleased(t, other, "node", holdDay1)
	require.True(t, released)

	// Reviewed at 2; one more license joins before the release executes.
	f.issueHeld(t, "node", holder, 2)
	reviewed, _ := f.hold(t, holder, "node", holdDay1)
	require.Equal(t, uint64(2), reviewed.Count)
	f.issueHeld(t, "node", holder, 1)

	_, err = f.releaseExpecting(holder, "node", holdDay1, reviewed.Count)
	requireCode(t, err, types.ErrHoldCountMismatch)
	require.Contains(t, err.Error(), "expected count 2")
	require.Contains(t, err.Error(), "stored count 3")
	h, _ := f.hold(t, holder, "node", holdDay1)
	require.False(t, h.Released)
	require.Equal(t, uint64(3), h.Count)
	released, height := f.holdReleased(t, holder, "node", holdDay1)
	require.False(t, released)
	require.Zero(t, height)
	require.Len(t, f.unreleased(t), 1)

	// A larger count than stored fails too.
	_, err = f.releaseExpecting(holder, "node", holdDay1, 4)
	requireCode(t, err, types.ErrHoldCountMismatch)

	// Reviewed again, at 3: the release goes through.
	_, err = f.releaseExpecting(holder, "node", holdDay1, 3)
	require.NoError(t, err)
	released, _ = f.holdReleased(t, holder, "node", holdDay1)
	require.True(t, released)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// The count is checked after the hold is found unreleased: an unknown
	// hold and a released one keep their own errors whatever count is named.
	_, err = f.releaseExpecting(holder, "node", holdDay1+1, 3)
	require.ErrorIs(t, err, types.ErrHoldNotFound)
	_, err = f.releaseExpecting(holder, "node", holdDay1, 99)
	require.ErrorIs(t, err, types.ErrHoldAlreadyReleased)
}

// TestReleaseHoldDateParsed: the handler parses hold_date itself (a message
// reaching it without ValidateBasic is checked the same way), refusing a
// malformed date by name rather than reporting an unknown hold.
func TestReleaseHoldDateParsed(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()
	f.issueHeld(t, "node", holder, 1)
	for _, bad := range []string{"", "20788", "2026-12-1", "2026-13-01", "1970-01-01"} {
		_, err := f.ms.ReleaseLicenseHold(f.Ctx, &types.MsgReleaseLicenseHold{Releaser: f.Owner, Holder: holder, LicenseTypeId: "node", HoldDate: bad, ExpectedCount: 1})
		requireCode(t, err, types.ErrInvalidHoldDate)
		require.Contains(t, err.Error(), fmt.Sprintf("%q", bad))
	}
	released, _ := f.holdReleased(t, holder, "node", holdDay1)
	require.False(t, released)
}

// TestHoldReleasedIsOneRead: HoldReleased costs one store read whether the
// hold exists or not.
func TestHoldReleasedIsOneRead(t *testing.T) {
	ops := &storeOps{}
	k, ctx := keeperWithService(t, func(inner corestore.KVStoreService) corestore.KVStoreService {
		return countingService{inner, ops}
	})
	holder := sample.AccAddress()
	require.NoError(t, k.LicenseHolds.Set(ctx, collections.Join3(holder, "node", holdDay1), types.LicenseHold{Holder: holder, LicenseTypeId: "node", HoldDay: holdDay1, Count: 1}))
	for _, day := range []uint32{holdDay1, holdDay1 + 1} {
		*ops = storeOps{}
		_, _, err := k.HoldReleased(ctx, sdk.MustAccAddressFromBech32(holder), "node", day)
		require.NoError(t, err)
		require.Equal(t, storeOps{reads: 1}, *ops, "day %d", day)
	}
}

// TestReleaseRequiresGrant: only an account with "hold.release" for the
// license type may release. An issuer, a revoker, the module owner and a
// grantee for another type may not.
func TestReleaseRequiresGrant(t *testing.T) {
	f := newHoldFixture(t, "node", "validator")
	holder := sample.AccAddress()
	f.issueHeld(t, "node", holder, 1)

	issuer, other, releaser := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	f.Grant(t, issuer, types.ActionIssue, "node")
	f.Grant(t, issuer, types.ActionRevoke, "node")
	f.Grant(t, other, types.ActionReleaseHold, "validator")
	f.Grant(t, releaser, types.ActionReleaseHold, "node")
	f.Ungrant(t, f.Owner, types.ActionReleaseHold, "node")

	for _, signer := range []string{issuer, other, f.Owner} {
		_, err := f.ms.ReleaseLicenseHold(f.Ctx, &types.MsgReleaseLicenseHold{Releaser: signer, Holder: holder, LicenseTypeId: "node", HoldDate: "2026-12-01", ExpectedCount: 1})
		require.ErrorIs(t, err, types.ErrUnauthorized, signer)
	}
	released, _ := f.holdReleased(t, holder, "node", holdDay1)
	require.False(t, released)

	_, err := f.ms.ReleaseLicenseHold(f.Ctx, &types.MsgReleaseLicenseHold{Releaser: releaser, Holder: holder, LicenseTypeId: "node", HoldDate: "2026-12-01", ExpectedCount: 1})
	require.NoError(t, err)
	h, _ := f.hold(t, holder, "node", holdDay1)
	require.Equal(t, releaser, h.ReleasedBy)
}

// TestReleaseTwiceOrUnknownFails: a second release fails with
// ErrHoldAlreadyReleased and changes nothing; an unknown hold fails with
// ErrHoldNotFound.
func TestReleaseTwiceOrUnknownFails(t *testing.T) {
	f := newHoldFixture(t, "node", "validator")
	holder := sample.AccAddress()
	f.issueHeld(t, "node", holder, 1)

	_, err := f.release(holder, "node", holdDay1-1)
	require.ErrorIs(t, err, types.ErrHoldNotFound)
	_, err = f.release(holder, "validator", holdDay1)
	require.ErrorIs(t, err, types.ErrHoldNotFound)
	_, err = f.release(sample.AccAddress(), "node", holdDay1)
	require.ErrorIs(t, err, types.ErrHoldNotFound)

	_, err = f.release(holder, "node", holdDay1)
	require.NoError(t, err)
	first, _ := f.hold(t, holder, "node", holdDay1)

	f.Ctx = f.Ctx.WithBlockHeight(99)
	_, err = f.release(holder, "node", holdDay1)
	require.ErrorIs(t, err, types.ErrHoldAlreadyReleased)
	after, _ := f.hold(t, holder, "node", holdDay1)
	require.Equal(t, first, after)
	_, height := f.holdReleased(t, holder, "node", holdDay1)
	require.Equal(t, int64(10), height)
}

// TestReleaseEvent: a release emits the hold's key, count and height.
func TestReleaseEvent(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()
	f.issueHeld(t, "node", holder, 4)
	f.Ctx = f.Ctx.WithBlockHeight(77).WithEventManager(sdk.NewEventManager())
	_, err := f.release(holder, "node", holdDay1)
	require.NoError(t, err)

	ev := findEvent(t, f.Ctx, types.EventTypeReleaseLicenseHold)
	require.Equal(t, []string{"node"}, attrs(ev, types.AttributeKeyLicenseTypeID))
	require.Equal(t, []string{holder}, attrs(ev, types.AttributeKeyHolder))
	require.Equal(t, []string{"2026-12-01"}, attrs(ev, types.AttributeKeyHoldDate))
	require.Empty(t, attrs(ev, "hold_day"))
	require.Equal(t, []string{"4"}, attrs(ev, types.AttributeKeyHoldCount))
	require.Equal(t, []string{"77"}, attrs(ev, types.AttributeKeyHeight))
	require.Equal(t, []string{f.Owner}, attrs(ev, types.AttributeKeyReleaser))
}

// Edge rule: more held licenses for the same holder and type on the same day
// join the same hold, whose count rises — across messages and across entries
// of one message.
func TestHoldSameDayJoinsHold(t *testing.T) {
	f := newHoldFixture(t, "node", "validator")
	holder := sample.AccAddress()
	f.issueHeld(t, "node", holder, 2)

	f.Ctx = f.Ctx.WithBlockTime(f.Ctx.BlockTime().Add(5 * time.Hour)).WithEventManager(sdk.NewEventManager())
	_, err := f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node", Holder: holder, StartDate: "2026-01-01", Count: 1, Hold: true},
		{LicenseTypeId: "validator", Holder: holder, StartDate: "2026-01-01", Count: 1, Hold: true},
		{LicenseTypeId: "node", Holder: holder, StartDate: "2026-01-01", Count: 4, Hold: true},
	}})
	require.NoError(t, err)

	h, _ := f.hold(t, holder, "node", holdDay1)
	require.Equal(t, uint64(7), h.Count)
	h, _ = f.hold(t, holder, "validator", holdDay1)
	require.Equal(t, uint64(1), h.Count)
	require.Len(t, f.unreleased(t), 2)

	var holdCounts []string
	for _, e := range f.Ctx.EventManager().Events() {
		if e.Type == types.EventTypePlaceLicenseHold {
			holdCounts = append(holdCounts, attrs(e, types.AttributeKeyHoldCount)...)
		}
	}
	require.Equal(t, []string{"3", "1", "7"}, holdCounts)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// Edge rule: a held issue on a day whose hold has been released fails, since
// a released hold cannot be held again. It is checked before anything is
// issued, so no entry of the message takes effect. Another day's hold, and an
// issue without a hold, are unaffected.
func TestHoldOnReleasedDayFails(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()
	f.issueHeld(t, "node", holder, 1)
	_, err := f.release(holder, "node", holdDay1)
	require.NoError(t, err)

	before := f.Keeper.ExportGenesis(f.Ctx)
	_, err = f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node", Holder: sample.AccAddress(), StartDate: "2026-01-01", Count: 1},
		{LicenseTypeId: "node", Holder: holder, StartDate: "2026-01-01", Count: 1, Hold: true},
	}})
	require.ErrorIs(t, err, types.ErrHoldAlreadyReleased)
	require.Equal(t, before, f.Keeper.ExportGenesis(f.Ctx))

	f.issue(t, "node", holder, 1)
	f.Ctx = f.Ctx.WithBlockTime(f.Ctx.BlockTime().Add(24 * time.Hour))
	f.issueHeld(t, "node", holder, 1)
	released, _ := f.holdReleased(t, holder, "node", holdDay1+1)
	require.False(t, released)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// Edge rule: an issue without a hold on a day a hold exists leaves the hold
// alone, and its licenses are not held.
func TestUnheldIssueOnHoldDayUnaffected(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()
	f.issueHeld(t, "node", holder, 2)
	ids := f.issue(t, "node", holder, 3)

	h, _ := f.hold(t, holder, "node", holdDay1)
	require.Equal(t, uint64(2), h.Count)
	for _, id := range ids {
		l, _, err := f.Keeper.GetLicense(f.Ctx, id)
		require.NoError(t, err)
		require.Zero(t, l.HoldDay)
	}
	n, err := f.Keeper.CountActiveLicenses(f.Ctx, holder, []string{"node"}, 0)
	require.NoError(t, err)
	require.Equal(t, uint64(5), n)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// Edge rule: revoking held licenses leaves the hold record, its count and its
// release state as they were; the revoked licenses keep their hold day, and
// the hold can still be released.
func TestRevokeHeldLicenseKeepsHold(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()
	ids := f.issueHeld(t, "node", holder, 2)
	before, _ := f.hold(t, holder, "node", holdDay1)

	f.revoke(t, "node", ids...)

	after, _ := f.hold(t, holder, "node", holdDay1)
	require.Equal(t, before, after)
	require.Equal(t, uint64(2), after.Count)
	for _, id := range ids {
		l, _, err := f.Keeper.GetLicense(f.Ctx, id)
		require.NoError(t, err)
		require.Equal(t, types.StatusRevoked, l.Status)
		require.Equal(t, holdDay1, l.HoldDay)
	}
	require.Len(t, f.unreleased(t), 1)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	_, err := f.release(holder, "node", holdDay1)
	require.NoError(t, err)
	released, _ := f.holdReleased(t, holder, "node", holdDay1)
	require.True(t, released)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// Edge rule: updating a license type leaves its holds alone. (The module has
// no way to disable a license type.)
func TestUpdateLicenseTypeKeepsHolds(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()
	f.issueHeld(t, "node", holder, 1)
	before, _ := f.hold(t, holder, "node", holdDay1)

	_, err := f.ms.UpdateLicenseType(f.Ctx, &types.MsgUpdateLicenseType{Owner: f.Owner, Id: "node", Transferrable: true})
	require.NoError(t, err)

	after, _ := f.hold(t, holder, "node", holdDay1)
	require.Equal(t, before, after)
	_, err = f.release(holder, "node", holdDay1)
	require.NoError(t, err)
}

// Edge rule: holders are canonical. A release naming an upper-case alias is
// refused, by ValidateBasic and by the handler with the same registered
// error, rather than reported as an unknown hold; the holder queries accept
// the alias and read the canonical key.
func TestHoldHolderCanonical(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()
	f.issueHeld(t, "node", holder, 1)
	alias := strings.ToUpper(holder)

	msg := &types.MsgReleaseLicenseHold{Releaser: f.Owner, Holder: alias, LicenseTypeId: "node", HoldDate: "2026-12-01", ExpectedCount: 1}
	requireCode(t, msg.ValidateBasic(), types.ErrEmptyHolder)
	_, err := f.ms.ReleaseLicenseHold(f.Ctx, msg)
	requireCode(t, err, types.ErrEmptyHolder)
	require.NotErrorIs(t, err, types.ErrHoldNotFound)

	// An issue to an alias is refused as before, held or not.
	_, err = f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node", Holder: alias, StartDate: "2026-01-01", Count: 1, Hold: true},
	}})
	require.Error(t, err)

	q := keeper.NewQuerier(f.Keeper)
	res, err := q.LicenseHold(f.Ctx, &types.QueryLicenseHoldRequest{Holder: alias, LicenseTypeId: "node", HoldDate: "2026-12-01"})
	require.NoError(t, err)
	require.Equal(t, holder, res.Hold.Holder)
	byHolder, err := q.LicenseHoldsByHolder(f.Ctx, &types.QueryLicenseHoldsByHolderRequest{Holder: alias})
	require.NoError(t, err)
	require.Len(t, byHolder.Holds, 1)
}

// A block before 1970-01-02 has no valid hold day (0 means "no hold"), and
// one after 9999-12-31 none with a YYYY-MM-DD date, so a held issue there
// fails while an unheld one succeeds; a release must record a height of at
// least 1, since 0 reads as "not released", and fails with its own error.
func TestHoldDayAndHeightBounds(t *testing.T) {
	f := newHoldFixture(t, "node")
	holder := sample.AccAddress()

	f.Ctx = f.Ctx.WithBlockTime(time.Unix(86399, 0))
	_, err := f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node", Holder: holder, StartDate: "2026-01-01", Count: 1, Hold: true},
	}})
	requireCode(t, err, types.ErrInvalidHoldDate)
	f.issue(t, "node", holder, 1)

	f.Ctx = f.Ctx.WithBlockTime(time.Unix(int64(types.MaxHoldDay+1)*86400, 0))
	_, err = f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node", Holder: holder, StartDate: "2026-01-01", Count: 1, Hold: true},
	}})
	requireCode(t, err, types.ErrInvalidHoldDate)

	f.Ctx = f.Ctx.WithBlockTime(time.Unix(86400, 0))
	f.issueHeld(t, "node", holder, 1)
	_, found := f.hold(t, holder, "node", 1)
	require.True(t, found)

	f.Ctx = f.Ctx.WithBlockHeight(0)
	_, err = f.release(holder, "node", 1)
	requireCode(t, err, types.ErrInvalidReleaseHeight)
	released, _ := f.holdReleased(t, holder, "node", 1)
	require.False(t, released)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// TestHoldQueries: one hold by key, a holder's holds paginated in key order,
// and the unreleased holds paginated oldest day first, without released ones.
func TestHoldQueries(t *testing.T) {
	f := newHoldFixture(t, "node", "validator")
	a, b := sample.AccAddress(), sample.AccAddress()
	q := keeper.NewQuerier(f.Keeper)

	day := func(d uint32) { f.Ctx = f.Ctx.WithBlockTime(time.Unix(int64(d)*86400+3600, 0)) }
	day(holdDay1 + 2)
	f.issueHeld(t, "node", a, 1)
	day(holdDay1)
	f.issueHeld(t, "validator", a, 1)
	f.issueHeld(t, "node", a, 1)
	f.issueHeld(t, "node", b, 1)
	day(holdDay1 + 1)
	f.issueHeld(t, "node", b, 1)
	_, err := f.release(b, "node", holdDay1)
	require.NoError(t, err)

	_, err = q.LicenseHold(f.Ctx, &types.QueryLicenseHoldRequest{Holder: a, LicenseTypeId: "node", HoldDate: "2026-12-02"})
	require.ErrorIs(t, err, types.ErrHoldNotFound)
	one, err := q.LicenseHold(f.Ctx, &types.QueryLicenseHoldRequest{Holder: b, LicenseTypeId: "node", HoldDate: "2026-12-01"})
	require.NoError(t, err)
	require.True(t, one.Hold.Released)
	// The response is the stored record, with its day number.
	require.Equal(t, holdDay1, one.Hold.HoldDay)
	// A malformed date, or 1970-01-01 (day 0, "no hold"), is refused and
	// named rather than read as an unknown hold.
	for _, bad := range []string{"", "20788", "2026-12-1", "2026-02-30", "1970-01-01"} {
		_, err = q.LicenseHold(f.Ctx, &types.QueryLicenseHoldRequest{Holder: b, LicenseTypeId: "node", HoldDate: bad})
		requireCode(t, err, types.ErrInvalidHoldDate)
		require.Contains(t, err.Error(), fmt.Sprintf("%q", bad))
	}

	type k struct {
		holder, typ string
		day         uint32
	}
	keys := func(hs []types.LicenseHold) []k {
		out := make([]k, 0, len(hs))
		for _, h := range hs {
			out = append(out, k{h.Holder, h.LicenseTypeId, h.HoldDay})
		}
		return out
	}

	page1, err := q.LicenseHoldsByHolder(f.Ctx, &types.QueryLicenseHoldsByHolderRequest{Holder: a, Pagination: &query.PageRequest{Limit: 2, CountTotal: true}})
	require.NoError(t, err)
	require.Equal(t, []k{{a, "node", holdDay1}, {a, "node", holdDay1 + 2}}, keys(page1.Holds))
	require.Equal(t, uint64(3), page1.Pagination.Total)
	page2, err := q.LicenseHoldsByHolder(f.Ctx, &types.QueryLicenseHoldsByHolderRequest{Holder: a, Pagination: &query.PageRequest{Key: page1.Pagination.NextKey, Limit: 2}})
	require.NoError(t, err)
	require.Equal(t, []k{{a, "validator", holdDay1}}, keys(page2.Holds))
	require.Nil(t, page2.Pagination.NextKey)

	var all []k
	var next []byte
	for {
		res, err := q.UnreleasedLicenseHolds(f.Ctx, &types.QueryUnreleasedLicenseHoldsRequest{Pagination: &query.PageRequest{Key: next, Limit: 2}})
		require.NoError(t, err)
		for _, h := range res.Holds {
			require.False(t, h.Released)
		}
		all = append(all, keys(res.Holds)...)
		if next = res.Pagination.NextKey; next == nil {
			break
		}
	}
	// Day first, then holder and type; b's released hold on holdDay1 is gone.
	want := []k{{a, "node", holdDay1}, {a, "validator", holdDay1}, {b, "node", holdDay1 + 1}, {a, "node", holdDay1 + 2}}
	require.Equal(t, want, all)

	_, err = q.LicenseHoldsByHolder(f.Ctx, &types.QueryLicenseHoldsByHolderRequest{Holder: "nope"})
	require.Error(t, err)
}

// TestHoldGenesisRoundTrip: export then import gives identical state, with
// released and unreleased holds and revoked held licenses, and the unreleased
// index is rebuilt.
func TestHoldGenesisRoundTrip(t *testing.T) {
	src := newHoldFixture(t, "node", "validator")
	a, b := sample.AccAddress(), sample.AccAddress()
	ids := src.issueHeld(t, "node", a, 3)
	src.issueHeld(t, "validator", b, 1)
	src.issue(t, "node", b, 2)
	src.revoke(t, "node", ids[0])
	src.Ctx = src.Ctx.WithBlockTime(src.Ctx.BlockTime().Add(30 * time.Hour))
	src.issueHeld(t, "node", a, 1)
	_, err := src.release(a, "node", holdDay1)
	require.NoError(t, err)

	exported := src.Keeper.ExportGenesis(src.Ctx)
	require.Len(t, exported.LicenseHolds, 3)
	require.NoError(t, exported.Validate())

	// A bare keeper: the fixture would seed a grant of its own.
	dstK, dstCtx := keeperWithService(t, func(s corestore.KVStoreService) corestore.KVStoreService { return s })
	dst := struct {
		Keeper keeper.Keeper
		Ctx    sdk.Context
	}{dstK, dstCtx}
	require.NoError(t, dst.Keeper.InitGenesis(dst.Ctx, exported))
	require.Equal(t, exported, dst.Keeper.ExportGenesis(dst.Ctx))
	require.NoError(t, dst.Keeper.CheckInvariants(dst.Ctx))

	var srcIdx, dstIdx []collections.Triple[uint32, string, string]
	for _, p := range []struct {
		k   keeper.Keeper
		ctx sdk.Context
		out *[]collections.Triple[uint32, string, string]
	}{{src.Keeper, src.Ctx, &srcIdx}, {dst.Keeper, dst.Ctx, &dstIdx}} {
		require.NoError(t, p.k.UnreleasedLicenseHolds.Walk(p.ctx, nil, func(key collections.Triple[uint32, string, string]) (bool, error) {
			*p.out = append(*p.out, key)
			return false, nil
		}))
	}
	require.Len(t, srcIdx, 2)
	require.Equal(t, srcIdx, dstIdx)

	released, height, err := dst.Keeper.HoldReleased(dst.Ctx, sdk.MustAccAddressFromBech32(a), "node", holdDay1)
	require.NoError(t, err)
	require.True(t, released)
	require.Equal(t, int64(10), height)
}

// TestMigrate3to4 starts from a version 3 store, with licenses and no holds,
// and checks the migration leaves every record as it was, with no holds and
// the invariants holding.
func TestMigrate3to4(t *testing.T) {
	f := newHoldFixture(t, "node")
	f.setSettings(t, 0, "node", 3)
	f.issue(t, "node", sample.AccAddress(), 2)
	before := f.Keeper.ExportGenesis(f.Ctx)
	require.Empty(t, before.LicenseHolds)

	require.NoError(t, keeper.NewMigrator(f.Keeper).Migrate3to4(f.Ctx))

	require.Equal(t, before, f.Keeper.ExportGenesis(f.Ctx))
	require.Empty(t, f.unreleased(t))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// TestHoldIssueCost: what a hold adds to an issue, in store operations. A
// held entry adds one read (the up-front released check, whose result the
// update reuses) and one write, plus one index write when it creates the
// hold; nothing per license. The cost does not depend on how many holds
// exist.
func TestHoldIssueCost(t *testing.T) {
	measure := func(t *testing.T, existingHolds int, count uint64, hold, existing bool) storeOps {
		ops := &storeOps{}
		k, ctx := keeperWithService(t, func(inner corestore.KVStoreService) corestore.KVStoreService {
			return countingService{inner, ops}
		})
		ctx = ctx.WithBlockTime(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)).WithBlockHeight(5)
		owner := sample.AccAddress()
		require.NoError(t, k.LicenseTypes.Set(ctx, "node", types.LicenseType{Id: "node", MaxSupply: math.ZeroInt(), IssuedCount: math.ZeroInt(), ActiveCount: math.ZeroInt(), RevokedCount: math.ZeroInt()}))
		require.NoError(t, k.Grants.Set(ctx, owner, types.ActionIssue, "node"))
		for i := 0; i < existingHolds; i++ {
			h := sdk.AccAddress([]byte{byte(i >> 8), byte(i), 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18}).String()
			require.NoError(t, k.LicenseHolds.Set(ctx, collections.Join3(h, "node", holdDay1), types.LicenseHold{Holder: h, LicenseTypeId: "node", HoldDay: holdDay1, Count: 1}))
			require.NoError(t, k.UnreleasedLicenseHolds.Set(ctx, collections.Join3(holdDay1, h, "node")))
		}
		ms := keeper.NewMsgServerImpl(k)
		holder := sample.AccAddress()
		issue := func() {
			_, err := ms.IssueLicenses(ctx, &types.MsgIssueLicenses{Issuer: owner, Entries: []types.IssueLicenseEntry{
				{LicenseTypeId: "node", Holder: holder, StartDate: "2026-01-01", Count: count, Hold: hold},
			}})
			require.NoError(t, err)
		}
		if existing {
			issue()
		}
		*ops = storeOps{}
		issue()
		return *ops
	}

	for _, count := range []uint64{1, 100} {
		plain := measure(t, 0, count, false, true)
		newHold := measure(t, 0, count, true, false)
		joinHold := measure(t, 0, count, true, true)
		require.Equal(t, plain.reads+1, newHold.reads, "count %d", count)
		require.Equal(t, plain.writes+2, newHold.writes, "count %d", count)
		require.Equal(t, plain.reads+1, joinHold.reads, "count %d", count)
		require.Equal(t, plain.writes+1, joinHold.writes, "count %d", count)
		require.Zero(t, newHold.iterSteps+joinHold.iterSteps)

		// Independent of the number of holds already stored.
		require.Equal(t, newHold, measure(t, 500, count, true, false), "count %d", count)
		require.Equal(t, joinHold, measure(t, 500, count, true, true), "count %d", count)
	}
}

// BenchmarkIssueHeldLicense measures a held issue for a fresh holder (each
// creating a new hold) against the same issue without a hold, with no vote
// weights. Compare with BenchmarkIssueOneLicense/weights=none.
func BenchmarkIssueHeldLicense(b *testing.B) {
	for _, c := range []struct {
		hold  bool
		count uint64
	}{{false, 1}, {true, 1}, {false, 100}, {true, 100}} {
		b.Run(fmt.Sprintf("hold=%t/count=%d", c.hold, c.count), func(b *testing.B) {
			k, ctx, ops := benchKeeper(b)
			ctx = ctx.WithBlockTime(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)).WithBlockHeight(5)
			seedCounts(b, k, ctx, 10_000)
			issuer := sdk.AccAddress("issuer______________").String()
			require.NoError(b, k.Grants.Set(ctx, issuer, types.ActionIssue, "validator"))
			ms := keeper.NewMsgServerImpl(k)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				holder := sdk.AccAddress(fmt.Appendf(nil, "fresh_%014d", i)).String()
				msg := &types.MsgIssueLicenses{Issuer: issuer, Entries: []types.IssueLicenseEntry{
					{LicenseTypeId: "validator", Holder: holder, StartDate: "2026-01-01", Count: c.count, Hold: c.hold},
				}}
				*ops = storeOps{}
				gas := ctx.GasMeter().GasConsumed()
				b.StartTimer()
				_, err := ms.IssueLicenses(ctx, msg)
				require.NoError(b, err)
				b.StopTimer()
				b.ReportMetric(float64(ctx.GasMeter().GasConsumed()-gas), "gas/op")
				b.ReportMetric(float64(ops.reads), "reads/op")
				b.ReportMetric(float64(ops.writes), "writes/op")
				b.StartTimer()
			}
		})
	}
}
