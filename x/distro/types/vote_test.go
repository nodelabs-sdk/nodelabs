package types_test

import (
	"fmt"
	"math/big"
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
	m.Summary.TotalAmount = maxAmount
	m.Summary.RewardTypeTotals[0].Amount = maxAmount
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
		"total amount nil":      {func(m *types.MsgVote) { m.Summary.TotalAmount = math.Int{} }, "total_amount must be from 0 to 2^256 - 1"},
		"total amount negative": {func(m *types.MsgVote) { m.Summary.TotalAmount = math.NewInt(-1) }, "total_amount must be from 0 to 2^256 - 1"},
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
		"short input hash":         {func(m *types.MsgVote) { m.Summary.InputHash = m.Summary.InputHash[:31] }, "input_hash is 31 bytes, not 32"},
		"too many extra leaves": {func(m *types.MsgVote) { m.Summary.ExtraLeafCount = types.MaxExtraLeafCount + 1 },
			"extra_leaf_count 4294967296 is more than 4294967295"},
		"aunt missing": {func(m *types.MsgVote) { m.SummaryProof = m.SummaryProof[1:] },
			"1 aunts given, a summary subtree of 4 leaves needs 2"},
		"short aunt": {func(m *types.MsgVote) { m.SummaryProof[1] = m.SummaryProof[1][:31] }, "aunt 1 is 31 bytes, not 32"},
		"bad implementation": {func(m *types.MsgVote) { m.Implementation.Id = "Nodelabs" },
			`implementation id "Nodelabs" does not match [a-z0-9._-]{1,64}`},
	} {
		t.Run(name, func(t *testing.T) {
			m := valid()
			c.edit(m)
			require.ErrorContains(t, m.Validate(), c.want)
		})
	}
}
