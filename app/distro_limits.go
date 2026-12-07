package app

import (
	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// DistroLimitRules is this app's example of the emission limits a network
// writes into its own code and gives the distro module (D-61, D-62). Nothing
// about them is stored or changed by a vote: changing them takes a software
// upgrade, and a date already created keeps the figures it was created with
// (D-63).
//
// The example follows TSC's schedule: 18 decimals, origin 2025-03-29 (day
// 20,176), 10,500,000 tokens over each 1,461-day cycle, halving each cycle,
// split 0.80 to the "network" type and 0.20 to "staking", whose standard and
// extended reward types are each limited to half of its allocation. Those
// are the types this app defines (DistroTypes); the node refuses to start if
// the rules do not cover a defined type. The rules are written for 18
// decimals, and the module requires its base_decimals, set at genesis, to
// equal that: genesis import, the start-up checks and the creation of each
// distribution refuse a chain whose base_decimals is anything else. NewApp
// validates the rules and refuses to start if they are invalid.
var DistroLimitRules = limits.Rules{
	BaseDecimals: 18,
	Types: map[string][]limits.Rule{
		"network": {{FromDay: tscOriginDay, Base: tscSchedule, Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr("0.80")}}},
		"staking": {{FromDay: tscOriginDay, Base: tscSchedule, Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr("0.20")},
			RewardTypeLimits: []distrotypes.RewardTypeLimit{
				{ID: "standard", Share: math.LegacyMustNewDecFromStr("0.50"), RewardTypes: []string{"staking.validator", "staking.delegator"}},
				{ID: "extended", Share: math.LegacyMustNewDecFromStr("0.50"), RewardTypes: []string{"staking.extended.delegator"}},
			}}},
	},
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
