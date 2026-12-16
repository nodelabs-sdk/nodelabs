package merkle_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// TestAttributesHashTreeFormatExamples pins the Tree Format's own examples
// (section 4.1, D-186): a reward type with an optional date field and an
// optional uint field. These values are the design's; they must never be
// changed to match the code.
func TestAttributesHashTreeFormatExamples(t *testing.T) {
	w := func(v uint64) *merkle.Word { x := merkle.Uint64Word(v); return &x }
	cases := []struct {
		name   string
		values []*merkle.Word
		want   string
	}{
		{"no value, no value", []*merkle.Word{nil, nil}, merkle.ZeroWord.Hex()},
		{"no value, 7", []*merkle.Word{nil, w(7)}, "d5b5aac3e17bea2d524a32d541d432c137482c69141228c1cc63b844a367afcf"},
		{"no value, 0", []*merkle.Word{nil, w(0)}, "6e96bce3e21a7bdcddd1735dab055b838071df7dc4ae4f0e16be0a1b4cb8735c"},
		// 2026-08-02 is Unix day 20667.
		{"2026-08-02, 7", []*merkle.Word{w(20667), w(7)}, "606915feb95d4985c1de0462b7aa3a55d535020b4b1bbfc66d32810fb4a04a1f"},
	}
	for _, c := range cases {
		require.Equal(t, c.want, merkle.AttributesHash(c.values).Hex(), c.name)
	}
	// A reward type with no fields: zeros, nothing hashed.
	require.Equal(t, merkle.ZeroWord, merkle.AttributesHash(nil))
	// The hash of a value is never the zeros of no value: zero and no
	// value differ.
	require.NotEqual(t, merkle.AttributesHash([]*merkle.Word{w(0)}), merkle.AttributesHash([]*merkle.Word{nil}))
}
