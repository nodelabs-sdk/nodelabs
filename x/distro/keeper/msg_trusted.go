package keeper

import (
	"context"
	"strings"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// AddTrustedMembers adds members to the trusted voter group (D-154). Signer
// holds trusted.operators.add, or is the module authority (requireTrustedSigner); the
// authority's direct route is this module's own decision, which the design
// leaves open (Q-56).
// Fails, adding none, if any is already a member. Not fee-exempt.
func (ms msgServer) AddTrustedMembers(ctx context.Context, msg *types.MsgAddTrustedMembers) (resp *types.MsgAddTrustedMembersResponse, rerr error) {
	defer trackMsg(ctx, "AddTrustedMembers", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	if err := ms.requireTrustedSigner(ctx, msg.Signer, types.ActionTrustedAdd); err != nil {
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
	emitTrustedMembersChanged(ctx, msg.Signer, msg.Members, nil)
	return &types.MsgAddTrustedMembersResponse{}, nil
}

// RemoveTrustedMembers removes members from the trusted voter group.
// Signer is the module authority or holds trusted.operators.remove
// (requireTrustedSigner). Fails, removing none, if any is not a member. Not
// fee-exempt.
func (ms msgServer) RemoveTrustedMembers(ctx context.Context, msg *types.MsgRemoveTrustedMembers) (resp *types.MsgRemoveTrustedMembersResponse, rerr error) {
	defer trackMsg(ctx, "RemoveTrustedMembers", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	if err := ms.requireTrustedSigner(ctx, msg.Signer, types.ActionTrustedRemove); err != nil {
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
	emitTrustedMembersChanged(ctx, msg.Signer, nil, msg.Members)
	return &types.MsgRemoveTrustedMembersResponse{}, nil
}

// requireTrustedSigner passes the module authority (governance), or a
// signer holding action (trusted.operators.add or trusted.operators.remove, unscoped), and
// fails anyone else with ErrUnauthorized. Grants are read at the time of the
// message, so a revoked grant stops working at once. The owner has no
// bypass: it must grant itself the action like any other account.
func (ms msgServer) requireTrustedSigner(ctx context.Context, signer, action string) error {
	if signer == ms.k.authority {
		return nil
	}
	ok, err := ms.k.HasAction(ctx, signer, action, "")
	if err != nil {
		return err
	}
	if !ok {
		return types.ErrUnauthorized.Wrapf("%s is not the module authority and does not hold %q", signer, action)
	}
	return nil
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
