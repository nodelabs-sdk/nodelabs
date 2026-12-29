package keeper_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// EventChallengePeriodExtended carries its attributes in a fixed order.
func TestChallengePeriodExtendedEventAttributeOrder(t *testing.T) {
	tf, _, reviewer := scenarioUntilReview(t)
	ctx := tf.blockAt(t, "2026-11-22T15:00:00Z")
	_, err := tf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: reviewer, ChallengeId: 1,
		SlashFraction: dec("0.2"), ResolutionSummary: "the tree pays node X once"})
	require.NoError(t, err)

	extended := eventsOf(ctx, types.EventTypeChallengePeriodExtended)
	require.Len(t, extended, 1)
	e := extended[0]
	keys := make([]string, len(e.Attributes))
	for i, a := range e.Attributes {
		keys[i] = a.Key
	}
	require.Equal(t, []string{
		types.AttributeKeyDistributionType,
		types.AttributeKeyDate,
		types.AttributeKeyRound,
		types.AttributeKeyCause,
		types.AttributeKeyChallengeID,
		types.AttributeKeySigner,
		types.AttributeKeyMinRemaining,
		types.AttributeKeyChallengePeriodEnd,
		types.AttributeKeyMinChallengePeriodEnd,
	}, keys)

	d := distributionOf(t, tf.Fixture, "network", voteDate)
	require.Equal(t, "network", e.Attributes[0].Value)
	require.Equal(t, voteDate, e.Attributes[1].Value)
	require.Equal(t, strconv.FormatUint(uint64(d.Round), 10), e.Attributes[2].Value)
	require.Equal(t, types.CauseRejection, e.Attributes[3].Value)
	require.Equal(t, "1", e.Attributes[4].Value)
	require.Equal(t, reviewer, e.Attributes[5].Value)
}
