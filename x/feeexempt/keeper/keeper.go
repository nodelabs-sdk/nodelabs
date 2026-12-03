package keeper

import (
	"context"
	"fmt"
	"sort"

	"cosmossdk.io/collections"
	corestore "cosmossdk.io/core/store"
	"cosmossdk.io/log"

	"github.com/cosmos/cosmos-sdk/codec"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

// Keeper stores the fee-exemption settings.
type Keeper struct {
	cdc          codec.BinaryCodec
	logger       log.Logger
	storeService corestore.KVStoreService

	Schema collections.Schema
	Params collections.Item[types.Params]

	authority string
	// messages is the binary's fee-exempt message list, sorted by type URL.
	messages []types.Message
}

// NewKeeper builds the keeper. authority signs MsgUpdateParams; empty means
// the governance module account. messages is the fee-exempt message list the
// app's gate serves (feeexemptante.MergeMessages builds it from the same
// registrations): the keeper rejects a disabled_messages entry that is not
// on it, and the Messages query reports it.
//
// It panics if a message is invalid or listed twice. Both are programming
// errors in the app's wiring, caught at start-up.
func NewKeeper(
	cdc codec.BinaryCodec,
	storeService corestore.KVStoreService,
	logger log.Logger,
	authority string,
	messages []types.Message,
) Keeper {
	if authority == "" {
		authority = authtypes.NewModuleAddress(govtypes.ModuleName).String()
	}

	sorted := append([]types.Message(nil), messages...)
	sort.Slice(sorted, func(a, b int) bool { return sorted[a].TypeURL < sorted[b].TypeURL })
	for i, m := range sorted {
		if err := m.Validate(); err != nil {
			panic(err)
		}
		if i > 0 && sorted[i-1].TypeURL == m.TypeURL {
			panic(fmt.Sprintf("fee-exempt message %s is listed twice", m.TypeURL))
		}
	}

	sb := collections.NewSchemaBuilder(storeService)
	k := Keeper{
		cdc:          cdc,
		logger:       logger.With(log.ModuleKey, "x/"+types.ModuleName),
		storeService: storeService,
		Params:       collections.NewItem(sb, types.ParamsPrefix, "params", codec.CollValue[types.Params](cdc)),
		authority:    authority,
		messages:     sorted,
	}
	schema, err := sb.Build()
	if err != nil {
		panic(err)
	}
	k.Schema = schema
	return k
}

// Logger returns the module's logger.
func (k Keeper) Logger() log.Logger { return k.logger }

// GetAuthority returns the address that signs MsgUpdateParams.
func (k Keeper) GetAuthority() string { return k.authority }

// Messages returns the binary's fee-exempt messages, sorted by type URL. The
// caller owns the returned slice.
func (k Keeper) Messages() []types.Message {
	return append([]types.Message(nil), k.messages...)
}

// GetParams returns the settings. Missing settings are an error: they are
// always written at genesis or by the upgrade that adds the module.
func (k Keeper) GetParams(ctx context.Context) (types.Params, error) {
	return k.Params.Get(ctx)
}

// FeeExemptSettings returns the settings. It makes the keeper the settings
// source of the fee-exemption gate.
func (k Keeper) FeeExemptSettings(ctx context.Context) (types.Params, error) {
	return k.GetParams(ctx)
}

// SetParams validates the settings, including that every disabled message is
// a fee-exempt message of this binary, and stores them.
func (k Keeper) SetParams(ctx context.Context, p types.Params) error {
	if err := p.ValidateFor(k.messages); err != nil {
		return types.ErrInvalidParams.Wrap(err.Error())
	}
	return k.Params.Set(ctx, p)
}

// ImportCaps sets max_gas, max_msgs and max_tx_bytes, keeps every other
// setting, and validates the result. It rejects a zero value, so a caller
// that read the old caps too late (and got zeros) fails instead of storing
// them.
//
// It is the last step of the upgrade that moves the caps out of x/network:
// read them with the network keeper's LegacyFeeExemptCaps, run the module
// migrations (which add this module with default settings), then call this.
func (k Keeper) ImportCaps(ctx context.Context, maxGas, maxMsgs, maxTxBytes uint64) error {
	if maxGas == 0 || maxMsgs == 0 || maxTxBytes == 0 {
		return types.ErrInvalidParams.Wrapf("imported caps must be positive, got max_gas %d, max_msgs %d, max_tx_bytes %d", maxGas, maxMsgs, maxTxBytes)
	}
	p, err := k.GetParams(ctx)
	if err != nil {
		return fmt.Errorf("read fee-exemption settings: %w", err)
	}
	p.MaxGas = maxGas
	p.MaxMsgs = maxMsgs
	p.MaxTxBytes = maxTxBytes
	return k.SetParams(ctx, p)
}
