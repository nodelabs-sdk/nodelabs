package types

import (
	"context"

	"cosmossdk.io/core/address"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// The interfaces below are narrow and return plain values, so this module's
// go.mod imports neither x/license nor x/network (plan section 4.3). An app
// whose keepers do not match exactly wires a small adapter. Stage 1 declares
// them; later stages take them in the keeper constructor.

// LicenseKeeper is what distro reads from x/license. The license weights and
// the per-holder cap are fixed in each chain's app and held by x/license, not
// by distro (implementation plan section 2).
type LicenseKeeper interface {
	// CappedUnits returns a holder's weight in units, after the per-holder
	// cap (stage 4).
	CappedUnits(ctx context.Context, holder sdk.AccAddress) (uint64, error)
	// GetCappedVotingTotal returns the maintained capped total over all
	// holders (stage 4).
	GetCappedVotingTotal(ctx context.Context) (uint64, error)
	// HasVotingConfig reports whether the app gave x/license a weight
	// configuration (Q-14).
	HasVotingConfig(ctx context.Context) bool
	// ActiveCount returns a license type's active count (DV2.R257).
	ActiveCount(ctx context.Context, licenseType string) (uint64, error)
	// HasLicenseType reports whether a license type exists. Exists today in
	// x/license with this signature.
	HasLicenseType(ctx context.Context, licenseType string) (bool, error)
	// HoldReleased reports whether the hold (holder, type, hold date) was
	// released and at what height (DV2.R262, stage 6).
	HoldReleased(ctx context.Context, holder sdk.AccAddress, licenseType, holdDate string) (released bool, height int64, err error)
}

// NetworkKeeper is what distro reads from x/network (DV2.R264, DV2.R265).
type NetworkKeeper interface {
	GetNodeOperator(ctx context.Context, node sdk.AccAddress) (operator sdk.AccAddress, nodeType string, active bool, found bool, err error)
	IsActiveNodeOf(ctx context.Context, node, operator sdk.AccAddress) (bool, error)
}

// StakingKeeper gives current bonded power (DV2.R270, DV2.R271; O-46: the
// power stored at the last validator-set update) and the validator address
// codec used to check the trusted set.
type StakingKeeper interface {
	GetLastValidatorPower(ctx context.Context, operator sdk.ValAddress) (int64, error)
	GetLastTotalPower(ctx context.Context) (math.Int, error)
	ValidatorAddressCodec() address.Codec
}

// BankKeeper mints on claim and escrows, returns and burns bonds (DV2.R279).
type BankKeeper interface {
	MintCoins(ctx context.Context, moduleName string, amt sdk.Coins) error
	BurnCoins(ctx context.Context, moduleName string, amt sdk.Coins) error
	SendCoinsFromModuleToAccount(ctx context.Context, senderModule string, recipient sdk.AccAddress, amt sdk.Coins) error
	SendCoinsFromAccountToModule(ctx context.Context, sender sdk.AccAddress, recipientModule string, amt sdk.Coins) error
	// GetAllBalances is for the check that the module account holds at
	// least the escrowed bonds: genesis validation and the bond invariant.
	GetAllBalances(ctx context.Context, addr sdk.AccAddress) sdk.Coins
}

// DistributionKeeper funds the community pool with slashed bonds (DV2.R280).
type DistributionKeeper interface {
	FundCommunityPool(ctx context.Context, amount sdk.Coins, sender sdk.AccAddress) error
}

// AccountKeeper gives the module account and the account address codec
// (DV2.R277).
type AccountKeeper interface {
	GetModuleAddress(moduleName string) sdk.AccAddress
	AddressCodec() address.Codec
}
