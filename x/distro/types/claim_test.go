package types_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The fixed chunk layout (D-75): leaf i is in chunk i / 256 at position
// b = i % 256, bit b % 8 from the lowest of byte b / 8.
func TestChunkLayout(t *testing.T) {
	for _, c := range []struct {
		index uint64
		chunk uint64
		byteI int
		mask  byte
	}{
		{0, 0, 0, 0x01}, {7, 0, 0, 0x80}, {8, 0, 1, 0x01}, {255, 0, 31, 0x80}, {256, 1, 0, 0x01},
		{4117, 16, 2, 0x20}, {7002, 27, 11, 0x04}, {48_212, 188, 10, 0x10},
	} {
		chunk, b, mask := types.ChunkOf(c.index)
		require.Equal(t, []any{c.chunk, c.byteI, c.mask}, []any{chunk, b, mask}, c.index)
	}
	bits := make([]byte, types.ChunkBytes)
	bits[0] = 0x01
	require.True(t, types.ChunkBitSet(bits, 0))
	require.True(t, types.ChunkBitSet(bits, 256), "the same position in another chunk")
	require.False(t, types.ChunkBitSet(bits, 1))
	require.False(t, types.ChunkBitSet(bits[:31], 0), "a chunk of the wrong length reads as unset")
	bits[31] = 0xff
	require.Equal(t, uint64(9), types.ChunkSetBits(bits))
}

// A claim's attributes have one entry per field (D-184, D-185): "" is no
// value, allowed only for an optional field; the network's check sees the
// values by name, an optional field with no value left out.
func TestEncodeAttributes(t *testing.T) {
	rt := types.AlgorithmRewardType{Id: "network.node", AttributeFields: []types.AttributeField{
		{Name: "since", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE, Optional: true},
		{Name: "n", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT},
	}}
	ws, err := types.EncodeAttributes(rt, []string{"", "7"})
	require.NoError(t, err)
	require.Len(t, ws, 2)
	require.Nil(t, ws[0], "no value")
	require.NotNil(t, ws[1])
	require.Equal(t, map[string]string{"n": "7"}, types.AttributeMap(rt, []string{"", "7"}))
	ws, err = types.EncodeAttributes(rt, []string{"2026-08-02", "0"})
	require.NoError(t, err)
	require.NotNil(t, ws[0])
	require.Equal(t, map[string]string{"since": "2026-08-02", "n": "0"}, types.AttributeMap(rt, []string{"2026-08-02", "0"}))
	for name, vs := range map[string][]string{
		"required with no value": {"2026-08-02", ""},
		"too few":                {"7"},
		"too many":               {"", "7", ""},
		"none":                   nil,
		"optional, bad form":     {"2026-8-2", "7"},
		"required, bad form":     {"", "07"},
	} {
		_, err := types.EncodeAttributes(rt, vs)
		require.ErrorIs(t, err, types.ErrInvalidAttributes, name)
	}
	ws, err = types.EncodeAttributes(types.AlgorithmRewardType{Id: "network.plain"}, nil)
	require.NoError(t, err)
	require.Empty(t, ws)
}

// Attributes take only their canonical text form, so one leaf has one
// encoding.
func TestEncodeAttribute(t *testing.T) {
	addr := sample.AccAddress()
	raw := sdk.MustAccAddressFromBech32(addr)
	addrWord, err := merkle.AddressWord(raw)
	require.NoError(t, err)
	var maxWord merkle.Word
	for i := range maxWord {
		maxWord[i] = 0xff
	}
	hex64 := strings.Repeat("0a", 32)
	var b32 merkle.Word
	for i := range b32 {
		b32[i] = 0x0a
	}
	for _, c := range []struct {
		kind  types.AttributeKind
		value string
		want  *merkle.Word
	}{
		{types.AttributeKind_ATTRIBUTE_KIND_DATE, "2026-10-21", ptr(merkle.Uint64Word(20747))},
		{types.AttributeKind_ATTRIBUTE_KIND_DATE, "2026-1-21", nil},
		{types.AttributeKind_ATTRIBUTE_KIND_UINT, "0", ptr(merkle.Uint64Word(0))},
		{types.AttributeKind_ATTRIBUTE_KIND_UINT, "42", ptr(merkle.Uint64Word(42))},
		{types.AttributeKind_ATTRIBUTE_KIND_UINT, "042", nil},
		{types.AttributeKind_ATTRIBUTE_KIND_UINT, "+42", nil},
		{types.AttributeKind_ATTRIBUTE_KIND_UINT, "", nil},
		{types.AttributeKind_ATTRIBUTE_KIND_UINT, "115792089237316195423570985008687907853269984665640564039457584007913129639936", nil},
		{types.AttributeKind_ATTRIBUTE_KIND_UINT, "115792089237316195423570985008687907853269984665640564039457584007913129639935", &maxWord},
		{types.AttributeKind_ATTRIBUTE_KIND_ADDRESS, addr, &addrWord},
		{types.AttributeKind_ATTRIBUTE_KIND_ADDRESS, strings.ToUpper(addr), nil},
		{types.AttributeKind_ATTRIBUTE_KIND_BYTES32, hex64, &b32},
		{types.AttributeKind_ATTRIBUTE_KIND_BYTES32, strings.ToUpper(hex64), nil},
		{types.AttributeKind_ATTRIBUTE_KIND_BYTES32, "0x" + hex64[2:], nil},
		{types.AttributeKind_ATTRIBUTE_KIND_UNSPECIFIED, "1", nil},
	} {
		w, err := types.EncodeAttribute(c.kind, c.value)
		if c.want == nil {
			require.Error(t, err, "%s %q", c.kind, c.value)
			continue
		}
		require.NoError(t, err, "%s %q", c.kind, c.value)
		require.Equal(t, *c.want, w)
	}
	require.Equal(t, uint32(20747), mustDay(t, "2026-10-21"))

	// A 32-byte address of twelve zero bytes and a 20-byte address would
	// encode to that address's word: refused. Eleven zero bytes are fine.
	padded := sdk.AccAddress(append(make([]byte, 12), raw...)).String()
	_, err = types.EncodeAttribute(types.AttributeKind_ATTRIBUTE_KIND_ADDRESS, padded)
	require.ErrorIs(t, err, types.ErrInvalidAddress)
	require.ErrorContains(t, err, "must not start with 12 zero bytes")
	eleven := append(append(make([]byte, 11), 0x01), raw...)
	w, err := types.EncodeAttribute(types.AttributeKind_ATTRIBUTE_KIND_ADDRESS, sdk.AccAddress(eleven).String())
	require.NoError(t, err)
	require.Equal(t, eleven, w.Bytes())
}

func ptr(w merkle.Word) *merkle.Word { return &w }

// No value of any kind contains a comma or an equals sign: reward_claimed
// lists a claim's attributes as name=value, separated by commas. Every
// accepted value is in its canonical form, which has neither, and a value
// with either is refused.
func TestAttributeValuesHaveNoSeparators(t *testing.T) {
	addr := sample.AccAddress()
	hex64 := strings.Repeat("0a", 32)
	kinds := map[types.AttributeKind]string{
		types.AttributeKind_ATTRIBUTE_KIND_DATE:    "2026-10-21",
		types.AttributeKind_ATTRIBUTE_KIND_UINT:    "115792089237316195423570985008687907853269984665640564039457584007913129639935",
		types.AttributeKind_ATTRIBUTE_KIND_ADDRESS: addr,
		types.AttributeKind_ATTRIBUTE_KIND_BYTES32: hex64,
	}
	require.Len(t, kinds, len(types.AttributeKind_name)-1, "every kind but UNSPECIFIED")
	for kind, good := range kinds {
		_, err := types.EncodeAttribute(kind, good)
		require.NoError(t, err, kind)
		require.NotContains(t, good, ",", kind)
		require.NotContains(t, good, "=", kind)
		for _, bad := range []string{good + ",", good + "=", "," + good, good[:len(good)-1] + "=", good[:len(good)-1] + ","} {
			_, err := types.EncodeAttribute(kind, bad)
			require.Error(t, err, "%s %q", kind, bad)
		}
	}
}

// AttributeText gives a reward's attributes as reward_claimed does: in the
// reward type's field order, name=value separated by commas, an optional
// field with no value left out, "" when there are none.
func TestAttributeText(t *testing.T) {
	rt := types.AlgorithmRewardType{Id: "network.node.multi", AttributeFields: []types.AttributeField{
		{Name: "issued", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE, Optional: true},
		{Name: "serial", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT},
		{Name: "hash", Kind: types.AttributeKind_ATTRIBUTE_KIND_BYTES32, Optional: true},
	}}
	hash := strings.Repeat("0a", 32)
	for _, c := range []struct {
		rt     types.AlgorithmRewardType
		values []string
		want   string
	}{
		{types.AlgorithmRewardType{Id: "network.node.lite"}, nil, ""},
		{types.AlgorithmRewardType{Id: "network.node.one", AttributeFields: rt.AttributeFields[1:2]}, []string{"7"}, "serial=7"},
		{rt, []string{"2026-10-21", "7", hash}, "issued=2026-10-21,serial=7,hash=" + hash},
		{rt, []string{"", "0", ""}, "serial=0"},
		{rt, []string{"2026-10-21", "7", ""}, "issued=2026-10-21,serial=7"},
	} {
		require.Equal(t, c.want, types.AttributeText(c.rt, c.values), "%v", c.values)
	}
}

func mustDay(t *testing.T, d string) uint32 {
	day, err := types.DayFromDate(d)
	require.NoError(t, err)
	return day
}

// ValidateBasic checks the claimer and each item's shape against the
// absolute bounds.
func TestMsgClaimValidateBasic(t *testing.T) {
	item := types.ClaimItem{DistributionType: "network", Date: "2026-11-14", Index: 3, Recipient: sample.AccAddress(),
		RewardType: "network.node.lite", Amount: math.NewInt(5), Proof: [][]byte{make([]byte, 32)}}
	ok := types.MsgClaim{Claimer: sample.AccAddress(), Items: []types.ClaimItem{item}}
	require.NoError(t, ok.ValidateBasic())
	for name, c := range map[string]struct {
		edit func(m *types.MsgClaim)
		want error
	}{
		"bad claimer":   {func(m *types.MsgClaim) { m.Claimer = "x" }, types.ErrInvalidAddress},
		"no items":      {func(m *types.MsgClaim) { m.Items = nil }, types.ErrNoClaims},
		"501 items":     {func(m *types.MsgClaim) { m.Items = make([]types.ClaimItem, 501) }, types.ErrTooManyClaims},
		"bad date":      {func(m *types.MsgClaim) { m.Items[0].Date = "2026-11-31" }, types.ErrInvalidDate},
		"bad recipient": {func(m *types.MsgClaim) { m.Items[0].Recipient = "x" }, types.ErrInvalidAddress},
		"nil amount":    {func(m *types.MsgClaim) { m.Items[0].Amount = math.Int{} }, types.ErrInvalidAmount},
		"amount 0":      {func(m *types.MsgClaim) { m.Items[0].Amount = math.ZeroInt() }, types.ErrInvalidAmount},
		"empty skip":    {func(m *types.MsgClaim) { m.Skip = []string{""} }, types.ErrInvalidSkipReason},
		"skip twice":    {func(m *types.MsgClaim) { m.Skip = []string{"example.claim.held", "example.claim.held"} }, types.ErrInvalidSkipReason},
		"65 aunts":      {func(m *types.MsgClaim) { m.Items[0].Proof = aunts(65) }, types.ErrInvalidProof},
		"short aunt":    {func(m *types.MsgClaim) { m.Items[0].Proof = [][]byte{make([]byte, 31)} }, types.ErrInvalidProof},
		"17 attributes": {func(m *types.MsgClaim) { m.Items[0].Attributes = make([]string, 17) }, types.ErrInvalidAttributes},
	} {
		m := ok
		m.Items = []types.ClaimItem{item}
		m.Items[0].Proof = [][]byte{make([]byte, 32)}
		c.edit(&m)
		require.ErrorIs(t, m.ValidateBasic(), c.want, name)
	}
	// The bounds themselves are accepted: 500 items, 64 aunts.
	m := ok
	m.Items = make([]types.ClaimItem, types.MaxClaimsPerMsgBound)
	for i := range m.Items {
		m.Items[i] = item
		m.Items[i].Index = uint64(i)
	}
	require.NoError(t, m.ValidateBasic(), "500 items")
	m = ok
	m.Items = []types.ClaimItem{item}
	m.Items[0].Proof = aunts(types.MaxProofDepthBound)
	require.NoError(t, m.ValidateBasic(), "64 aunts")
}

// A wrong second item fails the message with an error whose text starts
// with "item 1: ", in each of the four ways the item's ids, date and
// recipient can be wrong.
func TestMsgClaimNamesTheItem(t *testing.T) {
	item := types.ClaimItem{DistributionType: "network", Date: "2026-11-14", Index: 3, Recipient: sample.AccAddress(),
		RewardType: "network.node.lite", Amount: math.NewInt(5), Proof: [][]byte{make([]byte, 32)}}
	for name, edit := range map[string]func(it *types.ClaimItem){
		"bad date":               func(it *types.ClaimItem) { it.Date = "2026-11-31" },
		"bad recipient":          func(it *types.ClaimItem) { it.Recipient = "x" },
		"reward type not an id":  func(it *types.ClaimItem) { it.RewardType = "Network Node" },
		"distribution type text": func(it *types.ClaimItem) { it.DistributionType = "Net,work" },
	} {
		second := item
		edit(&second)
		m := types.MsgClaim{Claimer: sample.AccAddress(), Items: []types.ClaimItem{item, second}}
		err := m.ValidateBasic()
		require.Error(t, err, name)
		require.True(t, strings.HasPrefix(err.Error(), "item 1: "), "%s: %v", name, err)
	}
}

// aunts is n aunts of 32 bytes.
func aunts(n int) [][]byte {
	out := make([][]byte, n)
	for i := range out {
		out[i] = make([]byte, 32)
	}
	return out
}

// One kind's pruning progress on its own: unset, or started at a height of
// at least 1 and finished at 0 (not yet) or no earlier than it started.
func TestValidatePruningProgress(t *testing.T) {
	for _, c := range []struct {
		started, finished int64
		want              string
	}{
		{1, 0, ""},
		{5, 5, ""},
		{5, 9, ""},
		{0, 0, "started_height 0 is below 1"},
		{0, 5, "started_height 0 is below 1"},
		{-1, 0, "started_height -1 is below 1"},
		{5, 4, "finished_height 4 is before started_height 5"},
		{5, 1, "finished_height 1 is before started_height 5"},
	} {
		err := types.ValidatePruningProgress(&types.PruningProgress{StartedHeight: c.started, FinishedHeight: c.finished})
		if c.want == "" {
			require.NoError(t, err, "%d %d", c.started, c.finished)
			continue
		}
		require.EqualError(t, err, c.want)
	}
	require.NoError(t, types.ValidatePruningProgress(nil))
}
