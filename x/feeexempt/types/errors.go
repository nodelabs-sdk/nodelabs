package types

import "cosmossdk.io/errors"

var (
	ErrInvalidSigner = errors.Register(ModuleName, 1100, "expected the module authority as the signer")
	ErrInvalidParams = errors.Register(ModuleName, 1101, "invalid fee-exemption settings")
)
