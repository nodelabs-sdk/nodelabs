package keeper_test

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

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
		types.AttributeKeyChallengePeriodEnd,
	}, keys)

	d := distributionOf(t, tf.Fixture, "network", voteDate)
	require.Equal(t, "network", e.Attributes[0].Value)
	require.Equal(t, voteDate, e.Attributes[1].Value)
	require.Equal(t, strconv.FormatUint(uint64(d.Round), 10), e.Attributes[2].Value)
	require.Equal(t, types.CauseRejection, e.Attributes[3].Value)
	require.Equal(t, "1", e.Attributes[4].Value)
	require.Equal(t, reviewer, e.Attributes[5].Value)
}

// requireAttrs checks that e has exactly these attributes, these values,
// in this order: no other field.
func requireAttrs(t *testing.T, e sdk.Event, want [][2]string) {
	t.Helper()
	got := make([][2]string, len(e.Attributes))
	for i, a := range e.Attributes {
		got[i] = [2]string{a.Key, a.Value}
	}
	require.Equal(t, want, got, e.Type)
}

// requireEventOrder checks that ctx's events of the given types come in
// this order, ignoring events of other types.
func requireEventOrder(t *testing.T, ctx sdk.Context, order ...string) {
	t.Helper()
	keep := map[string]bool{}
	for _, o := range order {
		keep[o] = true
	}
	var got []string
	for _, e := range ctx.EventManager().Events() {
		if keep[e.Type] {
			got = append(got, e.Type)
		}
	}
	require.Equal(t, order, got)
}

// No event is emitted under a name or with a field this module no longer
// uses: the single ruling event, the packed stale list and the amount and
// time fields it had, and the minimum end. The ruling's explanation is in
// each ruling's event, as resolution_summary and resolution_uri.
func requireNoRetiredEvents(t *testing.T, ctx sdk.Context) {
	t.Helper()
	for _, e := range ctx.EventManager().Events() {
		require.NotContains(t, []string{"challenge_resolved", "distributions_marked_stale"}, e.Type)
		for _, a := range e.Attributes {
			require.NotContains(t, []string{"outcome", "amount_returned", "stale_distributions", "min_remaining",
				"min_challenge_period_end_time", "slash_fraction"}, a.Key, e.Type)
		}
	}
}
