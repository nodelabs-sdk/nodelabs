package app

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"
	cmted25519 "github.com/cometbft/cometbft/crypto/ed25519"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	cmttypes "github.com/cometbft/cometbft/types"
	dbm "github.com/cosmos/cosmos-db"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/appmodule"
	"cosmossdk.io/core/header"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	upgradetypes "cosmossdk.io/x/upgrade/types"

	"github.com/cosmos/cosmos-sdk/baseapp"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"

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

func dayOf(t *testing.T, date string) uint32 {
	t.Helper()
	d, err := distrotypes.DayFromDate(date)
	require.NoError(t, err)
	return d
}

// distroGenesis is a working distro genesis: the "network" type of
// DistroLimitRules from start, base_decimals 18 and version 1 at precision 8
// covering it.
func distroGenesis(start uint32) *distrotypes.GenesisState {
	gs := distrotypes.DefaultGenesis()
	gs.Params.ChallengeBond = sdk.NewInt64Coin("stake", 1000)
	gs.Params.RewardDenom = "atoken"
	gs.EmissionSettings.BaseDecimals = 18
	gs.AlgorithmVersions = []distrotypes.AlgorithmVersion{{Version: 1, Precision: 8, ActivationDay: start}}
	gs.DistributionTypes = []distrotypes.DistributionType{{Id: "network", StartDay: start, Enabled: true}}
	gs.TypeStates = []distrotypes.TypeState{{DistributionType: "network", LastFinalizedDay: start - 1}}
	return gs
}

// distroChildEnv names the test a child process runs. See inOwnProcess.
const distroChildEnv = "NODELABS_DISTRO_CHAIN_TEST"

// inOwnProcess runs the calling test again in a child process of the test
// binary and reports whether this is that child. cosmos/evm sets
// process-wide EVM configuration in its InitGenesis and refuses to set it
// twice outside builds tagged "test", so each test that starts its own chain
// with InitChain runs in a process of its own. The parent passes when the
// child does.
func inOwnProcess(t *testing.T) bool {
	t.Helper()
	if os.Getenv(distroChildEnv) == t.Name() {
		return true
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.count=1")
	cmd.Env = append(os.Environ(), distroChildEnv+"="+t.Name())
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	require.True(t, strings.Contains(string(out), "--- PASS: "+t.Name()), "%s", out)
	return false
}

// distroChain is a whole app on an in-memory database, started by InitChain
// at genesisTime with distroGenesis for the day genesisTime falls in. Blocks
// run through FinalizeBlock and Commit, so every PreBlocker and BeginBlocker
// runs in the app's order.
type distroChain struct {
	app    *NodelabsApp
	height int64
	time   time.Time
}

func newDistroChain(t *testing.T, genesisTime time.Time) *distroChain {
	t.Helper()
	app := NewApp(log.NewNopLogger(), dbm.NewMemDB(), nil, true,
		simtestutil.AppOptionsMap{"home": t.TempDir()}, baseapp.SetChainID(testChainID))

	valSet := cmttypes.NewValidatorSet([]*cmttypes.Validator{cmttypes.NewValidator(cmted25519.GenPrivKey().PubKey(), 1)})
	valAcc := newTestAccount()
	genAcc := authtypes.NewBaseAccount(valAcc.addr, valAcc.priv.PubKey(), 0, 0)
	balance := banktypes.Balance{
		Address: valAcc.addr.String(),
		Coins:   sdk.NewCoins(sdk.NewCoin(sdk.DefaultBondDenom, math.NewInt(100_000_000_000_000))),
	}
	genesis, err := simtestutil.GenesisStateWithValSet(app.AppCodec(), app.DefaultGenesis(), valSet, []authtypes.GenesisAccount{genAcc}, balance)
	require.NoError(t, err)
	// The EVM module needs metadata for its denom.
	evmGenesis := NewEVMGenesisState()
	var bankGenesis banktypes.GenesisState
	app.AppCodec().MustUnmarshalJSON(genesis[banktypes.ModuleName], &bankGenesis)
	bankGenesis.DenomMetadata = append(bankGenesis.DenomMetadata, banktypes.Metadata{
		Description: "test EVM denom",
		DenomUnits: []*banktypes.DenomUnit{
			{Denom: evmGenesis.Params.EvmDenom, Exponent: 0},
			{Denom: "atom", Exponent: 18},
		},
		Base: evmGenesis.Params.EvmDenom, Display: "atom", Name: "Atom", Symbol: "ATOM",
	})
	genesis[banktypes.ModuleName] = app.AppCodec().MustMarshalJSON(&bankGenesis)
	genesis[distrotypes.ModuleName] = app.AppCodec().MustMarshalJSON(distroGenesis(uint32(distrotypes.DayOf(genesisTime))))
	stateBytes, err := json.Marshal(genesis)
	require.NoError(t, err)

	_, err = app.InitChain(&abci.RequestInitChain{
		ChainId:         testChainID,
		Time:            genesisTime,
		Validators:      []abci.ValidatorUpdate{},
		ConsensusParams: simtestutil.DefaultConsensusParams,
		AppStateBytes:   stateBytes,
		InitialHeight:   1,
	})
	require.NoError(t, err)
	return &distroChain{app: app, time: genesisTime}
}

// blockAt produces and commits the next block at time tm and returns its
// block-level events.
func (c *distroChain) blockAt(t *testing.T, tm time.Time) []abci.Event {
	t.Helper()
	c.height++
	c.time = tm
	res, err := c.app.FinalizeBlock(&abci.RequestFinalizeBlock{Height: c.height, Time: tm})
	require.NoError(t, err)
	_, err = c.app.Commit()
	require.NoError(t, err)
	return res.Events
}

func (c *distroChain) queryCtx() sdk.Context {
	return c.app.NewContextLegacy(true, cmtproto.Header{ChainID: testChainID, Height: c.height, Time: c.time})
}

func (c *distroChain) distribution(t *testing.T, date string) distrotypes.Distribution {
	t.Helper()
	d, err := c.app.DistroKeeper.Distributions.Get(c.queryCtx(), collections.Join("network", dayOf(t, date)))
	require.NoError(t, err)
	return d
}

func countEvents(events []abci.Event, typ string) int {
	n := 0
	for _, e := range events {
		if e.Type == typ {
			n++
		}
	}
	return n
}

// The module's block work is a BeginBlocker, not a PreBlocker, and it has
// no EndBlocker. The app wires no start-up check of its position.
func TestDistroIsABeginBlocker(t *testing.T) {
	app := newTestApp(t)
	m := app.ModuleManager.Modules[distrotypes.ModuleName]
	_, isBegin := m.(appmodule.HasBeginBlocker)
	require.True(t, isBegin)
	_, isPre := m.(appmodule.HasPreBlocker)
	require.False(t, isPre)
	_, hasEndBlock := m.(appmodule.HasEndBlocker)
	require.False(t, hasEndBlock)
	require.NotContains(t, app.ModuleManager.OrderPreBlockers, distrotypes.ModuleName)
	require.Contains(t, app.ModuleManager.OrderBeginBlockers, distrotypes.ModuleName)
}

// The app starts with the module's BeginBlock in any position: first, in
// the middle or last, the chain crosses midnight, records the snapshot and
// opens the new date (D-8). Each position runs in its own process.
func TestDistroBeginBlockFirst(t *testing.T) {
	if inOwnProcess(t) {
		checkBeginBlockPosition(t, func(others []string) []string {
			return append([]string{distrotypes.ModuleName}, others...)
		})
	}
}

func TestDistroBeginBlockMiddle(t *testing.T) {
	if inOwnProcess(t) {
		checkBeginBlockPosition(t, func(others []string) []string {
			mid := len(others) / 2
			return append(append(append([]string{}, others[:mid]...), distrotypes.ModuleName), others[mid:]...)
		})
	}
}

func TestDistroBeginBlockLast(t *testing.T) {
	if inOwnProcess(t) {
		checkBeginBlockPosition(t, func(others []string) []string {
			return append(append([]string{}, others...), distrotypes.ModuleName)
		})
	}
}

func checkBeginBlockPosition(t *testing.T, place func(others []string) []string) {
	saved := beginBlockerOrder
	defer func() { beginBlockerOrder = saved }()
	var others []string
	for _, name := range saved {
		if name != distrotypes.ModuleName {
			others = append(others, name)
		}
	}
	order := place(others)
	beginBlockerOrder = order
	genesisTime := time.Date(2026, 11, 14, 23, 59, 40, 0, time.UTC)
	c := newDistroChain(t, genesisTime)
	require.Equal(t, order, c.app.ModuleManager.OrderBeginBlockers)
	c.blockAt(t, genesisTime)
	c.blockAt(t, genesisTime.Add(10*time.Second))
	events := c.blockAt(t, time.Date(2026, 11, 15, 0, 0, 3, 0, time.UTC))
	require.Equal(t, 1, countEvents(events, distrotypes.EventTypeSnapshotRecorded))
	require.Equal(t, 1, countEvents(events, distrotypes.EventTypeDistributionOpened))
	d := c.distribution(t, "2026-11-14")
	require.Equal(t, distrotypes.StatusVoting, d.Status)
	require.Equal(t, uint32(1), d.Round)
	require.Equal(t, int64(3), d.OpenedHeight)
	snap, err := c.app.DistroKeeper.Snapshots.Get(c.queryCtx(), dayOf(t, "2026-11-14"))
	require.NoError(t, err)
	require.Equal(t, int64(2), snap.SnapshotHeight)
	// The example rules' network figure for a cycle-1 day.
	require.Equal(t, "5749486652970000000000", d.Allocation.String())
}

// An upgrade block that is the first after midnight records the snapshot,
// with the previous block's height and time, and creates and opens the new
// date, with no call from the upgrade handler (D-8). This app registers no
// upgrade handlers, so the test registers one: a migration that changes the
// voting period, which the module's BeginBlock, running after it, uses.
func TestUpgradeAtFirstBlockAfterMidnight(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	genesisTime := time.Date(2026, 11, 14, 23, 59, 40, 0, time.UTC)
	c := newDistroChain(t, genesisTime)
	c.blockAt(t, genesisTime)
	last := time.Date(2026, 11, 14, 23, 59, 57, 0, time.UTC)
	c.blockAt(t, last)

	const name = "test-midnight-upgrade"
	c.app.UpgradeKeeper.SetUpgradeHandler(name, func(ctx context.Context, _ upgradetypes.Plan, vm module.VersionMap) (module.VersionMap, error) {
		// Only a migration: nothing in the distro module is called.
		p, err := c.app.DistroKeeper.GetParams(ctx)
		if err != nil {
			return nil, err
		}
		p.VotingPeriodHours = 1
		return vm, c.app.DistroKeeper.Params.Set(ctx, p)
	})
	upgradeCtx := c.app.NewUncachedContext(false, cmtproto.Header{ChainID: testChainID, Height: c.height, Time: c.time})
	require.NoError(t, c.app.UpgradeKeeper.ScheduleUpgrade(upgradeCtx, upgradetypes.Plan{Name: name, Height: c.height + 1}))

	at := time.Date(2026, 11, 15, 0, 0, 2, 0, time.UTC)
	events := c.blockAt(t, at)

	done, err := c.app.UpgradeKeeper.GetDoneHeight(c.queryCtx(), name)
	require.NoError(t, err)
	require.Equal(t, c.height, done)
	snap, err := c.app.DistroKeeper.Snapshots.Get(c.queryCtx(), dayOf(t, "2026-11-14"))
	require.NoError(t, err)
	require.Equal(t, c.height-1, snap.SnapshotHeight)
	require.Equal(t, last, snap.SnapshotTime)
	d := c.distribution(t, "2026-11-14")
	require.Equal(t, distrotypes.StatusVoting, d.Status)
	require.Equal(t, c.height, d.OpenedHeight)
	// MAX(Nov 15 00:00 + 1 h, now + 1 h − 10 min): the migrated period.
	require.Equal(t, time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), d.ApproveAfter)
	require.Equal(t, 1, countEvents(events, distrotypes.EventTypeSnapshotRecorded))
	require.Equal(t, 1, countEvents(events, distrotypes.EventTypeDistributionCreated))
	require.Equal(t, 1, countEvents(events, distrotypes.EventTypeDistributionOpened))
}

// The distro module account mints and burns and cannot receive funds
// through the bank module.
func TestDistroModuleAccount(t *testing.T) {
	app := newTestApp(t)
	ctx := blockCtx(app, 1, time.Now())
	acc := app.AccountKeeper.GetModuleAccount(ctx, distrotypes.ModuleName)
	require.NotNil(t, acc)
	require.True(t, acc.HasPermission(authtypes.Minter))
	require.True(t, acc.HasPermission(authtypes.Burner))
	require.True(t, app.BankKeeper.BlockedAddr(authtypes.NewModuleAddress(distrotypes.ModuleName)))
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

	// x/upgrade's PreBlocker, then distro's BeginBlock. The other modules
	// need state this test does not build.
	ctx = blockCtx(app, 11, time.Date(2026, 12, 2, 12, 0, 5, 0, time.UTC))
	_, err := app.ModuleManager.Modules[upgradetypes.ModuleName].(appmodule.HasPreBlocker).PreBlock(ctx)
	require.NoError(t, err)
	require.NoError(t, app.ModuleManager.Modules[distrotypes.ModuleName].(appmodule.HasBeginBlocker).BeginBlock(ctx))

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

// The example limit rules are valid, and a chain on this binary gets their
// figures: TSC's.
func TestDistroLimitRulesExample(t *testing.T) {
	require.NoError(t, DistroLimitRules.Validate())
	a, err := DistroLimitRules.Allocation(context.Background(), "staking", dayOf(t, "2026-11-14"), 8)
	require.NoError(t, err)
	require.Equal(t, "1437371663240000000000", a.String())
}
