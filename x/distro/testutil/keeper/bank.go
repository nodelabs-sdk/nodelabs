package keeper

import (
	"context"
	"slices"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Bank is an in-memory bank for tests: balances by address, module accounts
// at their usual addresses, and the addresses it will not send to. It keeps
// nothing in the store, so a test that counts store access is not affected,
// and a failed message's transfers are not undone (a cached context does not
// reach it): the keeper makes every check before it moves coins.
type Bank struct {
	Balances map[string]sdk.Coins
	Blocked  map[string]bool
	// Burned is the total burned.
	Burned sdk.Coins
	// Minted is the total minted; MintCalls counts MintCoins calls and
	// Sends counts SendCoinsFromModuleToAccount calls.
	Minted    sdk.Coins
	MintCalls int
	Sends     int
	// ExtraSupply is added to the summed balances by GetSupply.
	ExtraSupply sdk.Coins
	// accounts is what BurnCoins reads a module's permissions from, as the
	// SDK's bank keeper reads its account keeper. NewAccounts sets it.
	accounts *Accounts
}

var _ types.BankKeeper = (*Bank)(nil)

// NewBank returns an empty bank that blocks the module's two accounts,
// distro and distro_bonds, as the app does.
func NewBank() *Bank {
	return &Bank{
		Balances: map[string]sdk.Coins{},
		Blocked: map[string]bool{
			authtypes.NewModuleAddress(types.ModuleName).String():      true,
			authtypes.NewModuleAddress(types.BondAccountName).String(): true,
		},
		Burned: sdk.NewCoins(),
		Minted: sdk.NewCoins(),
	}
}

// ModuleAddress is a module account's address.
func ModuleAddress(name string) sdk.AccAddress { return authtypes.NewModuleAddress(name) }

// Fund adds coins to an address.
func (b *Bank) Fund(addr string, coins ...sdk.Coin) {
	b.Balances[addr] = b.Balances[addr].Add(coins...)
}

// Balance is an address's balance of a denomination.
func (b *Bank) Balance(addr, denom string) sdk.Coin {
	return sdk.NewCoin(denom, b.Balances[addr].AmountOf(denom))
}

// ModuleBalance is the distro module account's balance: what claims are
// paid through. It never holds a bond.
func (b *Bank) ModuleBalance() sdk.Coins {
	return b.Balances[ModuleAddress(types.ModuleName).String()]
}

// BondBalance is the bond account's balance, distro_bonds: the bonds of the
// challenges not yet ruled on, and anything else sent to it.
func (b *Bank) BondBalance() sdk.Coins {
	return b.Balances[ModuleAddress(types.BondAccountName).String()]
}

func (b *Bank) send(from, to string, amt sdk.Coins) error {
	bal := b.Balances[from]
	left, neg := bal.SafeSub(amt...)
	if neg {
		return sdkerrors.ErrInsufficientFunds.Wrapf("spendable balance %s is smaller than %s", bal, amt)
	}
	b.Balances[from] = left
	b.Balances[to] = b.Balances[to].Add(amt...)
	return nil
}

// MintCoins implements types.BankKeeper. Like the SDK's, it panics when the
// module account has no Minter permission, read as BurnCoins reads Burner.
// Minted counts the total minted and MintCalls the calls.
func (b *Bank) MintCoins(_ context.Context, module string, amt sdk.Coins) error {
	if !slices.Contains(b.permissions(module), authtypes.Minter) {
		panic(sdkerrors.ErrUnauthorized.Wrapf("module account %s does not have permissions to mint tokens", module))
	}
	b.Fund(ModuleAddress(module).String(), amt...)
	b.Minted = b.Minted.Add(amt...)
	b.MintCalls++
	return nil
}

// permissions are a module account's permissions: the stored account's,
// or the app's from which the SDK would create it. A stored account that is
// not a module account panics, as in the SDK.
func (b *Bank) permissions(module string) []string {
	if b.accounts == nil {
		return []string{authtypes.Minter, authtypes.Burner}
	}
	perms := b.accounts.Permissions[module]
	if acc, ok := b.accounts.Stored[ModuleAddress(module).String()]; ok {
		macc, isModule := acc.(sdk.ModuleAccountI)
		if !isModule {
			panic("account is not a module account")
		}
		perms = macc.GetPermissions()
	}
	return perms
}

// BurnCoins implements types.BankKeeper. Like the SDK's, it panics when
// the module account has no Burner permission: the stored module account's
// when Accounts.Stored holds one at its address, otherwise Accounts.
// Permissions', from which the SDK would create the account; and when the
// account stored there is not a module account.
func (b *Bank) BurnCoins(_ context.Context, module string, amt sdk.Coins) error {
	addr := ModuleAddress(module).String()
	var perms []string
	if b.accounts != nil {
		perms = b.accounts.Permissions[module]
		if acc, ok := b.accounts.Stored[addr]; ok {
			macc, isModule := acc.(sdk.ModuleAccountI)
			if !isModule {
				panic("account is not a module account")
			}
			perms = macc.GetPermissions()
		}
	}
	if !slices.Contains(perms, authtypes.Burner) {
		panic(sdkerrors.ErrUnauthorized.Wrapf("module account %s does not have permissions to burn tokens", module))
	}
	left, neg := b.Balances[addr].SafeSub(amt...)
	if neg {
		return sdkerrors.ErrInsufficientFunds.Wrapf("cannot burn %s", amt)
	}
	b.Balances[addr] = left
	b.Burned = b.Burned.Add(amt...)
	return nil
}

// SendCoinsFromModuleToAccount implements types.BankKeeper.
func (b *Bank) SendCoinsFromModuleToAccount(_ context.Context, module string, to sdk.AccAddress, amt sdk.Coins) error {
	b.Sends++
	if b.Blocked[to.String()] {
		return sdkerrors.ErrUnauthorized.Wrapf("%s is not allowed to receive funds", to)
	}
	return b.send(ModuleAddress(module).String(), to.String(), amt)
}

// SendCoinsFromAccountToModule implements types.BankKeeper.
func (b *Bank) SendCoinsFromAccountToModule(_ context.Context, from sdk.AccAddress, module string, amt sdk.Coins) error {
	return b.send(from.String(), ModuleAddress(module).String(), amt)
}

// GetAllBalances implements types.BankKeeper.
func (b *Bank) GetAllBalances(_ context.Context, addr sdk.AccAddress) sdk.Coins {
	return b.Balances[addr.String()]
}

// BlockedAddr implements types.BankKeeper.
func (b *Bank) BlockedAddr(addr sdk.AccAddress) bool { return b.Blocked[addr.String()] }

// GetSupply implements types.BankKeeper: every balance of the denomination,
// summed, plus ExtraSupply, which a test sets for coins held elsewhere.
func (b *Bank) GetSupply(_ context.Context, denom string) sdk.Coin {
	total := b.ExtraSupply.AmountOf(denom)
	for _, bal := range b.Balances {
		total = total.Add(bal.AmountOf(denom))
	}
	return sdk.NewCoin(denom, total)
}

// Accounts gives module account permissions, the app's map: by default the
// module's own map with burning allowed, types.ModuleAccountPermissions(true),
// as in the app: distro with Minter, distro_bonds with Burner. Stored is the
// accounts stored by address, empty by default, as on a chain where no
// account was ever stored at the module addresses.
type Accounts struct {
	Permissions map[string][]string
	Stored      map[string]sdk.AccountI
}

var _ types.AccountKeeper = (*Accounts)(nil)

// NewAccounts returns the default permissions, and makes bank's BurnCoins
// read them.
func NewAccounts(bank *Bank) *Accounts {
	a := &Accounts{
		Permissions: types.ModuleAccountPermissions(true),
		Stored:      map[string]sdk.AccountI{},
	}
	bank.accounts = a
	return a
}

// GetModuleAddressAndPermissions implements types.AccountKeeper. Like the
// SDK's, it returns a nil address for a module with no entry.
func (a *Accounts) GetModuleAddressAndPermissions(module string) (sdk.AccAddress, []string) {
	perms, ok := a.Permissions[module]
	if !ok {
		return nil, nil
	}
	return ModuleAddress(module), slices.Clone(perms)
}

// GetAccount implements types.AccountKeeper.
func (a *Accounts) GetAccount(_ context.Context, addr sdk.AccAddress) sdk.AccountI {
	return a.Stored[addr.String()]
}

// GetModuleAccount implements types.AccountKeeper. Like the SDK's, it
// stores the module account with the module's permissions when none is
// stored, and panics when the stored account is not a module account.
func (a *Accounts) GetModuleAccount(_ context.Context, module string) sdk.ModuleAccountI {
	key := ModuleAddress(module).String()
	if acc, ok := a.Stored[key]; ok {
		macc, ok := acc.(sdk.ModuleAccountI)
		if !ok {
			panic("account is not a module account")
		}
		return macc
	}
	macc := authtypes.NewEmptyModuleAccount(module, a.Permissions[module]...)
	a.Stored[key] = macc
	return macc
}

// SetAccount implements types.AccountKeeper.
func (a *Accounts) SetAccount(_ context.Context, acc sdk.AccountI) {
	a.Stored[acc.GetAddress().String()] = acc
}

// StoreModuleAccount stores the module account of module with perms, as a
// chain that stored it earlier with other permissions would have it.
func (a *Accounts) StoreModuleAccount(module string, perms ...string) {
	a.Stored[ModuleAddress(module).String()] = authtypes.NewEmptyModuleAccount(module, perms...)
}

// CommunityPoolModule is the module account the test community pool is held
// in.
const CommunityPoolModule = "distribution"

// Pool is a community pool for tests, held in CommunityPoolModule's account.
type Pool struct{ bank *Bank }

var _ types.CommunityPoolKeeper = (*Pool)(nil)

// FundCommunityPool implements types.CommunityPoolKeeper.
func (p *Pool) FundCommunityPool(_ context.Context, amt sdk.Coins, sender sdk.AccAddress) error {
	return p.bank.send(sender.String(), ModuleAddress(CommunityPoolModule).String(), amt)
}

// Balance is the pool's balance.
func (p *Pool) Balance() sdk.Coins {
	return p.bank.Balances[ModuleAddress(CommunityPoolModule).String()]
}
