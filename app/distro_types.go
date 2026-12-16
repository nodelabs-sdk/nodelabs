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

// DistroTypes is this app's distribution types (D-137), both from
// DistroStartDate with no last date: network, for node rewards, and
// staking, for validator and delegator rewards. Their reward types are
// defined per algorithm version (DistroAlgorithmVersions). DistroLimitRules
// covers both, and its staking reward-type limits name the staking reward
// types.
func DistroTypes() []distrotypes.DistributionType {
	start, err := distrotypes.DayFromDate(DistroStartDate)
	if err != nil {
		panic(fmt.Sprintf("invalid distro start date %q: %s", DistroStartDate, err))
	}
	return []distrotypes.DistributionType{
		{Id: "network", Description: "Node rewards", StartDay: start},
		{Id: "staking", Description: "Staking rewards", StartDay: start},
	}
}

// DistroAlgorithmVersions is the reward types of each algorithm version
// this app defines (FB-6): version 1, which DistroGenesis registers, gives
// network the lite and trust node rewards and staking the delegator,
// extended delegator and validator rewards, each with no attribute fields. A registered version's definitions must never
// change: a change takes a new version number, defined here beside the old
// one, which stays while any distribution under it is not closed.
// TestDistroAlgorithmVersionFingerprints pins each version's fingerprint.
func DistroAlgorithmVersions() []distrotypes.AlgorithmVersionDefinition {
	rt := func(id, description string) distrotypes.RewardType {
		return distrotypes.RewardType{Id: id, Description: description}
	}
	return []distrotypes.AlgorithmVersionDefinition{{
		Version: 1,
		DistributionTypes: []distrotypes.VersionRewardTypes{
			{DistributionType: "network", RewardTypes: []distrotypes.RewardType{
				rt("network.node.lite", "Rewards for lite nodes"),
				rt("network.node.trust", "Rewards for trust nodes"),
			}},
			{DistributionType: "staking", RewardTypes: []distrotypes.RewardType{
				rt("staking.delegator", "Rewards for delegators"),
				rt("staking.extended.delegator", "Rewards for extended delegators"),
				rt("staking.validator", "Rewards for validators"),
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

// distroTypes is what NewApp passes the distro keeper: DistroTypes. Tests
// that need a type of their own in code replace it before NewApp.
var distroTypes = DistroTypes

// distroAlgorithmVersions is what NewApp passes the distro keeper:
// DistroAlgorithmVersions. Tests that need reward types of their own in
// code replace it before NewApp.
var distroAlgorithmVersions = DistroAlgorithmVersions

// DistroGenesis is this app's default distro genesis: the module's default
// with base_decimals 18, the decimals DistroLimitRules is written in, and
// algorithm version 1 in effect
// from DistroStartDate, so the start-up checks pass for DistroTypes and
// DistroAlgorithmVersions.
func DistroGenesis() *distrotypes.GenesisState {
	start, err := distrotypes.DayFromDate(DistroStartDate)
	if err != nil {
		panic(fmt.Sprintf("invalid distro start date %q: %s", DistroStartDate, err))
	}
	gs := distrotypes.DefaultGenesis()
	gs.EmissionSettings.BaseDecimals = DistroLimitRules.BaseDecimals
	gs.AlgorithmVersions = []distrotypes.AlgorithmVersion{{
		Version: 1, EffectiveDay: start,
	}}
	return gs
}

// distroModuleBasic is the distro module as the app's basic manager holds
// it: the module, with DistroGenesis as its default genesis. The module's
// own default has no algorithm version and base_decimals 0, which this
// app's types and limit rules refuse, so `init`, and anything else that
// asks the basic manager for a default, gets this app's instead.
type distroModuleBasic struct{ *distro.AppModule }

// DefaultGenesis returns DistroGenesis.
func (distroModuleBasic) DefaultGenesis(cdc codec.JSONCodec) json.RawMessage {
	return cdc.MustMarshalJSON(DistroGenesis())
}
