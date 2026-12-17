package app

import (
	"encoding/json"
	"fmt"

	"cosmossdk.io/core/store"
	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/codec"

	"github.com/nodelabs-sdk/nodelabs/x/distro"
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

// DistroConfig is this app's coded distro config (D-136): the module's
// defaults with this app's reward denom, and the license group, which is on
// by default, weighing each DistroLicenseType license at 1 with no
// per-holder cap (D-176). The voter groups are code: changing them takes a
// software upgrade (D-178). NewApp refuses to start if it is invalid.
func DistroConfig() distrotypes.Config {
	c := distrotypes.DefaultConfig()
	c.RewardDenom = DistroRewardDenom
	c.Voting.Groups.License.Weights = []distrotypes.LicenseWeight{{LicenseType: DistroLicenseType, Weight: math.LegacyOneDec()}}
	return c
}

// distroClaimCheck and distroNetworkActions are the claim check (D-179) and
// the network's own actions (D-182) NewApp passes the distro keeper: none,
// as this app has no network code of its own. distroClaimCheck, when set,
// is given the distro module's store, whose prefixes from 128 up are a
// network's own. Tests set them before NewApp to wire a network's code
// through NewKeeper as a network would.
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
// DistroLimitRules covers both types, and its staking reward-type limits
// name the staking reward types.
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

// DistroTreeFormats is this app's SDK Tree Format version for each date
// (D-173): version 1 for every date, the only version the module supports
// today. Which version a date uses is in each network's code and changes
// only with a software upgrade; an upgrade that schedules a new version
// should start it far enough ahead for operators to update their apps.
var DistroTreeFormats = distrotypes.OneTreeFormat(1)

// distroAlgorithms is what NewApp passes the distro keeper:
// DistroAlgorithms. Tests that need types or reward types of their own in
// code replace it before NewApp.
var distroAlgorithms = DistroAlgorithms

// DistroGenesis is this app's default distro genesis: the module's default
// with base_decimals 18, the decimals DistroLimitRules is written in, so
// the start-up checks pass for DistroAlgorithms.
func DistroGenesis() *distrotypes.GenesisState {
	gs := distrotypes.DefaultGenesis()
	gs.EmissionSettings.BaseDecimals = DistroLimitRules.BaseDecimals
	return gs
}

// distroModuleBasic is the distro module as the app's basic manager holds
// it: the module, with DistroGenesis as its default genesis. The module's
// own default has base_decimals 0, which this app's limit rules refuse, so `init`, and anything else that
// asks the basic manager for a default, gets this app's instead.
type distroModuleBasic struct{ *distro.AppModule }

// DefaultGenesis returns DistroGenesis.
func (distroModuleBasic) DefaultGenesis(cdc codec.JSONCodec) json.RawMessage {
	return cdc.MustMarshalJSON(DistroGenesis())
}
