package keeper_test

import (
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// importLive imports gs into a fresh node built as lc's is, its module
// account holding lc's module balance, and returns it as a live chain with
// lc's voters and owner, at height 0, with no votes sent.
func importLive(t *testing.T, lc *liveChain, gs *types.GenesisState) *liveChain {
	t.Helper()
	f := keepertest.NewFixture(t)
	f.Rules.BaseDecimals = lc.Rules.BaseDecimals
	f.Rules.Precision, f.Rules.Emission = lc.Rules.Precision, lc.Rules.Emission
	f.Rules.Types = lc.Rules.Types
	f.SetTypes(lc.Types...)
	f.Ctx = f.Ctx.WithChainID(voteChain)
	f.Bank.Fund(keepertest.ModuleAddress(types.ModuleName).String(), lc.Bank.ModuleBalance()...)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	return &liveChain{Fixture: f, ms: newMsgServer(f), voted: map[string]bool{}, trees: lc.trees,
		owner: lc.owner, challenger: lc.challenger, voters: lc.voters, noVotes: true}
}

// A date finalized with a leaf unpaid, exported and imported into a chain
// restarted at a low height, closes there when its last leaf is claimed:
// its closed_height is below its finalized_height. The invariants pass and
// the state round-trips: genesis validation compares the times only.
func TestCloseAfterRestartFromExport(t *testing.T) {
	alice, bob := sample.AccAddress(), sample.AccAddress()
	lc := newLiveChain(t, "2026-11-14", 1)
	tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", "2026-11-14", []leafSpec{
		{recipient: alice, rewardType: "network.node.trust", amount: tokens(t, "18.17540564")},
		{recipient: bob, rewardType: "network.node.lite", amount: tokens(t, "6.05846854")},
	})
	lc.trees["2026-11-14"] = tr
	lc.height = 9_500_000
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-21T02:00:00Z"), time.Hour, nil)
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusFinalized, d.Status)
	require.Greater(t, d.FinalizedHeight, int64(9_500_000))
	_, err := lc.claim(t, "2026-11-21T02:00:01Z", tr.claim(alice, 0))
	require.NoError(t, err)
	exported := lc.roundTrip(t)

	g := importLive(t, lc, exported)
	g.height = 4
	ctx := g.blockAtString(t, "2026-11-21T03:00:00Z")
	_, err = g.ms.Claim(ctx, tr.claim(bob, 1))
	require.NoError(t, err)
	closed := distributionOf(t, g.Fixture, "network", "2026-11-14")
	require.Equal(t, types.StatusClosed, closed.Status)
	require.Equal(t, int64(5), closed.ClosedHeight)
	require.Less(t, closed.ClosedHeight, closed.FinalizedHeight)
	require.NoError(t, g.Keeper.CheckInvariants(g.Ctx))
	g.roundTrip(t)
}

// Unresolved challenges whose bonds add up past 2^256 - 1 in a denomination
// are refused by genesis validation, before InitGenesis adds them up; each
// alone is a valid bond. A resolved challenge's bond is not added.
func TestGenesisRefusesBondsPastMaxAmount(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 1)
	lc.run(t, at(t, "2026-11-14T23:00:02Z"), at(t, "2026-11-16T10:00:00Z"), time.Hour, nil)
	ctx := lc.tx(t, "2026-11-16T10:00:00Z")
	lc.file(t, ctx, "2026-11-15")
	lc.file(t, ctx, "2026-11-15")
	exported := lc.roundTrip(t)
	require.Len(t, exported.Challenges, 2)
	maxAmount := math.NewIntFromBigInt(new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1)))
	exported.Challenges[0].Bond.Amount = maxAmount
	require.Equal(t, exported.Challenges[0].Bond.Denom, exported.Challenges[1].Bond.Denom)

	err := exported.ValidateWithTypes(lc.Keeper.TypeDefinitions())
	require.ErrorContains(t, err, "challenge 2: the bonds of the OPEN and UNDER_REVIEW challenges in "+exported.Challenges[0].Bond.Denom+" add up to more than 2^256 - 1")
	f := keepertest.NewFixture(t)
	f.Rules.BaseDecimals = lc.Rules.BaseDecimals
	f.Rules.Precision, f.Rules.Emission = lc.Rules.Precision, lc.Rules.Emission
	f.Rules.Types = lc.Rules.Types
	f.SetTypes(lc.Types...)
	require.NotPanics(t, func() { require.Error(t, f.Keeper.InitGenesis(f.Ctx, exported)) })

	// The largest bond alone passes validation (InitGenesis then checks
	// the module account holds it).
	exported.Challenges[1].Bond = sdk.NewCoin("other", math.OneInt())
	require.NoError(t, exported.ValidateWithTypes(lc.Keeper.TypeDefinitions()))
}

// The vote handler and admission refuse a reward count whose leaves claims
// could not prove at limits.max_proof_depth, and an implementation id longer
// than limits.max_implementation_id_bytes. Neither reads state.
func TestVoteCodedLimits(t *testing.T) {
	vf, a, _, _ := votedFixture(t)
	c := vf.Config
	c.Limits.MaxProofDepth = 2
	c.Limits.MaxImplementationIdBytes = 32
	vf.SetConfig(c)
	vf.ms = newMsgServer(vf.Fixture)
	vote := func(count uint64, id string) *types.MsgVote {
		m := votetest.New(a.agent, "network", voteDate, 1, 1, voteSnapshot, "limits",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300))
		m.Summary.RewardCount = count
		m.Implementation.Id = id
		return votetest.Seal(m, voteChain, 3)
	}
	for name, tc := range map[string]struct {
		msg  *types.MsgVote
		want error
	}{
		"4 leaves at depth 2":    {vote(4, strings.Repeat("a", 32)), nil},
		"5 leaves at depth 2":    {vote(5, "nodelabs.distributor"), types.ErrInvalidVote},
		"an id of 33 at 32":      {vote(2, strings.Repeat("a", 33)), types.ErrInvalidImplementation},
		"an id of 64, the limit": {vote(2, strings.Repeat("a", 64)), types.ErrInvalidImplementation},
	} {
		ctx, _ := vf.Ctx.CacheContext()
		_, err := vf.ms.Vote(ctx, tc.msg)
		ctx, _ = vf.Ctx.CacheContext()
		admitted := vf.Keeper.AdmitFeeExempt(ctx, tc.msg)
		if tc.want == nil {
			require.NoError(t, err, name)
			require.NoError(t, admitted, name)
			continue
		}
		require.ErrorIs(t, err, tc.want, name)
		require.ErrorIs(t, admitted, tc.want, name)
	}

	// The default limits: depth 32, so 2^32 leaves pass and 2^32 + 1 do
	// not; ids up to 32 bytes.
	c.Limits = types.DefaultConfig().Limits
	vf.SetConfig(c)
	vf.ms = newMsgServer(vf.Fixture)
	ctx, _ := vf.Ctx.CacheContext()
	_, err := vf.ms.Vote(ctx, vote(1<<32, strings.Repeat("a", 32)))
	require.NoError(t, err)
	ctx, _ = vf.Ctx.CacheContext()
	_, err = vf.ms.Vote(ctx, vote(2, strings.Repeat("a", 33)))
	require.ErrorIs(t, err, types.ErrInvalidImplementation)
	ctx, _ = vf.Ctx.CacheContext()
	_, err = vf.ms.Vote(ctx, vote(1<<32+1, "nodelabs.distributor"))
	require.ErrorIs(t, err, types.ErrInvalidVote)
	require.ErrorContains(t, err, "needs up to 33 proof hashes, more than limits.max_proof_depth 32")
}
