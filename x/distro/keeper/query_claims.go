package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// ClaimStatus returns whether each of 1 to MaxClaimStatusIndexes leaves of
// a distribution is claimed (Technical reference 9). A date not finalized
// has no leaf claimed. On a FINALIZED or CLOSED date each index must be
// below R (InvalidArgument). Every leaf of a CLOSED date is claimed, so its
// chunks, which the block step prunes while performance.prune_claim_chunks
// is on, are not read. Each chunk named is
// read once.
func (q Querier) ClaimStatus(ctx context.Context, req *types.QueryClaimStatusRequest) (*types.QueryClaimStatusResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	if len(req.Indexes) == 0 || len(req.Indexes) > types.MaxClaimStatusIndexes {
		return nil, status.Errorf(codes.InvalidArgument, "ask about 1 to %d indexes, got %d", types.MaxClaimStatusIndexes, len(req.Indexes))
	}
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	resp := &types.QueryClaimStatusResponse{
		Status: d.Status, RewardCount: d.Summary.RewardCount, LeavesClaimed: d.LeavesClaimed,
		Claims: make([]types.LeafClaimStatus, len(req.Indexes)),
	}
	finalized := d.Status == types.StatusFinalized || d.Status == types.StatusClosed
	chunks := map[uint64][]byte{}
	for i, idx := range req.Indexes {
		resp.Claims[i].Index = idx
		if !finalized {
			continue
		}
		if idx >= d.Summary.RewardCount {
			return nil, status.Errorf(codes.InvalidArgument, "index %d: the distribution has %d reward leaves", idx, d.Summary.RewardCount)
		}
		if d.Status == types.StatusClosed {
			resp.Claims[i].Claimed = true
			continue
		}
		chunk, _, _ := types.ChunkOf(idx)
		bits, ok := chunks[chunk]
		if !ok {
			c, err := q.Keeper.ClaimChunks.Get(ctx, collections.Join3(d.DistributionType, day, chunk))
			if err != nil && !errors.Is(err, collections.ErrNotFound) {
				return nil, err
			}
			bits = c.Bits
			chunks[chunk] = bits
		}
		resp.Claims[i].Claimed = types.ChunkBitSet(bits, idx)
	}
	return resp, nil
}

// WalletHold returns a wallet's hold (Technical reference 9), or
// ErrWalletHoldNotFound saying the wallet is not on hold. The wallet must be
// one a hold could name (ParseWallet, ErrInvalidAddress otherwise).
func (q Querier) WalletHold(ctx context.Context, req *types.QueryWalletHoldRequest) (*types.QueryWalletHoldResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	w, err := types.ParseWallet("wallet", req.Wallet)
	if err != nil {
		return nil, err
	}
	h, held, err := q.Keeper.walletHold(ctx, w)
	if err != nil {
		return nil, err
	}
	if !held {
		return nil, types.ErrWalletHoldNotFound.Wrapf("wallet %s is not on hold", req.Wallet)
	}
	return &types.QueryWalletHoldResponse{Hold: h}, nil
}

// WalletHolds returns the wallets on hold, in key order (the wallet's
// bytes), paginated. Released holds are not kept: the wallet_held and
// wallet_released events are the history.
func (q Querier) WalletHolds(ctx context.Context, req *types.QueryWalletHoldsRequest) (*types.QueryWalletHoldsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	holds, page, err := query.CollectionPaginate(ctx, q.Keeper.WalletHolds, req.Pagination,
		func(_ sdk.AccAddress, h types.WalletHold) (types.WalletHold, error) { return h, nil })
	if err != nil {
		return nil, err
	}
	return &types.QueryWalletHoldsResponse{Holds: holds, Pagination: page}, nil
}
