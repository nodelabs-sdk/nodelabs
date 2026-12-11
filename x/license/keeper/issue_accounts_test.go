package keeper_test

import (
	"testing"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// TestIssueLicensesCreatesHolderAccount pins the integration contract: a
// wallet holding only a license must have an on-chain account, or it cannot
// sign a zero-fee transaction.
func TestIssueLicensesCreatesHolderAccount(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	ms := keeper.NewMsgServerImpl(f.Keeper)

	issuer := sample.AccAddress()
	holder := sample.AccAddress()
	existing := sample.AccAddress()

	_, err := ms.CreateLicenseType(f.Ctx, &types.MsgCreateLicenseType{
		Creator:   f.Owner,
		Id:        "node.license",
		MaxSupply: math.ZeroInt(),
	})
	require.NoError(t, err)
	f.Grant(t, issuer, types.ActionIssue, "node.license")

	holderAddr, err := sdk.AccAddressFromBech32(holder)
	require.NoError(t, err)
	existingAddr, err := sdk.AccAddressFromBech32(existing)
	require.NoError(t, err)

	// Pre-create one holder's account; issuance must not disturb it.
	preexisting := f.AccountKeeper.NewAccountWithAddress(f.Ctx, existingAddr)
	f.AccountKeeper.SetAccount(f.Ctx, preexisting)

	require.False(t, f.AccountKeeper.HasAccount(f.Ctx, holderAddr))

	_, err = ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{
		Issuer: issuer,
		Entries: []types.IssueLicenseEntry{
			{LicenseTypeId: "node.license", Holder: holder, StartDate: "2025-01-01", Count: 2},
			{LicenseTypeId: "node.license", Holder: existing, StartDate: "2025-01-01", Count: 1},
		},
	})
	require.NoError(t, err)

	// The new holder's account was created; the existing account was reused,
	// not replaced.
	require.True(t, f.AccountKeeper.HasAccount(f.Ctx, holderAddr))
	got := f.AccountKeeper.GetAccount(f.Ctx, existingAddr)
	require.Equal(t, preexisting.GetAccountNumber(), got.GetAccountNumber())
}

// Issuing to a module account's address with no account stored is refused
// (security audit, finding 1) with ErrModuleAccountAddress and no account
// created; with an account stored there it is issued as before.
func TestIssueLicensesRefusesModuleAddress(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	ms := keeper.NewMsgServerImpl(f.Keeper)
	issuer := sample.AccAddress()
	_, err := ms.CreateLicenseType(f.Ctx, &types.MsgCreateLicenseType{Creator: f.Owner, Id: "node.license", MaxSupply: math.ZeroInt()})
	require.NoError(t, err)
	f.Grant(t, issuer, types.ActionIssue, "node.license")

	for _, module := range keepertest.FakeModuleAccounts {
		modAddr := authtypes.NewModuleAddress(module)
		ctx, _ := f.Ctx.CacheContext()
		_, err := ms.IssueLicenses(ctx, &types.MsgIssueLicenses{Issuer: issuer, Entries: []types.IssueLicenseEntry{
			{LicenseTypeId: "node.license", Holder: sample.AccAddress(), StartDate: "2025-01-01", Count: 1},
			{LicenseTypeId: "node.license", Holder: modAddr.String(), StartDate: "2025-01-01", Count: 1},
		}})
		require.ErrorIs(t, err, types.ErrModuleAccountAddress, module)
		require.ErrorContains(t, err, "is the address of the "+module+" module account")
		require.False(t, f.AccountKeeper.HasAccount(ctx, modAddr))

		stored := authtypes.NewEmptyModuleAccount(module)
		f.AccountKeeper.SetAccount(f.Ctx, stored)
		_, err = ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: issuer, Entries: []types.IssueLicenseEntry{
			{LicenseTypeId: "node.license", Holder: modAddr.String(), StartDate: "2025-01-01", Count: 1},
		}})
		require.NoError(t, err, module)
		require.Same(t, stored, f.AccountKeeper.GetAccount(f.Ctx, modAddr))
	}
}
