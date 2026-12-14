package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// newPeriodFixture is a hold fixture with "plain" (no hold period) and
// "period" (holdDays), each with the issue, revoke and release grants.
func newPeriodFixture(t *testing.T, holdDays uint32) *voteFixture {
	t.Helper()
	f := newHoldFixture(t, "plain")
	_, err := f.ms.CreateLicenseType(f.Ctx, &types.MsgCreateLicenseType{Creator: f.Owner, Id: "period", MaxSupply: math.ZeroInt(), HoldDays: holdDays})
	require.NoError(t, err)
	f.Grant(t, f.Owner, types.ActionIssue, "period")
	f.Grant(t, f.Owner, types.ActionRevoke, "period")
	f.Grant(t, f.Owner, types.ActionReleaseHold, "period")
	return f
}

func (f *voteFixture) issueEntries(entries ...types.IssueLicenseEntry) ([]uint64, error) {
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	resp, err := f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: entries})
	if err != nil {
		return nil, err
	}
	return resp.Ids, nil
}

func day(t *testing.T, date string) uint32 {
	t.Helper()
	d, err := types.HoldDayFromDate(date)
	require.NoError(t, err)
	return d
}

// TestCreateLicenseTypeHoldDays: hold_days is stored as given, from 0 to
// MaxHoldDays, shown on the create event, and refused above it by the
// message's checks and the handler, writing nothing. MsgUpdateLicenseType
// leaves it alone.
func TestCreateLicenseTypeHoldDays(t *testing.T) {
	f := newHoldFixture(t)
	for id, days := range map[string]uint32{"none": 0, "ninety": 90, "most": types.MaxHoldDays} {
		f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
		msg := &types.MsgCreateLicenseType{Creator: f.Owner, Id: id, MaxSupply: math.ZeroInt(), HoldDays: days}
		require.NoError(t, msg.ValidateBasic())
		_, err := f.ms.CreateLicenseType(f.Ctx, msg)
		require.NoError(t, err)
		lt, found, err := f.Keeper.GetLicenseType(f.Ctx, id)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, days, lt.HoldDays)
		ev := findEvent(t, f.Ctx, types.EventTypeCreateLicenseType)
		require.Equal(t, []string{id}, attrs(ev, types.AttributeKeyLicenseTypeID))
		require.Equal(t, []string{itoa(days)}, attrs(ev, types.AttributeKeyHoldDays))
	}

	over := &types.MsgCreateLicenseType{Creator: f.Owner, Id: "over", MaxSupply: math.ZeroInt(), HoldDays: types.MaxHoldDays + 1}
	requireCode(t, over.ValidateBasic(), types.ErrInvalidHoldDays)
	before := f.state(t)
	_, err := f.ms.CreateLicenseType(f.Ctx, over)
	requireCode(t, err, types.ErrInvalidHoldDays)
	require.Equal(t, before, f.state(t))

	_, err = f.ms.UpdateLicenseType(f.Ctx, &types.MsgUpdateLicenseType{Owner: f.Owner, Id: "ninety", Transferrable: true})
	require.NoError(t, err)
	lt, _, err := f.Keeper.GetLicenseType(f.Ctx, "ninety")
	require.NoError(t, err)
	require.True(t, lt.Transferrable)
	require.Equal(t, uint32(90), lt.HoldDays, "an update keeps hold_days")
}

func itoa(n uint32) string { return math.NewIntFromUint64(uint64(n)).String() }

// TestIssueOnTypeWithHoldPeriod: every license of a type with a hold period
// is held, with or without the hold flag, under its start_date plus
// hold_days, past or future; entries with different start dates in one
// message make different holds, and entries with the same day join one.
func TestIssueOnTypeWithHoldPeriod(t *testing.T) {
	f := newPeriodFixture(t, 90)
	a, b := sample.AccAddress(), sample.AccAddress()
	future := day(t, "2027-03-01") + 90 // start in the future
	past := day(t, "2026-01-01") + 90   // start in the past, hold day too
	soon := day(t, "2026-11-15") + 90   // start in the past, hold day ahead
	require.Less(t, past, holdDay1)
	require.Greater(t, soon, holdDay1)

	ids, err := f.issueEntries(
		types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2027-03-01", Count: 2},
		types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-01-01", Count: 1, Hold: true},
		types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-11-15", Count: 1},
		types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2027-03-01", EndDate: "2028-01-01", Count: 3, Hold: true},
		types.IssueLicenseEntry{LicenseTypeId: "period", Holder: b, StartDate: "2027-03-01", Count: 1},
	)
	require.NoError(t, err)
	require.Len(t, ids, 8)
	for i, want := range []uint32{future, future, past, soon, future, future, future, future} {
		require.Equal(t, want, f.license(t, ids[i]).HoldDay, "license %d", ids[i])
	}
	for _, c := range []struct {
		holder string
		day    uint32
		count  uint64
	}{{a, future, 5}, {a, past, 1}, {a, soon, 1}, {b, future, 1}} {
		h, found := f.hold(t, c.holder, "period", c.day)
		require.True(t, found)
		require.Equal(t, c.count, h.Count)
		require.False(t, h.Released)
	}
	require.ElementsMatch(t, []collections.Triple[uint32, string, string]{
		collections.Join3(past, a, "period"),
		collections.Join3(soon, a, "period"),
		collections.Join3(future, a, "period"),
		collections.Join3(future, b, "period"),
	}, f.unreleased(t))
	// One place_license_hold per entry, each naming its own day.
	var dates []string
	for _, e := range f.Ctx.EventManager().Events() {
		if e.Type == types.EventTypePlaceLicenseHold {
			dates = append(dates, attrs(e, types.AttributeKeyHoldDate)...)
		}
	}
	require.Equal(t, []string{types.HoldDate(future), types.HoldDate(past), types.HoldDate(soon), types.HoldDate(future), types.HoldDate(future)}, dates)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// A later message joins an existing hold.
	ids2, err := f.issueEntries(types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2027-03-01", Count: 2})
	require.NoError(t, err)
	require.Equal(t, future, f.license(t, ids2[0]).HoldDay)
	h, _ := f.hold(t, a, "period", future)
	require.Equal(t, uint64(7), h.Count)

	// Genesis exports, validates and imports with unreleased holds dated in
	// the future.
	gs := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, gs.Validate())
	g := newHoldFixture(t)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	out := g.Keeper.ExportGenesis(g.Ctx)
	require.Equal(t, gs.LicenseTypes, out.LicenseTypes)
	require.Equal(t, gs.Licenses, out.Licenses)
	require.Equal(t, gs.LicenseHolds, out.LicenseHolds)
	require.Equal(t, f.unreleased(t), g.unreleased(t))
	require.NoError(t, g.Keeper.CheckInvariants(g.Ctx))
	lt, _, err := g.Keeper.GetLicenseType(g.Ctx, "period")
	require.NoError(t, err)
	require.Equal(t, uint32(90), lt.HoldDays)
}

// TestIssueOnTypeWithHoldPeriodRefusals: a released hold refuses new
// licenses, and a hold day past MaxHoldDay or a start_date before
// 1970-01-01 fails its entry; each refusal issues nothing.
func TestIssueOnTypeWithHoldPeriodRefusals(t *testing.T) {
	f := newPeriodFixture(t, 90)
	a := sample.AccAddress()
	_, err := f.issueEntries(types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-01-01", Count: 1})
	require.NoError(t, err)
	_, err = f.release(a, "period", day(t, "2026-01-01")+90)
	require.NoError(t, err)

	g := newPeriodFixture(t, types.MaxHoldDays)
	for name, c := range map[string]struct {
		f     *voteFixture
		entry types.IssueLicenseEntry
		code  error
	}{
		"released hold":   {f, types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-01-01", Count: 1}, types.ErrHoldAlreadyReleased},
		"past MaxHoldDay": {g, types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "9950-01-01", Count: 1}, types.ErrInvalidHoldDate},
		"before 1970":     {f, types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "1969-12-31", Count: 1}, types.ErrInvalidHoldDate},
	} {
		t.Run(name, func(t *testing.T) {
			before := c.f.state(t)
			// A good entry first: nothing of it is issued either.
			_, err := c.f.issueEntries(types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-06-01", Count: 1}, c.entry)
			require.ErrorIs(t, err, c.code)
			require.Equal(t, before, c.f.state(t))
		})
	}
	// The last day accepted: start + MaxHoldDays exactly at MaxHoldDay.
	last := types.HoldDate(types.MaxHoldDay - types.MaxHoldDays)
	ids, err := g.issueEntries(types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: last, Count: 1})
	require.NoError(t, err)
	require.Equal(t, types.MaxHoldDay, g.license(t, ids[0]).HoldDay)
}

// TestTypeWithoutHoldPeriodUnchanged: on a type with no hold period the hold
// flag decides and the day is the block's, also in a message that issues
// on a type with one.
func TestTypeWithoutHoldPeriodUnchanged(t *testing.T) {
	f := newPeriodFixture(t, 30)
	a := sample.AccAddress()
	ids, err := f.issueEntries(
		types.IssueLicenseEntry{LicenseTypeId: "plain", Holder: a, StartDate: "2027-01-01", Count: 1},
		types.IssueLicenseEntry{LicenseTypeId: "plain", Holder: a, StartDate: "2027-01-01", Count: 1, Hold: true},
		types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-11-20", Count: 1},
	)
	require.NoError(t, err)
	require.Equal(t, uint32(0), f.license(t, ids[0]).HoldDay)
	require.Equal(t, holdDay1, f.license(t, ids[1]).HoldDay)
	require.Equal(t, day(t, "2026-11-20")+30, f.license(t, ids[2]).HoldDay)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// TestReleaseNotBeforeHoldDay: a hold is refused release while the block's
// UTC day is before its hold day, writing nothing, and released on that day
// or later.
func TestReleaseNotBeforeHoldDay(t *testing.T) {
	for name, offset := range map[string]time.Duration{"on the day": 0, "after the day": 48 * time.Hour} {
		t.Run(name, func(t *testing.T) {
			f := newPeriodFixture(t, 90)
			a := sample.AccAddress()
			_, err := f.issueEntries(types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-11-15", Count: 2})
			require.NoError(t, err)
			holdDay := day(t, "2026-11-15") + 90

			// The last second of the day before.
			f.Ctx = f.Ctx.WithBlockTime(time.Unix(int64(holdDay)*types.SecondsPerDay-1, 0).UTC())
			before := f.state(t)
			_, err = f.release(a, "period", holdDay)
			requireCode(t, err, types.ErrHoldNotReleasable)
			require.Equal(t, before, f.state(t))
			released, _ := f.holdReleased(t, a, "period", holdDay)
			require.False(t, released)

			f.Ctx = f.Ctx.WithBlockTime(time.Unix(int64(holdDay)*types.SecondsPerDay, 0).UTC().Add(offset)).WithBlockHeight(20)
			_, err = f.release(a, "period", holdDay)
			require.NoError(t, err)
			released, height := f.holdReleased(t, a, "period", holdDay)
			require.True(t, released)
			require.Equal(t, int64(20), height)
			require.Empty(t, f.unreleased(t))
			require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
			require.NoError(t, f.Keeper.ExportGenesis(f.Ctx).Validate())
		})
	}
}

// TestHoldExistingLicenseFutureDay: an upgrade handler may hold an existing
// license under a future day, dated by HoldDayForStart; the hold is then not
// released before that day.
func TestHoldExistingLicenseFutureDay(t *testing.T) {
	f := newPeriodFixture(t, 90)
	a := sample.AccAddress()
	// Issued before the type had its period: not held.
	require.NoError(t, f.Keeper.SetLicenseTypeHoldDays(f.Ctx, "period", 0))
	ids := f.issue(t, "period", a, 1)
	require.Equal(t, uint32(0), f.license(t, ids[0]).HoldDay)
	require.NoError(t, f.Keeper.SetLicenseTypeHoldDays(f.Ctx, "period", 90))

	holdDay, err := f.Keeper.HoldDayForStart(f.Ctx, "period", f.license(t, ids[0]).StartDate)
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-01-01")+90, holdDay)
	future := holdDay1 + 10
	require.NoError(t, f.holdExisting(ids[0], future))
	require.Equal(t, future, f.license(t, ids[0]).HoldDay)
	_, err = f.release(a, "period", future)
	requireCode(t, err, types.ErrHoldNotReleasable)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	require.NoError(t, f.Keeper.ExportGenesis(f.Ctx).Validate())

	// HoldDayForStart refusals.
	_, err = f.Keeper.HoldDayForStart(f.Ctx, "missing", "2026-01-01")
	requireCode(t, err, types.ErrLicenseTypeNotFound)
	_, err = f.Keeper.HoldDayForStart(f.Ctx, "plain", "2026-01-01")
	requireCode(t, err, types.ErrInvalidHoldDays)
	_, err = f.Keeper.HoldDayForStart(f.Ctx, "period", "1969-12-31")
	requireCode(t, err, types.ErrInvalidHoldDate)
	_, err = f.Keeper.HoldDayForStart(f.Ctx, "period", "9999-12-01")
	requireCode(t, err, types.ErrInvalidHoldDate)
}

// TestSetLicenseTypeHoldDays: the upgrade setter changes how later licenses
// are dated and nothing already issued; it refuses an unknown type and an
// out-of-range value, writing nothing.
func TestSetLicenseTypeHoldDays(t *testing.T) {
	f := newPeriodFixture(t, 90)
	a := sample.AccAddress()
	ids, err := f.issueEntries(types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-01-01", Count: 1})
	require.NoError(t, err)
	old := day(t, "2026-01-01") + 90

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.SetLicenseTypeHoldDays(f.Ctx, "period", 30))
	ev := findEvent(t, f.Ctx, types.EventTypeUpdateLicenseType)
	require.Equal(t, []string{"period"}, attrs(ev, types.AttributeKeyLicenseTypeID))
	require.Equal(t, []string{"30"}, attrs(ev, types.AttributeKeyHoldDays))
	require.Equal(t, old, f.license(t, ids[0]).HoldDay, "an issued license keeps its day")
	h, _ := f.hold(t, a, "period", old)
	require.Equal(t, uint64(1), h.Count)

	ids2, err := f.issueEntries(types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-01-01", Count: 1})
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-01-01")+30, f.license(t, ids2[0]).HoldDay)

	// Back to no period: the flag decides again.
	require.NoError(t, f.Keeper.SetLicenseTypeHoldDays(f.Ctx, "period", 0))
	ids3, err := f.issueEntries(types.IssueLicenseEntry{LicenseTypeId: "period", Holder: a, StartDate: "2026-01-01", Count: 1})
	require.NoError(t, err)
	require.Equal(t, uint32(0), f.license(t, ids3[0]).HoldDay)

	before := f.state(t)
	requireCode(t, f.Keeper.SetLicenseTypeHoldDays(f.Ctx, "missing", 1), types.ErrLicenseTypeNotFound)
	requireCode(t, f.Keeper.SetLicenseTypeHoldDays(f.Ctx, "period", types.MaxHoldDays+1), types.ErrInvalidHoldDays)
	require.Equal(t, before, f.state(t))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}
