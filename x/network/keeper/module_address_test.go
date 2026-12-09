package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	licensetest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/network/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// Each message that creates an account at an address it names refuses a
// module account's address with no account stored (security audit, finding
// 1), with ErrModuleAccountAddress and no account created; with an account
// already stored there it behaves as before; and an ordinary address still
// gets its account.
func TestAccountCreatingMessagesRefuseModuleAddresses(t *testing.T) {
	for _, module := range licensetest.FakeModuleAccounts {
		modAddr := authtypes.NewModuleAddress(module)
		mod := modAddr.String()
		t.Run(module, func(t *testing.T) {
			f, ms := setup(t)
			operator := sample.AccAddress()
			f.IssueLicenses(t, operator, 2)
			admin := sample.AccAddress()
			f.GrantNetwork(t, admin, types.ActionWalletCreate)
			key := authorizeKey(t, f, ms, f.Ctx, operator)

			refuse := func(name string, run func(ctx sdk.Context) error) {
				t.Helper()
				ctx, _ := f.Ctx.CacheContext()
				err := run(ctx)
				require.ErrorIs(t, err, types.ErrModuleAccountAddress, name)
				require.ErrorContains(t, err, "is the address of the "+module+" module account", name)
				require.False(t, f.AccountKeeper.HasAccount(ctx, modAddr), name)
			}
			refuse("CreateOperatorAccount", func(ctx sdk.Context) error {
				_, err := ms.CreateOperatorAccount(ctx, &types.MsgCreateOperatorAccount{Admin: admin, Wallet: mod})
				return err
			})
			refuse("AuthorizeActivationKey", func(ctx sdk.Context) error {
				_, err := ms.AuthorizeActivationKey(ctx, &types.MsgAuthorizeActivationKey{Operator: operator, ActivationAddress: mod})
				return err
			})
			refuse("ActivateNode", func(ctx sdk.Context) error {
				_, err := ms.ActivateNode(ctx, &types.MsgActivateNode{ActivationAddress: key, Operator: operator, NodeAddress: mod, NodeType: f.NodeType})
				return err
			})

			// Ordinary addresses still get accounts.
			node := activateNode(t, f, ms, f.Ctx, key, operator)
			require.True(t, f.AccountKeeper.HasAccount(f.Ctx, sdk.MustAccAddressFromBech32(node)))

			// With the module account stored, the address is used as before.
			stored := authtypes.NewEmptyModuleAccount(module)
			f.AccountKeeper.SetAccount(f.Ctx, stored)
			_, err := ms.AuthorizeActivationKey(f.Ctx, &types.MsgAuthorizeActivationKey{Operator: operator, ActivationAddress: mod})
			require.NoError(t, err)
			require.Same(t, stored, f.AccountKeeper.GetAccount(f.Ctx, modAddr), "the stored account is left as it is")
		})
	}
}
