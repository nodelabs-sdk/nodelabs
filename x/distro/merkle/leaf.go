package merkle

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math/big"
	"sort"
)

// Leaf types and format version (D-74). Types 3 and above are reserved.
// FormatVersion is the only tree format version this package builds: format
// version 1, whose main summary leaf has 12 fields (D-146).
const (
	LeafTypeReward  uint8 = 1
	LeafTypeSummary uint8 = 2
	FormatVersion   uint8 = 1
)

// SupportedFormatVersions are the tree format versions this package can
// build and check. An algorithm version names one of them (D-147); a node
// whose state holds an algorithm version naming another does not start.
var SupportedFormatVersions = []uint32{uint32(FormatVersion)}

// IsSupportedFormat reports whether v is one of SupportedFormatVersions.
func IsSupportedFormat(v uint32) bool {
	for _, s := range SupportedFormatVersions {
		if s == v {
			return true
		}
	}
	return false
}

// Leaf sizes in bytes: 9 and 12 fields of 32 bytes.
const (
	RewardLeafFields  = 9
	SummaryLeafFields = 12
	RewardLeafSize    = RewardLeafFields * WordSize  // 288
	SummaryLeafSize   = SummaryLeafFields * WordSize // 384
)

// MaxDenomBytes is the longest reward denomination a summary leaf holds as
// text. The Tree format hashes a longer one; this package, like the module,
// supports only denominations of at most 32 bytes for now (D-146).
const MaxDenomBytes = WordSize

// DenomWord encodes a reward denomination as the summary leaf's twelfth
// field: its UTF-8 bytes, right-padded with zeros to 32 bytes. A
// denomination longer than 32 bytes is ErrValueOutOfRange.
func DenomWord(denom string) (Word, error) {
	var w Word
	if len(denom) > MaxDenomBytes {
		return w, fmt.Errorf("%w: reward denomination is %d bytes, more than %d", ErrValueOutOfRange, len(denom), MaxDenomBytes)
	}
	copy(w[:], denom)
	return w, nil
}

// RewardLeaf holds the fields of a reward leaf (D-74, D-75; Technical
// reference section 13.3). The leaf type and version are not fields: Encode always writes
// leaf type 1, format version 1, so a reward leaf can never be built with the
// summary leaf's type (forged-proof case C).
type RewardLeaf struct {
	// ChainIDHash is SHA-256 of the UTF-8 chain ID.
	ChainIDHash Word
	// DistributionTypeID is SHA-256 of the UTF-8 distribution type ID.
	DistributionTypeID Word
	// Day is the Unix day number of the distribution's date.
	Day uint64
	// Index is the leaf's position in the rewards subtree. Verification uses
	// it as the proof position.
	Index uint64
	// Recipient is the recipient's raw address bytes, left-padded.
	Recipient Word
	// RewardTypeID is SHA-256 of the UTF-8 reward type ID.
	RewardTypeID Word
	// Amount is the reward in base units. It must be non-negative and below
	// 2^256.
	Amount *big.Int
	// AttributesHash is AttributesHash of the reward type's attribute values in
	// registered order, or ZeroWord when there are none.
	AttributesHash Word
}

// Encode returns the 288 leaf bytes.
func (l RewardLeaf) Encode() ([]byte, error) {
	amount, err := Uint256Word(l.Amount)
	if err != nil {
		return nil, fmt.Errorf("reward leaf amount: %w", err)
	}
	words := [RewardLeafFields]Word{
		LeafTypeWord(LeafTypeReward, FormatVersion),
		l.ChainIDHash,
		l.DistributionTypeID,
		Uint64Word(l.Day),
		Uint64Word(l.Index),
		l.Recipient,
		l.RewardTypeID,
		amount,
		l.AttributesHash,
	}
	return concatWords(words[:]), nil
}

// SummaryLeaf holds the fields of the main summary leaf (D-76, D-146; Tree
// format section 5). Encode always writes leaf type 2, format version 1.
type SummaryLeaf struct {
	// ChainIDHash is SHA-256 of the UTF-8 chain ID.
	ChainIDHash Word
	// DistributionTypeID is SHA-256 of the UTF-8 distribution type ID.
	DistributionTypeID Word
	// Day is the Unix day number of the distribution's date.
	Day uint64
	// RewardCount is R, the number of reward leaves.
	RewardCount uint64
	// ExtraLeafCount is the number of summary-subtree leaves after the main
	// summary. The summary subtree has 1 + ExtraLeafCount leaves.
	ExtraLeafCount uint64
	// TotalAmount is the sum of every reward leaf's amount, in base units.
	TotalAmount *big.Int
	// RewardTypeTotalsHash is RewardTypeTotalsHash of the summary's totals
	// per reward type.
	RewardTypeTotalsHash Word
	// AlgorithmVersion is the algorithm version the tree was calculated with.
	AlgorithmVersion uint64
	// SnapshotHeight is the height the tree was calculated at.
	SnapshotHeight uint64
	// InputHash is the input-dataset hash.
	InputHash Word
	// RewardDenom is the reward denomination as DenomWord encodes it.
	RewardDenom Word
}

// Encode returns the 384 leaf bytes.
func (l SummaryLeaf) Encode() ([]byte, error) {
	total, err := Uint256Word(l.TotalAmount)
	if err != nil {
		return nil, fmt.Errorf("summary leaf total amount: %w", err)
	}
	words := [SummaryLeafFields]Word{
		LeafTypeWord(LeafTypeSummary, FormatVersion),
		l.ChainIDHash,
		l.DistributionTypeID,
		Uint64Word(l.Day),
		Uint64Word(l.RewardCount),
		Uint64Word(l.ExtraLeafCount),
		total,
		l.RewardTypeTotalsHash,
		Uint64Word(l.AlgorithmVersion),
		Uint64Word(l.SnapshotHeight),
		l.InputHash,
		l.RewardDenom,
	}
	return concatWords(words[:]), nil
}

// AttributesHash returns SHA-256 of the attribute values, each already encoded
// as a 32-byte field, concatenated in the reward type's registered order; or
// ZeroWord when there are no values (reward leaf field 9).
func AttributesHash(values []Word) Word {
	if len(values) == 0 {
		return ZeroWord
	}
	return sha256.Sum256(concatWords(values))
}

// RewardTypeTotal is one entry of a summary's reward-type totals.
type RewardTypeTotal struct {
	// RewardTypeID is SHA-256 of the UTF-8 reward type ID.
	RewardTypeID Word
	// Amount is the total for that reward type, in base units.
	Amount *big.Int
}

// RewardTypeTotalsHash returns the summary leaf's eighth field: SHA-256 over
// the (reward type ID ‖ uint256 amount) pairs, or ZeroWord when there are
// none (D-76).
//
// Sort rule (plan section 5.5, a working decision until the SDK team agrees):
// the pairs are sorted by the 32-byte reward type ID, compared as unsigned
// bytes, most significant byte first, in strictly ascending order. The input
// may be in any order; the same set of totals always gives the same hash. A
// reward type listed twice is rejected with ErrDuplicateRewardType. The input
// slice is not modified.
func RewardTypeTotalsHash(totals []RewardTypeTotal) (Word, error) {
	if len(totals) == 0 {
		return ZeroWord, nil
	}
	sorted := make([]RewardTypeTotal, len(totals))
	copy(sorted, totals)
	sort.Slice(sorted, func(i, j int) bool {
		return bytes.Compare(sorted[i].RewardTypeID[:], sorted[j].RewardTypeID[:]) < 0
	})

	buf := make([]byte, 0, len(sorted)*2*WordSize)
	for i, t := range sorted {
		if i > 0 && sorted[i-1].RewardTypeID == t.RewardTypeID {
			return ZeroWord, fmt.Errorf("%w: %s", ErrDuplicateRewardType, t.RewardTypeID)
		}
		amount, err := Uint256Word(t.Amount)
		if err != nil {
			return ZeroWord, fmt.Errorf("reward type %s total: %w", t.RewardTypeID, err)
		}
		buf = append(buf, t.RewardTypeID[:]...)
		buf = append(buf, amount[:]...)
	}
	return sha256.Sum256(buf), nil
}

func concatWords(words []Word) []byte {
	out := make([]byte, 0, len(words)*WordSize)
	for _, w := range words {
		out = append(out, w[:]...)
	}
	return out
}
