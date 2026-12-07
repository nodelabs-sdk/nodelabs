package keeper_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// exportedAfterTwoDays runs the lifecycle fixture, with the types starting
// on 2026-11-14, the day of its first block, through 2026-11-14 and 15 and
// exports it.
func exportedAfterTwoDays(t *testing.T) *types.GenesisState {
	f := lifecycleFrom(t, "2026-11-14")
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	block(t, f, 13, at(t, "2026-11-16T08:00:00Z"))
	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	return gs
}

// Export then import gives identical state, snapshots and distributions
// included, and the imported chain carries on.
func TestGenesisRoundTripWithLifecycle(t *testing.T) {
	gs := exportedAfterTwoDays(t)
	require.Len(t, gs.Snapshots, 2)
	require.Len(t, gs.Distributions, 4)
	require.NotNil(t, gs.LastBlock)
	require.NoError(t, gs.Validate())

	g := keepertest.NewFixture(t)
	tscRules(g)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)

	// A WAITING date round-trips too.
	waiting := exportedAfterTwoDays(t)
	waiting.Distributions[1] = types.Distribution{DistributionType: "network", Day: day(t, "2026-11-15"), Status: types.StatusWaiting,
		Allocation: waiting.Distributions[1].Allocation, Summary: waiting.Distributions[1].Summary, AmountPaid: math.ZeroInt()}
	require.NoError(t, waiting.Validate())
	h := keepertest.NewFixture(t)
	tscRules(h)
	require.NoError(t, h.Keeper.InitGenesis(h.Ctx, waiting))
	again, err = h.Keeper.ExportGenesis(h.Ctx)
	require.NoError(t, err)
	require.Equal(t, waiting, again)

	// The imported chain carries on: the next midnight records 11-16 with
	// the exported last block, and the imported WAITING date opens.
	block(t, g, 14, at(t, "2026-11-17T00:00:02Z"))
	require.Equal(t, int64(13), snapshotOf(t, g, "2026-11-16").SnapshotHeight)
	block(t, h, 14, at(t, "2026-11-17T00:00:02Z"))
	require.Equal(t, types.StatusVoting, distributionOf(t, h, "network", "2026-11-15").Status)
}

// Every stored field round-trips, the pause fields and both sequences
// included.
func TestGenesisRoundTripPauseAndSequences(t *testing.T) {
	gs := exportedAfterTwoDays(t)
	s := &gs.TypeStates[1]
	s.Paused, s.PausedFromDay, s.PausedAt, s.PausedBy, s.PauseReason = true, day(t, "2026-11-15"),
		at(t, "2026-11-15T09:30:00Z"), sample.AccAddress(), "investigating"
	gs.GrantSeq, gs.ChallengeSeq = 7, 42
	require.NoError(t, gs.Validate())

	g := keepertest.NewFixture(t)
	tscRules(g)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
	require.True(t, again.TypeStates[1].Paused)
	require.Equal(t, uint64(7), again.GrantSeq)
	require.Equal(t, uint64(42), again.ChallengeSeq)
}

// A chain restarted from an export starts again at height 1. Its stored
// heights are then above its last block's and refer to the earlier chain,
// and the first snapshot after the restart is lower than the ones before.
// Its export still validates and imports.
func TestGenesisAfterRestartAtLowerHeight(t *testing.T) {
	gs := exportedAfterTwoDays(t) // last block 13
	g := keepertest.NewFixture(t)
	tscRules(g)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	block(t, g, 1, at(t, "2026-11-16T09:00:00Z"))
	block(t, g, 2, at(t, "2026-11-17T00:00:05Z"))
	require.Equal(t, int64(1), snapshotOf(t, g, "2026-11-16").SnapshotHeight)
	require.Equal(t, int64(11), snapshotOf(t, g, "2026-11-15").SnapshotHeight)
	require.Equal(t, int64(12), distributionOf(t, g, "network", "2026-11-15").OpenedHeight)

	out, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, int64(2), out.LastBlock.Height)
	require.NoError(t, out.Validate())
	h := keepertest.NewFixture(t)
	tscRules(h)
	require.NoError(t, h.Keeper.InitGenesis(h.Ctx, out))
	again, err := h.Keeper.ExportGenesis(h.Ctx)
	require.NoError(t, err)
	require.Equal(t, out, again)
}

// One case per genesis rule for the type states, block state, snapshots and
// distributions, each asserting the rule's own message, so a case that some
// other rule also rejects cannot pass when its own rule is broken. The
// exported state has network and staking from 2026-11-14, last_snapshot_day
// 2026-11-15 and last_block 13 at 2026-11-16T08:00; the distributions are
// network 11-14 and 11-15, then staking 11-14 and 11-15, all VOTING.
func TestGenesisLifecycleValidation(t *testing.T) {
	limit := func(gs *types.GenesisState, ls ...types.RewardTypeLimitAmount) {
		gs.Distributions[0].RewardTypeLimits = ls
	}
	without := func(gs *types.GenesisState, typ string, dates ...string) {
		var kept []types.Distribution
		for _, d := range gs.Distributions {
			drop := false
			for _, date := range dates {
				drop = drop || (d.DistributionType == typ && d.Day == day(t, date))
			}
			if !drop {
				kept = append(kept, d)
			}
		}
		gs.Distributions = kept
	}
	paused := func(gs *types.GenesisState) *types.TypeState {
		s := &gs.TypeStates[0]
		s.Paused, s.PausedFromDay, s.PausedAt, s.PausedBy, s.PauseReason = true, day(t, "2026-11-15"), at(t, "2026-11-15T00:00:00Z"), sample.AccAddress(), "r"
		return s
	}
	set := at(t, "2026-11-15T12:00:00Z")
	for name, c := range map[string]struct {
		mutate func(gs *types.GenesisState)
		want   string
	}{
		"last_snapshot_day without last_block": {func(gs *types.GenesisState) { gs.LastBlock = nil }, "last_snapshot_day needs last_block"},
		"last_block without last_snapshot_day": {func(gs *types.GenesisState) { gs.LastSnapshotDay = nil }, "last_block needs last_snapshot_day"},
		// Moving last_block, not last_snapshot_day, so the snapshots and
		// distributions still end at last_snapshot_day.
		"last_snapshot_day not the day before last_block's": {func(gs *types.GenesisState) { gs.LastBlock.Time = at(t, "2026-11-18T08:00:00Z") },
			"is not the day before last_block's day"},
		"last_block height 0": {func(gs *types.GenesisState) { gs.LastBlock.Height = 0 }, "last_block height 0 must be at least 1"},
		"snapshots need last_snapshot_day": {func(gs *types.GenesisState) { gs.LastBlock, gs.LastSnapshotDay = nil, nil },
			"snapshots need last_snapshot_day"},
		"snapshot days not consecutive": {func(gs *types.GenesisState) {
			s := &gs.Snapshots[0]
			s.Day, s.Date, s.SnapshotTime = day(t, "2026-11-13"), "2026-11-13", at(t, "2026-11-13T10:00:00Z")
		}, "snapshot days must be consecutive"},
		"last snapshot not last_snapshot_day": {func(gs *types.GenesisState) { gs.Snapshots = gs.Snapshots[:1] }, "the last snapshot is for day"},
		"snapshot date wrong":                 {func(gs *types.GenesisState) { gs.Snapshots[0].Date = "2026-11-13" }, `has date "2026-11-13"`},
		"snapshot height 0":                   {func(gs *types.GenesisState) { gs.Snapshots[1].SnapshotHeight = 0 }, "has height 0, less than 1"},
		"snapshot time going back": {func(gs *types.GenesisState) { gs.Snapshots[1].SnapshotTime = at(t, "2026-11-14T09:00:00Z") },
			"goes back in time"},
		"snapshot after its day ended": {func(gs *types.GenesisState) { gs.Snapshots[1].SnapshotTime = at(t, "2026-11-16T00:00:00Z") },
			"was taken after the day ended"},
		"last_finalized_day not the day before start_day": {func(gs *types.GenesisState) { gs.TypeStates[0].LastFinalizedDay++ },
			"has last_finalized_day"},
		"pause fields on a type not paused": {func(gs *types.GenesisState) { gs.TypeStates[0].PauseReason = "x" },
			"carries pause fields but is not paused"},
		"paused with no paused_by": {func(gs *types.GenesisState) { paused(gs).PausedBy = "" }, "invalid paused_by address"},
		"paused with no paused_at": {func(gs *types.GenesisState) { paused(gs).PausedAt = time.Time{} }, "is paused with no paused_at"},
		"pause_reason over the ceiling": {func(gs *types.GenesisState) {
			paused(gs).PauseReason = strings.Repeat("x", types.MaxReasonBytesCeiling+1)
		}, "pause_reason is 4097 bytes, more than 4096"},
		"reward type of an unknown distribution type": {func(gs *types.GenesisState) {
			gs.RewardTypes = []types.RewardType{{Id: "other.node", DistributionType: "other", Enabled: true, ClaimRule: noneRule()}}
		}, `reward type "other.node" names "other"`},
		"distribution of an unknown type": {func(gs *types.GenesisState) { gs.Distributions[0].DistributionType = "other" },
			`distribution for type "other"`},
		"distribution listed twice": {func(gs *types.GenesisState) { gs.Distributions = append(gs.Distributions, gs.Distributions[0]) },
			"distribution network 2026-11-14 listed twice"},
		"distribution before start day": {func(gs *types.GenesisState) {
			gs.DistributionTypes[0].StartDay = day(t, "2026-11-15")
			gs.TypeStates[0].LastFinalizedDay = day(t, "2026-11-14")
		}, "day is before the type's start day"},
		"distribution with no snapshot": {func(gs *types.GenesisState) { gs.Distributions[1].Day = day(t, "2026-11-16") },
			"no snapshot record for its day"},
		"distribution APPROVED without its approval": {func(gs *types.GenesisState) { gs.Distributions[0].Status = types.StatusApproved },
			"approved_height 0 is less than 1"},
		"distribution STALE": {func(gs *types.GenesisState) { gs.Distributions[0].Status = types.StatusStale },
			"only WAITING, VOTING and APPROVED distributions can be imported"},
		"WAITING with opening fields": {func(gs *types.GenesisState) { gs.Distributions[0].Status = types.StatusWaiting },
			"a WAITING distribution has round 0 and no opening fields"},
		"WAITING at round 1": {func(gs *types.GenesisState) {
			d := &gs.Distributions[0]
			d.Status, d.OpenedHeight, d.OpenedTime, d.ApproveAfter = types.StatusWaiting, 0, time.Time{}, time.Time{}
		}, "a WAITING distribution has round 0 and no opening fields"},
		"VOTING at round 0": {func(gs *types.GenesisState) { gs.Distributions[0].Round = 0 }, "has round 1 until reset exists, got 0"},
		"VOTING at round 2": {func(gs *types.GenesisState) { gs.Distributions[0].Round = 2 }, "has round 1 until reset exists, got 2"},
		"VOTING opened_height 0": {func(gs *types.GenesisState) { gs.Distributions[0].OpenedHeight = 0 },
			"opened_height 0 is less than 1"},
		"VOTING opened before its day ended": {func(gs *types.GenesisState) { gs.Distributions[0].OpenedTime = at(t, "2026-11-14T23:00:00Z") },
			"opened_time is before its day ended or after last_block"},
		"VOTING opened after last_block": {func(gs *types.GenesisState) { gs.Distributions[0].OpenedTime = at(t, "2026-11-16T09:00:00Z") },
			"opened_time is before its day ended or after last_block"},
		"VOTING with no approve_after": {func(gs *types.GenesisState) { gs.Distributions[0].ApproveAfter = time.Time{} },
			"approve_after is before its day ended"},
		"negative allocation": {func(gs *types.GenesisState) { gs.Distributions[0].Allocation = math.NewInt(-1) }, "allocation must be >= 0"},

		// Reward-type limits: the id and name rules of the network's rules,
		// and each amount within the allocation.
		"reward-type limit over the allocation": {func(gs *types.GenesisState) {
			limit(gs, types.RewardTypeLimitAmount{Id: "x", Amount: gs.Distributions[0].Allocation.AddRaw(1), RewardTypes: []string{"network.a"}})
		}, `reward-type limit "x" must be from 0 to the allocation`},
		"reward-type limit with an empty id": {func(gs *types.GenesisState) {
			limit(gs, types.RewardTypeLimitAmount{Amount: math.ZeroInt(), RewardTypes: []string{"network.a"}})
		}, "reward-type limit with an empty id"},
		"reward-type limit id too long": {func(gs *types.GenesisState) {
			limit(gs, types.RewardTypeLimitAmount{Id: strings.Repeat("x", types.MaxNameBytes+1), Amount: math.ZeroInt(), RewardTypes: []string{"network.a"}})
		}, "reward-type limit id is 65 bytes"},
		"reward-type limit ids repeated": {func(gs *types.GenesisState) {
			limit(gs, types.RewardTypeLimitAmount{Id: "x", Amount: math.ZeroInt(), RewardTypes: []string{"network.a"}},
				types.RewardTypeLimitAmount{Id: "x", Amount: math.ZeroInt(), RewardTypes: []string{"network.b"}})
		}, `reward-type limit "x" listed twice`},
		"reward-type limit naming no reward type": {func(gs *types.GenesisState) {
			limit(gs, types.RewardTypeLimitAmount{Id: "x", Amount: math.ZeroInt()})
		}, `reward-type limit "x" names no reward types`},
		"reward-type limit naming an invalid reward type": {func(gs *types.GenesisState) {
			limit(gs, types.RewardTypeLimitAmount{Id: "x", Amount: math.ZeroInt(), RewardTypes: []string{"Not Valid"}})
		}, `id "Not Valid" does not match`},
		"reward type in two limits": {func(gs *types.GenesisState) {
			limit(gs, types.RewardTypeLimitAmount{Id: "x", Amount: math.ZeroInt(), RewardTypes: []string{"network.a"}},
				types.RewardTypeLimitAmount{Id: "y", Amount: math.ZeroInt(), RewardTypes: []string{"network.a"}})
		}, `reward type "network.a" is in limits "x" and "y"`},
		"reward type twice in one limit": {func(gs *types.GenesisState) {
			limit(gs, types.RewardTypeLimitAmount{Id: "x", Amount: math.ZeroInt(), RewardTypes: []string{"network.a", "network.a"}})
		}, `reward type "network.a" is in limits "x" and "x"`},
		"too many reward-type limits": {func(gs *types.GenesisState) {
			var ls []types.RewardTypeLimitAmount
			for i := 0; i <= types.MaxRewardTypeLimits; i++ {
				ls = append(ls, types.RewardTypeLimitAmount{Id: fmt.Sprint(i), Amount: math.ZeroInt(), RewardTypes: []string{fmt.Sprintf("network.%d", i)}})
			}
			limit(gs, ls...)
		}, "33 reward-type limits, more than 32"},
		"too many reward types in a limit": {func(gs *types.GenesisState) {
			var rts []string
			for i := 0; i <= types.MaxRewardTypesPerLimit; i++ {
				rts = append(rts, fmt.Sprintf("network.%d", i))
			}
			limit(gs, types.RewardTypeLimitAmount{Id: "x", Amount: math.ZeroInt(), RewardTypes: rts})
		}, `reward-type limit "x" names 33 reward types, more than 32`},

		// Fields only a later stage sets.
		"summary reward_count":      {func(gs *types.GenesisState) { gs.Distributions[0].Summary.RewardCount = 1 }, "carries summary fields"},
		"summary extra_leaf_count":  {func(gs *types.GenesisState) { gs.Distributions[0].Summary.ExtraLeafCount = 1 }, "carries summary fields"},
		"summary total_amount":      {func(gs *types.GenesisState) { gs.Distributions[0].Summary.TotalAmount = math.OneInt() }, "carries summary fields"},
		"summary algorithm_version": {func(gs *types.GenesisState) { gs.Distributions[0].Summary.AlgorithmVersion = 1 }, "carries summary fields"},
		"summary snapshot_height":   {func(gs *types.GenesisState) { gs.Distributions[0].Summary.SnapshotHeight = 1 }, "carries summary fields"},
		"summary input_hash":        {func(gs *types.GenesisState) { gs.Distributions[0].Summary.InputHash = []byte{1} }, "carries summary fields"},
		"summary reward_type_totals": {func(gs *types.GenesisState) {
			gs.Distributions[0].Summary.RewardTypeTotals = []types.RewardTypeAmount{{RewardType: "network.a", Amount: math.ZeroInt()}}
		}, "carries summary fields"},
		"root":              {func(gs *types.GenesisState) { gs.Distributions[0].Root = make([]byte, 32) }, "carries approval fields"},
		"summary_root":      {func(gs *types.GenesisState) { gs.Distributions[0].SummaryRoot = make([]byte, 32) }, "carries approval fields"},
		"rewards_root":      {func(gs *types.GenesisState) { gs.Distributions[0].RewardsRoot = make([]byte, 32) }, "carries approval fields"},
		"approved_height":   {func(gs *types.GenesisState) { gs.Distributions[0].ApprovedHeight = 1 }, "carries approval fields"},
		"approved_time":     {func(gs *types.GenesisState) { gs.Distributions[0].ApprovedTime = set }, "carries approval fields"},
		"open challenges":   {func(gs *types.GenesisState) { gs.Distributions[0].OpenChallengeCount = 1 }, "carries challenge fields"},
		"stale causes":      {func(gs *types.GenesisState) { gs.Distributions[0].StaleCauseChallengeIds = []uint64{1} }, "carries challenge fields"},
		"challenge_ends_at": {func(gs *types.GenesisState) { gs.Distributions[0].ChallengeEndsAt = set }, "carries approval fields"},
		"min_challenge_end": {func(gs *types.GenesisState) { gs.Distributions[0].MinChallengeEnd = set }, "carries challenge fields"},
		"finalized_height":  {func(gs *types.GenesisState) { gs.Distributions[0].FinalizedHeight = 1 }, "carries finalization or claim fields"},
		"finalized_time":    {func(gs *types.GenesisState) { gs.Distributions[0].FinalizedTime = set }, "carries finalization or claim fields"},
		"closed_height":     {func(gs *types.GenesisState) { gs.Distributions[0].ClosedHeight = 1 }, "carries finalization or claim fields"},
		"closed_time":       {func(gs *types.GenesisState) { gs.Distributions[0].ClosedTime = set }, "carries finalization or claim fields"},
		"claims_paid":       {func(gs *types.GenesisState) { gs.Distributions[0].ClaimsPaid = 1 }, "carries finalization or claim fields"},
		"amount_paid":       {func(gs *types.GenesisState) { gs.Distributions[0].AmountPaid = math.OneInt() }, "carries finalization or claim fields"},

		// Each type's dates run unbroken from its start day, through
		// last_snapshot_day while it is enabled.
		"enabled type with no dates": {func(gs *types.GenesisState) { without(gs, "network", "2026-11-14", "2026-11-15") },
			`enabled distribution type "network" has 0 distributions`},
		"enabled type with a hole": {func(gs *types.GenesisState) { without(gs, "network", "2026-11-14") },
			`distribution type "network" has no distribution for 2026-11-14 but has later ones`},
		"enabled type short of last_snapshot_day": {func(gs *types.GenesisState) { without(gs, "network", "2026-11-15") },
			`enabled distribution type "network" has 1 distributions`},
		"disabled type with a hole": {func(gs *types.GenesisState) {
			gs.DistributionTypes[0].Enabled = false
			without(gs, "network", "2026-11-14")
		}, `distribution type "network" has no distribution for 2026-11-14 but has later ones`},

		"type start day not covered by a version": {func(gs *types.GenesisState) { gs.AlgorithmVersions[0].ActivationDay = day(t, "2026-11-15") },
			`no algorithm version covers distribution type "network"`},
	} {
		gs := exportedAfterTwoDays(t)
		c.mutate(gs)
		require.ErrorContains(t, gs.Validate(), c.want, name)
	}

	for name, mutate := range map[string]func(gs *types.GenesisState){
		// A paused type with its fields set, its reason longer than the
		// current max_reason_bytes, which may have been lowered after the
		// pause.
		"paused, reason over the current setting": func(gs *types.GenesisState) {
			paused(gs).PauseReason = strings.Repeat("x", 100)
			gs.Params.MaxReasonBytes = 32
		},
		// A disabled type's dates may stop before last_snapshot_day, or
		// never begin.
		"disabled type stopped early": func(gs *types.GenesisState) {
			gs.DistributionTypes[0].Enabled = false
			without(gs, "network", "2026-11-15")
		},
		"disabled type with no dates": func(gs *types.GenesisState) {
			gs.DistributionTypes[0].Enabled = false
			without(gs, "network", "2026-11-14", "2026-11-15")
		},
		// A type whose start day has not been recorded has no dates.
		"type starting after last_snapshot_day": func(gs *types.GenesisState) {
			gs.DistributionTypes = append(gs.DistributionTypes, types.DistributionType{Id: "later", StartDay: day(t, "2026-11-16"), Enabled: true})
			gs.TypeStates = append(gs.TypeStates, types.TypeState{DistributionType: "later", LastFinalizedDay: day(t, "2026-11-15")})
		},
		// Stored heights above last_block's: after a restart from an
		// export they refer to the earlier chain.
		"heights from an earlier chain": func(gs *types.GenesisState) {
			gs.LastBlock.Height = 2
			gs.Snapshots[0].SnapshotHeight, gs.Snapshots[1].SnapshotHeight = 900, 5
			gs.Distributions[0].OpenedHeight = 901
		},
	} {
		gs := exportedAfterTwoDays(t)
		mutate(gs)
		require.NoError(t, gs.Validate(), name)
	}
}

// The registry is bounded in genesis as in messages.
func TestGenesisTypeMaximum(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	var ts []types.DistributionType
	for i := 0; i <= types.MaxDistributionTypes; i++ {
		ts = append(ts, distType(fmt.Sprintf("t%d", i)))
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
		dt := tscType(t, "network")
		dt.StartDay = day(t, start)
		withTypes(gs, dt)
		return gs
	}
	genesisTime := at(t, "2026-11-14T15:00:00Z")
	f := keepertest.NewFixture(t)
	tscRules(f)
	f.Ctx = f.Ctx.WithBlockTime(genesisTime)
	require.ErrorIs(t, f.Keeper.InitGenesis(f.Ctx, mk("2026-11-13")), types.ErrInvalidDistributionType)

	g := keepertest.NewFixture(t)
	tscRules(g)
	g.Ctx = g.Ctx.WithBlockTime(genesisTime)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, mk("2026-11-14")))
	// Block 1 has the genesis time; the start day is created at its end.
	block(t, g, 1, genesisTime)
	block(t, g, 2, genesisTime.Add(9*time.Hour+time.Second))
	require.Equal(t, types.StatusVoting, distributionOf(t, g, "network", "2026-11-14").Status)
}
