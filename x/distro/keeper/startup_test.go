package keeper_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// recorded is lifecycle's types from 2026-11-14 with Nov 14 and 15 recorded,
// so each type has two distributions.
func recorded(t *testing.T) *keepertest.Fixture {
	t.Helper()
	f := lifecycleFrom(t, "2026-11-14")
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-16T00:00:01Z"))
	require.Equal(t, 4, countDistributions(t, f))
	return f
}

// restart runs the first block of a node restarted with the fixture's
// current types, config and rules, and returns its error.
func restart(t *testing.T, f *keepertest.Fixture) error {
	t.Helper()
	ctx := f.Ctx.WithBlockHeight(12).WithBlockTime(at(t, "2026-11-16T06:00:00Z")).WithEventManager(sdk.NewEventManager())
	return f.Keeper.BeginBlock(ctx)
}

// The node refuses to start, at the first block after a restart, when the
// types defined in code disagree with the stored state or the limit rules
// do not cover them. Each case is one software upgrade a chain could ship.
func TestStartupChecksAtRestart(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, f *keepertest.Fixture)
		want   string
	}{
		"type removed from code": {func(t *testing.T, f *keepertest.Fixture) {
			f.SetTypes(lifecycleTypes(t, "2026-11-14")[1:]...)
		}, `distribution type "network" has a type record but is not defined in code`},
		"type with distributions removed from code": {func(t *testing.T, f *keepertest.Fixture) {
			require.NoError(t, f.Keeper.DistributionTypes.Remove(f.Ctx, "network"))
			f.SetTypes(lifecycleTypes(t, "2026-11-14")[1:]...)
		}, `distribution type "network" has distributions but is not defined in code`},
		"start date moved earlier": {func(t *testing.T, f *keepertest.Fixture) {
			ts := lifecycleTypes(t, "2026-11-14")
			ts[0].FirstDay = day(t, "2026-11-13")
			f.SetTypes(ts...)
		}, `distribution type "network" starts on 2026-11-13 in code, but its first distribution is for 2026-11-14`},
		"start date moved later": {func(t *testing.T, f *keepertest.Fixture) {
			ts := lifecycleTypes(t, "2026-11-14")
			ts[1].FirstDay = day(t, "2026-11-15")
			f.SetTypes(ts...)
		}, `distribution type "staking" starts on 2026-11-15 in code, but its first distribution is for 2026-11-14`},
		"last date before the newest distribution": {func(t *testing.T, f *keepertest.Fixture) {
			ts := lifecycleTypes(t, "2026-11-14")
			ts[0].EndDay = day(t, "2026-11-14")
			f.SetTypes(ts...)
		}, `distribution type "network" has last date 2026-11-14 in code, before its newest distribution 2026-11-15`},
		// The oldest snapshot is 2026-11-14. A new type starting before it
		// has ended dates with no snapshot, and is refused until they are
		// seeded (TestSeedSnapshotsStartsPastType).
		"a new type that starts before the oldest snapshot": {func(t *testing.T, f *keepertest.Fixture) {
			addExtra(t, f, "2026-11-01")
		}, `distribution type "extra" starts on 2026-11-01, which has ended, and not every date from it to 2026-11-15 has a snapshot`},
	} {
		t.Run(name, func(t *testing.T) {
			f := recorded(t)
			c.change(t, f)
			err := restart(t, f)
			require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
			require.ErrorContains(t, err, c.want)
			// It keeps refusing: the checks run again at the next block.
			require.ErrorIs(t, restart(t, f), types.ErrInvalidTypeConfig)
			// Nothing was written for a refused new type.
			has, err := f.Keeper.DistributionTypes.Has(f.Ctx, "extra")
			require.NoError(t, err)
			require.False(t, has)
		})
	}
}

// Limit rules that fail on a type's first date not yet finalized, after an
// upgrade that changed them, do not stop a restarted node: the first block
// runs, and the failure is logged, naming the type, its date and the
// detail. Genesis import refuses the same rules (TestLimitRulesRefusedAtGenesis).
func TestStartupLimitRuleFailuresLogged(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, f *keepertest.Fixture)
		detail string
	}{
		"limit rules no longer cover a type": {func(t *testing.T, f *keepertest.Fixture) {
			delete(f.Rules.Types, "staking")
			f.Rules.Uncovered["staking"] = true
			f.SetTypes(lifecycleTypes(t, "2026-11-14")...)
		}, `staking`},
		"limit rules give a negative allocation": {func(t *testing.T, f *keepertest.Fixture) {
			f.Rules.Before = func(id string, _ uint32) error {
				if id == "staking" {
					return errors.New("staking: negative")
				}
				return nil
			}
			f.SetTypes(lifecycleTypes(t, "2026-11-14")...)
		}, `staking: negative`},
	} {
		t.Run(name, func(t *testing.T) {
			f := recorded(t)
			c.change(t, f)
			f.Logs.Reset()
			require.NoError(t, restart(t, f))
			logs := ruleLogs(t, f)
			require.Len(t, logs, 1)
			require.Equal(t, "staking", logs[0].DistributionType)
			require.Equal(t, "2026-11-14", logs[0].Day)
			require.Equal(t, types.LimitReasonError, logs[0].Reason)
			require.Contains(t, logs[0].Detail, c.detail)
		})
	}
}

// addExtra rebuilds the keeper with lifecycle's types and a new type,
// extra, starting on start, covered by the limit rules.
func addExtra(t *testing.T, f *keepertest.Fixture, start string) {
	t.Helper()
	extra := tscType(t, "extra")
	extra.FirstDay = day(t, start)
	f.Rules.Types["extra"] = []keepertest.Rule{tscRule("0.1")}
	f.SetTypes(append(lifecycleTypes(t, "2026-11-14"), extra)...)
}

// A new type starting on the current day, which has not ended, is
// accepted and gets its first distribution for its start day at the next
// midnight; types with state records are unaffected by the rule.
func TestStartupNewTypeStartingToday(t *testing.T) {
	f := recorded(t)
	addExtra(t, f, "2026-11-16")
	require.NoError(t, restart(t, f))
	block(t, f, 13, at(t, "2026-11-17T00:00:01Z"))
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "extra", "2026-11-16").Status)
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", "2026-11-16").Status)
}

// An upgrade that adds a type in the first block after midnight: yesterday
// has no snapshot yet, and the block records it, so a type starting
// yesterday is covered, and the same block records yesterday and creates and
// opens the type's first distribution on its start day.
func TestStartupNewTypeInUpgradeBlockAfterMidnight(t *testing.T) {
	f := recorded(t)
	block(t, f, 12, at(t, "2026-11-16T23:59:58Z"))
	addExtra(t, f, "2026-11-16")
	ctx := block(t, f, 13, at(t, "2026-11-17T00:00:03Z"))
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionTypeAdded), 1)
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "extra", "2026-11-16").Status)
	_, err := f.Keeper.Distributions.Get(f.Ctx, collections.Join("extra", day(t, "2026-11-15")))
	require.Error(t, err, "nothing before its start date")
}

// The first execution of the first block after a start can be discarded
// (optimistic execution: a proposal aborted, another kept). The start-up
// checks run once per process, but the kept execution still writes a new
// type's state record and emits its event, once.
func TestNewTypeStateSurvivesDiscardedFirstExecution(t *testing.T) {
	f := recorded(t)
	addExtra(t, f, "2026-11-17")
	base := f.Ctx.WithBlockHeight(12).WithBlockTime(at(t, "2026-11-16T06:00:00Z"))

	discarded, _ := base.CacheContext()
	discarded = discarded.WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.BeginBlock(discarded))
	require.Len(t, eventsOf(discarded, types.EventTypeDistributionTypeAdded), 1)
	// Its writes are thrown away: the cache is never written.

	kept := base.WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.BeginBlock(kept))
	s, err := f.Keeper.DistributionTypes.Get(f.Ctx, "extra")
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-11-16"), s.LastFinalizedDay)
	added := eventsOf(kept, types.EventTypeDistributionTypeAdded)
	require.Len(t, added, 1)
	require.Equal(t, "extra", attr(t, added[0], types.AttributeKeyID))

	// Later blocks write and emit nothing more for it.
	next := block(t, f, 13, at(t, "2026-11-16T06:00:05Z"))
	require.Empty(t, eventsOf(next, types.EventTypeDistributionTypeAdded))
}

// A reward type dropped from code while voted roots of its type name it
// stops nothing (FB-6): the node starts, the invariants pass, and the state
// exports to a genesis that validates with the new code and imports. Claims
// on those dates fail until the definitions come back
// (TestClaimUnderDroppedRewardType). This replaces the rule that refused a
// stored summary's reward type missing from code, and the test of a reward
// type's last date, which FB-6 removed.
func TestRewardTypeDroppedFromCodeRoundTrip(t *testing.T) {
	vf, _, _, _ := votedFixture(t)
	// Midnight: network and staking get 2026-11-15, their newest date.
	vf.Ctx = block(t, vf.Fixture, 9_400_002, at(t, "2026-11-16T00:00:05Z"))
	original := vf.Types
	ts := append([]keepertest.Type(nil), original...)
	network := ts[0]
	require.Equal(t, "network.node.trust", network.RewardTypes[0].Id)
	network.RewardTypes = append([]types.AlgorithmRewardType(nil), network.RewardTypes[1:]...)
	ts[0] = network

	vf.SetTypes(ts...)
	vf.ms = newMsgServer(vf.Fixture)
	vf.Ctx = block(t, vf.Fixture, 9_400_003, at(t, "2026-11-16T00:00:10Z"))
	require.NoError(t, vf.Keeper.CheckInvariants(vf.Ctx))
	exported, err := vf.Keeper.ExportGenesis(vf.Ctx)
	require.NoError(t, err)
	require.NotEmpty(t, exported.VotedRoots)
	named := false
	for _, r := range exported.VotedRoots {
		for _, tt := range r.Summary.RewardTypeTotals {
			named = named || tt.RewardType == "network.node.trust"
		}
	}
	require.True(t, named, "a voted root still names the dropped reward type")
	require.NoError(t, exported.ValidateWithTypes(vf.Keeper.TypeDefinitions()))
	g := importInto(t, vf, exported)
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)
	vf.SetTypes(original...)
}

// The checks pass on an unchanged restart, and a restart that only adds a
// type starting in the future, gives a type a last date on or after its
// newest distribution, or drops a reward type, starts. A new type gets its
// state record and EventDistributionTypeAdded.
func TestStartupChecksAcceptValidChanges(t *testing.T) {
	f := recorded(t)
	f.SetTypes(lifecycleTypes(t, "2026-11-14")...)
	require.NoError(t, restart(t, f))

	f = recorded(t)
	ts := lifecycleTypes(t, "2026-11-14")
	ts[0].EndDay = day(t, "2026-11-15")
	ts[1].RewardTypes = ts[1].RewardTypes[1:]
	extra := tscType(t, "extra")
	extra.FirstDay = day(t, "2026-11-17")
	extra.EndDay = day(t, "2026-12-31")
	f.Rules.Types["extra"] = []keepertest.Rule{tscRule("0.1")}
	f.SetTypes(append(ts, extra)...)
	ctx := f.Ctx.WithBlockHeight(12).WithBlockTime(at(t, "2026-11-16T06:00:00Z")).WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	added := eventsOf(ctx, types.EventTypeDistributionTypeAdded)
	require.Len(t, added, 1)
	require.Equal(t, "extra", attr(t, added[0], types.AttributeKeyID))
	require.Equal(t, "2026-11-17", attr(t, added[0], types.AttributeKeyStartDay))
	require.Equal(t, "2026-12-31", attr(t, added[0], types.AttributeKeyEndDay))
	s, err := f.Keeper.DistributionTypes.Get(f.Ctx, "extra")
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-11-16"), s.LastFinalizedDay)

	// The extra type's dates start on its start date.
	block(t, f, 13, at(t, "2026-11-17T00:00:01Z"))
	_, err = f.Keeper.Distributions.Get(f.Ctx, collections.Join("extra", day(t, "2026-11-16")))
	require.Error(t, err, "before its start date")
	block(t, f, 14, at(t, "2026-11-18T00:00:01Z"))
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "extra", "2026-11-17").Status)
}

// IDs malformed or repeated, and types without limit rules, stop the
// keeper being built, so the app is never built.
func TestKeeperRefusesBadTypes(t *testing.T) {
	network := types.TypeDates{Id: "network", FirstDay: day(t, "2026-11-14")}
	bad := map[string][]keepertest.Type{
		"malformed type id":       {keepertest.NewType(types.TypeDates{Id: "Network", FirstDay: day(t, "2026-11-14")})},
		"repeated type id":        {tscType(t, "network"), tscType(t, "network")},
		"malformed reward id":     {keepertest.NewType(network, types.AlgorithmRewardType{Id: "network.Node"})},
		"reward id of other type": {keepertest.NewType(network, types.AlgorithmRewardType{Id: "staking.x"})},
		"repeated reward id": {keepertest.NewType(network,
			types.AlgorithmRewardType{Id: "network.a"}, types.AlgorithmRewardType{Id: "network.a"})},
		"reward id over 32 bytes": {keepertest.NewType(network, types.AlgorithmRewardType{Id: "network.node.thirty_three_bytes_x"})},
	}
	for name, ts := range bad {
		f := keepertest.NewFixture(t)
		require.Panics(t, func() { f.SetTypes(ts...) }, name)
	}
	// Algorithms that are not valid stop it too.
	nt := tscType(t, "network")
	empty := keepertest.Type{TypeDates: network}
	d := day(t, "2026-11-14")
	badAlgorithms := map[string][]types.Algorithm{
		"algorithm 0":               {keepertest.Algorithm(0, d, nt)},
		"type with no rewards":      {keepertest.Algorithm(1, d, empty)},
		"two on one date":           {keepertest.Algorithm(1, d, nt), keepertest.Algorithm(2, d, nt)},
		"number repeated":           {keepertest.Algorithm(1, d, nt), keepertest.Algorithm(1, d+1, nt)},
		"type returns (D-193)":      {keepertest.Algorithm(1, d, nt), keepertest.Algorithm(2, d+1), keepertest.Algorithm(3, d+2, nt)},
		"effective date 0":          {keepertest.Algorithm(1, 0, nt)},
		"numbers out of date order": {keepertest.Algorithm(2, d, nt), keepertest.Algorithm(1, d+1, nt)},
	}
	for name, as := range badAlgorithms {
		f := keepertest.NewFixture(t)
		f.Types = []keepertest.Type{nt}
		require.Panics(t, func() { f.SetAlgorithms(as...) }, name)
	}
}

// The config query returns the config the keeper was built with, and an
// invalid config stops the keeper, and so the app, being built.
func TestConfigQuery(t *testing.T) {
	f := keepertest.NewFixture(t)
	res, err := queryServer(f).Config(f.Ctx, &types.QueryConfigRequest{})
	require.NoError(t, err)
	require.Equal(t, keepertest.TestConfig(), res.Config)

	c := keepertest.TestConfig()
	c.RewardDenom = "uother"
	c.Approval.VotingPeriodTolerance = 30 * time.Minute
	c.Limits.MaxReasonBytes = 2048
	f.SetConfig(c)
	res, err = queryServer(f).Config(f.Ctx, &types.QueryConfigRequest{})
	require.NoError(t, err)
	require.Equal(t, c, res.Config)
	require.Equal(t, c, f.Keeper.GetConfig())

	for name, mutate := range map[string]func(c *types.Config){
		"denom unset":           func(c *types.Config) { c.RewardDenom = "" },
		"tolerance over 1h":     func(c *types.Config) { c.Approval.VotingPeriodTolerance = 61 * time.Minute },
		"tolerance not minutes": func(c *types.Config) { c.Approval.VotingPeriodTolerance = 90 * time.Second },
	} {
		c := keepertest.TestConfig()
		mutate(&c)
		require.Panics(t, func() { f.SetConfig(c) }, name)
	}
}

// A new type whose first date is in the past but on or after the oldest
// snapshot starts at once: its backlog is created and opened in date order
// in the upgrade block, and none of it is tallied there.
func TestStartupNewTypeOnRecordedDates(t *testing.T) {
	f := recorded(t)
	addExtra(t, f, "2026-11-14")
	ctx := f.Ctx.WithBlockHeight(12).WithBlockTime(at(t, "2026-11-16T06:00:00Z")).WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	var opened []string
	for _, e := range eventsOf(ctx, types.EventTypeDistributionOpened) {
		opened = append(opened, attr(t, e, types.AttributeKeyDistributionType)+" "+attr(t, e, types.AttributeKeyDay))
	}
	require.Equal(t, []string{"extra 2026-11-14", "extra 2026-11-15"}, opened)
	require.Empty(t, eventsOf(ctx, types.EventTypeTallyRun))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// A type whose first date is before the oldest snapshot starts only when
// every date has a snapshot: its upgrade's handler seeds the missing ones
// with SeedSnapshots, and the same block then creates and opens its backlog
// in date order. Without the seed the node stops (TestStartupChecksAtRestart).
func TestSeedSnapshotsStartsPastType(t *testing.T) {
	f := recorded(t)
	addExtra(t, f, "2026-11-11")
	ctx := f.Ctx.WithBlockHeight(12).WithBlockTime(at(t, "2026-11-16T06:00:00Z")).WithEventManager(sdk.NewEventManager())
	require.ErrorIs(t, f.Keeper.BeginBlock(ctx), types.ErrInvalidTypeConfig)

	// The upgrade handler, before BeginBlock.
	seed := []types.Snapshot{
		{Day: day(t, "2026-11-11"), Height: 3}, {Day: day(t, "2026-11-12"), Height: 5}, {Day: day(t, "2026-11-13"), Height: 7},
	}
	require.NoError(t, f.Keeper.SeedSnapshots(ctx, seed))
	seeded := eventsOf(ctx, types.EventTypeSnapshotSeeded)
	require.Len(t, seeded, 3)
	require.Equal(t, "2026-11-11", attr(t, seeded[0], types.AttributeKeyDay))
	require.Equal(t, "3", attr(t, seeded[0], types.AttributeKeySnapshotHeight))
	require.NoError(t, f.Keeper.BeginBlock(ctx))

	var opened []string
	for _, e := range eventsOf(ctx, types.EventTypeDistributionOpened) {
		if attr(t, e, types.AttributeKeyDistributionType) == "extra" {
			opened = append(opened, attr(t, e, types.AttributeKeyDay))
		}
	}
	require.Equal(t, []string{"2026-11-11", "2026-11-12", "2026-11-13", "2026-11-14", "2026-11-15"}, opened)
	require.Empty(t, eventsOf(ctx, types.EventTypeTallyRun))
	// Each date's round opened in this block, and its next tally is a full
	// voting period less the tolerance from now.
	for _, date := range opened {
		require.Equal(t, int64(12), roundOf(t, f, "extra", date, 1).OpenedHeight, date)
		requireTime(t, at(t, "2026-11-19T05:50:00Z"), distributionOf(t, f, "extra", date).NextTallyTime, date)
	}
	// The other types are unchanged: their dates were already there.
	require.Equal(t, 4+5, countDistributions(t, f))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// The state exports to a genesis that imports identically.
	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	g, err := f.ImportFresh(t, gs, nil)
	require.NoError(t, err)
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
}

// SeedSnapshots accepts only dates that have ended, joined to the stored
// run, in order, at heights below the current block and no higher than the
// snapshots after them.
func TestSeedSnapshotsRules(t *testing.T) {
	s := func(date string, h int64) types.Snapshot { return types.Snapshot{Day: day(t, date), Height: h} }
	for name, c := range map[string]struct {
		seed []types.Snapshot
		want string
	}{
		"empty":                 {nil, "no snapshots given"},
		"gap before the run":    {[]types.Snapshot{s("2026-11-12", 5)}, "would leave a gap beside the recorded snapshots"},
		"overlapping the run":   {[]types.Snapshot{s("2026-11-14", 5)}, "already has a snapshot"},
		"not consecutive":       {[]types.Snapshot{s("2026-11-11", 5), s("2026-11-13", 6)}, "seeded dates must be in order with no gap"},
		"height going down":     {[]types.Snapshot{s("2026-11-12", 6), s("2026-11-13", 5)}, "has height 5, below 2026-11-12's 6"},
		"above the next stored": {[]types.Snapshot{s("2026-11-13", 11)}, "above the next date's recorded 10"},
		"negative height":       {[]types.Snapshot{s("2026-11-13", -1)}, "has height -1, not from 0 to below this block's height 12"},
		"height of this block":  {[]types.Snapshot{s("2026-11-16", 12)}, "has not ended"},
	} {
		t.Run(name, func(t *testing.T) {
			f := recorded(t)
			ctx := f.Ctx.WithBlockHeight(12).WithBlockTime(at(t, "2026-11-16T06:00:00Z")).WithEventManager(sdk.NewEventManager())
			err := f.Keeper.SeedSnapshots(ctx, c.seed)
			require.ErrorIs(t, err, types.ErrInvalidSeededSnapshot)
			require.ErrorContains(t, err, c.want)
			require.Empty(t, ctx.EventManager().Events())
		})
	}
	// After the run: a date that has ended and is missing, at a height
	// below this block.
	f := recorded(t)
	ctx := f.Ctx.WithBlockHeight(14).WithBlockTime(at(t, "2026-11-17T06:00:00Z")).WithEventManager(sdk.NewEventManager())
	require.ErrorContains(t, f.Keeper.SeedSnapshots(ctx, []types.Snapshot{s("2026-11-16", 14)}), "not from 0 to below this block's height 14")
	require.NoError(t, f.Keeper.SeedSnapshots(ctx, []types.Snapshot{s("2026-11-16", 13)}))
	require.Equal(t, int64(13), snapshotOf(t, f, "2026-11-16").Height)
}

// beforeFirstDates is lifecycle's types from 2026-11-20, with a block at
// noon each day from Nov 10 to Nov 16, at heights 10 to 16. Blocks have run,
// but no type's first date has ended, so no snapshot is recorded.
func beforeFirstDates(t *testing.T) *keepertest.Fixture {
	t.Helper()
	f := lifecycleFrom(t, "2026-11-20")
	for i, date := range []string{"2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13", "2026-11-14", "2026-11-15", "2026-11-16"} {
		block(t, f, int64(10+i), at(t, date+"T12:00:00Z"))
	}
	run, err := f.Keeper.Snapshots.Iterate(f.Ctx, nil)
	require.NoError(t, err)
	defer run.Close()
	require.False(t, run.Valid(), "no snapshot yet")
	return f
}

// moveNetwork rebuilds the keeper with network's first date on start and
// staking's on 2026-11-20, as a software upgrade would.
func moveNetwork(t *testing.T, f *keepertest.Fixture, start string) {
	t.Helper()
	ts := lifecycleTypes(t, "2026-11-20")
	require.Equal(t, "network", ts[0].Id)
	ts[0].FirstDay = day(t, start)
	f.SetTypes(ts...)
}

func lastFinalizedDay(t *testing.T, f *keepertest.Fixture, typ string) uint32 {
	t.Helper()
	s, err := f.Keeper.DistributionTypes.Get(f.Ctx, typ)
	require.NoError(t, err)
	return s.LastFinalizedDay
}

// A type with a state record and no distributions whose first date moves
// earlier, still in the future, has its record rewritten in the upgrade
// block, with EventDistributionTypeStartMoved, and its added dates open in
// date order before the old first date.
func TestStartMovedEarlierBeforeFirstDate(t *testing.T) {
	f := beforeFirstDates(t)
	require.Equal(t, day(t, "2026-11-19"), lastFinalizedDay(t, f, "network"))
	moveNetwork(t, f, "2026-11-18")
	ctx := block(t, f, 17, at(t, "2026-11-16T13:00:00Z"))
	moved := eventsOf(ctx, types.EventTypeDistributionTypeStartMoved)
	require.Len(t, moved, 1)
	require.Equal(t, "network", attr(t, moved[0], types.AttributeKeyID))
	require.Equal(t, "2026-11-20", attr(t, moved[0], types.AttributeKeyPreviousStartDay))
	require.Equal(t, "2026-11-18", attr(t, moved[0], types.AttributeKeyStartDay))
	require.Equal(t, "", attr(t, moved[0], types.AttributeKeyEndDay))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionTypeAdded))
	require.Equal(t, day(t, "2026-11-17"), lastFinalizedDay(t, f, "network"))
	require.Equal(t, day(t, "2026-11-19"), lastFinalizedDay(t, f, "staking"))
	// The next block writes nothing for it.
	require.Empty(t, storeOps(t, f, func() { block(t, f, 18, at(t, "2026-11-16T13:00:05Z")) }))

	block(t, f, 19, at(t, "2026-11-17T12:00:00Z"))
	block(t, f, 20, at(t, "2026-11-19T00:00:01Z"))
	block(t, f, 21, at(t, "2026-11-20T00:00:01Z"))
	block(t, f, 22, at(t, "2026-11-21T00:00:01Z"))
	require.Equal(t, int64(19), snapshotOf(t, f, "2026-11-18").Height)
	for date, opened := range map[string]int64{"2026-11-18": 20, "2026-11-19": 21, "2026-11-20": 22} {
		require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", date).Status, date)
		require.Equal(t, opened, roundOf(t, f, "network", date, 1).OpenedHeight, date)
	}
	_, err := f.Keeper.Distributions.Get(f.Ctx, collections.Join("staking", day(t, "2026-11-19")))
	require.Error(t, err, "staking still starts on 2026-11-20")
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// A first date moved into the past, before any snapshot, is refused as for a
// type new in code: blocks ran on those days and recorded nothing, so the
// next block cannot record them correctly. The node stops and nothing is
// written; seeding the dates, as for a new type, lets it start.
func TestStartMovedIntoUncoveredPastRefused(t *testing.T) {
	const want = `distribution type "%s" starts on 2026-11-14, which has ended, and not every date from it to 2026-11-15 has a snapshot`
	upgrade := func(f *keepertest.Fixture) sdk.Context {
		return f.Ctx.WithBlockHeight(17).WithBlockTime(at(t, "2026-11-16T13:00:00Z")).WithEventManager(sdk.NewEventManager())
	}

	f := beforeFirstDates(t)
	moveNetwork(t, f, "2026-11-14")
	ctx := upgrade(f)
	err := f.Keeper.BeginBlock(ctx)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, strings.Replace(want, "%s", "network", 1))
	require.Equal(t, day(t, "2026-11-19"), lastFinalizedDay(t, f, "network"))
	_, err = f.Keeper.Snapshots.Get(f.Ctx, day(t, "2026-11-14"))
	require.Error(t, err, "nothing recorded")

	// A type new in code with the same first date is refused the same way.
	g := beforeFirstDates(t)
	extra := tscType(t, "extra")
	extra.FirstDay = day(t, "2026-11-14")
	g.Rules.Types["extra"] = []keepertest.Rule{tscRule("0.1")}
	g.SetTypes(append(lifecycleTypes(t, "2026-11-20"), extra)...)
	err = g.Keeper.BeginBlock(upgrade(g))
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, strings.Replace(want, "%s", "extra", 1))

	// The upgrade's handler seeds Nov 14 and 15 at the last block of each.
	require.NoError(t, f.Keeper.SeedSnapshots(ctx, []types.Snapshot{
		{Day: day(t, "2026-11-14"), Height: 14}, {Day: day(t, "2026-11-15"), Height: 15},
	}))
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionTypeStartMoved), 1)
	require.Equal(t, day(t, "2026-11-13"), lastFinalizedDay(t, f, "network"))
	require.Empty(t, eventsOf(ctx, types.EventTypeSnapshotRecorded))
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", "2026-11-14").Status)
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", "2026-11-15").Status)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// A first date moved later, before the type has a date: the chain runs on,
// the type's dates start on the new date, the state exports to a genesis
// that validates, and the invariants pass.
func TestStartMovedLaterBeforeFirstDate(t *testing.T) {
	f := beforeFirstDates(t)
	moveNetwork(t, f, "2026-11-25")
	ctx := block(t, f, 17, at(t, "2026-11-16T13:00:00Z"))
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionTypeStartMoved), 1)
	require.Equal(t, day(t, "2026-11-24"), lastFinalizedDay(t, f, "network"))
	for i, date := range []string{"2026-11-17", "2026-11-18", "2026-11-19", "2026-11-20", "2026-11-21", "2026-11-22",
		"2026-11-23", "2026-11-24", "2026-11-25", "2026-11-26"} {
		block(t, f, int64(18+i), at(t, date+"T00:00:05Z"))
	}
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, gs.ValidateWithTypes(f.Keeper.TypeDefinitions()))
	_, err = f.Keeper.Distributions.Get(f.Ctx, collections.Join("network", day(t, "2026-11-24")))
	require.Error(t, err, "nothing before its new first date")
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", "2026-11-25").Status)
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "staking", "2026-11-20").Status)
}

// A type with distributions cannot move its first date: the node stops, and
// its state record is not rewritten.
func TestStartWithDistributionsCannotMove(t *testing.T) {
	for _, start := range []string{"2026-11-13", "2026-11-17"} {
		f := recorded(t)
		ts := lifecycleTypes(t, "2026-11-14")
		ts[0].FirstDay = day(t, start)
		f.SetTypes(ts...)
		ctx := f.Ctx.WithBlockHeight(12).WithBlockTime(at(t, "2026-11-16T06:00:00Z")).WithEventManager(sdk.NewEventManager())
		err := f.Keeper.BeginBlock(ctx)
		require.ErrorIs(t, err, types.ErrInvalidTypeConfig, start)
		require.ErrorContains(t, err, `distribution type "network" starts on `+start+` in code, but its first distribution is for 2026-11-14`)
		require.Equal(t, day(t, "2026-11-13"), lastFinalizedDay(t, f, "network"), start)
		require.Empty(t, eventsOf(ctx, types.EventTypeDistributionTypeStartMoved), start)
	}
}

// A seed after the recorded snapshots, or into an empty store, must reach
// yesterday. Blocks ran on Nov 10 to 15 and recorded nothing; on Nov 16 an
// upgrade adds a type from Nov 10. A seed of Nov 10 and 11 would leave Nov
// 12 to 15 to be recorded at block 15, the last block of Nov 15 but not of
// the days before, so it is refused; a seed of Nov 10 to 15 is accepted and
// nothing is recorded after it.
func TestSeedSnapshotsMustReachYesterday(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-20")
	dates := []string{"2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13", "2026-11-14", "2026-11-15"}
	for i, date := range dates {
		block(t, f, int64(10+i), at(t, date+"T12:00:00Z"))
	}
	extra := tscType(t, "extra")
	extra.FirstDay = day(t, "2026-11-10")
	f.Rules.Types["extra"] = []keepertest.Rule{tscRule("0.1")}
	f.SetTypes(append(lifecycleTypes(t, "2026-11-20"), extra)...)
	ctx := f.Ctx.WithBlockHeight(16).WithBlockTime(at(t, "2026-11-16T12:00:00Z")).WithEventManager(sdk.NewEventManager())

	var seed []types.Snapshot
	for i, date := range dates {
		seed = append(seed, types.Snapshot{Day: day(t, date), Height: int64(10 + i)})
	}
	err := f.Keeper.SeedSnapshots(ctx, seed[:2])
	require.ErrorIs(t, err, types.ErrInvalidSeededSnapshot)
	require.ErrorContains(t, err, "2026-11-10 to 2026-11-11 stops before 2026-11-15, the last date that has ended")
	require.Empty(t, ctx.EventManager().Events())

	// Nov 15's height is this block's less one, which is allowed.
	require.NoError(t, f.Keeper.SeedSnapshots(ctx, seed))
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	require.Empty(t, eventsOf(ctx, types.EventTypeSnapshotRecorded))
	for i, date := range dates {
		require.Equal(t, int64(10+i), snapshotOf(t, f, date).Height, date)
		require.Equal(t, types.StatusVoting, distributionOf(t, f, "extra", date).Status, date)
	}
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// Into an empty store, a seed far in the past is refused as well.
	g := lifecycleFrom(t, "2026-11-20")
	ctx = g.Ctx.WithBlockHeight(16).WithBlockTime(at(t, "2026-11-16T12:00:00Z")).WithEventManager(sdk.NewEventManager())
	err = g.Keeper.SeedSnapshots(ctx, []types.Snapshot{{Day: day(t, "2026-10-01"), Height: 1}, {Day: day(t, "2026-10-02"), Height: 2}})
	require.ErrorIs(t, err, types.ErrInvalidSeededSnapshot)
	require.ErrorContains(t, err, "stops before 2026-11-15")

	// After the recorded run (Nov 14 and 15), a seed of Nov 16 on Nov 18 is
	// refused, and one of Nov 16 and 17 accepted.
	h := recorded(t)
	ctx = h.Ctx.WithBlockHeight(20).WithBlockTime(at(t, "2026-11-18T06:00:00Z")).WithEventManager(sdk.NewEventManager())
	err = h.Keeper.SeedSnapshots(ctx, []types.Snapshot{{Day: day(t, "2026-11-16"), Height: 15}})
	require.ErrorIs(t, err, types.ErrInvalidSeededSnapshot)
	require.ErrorContains(t, err, "stops before 2026-11-17")
	require.NoError(t, h.Keeper.SeedSnapshots(ctx, []types.Snapshot{{Day: day(t, "2026-11-16"), Height: 15}, {Day: day(t, "2026-11-17"), Height: 19}}))
}

// The node refuses to start when the app's fee-exemption gate leaves the
// vote out, or when it was given no gate: at genesis and at the first block
// after a restart (D-19).
func TestStartupRequiresVoteFeeExempt(t *testing.T) {
	voteURL := sdk.MsgTypeURL(&types.MsgVote{})
	for name, gate := range map[string]types.FeeExemptChecker{
		"no gate":               nil,
		"vote left out":         keepertest.FeeExemptList{sdk.MsgTypeURL(&types.MsgAuthorizeVotingAgent{}): true},
		"only other messages":   keepertest.FeeExemptList{"/cosmos.bank.v1beta1.MsgSend": true},
		"vote listed as absent": keepertest.FeeExemptList{voteURL: false},
	} {
		t.Run(name, func(t *testing.T) {
			f := recorded(t)
			f.SetFeeExempt(gate)
			err := restart(t, f)
			require.ErrorIs(t, err, types.ErrInvalidConfig)
			require.ErrorContains(t, err, "fee-exemption gate")

			g := keepertest.NewFixture(t)
			g.SetFeeExempt(gate)
			require.ErrorIs(t, g.Keeper.InitGenesis(g.Ctx, types.DefaultGenesis()), types.ErrInvalidConfig)
		})
	}
	f := recorded(t)
	f.SetFeeExempt(keepertest.FeeExemptList{voteURL: true})
	require.NoError(t, restart(t, f))
}

// SDK Tree Format versions are never a start-up check (D-151): a node
// whose state holds approved summaries in a version this code does not
// support, and whose network code gives dates a version it does not
// support, no usable version (0) or panics, starts and runs; genesis
// exports, validates and imports such a state. Votes and claims that need
// the version fail instead (TestUnsupportedFormatVersion,
// TestClaimUnderUnsupportedStoredFormat).
func TestStartupAcceptsUnsupportedFormat(t *testing.T) {
	r := sample.AccAddress()
	lc, _ := claimChain(t, "2026-11-14", "2026-11-14", fill(2, r, "network.node.lite", 5))
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusFinalized, d.Status)
	require.Equal(t, uint32(1), d.Summary.TreeFormat)
	d.Summary.TreeFormat = 7
	setDistribution(t, lc.Fixture, d)
	// Its voted root, if still stored, states the same summary, as genesis
	// requires.
	require.NoError(t, lc.Keeper.VotedRoots.Walk(lc.Ctx, nil,
		func(k collections.Quad[string, uint32, uint32, []byte], vr types.VotedRoot) (bool, error) {
			if k.K1() == "network" && k.K2() == d.Day {
				vr.Summary.TreeFormat = 7
				require.NoError(t, lc.Keeper.VotedRoots.Set(lc.Ctx, k, vr))
			}
			return false, nil
		}))
	lc.noVotes = true

	for name, change := range map[string]func(){
		"unsupported version": func() { lc.Formats.Default = 9 },
		"no usable version":   func() { lc.Formats.Default = 0 },
		"panic":               func() { lc.Formats.Before = func(uint32) { panic("the network's formats broke") } },
	} {
		t.Run(name, func(t *testing.T) {
			change()
			lc.SetTypes(lc.Types...)
			lc.ms = newMsgServer(lc.Fixture)
			require.NotPanics(t, func() { lc.blockAt(t, lc.Ctx.BlockTime().Add(time.Hour)) })
			require.NoError(t, lc.Keeper.CheckInvariants(lc.Ctx))
			lc.Formats.Default, lc.Formats.Before = 1, nil
		})
	}
	lc.Formats.Default = 9
	exported := lc.roundTrip(t)
	var found bool
	for _, e := range exported.Distributions {
		if e.DistributionType == "network" && e.Day == d.Day {
			require.Equal(t, uint32(7), e.Summary.TreeFormat)
			found = true
		}
	}
	require.True(t, found)
}

// A halt across the midnight that ends a type's first date: the first block
// after it records the missed dates at the last height before the halt and
// creates the type's dates from its first date. Its record still has
// last_finalized_day the day before the first date, so it is not taken for a
// moved one, and no EventDistributionTypeStartMoved is emitted.
func TestHaltOverMidnightAtFirstDate(t *testing.T) {
	f := beforeFirstDates(t) // types from 2026-11-20, last block Nov 16 noon at height 16
	block(t, f, 17, at(t, "2026-11-19T22:00:00Z"))
	ctx := block(t, f, 18, at(t, "2026-11-22T09:00:00Z"))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionTypeStartMoved))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionTypeAdded))
	for _, date := range []string{"2026-11-20", "2026-11-21"} {
		require.Equal(t, int64(17), snapshotOf(t, f, date).Height, date)
		for _, typ := range []string{"network", "staking"} {
			require.Equal(t, types.StatusVoting, distributionOf(t, f, typ, date).Status, typ+" "+date)
		}
	}
	require.Equal(t, day(t, "2026-11-19"), lastFinalizedDay(t, f, "network"))
	require.Equal(t, day(t, "2026-11-19"), lastFinalizedDay(t, f, "staking"))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// A type's record written before the rename, with start_day in field 4, is
// read as the renamed record: every other field keeps its number, and the
// removed field is skipped.
func TestTypeRecordWrittenBeforeRename(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-14")
	pause := types.DistributionTypePause{FromDay: 20500, UpdatedHeight: 7, UpdatedTime: at(t, "2026-11-10T00:00:00Z"), UpdatedBy: sample.AccAddress(), Reason: "r"}
	want := types.DistributionType{Id: "network", LastFinalizedDay: 20499, Pause: &pause, VotesPrunedDay: 20498, ClosedDaysToPrune: 2}
	bz, err := want.Marshal()
	require.NoError(t, err)
	// Field 4, start_day, varint 20500, as the earlier record held it.
	old := append(append([]byte{}, bz...), 0x20, 0x94, 0xa0, 0x01)
	got, err := f.Keeper.DistributionTypes.ValueCodec().Decode(old)
	require.NoError(t, err)
	require.Equal(t, want, got)
}

// A genesis file written before the rename names type_states and start_day:
// it fails to import until its fields are renamed.
func TestGenesisWrittenBeforeRenameRefused(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-14")
	block(t, f, 10, at(t, "2026-11-15T00:00:05Z"))
	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	bz, err := f.Cdc.MarshalJSON(gs)
	require.NoError(t, err)
	require.Contains(t, string(bz), `"distribution_types":[{"id":"network"`)
	old := strings.Replace(string(bz), `"distribution_types":[{"id":"network"`, `"type_states":[{"distribution_type":"network","start_day":20771`, 1)
	var out types.GenesisState
	require.Error(t, f.Cdc.UnmarshalJSON([]byte(old), &out))
	var back types.GenesisState
	require.NoError(t, f.Cdc.UnmarshalJSON(bz, &back))
	require.Equal(t, gs.DistributionTypes, back.DistributionTypes)
}
