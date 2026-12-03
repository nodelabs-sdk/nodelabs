package types

import "cosmossdk.io/errors"

var (
	ErrInvalidSigner = errors.Register(ModuleName, 1100, "expected the module authority as the signer")
	ErrInvalidParams = errors.Register(ModuleName, 1101, "invalid fee-exemption settings")
	// ErrSettingsUnavailable rejects a transaction that might be zero-fee
	// when the settings cannot be read: it is not admitted as zero-fee
	// without them.
	ErrSettingsUnavailable = errors.Register(ModuleName, 1102, "fee-exemption settings could not be read")
)
