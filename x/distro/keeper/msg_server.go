package keeper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	errorsmod "cosmossdk.io/errors"

	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

type msgServer struct{ k Keeper }

var _ types.MsgServer = msgServer{}

// NewMsgServerImpl returns the Msg server.
func NewMsgServerImpl(k Keeper) types.MsgServer { return &msgServer{k: k} }

// UpdateParams replaces every setting except the owner, after validation
// (DV2.R10). Every check is repeated here, whatever ValidateBasic did.
//
// The owner is left as stored, whatever the message carries. A params message
// is a full replacement drafted ahead of time: if it also wrote the owner, a
// settings change drafted before an ownership transfer would undo the
// transfer when it executed, and one that left the field out would clear the
// owner. SetOwner is how the authority changes the owner.
//
// Once a distribution type exists, challenge_bond and reward_denom can be
// changed but not unset.
func (ms msgServer) UpdateParams(ctx context.Context, msg *types.MsgUpdateParams) (*types.MsgUpdateParamsResponse, error) {
	if msg.Authority != ms.k.authority {
		return nil, types.ErrUnauthorized.Wrapf("expected authority %s, got %s", ms.k.authority, msg.Authority)
	}
	old, err := ms.k.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	updated := msg.Params
	updated.Owner = old.Owner
	if err := updated.Validate(); err != nil {
		return nil, err
	}
	hasTypes, err := ms.k.HasDistributionTypes(ctx)
	if err != nil {
		return nil, err
	}
	if hasTypes {
		if err := updated.RequireConfigured(); err != nil {
			return nil, err
		}
	}
	changes, err := ParamChanges(old, updated)
	if err != nil {
		return nil, err
	}
	if err := ms.k.Params.Set(ctx, updated); err != nil {
		return nil, err
	}
	attrs := []sdk.Attribute{sdk.NewAttribute(types.AttributeKeySigner, msg.Authority)}
	for _, c := range changes {
		attrs = append(attrs,
			sdk.NewAttribute(types.AttributeKeySetting, c.Name),
			sdk.NewAttribute(types.AttributeKeyOldValue, c.Old),
			sdk.NewAttribute(types.AttributeKeyNewValue, c.New))
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeParamsUpdated, attrs...))
	return &types.MsgUpdateParamsResponse{}, nil
}

// SetOwner sets or clears the owner. Signer must be the module authority. It
// is how an owner is first set outside genesis and how governance takes the
// module over (DV2.R8): no cooperation from the current owner is needed.
// Grants are unchanged.
func (ms msgServer) SetOwner(ctx context.Context, msg *types.MsgSetOwner) (*types.MsgSetOwnerResponse, error) {
	if msg.Authority != ms.k.authority {
		return nil, types.ErrUnauthorized.Wrapf("expected authority %s, got %s", ms.k.authority, msg.Authority)
	}
	if msg.Owner != "" {
		if err := types.ValidateAddress("owner", msg.Owner); err != nil {
			return nil, err
		}
	}
	if err := ms.k.setOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}
	return &types.MsgSetOwnerResponse{}, nil
}

// TransferOwnership replaces only the owner (DV2.R5).
func (ms msgServer) TransferOwnership(ctx context.Context, msg *types.MsgTransferOwnership) (*types.MsgTransferOwnershipResponse, error) {
	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}
	if err := types.ValidateAddress("new owner", msg.NewOwner); err != nil {
		return nil, err
	}
	if err := ms.k.setOwner(ctx, msg.NewOwner); err != nil {
		return nil, err
	}
	return &types.MsgTransferOwnershipResponse{}, nil
}

// GrantAccess merges (action, scope) pairs (DV2.R3). Rejected while no owner
// is set (DV2.R2).
func (ms msgServer) GrantAccess(ctx context.Context, msg *types.MsgGrantAccess) (*types.MsgGrantAccessResponse, error) {
	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}
	if err := types.ValidateAddress("grantee", msg.Grantee); err != nil {
		return nil, err
	}
	if err := accesstypes.ValidateGrantEntries(msg.Grants); err != nil {
		return nil, sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	if err := ms.k.Grants.GrantTo(ctx, msg.Grantee, msg.Grants); err != nil {
		return nil, accessError(err)
	}
	return &types.MsgGrantAccessResponse{}, nil
}

// RevokeAccess removes pairs, ignoring pairs not held (DV2.R4).
func (ms msgServer) RevokeAccess(ctx context.Context, msg *types.MsgRevokeAccess) (*types.MsgRevokeAccessResponse, error) {
	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}
	if err := types.ValidateAddress("grantee", msg.Grantee); err != nil {
		return nil, err
	}
	if err := accesstypes.ValidateRevokePairs(msg.Actions); err != nil {
		return nil, sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	if err := ms.k.Grants.RevokeFrom(ctx, msg.Grantee, msg.Actions); err != nil {
		return nil, accessError(err)
	}
	return &types.MsgRevokeAccessResponse{}, nil
}

// accessError restores the registered error behind a failure from the access
// library. The library wraps its ErrInvalidAction and ErrInvalidScope with
// fmt.Errorf to say which entry failed, and an ABCI result takes its
// codespace and code from the outermost registered error only, so without
// this a bad action or scope would reach clients as an unregistered error
// with code 1. Anything else, a store failure for example, passes through.
func accessError(err error) error {
	for _, registered := range []*errorsmod.Error{accesstypes.ErrInvalidAction, accesstypes.ErrInvalidScope} {
		if errors.Is(err, registered) {
			return registered.Wrap(strings.TrimSuffix(err.Error(), ": "+registered.Error()))
		}
	}
	return err
}

// UpdateEmissionSettings replaces supply_cap and emitted_before (DV2.R44).
func (ms msgServer) UpdateEmissionSettings(ctx context.Context, msg *types.MsgUpdateEmissionSettings) (*types.MsgUpdateEmissionSettingsResponse, error) {
	if msg.Authority != ms.k.authority {
		return nil, types.ErrUnauthorized.Wrapf("expected authority %s, got %s", ms.k.authority, msg.Authority)
	}
	es, err := ms.k.GetEmissionSettings(ctx)
	if err != nil {
		return nil, err
	}
	totals, err := ms.k.GetModuleTotals(ctx)
	if err != nil {
		return nil, err
	}
	es.SupplyCap, es.EmittedBefore = msg.SupplyCap, msg.EmittedBefore
	if err := es.ValidateAgainst(totals.MintedTotal); err != nil {
		return nil, err
	}
	if err := ms.k.EmissionSettings.Set(ctx, es); err != nil {
		return nil, err
	}
	capStr := ""
	if es.SupplyCap != nil {
		capStr = es.SupplyCap.String()
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeEmissionSettingsUpdated,
		sdk.NewAttribute(types.AttributeKeySigner, msg.Authority),
		sdk.NewAttribute(types.AttributeKeySupplyCap, capStr),
		sdk.NewAttribute(types.AttributeKeyEmittedBefore, es.EmittedBefore.String())))
	return &types.MsgUpdateEmissionSettingsResponse{}, nil
}

// ParamChange is one changed setting with its old and new JSON values.
type ParamChange struct{ Name, Old, New string }

// ParamChanges lists every top-level setting whose value differs, by proto
// JSON field name, in name order (EventParamsUpdated, DV2.R10 AC3).
func ParamChanges(old, updated types.Params) ([]ParamChange, error) {
	a, err := paramsJSON(&old)
	if err != nil {
		return nil, err
	}
	b, err := paramsJSON(&updated)
	if err != nil {
		return nil, err
	}
	names := map[string]struct{}{}
	for n := range a {
		names[n] = struct{}{}
	}
	for n := range b {
		names[n] = struct{}{}
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	var out []ParamChange
	for _, n := range sorted {
		if !bytes.Equal(a[n], b[n]) {
			out = append(out, ParamChange{Name: n, Old: string(a[n]), New: string(b[n])})
		}
	}
	return out, nil
}

func paramsJSON(p *types.Params) (map[string]json.RawMessage, error) {
	bz, err := codec.ProtoMarshalJSON(p, nil)
	if err != nil {
		return nil, err
	}
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(bz, &m); err != nil {
		return nil, err
	}
	for k, v := range m {
		var buf bytes.Buffer
		if err := json.Compact(&buf, v); err != nil {
			return nil, err
		}
		m[k] = buf.Bytes()
	}
	return m, nil
}
