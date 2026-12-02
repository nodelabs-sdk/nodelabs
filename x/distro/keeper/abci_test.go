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

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func day(t *testing.T, date string) uint32 {
	t.Helper()
	d, err := types.DayFromDate(date)
	require.NoError(t, err)
	return d
}

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, s)
	require.NoError(t, err)
	return v
}

// tscType is a distribution type on TSC's base schedule (Specification
// §12.4) with one share, from 2026-11-01.
func tscType(t *testing.T, id string, share string) types.DistributionType {
	start := day(t, "2026-11-01")
	return types.DistributionType{Id: id, StartDay: start, Enabled: true, LimitRules: []types.LimitRule{{
		FromDay: start,
		Base: types.BaseSchedule{
			OriginDay:   day(t, "2025-03-29"),
			CycleAmount: math.NewIntWithDecimal(10_500_000, 18),
			CycleDays:   1461, DecayNumerator: 1, DecayDenominator: 2,
		},
		Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr(share)},
	}}}
}

// lifecycle returns a fixture configured as TSC is in the Specification's
// examples: base_decimals 18, version 1 at precision 8 from 2026-10-01, and
// the network (0.80) and staking (0.20) types from 2026-11-01. No block has
// run.
func lifecycle(t *testing.T) *keepertest.Fixture {
	f := keepertest.NewFixture(t)
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, ActivationDay: day(t, "2026-10-01")}}
	withTypes(gs, tscType(t, "network", "0.8"), tscType(t, "staking", "0.2"))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	return f
}

// block runs the PreBlocker for one block and returns the block's context,
// whose event manager holds the block's events.
func block(t *testing.T, f *keepertest.Fixture, height int64, when time.Time) sdk.Context {
	t.Helper()
	ctx := f.Ctx.WithBlockHeight(height).WithBlockTime(when).WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.PreBlocker(ctx))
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

func snapshotOf(t *testing.T, f *keepertest.Fixture, date string) types.Snapshot {
	t.Helper()
	s, err := f.Keeper.Snapshots.Get(f.Ctx, day(t, date))
	require.NoError(t, err)
	return s
}

func distributionOf(t *testing.T, f *keepertest.Fixture, typ, date string) types.Distribution {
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

// The module's first block sets LastSnapshotDay to the day before its own and
// records nothing earlier (DV2.R50).
func TestFirstBlockDoesNotBackfill(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 9_390_000, at(t, "2026-11-14T10:00:00Z"))
	last, err := f.Keeper.LastSnapshotDay.Get(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-11-13"), last.Day)
	has, err := f.Keeper.Snapshots.Has(f.Ctx, day(t, "2026-11-13"))
	require.NoError(t, err)
	require.False(t, has)
	require.Zero(t, countDistributions(t, f))
	next, err := f.Keeper.NextDueTime.Get(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, at(t, "2026-11-15T00:00:00Z"), next)
	lb, err := f.Keeper.LastBlock.Get(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, types.LastBlock{Height: 9_390_000, Time: at(t, "2026-11-14T10:00:00Z")}, lb)
}

// S-1: a normal midnight records the previous block's height and time, and
// creates each type's distribution, VOTING, round 1, with approve_after per
// DV2.R130 (DV2.R47 AC1, DV2.R61, Plan §4.2).
func TestNormalMidnight(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 9_399_999, at(t, "2026-11-14T23:59:52Z"))
	block(t, f, 9_400_000, at(t, "2026-11-14T23:59:57Z"))
	ctx := block(t, f, 9_400_001, at(t, "2026-11-15T00:00:02Z"))

	snap := snapshotOf(t, f, "2026-11-14")
	require.Equal(t, types.Snapshot{Day: day(t, "2026-11-14"), Date: "2026-11-14", SnapshotHeight: 9_400_000,
		SnapshotTime: at(t, "2026-11-14T23:59:57Z")}, snap)
	recorded := eventsOf(ctx, types.EventTypeSnapshotRecorded)
	require.Len(t, recorded, 1)
	require.Equal(t, "2026-11-14", attr(t, recorded[0], types.AttributeKeyDay))
	require.Equal(t, "9400000", attr(t, recorded[0], types.AttributeKeySnapshotHeight))
	require.Equal(t, "2026-11-14T23:59:57Z", attr(t, recorded[0], types.AttributeKeySnapshotTime))

	p := validParams()
	for _, typ := range []string{"network", "staking"} {
		d := distributionOf(t, f, typ, "2026-11-14")
		require.Equal(t, types.StatusVoting, d.Status)
		require.Equal(t, uint32(1), d.Round)
		require.Equal(t, int64(9_400_001), d.OpenedHeight)
		require.Equal(t, at(t, "2026-11-15T00:00:02Z"), d.OpenedTime)
		// MAX(Nov 18 00:00:00, Nov 15 00:00:02 + 72 h − 10 min).
		require.Equal(t, at(t, "2026-11-18T00:00:00Z"), d.ApproveAfter)
		require.Equal(t, types.ThresholdsFromParams(p), d.Thresholds)
		require.False(t, d.Stale)
		// No eligible totals or caps at creation (DV2.R61 AC2).
		require.True(t, d.Eligible.LicenseUnits.IsZero())
		require.True(t, d.Eligible.ValidatorPower.IsZero())
		require.False(t, types.IsFinalized(d))
	}
	// TSC's cycle-1 allocations (DV2.R37 AC1).
	require.Equal(t, "5749486652970000000000", distributionOf(t, f, "network", "2026-11-14").Allocation.String())
	require.Equal(t, "1437371663240000000000", distributionOf(t, f, "staking", "2026-11-14").Allocation.String())

	created := eventsOf(ctx, types.EventTypeDistributionCreated)
	require.Len(t, created, 2)
	require.Equal(t, "network", attr(t, created[0], types.AttributeKeyDistributionType))
	require.Equal(t, "2026-11-14", attr(t, created[0], types.AttributeKeyDay))
	require.Equal(t, "1", attr(t, created[0], types.AttributeKeyRound))
	require.Equal(t, types.StatusVoting.String(), attr(t, created[0], types.AttributeKeyStatus))
	require.Equal(t, "false", attr(t, created[0], types.AttributeKeyStale))
	require.Equal(t, "2026-11-18T00:00:00Z", attr(t, created[0], types.AttributeKeyApproveAfter))
	require.Equal(t, "5749486652970000000000", attr(t, created[0], types.AttributeKeyAllocation))

	last, err := f.Keeper.LastSnapshotDay.Get(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-11-14"), last.Day)
	next, err := f.Keeper.NextDueTime.Get(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, at(t, "2026-11-16T00:00:00Z"), next)

	// The (type, status, day) index holds each, so the earliest VOTING
	// distribution of a type is one read (DV2.R71).
	for _, typ := range []string{"network", "staking"} {
		has, err := f.Keeper.Distributions.Indexes.ByStatus.Keys.Has(f.Ctx,
			collections.Join3(typ, int32(types.StatusVoting), day(t, "2026-11-14")))
		require.NoError(t, err)
		require.True(t, has)
	}
}

// DV2.R46 AC1: a block timed exactly 00:00:00 belongs to the new day, and the
// day before is recorded in it. One a nanosecond earlier belongs to the old.
func TestBlockAtExactMidnightBelongsToNewDay(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 100, at(t, "2026-11-14T23:59:55Z"))
	ctx := block(t, f, 101, at(t, "2026-11-14T23:59:59.999999999Z"))
	require.Empty(t, eventsOf(ctx, types.EventTypeSnapshotRecorded))

	ctx = block(t, f, 102, at(t, "2026-11-15T00:00:00Z"))
	require.Len(t, eventsOf(ctx, types.EventTypeSnapshotRecorded), 1)
	snap := snapshotOf(t, f, "2026-11-14")
	require.Equal(t, int64(101), snap.SnapshotHeight)
	require.Equal(t, at(t, "2026-11-14T23:59:59.999999999Z"), snap.SnapshotTime)
	require.Equal(t, at(t, "2026-11-15T00:00:00Z"), distributionOf(t, f, "network", "2026-11-14").OpenedTime)
}

// S-2: a halt across two midnights records both dates with the last height
// before the halt, creates both dates' distributions for each type, and each
// still gets the minimum voting time from when it opened (DV2.R51, D-201).
func TestHaltAcrossTwoMidnights(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 9_243_159, at(t, "2026-11-05T22:09:55Z"))
	block(t, f, 9_243_160, at(t, "2026-11-05T22:10:00Z"))
	ctx := block(t, f, 9_243_161, at(t, "2026-11-07T09:30:00Z"))

	for _, date := range []string{"2026-11-05", "2026-11-06"} {
		snap := snapshotOf(t, f, date)
		require.Equal(t, int64(9_243_160), snap.SnapshotHeight, date)
		require.Equal(t, at(t, "2026-11-05T22:10:00Z"), snap.SnapshotTime, date)
	}
	require.Len(t, eventsOf(ctx, types.EventTypeSnapshotRecorded), 2)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionCreated), 4)
	require.Equal(t, 4, countDistributions(t, f))

	opened := at(t, "2026-11-07T09:30:00Z")
	minimum := opened.Add(72*time.Hour - 10*time.Minute) // Nov 10 09:20
	for _, typ := range []string{"network", "staking"} {
		for _, date := range []string{"2026-11-05", "2026-11-06"} {
			d := distributionOf(t, f, typ, date)
			require.Equal(t, opened, d.OpenedTime)
			require.Equal(t, at(t, "2026-11-10T09:20:00Z"), d.ApproveAfter, "%s %s", typ, date)
			require.False(t, d.ApproveAfter.Before(minimum))
		}
	}
	// Nov 7 is a normal day: its snapshot is the last block before Nov 8.
	block(t, f, 9_243_200, at(t, "2026-11-07T23:59:58Z"))
	block(t, f, 9_243_201, at(t, "2026-11-08T00:00:03Z"))
	require.Equal(t, int64(9_243_200), snapshotOf(t, f, "2026-11-07").SnapshotHeight)
}

// DV2.R130 AC1, with a 24-hour voting period: opened Nov 2 00:01 → Nov 3
// 00:00; opened 00:15 → Nov 3 00:05; opened Nov 5 09:25 after a halt → Nov 6
// 09:15. The previous date's approval + catchup_interval_hours raises it.
func TestApproveAfterAtCreation(t *testing.T) {
	p := validParams()
	p.VotingPeriodHours = 24
	nov1 := day(t, "2026-11-01")
	require.Equal(t, at(t, "2026-11-03T00:00:00Z"), types.ApproveAfterAtCreation(nov1, at(t, "2026-11-02T00:01:00Z"), p, nil))
	require.Equal(t, at(t, "2026-11-03T00:05:00Z"), types.ApproveAfterAtCreation(nov1, at(t, "2026-11-02T00:15:00Z"), p, nil))
	require.Equal(t, at(t, "2026-11-06T09:15:00Z"), types.ApproveAfterAtCreation(nov1, at(t, "2026-11-05T09:25:00Z"), p, nil))

	approved := at(t, "2026-11-02T18:00:00Z")
	require.Equal(t, at(t, "2026-11-03T06:00:00Z"), types.ApproveAfterAtCreation(nov1, at(t, "2026-11-02T00:01:00Z"), p, &approved))
	early := at(t, "2026-11-01T06:00:00Z")
	require.Equal(t, at(t, "2026-11-03T00:00:00Z"), types.ApproveAfterAtCreation(nov1, at(t, "2026-11-02T00:01:00Z"), p, &early))
}

// The previous-approval term applies when creation finds the previous date
// already approved (DV2.R130, third term), on hand-built state.
func TestCreationAfterApprovedPreviousDate(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T12:00:00Z"))
	approved := at(t, "2026-11-14T20:00:00Z")
	prev := types.Distribution{DistributionType: "network", Day: day(t, "2026-11-13"), Status: types.StatusApproved,
		Round: 1, ApprovedTime: approved}
	require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, collections.Join(prev.DistributionType, prev.Day), prev))
	p := validParams()
	p.VotingPeriodHours = 1
	p.CatchupIntervalHours = 168
	_, err := newMsgServer(f).UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)

	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, approved.Add(168*time.Hour), distributionOf(t, f, "network", "2026-11-14").ApproveAfter)
	// staking's previous date does not exist.
	require.Equal(t, at(t, "2026-11-15T01:00:00Z"), distributionOf(t, f, "staking", "2026-11-14").ApproveAfter)
}

// DV2.R54 AC1: RecordDueSnapshots twice in a block records once, and the
// start-of-block step then finds nothing more to record.
func TestRecordDueSnapshotsTwice(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T23:00:00Z"))
	ctx := f.Ctx.WithBlockHeight(11).WithBlockTime(at(t, "2026-11-15T00:00:04Z")).WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.RecordDueSnapshots(ctx))
	require.NoError(t, f.Keeper.RecordDueSnapshots(ctx))
	require.NoError(t, f.Keeper.PreBlocker(ctx))
	require.Len(t, eventsOf(ctx, types.EventTypeSnapshotRecorded), 1)
	require.Len(t, eventsOf(ctx, types.EventTypeDistributionCreated), 2)
	require.Equal(t, int64(10), snapshotOf(t, f, "2026-11-14").SnapshotHeight)
}

// DV2.R53 AC2 at the keeper: an upgrade handler that calls RecordDueSnapshots
// before its migrations records the snapshot and creates the day's
// distributions from the state the previous block left, whatever the
// migrations then change.
func TestRecordDueSnapshotsBeforeMigrations(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T23:00:00Z"))
	ctx := f.Ctx.WithBlockHeight(11).WithBlockTime(at(t, "2026-11-15T00:00:04Z")).WithEventManager(sdk.NewEventManager())

	// The handler: record first, then migrate.
	require.NoError(t, f.Keeper.RecordDueSnapshots(ctx))
	migrated := validParams()
	migrated.VotingPeriodHours = 24
	migrated.LicenseGroup.Threshold = math.LegacyMustNewDecFromStr("0.9")
	require.NoError(t, f.Keeper.Params.Set(ctx, migrated))
	_, err := newMsgServer(f).DisableDistributionType(ctx, &types.MsgDisableDistributionType{Authority: f.Authority, Id: "staking"})
	require.NoError(t, err)
	// Then x/upgrade's PreBlocker returns and distro's runs.
	require.NoError(t, f.Keeper.PreBlocker(ctx))

	for _, typ := range []string{"network", "staking"} {
		d := distributionOf(t, f, typ, "2026-11-14")
		require.Equal(t, at(t, "2026-11-18T00:00:00Z"), d.ApproveAfter, typ)
		require.Equal(t, types.ThresholdsFromParams(validParams()), d.Thresholds, typ)
	}
	require.Equal(t, int64(10), snapshotOf(t, f, "2026-11-14").SnapshotHeight)
}

// DV2.R55 AC1: a block with nothing due reads NextDueTime and LastBlock and
// writes only LastBlock.
func TestIdleBlockReadsTwoWritesOne(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))

	var trace bytes.Buffer
	f.Store.SetTracer(&trace)
	defer f.Store.SetTracer(nil)
	ctx := block(t, f, 11, at(t, "2026-11-14T10:00:05Z"))
	require.Empty(t, ctx.EventManager().Events())

	type op struct {
		Operation string `json:"operation"`
		Key       []byte `json:"key"`
	}
	var reads, writes []op
	dec := json.NewDecoder(&trace)
	for dec.More() {
		var o op
		require.NoError(t, dec.Decode(&o))
		switch o.Operation {
		case "read":
			reads = append(reads, o)
		case "write":
			writes = append(writes, o)
		default:
			t.Fatalf("unexpected store operation %q", o.Operation)
		}
	}
	require.Len(t, reads, 2)
	require.Equal(t, types.NextDueTimePrefix.Bytes(), reads[0].Key)
	require.Equal(t, types.LastBlockPrefix.Bytes(), reads[1].Key)
	require.Len(t, writes, 1)
	require.Equal(t, types.LastBlockPrefix.Bytes(), writes[0].Key)
}

// A disabled type gets no new distribution and keeps its existing ones
// (DV2.R24 AC1); no distribution is created for a day before a type's start
// day (DV2.R22 AC2, DV2.R236 AC1).
func TestDisabledTypeAndStartDay(t *testing.T) {
	f := keepertest.NewFixture(t)
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, ActivationDay: day(t, "2026-10-01")}}
	late := tscType(t, "staking", "0.2")
	late.StartDay = day(t, "2026-11-15")
	withTypes(gs, tscType(t, "network", "0.8"), late)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))

	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, 1, countDistributions(t, f), "staking starts on Nov 15")
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	require.Equal(t, 3, countDistributions(t, f))

	_, err := newMsgServer(f).DisableDistributionType(f.Ctx, &types.MsgDisableDistributionType{Authority: f.Authority, Id: "network"})
	require.NoError(t, err)
	block(t, f, 13, at(t, "2026-11-17T00:00:01Z"))
	require.Equal(t, 4, countDistributions(t, f), "only staking gets Nov 16")
	require.Equal(t, types.StatusVoting, distributionOf(t, f, "network", "2026-11-15").Status)
}

// DV2.R62 AC1: while a type has a stale distribution, new ones are created
// stale. Hand-built: the stale count is set as an upheld challenge would.
func TestCreatedStaleWhileTypeHasStale(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	require.NoError(t, f.Keeper.TypeStates.Set(f.Ctx, "network", types.TypeState{DistributionType: "network", StaleCount: 1}))
	ctx := block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	require.True(t, distributionOf(t, f, "network", "2026-11-14").Stale)
	require.False(t, distributionOf(t, f, "staking", "2026-11-14").Stale)
	require.Equal(t, "true", attr(t, eventsOf(ctx, types.EventTypeDistributionCreated)[0], types.AttributeKeyStale))
}

// Thresholds are copied at creation: a later change reaches only
// distributions created afterwards (DV2.R11 AC1).
func TestThresholdsCopiedAtCreation(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	changed := validParams()
	changed.ValidatorGroup.Threshold = math.LegacyMustNewDecFromStr("0.75")
	_, err := newMsgServer(f).UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: changed})
	require.NoError(t, err)
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	require.Equal(t, types.DefaultValidatorThreshold, distributionOf(t, f, "network", "2026-11-14").Thresholds.Validator.Threshold)
	require.Equal(t, math.LegacyMustNewDecFromStr("0.75"), distributionOf(t, f, "network", "2026-11-15").Thresholds.Validator.Threshold)
}

// The allocation uses the precision of the version active for its day
// (DV2.R33), is stored at creation, and does not change when a rule is added
// later (DV2.R35 AC2). The Allocation query returns it, or a future day's
// figure under the current rules (DV2.R45 AC1).
func TestAllocationPrecisionAndStability(t *testing.T) {
	f := lifecycle(t)
	ms := newMsgServer(f)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	_, err := ms.RegisterAlgorithmVersion(f.Ctx, &types.MsgRegisterAlgorithmVersion{Authority: f.Authority, Version: 2,
		Precision: 2, ActivationDay: "2026-11-15"})
	require.NoError(t, err)
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	block(t, f, 12, at(t, "2026-11-16T00:00:01Z"))
	require.Equal(t, "5749486652970000000000", distributionOf(t, f, "network", "2026-11-14").Allocation.String(), "p = 8")
	require.Equal(t, "5749480000000000000000", distributionOf(t, f, "network", "2026-11-15").Allocation.String(), "p = 2")

	q := queryServer(f)
	future, err := q.Allocation(f.Ctx, &types.QueryAllocationRequest{DistributionType: "network", Day: "2026-11-20"})
	require.NoError(t, err)
	require.True(t, future.Prospective)
	require.Equal(t, "5749480000000000000000", future.Allocation.String())

	rule := types.LimitRuleInput{FromDay: "2026-11-20", Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr("0.5")},
		Base: types.BaseScheduleInput{OriginDay: "2025-03-29", CycleAmount: math.NewIntWithDecimal(10_500_000, 18),
			CycleDays: 1461, DecayNumerator: 1, DecayDenominator: 2}}
	_, err = ms.AddLimitRule(f.Ctx, &types.MsgAddLimitRule{Authority: f.Authority, DistributionType: "network", Rule: rule})
	require.NoError(t, err)
	stored, err := q.Allocation(f.Ctx, &types.QueryAllocationRequest{DistributionType: "network", Day: "2026-11-14"})
	require.NoError(t, err)
	require.False(t, stored.Prospective)
	require.Equal(t, "5749486652970000000000", stored.Allocation.String())
	future, err = q.Allocation(f.Ctx, &types.QueryAllocationRequest{DistributionType: "network", Day: "2026-11-20"})
	require.NoError(t, err)
	require.Equal(t, "3593420000000000000000", future.Allocation.String(), "half of 7,186.85831622 at p = 2")
}

// Writing a distribution with a new status moves its index key (DV2.R71).
func TestStatusIndexFollowsWrites(t *testing.T) {
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	block(t, f, 11, at(t, "2026-11-15T00:00:01Z"))
	d := distributionOf(t, f, "network", "2026-11-14")
	d.Status = types.StatusApproved
	require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, collections.Join(d.DistributionType, d.Day), d))
	keys := f.Keeper.Distributions.Indexes.ByStatus.Keys
	has, err := keys.Has(f.Ctx, collections.Join3("network", int32(types.StatusVoting), d.Day))
	require.NoError(t, err)
	require.False(t, has)
	has, err = keys.Has(f.Ctx, collections.Join3("network", int32(types.StatusApproved), d.Day))
	require.NoError(t, err)
	require.True(t, has)
}

// DV2.R67 AC2: the finalized check holds with either the status or
// finalized_height alone.
func TestIsFinalized(t *testing.T) {
	require.False(t, types.IsFinalized(types.Distribution{Status: types.StatusApproved}))
	require.True(t, types.IsFinalized(types.Distribution{Status: types.StatusFinalized}))
	require.True(t, types.IsFinalized(types.Distribution{Status: types.StatusClosed}))
	require.True(t, types.IsFinalized(types.Distribution{Status: types.StatusVoting, FinalizedHeight: 5}))
}

func joinKey(d types.Distribution) collections.Pair[string, uint32] {
	return collections.Join(d.DistributionType, d.Day)
}
