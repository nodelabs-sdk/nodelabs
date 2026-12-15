package merkle_test

import (
	"bytes"
	"crypto/sha256"
	"go/parser"
	"go/token"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle/merkletest"
)

// TestNoKeeperOrSDKImports keeps the package pure (plan section 5.1): only the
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

	// The first field holds the leaf type alone, in byte 31 (D-172).
	require.Equal(t, merkle.Uint64Word(1), merkle.LeafTypeWord(merkle.LeafTypeReward))
	require.Equal(t, merkle.Uint64Word(2), merkle.LeafTypeWord(merkle.LeafTypeSummary))
	require.Equal(t, merkle.Uint64Word(3), merkle.LeafTypeWord(merkle.LeafTypeCommitment))

	a20 := make([]byte, 20)
	a20[0], a20[19] = 0xaa, 0xbb
	w, err = merkle.AddressWord(a20)
	require.NoError(t, err)
	require.Equal(t, byte(0xaa), w[12])
	require.Equal(t, byte(0xbb), w[31])
	require.True(t, merkle.Word(w).Bytes()[0] == 0)
	a32 := make([]byte, 32)
	a32[0], a32[31] = 0xcc, 0xdd
	w, err = merkle.AddressWord(a32)
	require.NoError(t, err)
	require.Equal(t, a32, w.Bytes())
	// Only 20 and 32 bytes. Left-padding is not reversible: a 19-byte
	// address pads to the same word as the 20-byte address made of a zero
	// byte and the same 19 bytes, so accepting both would let one stand in
	// for the other in a claim.
	for _, n := range []int{0, 1, 19, 21, 31, 33} {
		_, err = merkle.AddressWord(make([]byte, n))
		require.ErrorIs(t, err, merkle.ErrInvalidWord, "%d bytes", n)
	}
	zeroLed := make([]byte, 20)
	copy(zeroLed[1:], []byte("nineteen-byte-suffix"))
	_, err = merkle.AddressWord(zeroLed)
	require.NoError(t, err)
	_, err = merkle.AddressWord(zeroLed[1:])
	require.ErrorIs(t, err, merkle.ErrInvalidWord, "the 19-byte address that would collide with it")

	// A 32-byte address of twelve zero bytes followed by a 20-byte address
	// would share that address's word, so it is refused; eleven leading zero
	// bytes cannot collide and are accepted.
	padded := append(make([]byte, 12), a20...)
	w20, err := merkle.AddressWord(a20)
	require.NoError(t, err)
	require.Equal(t, w20.Bytes(), padded, "the word a collision would need")
	_, err = merkle.AddressWord(padded)
	require.ErrorIs(t, err, merkle.ErrInvalidWord, "32 bytes with twelve leading zeros")
	require.ErrorContains(t, err, "must not start with 12 zero bytes")
	_, err = merkle.AddressWord(make([]byte, 32))
	require.ErrorIs(t, err, merkle.ErrInvalidWord, "32 zero bytes")
	eleven := append(make([]byte, 11), append([]byte{0x01}, a20...)[:21]...)
	require.Len(t, eleven, 32)
	w, err = merkle.AddressWord(eleven)
	require.NoError(t, err, "32 bytes with eleven leading zeros")
	require.Equal(t, eleven, w.Bytes())
	twelfthOnly := append(make([]byte, 11), append([]byte{0x01}, make([]byte, 20)...)...)
	_, err = merkle.AddressWord(twelfthOnly)
	require.NoError(t, err, "only the twelfth byte set")
	firstOnly := make([]byte, 32)
	firstOnly[0] = 0x01
	_, err = merkle.AddressWord(firstOnly)
	require.NoError(t, err, "only the first byte set")
	// The rule is for 32-byte addresses only: a 20-byte address may start
	// with twelve zero bytes.
	zero20 := make([]byte, 20)
	zero20[19] = 0x01
	_, err = merkle.AddressWord(zero20)
	require.NoError(t, err, "20 bytes with twelve leading zeros")

	_, err = merkle.WordFromBytes(make([]byte, 31))
	require.ErrorIs(t, err, merkle.ErrInvalidWord)
	_, err = merkletest.WordFromHex("0x" + strings.Repeat("ab", 32))
	require.NoError(t, err)
	_, err = merkletest.WordFromHex("zz")
	require.ErrorIs(t, err, merkle.ErrInvalidWord)

	require.Equal(t, merkle.Word(sha256.Sum256([]byte("network"))), merkle.HashBytes([]byte("network")))
}

// A type ID of up to 32 bytes is its UTF-8 bytes right-padded with zeros; a
// longer one is SHA-256 of them (FB-4).
func TestTypeIDWord(t *testing.T) {
	pad := func(s string) merkle.Word {
		var w merkle.Word
		copy(w[:], s)
		return w
	}
	for _, n := range []int{1, 7, 31, 32} {
		id := strings.Repeat("a", n)
		if n > len("network.") {
			id = "network." + strings.Repeat("x", n-len("network."))
		}
		require.Len(t, id, n)
		require.Equal(t, pad(id), merkle.TypeIDWord(id), "%d bytes: plain", n)
	}
	for _, n := range []int{33, 64} {
		id := "network." + strings.Repeat("x", n-len("network."))
		require.Len(t, id, n)
		require.Equal(t, merkle.HashBytes([]byte(id)), merkle.TypeIDWord(id), "%d bytes: hashed", n)
	}
	require.Equal(t, append([]byte("network"), make([]byte, 25)...), merkle.TypeIDWord("network").Bytes())
	require.Equal(t, merkle.MaxPlainTypeIDBytes, merkle.WordSize)
}

func sampleReward(i uint64) merkle.RewardLeaf {
	return merkle.RewardLeaf{
		ChainIDHash:        merkle.HashBytes([]byte("c")),
		DistributionTypeID: merkle.TypeIDWord("network"),
		Day:                20406,
		Index:              i,
		Recipient:          merkle.HashBytes([]byte{byte(i)}),
		RewardTypeID:       merkle.TypeIDWord("network.node.trust"),
		Amount:             big.NewInt(int64(1000 + i)),
	}
}

func TestLeafLayout(t *testing.T) {
	r := sampleReward(3)
	b, err := r.Encode()
	require.NoError(t, err)
	require.Len(t, b, 288)
	require.Equal(t, merkle.LeafTypeWord(1).Bytes(), b[0:32])
	require.Equal(t, r.ChainIDHash.Bytes(), b[32:64])
	require.Equal(t, r.DistributionTypeID.Bytes(), b[64:96])
	require.Equal(t, merkle.Uint64Word(20406).Bytes(), b[96:128])
	require.Equal(t, merkle.Uint64Word(3).Bytes(), b[128:160])
	require.Equal(t, r.Recipient.Bytes(), b[160:192])
	require.Equal(t, r.RewardTypeID.Bytes(), b[192:224])
	require.Equal(t, merkle.Uint64Word(1003).Bytes(), b[224:256])
	require.Equal(t, make([]byte, 32), b[256:288], "no attributes gives zeros")

	r.Amount = big.NewInt(-5)
	_, err = r.Encode()
	require.ErrorIs(t, err, merkle.ErrValueOutOfRange)

	s := merkle.SummaryLeaf{
		TreeFormatVersion: 1,
		ChainIDHash:       merkle.HashBytes([]byte("c")), DistributionTypeID: merkle.TypeIDWord("network"),
		Day: 20406, AlgorithmVersion: 4, SnapshotHeight: 9400000, RewardDenom: mustDenom(t, "utsc"),
		RewardCount: 9, RewardTotal: big.NewInt(77), RewardTypeTotalsHash: merkle.HashBytes([]byte("totals")),
		SummaryLeafCount: 3,
	}
	sb, err := s.Encode()
	require.NoError(t, err)
	require.Len(t, sb, 384)
	// The offsets of Tree Format section 5 (D-172, FB-2).
	require.Equal(t, merkle.LeafTypeWord(2).Bytes(), sb[0:32])
	require.Equal(t, merkle.Uint64Word(1).Bytes(), sb[32:64], "the SDK Tree Format version")
	require.Equal(t, s.ChainIDHash.Bytes(), sb[64:96])
	require.Equal(t, s.DistributionTypeID.Bytes(), sb[96:128])
	require.Equal(t, merkle.Uint64Word(20406).Bytes(), sb[128:160])
	require.Equal(t, merkle.Uint64Word(4).Bytes(), sb[160:192], "the algorithm version")
	require.Equal(t, merkle.Uint64Word(9400000).Bytes(), sb[192:224], "the snapshot height")
	require.Equal(t, append([]byte("utsc"), make([]byte, 28)...), sb[224:256], "the denomination, right-padded")
	require.Equal(t, merkle.Uint64Word(9).Bytes(), sb[256:288], "the reward count")
	require.Equal(t, merkle.Uint64Word(77).Bytes(), sb[288:320], "the reward total")
	require.Equal(t, s.RewardTypeTotalsHash.Bytes(), sb[320:352])
	require.Equal(t, merkle.Uint64Word(3).Bytes(), sb[352:384], "the summary leaf count")

	s.RewardTotal = nil
	_, err = s.Encode()
	require.ErrorIs(t, err, merkle.ErrValueOutOfRange)

	// A version this code does not support, 0 included, is refused, and so
	// is a summary root computed from such a leaf.
	for _, v := range []uint32{0, 2} {
		s.RewardTotal = big.NewInt(77)
		s.TreeFormatVersion = v
		_, err = s.Encode()
		require.ErrorIs(t, err, merkle.ErrUnsupportedFormatVersion, "version %d", v)
		_, err = merkle.ComputeSummaryRoot(s, make([]merkle.Word, merkle.AuntCount(0, 3)))
		require.ErrorIs(t, err, merkle.ErrUnsupportedFormatVersion, "version %d", v)
	}
}

// The list of supported versions is the one the package consults.
func TestSupportedFormatVersions(t *testing.T) {
	require.Equal(t, []uint32{merkle.TreeFormatVersion1}, merkle.SupportedFormatVersions)
	require.True(t, merkle.IsSupportedFormat(1))
	require.False(t, merkle.IsSupportedFormat(0))
	require.False(t, merkle.IsSupportedFormat(2))
}

func mustDenom(t *testing.T, denom string) merkle.Word {
	t.Helper()
	w, err := merkle.DenomWord(denom)
	require.NoError(t, err)
	return w
}

// A denomination is its bytes right-padded to 32; up to 32 bytes is
// accepted and a longer one is refused (D-146).
func TestDenomWord(t *testing.T) {
	w := mustDenom(t, "")
	require.True(t, w.IsZero())
	full := "abcdefghijklmnopqrstuvwxyz012345"
	require.Equal(t, []byte(full), mustDenom(t, full).Bytes())
	_, err := merkle.DenomWord(full + "6")
	require.ErrorIs(t, err, merkle.ErrValueOutOfRange)
}

// The pairs are concatenated in ascending byte order of the reward type ID
// strings, not of their encoded words (Tree Format section 5). Each pair
// holds the ID as TypeIDWord encodes it (FB-4). The IDs here are longer than
// 32 bytes, so their words are hashes, which sort otherwise.
func TestRewardTypeTotalsHashSortRule(t *testing.T) {
	// "…x.b" < "…x.bc" < "…x.é" by their bytes: a prefix first, and the
	// two-byte UTF-8 é (0xc3 0xa9) after every ASCII byte, as an unsigned
	// comparison has it.
	const long = "network.node.with_a_long_name_"
	a := merkle.RewardTypeTotal{RewardTypeID: long + "x.b", Amount: big.NewInt(5)}
	b := merkle.RewardTypeTotal{RewardTypeID: long + "x.bc", Amount: big.NewInt(6)}
	c := merkle.RewardTypeTotal{RewardTypeID: long + "x.é", Amount: big.NewInt(7)}
	for _, x := range []merkle.RewardTypeTotal{a, b, c} {
		require.Greater(t, len(x.RewardTypeID), merkle.MaxPlainTypeIDBytes, "hashed IDs")
	}

	in := []merkle.RewardTypeTotal{c, a, b}
	h, err := merkle.RewardTypeTotalsHash(in)
	require.NoError(t, err)
	require.Equal(t, c, in[0], "input slice is not reordered")

	pairs := func(order ...merkle.RewardTypeTotal) merkle.Word {
		var buf []byte
		for _, x := range order {
			id := merkle.TypeIDWord(x.RewardTypeID)
			amt, _ := merkle.Uint256Word(x.Amount)
			buf = append(buf, id[:]...)
			buf = append(buf, amt[:]...)
		}
		return sha256.Sum256(buf)
	}
	require.Equal(t, pairs(a, b, c), h)
	// A pair holds the hash of an ID over 32 bytes, not its text.
	require.NotEqual(t, func() merkle.Word {
		amt, _ := merkle.Uint256Word(a.Amount)
		var buf []byte
		buf = append(buf, a.RewardTypeID[:32]...)
		buf = append(buf, amt[:]...)
		return sha256.Sum256(buf)
	}(), func() merkle.Word { h, _ := merkle.RewardTypeTotalsHash([]merkle.RewardTypeTotal{a}); return h }())

	// The hashes of the IDs sort otherwise, so sorting by them gives another
	// hash: the rule is pinned to the strings.
	byHash := []merkle.RewardTypeTotal{a, b, c}
	sort.Slice(byHash, func(i, j int) bool {
		hi, hj := merkle.TypeIDWord(byHash[i].RewardTypeID), merkle.TypeIDWord(byHash[j].RewardTypeID)
		return bytes.Compare(hi[:], hj[:]) < 0
	})
	require.NotEqual(t, []merkle.RewardTypeTotal{a, b, c}, byHash, "the test needs IDs whose hashes sort otherwise")
	require.NotEqual(t, pairs(byHash...), h)

	for _, perm := range [][]merkle.RewardTypeTotal{{a, b, c}, {b, c, a}, {c, b, a}} {
		got, err := merkle.RewardTypeTotalsHash(perm)
		require.NoError(t, err)
		require.Equal(t, h, got)
	}

	_, err = merkle.RewardTypeTotalsHash([]merkle.RewardTypeTotal{a, b, {RewardTypeID: a.RewardTypeID, Amount: big.NewInt(0)}})
	require.ErrorIs(t, err, merkle.ErrDuplicateRewardType)

	// IDs of at most 32 bytes go into the pairs as their text, right-padded:
	// "a.b" < "a.bc" by the strings and by the padded words alike.
	sa := merkle.RewardTypeTotal{RewardTypeID: "a.b", Amount: big.NewInt(5)}
	sb := merkle.RewardTypeTotal{RewardTypeID: "a.bc", Amount: big.NewInt(6)}
	got, err := merkle.RewardTypeTotalsHash([]merkle.RewardTypeTotal{sb, sa})
	require.NoError(t, err)
	var plain []byte
	for _, x := range []merkle.RewardTypeTotal{sa, sb} {
		id := make([]byte, 32)
		copy(id, x.RewardTypeID)
		amt, _ := merkle.Uint256Word(x.Amount)
		plain = append(append(plain, id...), amt[:]...)
	}
	require.Equal(t, merkle.Word(sha256.Sum256(plain)), got)

	zero, err := merkle.RewardTypeTotalsHash(nil)
	require.NoError(t, err)
	require.True(t, zero.IsZero())
}

func TestEmptyTree(t *testing.T) {
	require.Equal(t, merkle.Word(sha256.Sum256(nil)), merkletest.SubtreeRoot(nil))
	root, proofs, err := merkletest.RewardsTree(nil)
	require.NoError(t, err)
	require.Equal(t, merkletest.SubtreeRoot(nil), root)
	require.Empty(t, proofs)
	require.ErrorIs(t, merkle.VerifyRewardProof(root, 0, sampleReward(0), nil), merkle.ErrIndexOutOfRange)
}

func TestRewardsTreeRequiresIndexAtPosition(t *testing.T) {
	_, _, err := merkletest.RewardsTree([]merkle.RewardLeaf{sampleReward(0), sampleReward(2)})
	require.ErrorIs(t, err, merkletest.ErrIndexMismatch)
}

// TestForgedProofs is the forged-proof scenario at the merkle level, built by hand from the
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
	root, proofs, err := merkletest.RewardsTree(leaves)
	require.NoError(t, err)
	n01, n23 := merkletest.InnerHash(h[0], h[1]), merkletest.InnerHash(h[2], h[3])
	n0123 := merkletest.InnerHash(n01, n23)
	require.Equal(t, merkletest.InnerHash(n0123, h[4]), root)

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
		RewardCount: 5, RewardTotal: big.NewInt(5010), TreeFormatVersion: 1, SummaryLeafCount: 1,
	}
	summaryRoot, summaryAunts, err := merkletest.SummaryTree(summary, nil)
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
	rewardsRoot, _, err := merkletest.RewardsTree(leaves)
	require.NoError(t, err)

	summary := merkle.SummaryLeaf{
		ChainIDHash: leaves[0].ChainIDHash, DistributionTypeID: leaves[0].DistributionTypeID, Day: 20406,
		RewardCount: 3, RewardTotal: big.NewInt(3003), AlgorithmVersion: 1,
		SnapshotHeight: 100, TreeFormatVersion: 1, SummaryLeafCount: 4,
	}
	extra := [][]byte{[]byte("x"), []byte("y"), []byte("z")}
	summaryRoot, aunts, err := merkletest.SummaryTree(summary, extra)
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
	changed.RewardTotal = big.NewInt(3004)
	_, err = merkle.VerifyVoteRoot(root, rewardsRoot, changed, aunts)
	require.ErrorIs(t, err, merkle.ErrRootMismatch)

	// The summary leaf count sets the subtree size, so a different count
	// needs a different number of aunts.
	changed = summary
	changed.SummaryLeafCount = 1
	_, err = merkle.VerifyVoteRoot(root, rewardsRoot, changed, aunts)
	require.ErrorIs(t, err, merkle.ErrInvalidProof)

	// A count of 0 is no subtree at all: the leaf itself is one of the
	// leaves, so the count is at least 1. Refused whatever the aunts.
	changed = summary
	changed.SummaryLeafCount = 0
	for _, a := range [][]merkle.Word{nil, aunts} {
		_, err = merkle.VerifyVoteRoot(root, rewardsRoot, changed, a)
		require.ErrorIs(t, err, merkle.ErrInvalidProof)
		require.ErrorContains(t, err, "summary leaf count is 0")
	}
	// Built with the count of a summary that stands alone, 1, it is a
	// different leaf from one that says 0.
	alone := summary
	alone.SummaryLeafCount = 1
	aloneRoot, aloneAunts, err := merkletest.SummaryTree(alone, nil)
	require.NoError(t, err)
	require.Empty(t, aloneAunts)
	_, err = merkle.ComputeSummaryRoot(changed, nil)
	require.ErrorIs(t, err, merkle.ErrInvalidProof)
	got, err = merkle.ComputeSummaryRoot(alone, nil)
	require.NoError(t, err)
	require.Equal(t, aloneRoot, got)

	_, err = merkle.VerifyVoteRoot(root, rewardsRoot, summary, aunts[:1])
	require.ErrorIs(t, err, merkle.ErrInvalidProof)

	// Swapping the roots in the join is not the same root.
	require.NotEqual(t, merkle.Join(rewardsRoot, summaryRoot), root)

	_, _, err = merkletest.SummaryTree(summary, extra[:2])
	require.Error(t, err, "the leaves must number summary_leaf_count")
}

// AuntCount must agree with the proofs CometBFT builds, for every position of
// every tree size up to 70, which covers powers of two and both sides of
// them.
func TestAuntCountMatchesBuiltProofs(t *testing.T) {
	require.Equal(t, 0, merkle.AuntCount(0, 1))
	require.Equal(t, 0, merkle.AuntCount(5, 5), "outside the tree")
	require.Equal(t, 0, merkle.AuntCount(0, 0))
	for n := 1; n <= 70; n++ {
		leaves := make([][]byte, n)
		for i := range leaves {
			leaves[i] = []byte{byte(i), byte(n)}
		}
		_, proofs := merkletest.SubtreeProofs(leaves)
		for i, aunts := range proofs {
			require.Equal(t, len(aunts), merkle.AuntCount(uint64(i), uint64(n)), "position %d of %d", i, n)
		}
	}
}

// MaxAuntCount is the deepest leaf's aunt count: the most over every
// position, from built proofs and from AuntCount, and ceil(log2(n)) at and
// around powers of two up to the largest tree a proof is checked for.
func TestMaxAuntCount(t *testing.T) {
	require.Equal(t, 0, merkle.MaxAuntCount(0))
	require.Equal(t, 0, merkle.MaxAuntCount(1))
	for n := 1; n <= 300; n++ {
		most := 0
		for i := 0; i < n; i++ {
			most = max(most, merkle.AuntCount(uint64(i), uint64(n)))
		}
		require.Equal(t, most, merkle.MaxAuntCount(uint64(n)), "n %d", n)
		if n <= 70 {
			leaves := make([][]byte, n)
			for i := range leaves {
				leaves[i] = []byte{byte(i), byte(n)}
			}
			_, proofs := merkletest.SubtreeProofs(leaves)
			built := 0
			for _, aunts := range proofs {
				built = max(built, len(aunts))
			}
			require.Equal(t, built, merkle.MaxAuntCount(uint64(n)), "built, n %d", n)
		}
	}
	for d := 1; d <= 62; d++ {
		p := uint64(1) << d
		require.Equal(t, d, merkle.MaxAuntCount(p), "2^%d", d)
		require.Equal(t, d+1, merkle.MaxAuntCount(p+1), "2^%d + 1", d)
		if d > 1 {
			require.Equal(t, d, merkle.MaxAuntCount(p-1), "2^%d - 1", d)
		}
	}
	require.Equal(t, 63, merkle.MaxAuntCount(merkle.MaxProofLeaves))
	require.Equal(t, uint64(1<<63-1), uint64(merkle.MaxProofLeaves))

	// A proof of the largest tree is evaluated; one of a larger tree is not.
	leaf := merkle.RewardLeaf{Index: 0, Amount: big.NewInt(1)}
	err := merkle.VerifyRewardProof(merkle.Word{}, merkle.MaxProofLeaves, leaf, make([]merkle.Word, 63))
	require.ErrorIs(t, err, merkle.ErrInvalidProof)
	require.ErrorContains(t, err, "give root", "evaluated, wrong root")
	err = merkle.VerifyRewardProof(merkle.Word{}, merkle.MaxProofLeaves+1, leaf, make([]merkle.Word, 63))
	require.ErrorIs(t, err, merkle.ErrInvalidProof)
	require.ErrorContains(t, err, "total", "not evaluated")
}

// A proof with too few or too many aunts is rejected by this package's own
// length check, on the claim path and on the vote path, whatever the tree
// library would have done with it.
func TestWrongAuntCountIsRejected(t *testing.T) {
	leaves := make([]merkle.RewardLeaf, 5)
	for i := range leaves {
		leaves[i] = merkle.RewardLeaf{Index: uint64(i), Amount: big.NewInt(int64(i + 1))}
	}
	rewardsRoot, proofs, err := merkletest.RewardsTree(leaves)
	require.NoError(t, err)
	for i, l := range leaves {
		require.NoError(t, merkle.VerifyRewardProof(rewardsRoot, 5, l, proofs[i]))
		require.ErrorIs(t, merkle.VerifyRewardProof(rewardsRoot, 5, l, proofs[i][:len(proofs[i])-1]), merkle.ErrInvalidProof, "one aunt short, leaf %d", i)
		require.ErrorIs(t, merkle.VerifyRewardProof(rewardsRoot, 5, l, append(append([]merkle.Word{}, proofs[i]...), merkle.Word{1})), merkle.ErrInvalidProof, "one aunt extra, leaf %d", i)
		require.ErrorIs(t, merkle.VerifyRewardProof(rewardsRoot, 5, l, nil), merkle.ErrInvalidProof, "no aunts, leaf %d", i)
	}
	// A single-leaf tree takes no aunts.
	one := merkle.RewardLeaf{Index: 0, Amount: big.NewInt(9)}
	oneRoot, oneProofs, err := merkletest.RewardsTree([]merkle.RewardLeaf{one})
	require.NoError(t, err)
	require.Empty(t, oneProofs[0])
	require.NoError(t, merkle.VerifyRewardProof(oneRoot, 1, one, nil))
	require.ErrorIs(t, merkle.VerifyRewardProof(oneRoot, 1, one, []merkle.Word{{1}}), merkle.ErrInvalidProof)

	summary := merkle.SummaryLeaf{TreeFormatVersion: 1, RewardCount: 5, RewardTotal: big.NewInt(15), SummaryLeafCount: 3}
	summaryRoot, aunts, err := merkletest.SummaryTree(summary, [][]byte{{1}, {2}})
	require.NoError(t, err)
	got, err := merkle.ComputeSummaryRoot(summary, aunts)
	require.NoError(t, err)
	require.Equal(t, summaryRoot, got)
	_, err = merkle.ComputeSummaryRoot(summary, aunts[:len(aunts)-1])
	require.ErrorIs(t, err, merkle.ErrInvalidProof)
	_, err = merkle.ComputeSummaryRoot(summary, append(append([]merkle.Word{}, aunts...), merkle.Word{}))
	require.ErrorIs(t, err, merkle.ErrInvalidProof)
	// A vote cannot pass with a short proof by naming the root a zero
	// summary root would give.
	short := aunts[:len(aunts)-1]
	_, err = merkle.VerifyVoteRoot(merkle.Join(merkle.ZeroWord, rewardsRoot), rewardsRoot, summary, short)
	require.ErrorIs(t, err, merkle.ErrInvalidProof)
}
