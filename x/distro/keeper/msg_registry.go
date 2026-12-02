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

// The registry messages (DV2.F2-F5). Every one is signed by the module
// authority, and every check its ValidateBasic makes is made again here
// (DV2.R243).

func (ms msgServer) requireAuthority(signer string) error {
	if signer != ms.k.authority {
		return types.ErrUnauthorized.Wrapf("expected authority %s, got %s", ms.k.authority, signer)
	}
	return nil
}

// RegisterDistributionType creates a type, enabled, and its type state
// record (DV2.R20). Rejected while the module is not configured, for a start
// day already recorded or not covered by an algorithm version (Q-4), and for
// limit rules that are invalid alone or with the other types' (DV2.R41,
// DV2.R42).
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
	if err := ms.k.checkRewardTypeOwnership(ctx, t.Id, t.LimitRules); err != nil {
		return nil, err
	}
	all, err := values(ctx, ms.k.DistributionTypes)
	if err != nil {
		return nil, err
	}
	if len(all) >= types.MaxDistributionTypes {
		return nil, types.ErrInvalidDistributionType.Wrapf("%d distribution types are registered, the most allowed", len(all))
	}
	if err := types.CheckCrossTypeLimits(append(all, t)); err != nil {
		return nil, err
	}

	t.RegisteredAt = sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	if err := ms.k.DistributionTypes.Set(ctx, t.Id, t); err != nil {
		return nil, err
	}
	if err := ms.k.TypeStates.Set(ctx, t.Id, types.TypeState{DistributionType: t.Id}); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionTypeRegistered,
		sdk.NewAttribute(types.AttributeKeyID, t.Id)))
	return &types.MsgRegisterDistributionTypeResponse{}, nil
}

// UpdateDistributionType replaces a type's description (DV2.R23). Whether the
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
// created, and its existing ones continue (DV2.R24). Disabling an already
// disabled type is rejected, so the message always changes something.
//
// It is one-way. A type that skipped days and then resumed would have holes
// in its dates, and a distribution is approved only after the previous day's
// is, so the first one after a hole could never be approved; a type disabled
// before its start day ended would never get its first. There is no message
// that enables a type.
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

// AddLimitRule appends a rule to a type (DV2.R40). Its from_day must be
// after the last recorded day, so no existing distribution's allocation can
// change (DV2.R35 AC2), and after the type's latest rule.
func (ms msgServer) AddLimitRule(ctx context.Context, msg *types.MsgAddLimitRule) (*types.MsgAddLimitRuleResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	rule, err := msg.Rule.ToLimitRule()
	if err != nil {
		return nil, err
	}
	t, err := ms.k.DistributionTypes.Get(ctx, msg.DistributionType)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrUnknownDistributionType.Wrapf("distribution type %q", msg.DistributionType)
	}
	if err != nil {
		return nil, err
	}
	last, err := ms.k.lastSnapshotDay(ctx)
	if err != nil {
		return nil, err
	}
	if int64(rule.FromDay) <= last {
		return nil, types.ErrInvalidLimitRule.Wrapf("from_day %s is not after the last recorded day %s",
			types.DateFromDay(rule.FromDay), types.DateFromDay(uint32(max(last, 0))))
	}
	if latest := t.LimitRules[len(t.LimitRules)-1].FromDay; rule.FromDay <= latest {
		return nil, types.ErrInvalidLimitRule.Wrapf("from_day %s is not after the type's latest rule, from %s",
			types.DateFromDay(rule.FromDay), types.DateFromDay(latest))
	}
	t.LimitRules = append(t.LimitRules, rule)
	if err := types.ValidateDistributionType(t); err != nil {
		return nil, err
	}
	if err := ms.k.checkRewardTypeOwnership(ctx, t.Id, []types.LimitRule{rule}); err != nil {
		return nil, err
	}
	all, err := values(ctx, ms.k.DistributionTypes)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Id == t.Id {
			all[i] = t
		}
	}
	if err := types.CheckCrossTypeLimits(all); err != nil {
		return nil, err
	}
	if err := ms.k.DistributionTypes.Set(ctx, t.Id, t); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeLimitRuleAdded,
		sdk.NewAttribute(types.AttributeKeyDistributionType, t.Id),
		sdk.NewAttribute(types.AttributeKeyFromDay, types.DateFromDay(rule.FromDay))))
	return &types.MsgAddLimitRuleResponse{}, nil
}

// checkRewardTypeOwnership rejects a limit naming a reward type registered
// for another distribution type (DV2.R41). One not registered yet may be
// named: reward types are registered after their type.
func (k Keeper) checkRewardTypeOwnership(ctx context.Context, distributionType string, rules []types.LimitRule) error {
	var storeErr error
	err := types.ValidateRewardTypeOwnership(distributionType, rules, func(id string) (string, bool) {
		rt, err := k.RewardTypes.Get(ctx, id)
		if err != nil {
			if !errors.Is(err, collections.ErrNotFound) {
				storeErr = err
			}
			return "", false
		}
		return rt.DistributionType, true
	})
	if storeErr != nil {
		return storeErr
	}
	return err
}

// RegisterRewardType creates a reward type, enabled, for one registered
// distribution type (DV2.R26). A limit of another distribution type that
// already names the id would then cap a reward type it does not own, so that
// is refused too.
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
	all, err := values(ctx, ms.k.DistributionTypes)
	if err != nil {
		return nil, err
	}
	for _, t := range all {
		if t.Id == rt.DistributionType {
			continue
		}
		err := types.ValidateRewardTypeOwnership(t.Id, t.LimitRules, func(id string) (string, bool) {
			return rt.DistributionType, id == rt.Id
		})
		if err != nil {
			return nil, types.ErrInvalidRewardType.Wrapf("reward type %q is named in distribution type %q's limits", rt.Id, t.Id)
		}
	}
	rt.RegisteredAt = sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	if err := ms.k.RewardTypes.Set(ctx, rt.Id, rt); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeRewardTypeRegistered,
		sdk.NewAttribute(types.AttributeKeyID, rt.Id)))
	return &types.MsgRegisterRewardTypeResponse{}, nil
}

// UpdateRewardType replaces a reward type's description, claim rule and
// enabled flag, keeping its metadata fields (DV2.R29).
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

// RegisterAlgorithmVersion records a version (DV2.R31): greater than every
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
