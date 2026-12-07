package keeper

import (
	"context"
	"encoding/hex"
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

// RegisterAlgorithmVersion records a version (D-82, D-83): greater than every
// registered version, activating after the last date that has ended and after the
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
	// A date that has ended may already have its distribution, created
	// under the version then active.
	last := lastEndedDay(ctx)
	if int64(v.ActivationDay) <= last {
		return nil, types.ErrInvalidActivationDay.Wrapf("activation_day %s is not after the last date that has ended, %s",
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
