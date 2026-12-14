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
	// LicenseHoldKeeper is the claim rule's read.
	LicenseHoldKeeper
}

// LicenseHoldKeeper is what claims read from x/license for the
// LICENSE_HOLD claim rule (D-77, Q-34, Q-37), with x/license's own method.
type LicenseHoldKeeper interface {
	// HoldReleased reports whether the hold (holder, license type, hold day)
	// exists and was released, and the height it was released at. A hold
	// that does not exist reads as not released. holdDay is the Unix day
	// number of the hold's date. Claims never compare the height with
	// anything (plan section 7.1, L2): a released hold is released.
	HoldReleased(ctx context.Context, holder sdk.AccAddress, licenseType string, holdDay uint32) (released bool, height int64, err error)
}

// NetworkKeeper is what distro reads from x/network: a node's operator and
// whether it is active (D-16, D-17). The keeper takes it from stage 3:
// authorizing a voting agent and every vote read it. Neither read depends on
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
	// GetValidator reads one validator, failing with
	// stakingtypes.ErrNoValidatorFound for an address that has none. A
	// challenge's support reads the validators of the supporter's own
	// delegations with it, not every bonded validator.
	GetValidator(ctx context.Context, addr sdk.ValAddress) (stakingtypes.Validator, error)
}

// BankKeeper holds challenge bonds in the module account, returns them and
// burns slashed ones, and mints what claims pay (D-65). The SDK's bank keeper
// has these methods as they are.
type BankKeeper interface {
	MintCoins(ctx context.Context, moduleName string, amt sdk.Coins) error
	// BurnCoins panics, in the SDK's bank keeper, when the stored module
	// account (or, before one is stored, the app's permission map) lacks the
	// Burner permission: the keeper checks the same first (AccountKeeper).
	BurnCoins(ctx context.Context, moduleName string, amt sdk.Coins) error
	SendCoinsFromModuleToAccount(ctx context.Context, senderModule string, recipient sdk.AccAddress, amt sdk.Coins) error
	SendCoinsFromAccountToModule(ctx context.Context, sender sdk.AccAddress, recipientModule string, amt sdk.Coins) error
	// GetAllBalances is for the check that the module account holds at
	// least the bonds of the challenges not yet ruled on: InitGenesis and
	// the challenge invariant.
	GetAllBalances(ctx context.Context, addr sdk.AccAddress) sdk.Coins
	// BlockedAddr reports whether the bank module refuses to send coins to
	// an address, as it does to module accounts. A bond is never taken from
	// a challenger it could not be returned to, and a blocked recipient
	// cannot be the slash destination.
	BlockedAddr(addr sdk.AccAddress) bool
	// GetSupply is the coin's total supply, which a claim checks when
	// supply.check is on (D-164).
	GetSupply(ctx context.Context, denom string) sdk.Coin
}

// CommunityPoolKeeper funds the community pool with slashed bonds (D-139).
// x/distribution's keeper has this method, and so does x/protocolpool's.
// It is optional: a chain without a community pool passes none, and then
// SLASH_DESTINATION_COMMUNITY_POOL is refused.
type CommunityPoolKeeper interface {
	FundCommunityPool(ctx context.Context, amount sdk.Coins, sender sdk.AccAddress) error
}

// AccountKeeper gives the module account's address and the permissions the
// app gives it, reads the account stored at an address, and stores the
// module account. The SDK's account keeper has these methods as they are.
type AccountKeeper interface {
	// GetModuleAddressAndPermissions returns the address and permissions in
	// the app's module account permission map, and a nil address for a
	// module the map has no entry for. NewKeeper refuses to build without the
	// entry.
	GetModuleAddressAndPermissions(moduleName string) (addr sdk.AccAddress, permissions []string)
	// GetAccount returns the account stored at addr, or nil. Unlike
	// GetModuleAccount it never creates one. The bank keeper loads the stored
	// module account, not the permission map, when it burns, so the slash
	// destination check reads it.
	GetAccount(ctx context.Context, addr sdk.AccAddress) sdk.AccountI
	// GetModuleAccount returns the module account, storing it with the
	// app's permissions when none is stored. It panics when the account
	// stored at the address is not a module account, so InitGenesis checks
	// the stored account (GetAccount) before calling it.
	GetModuleAccount(ctx context.Context, moduleName string) sdk.ModuleAccountI
}

// BondKeepers are the keepers challenge bonds need: Bank and Account are
// required, CommunityPool is optional (nil on a chain with no community
// pool).
type BondKeepers struct {
	Bank          BankKeeper
	Account       AccountKeeper
	CommunityPool CommunityPoolKeeper
}
