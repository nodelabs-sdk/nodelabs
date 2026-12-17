package app

import (
	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// DistroLimitRules is this app's example of the emission limits a network
// writes into its own code and gives the distro module (D-61, D-62). Nothing
// about them is stored or changed by a vote: the module reads a date's
// limits from them each time it checks a vote, a tally that would approve
// and a finalization (D-148), so a software upgrade that changes them
// changes the limits of every date not yet finalized. Plain limits.Rules
// gives limits for every algorithm; a network whose limits change with a
// new algorithm uses limits.Versioned instead (D-149).
//
// The example follows TSC's schedule: 18 decimals, origin 2025-03-29 (day
// 20,176), 10,500,000 tokens over each 1,461-day cycle, halving each cycle,
// split 0.80 to the "network" type and 0.20 to "staking", whose standard and
// extended reward types are each limited to half of its allocation. The
// whole schedule is the emission the module checks each date's types
// against together at finalization, and its minted total against at each
// claim (D-164 to D-166). Amounts are truncated to 8 decimal places in
// cycles 1 to 3, one more every 3 cycles after, up to 18: the precision is
// the network's, not stored on chain (D-170). Those
// are the types this app's algorithms list (DistroAlgorithms). If the rules
// fail for a defined type on its first date not yet finalized, genesis
// import refuses the chain and a restart only logs the failure (the
// start-up checks). The rules are written for
// 18 decimals, the decimals of DistroRewardDenom. The chain records no
// decimals and does not check this: the app's test does
// (TestDistroNetworkCheck, with limits.CheckNetwork). NewApp validates the
// rules and refuses to start if they are invalid.
var DistroLimitRules = limits.Rules{
	BaseDecimals: 18,
	Precision:    mustPrecision(limits.PrecisionByCycles(tscSchedule, 8, 3, 18)),
	Emission:     tscSchedule,
	Types: map[string][]limits.Rule{
		"network": {{FromDay: tscOriginDay, Base: tscSchedule, Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr("0.80")}}},
		"staking": {{FromDay: tscOriginDay, Base: tscSchedule, Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr("0.20")},
			RewardTypeLimits: []distrotypes.RewardTypeLimit{
				{ID: "standard", Share: math.LegacyMustNewDecFromStr("0.50"), RewardTypes: []string{"staking.validator", "staking.delegator"}},
				{ID: "extended", Share: math.LegacyMustNewDecFromStr("0.50"), RewardTypes: []string{"staking.extended.delegator"}},
			}}},
	},
}

// mustPrecision panics on an error building the precision steps: they are
// fixed code, so an error is a bug the first test run finds.
func mustPrecision(steps []limits.PrecisionStep, err error) []limits.PrecisionStep {
	if err != nil {
		panic(err)
	}
	return steps
}

// tscOriginDay is 2025-03-29.
const tscOriginDay = 20176

var tscSchedule = limits.Schedule{
	OriginDay:        tscOriginDay,
	CycleAmount:      math.NewIntWithDecimal(10_500_000, 18),
	CycleDays:        1461,
	DecayNumerator:   1,
	DecayDenominator: 2,
}
