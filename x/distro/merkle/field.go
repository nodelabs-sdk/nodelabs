package merkle

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
)

// WordSize is the size in bytes of every leaf field (D-172).
const WordSize = 32

// Word is one 32-byte leaf field, a hash, or a tree root.
type Word [WordSize]byte

// ZeroWord is the all-zero word, used for an absent attributes hash or an empty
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
// encoding of a bytes32 attribute value and of any hash or root received from
// outside.
func WordFromBytes(b []byte) (Word, error) {
	var w Word
	if len(b) != WordSize {
		return w, fmt.Errorf("%w: got %d bytes, want %d", ErrInvalidWord, len(b), WordSize)
	}
	copy(w[:], b)
	return w, nil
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

// LeafTypeWord encodes a leaf's first field, its type alone, as
// uint256(leaf_type): byte 31 holds the type and bytes 0 to 30 are reserved
// and zero (D-172; Tree Format section 3).
func LeafTypeWord(leafType uint8) Word {
	var w Word
	w[31] = leafType
	return w
}

// Address lengths a leaf accepts (Tree Format section 3).
const (
	AddressLength20 = 20
	AddressLength32 = WordSize
)

// AddressWord encodes raw address bytes left-padded to 32 bytes. The address
// must be exactly 20 or 32 bytes, and a 32-byte address must not start with
// twelve zero bytes. Over the addresses it accepts, the encoding is one to
// one: no two accepted addresses give the same word.
//
// Left-padding alone is not one to one. A 19-byte address and the 20-byte
// address made of a zero byte and the same 19 bytes pad to the same word, and
// so do a 20-byte address A and the 32-byte address of twelve zero bytes
// followed by A. A claim names its recipient as text, anyone may claim for
// anyone (D-68), and the payment goes to the address the claim names. If two
// addresses shared a word, anyone could claim another wallet's leaf for the
// other address, the proof would verify, and the reward would go to an address
// nobody controls; the honest claim would then find the leaf paid. The
// attacker never needs to control the colliding address, only to name it, so
// it does not help that 32-byte addresses are hashes. Hence: only 20 and 32
// bytes, and a 32-byte address whose first twelve bytes are zero is refused,
// since its word is the word of a 20-byte address. The same rule applies to
// address attributes. Decoding bech32 is the caller's job.
func AddressWord(addr []byte) (Word, error) {
	var w Word
	if len(addr) != AddressLength20 && len(addr) != AddressLength32 {
		return w, fmt.Errorf("%w: address of %d bytes, want %d or %d", ErrInvalidWord, len(addr), AddressLength20, AddressLength32)
	}
	if len(addr) == AddressLength32 && isZero(addr[:AddressLength32-AddressLength20]) {
		return w, fmt.Errorf("%w: a 32-byte address must not start with %d zero bytes: its word would be that of a 20-byte address", ErrInvalidWord, AddressLength32-AddressLength20)
	}
	copy(w[WordSize-len(addr):], addr)
	return w, nil
}

// isZero reports whether every byte of b is zero.
func isZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// HashBytes returns SHA-256 of b as a word. The chain ID hash in a leaf is
// HashBytes of the UTF-8 chain ID (D-172; Tree Format section 3), and so is
// a type ID longer than 32 bytes (TypeIDWord); the caller converts the
// string to bytes.
func HashBytes(b []byte) Word {
	return sha256.Sum256(b)
}

// MaxPlainTypeIDBytes is the longest type ID a leaf holds as plain text.
const MaxPlainTypeIDBytes = WordSize

// TypeIDWord encodes a distribution type ID or a reward type ID as a leaf
// field, in SDK Tree Format version 1 (FB-4): an ID of up to 32 bytes is its
// UTF-8 bytes, right-padded with zeros to 32; a longer one is SHA-256 of its
// UTF-8 bytes, as a reward denomination's long case is (D-146). Type IDs
// never contain a zero byte, so the padding is never ambiguous. Every type
// ID that goes into a leaf or into a reward-type totals pair goes through
// this function; the chain ID is always hashed (HashBytes).
func TypeIDWord(id string) Word {
	if len(id) > MaxPlainTypeIDBytes {
		return HashBytes([]byte(id))
	}
	var w Word
	copy(w[:], id)
	return w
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
	// ErrUnsupportedFormatVersion is returned when a summary leaf states an
	// SDK Tree Format version this code does not support
	// (SupportedFormatVersions).
	ErrUnsupportedFormatVersion = errors.New("unsupported tree format version")
)
