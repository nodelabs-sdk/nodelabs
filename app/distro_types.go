package app

import (
	"fmt"

	"cosmossdk.io/core/store"
	"cosmossdk.io/math"

	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// DistroStartDate is the first date, YYYY-MM-DD UTC, of this app's
// distribution types. It is code: changing it takes a software upgrade, and
// once a type has distributions the node refuses to start with any other
// (the distro module's start-up checks). A build may set it with the
// linker, -X github.com/nodelabs-sdk/nodelabs/app.DistroStartDate=..., which
// the Makefile does when DISTRO_START_DATE is set, so a local chain can
// start its types on the day it is made (scripts/testnet.sh). Tests that
// start a chain on another date set it before NewApp.
var DistroStartDate = "2026-12-07"

// DistroRewardDenom is the denom this app's distro module pays rewards in.
const DistroRewardDenom = "anodelabs"

// DistroLicenseType is the license type this app's license group weighs:
// the one scripts/testnet.sh seeds.
const DistroLicenseType = "nodelabs.node"

// DistroThreshold is the threshold of this app's two enabled voter groups.
var DistroThreshold = math.LegacyMustNewDecFromStr("0.667")

// DistroConfig is this app's coded distro config (D-136): the module's
// defaults with this app's reward denom and its four voter groups, each
// defined here, as the module has no default groups (D-202). The license
// group is on at a 66.7% threshold, weighing each DistroLicenseType license
// at 1 with no per-holder cap (D-176); the validator group is on at 66.7%;
// the stakeholder and trusted groups are off, so their thresholds are 0
// (D-156). The voter groups are code: changing them takes a software
// upgrade (D-178). Fee exemptions for agent messages and self-claims are
// off. NewApp refuses to start if it is invalid.
func DistroConfig() distrotypes.Config {
	c := distrotypes.DefaultConfig()
	c.RewardDenom = DistroRewardDenom
	c.Voting.Groups = distrotypes.VoterGroups{
		License: &distrotypes.LicenseVoterGroup{
			Enabled: true, Threshold: DistroThreshold,
			Weights:            []distrotypes.LicenseWeight{{LicenseType: DistroLicenseType, Weight: math.LegacyOneDec()}},
			MaxWeightPerHolder: math.LegacyZeroDec(),
		},
		Validator:       &distrotypes.VoterGroup{Enabled: true, Threshold: DistroThreshold},
		Stakeholder:     &distrotypes.VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
		TrustedOperator: &distrotypes.VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
	}
	return c
}

// distroClaimCheck and distroNetworkActions are the claim check (D-179) and
// the network's own actions (D-182) NewApp passes the distro keeper: none,
// as this app has no network code of its own. Tests set them before NewApp
// to wire a network's code through NewKeeper as a network would.
// distroClaimCheck, when set, is given the distro module's own store: a
// shortcut of this test hook, which keeps its test records at a prefix the
// module leaves unused (types.FirstNetworkPrefix, 100 to 255). A network
// does not do this: the design asks it to keep its data in a store of its
// own (Network implementation guide 8.1), which the module never reads,
// exports or deletes.
var (
	distroClaimCheck     func(store.KVStoreService) distrotypes.ClaimCheck
	distroNetworkActions []distrotypes.NetworkAction
)

// distroConfig is what NewApp passes the distro keeper: DistroConfig. The
// measurement tests replace it before NewApp to measure a vote with the
// longest reward denomination.
var distroConfig = DistroConfig

// DistroAlgorithms is the algorithms this app defines (D-190, D-191):
// algorithm 1, effective from DistroStartDate, lists network, for node
// rewards, with the lite and trust node rewards, and staking, for validator
// and delegator rewards, with the delegator, extended delegator and
// validator rewards, each with no attribute fields. A type's first date is
// the effective date of the first algorithm that lists it, and its last
// date the day before the first later algorithm that leaves it out; a type
// left out never returns (D-193). Once a date has been voted under an
// algorithm, that algorithm must not change: a change takes a new
// algorithm, with a later number and effective date, added here beside the
// old one, which stays while any distribution under it is not closed
// (D-194). TestDistroAlgorithms compares them with a written-out copy.
// DistroLimitRules covers both types, and DistroSummaryCheck names the
// staking reward types.
func DistroAlgorithms() []distrotypes.Algorithm {
	start, err := distrotypes.DayFromDate(DistroStartDate)
	if err != nil {
		panic(fmt.Sprintf("invalid distro start date %q: %s", DistroStartDate, err))
	}
	rt := func(id string) distrotypes.AlgorithmRewardType {
		return distrotypes.AlgorithmRewardType{Id: id}
	}
	return []distrotypes.Algorithm{{
		Number:       1,
		EffectiveDay: start,
		DistributionTypes: []distrotypes.AlgorithmDistributionType{
			{Id: "network", RewardTypes: []distrotypes.AlgorithmRewardType{
				rt("network.node.lite"),
				rt("network.node.trust"),
			}},
			{Id: "staking", RewardTypes: []distrotypes.AlgorithmRewardType{
				rt("staking.delegator"),
				rt("staking.extended.delegator"),
				rt("staking.validator"),
			}},
		},
	}}
}

// DistroTreeFormats is this app's list of SDK Tree Format versions (D-173):
// version 1 from DistroStartDate, the first date the module handles, and the
// only version the module supports today. Which version a date uses is in
// each network's code and changes only with a software upgrade, which adds
// an entry with a later effective date and never removes one; an upgrade
// that schedules a new version should start it far enough ahead for
// operators to update their apps.
func DistroTreeFormats() distrotypes.TreeFormats {
	start, err := distrotypes.DayFromDate(DistroStartDate)
	if err != nil {
		panic(fmt.Sprintf("invalid distro start date %q: %s", DistroStartDate, err))
	}
	return distrotypes.TreeFormats{{Number: 1, EffectiveDay: start}}
}

// distroAlgorithms is what NewApp passes the distro keeper:
// DistroAlgorithms. Tests that need types or reward types of their own in
// code replace it before NewApp.
var distroAlgorithms = DistroAlgorithms
