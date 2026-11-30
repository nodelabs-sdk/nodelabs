package merkle

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
)

// WordSize is the size in bytes of every leaf field (DV2.R248).
const WordSize = 32

// Word is one 32-byte leaf field, a hash, or a tree root.
type Word [WordSize]byte

// ZeroWord is the all-zero word, used for an absent metadata hash or an empty
// list of reward-type totals.
var ZeroWord Word

// Bytes returns the word as a fresh slice.
func (w Word) Bytes() []byte {
	out := make([]byte, WordSize)
	copy(out, w[:])
	return out
}

// Hex returns the word as lowercase hex without a prefix.
func (w Word) Hex() string { return hex.EncodeToString(w[:]) }

// String implements fmt.Stringer.
func (w Word) String() string { return w.Hex() }

// IsZero reports whether every byte of the word is zero.
func (w Word) IsZero() bool { return w == ZeroWord }

// WordFromBytes copies an exactly 32-byte slice into a word. It is the
// encoding of a bytes32 metadata value and of any hash or root received from
// outside.
func WordFromBytes(b []byte) (Word, error) {
	var w Word
	if len(b) != WordSize {
		return w, fmt.Errorf("%w: got %d bytes, want %d", ErrInvalidWord, len(b), WordSize)
	}
	copy(w[:], b)
	return w, nil
}

// WordFromHex decodes a 64-character hex string (an optional 0x prefix is
// allowed) into a word.
func WordFromHex(s string) (Word, error) {
	if len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s = s[2:]
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return Word{}, fmt.Errorf("%w: %v", ErrInvalidWord, err)
	}
	return WordFromBytes(b)
}

// Uint64Word encodes an unsigned integer as uint256, big-endian, left-padded
// with zeros.
func Uint64Word(v uint64) Word {
	var w Word
	for i := 0; i < 8; i++ {
		w[WordSize-1-i] = byte(v >> (8 * i))
	}
	return w
}

// maxUint256 is 2^256 - 1.
var maxUint256 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))

// Uint256Word encodes a non-negative integer below 2^256 as uint256,
// big-endian, left-padded with zeros. Amounts in base units are encoded this
// way.
func Uint256Word(v *big.Int) (Word, error) {
	var w Word
	if v == nil {
		return w, fmt.Errorf("%w: nil integer", ErrValueOutOfRange)
	}
	if v.Sign() < 0 {
		return w, fmt.Errorf("%w: negative integer %s", ErrValueOutOfRange, v)
	}
	if v.Cmp(maxUint256) > 0 {
		return w, fmt.Errorf("%w: integer exceeds 2^256-1", ErrValueOutOfRange)
	}
	v.FillBytes(w[:])
	return w, nil
}

// LeafTypeWord encodes a leaf's type and format version as
// uint256(leaf_type × 256 + format_version): byte 30 holds the type and byte
// 31 the version (Specification §13.2).
func LeafTypeWord(leafType, version uint8) Word {
	var w Word
	w[30] = leafType
	w[31] = version
	return w
}

// AddressWord encodes raw address bytes left-padded to 32 bytes. Cosmos
// account addresses are 20 or 32 bytes (DV2.R248 AC1); any length from 1 to 32
// is accepted, because the byte length is the address module's business, not
// the tree's. Decoding bech32 is the caller's job.
func AddressWord(addr []byte) (Word, error) {
	var w Word
	if len(addr) == 0 {
		return w, fmt.Errorf("%w: empty address", ErrInvalidWord)
	}
	if len(addr) > WordSize {
		return w, fmt.Errorf("%w: address of %d bytes exceeds %d", ErrInvalidWord, len(addr), WordSize)
	}
	copy(w[WordSize-len(addr):], addr)
	return w, nil
}

// HashBytes returns SHA-256 of b as a word. The chain ID hash and the
// distribution and reward type IDs in a leaf are HashBytes of the UTF-8
// string (DV2.R248, D-213); the caller converts the string to bytes.
func HashBytes(b []byte) Word {
	return sha256.Sum256(b)
}

// Errors returned by this package. They are plain Go errors; the keeper maps
// them onto the module's registered errors.
var (
	// ErrInvalidWord is returned for input that cannot be a 32-byte field.
	ErrInvalidWord = errors.New("invalid 32-byte field")
	// ErrValueOutOfRange is returned for an integer that does not fit its field.
	ErrValueOutOfRange = errors.New("value out of range")
	// ErrDuplicateRewardType is returned when a reward type appears more than
	// once in a summary's reward-type totals.
	ErrDuplicateRewardType = errors.New("duplicate reward type in reward-type totals")
	// ErrInvalidProof is returned when a proof does not verify, including a
	// wrong number of aunts for the (index, total) pair.
	ErrInvalidProof = errors.New("invalid merkle proof")
	// ErrIndexOutOfRange is returned when a reward leaf's index is not below
	// the stored reward count.
	ErrIndexOutOfRange = errors.New("leaf index out of range")
	// ErrRootMismatch is returned when SHA-256(0x02 ‖ summaryRoot ‖
	// rewardsRoot) is not the expected root.
	ErrRootMismatch = errors.New("root mismatch")
	// ErrIndexMismatch is returned when a tree is built from reward leaves
	// whose index fields do not equal their positions.
	ErrIndexMismatch = errors.New("reward leaf index does not match its position")
)
