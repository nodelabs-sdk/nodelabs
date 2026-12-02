package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/appmodule"
	"cosmossdk.io/core/header"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	upgradetypes "cosmossdk.io/x/upgrade/types"

	dbm "github.com/cosmos/cosmos-db"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func newTestApp(t *testing.T) *NodelabsApp {
	t.Helper()
	return NewApp(log.NewNopLogger(), dbm.NewMemDB(), nil, true, simtestutil.EmptyAppOptions{})
}

// blockCtx is a context for one block at height h and time tm, on the app's
// committed store.
func blockCtx(app *NodelabsApp, h int64, tm time.Time) sdk.Context {
	return app.NewUncachedContext(false, cmtproto.Header{Height: h, Time: tm}).
		WithHeaderInfo(header.Info{Height: h, Time: tm}).
		WithEventManager(sdk.NewEventManager())
}

// preBlock runs the first two PreBlockers, x/upgrade's and distro's, as
// FinalizeBlock does. The others need state this test does not build.
func preBlock(t *testing.T, app *NodelabsApp, ctx sdk.Context) {
	t.Helper()
	for _, name := range app.ModuleManager.OrderPreBlockers[:2] {
		_, err := app.ModuleManager.Modules[name].(appmodule.HasPreBlocker).PreBlock(ctx)
		require.NoError(t, err, name)
	}
}

func dayOf(t *testing.T, date string) uint32 {
	t.Helper()
	d, err := distrotypes.DayFromDate(date)
	require.NoError(t, err)
	return d
}

// configureDistro imports a working distro genesis: one type, "network",
// from 2026-11-01, with a version covering it.
func configureDistro(t *testing.T, app *NodelabsApp, ctx sdk.Context) {
	t.Helper()
	gs := distrotypes.DefaultGenesis()
	gs.Params.ChallengeBond = sdk.NewInt64Coin("stake", 1000)
	gs.Params.RewardDenom = "atoken"
	gs.EmissionSettings.BaseDecimals = 18
	start := dayOf(t, "2026-11-01")
	gs.AlgorithmVersions = []distrotypes.AlgorithmVersion{{Version: 1, Precision: 8, ActivationDay: start}}
	gs.DistributionTypes = []distrotypes.DistributionType{{Id: "network", StartDay: start, Enabled: true,
		LimitRules: []distrotypes.LimitRule{{FromDay: start,
			Base: distrotypes.BaseSchedule{OriginDay: start, CycleAmount: math.NewInt(1_000_000_000), CycleDays: 365,
				DecayNumerator: 1, DecayDenominator: 2},
			Shares: []math.LegacyDec{math.LegacyOneDec()}}}}}
	gs.TypeStates = []distrotypes.TypeState{{DistributionType: "network"}}
	require.NoError(t, app.DistroKeeper.InitGenesis(ctx, gs))
}

// DV2.R52 AC1, DV2.R281: the wired order puts distro's PreBlocker straight
// after x/upgrade's.
func TestPreBlockerOrder(t *testing.T) {
	app := newTestApp(t)
	require.Equal(t, []string{upgradetypes.ModuleName, distrotypes.ModuleName}, app.ModuleManager.OrderPreBlockers[:2])
	require.NoError(t, distro.CheckPreBlockerOrder(app.ModuleManager.OrderPreBlockers))
	_, ok := app.ModuleManager.Modules[distrotypes.ModuleName].(appmodule.HasPreBlocker)
	require.True(t, ok)
	// No end-of-block work (DV2.R58).
	_, hasEndBlock := app.ModuleManager.Modules[distrotypes.ModuleName].(appmodule.HasEndBlocker)
	require.False(t, hasEndBlock)
}

// The app refuses to start with distro's PreBlocker anywhere but straight
// after x/upgrade's (O-26).
func TestAppRefusesWrongPreBlockerOrder(t *testing.T) {
	saved := preBlockerOrder
	defer func() { preBlockerOrder = saved }()
	for name, order := range map[string][]string{
		"distro first":        {distrotypes.ModuleName, upgradetypes.ModuleName, authtypes.ModuleName, evmtypes.ModuleName},
		"distro after auth":   {upgradetypes.ModuleName, authtypes.ModuleName, distrotypes.ModuleName, evmtypes.ModuleName},
		"distro last":         {upgradetypes.ModuleName, authtypes.ModuleName, evmtypes.ModuleName, distrotypes.ModuleName},
		"distro listed twice": {upgradetypes.ModuleName, distrotypes.ModuleName, authtypes.ModuleName, evmtypes.ModuleName, distrotypes.ModuleName},
	} {
		preBlockerOrder = order
		err := distro.CheckPreBlockerOrder(order)
		require.Error(t, err, name)
		require.PanicsWithError(t, err.Error(), func() { newTestApp(t) }, name)
	}
}

// The distro module account mints and burns (DV2.R237) and cannot receive
// funds through the bank module.
func TestDistroModuleAccount(t *testing.T) {
	app := newTestApp(t)
	ctx := blockCtx(app, 1, time.Now())
	acc := app.AccountKeeper.GetModuleAccount(ctx, distrotypes.ModuleName)
	require.NotNil(t, acc)
	require.True(t, acc.HasPermission(authtypes.Minter))
	require.True(t, acc.HasPermission(authtypes.Burner))
	require.True(t, app.BankKeeper.BlockedAddr(authtypes.NewModuleAddress(distrotypes.ModuleName)))
}

// DV2.R53 AC2, DV2.R54 AC2, DV2.R284: an upgrade whose block is the first
// after midnight records the snapshot and creates the day's distributions
// from the pre-migration state, when the handler calls RecordDueSnapshots
// before its migrations. This app registers no upgrade handlers, so the test
// registers one that does what a chain's own handler must.
func TestUpgradeAtFirstBlockAfterMidnight(t *testing.T) {
	app := newTestApp(t)
	configureDistro(t, app, blockCtx(app, 1, time.Time{}))
	preBlock(t, app, blockCtx(app, 99, time.Date(2026, 11, 14, 23, 0, 0, 0, time.UTC)))
	preBlock(t, app, blockCtx(app, 100, time.Date(2026, 11, 14, 23, 59, 57, 0, time.UTC)))

	// A migration that changes what distribution creation reads: the
	// voting period, the thresholds, and whether the type is enabled.
	const name = "test-midnight-upgrade"
	app.UpgradeKeeper.SetUpgradeHandler(name, func(ctx context.Context, _ upgradetypes.Plan, vm module.VersionMap) (module.VersionMap, error) {
		if err := app.DistroKeeper.RecordDueSnapshots(ctx); err != nil {
			return nil, err
		}
		p, err := app.DistroKeeper.GetParams(ctx)
		if err != nil {
			return nil, err
		}
		p.VotingPeriodHours = 1
		p.LicenseGroup.Threshold = math.LegacyMustNewDecFromStr("0.9")
		if err := app.DistroKeeper.Params.Set(ctx, p); err != nil {
			return nil, err
		}
		t, err := app.DistroKeeper.DistributionTypes.Get(ctx, "network")
		if err != nil {
			return nil, err
		}
		t.Enabled = false
		return vm, app.DistroKeeper.DistributionTypes.Set(ctx, "network", t)
	})
	require.NoError(t, app.UpgradeKeeper.ScheduleUpgrade(blockCtx(app, 100, time.Time{}), upgradetypes.Plan{Name: name, Height: 101}))

	ctx := blockCtx(app, 101, time.Date(2026, 11, 15, 0, 0, 2, 0, time.UTC))
	preBlock(t, app, ctx)

	done, err := app.UpgradeKeeper.GetDoneHeight(ctx, name)
	require.NoError(t, err)
	require.Equal(t, int64(101), done)
	snap, err := app.DistroKeeper.Snapshots.Get(ctx, dayOf(t, "2026-11-14"))
	require.NoError(t, err)
	require.Equal(t, int64(100), snap.SnapshotHeight)
	require.Equal(t, time.Date(2026, 11, 14, 23, 59, 57, 0, time.UTC), snap.SnapshotTime)
	d, err := app.DistroKeeper.Distributions.Get(ctx, collections.Join("network", dayOf(t, "2026-11-14")))
	require.NoError(t, err, "created although the migration disabled the type")
	require.Equal(t, time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC), d.ApproveAfter, "the pre-migration voting period")
	require.Equal(t, distrotypes.DefaultLicenseThreshold, d.Thresholds.License.Threshold, "the pre-migration threshold")
	// Recorded once: distro's own PreBlocker found nothing left to do.
	require.Len(t, eventsOfType(ctx, distrotypes.EventTypeSnapshotRecorded), 1)
	require.Len(t, eventsOfType(ctx, distrotypes.EventTypeDistributionCreated), 1)
}

func eventsOfType(ctx sdk.Context, typ string) []sdk.Event {
	var out []sdk.Event
	for _, e := range ctx.EventManager().Events() {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

// An upgrade that adds distro to a running chain initialises it from its
// default genesis: inert, with no owner and no type, and the module's first
// block rule applied. This app registers no upgrade handlers, so the test
// registers the handler a chain's own app would: the module migrations.
func TestDistroV2UpgradeAddsInertModule(t *testing.T) {
	app := newTestApp(t)
	ctx := blockCtx(app, 10, time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	fromVM := app.ModuleManager.GetVersionMap()
	delete(fromVM, distrotypes.ModuleName)
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, fromVM))
	const name = "test-add-distro"
	app.UpgradeKeeper.SetUpgradeHandler(name, func(ctx context.Context, _ upgradetypes.Plan, vm module.VersionMap) (module.VersionMap, error) {
		return app.ModuleManager.RunMigrations(ctx, app.Configurator(), vm)
	})
	require.NoError(t, app.UpgradeKeeper.ScheduleUpgrade(ctx, upgradetypes.Plan{Name: name, Height: 11}))

	ctx = blockCtx(app, 11, time.Date(2026, 12, 2, 12, 0, 5, 0, time.UTC))
	preBlock(t, app, ctx)

	vm, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(distro.ConsensusVersion), vm[distrotypes.ModuleName])
	gs, err := app.DistroKeeper.ExportGenesis(ctx)
	require.NoError(t, err)
	require.NoError(t, gs.Validate())
	require.False(t, gs.Params.Configured())
	require.Empty(t, gs.Params.Owner)
	require.Empty(t, gs.DistributionTypes)
	require.Equal(t, dayOf(t, "2026-12-01"), gs.LastSnapshotDay.Day)
	require.Empty(t, gs.Snapshots)
}
