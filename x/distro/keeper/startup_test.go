package keeper_test

import (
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
		}, `distribution type "network" has a type state but is not defined in code`},
		"type with distributions removed from code": {func(t *testing.T, f *keepertest.Fixture) {
			require.NoError(t, f.Keeper.DistributionTypeStates.Remove(f.Ctx, "network"))
			f.SetTypes(lifecycleTypes(t, "2026-11-14")[1:]...)
		}, `distribution type "network" has distributions but is not defined in code`},
		"start date moved earlier": {func(t *testing.T, f *keepertest.Fixture) {
			ts := lifecycleTypes(t, "2026-11-14")
			ts[0].StartDay = day(t, "2026-11-13")
			f.SetTypes(ts...)
		}, `distribution type "network" starts on 2026-11-13 in code, but its first distribution is for 2026-11-14`},
		"start date moved later": {func(t *testing.T, f *keepertest.Fixture) {
			ts := lifecycleTypes(t, "2026-11-14")
			ts[1].StartDay = day(t, "2026-11-15")
			f.SetTypes(ts...)
		}, `distribution type "staking" starts on 2026-11-15 in code, but its first distribution is for 2026-11-14`},
		"last date before the newest distribution": {func(t *testing.T, f *keepertest.Fixture) {
			ts := lifecycleTypes(t, "2026-11-14")
			ts[0].EndDay = day(t, "2026-11-14")
			f.SetTypes(ts...)
		}, `distribution type "network" has last date 2026-11-14 in code, before its newest distribution 2026-11-15`},
		"a reward type's last date before the newest distribution": {func(t *testing.T, f *keepertest.Fixture) {
			ts := lifecycleTypes(t, "2026-11-14")
			ts[1].RewardTypes[1].EndDay = day(t, "2026-11-14")
			f.SetTypes(ts...)
		}, `reward type "staking.extended" has last date 2026-11-14 in code, before the newest distribution of "staking", 2026-11-15`},
		"limit rules no longer cover a type": {func(t *testing.T, f *keepertest.Fixture) {
			delete(f.Rules.Types, "staking")
			f.Rules.Uncovered["staking"] = true
			f.SetTypes(lifecycleTypes(t, "2026-11-14")...)
		}, `the limit rules do not cover distribution type "staking"`},
		"a reward-type limit names another type's reward type": {func(t *testing.T, f *keepertest.Fixture) {
			split := tscRule("0.2")
			split.RewardTypeLimits = []types.RewardTypeLimit{
				{ID: "all", Share: math.LegacyOneDec(), RewardTypes: []string{"network.node.lite"}},
			}
			f.Rules.Types["staking"] = []limits.Rule{split}
			f.SetTypes(lifecycleTypes(t, "2026-11-14")...)
		}, `reward-type limit "all" of distribution type "staking" names "network.node.lite"`},
		// The last day recorded is 2026-11-15. A new type starting on or
		// before it would never get its first date, and at the next
		// midnight would get a first distribution for 2026-11-16 instead.
		// Until part 2 seeds snapshots for past start days it is refused.
		"a new type that starts before the last day recorded": {func(t *testing.T, f *keepertest.Fixture) {
			addExtra(t, f, "2026-11-01")
		}, `distribution type "extra" is new in code and starts on 2026-11-01, not after 2026-11-15, the last day already recorded`},
		"a new type that starts on the last day recorded": {func(t *testing.T, f *keepertest.Fixture) {
			addExtra(t, f, "2026-11-15")
		}, `distribution type "extra" is new in code and starts on 2026-11-15, not after 2026-11-15`},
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
			has, err := f.Keeper.DistributionTypeStates.Has(f.Ctx, "extra")
			require.NoError(t, err)
			require.False(t, has)
		})
	}
}

// addExtra rebuilds the keeper with lifecycle's types and a new type,
// extra, starting on start, covered by the limit rules.
func addExtra(t *testing.T, f *keepertest.Fixture, start string) {
	t.Helper()
	extra := tscType(t, "extra")
	extra.StartDay = day(t, start)
	f.Rules.Types["extra"] = []limits.Rule{tscRule("0.1")}
	f.SetTypes(append(lifecycleTypes(t, "2026-11-14"), extra)...)
}

// A new type starting on the current day, the first not yet recorded, is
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

// An upgrade that adds a type in the first block after midnight: the last
// day recorded is the day before yesterday, so a type starting yesterday is
// accepted, and the same block records yesterday and creates the type's
// first distribution on its start day.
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
	s, err := f.Keeper.DistributionTypeStates.Get(f.Ctx, "extra")
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-11-16"), s.LastFinalizedDay)
	added := eventsOf(kept, types.EventTypeDistributionTypeAdded)
	require.Len(t, added, 1)
	require.Equal(t, "extra", attr(t, added[0], types.AttributeKeyID))

	// Later blocks write and emit nothing more for it.
	next := block(t, f, 13, at(t, "2026-11-16T06:00:05Z"))
	require.Empty(t, eventsOf(next, types.EventTypeDistributionTypeAdded))
}

// A reward type's last date on its type's newest distribution is accepted
// at the start, and the state then exports to a genesis that imports, with
// its root summaries naming the reward type; one before the newest is
// refused at the start and by genesis validation alike.
func TestRewardTypeLastDateRoundTrip(t *testing.T) {
	vf, _, _, _ := votedFixture(t)
	// Midnight: network and staking get 2026-11-15, their newest date.
	vf.Ctx = block(t, vf.Fixture, 9_400_002, at(t, "2026-11-16T00:00:05Z"))
	withEnd := func(end string) []types.DistributionType {
		ts := append([]types.DistributionType(nil), vf.Types...)
		network := ts[0]
		network.RewardTypes = append([]types.RewardType(nil), network.RewardTypes...)
		require.Equal(t, "network.node.trust", network.RewardTypes[0].Id)
		network.RewardTypes[0].EndDay = day(t, end)
		ts[0] = network
		return ts
	}
	original := vf.Types

	vf.SetTypes(withEnd("2026-11-15")...)
	vf.ms = newMsgServer(vf.Fixture)
	vf.Ctx = block(t, vf.Fixture, 9_400_003, at(t, "2026-11-16T00:00:10Z"))
	exported, err := vf.Keeper.ExportGenesis(vf.Ctx)
	require.NoError(t, err)
	require.NotEmpty(t, exported.RootSummaries)
	require.NoError(t, exported.ValidateWithTypes(vf.Keeper.TypeDefinitions()))
	g := importInto(t, vf, exported)
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)

	vf.SetTypes(withEnd("2026-11-14")...)
	err = vf.Keeper.BeginBlock(vf.Ctx.WithBlockHeight(9_400_004).WithBlockTime(at(t, "2026-11-16T00:00:15Z")))
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, `reward type "network.node.trust" has last date 2026-11-14`)
	err = exported.ValidateWithTypes(vf.Keeper.TypeDefinitions())
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, `reward type "network.node.trust" has last date 2026-11-14`)
	vf.SetTypes(original...)
}

// The checks pass on an unchanged restart, and a restart that only adds a
// type starting in the future, or gives a type or a reward type a last date
// on or after the type's newest distribution, starts. A new type gets its state record and EventDistributionTypeAdded.
func TestStartupChecksAcceptValidChanges(t *testing.T) {
	f := recorded(t)
	f.SetTypes(lifecycleTypes(t, "2026-11-14")...)
	require.NoError(t, restart(t, f))

	f = recorded(t)
	ts := lifecycleTypes(t, "2026-11-14")
	ts[0].EndDay = day(t, "2026-11-15")
	ts[1].RewardTypes[0].EndDay = day(t, "2026-11-15")
	extra := tscType(t, "extra")
	extra.StartDay = day(t, "2026-11-17")
	extra.EndDay = day(t, "2026-12-31")
	f.Rules.Types["extra"] = []limits.Rule{tscRule("0.1")}
	f.SetTypes(append(ts, extra)...)
	ctx := f.Ctx.WithBlockHeight(12).WithBlockTime(at(t, "2026-11-16T06:00:00Z")).WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.BeginBlock(ctx))
	added := eventsOf(ctx, types.EventTypeDistributionTypeAdded)
	require.Len(t, added, 1)
	require.Equal(t, "extra", attr(t, added[0], types.AttributeKeyID))
	require.Equal(t, "2026-11-17", attr(t, added[0], types.AttributeKeyStartDay))
	require.Equal(t, "2026-12-31", attr(t, added[0], types.AttributeKeyEndDay))
	s, err := f.Keeper.DistributionTypeStates.Get(f.Ctx, "extra")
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
	bad := map[string][]types.DistributionType{
		"malformed type id":       {{Id: "Network", StartDay: day(t, "2026-11-14")}},
		"repeated type id":        {tscType(t, "network"), tscType(t, "network")},
		"malformed reward id":     {{Id: "network", StartDay: day(t, "2026-11-14"), RewardTypes: []types.RewardType{{Id: "network.Node", ClaimRule: noneRule()}}}},
		"reward id of other type": {{Id: "network", StartDay: day(t, "2026-11-14"), RewardTypes: []types.RewardType{{Id: "staking.x", ClaimRule: noneRule()}}}},
		"repeated reward id": {{Id: "network", StartDay: day(t, "2026-11-14"), RewardTypes: []types.RewardType{
			{Id: "network.a", ClaimRule: noneRule()}, {Id: "network.a", ClaimRule: noneRule()}}}},
		"no start date": {{Id: "network"}},
	}
	for name, ts := range bad {
		f := keepertest.NewFixture(t)
		require.Panics(t, func() { f.SetTypes(ts...) }, name)
	}

	f := keepertest.NewFixtureWithRules(t, nil)
	require.Panics(t, func() { f.SetTypes(tscType(t, "network")) }, "types without limit rules")
	require.NotPanics(t, func() { f.SetTypes() }, "no types needs no rules")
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
