package types

import (
	"context"

	"cosmossdk.io/core/address"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// The interfaces below are narrow and return plain values, so this module's
// go.mod imports neither x/license nor x/network (plan section 5.3). An app
// whose keepers do not match exactly wires a small adapter. The keeper takes
// NetworkKeeper from stage 3; later stages take the others.

// LicenseKeeper is what distro reads from x/license. The license vote
// weights and the per-holder cap are settings in x/license, which also keeps
// the capped total; distro has no settings for them (implementation plan
// section 3, a working decision until the design answers Q-6).
type LicenseKeeper interface {
	// The first four methods are placeholders for the tally, which stage 4
	// builds. Their names and signatures are provisional until then, and
	// x/license does not have them yet.

	// CappedUnits returns a holder's weight in units, after the per-holder
	// cap. Provisional (stage 4).
	CappedUnits(ctx context.Context, holder sdk.AccAddress) (uint64, error)
	// GetCappedVotingTotal returns the capped total over all holders that
	// x/license keeps. Provisional (stage 4).
	GetCappedVotingTotal(ctx context.Context) (uint64, error)
	// HasVotingConfig reports whether x/license has its weight settings
	// (Q-6). Provisional (stage 4).
	HasVotingConfig(ctx context.Context) bool
	// ActiveCount returns a license type's active count. Provisional
	// (stage 4).
	ActiveCount(ctx context.Context, licenseType string) (uint64, error)
	// HasLicenseType reports whether a license type exists. Exists today in
	// x/license with this signature.
	HasLicenseType(ctx context.Context, licenseType string) (bool, error)
	// HoldReleased reports whether the hold (holder, type, hold date) was
	// released and at what height (stage 6, D-77).
	HoldReleased(ctx context.Context, holder sdk.AccAddress, licenseType, holdDate string) (released bool, height int64, err error)
}

// NetworkKeeper is what distro reads from x/network: a node's operator and
// whether it is active (D-16, D-17). The keeper takes it from stage 3:
// authorising a voting agent and every vote read it. Neither read depends on
// how many licenses the operator holds, so a vote costs the same gas for
// every operator.
type NetworkKeeper interface {
	// GetNodeOperator returns the operator a node was activated under, its
	// node type and whether it is active. found is false for an address
	// that was never activated.
	GetNodeOperator(ctx context.Context, node sdk.AccAddress) (operator sdk.AccAddress, nodeType string, active bool, found bool, err error)
	// IsActiveNodeOf reports whether node is active and was activated under
	// operator.
	IsActiveNodeOf(ctx context.Context, node, operator sdk.AccAddress) (bool, error)
}

// StakingKeeper gives current bonded power, the power stored at the last
// validator-set update (D-24), and the validator address codec.
type StakingKeeper interface {
	GetLastValidatorPower(ctx context.Context, operator sdk.ValAddress) (int64, error)
	GetLastTotalPower(ctx context.Context) (math.Int, error)
	ValidatorAddressCodec() address.Codec
}

// BankKeeper mints on claim and escrows, returns and burns bonds.
type BankKeeper interface {
	MintCoins(ctx context.Context, moduleName string, amt sdk.Coins) error
	BurnCoins(ctx context.Context, moduleName string, amt sdk.Coins) error
	SendCoinsFromModuleToAccount(ctx context.Context, senderModule string, recipient sdk.AccAddress, amt sdk.Coins) error
	SendCoinsFromAccountToModule(ctx context.Context, sender sdk.AccAddress, recipientModule string, amt sdk.Coins) error
	// GetAllBalances is for the check that the module account holds at
	// least the escrowed bonds: genesis validation and the bond invariant.
	GetAllBalances(ctx context.Context, addr sdk.AccAddress) sdk.Coins
}

// DistributionKeeper funds the community pool with slashed bonds.
type DistributionKeeper interface {
	FundCommunityPool(ctx context.Context, amount sdk.Coins, sender sdk.AccAddress) error
}

// AccountKeeper gives the module account and the account address codec.
type AccountKeeper interface {
	GetModuleAddress(moduleName string) sdk.AccAddress
	AddressCodec() address.Codec
}
