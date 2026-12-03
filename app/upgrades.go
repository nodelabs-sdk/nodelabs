package app

import (
	"context"
	"fmt"

	storetypes "cosmossdk.io/store/types"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	feeexempttypes "github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

// UpgradeNameDenormalizedCounts runs the license and network v1->v2
// migrations: x/license backfills ActiveLicenseCounts, and x/network replaces
// its RecentNodeActivity index with RecentNodeCounts windows. Together they
// make MsgActivateNode's gas independent of fleet size. Both modules keep
// their store keys (only prefixes inside them change), so no store upgrades
// are needed.
//
// Run by this binary, the module migrations go on past version 2: x/network
// also runs 2->3, which drops the caps on a zero-fee transaction from its
// settings, and x/feeexempt is created. So this handler is the same as
// UpgradeNameFeeExempt's: it reads the caps first, runs the migrations, then
// imports the caps with the same gas floor (which replaces the cap raise the
// handler used to make on max_gasless_gas), and the store loader adds the
// feeexempt store for it too. Which of the two names this app ships is open
// question FE-2 in docs/fee-exemption-implementation-plan.md.
//
// TODO: rename to the release's upgrade name before proposing it.
const UpgradeNameDenormalizedCounts = "v2-denormalized-counts"

// UpgradeNameFeeExempt moves the caps on a zero-fee transaction from the
// x/network settings into the new x/feeexempt module: it adds the feeexempt
// store, reads the caps with the version 2 settings type, runs the module
// migrations (x/network 2->3 drops the three fields; x/feeexempt is created
// with default settings), then writes the caps into x/feeexempt.
//
// TODO: rename to the release's upgrade name before proposing it.
const UpgradeNameFeeExempt = "v3-fee-exempt"

// upgradeMinFeeExemptGas is the lowest max_gas UpgradeNameFeeExempt leaves.
// A MsgActivateNode costs ~60.5k gas per message inside a zero-fee tx plus
// ~47k of per-tx overhead (measured on a localnet), so the old 300k default
// admitted only 4 activations per tx against max_msgs = 10. 700k fits 10
// (~652k) with headroom. A chain that already runs a higher cap keeps it:
// the upgrade must never tighten a value governance chose.
const upgradeMinFeeExemptGas = 700_000

// feeExemptUpgradeNames are the upgrades that, run by this binary, take
// x/network to version 3 and add x/feeexempt. Each runs upgradeFeeExempt and
// adds the feeexempt store.
var feeExemptUpgradeNames = []string{UpgradeNameDenormalizedCounts, UpgradeNameFeeExempt}

func (app *NodelabsApp) RegisterUpgradeHandlers() {
	for _, name := range feeExemptUpgradeNames {
		app.UpgradeKeeper.SetUpgradeHandler(name, app.upgradeFeeExempt)
	}
}

// upgradeFeeExempt is the handler of every name in feeExemptUpgradeNames.
// The three steps are the ones any chain's handler takes; only the gas floor
// is this app's choice.
func (app *NodelabsApp) upgradeFeeExempt(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
	// 1. Read the caps before anything rewrites the x/network settings.
	maxGas, maxMsgs, maxTxBytes, err := app.NetworkKeeper.LegacyFeeExemptCaps(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the fee-exempt caps from x/network: %w", err)
	}

	// 2. Run the migrations: x/network 2->3 and x/feeexempt's genesis.
	vm, err := app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
	if err != nil {
		return nil, err
	}

	// 3. Write the caps into x/feeexempt.
	maxGas = max(maxGas, upgradeMinFeeExemptGas)
	if err := app.FeeExemptKeeper.ImportCaps(ctx, maxGas, maxMsgs, maxTxBytes); err != nil {
		return nil, fmt.Errorf("import the fee-exempt caps: %w", err)
	}
	return vm, nil
}

// setUpgradeStoreLoader adds the stores an upgrade introduces when the node
// restarts at that upgrade's height. It must run before the app loads its
// latest version.
//
// An app built without a home directory (the CLI's throwaway app) is not a
// node and skips this: reading the upgrade info would create a "data"
// directory in the working directory.
func (app *NodelabsApp) setUpgradeStoreLoader(homePath string) {
	if homePath == "" {
		return
	}
	plan, err := app.UpgradeKeeper.ReadUpgradeInfoFromDisk()
	if err != nil {
		panic(fmt.Sprintf("failed to read upgrade info from disk: %s", err))
	}
	if upgrades := storeUpgradesFor(plan.Name); upgrades != nil && !app.UpgradeKeeper.IsSkipHeight(plan.Height) {
		app.SetStoreLoader(upgradetypes.UpgradeStoreLoader(plan.Height, upgrades))
	}
}

// storeUpgradesFor returns the store changes the named upgrade makes, nil
// for an upgrade that makes none.
func storeUpgradesFor(name string) *storetypes.StoreUpgrades {
	for _, n := range feeExemptUpgradeNames {
		if name == n {
			return &storetypes.StoreUpgrades{Added: []string{feeexempttypes.StoreKey}}
		}
	}
	return nil
}
