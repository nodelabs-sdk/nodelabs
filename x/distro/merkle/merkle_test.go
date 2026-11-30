package merkle_test

import (
	"crypto/sha256"
	"go/parser"
	"go/token"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// TestNoKeeperOrSDKImports keeps the package pure (plan section 4.1): only the
// standard library and CometBFT's crypto/merkle.
func TestNoKeeperOrSDKImports(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		parsed, err := parser.ParseFile(fset, f, src, parser.ImportsOnly)
		require.NoError(t, err)
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == "github.com/cometbft/cometbft/crypto/merkle" {
				continue
			}
			require.NotContains(t, path, ".", "%s imports non-standard package %s", f, path)
		}
	}
}

func TestFieldEncoding(t *testing.T) {
	w := merkle.Uint64Word(20176)
	require.Equal(t, byte(0x4e), w[30])
	require.Equal(t, byte(0xd0), w[31])
	require.True(t, merkle.Uint64Word(0).IsZero())

	_, err := merkle.Uint256Word(nil)
	require.ErrorIs(t, err, merkle.ErrValueOutOfRange)
	_, err = merkle.Uint256Word(big.NewInt(-1))
	require.ErrorIs(t, err, merkle.ErrValueOutOfRange)
	over := new(big.Int).Lsh(big.NewInt(1), 256)
	_, err = merkle.Uint256Word(over)
	require.ErrorIs(t, err, merkle.ErrValueOutOfRange)
	max, err := merkle.Uint256Word(new(big.Int).Sub(over, big.NewInt(1)))
	require.NoError(t, err)
	for _, b := range max {
		require.Equal(t, byte(0xff), b)
	}

	lt := merkle.LeafTypeWord(merkle.LeafTypeReward, merkle.FormatVersion)
	require.Equal(t, merkle.Uint64Word(1*256+1), lt)
	require.Equal(t, merkle.Uint64Word(2*256+1), merkle.LeafTypeWord(merkle.LeafTypeSummary, merkle.FormatVersion))

	a20 := make([]byte, 20)
	a20[0], a20[19] = 0xaa, 0xbb
	w, err = merkle.AddressWord(a20)
	require.NoError(t, err)
	require.Equal(t, byte(0xaa), w[12])
	require.Equal(t, byte(0xbb), w[31])
	require.True(t, merkle.Word(w).Bytes()[0] == 0)
	_, err = merkle.AddressWord(nil)
	require.ErrorIs(t, err, merkle.ErrInvalidWord)
	_, err = merkle.AddressWord(make([]byte, 33))
	require.ErrorIs(t, err, merkle.ErrInvalidWord)

	_, err = merkle.WordFromBytes(make([]byte, 31))
	require.ErrorIs(t, err, merkle.ErrInvalidWord)
	_, err = merkle.WordFromHex("0x" + strings.Repeat("ab", 32))
	require.NoError(t, err)
	_, err = merkle.WordFromHex("zz")
	require.ErrorIs(t, err, merkle.ErrInvalidWord)

	require.Equal(t, merkle.Word(sha256.Sum256([]byte("network"))), merkle.HashBytes([]byte("network")))
}

func sampleReward(i uint64) merkle.RewardLeaf {
	return merkle.RewardLeaf{
		ChainIDHash:        merkle.HashBytes([]byte("c")),
		DistributionTypeID: merkle.HashBytes([]byte("network")),
		Day:                20406,
		Index:              i,
		Recipient:          merkle.HashBytes([]byte{byte(i)}),
		RewardTypeID:       merkle.HashBytes([]byte("network.node.trust")),
		Amount:             big.NewInt(int64(1000 + i)),
	}
}

func TestLeafLayout(t *testing.T) {
	r := sampleReward(3)
	b, err := r.Encode()
	require.NoError(t, err)
	require.Len(t, b, 288)
	require.Equal(t, merkle.LeafTypeWord(1, 1).Bytes(), b[0:32])
	require.Equal(t, r.ChainIDHash.Bytes(), b[32:64])
	require.Equal(t, r.DistributionTypeID.Bytes(), b[64:96])
	require.Equal(t, merkle.Uint64Word(20406).Bytes(), b[96:128])
	require.Equal(t, merkle.Uint64Word(3).Bytes(), b[128:160])
	require.Equal(t, r.Recipient.Bytes(), b[160:192])
	require.Equal(t, r.RewardTypeID.Bytes(), b[192:224])
	require.Equal(t, merkle.Uint64Word(1003).Bytes(), b[224:256])
	require.Equal(t, make([]byte, 32), b[256:288], "no metadata gives zeros")

	r.Amount = big.NewInt(-5)
	_, err = r.Encode()
	require.ErrorIs(t, err, merkle.ErrValueOutOfRange)

	s := merkle.SummaryLeaf{
		ChainIDHash: merkle.HashBytes([]byte("c")), DistributionTypeID: merkle.HashBytes([]byte("network")),
		Day: 20406, RewardCount: 9, ExtraLeafCount: 2, TotalAmount: big.NewInt(77),
		AlgorithmVersion: 4, SnapshotHeight: 9400000, InputHash: merkle.HashBytes([]byte("in")),
	}
	sb, err := s.Encode()
	require.NoError(t, err)
	require.Len(t, sb, 352)
	require.Equal(t, merkle.LeafTypeWord(2, 1).Bytes(), sb[0:32])
	require.Equal(t, merkle.Uint64Word(9).Bytes(), sb[128:160])
	require.Equal(t, merkle.Uint64Word(2).Bytes(), sb[160:192])
	require.Equal(t, merkle.Uint64Word(77).Bytes(), sb[192:224])
	require.Equal(t, make([]byte, 32), sb[224:256])
	require.Equal(t, merkle.Uint64Word(4).Bytes(), sb[256:288])
	require.Equal(t, merkle.Uint64Word(9400000).Bytes(), sb[288:320])
	require.Equal(t, s.InputHash.Bytes(), sb[320:352])

	s.TotalAmount = nil
	_, err = s.Encode()
	require.ErrorIs(t, err, merkle.ErrValueOutOfRange)
}

func TestRewardTypeTotalsHashSortRule(t *testing.T) {
	a := merkle.RewardTypeTotal{RewardTypeID: merkle.Word{0x01}, Amount: big.NewInt(5)}
	b := merkle.RewardTypeTotal{RewardTypeID: merkle.Word{0x80}, Amount: big.NewInt(6)}
	c := merkle.RewardTypeTotal{RewardTypeID: merkle.Word{0xff}, Amount: big.NewInt(7)}

	in := []merkle.RewardTypeTotal{c, a, b}
	h, err := merkle.RewardTypeTotalsHash(in)
	require.NoError(t, err)
	require.Equal(t, c, in[0], "input slice is not reordered")

	// Unsigned byte order: 0x01 < 0x80 < 0xff (a signed comparison would put
	// 0x80 and 0xff first).
	var buf []byte
	for _, x := range []merkle.RewardTypeTotal{a, b, c} {
		amt, _ := merkle.Uint256Word(x.Amount)
		buf = append(buf, x.RewardTypeID[:]...)
		buf = append(buf, amt[:]...)
	}
	require.Equal(t, merkle.Word(sha256.Sum256(buf)), h)

	for _, perm := range [][]merkle.RewardTypeTotal{{a, b, c}, {b, c, a}, {c, b, a}} {
		got, err := merkle.RewardTypeTotalsHash(perm)
		require.NoError(t, err)
		require.Equal(t, h, got)
	}

	_, err = merkle.RewardTypeTotalsHash([]merkle.RewardTypeTotal{a, b, {RewardTypeID: a.RewardTypeID, Amount: big.NewInt(0)}})
	require.ErrorIs(t, err, merkle.ErrDuplicateRewardType)

	zero, err := merkle.RewardTypeTotalsHash(nil)
	require.NoError(t, err)
	require.True(t, zero.IsZero())
}

func TestEmptyTree(t *testing.T) {
	require.Equal(t, merkle.Word(sha256.Sum256(nil)), merkle.SubtreeRoot(nil))
	root, proofs, err := merkle.RewardsTree(nil)
	require.NoError(t, err)
	require.Equal(t, merkle.SubtreeRoot(nil), root)
	require.Empty(t, proofs)
	require.ErrorIs(t, merkle.VerifyRewardProof(root, 0, sampleReward(0), nil), merkle.ErrIndexOutOfRange)
}

func TestRewardsTreeRequiresIndexAtPosition(t *testing.T) {
	_, _, err := merkle.RewardsTree([]merkle.RewardLeaf{sampleReward(0), sampleReward(2)})
	require.ErrorIs(t, err, merkle.ErrIndexMismatch)
}

// TestForgedProofs is scenario S-17 at the merkle level, built by hand from the
// tree the scenario draws (R = 5).
func TestForgedProofs(t *testing.T) {
	leaves := make([]merkle.RewardLeaf, 5)
	h := make([]merkle.Word, 5)
	for i := range leaves {
		leaves[i] = sampleReward(uint64(i))
		b, err := leaves[i].Encode()
		require.NoError(t, err)
		h[i] = merkle.LeafHash(b)
	}
	root, proofs, err := merkle.RewardsTree(leaves)
	require.NoError(t, err)
	n01, n23 := merkle.InnerHash(h[0], h[1]), merkle.InnerHash(h[2], h[3])
	n0123 := merkle.InnerHash(n01, n23)
	require.Equal(t, merkle.InnerHash(n0123, h[4]), root)

	// Every valid proof verifies; leaves 0-3 take 3 aunts, leaf 4 takes 1.
	for i, p := range proofs {
		require.NoError(t, merkle.VerifyRewardProof(root, 5, leaves[i], p))
		if i < 4 {
			require.Len(t, p, 3)
		} else {
			require.Len(t, p, 1)
		}
	}

	// A: an inner node can only be supplied as leaf data, which is rehashed
	// with 0x00 and leaf type 1; two aunts is the wrong count for R = 5.
	for i := uint64(0); i < 5; i++ {
		require.Error(t, merkle.VerifyRewardProof(root, 5, sampleReward(i), []merkle.Word{n01, h[4]}), "A at %d", i)
	}
	// B: "leaf 0 of a 2-leaf tree": the total is the stored 5, not 2.
	require.ErrorIs(t, merkle.VerifyRewardProof(root, 5, leaves[0], []merkle.Word{h[4]}), merkle.ErrInvalidProof)
	// B: shrinking the stored count is the caller's to control, never the proof's.
	require.Error(t, merkle.VerifyRewardProof(root, 2, leaves[4], proofs[4]))

	// C: a summary leaf lives in the summary subtree with leaf type 2; a claim
	// always builds a type-1 leaf, so the summary leaf's proof cannot verify.
	summary := merkle.SummaryLeaf{
		ChainIDHash: leaves[0].ChainIDHash, DistributionTypeID: leaves[0].DistributionTypeID, Day: 20406,
		RewardCount: 5, TotalAmount: big.NewInt(5010), InputHash: merkle.Word{1},
	}
	summaryRoot, summaryAunts, err := merkle.SummaryTree(summary, nil)
	require.NoError(t, err)
	require.Empty(t, summaryAunts)
	asReward := merkle.RewardLeaf{
		ChainIDHash: summary.ChainIDHash, DistributionTypeID: summary.DistributionTypeID, Day: summary.Day,
		Index: 0, Recipient: merkle.Uint64Word(5), RewardTypeID: merkle.Word{}, Amount: big.NewInt(5010),
	}
	require.Error(t, merkle.VerifyRewardProof(summaryRoot, 1, asReward, nil))
	require.Error(t, merkle.VerifyRewardProof(root, 5, asReward, summaryAunts))

	// D: the joined root is never a rewards root.
	joined := merkle.Join(summaryRoot, root)
	require.Error(t, merkle.VerifyRewardProof(joined, 5, leaves[2], proofs[2]))
	require.Error(t, merkle.VerifyRewardProof(joined, 5, leaves[2], append(append([]merkle.Word{}, proofs[2]...), summaryRoot)))

	// E: leaf 2's data replayed at position 3: the index field is part of the
	// leaf and is the proof position.
	replay := leaves[2]
	replay.Index = 3
	require.Error(t, merkle.VerifyRewardProof(root, 5, replay, proofs[3]))
	require.Error(t, merkle.VerifyRewardProof(root, 5, leaves[2], proofs[3]))

	// Index out of range.
	out := leaves[4]
	out.Index = 5
	require.ErrorIs(t, merkle.VerifyRewardProof(root, 5, out, proofs[4]), merkle.ErrIndexOutOfRange)
}

func TestVoteRoot(t *testing.T) {
	leaves := []merkle.RewardLeaf{sampleReward(0), sampleReward(1), sampleReward(2)}
	rewardsRoot, _, err := merkle.RewardsTree(leaves)
	require.NoError(t, err)

	summary := merkle.SummaryLeaf{
		ChainIDHash: leaves[0].ChainIDHash, DistributionTypeID: leaves[0].DistributionTypeID, Day: 20406,
		RewardCount: 3, ExtraLeafCount: 3, TotalAmount: big.NewInt(3003), AlgorithmVersion: 1,
		SnapshotHeight: 100, InputHash: merkle.Word{9},
	}
	extra := [][]byte{[]byte("x"), []byte("y"), []byte("z")}
	summaryRoot, aunts, err := merkle.SummaryTree(summary, extra)
	require.NoError(t, err)
	root := merkle.Join(summaryRoot, rewardsRoot)

	got, err := merkle.VerifyVoteRoot(root, rewardsRoot, summary, aunts)
	require.NoError(t, err)
	require.Equal(t, summaryRoot, got)

	// Wrong rewards root: the join differs.
	_, err = merkle.VerifyVoteRoot(root, merkle.Word{7}, summary, aunts)
	require.ErrorIs(t, err, merkle.ErrRootMismatch)

	// A summary value changed: the computed summary root, and so the join, differ.
	changed := summary
	changed.TotalAmount = big.NewInt(3004)
	_, err = merkle.VerifyVoteRoot(root, rewardsRoot, changed, aunts)
	require.ErrorIs(t, err, merkle.ErrRootMismatch)

	// The extra-leaf count sets the subtree size, so a different count needs a
	// different number of aunts.
	changed = summary
	changed.ExtraLeafCount = 0
	_, err = merkle.VerifyVoteRoot(root, rewardsRoot, changed, aunts)
	require.ErrorIs(t, err, merkle.ErrInvalidProof)

	_, err = merkle.VerifyVoteRoot(root, rewardsRoot, summary, aunts[:1])
	require.ErrorIs(t, err, merkle.ErrInvalidProof)

	// Swapping the roots in the join is not the same root.
	require.NotEqual(t, merkle.Join(rewardsRoot, summaryRoot), root)

	_, _, err = merkle.SummaryTree(summary, extra[:2])
	require.Error(t, err, "extra leaves must match extra_leaf_count")
}
