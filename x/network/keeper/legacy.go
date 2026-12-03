package keeper

import (
	"context"
	"fmt"

	v2 "github.com/nodelabs-sdk/nodelabs/x/network/migrations/v2"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// LegacyFeeExemptCaps reads the three caps on a zero-fee transaction that
// the version 2 settings held in fields 8 to 10 (max_gasless_gas,
// max_gasless_msgs and max_gasless_tx_bytes), decoding the raw stored
// settings with the version 2 type.
//
// An upgrade handler calls it before running the module migrations, because
// Migrate2to3 rewrites the settings without those fields. It returns an error
// if there are no stored settings or if any of the three is absent or zero,
// so a handler that calls it too late fails instead of importing zeros.
func (k Keeper) LegacyFeeExemptCaps(ctx context.Context) (maxGas, maxMsgs, maxTxBytes uint64, err error) {
	bz, err := k.storeService.OpenKVStore(ctx).Get(types.ParamsPrefix)
	if err != nil {
		return 0, 0, 0, err
	}
	if bz == nil {
		return 0, 0, 0, fmt.Errorf("x/network has no stored settings")
	}
	var legacy v2.Params
	if err := legacy.Unmarshal(bz); err != nil {
		return 0, 0, 0, err
	}
	if legacy.MaxGaslessGas == 0 || legacy.MaxGaslessMsgs == 0 || legacy.MaxGaslessTxBytes == 0 {
		return 0, 0, 0, fmt.Errorf(
			"x/network settings hold no fee-exempt caps (max_gasless_gas %d, max_gasless_msgs %d, max_gasless_tx_bytes %d): "+
				"read them before the version 3 migration runs",
			legacy.MaxGaslessGas, legacy.MaxGaslessMsgs, legacy.MaxGaslessTxBytes)
	}
	return legacy.MaxGaslessGas, legacy.MaxGaslessMsgs, legacy.MaxGaslessTxBytes, nil
}
