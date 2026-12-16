package keeper_test

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

type activeCount struct {
	holder, licenseType string
	count               uint64
}

// activeReadsFixture issues licenses through the message server and revokes
// two, so the counts the reads see are the ones the real paths keep.
func activeReadsFixture(t *testing.T) (*keepertest.LicenseFixture, []string) {
	t.Helper()
	f, ms, ctx, owner := setupWithOwner(t)
	for _, id := range []string{"node", "nano", "validator"} {
		seedType(t, f, id)
		f.Grant(t, owner, types.ActionIssue, id)
		f.Grant(t, owner, types.ActionRevoke, id)
	}
	holders := []string{sample.AccAddress(), sample.AccAddress(), sample.AccAddress()}
	// Entries are given out of key order on purpose.
	_, err := ms.IssueLicenses(ctx, &types.MsgIssueLicenses{Issuer: owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "validator", Holder: holders[2], StartDate: "2026-01-01", Count: 1},
		{LicenseTypeId: "node", Holder: holders[0], StartDate: "2026-01-01", Count: 3},
		{LicenseTypeId: "nano", Holder: holders[1], StartDate: "2026-02-01", Count: 2},
		{LicenseTypeId: "node", Holder: holders[2], StartDate: "2026-03-01", Count: 4},
		{LicenseTypeId: "nano", Holder: holders[0], StartDate: "2026-04-01", Count: 1},
		{LicenseTypeId: "validator", Holder: holders[0], StartDate: "2026-05-01", Count: 2},
		{LicenseTypeId: "node", Holder: holders[1], StartDate: "2026-06-01", Count: 1},
	}})
	require.NoError(t, err)
	// Ids follow entry order: 2-4 are holders[0]'s node licenses, of which
	// the second is revoked, and 14 is holders[1]'s only node license, so its
	// count is removed.
	_, err = ms.RevokeLicenses(ctx, &types.MsgRevokeLicenses{Revoker: owner, LicenseTypeId: "node", LicenseIds: []uint64{3, 14}})
	require.NoError(t, err)
	return f, holders
}

func TestCurrentCount(t *testing.T) {
	f, holders := activeReadsFixture(t)
	for _, c := range []activeCount{
		{holders[0], "node", 2},
		{holders[0], "nano", 1},
		{holders[0], "validator", 2},
		{holders[1], "nano", 2},
		{holders[1], "node", 0}, // its only one was revoked
		{holders[2], "node", 4},
		{holders[2], "nano", 0},    // never held
		{holders[0], "missing", 0}, // no such license type
		{sample.AccAddress(), "node", 0},
	} {
		n, err := f.Keeper.CurrentCount(f.Ctx, c.holder, c.licenseType)
		require.NoError(t, err)
		require.Equal(t, c.count, n, "%s/%s", c.holder, c.licenseType)
	}
}

// IterateActiveCounts passes every (holder, type) count of at least 1 once,
// in (holder, license type) byte order, so each holder's entries come in one
// run, and stops when fn says so.
func TestIterateActiveCounts(t *testing.T) {
	f, holders := activeReadsFixture(t)
	want := []activeCount{
		{holders[0], "nano", 1}, {holders[0], "node", 2}, {holders[0], "validator", 2},
		{holders[1], "nano", 2},
		{holders[2], "node", 4}, {holders[2], "validator", 1},
	}
	sort.Slice(want, func(i, j int) bool {
		if want[i].holder != want[j].holder {
			return want[i].holder < want[j].holder
		}
		return want[i].licenseType < want[j].licenseType
	})

	// A zero count, should one ever be stored, is skipped.
	zeroHolder := sample.AccAddress()
	require.NoError(t, f.Keeper.ActiveLicenseCounts.Set(f.Ctx, collections.Join(zeroHolder, "node"), 0))

	var got []activeCount
	require.NoError(t, f.Keeper.IterateActiveCounts(f.Ctx, func(holder, licenseType string, count uint64) bool {
		got = append(got, activeCount{holder, licenseType, count})
		return false
	}))
	require.Equal(t, want, got)

	// Grouped by holder: once a holder's run ends, the holder never returns.
	seen := map[string]bool{}
	for i, c := range got {
		if i > 0 && got[i-1].holder != c.holder {
			require.False(t, seen[c.holder], "holder %s appears in two runs", c.holder)
		}
		seen[c.holder] = true
	}

	// The license group's total adds up from it as the tally will.
	var total uint64
	require.NoError(t, f.Keeper.IterateActiveCounts(f.Ctx, func(_, _ string, count uint64) bool {
		total += count
		return false
	}))
	require.Equal(t, uint64(12), total)

	// Stopping.
	var n int
	require.NoError(t, f.Keeper.IterateActiveCounts(f.Ctx, func(_, _ string, _ uint64) bool {
		n++
		return n == 2
	}))
	require.Equal(t, 2, n)
}

func TestIterateActiveLicenses(t *testing.T) {
	f, holders := activeReadsFixture(t)

	collect := func(holder, licenseType string) []types.License {
		var out []types.License
		require.NoError(t, f.Keeper.IterateActiveLicenses(f.Ctx, holder, licenseType, func(l types.License) bool {
			out = append(out, l)
			return false
		}))
		return out
	}

	// holders[0]'s node licenses are ids 2-4, of which 3 is revoked.
	got := collect(holders[0], "node")
	require.Len(t, got, 2)
	require.Equal(t, uint64(2), got[0].Id)
	require.Equal(t, uint64(4), got[1].Id)
	for _, l := range got {
		require.Equal(t, holders[0], l.Holder)
		require.Equal(t, "node", l.Type)
		require.Equal(t, types.StatusActive, l.Status)
		require.Equal(t, "2026-01-01", l.StartDate)
	}

	// Other types of the same holder and other holders are not mixed in.
	got = collect(holders[0], "nano")
	require.Len(t, got, 1)
	require.Equal(t, "2026-04-01", got[0].StartDate)
	require.Len(t, collect(holders[2], "node"), 4)
	require.Empty(t, collect(holders[1], "node")) // revoked
	require.Empty(t, collect(holders[0], "missing"))
	require.Empty(t, collect(sample.AccAddress(), "node"))

	// Stopping.
	var n int
	require.NoError(t, f.Keeper.IterateActiveLicenses(f.Ctx, holders[2], "node", func(types.License) bool {
		n++
		return true
	}))
	require.Equal(t, 1, n)

	// An index entry with no license behind it is an error, not a skip.
	require.NoError(t, f.Keeper.Licenses.Remove(f.Ctx, 4))
	err := f.Keeper.IterateActiveLicenses(f.Ctx, holders[0], "node", func(types.License) bool { return false })
	require.ErrorContains(t, err, "license 4")
}
