// Package merkletest builds distro trees for tests and tools.
//
// The chain only ever verifies: it checks a vote's summary proof and a
// claim's reward proof against roots that apps computed off chain. Nothing in
// consensus builds a tree, so the builders live here, outside package merkle,
// and that package stays verify-only. Module tests that need a real root or
// proof import this package.
package merkletest

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	cmtmerkle "github.com/cometbft/cometbft/crypto/merkle"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// ErrIndexMismatch is returned when a tree is built from reward leaves whose
// index fields do not equal their positions.
var ErrIndexMismatch = errors.New("reward leaf index does not match its position")

// SubtreeRoot returns the RFC 6962 root of the given leaf bytes, built by
// CometBFT's crypto/merkle. An empty list gives SHA-256 of the empty string
// (D-71).
func SubtreeRoot(leaves [][]byte) merkle.Word {
	var w merkle.Word
	copy(w[:], cmtmerkle.HashFromByteSlices(leaves))
	return w
}

// SubtreeProofs returns the root of the given leaf bytes and, for each leaf,
// its aunts: the sibling hashes from the leaf's level up to the root's child,
// as CometBFT orders them. An empty list has no proofs.
func SubtreeProofs(leaves [][]byte) (merkle.Word, [][]merkle.Word) {
	rootBytes, proofs := cmtmerkle.ProofsFromByteSlices(leaves)
	var root merkle.Word
	copy(root[:], rootBytes)
	out := make([][]merkle.Word, len(proofs))
	for i, p := range proofs {
		aunts := make([]merkle.Word, len(p.Aunts))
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
func RewardsTree(leaves []merkle.RewardLeaf) (merkle.Word, [][]merkle.Word, error) {
	encoded := make([][]byte, len(leaves))
	for i, l := range leaves {
		if l.Index != uint64(i) {
			return merkle.Word{}, nil, fmt.Errorf("%w: leaf at position %d has index %d", ErrIndexMismatch, i, l.Index)
		}
		b, err := l.Encode()
		if err != nil {
			return merkle.Word{}, nil, fmt.Errorf("reward leaf %d: %w", i, err)
		}
		encoded[i] = b
	}
	root, proofs := SubtreeProofs(encoded)
	return root, proofs, nil
}

// SummaryTree builds the summary subtree: the distribution summary leaf at
// position 0, then the further summary leaves. 1 + len(extra) must equal
// summary.SummaryLeafCount. It returns the summary root and the distribution
// summary leaf's aunts.
func SummaryTree(summary merkle.SummaryLeaf, extra [][]byte) (merkle.Word, []merkle.Word, error) {
	if uint64(len(extra))+1 != summary.SummaryLeafCount {
		return merkle.Word{}, nil, fmt.Errorf("%d summary leaves given, the summary says %d", len(extra)+1, summary.SummaryLeafCount)
	}
	main, err := summary.Encode()
	if err != nil {
		return merkle.Word{}, nil, err
	}
	leaves := make([][]byte, 0, 1+len(extra))
	leaves = append(leaves, main)
	leaves = append(leaves, extra...)
	root, proofs := SubtreeProofs(leaves)
	return root, proofs[0], nil
}

// InnerHash returns SHA-256(0x01 ‖ left ‖ right), the hash of an inner node.
// Tests use it to build forged proofs by hand.
func InnerHash(left, right merkle.Word) merkle.Word {
	var buf [1 + 2*merkle.WordSize]byte
	buf[0] = 0x01
	copy(buf[1:], left[:])
	copy(buf[1+merkle.WordSize:], right[:])
	return sha256.Sum256(buf[:])
}

// WordFromHex decodes a 64-character hex string (an optional 0x prefix is
// allowed) into a word.
func WordFromHex(s string) (merkle.Word, error) {
	if len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s = s[2:]
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return merkle.Word{}, fmt.Errorf("%w: %v", merkle.ErrInvalidWord, err)
	}
	return merkle.WordFromBytes(b)
}
