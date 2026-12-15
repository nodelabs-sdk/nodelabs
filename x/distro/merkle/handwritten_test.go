package merkle_test

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// The expected bytes below are written out by hand, field by field, from the
// Tree Format document (SDK Tree Format version 1, sections 3 to 5), not
// produced by this package. They pin two golden vectors, so a change to
// leaf.go that also regenerates vectors.json still fails here. The hashes
// in them are SHA-256 of the strings named, worked out apart from this
// package. The type IDs are at most 32 bytes, so each is its ASCII bytes,
// written out, then zeros to 32 bytes (FB-4).

// handField is one 32-byte field of a hand-written leaf.
type handField struct {
	offset int
	what   string
	hex    string
}

// The reward leaf "network trust, 20-byte recipient, no attributes"
// (Tree Format section 4).
var handRewardLeaf = []handField{
	{0, "leaf type 1", "0000000000000000000000000000000000000000000000000000000000000001"},
	{32, "chain ID hash, SHA-256(\"example-chain-1\")", "12edf0af3cc8819338d6f9665db0cb49a3eaa1aea23434f2fc2ebdc6eb3c1dd5"},
	{64, "distribution type ID \"network\", right-padded", "6e6574776f726b00000000000000000000000000000000000000000000000000"},
	{96, "date 2025-11-14, day 20406", "0000000000000000000000000000000000000000000000000000000000004fb6"},
	{128, "index 0", "0000000000000000000000000000000000000000000000000000000000000000"},
	{160, "recipient, 20 bytes left-padded", "0000000000000000000000005b6b9b1a5e858216bd94dd864f7ca5008a98a1fc"},
	{192, "reward type ID \"network.node.trust\", right-padded", "6e6574776f726b2e6e6f64652e74727573740000000000000000000000000000"},
	{224, "amount 12345678900000000000", "000000000000000000000000000000000000000000000000ab54a98ca1890800"},
	{256, "attributes hash: none, so 32 zero bytes", "0000000000000000000000000000000000000000000000000000000000000000"},
}

const handRewardLeafHash = "29adf9577081325fc4f07d6294f6d59f36ee023b44a85cae3e50389d736cc84a"

// The distribution summary leaf "staking summary, totals in one order"
// (Tree Format section 5, D-172).
var handSummaryLeaf = []handField{
	{0, "leaf type 2", "0000000000000000000000000000000000000000000000000000000000000002"},
	{32, "SDK Tree Format version 1", "0000000000000000000000000000000000000000000000000000000000000001"},
	{64, "chain ID hash, SHA-256(\"example-chain-1\")", "12edf0af3cc8819338d6f9665db0cb49a3eaa1aea23434f2fc2ebdc6eb3c1dd5"},
	{96, "distribution type ID \"staking\", right-padded", "7374616b696e6700000000000000000000000000000000000000000000000000"},
	{128, "date 2025-11-14, day 20406", "0000000000000000000000000000000000000000000000000000000000004fb6"},
	{160, "algorithm version 1", "0000000000000000000000000000000000000000000000000000000000000001"},
	{192, "snapshot height 9400000", "00000000000000000000000000000000000000000000000000000000008f6ec0"},
	{224, "reward denomination \"utsc\", right-padded", "7574736300000000000000000000000000000000000000000000000000000000"},
	{256, "reward count 1200", "00000000000000000000000000000000000000000000000000000000000004b0"},
	{288, "reward total 1437371663240000000000", "00000000000000000000000000000000000000000000004deb89f83200995000"},
	// SHA-256 of three 64-byte pairs, the ID right-padded to 32 bytes then
	// the uint256 total, in the order staking.delegator,
	// staking.extended.delegator, staking.validator.
	{320, "reward-type totals hash", "e07b06b069fcb60fa00c3a48be858ea37a6deac0d879a0a258f89bb06cb366f1"},
	{352, "summary leaf count 1", "0000000000000000000000000000000000000000000000000000000000000001"},
}

const handSummaryLeafHash = "c64074367c145a58d11ebafc72c36a5239ddb74df225980c5fe6ea674d4ddd58"

// checkHandLeaf compares a leaf's bytes with the hand-written fields, offset
// by offset, then as a whole and by its leaf hash.
func checkHandLeaf(t *testing.T, name string, got []byte, fields []handField, size int, leafHash string) {
	t.Helper()
	require.Len(t, fields, size/merkle.WordSize, name)
	require.Len(t, got, size, name)
	want := ""
	for i, f := range fields {
		require.Equal(t, i*merkle.WordSize, f.offset, "%s: field %d's offset", name, i)
		require.Len(t, f.hex, 2*merkle.WordSize, "%s: %s", name, f.what)
		require.Equal(t, f.hex, hex.EncodeToString(got[f.offset:f.offset+merkle.WordSize]), "%s: offset %d, %s", name, f.offset, f.what)
		want += f.hex
	}
	require.Equal(t, want, hex.EncodeToString(got), name)
	require.Equal(t, leafHash, merkle.LeafHash(got).Hex(), name)
}

func TestHandWrittenLeaves(t *testing.T) {
	v := loadVectors(t)
	byName := func(name string) int {
		for i, r := range v.RewardLeaves {
			if r.Name == name {
				return i
			}
		}
		t.Fatalf("no reward leaf vector %q", name)
		return -1
	}

	t.Run("reward leaf", func(t *testing.T) {
		rv := v.RewardLeaves[byName("network trust, 20-byte recipient, no attributes")]
		b, err := rewardLeaf(t, rv.Input).Encode()
		require.NoError(t, err)
		checkHandLeaf(t, "encoded", b, handRewardLeaf, merkle.RewardLeafSize, handRewardLeafHash)
		stored, err := hex.DecodeString(rv.ExpectedLeaf)
		require.NoError(t, err)
		checkHandLeaf(t, "vectors.json", stored, handRewardLeaf, merkle.RewardLeafSize, handRewardLeafHash)
		require.Equal(t, handRewardLeafHash, rv.ExpectedLeafHash)
	})

	t.Run("summary leaf", func(t *testing.T) {
		sv := v.SummaryLeaves[0]
		require.Equal(t, "staking summary, totals in one order", sv.Name)
		sl, err := summaryLeaf(t, sv.Input)
		require.NoError(t, err)
		b, err := sl.Encode()
		require.NoError(t, err)
		checkHandLeaf(t, "encoded", b, handSummaryLeaf, merkle.SummaryLeafSize, handSummaryLeafHash)
		stored, err := hex.DecodeString(sv.ExpectedLeaf)
		require.NoError(t, err)
		checkHandLeaf(t, "vectors.json", stored, handSummaryLeaf, merkle.SummaryLeafSize, handSummaryLeafHash)
		require.Equal(t, handSummaryLeafHash, sv.ExpectedLeafHash)
	})
}
