package keeper_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func day(t testing.TB, date string) uint32 {
	t.Helper()
	d, err := types.DayFromDate(date)
	require.NoError(t, err)
	return d
}

func at(t testing.TB, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, s)
	require.NoError(t, err)
	return v
}

// tscType is a distribution type from 2026-11-01. Its limits come from the
// fixture's rules: lifecycle gives network and staking TSC's. network has
// the reward types network.node.trust and network.node.lite, staking has
// staking.standard and staking.extended, and any other type none.
func tscType(t testing.TB, id string) keepertest.Type {
	dt := keepertest.Type{DistributionType: types.DistributionType{Id: id, StartDay: day(t, "2026-11-01")}}
	var rts []string
	switch id {
	case "network":
		rts = []string{"network.node.trust", "network.node.lite"}
	case "staking":
		rts = []string{"staking.standard", "staking.extended"}
	}
	for _, rt := range rts {
		dt.RewardTypes = append(dt.RewardTypes, types.AlgorithmRewardType{Id: rt})
	}
	return dt
}

// tscRule is TSC's limit rule from 2025-03-29 (day 20,176) with one share:
// 10,500,000 tokens of 18 decimals over each 1,461-day cycle, halving.
func tscRule(share string) limits.Rule {
	return limits.Rule{
		FromDay: 20176,
		Base: limits.Schedule{OriginDay: 20176, CycleAmount: math.NewIntWithDecimal(10_500_000, 18),
			CycleDays: 1461, DecayNumerator: 1, DecayDenominator: 2},
		Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr(share)},
	}
}

// configuredWith imports into f a genesis with params configured and
// base_decimals 18, and runs its first block on 2026-11-14, so the last
// date that has ended is 2026-11-13. f's code defines no type unless the
// caller set some. The limit rules give network TSC's 0.8 share and staking
// its 0.2; any other type gets the fixture's default rule.
func configuredWith(t *testing.T, f *keepertest.Fixture) *keepertest.Fixture {
	if f.Rules != nil {
		f.Rules.BaseDecimals = 18
		f.Rules.Types["network"] = []limits.Rule{tscRule("0.8")}
		f.Rules.Types["staking"] = []limits.Rule{tscRule("0.2")}
	}
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	f.Ctx = block(t, f, 100, at(t, "2026-11-14T10:00:00Z"))
	return f
}

// 2025-03-29 is day 20,176, both ways.
func TestDayConversion(t *testing.T) {
	require.Equal(t, uint32(20176), day(t, "2025-03-29"))
	require.Equal(t, "2025-03-29", types.DateFromDay(20176))
}

// tscRules gives the fixture's rules TSC's figures: base_decimals 18, the
// network type 0.80 of the base schedule and staking 0.20.
func tscRules(f *keepertest.Fixture) {
	f.Rules.BaseDecimals = 18
	f.Rules.Precision = limits.FixedPrecision(8)
	f.Rules.Emission = tscRule("1").Base
	f.Rules.Types["network"] = []limits.Rule{tscRule("0.8")}
	f.Rules.Types["staking"] = []limits.Rule{tscRule("0.2")}
}

// lifecycle returns a fixture configured as TSC is: base_decimals 18,
// precision 8 in the rules, and the network (0.80) and
// staking (0.20) types from 2026-11-14, listed by algorithm 1 from that day, the day most tests run their first
// block on. No block has run; genesis runs at time zero. A first block on a
// later day records the dates from the start day as after a halt.
func lifecycle(t *testing.T) *keepertest.Fixture {
	return lifecycleFrom(t, "2026-11-14")
}

// lifecycleTypes is lifecycle's network and staking types, starting on
// start.
func lifecycleTypes(t testing.TB, start string) []keepertest.Type {
	network, staking := tscType(t, "network"), tscType(t, "staking")
	network.StartDay, staking.StartDay = day(t, start), day(t, start)
	return []keepertest.Type{network, staking}
}

// lifecycleDefs is lifecycleTypes with the fixture's default algorithms,
// checked.
func lifecycleDefs(t testing.TB, start string) types.TypeDefinitions {
	return typeDefs(t, lifecycleTypes(t, start)...)
}

// typeDefs is ts with the fixture's default algorithms, checked, as the
// keeper builds them.
func typeDefs(t testing.TB, ts ...keepertest.Type) types.TypeDefinitions {
	defs, err := types.NewTypeDefinitions(keepertest.DefaultAlgorithms(ts), false)
	require.NoError(t, err)
	return defs
}

// typedFixture is a fresh fixture with TSC's rules and lifecycle's types
// from start, as a node of the same chain is built before it imports a
// genesis.
func typedFixture(t testing.TB, start string) *keepertest.Fixture {
	f := keepertest.NewFixture(t)
	tscRules(f)
	f.SetTypes(lifecycleTypes(t, start)...)
	return f
}

// lifecycleFrom is lifecycle with the types starting on start.
func lifecycleFrom(t testing.TB, start string) *keepertest.Fixture {
	return lifecycleFromTypes(t, lifecycleTypes(t, start))
}

// lifecycleFromTypes is lifecycle with the given types.
func lifecycleFromTypes(t testing.TB, ts []keepertest.Type) *keepertest.Fixture {
	f := keepertest.NewFixture(t)
	tscRules(f)
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	withTypes(f, gs, ts...)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	return f
}

// block runs BeginBlock for one block and returns the block's context, whose
// event manager holds the block's events.
func block(t testing.TB, f *keepertest.Fixture, height int64, when time.Time) sdk.Context {
	t.Helper()
	ctx := f.Ctx.WithBlockHeight(height).WithBlockTime(when).WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	return ctx
}

func eventsOf(ctx sdk.Context, typ string) []sdk.Event {
	var out []sdk.Event
	for _, e := range ctx.EventManager().Events() {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func attr(t *testing.T, e sdk.Event, key string) string {
	t.Helper()
	v, ok := e.GetAttribute(key)
	require.True(t, ok, "event %s has no %s", e.Type, key)
	return v.Value
}

func snapshotOf(t testing.TB, f *keepertest.Fixture, date string) types.Snapshot {
	t.Helper()
	s, err := f.Keeper.Snapshots.Get(f.Ctx, day(t, date))
	require.NoError(t, err)
	return s
}

func distributionOf(t testing.TB, f *keepertest.Fixture, typ, date string) types.Distribution {
	t.Helper()
	d, err := f.Keeper.Distributions.Get(f.Ctx, collections.Join(typ, day(t, date)))
	require.NoError(t, err)
	return d
}

func countDistributions(t *testing.T, f *keepertest.Fixture) int {
	t.Helper()
	n := 0
	require.NoError(t, f.Keeper.Distributions.Walk(f.Ctx, nil, func(collections.Pair[string, uint32], types.Distribution) (bool, error) {
		n++
		return false, nil
	}))
	return n
}

// roundOf returns a distribution's round record.
func roundOf(t testing.TB, f *keepertest.Fixture, typ, date string, round uint32) types.DistributionRound {
	t.Helper()
	r, err := f.Keeper.DistributionRounds.Get(f.Ctx, collections.Join3(typ, day(t, date), round))
	require.NoError(t, err)
	return r
}

// setApprovedDate writes a date approved (or later) in round 1 at approved,
// with its round record, as a tally or a later stage would.
func setApprovedDate(t *testing.T, f *keepertest.Fixture, typ, date string, status types.DistributionStatus, approved time.Time) {
	t.Helper()
	d := day(t, date)
	setDistribution(t, f, types.Distribution{DistributionType: typ, Day: d, Status: status, Round: 1,
		AmountClaimed: math.ZeroInt()})
	require.NoError(t, f.Keeper.DistributionRounds.Set(f.Ctx, collections.Join3(typ, d, uint32(1)), types.DistributionRound{
		DistributionType: typ, Day: d, Round: 1, OpenedHeight: 1, OpenedTime: types.StartOfDay(d + 1),
		ApprovedRoot: make([]byte, 32), ApprovedHeight: 2, ApprovedTime: approved,
	}))
}

// setDistribution writes a distribution as a later stage would.
func setDistribution(t *testing.T, f *keepertest.Fixture, d types.Distribution) {
	t.Helper()
	require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, collections.Join(d.DistributionType, d.Day), d))
}

// A first block on the types' start day records nothing: no date of any
// type has ended.
func TestFirstBlockOnStartDayRecordsNothing(t *testing.T) {
	f := lifecycle(t)
	ctx := block(t, f, 9_390_000, at(t, "2026-11-14T10:00:00Z"))
	require.Empty(t, ctx.EventManager().Events())
	n := 0
	require.NoError(t, f.Keeper.Snapshots.Walk(f.Ctx, nil, func(uint32, types.Snapshot) (bool, error) { n++; return false, nil }))
	require.Zero(t, n)
	require.Zero(t, countDistributions(t, f))
}

// A first block days after the start day (genesis earlier, the chain started
// late) is a halt across those midnights: every date from the earliest start
// day is recorded at the previous height, and each type's backlog is created
// and opened in date order, none tallied in the block.
func TestFirstBlockAfterStartDayRecordsBacklogInOrder(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-11")
	ctx := block(t, f, 50, at(t, "2026-11-14T10:00:00Z"))
	for _, date := range []string{"2026-11-11", "2026-11-12", "2026-11-13"} {
		require.Equal(t, types.Snapshot{Day: day(t, date), Height: 49}, snapshotOf(t, f, date))
	}
	opened := eventsOf(ctx, types.EventTypeDistributionOpened)
	require.Len(t, opened, 6)
	var got []string
	for _, e := range opened {
		got = append(got, attr(t, e, types.AttributeKeyDistributionType)+" "+attr(t, e, types.AttributeKeyDay))
	}
	require.Equal(t, []string{"network 2026-11-11", "network 2026-11-12", "network 2026-11-13",
		"staking 2026-11-11", "staking 2026-11-12", "staking 2026-11-13"}, got)
	require.Empty(t, eventsOf(ctx, types.EventTypeTallyRun))
}

// A normal midnight records the previous block's height as the date's
// snapshot and creates each type's distribution WAITING at round 0, with no
// limits stored or asked for (D-148); the walk then opens it in the same
// block at round 1, with
// next_tally_time from the three terms, and writes its round record (D-117,
// D-118).
func TestNewDateCreatedWaitingOpensSameBlock(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 9_399_999, at(t, "2026-11-14T23:59:52Z"))
	block(t, f, 9_400_000, at(t, "2026-11-14T23:59:57Z"))
	ctx := block(t, f, 9_400_001, at(t, "2026-11-15T00:00:02Z"))

	snap := snapshotOf(t, f, "2026-11-14")
	require.Equal(t, types.Snapshot{Day: day(t, "2026-11-14"), Height: 9_400_000}, snap)
	recorded := eventsOf(ctx, types.EventTypeSnapshotRecorded)
	require.Len(t, recorded, 1)
	require.Equal(t, "2026-11-14", attr(t, recorded[0], types.AttributeKeyDay))
	require.Equal(t, "9400000", attr(t, recorded[0], types.AttributeKeySnapshotHeight))

	// Created WAITING at round 0...
	created := eventsOf(ctx, types.EventTypeDistributionCreated)
	require.Len(t, created, 2)
	require.Equal(t, "network", attr(t, created[0], types.AttributeKeyDistributionType))
	require.Equal(t, "2026-11-14", attr(t, created[0], types.AttributeKeyDay))
	require.Equal(t, "0", attr(t, created[0], types.AttributeKeyRound))
	require.Equal(t, types.StatusWaiting.String(), attr(t, created[0], types.AttributeKeyStatus))
	_, hasAllocation := created[0].GetAttribute(types.AttributeKeyAllocation)
	require.False(t, hasAllocation, "creation records no limit")
	// ...and opened in the same block at round 1, after creation.
	opened := eventsOf(ctx, types.EventTypeDistributionOpened)
	require.Len(t, opened, 2)
	require.Equal(t, "network", attr(t, opened[0], types.AttributeKeyDistributionType))
	require.Equal(t, "1", attr(t, opened[0], types.AttributeKeyRound))
	require.Equal(t, "2026-11-18T00:00:00Z", attr(t, opened[0], types.AttributeKeyNextTallyTime))
	var order []string
	for _, e := range ctx.EventManager().Events() {
		order = append(order, e.Type)
	}
	require.Equal(t, []string{types.EventTypeSnapshotRecorded, types.EventTypeDistributionCreated, types.EventTypeDistributionCreated,
		types.EventTypeDistributionOpened, types.EventTypeDistributionOpened}, order)

	for _, typ := range []string{"network", "staking"} {
		d := distributionOf(t, f, typ, "2026-11-14")
		require.Equal(t, types.StatusVoting, d.Status)
		require.Equal(t, uint32(1), d.Round)
		require.Equal(t, types.DistributionRound{DistributionType: typ, Day: d.Day, Round: 1,
			OpenedHeight: 9_400_001, OpenedTime: at(t, "2026-11-15T00:00:02Z")}, roundOf(t, f, typ, "2026-11-14", 1))
		// MAX(Nov 18 00:00:00, Nov 15 00:00:02 + 72 h − 10 min).
		require.Equal(t, at(t, "2026-11-18T00:00:00Z"), d.NextTallyTime)
		require.False(t, types.IsFinalized(d))
	}
}

// A block timed exactly 00:00:00 belongs to the new day, and the day before
// is recorded in it. One a nanosecond earlier belongs to the old.
func TestBlockAtExactMidnightBelongsToNewDay(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 100, at(t, "2026-11-14T23:59:55Z"))
	ctx := block(t, f, 101, at(t, "2026-11-14T23:59:59.999999999Z"))
	require.Empty(t, eventsOf(ctx, types.EventTypeSnapshotRecorded))

	ctx = block(t, f, 102, at(t, "2026-11-15T00:00:00Z"))
	require.Len(t, eventsOf(ctx, types.EventTypeSnapshotRecorded), 1)
	snap := snapshotOf(t, f, "2026-11-14")
	require.Equal(t, int64(101), snap.Height)
	require.Equal(t, at(t, "2026-11-15T00:00:00Z"), roundOf(t, f, "network", "2026-11-14", 1).OpenedTime)
}

// The chain halts across midnight (the halt-across-midnight scenario, here
// across two): the first block after the restart records both dates with the
// last height before the halt, creates both dates' distributions for each
// type, and opens all of them, each with a full voting period from the
// restart less the margin (D-5, D-12).
func TestHaltAcrossMidnightBothDatesOpenWithFullPeriod(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-05")
	block(t, f, 9_243_159, at(t, "2026-11-05T22:09:55Z"))
	block(t, f, 9_243_160, at(t, "2026-11-05T22:10:00Z"))
	ctx := block(t, f, 9_243_161, at(t, "2026-11-07T09:30:00Z"))

	for _, date := range []string{"2026-11-05", "2026-11-06"} {
		snap := snapshotOf(t, f, date)
		require.Equal(t, int64(9_243_160), snap.Height, date)
	}
	require.Len(t, eventsOf(ctx, types.EventTypeSnapshotRecorded), 2)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionCreated), 4)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionOpened), 4)
	require.Equal(t, 4, countDistributions(t, f))

	restart := at(t, "2026-11-07T09:30:00Z")
	full := restart.Add(72*time.Hour - 10*time.Minute) // Nov 10 09:20
	for _, typ := range []string{"network", "staking"} {
		for _, date := range []string{"2026-11-05", "2026-11-06"} {
			d := distributionOf(t, f, typ, date)
			require.Equal(t, types.StatusVoting, d.Status, "%s %s", typ, date)
			require.Equal(t, uint32(1), d.Round, "%s %s", typ, date)
			require.Equal(t, restart, roundOf(t, f, typ, date, 1).OpenedTime)
			require.Equal(t, full, d.NextTallyTime, "%s %s", typ, date)
		}
	}
	// Nov 7 is a normal day: its snapshot is the last block before Nov 8.
	block(t, f, 9_243_200, at(t, "2026-11-07T23:59:58Z"))
	block(t, f, 9_243_201, at(t, "2026-11-08T00:00:03Z"))
	require.Equal(t, int64(9_243_200), snapshotOf(t, f, "2026-11-07").Height)
}

// With a 24-hour voting period: opened Nov 2 00:01 → Nov 3 00:00; opened
// 00:15 → Nov 3 00:05; opened Nov 5 09:25 after a halt → Nov 6 09:15. The
// previous date's approval + approval.min_interval raises it.
func TestNextTallyTimeTerms(t *testing.T) {
	p := validParams()
	p.Approval.VotingPeriod = 24 * time.Hour
	tolerance := types.DefaultConfig().Approval.VotingPeriodTolerance
	nov1 := day(t, "2026-11-01")
	require.Equal(t, at(t, "2026-11-03T00:00:00Z"), types.NextTallyTimeAtOpening(nov1, at(t, "2026-11-02T00:01:00Z"), p.Approval, tolerance, nil))
	require.Equal(t, at(t, "2026-11-03T00:05:00Z"), types.NextTallyTimeAtOpening(nov1, at(t, "2026-11-02T00:15:00Z"), p.Approval, tolerance, nil))
	require.Equal(t, at(t, "2026-11-06T09:15:00Z"), types.NextTallyTimeAtOpening(nov1, at(t, "2026-11-05T09:25:00Z"), p.Approval, tolerance, nil))

	approved := at(t, "2026-11-02T18:00:00Z")
	require.Equal(t, at(t, "2026-11-03T06:00:00Z"), types.NextTallyTimeAtOpening(nov1, at(t, "2026-11-02T00:01:00Z"), p.Approval, tolerance, &approved))
	early := at(t, "2026-11-01T06:00:00Z")
	require.Equal(t, at(t, "2026-11-03T00:00:00Z"), types.NextTallyTimeAtOpening(nov1, at(t, "2026-11-02T00:01:00Z"), p.Approval, tolerance, &early))
}

// The catch-up term applies when opening finds the previous date already
// approved, on hand-built state.
func TestOpeningAfterApprovedPreviousDate(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T12:00:00Z"))
	approved := at(t, "2026-11-14T20:00:00Z")
	setApprovedDate(t, f, "network", "2026-11-13", types.StatusApproved, approved)
	p := validParams()
	p.Approval.VotingPeriod = 1 * time.Hour
	p.Approval.MinInterval = 168 * time.Hour
	_, err := newMsgServer(f).UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)

	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, approved.Add(168*time.Hour), distributionOf(t, f, "network", "2026-11-14").NextTallyTime)
	// staking's previous date does not exist.
	require.Equal(t, at(t, "2026-11-15T01:00:00Z"), distributionOf(t, f, "staking", "2026-11-14").NextTallyTime)
}

// catchupParams sets a one-hour voting period and a 168-hour catch-up
// interval, so the catch-up term, when it counts, is far the latest.
func catchupParams(t *testing.T, f *keepertest.Fixture) {
	p := validParams()
	p.Approval.VotingPeriod = 1 * time.Hour
	p.Approval.MinInterval = 168 * time.Hour
	_, err := newMsgServer(f).UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)
}

// When the previous date is before the walk's start, so finalized, opening
// reads it from the store, and its approval counts for the catch-up term.
func TestOpeningAfterFinalizedPreviousDate(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T12:00:00Z"))
	approved := at(t, "2026-11-14T20:00:00Z")
	setApprovedDate(t, f, "network", "2026-11-13", types.StatusFinalized, approved)
	s, err := f.Keeper.DistributionTypeStates.Get(f.Ctx, "network")
	require.NoError(t, err)
	s.LastFinalizedDay = day(t, "2026-11-13")
	require.NoError(t, f.Keeper.DistributionTypeStates.Set(f.Ctx, "network", s))
	catchupParams(t, f)

	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, approved.Add(168*time.Hour), distributionOf(t, f, "network", "2026-11-14").NextTallyTime)
	require.Equal(t, at(t, "2026-11-15T01:00:00Z"), distributionOf(t, f, "staking", "2026-11-14").NextTallyTime)
}

// The catch-up term counts only for the day before. An approved date two
// days back does not raise next_tally_time; the date between, still
// VOTING, gives no term.
func TestOpeningAfterApprovedDateNotTheDayBefore(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-12")
	block(t, f, 10, at(t, "2026-11-14T12:00:00Z"))
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", "2026-11-13").Status)
	setApprovedDate(t, f, "network", "2026-11-12", types.StatusApproved, at(t, "2026-11-14T20:00:00Z"))
	catchupParams(t, f)

	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, at(t, "2026-11-15T01:00:00Z"), distributionOf(t, f, "network", "2026-11-14").NextTallyTime)
}

// BeginBlock run twice in one block records and opens once.
func TestBeginBlockTwiceInOneBlock(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T23:00:00Z"))
	ctx := f.Ctx.WithBlockHeight(11).WithBlockTime(at(t, "2026-11-15T00:00:04Z")).WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	require.Len(t, eventsOf(ctx, types.EventTypeSnapshotRecorded), 1)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionCreated), 2)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionOpened), 2)
	require.Equal(t, int64(10), snapshotOf(t, f, "2026-11-14").Height)
	require.Equal(t, uint32(1), distributionOf(t, f, "network", "2026-11-14").Round)
}

// In an upgrade block the migrations run before BeginBlock, and nothing is
// called first (D-8). The upgrade block crosses midnight: the snapshot is
// still the previous block's height; the distributions are created and
// opened under the migrated settings.
func TestUpgradeBlockMigrationsBeforeBeginBlock(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T23:00:00Z"))
	ctx := f.Ctx.WithBlockHeight(11).WithBlockTime(at(t, "2026-11-15T00:00:04Z")).WithEventManager(sdk.NewEventManager())

	// The migrations: nothing is called first.
	migrated := validParams()
	migrated.Approval.VotingPeriod = 24 * time.Hour
	require.NoError(t, f.Keeper.Params.Set(ctx, migrated))
	// Then the module's BeginBlock.
	require.NoError(t, f.Keeper.BeginBlock(ctx))

	snap := snapshotOf(t, f, "2026-11-14")
	require.Equal(t, int64(10), snap.Height)
	for _, typ := range []string{"network", "staking"} {
		d := distributionOf(t, f, typ, "2026-11-14")
		require.Equal(t, types.StatusVoting, d.Status, typ)
		require.Equal(t, at(t, "2026-11-16T00:00:00Z"), d.NextTallyTime, typ)
	}
}

// storeOps runs fn with the store traced and returns its writes and
// deletes; reads and iteration are allowed.
func storeOps(t *testing.T, f *keepertest.Fixture, fn func()) [][]byte {
	t.Helper()
	var trace bytes.Buffer
	f.Store.SetTracer(&trace)
	fn()
	f.Store.SetTracer(nil)
	type op struct {
		Operation string `json:"operation"`
		Key       []byte `json:"key"`
	}
	var writes [][]byte
	dec := json.NewDecoder(&trace)
	for dec.More() {
		var o op
		require.NoError(t, dec.Decode(&o))
		switch o.Operation {
		case "read", "iterRange", "iterKey", "iterValue":
		case "write", "delete":
			writes = append(writes, o.Key)
		default:
			t.Fatalf("unexpected store operation %q", o.Operation)
		}
	}
	return writes
}

// A block with nothing to record, open or tally, with dates already voting,
// emits nothing and writes nothing: no record of the block is kept.
func TestIdleBlockWritesNothing(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, 2, countDistributions(t, f))

	var ctx sdk.Context
	writes := storeOps(t, f, func() { ctx = block(t, f, 12, at(t, "2026-11-15T00:00:06Z")) })
	require.Empty(t, ctx.EventManager().Events())
	require.Empty(t, writes)
	// Nor on the start day itself, before any date has ended.
	g := lifecycleFrom(t, "2026-11-14")
	block(t, g, 10, at(t, "2026-11-14T10:00:00Z"))
	require.Empty(t, storeOps(t, g, func() { block(t, g, 11, at(t, "2026-11-14T10:00:05Z")) }))
}

// A type past its last date gets no new distribution and keeps its existing
// ones; no distribution is created for a day before a type's start day.
func TestLastDateAndStartDay(t *testing.T) {
	f := keepertest.NewFixture(t)
	tscRules(f)
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	// Network starts on the first block's day, so its first distribution
	// is its start day and the restart below passes the start-up checks.
	network := tscType(t, "network")
	network.StartDay = day(t, "2026-11-14")
	late := tscType(t, "staking")
	late.StartDay = day(t, "2026-11-15")
	withTypes(f, gs, network, late)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))

	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, 1, countDistributions(t, f), "staking starts on Nov 15")
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	require.Equal(t, 3, countDistributions(t, f))

	// A software upgrade gives network the last date Nov 15.
	ended := network
	ended.EndDay = day(t, "2026-11-15")
	f.SetTypes(ended, late)
	block(t, f, 13, at(t, "2026-11-17T00:00:01Z"))
	require.Equal(t, 4, countDistributions(t, f), "only staking gets Nov 16")
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", "2026-11-15").Status)
	block(t, f, 14, at(t, "2026-11-18T00:00:01Z"))
	require.Equal(t, 5, countDistributions(t, f), "only staking gets Nov 17")
}

// A date created while an earlier date of its type is stale stays WAITING:
// the walk stops at the stale date. Other types are not held back. Once the
// stale date is reset to WAITING (stage 5 adds the message; here by hand),
// the next block opens it at the next round, and the dates behind it.
func TestDateCreatedBehindStaleStaysWaiting(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))

	// An upheld challenge makes network's Nov 14 stale.
	stale := distributionOf(t, f, "network", "2026-11-14")
	stale.Status = types.StatusStale
	setDistribution(t, f, stale)

	ctx := block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	behind := distributionOf(t, f, "network", "2026-11-15")
	require.Equal(t, types.StatusWaiting, behind.Status)
	require.Equal(t, uint32(0), behind.Round)
	require.True(t, behind.NextTallyTime.IsZero())
	has, err := f.Keeper.DistributionRounds.Has(f.Ctx, collections.Join3("network", day(t, "2026-11-15"), uint32(1)))
	require.NoError(t, err)
	require.False(t, has, "no round record before opening")
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "staking", "2026-11-15").Status)
	opened := eventsOf(ctx, types.EventTypeDistributionOpened)
	require.Len(t, opened, 1)
	require.Equal(t, "staking", attr(t, opened[0], types.AttributeKeyDistributionType))

	// Still waiting in later blocks and after another midnight.
	block(t, f, 13, at(t, "2026-11-16T06:00:00Z"))
	block(t, f, 14, at(t, "2026-11-17T00:00:01Z"))
	require.Equal(t, types.StatusWaiting, distributionOf(t, f, "network", "2026-11-15").Status)
	require.Equal(t, types.StatusWaiting, distributionOf(t, f, "network", "2026-11-16").Status)

	// Reset by hand: WAITING, round unchanged.
	reset := distributionOf(t, f, "network", "2026-11-14")
	reset.Status = types.StatusWaiting
	setDistribution(t, f, reset)
	reopen := at(t, "2026-11-17T08:00:00Z")
	block(t, f, 15, reopen)
	d := distributionOf(t, f, "network", "2026-11-14")
	require.Equal(t, types.StatusVoting, d.Status)
	require.Equal(t, uint32(2), d.Round, "reopening adds one to the round")
	require.Equal(t, reopen.Add(72*time.Hour-10*time.Minute), d.NextTallyTime, "a full voting period from reopening")
	require.Equal(t, reopen, roundOf(t, f, "network", "2026-11-14", 2).OpenedTime, "round 2 has its own record")
	for _, date := range []string{"2026-11-15", "2026-11-16"} {
		d := distributionOf(t, f, "network", date)
		require.Equal(t, types.StatusVoting, d.Status, date)
		require.Equal(t, uint32(1), d.Round, date)
	}
}

// The walk starts the day after last_finalized_day: an earlier WAITING date
// is not reached.
func TestWalkStartsAfterLastFinalizedDay(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	setDistribution(t, f, types.Distribution{DistributionType: "network", Day: day(t, "2026-11-13"), Status: types.StatusWaiting,
		AmountClaimed: math.ZeroInt()})
	s, err := f.Keeper.DistributionTypeStates.Get(f.Ctx, "network")
	require.NoError(t, err)
	s.LastFinalizedDay = day(t, "2026-11-13")
	require.NoError(t, f.Keeper.DistributionTypeStates.Set(f.Ctx, "network", s))

	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, types.StatusWaiting, distributionOf(t, f, "network", "2026-11-13").Status, "before the walk's start")
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", "2026-11-14").Status)
}

// A paused date cannot be tallied or finalized, but the walk continues past
// it, so it opens; queries report it paused. A type past its last date
// still opens the dates it has: the walk covers every type.
func TestPausedAndDisabledDatesStillOpen(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-14")
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	s, err := f.Keeper.DistributionTypeStates.Get(f.Ctx, "network")
	require.NoError(t, err)
	s.Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-14"), UpdatedHeight: 10, UpdatedTime: at(t, "2026-11-14T10:00:00Z"),
		UpdatedBy: f.Authority, Reason: "test"}
	require.NoError(t, f.Keeper.DistributionTypeStates.Set(f.Ctx, "network", s))

	ctx := f.Ctx.WithBlockHeight(11).WithBlockTime(at(t, "2026-11-15T00:00:01Z")).WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", "2026-11-14").Status)

	q := queryServer(f)
	resp, err := q.Distribution(f.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Day: "2026-11-14"})
	require.NoError(t, err)
	require.True(t, resp.Paused)
	resp, err = q.Distribution(f.Ctx, &types.QueryDistributionRequest{DistributionType: "staking", Day: "2026-11-14"})
	require.NoError(t, err)
	require.False(t, resp.Paused)
	unfinalized, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network"})
	require.NoError(t, err)
	require.Len(t, unfinalized.Types, 1)
	require.NotNil(t, unfinalized.Types[0].Pause)
	require.Len(t, unfinalized.Types[0].Distributions, 1)
	require.Equal(t, types.StatusVoting, unfinalized.Types[0].Distributions[0].Status)
	require.True(t, unfinalized.Types[0].Distributions[0].Paused)

	// A type at its last date: a WAITING date it already has still opens.
	ts := lifecycleTypes(t, "2026-11-14")
	ts[1].EndDay = day(t, "2026-11-15")
	f.SetTypes(ts...)
	setDistribution(t, f, types.Distribution{DistributionType: "staking", Day: day(t, "2026-11-15"), Status: types.StatusWaiting,
		AmountClaimed: math.ZeroInt()})
	block(t, f, 12, at(t, "2026-11-15T06:00:00Z"))
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "staking", "2026-11-15").Status)
}

// The limits use the precision the rules set for the date (D-170), and
// are read from the rules each time they are asked for (D-148): a later
// software version that changes the rules changes the limits of every date,
// created or not. The Limits query reads them as a check would.
func TestLimitsPrecisionAndReadNow(t *testing.T) {
	f := lifecycle(t)
	split := tscRule("0.2")
	split.RewardTypeLimits = []types.RewardTypeLimit{
		{ID: "standard", Share: math.LegacyMustNewDecFromStr("0.5"), RewardTypes: []string{"staking.standard"}},
		{ID: "extended", Share: math.LegacyMustNewDecFromStr("0.5"), RewardTypes: []string{"staking.extended"}},
	}
	f.Rules.Types["staking"] = []limits.Rule{split}
	f.Rules.Precision = []limits.PrecisionStep{{FromDay: 0, Decimals: 8}, {FromDay: day(t, "2026-11-15"), Decimals: 2}}
	// Algorithm 2 from 2026-11-15, listing the same types.
	ts := lifecycleTypes(t, "2026-11-14")
	f.SetAlgorithms(keepertest.Algorithm(1, day(t, "2026-11-14"), ts...), keepertest.Algorithm(2, day(t, "2026-11-15"), ts...))
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))

	q := queryServer(f)
	limitsOf := func(typ, date string) *types.QueryLimitsResponse {
		t.Helper()
		r, err := q.Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: typ, Day: date})
		require.NoError(t, err)
		return r
	}
	require.Equal(t, "5749486652970000000000", limitsOf("network", "2026-11-14").Allocation.String(), "p = 8")
	require.Equal(t, uint32(1), limitsOf("network", "2026-11-14").Algorithm)
	require.Equal(t, "5749480000000000000000", limitsOf("network", "2026-11-15").Allocation.String(), "p = 2")
	require.Equal(t, uint32(2), limitsOf("network", "2026-11-15").Algorithm)
	staking := limitsOf("staking", "2026-11-14")
	require.Equal(t, "1437371663240000000000", staking.Allocation.String())
	require.Equal(t, []types.RewardTypeLimitAmount{
		{Id: "standard", Share: math.LegacyMustNewDecFromStr("0.5"), Amount: math.NewIntWithDecimal(71868583162, 10), RewardTypes: []string{"staking.standard"}},
		{Id: "extended", Share: math.LegacyMustNewDecFromStr("0.5"), Amount: math.NewIntWithDecimal(71868583162, 10), RewardTypes: []string{"staking.extended"}},
	}, staking.RewardTypeLimits)
	require.Equal(t, "5749480000000000000000", limitsOf("network", "2026-11-20").Allocation.String())

	// A later software version halves network's share from Nov 14: every
	// date from then reads the new figure, the ones already created too.
	half := tscRule("0.5")
	half.FromDay = day(t, "2026-11-14")
	f.Rules.Types["network"] = []limits.Rule{tscRule("0.8"), half}
	require.Equal(t, "3593429158110000000000", limitsOf("network", "2026-11-14").Allocation.String(), "half of 7,186.85831622 at p = 8")
	require.Equal(t, "3593420000000000000000", limitsOf("network", "2026-11-20").Allocation.String(), "half at p = 2")

	// A day after a type's last date, or before its first, gets nothing.
	ended := tscType(t, "network")
	ended.EndDay = day(t, "2026-11-19")
	f.Algorithms = nil // the algorithms worked out from the types' dates
	f.SetTypes(ended, tscType(t, "staking"))
	q = queryServer(f)
	_, err := q.Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-20"})
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-10-31"})
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-19"})
	require.NoError(t, err)
	_, err = q.Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "other", Day: "2026-11-19"})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)
}

// The finalized check holds with either the status or finalized_height
// alone.
func TestIsFinalized(t *testing.T) {
	require.False(t, types.IsFinalized(types.Distribution{Status: types.StatusApproved}))
	require.True(t, types.IsFinalized(types.Distribution{Status: types.StatusFinalized}))
	require.True(t, types.IsFinalized(types.Distribution{Status: types.StatusClosed}))
	require.True(t, types.IsFinalized(types.Distribution{Status: types.StatusVoting, FinalizedHeight: 5}))
}
