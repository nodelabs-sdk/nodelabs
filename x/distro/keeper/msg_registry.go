package keeper

import (
	"context"
	"encoding/hex"
	"errors"
	"strconv"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The registry messages. Every one is signed by the module authority, and
// every check its ValidateBasic makes is made again here, so a message run
// without ValidateBasic (from a governance proposal) is held to the same
// rules.

func (ms msgServer) requireAuthority(signer string) error {
	if signer != ms.k.authority {
		return types.ErrUnauthorized.Wrapf("expected authority %s, got %s", ms.k.authority, signer)
	}
	return nil
}

// RegisterDistributionType creates a type, enabled, and its type state
// record, with last_finalized_day the day before its start day (D-3,
// D-125). Rejected while the module is not configured, for a start day
// already recorded or not covered by an algorithm version, when the
// network's limit rules do not cover the type's start date or give invalid
// figures for it, and when its reward-type limits name a reward type
// registered for another distribution type.
func (ms msgServer) RegisterDistributionType(ctx context.Context, msg *types.MsgRegisterDistributionType) (*types.MsgRegisterDistributionTypeResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	t, err := msg.DistributionType()
	if err != nil {
		return nil, err
	}
	if err := types.ValidateDistributionType(t); err != nil {
		return nil, err
	}
	params, err := ms.k.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	if err := params.RequireConfigured(); err != nil {
		return nil, err
	}
	exists, err := ms.k.DistributionTypes.Has(ctx, t.Id)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, types.ErrDistributionTypeExists.Wrapf("distribution type %q", t.Id)
	}
	last, err := ms.k.lastSnapshotDay(ctx)
	if err != nil {
		return nil, err
	}
	if int64(t.StartDay) <= last {
		return nil, types.ErrInvalidDistributionType.Wrapf("start_day %s is not after the last recorded day %s",
			types.DateFromDay(t.StartDay), types.DateFromDay(uint32(max(last, 0))))
	}
	if _, found, err := ms.k.activeAlgorithmVersion(ctx, t.StartDay); err != nil {
		return nil, err
	} else if !found {
		return nil, types.ErrAlgorithmVersionNotFound.Wrapf("no algorithm version covers start_day %s", types.DateFromDay(t.StartDay))
	}
	_, limitAmounts, err := ms.k.allocationFor(ctx, t.Id, t.StartDay)
	if err != nil {
		return nil, err
	}
	if err := ms.k.checkRewardTypeOwnership(ctx, t.Id, limitAmounts); err != nil {
		return nil, err
	}
	all, err := values(ctx, ms.k.DistributionTypes)
	if err != nil {
		return nil, err
	}
	if len(all) >= types.MaxDistributionTypes {
		return nil, types.ErrInvalidDistributionType.Wrapf("%d distribution types are registered, the most allowed", len(all))
	}

	t.RegisteredAt = sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	if err := ms.k.DistributionTypes.Set(ctx, t.Id, t); err != nil {
		return nil, err
	}
	if err := ms.k.TypeStates.Set(ctx, t.Id, types.TypeState{DistributionType: t.Id, LastFinalizedDay: t.StartDay - 1}); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionTypeRegistered,
		sdk.NewAttribute(types.AttributeKeyID, t.Id)))
	return &types.MsgRegisterDistributionTypeResponse{}, nil
}

// UpdateDistributionType replaces a type's description. Whether the
// type is enabled is not part of this message: see DisableDistributionType.
func (ms msgServer) UpdateDistributionType(ctx context.Context, msg *types.MsgUpdateDistributionType) (*types.MsgUpdateDistributionTypeResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	t, err := ms.k.getDistributionType(ctx, msg.Id)
	if err != nil {
		return nil, err
	}
	t.Description = msg.Description
	if err := ms.k.DistributionTypes.Set(ctx, t.Id, t); err != nil {
		return nil, err
	}
	emitTypeUpdated(ctx, t)
	return &types.MsgUpdateDistributionTypeResponse{}, nil
}

// DisableDistributionType retires a type: no new distributions of it are
// created, and its existing ones continue. Disabling an already
// disabled type is rejected, so the message always changes something.
//
// It is one-way: there is no message that enables a type. A type that
// skipped days and then resumed would have holes in its dates, which the
// walk and the approval spacing do not expect.
func (ms msgServer) DisableDistributionType(ctx context.Context, msg *types.MsgDisableDistributionType) (*types.MsgDisableDistributionTypeResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	t, err := ms.k.getDistributionType(ctx, msg.Id)
	if err != nil {
		return nil, err
	}
	if !t.Enabled {
		return nil, types.ErrInvalidDistributionType.Wrapf("distribution type %q is already disabled", t.Id)
	}
	t.Enabled = false
	if err := ms.k.DistributionTypes.Set(ctx, t.Id, t); err != nil {
		return nil, err
	}
	emitTypeUpdated(ctx, t)
	return &types.MsgDisableDistributionTypeResponse{}, nil
}

// getDistributionType returns a registered type, or ErrUnknownDistributionType.
func (k Keeper) getDistributionType(ctx context.Context, id string) (types.DistributionType, error) {
	t, err := k.DistributionTypes.Get(ctx, id)
	if errors.Is(err, collections.ErrNotFound) {
		return t, types.ErrUnknownDistributionType.Wrapf("distribution type %q", id)
	}
	return t, err
}

func emitTypeUpdated(ctx context.Context, t types.DistributionType) {
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionTypeUpdated,
		sdk.NewAttribute(types.AttributeKeyID, t.Id),
		sdk.NewAttribute(types.AttributeKeyEnabled, strconv.FormatBool(t.Enabled))))
}

// checkRewardTypeOwnership rejects a reward-type limit naming a reward type
// registered for another distribution type. One not registered yet may be
// named: reward types are registered after their type. Only registration
// checks this; a reward type registered later may belong to any type, so
// genesis import does not (see InitGenesis).
func (k Keeper) checkRewardTypeOwnership(ctx context.Context, distributionType string, limitAmounts []types.RewardTypeLimitAmount) error {
	for _, l := range limitAmounts {
		for _, id := range l.RewardTypes {
			rt, err := k.RewardTypes.Get(ctx, id)
			switch {
			case errors.Is(err, collections.ErrNotFound):
				continue
			case err != nil:
				return err
			}
			if rt.DistributionType != distributionType {
				return types.ErrInvalidLimitRule.Wrapf("reward-type limit %q names reward type %q of distribution type %q",
					l.Id, id, rt.DistributionType)
			}
		}
	}
	return nil
}

// RegisterRewardType creates a reward type, enabled, for one registered
// distribution type (D-4), which may have at most
// MaxRewardTypesPerDistributionType reward types.
func (ms msgServer) RegisterRewardType(ctx context.Context, msg *types.MsgRegisterRewardType) (*types.MsgRegisterRewardTypeResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	rt := msg.RewardType()
	if err := types.ValidateRewardType(rt); err != nil {
		return nil, err
	}
	exists, err := ms.k.RewardTypes.Has(ctx, rt.Id)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, types.ErrRewardTypeExists.Wrapf("reward type %q", rt.Id)
	}
	hasType, err := ms.k.DistributionTypes.Has(ctx, rt.DistributionType)
	if err != nil {
		return nil, err
	}
	if !hasType {
		return nil, types.ErrUnknownDistributionType.Wrapf("reward type %q names %q", rt.Id, rt.DistributionType)
	}
	n, err := ms.k.countRewardTypes(ctx, rt.DistributionType)
	if err != nil {
		return nil, err
	}
	if n >= types.MaxRewardTypesPerDistributionType {
		return nil, types.ErrInvalidRewardType.Wrapf("distribution type %q has %d reward types, the most allowed", rt.DistributionType, n)
	}
	rt.RegisteredAt = sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	if err := ms.k.setRewardType(ctx, rt); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeRewardTypeRegistered,
		sdk.NewAttribute(types.AttributeKeyID, rt.Id)))
	return &types.MsgRegisterRewardTypeResponse{}, nil
}

// UpdateRewardType replaces a reward type's description, claim rule and
// enabled flag, keeping its metadata fields.
func (ms msgServer) UpdateRewardType(ctx context.Context, msg *types.MsgUpdateRewardType) (*types.MsgUpdateRewardTypeResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	rt, err := ms.k.RewardTypes.Get(ctx, msg.Id)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrRewardTypeNotFound.Wrapf("reward type %q", msg.Id)
	}
	if err != nil {
		return nil, err
	}
	rt.Description, rt.ClaimRule, rt.Enabled = msg.Description, msg.ClaimRule, msg.Enabled
	if err := types.ValidateRewardType(rt); err != nil {
		return nil, err
	}
	if err := ms.k.RewardTypes.Set(ctx, rt.Id, rt); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeRewardTypeUpdated,
		sdk.NewAttribute(types.AttributeKeyID, rt.Id)))
	return &types.MsgUpdateRewardTypeResponse{}, nil
}

// RegisterAlgorithmVersion records a version (D-82, D-83): greater than every
// registered version, activating after the last recorded day and after the
// previous version, with a precision of 0-18 that base_decimals can hold.
func (ms msgServer) RegisterAlgorithmVersion(ctx context.Context, msg *types.MsgRegisterAlgorithmVersion) (*types.MsgRegisterAlgorithmVersionResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	v, err := msg.AlgorithmVersion()
	if err != nil {
		return nil, err
	}
	if err := types.ValidateAlgorithmVersion(v); err != nil {
		return nil, err
	}
	es, err := ms.k.GetEmissionSettings(ctx)
	if err != nil {
		return nil, err
	}
	if err := types.ValidatePrecisionFits(v, es); err != nil {
		return nil, err
	}
	var latest *types.AlgorithmVersion
	err = ms.k.AlgorithmVersions.Walk(ctx, new(collections.Range[uint32]).Descending(), func(_ uint32, av types.AlgorithmVersion) (bool, error) {
		latest = &av
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	if latest != nil && v.Version <= latest.Version {
		return nil, types.ErrAlgorithmVersionExists.Wrapf("version %d is not greater than %d", v.Version, latest.Version)
	}
	last, err := ms.k.lastSnapshotDay(ctx)
	if err != nil {
		return nil, err
	}
	if int64(v.ActivationDay) <= last {
		return nil, types.ErrInvalidActivationDay.Wrapf("activation_day %s is not after the last recorded day %s",
			types.DateFromDay(v.ActivationDay), types.DateFromDay(uint32(max(last, 0))))
	}
	if latest != nil && v.ActivationDay <= latest.ActivationDay {
		return nil, types.ErrInvalidActivationDay.Wrapf("activation_day %s is not after version %d's, %s",
			types.DateFromDay(v.ActivationDay), latest.Version, types.DateFromDay(latest.ActivationDay))
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	v.RegisteredHeight, v.RegisteredTime = sdkCtx.BlockHeight(), sdkCtx.BlockTime().UTC()
	if err := ms.k.AlgorithmVersions.Set(ctx, v.Version, v); err != nil {
		return nil, err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeAlgorithmVersionRegistered,
		sdk.NewAttribute(types.AttributeKeyVersion, strconv.FormatUint(uint64(v.Version), 10)),
		sdk.NewAttribute(types.AttributeKeyActivationDay, types.DateFromDay(v.ActivationDay)),
		sdk.NewAttribute(types.AttributeKeyPrecision, strconv.FormatUint(uint64(v.Precision), 10)),
		sdk.NewAttribute(types.AttributeKeyReleaseHash, hex.EncodeToString(v.ReleaseHash))))
	return &types.MsgRegisterAlgorithmVersionResponse{}, nil
}

// setRewardType writes a new reward type and its index entry.
func (k Keeper) setRewardType(ctx context.Context, rt types.RewardType) error {
	if err := k.RewardTypes.Set(ctx, rt.Id, rt); err != nil {
		return err
	}
	return k.RewardTypesByDistributionType.Set(ctx, collections.Join(rt.DistributionType, rt.Id))
}

// countRewardTypes returns the number of reward types registered for a
// distribution type.
func (k Keeper) countRewardTypes(ctx context.Context, distributionType string) (int, error) {
	n := 0
	err := k.RewardTypesByDistributionType.Walk(ctx, collections.NewPrefixedPairRange[string, string](distributionType),
		func(collections.Pair[string, string]) (bool, error) {
			n++
			return false, nil
		})
	return n, err
}
