package keeper

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

// FakeAccountKeeper is a map-backed types.AccountKeeper for keeper tests.
// ModulePermissions is the app's module account permission map; by default
// it has the distro module's entry and the fee collector's, with no
// account stored at either address.
type FakeAccountKeeper struct {
	accounts          map[string]sdk.AccountI
	nextNum           uint64
	ModulePermissions map[string]authtypes.PermissionsForAddress
}

// FakeModuleAccounts are the module names in FakeAccountKeeper's default
// permission map.
var FakeModuleAccounts = []string{"distro", authtypes.FeeCollectorName}

func NewFakeAccountKeeper() *FakeAccountKeeper {
	perms := map[string]authtypes.PermissionsForAddress{
		"distro":                   authtypes.NewPermissionsForAddress("distro", []string{authtypes.Minter, authtypes.Burner}),
		authtypes.FeeCollectorName: authtypes.NewPermissionsForAddress(authtypes.FeeCollectorName, nil),
	}
	return &FakeAccountKeeper{accounts: make(map[string]sdk.AccountI), ModulePermissions: perms}
}

// GetModulePermissions returns ModulePermissions.
func (f *FakeAccountKeeper) GetModulePermissions() map[string]authtypes.PermissionsForAddress {
	return f.ModulePermissions
}

func (f *FakeAccountKeeper) GetAccount(_ context.Context, addr sdk.AccAddress) sdk.AccountI {
	return f.accounts[addr.String()]
}

func (f *FakeAccountKeeper) HasAccount(_ context.Context, addr sdk.AccAddress) bool {
	_, ok := f.accounts[addr.String()]
	return ok
}

func (f *FakeAccountKeeper) NewAccountWithAddress(_ context.Context, addr sdk.AccAddress) sdk.AccountI {
	acc := authtypes.NewBaseAccountWithAddress(addr)
	if err := acc.SetAccountNumber(f.nextNum); err != nil {
		panic(err)
	}
	f.nextNum++
	return acc
}

func (f *FakeAccountKeeper) SetAccount(_ context.Context, acc sdk.AccountI) {
	f.accounts[acc.GetAddress().String()] = acc
}
