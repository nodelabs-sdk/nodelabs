package types_test

import (
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// MsgVote.Validate refuses each malformed field with its own error.
func TestMsgVoteValidate(t *testing.T) {
	valid := func() *types.MsgVote {
		return votetest.Seal(votetest.New(sample.AccAddress(), "network", "2026-11-14", 1, 1, 9_400_000, "v",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), "chain", 3)
	}
	require.NoError(t, valid().Validate())

	// 2^256 - 1 is the largest amount and is accepted. math.Int holds at
	// most 256 bits, so 2^256 cannot be built or decoded, and the upper
	// bound is the type's own.
	maxAmount := math.NewIntFromBigInt(new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1)))
	m := valid()
	m.Summary.RewardTotal = maxAmount
	m.Summary.RewardTypeTotals[0].Amount = maxAmount
	require.NoError(t, m.Validate())

	// The implementation is optional; if sent, every allowed character and
	// any version numbers, missing ones reading as 0.
	m = valid()
	m.Implementation = nil
	require.NoError(t, m.Validate())
	m.Implementation = &types.Implementation{Id: "a.b_c-9"}
	require.NoError(t, m.Validate())
	m.Implementation = &types.Implementation{Id: strings.Repeat("z", 64), Major: 1}
	require.NoError(t, m.Validate())

	for name, c := range map[string]struct {
		edit func(m *types.MsgVote)
		want string
	}{
		"bad agent":             {func(m *types.MsgVote) { m.Agent = "nope" }, "invalid address"},
		"bad distribution type": {func(m *types.MsgVote) { m.DistributionType = "Network" }, `id "Network" does not match [a-z0-9_]{1,32}`},
		"bad date":              {func(m *types.MsgVote) { m.Day = "2026-11-4" }, "2026-11-4"},
		"short root":            {func(m *types.MsgVote) { m.Root = m.Root[:31] }, "root is 31 bytes, not 32"},
		"short rewards root":    {func(m *types.MsgVote) { m.RewardsRoot = m.RewardsRoot[:31] }, "rewards_root is 31 bytes, not 32"},
		"reward total nil":      {func(m *types.MsgVote) { m.Summary.RewardTotal = math.Int{} }, "reward_total must be from 0 to 2^256 - 1"},
		"reward total negative": {func(m *types.MsgVote) { m.Summary.RewardTotal = math.NewInt(-1) }, "reward_total must be from 0 to 2^256 - 1"},
		"33 totals": {func(m *types.MsgVote) {
			m.Summary.RewardTypeTotals = nil
			for i := 0; i < 33; i++ {
				m.Summary.RewardTypeTotals = append(m.Summary.RewardTypeTotals, votetest.Total(fmt.Sprintf("network.t%d", i), 1))
			}
		}, "33 reward-type totals, more than 32"},
		"bad reward type id": {func(m *types.MsgVote) { m.Summary.RewardTypeTotals[0].RewardType = "Network.Trust" },
			`reward-type total: id "Network.Trust" does not match [a-z0-9._]{1,64}`},
		"reward type twice": {func(m *types.MsgVote) { m.Summary.RewardTypeTotals[1].RewardType = "network.node.trust" },
			`reward type "network.node.trust" has two totals`},
		"total negative": {func(m *types.MsgVote) { m.Summary.RewardTypeTotals[0].Amount = math.NewInt(-1) },
			`reward type "network.node.trust" total must be from 0 to 2^256 - 1`},
		"total nil": {func(m *types.MsgVote) { m.Summary.RewardTypeTotals[0].Amount = math.Int{} },
			`reward type "network.node.trust" total must be from 0 to 2^256 - 1`},
		"negative snapshot height": {func(m *types.MsgVote) { m.Summary.SnapshotHeight = -1 }, "snapshot_height -1 is negative"},
		"short source data hash":   {func(m *types.MsgVote) { m.Summary.SourceDataHash = m.Summary.SourceDataHash[:31] }, "source_data_hash is 31 bytes, not 32"},
		"summary leaf count 0": {func(m *types.MsgVote) { m.Summary.SummaryLeafCount = 0; m.SummaryProof = nil },
			"summary_leaf_count is 0: the summary subtree holds at least the distribution summary"},
		"summary leaf count 0 with aunts": {func(m *types.MsgVote) { m.Summary.SummaryLeafCount = 0 },
			"summary_leaf_count is 0"},
		"summary leaf count 2 with the aunts of 4": {func(m *types.MsgVote) { m.Summary.SummaryLeafCount = 2 },
			"2 aunts given, a summary subtree of 2 leaves needs 1"},
		"aunt missing": {func(m *types.MsgVote) { m.SummaryProof = m.SummaryProof[1:] },
			"1 aunts given, a summary subtree of 4 leaves needs 2"},
		"short aunt": {func(m *types.MsgVote) { m.SummaryProof[1] = m.SummaryProof[1][:31] }, "aunt 1 is 31 bytes, not 32"},
		"bad implementation": {func(m *types.MsgVote) { m.Implementation.Id = "Nodelabs" },
			`implementation id "Nodelabs" is not 1 to 64 characters of a-z, 0-9, '.', '_' and '-'`},
		"implementation with an empty id": {func(m *types.MsgVote) { m.Implementation = &types.Implementation{Major: 1} },
			`implementation id "" is not 1 to 64 characters`},
		"implementation id of 65": {func(m *types.MsgVote) { m.Implementation.Id = strings.Repeat("a", 65) },
			`is not 1 to 64 characters`},
		"implementation id with a space": {func(m *types.MsgVote) { m.Implementation.Id = "node labs" },
			`implementation id "node labs" is not`},
		"implementation id with a slash": {func(m *types.MsgVote) { m.Implementation.Id = "nodelabs/distributor" },
			`is not 1 to 64 characters`},
	} {
		t.Run(name, func(t *testing.T) {
			m := valid()
			c.edit(m)
			require.ErrorContains(t, m.Validate(), c.want)
		})
	}
}

// With no reward leaves the reward total and every reward-type total are 0:
// the total is the sum of the leaves' amounts. Zero totals named with no
// leaves are accepted; any amount is refused.
func TestDistributionSummaryNoLeavesPaysNothing(t *testing.T) {
	summary := func(total int64, totals ...types.RewardTypeAmount) types.DistributionSummary {
		return types.DistributionSummary{RewardCount: 0, RewardTotal: math.NewInt(total), RewardTypeTotals: totals,
			SourceDataHash: votetest.Word("i"), RewardDenom: votetest.RewardDenom, SummaryLeafCount: 1}
	}
	require.NoError(t, types.ValidateDistributionSummary(summary(0)))
	require.NoError(t, types.ValidateDistributionSummary(summary(0, votetest.Total("network.node.trust", 0))))

	err := types.ValidateDistributionSummary(summary(1000))
	require.ErrorIs(t, err, types.ErrInvalidVote)
	require.ErrorContains(t, err, "reward_count is 0, but reward_total is 1000")
	err = types.ValidateDistributionSummary(summary(0, votetest.Total("network.node.trust", 0), votetest.Total("network.node.lite", 5)))
	require.ErrorIs(t, err, types.ErrInvalidVote)
	require.ErrorContains(t, err, `reward_count is 0, but reward type "network.node.lite" has total 5`)

	// One leaf may carry any total.
	s := summary(1000, votetest.Total("network.node.trust", 1000))
	s.RewardCount = 1
	require.NoError(t, types.ValidateDistributionSummary(s))

	// The summary subtree holds at least the distribution summary.
	s.SummaryLeafCount = 0
	err = types.ValidateDistributionSummary(s)
	require.ErrorIs(t, err, types.ErrInvalidSummaryProof)
	require.ErrorContains(t, err, "summary_leaf_count is 0")
}

// CheckLimits: an implementation id, if sent, within
// limits.max_implementation_id_bytes, and a
// reward count whose deepest leaf needs at most limits.max_proof_depth
// aunts: 2^depth leaves pass and 2^depth + 1 do not.
func TestMsgVoteCheckLimits(t *testing.T) {
	limits := types.DefaultConfig().Limits
	vote := func(count uint64, id string) *types.MsgVote {
		return &types.MsgVote{Summary: types.DistributionSummary{RewardCount: count}, Implementation: &types.Implementation{Id: id}}
	}
	for _, depth := range []uint32{1, 3, 40, 62} {
		l := limits
		l.MaxProofDepth = depth
		require.NoError(t, vote(1<<depth, "x").CheckLimits(l), depth)
		err := vote(1<<depth+1, "x").CheckLimits(l)
		require.ErrorIs(t, err, types.ErrInvalidVote, depth)
		require.ErrorContains(t, err, fmt.Sprintf("needs up to %d aunts, more than limits.max_proof_depth %d", depth+1, depth))
	}
	require.Equal(t, uint32(40), limits.MaxProofDepth, "the default")
	require.NoError(t, vote(1<<40, "x").CheckLimits(limits))
	require.ErrorIs(t, vote(1<<40+1, "x").CheckLimits(limits), types.ErrInvalidVote)
	for _, count := range []uint64{0, 1, 2, 3} {
		l := limits
		l.MaxProofDepth = 1
		if count <= 2 {
			require.NoError(t, vote(count, "x").CheckLimits(l), count)
		} else {
			require.ErrorIs(t, vote(count, "x").CheckLimits(l), types.ErrInvalidVote, count)
		}
	}
	// Past what the proof code evaluates: from depth 63 the size bound,
	// 2^63 - 1 leaves, is what refuses.
	l := limits
	l.MaxProofDepth = 63
	require.NoError(t, vote(1<<63-1, "x").CheckLimits(l))
	require.ErrorContains(t, vote(1<<63, "x").CheckLimits(l), "the largest tree whose proofs are checked")
	l.MaxProofDepth = 64
	require.NoError(t, vote(1<<63-1, "x").CheckLimits(l))
	err := vote(1<<63, "x").CheckLimits(l)
	require.ErrorIs(t, err, types.ErrInvalidVote)
	require.ErrorContains(t, err, "the largest tree whose proofs are checked")
	require.ErrorIs(t, vote(^uint64(0), "x").CheckLimits(l), types.ErrInvalidVote)

	// The implementation id, at the default limits.max_implementation_id_bytes
	// 32 and at 16 and 64, the ends of its range.
	require.Equal(t, uint32(32), limits.MaxImplementationIdBytes, "the default")
	require.NoError(t, vote(1, strings.Repeat("a", 32)).CheckLimits(limits))
	err = vote(1, strings.Repeat("a", 33)).CheckLimits(limits)
	require.ErrorIs(t, err, types.ErrInvalidImplementation)
	require.ErrorContains(t, err, "implementation id is 33 bytes, more than limits.max_implementation_id_bytes 32")
	for _, max := range []uint32{16, 64} {
		l = limits
		l.MaxImplementationIdBytes = max
		require.NoError(t, vote(1, strings.Repeat("a", int(max))).CheckLimits(l), max)
		require.ErrorIs(t, vote(1, strings.Repeat("a", int(max)+1)).CheckLimits(l), types.ErrInvalidImplementation, max)
	}
	// A vote that sends no implementation has no id to limit.
	none := vote(1, "")
	none.Implementation = nil
	require.NoError(t, none.CheckLimits(limits))
}
