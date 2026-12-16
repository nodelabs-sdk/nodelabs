package merkle_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle/merkletest"
)

// update regenerates testdata/vectors.json from the inputs below:
//
//	go test ./merkle -run TestGoldenVectors -update
//
// Regenerated vectors must then pass testdata/crosscheck.py, an independent
// implementation, before they are committed.
var update = flag.Bool("update", false, "regenerate testdata/vectors.json")

const vectorsPath = "testdata/vectors.json"

// ---------------------------------------------------------------------------
// File format. Hex values are lowercase without a 0x prefix. Integers that may
// exceed 64 bits are decimal strings. Strings (chain ID, distribution type,
// reward types) are UTF-8. The chain ID is hashed with SHA-256 to give the
// leaf field; a type ID is its bytes right-padded with zeros when it is at
// most 32 bytes, and SHA-256 of them when longer (FB-4).

type Vectors struct {
	Format           string                 `json:"format"`
	Version          int                    `json:"version"`
	Notes            []string               `json:"notes"`
	FieldEncodings   []FieldEncodingVector  `json:"field_encodings"`
	AttributesHashes []AttributesHashVector `json:"attributes_hashes"`
	RewardLeaves     []RewardLeafVector     `json:"reward_leaves"`
	TotalsHashes     []TotalsHashVector     `json:"reward_type_totals_hashes"`
	SummaryLeaves    []SummaryLeafVector    `json:"summary_leaves"`
	Joins            []JoinVector           `json:"joins"`
	Trees            []TreeVector           `json:"trees"`
	Distributions    []DistributionVector   `json:"distributions"`
	ForgedProofs     []ForgedProofVector    `json:"forged_proofs"`
}

// FieldEncodingVector is one 32-byte field encoding. Kinds:
//
//	uint256    input is a decimal integer
//	leaf_type  input is the leaf type, a decimal integer; expected is
//	           uint256(leaf_type), the type in byte 31 (D-172)
//	address    input is the raw address bytes in hex
//	bytes32    input is 32 bytes in hex
//	string_id  input is a UTF-8 string, the chain ID; expected is its SHA-256
//	type_id    input is a UTF-8 distribution or reward type ID; expected is
//	           its bytes right-padded with zeros to 32 when it is at most 32
//	           bytes, and its SHA-256 when longer (FB-4)
//	date       input is YYYY-MM-DD; expected is uint256(days since 1970-01-01)
//
// Error is set instead of Expected when the input must be rejected.
type FieldEncodingVector struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Input    string `json:"input"`
	Expected string `json:"expected,omitempty"`
	Error    string `json:"error,omitempty"`
}

type AttributesHashVector struct {
	Name     string   `json:"name"`
	Values   []string `json:"values"`
	Expected string   `json:"expected"`
}

type RewardLeafInput struct {
	ChainID          string   `json:"chain_id"`
	DistributionType string   `json:"distribution_type"`
	Day              uint64   `json:"day"`
	Index            uint64   `json:"index"`
	Recipient        string   `json:"recipient"`
	RewardType       string   `json:"reward_type"`
	Amount           string   `json:"amount"`
	Attributes       []string `json:"attributes"`
	// AttributeValues, when present, gives each attribute's kind and its
	// value before encoding, in the reward type's attribute-field order:
	// Attributes[i] must be the encoding of AttributeValues[i] (a field
	// encoding of that kind). Absent, the attributes are given encoded
	// only.
	AttributeValues []AttributeValue `json:"attribute_values,omitempty"`
}

// AttributeValue is one attribute value before encoding: a field-encoding
// kind (date, uint256, address or bytes32, the attribute kinds of Tree
// Format section 6) and its input, as in FieldEncodingVector; or the kind
// "none", with no input, for an optional field with no value, whose
// encoding in Attributes is "".
type AttributeValue struct {
	Kind  string `json:"kind"`
	Input string `json:"input"`
}

type RewardLeafVector struct {
	Name             string          `json:"name"`
	Input            RewardLeafInput `json:"input"`
	ExpectedLeaf     string          `json:"expected_leaf"`
	ExpectedLeafHash string          `json:"expected_leaf_hash"`
}

type TotalInput struct {
	RewardType string `json:"reward_type"`
	Amount     string `json:"amount"`
}

type TotalsHashVector struct {
	Name     string       `json:"name"`
	Totals   []TotalInput `json:"totals"`
	Expected string       `json:"expected,omitempty"`
	Error    string       `json:"error,omitempty"`
}

// SummaryLeafInput is a distribution summary leaf's values, in the leaf's
// order after the leaf type (Tree Format section 5).
type SummaryLeafInput struct {
	TreeFormatVersion uint32       `json:"tree_format_version"`
	ChainID           string       `json:"chain_id"`
	DistributionType  string       `json:"distribution_type"`
	Day               uint64       `json:"day"`
	AlgorithmVersion  uint64       `json:"algorithm_version"`
	SnapshotHeight    uint64       `json:"snapshot_height"`
	RewardDenom       string       `json:"reward_denom"`
	RewardCount       uint64       `json:"reward_count"`
	RewardTotal       string       `json:"reward_total"`
	RewardTypeTotals  []TotalInput `json:"reward_type_totals"`
	SummaryLeafCount  uint64       `json:"summary_leaf_count"`
}

type SummaryLeafVector struct {
	Name             string           `json:"name"`
	Input            SummaryLeafInput `json:"input"`
	ExpectedLeaf     string           `json:"expected_leaf,omitempty"`
	ExpectedLeafHash string           `json:"expected_leaf_hash,omitempty"`
	Error            string           `json:"error,omitempty"`
}

type JoinVector struct {
	Name        string `json:"name"`
	SummaryRoot string `json:"summary_root"`
	RewardsRoot string `json:"rewards_root"`
	Expected    string `json:"expected"`
}

// TreeVector is a rewards subtree of reward leaves. Every leaf shares the
// chain ID, distribution type and day; its index is its position; attributes are
// empty.
type TreeVector struct {
	Name             string         `json:"name"`
	ChainID          string         `json:"chain_id"`
	DistributionType string         `json:"distribution_type"`
	Day              uint64         `json:"day"`
	Leaves           []TreeLeafSpec `json:"leaves"`
	ExpectedRoot     string         `json:"expected_root"`
	Proofs           []ProofVector  `json:"proofs"`
}

type TreeLeafSpec struct {
	Recipient  string `json:"recipient"`
	RewardType string `json:"reward_type"`
	Amount     string `json:"amount"`
}

type ProofVector struct {
	Index uint64   `json:"index"`
	Aunts []string `json:"aunts"`
}

// DistributionVector is a complete tree: a summary subtree (the distribution
// summary at position 0, then the further summary leaves given as raw hex
// bytes, summary_leaf_count leaves in all), a rewards subtree of reward
// leaves, and the join.
type DistributionVector struct {
	Name                 string            `json:"name"`
	Summary              SummaryLeafInput  `json:"summary"`
	FurtherSummaryLeaves []string          `json:"further_summary_leaves"`
	RewardLeaves         []RewardLeafInput `json:"reward_leaves"`
	ExpectedSummaryRoot  string            `json:"expected_summary_root"`
	ExpectedRewardsRoot  string            `json:"expected_rewards_root"`
	ExpectedRoot         string            `json:"expected_root"`
	SummaryAunts         []string          `json:"summary_aunts"`
	RewardProofs         []ProofVector     `json:"reward_proofs"`
}

// ForgedProofVector is a claim attempt verified against a stored rewards root
// and reward count. The position is the leaf's own index; the total is
// reward_count. Expected is "accept" or "reject".
type ForgedProofVector struct {
	Name        string          `json:"name"`
	Scenario    string          `json:"scenario"`
	RewardsRoot string          `json:"rewards_root"`
	RewardCount uint64          `json:"reward_count"`
	Leaf        RewardLeafInput `json:"leaf"`
	Aunts       []string        `json:"aunts"`
	Expected    string          `json:"expected"`
}

// ---------------------------------------------------------------------------
// Conversions shared by the generator and the checker.

// chainIDWord is the chain ID's field: SHA-256 of the string.
func chainIDWord(s string) merkle.Word { return merkle.HashBytes([]byte(s)) }

// typeIDWord is a type ID's field (FB-4).
func typeIDWord(s string) merkle.Word { return merkle.TypeIDWord(s) }

func mustHexWord(t testing.TB, s string) merkle.Word {
	t.Helper()
	w, err := merkletest.WordFromHex(s)
	require.NoError(t, err)
	return w
}

func mustBig(t testing.TB, s string) *big.Int {
	t.Helper()
	v, ok := new(big.Int).SetString(s, 10)
	require.True(t, ok, "bad integer %q", s)
	return v
}

func hexWords(ws []merkle.Word) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.Hex()
	}
	return out
}

func parseWords(t testing.TB, ss []string) []merkle.Word {
	t.Helper()
	out := make([]merkle.Word, len(ss))
	for i, s := range ss {
		out[i] = mustHexWord(t, s)
	}
	return out
}

// parseAttributes reads attribute values given as encoded words in hex,
// where "" is a field with no value (D-185).
func parseAttributes(t testing.TB, ss []string) []*merkle.Word {
	t.Helper()
	out := make([]*merkle.Word, len(ss))
	for i, s := range ss {
		if s == "" {
			continue
		}
		w := mustHexWord(t, s)
		out[i] = &w
	}
	return out
}

func rewardLeaf(t testing.TB, in RewardLeafInput) merkle.RewardLeaf {
	t.Helper()
	rb, err := hex.DecodeString(in.Recipient)
	require.NoError(t, err)
	recipient, err := merkle.AddressWord(rb)
	require.NoError(t, err)
	return merkle.RewardLeaf{
		ChainIDHash:        chainIDWord(in.ChainID),
		DistributionTypeID: typeIDWord(in.DistributionType),
		Day:                in.Day,
		Index:              in.Index,
		Recipient:          recipient,
		RewardTypeID:       typeIDWord(in.RewardType),
		Amount:             mustBig(t, in.Amount),
		AttributesHash:     merkle.AttributesHash(parseAttributes(t, in.Attributes)),
	}
}

// forgedLeaf is rewardLeaf for a forged-proof attempt. Case C carries the
// summary leaf's values, so its recipient is the word 0x00..05, which
// AddressWord refuses (a 32-byte address with twelve leading zero bytes) and
// no claim can name. The vector tests the proof check, so here such a
// recipient goes into the leaf as the raw word.
func forgedLeaf(t testing.TB, in RewardLeafInput) merkle.RewardLeaf {
	t.Helper()
	rb, err := hex.DecodeString(in.Recipient)
	require.NoError(t, err)
	if _, err := merkle.AddressWord(rb); err == nil {
		return rewardLeaf(t, in)
	}
	w, err := merkle.WordFromBytes(rb)
	require.NoError(t, err)
	r := in
	r.Recipient = recipient("placeholder", 20)
	l := rewardLeaf(t, r)
	l.Recipient = w
	return l
}

// attributeWords encodes attribute values as their fields, in order.
func attributeWords(t testing.TB, vs []AttributeValue) []string {
	t.Helper()
	out := make([]string, len(vs))
	for i, a := range vs {
		switch a.Kind {
		case "none":
			// An optional field with no value (D-185).
			out[i] = ""
			continue
		case "date", "uint256", "address", "bytes32":
		default:
			t.Fatalf("attribute kind %q is not an attribute kind", a.Kind)
		}
		w, errStr := encodeField(t, FieldEncodingVector{Kind: a.Kind, Input: a.Input})
		require.Empty(t, errStr, "attribute %d", i)
		out[i] = w
	}
	return out
}

func totals(t testing.TB, in []TotalInput) []merkle.RewardTypeTotal {
	t.Helper()
	out := make([]merkle.RewardTypeTotal, len(in))
	for i, x := range in {
		out[i] = merkle.RewardTypeTotal{RewardTypeID: x.RewardType, Amount: mustBig(t, x.Amount)}
	}
	return out
}

func summaryLeaf(t testing.TB, in SummaryLeafInput) (merkle.SummaryLeaf, error) {
	t.Helper()
	th, err := merkle.RewardTypeTotalsHash(totals(t, in.RewardTypeTotals))
	if err != nil {
		return merkle.SummaryLeaf{}, err
	}
	denom, err := merkle.DenomWord(in.RewardDenom)
	if err != nil {
		return merkle.SummaryLeaf{}, err
	}
	return merkle.SummaryLeaf{
		TreeFormatVersion:    in.TreeFormatVersion,
		ChainIDHash:          chainIDWord(in.ChainID),
		DistributionTypeID:   typeIDWord(in.DistributionType),
		Day:                  in.Day,
		AlgorithmVersion:     in.AlgorithmVersion,
		SnapshotHeight:       in.SnapshotHeight,
		RewardDenom:          denom,
		RewardCount:          in.RewardCount,
		RewardTotal:          mustBig(t, in.RewardTotal),
		RewardTypeTotalsHash: th,
		SummaryLeafCount:     in.SummaryLeafCount,
	}, nil
}

func treeLeaves(t testing.TB, tv TreeVector) []merkle.RewardLeaf {
	t.Helper()
	out := make([]merkle.RewardLeaf, len(tv.Leaves))
	for i, l := range tv.Leaves {
		out[i] = rewardLeaf(t, RewardLeafInput{
			ChainID: tv.ChainID, DistributionType: tv.DistributionType, Day: tv.Day,
			Index: uint64(i), Recipient: l.Recipient, RewardType: l.RewardType, Amount: l.Amount,
		})
	}
	return out
}

// encodeField returns the hex encoding of one field vector, or an error
// string the vector must carry.
func encodeField(t testing.TB, fv FieldEncodingVector) (string, string) {
	t.Helper()
	switch fv.Kind {
	case "uint256":
		v, ok := new(big.Int).SetString(fv.Input, 10)
		require.True(t, ok)
		w, err := merkle.Uint256Word(v)
		if err != nil {
			return "", "out_of_range"
		}
		return w.Hex(), ""
	case "leaf_type":
		var typ uint8
		_, err := fmt.Sscanf(fv.Input, "%d", &typ)
		require.NoError(t, err)
		return merkle.LeafTypeWord(typ).Hex(), ""
	case "address":
		b, err := hex.DecodeString(fv.Input)
		require.NoError(t, err)
		w, err := merkle.AddressWord(b)
		if err != nil {
			return "", "invalid_address"
		}
		return w.Hex(), ""
	case "bytes32":
		b, err := hex.DecodeString(fv.Input)
		require.NoError(t, err)
		w, err := merkle.WordFromBytes(b)
		if err != nil {
			return "", "invalid_bytes32"
		}
		return w.Hex(), ""
	case "string_id":
		return chainIDWord(fv.Input).Hex(), ""
	case "type_id":
		return typeIDWord(fv.Input).Hex(), ""
	case "date":
		d, err := time.Parse("2006-01-02", fv.Input)
		require.NoError(t, err)
		return merkle.Uint64Word(uint64(d.Unix() / 86400)).Hex(), ""
	case "reward_denom":
		w, err := merkle.DenomWord(fv.Input)
		if err != nil {
			return "", "out_of_range"
		}
		return w.Hex(), ""
	}
	t.Fatalf("unknown field kind %q", fv.Kind)
	return "", ""
}

// ---------------------------------------------------------------------------
// Inputs.

// Type IDs of 31, 32, 33 and 64 bytes, and a distribution type ID of 32
// bytes, the longest (FB-4). typeIDLengths checks their lengths.
const (
	id31   = "network.node.thirty_one_bytes_x"
	id32   = "network.node.thirty_two_bytes_xy"
	id33   = "network.node.thirty_three_bytes_x"
	id64   = "network.node.sixty_four_bytes_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	dist32 = "distribution_type_of_32_bytes_ab"
)

const (
	vDenom   = "utsc"
	vChainID = "example-chain-1"
	vBytes32 = "3f0c1b2a8e7d6c5b4a39281706f5e4d3c2b1a09f8e7d6c5b4a3928170615f4e3"
	// vMax is 2^256 - 1, the largest amount a field holds.
	vMax = "115792089237316195423570985008687907853269984665640564039457584007913129639935"
)

// recipient returns a deterministic test address of n bytes.
func recipient(seed string, n int) string {
	h := sha256.Sum256([]byte("recipient:" + seed))
	if n <= 32 {
		return hex.EncodeToString(h[:n])
	}
	panic("address too long")
}

func treeSpec(name string, n int) TreeVector {
	types := []string{"network.node.trust", "network.node.nano"}
	tv := TreeVector{Name: name, ChainID: vChainID, DistributionType: "network", Day: 20406}
	for i := 0; i < n; i++ {
		size := 20
		if i%3 == 2 {
			size = 32
		}
		tv.Leaves = append(tv.Leaves, TreeLeafSpec{
			Recipient:  recipient(fmt.Sprintf("%s-%d", name, i), size),
			RewardType: types[i%2],
			Amount:     fmt.Sprintf("%d", (int64(i)+1)*1_000_000_000_000_000+int64(i)*137),
		})
	}
	return tv
}

func inputs() Vectors {
	tscOrder := []TotalInput{
		{RewardType: "staking.validator", Amount: "300000000000000000000"},
		{RewardType: "staking.delegator", Amount: "418685831620000000000"},
		{RewardType: "staking.extended.delegator", Amount: "718685831620000000000"},
	}
	reversed := []TotalInput{tscOrder[2], tscOrder[1], tscOrder[0]}
	rotated := []TotalInput{tscOrder[1], tscOrder[2], tscOrder[0]}
	duplicated := []TotalInput{tscOrder[0], tscOrder[1], {RewardType: "staking.validator", Amount: "1"}}

	// leaves is the summary leaf count: the summary itself and any further
	// summary leaves.
	summary := func(totalsIn []TotalInput, total string, r, leaves uint64) SummaryLeafInput {
		return SummaryLeafInput{
			TreeFormatVersion: 1, ChainID: vChainID, DistributionType: "staking", Day: 20406,
			AlgorithmVersion: 1, SnapshotHeight: 9400000, RewardDenom: vDenom,
			RewardCount: r, RewardTotal: total, RewardTypeTotals: totalsIn,
			SummaryLeafCount: leaves,
		}
	}
	// Two reward types whose IDs, longer than 32 bytes and so hashed in the
	// pairs (FB-4), sort one way as strings and the other way as their
	// SHA-256 hashes: "network.node.nano_with_a_long_name" <
	// "network.node.trust_with_a_long_name", but the first's hash starts
	// 9ac9... and the second's 98b3... The totals hash follows the strings.
	byString := []TotalInput{
		{RewardType: "network.node.nano_with_a_long_name", Amount: "617284500000000000"},
		{RewardType: "network.node.trust_with_a_long_name", Amount: "12345678900000000000"},
	}
	// Reward type IDs of 31, 32 and 33 bytes: the first two go into a leaf
	// or a pair as their text, right-padded; the third as its SHA-256
	// (FB-4). Listed out of order.
	lengths := []TotalInput{
		{RewardType: id33, Amount: "3000000000000000000"},
		{RewardType: id31, Amount: "1000000000000000000"},
		{RewardType: id32, Amount: "2000000000000000000"},
	}
	// IDs whose order depends on raw byte order: an ID before a longer ID it
	// starts, and punctuation against digits and letters ('.' < digits <
	// '_' < letters). Listed out of byte order; a sort that ignores
	// punctuation, or a locale collation, orders them differently.
	prefixed := []TotalInput{
		{RewardType: "network.node.lite", Amount: "2000000000000000000"},
		{RewardType: "network.node", Amount: "1000000000000000000"},
	}
	punctuation := []TotalInput{
		{RewardType: "network.nodea", Amount: "4000000000000000000"},
		{RewardType: "network.node_a", Amount: "3000000000000000000"},
		{RewardType: "network.node2", Amount: "2000000000000000000"},
		{RewardType: "network.node.a", Amount: "1000000000000000000"},
	}

	issued := merkle.Uint64Word(20176).Hex() // a date attribute value: 2025-03-29
	nonce := hex.EncodeToString(sha256.New().Sum(nil))

	v := Vectors{
		Format:  "distro-v2-merkle-vectors",
		Version: 1,
		Notes: []string{
			"Golden vectors for SDK Tree Format version 1 (the Tree Format document); version below is that format version. Every leaf's first field is its leaf type alone, uint256(leaf_type): byte 31 holds the type (1 reward, 2 distribution summary, 3 commitment) and bytes 0 to 30 are zero (D-172). The reward leaf has 9 fields, 288 bytes. The distribution summary leaf has 12 fields, 384 bytes, at offsets 0 to 352: leaf type, SDK Tree Format version, chain ID hash, distribution type ID, date, algorithm version, snapshot height, reward denomination (D-146), reward count, reward total, reward-type totals hash, summary leaf count. It holds no source data hash (FB-5). Produced by x/distro/merkle and checked by testdata/crosscheck.py, an independent implementation using only Python's hashlib.",
			"Hex is lowercase with no 0x prefix. Integers that may exceed 64 bits are decimal strings.",
			"chain_id, distribution_type and reward_type are UTF-8 strings. The chain ID's leaf field is SHA-256 of the string. A distribution type or reward type ID's leaf field is its UTF-8 bytes right-padded with zeros to 32 when it is at most 32 bytes, and SHA-256 of its UTF-8 bytes when longer (FB-4; Tree Format section 3). IDs never contain a zero byte, so the padding is never ambiguous.",
			"A reward leaf's attributes are its attribute values already encoded as 32-byte fields, in the order of its reward type's attribute fields, with \"\" for an optional field that has no value; attribute_values, when present, gives each one's kind and value before encoding, as a field encoding of that kind. The attributes hash (Tree Format 4.1, D-186) is SHA-256 of the concatenation of, for each field in order, SHA-256 of its 32-byte value, or 32 zero bytes for a field with no value; it is 32 zero bytes, with nothing hashed, when no field has a value or there are no fields.",
			"reward_denom is a UTF-8 string of at most 32 bytes; the leaf field is its bytes right-padded with zeros to 32. A longer one is rejected: the Tree format hashes it, which the module does not support yet (D-146).",
			"The reward-type totals hash is SHA-256 of one 64-byte pair per reward type, the encoded reward type ID (as in a leaf: plain up to 32 bytes, SHA-256 above) || uint256 amount, concatenated in ascending byte order of the reward type ID strings (their UTF-8 bytes, as unsigned bytes; a string before any longer string it starts); 32 zero bytes if there are none. Input order does not matter and a duplicated reward type is an error.",
			"summary_leaf_count is the number of leaves in the summary subtree, the distribution summary included, so at least 1; the summary proof is the aunts of position 0 of a subtree of that many leaves.",
			"Trees follow RFC 6962 as CometBFT crypto/merkle builds them: leaf = SHA-256(0x00||leaf), inner = SHA-256(0x01||left||right), split at the largest power of two below n, empty tree = SHA-256(\"\"). Aunts are listed from the leaf's sibling up to the root's child.",
			"Root = SHA-256(0x02 || summaryRoot || rewardsRoot).",
			"Proof verification takes the position from the reward leaf's index field and the tree size from the stored reward count, never from the proof.",
		},
		FieldEncodings: []FieldEncodingVector{
			{Name: "uint256 zero", Kind: "uint256", Input: "0"},
			{Name: "uint256 one", Kind: "uint256", Input: "1"},
			{Name: "uint256 unix day 20176", Kind: "uint256", Input: "20176"},
			{Name: "uint256 max uint64", Kind: "uint256", Input: "18446744073709551615"},
			{Name: "uint256 2^64", Kind: "uint256", Input: "18446744073709551616"},
			{Name: "uint256 7186.85831622 TSC in 18-decimal base units", Kind: "uint256", Input: "7186858316220000000000"},
			{Name: "uint256 max", Kind: "uint256", Input: "115792089237316195423570985008687907853269984665640564039457584007913129639935"},
			{Name: "uint256 2^256 is rejected", Kind: "uint256", Input: "115792089237316195423570985008687907853269984665640564039457584007913129639936"},
			{Name: "uint256 negative is rejected", Kind: "uint256", Input: "-1"},
			{Name: "leaf type reward", Kind: "leaf_type", Input: "1"},
			{Name: "leaf type distribution summary", Kind: "leaf_type", Input: "2"},
			{Name: "leaf type commitment", Kind: "leaf_type", Input: "3"},
			{Name: "address 20 bytes", Kind: "address", Input: recipient("addr20", 20)},
			{Name: "address 32 bytes", Kind: "address", Input: recipient("addr32", 32)},
			{Name: "address empty is rejected", Kind: "address", Input: ""},
			{Name: "address 33 bytes is rejected", Kind: "address", Input: recipient("addr32", 32) + "ff"},
			{Name: "address 19 bytes is rejected", Kind: "address", Input: recipient("addr20", 20)[2:]},
			{Name: "address 21 bytes is rejected", Kind: "address", Input: recipient("addr20", 20) + "ff"},
			{Name: "address 31 bytes is rejected", Kind: "address", Input: recipient("addr32", 32)[2:]},
			{Name: "address 32 bytes with twelve leading zero bytes is rejected", Kind: "address", Input: strings.Repeat("00", 12) + recipient("addr20", 20)},
			{Name: "address 32 bytes with eleven leading zero bytes", Kind: "address", Input: strings.Repeat("00", 11) + "01" + recipient("addr20", 20)},
			{Name: "bytes32", Kind: "bytes32", Input: vBytes32},
			{Name: "bytes32 of 31 bytes is rejected", Kind: "bytes32", Input: vBytes32[:62]},
			{Name: "chain id hash", Kind: "string_id", Input: vChainID},
			{Name: "distribution type id network, plain", Kind: "type_id", Input: "network"},
			{Name: "distribution type id staking, plain", Kind: "type_id", Input: "staking"},
			{Name: "distribution type id of 32 bytes, the longest, plain", Kind: "type_id", Input: dist32},
			{Name: "reward type id network.node.nano, plain", Kind: "type_id", Input: "network.node.nano"},
			{Name: "reward type id of 31 bytes, plain", Kind: "type_id", Input: id31},
			{Name: "reward type id of 32 bytes, plain", Kind: "type_id", Input: id32},
			{Name: "reward type id of 33 bytes, hashed", Kind: "type_id", Input: id33},
			{Name: "reward type id of 64 bytes, the longest, hashed", Kind: "type_id", Input: id64},
			{Name: "date 1970-01-01", Kind: "date", Input: "1970-01-01"},
			{Name: "date 2025-03-29 (unix day 20176)", Kind: "date", Input: "2025-03-29"},
			{Name: "date 2025-11-14", Kind: "date", Input: "2025-11-14"},
			{Name: "reward denomination utsc", Kind: "reward_denom", Input: "utsc"},
			{Name: "reward denomination of 32 bytes", Kind: "reward_denom", Input: "ibc/0123456789abcdef0123456789ab"},
			{Name: "reward denomination of 33 bytes is rejected", Kind: "reward_denom", Input: "ibc/0123456789abcdef0123456789abc"},
		},
		AttributesHashes: []AttributesHashVector{
			{Name: "no attributes gives zeros", Values: []string{}},
			{Name: "one date field (network.node.nano issued 2025-03-29)", Values: []string{issued}},
			{Name: "two fields", Values: []string{issued, nonce}},
			{Name: "the same two fields in the other order (another hash)", Values: []string{nonce, issued}},
			// The Tree Format's example (4.1): an optional date and an
			// optional uint.
			{Name: "optional date and uint, neither with a value, gives zeros", Values: []string{"", ""}},
			{Name: "optional date with no value, uint 7 (Tree Format 4.1)", Values: []string{"", merkle.Uint64Word(7).Hex()}},
			{Name: "optional date with no value, uint 0 (Tree Format 4.1): zero is not no value", Values: []string{"", merkle.Uint64Word(0).Hex()}},
			{Name: "date 2026-08-02, uint 7 (Tree Format 4.1)", Values: []string{merkle.Uint64Word(20667).Hex(), merkle.Uint64Word(7).Hex()}},
		},
		RewardLeaves: []RewardLeafVector{
			{Name: "network trust, 20-byte recipient, no attributes", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 0,
				Recipient: recipient("alice", 20), RewardType: "network.node.trust",
				Amount: "12345678900000000000", Attributes: []string{}}},
			{Name: "network nano with issued date attribute", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 7,
				Recipient: recipient("bob", 20), RewardType: "network.node.nano",
				Amount: "617284500000000000", Attributes: []string{issued}}},
			{Name: "staking validator, 32-byte recipient", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "staking", Day: 20406, Index: 2,
				Recipient: recipient("carol", 32), RewardType: "staking.validator",
				Amount: "1", Attributes: []string{}}},
			{Name: "smallest amount at a large index", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "staking", Day: 20406, Index: 99999,
				Recipient: recipient("dave", 20), RewardType: "staking.delegator",
				Amount: "1", Attributes: []string{}}},
			{Name: "largest amount, 2^256 - 1", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "staking", Day: 20406, Index: 3,
				Recipient: recipient("erin", 20), RewardType: "staking.validator",
				Amount: vMax, Attributes: []string{}}},
			{Name: "optional fields: a date with no value, then uint 0", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 12,
				Recipient: recipient("grace", 20), RewardType: "network.node.optional",
				Amount: "1000000000000000000",
				AttributeValues: []AttributeValue{
					{Kind: "none"},
					{Kind: "uint256", Input: "0"},
				}}},
			{Name: "optional fields, none with a value: attributes hash is zeros", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 13,
				Recipient: recipient("grace", 20), RewardType: "network.node.optional",
				Amount: "1000000000000000000",
				AttributeValues: []AttributeValue{
					{Kind: "none"},
					{Kind: "none"},
				}}},
			{Name: "every attribute kind: date, uint256, address and bytes32, in field order", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 11,
				Recipient: recipient("frank", 32), RewardType: "network.node.kinds",
				Amount: "1000000000000000000",
				AttributeValues: []AttributeValue{
					{Kind: "date", Input: "2025-03-29"},
					{Kind: "uint256", Input: "18446744073709551616"},
					{Kind: "address", Input: recipient("operator", 20)},
					{Kind: "bytes32", Input: vBytes32},
				}}},
			{Name: "reward type id of 31 bytes, plain", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 13,
				Recipient: recipient("heidi", 20), RewardType: id31,
				Amount: "1000000000000000000", Attributes: []string{}}},
			{Name: "reward type id of 32 bytes, plain", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 14,
				Recipient: recipient("heidi", 20), RewardType: id32,
				Amount: "2000000000000000000", Attributes: []string{}}},
			{Name: "reward type id of 33 bytes, hashed", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 15,
				Recipient: recipient("heidi", 20), RewardType: id33,
				Amount: "3000000000000000000", Attributes: []string{}}},
			{Name: "distribution type id of 32 bytes, plain", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: dist32, Day: 20406, Index: 0,
				Recipient: recipient("ivan", 20), RewardType: dist32 + ".x",
				Amount: "1", Attributes: []string{}}},
			{Name: "a reward type with two attribute fields: issued date, then node index", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 12,
				Recipient: recipient("grace", 20), RewardType: "network.node.pair",
				Amount: "617284500000000000",
				AttributeValues: []AttributeValue{
					{Kind: "date", Input: "2025-03-29"},
					{Kind: "uint256", Input: "7"},
				}}},
			{Name: "the same two values in the wrong order give another leaf", Input: RewardLeafInput{
				ChainID: vChainID, DistributionType: "network", Day: 20406, Index: 12,
				Recipient: recipient("grace", 20), RewardType: "network.node.pair",
				Amount: "617284500000000000",
				AttributeValues: []AttributeValue{
					{Kind: "uint256", Input: "7"},
					{Kind: "date", Input: "2025-03-29"},
				}}},
		},
		TotalsHashes: []TotalsHashVector{
			{Name: "no totals gives zeros", Totals: []TotalInput{}},
			{Name: "one total", Totals: tscOrder[:1]},
			{Name: "three totals in one order", Totals: tscOrder},
			{Name: "same three totals reversed (same hash)", Totals: reversed},
			{Name: "same three totals rotated (same hash)", Totals: rotated},
			{Name: "duplicated reward type is rejected", Totals: duplicated},
			{Name: "two totals whose ID hashes sort the other way: sorted by the ID strings", Totals: byString},
			{Name: "the same two totals listed in hash order (same hash)", Totals: []TotalInput{byString[1], byString[0]}},
			{Name: "an ID before a longer ID it starts: the shorter first", Totals: prefixed},
			{Name: "punctuation, digits and letters: by raw bytes, '.' < digits < '_' < letters", Totals: punctuation},
			{Name: "the same four totals in byte order (same hash)", Totals: []TotalInput{punctuation[3], punctuation[2], punctuation[1], punctuation[0]}},
			{Name: "reward type IDs of 31, 32 and 33 bytes: plain, plain, hashed", Totals: lengths},
			{Name: "the same three totals in byte order (same hash)", Totals: []TotalInput{lengths[1], lengths[0], lengths[2]}},
			{Name: "short IDs: the same two names as the long ones, plain", Totals: []TotalInput{
				{RewardType: "network.node.nano", Amount: "617284500000000000"},
				{RewardType: "network.node.trust", Amount: "12345678900000000000"},
			}},
		},
		SummaryLeaves: []SummaryLeafVector{
			{Name: "staking summary, totals in one order", Input: summary(tscOrder, "1437371663240000000000", 1200, 1)},
			{Name: "staking summary, totals reversed (same leaf)", Input: summary(reversed, "1437371663240000000000", 1200, 1)},
			{Name: "staking summary, totals rotated (same leaf)", Input: summary(rotated, "1437371663240000000000", 1200, 1)},
			{Name: "staking summary, duplicated reward type is rejected", Input: summary(duplicated, "1437371663240000000000", 1200, 1)},
			{Name: "empty tree summary", Input: summary([]TotalInput{}, "0", 0, 1)},
			{Name: "summary with two further summary leaves", Input: summary(tscOrder[:1], "300000000000000000000", 3, 3)},
			{Name: "staking summary paid in a 32-byte denomination", Input: withDenom(summary(tscOrder, "1437371663240000000000", 1200, 1), "ibc/0123456789abcdef0123456789ab")},
			{Name: "staking summary, a 33-byte denomination is rejected", Input: withDenom(summary(tscOrder, "1437371663240000000000", 1200, 1), "ibc/0123456789abcdef0123456789abc")},
			{Name: "network summary whose reward types sort otherwise by hash", Input: func() SummaryLeafInput {
				in := summary(byString, "12962963400000000000", 2, 1)
				in.DistributionType = "network"
				return in
			}()},
			{Name: "largest reward total, 2^256 - 1, in one reward type", Input: summary([]TotalInput{{RewardType: "staking.validator", Amount: vMax}}, vMax, 1, 1)},
			{Name: "every field away from its default: algorithm version 3, snapshot height 2^63 - 1", Input: func() SummaryLeafInput {
				in := summary(prefixed, "3000000000000000000", 2, 2)
				in.AlgorithmVersion = 3
				in.SnapshotHeight = 9223372036854775807
				return in
			}()},
			{Name: "network summary with reward type IDs of 31, 32 and 33 bytes", Input: func() SummaryLeafInput {
				in := summary(lengths, "6000000000000000000", 3, 1)
				in.DistributionType = "network"
				return in
			}()},
			{Name: "summary of a 32-byte distribution type id, plain", Input: func() SummaryLeafInput {
				in := summary([]TotalInput{{RewardType: dist32 + ".x", Amount: "1"}}, "1", 1, 1)
				in.DistributionType = dist32
				return in
			}()},
		},
	}

	for _, n := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 13, 16} {
		v.Trees = append(v.Trees, treeSpec(fmt.Sprintf("rewards subtree of %d leaves", n), n))
	}

	// Complete distributions.
	three := treeSpec("dist-a", 3)
	var distLeaves []RewardLeafInput
	for i, l := range three.Leaves {
		distLeaves = append(distLeaves, RewardLeafInput{
			ChainID: vChainID, DistributionType: "staking", Day: 20406, Index: uint64(i),
			Recipient: l.Recipient, RewardType: "staking.validator", Amount: l.Amount, Attributes: []string{},
		})
	}
	extra1 := hex.EncodeToString([]byte("further summary leaf one: application-defined bytes"))
	extra2 := hex.EncodeToString(make([]byte, 64))
	v.Distributions = []DistributionVector{
		{Name: "three rewards, summary alone in its subtree",
			Summary:              summary([]TotalInput{{RewardType: "staking.validator", Amount: "6000000000000411"}}, "6000000000000411", 3, 1),
			FurtherSummaryLeaves: []string{},
			RewardLeaves:         distLeaves},
		{Name: "three rewards, summary plus two further summary leaves",
			Summary:              summary([]TotalInput{{RewardType: "staking.validator", Amount: "6000000000000411"}}, "6000000000000411", 3, 3),
			FurtherSummaryLeaves: []string{extra1, extra2},
			RewardLeaves:         distLeaves},
		{Name: "empty tree: nothing to pay",
			Summary:              summary([]TotalInput{}, "0", 0, 1),
			FurtherSummaryLeaves: []string{},
			RewardLeaves:         []RewardLeafInput{}},
	}
	return v
}

// withDenom returns in with its reward denomination set to denom.
func withDenom(in SummaryLeafInput, denom string) SummaryLeafInput {
	in.RewardDenom = denom
	return in
}

// forged builds the forged-proof scenario's attempts ("A forged proof using
// an inner node is rejected") against a five-leaf rewards subtree.
func forged(t testing.TB) []ForgedProofVector {
	t.Helper()
	tv := treeSpec("s17", 5)
	leaves := treeLeaves(t, tv)
	root, proofs, err := merkletest.RewardsTree(leaves)
	require.NoError(t, err)

	encoded := make([][]byte, 5)
	h := make([]merkle.Word, 5)
	for i, l := range leaves {
		encoded[i], err = l.Encode()
		require.NoError(t, err)
		h[i] = merkle.LeafHash(encoded[i])
	}
	n01 := merkletest.InnerHash(h[0], h[1])
	n23 := merkletest.InnerHash(h[2], h[3])
	n0123 := merkletest.InnerHash(n01, n23)
	require.Equal(t, root, merkletest.InnerHash(n0123, h[4]), "forged-proof tree shape")
	require.Equal(t, []merkle.Word{h[3], n01, h[4]}, proofs[2], "forged proof: leaf 2 needs h3, n01, h4")
	require.Equal(t, []merkle.Word{n0123}, proofs[4], "forged proof: leaf 4 needs n0123")

	// A summary subtree and the joined root for case D.
	sl, err := summaryLeaf(t, SummaryLeafInput{
		TreeFormatVersion: 1, ChainID: vChainID, DistributionType: "network", Day: tv.Day, AlgorithmVersion: 1,
		SnapshotHeight: 9400000, RewardDenom: vDenom, RewardCount: 5, RewardTotal: "15000000000001370",
		RewardTypeTotals: []TotalInput{}, SummaryLeafCount: 2,
	})
	require.NoError(t, err)
	summaryRoot, summaryAunts, err := merkletest.SummaryTree(sl, [][]byte{[]byte("extra")})
	require.NoError(t, err)
	joined := merkle.Join(summaryRoot, root)

	in := func(i int) RewardLeafInput {
		return RewardLeafInput{
			ChainID: tv.ChainID, DistributionType: tv.DistributionType, Day: tv.Day, Index: uint64(i),
			Recipient: tv.Leaves[i].Recipient, RewardType: tv.Leaves[i].RewardType, Amount: tv.Leaves[i].Amount,
			Attributes: []string{},
		}
	}
	withIndex := func(r RewardLeafInput, idx uint64) RewardLeafInput { r.Index = idx; return r }
	// A reward leaf carrying some of the summary leaf's values (its reward
	// count as the recipient word, its total as the amount): only the proof
	// check, and the leaf type it hashes, can refuse it.
	summaryAsReward := RewardLeafInput{
		ChainID: vChainID, DistributionType: "network", Day: tv.Day, Index: 0,
		Recipient: hex.EncodeToString(merkle.Uint64Word(5).Bytes()), RewardType: "network.node.trust",
		Amount: "15000000000001370", Attributes: []string{},
	}

	rr := root.Hex()
	return []ForgedProofVector{
		{Name: "control: leaf 2 with its valid proof", Scenario: "forged proof", RewardsRoot: rr, RewardCount: 5,
			Leaf: in(2), Aunts: hexWords(proofs[2]), Expected: "accept"},
		{Name: "control: leaf 4 with its valid proof", Scenario: "forged proof", RewardsRoot: rr, RewardCount: 5,
			Leaf: in(4), Aunts: hexWords(proofs[4]), Expected: "accept"},
		{Name: "A: inner node n23 passed off as a leaf, siblings [n01, h4], claimed at index 1",
			Scenario: "forged proof A", RewardsRoot: rr, RewardCount: 5,
			Leaf: in(1), Aunts: hexWords([]merkle.Word{n01, h[4]}), Expected: "reject"},
		{Name: "A: inner node n23 passed off as a leaf, siblings [n01, h4], claimed at index 2",
			Scenario: "forged proof A", RewardsRoot: rr, RewardCount: 5,
			Leaf: in(2), Aunts: hexWords([]merkle.Word{n01, h[4]}), Expected: "reject"},
		{Name: "B: leaf 0 of a 2-leaf tree [n0123, h4] with sibling [h4]; total is the stored 5",
			Scenario: "forged proof B", RewardsRoot: rr, RewardCount: 5,
			Leaf: in(0), Aunts: hexWords([]merkle.Word{h[4]}), Expected: "reject"},
		{Name: "B: leaf 4 proof replayed with a smaller stored count",
			Scenario: "forged proof B", RewardsRoot: rr, RewardCount: 2,
			Leaf: in(4), Aunts: hexWords(proofs[4]), Expected: "reject"},
		{Name: "C: summary leaf's values claimed as reward 0 with the summary leaf's aunts",
			Scenario: "forged proof C", RewardsRoot: rr, RewardCount: 5,
			Leaf: summaryAsReward, Aunts: hexWords(summaryAunts), Expected: "reject"},
		{Name: "C: summary leaf's values claimed as reward 0 against the summary root",
			Scenario: "forged proof C", RewardsRoot: summaryRoot.Hex(), RewardCount: 2,
			Leaf: summaryAsReward, Aunts: hexWords(summaryAunts), Expected: "reject"},
		{Name: "D: valid leaf 2 checked against the joined root",
			Scenario: "forged proof D", RewardsRoot: joined.Hex(), RewardCount: 5,
			Leaf: in(2), Aunts: hexWords(proofs[2]), Expected: "reject"},
		{Name: "D: valid leaf 2 with the summary root appended as a top-level aunt",
			Scenario: "forged proof D", RewardsRoot: rr, RewardCount: 5,
			Leaf: in(2), Aunts: hexWords(append(append([]merkle.Word{}, proofs[2]...), summaryRoot)), Expected: "reject"},
		{Name: "D: valid leaf 2 with the summary root appended, against the joined root",
			Scenario: "forged proof D", RewardsRoot: joined.Hex(), RewardCount: 5,
			Leaf: in(2), Aunts: hexWords(append(append([]merkle.Word{}, proofs[2]...), summaryRoot)), Expected: "reject"},
		{Name: "E: leaf 2's data replayed at position 3 with position 3's aunts",
			Scenario: "forged proof E", RewardsRoot: rr, RewardCount: 5,
			Leaf: withIndex(in(2), 3), Aunts: hexWords(proofs[3]), Expected: "reject"},
		{Name: "E: leaf 2's data, index 2, with position 3's aunts",
			Scenario: "forged proof E", RewardsRoot: rr, RewardCount: 5,
			Leaf: in(2), Aunts: hexWords(proofs[3]), Expected: "reject"},
		{Name: "index equal to the reward count",
			Scenario: "index range", RewardsRoot: rr, RewardCount: 5,
			Leaf: withIndex(in(4), 5), Aunts: hexWords(proofs[4]), Expected: "reject"},
		{Name: "any claim against an empty rewards subtree",
			Scenario: "index range", RewardsRoot: merkletest.SubtreeRoot(nil).Hex(), RewardCount: 0,
			Leaf: in(0), Aunts: []string{}, Expected: "reject"},
		{Name: "amount changed by one base unit",
			Scenario: "forged proof", RewardsRoot: rr, RewardCount: 5,
			Leaf:  func() RewardLeafInput { r := in(2); r.Amount = "3000000000000275"; return r }(),
			Aunts: hexWords(proofs[2]), Expected: "reject"},
	}
}

// ---------------------------------------------------------------------------
// Generation.

func generate(t *testing.T) Vectors {
	v := inputs()

	for i := range v.FieldEncodings {
		exp, errStr := encodeField(t, v.FieldEncodings[i])
		v.FieldEncodings[i].Expected, v.FieldEncodings[i].Error = exp, errStr
	}
	for i := range v.AttributesHashes {
		v.AttributesHashes[i].Expected = merkle.AttributesHash(parseAttributes(t, v.AttributesHashes[i].Values)).Hex()
	}
	for i := range v.RewardLeaves {
		in := &v.RewardLeaves[i].Input
		if len(in.AttributeValues) > 0 {
			in.Attributes = attributeWords(t, in.AttributeValues)
		}
		b, err := rewardLeaf(t, *in).Encode()
		require.NoError(t, err)
		v.RewardLeaves[i].ExpectedLeaf = hex.EncodeToString(b)
		v.RewardLeaves[i].ExpectedLeafHash = merkle.LeafHash(b).Hex()
	}
	for i := range v.TotalsHashes {
		w, err := merkle.RewardTypeTotalsHash(totals(t, v.TotalsHashes[i].Totals))
		if errors.Is(err, merkle.ErrDuplicateRewardType) {
			v.TotalsHashes[i].Error = "duplicate_reward_type"
			continue
		}
		require.NoError(t, err)
		v.TotalsHashes[i].Expected = w.Hex()
	}
	for i := range v.SummaryLeaves {
		sl, err := summaryLeaf(t, v.SummaryLeaves[i].Input)
		if errors.Is(err, merkle.ErrDuplicateRewardType) {
			v.SummaryLeaves[i].Error = "duplicate_reward_type"
			continue
		}
		if errors.Is(err, merkle.ErrValueOutOfRange) {
			v.SummaryLeaves[i].Error = "out_of_range"
			continue
		}
		require.NoError(t, err)
		b, err := sl.Encode()
		require.NoError(t, err)
		v.SummaryLeaves[i].ExpectedLeaf = hex.EncodeToString(b)
		v.SummaryLeaves[i].ExpectedLeafHash = merkle.LeafHash(b).Hex()
	}
	for i := range v.Trees {
		root, proofs, err := merkletest.RewardsTree(treeLeaves(t, v.Trees[i]))
		require.NoError(t, err)
		v.Trees[i].ExpectedRoot = root.Hex()
		v.Trees[i].Proofs = make([]ProofVector, len(proofs))
		for j, p := range proofs {
			v.Trees[i].Proofs[j] = ProofVector{Index: uint64(j), Aunts: hexWords(p)}
		}
	}
	for i := range v.Distributions {
		d := &v.Distributions[i]
		sRoot, sAunts, rRoot, rProofs := buildDistribution(t, *d)
		d.ExpectedSummaryRoot, d.ExpectedRewardsRoot = sRoot.Hex(), rRoot.Hex()
		d.ExpectedRoot = merkle.Join(sRoot, rRoot).Hex()
		d.SummaryAunts = hexWords(sAunts)
		d.RewardProofs = make([]ProofVector, len(rProofs))
		for j, p := range rProofs {
			d.RewardProofs[j] = ProofVector{Index: uint64(j), Aunts: hexWords(p)}
		}
	}
	// Joins of the subtree roots above, plus two fixed inputs.
	empty := merkletest.SubtreeRoot(nil)
	v.Joins = []JoinVector{
		{Name: "zeros and zeros", SummaryRoot: merkle.ZeroWord.Hex(), RewardsRoot: merkle.ZeroWord.Hex()},
		{Name: "empty summary subtree and empty rewards subtree", SummaryRoot: empty.Hex(), RewardsRoot: empty.Hex()},
		{Name: "order matters: swapped", SummaryRoot: v.Trees[3].ExpectedRoot, RewardsRoot: v.Trees[5].ExpectedRoot},
		{Name: "order matters: original", SummaryRoot: v.Trees[5].ExpectedRoot, RewardsRoot: v.Trees[3].ExpectedRoot},
	}
	for i := range v.Joins {
		v.Joins[i].Expected = merkle.Join(mustHexWord(t, v.Joins[i].SummaryRoot), mustHexWord(t, v.Joins[i].RewardsRoot)).Hex()
	}
	v.ForgedProofs = forged(t)
	return v
}

func buildDistribution(t testing.TB, d DistributionVector) (merkle.Word, []merkle.Word, merkle.Word, [][]merkle.Word) {
	t.Helper()
	sl, err := summaryLeaf(t, d.Summary)
	require.NoError(t, err)
	extra := make([][]byte, len(d.FurtherSummaryLeaves))
	for i, e := range d.FurtherSummaryLeaves {
		extra[i], err = hex.DecodeString(e)
		require.NoError(t, err)
	}
	sRoot, sAunts, err := merkletest.SummaryTree(sl, extra)
	require.NoError(t, err)
	leaves := make([]merkle.RewardLeaf, len(d.RewardLeaves))
	for i, l := range d.RewardLeaves {
		leaves[i] = rewardLeaf(t, l)
	}
	rRoot, rProofs, err := merkletest.RewardsTree(leaves)
	require.NoError(t, err)
	return sRoot, sAunts, rRoot, rProofs
}

// ---------------------------------------------------------------------------
// The test.

func loadVectors(t *testing.T) Vectors {
	t.Helper()
	raw, err := os.ReadFile(vectorsPath)
	require.NoError(t, err)
	var v Vectors
	require.NoError(t, json.Unmarshal(raw, &v))
	return v
}

func TestGoldenVectors(t *testing.T) {
	if *update {
		v := generate(t)
		out, err := json.MarshalIndent(v, "", "  ")
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(vectorsPath), 0o755))
		require.NoError(t, os.WriteFile(vectorsPath, append(out, '\n'), 0o644))
		t.Logf("wrote %s; run testdata/crosscheck.py before committing", vectorsPath)
	}

	v := loadVectors(t)
	require.Equal(t, "distro-v2-merkle-vectors", v.Format)

	// The stored file must be exactly what the inputs above generate, so the
	// inputs and the file cannot drift apart.
	regenerated := generate(t)
	require.Equal(t, regenerated, v, "testdata/vectors.json is stale: rerun with -update and the cross-check")

	t.Run("field encodings", func(t *testing.T) {
		require.NotEmpty(t, v.FieldEncodings)
		require.Len(t, id31, 31)
		require.Len(t, id32, 32)
		require.Len(t, id33, 33)
		require.Len(t, id64, 64)
		require.Len(t, dist32, 32)
		plain := func(s string) string {
			b := make([]byte, 32)
			copy(b, s)
			return hex.EncodeToString(b)
		}
		sawPlain, sawHashed := 0, 0
		for _, fv := range v.FieldEncodings {
			if fv.Kind != "type_id" {
				continue
			}
			if len(fv.Input) <= 32 {
				require.Equal(t, plain(fv.Input), fv.Expected, "%s: its text, right-padded", fv.Name)
				sawPlain++
			} else {
				require.Equal(t, hex.EncodeToString(merkle.HashBytes([]byte(fv.Input)).Bytes()), fv.Expected, "%s: its SHA-256", fv.Name)
				sawHashed++
			}
		}
		require.GreaterOrEqual(t, sawPlain, 3)
		require.GreaterOrEqual(t, sawHashed, 2)
		for _, fv := range v.FieldEncodings {
			got, errStr := encodeField(t, fv)
			require.Equal(t, fv.Error, errStr, fv.Name)
			require.Equal(t, fv.Expected, got, fv.Name)
		}
	})

	t.Run("attributes hashes", func(t *testing.T) {
		for _, mv := range v.AttributesHashes {
			require.Equal(t, mv.Expected, merkle.AttributesHash(parseAttributes(t, mv.Values)).Hex(), mv.Name)
		}
		require.Equal(t, merkle.ZeroWord.Hex(), v.AttributesHashes[0].Expected)
	})

	t.Run("reward leaves", func(t *testing.T) {
		for _, rv := range v.RewardLeaves {
			if len(rv.Input.AttributeValues) > 0 {
				require.Equal(t, attributeWords(t, rv.Input.AttributeValues), rv.Input.Attributes, rv.Name)
			}
			require.Equal(t, merkle.Uint64Word(1).Hex(), rv.ExpectedLeaf[:2*32], "%s: leaf type 1 alone", rv.Name)
			b, err := rewardLeaf(t, rv.Input).Encode()
			require.NoError(t, err)
			require.Len(t, b, merkle.RewardLeafSize, rv.Name)
			require.Equal(t, rv.ExpectedLeaf, hex.EncodeToString(b), rv.Name)
			require.Equal(t, rv.ExpectedLeafHash, merkle.LeafHash(b).Hex(), rv.Name)
		}
	})

	t.Run("reward-type totals hashes", func(t *testing.T) {
		var sawReorder, sawDuplicate bool
		for _, tv := range v.TotalsHashes {
			w, err := merkle.RewardTypeTotalsHash(totals(t, tv.Totals))
			if tv.Error != "" {
				require.ErrorIs(t, err, merkle.ErrDuplicateRewardType, tv.Name)
				sawDuplicate = true
				continue
			}
			require.NoError(t, err, tv.Name)
			require.Equal(t, tv.Expected, w.Hex(), tv.Name)
		}
		// Reordered inputs give one hash.
		require.Equal(t, v.TotalsHashes[2].Expected, v.TotalsHashes[3].Expected)
		require.Equal(t, v.TotalsHashes[2].Expected, v.TotalsHashes[4].Expected)
		require.Equal(t, v.TotalsHashes[6].Expected, v.TotalsHashes[7].Expected)
		sawReorder = true
		// The sort rule: the pairs follow the ID strings' byte order. Vector
		// 6's two IDs sort the other way by their hashes, so the rule shows.
		pairs := func(ids ...TotalInput) string {
			var buf []byte
			for _, x := range ids {
				amt, err := merkle.Uint256Word(mustBig(t, x.Amount))
				require.NoError(t, err)
				id := typeIDWord(x.RewardType)
				buf = append(buf, id[:]...)
				buf = append(buf, amt[:]...)
			}
			return hex.EncodeToString(merkle.HashBytes(buf).Bytes())
		}
		s := v.TotalsHashes[6].Totals
		require.Less(t, s[0].RewardType, s[1].RewardType, "listed in string order")
		require.Greater(t, len(s[0].RewardType), merkle.MaxPlainTypeIDBytes, "hashed")
		require.Greater(t, len(s[1].RewardType), merkle.MaxPlainTypeIDBytes, "hashed")
		h0, h1 := typeIDWord(s[0].RewardType), typeIDWord(s[1].RewardType)
		require.Positive(t, bytes.Compare(h0[:], h1[:]), "the hashes sort the other way")
		require.Equal(t, pairs(s[0], s[1]), v.TotalsHashes[6].Expected)
		require.NotEqual(t, pairs(s[1], s[0]), v.TotalsHashes[6].Expected)
		// Raw byte order, spelled out rather than sorted here: vector 8 is
		// listed longest first, vector 9 in reverse byte order.
		p := v.TotalsHashes[8].Totals
		require.Equal(t, "network.node", p[1].RewardType)
		require.Equal(t, pairs(p[1], p[0]), v.TotalsHashes[8].Expected, "the shorter ID first")
		q := v.TotalsHashes[9].Totals
		require.Equal(t, []string{"network.nodea", "network.node_a", "network.node2", "network.node.a"},
			[]string{q[0].RewardType, q[1].RewardType, q[2].RewardType, q[3].RewardType})
		require.Equal(t, pairs(q[3], q[2], q[1], q[0]), v.TotalsHashes[9].Expected, "'.' < digits < '_' < letters")
		require.Equal(t, v.TotalsHashes[9].Expected, v.TotalsHashes[10].Expected)
		// IDs of 31 and 32 bytes go into their pairs as text, one of 33
		// bytes as its hash (FB-4), in string order: "…thirty_one…" <
		// "…thirty_three…" < "…thirty_two…".
		l := v.TotalsHashes[11].Totals
		require.Equal(t, []string{id33, id31, id32}, []string{l[0].RewardType, l[1].RewardType, l[2].RewardType})
		require.Equal(t, pairs(l[1], l[0], l[2]), v.TotalsHashes[11].Expected)
		require.NotEqual(t, pairs(l[1], l[2], l[0]), v.TotalsHashes[11].Expected, "not by length")
		require.Equal(t, v.TotalsHashes[11].Expected, v.TotalsHashes[12].Expected)
		// The short names of vector 13 are plain, so its hash is not vector
		// 6's, whose long names are hashed.
		require.NotEqual(t, v.TotalsHashes[6].Expected, v.TotalsHashes[13].Expected)
		require.True(t, sawReorder && sawDuplicate)
		require.Equal(t, merkle.ZeroWord.Hex(), v.TotalsHashes[0].Expected)
	})

	t.Run("summary leaves", func(t *testing.T) {
		for _, sv := range v.SummaryLeaves {
			sl, err := summaryLeaf(t, sv.Input)
			switch sv.Error {
			case "":
			case "out_of_range":
				require.ErrorIs(t, err, merkle.ErrValueOutOfRange, sv.Name)
				continue
			default:
				require.ErrorIs(t, err, merkle.ErrDuplicateRewardType, sv.Name)
				continue
			}
			require.NoError(t, err)
			b, err := sl.Encode()
			require.NoError(t, err)
			require.Len(t, b, merkle.SummaryLeafSize, sv.Name)
			require.Equal(t, sv.ExpectedLeaf, hex.EncodeToString(b), sv.Name)
			require.Equal(t, sv.ExpectedLeafHash, merkle.LeafHash(b).Hex(), sv.Name)
		}
		// Totals given out of order give the same leaf.
		require.Equal(t, v.SummaryLeaves[0].ExpectedLeaf, v.SummaryLeaves[1].ExpectedLeaf)
		require.Equal(t, v.SummaryLeaves[0].ExpectedLeaf, v.SummaryLeaves[2].ExpectedLeaf)
		require.Equal(t, "duplicate_reward_type", v.SummaryLeaves[3].Error)
		// The denomination is the field at offset 224: only it differs between
		// the first leaf and the one paid in a 32-byte denomination.
		first, wide := v.SummaryLeaves[0], v.SummaryLeaves[6]
		require.Equal(t, first.ExpectedLeaf[:2*224], wide.ExpectedLeaf[:2*224])
		require.NotEqual(t, first.ExpectedLeaf[2*224:2*256], wide.ExpectedLeaf[2*224:2*256])
		require.Equal(t, first.ExpectedLeaf[2*256:], wide.ExpectedLeaf[2*256:])
		// Every summary leaf starts with leaf type 2 alone, then the SDK Tree
		// Format version, 1 (D-172).
		for _, sv := range v.SummaryLeaves {
			if sv.Error != "" {
				continue
			}
			require.Equal(t, merkle.Uint64Word(2).Hex(), sv.ExpectedLeaf[:2*32], sv.Name)
			require.Equal(t, merkle.Uint64Word(1).Hex(), sv.ExpectedLeaf[2*32:2*64], sv.Name)
		}
		require.Equal(t, "out_of_range", v.SummaryLeaves[7].Error)
		// The summary leaf count is the last field: the summary with two
		// further leaves says 3 there.
		require.Equal(t, merkle.Uint64Word(3).Hex(), v.SummaryLeaves[5].ExpectedLeaf[2*352:])
		require.Equal(t, merkle.Uint64Word(1).Hex(), first.ExpectedLeaf[2*352:])
	})

	t.Run("joins", func(t *testing.T) {
		for _, jv := range v.Joins {
			got := merkle.Join(mustHexWord(t, jv.SummaryRoot), mustHexWord(t, jv.RewardsRoot))
			require.Equal(t, jv.Expected, got.Hex(), jv.Name)
		}
		require.NotEqual(t, v.Joins[2].Expected, v.Joins[3].Expected)
	})

	t.Run("trees and proofs", func(t *testing.T) {
		sizes := map[int]bool{}
		for _, tv := range v.Trees {
			leaves := treeLeaves(t, tv)
			root, proofs, err := merkletest.RewardsTree(leaves)
			require.NoError(t, err)
			require.Equal(t, tv.ExpectedRoot, root.Hex(), tv.Name)
			require.Len(t, tv.Proofs, len(leaves), tv.Name)
			for i, pv := range tv.Proofs {
				require.Equal(t, uint64(i), pv.Index)
				require.Equal(t, pv.Aunts, hexWords(proofs[i]), tv.Name)
				require.NoError(t, merkle.VerifyRewardProof(root, uint64(len(leaves)), leaves[i], parseWords(t, pv.Aunts)), "%s index %d", tv.Name, i)
			}
			sizes[len(leaves)] = true
		}
		// An empty tree, a power of two and sizes that are not.
		for _, n := range []int{0, 1, 3, 5, 7, 8, 13, 16} {
			require.True(t, sizes[n], "missing tree size %d", n)
		}
		require.Equal(t, hex.EncodeToString(sha256.New().Sum(nil)), v.Trees[0].ExpectedRoot, "empty tree root is SHA-256 of the empty string")
	})

	t.Run("distributions", func(t *testing.T) {
		for _, d := range v.Distributions {
			sRoot, sAunts, rRoot, rProofs := buildDistribution(t, d)
			require.Equal(t, d.ExpectedSummaryRoot, sRoot.Hex(), d.Name)
			require.Equal(t, d.ExpectedRewardsRoot, rRoot.Hex(), d.Name)
			require.Equal(t, d.ExpectedRoot, merkle.Join(sRoot, rRoot).Hex(), d.Name)
			require.Equal(t, d.SummaryAunts, hexWords(sAunts), d.Name)

			// The vote check: summary leaf + aunts + rewards root give the root.
			sl, err := summaryLeaf(t, d.Summary)
			require.NoError(t, err)
			gotSummaryRoot, err := merkle.VerifyVoteRoot(mustHexWord(t, d.ExpectedRoot), rRoot, sl, parseWords(t, d.SummaryAunts))
			require.NoError(t, err, d.Name)
			require.Equal(t, sRoot, gotSummaryRoot)

			for i, pv := range d.RewardProofs {
				require.Equal(t, pv.Aunts, hexWords(rProofs[i]))
				leaf := rewardLeaf(t, d.RewardLeaves[i])
				require.NoError(t, merkle.VerifyRewardProof(rRoot, d.Summary.RewardCount, leaf, parseWords(t, pv.Aunts)))
			}
		}
	})

	t.Run("forged proofs", func(t *testing.T) {
		seen := map[string]bool{}
		for _, fv := range v.ForgedProofs {
			err := merkle.VerifyRewardProof(mustHexWord(t, fv.RewardsRoot), fv.RewardCount, forgedLeaf(t, fv.Leaf), parseWords(t, fv.Aunts))
			switch fv.Expected {
			case "accept":
				require.NoError(t, err, fv.Name)
			case "reject":
				require.Error(t, err, fv.Name)
			default:
				t.Fatalf("bad expectation %q", fv.Expected)
			}
			seen[fv.Scenario] = true
		}
		for _, s := range []string{"forged proof A", "forged proof B", "forged proof C", "forged proof D", "forged proof E"} {
			require.True(t, seen[s], "missing %s", s)
		}
	})
}
