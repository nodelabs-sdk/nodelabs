package keeper

import (
	"context"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

// InitGenesis stores the genesis settings after validating them, including
// that every disabled message is a fee-exempt message of this binary.
func (k Keeper) InitGenesis(ctx context.Context, gs *types.GenesisState) error {
	if err := gs.Validate(); err != nil {
		return err
	}
	return k.SetParams(ctx, gs.Params)
}

// ExportGenesis returns the stored settings as a genesis state.
func (k Keeper) ExportGenesis(ctx context.Context) (*types.GenesisState, error) {
	p, err := k.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	return &types.GenesisState{Params: p}, nil
}
