package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// A 20-byte address A and the 32-byte address of twelve zero bytes and A
// would encode to the same leaf word. Anyone may claim for anyone and the
// payment goes to the address the item names, so a third party naming the
// padded address must be refused: otherwise it would send r's reward to an
// address nobody controls and r's own claim would find the leaf paid.
func TestClaimPaddedRecipientRefused(t *testing.T) {
	r, attacker := sample.AccAddress(), sample.AccAddress()
	raw := sdk.MustAccAddressFromBech32(r)
	require.Len(t, raw, 20)
	padded := sdk.AccAddress(append(make([]byte, 12), raw...)).String()
	specs := fill(2, r, "network.node.lite", 1)
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs)
	mints, sends := lc.Bank.MintCalls, lc.Bank.Sends

	it := tr.item(0)
	it.Recipient = padded
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", claimOf(attacker, it))
	require.ErrorIs(t, err, types.ErrInvalidAddress)
	require.ErrorContains(t, err, "must not start with 12 zero bytes")
	require.True(t, balance(lc.Fixture, padded).IsZero())
	require.True(t, balance(lc.Fixture, r).IsZero())
	require.Equal(t, mints, lc.Bank.MintCalls, "nothing minted")
	require.Equal(t, sends, lc.Bank.Sends, "nothing sent")
	_, ok := chunkOf(t, lc, "network", "2026-11-14", 0)
	require.False(t, ok, "no chunk written")
	d := lc.dist(t, "2026-11-14")
	require.Zero(t, d.LeavesClaimed)
	require.True(t, d.AmountClaimed.IsNil() || d.AmountClaimed.IsZero())
	require.True(t, mintedTotal(t, lc.Fixture).IsZero())

	// r's own leaf still pays r, whoever claims it.
	_, err = lc.claim(t, "2026-11-22T10:05:00Z", tr.claim(attacker, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(1), balance(lc.Fixture, r))
	require.True(t, balance(lc.Fixture, padded).IsZero())
	require.Equal(t, []bool{true, false}, claimStatus(t, lc, "2026-11-14", 0, 1))
	lc.roundTrip(t)
}

// claimChunkCount counts a network date's claim chunks.
func claimChunkCount(t testing.TB, lc *liveChain, date string) int {
	t.Helper()
	n := 0
	require.NoError(t, lc.Keeper.ClaimChunks.Walk(lc.Ctx, collections.NewSuperPrefixedTripleRange[string, uint32, uint64]("network", day(t, date)),
		func(collections.Triple[string, uint32, uint64], types.ClaimChunk) (bool, error) {
			n++
			return false, nil
		}))
	return n
}

// A date of 600 leaves (3 chunks) closes with max_prune_per_block = 1. The
// chunks go at most one a block; after the closing claim and after every
// later block, genesis round-trips, ClaimStatus answers true for the first
// and the last leaf, and closed_days_to_prune is 1 until the last chunk
// goes, then 0.
func TestScenarioClosedDatePrunesOneChunkPerBlock(t *testing.T) {
	filler := sample.AccAddress()
	specs := fill(600, filler, "network.node.lite", 1)
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs)
	lc.setConfig(func(c *types.Config) {
		c.Limits.MaxClaimsPerMsg = 500
		c.Performance.MaxPrunePerBlock = 1
	})
	all := make([]int, 600)
	for i := range all {
		all[i] = i
	}
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(filler, all[:500]...))
	require.NoError(t, err)
	_, err = lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(filler, all[500:]...))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, 3, claimChunkCount(t, lc, "2026-11-14"))
	require.Equal(t, uint32(1), lc.state(t).ClosedDaysToPrune)
	require.Equal(t, []bool{true, true}, claimStatus(t, lc, "2026-11-14", 0, 599))
	lc.roundTrip(t)

	now := at(t, "2026-11-22T10:00:15Z")
	prev := 3
	for i := 0; prev > 0; i++ {
		require.Less(t, i, 50, "chunks not pruned")
		lc.blockAt(t, now)
		now = now.Add(15 * time.Second)
		n := claimChunkCount(t, lc, "2026-11-14")
		require.True(t, n == prev || n == prev-1, "at most one chunk a block: %d then %d", prev, n)
		prev = n
		if n > 0 {
			require.Equal(t, uint32(1), lc.state(t).ClosedDaysToPrune)
		} else {
			require.Zero(t, lc.state(t).ClosedDaysToPrune, "the last chunk takes the count to 0")
		}
		require.Equal(t, []bool{true, true}, claimStatus(t, lc, "2026-11-14", 0, 599))
		lc.roundTrip(t)
	}
}

// A tree whose leaves all pay 0: each claim succeeds, sets its bit and mints
// and sends nothing; the last closes the date and genesis round-trips.
func TestScenarioZeroAmountTree(t *testing.T) {
	a, b := sample.AccAddress(), sample.AccAddress()
	specs := append(fill(2, a, "network.node.lite", 0), fill(1, b, "network.node.trust", 0)...)
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs)
	mints, sends := lc.Bank.MintCalls, lc.Bank.Sends

	res, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(b, 0, 2))
	require.NoError(t, err)
	require.True(t, res.AmountClaimed.Amount.IsZero())
	require.Equal(t, []bool{true, false, true}, claimStatus(t, lc, "2026-11-14", 0, 1, 2))
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	lc.roundTrip(t)

	_, err = lc.claim(t, "2026-11-22T11:00:00Z", tr.claim(a, 1))
	require.NoError(t, err)
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, uint64(3), d.LeavesClaimed)
	require.True(t, d.AmountClaimed.IsZero())
	require.Len(t, eventsOf(lc.Ctx, types.EventTypeDistributionClosed), 1)
	require.Equal(t, mints, lc.Bank.MintCalls, "no mint")
	require.Equal(t, sends, lc.Bank.Sends, "no send")
	require.True(t, balance(lc.Fixture, a).IsZero())
	require.True(t, balance(lc.Fixture, b).IsZero())
	require.True(t, mintedTotal(t, lc.Fixture).IsZero())
	lc.roundTrip(t)
}
