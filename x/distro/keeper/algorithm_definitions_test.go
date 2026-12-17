package keeper_test

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Algorithms are defined only in each network's code (D-190 to D-194): each
// has a number, an effective date, and the distribution types it lists with
// their reward types. A vote is checked against the algorithm the code gives
// its date; a claim against the algorithm its distribution's approved
// summary names, which the code must still define and give for the date;
// the tally counts no root under another algorithm; finalization blocks a
// date under another algorithm; and a node does not start while a date
// still to be paid has an approved summary under another algorithm.

// nanoV2 is network.node.nano as algorithm 2 defines it: a serial number
// before the issued date, both required. The network's check holds nano
// under algorithm 1 only.
func nanoV2() types.AlgorithmRewardType {
	return types.AlgorithmRewardType{
		Id: "network.node.nano",
		AttributeFields: []types.AttributeField{
			{Name: "serial", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT},
			{Name: "issued", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE},
		},
	}
}

// twoAlgorithms is the types' reward types as algorithm 1, from the types'
// first date, and algorithm 2, from from, which drops network.node.lite,
// redefines network.node.nano (nanoV2) and keeps the other reward types as
// they are.
func twoAlgorithms(t testing.TB, ts []keepertest.Type, from string) (a1, a2 types.Algorithm) {
	a1 = keepertest.Algorithm(1, ts[0].StartDay, ts...)
	a2 = keepertest.Algorithm(2, day(t, from), ts...)
	var network []types.AlgorithmRewardType
	for _, rt := range a2.DistributionTypes[0].RewardTypes {
		switch rt.Id {
		case "network.node.lite":
		case "network.node.nano":
			network = append(network, nanoV2())
		default:
			network = append(network, rt)
		}
	}
	a2.DistributionTypes[0].RewardTypes = network
	return a1, a2
}

// algorithmChain is a live chain from 2026-11-14 with heldTypes, whose code
// defines twoAlgorithms with algorithm 2 from from. Voters state algorithm
// 2 on its dates, and on them a date without a tree is voted with
// network.node.trust alone.
func algorithmChain(t *testing.T, from string) *liveChain {
	t.Helper()
	ts := heldTypes(t, "2026-11-14")
	lc := newLiveChainWith(t, "2026-11-14", 1, ts)
	a1, a2 := twoAlgorithms(t, ts, from)
	lc.SetAlgorithms(a1, a2)
	// The network holds nano under algorithm 1 only.
	useHoldCheck(lc).Algorithms = map[uint32]bool{1: true}
	lc.algorithm = func(date string) uint32 {
		if day(t, date) >= day(t, from) {
			return 2
		}
		return 1
	}
	lc.totals = func(date string) []types.RewardTypeAmount {
		if day(t, date) >= day(t, from) {
			return []types.RewardTypeAmount{votetest.Total("network.node.trust", 1000)}
		}
		return []types.RewardTypeAmount{votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)}
	}
	return lc
}

// sealedVote is agent's vote on a network date in round 1, at the date's
// snapshot height, stating algorithm and totals.
func sealedVote(t *testing.T, lc *liveChain, agent, date string, algorithm uint32, totals ...types.RewardTypeAmount) *types.MsgVote {
	t.Helper()
	s, err := lc.Keeper.Snapshots.Get(lc.Ctx, day(t, date))
	require.NoError(t, err)
	m := votetest.New(agent, "network", date, 1, algorithm, s.Height, "manual/"+date, totals...)
	return votetest.Seal(m, voteChain, 3)
}

// runUntil runs a block every hour from the chain's next hour until date's
// distribution has status want, and fails if it does not within two weeks.
func runUntil(t *testing.T, lc *liveChain, date string, want types.DistributionStatus) {
	t.Helper()
	now := lc.Ctx.BlockTime()
	if now.IsZero() || now.Before(types.StartOfDay(day(t, date)+1)) {
		now = types.StartOfDay(day(t, date) + 1).Add(2 * time.Second)
	} else {
		now = now.Add(time.Hour)
	}
	for i := 0; i < 24*14; i++ {
		lc.blockAt(t, now)
		if d, err := lc.Keeper.Distributions.Get(lc.Ctx, collections.Join("network", day(t, date))); err == nil && d.Status == want {
			return
		}
		now = now.Add(time.Hour)
	}
	t.Fatalf("%s not %s by %s", date, want, now)
}

// Two algorithms with different fields for one reward type. Each claim uses
// the algorithm its distribution's summary names, and the network's check
// is given it: a nano leaf of an algorithm-1 date stays held, as the network
// holds nano under algorithm 1, although algorithm 2 pays nano at once, and
// a nano leaf of an algorithm-2 date is encoded with algorithm 2's two
// fields and paid. A reward type algorithm 2 drops is still claimed on an
// algorithm-1 date.
func TestClaimsUseTheSummarysAlgorithm(t *testing.T) {
	lc := algorithmChain(t, "2026-11-16")
	r1, r2 := sample.AccAddress(), sample.AccAddress()
	defs := lc.Keeper.TypeDefinitions()
	tr15 := newRewardTreeV(t, defs, 1, "network", "2026-11-15", []leafSpec{
		{recipient: r1, rewardType: "network.node.nano", amount: math.NewInt(600), attrs: []string{"2026-10-21"}},
		{recipient: r2, rewardType: "network.node.lite", amount: math.NewInt(300)},
		{recipient: r2, rewardType: "network.node.trust", amount: math.NewInt(100)},
	})
	tr16 := newRewardTreeV(t, defs, 2, "network", "2026-11-16", []leafSpec{
		{recipient: r1, rewardType: "network.node.nano", amount: math.NewInt(500), attrs: []string{"7", "2026-10-21"}},
		{recipient: r2, rewardType: "network.node.trust", amount: math.NewInt(200)},
	})
	lc.trees["2026-11-15"], lc.trees["2026-11-16"] = tr15, tr16
	finalizeOn(t, lc, "2026-11-16")
	require.Equal(t, uint32(1), lc.dist(t, "2026-11-15").Summary.Algorithm)
	require.Equal(t, uint32(2), lc.dist(t, "2026-11-16").Summary.Algorithm)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-15").Status)

	// Algorithm 1's nano: held, as algorithm 1 says. Stated with algorithm
	// 2's two fields it fails too.
	_, err := lc.claim(t, "2026-11-25T00:00:00Z", tr15.claim(r1, 0))
	require.ErrorIs(t, err, types.ErrClaimIneligible)
	other := tr15.item(0)
	other.Attributes = []string{"7", "2026-10-21"}
	_, err = lc.claim(t, "2026-11-25T00:00:00Z", claimOf(r1, other))
	require.ErrorIs(t, err, types.ErrInvalidAttributes)
	require.True(t, balance(lc.Fixture, r1).IsZero())

	// Algorithm 2's nano stated with algorithm 1's single field fails; with
	// algorithm 2's two fields it is paid at once.
	wrong := tr16.item(0)
	wrong.Attributes = []string{"2026-10-21"}
	_, err = lc.claim(t, "2026-11-25T00:00:01Z", claimOf(r1, wrong))
	require.ErrorIs(t, err, types.ErrInvalidAttributes)
	require.True(t, balance(lc.Fixture, r1).IsZero())
	_, err = lc.claim(t, "2026-11-25T00:00:02Z", tr16.claim(r1, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(500), balance(lc.Fixture, r1))

	// lite, which algorithm 2 drops, is claimed on the algorithm-1 date.
	_, err = lc.claim(t, "2026-11-25T00:00:03Z", tr15.claim(r2, 1, 2))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(400), balance(lc.Fixture, r2))

	// The hold released, algorithm 1's nano is paid.
	claimCheckOf(lc).Released[r1+"/2026-10-21"] = true
	_, err = lc.claim(t, "2026-11-25T00:00:04Z", tr15.claim(r1, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(1100), balance(lc.Fixture, r1))
	lc.roundTrip(t)
}

// A vote's summary must name the algorithm the code gives its date
// (ErrWrongAlgorithm) and one the code defines (ErrUnsupportedAlgorithm),
// and its reward types are checked against that algorithm's list: a reward
// type algorithm 2 drops is refused on algorithm 2's dates and accepted on
// algorithm 1's.
func TestVoteChecksTheDatesAlgorithm(t *testing.T) {
	lc := algorithmChain(t, "2026-11-16")
	lc.noVotes = true
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-17T02:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-16").Status)
	agent := lc.voters[0].agent
	lite := votetest.Total("network.node.lite", 300)
	trust := votetest.Total("network.node.trust", 700)
	all := votetest.Total("network.node.trust", 1000)

	_, err := lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-16", 2, lite, trust))
	require.ErrorIs(t, err, types.ErrUnknownRewardType)
	require.ErrorContains(t, err, `"network.node.lite"`)
	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-16", 1, lite, trust))
	require.ErrorIs(t, err, types.ErrWrongAlgorithm, "algorithm 1 on algorithm 2's date")
	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-15", 2, all))
	require.ErrorIs(t, err, types.ErrWrongAlgorithm, "algorithm 2 before its effective date")
	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-16", 3, all))
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithm, "an algorithm the code does not define")
	require.NotErrorIs(t, err, types.ErrWrongAlgorithm)
	require.Zero(t, lc.votesOn(t, "2026-11-16"))

	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-16", 2, all))
	require.NoError(t, err)
	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-15", 1, lite, trust))
	require.NoError(t, err)
}

// A reward type dropped from every algorithm in code while stored summaries
// name it stops nothing: the node restarts and runs its blocks, and the
// state round-trips. Its claims fail with ErrUnknownRewardType until a
// release defines it again, and then are paid.
func TestClaimUnderDroppedRewardType(t *testing.T) {
	a := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", []leafSpec{
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(30)},
		{recipient: a, rewardType: "network.node.trust", amount: math.NewInt(70)},
	})
	original := lc.Types
	ts := append([]keepertest.Type(nil), original...)
	ts[0].RewardTypes = []types.AlgorithmRewardType{ts[0].RewardTypes[0]}
	require.Equal(t, "network.node.trust", ts[0].RewardTypes[0].Id)
	lc.SetTypes(ts...)
	lc.ms = newMsgServer(lc.Fixture)
	lc.noVotes = true
	lc.blockAt(t, lc.Ctx.BlockTime().Add(time.Hour))

	_, err := lc.claim(t, "2026-11-25T00:00:00Z", tr.claim(a, 0))
	require.ErrorIs(t, err, types.ErrUnknownRewardType)
	require.True(t, balance(lc.Fixture, a).IsZero())
	_, err = lc.claim(t, "2026-11-25T00:00:01Z", tr.claim(a, 1))
	require.NoError(t, err, "a reward type the algorithm still lists")
	lc.roundTrip(t)

	lc.SetTypes(original...)
	lc.ms = newMsgServer(lc.Fixture)
	_, err = lc.claim(t, "2026-11-25T00:00:02Z", tr.claim(a, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(100), balance(lc.Fixture, a))
}

// A claim whose distribution's approved summary names an algorithm the
// running code does not define fails with ErrUnsupportedAlgorithm, and one
// whose summary names an algorithm the code no longer gives for the date
// fails with ErrWrongAlgorithm (D-194); nothing is paid, whatever the
// claim asks to skip. Code that gives the date its algorithm again pays it.
func TestClaimUnderAnotherAlgorithm(t *testing.T) {
	lc := algorithmChain(t, "2026-11-16")
	a := sample.AccAddress()
	tr16 := newRewardTreeV(t, lc.Keeper.TypeDefinitions(), 2, "network", "2026-11-16", []leafSpec{
		{recipient: a, rewardType: "network.node.trust", amount: math.NewInt(200)},
	})
	lc.trees["2026-11-16"] = tr16
	finalizeOn(t, lc, "2026-11-16")
	a1, a2 := twoAlgorithms(t, lc.Types, "2026-11-16")

	// Code that drops algorithm 2.
	lc.SetAlgorithms(a1)
	lc.ms = newMsgServer(lc.Fixture)
	m := tr16.claim(a, 0)
	_, err := lc.claim(t, "2026-11-30T00:00:00Z", m)
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithm)
	require.ErrorContains(t, err, "algorithm 2")
	require.True(t, balance(lc.Fixture, a).IsZero())

	// Code that defines algorithm 2 but from a later date, so the date's
	// algorithm is 1.
	moved := a2
	moved.EffectiveDay = day(t, "2026-11-17")
	lc.SetAlgorithms(a1, moved)
	lc.ms = newMsgServer(lc.Fixture)
	_, err = lc.claim(t, "2026-11-30T00:00:01Z", m)
	require.ErrorIs(t, err, types.ErrWrongAlgorithm)
	require.True(t, balance(lc.Fixture, a).IsZero())

	// Code that gives the date algorithm 2 again: paid.
	lc.SetAlgorithms(a1, a2)
	lc.ms = newMsgServer(lc.Fixture)
	_, err = lc.claim(t, "2026-11-30T00:00:02Z", m)
	require.NoError(t, err)
	require.Equal(t, math.NewInt(200), balance(lc.Fixture, a))
}

// A root whose summary names an algorithm other than the one the code
// gives its date never qualifies at a tally (D-194), however much weight it
// has: after an upgrade that moves the date to algorithm 2, the votes under
// algorithm 1 stop counting, and the date is approved once the voters vote
// again under algorithm 2.
func TestTallySkipsARootUnderAnotherAlgorithm(t *testing.T) {
	lc := algorithmChain(t, "2026-11-20")
	lc.noVotes = true
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-16T02:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-15").Status)
	all := votetest.Total("network.node.trust", 1000)
	// 2026-11-14, under algorithm 1 before and after the upgrade, is voted
	// so that it is approved and the tallies move on to 2026-11-15.
	_, err := lc.ms.Vote(lc.Ctx, sealedVote(t, lc, lc.voters[0].agent, "2026-11-14", 1,
		votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)))
	require.NoError(t, err)
	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, lc.voters[0].agent, "2026-11-15", 1, all))
	require.NoError(t, err)

	// The upgrade: algorithm 2 from 2026-11-15, the date being voted.
	a1, a2 := twoAlgorithms(t, lc.Types, "2026-11-15")
	lc.SetAlgorithms(a1, a2)
	lc.ms = newMsgServer(lc.Fixture)
	lc.run(t, lc.Ctx.BlockTime().Add(time.Hour), lc.Ctx.BlockTime().Add(4*24*time.Hour), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-15").Status, "the only root, with all the weight, is under algorithm 1")
	tallies, err := queryServer(lc.Fixture).RootTallies(lc.Ctx, &types.QueryRootTalliesRequest{DistributionType: "network", Day: "2026-11-15"})
	require.NoError(t, err)
	require.NotEmpty(t, tallies.RootTallies, "the root was tallied")

	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, lc.voters[0].agent, "2026-11-15", 2, all))
	require.NoError(t, err)
	runUntil(t, lc, "2026-11-15", types.StatusApproved)
	require.Equal(t, uint32(2), lc.dist(t, "2026-11-15").Summary.Algorithm)
}

// Finalization blocks an APPROVED date whose summary names an algorithm
// other than the one the code gives its date, with the reason
// algorithm_mismatch (D-194). It is a defensive check: the start-up checks
// stop a node with such a date first, so the test marks them run.
func TestFinalizationBlockedOnAlgorithmMismatch(t *testing.T) {
	lc := algorithmChain(t, "2026-11-16")
	runUntil(t, lc, "2026-11-16", types.StatusApproved)
	require.Equal(t, uint32(2), lc.dist(t, "2026-11-16").Summary.Algorithm)

	a1, a2 := twoAlgorithms(t, lc.Types, "2026-11-16")
	moved := a2
	moved.EffectiveDay = day(t, "2026-11-17")
	lc.SetAlgorithms(a1, moved)
	lc.ms = newMsgServer(lc.Fixture)
	keeper.MarkStartupCheckedForTest(lc.Keeper)
	lc.noVotes = true

	var blocked []string
	now := lc.Ctx.BlockTime()
	for i := 0; i < 24*14 && blocked == nil; i++ {
		now = now.Add(time.Hour)
		ctx := lc.blockAt(t, now)
		for _, e := range ctx.EventManager().Events() {
			if e.Type != types.EventTypeFinalizationBlocked {
				continue
			}
			for _, a := range e.Attributes {
				if a.Key == types.AttributeKeyReason {
					blocked = strings.Split(a.Value, ",")
				}
			}
		}
	}
	require.Contains(t, blocked, types.BlockedAlgorithmMismatch)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-16").Status)
	require.True(t, lc.dist(t, "2026-11-16").FinalizationBlocked)

	// Code that gives the date algorithm 2 again: it finalizes.
	lc.SetAlgorithms(a1, a2)
	lc.ms = newMsgServer(lc.Fixture)
	finalizeOn(t, lc, "2026-11-16")
}

// The start-up check of D-194: a node does not start, at genesis or at a
// restart, while an APPROVED date or a FINALIZED date not yet CLOSED has an
// approved summary under an algorithm the code does not define or does not
// give for the date, and the error names each such date. A CLOSED date and
// a VOTING date are not checked.
func TestStartupRefusesApprovedDatesUnderAnotherAlgorithm(t *testing.T) {
	lc := algorithmChain(t, "2026-11-16")
	a := sample.AccAddress()
	// 2026-11-15 is under algorithm 1, which every code below gives it;
	// 2026-11-16 under algorithm 2 has one leaf, unclaimed.
	lc.trees["2026-11-16"] = newRewardTreeV(t, lc.Keeper.TypeDefinitions(), 2, "network", "2026-11-16", []leafSpec{
		{recipient: a, rewardType: "network.node.trust", amount: math.NewInt(200)},
	})
	finalizeOn(t, lc, "2026-11-16")
	runUntil(t, lc, "2026-11-17", types.StatusApproved)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-16").Status)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-17").Status)
	a1, a2 := twoAlgorithms(t, lc.Types, "2026-11-16")
	exported, err := lc.Keeper.ExportGenesis(lc.Ctx)
	require.NoError(t, err)

	restart := func(as ...types.Algorithm) error {
		lc.SetAlgorithms(as...)
		return keeper.RunStartupChecksForTest(lc.Ctx, lc.Keeper, false)
	}
	importWith := func(as ...types.Algorithm) error {
		f := keepertest.NewFixture(t)
		f.Rules.BaseDecimals = lc.Rules.BaseDecimals
		f.Rules.Precision, f.Rules.Emission = lc.Rules.Precision, lc.Rules.Emission
		f.Rules.Types = lc.Rules.Types
		f.Config = lc.Config
		f.ClaimCheck = lc.ClaimCheck
		f.Types = lc.Types
		f.SetAlgorithms(as...)
		f.Ctx = f.Ctx.WithChainID(voteChain)
		f.Bank.Fund(keepertest.ModuleAddress(types.ModuleName).String(), lc.Bank.ModuleBalance()...)
		return f.Keeper.InitGenesis(f.Ctx, exported)
	}
	require.NoError(t, restart(a1, a2))
	require.NoError(t, importWith(a1, a2))

	// Code that drops algorithm 2: the FINALIZED and the APPROVED dates
	// under it are named, not 2026-11-15, under algorithm 1, nor a VOTING
	// date. (A CLOSED date is checked last below.)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-15").Status)
	require.Equal(t, uint32(1), lc.dist(t, "2026-11-15").Summary.Algorithm)
	voting := ""
	require.NoError(t, lc.Keeper.Distributions.Walk(lc.Ctx, nil, func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		if d.Status == types.StatusVoting {
			voting = types.DateFromDay(d.Day)
		}
		return voting != "", nil
	}))
	require.NotEmpty(t, voting, "a VOTING date")
	for _, err := range []error{restart(a1), importWith(a1)} {
		require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
		require.ErrorContains(t, err, "an approved summary under an algorithm the code does not give for them")
		require.ErrorContains(t, err, "network 2026-11-16 (FINALIZED): summary names algorithm 2, which the code does not define")
		require.ErrorContains(t, err, "network 2026-11-17 (APPROVED): summary names algorithm 2")
		require.NotContains(t, err.Error(), "2026-11-15")
		require.NotContains(t, err.Error(), voting)
	}
	// Genesis validation alone, before InitGenesis's start-up checks,
	// refuses it too.
	onlyA1, err := types.NewTypeDefinitions([]types.Algorithm{a1}, false)
	require.NoError(t, err)
	err = exported.ValidateWithTypes(onlyA1)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, "network 2026-11-16 (FINALIZED): summary names algorithm 2, which the code does not define")

	// Code that moves algorithm 2 to 2026-11-17: only 2026-11-16 is under
	// another algorithm now.
	moved := a2
	moved.EffectiveDay = day(t, "2026-11-17")
	err = restart(a1, moved)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, "network 2026-11-16 (FINALIZED): summary names algorithm 2, but the code gives algorithm 1 for the date")
	require.NotContains(t, err.Error(), "2026-11-17")
	// And in a later block after a restart: BeginBlock refuses.
	lc.SetAlgorithms(a1, moved)
	require.ErrorIs(t, lc.Keeper.BeginBlock(lc.Ctx.WithBlockHeight(lc.height+1).WithBlockTime(lc.Ctx.BlockTime().Add(time.Hour))), types.ErrInvalidTypeConfig)

	// Once the finalized date is closed, it is not checked: the same code
	// that refused above starts.
	lc.SetAlgorithms(a1, a2)
	lc.ms = newMsgServer(lc.Fixture)
	_, err = lc.claim(t, "2026-11-30T00:00:00Z", lc.trees["2026-11-16"].claim(a, 0))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-16").Status)
	require.NoError(t, restart(a1, moved))
}

// The queries: Algorithm, Algorithms and ActiveAlgorithm return the code's
// algorithms with whether the limit rules support each; RewardType and
// RewardTypes take a required algorithm; AlgorithmsInUse lists the
// algorithms of distributions not closed and whether the code defines each.
func TestAlgorithmQueries(t *testing.T) {
	lc := algorithmChain(t, "2026-11-16")
	finalizeOn(t, lc, "2026-11-16")
	q := queryServer(lc.Fixture)
	ctx := lc.Ctx
	a1, a2 := twoAlgorithms(t, lc.Types, "2026-11-16")

	_, err := q.RewardType(ctx, &types.QueryRewardTypeRequest{Id: "network.node.lite"})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	_, err = q.RewardType(ctx, &types.QueryRewardTypeRequest{Algorithm: 3, Id: "network.node.lite"})
	require.ErrorIs(t, err, types.ErrAlgorithmNotFound)
	_, err = q.RewardType(ctx, &types.QueryRewardTypeRequest{Algorithm: 2, Id: "network.node.lite"})
	require.ErrorIs(t, err, types.ErrUnknownRewardType)
	r, err := q.RewardType(ctx, &types.QueryRewardTypeRequest{Algorithm: 1, Id: "network.node.lite"})
	require.NoError(t, err)
	require.Equal(t, "network", r.DistributionType)
	r, err = q.RewardType(ctx, &types.QueryRewardTypeRequest{Algorithm: 2, Id: "network.node.nano"})
	require.NoError(t, err)
	require.Equal(t, nanoV2(), r.RewardType)

	_, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{DistributionType: "network"})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	_, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{Algorithm: 3})
	require.ErrorIs(t, err, types.ErrAlgorithmNotFound)
	_, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{Algorithm: 1, DistributionType: "other"})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)
	ids := func(rts []types.AlgorithmRewardType) []string {
		var out []string
		for _, rt := range rts {
			out = append(out, rt.Id)
		}
		return out
	}
	rs, err := q.RewardTypes(ctx, &types.QueryRewardTypesRequest{Algorithm: 1, DistributionType: "network"})
	require.NoError(t, err)
	require.Equal(t, []string{"network.node.lite", "network.node.nano", "network.node.trust"}, ids(rs.RewardTypes))
	rs, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{Algorithm: 2, DistributionType: "network"})
	require.NoError(t, err)
	require.Equal(t, []string{"network.node.nano", "network.node.trust"}, ids(rs.RewardTypes))
	rs, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{Algorithm: 2})
	require.NoError(t, err)
	require.Len(t, rs.RewardTypes, 4, "both types' reward types")

	// Algorithm, Algorithms, ActiveAlgorithm.
	norm := func(a types.Algorithm) types.Algorithm { return types.NormalizeAlgorithms([]types.Algorithm{a})[0] }
	one, err := q.Algorithm(ctx, &types.QueryAlgorithmRequest{Number: 2})
	require.NoError(t, err)
	require.Equal(t, norm(a2), one.Entry.Algorithm)
	require.True(t, one.Entry.LimitsSupported)
	_, err = q.Algorithm(ctx, &types.QueryAlgorithmRequest{Number: 3})
	require.ErrorIs(t, err, types.ErrAlgorithmNotFound)
	_, err = q.Algorithm(ctx, &types.QueryAlgorithmRequest{})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	list, err := q.Algorithms(ctx, &types.QueryAlgorithmsRequest{})
	require.NoError(t, err)
	require.Len(t, list.Entries, 2)
	require.Equal(t, norm(a1), list.Entries[0].Algorithm)
	require.Equal(t, norm(a2), list.Entries[1].Algorithm)
	for date, want := range map[string]uint32{"2026-11-14": 1, "2026-11-15": 1, "2026-11-16": 2, "2027-01-01": 2} {
		act, err := q.ActiveAlgorithm(ctx, &types.QueryActiveAlgorithmRequest{Day: date})
		require.NoError(t, err)
		require.Equal(t, want, act.Entry.Algorithm.Number, date)
	}
	_, err = q.ActiveAlgorithm(ctx, &types.QueryActiveAlgorithmRequest{Day: "2026-11-13"})
	require.ErrorIs(t, err, types.ErrAlgorithmNotFound)

	// The limit rules not supporting algorithm 2.
	lc.Rules.Override = limits.Versioned{1: lc.Rules.Rules}
	list, err = q.Algorithms(ctx, &types.QueryAlgorithmsRequest{})
	require.NoError(t, err)
	require.True(t, list.Entries[0].LimitsSupported)
	require.False(t, list.Entries[1].LimitsSupported)
	require.Equal(t, types.LimitReasonUnsupportedAlgorithm, list.Entries[1].LimitsReason)
	require.Equal(t, "2", list.Entries[1].LimitsDetail)
	require.Equal(t, "network", list.Entries[1].LimitsDistributionType)
	require.Equal(t, "2026-11-16", list.Entries[1].LimitsDay)
	lc.Rules.Override = nil

	inUse := func() []types.AlgorithmInUse {
		t.Helper()
		res, err := queryServer(lc.Fixture).AlgorithmsInUse(lc.Ctx, &types.QueryAlgorithmsInUseRequest{})
		require.NoError(t, err)
		return res.Algorithms
	}
	require.Equal(t, []types.AlgorithmInUse{{Algorithm: 1, Defined: true}, {Algorithm: 2, Defined: true}}, inUse())
	lc.SetAlgorithms(a1)
	require.Equal(t, []types.AlgorithmInUse{{Algorithm: 1, Defined: true}, {Algorithm: 2, Defined: false}}, inUse())
}

// Reward type ids of every length end to end: with the default limit, ids
// of 31 and 32 bytes go into the leaves as plain text; with the limit off,
// ids of 33 and 64 bytes go in as their SHA-256 (FB-4). Each is voted,
// approved, finalized and claimed.
func TestRewardTypeIDLengthsEndToEnd(t *testing.T) {
	const (
		id31 = "network.node.thirty_one_bytes_x"
		id32 = "network.node.thirty_two_bytes_xy"
		id33 = "network.node.thirty_three_bytes_x"
		id64 = "network.node.sixty_four_bytes_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	)
	for _, c := range []struct {
		long bool
		ids  [2]string
		lens [2]int
	}{
		{false, [2]string{id31, id32}, [2]int{31, 32}},
		{true, [2]string{id33, id64}, [2]int{33, 64}},
	} {
		t.Run(c.ids[0], func(t *testing.T) {
			require.Len(t, c.ids[0], c.lens[0])
			require.Len(t, c.ids[1], c.lens[1])
			lc := newLiveChain(t, "2026-11-14", 1)
			ts := append([]keepertest.Type(nil), lc.Types...)
			network := append([]types.AlgorithmRewardType(nil), ts[0].RewardTypes...)
			for _, id := range c.ids {
				network = append(network, types.AlgorithmRewardType{Id: id})
			}
			ts[0].RewardTypes = network
			if c.long {
				// Refused while the limit is on.
				f := keepertest.NewFixture(t)
				require.Panics(t, func() { f.SetTypes(ts...) })
				lc.setConfig(func(cfg *types.Config) { cfg.Limits.AllowLongRewardTypeIds = true })
			}
			lc.SetTypes(ts...)
			lc.ms = newMsgServer(lc.Fixture)

			a := sample.AccAddress()
			tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", "2026-11-15", []leafSpec{
				{recipient: a, rewardType: c.ids[0], amount: math.NewInt(11)},
				{recipient: a, rewardType: c.ids[1], amount: math.NewInt(22)},
			})
			for i, id := range c.ids {
				var want merkle.Word
				if c.long {
					want = sha256.Sum256([]byte(id))
				} else {
					copy(want[:], id)
				}
				require.Equal(t, want, tr.leaves[i].RewardTypeID, id)
			}
			lc.trees["2026-11-15"] = tr
			finalizeOn(t, lc, "2026-11-15")
			_, err := lc.claim(t, "2026-11-30T00:00:00Z", tr.claim(a, 0, 1))
			require.NoError(t, err)
			require.Equal(t, math.NewInt(33), balance(lc.Fixture, a))
			lc.roundTrip(t)
		})
	}
}
