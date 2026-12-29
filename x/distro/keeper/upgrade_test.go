package keeper_test

import (
	"bytes"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// rawStore lists every key and value in the module's store.
func rawStore(t testing.TB, f *keepertest.Fixture, ctx sdk.Context) [][2][]byte {
	t.Helper()
	it := f.KVStore(ctx).Iterator(nil, nil)
	defer it.Close()
	var out [][2][]byte
	for ; it.Valid(); it.Next() {
		out = append(out, [2][]byte{append([]byte(nil), it.Key()...), append([]byte(nil), it.Value()...)})
	}
	return out
}

// earlierModule is a node of the populated chain's network whose distro
// store holds an earlier module's state: a genesis of its own, and keys the
// module does not use at prefix 0, at a prefix it uses (5, the
// distributions) and at prefixes it does not (25 and 255), whose values no
// collection could decode.
func earlierModule(t *testing.T, p *populated) *keepertest.Fixture {
	t.Helper()
	f := lifecycleFrom(t, "2026-11-14")
	f.Ctx = f.Ctx.WithChainID(voteChain).WithBlockHeight(9_600_000).WithBlockTime(at(t, "2026-11-23T03:00:00Z"))
	f.Bank.Fund(keepertest.ModuleAddress(types.BondAccountName).String(), p.Bank.BondBalance()...)
	store := f.KVStore(f.Ctx)
	for _, k := range [][]byte{{0x00}, {0x00, 'p', 'a', 'r', 'a', 'm', 's'}, {0x05, 0xff, 0xfe}, {25, 1, 2, 3}, {0xff, 0xff}} {
		store.Set(k, []byte("from the earlier module"))
	}
	require.Error(t, f.Keeper.CheckInvariants(f.Ctx), "the foreign key at prefix 5 is not a distribution")
	return f
}

// ReplaceEarlierModule deletes every key of the store, foreign keys at
// prefix 0, at a used prefix and at unused ones included, and starts the
// module from the given genesis: afterwards the store is byte for byte the
// store of a fresh node that ran InitGenesis with it, and every invariant
// holds.
func TestReplaceEarlierModule(t *testing.T) {
	p := populatedChain(t)
	gs, err := p.Keeper.ExportGenesis(p.Ctx)
	require.NoError(t, err)
	f := earlierModule(t, p)
	require.NoError(t, f.Keeper.ReplaceEarlierModule(f.Ctx, gs))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	fresh := importGenesis(t, p.liveChain, gs)
	got, want := rawStore(t, f, f.Ctx), rawStore(t, fresh, fresh.Ctx)
	require.Equal(t, len(want), len(got))
	for i := range want {
		require.True(t, bytes.Equal(want[i][0], got[i][0]) && bytes.Equal(want[i][1], got[i][1]), "key %x", want[i][0])
	}
	for _, kv := range got {
		require.NotZero(t, kv[0][0], "nothing left at prefix 0")
		require.NotEqual(t, []byte("from the earlier module"), kv[1])
	}
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
}

// closingMissedGenesis is gs, the populated chain's export, with network
// Nov 15 (FINALIZED, three rewards of 70, 20 and 10, the first claimed) given
// every reward claimed: its claims record, chunk and minted_total as its
// last claims would leave them, with the end of the block that would close
// it not run. Genesis validation accepts it (a FINALIZED distribution may
// have every reward claimed, as when a closing check failed); the audit
// refuses it with closing_missed, as every closing check holds.
func closingMissedGenesis(t *testing.T, gs *types.GenesisState) *types.GenesisState {
	t.Helper()
	bz, err := gs.Marshal()
	require.NoError(t, err)
	out := new(types.GenesisState)
	require.NoError(t, out.Unmarshal(bz))
	d15 := day(t, "2026-11-15")
	edited := 0
	for i := range out.DistributionClaims {
		c := &out.DistributionClaims[i]
		if c.DistributionType == "network" && c.Day == d15 {
			require.Equal(t, uint64(1), c.ClaimedRewardCount)
			c.ClaimedRewardCount, c.ClaimedRewardTotal = 3, c.ClaimedRewardTotal.AddRaw(30)
			edited++
		}
	}
	for i := range out.ClaimChunks {
		c := &out.ClaimChunks[i]
		if c.DistributionType == "network" && c.Day == d15 {
			for _, idx := range []uint64{1, 2} {
				_, b, mask := types.ChunkOf(idx)
				c.Bits[b] |= mask
			}
			edited++
		}
	}
	require.Equal(t, 2, edited)
	out.ModuleTotals.MintedTotal = out.ModuleTotals.MintedTotal.AddRaw(30)
	for _, d := range out.Distributions {
		if d.DistributionType == "network" && d.Day == d15 {
			require.Equal(t, types.StatusFinalized, d.Status)
			require.Equal(t, uint64(3), d.Summary.RewardCount)
			require.Equal(t, "100", d.Summary.RewardTotal.String())
		}
	}
	return out
}

// ReplaceEarlierModule refuses a nil genesis, a genesis that fails
// validation, one InitGenesis refuses (here, the module account holds less
// than the open challenges' bonds), and one that passes both but fails the
// audit (closingMissedGenesis). Each time the store is left exactly as it
// was, the earlier module's keys included, and nothing is emitted.
func TestReplaceEarlierModuleRefusals(t *testing.T) {
	p := populatedChain(t)
	gs, err := p.Keeper.ExportGenesis(p.Ctx)
	require.NoError(t, err)

	invalid := *gs
	invalid.Params.Voting.Agents.MaxPerOperator = 0
	missed := closingMissedGenesis(t, gs)
	require.NoError(t, missed.ValidateWithTypes(p.Keeper.TypeDefinitions()), "validation accepts it")
	_, err = p.ImportFresh(t, missed, p.Bank.BondBalance())
	require.NoError(t, err, "InitGenesis accepts it")

	for name, tc := range map[string]struct {
		gs       *types.GenesisState
		fund     bool
		want     error
		contains []string
	}{
		"nil":            {gs: nil, fund: true, want: types.ErrInvalidConfig},
		"invalid":        {gs: &invalid, fund: true, want: types.ErrInvalidParams},
		"bonds not held": {gs: gs, fund: false, want: types.ErrRecordMismatch},
		"audit refuses": {gs: missed, fund: true, want: types.ErrRecordMismatch,
			contains: []string{types.AuditClosingMissed + ": ", "network 2026-11-15 is FINALIZED with every reward claimed"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := earlierModule(t, p)
			if !tc.fund {
				mod := keepertest.ModuleAddress(types.BondAccountName)
				require.NoError(t, f.Bank.SendCoinsFromModuleToAccount(f.Ctx, types.BondAccountName, sdk.AccAddress(mod.Bytes()[:19]),
					f.Bank.BondBalance()))
			}
			before := rawStore(t, f, f.Ctx)
			ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
			var err error
			r := storeReads(t, f, func() { err = f.Keeper.ReplaceEarlierModule(ctx, tc.gs) })
			require.ErrorIs(t, err, tc.want)
			for _, c := range tc.contains {
				require.ErrorContains(t, err, c)
			}
			if tc.fund && tc.gs != missed {
				require.Zero(t, r.Entries, "a genesis refused by validation costs no walk of the old store")
			}
			require.Equal(t, before, rawStore(t, f, f.Ctx), "the store is unchanged")
			require.Empty(t, ctx.EventManager().Events(), "nothing emitted")
		})
	}
}

// correctionChain is a live chain of the network type alone from Nov 14
// with one voter, run hourly to Nov 21 10:00: Nov 14 FINALIZED, Nov 15 to
// Nov 17 APPROVED, Nov 18 to Nov 20 VOTING, each date's snapshot 24 blocks
// after the one before.
func correctionChain(t *testing.T) *liveChain {
	t.Helper()
	lc := newLiveChainWith(t, "2026-11-14", 1, lifecycleTypes(t, "2026-11-14")[:1])
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-21T10:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-17").Status)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-18").Status)
	return lc
}

// correct runs CorrectSnapshot in a transaction at when; on an error it
// checks nothing was written or emitted.
func (lc *liveChain) correct(t *testing.T, when, date string, height int64) (sdk.Context, error) {
	t.Helper()
	ctx := lc.tx(t, when)
	var err error
	r := storeReads(t, lc.Fixture, func() { err = lc.Keeper.CorrectSnapshot(ctx, types.Snapshot{Day: day(t, date), Height: height}) })
	if err != nil {
		require.Zero(t, r.Writes, "nothing written")
		require.Empty(t, ctx.EventManager().Events(), "nothing emitted")
	}
	return ctx, err
}

// CorrectSnapshot's refusals (plan P-10), each with ErrInvalidSnapshotCorrection
// and nothing written: a date with no snapshot; a negative height; a height
// at or above the block's; the height already recorded; a height below the
// previous date's or above the next date's; and a date with a distribution
// VOTING, APPROVED, FINALIZED or CLOSED.
func TestCorrectSnapshotRefusals(t *testing.T) {
	lc := correctionChain(t)
	h := func(date string) int64 { return snapshotOf(t, lc.Fixture, date).Height }
	ctx := lc.tx(t, "2026-11-21T10:00:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-18"))
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-11-19").Status)

	for _, tc := range []struct {
		name, date string
		height     int64
		want       string
	}{
		{"no snapshot", "2026-11-25", 5, "has no snapshot"},
		{"before the first snapshot", "2026-11-13", 5, "has no snapshot"},
		{"negative", "2026-11-19", -1, "is not from 0"},
		{"the same height", "2026-11-19", h("2026-11-19"), "already has height"},
		{"below the previous date's", "2026-11-19", h("2026-11-18") - 1, "is below 2026-11-18's"},
		{"above the next date's", "2026-11-19", h("2026-11-20") + 1, "is above 2026-11-20's"},
		{"APPROVED", "2026-11-17", h("2026-11-17") - 1, "is APPROVED"},
		{"FINALIZED", "2026-11-14", h("2026-11-14") - 1, "is FINALIZED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := lc.correct(t, "2026-11-21T11:00:00Z", tc.date, tc.height)
			require.ErrorIs(t, err, types.ErrInvalidSnapshotCorrection)
			require.ErrorContains(t, err, tc.want)
		})
	}

	t.Run("the block's height", func(t *testing.T) {
		// The last date, so no neighbour is above it; correct's block is
		// lc.height+1.
		_, err := lc.correct(t, "2026-11-21T11:00:00Z", "2026-11-20", lc.height+1)
		require.ErrorIs(t, err, types.ErrInvalidSnapshotCorrection)
		require.ErrorContains(t, err, "is not from 0 to below this block's height")
	})

	t.Run("VOTING", func(t *testing.T) {
		lc := correctionChain(t)
		_, err := lc.correct(t, "2026-11-21T11:00:00Z", "2026-11-19", snapshotOf(t, lc.Fixture, "2026-11-19").Height-1)
		require.ErrorIs(t, err, types.ErrInvalidSnapshotCorrection)
		require.ErrorContains(t, err, "is VOTING")
	})

	t.Run("CLOSED", func(t *testing.T) {
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(2, keepertest.ModuleAddress("someone").String(), "network.node.lite", 3))
		_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(lc.owner, 0, 1))
		require.NoError(t, err)
		require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
		_, err = lc.correct(t, "2026-11-22T11:00:00Z", "2026-11-14", snapshotOf(t, lc.Fixture, "2026-11-14").Height-1)
		require.ErrorIs(t, err, types.ErrInvalidSnapshotCorrection)
		require.ErrorContains(t, err, "network 2026-11-14 is CLOSED")
	})

	t.Run("one type's date not stale", func(t *testing.T) {
		// Both types on Nov 19: network STALE, staking VOTING.
		lc := newLiveChain(t, "2026-11-14", 1)
		lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-20T10:00:00Z"), time.Hour, nil)
		ctx := lc.tx(t, "2026-11-20T10:00:00Z")
		lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-18"))
		require.Equal(t, types.StatusStale, lc.dist(t, "2026-11-19").Status)
		_, err := lc.correct(t, "2026-11-20T11:00:00Z", "2026-11-19", snapshotOf(t, lc.Fixture, "2026-11-19").Height-1)
		require.ErrorIs(t, err, types.ErrInvalidSnapshotCorrection)
		require.ErrorContains(t, err, "staking 2026-11-19 is VOTING")
	})
}

// CorrectSnapshot corrects a STALE date that was approved, a STALE date
// that was voting and a WAITING date, each to a height between its
// neighbours', and emits EventSnapshotCorrected each time. The stale
// approved date keeps its approval at the old height, and the state still
// round-trips and passes every invariant.
func TestCorrectSnapshot(t *testing.T) {
	lc := correctionChain(t)
	ctx := lc.tx(t, "2026-11-21T10:00:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-16"))
	lc.run(t, at(t, "2026-11-21T11:00:02Z"), at(t, "2026-11-22T01:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-11-16").Status)
	require.Equal(t, types.StatusWaiting, lc.dist(t, "2026-11-21").Status)
	approved := lc.round(t, "2026-11-17", 1)
	require.NotEmpty(t, approved.ApprovedRoot, "Nov 17 was approved before it went stale")

	for _, date := range []string{"2026-11-17", "2026-11-19", "2026-11-21"} {
		old := snapshotOf(t, lc.Fixture, date).Height
		ctx, err := lc.correct(t, "2026-11-22T02:00:00Z", date, old-1)
		require.NoError(t, err, date)
		require.Equal(t, old-1, snapshotOf(t, lc.Fixture, date).Height)
		ev := eventsOf(ctx, types.EventTypeSnapshotCorrected)
		require.Len(t, ev, 1)
		require.Equal(t, date, attr(t, ev[0], types.AttributeKeyDate))
		require.Equal(t, strconv.FormatInt(old-1, 10), attr(t, ev[0], types.AttributeKeySnapshotHeight))
		require.Equal(t, strconv.FormatInt(old, 10), attr(t, ev[0], types.AttributeKeyPreviousSnapshotHeight))
	}
	require.Equal(t, approved, lc.round(t, "2026-11-17", 1), "the stale approval is kept as it was")
	// A height equal to a neighbour's is allowed: heights only must not
	// decrease.
	_, err := lc.correct(t, "2026-11-22T02:00:00Z", "2026-11-19", snapshotOf(t, lc.Fixture, "2026-11-18").Height)
	require.NoError(t, err, "equal to the previous date's")
	_, err = lc.correct(t, "2026-11-22T02:00:00Z", "2026-11-20", snapshotOf(t, lc.Fixture, "2026-11-21").Height)
	require.NoError(t, err, "equal to the next date's")
	lc.roundTrip(t)

	// Reset, the dates reopen in round 2 and are approved at the corrected
	// heights. Nov 17's ended round 1 keeps its approval at the old
	// height, and genesis accepts it.
	ctx = lc.tx(t, "2026-11-22T03:00:00Z")
	for _, date := range dates(t, "2026-11-16", "2026-11-20") {
		require.NoError(t, lc.reset(ctx, date), date)
	}
	lc.run(t, at(t, "2026-11-22T04:00:02Z"), at(t, "2026-11-27T00:00:00Z"), time.Hour, nil)
	d := lc.dist(t, "2026-11-17")
	require.Equal(t, uint32(2), d.Round)
	require.Contains(t, []types.DistributionStatus{types.StatusApproved, types.StatusFinalized}, d.Status)
	require.Equal(t, snapshotOf(t, lc.Fixture, "2026-11-17").Height, d.Summary.SnapshotHeight, "approved at the corrected height")
	r1, err := lc.Keeper.CandidateRoots.Get(lc.Ctx, collections.Join4("network", day(t, "2026-11-17"), uint32(1), approved.ApprovedRoot))
	require.NoError(t, err)
	require.Equal(t, d.Summary.SnapshotHeight+1, r1.Summary.SnapshotHeight, "round 1 was approved at the old height")
	lc.roundTrip(t)
}

// Every type's distribution on the date must be WAITING or STALE, also when
// a type earlier in ID order has none on it: network starts Nov 20 and has
// no Nov 15, while staking's Nov 15 is VOTING.
func TestCorrectSnapshotChecksEveryType(t *testing.T) {
	ts := lifecycleTypes(t, "2026-11-14")
	ts[0].FirstDay = day(t, "2026-11-20")
	lc := newLiveChainWith(t, "2026-11-14", 1, ts)
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-16T01:00:00Z"), time.Hour, nil)
	_, err := lc.Keeper.Distributions.Get(lc.Ctx, collections.Join("network", day(t, "2026-11-15")))
	require.ErrorIs(t, err, collections.ErrNotFound)
	_, err = lc.correct(t, "2026-11-16T02:00:00Z", "2026-11-15", snapshotOf(t, lc.Fixture, "2026-11-15").Height-1)
	require.ErrorIs(t, err, types.ErrInvalidSnapshotCorrection)
	require.ErrorContains(t, err, "staking 2026-11-15 is VOTING")
}

// "A wrong snapshot height, fixed by an upgrade", at its own times and
// heights. Network and Staking start Nov 23; four voters with equal
// weights. Block 9,555,519 is at Nov 23 23:59:55 and 9,555,520 at Nov 24
// 00:00:00, so H(Nov 23) is 9,555,519; the bug is simulated by overwriting
// it with 9,555,520 in that block. Two voters vote at the recorded height,
// two at 9,555,519: theirs are counted by distro_vote_snapshot_mismatch,
// their root's stored summary states that height, and neither root can be
// approved.
// Leo challenges both Nov 23 dates at Nov 24 10:00; both are upheld at Nov
// 25 12:00, making Nov 23 and Nov 24 of both types stale. The upgrade at
// Nov 28 12:00 corrects H(Nov 23) before the block's BeginBlock; the
// resets at 13:00 reopen Nov 23 and Nov 24 in round 2, every voter votes
// at the corrected height, and the dates are approved, catching up 12 hours
// apart.
//
// One difference from the scenario's table: Nov 25 to Nov 27 were created
// behind a STALE date, so they are WAITING in round 0, not STALE, and
// cannot be reset (ErrNotStale); they open in round 1 in the block that
// reopens Nov 23 and Nov 24, as the module's other scenarios have it.
func TestScenarioWrongSnapshotHeightFixedByUpgrade(t *testing.T) {
	lc := newLiveChainWith(t, "2026-11-23", 4, lifecycleTypes(t, "2026-11-23"))
	lc.noVotes = true
	// In block execution, so distro_vote_snapshot_mismatch counts the
	// votes at the wrong height.
	inBlockExecution(lc.Fixture)
	sink := useMetricsSink(t)
	var entries []accesstypes.ActionScopes
	for _, a := range types.ValidActions {
		entries = append(entries, accesstypes.ActionScopes{Action: a})
	}
	require.NoError(t, lc.Keeper.Grants.GrantTo(lc.Ctx, lc.owner, entries))

	// Every voter votes on every VOTING date of both types once a round, at
	// the recorded height, or at height(v) where it returns one.
	voted := map[string]bool{}
	var height func(v int, d types.Distribution) int64
	castAll := func(ctx sdk.Context) {
		for _, typ := range []string{"network", "staking"} {
			var due []types.Distribution
			require.NoError(t, lc.Keeper.Distributions.Walk(ctx, collections.NewPrefixedPairRange[string, uint32](typ),
				func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
					if d.Status == types.StatusVoting {
						due = append(due, d)
					}
					return false, nil
				}))
			for _, d := range due {
				date := types.DateFromDay(d.Day)
				s, err := lc.Keeper.Snapshots.Get(ctx, d.Day)
				require.NoError(t, err)
				for i, v := range lc.voters {
					key := fmt.Sprintf("%s/%s/%d/%s", typ, date, d.Round, v.operator)
					if voted[key] {
						continue
					}
					hgt := s.Height
					if height != nil {
						if x := height(i, d); x != 0 {
							hgt = x
						}
					}
					totals := []types.RewardTypeAmount{votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)}
					if typ == "staking" {
						totals = []types.RewardTypeAmount{votetest.Total("staking.standard", 60), votetest.Total("staking.extended", 40)}
					}
					label := fmt.Sprintf("%s/%s/%d/at-%d", typ, date, d.Round, hgt)
					_, err := lc.ms.Vote(ctx, votetest.Seal(votetest.New(v.agent, typ, date, d.Round, 1, hgt, label, totals...), voteChain, 3))
					require.NoError(t, err, key)
					voted[key] = true
				}
			}
		}
	}
	approved := map[string]time.Time{}
	step := func(when time.Time) sdk.Context {
		ctx := lc.blockAt(t, when)
		for _, e := range eventsOf(ctx, types.EventTypeDistributionApproved) {
			approved[attr(t, e, types.AttributeKeyDistributionType)+"/"+attr(t, e, types.AttributeKeyDate)+"/"+attr(t, e, types.AttributeKeyRound)] = when
		}
		castAll(ctx)
		return ctx
	}

	// Nov 23, then the two blocks around midnight.
	lc.height = 9_549_999
	for now := at(t, "2026-11-23T00:00:02Z"); now.Before(at(t, "2026-11-23T23:59:00Z")); now = now.Add(time.Hour) {
		step(now)
	}
	lc.height = 9_555_518
	step(at(t, "2026-11-23T23:59:55Z"))
	require.Equal(t, int64(9_555_519), lc.height)
	// The two voters who work the height out vote at 9,555,519; the
	// others at the recorded one.
	height = func(v int, d types.Distribution) int64 {
		if v >= 2 && d.Day == day(t, "2026-11-23") && d.Round == 1 {
			return 9_555_519
		}
		return 0
	}
	lc.height++
	ctx := block(t, lc.Fixture, lc.height, at(t, "2026-11-24T00:00:00Z"))
	lc.Ctx = ctx
	require.Equal(t, int64(9_555_520), ctx.BlockHeight())
	require.Equal(t, int64(9_555_519), snapshotOf(t, lc.Fixture, "2026-11-23").Height, "the module itself records the right height")
	require.NoError(t, lc.Keeper.Snapshots.Set(ctx, day(t, "2026-11-23"), types.Snapshot{Day: day(t, "2026-11-23"), Height: 9_555_520}))
	requireCounter(t, sink, 0, keeper.MetricVoteSnapshotMismatch, net...)
	castAll(ctx)
	// The votes at 9,555,519 are stored, with only EventVote: the metric
	// counts them, two on each type's Nov 23, and the root they voted for
	// has a stored summary stating that height. The others' root states
	// the recorded 9,555,520.
	require.Empty(t, eventsOf(ctx, "snapshot_height_mismatch"))
	for _, typ := range []string{"network", "staking"} {
		requireCounter(t, sink, 2, keeper.MetricVoteSnapshotMismatch, keeper.LabelDistributionType, typ)
		heights := map[int64]int{}
		require.NoError(t, lc.Keeper.CandidateRoots.Walk(ctx,
			collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, []byte](typ, day(t, "2026-11-23"), 1),
			func(_ collections.Quad[string, uint32, uint32, []byte], r types.CandidateRoot) (bool, error) {
				heights[r.Summary.SnapshotHeight]++
				return false, nil
			}))
		require.Equal(t, map[int64]int{9_555_519: 1, 9_555_520: 1}, heights, typ)
	}

	// Leo's challenges and the rulings.
	var leo []uint64
	run := func(from, to string) {
		for now := at(t, from); now.Before(at(t, to)); now = now.Add(time.Hour) {
			step(now)
		}
	}
	run("2026-11-24T01:00:02Z", "2026-11-24T10:00:00Z")
	ctx = lc.tx(t, "2026-11-24T10:00:00Z")
	for _, typ := range []string{"network", "staking"} {
		res, err := lc.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: lc.challenger, DistributionType: typ, Date: "2026-11-23", Summary: "the recorded snapshot height is one block too late", Evidence: &types.EvidenceInput{Summary: "the recorded snapshot height is one block too late", Uri: "ipfs://" + cidV1}})
		require.NoError(t, err)
		leo = append(leo, res.ChallengeId)
	}
	run("2026-11-24T11:00:02Z", "2026-11-25T12:00:00Z")
	ctx = lc.tx(t, "2026-11-25T12:00:00Z")
	for _, id := range leo {
		lc.uphold(t, ctx, id)
	}
	for _, typ := range []string{"network", "staking"} {
		for _, date := range []string{"2026-11-23", "2026-11-24"} {
			require.Equal(t, types.StatusStale, distributionOf(t, lc.Fixture, typ, date).Status, typ+" "+date)
		}
	}
	run("2026-11-25T13:00:02Z", "2026-11-28T12:00:00Z")
	require.Empty(t, approved, "nothing approved: the right root is flagged, the other short, then stale")
	for _, typ := range []string{"network", "staking"} {
		for _, date := range dates(t, "2026-11-25", "2026-11-27") {
			d := distributionOf(t, lc.Fixture, typ, date)
			require.Equal(t, types.StatusWaiting, d.Status, typ+" "+date)
			require.Equal(t, uint32(0), d.Round, typ+" "+date)
		}
	}

	// Nov 28 12:00: the upgrade block. The migration runs before the
	// module's BeginBlock.
	lc.height++
	ctx = lc.Ctx.WithBlockHeight(lc.height).WithBlockTime(at(t, "2026-11-28T12:00:00Z")).WithEventManager(sdk.NewEventManager())
	require.NoError(t, lc.Keeper.CorrectSnapshot(ctx, types.Snapshot{Day: day(t, "2026-11-23"), Height: 9_555_519}))
	require.NoError(t, lc.Keeper.BeginBlock(ctx))
	lc.Ctx = ctx
	require.Len(t, eventsOf(ctx, types.EventTypeSnapshotCorrected), 1)
	require.Equal(t, int64(9_555_519), snapshotOf(t, lc.Fixture, "2026-11-23").Height)
	lc.roundTrip(t)

	// Nov 28 13:00: the resets.
	ctx = lc.tx(t, "2026-11-28T13:00:00Z")
	for _, typ := range []string{"network", "staking"} {
		for _, date := range []string{"2026-11-23", "2026-11-24"} {
			_, err := lc.ms.ResetDistribution(ctx, &types.MsgResetDistribution{Signer: lc.owner, DistributionType: typ, Date: date})
			require.NoError(t, err, typ+" "+date)
		}
		_, err := lc.ms.ResetDistribution(ctx, &types.MsgResetDistribution{Signer: lc.owner, DistributionType: typ, Date: "2026-11-25"})
		require.ErrorIs(t, err, types.ErrNotStale)
	}
	height = nil
	run("2026-11-28T13:00:02Z", "2026-11-29T01:00:00Z")
	for _, typ := range []string{"network", "staking"} {
		for _, date := range []string{"2026-11-23", "2026-11-24"} {
			d := distributionOf(t, lc.Fixture, typ, date)
			require.Equal(t, types.StatusVoting, d.Status)
			require.Equal(t, uint32(2), d.Round, "reopened in round 2")
		}
		for _, date := range dates(t, "2026-11-25", "2026-11-28") {
			d := distributionOf(t, lc.Fixture, typ, date)
			require.Equal(t, types.StatusVoting, d.Status, typ+" "+date)
			require.Equal(t, uint32(1), d.Round)
		}
	}
	require.Equal(t, at(t, "2026-11-29T00:00:02Z"), roundOf(t, lc.Fixture, "network", "2026-11-28", 1).OpenedTime,
		"Nov 28 is created at Nov 29 00:00 and opens at once")

	run("2026-11-29T01:00:02Z", "2026-12-05T01:00:00Z")
	for _, typ := range []string{"network", "staking"} {
		first := approved[typ+"/2026-11-23/2"]
		require.False(t, first.IsZero(), typ)
		t.Logf("%s Nov 23 approved in round 2 at %s", typ, first)
		r := roundOf(t, lc.Fixture, typ, "2026-11-23", 2)
		vr, err := lc.Keeper.CandidateRoots.Get(lc.Ctx, collections.Join4(typ, day(t, "2026-11-23"), uint32(2), r.ApprovedRoot))
		require.NoError(t, err)
		require.Equal(t, int64(9_555_519), vr.Summary.SnapshotHeight, "approved at the corrected height")
		want := map[string]time.Time{
			"2026-11-24/2": first.Add(12 * time.Hour),
			"2026-11-25/1": first.Add(24 * time.Hour),
			"2026-11-26/1": first.Add(36 * time.Hour),
			"2026-11-27/1": first.Add(48 * time.Hour),
		}
		for k, w := range want {
			require.Equal(t, w, approved[typ+"/"+k], typ+" "+k)
		}
	}
	lc.roundTrip(t)
}

// A chain keeps running after ReplaceEarlierModule: a live chain with
// network Nov 14 finalized and one of its three claims paid is replaced, in
// a transaction context, by its own export. A block runs on Nov 22 before
// the claim, so the export's snapshots reach Nov 21, as ReplaceEarlierModule
// requires (TestReplaceEarlierModuleBackfillRefusals). The export afterwards
// equals the one passed in; the chain then runs blocks across a midnight,
// pays the two remaining claims, closes the date, and round-trips with
// every invariant holding.
func TestChainRunsAfterReplaceEarlierModule(t *testing.T) {
	a := keepertest.ModuleAddress("a").String()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, a, "network.node.lite", 4))
	lc.blockAtString(t, "2026-11-22T09:00:00Z")
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(a, 0))
	require.NoError(t, err)
	gs, err := lc.Keeper.ExportGenesis(lc.Ctx)
	require.NoError(t, err)

	ctx := lc.tx(t, "2026-11-22T11:00:00Z")
	require.NoError(t, lc.Keeper.ReplaceEarlierModule(ctx, gs))
	again, err := lc.Keeper.ExportGenesis(ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
	require.NoError(t, lc.Keeper.CheckInvariants(ctx))

	lc.run(t, at(t, "2026-11-22T12:00:02Z"), at(t, "2026-11-23T03:00:00Z"), time.Hour, nil)
	require.Equal(t, day(t, "2026-11-22"), snapshotOf(t, lc.Fixture, "2026-11-22").Day, "the midnight's snapshot is recorded")
	_, err = lc.claim(t, "2026-11-23T04:00:00Z", tr.claim(a, 1, 2))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)
	lc.roundTrip(t)
}
