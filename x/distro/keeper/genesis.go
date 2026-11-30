package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// InitGenesis imports the stage 1 state after the full Validate. Distribution
// types are written before grants, because scoped grants name them.
func (k Keeper) InitGenesis(ctx context.Context, gs *types.GenesisState) error {
	if err := gs.Validate(); err != nil {
		return err
	}
	if err := k.Params.Set(ctx, gs.Params); err != nil {
		return err
	}
	if err := k.EmissionSettings.Set(ctx, gs.EmissionSettings); err != nil {
		return err
	}
	if err := k.ModuleTotals.Set(ctx, gs.ModuleTotals); err != nil {
		return err
	}
	for _, t := range gs.DistributionTypes {
		if err := k.DistributionTypes.Set(ctx, t.Id, t); err != nil {
			return err
		}
	}
	for _, s := range gs.TypeStates {
		if err := k.TypeStates.Set(ctx, s.DistributionType, s); err != nil {
			return err
		}
	}
	for _, rt := range gs.RewardTypes {
		if err := k.RewardTypes.Set(ctx, rt.Id, rt); err != nil {
			return err
		}
	}
	for _, v := range gs.AlgorithmVersions {
		if err := k.AlgorithmVersions.Set(ctx, v.Version, v); err != nil {
			return err
		}
	}
	if err := k.Grants.Init(ctx, gs.Grants); err != nil {
		return err
	}
	if gs.LastBlock != nil {
		if err := k.LastBlock.Set(ctx, *gs.LastBlock); err != nil {
			return err
		}
	}
	if gs.LastSnapshotDay != nil {
		if err := k.LastSnapshotDay.Set(ctx, *gs.LastSnapshotDay); err != nil {
			return err
		}
	}
	if gs.NextDueTime != nil {
		if err := k.NextDueTime.Set(ctx, *gs.NextDueTime); err != nil {
			return err
		}
	}
	if err := k.GrantSeq.Set(ctx, gs.GrantSeq); err != nil {
		return err
	}
	return k.ChallengeSeq.Set(ctx, gs.ChallengeSeq)
}

// ExportGenesis exports the stage 1 state.
func (k Keeper) ExportGenesis(ctx context.Context) (*types.GenesisState, error) {
	gs := types.DefaultGenesis()
	var err error
	if gs.Params, err = k.GetParams(ctx); err != nil {
		return nil, err
	}
	if gs.EmissionSettings, err = k.GetEmissionSettings(ctx); err != nil {
		return nil, err
	}
	if gs.ModuleTotals, err = k.GetModuleTotals(ctx); err != nil {
		return nil, err
	}
	if gs.Grants, err = k.Grants.Export(ctx); err != nil {
		return nil, err
	}
	if gs.DistributionTypes, err = values(ctx, k.DistributionTypes); err != nil {
		return nil, err
	}
	if gs.TypeStates, err = values(ctx, k.TypeStates); err != nil {
		return nil, err
	}
	if gs.RewardTypes, err = values(ctx, k.RewardTypes); err != nil {
		return nil, err
	}
	if gs.AlgorithmVersions, err = values(ctx, k.AlgorithmVersions); err != nil {
		return nil, err
	}
	if lb, err := k.LastBlock.Get(ctx); err == nil {
		gs.LastBlock = &lb
	} else if !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	if d, err := k.LastSnapshotDay.Get(ctx); err == nil {
		gs.LastSnapshotDay = &d
	} else if !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	if t, err := k.NextDueTime.Get(ctx); err == nil {
		gs.NextDueTime = &t
	} else if !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	if gs.GrantSeq, err = k.GrantSeq.Peek(ctx); err != nil {
		return nil, err
	}
	if gs.ChallengeSeq, err = k.ChallengeSeq.Peek(ctx); err != nil {
		return nil, err
	}
	return gs, nil
}

func values[K comparable, V any](ctx context.Context, m collections.Map[K, V]) ([]V, error) {
	out := []V{}
	err := m.Walk(ctx, nil, func(_ K, v V) (bool, error) {
		out = append(out, v)
		return false, nil
	})
	return out, err
}
