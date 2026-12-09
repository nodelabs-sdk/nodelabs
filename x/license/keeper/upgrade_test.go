package keeper_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	corestore "cosmossdk.io/core/store"
	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// holdExisting calls HoldExistingLicense with a fresh event manager and
// returns its error.
func (f *voteFixture) holdExisting(id uint64, day uint32) error {
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	return f.Keeper.HoldExistingLicense(f.Ctx, id, day)
}

func (f *voteFixture) license(t *testing.T, id uint64) types.License {
	t.Helper()
	l, found, err := f.Keeper.GetLicense(f.Ctx, id)
	require.NoError(t, err)
	require.True(t, found)
	return l
}

// moduleState is everything the module stores that a hold could touch: the
// exported genesis (licenses, license types with their counts, holds, vote
// settings) and the derived stores genesis does not carry.
type moduleState struct {
	genesis    *types.GenesisState
	unreleased []collections.Triple[uint32, string, string]
	weights    map[string]uint64
	total      uint64
	counts     map[string]uint64 // "holder/type"
}

func (f *voteFixture) state(t *testing.T) moduleState {
	t.Helper()
	s := moduleState{
		genesis:    f.Keeper.ExportGenesis(f.Ctx),
		unreleased: f.unreleased(t),
		weights:    map[string]uint64{},
		counts:     map[string]uint64{},
	}
	require.NoError(t, f.Keeper.HolderVoteWeights.Walk(f.Ctx, nil, func(h string, w uint64) (bool, error) {
		s.weights[h] = w
		return false, nil
	}))
	require.NoError(t, f.Keeper.ActiveLicenseCounts.Walk(f.Ctx, nil, func(k collections.Pair[string, string], n uint64) (bool, error) {
		s.counts[k.K1()+"/"+k.K2()] = n
		return false, nil
	}))
	total, err := f.Keeper.GetTotalCappedVoteWeight(f.Ctx)
	require.NoError(t, err)
	s.total = total
	return s
}

// TestHoldExistingLicenseCreatesHold: holding an unheld license on a past day
// creates the hold with count 1, indexes it as unreleased, sets the license's
// hold_day, emits the held issue's event, and changes no count or weight.
func TestHoldExistingLicenseCreatesHold(t *testing.T) {
	f := newHoldFixture(t, "node", "validator")
	f.setSettings(t, 7, "node", 2, "validator", 5)
	a := sample.AccAddress()
	ids := f.issue(t, "node", a, 2)
	f.issue(t, "validator", a, 1)
	before := f.state(t)
	day := holdDay1 - 100

	require.NoError(t, f.holdExisting(ids[0], day))

	h, found := f.hold(t, a, "node", day)
	require.True(t, found)
	require.Equal(t, types.LicenseHold{Holder: a, LicenseTypeId: "node", HoldDay: day, Count: 1}, h)
	require.Equal(t, day, f.license(t, ids[0]).HoldDay)
	require.Zero(t, f.license(t, ids[1]).HoldDay)
	require.Equal(t, []collections.Triple[uint32, string, string]{collections.Join3(day, a, "node")}, f.unreleased(t))

	ev := findEvent(t, f.Ctx, types.EventTypePlaceLicenseHold)
	require.Equal(t, []string{"node"}, attrs(ev, types.AttributeKeyLicenseTypeID))
	require.Equal(t, []string{a}, attrs(ev, types.AttributeKeyHolder))
	require.Equal(t, []string{types.HoldDate(day)}, attrs(ev, types.AttributeKeyHoldDate))
	require.Equal(t, []string{"1"}, attrs(ev, types.AttributeKeyCount))
	require.Equal(t, []string{"1"}, attrs(ev, types.AttributeKeyHoldCount))
	require.Equal(t, []string{"1"}, attrs(ev, types.AttributeKeyFirstLicenseID))
	require.Equal(t, []string{"1"}, attrs(ev, types.AttributeKeyLastLicenseID))
	require.Equal(t, []string{"10"}, attrs(ev, types.AttributeKeyHeight))
	require.Len(t, f.Ctx.EventManager().Events(), 1)

	// Counts, weights, the total and the license types are as they were.
	after := f.state(t)
	require.Equal(t, before.weights, after.weights)
	require.Equal(t, before.total, after.total)
	require.Equal(t, before.counts, after.counts)
	require.Equal(t, before.genesis.LicenseTypes, after.genesis.LicenseTypes)
	require.Equal(t, before.genesis.NextLicenseId, after.genesis.NextLicenseId)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// TestHoldExistingLicenseJoinsHold: a second license of the same holder and
// type on the same day joins the stored hold; a license joining a hold a held
// issue created today joins it too; another day is another hold.
func TestHoldExistingLicenseJoinsHold(t *testing.T) {
	f := newHoldFixture(t, "node")
	a := sample.AccAddress()
	ids := f.issue(t, "node", a, 4)
	past := holdDay1 - 3

	require.NoError(t, f.holdExisting(ids[0], past))
	require.NoError(t, f.holdExisting(ids[1], past))
	h, _ := f.hold(t, a, "node", past)
	require.Equal(t, uint64(2), h.Count)
	ev := findEvent(t, f.Ctx, types.EventTypePlaceLicenseHold)
	require.Equal(t, []string{"1"}, attrs(ev, types.AttributeKeyCount))
	require.Equal(t, []string{"2"}, attrs(ev, types.AttributeKeyHoldCount))
	require.Equal(t, []string{"2"}, attrs(ev, types.AttributeKeyFirstLicenseID))
	require.Equal(t, []string{"2"}, attrs(ev, types.AttributeKeyLastLicenseID))
	require.Len(t, f.unreleased(t), 1)

	// Today's hold, created by a held issue, is joined like any other, and a
	// held issue later today joins it in turn.
	f.issueHeld(t, "node", a, 2)
	require.NoError(t, f.holdExisting(ids[2], holdDay1))
	f.issueHeld(t, "node", a, 1)
	h, _ = f.hold(t, a, "node", holdDay1)
	require.Equal(t, uint64(4), h.Count)

	// Another day for the same holder and type is a second hold.
	require.NoError(t, f.holdExisting(ids[3], past-1))
	h, _ = f.hold(t, a, "node", past-1)
	require.Equal(t, uint64(1), h.Count)
	require.Equal(t, []collections.Triple[uint32, string, string]{
		collections.Join3(past-1, a, "node"),
		collections.Join3(past, a, "node"),
		collections.Join3(holdDay1, a, "node"),
	}, f.unreleased(t))
	for i, want := range []uint32{past, past, holdDay1, past - 1} {
		require.Equal(t, want, f.license(t, ids[i]).HoldDay, "license %d", ids[i])
	}
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// TestHoldExistingLicenseDayBounds: day 1 and the block's own day are
// accepted; MaxHoldDay is accepted once the block reaches it.
func TestHoldExistingLicenseDayBounds(t *testing.T) {
	f := newHoldFixture(t, "node")
	a := sample.AccAddress()
	ids := f.issue(t, "node", a, 3)
	require.NoError(t, f.holdExisting(ids[0], 1))
	require.NoError(t, f.holdExisting(ids[1], holdDay1))
	f.Ctx = f.Ctx.WithBlockTime(time.Unix(int64(types.MaxHoldDay)*types.SecondsPerDay+5, 0))
	require.NoError(t, f.holdExisting(ids[2], types.MaxHoldDay))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	require.NoError(t, f.Keeper.ExportGenesis(f.Ctx).Validate())
}

// TestHoldExistingLicenseRefusals: each refusal has its own registered error
// and leaves the store and the events exactly as they were.
func TestHoldExistingLicenseRefusals(t *testing.T) {
	f := newHoldFixture(t, "node")
	a, b := sample.AccAddress(), sample.AccAddress()
	ids := f.issue(t, "node", a, 4)
	heldAtIssue := f.issueHeld(t, "node", b, 1)
	f.revoke(t, "node", ids[1])
	require.NoError(t, f.holdExisting(ids[2], holdDay1-5))
	// A released hold for (a, node, holdDay1-9), and an unheld license of a's
	// left to try on it.
	require.NoError(t, f.holdExisting(ids[0], holdDay1-9))
	_, err := f.release(a, "node", holdDay1-9)
	require.NoError(t, err)

	for _, c := range []struct {
		name string
		id   uint64
		day  uint32
		code *errorsmod.Error
	}{
		{"unknown id", 999, holdDay1 - 1, types.ErrLicenseNotFound},
		{"revoked", ids[1], holdDay1 - 1, types.ErrLicenseNotActive},
		{"held by this call", ids[2], holdDay1 - 1, types.ErrLicenseAlreadyHeld},
		{"held by this call, same day", ids[2], holdDay1 - 5, types.ErrLicenseAlreadyHeld},
		{"held at issue", heldAtIssue[0], holdDay1 - 1, types.ErrLicenseAlreadyHeld},
		{"day 0", ids[3], 0, types.ErrInvalidHoldDate},
		{"after MaxHoldDay", ids[3], types.MaxHoldDay + 1, types.ErrInvalidHoldDate},
		{"after the block's day", ids[3], holdDay1 + 1, types.ErrInvalidHoldDate},
		{"hold already released", ids[3], holdDay1 - 9, types.ErrHoldAlreadyReleased},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := f.state(t)
			err := f.holdExisting(c.id, c.day)
			requireCode(t, err, c.code)
			require.Equal(t, before, f.state(t))
			require.Empty(t, f.Ctx.EventManager().Events())
		})
	}
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// TestHoldExistingLicenseRefusesNonCanonicalHolder: a license whose stored
// holder is another spelling of its address (upper case, as genesis
// validation in v0.3.1 and earlier accepted) is refused with ErrEmptyHolder,
// leaving the store and the events as they were: a hold keyed by that
// spelling would never read as released through HoldReleased.
func TestHoldExistingLicenseRefusesNonCanonicalHolder(t *testing.T) {
	f := newHoldFixture(t, "node")
	a := sample.AccAddress()
	ids := f.issue(t, "node", a, 1)
	l := f.license(t, ids[0])
	l.Holder = strings.ToUpper(a)
	require.NoError(t, f.Keeper.Licenses.Set(f.Ctx, l.Id, l))

	before := f.state(t)
	err := f.holdExisting(l.Id, holdDay1-1)
	requireCode(t, err, types.ErrEmptyHolder)
	require.ErrorContains(t, err, "its stored holder is not a canonical address")
	require.Equal(t, before, f.state(t))
	require.Empty(t, f.Ctx.EventManager().Events())
	require.Zero(t, f.license(t, l.Id).HoldDay)
}

// TestHoldExistingLicenseReleaseAndClaimRead: HoldReleased reads a hold made
// this way as not released until a release with its count, then released at
// the release's height; a release with the wrong count fails and leaves it.
func TestHoldExistingLicenseReleaseAndClaimRead(t *testing.T) {
	f := newHoldFixture(t, "node")
	a := sample.AccAddress()
	ids := f.issue(t, "node", a, 2)
	day := holdDay1 - 20
	require.NoError(t, f.holdExisting(ids[0], day))
	require.NoError(t, f.holdExisting(ids[1], day))

	released, height := f.holdReleased(t, a, "node", day)
	require.False(t, released)
	require.Zero(t, height)

	_, err := f.releaseExpecting(a, "node", day, 1)
	requireCode(t, err, types.ErrHoldCountMismatch)
	released, _ = f.holdReleased(t, a, "node", day)
	require.False(t, released)

	f.Ctx = f.Ctx.WithBlockHeight(42)
	resp, err := f.releaseExpecting(a, "node", day, 2)
	require.NoError(t, err)
	require.Equal(t, int64(42), resp.ReleasedHeight)
	released, height = f.holdReleased(t, a, "node", day)
	require.True(t, released)
	require.Equal(t, int64(42), height)
	require.Empty(t, f.unreleased(t))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	require.NoError(t, f.Keeper.ExportGenesis(f.Ctx).Validate())
}

// TestHoldExistingLicenseInvariants: both hold invariants hold after every
// step of a sequence mixing issue, held issue, this call, release and revoke.
func TestHoldExistingLicenseInvariants(t *testing.T) {
	f := newHoldFixture(t, "node", "validator")
	f.setSettings(t, 3, "node", 1, "validator", 2)
	a, b := sample.AccAddress(), sample.AccAddress()
	check := func(step string) {
		t.Helper()
		require.NoError(t, f.Keeper.CheckLicenseHolds(f.Ctx), step)
		require.NoError(t, f.Keeper.CheckUnreleasedLicenseHolds(f.Ctx), step)
		require.NoError(t, f.Keeper.CheckInvariants(f.Ctx), step)
	}

	plain := f.issue(t, "node", a, 3)
	check("issue")
	f.issueHeld(t, "node", a, 2)
	check("held issue")
	require.NoError(t, f.holdExisting(plain[0], holdDay1))
	check("join today's hold")
	require.NoError(t, f.holdExisting(plain[1], holdDay1-7))
	check("new past hold")
	vb := f.issue(t, "validator", b, 2)
	require.NoError(t, f.holdExisting(vb[0], holdDay1-7))
	check("other holder and type, same day")
	f.revoke(t, "node", plain[1])
	check("revoke a license held this way")
	_, err := f.release(a, "node", holdDay1-7)
	require.NoError(t, err)
	check("release a hold whose license was revoked")
	_, err = f.release(a, "node", holdDay1)
	require.NoError(t, err)
	check("release today's hold")
	require.NoError(t, f.holdExisting(vb[1], holdDay1-7))
	check("join an unreleased hold after other releases")
	f.revoke(t, "validator", vb[0])
	check("revoke")

	// The revoked license keeps its hold_day and its hold's count.
	require.Equal(t, holdDay1-7, f.license(t, plain[1]).HoldDay)
	h, _ := f.hold(t, b, "validator", holdDay1-7)
	require.Equal(t, uint64(2), h.Count)
}

// TestHoldExistingLicenseGenesisRoundTrip: a state with licenses held this
// way, one hold released, exports, validates, imports into a bare keeper and
// exports again unchanged, with the unreleased index rebuilt the same.
func TestHoldExistingLicenseGenesisRoundTrip(t *testing.T) {
	src := newHoldFixture(t, "node", "validator")
	a, b := sample.AccAddress(), sample.AccAddress()
	ids := src.issue(t, "node", a, 3)
	vb := src.issue(t, "validator", b, 1)
	src.issueHeld(t, "node", b, 1)
	require.NoError(t, src.holdExisting(ids[0], holdDay1-30))
	require.NoError(t, src.holdExisting(ids[1], holdDay1-30))
	require.NoError(t, src.holdExisting(ids[2], holdDay1-2))
	require.NoError(t, src.holdExisting(vb[0], holdDay1))
	src.revoke(t, "node", ids[1])
	_, err := src.release(a, "node", holdDay1-30)
	require.NoError(t, err)

	exported := src.Keeper.ExportGenesis(src.Ctx)
	require.Len(t, exported.LicenseHolds, 4)
	require.NoError(t, exported.Validate())

	dstK, dstCtx := keeperWithService(t, func(s corestore.KVStoreService) corestore.KVStoreService { return s })
	require.NoError(t, dstK.InitGenesis(dstCtx, exported))
	require.Equal(t, exported, dstK.ExportGenesis(dstCtx))
	require.NoError(t, dstK.CheckInvariants(dstCtx))

	var dstIdx []collections.Triple[uint32, string, string]
	require.NoError(t, dstK.UnreleasedLicenseHolds.Walk(dstCtx, nil, func(k collections.Triple[uint32, string, string]) (bool, error) {
		dstIdx = append(dstIdx, k)
		return false, nil
	}))
	require.Equal(t, src.unreleased(t), dstIdx)
	require.Len(t, dstIdx, 3)

	released, height, err := dstK.HoldReleased(dstCtx, sdk.MustAccAddressFromBech32(a), "node", holdDay1-30)
	require.NoError(t, err)
	require.True(t, released)
	require.Equal(t, int64(10), height)
}

// TestLicensesOfType: every license of the type, active and revoked, in
// ascending id order, and none of another type; a type with no licenses gives
// none; an unknown type is refused.
func TestLicensesOfType(t *testing.T) {
	f := newHoldFixture(t, "node", "validator", "empty")
	a, b := sample.AccAddress(), sample.AccAddress()
	n1 := f.issue(t, "node", a, 2)
	f.issue(t, "validator", a, 1)
	n2 := f.issueHeld(t, "node", b, 1)
	n3 := f.issue(t, "node", a, 1)
	f.revoke(t, "node", n1[1])

	got, err := f.Keeper.LicensesOfType(f.Ctx, "node")
	require.NoError(t, err)
	want := append(append(append([]uint64{}, n1...), n2...), n3...)
	gotIDs := make([]uint64, len(got))
	for i, l := range got {
		gotIDs[i] = l.Id
		require.Equal(t, f.license(t, l.Id), l)
	}
	require.Equal(t, want, gotIDs)
	require.Equal(t, types.StatusRevoked, got[1].Status)

	got, err = f.Keeper.LicensesOfType(f.Ctx, "empty")
	require.NoError(t, err)
	require.Empty(t, got)

	_, err = f.Keeper.LicensesOfType(f.Ctx, "nod")
	requireCode(t, err, types.ErrLicenseTypeNotFound)
}

// TestHoldEveryActiveLicenseOfType is the upgrade handler's use: walk a type,
// skip the revoked licenses, hold each active one on a day of its own, and
// end with one hold per (holder, day), each counting its licenses.
func TestHoldEveryActiveLicenseOfType(t *testing.T) {
	f := newHoldFixture(t, "node")
	a, b := sample.AccAddress(), sample.AccAddress()
	ids := append(f.issue(t, "node", a, 3), f.issue(t, "node", b, 2)...)
	f.revoke(t, "node", ids[4])
	days := map[uint64]uint32{ids[0]: holdDay1 - 10, ids[1]: holdDay1 - 10, ids[2]: holdDay1 - 4, ids[3]: holdDay1 - 10}

	licenses, err := f.Keeper.LicensesOfType(f.Ctx, "node")
	require.NoError(t, err)
	for _, l := range licenses {
		if l.Status != types.StatusActive {
			continue
		}
		require.NoError(t, f.holdExisting(l.Id, days[l.Id]))
	}

	for _, c := range []struct {
		holder string
		day    uint32
		count  uint64
	}{{a, holdDay1 - 10, 2}, {a, holdDay1 - 4, 1}, {b, holdDay1 - 10, 1}} {
		h, found := f.hold(t, c.holder, "node", c.day)
		require.True(t, found)
		require.Equal(t, c.count, h.Count)
	}
	require.Zero(t, f.license(t, ids[4]).HoldDay)
	require.Len(t, f.unreleased(t), 3)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}
