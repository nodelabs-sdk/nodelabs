package keeper_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// "Not found" (Technical reference 9): a query for something that does not
// exist fails with the gRPC status NotFound, a 404 over REST, carrying the
// module's error, for each of the six errors.
func TestQueriesNotFoundStatus(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 1)
	q := queryServer(lc.Fixture)
	ctx := lc.Ctx
	cases := []struct {
		name string
		run  func() error
		want *errorsmod.Error
	}{
		{"Distribution, no such date", func() error {
			_, err := q.Distribution(ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: "2030-01-01"})
			return err
		}, types.ErrDistributionNotFound},
		{"Distribution, unknown type", func() error {
			_, err := q.Distribution(ctx, &types.QueryDistributionRequest{DistributionType: "nosuch", Date: "2026-11-14"})
			return err
		}, types.ErrDistributionNotFound},
		{"ClaimedRewards, no such date", func() error {
			_, err := q.ClaimedRewards(ctx, &types.QueryClaimedRewardsRequest{DistributionType: "network", Date: "2030-01-01"})
			return err
		}, types.ErrDistributionNotFound},
		{"ClaimedRewards, unknown type", func() error {
			_, err := q.ClaimedRewards(ctx, &types.QueryClaimedRewardsRequest{DistributionType: "nosuch", Date: "2026-11-14"})
			return err
		}, types.ErrDistributionNotFound},
		{"DistributionType", func() error {
			_, err := q.DistributionType(ctx, &types.QueryDistributionTypeRequest{Id: "nosuch"})
			return err
		}, types.ErrUnknownDistributionType},
		{"Algorithm", func() error {
			_, err := q.Algorithm(ctx, &types.QueryAlgorithmRequest{Number: 99})
			return err
		}, types.ErrAlgorithmNotFound},
		{"VotingAgent", func() error {
			_, err := q.VotingAgent(ctx, &types.QueryVotingAgentRequest{Agent: sample.AccAddress()})
			return err
		}, types.ErrVotingAgentNotFound},
		{"Challenge", func() error {
			_, err := q.Challenge(ctx, &types.QueryChallengeRequest{ChallengeId: 99})
			return err
		}, types.ErrChallengeNotFound},
	}
	for _, c := range cases {
		err := c.run()
		requireRegistered(t, err, c.want)
		require.Equal(t, codes.NotFound, status.Code(err), c.name)
		s, ok := status.FromError(err)
		require.True(t, ok, c.name)
		require.Contains(t, s.Message(), c.want.Error(), c.name)
	}
	// Other errors keep their own status: a malformed request is not a 404.
	_, err := q.Distribution(ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: "2026-13-01"})
	require.Error(t, err)
	require.NotEqual(t, codes.NotFound, status.Code(err))
}

// Totals returns supply.max_supply when it is set, and nothing when it is
// 0 (no maximum).
func TestTotalsMaxSupply(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 1)
	resp, err := queryServer(lc.Fixture).Totals(lc.Ctx, &types.QueryTotalsRequest{})
	require.NoError(t, err)
	require.Nil(t, resp.MaxSupply)
	lc.setConfig(func(c *types.Config) { c.Supply.MaxSupply = math.NewInt(21_000_000) })
	resp, err = queryServer(lc.Fixture).Totals(lc.Ctx, &types.QueryTotalsRequest{})
	require.NoError(t, err)
	require.NotNil(t, resp.MaxSupply)
	require.Equal(t, math.NewInt(21_000_000), *resp.MaxSupply)
}

// supply.max_supply must be set and at least 0.
func TestConfigMaxSupplyValidated(t *testing.T) {
	d := types.DefaultConfig()
	require.True(t, d.Supply.MaxSupply.IsZero(), "0 by default: no maximum")
	require.False(t, d.Pruning.ClaimChunks, "off by default")
	c := newLiveChain(t, "2026-11-14", 1).Config
	require.NoError(t, c.Validate())
	c.Supply.MaxSupply = math.NewInt(-1)
	require.ErrorIs(t, c.Validate(), types.ErrInvalidConfig)
	c.Supply.MaxSupply = math.Int{}
	require.ErrorIs(t, c.Validate(), types.ErrInvalidConfig)
	c.Supply.MaxSupply = math.NewInt(1)
	require.NoError(t, c.Validate())
}

// listedCheck is a claim check that lists reasons and gives give.
type listedCheck struct {
	reasons []string
	give    []string
}

func (c listedCheck) Reasons() []string { return c.reasons }

func (c listedCheck) CheckClaim(context.Context, types.ClaimReward) ([]string, error) {
	return c.give, nil
}

// When the keeper is built, each reason the network's claim check lists
// has at least two dot-separated parts of action-name characters, is not
// repeated and does not start with "claim."; a bad one stops the node with
// ErrInvalidConfig.
func TestKeeperRefusesBadClaimReasons(t *testing.T) {
	bad := map[string][]string{
		"one part":         {"held"},
		"empty":            {""},
		"empty part":       {"example..held"},
		"upper case":       {"Example.held"},
		"space":            {"example.held now"},
		"starts claim.":    {"claim.example"},
		"retired reason":   {"claim.wallet_hold"},
		"repeated":         {"example.held", "example.other", "example.held"},
		"trailing dot":     {"example.held."},
		"module's paid":    {types.ReasonAlreadyPaid},
		"claim alone part": {"claim.x.y"},
		"129 bytes":        {"example." + strings.Repeat("a", 121)},
	}
	for name, reasons := range bad {
		require.ErrorIs(t, types.ValidateClaimReasons(reasons), types.ErrInvalidConfig, name)
		f := keepertest.NewFixture(t)
		func() {
			defer func() {
				r := recover()
				require.NotNil(t, r, name)
				err, ok := r.(error)
				require.True(t, ok, "%s: panic %v", name, r)
				require.ErrorIs(t, err, types.ErrInvalidConfig, name)
			}()
			f.SetClaimCheck(listedCheck{reasons: reasons})
		}()
	}
	for _, good := range [][]string{nil, {"example.held"}, {"example.claim.held", "tsc.nano.not_released"}, {"claimx.held"},
		{"example." + strings.Repeat("a", 120)}} {
		require.NoError(t, types.ValidateClaimReasons(good), "%v", good)
		f := keepertest.NewFixture(t)
		require.NotPanics(t, func() { f.SetClaimCheck(listedCheck{reasons: good}) }, fmt.Sprint(good))
	}
}

// A claim fails with ErrClaimCheckUnavailable, writing nothing and paying
// nothing, if the network's check gives a reason its Reasons does not list:
// a sender could not name it in skip. So it fails with skip naming the
// listed reasons and without skip.
func TestClaimCheckUnlistedReason(t *testing.T) {
	rc := newRulesChain(t)
	rc.hold.Extra = []string{"example.claim.unlisted"}
	for _, m := range []*types.MsgClaim{
		skip(claimOf(sample.AccAddress(), rc.tr15.item(0)), reasonHeld),
		claimOf(sample.AccAddress(), rc.tr15.item(0)),
	} {
		minted, sends := rc.Bank.Minted, rc.Bank.Sends
		ctx := rc.tx(t, "2026-11-25T01:00:00Z")
		var err error
		writes := storeOps(t, rc.Fixture, func() { _, err = rc.ms.Claim(ctx, m) })
		require.ErrorIs(t, err, types.ErrClaimCheckUnavailable)
		require.ErrorContains(t, err, `item 0: the network's claim check gave the reason "example.claim.unlisted"`)
		require.Empty(t, writes)
		require.Empty(t, ctx.EventManager().Events())
		require.Equal(t, minted, rc.Bank.Minted)
		require.Equal(t, sends, rc.Bank.Sends)
	}
}

// A FINALIZED distribution whose claimed_reward_count would pass R with this
// message's rewards fails with ErrRecordMismatch, writing nothing (D-187).
func TestClaimAboveRewardCount(t *testing.T) {
	rc := newRulesChain(t)
	d := rc.dist(t, "2026-11-16")
	c := rc.claims(t, "2026-11-16")
	c.ClaimedRewardCount = d.Summary.RewardCount - 1 // 2 of 3, none of them really paid
	require.NoError(t, rc.Keeper.DistributionClaims.Set(rc.Ctx, collections.Join("network", d.Day), c))
	ctx := rc.tx(t, "2026-11-25T01:00:00Z")
	var err error
	writes := storeOps(t, rc.Fixture, func() {
		_, err = rc.ms.Claim(ctx, claimOf(sample.AccAddress(), rc.tr16.item(0), rc.tr16.item(2)))
	})
	require.ErrorIs(t, err, types.ErrRecordMismatch)
	require.ErrorContains(t, err, "above its 3 rewards")
	require.Empty(t, writes)
	// One more is exactly R and is paid, but the date's closing checks
	// fail: its chunks have one bit, and only one reward's amount was
	// paid. It stays FINALIZED with the claim kept (D-222).
	ctx = rc.tx(t, "2026-11-25T01:00:00Z")
	_, err = rc.ms.Claim(ctx, claimOf(sample.AccAddress(), rc.tr16.item(0)))
	require.NoError(t, err)
	require.Equal(t, types.StatusFinalized, rc.dist(t, "2026-11-16").Status)
	require.Equal(t, d.Summary.RewardCount, rc.claims(t, "2026-11-16").ClaimedRewardCount)
	blocked := eventsOf(ctx, types.EventTypeClosingBlocked)
	require.Len(t, blocked, 1)
	require.Equal(t, types.ClosingRecordMismatch+","+types.ClosingClaimedTotalMismatch, attr(t, blocked[0], types.AttributeKeyReason))
}

// Nothing clears claimed_reward_count, claimed_reward_total or
// finalized_height (D-187, D-222):
// after claims on a FINALIZED date, later blocks, a pause and resume of
// its type, and a refused reset and snapshot correction leave them as the
// claims set them, and genesis carries them.
func TestClaimCountersNeverCleared(t *testing.T) {
	rc := newRulesChain(t)
	_, err := rc.claim(t, "2026-11-25T01:00:00Z", claimOf(sample.AccAddress(), rc.tr15.item(0), rc.tr15.item(1)))
	require.NoError(t, err)
	want := rc.dist(t, "2026-11-15")
	wantClaims := rc.claims(t, "2026-11-15")
	require.Equal(t, uint64(3), wantClaims.ClaimedRewardCount)
	require.NotZero(t, want.FinalizedHeight)
	check := func(step string) {
		t.Helper()
		got := rc.dist(t, "2026-11-15")
		require.Equal(t, wantClaims, rc.claims(t, "2026-11-15"), step)
		require.Equal(t, want.FinalizedHeight, got.FinalizedHeight, step)
	}
	runBlocks(t, rc.liveChain, "2026-11-25T02:00:00Z", 3)
	check("blocks")
	kim := sample.AccAddress()
	grantPause(t, rc.liveChain, kim)
	require.NoError(t, rc.pause(t, kim, "2026-11-25T03:00:00Z", "2026-11-15"))
	check("pause")
	require.NoError(t, rc.resume(t, "2026-11-25T04:00:00Z", "", nil))
	check("resume")
	require.ErrorIs(t, rc.reset(rc.tx(t, "2026-11-25T05:00:00Z"), "2026-11-15"), types.ErrDistributionFinalized)
	check("reset")
	snap, err := rc.Keeper.Snapshots.Get(rc.Ctx, want.Day)
	require.NoError(t, err)
	err = rc.Keeper.CorrectSnapshot(rc.tx(t, "2026-11-25T06:00:00Z"), types.Snapshot{Day: want.Day, Height: snap.Height - 1})
	require.ErrorIs(t, err, types.ErrInvalidSnapshot)
	check("snapshot correction")
	gs := rc.roundTrip(t)
	for _, d := range gs.Distributions {
		if d.DistributionType == "network" && d.Day == want.Day {
			require.Equal(t, want.FinalizedHeight, d.FinalizedHeight)
		}
	}
	require.Contains(t, gs.DistributionClaims, wantClaims)

}
