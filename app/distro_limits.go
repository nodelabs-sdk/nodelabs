package app

import (
	"fmt"
	"math/big"
	"time"

	"cosmossdk.io/math"

	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// This file is this app's example of the emission schedule, limit rules
// and summary check a network writes into its own code and gives the distro
// module (D-197 to D-199). Nothing about them is stored or changed by a
// vote: the module reads a date's limits each time it checks a vote, a
// tally that would approve and a finalization (D-148), so a software
// upgrade that changes them changes the limits of every date not yet
// finalized. They read no state.
//
// The schedule follows the Network Implementation Guide's example: 18
// decimals, four-year calendar cycles from 2025-03-29, 10,500,000 tokens
// in the first cycle, halving each cycle. A day's amount is its cycle's
// total divided by the cycle's days (1,461 with a leap day, 1,460 without),
// truncated to 8 decimal places. The "network" type gets 0.80 of the day
// and "staking" 0.20, each truncated to 8 decimal places. The precision is
// the network's, not stored on chain (D-170). TestDistroSchedule compares
// the amounts with ones written out in the test, and TestDistroNetworkCheck
// runs the module's test helper (networktest.CheckNetwork) on them.

// distroScheduleOriginDay is 2025-03-29, the schedule's first day.
const distroScheduleOriginDay = 20176

// distroFirstCycleAmount is the first cycle's total: 10,500,000 tokens of
// 18 decimals.
var distroFirstCycleAmount = math.NewIntWithDecimal(10_500_000, 18).BigInt()

// distroUnit is the smallest amount at 8 decimal places of an 18-decimal
// coin: amounts are truncated to a multiple of it.
var distroUnit = big.NewInt(10_000_000_000)

// distroMaxCycles bounds the cycles the schedule pays in: from cycle 40 on
// a day's amount truncates to 0.
const distroMaxCycles = 64

// distroCycleStart is the first day of cycle n: March 29 of 2025 + 4n.
func distroCycleStart(n uint64) uint64 {
	return uint64(time.Date(2025+4*int(n), time.March, 29, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// distroCycle returns the cycle day falls in, from 0, and its length in
// days. day is on or after the origin.
func distroCycle(day uint32) (n, days uint64) {
	d := uint64(day)
	n = (d - distroScheduleOriginDay) / 1461
	for distroCycleStart(n+1) <= d {
		n++
	}
	for n > 0 && distroCycleStart(n) > d {
		n--
	}
	return n, distroCycleStart(n+1) - distroCycleStart(n)
}

// distroCycleDaily is every day's amount in cycle n of the given length:
// the cycle's total, the first cycle's halved n times, divided by its days,
// truncated to 8 decimal places.
func distroCycleDaily(n, days uint64) *big.Int {
	if n >= distroMaxCycles {
		return new(big.Int)
	}
	den := new(big.Int).Lsh(big.NewInt(1), uint(n))
	den.Mul(den, new(big.Int).SetUint64(days))
	return distroTruncate(new(big.Int).Quo(distroFirstCycleAmount, den))
}

func distroTruncate(x *big.Int) *big.Int {
	r := new(big.Int).Quo(x, distroUnit)
	return r.Mul(r, distroUnit)
}

// DistroScheduleForDay is the schedule's amount for day, in base units: 0
// before 2025-03-29.
func DistroScheduleForDay(day uint32) math.Int {
	if day < distroScheduleOriginDay {
		return math.ZeroInt()
	}
	return math.NewIntFromBigInt(distroCycleDaily(distroCycle(day)))
}

// DistroScheduleThroughDay is the sum of DistroScheduleForDay from
// 2025-03-29 through day, in base units: 0 before it. It sums each cycle in
// one step, never day by day, since every claim that pays asks for it.
func DistroScheduleThroughDay(day uint32) math.Int {
	if day < distroScheduleOriginDay {
		return math.ZeroInt()
	}
	last, _ := distroCycle(day)
	total := new(big.Int)
	for n := uint64(0); n <= last && n < distroMaxCycles; n++ {
		start, next := distroCycleStart(n), distroCycleStart(n+1)
		end := next - 1
		if end > uint64(day) {
			end = uint64(day)
		}
		total.Add(total, new(big.Int).Mul(distroCycleDaily(n, next-start), new(big.Int).SetUint64(end-start+1)))
	}
	return math.NewIntFromBigInt(total)
}

// distroTypeShares is each distribution type's share of the day's amount,
// in hundredths.
var distroTypeShares = map[string]int64{"network": 80, "staking": 20}

// DistroTypeAllocationForDay is a distribution type's allocation for day:
// its share of the day's amount, truncated to 8 decimal places. A type this
// app does not define is an error.
func DistroTypeAllocationForDay(distributionType string, day uint32) (math.Int, error) {
	share, ok := distroTypeShares[distributionType]
	if !ok {
		return math.Int{}, fmt.Errorf("no limit rule for distribution type %q", distributionType)
	}
	v := new(big.Int).Mul(DistroScheduleForDay(day).BigInt(), big.NewInt(share))
	return math.NewIntFromBigInt(distroTruncate(v.Quo(v, big.NewInt(100)))), nil
}

// distroLimits is this app's distrotypes.LimitRules.
type distroLimits struct{}

var _ distrotypes.LimitRules = distroLimits{}

// AllocationForDay implements distrotypes.LimitRules.
func (distroLimits) AllocationForDay(day uint32) (math.Int, error) {
	return DistroScheduleForDay(day), nil
}

// AllocationThroughDay implements distrotypes.LimitRules.
func (distroLimits) AllocationThroughDay(day uint32) (math.Int, error) {
	return DistroScheduleThroughDay(day), nil
}

// DistributionTypeAllocationForDay implements distrotypes.LimitRules.
func (distroLimits) DistributionTypeAllocationForDay(distributionType string, day uint32) (math.Int, error) {
	return DistroTypeAllocationForDay(distributionType, day)
}

// DistroLimitRules is this app's limit rules: the schedule above and the
// two types' shares of it.
var DistroLimitRules distrotypes.LimitRules = distroLimits{}

// The reasons this app's summary check gives, named like a network's
// actions, starting with the network's name.
const (
	DistroReasonStakingStandardOverHalf = "nodelabs.staking.standard_over_half"
	DistroReasonStakingExtendedOverHalf = "nodelabs.staking.extended_over_half"
)

// DistroStakingHalf is the most each half of a staking distribution can
// pay: half of the staking allocation, truncated to 8 decimal places.
func DistroStakingHalf(stakingAllocation math.Int) math.Int {
	v := new(big.Int).Quo(stakingAllocation.BigInt(), big.NewInt(2))
	return math.NewIntFromBigInt(distroTruncate(v))
}

// DistroStakingReasons is this app's summary rule over plain values, which
// the chain's summary check calls and the network's apps would call before
// voting: the standard half of a staking distribution
// (staking.validator and staking.delegator together) and its extended half
// (staking.extended.delegator) each pay at most DistroStakingHalf of the
// staking allocation for day. rewardTypeTotals maps a reward type to its
// total; a reward type not in it pays nothing. It returns the reasons the
// amounts break the rule, none when they keep it.
func DistroStakingReasons(day uint32, rewardTypeTotals map[string]math.Int) ([]string, error) {
	allocation, err := DistroTypeAllocationForDay("staking", day)
	if err != nil {
		return nil, err
	}
	half := DistroStakingHalf(allocation)
	sum := func(ids ...string) math.Int {
		s := math.ZeroInt()
		for _, id := range ids {
			if v, ok := rewardTypeTotals[id]; ok && !v.IsNil() {
				s = s.Add(v)
			}
		}
		return s
	}
	var reasons []string
	if sum("staking.validator", "staking.delegator").GT(half) {
		reasons = append(reasons, DistroReasonStakingStandardOverHalf)
	}
	if sum("staking.extended.delegator").GT(half) {
		reasons = append(reasons, DistroReasonStakingExtendedOverHalf)
	}
	return reasons, nil
}

// distroSummary is this app's distrotypes.SummaryCheck.
type distroSummary struct{}

var _ distrotypes.SummaryCheck = distroSummary{}

// Reasons implements distrotypes.SummaryCheck.
func (distroSummary) Reasons() []string {
	return []string{DistroReasonStakingStandardOverHalf, DistroReasonStakingExtendedOverHalf}
}

// CheckSummary implements distrotypes.SummaryCheck: DistroStakingReasons
// for a staking summary, and no reason for any other type.
func (distroSummary) CheckSummary(distributionType string, day uint32, summary distrotypes.DistributionSummary) ([]string, error) {
	if distributionType != "staking" {
		return nil, nil
	}
	totals := make(map[string]math.Int, len(summary.RewardTypeTotals))
	for _, t := range summary.RewardTypeTotals {
		totals[t.RewardType] = t.Amount
	}
	return DistroStakingReasons(day, totals)
}

// DistroSummaryCheck is this app's summary check (D-198).
var DistroSummaryCheck distrotypes.SummaryCheck = distroSummary{}

// distroLimitRules is what NewApp passes the distro keeper as its limit
// rules: DistroLimitRules. The measurement tests replace it before NewApp.
var distroLimitRules = func() distrotypes.LimitRules { return DistroLimitRules }
