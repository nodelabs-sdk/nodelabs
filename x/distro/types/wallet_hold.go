package types

import (
	"fmt"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// MaxWalletsPerHoldMsgBound is the most wallets a hold or release message
// may name whatever the coded configuration says: the top of
// limits.max_wallets_per_hold_msg's range. ValidateBasic checks against it;
// the handler checks against the configured value.
const MaxWalletsPerHoldMsgBound = 1000

// ParseWallet checks that a wallet is an address a claim can pay, and
// returns its bytes, the WalletHolds key: canonical bech32 of 20 or 32
// bytes, and not a 32-byte address that starts with twelve zero bytes
// (merkle.AddressWord), the same rule a claim's recipient meets. A hold of
// any other address could never stop a claim. ErrInvalidAddress otherwise;
// field names the address in the error.
func ParseWallet(field, wallet string) (sdk.AccAddress, error) {
	if err := ValidateAddress(field, wallet); err != nil {
		return nil, err
	}
	addr, err := sdk.AccAddressFromBech32(wallet)
	if err != nil {
		return nil, ErrInvalidAddress.Wrapf("%s: %s", field, err)
	}
	if _, err := merkle.AddressWord(addr); err != nil {
		return nil, ErrInvalidAddress.Wrapf("%s %s: %s", field, wallet, err)
	}
	return addr, nil
}

// ValidateBasic checks the signer, at least one wallet (ErrNoWallets), at
// most MaxWalletsPerHoldMsgBound (ErrTooManyWallets), each a wallet
// ParseWallet accepts (ErrInvalidAddress), none listed twice
// (ErrDuplicateWallet), and the optional reason's text.
func (m *MsgHoldWallets) ValidateBasic() error {
	_, err := ParseWalletsMsg(m.Signer, m.Wallets, m.Reason)
	return err
}

// ValidateBasic is MsgHoldWallets'.
func (m *MsgReleaseWallets) ValidateBasic() error {
	_, err := ParseWalletsMsg(m.Signer, m.Wallets, m.Reason)
	return err
}

// ParseWalletsMsg makes a hold or release message's ValidateBasic checks,
// in order, and returns the wallets' bytes in message order, so the handler
// parses each wallet once.
func ParseWalletsMsg(signer string, wallets []string, reason string) ([]sdk.AccAddress, error) {
	if err := ValidateAddress("signer", signer); err != nil {
		return nil, err
	}
	if err := CheckWalletCount(len(wallets), MaxWalletsPerHoldMsgBound); err != nil {
		return nil, err
	}
	out := make([]sdk.AccAddress, len(wallets))
	for i, w := range wallets {
		addr, err := ParseWallet(fmt.Sprintf("wallet %d", i), w)
		if err != nil {
			return nil, err
		}
		out[i] = addr
	}
	seen := make(map[string]int, len(out))
	for i, addr := range out {
		if j, dup := seen[string(addr)]; dup {
			return nil, ErrDuplicateWallet.Wrapf("wallets %d and %d are both %s", j, i, wallets[i])
		}
		seen[string(addr)] = i
	}
	if err := CheckText("reason", reason, false, ErrInvalidReason); err != nil {
		return nil, err
	}
	return out, nil
}

// CheckWalletCount fails with ErrNoWallets when n is 0 and with
// ErrTooManyWallets when it is above max.
func CheckWalletCount(n int, max uint32) error {
	if n == 0 {
		return ErrNoWallets.Wrap("name at least one wallet")
	}
	if uint64(n) > uint64(max) {
		return ErrTooManyWallets.Wrapf("%d wallets, more than %d", n, max)
	}
	return nil
}

// validateWalletHolds checks the genesis wallet holds: each wallet one a
// claim can pay (ParseWallet), listed once; held_by a canonical address; a
// reason that passes the text rule, bounded by the largest
// limits.max_reason_bytes, not the current one (the config can be lowered
// in an upgrade, and the export must still import); and a height of at
// least 1 with a time. The order is not checked: import writes each under
// its own key, and export lists them in key order.
func (gs GenesisState) validateWalletHolds() error {
	seen := make(map[string]struct{}, len(gs.WalletHolds))
	for i, h := range gs.WalletHolds {
		addr, err := ParseWallet("wallet", h.Wallet)
		if err != nil {
			return fmt.Errorf("wallet hold %d: %w", i, err)
		}
		if _, dup := seen[string(addr)]; dup {
			return fmt.Errorf("wallet hold %d: %s is listed twice", i, h.Wallet)
		}
		seen[string(addr)] = struct{}{}
		if err := ValidateAddress("held_by", h.HeldBy); err != nil {
			return fmt.Errorf("wallet hold of %s: %w", h.Wallet, err)
		}
		if err := ValidateText("reason", h.Reason, MaxReasonBytesCeiling, false, ErrInvalidReason); err != nil {
			return fmt.Errorf("wallet hold of %s: %w", h.Wallet, err)
		}
		if h.Height < 1 || h.Time.IsZero() {
			return fmt.Errorf("wallet hold of %s has no height or time", h.Wallet)
		}
	}
	return nil
}
