package keeper

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// requireAuthority fails for any signer but the module authority. Every
// check a message's ValidateBasic makes is made again in its handler, so a
// message run without ValidateBasic (from a governance proposal) is held to
// the same rules.
func (ms msgServer) requireAuthority(signer string) error {
	if signer != ms.k.authority {
		return types.ErrUnauthorized.Wrapf("expected authority %s, got %s", ms.k.authority, signer)
	}
	return nil
}

// Algorithm versions (D-82, D-83, D-147). A version applies to the dates
// from its effective date until the next version's. It is in effect once a
// date it applies to has ended: its effective date is before the date of
// the block. Until then it can be updated or removed; from then on it is
// fixed (ErrAlgorithmVersionInEffect), because a distribution for one of
// its dates may already exist.

// requireNotInEffect fails when day, a version's effective date, is before
// the date of the block.
func requireNotInEffect(ctx context.Context, what string, day uint32) error {
	if last := lastEndedDay(ctx); int64(day) <= last {
		return types.ErrAlgorithmVersionInEffect.Wrapf("%s effective_day %s is not after the last date that has ended, %s",
			what, types.DateFromDay(day), types.DateFromDay(uint32(max(last, 0))))
	}
	return nil
}

// checkNewVersionValues checks a version's values as registering and
// updating it would leave them: valid on their own, a precision
// base_decimals can hold, and an effective date not yet in effect.
func (k Keeper) checkNewVersionValues(ctx context.Context, v types.AlgorithmVersion) error {
	if err := types.ValidateAlgorithmVersion(v); err != nil {
		return err
	}
	es, err := k.GetEmissionSettings(ctx)
	if err != nil {
		return err
	}
	if err := types.ValidatePrecisionFits(v, es); err != nil {
		return err
	}
	if last := lastEndedDay(ctx); int64(v.EffectiveDay) <= last {
		return types.ErrInvalidEffectiveDay.Wrapf("effective_day %s is not after the last date that has ended, %s",
			types.DateFromDay(v.EffectiveDay), types.DateFromDay(uint32(max(last, 0))))
	}
	return nil
}

// algorithmVersions returns every version, in version order.
func (k Keeper) algorithmVersions(ctx context.Context) ([]types.AlgorithmVersion, error) {
	var vs []types.AlgorithmVersion
	err := k.AlgorithmVersions.Walk(ctx, nil, func(_ uint32, v types.AlgorithmVersion) (bool, error) {
		vs = append(vs, v)
		return false, nil
	})
	return vs, err
}

// checkVersionList checks the versions an update or removal would leave:
// numbers and effective dates increasing together, and the first in effect
// by every coded type's first date, so every distribution has an active
// version.
func (k Keeper) checkVersionList(vs []types.AlgorithmVersion) error {
	if err := types.ValidateAlgorithmVersions(vs); err != nil {
		return err
	}
	return types.CheckVersionsCoverTypes(vs, k.defs.List())
}

func versionAttributes(v types.AlgorithmVersion) []sdk.Attribute {
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyVersion, strconv.FormatUint(uint64(v.Version), 10)),
		sdk.NewAttribute(types.AttributeKeyEffectiveDay, types.DateFromDay(v.EffectiveDay)),
		sdk.NewAttribute(types.AttributeKeyPrecision, strconv.FormatUint(uint64(v.Precision), 10)),
		sdk.NewAttribute(types.AttributeKeyFormatVersion, strconv.FormatUint(uint64(v.FormatVersion), 10)),
	}
}

// RegisterAlgorithmVersion records a version: greater than every registered
// version (ErrAlgorithmVersionExists), with an effective date on or after
// the date of the block and after the previous version's
// (ErrInvalidEffectiveDay), a precision of 0-18 that base_decimals can hold
// (ErrInvalidPrecision) and a tree format version of at least 1
// (ErrInvalidRequest). The running code need not support that format yet
// (D-151): votes and claims under it fail with ErrUnsupportedFormatVersion
// until an upgrade adds it.
func (ms msgServer) RegisterAlgorithmVersion(ctx context.Context, msg *types.MsgRegisterAlgorithmVersion) (*types.MsgRegisterAlgorithmVersionResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	v, err := msg.AlgorithmVersion()
	if err != nil {
		return nil, err
	}
	if err := ms.k.checkNewVersionValues(ctx, v); err != nil {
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
	if latest != nil && v.EffectiveDay <= latest.EffectiveDay {
		return nil, types.ErrInvalidEffectiveDay.Wrapf("effective_day %s is not after version %d's, %s",
			types.DateFromDay(v.EffectiveDay), latest.Version, types.DateFromDay(latest.EffectiveDay))
	}
	if err := ms.k.AlgorithmVersions.Set(ctx, v.Version, v); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeAlgorithmVersionRegistered,
		append(versionAttributes(v), sdk.NewAttribute(types.AttributeKeySigner, msg.Authority))...))
	return &types.MsgRegisterAlgorithmVersionResponse{}, nil
}

// UpdateAlgorithmVersion replaces a version's effective date, precision and
// tree format version. The version must exist (ErrAlgorithmVersionNotFound)
// and not be in effect (ErrAlgorithmVersionInEffect). The new values are
// held to registration's rules, and the new effective date must also be
// after the previous version's and before the next one's
// (ErrInvalidEffectiveDay). The first version must still be in effect by
// every coded type's first date.
func (ms msgServer) UpdateAlgorithmVersion(ctx context.Context, msg *types.MsgUpdateAlgorithmVersion) (*types.MsgUpdateAlgorithmVersionResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	v, err := msg.AlgorithmVersion()
	if err != nil {
		return nil, err
	}
	old, err := ms.k.AlgorithmVersions.Get(ctx, v.Version)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrAlgorithmVersionNotFound.Wrapf("version %d", v.Version)
	}
	if err != nil {
		return nil, err
	}
	if err := requireNotInEffect(ctx, fmt.Sprintf("version %d", old.Version), old.EffectiveDay); err != nil {
		return nil, err
	}
	if err := ms.k.checkNewVersionValues(ctx, v); err != nil {
		return nil, err
	}
	vs, err := ms.k.algorithmVersions(ctx)
	if err != nil {
		return nil, err
	}
	for i := range vs {
		if vs[i].Version == v.Version {
			vs[i] = v
		}
	}
	if err := ms.k.checkVersionList(vs); err != nil {
		return nil, err
	}
	if err := ms.k.AlgorithmVersions.Set(ctx, v.Version, v); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeAlgorithmVersionUpdated,
		append(versionAttributes(v),
			sdk.NewAttribute(types.AttributeKeyPreviousEffectiveDay, types.DateFromDay(old.EffectiveDay)),
			sdk.NewAttribute(types.AttributeKeyPreviousPrecision, strconv.FormatUint(uint64(old.Precision), 10)),
			sdk.NewAttribute(types.AttributeKeyPreviousFormatVersion, strconv.FormatUint(uint64(old.FormatVersion), 10)),
			sdk.NewAttribute(types.AttributeKeySigner, msg.Authority))...))
	return &types.MsgUpdateAlgorithmVersionResponse{}, nil
}

// RemoveAlgorithmVersion removes the latest version
// (ErrAlgorithmVersionNotFound, ErrNotLatestAlgorithmVersion) if it is not
// in effect (ErrAlgorithmVersionInEffect); the version before it carries on.
// The first version must still be in effect by every coded type's first
// date, so the only version cannot be removed while types are defined.
func (ms msgServer) RemoveAlgorithmVersion(ctx context.Context, msg *types.MsgRemoveAlgorithmVersion) (*types.MsgRemoveAlgorithmVersionResponse, error) {
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	vs, err := ms.k.algorithmVersions(ctx)
	if err != nil {
		return nil, err
	}
	i := len(vs) - 1
	for i >= 0 && vs[i].Version != msg.Version {
		i--
	}
	if i < 0 {
		return nil, types.ErrAlgorithmVersionNotFound.Wrapf("version %d", msg.Version)
	}
	if i != len(vs)-1 {
		return nil, types.ErrNotLatestAlgorithmVersion.Wrapf("version %d is not the latest, %d", msg.Version, vs[len(vs)-1].Version)
	}
	v := vs[i]
	if err := requireNotInEffect(ctx, fmt.Sprintf("version %d", v.Version), v.EffectiveDay); err != nil {
		return nil, err
	}
	if err := ms.k.checkVersionList(vs[:i]); err != nil {
		return nil, err
	}
	if err := ms.k.AlgorithmVersions.Remove(ctx, v.Version); err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeAlgorithmVersionRemoved,
		append(versionAttributes(v), sdk.NewAttribute(types.AttributeKeySigner, msg.Authority))...))
	return &types.MsgRemoveAlgorithmVersionResponse{}, nil
}
