package merkle

import (
	"crypto/sha256"
	"fmt"
	"math/big"
	"sort"
)

// Leaf types (D-172). The first field of every leaf holds only its type, in
// byte 31; bytes 0 to 30 are reserved and zero. The types and their place
// are permanent: no later format version changes them. Types 3 and above
// are reserved for later versions; version 1 builds and reads none.
// LeafTypeCommitment names type 3, which the design no longer gives to any
// leaf: it is kept so that the number stays taken.
const (
	LeafTypeReward     uint8 = 1
	LeafTypeSummary    uint8 = 2
	LeafTypeCommitment uint8 = 3
)

// TreeFormatVersion1 is SDK Tree Format version 1, the format this package
// builds and checks: the 9-field reward leaf and the 12-field distribution
// summary leaf below.
const TreeFormatVersion1 uint32 = 1

// SupportedFormatVersions are the SDK Tree Format versions this code
// supports: the one list the module consults. Which version a date uses is
// set by each network's code (D-173), and the version a tree uses is stated
// once, in its distribution summary leaf (D-172). A version not listed here
// fails the votes and claims that need it, never the node's start-up
// (D-151). Only tests change this list.
var SupportedFormatVersions = []uint32{TreeFormatVersion1}

// IsSupportedFormat reports whether v is one of SupportedFormatVersions.
// Version 0 is never supported.
func IsSupportedFormat(v uint32) bool {
	if v == 0 {
		return false
	}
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

// DenomWord encodes a reward denomination as the summary leaf's field at
// offset 224: its UTF-8 bytes, right-padded with zeros to 32 bytes. A
// denomination longer than 32 bytes is ErrValueOutOfRange.
func DenomWord(denom string) (Word, error) {
	var w Word
	if len(denom) > MaxDenomBytes {
		return w, fmt.Errorf("%w: reward denomination is %d bytes, more than %d", ErrValueOutOfRange, len(denom), MaxDenomBytes)
	}
	copy(w[:], denom)
	return w, nil
}

// RewardLeaf holds the fields of a reward leaf (D-172, D-75; Tree Format
// section 4), in SDK Tree Format version 1. The leaf type is not a field:
// Encode always writes leaf type 1, so a reward leaf can never be built with
// the summary leaf's type (forged-proof case C). A reward leaf carries no
// format version: the tree's version is stated once, in its summary leaf
// (D-172), and a caller checks that it is supported (IsSupportedFormat)
// before it builds a leaf for that tree.
type RewardLeaf struct {
	// ChainIDHash is SHA-256 of the UTF-8 chain ID.
	ChainIDHash Word
	// DistributionTypeID is the distribution type ID as TypeIDWord encodes
	// it.
	DistributionTypeID Word
	// Day is the Unix day number of the distribution's date.
	Day uint64
	// Index is the leaf's position in the rewards subtree. Verification uses
	// it as the proof position.
	Index uint64
	// Recipient is the recipient's raw address bytes, left-padded.
	Recipient Word
	// RewardTypeID is the reward type ID as TypeIDWord encodes it.
	RewardTypeID Word
	// Amount is the reward in base units. It must be non-negative and below
	// 2^256.
	Amount *big.Int
	// AttributesHash is AttributesHash of the reward's attribute values in
	// the order of its reward type's attribute fields: ZeroWord when no field
	// has a value or there are none (Tree Format 4.1, D-186).
	AttributesHash Word
}

// Encode returns the 288 leaf bytes.
func (l RewardLeaf) Encode() ([]byte, error) {
	amount, err := Uint256Word(l.Amount)
	if err != nil {
		return nil, fmt.Errorf("reward leaf amount: %w", err)
	}
	words := [RewardLeafFields]Word{
		LeafTypeWord(LeafTypeReward),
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

// SummaryLeaf holds the fields of the distribution summary leaf (D-76,
// D-146, D-172; Tree Format section 5), in the leaf's order. The leaf type
// is not a field: Encode always writes leaf type 2.
type SummaryLeaf struct {
	// TreeFormat is the SDK Tree Format version of the whole tree,
	// always the second field (D-172). Encode refuses a version this code
	// does not support (ErrUnsupportedTreeFormat).
	TreeFormat uint32
	// ChainIDHash is SHA-256 of the UTF-8 chain ID.
	ChainIDHash Word
	// DistributionTypeID is the distribution type ID as TypeIDWord encodes
	// it.
	DistributionTypeID Word
	// Day is the Unix day number of the distribution's date.
	Day uint64
	// Algorithm is the number of the algorithm the tree was calculated with.
	Algorithm uint64
	// SnapshotHeight is the height the tree was calculated at.
	SnapshotHeight uint64
	// RewardDenom is the reward denomination as DenomWord encodes it.
	RewardDenom Word
	// RewardCount is R, the number of reward leaves.
	RewardCount uint64
	// RewardTotal is the sum of every reward leaf's amount, in base units.
	RewardTotal *big.Int
	// RewardTypeTotalsHash is RewardTypeTotalsHash of the summary's totals
	// per reward type.
	RewardTypeTotalsHash Word
	// SummaryLeafCount is the number of leaves in the summary subtree, this
	// one included, so at least 1. The distribution summary is at position 0.
	SummaryLeafCount uint64
}

// Encode returns the 384 leaf bytes, at the offsets of Tree Format section
// 5: 0 leaf type, 32 SDK Tree Format version, 64 chain ID hash, 96
// distribution type ID, 128 date, 160 algorithm, 192 snapshot
// height, 224 reward denomination, 256 reward count, 288 reward total, 320
// reward-type totals hash, 352 summary leaf count. A tree format version
// this code does not support is ErrUnsupportedTreeFormat: this package
// knows one layout, and would otherwise write another version's number on
// it.
func (l SummaryLeaf) Encode() ([]byte, error) {
	if !IsSupportedFormat(l.TreeFormat) {
		return nil, fmt.Errorf("%w: summary leaf states version %d", ErrUnsupportedTreeFormat, l.TreeFormat)
	}
	total, err := Uint256Word(l.RewardTotal)
	if err != nil {
		return nil, fmt.Errorf("summary leaf reward total: %w", err)
	}
	words := [SummaryLeafFields]Word{
		LeafTypeWord(LeafTypeSummary),
		Uint64Word(uint64(l.TreeFormat)),
		l.ChainIDHash,
		l.DistributionTypeID,
		Uint64Word(l.Day),
		Uint64Word(l.Algorithm),
		Uint64Word(l.SnapshotHeight),
		l.RewardDenom,
		Uint64Word(l.RewardCount),
		total,
		l.RewardTypeTotalsHash,
		Uint64Word(l.SummaryLeafCount),
	}
	return concatWords(words[:]), nil
}

// AttributesHash returns the reward leaf's attributes hash (field 9; Tree
// Format section 4.1, D-186). values are the reward's attribute values, each
// already encoded as a 32-byte field, in the order of its reward type's
// attribute fields; nil is a field with no value, which only an optional
// field may have (D-185). Each value is hashed on its own, SHA-256 of its 32
// bytes, and a field with no value contributes 32 zero bytes instead; the
// results are concatenated in field order with nothing between them, and
// the attributes hash is SHA-256 of the concatenation. If no field has a
// value, or there are no fields, it is ZeroWord and nothing is hashed.
//
// No value and zero are different: no value is 32 zero bytes, while zero
// contributes SHA-256 of 32 zero bytes. No SHA-256 output is known to be all
// zeros, so the two cannot be confused.
func AttributesHash(values []*Word) Word {
	buf := make([]byte, 0, len(values)*WordSize)
	anyValue := false
	for _, v := range values {
		if v == nil {
			buf = append(buf, ZeroWord[:]...)
			continue
		}
		anyValue = true
		h := sha256.Sum256(v[:])
		buf = append(buf, h[:]...)
	}
	if !anyValue {
		return ZeroWord
	}
	return sha256.Sum256(buf)
}

// RewardTypeTotal is one entry of a summary's reward-type totals as the
// summary hash reads it, with a big.Int amount. It is not the stored and
// sent types.RewardTypeTotal (the proto message distro.v2.RewardTypeTotal,
// with a math.Int amount), which a vote's summary is turned into this from.
type RewardTypeTotal struct {
	// RewardTypeID is the reward type ID as its UTF-8 string, not encoded:
	// the totals are sorted by it, and the pair holds its TypeIDWord.
	RewardTypeID string
	// Amount is the total for that reward type, in base units.
	Amount *big.Int
}

// RewardTypeTotalsHash returns the summary leaf's reward-type totals hash
// (Tree Format section 5, D-76, FB-4): SHA-256 of one 64-byte pair per
// reward type, the encoded reward type ID (TypeIDWord: plain text up to 32
// bytes, SHA-256 above) ‖ uint256 amount, concatenated in
// ascending byte order of the reward type ID strings (their UTF-8 bytes,
// compared as unsigned bytes, a shorter string before a longer one it
// starts); or ZeroWord when there are none.
//
// The input may be in any order; the same set of totals always gives the
// same hash. A reward type listed twice is rejected with
// ErrDuplicateRewardType. The input slice is not modified.
func RewardTypeTotalsHash(totals []RewardTypeTotal) (Word, error) {
	if len(totals) == 0 {
		return ZeroWord, nil
	}
	sorted := make([]RewardTypeTotal, len(totals))
	copy(sorted, totals)
	// Go compares strings by their bytes, as unsigned values.
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].RewardTypeID < sorted[j].RewardTypeID })

	buf := make([]byte, 0, len(sorted)*2*WordSize)
	for i, t := range sorted {
		if i > 0 && sorted[i-1].RewardTypeID == t.RewardTypeID {
			return ZeroWord, fmt.Errorf("%w: %q", ErrDuplicateRewardType, t.RewardTypeID)
		}
		amount, err := Uint256Word(t.Amount)
		if err != nil {
			return ZeroWord, fmt.Errorf("reward type %q total: %w", t.RewardTypeID, err)
		}
		id := TypeIDWord(t.RewardTypeID)
		buf = append(buf, id[:]...)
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
