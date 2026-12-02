package keeper_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// exportedAfterTwoDays runs the lifecycle fixture through 2026-11-14 and 15
// and exports it.
func exportedAfterTwoDays(t *testing.T) *types.GenesisState {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	block(t, f, 13, at(t, "2026-11-16T08:00:00Z"))
	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	return gs
}

// DV2.R232 AC1: export then import gives identical state, snapshots and
// distributions included, and the status index is rebuilt on import.
func TestGenesisRoundTripWithLifecycle(t *testing.T) {
	gs := exportedAfterTwoDays(t)
	require.Len(t, gs.Snapshots, 2)
	require.Len(t, gs.Distributions, 4)
	require.NotNil(t, gs.LastBlock)
	require.NotNil(t, gs.NextDueTime)
	require.NoError(t, gs.Validate())

	g := keepertest.NewFixture(t)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
	has, err := g.Keeper.Distributions.Indexes.ByStatus.Keys.Has(g.Ctx,
		collections.Join3("staking", int32(types.StatusVoting), day(t, "2026-11-15")))
	require.NoError(t, err)
	require.True(t, has)

	// The imported chain carries on: the next midnight records 11-16 with
	// the exported last block.
	block(t, g, 14, at(t, "2026-11-17T00:00:02Z"))
	require.Equal(t, int64(13), snapshotOf(t, g, "2026-11-16").SnapshotHeight)
}

// One case per genesis rule for the block state, snapshots and
// distributions (DV2.R233).
func TestGenesisLifecycleValidation(t *testing.T) {
	for name, mutate := range map[string]func(gs *types.GenesisState){
		"last_snapshot_day without last_block": func(gs *types.GenesisState) { gs.LastBlock = nil; gs.NextDueTime = nil },
		"last_block without last_snapshot_day": func(gs *types.GenesisState) { gs.LastSnapshotDay = nil },
		"next_due_time without last_block": func(gs *types.GenesisState) {
			gs.LastBlock, gs.LastSnapshotDay, gs.Snapshots, gs.Distributions = nil, nil, nil, nil
		},
		"last_snapshot_day not the day before last_block's": func(gs *types.GenesisState) { gs.LastSnapshotDay.Day-- },
		"last_block height 0":                               func(gs *types.GenesisState) { gs.LastBlock.Height = 0 },
		"next_due_time after the next midnight": func(gs *types.GenesisState) {
			late := at(t, "2026-11-17T00:00:01Z")
			gs.NextDueTime = &late
		},
		"snapshot days not consecutive": func(gs *types.GenesisState) {
			gs.Snapshots[0].Day, gs.Snapshots[0].Date = day(t, "2026-11-13"), "2026-11-13"
		},
		"last snapshot not last_snapshot_day": func(gs *types.GenesisState) { gs.Snapshots = gs.Snapshots[:1] },
		"snapshot date wrong":                 func(gs *types.GenesisState) { gs.Snapshots[0].Date = "2026-11-13" },
		"snapshot height above last_block":    func(gs *types.GenesisState) { gs.Snapshots[1].SnapshotHeight = 99 },
		"snapshot height going back":          func(gs *types.GenesisState) { gs.Snapshots[1].SnapshotHeight = 5 },
		"snapshot after its day ended": func(gs *types.GenesisState) {
			gs.Snapshots[1].SnapshotTime = at(t, "2026-11-16T00:00:00Z")
		},
		"distribution of an unknown type": func(gs *types.GenesisState) { gs.Distributions[0].DistributionType = "other" },
		"distribution listed twice":       func(gs *types.GenesisState) { gs.Distributions = append(gs.Distributions, gs.Distributions[0]) },
		"distribution before start day": func(gs *types.GenesisState) {
			gs.DistributionTypes[0].StartDay = day(t, "2026-11-15")
			gs.DistributionTypes[0].LimitRules[0].FromDay = day(t, "2026-11-15")
		},
		"distribution with no snapshot": func(gs *types.GenesisState) { gs.Distributions[0].Day = day(t, "2026-11-13") },
		"distribution not VOTING":       func(gs *types.GenesisState) { gs.Distributions[0].Status = types.StatusApproved },
		"distribution WAITING":          func(gs *types.GenesisState) { gs.Distributions[0].Status = types.StatusWaiting },
		"distribution finalized height": func(gs *types.GenesisState) { gs.Distributions[0].FinalizedHeight = 1 },
		"distribution round 0":          func(gs *types.GenesisState) { gs.Distributions[0].Round = 0 },
		"distribution with no group":    func(gs *types.GenesisState) { gs.Distributions[0].Thresholds = types.Thresholds{} },
		"distribution threshold out of range": func(gs *types.GenesisState) {
			gs.Distributions[0].Thresholds.License.Threshold = math.LegacyMustNewDecFromStr("0.5")
		},
		"negative allocation": func(gs *types.GenesisState) { gs.Distributions[0].Allocation = math.NewInt(-1) },
		"reward-type limit over the allocation": func(gs *types.GenesisState) {
			gs.Distributions[0].RewardTypeLimits = []types.RewardTypeLimitAmount{{Id: "x", Amount: gs.Distributions[0].Allocation.AddRaw(1)}}
		},
		"distribution with a root": func(gs *types.GenesisState) { gs.Distributions[0].Root = make([]byte, 32) },
		"stale without stale_count": func(gs *types.GenesisState) {
			gs.Distributions[0].Stale = true
		},
		"later distribution not stale": func(gs *types.GenesisState) {
			gs.Distributions[0].Stale = true // network 11-14
			gs.TypeStates[0].StaleCount = 1
		},
		"type start day not covered by a version": func(gs *types.GenesisState) {
			gs.AlgorithmVersions[0].ActivationDay = day(t, "2026-11-02")
		},
	} {
		gs := exportedAfterTwoDays(t)
		mutate(gs)
		require.Error(t, gs.Validate(), name)
	}

	// Stale with the counts and order right is accepted.
	gs := exportedAfterTwoDays(t)
	gs.Distributions[0].Stale, gs.Distributions[1].Stale = true, true
	gs.TypeStates[0].StaleCount = 2
	require.NoError(t, gs.Validate())
}

// The registry is bounded in genesis as in messages.
func TestGenesisTypeMaximum(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	var ts []types.DistributionType
	for i := 0; i <= types.MaxDistributionTypes; i++ {
		dt := distType(fmt.Sprintf("t%d", i))
		dt.LimitRules[0].Base.CycleDays = uint32(100 + i)
		ts = append(ts, dt)
	}
	withTypes(gs, ts...)
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidDistributionType)
	withTypes(gs, ts[:types.MaxDistributionTypes]...)
	require.NoError(t, gs.Validate())
}

// A genesis that has not run a block cannot carry a type whose start day
// the first block will treat as past: that day would never be created.
func TestInitGenesisStartDayAgainstBlockTime(t *testing.T) {
	mk := func(start string) *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		gs.EmissionSettings.BaseDecimals = 18
		gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, ActivationDay: day(t, "2026-10-01")}}
		dt := tscType(t, "network", "0.8")
		dt.StartDay, dt.LimitRules[0].FromDay = day(t, start), day(t, start)
		withTypes(gs, dt)
		return gs
	}
	genesisTime := at(t, "2026-11-14T15:00:00Z")
	f := keepertest.NewFixture(t)
	f.Ctx = f.Ctx.WithBlockTime(genesisTime)
	require.ErrorIs(t, f.Keeper.InitGenesis(f.Ctx, mk("2026-11-13")), types.ErrInvalidDistributionType)

	g := keepertest.NewFixture(t)
	g.Ctx = g.Ctx.WithBlockTime(genesisTime)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, mk("2026-11-14")))
	// Block 1 has the genesis time; the start day is created at its end.
	block(t, g, 1, genesisTime)
	block(t, g, 2, genesisTime.Add(9*time.Hour+time.Second))
	require.Equal(t, types.StatusVoting, distributionOf(t, g, "network", "2026-11-14").Status)
}
