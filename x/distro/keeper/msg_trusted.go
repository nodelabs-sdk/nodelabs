package keeper

import (
	"context"
	"strings"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// AddTrustedMembers adds members to the trusted voter group (D-25). Signer
// must be the module authority. Fails, adding none, if any is already a
// member.
func (ms msgServer) AddTrustedMembers(ctx context.Context, msg *types.MsgAddTrustedMembers) (*types.MsgAddTrustedMembersResponse, error) {
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	for _, m := range msg.Members {
		has, err := ms.k.TrustedMembers.Has(ctx, m)
		if err != nil {
			return nil, err
		}
		if has {
			return nil, types.ErrAlreadyTrusted.Wrapf("%s", m)
		}
	}
	for _, m := range msg.Members {
		if err := ms.k.TrustedMembers.Set(ctx, m); err != nil {
			return nil, err
		}
	}
	emitTrustedMembersChanged(ctx, msg.Authority, msg.Members, nil)
	return &types.MsgAddTrustedMembersResponse{}, nil
}

// RemoveTrustedMembers removes members from the trusted voter group.
// Signer must be the module authority. Fails, removing none, if any is not a
// member.
func (ms msgServer) RemoveTrustedMembers(ctx context.Context, msg *types.MsgRemoveTrustedMembers) (*types.MsgRemoveTrustedMembersResponse, error) {
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	if err := ms.requireAuthority(msg.Authority); err != nil {
		return nil, err
	}
	for _, m := range msg.Members {
		has, err := ms.k.TrustedMembers.Has(ctx, m)
		if err != nil {
			return nil, err
		}
		if !has {
			return nil, types.ErrNotTrusted.Wrapf("%s", m)
		}
	}
	for _, m := range msg.Members {
		if err := ms.k.TrustedMembers.Remove(ctx, m); err != nil {
			return nil, err
		}
	}
	emitTrustedMembersChanged(ctx, msg.Authority, nil, msg.Members)
	return &types.MsgRemoveTrustedMembersResponse{}, nil
}

func emitTrustedMembersChanged(ctx context.Context, signer string, added, removed []string) {
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeTrustedMembersChanged,
		sdk.NewAttribute(types.AttributeKeyAdded, strings.Join(added, ",")),
		sdk.NewAttribute(types.AttributeKeyRemoved, strings.Join(removed, ",")),
		sdk.NewAttribute(types.AttributeKeySigner, signer)))
}

// trustedMembers returns the trusted voter group's members, in address
// order.
func (k Keeper) trustedMembers(ctx context.Context) ([]string, error) {
	var out []string
	err := k.TrustedMembers.Walk(ctx, nil, func(m string) (bool, error) {
		out = append(out, m)
		return false, nil
	})
	return out, err
}
