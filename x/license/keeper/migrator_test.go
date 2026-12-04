package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

func TestMigrate1to2RebuildsActiveLicenseCounts(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	a, b := sample.AccAddress(), sample.AccAddress()
	keepertest.SeedActiveLicenses(t, f.Keeper, f.Ctx, a, "type.a", 3)
	keepertest.SeedActiveLicenses(t, f.Keeper, f.Ctx, a, "type.b", 2)
	keepertest.SeedActiveLicenses(t, f.Keeper, f.Ctx, b, "type.a", 4)

	// Simulate a v1 store: the index exists, the counts do not.
	require.NoError(t, f.Keeper.ActiveLicenseCounts.Clear(f.Ctx, nil))
	count, err := f.Keeper.CountActiveLicenses(f.Ctx, a, []string{"type.a", "type.b"}, 0)
	require.NoError(t, err)
	require.Zero(t, count)

	require.Error(t, f.Keeper.CheckInvariants(f.Ctx))
	require.NoError(t, keeper.NewMigrator(f.Keeper).Migrate1to2(f.Ctx))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	count, err = f.Keeper.CountActiveLicenses(f.Ctx, a, []string{"type.a", "type.b"}, 0)
	require.NoError(t, err)
	require.Equal(t, uint64(5), count)
	count, err = f.Keeper.CountActiveLicenses(f.Ctx, b, []string{"type.a"}, 0)
	require.NoError(t, err)
	require.Equal(t, uint64(4), count)
}

// TestMigrate2to3 starts from a version 2 store — licenses, indexes, counts,
// params and grants, and none of the vote state — and checks that after the
// migration every version 2 record reads as before, the vote figures read as
// zero, the invariants hold, and weights set afterwards are computed from the
// counts the version 2 store kept.
func TestMigrate2to3(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	a, b := sample.AccAddress(), sample.AccAddress()
	keepertest.SeedActiveLicenses(t, f.Keeper, f.Ctx, a, "type.a", 3)
	keepertest.SeedActiveLicenses(t, f.Keeper, f.Ctx, a, "type.b", 2)
	keepertest.SeedActiveLicenses(t, f.Keeper, f.Ctx, b, "type.a", 4)

	// A version 2 store has none of the vote state.
	for _, has := range []func() (bool, error){
		func() (bool, error) { return f.Keeper.VoteSettings.Has(f.Ctx) },
		func() (bool, error) { return f.Keeper.TotalCappedVoteWeight.Has(f.Ctx) },
	} {
		ok, err := has()
		require.NoError(t, err)
		require.False(t, ok)
	}
	it, err := f.Keeper.HolderVoteWeights.Iterate(f.Ctx, nil)
	require.NoError(t, err)
	require.False(t, it.Valid())
	it.Close()

	before := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, keeper.NewMigrator(f.Keeper).Migrate2to3(f.Ctx))
	after := f.Keeper.ExportGenesis(f.Ctx)

	require.Equal(t, before, after)
	require.Equal(t, f.Owner, after.Params.Owner)
	require.Empty(t, after.VoteSettings.Weights)
	require.Zero(t, after.VoteSettings.MaxWeightPerHolder)
	count, err := f.Keeper.CountActiveLicenses(f.Ctx, a, []string{"type.a", "type.b"}, 0)
	require.NoError(t, err)
	require.Equal(t, uint64(5), count)

	total, err := f.Keeper.GetTotalCappedVoteWeight(f.Ctx)
	require.NoError(t, err)
	require.Zero(t, total)
	for _, h := range []string{a, b} {
		w, err := f.Keeper.GetHolderCappedVoteWeight(f.Ctx, h)
		require.NoError(t, err)
		require.Zero(t, w)
	}
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// Weights set after the upgrade use the version 2 counts.
	_, err = keeper.NewMsgServerImpl(f.Keeper).UpdateVoteSettings(f.Ctx, &types.MsgUpdateVoteSettings{
		Authority: f.Authority,
		VoteSettings: types.VoteSettings{
			Weights:            []types.LicenseTypeVoteWeight{{LicenseTypeId: "type.a", Weight: 2}, {LicenseTypeId: "type.b", Weight: 5}},
			MaxWeightPerHolder: 12,
		},
	})
	require.NoError(t, err)
	wa, err := f.Keeper.GetHolderVoteWeight(f.Ctx, a)
	require.NoError(t, err)
	require.Equal(t, uint64(3*2+2*5), wa)
	total, err = f.Keeper.GetTotalCappedVoteWeight(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(12+4*2), total)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}
