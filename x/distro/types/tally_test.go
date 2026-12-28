package types_test

import (
	"strings"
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

// An event lists the roots with the most votes, ties by root bytes, and sums
// the rest.
func TestTopRoots(t *testing.T) {
	var tallies []types.RootTally
	for i := 0; i < types.MaxEventRoots+2; i++ {
		root := make([]byte, 32)
		root[0] = byte(i)
		tallies = append(tallies, types.RootTally{Root: root, VoteCount: uint32(i % 4),
			LicenseWeight: math.LegacyOneDec(), ValidatorWeight: math.NewInt(2), StakeholderWeight: math.NewInt(3), TrustedOperatorWeight: math.NewInt(1)})
	}
	top, others := types.TopRoots(tallies)
	parts := strings.Split(top, ";")
	require.Len(t, parts, types.MaxEventRoots)
	require.True(t, strings.HasPrefix(parts[0], "03"), parts[0])
	require.True(t, strings.HasPrefix(parts[1], "07"), parts[1])
	require.Equal(t, "others(2):vote_count=0,license_weight=2.000000000000000000,validator_weight=4,stakeholder_weight=6,trusted_operator_weight=2", others)

	top, others = types.TopRoots(tallies[:2])
	require.Len(t, strings.Split(top, ";"), 2)
	require.Empty(t, others)
}
