package app

import (
	"context"
	"fmt"

	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	licensekeeper "github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// UpgradeNameDenormalizedCounts runs the license and network v1->v2
// migrations: x/license backfills ActiveLicenseCounts, and x/network replaces
// its RecentNodeActivity index with RecentNodeCounts windows. Together they
// make MsgActivateNode's gas independent of fleet size. Both modules keep
// their store keys (only prefixes inside them change), so no store upgrades
// are needed.
//
// It also raises the network module's max_gasless_gas to
// upgradeMaxGaslessGas; see there.
//
// TODO: rename to the release's upgrade name before proposing it.
const UpgradeNameDenormalizedCounts = "v2-denormalized-counts"

// upgradeMaxGaslessGas is the gasless gas cap this upgrade sets. A
// MsgActivateNode costs ~60.5k gas per message inside a gasless tx plus ~47k
// of per-tx overhead (measured on a localnet), so the old 300k cap admitted
// only 4 activations per tx against max_gasless_msgs = 10. 700k fits 10
// (~652k) with headroom. The cap only bounds a single tx's share of a block;
// gasless spam is bounded by the license-derived admission quotas.
const upgradeMaxGaslessGas = 700_000

// UpgradeNameLicenseGovernance turns on license-weighted governance: from the
// upgrade block every proposal, including any already in its voting period,
// must pass the license check as well as the stake tally. It ships as its own
// upgrade.
//
// x/license's v2->v3 migration backfills the capped voting total. The new
// state lives in the existing license store, so no store upgrade is needed.
//
// TODO: rename to the release's upgrade name before proposing it.
const UpgradeNameLicenseGovernance = "v3-license-governance"

// RegisterUpgradeHandlers registers the chain's upgrade handlers.
//
// Every handler must end with app.finishLicenseGovernance(ctx) after
// RunMigrations. The license check is switched on by the binary's voting
// configuration, not by any one upgrade: whichever handler first runs on a
// binary with that configuration must store the voting params, and every
// handler must re-run the startup guard, which includes the check that the
// capped voting total was built under this binary's configuration (LG-3).
// A handler that changes the voting configuration (counted types, weights or
// cap in app/license_voting.go) must call
// app.LicenseKeeper.RebuildCappedVotingTotal before finishLicenseGovernance,
// or the guard fails and the chain halts at the upgrade height.
func (app NodelabsApp) RegisterUpgradeHandlers() {
	app.UpgradeKeeper.SetUpgradeHandler(
		UpgradeNameDenormalizedCounts,
		func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
			vm, err := app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
			if err != nil {
				return nil, err
			}
			if err := app.raiseMaxGaslessGas(ctx, upgradeMaxGaslessGas); err != nil {
				return nil, err
			}
			// On a chain still at x/license v1 the migrations above include
			// 2->3, which turns the license check on.
			if err := app.finishLicenseGovernance(ctx); err != nil {
				return nil, err
			}
			return vm, nil
		},
	)

	app.UpgradeKeeper.SetUpgradeHandler(
		UpgradeNameLicenseGovernance,
		func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
			vm, err := app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
			if err != nil {
				return nil, err
			}
			if err := app.finishLicenseGovernance(ctx); err != nil {
				return nil, err
			}
			return vm, nil
		},
	)
}

// finishLicenseGovernance is the step every upgrade handler ends with; see
// RegisterUpgradeHandlers.
func (app NodelabsApp) finishLicenseGovernance(ctx context.Context) error {
	return finishLicenseGovernance(ctx, app.LicenseKeeper, app.GovKeeper.Params.Get)
}

// finishLicenseGovernance stores the voting params if the keeper has a voting
// configuration and none are stored, copying gov's live quorum, threshold and
// expedited threshold (LG-2) so the license check starts at the stake check's
// values whatever governance has set them to; after that the two sets are
// independent and stored params are never overwritten. It then runs the
// startup guard. A failed guard halts the chain at the upgrade height, which
// is the standard failure for a handler and far better than a chain on which
// no proposal can ever pass again.
//
// Gov allows a quorum of zero; the license quorum may not be zero. If gov's
// live values fail the license validation the upgrade fails rather than
// inventing a value.
func finishLicenseGovernance(ctx context.Context, lk licensekeeper.Keeper, govParams func(context.Context) (govv1.Params, error)) error {
	if _, ok := lk.VotingConfig(); ok {
		stored, err := lk.HasVotingParams(ctx)
		if err != nil {
			return err
		}
		if !stored {
			gp, err := govParams(ctx)
			if err != nil {
				return fmt.Errorf("read gov params: %w", err)
			}
			vp := licensetypes.VotingParams{
				Quorum:             gp.Quorum,
				Threshold:          gp.Threshold,
				ExpeditedThreshold: gp.ExpeditedThreshold,
			}
			if err := vp.Validate(); err != nil {
				return fmt.Errorf("gov's live quorum and thresholds cannot be used as license voting params: %w", err)
			}
			if err := lk.VotingParams.Set(ctx, vp); err != nil {
				return err
			}
		}
	}
	return lk.CheckGovernanceStartup(ctx)
}

// raiseMaxGaslessGas sets the network module's max_gasless_gas to at least
// floor, leaving every other param untouched. A chain that already runs a
// higher cap keeps it: the upgrade must never tighten a value governance chose.
func (app NodelabsApp) raiseMaxGaslessGas(ctx context.Context, floor uint64) error {
	params, err := app.NetworkKeeper.GetParams(ctx)
	if err != nil {
		return fmt.Errorf("read network params: %w", err)
	}
	if params.MaxGaslessGas >= floor {
		return nil
	}
	params.MaxGaslessGas = floor
	if err := params.Validate(); err != nil {
		return fmt.Errorf("network params after raising max_gasless_gas: %w", err)
	}
	return app.NetworkKeeper.Params.Set(ctx, params)
}
