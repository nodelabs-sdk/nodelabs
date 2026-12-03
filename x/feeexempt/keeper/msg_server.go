package keeper

import (
	"context"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

type msgServer struct {
	k Keeper
}

var _ types.MsgServer = msgServer{}

// NewMsgServerImpl returns the module's Msg service.
func NewMsgServerImpl(k Keeper) types.MsgServer {
	return msgServer{k: k}
}

// UpdateParams replaces the settings. The signer must be the module
// authority (x/gov by default). There is no owner and no access grant: this
// is the module's one protected message.
func (ms msgServer) UpdateParams(ctx context.Context, msg *types.MsgUpdateParams) (*types.MsgUpdateParamsResponse, error) {
	if msg.Authority != ms.k.authority {
		return nil, types.ErrInvalidSigner.Wrapf("expected %s, got %s", ms.k.authority, msg.Authority)
	}
	if err := ms.k.SetParams(ctx, msg.Params); err != nil {
		return nil, err
	}
	return &types.MsgUpdateParamsResponse{}, nil
}
