package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// ClaimedRewards returns which of a distribution's rewards are claimed, one
// bit per reward for the whole date (Technical reference 9; the Query reference's
// ClaimedRewards section), with its status, reward count and claimed reward count. bits has
// ceil(R / 8) bytes, R being the reward count of its approved summary:
// reward i is bit i % 8, counting from the lowest, of byte i / 8.
//
//   - Before approval, and after a reset, R is 0 and bits is null.
//   - APPROVED, and STALE after approval, keep their summary: R bits, all 0.
//     Nothing is claimed before a date is finalized, so no chunk is read.
//   - FINALIZED and CLOSED: the date's stored claim chunks joined in chunk
//     order, 32 zero bytes for a chunk that is not stored. A chunk's bits use
//     the same positions (leaf i is bit i % 256 % 8 of byte i % 256 / 8 of
//     chunk i / 256), so joining them needs no re-packing. The chunks are
//     read with one range over the date's chunk keys, below chunk
//     ceil(R / 256). claimed_reward_count is from its claims record, and a
//     finalized distribution with none fails with ErrRecordMismatch
//     (claimedOf).
//   - Once pruning of its claim chunks has started, by its DistributionPruning
//     record, finished or not: bits is null, and no chunk is read. It is
//     CLOSED, so every reward is claimed. Whether pruning is on now does not
//     matter (D-222).
//
// The bits past R in the last byte are 0: the claim path sets only bits
// below R, and genesis refuses a chunk with one at or past R, but they are
// cleared here all the same.
//
// It is not paginated: the answer is ceil(R / 8) bytes, and a finalized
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
	d, day, err := q.queryDistribution(ctx, req.DistributionType, req.Date)
	if err != nil {
		return nil, err
	}
	count, _, err := q.claimedOf(ctx, d)
	if err != nil {
		return nil, err
	}
	resp := &types.QueryClaimedRewardsResponse{Status: d.Status, ClaimedRewardCount: count}
	// A date not yet approved has no summary and no rewards to show.
	if d.Summary == nil {
		return resp, nil
	}
	r := d.Summary.RewardCount
	resp.RewardCount = r
	if types.IsFinalized(d) {
		pruned, err := q.Keeper.pruningStarted(ctx, collections.Join(d.DistributionType, day), func(p types.DistributionPruning) *types.PruningProgress { return p.ClaimChunks })
		if err != nil {
			return nil, err
		}
		if pruned {
			return resp, nil
		}
	}
	n := r / 8
	if r%8 != 0 {
		n++
	}
	bits := make([]byte, n)
	if types.IsFinalized(d) {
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
	resp.Bits = bits
	return resp, nil
}

// pruningStarted reports whether pruning of one kind of a distribution's
// records has started, finished or not, by its DistributionPruning record
// (kind picks the kind's progress). A record stored under another key is
// read as it stands: genesis validation and the audit report it.
func (k Keeper) pruningStarted(ctx context.Context, key collections.Pair[string, uint32], kind func(types.DistributionPruning) *types.PruningProgress) (bool, error) {
	p, err := k.DistributionPruning.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	}
	return kind(p) != nil, nil
}
