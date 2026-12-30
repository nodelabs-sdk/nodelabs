package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The comparison is exact: total × 10^18 >= threshold × eligible in whole
// numbers. A group with no eligible weight, or no threshold, is never met
// (D-7).
func TestMeetsThreshold(t *testing.T) {
	d := math.LegacyMustNewDecFromStr
	for _, c := range []struct {
		total, eligible int64
		threshold       math.LegacyDec
		want            bool
	}{
		{667, 1000, d("0.667"), true},
		{666, 1000, d("0.667"), false},
		{2, 3, d("0.666666666666666666"), true},
		{1_999_999, 3_000_000, d("0.666666666666666666"), false},
		{2_000_000, 3_000_000, d("0.666666666666666666"), true},
		// 0.667 is above two thirds.
		{2, 3, d("0.667"), false},
		{667, 1000, d("0.667"), true},
		// 2/3 is not reached by a threshold one unit above its truncation.
		{2, 3, d("0.666666666666666667"), false},
		{5, 5, math.LegacyOneDec(), true},
		{4, 5, math.LegacyOneDec(), false},
		{0, 0, d("0.667"), false},
		{1, 0, d("0.667"), false},
		{1, 1, math.LegacyZeroDec(), false},
	} {
		require.Equal(t, c.want, types.MeetsThreshold(math.NewInt(c.total), math.NewInt(c.eligible), c.threshold),
			"%d / %d against %s", c.total, c.eligible, c.threshold)
	}
	require.False(t, types.MeetsThreshold(math.NewInt(1), math.Int{}, d("0.6")))
}
