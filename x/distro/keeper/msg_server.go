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

// UpdateParams replaces every parameter except the owner, after validation,
// and the slash destination must be one this app can send to (D-139,
// checkSlashDestination). The voter groups are not parameters: they are in
// the network's code (Config.Voting, D-178). Every check is repeated
// here, whatever ValidateBasic did.
//
// The owner is left as stored, whatever the message carries. A params message
// is a full replacement drafted ahead of time: if it also wrote the owner, a
// settings change drafted before an ownership transfer would undo the
// transfer when it executed, and one that left the field out would clear the
// owner. SetOwner is how the authority changes the owner.
func (ms msgServer) UpdateParams(ctx context.Context, msg *types.MsgUpdateParams) (resp *types.MsgUpdateParamsResponse, rerr error) {
	defer trackMsg(ctx, "UpdateParams", &resp, &rerr)()
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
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
	if err := ms.k.checkSlashDestination(ctx, updated.Challenges.Slashing); err != nil {
		return nil, err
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
			sdk.NewAttribute(types.AttributeKeyParameter, c.Name),
			sdk.NewAttribute(types.AttributeKeyOldValue, c.Old),
			sdk.NewAttribute(types.AttributeKeyNewValue, c.New))
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeParamsUpdated, attrs...))
	return &types.MsgUpdateParamsResponse{}, nil
}

// SetOwner sets or clears the owner. Signer must be the module authority. It
// is how an owner is first set outside genesis and how governance takes the
// module over: no cooperation from the current owner is needed.
// Grants are unchanged.
func (ms msgServer) SetOwner(ctx context.Context, msg *types.MsgSetOwner) (resp *types.MsgSetOwnerResponse, rerr error) {
	defer trackMsg(ctx, "SetOwner", &resp, &rerr)()
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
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

// TransferOwnership replaces only the owner (D-39).
func (ms msgServer) TransferOwnership(ctx context.Context, msg *types.MsgTransferOwnership) (resp *types.MsgTransferOwnershipResponse, rerr error) {
	defer trackMsg(ctx, "TransferOwnership", &resp, &rerr)()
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

// GrantAccess merges actions into the grantee's grants (D-39). Rejected
// while no owner is set. Every entry must have no scopes: the module's
// actions take none, and the access package would store a scope it was
// given and never match it, so one fails with ErrInvalidScope.
func (ms msgServer) GrantAccess(ctx context.Context, msg *types.MsgGrantAccess) (resp *types.MsgGrantAccessResponse, rerr error) {
	defer trackMsg(ctx, "GrantAccess", &resp, &rerr)()
	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}
	if err := types.ValidateAddress("grantee", msg.Grantee); err != nil {
		return nil, err
	}
	if err := accesstypes.ValidateGrantEntries(msg.Grants); err != nil {
		return nil, sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	for i, e := range msg.Grants {
		if len(e.Scopes) > 0 {
			return nil, accesstypes.ErrInvalidScope.Wrapf("grant %d: action %q takes no scope, got %q", i, e.Action, e.Scopes)
		}
	}
	if err := ms.k.Grants.GrantTo(ctx, msg.Grantee, msg.Grants); err != nil {
		return nil, accessError(err)
	}
	return &types.MsgGrantAccessResponse{}, nil
}

// RevokeAccess removes actions, ignoring actions not held, or with all every
// grant the grantee holds, the network's own actions, actions no longer in
// the vocabulary and any grant an earlier build stored with a scope
// included (D-205). A pair that gives a scope fails with ErrInvalidScope.
func (ms msgServer) RevokeAccess(ctx context.Context, msg *types.MsgRevokeAccess) (resp *types.MsgRevokeAccessResponse, rerr error) {
	defer trackMsg(ctx, "RevokeAccess", &resp, &rerr)()
	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}
	if err := types.ValidateAddress("grantee", msg.Grantee); err != nil {
		return nil, err
	}
	if err := ms.removeGrants(ctx, msg.Grantee, msg.Actions, msg.All); err != nil {
		return nil, err
	}
	return &types.MsgRevokeAccessResponse{}, nil
}

// ClearAccess removes every grant in the module (D-206). Only the owner may
// send it, as only the owner may revoke: the module authority has no route
// to it but setting itself as owner first. Until the owner grants again,
// nobody can send a protected message.
func (ms msgServer) ClearAccess(ctx context.Context, msg *types.MsgClearAccess) (resp *types.MsgClearAccessResponse, rerr error) {
	defer trackMsg(ctx, "ClearAccess", &resp, &rerr)()
	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}
	if err := ms.k.Grants.Clear(ctx); err != nil {
		return nil, accessError(err)
	}
	return &types.MsgClearAccessResponse{}, nil
}

// RenounceAccess removes the signer's own grants: the listed pairs, or with
// all every grant it holds (D-207). No owner is needed, and nothing but the
// signer's own grants can be named. The grantee must be canonical: an alias
// would authenticate as the account but match none of its grants, and a
// miss is reported as success.
func (ms msgServer) RenounceAccess(ctx context.Context, msg *types.MsgRenounceAccess) (resp *types.MsgRenounceAccessResponse, rerr error) {
	defer trackMsg(ctx, "RenounceAccess", &resp, &rerr)()
	if err := types.ValidateAddress("grantee", msg.Grantee); err != nil {
		return nil, err
	}
	if err := ms.removeGrants(ctx, msg.Grantee, msg.Actions, msg.All); err != nil {
		return nil, err
	}
	return &types.MsgRenounceAccessResponse{}, nil
}

// removeGrants makes the selection check again, whatever ValidateBasic did,
// refuses a pair that gives a scope (ErrInvalidScope: no grant has one, so
// it could remove nothing and the signer would be told nothing), and removes
// the pairs named, or with all every grant, from grantee.
func (ms msgServer) removeGrants(ctx context.Context, grantee string, pairs []accesstypes.ActionScope, all bool) error {
	if err := accesstypes.ValidateRevokeSelection(pairs, all); err != nil {
		return sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	for i, p := range pairs {
		if p.Scope != "" {
			return accesstypes.ErrInvalidScope.Wrapf("action %d: %q takes no scope, got %q", i, p.Action, p.Scope)
		}
	}
	var err error
	if all {
		err = ms.k.Grants.RevokeAll(ctx, grantee)
	} else {
		err = ms.k.Grants.RevokeFrom(ctx, grantee, pairs)
	}
	if err != nil {
		return accessError(err)
	}
	return nil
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

// ParamChange is one changed parameter with its old and new JSON values.
type ParamChange struct{ Name, Old, New string }

// paramLeaves are the objects reported whole rather than field by field.
var paramLeaves = map[string]bool{"challenges.bond": true}

// ParamChanges lists every parameter whose value differs, by its full
// proto JSON path (approval.voting_period, voting.agents.max_per_operator),
// in path order, for EventParamsUpdated.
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

// paramsJSON returns each parameter's compact JSON value by its full path.
func paramsJSON(p *types.Params) (map[string]json.RawMessage, error) {
	bz, err := codec.ProtoMarshalJSON(p, nil)
	if err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	if err := flattenJSON("", bz, out); err != nil {
		return nil, err
	}
	return out, nil
}

func flattenJSON(path string, v json.RawMessage, out map[string]json.RawMessage) error {
	var obj map[string]json.RawMessage
	if path == "" || !paramLeaves[path] {
		if err := json.Unmarshal(v, &obj); err == nil {
			for k, child := range obj {
				name := k
				if path != "" {
					name = path + "." + k
				}
				if err := flattenJSON(name, child, out); err != nil {
					return err
				}
			}
			return nil
		}
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, v); err != nil {
		return err
	}
	out[path] = buf.Bytes()
	return nil
}
