package types

import (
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
