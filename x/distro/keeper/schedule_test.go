package keeper_test

import (
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// A reward already paid stops the message unless it asks to skip such
// rewards (D-162, D-180). With claim.already_paid in skip a message mixing a paid and
// an unpaid item pays the unpaid one, reports both in message order, and
// emits one event; a resend of a message whose every item is paid succeeds,
// pays nothing, mints nothing and writes nothing.
func TestClaimSkipsClaimedItems(t *testing.T) {
	rc := newRulesChain(t) // Nov 15's leaf 11 is claimed
	minted, sends := rc.Bank.Minted, rc.Bank.Sends
	totals0, err := rc.Keeper.GetModuleTotals(rc.Ctx)
	require.NoError(t, err)

	ctx := rc.tx(t, "2026-11-25T01:00:00Z")
	_, err = rc.ms.Claim(ctx, claimOf(sample.AccAddress(), rc.tr15.item(11), rc.tr15.item(10)))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid, "without claim.already_paid in skip")
	require.ErrorContains(t, err, "1 of 2 rewards can't be paid: network 2026-11-15 index 11 (claim.already_paid)")
	res, err := rc.ms.Claim(ctx, skipPaid(claimOf(sample.AccAddress(), rc.tr15.item(11), rc.tr15.item(10))))
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-15/11:ALREADY_PAID claim.already_paid", "2026-11-15/10:PAID"}, outcomes(res))
	require.Equal(t, math.NewInt(1010), res.Results[1].Amount)
	require.Equal(t, sdk.NewCoin(rc.Config.RewardDenom, math.NewInt(1010)), res.AmountPaid)
	require.Len(t, eventsOf(ctx, types.EventTypeRewardClaimed), 1, "no event for the skipped item")
	require.Equal(t, "10", attr(t, eventsOf(ctx, types.EventTypeRewardClaimed)[0], types.AttributeKeyIndex))
	require.Equal(t, minted.Add(sdk.NewCoin(rc.Config.RewardDenom, math.NewInt(1010))), rc.Bank.Minted)
	require.Equal(t, sends+1, rc.Bank.Sends)
	d := rc.dist(t, "2026-11-15")
	require.Equal(t, uint64(2), d.LeavesClaimed)
	totals1, err := rc.Keeper.GetModuleTotals(rc.Ctx)
	require.NoError(t, err)
	require.Equal(t, totals0.MintedTotal.AddRaw(1010), totals1.MintedTotal)

	// The same message again: both skipped. Nothing is written, minted or
	// sent, and no event is emitted.
	minted, sends = rc.Bank.Minted, rc.Bank.Sends
	ctx = rc.tx(t, "2026-11-25T02:00:00Z")
	writes := storeOps(t, rc.Fixture, func() {
		res, err = rc.ms.Claim(ctx, skipPaid(claimOf(sample.AccAddress(), rc.tr15.item(11), rc.tr15.item(10))))
	})
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-15/11:ALREADY_PAID claim.already_paid", "2026-11-15/10:ALREADY_PAID claim.already_paid"}, outcomes(res))
	require.True(t, res.AmountPaid.Amount.IsZero())
	require.Equal(t, rc.Config.RewardDenom, res.AmountPaid.Denom)
	require.Empty(t, writes, "no chunk, distribution or total is written")
	require.Empty(t, ctx.EventManager().Events())
	require.Equal(t, minted, rc.Bank.Minted)
	require.Equal(t, sends, rc.Bank.Sends)

	// An all-skipped message is not checked against the schedule: it mints
	// nothing, so even an unreadable schedule does not fail it.
	rc.Rules.BeforeSchedule = func(uint32, bool) error { return errors.New("no schedule") }
	_, err = rc.claim(t, "2026-11-25T03:00:00Z", skipPaid(claimOf(sample.AccAddress(), rc.tr15.item(11))))
	require.NoError(t, err)
	_, err = rc.claim(t, "2026-11-25T03:00:00Z", claimOf(sample.AccAddress(), rc.tr15.item(9)))
	require.ErrorIs(t, err, types.ErrLimitUnavailable, "a paying claim reads the schedule")
	rc.Rules.BeforeSchedule = nil
	rc.roundTrip(t)
}

// The Totals query reports the module's totals and the limits a claim
// checks them against (D-164, D-166).
func TestTotalsQuery(t *testing.T) {
	rc := newRulesChain(t)
	q := queryServer(rc.Fixture)
	res, err := q.Totals(rc.Ctx, &types.QueryTotalsRequest{})
	require.NoError(t, err)
	totals, err := rc.Keeper.GetModuleTotals(rc.Ctx)
	require.NoError(t, err)
	require.Equal(t, totals.MintedTotal, res.MintedTotal)
	require.Equal(t, totals.FinalizedTotal, res.FinalizedTotal)
	require.True(t, res.FinalizedTotal.GTE(res.MintedTotal))
	require.Positive(t, res.MintedTotal.Int64(), "leaf 11 was paid")
	require.Equal(t, "2026-11-14", res.StartDay)
	require.Equal(t, types.DateFromDay(uint32(types.DayOf(rc.Ctx.BlockTime())-1)), res.ThroughDay)
	// The schedule's total through yesterday, and its part from the
	// earliest type's first date.
	through, err := rc.Rules.AllocationThroughDay(day(t, res.ThroughDay))
	require.NoError(t, err)
	beforeStart, err := rc.Rules.AllocationThroughDay(day(t, res.StartDay) - 1)
	require.NoError(t, err)
	require.Equal(t, through, res.AllocationThroughDay)
	require.Equal(t, through.Sub(beforeStart), res.AllocationFromStartDay)
	require.True(t, res.AllocationFromStartDay.IsPositive())
	require.True(t, res.AllocationThroughDay.GT(res.AllocationFromStartDay))
	require.False(t, res.SupplyCheck)
	require.Nil(t, res.Supply)
	require.Nil(t, res.SupplyLimit)

	// The schedule unreadable, by an error or a panic: the query fails with
	// ErrLimitUnavailable.
	for name, before := range map[string]func(uint32, bool) error{
		"error": func(uint32, bool) error { return errors.New("no schedule") },
		"panic": func(uint32, bool) error { panic("no schedule") },
	} {
		rc.Rules.BeforeSchedule = before
		_, err = q.Totals(rc.Ctx, &types.QueryTotalsRequest{})
		require.ErrorIs(t, err, types.ErrLimitUnavailable, name)
		rc.Rules.BeforeSchedule = nil
	}

	// With supply.check on, the supply and its limit; with the schedule
	// unreadable, the query fails.
	rc.setConfig(func(c *types.Config) {
		c.Supply = types.SupplyConfig{Check: true, Base: math.NewInt(5), MaxSupply: math.ZeroInt()}
	})
	q = queryServer(rc.Fixture)
	res, err = q.Totals(rc.Ctx, &types.QueryTotalsRequest{})
	require.NoError(t, err)
	require.True(t, res.SupplyCheck)
	require.NotNil(t, res.Supply)
	require.NotNil(t, res.SupplyLimit)
	require.Equal(t, through.AddRaw(5), *res.SupplyLimit)
	rc.Rules.BeforeSchedule = func(uint32, bool) error { return errors.New("no schedule") }
	_, err = q.Totals(rc.Ctx, &types.QueryTotalsRequest{})
	require.ErrorIs(t, err, types.ErrLimitUnavailable)
	require.ErrorContains(t, err, "no schedule")
	rc.Rules.BeforeSchedule = nil

	// supply.base plus the schedule's total past 2^256 - 1 leaves the
	// limit unset rather than panicking: no supply can pass it.
	maxAmount := math.NewIntFromBigInt(new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1)))
	rc.setConfig(func(c *types.Config) {
		c.Supply = types.SupplyConfig{Check: true, Base: maxAmount, MaxSupply: math.ZeroInt()}
	})
	q = queryServer(rc.Fixture)
	res, err = q.Totals(rc.Ctx, &types.QueryTotalsRequest{})
	require.NoError(t, err)
	require.True(t, res.AllocationThroughDay.IsPositive())
	require.NotNil(t, res.Supply)
	require.Nil(t, res.SupplyLimit)
}

// With no type in code the Totals query has no start date and its part
// from it is zero; the schedule through yesterday is still read, and with
// supply.check on, is the supply limit with supply.base.
func TestTotalsWithNoTypes(t *testing.T) {
	f := keepertest.NewFixture(t)
	f.Ctx = f.Ctx.WithBlockTime(at(t, "2026-11-14T10:00:00Z"))
	q := queryServer(f)
	res, err := q.Totals(f.Ctx, &types.QueryTotalsRequest{})
	require.NoError(t, err)
	require.Empty(t, res.StartDay, "no type, no start date")
	require.Equal(t, "2026-11-13", res.ThroughDay)
	require.True(t, res.AllocationFromStartDay.IsZero())
	through, err := f.Rules.AllocationThroughDay(day(t, "2026-11-13"))
	require.NoError(t, err)
	require.Equal(t, through, res.AllocationThroughDay)

	c := keepertest.TestConfig()
	c.Supply = types.SupplyConfig{Check: true, Base: math.NewInt(5), MaxSupply: math.ZeroInt()}
	f.SetConfig(c)
	q = queryServer(f)
	res, err = q.Totals(f.Ctx, &types.QueryTotalsRequest{})
	require.NoError(t, err)
	require.Equal(t, through.AddRaw(5), *res.SupplyLimit)
}

// At finalization a date's types are checked together against the date's
// AllocationForDay (D-165): the allocations of every type with a
// distribution that day, and the reward totals of the approved, finalized
// and closed ones. A failure, or a schedule that cannot be read, leaves the
// date APPROVED with one EventFinalizationBlocked; once it clears, the date
// finalizes with no reset and its reward_total is added to the finalized
// total. Sums that would not fit in 256 bits block the date and never panic:
// two allocations that each fit but together pass 2^256 - 1 are over the
// schedule, and a finalized total that would pass 2^256 - 1 is
// finalized_total_overflow.
func TestFinalizationChecksEveryTypeOfADate(t *testing.T) {
	maxUint256 := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	half := math.NewIntFromBigInt(new(big.Int).Lsh(big.NewInt(1), 255))
	scheduled := func(lc *liveChain, date string) math.Int {
		s, err := lc.Rules.AllocationForDay(day(t, date))
		require.NoError(t, err)
		return s
	}
	for name, c := range map[string]struct {
		block  func(lc *liveChain) func()
		reason string
		read   bool        // the day's allocation was read
		attrs  [][2]string // further attributes the event carries
	}{
		"allocations together past 2^256 - 1": {func(lc *liveChain) func() {
			inner := *lc.Rules
			lc.Rules.Override = &allocationRules{LimitRules: &inner, allocation: half}
			return func() { lc.Rules.Override = nil }
		}, types.BlockedScheduledEmissionExceeded, true, [][2]string{
			{types.AttributeKeyAllocationsTotal, new(big.Int).Lsh(big.NewInt(1), 256).String()},
		}},
		"finalized total past 2^256 - 1": {func(lc *liveChain) func() {
			totals, err := lc.Keeper.GetModuleTotals(lc.Ctx)
			require.NoError(t, err)
			saved := totals
			totals.FinalizedTotal = math.NewIntFromBigInt(maxUint256)
			require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, totals))
			return func() { require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, saved)) }
		}, types.BlockedFinalizedTotalOverflow, true, [][2]string{
			{types.AttributeKeyFinalizedTotal, maxUint256.String()},
		}},
		"allocations over the schedule": {func(lc *liveChain) func() {
			saved := lc.Rules.Emission
			lc.Rules.Emission.CycleAmount = saved.CycleAmount.QuoRaw(10)
			return func() { lc.Rules.Emission = saved }
		}, types.BlockedScheduledEmissionExceeded, true, nil},
		"approved totals over the schedule": {func(lc *liveChain) func() {
			d := distributionOf(t, lc.Fixture, "staking", "2026-11-14")
			saved := d
			d.Status = types.StatusApproved
			d.Summary.RewardTotal = scheduled(lc, "2026-11-14")
			setDistribution(t, lc.Fixture, d)
			return func() { setDistribution(t, lc.Fixture, saved) }
		}, types.BlockedScheduledEmissionExceeded, true, nil},
		"schedule unreadable": {func(lc *liveChain) func() {
			lc.Rules.BeforeSchedule = func(uint32, bool) error { return errors.New("no schedule") }
			return func() { lc.Rules.BeforeSchedule = nil }
		}, types.BlockedScheduleUnavailable, false, nil},
		"schedule panics": {func(lc *liveChain) func() {
			lc.Rules.BeforeSchedule = func(uint32, bool) error { panic("schedule") }
			return func() { lc.Rules.BeforeSchedule = nil }
		}, types.BlockedScheduleUnavailable, false, nil},
		"another type's limits unreadable": {func(lc *liveChain) func() {
			lc.Rules.Before = func(id string, _ uint32) error {
				if id == "staking" {
					return errors.New("no staking limits")
				}
				return nil
			}
			return func() { lc.Rules.Before = nil }
		}, types.BlockedScheduleUnavailable, true, nil},
	} {
		t.Run(name, func(t *testing.T) {
			lc := limitChain(t, 10)
			lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-18T02:00:00Z"), time.Hour, nil)
			require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
			restore := c.block(lc)
			blocked := lc.runCollect(t, "2026-11-18T02:00:02Z", "2026-11-21T05:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
			require.Len(t, blocked, 1, "reported once")
			require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
			require.Contains(t, strings.Split(attr(t, blocked[0], types.AttributeKeyReason), ","), c.reason)
			_, hasScheduled := blocked[0].GetAttribute(types.AttributeKeyAllocationForDay)
			require.Equal(t, c.read, hasScheduled)
			_, hasApproved := blocked[0].GetAttribute(types.AttributeKeyApprovedTotal)
			require.True(t, hasApproved)
			if c.reason == types.BlockedScheduleUnavailable {
				_, hasReason := blocked[0].GetAttribute(types.AttributeKeyScheduleReason)
				require.True(t, hasReason)
			}
			for _, a := range c.attrs {
				require.Equal(t, a[1], attr(t, blocked[0], a[0]), a[0])
			}

			restore()
			before, err := lc.Keeper.GetModuleTotals(lc.Ctx)
			require.NoError(t, err)
			ctx := lc.blockAtString(t, "2026-11-21T06:00:02Z")
			require.Len(t, eventsFor(t, ctx, types.EventTypeDistributionFinalized, "2026-11-14"), 1)
			d := lc.dist(t, "2026-11-14")
			require.Equal(t, types.StatusFinalized, d.Status)
			require.Equal(t, uint32(1), d.Round, "no reset")
			after, err := lc.Keeper.GetModuleTotals(lc.Ctx)
			require.NoError(t, err)
			require.True(t, after.FinalizedTotal.GTE(before.FinalizedTotal.Add(d.Summary.RewardTotal)))
			lc.roundTrip(t)
		})
	}
}

// allocationRules answers every type's allocation with allocation and
// everything else from LimitRules.
type allocationRules struct {
	types.LimitRules
	allocation math.Int
}

func (r *allocationRules) DistributionTypeAllocationForDay(string, uint32) (math.Int, error) {
	return r.allocation, nil
}

var _ types.LimitRules = (*allocationRules)(nil)
