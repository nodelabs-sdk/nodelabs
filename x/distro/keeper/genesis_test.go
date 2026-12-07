package keeper_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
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

	g := typedFixture(t, "2026-11-14")
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)

	// A WAITING date round-trips too.
	waiting := exportedAfterTwoDays(t)
	waiting.Distributions[1] = types.Distribution{DistributionType: "network", Day: day(t, "2026-11-15"), Status: types.StatusWaiting,
		Allocation: waiting.Distributions[1].Allocation, Summary: waiting.Distributions[1].Summary, AmountPaid: math.ZeroInt()}
	require.NoError(t, waiting.Validate())
	h := typedFixture(t, "2026-11-14")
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

// Every stored field round-trips, the pause, the trusted members and both
// sequences included.
func TestGenesisRoundTripPauseAndSequences(t *testing.T) {
	gs := exportedAfterTwoDays(t)
	gs.TypeStates[1].Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-15"), UpdatedHeight: 12,
		UpdatedTime: at(t, "2026-11-15T09:30:00Z"), UpdatedBy: sample.AccAddress(), Reason: "investigating"}
	gs.TrustedMembers = []string{sample.AccAddress(), sample.AccAddress()}
	sort.Strings(gs.TrustedMembers)
	gs.GrantSeq, gs.ChallengeSeq = 7, 42
	require.NoError(t, gs.Validate())

	g := typedFixture(t, "2026-11-14")
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
	require.NotNil(t, again.TypeStates[1].Pause)
	require.Len(t, again.TrustedMembers, 2)
	require.Equal(t, uint64(7), again.GrantSeq)
	require.Equal(t, uint64(42), again.ChallengeSeq)
}

// A chain restarted from an export starts again at height 1. Its stored
// heights are then above its last block's and refer to the earlier chain,
// and the first snapshot after the restart is lower than the ones before.
// Its export still validates and imports.
func TestGenesisAfterRestartAtLowerHeight(t *testing.T) {
	gs := exportedAfterTwoDays(t) // last block 13
	g := typedFixture(t, "2026-11-14")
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
	h := typedFixture(t, "2026-11-14")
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
	paused := func(gs *types.GenesisState) *types.DistributionTypePause {
		s := &gs.TypeStates[0]
		s.Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-15"), UpdatedHeight: 12, UpdatedTime: at(t, "2026-11-15T00:00:00Z"),
			UpdatedBy: sample.AccAddress(), Reason: "r"}
		return s.Pause
	}
	defs := lifecycleDefs(t, "2026-11-14")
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
		"paused with no updated_by":   {func(gs *types.GenesisState) { paused(gs).UpdatedBy = "" }, "pause.updated_by"},
		"paused with no updated_time": {func(gs *types.GenesisState) { paused(gs).UpdatedTime = time.Time{} }, "is paused with no updated_time"},
		"pause reason over the ceiling": {func(gs *types.GenesisState) {
			paused(gs).Reason = strings.Repeat("x", types.MaxReasonBytesCeiling+1)
		}, "pause reason is 4097 bytes, more than 4096"},
		"type state listed twice": {func(gs *types.GenesisState) { gs.TypeStates = append(gs.TypeStates, gs.TypeStates[0]) },
			`type state for "network" listed twice`},
		"type state of a type not in code": {func(gs *types.GenesisState) {
			gs.TypeStates = append(gs.TypeStates, types.DistributionTypeState{DistributionType: "other", LastFinalizedDay: 1})
		}, `type state for "other": the type is not defined in code`},
		"distribution of a type not in code": {func(gs *types.GenesisState) { gs.Distributions[0].DistributionType = "other" },
			`distribution for type "other": the type is not defined in code`},
		"trusted member repeated": {func(gs *types.GenesisState) {
			m := sample.AccAddress()
			gs.TrustedMembers = []string{m, m}
		}, "listed twice"},
		"trusted member not an address": {func(gs *types.GenesisState) { gs.TrustedMembers = []string{"nope"} }, "trusted_members"},
		"grant scope not a type in code": {func(gs *types.GenesisState) {
			gs.Grants = []accesstypes.Grant{{Grantee: sample.AccAddress(), Action: types.ActionDistributionReset, Scope: "other"}}
		}, `must name a distribution type defined in code, got "other"`},
		"distribution listed twice": {func(gs *types.GenesisState) { gs.Distributions = append(gs.Distributions, gs.Distributions[0]) },
			"distribution network 2026-11-14 listed twice"},
		"distribution before start day": {func(gs *types.GenesisState) {
			d := gs.Distributions[0]
			d.Day = day(t, "2026-11-13")
			gs.Distributions = append([]types.Distribution{d}, gs.Distributions...)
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
		// last_snapshot_day or its last date.
		"type with no dates": {func(gs *types.GenesisState) { without(gs, "network", "2026-11-14", "2026-11-15") },
			`distribution type "network" has 0 distributions`},
		"type missing its first date": {func(gs *types.GenesisState) { without(gs, "network", "2026-11-14") },
			`distribution type "network" starts on 2026-11-14 in code, but its first distribution is for 2026-11-15`},
		"type short of last_snapshot_day": {func(gs *types.GenesisState) { without(gs, "network", "2026-11-15") },
			`distribution type "network" has 1 distributions`},

		"type start day not covered by a version": {func(gs *types.GenesisState) { gs.AlgorithmVersions[0].ActivationDay = day(t, "2026-11-15") },
			`no algorithm version covers distribution type "network"`},
	} {
		gs := exportedAfterTwoDays(t)
		c.mutate(gs)
		require.ErrorContains(t, gs.ValidateWithTypes(defs), c.want, name)
	}

	// Cases that change the definitions too.
	for name, c := range map[string]struct {
		mutate func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType
		want   string
	}{
		"type at its last date missing it": {func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			ts[0].EndDay = day(t, "2026-11-15")
			without(gs, "network", "2026-11-15")
			return ts
		}, `distribution type "network" has 1 distributions; it needs one for each day from its start day 2026-11-14 to 2026-11-15`},
		"last date before the newest distribution": {func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			ts[0].EndDay = day(t, "2026-11-14")
			return ts
		}, "before its newest distribution"},
		"start day moved": {func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			ts[0].StartDay = day(t, "2026-11-13")
			gs.TypeStates[0].LastFinalizedDay = day(t, "2026-11-12")
			return ts
		}, `distribution type "network" starts on 2026-11-13 in code, but its first distribution is for 2026-11-14`},
		"type with state missing from code": {func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			return ts[1:]
		}, `type state for "network": the type is not defined in code`},
	} {
		gs := exportedAfterTwoDays(t)
		ts := c.mutate(gs, lifecycleTypes(t, "2026-11-14"))
		d, err := types.NewTypeDefinitions(ts)
		require.NoError(t, err, name)
		require.ErrorContains(t, gs.ValidateWithTypes(d), c.want, name)
	}

	for name, mutate := range map[string]func(gs *types.GenesisState){
		// A paused type with its fields set, its reason longer than the
		// current max_reason_bytes, which may have been lowered after the
		// pause.
		"paused, reason over the current setting": func(gs *types.GenesisState) {
			paused(gs).Reason = strings.Repeat("x", int(types.DefaultConfig().Limits.MaxReasonBytes)+1)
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
		require.NoError(t, gs.ValidateWithTypes(defs), name)
	}

	for name, mutate := range map[string]func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType{
		// A type whose last date has passed stops on it.
		"type stopped at its last date": func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			ts[0].EndDay = day(t, "2026-11-14")
			without(gs, "network", "2026-11-15")
			return ts
		},
		// A type whose start day has not been recorded has no dates, and
		// needs no state record: InitGenesis creates it.
		"type starting after last_snapshot_day": func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			return append(ts, types.DistributionType{Id: "later", StartDay: day(t, "2026-11-16")})
		},
		"type starting after last_snapshot_day, with its state": func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			gs.TypeStates = append(gs.TypeStates, types.DistributionTypeState{DistributionType: "later", LastFinalizedDay: day(t, "2026-11-15")})
			return append(ts, types.DistributionType{Id: "later", StartDay: day(t, "2026-11-16")})
		},
	} {
		gs := exportedAfterTwoDays(t)
		ts := mutate(gs, lifecycleTypes(t, "2026-11-14"))
		d, err := types.NewTypeDefinitions(ts)
		require.NoError(t, err, name)
		require.NoError(t, gs.ValidateWithTypes(d), name)
	}
}

// Type states are bounded in genesis as types are in code.
func TestGenesisTypeMaximum(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	for i := 0; i <= types.MaxDistributionTypes; i++ {
		gs.TypeStates = append(gs.TypeStates, types.DistributionTypeState{DistributionType: fmt.Sprintf("t%d", i), LastFinalizedDay: 20499})
	}
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidTypeConfig)
	gs.TypeStates = gs.TypeStates[:types.MaxDistributionTypes]
	require.NoError(t, gs.Validate())
}

// A genesis that has not run a block cannot carry a type whose start day
// the first block will treat as past: that day would never be created.
func TestInitGenesisStartDayAgainstBlockTime(t *testing.T) {
	mk := func(f *keepertest.Fixture, start string) *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		gs.EmissionSettings.BaseDecimals = 18
		gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, ActivationDay: day(t, "2026-10-01")}}
		dt := tscType(t, "network")
		dt.StartDay = day(t, start)
		f.SetTypes(dt)
		return gs
	}
	genesisTime := at(t, "2026-11-14T15:00:00Z")
	f := keepertest.NewFixture(t)
	tscRules(f)
	f.Ctx = f.Ctx.WithBlockTime(genesisTime)
	err := f.Keeper.InitGenesis(f.Ctx, mk(f, "2026-11-13"))
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, "the last day before the first block")

	g := keepertest.NewFixture(t)
	tscRules(g)
	g.Ctx = g.Ctx.WithBlockTime(genesisTime)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, mk(g, "2026-11-14")))
	// Block 1 has the genesis time; the start day is created at its end.
	block(t, g, 1, genesisTime)
	block(t, g, 2, genesisTime.Add(9*time.Hour+time.Second))
	require.Equal(t, types.StatusVoting, distributionOf(t, g, "network", "2026-11-14").Status)
}

// A genesis that has run blocks, imported by code that defines a type it
// has no state for: the type must start after last_snapshot_day (here
// 2026-11-15), as at the first block after a restart. Genesis validation
// and InitGenesis refuse it otherwise; a later start is imported and gets
// its state record.
func TestGenesisNewTypeStartsAfterLastSnapshotDay(t *testing.T) {
	for start, want := range map[string]string{
		"2026-11-15": `distribution type "extra" is new in code and starts on 2026-11-15, not after 2026-11-15`,
		"2026-11-16": "",
	} {
		t.Run(start, func(t *testing.T) {
			gs := exportedAfterTwoDays(t)
			g := typedFixture(t, "2026-11-14")
			addExtra(t, g, start)
			err := gs.ValidateWithTypes(g.Keeper.TypeDefinitions())
			if want == "" {
				require.NoError(t, err)
				require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
				s, err := g.Keeper.DistributionTypeStates.Get(g.Ctx, "extra")
				require.NoError(t, err)
				require.Equal(t, day(t, start)-1, s.LastFinalizedDay)
				return
			}
			require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
			require.ErrorContains(t, err, want)
			require.ErrorContains(t, g.Keeper.InitGenesis(g.Ctx, gs), want)
		})
	}
}
