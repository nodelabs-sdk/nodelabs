package types

import "cosmossdk.io/collections"

const (
	// ModuleName is the module's name, also its store key and router key.
	ModuleName = "feeexempt"
	StoreKey   = ModuleName
	RouterKey  = ModuleName
)

// ParamsPrefix holds the settings.
var ParamsPrefix = collections.NewPrefix(1)
