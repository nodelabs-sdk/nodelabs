package keeper_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/codec"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// chunkOps counts the claim chunk operations among ops: reads by key, and
// the distinct keys an iteration reached.
func chunkOps(ops []storeOp) (reads, iterated int) {
	p := types.ClaimChunksPrefix.Bytes()
	keys := map[string]bool{}
	for _, o := range ops {
		if !bytes.HasPrefix(o.key, p) {
			continue
		}
		switch o.op {
		case "read":
			reads++
		case "iterKey":
			keys[string(o.key)] = true
		}
	}
	return reads, len(keys)
}

// setClaimedDate writes network's date as a later stage would: status, R
// in its summary, its claims record with the rewards claimed once it is
// finalized, and the claim chunks given, by chunk.
func setClaimedDate(t *testing.T, f *keepertest.Fixture, date string, st types.DistributionStatus, r, claimed uint64, chunks map[uint64][]byte) {
	t.Helper()
	d := distributionOf(t, f, "network", date)
	d.Status = st
	d.Summary = &types.DistributionSummary{RewardCount: r}
	setDistribution(t, f, d)
	if types.IsFinalized(d) {
		require.NoError(t, f.Keeper.DistributionClaims.Set(f.Ctx, collections.Join("network", d.Day),
			types.DistributionClaims{DistributionType: "network", Day: d.Day, ClaimedRewardCount: claimed, ClaimedRewardTotal: math.NewInt(int64(claimed))}))
	}

	for c, b := range chunks {
		require.NoError(t, f.Keeper.ClaimChunks.Set(f.Ctx, collections.Join3("network", d.Day, c),
			types.ClaimChunk{DistributionType: "network", Day: d.Day, Chunk: c, Bits: b}))
	}
}

// chunkWith is a chunk's 32 bytes with the given positions set.
func chunkWith(positions ...int) []byte {
	b := make([]byte, types.ChunkBytes)
	for _, p := range positions {
		b[p/8] |= 1 << (p % 8)
	}
	return b
}

// ClaimedRewards, status by status, with the stored chunks given: the
// length is ceil(R / 8), the bits past R are 0, claimed_reward_count is the
// number of 1 bits (claimedRewards checks all three every time), and only a
// FINALIZED date's chunks are read, with one range.
func TestClaimedRewardsByStatus(t *testing.T) {
	f := distroDays(t)
	full := bytes.Repeat([]byte{0xff}, types.ChunkBytes)
	cases := []struct {
		name    string
		date    string
		status  types.DistributionStatus
		r       uint64
		claimed uint64
		chunks  map[uint64][]byte
		want    []byte
		iterate int
	}{
		{"voting, before approval: no bits", "2026-11-14", types.StatusVoting, 0, 0, nil, []byte{}, 0},
		{"waiting after a reset: no bits", "2026-11-15", types.StatusWaiting, 0, 0, nil, []byte{}, 0},
		{"stale before approval: no bits", "2026-11-16", types.StatusStale, 0, 0, nil, []byte{}, 0},
		{"approved: R bits, all 0", "2026-11-17", types.StatusApproved, 10, 0, nil, []byte{0, 0}, 0},
		{"stale after approval: R bits, all 0", "2026-11-18", types.StatusStale, 10, 0, nil, []byte{0, 0}, 0},
		{"finalized, no claims", "2026-11-19", types.StatusFinalized, 10, 0, nil, []byte{0, 0}, 0},
		{"finalized, the refresh guide's example", "2026-11-20", types.StatusFinalized, 10, 4,
			map[uint64][]byte{0: chunkWith(0, 1, 3, 9)}, []byte{0x0b, 0x02}, 1},
		{"finalized, a stored bit past R is masked", "2026-11-21", types.StatusFinalized, 10, 2,
			map[uint64][]byte{0: chunkWith(8, 9, 10, 15, 200)}, []byte{0x00, 0x03}, 1},
	}
	for _, c := range cases {
		setClaimedDate(t, f, c.date, c.status, c.r, c.claimed, c.chunks)
		var res *types.QueryClaimedRewardsResponse
		ops := tracedOps(t, f, func() { res = claimedRewards(t, f, "network", c.date) })
		require.Equal(t, c.status, res.Status, c.name)
		require.Equal(t, c.r, res.RewardCount, c.name)
		require.Equal(t, c.claimed, res.ClaimedRewardCount, c.name)
		require.Equal(t, c.want, append([]byte{}, res.Bits...), c.name)
		reads, iterated := chunkOps(ops)
		require.Zero(t, reads, "%s: no chunk read by key", c.name)
		require.Equal(t, c.iterate, iterated, c.name)
	}

	// The refresh guide's answer, over JSON: 10 rewards, 0, 1, 3 and 9
	// paid, gives CwI=.
	res := claimedRewards(t, f, "network", "2026-11-20")
	bz, err := codec.ProtoMarshalJSON(res, nil)
	require.NoError(t, err)
	var j map[string]any
	require.NoError(t, json.Unmarshal(bz, &j))
	require.Equal(t, "CwI=", j["bits"])
	require.Equal(t, "10", j["reward_count"])
	require.Equal(t, "4", j["claimed_reward_count"])
	require.Equal(t, []uint64{0, 1, 3, 9}, types.ClaimedIndexes(res.Bits, res.RewardCount))

	// Over 512 rewards, not a multiple of 8 (R = 700, 88 bytes, the last
	// with 4 bits): chunk 1 is not stored, chunk 2 after it is. A chunk past
	// R and the next date's chunk are not read.
	f2 := distroDays(t)
	setClaimedDate(t, f2, "2026-11-19", types.StatusFinalized, 700, 3,
		map[uint64][]byte{0: chunkWith(5), 2: chunkWith(88, 187), 3: chunkWith(0)})
	setClaimedDate(t, f2, "2026-11-20", types.StatusFinalized, 10, 1, map[uint64][]byte{0: chunkWith(0)})
	var big *types.QueryClaimedRewardsResponse
	ops := tracedOps(t, f2, func() { big = claimedRewards(t, f2, "network", "2026-11-19") })
	reads, iterated := chunkOps(ops)
	require.Zero(t, reads)
	require.Equal(t, 2, iterated, "one range: chunks 0 and 2 only")
	require.Len(t, big.Bits, 88)
	require.Equal(t, []uint64{5, 600, 699}, types.ClaimedIndexes(big.Bits, 700))
	require.Equal(t, byte(0x08), big.Bits[87], "reward 699 is bit 3 of byte 87; bits 4 to 7 past R are 0")
	require.Equal(t, make([]byte, 32), big.Bits[32:64], "the chunk not stored reads 0")

	// An exact multiple of 256 (R = 512): 64 bytes, nothing masked.
	setClaimedDate(t, f2, "2026-11-21", types.StatusFinalized, 512, 256+2, map[uint64][]byte{0: full, 1: chunkWith(0, 255)})
	r512 := claimedRewards(t, f2, "network", "2026-11-21")
	require.Len(t, r512.Bits, 64)
	require.Equal(t, full, r512.Bits[:32])
	require.Equal(t, byte(0x01), r512.Bits[32])
	require.Equal(t, byte(0x80), r512.Bits[63])
}

// A CLOSED date: before its chunks are pruned, every reward's bit is 1 and
// the bits past R are 0, read from its chunks; once their pruning has
// started, even partly, bits are null and no chunk is read. A CLOSED date
// with no rewards (closed when it was finalized) has no bits.
func TestClaimedRewardsClosed(t *testing.T) {
	f := distroDays(t)
	want := append(bytes.Repeat([]byte{0xff}, 75), 0x01) // 601 rewards
	full := bytes.Repeat([]byte{0xff}, types.ChunkBytes)
	var below []int
	for p := 0; p < 601-512; p++ {
		below = append(below, p)
	}
	last := chunkWith(below...)
	setClaimedDate(t, f, "2026-11-17", types.StatusClosed, 601, 601, map[uint64][]byte{0: full, 1: full, 2: last})
	// Nov 18's chunk pruning started and deleted chunk 0; 1 and 2 are left.
	setClaimedDate(t, f, "2026-11-18", types.StatusClosed, 601, 601, map[uint64][]byte{1: full, 2: last})
	require.NoError(t, f.Keeper.DistributionPruning.Set(f.Ctx, collections.Join("network", day(t, "2026-11-18")),
		types.DistributionPruning{DistributionType: "network", Day: day(t, "2026-11-18"), ClaimChunks: &types.PruningProgress{StartedHeight: 9}}))
	setClaimedDate(t, f, "2026-11-19", types.StatusClosed, 0, 0, nil)
	var res *types.QueryClaimedRewardsResponse
	ops := tracedOps(t, f, func() { res = claimedRewards(t, f, "network", "2026-11-17") })
	require.Equal(t, types.StatusClosed, res.Status)
	require.Equal(t, want, res.Bits)
	require.Equal(t, uint64(601), res.ClaimedRewardCount)
	reads, iterated := chunkOps(ops)
	require.Zero(t, reads, "no chunk read by key")
	require.Equal(t, 3, iterated, "its three chunks, once each")
	ops = tracedOps(t, f, func() { res = claimedRewards(t, f, "network", "2026-11-18") })
	require.Equal(t, types.StatusClosed, res.Status)
	require.Nil(t, res.Bits, "pruning started: null, not what is left")
	require.Equal(t, uint64(601), res.ClaimedRewardCount)
	reads, iterated = chunkOps(ops)
	require.Zero(t, reads+iterated, "no chunk read once pruning started")

	zero := claimedRewards(t, f, "network", "2026-11-19")
	require.Equal(t, types.StatusClosed, zero.Status)
	require.Zero(t, zero.RewardCount)
	require.Empty(t, zero.Bits)
}

// The positions are the claim path's: rewards claimed through MsgClaim on a
// date of 601 rewards (chunk 1 never stored, chunk 2 after it) read back by
// index from bits, reward i at bit i % 8 of byte i / 8, and nothing else
// is set. The chunks are read with one range, never by key.
func TestClaimedRewardsMatchesClaims(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(601, r, "network.node.lite", 1))
	paid := []int{0, 7, 8, 255, 520, 599, 600}
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, paid...))
	require.NoError(t, err)
	_, ok := chunkOf(t, lc, "network", "2026-11-14", 1)
	require.False(t, ok, "chunk 1 is not stored")
	var res *types.QueryClaimedRewardsResponse
	ops := tracedOps(t, lc.Fixture, func() { res = claimedRewards(t, lc.Fixture, "network", "2026-11-14") })
	reads, iterated := chunkOps(ops)
	require.Zero(t, reads)
	require.Equal(t, 2, iterated)
	require.Equal(t, types.StatusFinalized, res.Status)
	require.Equal(t, uint64(601), res.RewardCount)
	require.Len(t, res.Bits, 76)
	set := map[uint64]bool{}
	for _, i := range paid {
		set[uint64(i)] = true
	}
	for i := uint64(0); i < 601; i++ {
		require.Equal(t, set[i], res.Bits[i/8]>>(i%8)&1 == 1, "reward %d", i)
		c, ok := chunkOf(t, lc, "network", "2026-11-14", i/types.ChunkLeaves)
		require.Equal(t, set[i], ok && types.ChunkBitSet(c.Bits, i), "reward %d in its chunk", i)
	}
	require.Equal(t, []uint64{0, 7, 8, 255, 520, 599, 600}, types.ClaimedIndexes(res.Bits, res.RewardCount))
	require.Equal(t, base64.StdEncoding.EncodeToString(res.Bits), base64.StdEncoding.EncodeToString(claimedRewards(t, lc.Fixture, "network", "2026-11-14").Bits))
}

// An unknown type and a date with no distribution fail as Distribution
// does: ErrDistributionNotFound, NotFound. A malformed date is not a 404.
func TestClaimedRewardsNotFound(t *testing.T) {
	f := distroDays(t)
	q := queryServer(f)
	for _, req := range []*types.QueryClaimedRewardsRequest{
		{DistributionType: "nosuch", Date: "2026-11-14"},
		{DistributionType: "network", Date: "2026-11-30"},
	} {
		_, err := q.ClaimedRewards(f.Ctx, req)
		requireRegistered(t, err, types.ErrDistributionNotFound)
		require.Equal(t, codes.NotFound, status.Code(err))
	}
	_, err := q.ClaimedRewards(f.Ctx, &types.QueryClaimedRewardsRequest{DistributionType: "network", Date: "2026-11-31"})
	requireRegistered(t, err, types.ErrInvalidDate)
	require.NotEqual(t, codes.NotFound, status.Code(err))
}

// ClaimedIndexes lists the 1 bits below the reward count, in order.
func TestClaimedIndexes(t *testing.T) {
	require.Empty(t, types.ClaimedIndexes(nil, 0))
	require.Equal(t, []uint64{0, 1, 3, 9}, types.ClaimedIndexes([]byte{0x0b, 0x02}, 10))
	require.Equal(t, []uint64{0, 1, 3}, types.ClaimedIndexes([]byte{0x0b, 0xfe}, 9), "nothing at or past the count")
	require.Equal(t, []uint64{7, 8, 15}, types.ClaimedIndexes([]byte{0x80, 0x81}, 16))
}
