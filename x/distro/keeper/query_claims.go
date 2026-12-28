package keeper

import (
	"context"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// ClaimedRewards returns which of a distribution's rewards are claimed, one
// bit per reward for the whole date (Technical reference 9), with its
// status, reward count and leaves claimed. bits has ceil(R / 8) bytes, R
// being the reward count of its approved summary: reward i is bit i % 8,
// counting from the lowest, of byte i / 8.
//
//   - Before approval, and after a reset, R is 0 and bits is empty.
//   - APPROVED, and STALE after approval, keep their summary: R bits, all 0.
//     Nothing is claimed before a date is finalized, so no chunk is read.
//   - FINALIZED: the date's claim chunks joined in chunk order, 32 zero bytes
//     for a chunk that is not stored. A chunk's bits use the same positions
//     (leaf i is bit i % 256 % 8 of byte i % 256 / 8 of chunk i / 256), so
//     joining them needs no re-packing. The chunks are read with one range
//     over the date's chunk keys, below chunk ceil(R / 256).
//   - CLOSED: every bit 1, whether or not its chunks were pruned, which are
//     not read.
//
// The bits past R in the last byte are 0: the claim path sets only bits
// below R, and genesis refuses a chunk with one at or past R, but they are
// cleared here all the same.
//
// It is not paginated: the answer is ceil(R / 8) bytes, and a FINALIZED
// date's read is at most ceil(R / 256) chunks of 32 bytes. R is bounded only
// by the approved summary: a vote's reward_count is at most
// 2^limits.max_proof_depth (default 32, at most 64) and at most 2^63 - 1,
// the largest tree whose proofs are checked. At the default depth that is
// up to 512 MiB in one answer.
//
// An unknown type, or a date with no distribution, is
// ErrDistributionNotFound.
func (q Querier) ClaimedRewards(ctx context.Context, req *types.QueryClaimedRewardsRequest) (*types.QueryClaimedRewardsResponse, error) {
	if req == nil {
		return nil, errEmptyRequest
	}
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Day)
	if err != nil {
		return nil, err
	}
	// A date not yet approved has no summary and no rewards to show.
	var r uint64
	if d.Summary != nil {
		r = d.Summary.RewardCount
	}
	n := r / 8
	if r%8 != 0 {
		n++
	}
	bits := make([]byte, n)
	switch d.Status {
	case types.StatusClosed:
		for i := range bits {
			bits[i] = 0xff
		}
	case types.StatusFinalized:
		chunks := n / types.ChunkBytes
		if n%types.ChunkBytes != 0 {
			chunks++
		}
		rng := new(collections.Range[collections.Triple[string, uint32, uint64]]).
			StartInclusive(collections.Join3(d.DistributionType, day, uint64(0))).
			EndExclusive(collections.Join3(d.DistributionType, day, chunks))
		err := q.Keeper.ClaimChunks.Walk(ctx, rng, func(k collections.Triple[string, uint32, uint64], c types.ClaimChunk) (bool, error) {
			// A chunk whose bits are not 32 bytes reads as all 0, as
			// types.ChunkBitSet reads it; genesis refuses one and a claim
			// on it fails with ErrRecordMismatch.
			if len(c.Bits) == types.ChunkBytes {
				copy(bits[k.K3()*types.ChunkBytes:], c.Bits)
			}
			return false, nil
		})
		if err != nil {
			return nil, err
		}
	}
	if rem := r % 8; rem != 0 {
		bits[n-1] &= byte(1)<<rem - 1
	}
	return &types.QueryClaimedRewardsResponse{
		Status:        d.Status,
		RewardCount:   r,
		LeavesClaimed: d.LeavesClaimed,
		Bits:          bits,
	}, nil
}
