package app

import (
	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// License-weighted governance: every proposal must pass the license check as
// well as the stake tally (x/license/govtally, docs/gov-license-threshold-plan.md).
//
// The counted types, their weights and the per-holder cap are fixed here in
// code rather than held as params: a param for them would be attack surface,
// and type ids differ between chains. Changing any of them needs an upgrade
// whose handler runs LicenseKeeper.RebuildCappedVotingTotal; the stored
// fingerprint makes the startup guard and the invariants fail otherwise.
const (
	// LicenseTypeFullNode is the full node license type. Each active one is
	// licenseUnitsFullNode units of governance weight.
	LicenseTypeFullNode = "nodelabs.node.trust"
	// LicenseTypeNanoNode is the nano node license type, 1/20 of a full node.
	LicenseTypeNanoNode = "nodelabs.node.nano"

	licenseUnitsFullNode = 20
	licenseUnitsNanoNode = 1
	// licenseHolderCap is the most units one holder votes with: 200 full-node
	// equivalents, across both types combined.
	licenseHolderCap = 4000
)

// LicenseVotingConfig is the voting configuration the license keeper is
// built with.
func LicenseVotingConfig() licensetypes.VotingConfig {
	return licensetypes.VotingConfig{
		CountedTypes: []licensetypes.CountedType{
			{ID: LicenseTypeFullNode, Weight: licenseUnitsFullNode},
			{ID: LicenseTypeNanoNode, Weight: licenseUnitsNanoNode},
		},
		Cap: licenseHolderCap,
	}
}
