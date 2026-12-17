package types

import (
	"bytes"
	"encoding/base32"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// uvarint takes at most 9 bytes, as multiformats limits a varint, even
// where binary.Uvarint would take a tenth.
func TestUvarintNineByteLimit(t *testing.T) {
	v, rest, ok := uvarint([]byte{0x05})
	require.True(t, ok)
	require.Equal(t, uint64(5), v)
	require.Empty(t, rest)

	nine := append(bytes.Repeat([]byte{0xff}, 8), 0x7f)
	v, rest, ok = uvarint(append(nine, 0xaa, 0xbb))
	require.True(t, ok, "9 bytes are allowed")
	require.Equal(t, uint64(1)<<63-1, v)
	require.Equal(t, []byte{0xaa, 0xbb}, rest)

	ten := append(bytes.Repeat([]byte{0x80}, 9), 0x01)
	_, n := binary.Uvarint(ten)
	require.Equal(t, 10, n, "the standard reader takes 10 bytes")
	_, _, ok = uvarint(ten)
	require.False(t, ok, "10 bytes are refused")

	_, _, ok = uvarint([]byte{0x80, 0x80})
	require.False(t, ok, "unterminated")
	_, _, ok = uvarint(nil)
	require.False(t, ok, "empty")

	v, rest, ok = uvarint([]byte{0xac, 0x02, 0x01, 0x02})
	require.True(t, ok)
	require.Equal(t, uint64(300), v)
	require.Equal(t, []byte{0x01, 0x02}, rest)
}

// A version 1 CID whose version is written in 10 bytes is refused.
func TestValidateCIDTenByteVersion(t *testing.T) {
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	tail := append([]byte{0x55, 0x12, 0x20}, bytes.Repeat([]byte{0x01}, 32)...)
	cid := func(version []byte) string {
		return "b" + strings.ToLower(enc.EncodeToString(append(append([]byte{}, version...), tail...)))
	}
	require.NoError(t, ValidateCID(cid([]byte{0x01})))

	// 1 written in 10 bytes, which binary.Uvarint reads as 1.
	ten := append(append([]byte{0x81}, bytes.Repeat([]byte{0x80}, 8)...), 0x00)
	v, n := binary.Uvarint(ten)
	require.Equal(t, uint64(1), v)
	require.Equal(t, 10, n)
	bad := cid(ten)
	err := ValidateCID(bad)
	require.Error(t, err)
	require.Contains(t, err.Error(), "is not version 1")
}
