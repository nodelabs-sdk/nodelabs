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
	require.Len(t, gs.DistributionRounds, 4)
	require.NoError(t, gs.Validate())

	g := typedFixture(t, "2026-11-14")
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)

	// A WAITING date round-trips too.
	waiting := exportedAfterTwoDays(t)
	waiting.Distributions[1] = types.Distribution{DistributionType: "network", Day: day(t, "2026-11-15"), Status: types.StatusWaiting,
		Allocation: waiting.Distributions[1].Allocation, Summary: waiting.Distributions[1].Summary, AmountClaimed: math.ZeroInt()}
	waiting.DistributionRounds = append(waiting.DistributionRounds[:1], waiting.DistributionRounds[2:]...)
	require.NoError(t, waiting.Validate())
	h := typedFixture(t, "2026-11-14")
	require.NoError(t, h.Keeper.InitGenesis(h.Ctx, waiting))
	again, err = h.Keeper.ExportGenesis(h.Ctx)
	require.NoError(t, err)
	require.Equal(t, waiting, again)

	// The imported chain carries on: the next midnight records 11-16 at the
	// previous block, and the imported WAITING date opens.
	block(t, g, 14, at(t, "2026-11-17T00:00:02Z"))
	require.Equal(t, int64(13), snapshotOf(t, g, "2026-11-16").Height)
	block(t, h, 14, at(t, "2026-11-17T00:00:02Z"))
	require.Equal(t, types.StatusVoting, distributionOf(t, h, "network", "2026-11-15").Status)
}

// Every stored field round-trips, the pause, the trusted members and the
// challenge sequence included.
func TestGenesisRoundTripPauseAndSequences(t *testing.T) {
	gs := exportedAfterTwoDays(t)
	gs.TypeStates[1].Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-15"), UpdatedHeight: 12,
		UpdatedTime: at(t, "2026-11-15T09:30:00Z"), UpdatedBy: sample.AccAddress(), Reason: "investigating"}
	gs.TrustedMembers = []string{sample.AccAddress(), sample.AccAddress()}
	sort.Strings(gs.TrustedMembers)
	gs.ChallengeSeq = 42
	require.NoError(t, gs.Validate())

	g := typedFixture(t, "2026-11-14")
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
	require.NotNil(t, again.TypeStates[1].Pause)
	require.Len(t, again.TrustedMembers, 2)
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
	require.Equal(t, int64(1), snapshotOf(t, g, "2026-11-16").Height)
	require.Equal(t, int64(11), snapshotOf(t, g, "2026-11-15").Height)
	require.Equal(t, int64(12), roundOf(t, g, "network", "2026-11-15", 1).OpenedHeight)

	out, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.NoError(t, out.Validate())
	h := typedFixture(t, "2026-11-14")
	require.NoError(t, h.Keeper.InitGenesis(h.Ctx, out))
	again, err := h.Keeper.ExportGenesis(h.Ctx)
	require.NoError(t, err)
	require.Equal(t, out, again)
}

// One case per genesis rule for the type states, snapshots, distributions
// and round records, each asserting the rule's own message, so a case that
// some other rule also rejects cannot pass when its own rule is broken. The
// exported state has network and staking from 2026-11-14 and snapshots for
// 2026-11-14 and 15; the distributions are network 11-14 and 11-15, then
// staking 11-14 and 11-15, all VOTING, each with its round 1 record, in the
// same order.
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
		var rounds []types.DistributionRound
		for _, r := range gs.DistributionRounds {
			drop := false
			for _, date := range dates {
				drop = drop || (r.DistributionType == typ && r.Day == day(t, date))
			}
			if !drop {
				rounds = append(rounds, r)
			}
		}
		gs.DistributionRounds = rounds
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
		"snapshot dates with a gap": {func(gs *types.GenesisState) { gs.Snapshots[0].Day = day(t, "2026-11-13") },
			"snapshot dates must run without a gap"},
		"snapshot height negative": {func(gs *types.GenesisState) { gs.Snapshots[1].Height = -1 }, "has height -1, less than 0"},
		// With no distributions, so that the start-up rules on them pass
		// and the rule for a first date in the past is the one met.
		"type starting before the oldest snapshot": {func(gs *types.GenesisState) {
			gs.Snapshots = gs.Snapshots[1:]
			without(gs, "network", "2026-11-14", "2026-11-15")
			without(gs, "staking", "2026-11-14", "2026-11-15")
		}, `distribution type "network" starts on 2026-11-14, which has ended, and not every date from it to 2026-11-15 has a snapshot`},
		"last_finalized_day not the day before start_day": {func(gs *types.GenesisState) { gs.TypeStates[0].LastFinalizedDay++ },
			"has last_finalized_day"},
		"paused with no updated_by":   {func(gs *types.GenesisState) { paused(gs).UpdatedBy = "" }, "pause.updated_by"},
		"paused with no updated_time": {func(gs *types.GenesisState) { paused(gs).UpdatedTime = time.Time{} }, "is paused with no updated_height or updated_time"},
		"pause reason over the ceiling": {func(gs *types.GenesisState) {
			paused(gs).Reason = strings.Repeat("x", types.MaxReasonBytesCeiling+1)
		}, "pause reason is 4097 bytes, more than 4096"},
		"type state listed twice": {func(gs *types.GenesisState) { gs.TypeStates = append(gs.TypeStates, gs.TypeStates[0]) },
			`type state for "network" listed twice`},
		"type state of a type not in code": {func(gs *types.GenesisState) {
			gs.TypeStates = append(gs.TypeStates, types.DistributionTypeState{DistributionType: "other", StartDay: 2, LastFinalizedDay: 1, VotesPrunedDay: 1})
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
			"DISTRIBUTION_STATUS_VOTING after a STALE date"},
		"WAITING with next_tally_time": {func(gs *types.GenesisState) {
			d := &gs.Distributions[0]
			d.Status, d.Round = types.StatusWaiting, 0
		}, "a WAITING distribution has no next_tally_time"},
		"WAITING at round 1": {func(gs *types.GenesisState) {
			d := &gs.Distributions[0]
			d.Status, d.NextTallyTime = types.StatusWaiting, time.Time{}
		}, "round 1: an ended round was reset at a height of at least 1"},
		"VOTING at round 0": {func(gs *types.GenesisState) { gs.Distributions[0].Round = 0 }, "has opened, in round 1 or later, got round 0"},
		"VOTING at round 2": {func(gs *types.GenesisState) { gs.Distributions[0].Round = 2 }, "no round record for its round 2"},
		"VOTING with no round record": {func(gs *types.GenesisState) { gs.DistributionRounds = gs.DistributionRounds[1:] },
			"no round record for its round 1"},
		"VOTING opened_height 0": {func(gs *types.GenesisState) { gs.DistributionRounds[0].OpenedHeight = 0 },
			"round 1: opened at height 0, less than 1"},
		"VOTING opened before its day ended": {func(gs *types.GenesisState) {
			gs.DistributionRounds[0].OpenedTime = at(t, "2026-11-14T23:00:00Z")
		}, "round 1: opened before its day ended"},
		"VOTING with no next_tally_time": {func(gs *types.GenesisState) { gs.Distributions[0].NextTallyTime = time.Time{} },
			"next_tally_time is before its day ended"},
		"round record with reset fields": {func(gs *types.GenesisState) { gs.DistributionRounds[0].ResetHeight = 1 },
			"its current round's record carries reset fields"},
		"VOTING round record with approval fields": {func(gs *types.GenesisState) { gs.DistributionRounds[0].ApprovedHeight = 1 },
			"its round record carries approval fields, but it is DISTRIBUTION_STATUS_VOTING"},
		"round record listed twice": {func(gs *types.GenesisState) {
			gs.DistributionRounds = append(gs.DistributionRounds, gs.DistributionRounds[0])
		}, "round record network 2026-11-14 round 1 listed twice"},
		"round record of a round not current": {func(gs *types.GenesisState) {
			r := gs.DistributionRounds[0]
			r.Round = 2
			gs.DistributionRounds = append(gs.DistributionRounds, r)
		}, "round 2: the distribution is in round 1"},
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
		"summary reward_count":       {func(gs *types.GenesisState) { gs.Distributions[0].Summary.RewardCount = 1 }, "carries summary fields"},
		"summary summary_leaf_count": {func(gs *types.GenesisState) { gs.Distributions[0].Summary.SummaryLeafCount = 1 }, "carries summary fields"},
		"summary reward_total":       {func(gs *types.GenesisState) { gs.Distributions[0].Summary.RewardTotal = math.OneInt() }, "carries summary fields"},
		"summary algorithm_version":  {func(gs *types.GenesisState) { gs.Distributions[0].Summary.AlgorithmVersion = 1 }, "carries summary fields"},
		"summary snapshot_height":    {func(gs *types.GenesisState) { gs.Distributions[0].Summary.SnapshotHeight = 1 }, "carries summary fields"},
		"summary source_data_hash":   {func(gs *types.GenesisState) { gs.Distributions[0].Summary.SourceDataHash = []byte{1} }, "carries summary fields"},
		"summary reward_type_totals": {func(gs *types.GenesisState) {
			gs.Distributions[0].Summary.RewardTypeTotals = []types.RewardTypeAmount{{RewardType: "network.a", Amount: math.ZeroInt()}}
		}, "carries summary fields"},
		"summary_root":         {func(gs *types.GenesisState) { gs.Distributions[0].SummaryRoot = make([]byte, 32) }, "carries approval fields"},
		"rewards_root":         {func(gs *types.GenesisState) { gs.Distributions[0].RewardsRoot = make([]byte, 32) }, "carries approval fields"},
		"challenge_period_end": {func(gs *types.GenesisState) { gs.Distributions[0].ChallengePeriodEndTime = set }, "carries approval fields"},
		// A least end is allowed once voting has opened, not on a WAITING
		// date (challenge_test.go covers it on later dates).
		"min_challenge_period": {func(gs *types.GenesisState) {
			gs.Distributions[0].MinChallengePeriodEndTime = set
			gs.Distributions[0].Status = types.StatusWaiting
			gs.Distributions[0].Round, gs.Distributions[0].NextTallyTime = 0, time.Time{}
		}, "a WAITING distribution carries min_challenge_period_end_time"},
		"finalized_height": {func(gs *types.GenesisState) { gs.Distributions[0].FinalizedHeight = 1 }, "carries finalization fields"},
		"finalized_time":   {func(gs *types.GenesisState) { gs.Distributions[0].FinalizedTime = set }, "carries finalization fields"},
		"closed_height":    {func(gs *types.GenesisState) { gs.Distributions[0].ClosedHeight = 1 }, "carries finalization fields"},
		"closed_time":      {func(gs *types.GenesisState) { gs.Distributions[0].ClosedTime = set }, "carries finalization fields"},
		"leaves_claimed":   {func(gs *types.GenesisState) { gs.Distributions[0].LeavesClaimed = 1 }, "carries claim fields"},
		"amount_claimed":   {func(gs *types.GenesisState) { gs.Distributions[0].AmountClaimed = math.OneInt() }, "carries claim fields"},

		// Each type's dates run unbroken from its start day, through
		// the newest snapshot or its last date.
		"type with no dates": {func(gs *types.GenesisState) { without(gs, "network", "2026-11-14", "2026-11-15") },
			`distribution type "network" has 0 distributions`},
		"type missing its first date": {func(gs *types.GenesisState) { without(gs, "network", "2026-11-14") },
			`distribution type "network" starts on 2026-11-14 in code, but its first distribution is for 2026-11-15`},
		"type short of the newest snapshot": {func(gs *types.GenesisState) { without(gs, "network", "2026-11-15") },
			`distribution type "network" has 1 distributions`},

		"type start day not covered by a version": {func(gs *types.GenesisState) { gs.AlgorithmVersions[0].EffectiveDay = day(t, "2026-11-15") },
			`no algorithm version covers distribution type "network"`},
	} {
		gs := exportedAfterTwoDays(t)
		c.mutate(gs)
		require.ErrorContains(t, gs.ValidateWithTypes(defs), c.want, name)
	}

	// Cases that change the definitions too.
	// Without the definitions, the type states are the types known, and the
	// same rule is checked for them.
	{
		gs := exportedAfterTwoDays(t)
		gs.Snapshots = gs.Snapshots[1:]
		without(gs, "network", "2026-11-14")
		without(gs, "staking", "2026-11-14")
		require.ErrorContains(t, gs.Validate(), `distribution type "network" starts on 2026-11-14, before the oldest snapshot 2026-11-15`)
	}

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
			gs.TypeStates[0].StartDay = day(t, "2026-11-13")
			gs.TypeStates[0].LastFinalizedDay = day(t, "2026-11-12")
			gs.TypeStates[0].VotesPrunedDay = day(t, "2026-11-12")
			return ts
		}, `distribution type "network" starts on 2026-11-13 in code, but its first distribution is for 2026-11-14`},
		"type state's start day not the code's": {func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			ts[0].StartDay = day(t, "2026-11-13")
			return ts
		}, `type state for "network" has start_day 2026-11-14; the type starts on 2026-11-13 in code`},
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
		// Stored heights out of order: after a restart from an export
		// they refer to the earlier chain.
		"heights from an earlier chain": func(gs *types.GenesisState) {
			gs.Snapshots[0].Height, gs.Snapshots[1].Height = 900, 5
			gs.DistributionRounds[0].OpenedHeight = 901
		},
		// Height 0: the first block after an import at height 1 records
		// the dates it finds ended at the height before it.
		"snapshot height 0": func(gs *types.GenesisState) { gs.Snapshots[1].Height = 0 },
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
		"type starting after the newest snapshot": func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			return append(ts, types.DistributionType{Id: "later", StartDay: day(t, "2026-11-16")})
		},
		"type starting after the newest snapshot, with its state": func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			gs.TypeStates = append(gs.TypeStates, types.DistributionTypeState{DistributionType: "later", StartDay: day(t, "2026-11-16"), LastFinalizedDay: day(t, "2026-11-15"), VotesPrunedDay: day(t, "2026-11-15")})
			return append(ts, types.DistributionType{Id: "later", StartDay: day(t, "2026-11-16")})
		},
		// A type new in code whose start day has a snapshot: the next block
		// creates its dates.
		"new type starting on a recorded date": func(gs *types.GenesisState, ts []types.DistributionType) []types.DistributionType {
			return append(ts, types.DistributionType{Id: "later", StartDay: day(t, "2026-11-15")})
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
		gs.TypeStates = append(gs.TypeStates, types.DistributionTypeState{DistributionType: fmt.Sprintf("t%d", i), StartDay: 20500, LastFinalizedDay: 20499, VotesPrunedDay: 20499})
	}
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidTypeConfig)
	gs.TypeStates = gs.TypeStates[:types.MaxDistributionTypes]
	require.NoError(t, gs.Validate())
}

// A genesis with no snapshots cannot carry a type whose start day has ended
// by the genesis time: nothing recorded its dates (D-135).
func TestInitGenesisStartDayAgainstBlockTime(t *testing.T) {
	mk := func(f *keepertest.Fixture, start string) *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		gs.EmissionSettings.BaseDecimals = 18
		gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, EffectiveDay: day(t, "2026-10-01"), FormatVersion: 1}}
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
	require.ErrorContains(t, err, `distribution type "network" starts on 2026-11-13, which has ended, and not every date from it to 2026-11-13 has a snapshot`)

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
// has no state for: a first date that has ended needs a snapshot for each
// date from it (the oldest here is 2026-11-14), as at the first block after
// a restart. Genesis validation and InitGenesis refuse it otherwise; a type
// that is covered is imported, gets its state record, and its backlog is
// created and opened in order by the next block.
func TestGenesisNewTypeStartDayCovered(t *testing.T) {
	for start, want := range map[string]string{
		"2026-11-13": `distribution type "extra" starts on 2026-11-13, which has ended, and not every date from it to 2026-11-15 has a snapshot`,
		"2026-11-14": "",
		"2026-11-16": "",
	} {
		t.Run(start, func(t *testing.T) {
			gs := exportedAfterTwoDays(t)
			g := typedFixture(t, "2026-11-14")
			addExtra(t, g, start)
			err := gs.ValidateWithTypes(g.Keeper.TypeDefinitions())
			if want != "" {
				require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
				require.ErrorContains(t, err, want)
				require.ErrorContains(t, g.Keeper.InitGenesis(g.Ctx, gs), want)
				return
			}
			require.NoError(t, err)
			require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
			s, err := g.Keeper.DistributionTypeStates.Get(g.Ctx, "extra")
			require.NoError(t, err)
			require.Equal(t, day(t, start)-1, s.LastFinalizedDay)
			ctx := block(t, g, 14, at(t, "2026-11-16T09:00:00Z"))
			var opened []string
			for _, e := range eventsOf(ctx, types.EventTypeDistributionOpened) {
				opened = append(opened, attr(t, e, types.AttributeKeyDistributionType)+" "+attr(t, e, types.AttributeKeyDay))
			}
			if start == "2026-11-14" {
				require.Equal(t, []string{"extra 2026-11-14", "extra 2026-11-15"}, opened)
			} else {
				require.Empty(t, opened)
			}
		})
	}
}

// A genesis with no snapshots and a type whose first date has ended. Without
// type states it is refused: nothing ran before it (also
// TestInitGenesisStartDayAgainstBlockTime). With type states it is the export
// of a chain whose last block ran before any snapshot was due, here block 10
// on the first date itself, restarted two days later: it is accepted, and
// the first block records the dates at the height before it, which with the
// export's continued heights is the exporting chain's last block.
func TestGenesisNoSnapshotsPastFirstDate(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-14")
	block(t, f, 10, at(t, "2026-11-14T12:00:00Z"))
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Empty(t, exported.Snapshots)
	require.Len(t, exported.TypeStates, 2)
	require.NoError(t, exported.ValidateWithTypes(f.Keeper.TypeDefinitions()))

	genesisTime := at(t, "2026-11-16T09:00:00Z")
	withoutStates := *exported
	withoutStates.TypeStates = nil
	g := typedFixture(t, "2026-11-14")
	g.Ctx = g.Ctx.WithBlockHeight(11).WithBlockTime(genesisTime)
	err = g.Keeper.InitGenesis(g.Ctx, &withoutStates)
	require.ErrorIs(t, err, types.ErrInvalidTypeConfig)
	require.ErrorContains(t, err, `distribution type "network" starts on 2026-11-14, which has ended, and not every date from it to 2026-11-15 has a snapshot`)

	h := typedFixture(t, "2026-11-14")
	h.Ctx = h.Ctx.WithBlockHeight(11).WithBlockTime(genesisTime)
	require.NoError(t, h.Keeper.InitGenesis(h.Ctx, exported))
	block(t, h, 11, genesisTime)
	require.Equal(t, int64(10), snapshotOf(t, h, "2026-11-14").Height)
	require.Equal(t, int64(10), snapshotOf(t, h, "2026-11-15").Height)
	require.Equal(t, types.StatusVoting, distributionOf(t, h, "network", "2026-11-15").Status)
	require.NoError(t, h.Keeper.CheckInvariants(h.Ctx))
}
