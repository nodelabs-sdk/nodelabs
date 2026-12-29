package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The claims record (D-222): created at finalization, written by claims,
// never by anything else.

// A claims record or a claim chunk already there when a date is due blocks
// its finalization with claims_already_recorded: finalizing never overwrites
// what claims have paid. The date finalizes in a later block once it is
// gone, and its claims record is created then at zero.
func TestFinalizationRefusesExistingClaims(t *testing.T) {
	for _, kind := range []string{"claims record", "claim chunk"} {
		t.Run(kind, func(t *testing.T) {
			f := approvedChain(t, time.Hour)
			approveByHand(t, f, "network", "2026-11-01", at(t, "2026-11-10T00:00:05Z"), at(t, "2026-11-10T01:00:00Z"), 3)
			d := day(t, "2026-11-01")
			key := collections.Join("network", d)
			remove := func() {}
			switch kind {
			case "claims record":
				c := types.NewDistributionClaims("network", d)
				c.ClaimedRewardCount, c.ClaimedRewardTotal = 1, math.NewInt(100)
				require.NoError(t, f.Keeper.DistributionClaims.Set(f.Ctx, key, c))
				remove = func() { require.NoError(t, f.Keeper.DistributionClaims.Remove(f.Ctx, key)) }
			default:
				ck := collections.Join3("network", d, uint64(0))
				bits := make([]byte, types.ChunkBytes)
				bits[0] = 1
				require.NoError(t, f.Keeper.ClaimChunks.Set(f.Ctx, ck, types.ClaimChunk{DistributionType: "network", Day: d, Bits: bits}))
				remove = func() { require.NoError(t, f.Keeper.ClaimChunks.Remove(f.Ctx, ck)) }
			}
			ctx := block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
			require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-01"))
			ev := eventsOf(ctx, types.EventTypeFinalizationBlocked)
			require.Len(t, ev, 1)
			require.Equal(t, types.BlockedClaimsAlreadyRecorded, attr(t, ev[0], types.AttributeKeyReason))
			if kind == "claims record" {
				c, err := f.Keeper.DistributionClaims.Get(f.Ctx, key)
				require.NoError(t, err)
				require.Equal(t, uint64(1), c.ClaimedRewardCount, "not overwritten")
			}
			remove()
			block(t, f, 102, at(t, "2026-11-10T02:00:00Z"))
			require.Equal(t, types.StatusFinalized, statusOf(t, f, "network", "2026-11-01"))
			c := claimsOf(t, f, "network", "2026-11-01")
			require.Zero(t, c.ClaimedRewardCount)
			require.True(t, c.ClaimedRewardTotal.IsZero())
		})
	}
}

// A finalized date with no claims record, or one stored under another key,
// is a fault: the claim fails with ErrRecordMismatch, writes nothing and does
// not create one; Distribution, Distributions and ClaimedRewards fail with
// ErrRecordMismatch rather than show nothing claimed. A date not finalized
// has no claims record, and the queries show 0 for it.
func TestMissingClaimsRecord(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(2, r, "network.node.lite", 5))
	key := collections.Join("network", day(t, "2026-11-14"))
	saved := lc.claims(t, "2026-11-14")
	q := queryServer(lc.Fixture)
	query := func() []error {
		_, e1 := q.Distribution(lc.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: "2026-11-14"})
		_, e2 := q.Distributions(lc.Ctx, &types.QueryDistributionsRequest{DistributionType: "network", FromDate: "2026-11-14", ToDate: "2026-11-14"})
		_, e3 := q.ClaimedRewards(lc.Ctx, &types.QueryClaimedRewardsRequest{DistributionType: "network", Date: "2026-11-14"})
		return []error{e1, e2, e3}
	}
	for i, err := range query() {
		require.NoError(t, err, i)
	}
	for name, damage := range map[string]func(){
		"missing":      func() { require.NoError(t, lc.Keeper.DistributionClaims.Remove(lc.Ctx, key)) },
		"another date": func() { c := saved; c.Day++; require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, key, c)) },
		"another type": func() {
			c := saved
			c.DistributionType = "staking"
			require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, key, c))
		},
	} {
		t.Run(name, func(t *testing.T) {
			damage()
			ctx := lc.tx(t, "2026-11-22T10:00:00Z")
			var err error
			writes := storeOps(t, lc.Fixture, func() { _, err = lc.ms.Claim(ctx, tr.claim(r, 0)) })
			require.ErrorIs(t, err, types.ErrRecordMismatch)
			require.Empty(t, writes, "the claim writes nothing")
			if name == "missing" {
				has, err := lc.Keeper.DistributionClaims.Has(lc.Ctx, key)
				require.NoError(t, err)
				require.False(t, has, "the claim does not create one")
			}
			for i, err := range query() {
				require.ErrorIs(t, err, types.ErrRecordMismatch, i)
			}
			require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, key, saved))
			for i, err := range query() {
				require.NoError(t, err, i)
			}
		})
	}
	// A voting date shows 0 claimed.
	res, err := q.Distribution(lc.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: "2026-11-20"})
	require.NoError(t, err)
	require.NotEqual(t, types.StatusFinalized, res.Distribution.Status)
	require.Zero(t, res.Distribution.ClaimedRewardCount)
	require.Equal(t, "0", res.Distribution.ClaimedRewardTotal.String())
}

// A claim that would take claimed_reward_count past R fails with
// ErrRecordMismatch, and one that would take claimed_reward_total past the
// summary's reward_total with ErrClaimExceedsTotal; each writes nothing.
func TestClaimsRecordBounds(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	key := collections.Join("network", day(t, "2026-11-14"))
	saved := lc.claims(t, "2026-11-14")
	for name, c := range map[string]struct {
		edit func(*types.DistributionClaims)
		want error
	}{
		"count":  {func(c *types.DistributionClaims) { c.ClaimedRewardCount = 2 }, types.ErrRecordMismatch},
		"amount": {func(c *types.DistributionClaims) { c.ClaimedRewardTotal = math.NewInt(11) }, types.ErrClaimExceedsTotal},
	} {
		t.Run(name, func(t *testing.T) {
			bad := saved
			c.edit(&bad)
			require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, key, bad))
			ctx := lc.tx(t, "2026-11-22T10:00:00Z")
			var err error
			writes := storeOps(t, lc.Fixture, func() { _, err = lc.ms.Claim(ctx, tr.claim(r, 0, 1)) })
			require.ErrorIs(t, err, c.want)
			require.Empty(t, writes)
			require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, key, saved))
		})
	}
	_, err := lc.claim(t, "2026-11-22T11:00:00Z", tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
}

// A FINALIZED distribution whose claims record counts more rewards paid than
// it has is refused even by a message that pays nothing. Here every reward is
// paid in the block, so it is FINALIZED until the end of the block, and its
// claims record is then planted with claimed_reward_count R + 1. A message
// whose every item is already paid, skipped with claim.already_paid, fails
// with ErrRecordMismatch, writes nothing and moves no coin.
func TestClaimsRecordAboveRWithNothingToPay(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	key := collections.Join("network", day(t, "2026-11-14"))
	ctx := lc.tx(t, "2026-11-22T10:00:00Z")
	_, err := plainClaim(lc, ctx, tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	lc.Ctx = ctx
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	c := lc.claims(t, "2026-11-14")
	require.Equal(t, uint64(3), c.ClaimedRewardCount)
	c.ClaimedRewardCount = 4
	require.NoError(t, lc.Keeper.DistributionClaims.Set(ctx, key, c))
	paid, minted := balance(lc.Fixture, r), mintedTotal(t, lc.Fixture)
	require.Equal(t, math.NewInt(15), paid)

	writes := storeOps(t, lc.Fixture, func() { _, err = plainClaim(lc, ctx, skipPaid(tr.claim(r, 0, 1, 2))) })
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.ErrorContains(t, err, "FINALIZED with claimed_reward_count 4 of its 3 rewards")
	require.Empty(t, writes, "the claim writes nothing")
	require.Equal(t, paid, balance(lc.Fixture, r), "no coin moves")
	require.Equal(t, minted, mintedTotal(t, lc.Fixture))
	require.Equal(t, c, lc.claims(t, "2026-11-14"))
}
