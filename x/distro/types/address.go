package types

import (
	"fmt"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// ValidateAddress checks that addr is a bech32 account address in canonical
// form, and returns ErrInvalidAddress if it is not. field names the address
// in the error.
func ValidateAddress(field, addr string) error {
	if err := accesstypes.ValidateCanonicalAddress(field, addr); err != nil {
		return ErrInvalidAddress.Wrap(err.Error())
	}
	return nil
}

// ParseAddress makes ValidateAddress's check, with the same errors, and
// returns the address's bytes: one bech32 decode, and the encoding of what
// it decoded, which must give addr back for addr to be canonical
// (accesstypes.ValidateCanonicalAddress). A caller that needs the bytes
// uses it so as not to decode the address twice.
func ParseAddress(field, addr string) (sdk.AccAddress, error) {
	decoded, err := sdk.AccAddressFromBech32(addr)
	if err != nil {
		return nil, ErrInvalidAddress.Wrap(fmt.Sprintf("invalid %s address: %s", field, err))
	}
	if decoded.String() != addr {
		return nil, ErrInvalidAddress.Wrap(fmt.Sprintf("%s address %q is not in canonical form", field, addr))
	}
	return decoded, nil
}
