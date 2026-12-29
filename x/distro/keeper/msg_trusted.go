package keeper

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// AddTrustedOperators adds members to the trusted voter group (D-154). Signer
// holds trusted.operators.add, or is the module authority (requireTrustedSigner); the
// authority's direct route is this module's own decision, which the design
// leaves open (Q-56).
// Fails, adding none, if any is already a member. Not fee-exempt.
func (ms msgServer) AddTrustedOperators(ctx context.Context, msg *types.MsgAddTrustedOperators) (resp *types.MsgAddTrustedOperatorsResponse, rerr error) {
	defer trackMsg(ctx, "AddTrustedOperators", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	if err := ms.requireTrustedSigner(ctx, msg.Signer, types.ActionTrustedAdd); err != nil {
		return nil, err
	}
	for _, m := range msg.Operators {
		has, err := ms.k.TrustedOperators.Has(ctx, m)
		if err != nil {
			return nil, err
		}
		if has {
			return nil, types.ErrAlreadyTrusted.Wrapf("%s", m)
		}
	}
	for _, m := range msg.Operators {
		if err := ms.k.TrustedOperators.Set(ctx, m); err != nil {
			return nil, err
		}
	}
	emitTrustedOperatorEvents(ctx, types.EventTypeTrustedOperatorAdded, msg.Signer, msg.Operators)
	return &types.MsgAddTrustedOperatorsResponse{}, nil
}

// RemoveTrustedOperators removes members from the trusted voter group.
// Signer is the module authority or holds trusted.operators.remove
// (requireTrustedSigner). Fails, removing none, if any is not a member. Not
// fee-exempt.
func (ms msgServer) RemoveTrustedOperators(ctx context.Context, msg *types.MsgRemoveTrustedOperators) (resp *types.MsgRemoveTrustedOperatorsResponse, rerr error) {
	defer trackMsg(ctx, "RemoveTrustedOperators", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	if err := ms.requireTrustedSigner(ctx, msg.Signer, types.ActionTrustedRemove); err != nil {
		return nil, err
	}
	for _, m := range msg.Operators {
		has, err := ms.k.TrustedOperators.Has(ctx, m)
		if err != nil {
			return nil, err
		}
		if !has {
			return nil, types.ErrNotTrusted.Wrapf("%s", m)
		}
	}
	for _, m := range msg.Operators {
		if err := ms.k.TrustedOperators.Remove(ctx, m); err != nil {
			return nil, err
		}
	}
	emitTrustedOperatorEvents(ctx, types.EventTypeTrustedOperatorRemoved, msg.Signer, msg.Operators)
	return &types.MsgRemoveTrustedOperatorsResponse{}, nil
}

// requireTrustedSigner passes the module authority (governance), or a
// signer holding action (trusted.operators.add or trusted.operators.remove), and
// fails anyone else with ErrUnauthorized. Grants are read at the time of the
// message, so a revoked grant stops working at once. The owner has no
// bypass: it must grant itself the action like any other account.
func (ms msgServer) requireTrustedSigner(ctx context.Context, signer, action string) error {
	if signer == ms.k.authority {
		return nil
	}
	ok, err := ms.k.HasAction(ctx, signer, action)
	if err != nil {
		return err
	}
	if !ok {
		return types.ErrUnauthorized.Wrapf("%s is not the module authority and does not hold %q", signer, action)
	}
	return nil
}

// emitTrustedOperatorEvents emits one event of eventType for each operator,
// in the message's order. It is called only after every operator has been
// checked and written, so a message that fails emits none.
func emitTrustedOperatorEvents(ctx context.Context, eventType, signer string, operators []string) {
	em := sdk.UnwrapSDKContext(ctx).EventManager()
	for _, op := range operators {
		em.EmitEvent(sdk.NewEvent(eventType,
			sdk.NewAttribute(types.AttributeKeyOperator, op),
			sdk.NewAttribute(types.AttributeKeySigner, signer)))
	}
}

// trustedOperators returns the trusted voter group's members, in address
// order.
func (k Keeper) trustedOperators(ctx context.Context) ([]string, error) {
	var out []string
	err := k.TrustedOperators.Walk(ctx, nil, func(m string) (bool, error) {
		out = append(out, m)
		return false, nil
	})
	return out, err
}
