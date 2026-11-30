package merkle

import (
	"crypto/sha256"
	"fmt"
	"math"

	cmtmerkle "github.com/cometbft/cometbft/crypto/merkle"
)

// JoinPrefix is the domain prefix of the join of the two subtrees. It is used
// only there: leaves use 0x00 and inner nodes 0x01 (RFC 6962).
const JoinPrefix byte = 0x02

// SubtreeRoot returns the RFC 6962 root of the given leaf bytes, built by
// CometBFT's crypto/merkle. An empty list gives SHA-256 of the empty string
// (DV2.R246 AC1).
func SubtreeRoot(leaves [][]byte) Word {
	var w Word
	copy(w[:], cmtmerkle.HashFromByteSlices(leaves))
	return w
}

// LeafHash returns SHA-256(0x00 ‖ leaf), the hash a leaf contributes to its
// subtree.
func LeafHash(leaf []byte) Word {
	h := sha256.New()
	h.Write([]byte{0x00})
	h.Write(leaf)
	var w Word
	copy(w[:], h.Sum(nil))
	return w
}

// InnerHash returns SHA-256(0x01 ‖ left ‖ right).
func InnerHash(left, right Word) Word {
	h := sha256.New()
	h.Write([]byte{0x01})
	h.Write(left[:])
	h.Write(right[:])
	var w Word
	copy(w[:], h.Sum(nil))
	return w
}

// Join returns SHA-256(0x02 ‖ summaryRoot ‖ rewardsRoot), a distribution's
// root (DV2.R247).
func Join(summaryRoot, rewardsRoot Word) Word {
	h := sha256.New()
	h.Write([]byte{JoinPrefix})
	h.Write(summaryRoot[:])
	h.Write(rewardsRoot[:])
	var w Word
	copy(w[:], h.Sum(nil))
	return w
}

// SubtreeProofs returns the root of the given leaf bytes and, for each leaf,
// its aunts: the sibling hashes from the leaf's level up to the root's child,
// as CometBFT orders them. An empty list has no proofs.
func SubtreeProofs(leaves [][]byte) (Word, [][]Word) {
	rootBytes, proofs := cmtmerkle.ProofsFromByteSlices(leaves)
	var root Word
	copy(root[:], rootBytes)
	out := make([][]Word, len(proofs))
	for i, p := range proofs {
		aunts := make([]Word, len(p.Aunts))
		for j, a := range p.Aunts {
			copy(aunts[j][:], a)
		}
		out[i] = aunts
	}
	return root, out
}

// RewardsTree encodes reward leaves and returns the rewards subtree root and
// every leaf's aunts. Each leaf's Index must equal its position, as the
// verifier requires.
func RewardsTree(leaves []RewardLeaf) (Word, [][]Word, error) {
	encoded := make([][]byte, len(leaves))
	for i, l := range leaves {
		if l.Index != uint64(i) {
			return Word{}, nil, fmt.Errorf("%w: leaf at position %d has index %d", ErrIndexMismatch, i, l.Index)
		}
		b, err := l.Encode()
		if err != nil {
			return Word{}, nil, fmt.Errorf("reward leaf %d: %w", i, err)
		}
		encoded[i] = b
	}
	root, proofs := SubtreeProofs(encoded)
	return root, proofs, nil
}

// SummaryTree builds the summary subtree: the main summary leaf at position 0,
// then the extra leaves. len(extra) must equal summary.ExtraLeafCount. It
// returns the summary root and the main summary leaf's aunts.
func SummaryTree(summary SummaryLeaf, extra [][]byte) (Word, []Word, error) {
	if uint64(len(extra)) != summary.ExtraLeafCount {
		return Word{}, nil, fmt.Errorf("%w: %d extra leaves given, summary says %d", ErrValueOutOfRange, len(extra), summary.ExtraLeafCount)
	}
	main, err := summary.Encode()
	if err != nil {
		return Word{}, nil, err
	}
	leaves := make([][]byte, 0, 1+len(extra))
	leaves = append(leaves, main)
	leaves = append(leaves, extra...)
	root, proofs := SubtreeProofs(leaves)
	return root, proofs[0], nil
}

// VerifyRewardProof checks that leaf is in the rewards subtree whose root is
// rewardsRoot and whose size is rewardCount (DV2.R191).
//
// The position is the leaf's own Index field and the tree size is rewardCount,
// the count the caller stored at approval; the proof supplies only the aunts.
// So a leaf replayed at another position (S-17 E), a proof for a smaller tree
// (S-17 B), and an inner node passed off as a leaf (S-17 A) all fail: the leaf
// is hashed here from its fields with the 0x00 prefix and leaf type 1, and the
// number of aunts must be exactly the one (Index, rewardCount) requires.
// Claims are checked against the rewards root, never the joined root (S-17 D).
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
	return verify(rewardsRoot, leaf.Index, rewardCount, encoded, aunts)
}

// ComputeSummaryRoot returns the summary-subtree root that the main summary
// leaf and its aunts produce, with the leaf at position 0 of a subtree of
// 1 + ExtraLeafCount leaves. A wrong number of aunts for that size is
// ErrInvalidProof.
func ComputeSummaryRoot(summary SummaryLeaf, aunts []Word) (Word, error) {
	if summary.ExtraLeafCount > math.MaxInt64-1 {
		return Word{}, fmt.Errorf("%w: extra leaf count %d too large", ErrInvalidProof, summary.ExtraLeafCount)
	}
	encoded, err := summary.Encode()
	if err != nil {
		return Word{}, fmt.Errorf("%w: %v", ErrInvalidProof, err)
	}
	proof, err := newProof(0, summary.ExtraLeafCount+1, LeafHash(encoded), aunts)
	if err != nil {
		return Word{}, err
	}
	root, err := computeRoot(proof)
	if err != nil {
		return Word{}, err
	}
	return root, nil
}

// VerifyVoteRoot checks a vote's root (DV2.R102 steps 2 and 3): the summary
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

func verify(root Word, index, total uint64, leaf []byte, aunts []Word) error {
	proof, err := newProof(index, total, LeafHash(leaf), aunts)
	if err != nil {
		return err
	}
	if err := proof.Verify(root[:], leaf); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidProof, err)
	}
	return nil
}

func newProof(index, total uint64, leafHash Word, aunts []Word) (*cmtmerkle.Proof, error) {
	if total == 0 || total > math.MaxInt64 || index >= total {
		return nil, fmt.Errorf("%w: index %d, total %d", ErrInvalidProof, index, total)
	}
	p := &cmtmerkle.Proof{
		Total:    int64(total),
		Index:    int64(index),
		LeafHash: leafHash.Bytes(),
		Aunts:    make([][]byte, len(aunts)),
	}
	for i, a := range aunts {
		p.Aunts[i] = a.Bytes()
	}
	if err := p.ValidateBasic(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidProof, err)
	}
	return p, nil
}

// computeRoot recomputes the root from a proof, turning CometBFT's panic on a
// malformed proof into an error.
func computeRoot(p *cmtmerkle.Proof) (root Word, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%w: %v", ErrInvalidProof, r)
		}
	}()
	copy(root[:], p.ComputeRootHash())
	return root, nil
}
