package types

import (
	"context"

	"cosmossdk.io/core/address"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// The interfaces below are narrow and return plain values, so this module's
// go.mod imports neither x/license nor x/network (plan section 5.3). An app
// whose keepers do not match exactly wires a small adapter. The keeper takes
// NetworkKeeper from stage 3 and LicenseKeeper and StakingKeeper from stage 4;
// later stages take the others.

// LicenseKeeper is what the tally reads from x/license (D-26, D-27). The
// license vote weights and the per-holder cap are settings in x/license,
// which also keeps the capped total; distro has no settings for them
// (implementation plan section 3, a working decision until the design
// answers Q-6). x/license's keeper has these methods as they are. With no
// vote weights set in x/license both read zero, and the license group has no
// eligible weight (P-6, D-7).
type LicenseKeeper interface {
	// CappedVoteWeightReader reads the license vote settings once and
	// returns a function giving a holder's vote weight after the per-holder
	// cap, one read each, from current state. The cap rule stays in
	// x/license, with the capped total. A tally block calls it once, the
	// first time it needs a license weight. holder is the canonical bech32
	// account address, the form every vote's operator has.
	CappedVoteWeightReader(ctx context.Context) (func(ctx context.Context, holder string) (uint64, error), error)
	// GetTotalCappedVoteWeight returns the sum of every holder's capped
	// weight: the license group's eligible total.
	GetTotalCappedVoteWeight(ctx context.Context) (uint64, error)
}

// LicenseHoldKeeper is what claims will read from x/license for license
// holds (stage 6, D-77, Q-37). Provisional: x/license does not have it yet,
// and nothing takes it before stage 6.
type LicenseHoldKeeper interface {
	// HoldReleased reports whether the hold (holder, type, hold date) was
	// released and at what height.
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

// FeeExemptChecker is the part of the app's fee-exemption gate the keeper
// reads at start-up: whether a message type is fee-exempt. The vote must be
// (D-19), or the node refuses to start. feeexempt/ante's Gate has this
// method; the keeper does not import the ante package.
type FeeExemptChecker interface {
	IsFeeExempt(typeURL string) bool
}

// StakingKeeper is what the tally reads from x/staking, with the SDK
// keeper's own methods, so the app passes its staking keeper as it is.
//
// The validator group reads the power stored at the last validator-set
// update (Q-19): a validator's last power and the last total power (D-24).
// The stakeholder group reads what governance's tally reads (D-122): the
// bonded validators with their tokens and shares, each voter's delegations,
// and the bonded pool's tokens as the eligible total.
type StakingKeeper interface {
	GetLastValidatorPower(ctx context.Context, operator sdk.ValAddress) (int64, error)
	GetLastTotalPower(ctx context.Context) (math.Int, error)
	ValidatorAddressCodec() address.Codec
	IterateBondedValidatorsByPower(ctx context.Context, fn func(index int64, validator stakingtypes.ValidatorI) (stop bool)) error
	IterateDelegations(ctx context.Context, delegator sdk.AccAddress, fn func(index int64, delegation stakingtypes.DelegationI) (stop bool)) error
	TotalBondedTokens(ctx context.Context) (math.Int, error)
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
