package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Wallet holds (Technical reference 7.8; D-78). A held wallet's claims fail
// in every distribution of every type until it is released. No distribution
// changes: a date with a leaf for a held wallet stays FINALIZED, since it
// closes only when every leaf is paid. The actions are unscoped. Neither
// message is fee-exempt.

// HoldWallets puts each wallet on hold, recording the reason, the signer,
// the block and its time. It checks, in order and before any write: the
// message's fields (ValidateBasic), 1 to limits.max_wallets_per_hold_msg
// wallets (ErrTooManyWallets), the reason against limits.max_reason_bytes,
// that the signer holds wallet.hold, and then that no wallet is on hold
// already or listed twice (ErrWalletOnHold). Then it writes every hold and
// emits one wallet_held per wallet, in message order.
func (ms msgServer) HoldWallets(ctx context.Context, msg *types.MsgHoldWallets) (*types.MsgHoldWalletsResponse, error) {
	k := ms.k
	wallets, err := k.walletsMsg(ctx, msg.Signer, types.ActionWalletHold, msg.Wallets, msg.Reason)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]int, len(wallets))
	for i, w := range wallets {
		if j, dup := seen[string(w)]; dup {
			return nil, types.ErrWalletOnHold.Wrapf("wallets %d and %d are both %s: it is held once", j, i, msg.Wallets[i])
		}
		seen[string(w)] = i
		held, err := k.WalletHolds.Has(ctx, w)
		if err != nil {
			return nil, err
		}
		if held {
			return nil, types.ErrWalletOnHold.Wrapf("wallet %d, %s, is on hold already", i, msg.Wallets[i])
		}
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for i, w := range wallets {
		h := types.WalletHold{
			Wallet: msg.Wallets[i], Reason: msg.Reason, HeldBy: msg.Signer,
			Height: sdkCtx.BlockHeight(), Time: sdkCtx.BlockTime().UTC(),
		}
		if err := k.WalletHolds.Set(ctx, w, h); err != nil {
			return nil, err
		}
	}
	emitWalletEvents(sdkCtx, types.EventTypeWalletHeld, msg.Wallets, msg.Signer, msg.Reason)
	return &types.MsgHoldWalletsResponse{}, nil
}

// ReleaseWallets releases each wallet's hold, deleting it: the wallet's
// claims pay again. It makes HoldWallets' checks, with wallet.release, and
// then that every wallet is on hold and none is listed twice
// (ErrWalletHoldNotFound). Then it deletes every hold and emits one
// wallet_released per wallet, in message order, with the release's reason.
func (ms msgServer) ReleaseWallets(ctx context.Context, msg *types.MsgReleaseWallets) (*types.MsgReleaseWalletsResponse, error) {
	k := ms.k
	wallets, err := k.walletsMsg(ctx, msg.Signer, types.ActionWalletRelease, msg.Wallets, msg.Reason)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]int, len(wallets))
	for i, w := range wallets {
		if j, dup := seen[string(w)]; dup {
			return nil, types.ErrWalletHoldNotFound.Wrapf("wallets %d and %d are both %s: it is released once", j, i, msg.Wallets[i])
		}
		seen[string(w)] = i
		held, err := k.WalletHolds.Has(ctx, w)
		if err != nil {
			return nil, err
		}
		if !held {
			return nil, types.ErrWalletHoldNotFound.Wrapf("wallet %d, %s, is not on hold", i, msg.Wallets[i])
		}
	}
	for _, w := range wallets {
		if err := k.WalletHolds.Remove(ctx, w); err != nil {
			return nil, err
		}
	}
	emitWalletEvents(sdk.UnwrapSDKContext(ctx), types.EventTypeWalletReleased, msg.Wallets, msg.Signer, msg.Reason)
	return &types.MsgReleaseWalletsResponse{}, nil
}

// walletsMsg makes the checks the hold and release share, which read
// nothing but the signer's grant: the message's fields (ValidateBasic's
// checks, parsing each wallet once), the wallet count against the
// configured limit, the reason's length, and the action. It returns the
// wallets' bytes, in message order.
func (k Keeper) walletsMsg(ctx context.Context, signer, action string, wallets []string, reason string) ([]sdk.AccAddress, error) {
	out, err := types.ParseWalletsMsg(signer, wallets, reason)
	if err != nil {
		return nil, err
	}
	if err := types.CheckWalletCount(len(wallets), k.config.Limits.MaxWalletsPerHoldMsg); err != nil {
		return nil, err
	}
	if err := types.ValidateReason(reason, k.config.Limits.MaxReasonBytes, false); err != nil {
		return nil, err
	}
	if err := k.RequireAction(ctx, signer, action, ""); err != nil {
		return nil, err
	}
	return out, nil
}

// emitWalletEvents emits one event of typ per wallet, in message order.
func emitWalletEvents(ctx sdk.Context, typ string, wallets []string, signer, reason string) {
	for _, w := range wallets {
		ctx.EventManager().EmitEvent(sdk.NewEvent(typ,
			sdk.NewAttribute(types.AttributeKeyWallet, w),
			sdk.NewAttribute(types.AttributeKeyReason, reason),
			sdk.NewAttribute(types.AttributeKeySigner, signer)))
	}
}

// walletHold returns a wallet's hold, if it is on hold: one read of
// WalletHolds, under the key a hold writes (the address's bytes).
func (k Keeper) walletHold(ctx context.Context, wallet sdk.AccAddress) (types.WalletHold, bool, error) {
	h, err := k.WalletHolds.Get(ctx, wallet)
	if errors.Is(err, collections.ErrNotFound) {
		return h, false, nil
	}
	if err != nil {
		return h, false, err
	}
	return h, true, nil
}
