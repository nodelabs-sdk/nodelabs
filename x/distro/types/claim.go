package types

import (
	"encoding/hex"
	"math/big"
	"math/bits"
	"strings"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// Claim chunks (D-75). Leaf i is in chunk i / ChunkLeaves at position
// b = i % ChunkLeaves, and position b is bit b % 8, counting from the least
// significant bit, of byte b / 8 of the chunk's ChunkBytes bits. A chunk
// whose only claimed leaf is its first reads 01 00 ... 00.
const (
	ChunkLeaves = 256
	ChunkBytes  = ChunkLeaves / 8
)

// MaxClaimsPerMsgBound is the most items a claim message may carry whatever
// the coded configuration says: limits.max_claims_per_msg's upper bound.
// MaxProofDepthBound is limits.max_proof_depth's upper bound. ValidateBasic
// checks them; the handler checks the configured values.
const (
	MaxClaimsPerMsgBound = 500
	MaxProofDepthBound   = 64
)

// ChunkOf returns the chunk holding leaf index, and the leaf's byte and bit
// mask in the chunk's bits.
func ChunkOf(index uint64) (chunk uint64, byteIdx int, mask byte) {
	b := index % ChunkLeaves
	return index / ChunkLeaves, int(b / 8), byte(1) << (b % 8)
}

// ClaimedIndexes lists, ascending, the indexes whose bit is 1 in claimed,
// the bits of a whole date as Query/ClaimedRewards gives them: reward i is bit
// i % 8, counting from the lowest, of byte i / 8. Bits at or past
// rewardCount are not listed.
func ClaimedIndexes(claimed []byte, rewardCount uint64) []uint64 {
	out := []uint64{}
	for j, b := range claimed {
		for b != 0 {
			i := uint64(j)*8 + uint64(bits.TrailingZeros8(b))
			if i >= rewardCount {
				return out
			}
			out = append(out, i)
			b &= b - 1
		}
	}
	return out
}

// ChunkBitSet reports whether leaf index's bit is set in bits, the bits of
// the chunk holding it. Bits of any other length read as unset; genesis and
// the invariants refuse them.
func ChunkBitSet(bits []byte, index uint64) bool {
	_, i, mask := ChunkOf(index)
	return len(bits) == ChunkBytes && bits[i]&mask != 0
}

// ChunkSetBits returns how many bits of a chunk are set.
func ChunkSetBits(chunk []byte) uint64 {
	var n uint64
	for _, b := range chunk {
		n += uint64(bits.OnesCount8(b))
	}
	return n
}

// MaxSkipReasonBytes is the longest skip reason ValidateBasic accepts. A
// reason is checked against the network's own list in the handler.
const MaxSkipReasonBytes = 128

// ValidateBasic checks the claimer and the items' shape against the
// absolute bounds: at least one item (ErrNoClaims), at most
// MaxClaimsPerMsgBound (ErrTooManyClaims), each with a valid type, date and
// reward type id, a canonical recipient, an amount from 1 to 2^256 - 1
// (ErrInvalidAmount), at most MaxAttributeFields attributes and at most
// MaxProofDepthBound aunts of 32 bytes (ErrInvalidProof); and each skip
// reason well formed and listed once (ErrInvalidSkipReason). The handler
// checks the rest, against the coded configuration, the network's reasons
// and the type definitions (CheckSkip, CheckClaimItem, ClaimLeaf.Build), and
// again everything here.
func (m *MsgClaim) ValidateBasic() error {
	if err := ValidateAddress("claimer", m.Claimer); err != nil {
		return err
	}
	if err := CheckClaimItemCount(len(m.Items), MaxClaimsPerMsgBound); err != nil {
		return err
	}
	if _, err := CheckSkip(m.Skip, nil); err != nil {
		return err
	}
	for i := range m.Items {
		if _, _, err := m.Items[i].validateShape(i, MaxProofDepthBound); err != nil {
			return err
		}
	}
	return nil
}

// CheckClaimItemCount checks a claim's number of items: at least one
// (ErrNoClaims), at most most (ErrTooManyClaims).
func CheckClaimItemCount(n int, most uint32) error {
	if n == 0 {
		return ErrNoClaims.Wrap("a claim needs at least one item")
	}
	if n > int(most) {
		return ErrTooManyClaims.Wrapf("%d items, more than %d", n, most)
	}
	return nil
}

// CheckSkip checks a claim's skip reasons (Technical reference 7.7, D-180)
// and returns them as a set: each at most MaxSkipReasonBytes and listed
// once, and, when known is not nil, one of known, the reasons the network
// has (the module's own and those its claim check lists). Every failure is
// ErrInvalidSkipReason, naming the reason.
func CheckSkip(skip []string, known map[string]struct{}) (map[string]struct{}, error) {
	set := make(map[string]struct{}, len(skip))
	for i, r := range skip {
		if r == "" {
			return nil, ErrInvalidSkipReason.Wrapf("skip %d is empty", i)
		}
		if len(r) > MaxSkipReasonBytes {
			return nil, ErrInvalidSkipReason.Wrapf("skip %d is %d bytes, more than %d", i, len(r), MaxSkipReasonBytes)
		}
		if _, dup := set[r]; dup {
			return nil, ErrInvalidSkipReason.Wrapf("%q is listed twice", r)
		}
		if known != nil {
			if _, ok := known[r]; !ok {
				return nil, ErrInvalidSkipReason.Wrapf("%q is not a reason this network has", r)
			}
		}
		set[r] = struct{}{}
	}
	return set, nil
}

// validateShape checks one item on its own, with maxProof the most aunts,
// and returns its day and its recipient's bytes. Every error starts with
// the item's position in the message, "item i: ".
func (it *ClaimItem) validateShape(i int, maxProof uint32) (uint32, sdk.AccAddress, error) {
	if err := ValidateDistributionTypeID(it.DistributionType); err != nil {
		return 0, nil, errorsmod.Wrapf(err, "item %d", i)
	}
	day, err := DayFromDate(it.Date)
	if err != nil {
		return 0, nil, errorsmod.Wrapf(err, "item %d", i)
	}
	if err := ValidateRewardTypeID(it.RewardType); err != nil {
		return 0, nil, errorsmod.Wrapf(err, "item %d", i)
	}
	recipient, err := ParseAddress("recipient", it.Recipient)
	if err != nil {
		return 0, nil, errorsmod.Wrapf(err, "item %d", i)
	}
	if !validUint256(it.Amount) || it.Amount.IsZero() {
		return 0, nil, ErrInvalidAmount.Wrapf("item %d: amount %s is not from 1 to 2^256 - 1", i, it.Amount)
	}
	if len(it.Attributes) > MaxAttributeFields {
		return 0, nil, ErrInvalidAttributes.Wrapf("item %d: %d attributes, more than %d", i, len(it.Attributes), MaxAttributeFields)
	}
	if uint32(len(it.Proof)) > maxProof {
		return 0, nil, ErrInvalidProof.Wrapf("item %d: proof of %d proof hashes, more than %d", i, len(it.Proof), maxProof)
	}
	for j, a := range it.Proof {
		if len(a) != merkle.WordSize {
			return 0, nil, ErrInvalidProof.Wrapf("item %d: proof hash %d is %d bytes, not %d", i, j, len(a), merkle.WordSize)
		}
	}
	return day, recipient, nil
}

// ClaimLeaf is one claim item after its checks: its day, its recipient's
// bytes, its leaf's recipient word and its proof's aunts after the
// stateless checks (CheckClaimItem), then its reward type as its
// distribution's algorithm defines it and its leaf with every field but none
// of the proof checked (Build).
type ClaimLeaf struct {
	Day        uint32
	Recipient  sdk.AccAddress
	RewardType AlgorithmRewardType
	Leaf       merkle.RewardLeaf
	Aunts      []merkle.Word
}

// CheckClaimItem makes an item's stateless checks (Technical reference 7.8,
// step 1) against the coded configuration and the distribution types: its
// shape, with at most maxProof aunts (ErrInvalidProof), its distribution
// type defined (ErrUnknownDistributionType) and its recipient. It reads no
// state. Its reward type and attributes depend on the algorithm named
// by its distribution's approved summary (FB-6), so they are
// checked once the distribution is read (Build).
func CheckClaimItem(i int, it *ClaimItem, defs TypeDefinitions, maxProof uint32) (ClaimLeaf, error) {
	var c ClaimLeaf
	day, recipient, err := it.validateShape(i, maxProof)
	if err != nil {
		return c, err
	}
	c.Day = day
	if !defs.Has(it.DistributionType) {
		return c, ErrUnknownDistributionType.Wrapf("item %d: %q", i, it.DistributionType)
	}
	c.Recipient = recipient
	if c.Leaf.Recipient, err = merkle.AddressWord(c.Recipient); err != nil {
		return c, ErrInvalidAddress.Wrapf("item %d: recipient: %s", i, err)
	}
	c.Aunts = make([]merkle.Word, len(it.Proof))
	for j, a := range it.Proof {
		copy(c.Aunts[j][:], a)
	}
	return c, nil
}

// Build makes the item's checks against algorithm number algorithm, the one
// named by its distribution's approved summary (FB-6): its reward type is
// in that algorithm's list for its distribution type
// (ErrUnknownRewardType), and its attributes have exactly one entry per
// attribute field of the algorithm's reward type, in the algorithm's field
// order, each in its kind's one text form, with "" only for an optional
// field that has no value (ErrInvalidAttributes, D-184, D-185). It then
// builds the item's reward leaf with chainIDHash, ChainIDHash of the chain
// ID, and distributionTypeID, merkle.TypeIDWord of the item's distribution
// type, which the caller works out once for all the items they serve, and
// with the attributes hash in the algorithm's field order (D-186). c must
// have passed CheckClaimItem, which set the leaf's recipient word. It reads
// no state; whether the code defines the algorithm and gives it for the
// date is the caller's check (ErrUnsupportedAlgorithm, ErrWrongAlgorithm),
// and an algorithm it does not define lists no reward type.
func (c *ClaimLeaf) Build(i int, it *ClaimItem, defs TypeDefinitions, algorithm uint32, chainIDHash, distributionTypeID merkle.Word) error {
	rt, ok := defs.RewardTypeOf(algorithm, it.DistributionType, it.RewardType)
	if !ok {
		return ErrUnknownRewardType.Wrapf("item %d: reward type %q is not one of %q's in algorithm %d, the algorithm of %s's approved summary",
			i, it.RewardType, it.DistributionType, algorithm, it.Date)
	}
	c.RewardType = rt
	words, err := EncodeAttributes(rt, it.Attributes)
	if err != nil {
		return errorsmod.Wrapf(err, "item %d", i)
	}
	c.Leaf = merkle.RewardLeaf{
		ChainIDHash:        chainIDHash,
		DistributionTypeID: distributionTypeID,
		Day:                uint64(c.Day),
		Index:              it.Index,
		Recipient:          c.Leaf.Recipient,
		RewardTypeID:       merkle.TypeIDWord(it.RewardType),
		Amount:             it.Amount.BigInt(),
		AttributesHash:     merkle.AttributesHash(words),
	}
	return nil
}

// EncodeAttributes checks and encodes a reward's attribute values as text,
// as a claim sends them (D-184, D-185): exactly one entry per attribute
// field of rt, in rt's field order; "" for an optional field with no value
// (nil in the result), never for a required one; every other entry in its
// kind's one text form (EncodeAttribute). A reward type with no fields
// takes no entries. Errors are plain: the caller wraps them.
func EncodeAttributes(rt AlgorithmRewardType, values []string) ([]*merkle.Word, error) {
	if len(values) != len(rt.AttributeFields) {
		return nil, ErrInvalidAttributes.Wrapf("%d attributes, reward type %q has %d attribute fields: one entry per field, \"\" for an optional field with no value",
			len(values), rt.Id, len(rt.AttributeFields))
	}
	words := make([]*merkle.Word, len(values))
	for j, f := range rt.AttributeFields {
		v := values[j]
		if v == "" {
			if !f.Optional {
				return nil, ErrInvalidAttributes.Wrapf("attribute %q is required and has no value", f.Name)
			}
			continue
		}
		w, err := EncodeAttribute(f.Kind, v)
		if err != nil {
			return nil, ErrInvalidAttributes.Wrapf("attribute %q: %s", f.Name, err)
		}
		words[j] = &w
	}
	return words, nil
}

// AttributeMap returns a reward's attribute values by field name, as text,
// leaving out an optional field with no value: what a network's claim check
// sees (ClaimReward.Attributes). values must have passed EncodeAttributes.
func AttributeMap(rt AlgorithmRewardType, values []string) map[string]string {
	m := make(map[string]string, len(values))
	for j, f := range rt.AttributeFields {
		if j < len(values) && values[j] != "" {
			m[f.Name] = values[j]
		}
	}
	return m
}

// AttributeText is a reward's attributes as EventRewardClaimed gives them:
// each as name=value, separated by commas, in the order the algorithm's
// reward type lists its attribute fields, the values as the claim gives
// them. An optional field with no value ("") is left out, so it is "" for a
// reward with none. No name or value holds a comma or an equals sign: a
// name is [a-z0-9_]{1,64} (attributeNamePattern) and each kind's text form
// has neither.
func AttributeText(rt AlgorithmRewardType, values []string) string {
	parts := make([]string, 0, len(values))
	for j, f := range rt.AttributeFields {
		if j < len(values) && values[j] != "" {
			parts = append(parts, f.Name+"="+values[j])
		}
	}
	return strings.Join(parts, ",")
}

// EncodeAttribute encodes an attribute value as its leaf word (Tree format
// section 6), accepting only the canonical text form: a date is YYYY-MM-DD
// (its Unix day number); a uint is decimal without sign or leading zeros,
// below 2^256; an address is canonical bech32 of 20 or 32 bytes, left-padded, and a
// 32-byte address must not start with twelve zero bytes (merkle.AddressWord);
// a bytes32 is 64 lowercase hex digits. One leaf has one encoding, so a
// value never has two spellings that both verify.
func EncodeAttribute(kind AttributeKind, value string) (merkle.Word, error) {
	var w merkle.Word
	switch kind {
	case AttributeKind_ATTRIBUTE_KIND_DATE:
		day, err := DayFromDate(value)
		if err != nil {
			return w, err
		}
		return merkle.Uint64Word(uint64(day)), nil
	case AttributeKind_ATTRIBUTE_KIND_UINT:
		if value == "" || len(value) > 78 || (len(value) > 1 && value[0] == '0') {
			return w, ErrInvalidAttributes.Wrapf("%q is not a canonical decimal", value)
		}
		for _, c := range value {
			if c < '0' || c > '9' {
				return w, ErrInvalidAttributes.Wrapf("%q is not a canonical decimal", value)
			}
		}
		// Only digits, so the number is at least 0; Uint256Word refuses it
		// at 2^256 and above.
		if v, ok := new(big.Int).SetString(value, 10); ok {
			if u, err := merkle.Uint256Word(v); err == nil {
				return u, nil
			}
		}
		return w, ErrInvalidAttributes.Wrapf("%q is not below 2^256", value)
	case AttributeKind_ATTRIBUTE_KIND_ADDRESS:
		addr, err := ParseAddress("address", value)
		if err != nil {
			return w, err
		}
		w, err = merkle.AddressWord(addr)
		if err != nil {
			return w, ErrInvalidAddress.Wrap(err.Error())
		}
		return w, nil
	case AttributeKind_ATTRIBUTE_KIND_BYTES32:
		if len(value) != 2*merkle.WordSize {
			return w, ErrInvalidAttributes.Wrapf("%q is not 64 hex digits", value)
		}
		for _, c := range value {
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return w, ErrInvalidAttributes.Wrapf("%q is not lowercase hex", value)
			}
		}
		b, err := hex.DecodeString(value)
		if err != nil {
			return w, ErrInvalidAttributes.Wrap(err.Error())
		}
		copy(w[:], b)
		return w, nil
	default:
		return w, ErrInvalidAttributes.Wrapf("attribute kind %s", kind)
	}
}
