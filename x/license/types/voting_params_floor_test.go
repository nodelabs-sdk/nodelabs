package types

// Internal test: it raises votingParamFloors, which is deliberately not
// settable from outside the package.

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
)

// TestRaisedFloorsDoNotBreakDecode: a later binary that raises the floors
// above values already stored makes Validate fail, while Decode, which the
// gov tally reads params with, still returns them and the license check
// still evaluates.
func TestRaisedFloorsDoNotBreakDecode(t *testing.T) {
	saved := votingParamFloors
	t.Cleanup(func() { votingParamFloors = saved })

	stored := DefaultVotingParams() // 0.334 / 0.5 / 0.667
	require.NoError(t, stored.Validate())

	votingParamFloors.Quorum = math.LegacyMustNewDecFromStr("0.5")
	votingParamFloors.Threshold = math.LegacyMustNewDecFromStr("0.6")
	require.ErrorContains(t, stored.Validate(), "quorum 0.334000000000000000 must be greater than 0.500000000000000000")

	decoded, err := stored.Decode()
	require.NoError(t, err)
	require.Equal(t, math.LegacyMustNewDecFromStr("0.334"), decoded.Quorum)
	require.Equal(t, math.LegacyMustNewDecFromStr("0.5"), decoded.Threshold)

	results := NewLicenseResults()
	results[v1.OptionYes] = math.LegacyNewDec(40)
	tally := EvaluateLicenseTally(1, false, results, 40, 100, decoded)
	require.Equal(t, OutcomePassed, tally.Outcome, "the tally applies the stored values as they are")
}

func TestDecodeRejectsOnlyNonDecimals(t *testing.T) {
	// Values Validate rejects still decode.
	for _, p := range []VotingParams{
		{Quorum: "0", Threshold: "0.5", ExpeditedThreshold: "0.4"},
		{Quorum: "2", Threshold: "1.5", ExpeditedThreshold: "1.1"},
	} {
		require.Error(t, p.Validate())
		_, err := p.Decode()
		require.NoError(t, err)
	}
	_, err := VotingParams{Quorum: "abc", Threshold: "0.5", ExpeditedThreshold: "0.6"}.Decode()
	require.ErrorContains(t, err, "invalid quorum")
}
