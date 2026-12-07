package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
)

// holdInvariantFixture has a released hold (holder a, 2 licenses, one
// revoked) and an unreleased one (holder b, 1 license), with the invariants
// holding.
func holdInvariantFixture(t *testing.T) (f *voteFixture, a, b string) {
	t.Helper()
	f = newHoldFixture(t, "node")
	a, b = sample.AccAddress(), sample.AccAddress()
	ids := f.issueHeld(t, "node", a, 2)
	f.issueHeld(t, "node", b, 1)
	f.revoke(t, "node", ids[0])
	_, err := f.release(a, "node", holdDay1)
	require.NoError(t, err)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	return f, a, b
}

// Each case breaks one rule of CheckLicenseHolds and checks that it, and
// CheckInvariants, report it.
func TestCheckLicenseHoldsCatchesTampering(t *testing.T) {
	cases := []struct {
		name   string
		tamper func(t *testing.T, f *voteFixture, a, b string)
		want   string
	}{
		{"count too high", func(t *testing.T, f *voteFixture, a, _ string) {
			h, _ := f.hold(t, a, "node", holdDay1)
			h.Count++
			require.NoError(t, f.Keeper.LicenseHolds.Set(f.Ctx, collections.Join3(a, "node", holdDay1), h))
		}, "stored count 3, licenses hold 2"},
		{"hold missing for held licenses", func(t *testing.T, f *voteFixture, _, b string) {
			require.NoError(t, f.Keeper.LicenseHolds.Remove(f.Ctx, collections.Join3(b, "node", holdDay1)))
		}, "no hold, 1 license(s) carry it"},
		{"license names a hold that does not exist", func(t *testing.T, f *voteFixture, _, b string) {
			l, _, err := f.Keeper.GetLicense(f.Ctx, 3)
			require.NoError(t, err)
			require.Equal(t, b, l.Holder)
			l.HoldDay = holdDay1 + 5
			require.NoError(t, f.Keeper.Licenses.Set(f.Ctx, l.Id, l))
		}, "no hold, 1 license(s) carry it"},
		{"record stored under another key", func(t *testing.T, f *voteFixture, _, b string) {
			h, _ := f.hold(t, b, "node", holdDay1)
			h.HoldDay++
			require.NoError(t, f.Keeper.LicenseHolds.Set(f.Ctx, collections.Join3(b, "node", holdDay1), h))
		}, "record names"},
		{"released without a height", func(t *testing.T, f *voteFixture, a, _ string) {
			h, _ := f.hold(t, a, "node", holdDay1)
			h.ReleasedHeight = 0
			require.NoError(t, f.Keeper.LicenseHolds.Set(f.Ctx, collections.Join3(a, "node", holdDay1), h))
		}, "released_height 0"},
		{"unreleased with release fields", func(t *testing.T, f *voteFixture, _, b string) {
			h, _ := f.hold(t, b, "node", holdDay1)
			h.ReleasedUnixTime = 1
			require.NoError(t, f.Keeper.LicenseHolds.Set(f.Ctx, collections.Join3(b, "node", holdDay1), h))
		}, "unreleased hold carries release fields"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, a, b := holdInvariantFixture(t)
			c.tamper(t, f, a, b)
			err := f.Keeper.CheckLicenseHolds(f.Ctx)
			require.Error(t, err)
			require.Contains(t, err.Error(), c.want)
			require.Error(t, f.Keeper.CheckInvariants(f.Ctx))
		})
	}
}

// Each case breaks one rule of CheckUnreleasedLicenseHolds.
func TestCheckUnreleasedLicenseHoldsCatchesTampering(t *testing.T) {
	cases := []struct {
		name   string
		tamper func(t *testing.T, f *voteFixture, a, b string)
		want   string
	}{
		{"unreleased hold not indexed", func(t *testing.T, f *voteFixture, _, b string) {
			require.NoError(t, f.Keeper.UnreleasedLicenseHolds.Remove(f.Ctx, collections.Join3(holdDay1, b, "node")))
		}, "unreleased, but not indexed"},
		{"released hold indexed", func(t *testing.T, f *voteFixture, a, _ string) {
			require.NoError(t, f.Keeper.UnreleasedLicenseHolds.Set(f.Ctx, collections.Join3(holdDay1, a, "node")))
		}, "indexed, but no unreleased hold"},
		{"index entry without a hold", func(t *testing.T, f *voteFixture, _, _ string) {
			require.NoError(t, f.Keeper.UnreleasedLicenseHolds.Set(f.Ctx, collections.Join3(holdDay1, sample.AccAddress(), "node")))
		}, "indexed, but no unreleased hold"},
		{"hold released in place but still indexed", func(t *testing.T, f *voteFixture, _, b string) {
			h, _ := f.hold(t, b, "node", holdDay1)
			h.Released, h.ReleasedHeight, h.ReleasedUnixTime, h.ReleasedBy = true, 3, 100000, f.Owner
			require.NoError(t, f.Keeper.LicenseHolds.Set(f.Ctx, collections.Join3(b, "node", holdDay1), h))
		}, "indexed, but no unreleased hold"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, a, b := holdInvariantFixture(t)
			c.tamper(t, f, a, b)
			err := f.Keeper.CheckUnreleasedLicenseHolds(f.Ctx)
			require.Error(t, err)
			require.Contains(t, err.Error(), c.want)
			require.Error(t, f.Keeper.CheckInvariants(f.Ctx))
		})
	}
}
