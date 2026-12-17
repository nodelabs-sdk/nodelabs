package merkle

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"math/bits"

	cmtmerkle "github.com/cometbft/cometbft/crypto/merkle"
)

// JoinPrefix is the domain prefix of the join of the two subtrees. It is used
// only there: leaves use 0x00 and inner nodes 0x01 (RFC 6962).
const JoinPrefix byte = 0x02

// LeafHash returns SHA-256(0x00 ‖ leaf), the hash a leaf contributes to its
// subtree.
func LeafHash(leaf []byte) Word {
	h := sha256.New()
	h.Write([]byte{0x00})
	h.Write(leaf)
	var w Word
	h.Sum(w[:0])
	return w
}

// Join returns SHA-256(0x02 ‖ summaryRoot ‖ rewardsRoot), a distribution's
// root (D-71).
func Join(summaryRoot, rewardsRoot Word) Word {
	var buf [1 + 2*WordSize]byte
	buf[0] = JoinPrefix
	copy(buf[1:], summaryRoot[:])
	copy(buf[1+WordSize:], rewardsRoot[:])
	return sha256.Sum256(buf[:])
}

// VerifyRewardProof checks that leaf is in the rewards subtree whose root is
// rewardsRoot and whose size is rewardCount (D-75).
//
// The position is the leaf's own Index field and the tree size is rewardCount,
// the count the caller stored at approval; the proof supplies only the aunts.
// So a leaf replayed at another position (forged-proof case E), a proof for a smaller tree
// (case B), and an inner node passed off as a leaf (case A) all fail: the leaf
// is hashed here from its fields with the 0x00 prefix and leaf type 1, and the
// number of aunts must be exactly the one (Index, rewardCount) requires.
// Claims are checked against the rewards root, never the joined root (case D).
func VerifyRewardProof(rewardsRoot Word, rewardCount uint64, leaf RewardLeaf, aunts []Word) error {
	if rewardCount == 0 {
		return fmt.Errorf("%w: the rewards subtree is empty", ErrIndexOutOfRange)
	}
	if leaf.Index >= rewardCount {
		return fmt.Errorf("%w: index %d, reward count %d", ErrIndexOutOfRange, leaf.Index, rewardCount)
	}
	encoded, err := leaf.Encode()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidProof, err)
	}
	root, err := rootFromProof(leaf.Index, rewardCount, encoded, aunts)
	if err != nil {
		return err
	}
	if root != rewardsRoot {
		return fmt.Errorf("%w: the leaf and its proof hashes give root %s, not %s", ErrInvalidProof, root, rewardsRoot)
	}
	return nil
}

// ComputeSummaryRoot returns the summary-subtree root that the distribution
// summary leaf and its aunts produce, with the leaf at position 0 of a
// subtree of SummaryLeafCount leaves. A summary leaf count of 0, or above
// MaxProofLeaves, and a wrong number of aunts for the subtree's size are
// ErrInvalidProof; a tree format version this code does not support is
// ErrUnsupportedFormatVersion.
func ComputeSummaryRoot(summary SummaryLeaf, aunts []Word) (Word, error) {
	if summary.SummaryLeafCount == 0 {
		return Word{}, fmt.Errorf("%w: summary leaf count is 0; the summary subtree holds at least the distribution summary", ErrInvalidProof)
	}
	encoded, err := summary.Encode()
	if errors.Is(err, ErrUnsupportedFormatVersion) {
		return Word{}, err
	}
	if err != nil {
		return Word{}, fmt.Errorf("%w: %v", ErrInvalidProof, err)
	}
	return rootFromProof(0, summary.SummaryLeafCount, encoded, aunts)
}

// VerifyVoteRoot checks a vote's root (the vote handler's root check, D-21): the summary
// leaf and its aunts give a summary root, and Join(summaryRoot, rewardsRoot)
// must equal root. It returns the summary root, which approval stores. A bad
// proof is ErrInvalidProof; a join that differs from root is ErrRootMismatch.
func VerifyVoteRoot(root, rewardsRoot Word, summary SummaryLeaf, aunts []Word) (Word, error) {
	summaryRoot, err := ComputeSummaryRoot(summary, aunts)
	if err != nil {
		return Word{}, err
	}
	if Join(summaryRoot, rewardsRoot) != root {
		return Word{}, fmt.Errorf("%w: join of summary root %s and rewards root %s is not %s",
			ErrRootMismatch, summaryRoot, rewardsRoot, root)
	}
	return summaryRoot, nil
}

// MaxProofLeaves is the largest subtree a proof is evaluated for: CometBFT's
// proof holds the leaf's position and the subtree's size as int64.
const MaxProofLeaves = math.MaxInt64

// MaxAuntCount returns the most aunts a proof of any leaf of a subtree of
// total leaves has: in the RFC 6962 tree the first leaf is among the
// deepest, since the left part of every split is a full tree at least as
// deep as the right, so it is AuntCount(0, total), ceil(log2(total)). It is
// 0 for an empty or single-leaf tree. Proofs of a subtree larger than
// MaxProofLeaves are not evaluated at all.
func MaxAuntCount(total uint64) int { return AuntCount(0, total) }

// rootFromProof returns the subtree root that leaf, at position index of a
// subtree of total leaves, produces with the given aunts. It is the one place
// proofs are evaluated: a claim compares the result with the stored rewards
// root, a vote joins it with the rewards root.
//
// The number of aunts is checked here against the number (index, total)
// requires, before CometBFT sees the proof, so a proof of the wrong length is
// an error this package raises, not one that depends on how the library
// reports it.
func rootFromProof(index, total uint64, leaf []byte, aunts []Word) (Word, error) {
	if total == 0 || total > MaxProofLeaves || index >= total {
		return Word{}, fmt.Errorf("%w: index %d, total %d", ErrInvalidProof, index, total)
	}
	if want := AuntCount(index, total); len(aunts) != want {
		return Word{}, fmt.Errorf("%w: %d proof hashes given, position %d of %d needs %d", ErrInvalidProof, len(aunts), index, total, want)
	}
	leafHash := LeafHash(leaf)
	p := &cmtmerkle.Proof{
		Total:    int64(total),
		Index:    int64(index),
		LeafHash: leafHash[:],
		Aunts:    make([][]byte, len(aunts)),
	}
	for i := range aunts {
		// A view of the caller's word, not a copy: the proof is only read.
		p.Aunts[i] = aunts[i][:]
	}
	return computeRoot(p)
}

// AuntCount returns the number of aunts a proof for position index of a
// subtree of total leaves has: the depth of that leaf in the RFC 6962 tree,
// which splits at the largest power of two below the leaf count. It is 0 for
// a single-leaf tree and for an index outside the tree.
func AuntCount(index, total uint64) int {
	if index >= total {
		return 0
	}
	n := 0
	for total > 1 {
		split := uint64(1) << (bits.Len64(total-1) - 1)
		if index < split {
			total = split
		} else {
			index -= split
			total -= split
		}
		n++
	}
	return n
}

// computeRoot recomputes the root from a proof. CometBFT's ComputeRootHash
// panics on a proof it cannot evaluate; rootFromProof has already ruled that
// out, so the recover and the length check are a second line of defence
// against a library whose behaviour changes: neither a panic nor an empty
// result can pass as a root.
func computeRoot(p *cmtmerkle.Proof) (root Word, err error) {
	defer func() {
		if r := recover(); r != nil {
			root, err = Word{}, fmt.Errorf("%w: %v", ErrInvalidProof, r)
		}
	}()
	b := p.ComputeRootHash()
	if len(b) != WordSize {
		return Word{}, fmt.Errorf("%w: computed root is %d bytes, want %d", ErrInvalidProof, len(b), WordSize)
	}
	copy(root[:], b)
	return root, nil
}
