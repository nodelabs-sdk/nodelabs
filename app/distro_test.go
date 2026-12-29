package app

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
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

	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
	"github.com/nodelabs-sdk/nodelabs/x/distro"
	distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/networktest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// testDistroStartDate is the distro start date the tests' apps use unless a
// test sets its own: app.DistroStartDate's value in code, so that a test
// binary built with another (-ldflags -X ...DistroStartDate=...) behaves the
// same.
const testDistroStartDate = "2026-12-07"

// newTestApp builds an app whose distribution types start on
// testDistroStartDate.
func newTestApp(t *testing.T) *NodelabsApp {
	t.Helper()
	useDistroStartDate(t, testDistroStartDate)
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

// distroGenesis is a working distro genesis: the module's default with a
// challenge bond. The types and their first date are code
// (DistroAlgorithms); useDistroStartDate sets the first date.
func distroGenesis() *distrotypes.GenesisState {
	gs := distrotypes.DefaultGenesis()
	gs.Params.Challenges.Bond = sdk.NewInt64Coin("stake", 1000)
	return gs
}

// useDistroStartDate makes the apps the test builds start their distribution
// types on date, as a chain's code would, and restores the start date when
// the test ends.
func useDistroStartDate(t *testing.T, date string) {
	t.Helper()
	prev := DistroStartDate
	DistroStartDate = date
	t.Cleanup(func() { DistroStartDate = prev })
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
	return newDistroChainWith(t, genesisTime, nil)
}

// newDistroChainWith is newDistroChain with the node's app options opts
// added to its home, and baseapp options more.
func newDistroChainWith(t *testing.T, genesisTime time.Time, opts simtestutil.AppOptionsMap, more ...func(*baseapp.BaseApp)) *distroChain {
	t.Helper()
	useDistroStartDate(t, genesisTime.UTC().Format(time.DateOnly))
	appOpts := simtestutil.AppOptionsMap{"home": t.TempDir()}
	for k, v := range opts {
		appOpts[k] = v
	}
	app := NewApp(log.NewNopLogger(), dbm.NewMemDB(), nil, true,
		appOpts, append([]func(*baseapp.BaseApp){baseapp.SetChainID(testChainID)}, more...)...)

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
	genesis[distrotypes.ModuleName] = app.AppCodec().MustMarshalJSON(distroGenesis())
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

// The module's scheduled work is a BeginBlocker, not a PreBlocker; its
// EndBlocker closes the distributions whose last reward was claimed in the
// block (Technical reference 8.1, 8.7), so the app runs it after the
// governance module's: a passed proposal can carry a claim.
func TestDistroIsABeginBlocker(t *testing.T) {
	app := newTestApp(t)
	m := app.ModuleManager.Modules[distrotypes.ModuleName]
	_, isBegin := m.(appmodule.HasBeginBlocker)
	require.True(t, isBegin)
	_, isPre := m.(appmodule.HasPreBlocker)
	require.False(t, isPre)
	_, hasEndBlock := m.(appmodule.HasEndBlocker)
	require.True(t, hasEndBlock)
	require.NotContains(t, app.ModuleManager.OrderPreBlockers, distrotypes.ModuleName)
	require.Contains(t, app.ModuleManager.OrderBeginBlockers, distrotypes.ModuleName)
	require.NoError(t, distrotypes.ValidateEndBlockerOrder(app.ModuleManager.OrderEndBlockers))
	gov := slices.Index(app.ModuleManager.OrderEndBlockers, distrotypes.GovModuleName)
	distro := slices.Index(app.ModuleManager.OrderEndBlockers, distrotypes.ModuleName)
	require.GreaterOrEqual(t, gov, 0)
	require.Greater(t, distro, gov)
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
	// One snapshot; a date of each of the app's two types, network and
	// staking, opens.
	require.Equal(t, 1, countEvents(events, distrotypes.EventTypeSnapshotRecorded))
	require.Equal(t, 2, countEvents(events, distrotypes.EventTypeDistributionOpened))
	d := c.distribution(t, "2026-11-14")
	require.Equal(t, distrotypes.StatusVoting, d.Status)
	require.Equal(t, uint32(1), d.Round)
	r, err := c.app.DistroKeeper.DistributionRounds.Get(c.queryCtx(), collections.Join3("network", d.Day, uint32(1)))
	require.NoError(t, err)
	require.Equal(t, int64(3), r.OpenedHeight)
	snap, err := c.app.DistroKeeper.Snapshots.Get(c.queryCtx(), dayOf(t, "2026-11-14"))
	require.NoError(t, err)
	require.Equal(t, int64(2), snap.Height)
	// The example rules' network figure for a cycle-1 day, read now.
	l, err := distrokeeper.NewQuerier(c.app.DistroKeeper).Allocations(c.queryCtx(), &distrotypes.QueryAllocationsRequest{Date: "2026-11-14"})
	require.NoError(t, err)
	require.Equal(t, "network", l.Allocations[0].DistributionType)
	require.Equal(t, "5749486652970000000000", l.Allocations[0].Limit.String())
}

// The distro queries answer over the app's ABCI query router: ClaimedRewards
// for a date voting, before approval (no bits), and Distributions with its
// flat entries; ClaimStatus, which ClaimedRewards replaced, has no route.
func TestDistroQueriesOverRouter(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	genesisTime := time.Date(2026, 11, 14, 23, 59, 40, 0, time.UTC)
	c := newDistroChain(t, genesisTime)
	c.blockAt(t, genesisTime)
	c.blockAt(t, time.Date(2026, 11, 15, 0, 0, 3, 0, time.UTC))
	query := func(path string, req interface{ Marshal() ([]byte, error) }) *abci.ResponseQuery {
		bz, err := req.Marshal()
		require.NoError(t, err)
		out, err := c.app.Query(context.Background(), &abci.RequestQuery{Path: path, Data: bz, Height: c.height})
		require.NoError(t, err)
		return out
	}
	out := query("/distro.v2.Query/ClaimedRewards", &distrotypes.QueryClaimedRewardsRequest{DistributionType: "network", Date: "2026-11-14"})
	require.Zero(t, out.Code, out.Log)
	var claimed distrotypes.QueryClaimedRewardsResponse
	require.NoError(t, claimed.Unmarshal(out.Value))
	require.Equal(t, distrotypes.StatusVoting, claimed.Status)
	require.Zero(t, claimed.RewardCount)
	require.Empty(t, claimed.Bits)

	out = query("/distro.v2.Query/Distributions", &distrotypes.QueryDistributionsRequest{FromDate: "2026-11-14"})
	require.Zero(t, out.Code, out.Log)
	var list distrotypes.QueryDistributionsResponse
	require.NoError(t, list.Unmarshal(out.Value))
	require.Len(t, list.Distributions, 2)
	require.Equal(t, "network", list.Distributions[0].DistributionType)
	require.False(t, list.Distributions[0].Paused)

	require.Nil(t, c.app.GRPCQueryRouter().Route("/distro.v2.Query/ClaimStatus"))
	require.NotNil(t, c.app.GRPCQueryRouter().Route("/distro.v2.Query/ClaimedRewards"))
	out = query("/distro.v2.Query/ClaimStatus", &distrotypes.QueryClaimedRewardsRequest{DistributionType: "network", Date: "2026-11-14"})
	require.NotZero(t, out.Code, "no such route")
}

// An upgrade block that is the first after midnight records the snapshot,
// the previous block's height, and creates and opens the new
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
		p.Approval.VotingPeriod = time.Hour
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
	require.Equal(t, c.height-1, snap.Height)
	d := c.distribution(t, "2026-11-14")
	require.Equal(t, distrotypes.StatusVoting, d.Status)
	r, err := c.app.DistroKeeper.DistributionRounds.Get(c.queryCtx(), collections.Join3("network", d.Day, uint32(1)))
	require.NoError(t, err)
	require.Equal(t, c.height, r.OpenedHeight)
	require.Equal(t, at, r.OpenedTime)
	// MAX(Nov 15 00:00 + 1 h, now + 1 h − 10 min): the migrated period.
	require.Equal(t, time.Date(2026, 11, 15, 1, 0, 0, 0, time.UTC), *d.NextTallyTime)
	require.Equal(t, 1, countEvents(events, distrotypes.EventTypeSnapshotRecorded))
	require.Equal(t, 2, countEvents(events, distrotypes.EventTypeDistributionCreated), "network and staking")
	require.Equal(t, 2, countEvents(events, distrotypes.EventTypeDistributionOpened), "network and staking")
}

// The basic manager, which `nodelabsd init` and `genesis validate-genesis`
// use, gives the module's own default distro genesis, which holds nothing
// about emission, and the whole default genesis passes the manager's
// validation, which checks distro's against the algorithms in code.
func TestBasicManagerDefaultGenesisValidates(t *testing.T) {
	app := newTestApp(t)
	cdc := app.AppCodec()
	gen := app.BasicModuleManager.DefaultGenesis(cdc)
	require.NoError(t, app.BasicModuleManager.ValidateGenesis(cdc, app.TxConfig(), gen))
	require.JSONEq(t, string(cdc.MustMarshalJSON(distrotypes.DefaultGenesis())), string(gen[distrotypes.ModuleName]))
	require.Equal(t, app.DefaultGenesis()[distrotypes.ModuleName], gen[distrotypes.ModuleName])
}

// The distro module account mints, the bond account, distro_bonds, burns,
// and neither can receive funds through the bank module.
func TestDistroModuleAccount(t *testing.T) {
	app := newTestApp(t)
	ctx := blockCtx(app, 1, time.Now())
	acc := app.AccountKeeper.GetModuleAccount(ctx, distrotypes.ModuleName)
	require.NotNil(t, acc)
	require.True(t, acc.HasPermission(authtypes.Minter))
	require.False(t, acc.HasPermission(authtypes.Burner))
	require.True(t, app.BankKeeper.BlockedAddr(authtypes.NewModuleAddress(distrotypes.ModuleName)))
	bonds := app.AccountKeeper.GetModuleAccount(ctx, distrotypes.BondAccountName)
	require.NotNil(t, bonds)
	require.True(t, bonds.HasPermission(authtypes.Burner))
	require.False(t, bonds.HasPermission(authtypes.Minter))
	require.True(t, app.BankKeeper.BlockedAddr(authtypes.NewModuleAddress(distrotypes.BondAccountName)))
}

// An upgrade that adds distro to a running chain initialises it from the
// module's default genesis: no owner, a state record for each type in code,
// and the module's first block rule applied. The chain's handler imports the
// genesis and marks the module current before the migrations. This app
// registers no upgrade handlers, so the test registers the one a chain's own
// app would.
func TestDistroV2UpgradeAddsInertModule(t *testing.T) {
	app := newTestApp(t)
	ctx := blockCtx(app, 10, time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	fromVM := app.ModuleManager.GetVersionMap()
	delete(fromVM, distrotypes.ModuleName)
	require.NoError(t, app.UpgradeKeeper.SetModuleVersionMap(ctx, fromVM))
	const name = "test-add-distro"
	app.UpgradeKeeper.SetUpgradeHandler(name, func(ctx context.Context, _ upgradetypes.Plan, vm module.VersionMap) (module.VersionMap, error) {
		if err := app.DistroKeeper.InitGenesis(ctx, distrotypes.DefaultGenesis()); err != nil {
			return nil, err
		}
		vm[distrotypes.ModuleName] = distro.ConsensusVersion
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
	require.NoError(t, gs.ValidateWithTypes(app.DistroKeeper.TypeDefinitions()))
	require.Empty(t, gs.Params.Owner)
	require.Len(t, gs.DistributionTypes, 2)
	require.Empty(t, gs.Distributions)
	require.Empty(t, gs.Snapshots)
}

// writtenDistroSchedule is the app's schedule written out by hand for
// fixed dates, in base units (18 decimals), never worked out from the
// schedule's own constants: each day's amount and the total from
// 2025-03-29 through the day. It covers the day before the first, the
// first, the last day of the first cycle and the first of the second, and
// a cycle of 1,460 days (2097-03-29 to 2101-03-28, since 2100 is not a
// leap year) and the day after it.
var writtenDistroSchedule = []networktest.ScheduleAmount{
	{Day: 20175, ForDay: amount("0"), ThroughDay: amount("0")},                                               // 2025-03-28
	{Day: 20176, ForDay: amount("7186858316220000000000"), ThroughDay: amount("7186858316220000000000")},     // 2025-03-29
	{Day: 20794, ForDay: amount("7186858316220000000000"), ThroughDay: amount("4448665297740180000000000")},  // 2026-12-07
	{Day: 20819, ForDay: amount("7186858316220000000000"), ThroughDay: amount("4628336755645680000000000")},  // 2027-01-01
	{Day: 21636, ForDay: amount("7186858316220000000000"), ThroughDay: amount("10499999999997420000000000")}, // 2029-03-28
	{Day: 21637, ForDay: amount("3593429158110000000000"), ThroughDay: amount("10503593429155530000000000")}, // 2029-03-29
	{Day: 46474, ForDay: amount("27434460000000000"), ThroughDay: amount("20999919918695460000000000")},      // 2097-03-29
	{Day: 47933, ForDay: amount("27434460000000000"), ThroughDay: amount("20999959945572600000000000")},      // 2101-03-28
	{Day: 47934, ForDay: amount("13707840000000000"), ThroughDay: amount("20999959959280440000000000")},      // 2101-03-29
}

// amount parses a written-out amount in base units.
func amount(s string) math.Int {
	v, ok := math.NewIntFromString(s)
	if !ok {
		panic("bad amount " + s)
	}
	return v
}

// The app's schedule and limit rules give the written-out amounts: the
// schedule's day and through-day amounts, and each type's allocation, with
// the dates checked by their calendar date too.
func TestDistroSchedule(t *testing.T) {
	require.Equal(t, uint32(20819), dayOf(t, "2027-01-01"))
	require.Equal(t, uint32(21636), dayOf(t, "2029-03-28"))
	require.Equal(t, uint32(21637), dayOf(t, "2029-03-29"))
	require.Equal(t, uint32(46474), dayOf(t, "2097-03-29"))
	require.Equal(t, uint32(47934), dayOf(t, "2101-03-29"))
	for _, s := range writtenDistroSchedule {
		forDay, err := DistroLimitRules.AllocationForDay(s.Day)
		require.NoError(t, err)
		require.Equal(t, s.ForDay.String(), forDay.String(), distrotypes.DateFromDay(s.Day))
		through, err := DistroLimitRules.AllocationThroughDay(s.Day)
		require.NoError(t, err)
		require.Equal(t, s.ThroughDay.String(), through.String(), distrotypes.DateFromDay(s.Day))
	}
	for _, c := range []struct {
		day              string
		network, staking string
	}{
		{"2025-03-28", "0", "0"},
		{"2027-01-01", "5749486652970000000000", "1437371663240000000000"},
		{"2029-03-29", "2874743326480000000000", "718685831620000000000"},
		{"2097-03-29", "21947560000000000", "5486890000000000"},
	} {
		n, err := DistroLimitRules.DistributionTypeAllocationForDay("network", dayOf(t, c.day))
		require.NoError(t, err)
		require.Equal(t, c.network, n.String(), c.day)
		st, err := DistroLimitRules.DistributionTypeAllocationForDay("staking", dayOf(t, c.day))
		require.NoError(t, err)
		require.Equal(t, c.staking, st.String(), c.day)
	}
	_, err := DistroLimitRules.DistributionTypeAllocationForDay("other", dayOf(t, "2027-01-01"))
	require.ErrorContains(t, err, `no limit rule for distribution type "other"`)
}

// The app's summary check limits each half of a staking distribution to
// half of the staking allocation, truncated to 8 decimal places: on
// 2027-01-01, 718685831620000000000 each. It names each half that is over,
// checks no other type, and lists exactly the reasons it gives, which pass
// the module's reason rules.
func TestDistroSummaryCheck(t *testing.T) {
	day := dayOf(t, "2027-01-01")
	require.Equal(t, "718685831620000000000", DistroStakingHalf(amount("1437371663240000000000")).String())
	require.Equal(t, "359342915810000000000", DistroStakingHalf(amount("718685831620000000000")).String())
	half, over := amount("718685831620000000000"), amount("718685831620000000001")
	summary := func(validator, delegator, extended math.Int) distrotypes.DistributionSummary {
		return distrotypes.DistributionSummary{RewardTypeTotals: []distrotypes.RewardTypeAmount{
			{RewardType: "staking.delegator", Amount: delegator},
			{RewardType: "staking.extended.delegator", Amount: extended},
			{RewardType: "staking.validator", Amount: validator},
		}}
	}
	for name, c := range map[string]struct {
		s    distrotypes.DistributionSummary
		want []string
	}{
		"both at half":      {summary(amount("700000000000000000000"), amount("18685831620000000000"), half), nil},
		"standard over":     {summary(amount("700000000000000000000"), amount("18685831620000000001"), half), []string{DistroReasonStakingStandardOverHalf}},
		"extended over":     {summary(math.ZeroInt(), half, over), []string{DistroReasonStakingExtendedOverHalf}},
		"both over":         {summary(over, math.ZeroInt(), over), []string{DistroReasonStakingStandardOverHalf, DistroReasonStakingExtendedOverHalf}},
		"no reward types":   {distrotypes.DistributionSummary{}, nil},
		"one type, at half": {distrotypes.DistributionSummary{RewardTypeTotals: []distrotypes.RewardTypeAmount{{RewardType: "staking.validator", Amount: half}}}, nil},
	} {
		reasons, err := DistroSummaryCheck.CheckSummary("staking", day, c.s)
		require.NoError(t, err, name)
		require.Equal(t, c.want, reasons, name)
	}
	// The second cycle halves the limit.
	reasons, err := DistroSummaryCheck.CheckSummary("staking", dayOf(t, "2029-03-29"), summary(math.ZeroInt(), amount("359342915810000000001"), math.ZeroInt()))
	require.NoError(t, err)
	require.Equal(t, []string{DistroReasonStakingStandardOverHalf}, reasons)
	// The half is truncated to 8 decimal places. In the third cycle
	// (2033-03-29) the staking allocation, 359342915810000000000, is an odd
	// multiple of the unit 10^10, so its half, 179671457905000000000, is
	// truncated to 179671457900000000000: 5 * 10^9 below the untruncated half.
	thirdCycle := dayOf(t, "2033-03-29")
	allocation, err := DistroTypeAllocationForDay("staking", thirdCycle)
	require.NoError(t, err)
	require.Equal(t, "359342915810000000000", allocation.String())
	require.Equal(t, "179671457900000000000", DistroStakingHalf(allocation).String())
	reasons, err = DistroSummaryCheck.CheckSummary("staking", thirdCycle, summary(math.ZeroInt(), amount("179671457900000000000"), amount("179671457900000000000")))
	require.NoError(t, err)
	require.Empty(t, reasons)
	reasons, err = DistroSummaryCheck.CheckSummary("staking", thirdCycle, summary(math.ZeroInt(), amount("179671457900000000001"), amount("179671457900000000001")))
	require.NoError(t, err)
	require.Equal(t, []string{DistroReasonStakingStandardOverHalf, DistroReasonStakingExtendedOverHalf}, reasons)
	// Another type is not checked.
	reasons, err = DistroSummaryCheck.CheckSummary("network", day, summary(over, over, over))
	require.NoError(t, err)
	require.Empty(t, reasons)
	require.Equal(t, []string{DistroReasonStakingStandardOverHalf, DistroReasonStakingExtendedOverHalf}, DistroSummaryCheck.Reasons())
	_, err = distrotypes.NewSummaryCheckReasons(DistroSummaryCheck)
	require.NoError(t, err)
}

// writtenDistroAlgorithms is DistroAlgorithms written out by hand, as
// released: the copy TestDistroNetworkCheck compares the code with, field
// by field (networktest.CheckAlgorithmsMatch), so a change to an algorithm fails
// here before it ships.
//
// If the comparison fails, do not change this copy to make it pass. An
// algorithm a date has been voted under must never change: votes and
// claims on its dates rely on it (D-194). Put the change in a new
// algorithm, with a later number and effective date, beside the old one in
// DistroAlgorithms, and add it here. Only an algorithm no chain has used may
// be changed in place, and then here too, with the reason in the commit.
var writtenDistroAlgorithms = []distrotypes.Algorithm{{
	Number:       1,
	EffectiveDay: 20794, // 2026-12-07
	DistributionTypes: []distrotypes.AlgorithmDistributionType{
		{Id: "network", RewardTypes: []distrotypes.AlgorithmRewardType{
			{Id: "network.node.lite"},
			{Id: "network.node.trust"},
		}},
		{Id: "staking", RewardTypes: []distrotypes.AlgorithmRewardType{
			{Id: "staking.delegator"},
			{Id: "staking.extended.delegator"},
			{Id: "staking.validator"},
		}},
	},
}}

// This app's config, algorithms, limit rules, summary check, written-out
// schedule and default distro genesis pass the module's network test
// helper (networktest.CheckNetwork): the algorithms are the written-out
// copy, field by field, and valid (a type left out never returns, D-193);
// the rules give both types an allocation from their first date and give
// the written-out amounts; network's and staking's allocations together
// stay within the day's schedule (D-165); and the summary check's reasons
// pass the module's rules. The written-out copy is for the default
// DistroStartDate, 2026-12-07.
func TestDistroNetworkCheck(t *testing.T) {
	useDistroStartDate(t, "2026-12-07")
	require.Equal(t, dayOf(t, "2026-12-07"), writtenDistroAlgorithms[0].EffectiveDay)
	network := distrotypes.Definitions{Config: DistroConfig(), Algorithms: DistroAlgorithms()}
	require.NoError(t, networktest.CheckNetwork(network, writtenDistroAlgorithms, DistroLimitRules, DistroSummaryCheck,
		DistroTreeFormats(), writtenDistroSchedule, distrotypes.DefaultGenesis()))

	// Any change to the code's algorithms is caught: here, a reward type
	// renamed.
	changed := DistroAlgorithms()
	changed[0].DistributionTypes[0].RewardTypes[0].Id = "network.node.light"
	network.Algorithms = changed
	require.ErrorContains(t, networktest.CheckNetwork(network, writtenDistroAlgorithms, DistroLimitRules, DistroSummaryCheck,
		DistroTreeFormats(), writtenDistroSchedule, distrotypes.DefaultGenesis()), "algorithm 1")
}

// The trusted-operators messages pay a normal fee, whoever signs them: the
// module authority or a holder of trusted.operators.add or trusted.operators.remove.
func TestDistroTrustedOperatorsMessagesPayAFee(t *testing.T) {
	app := newTestApp(t)
	require.False(t, app.FeeExemptGate.IsFeeExempt(sdk.MsgTypeURL(&distrotypes.MsgAddTrustedOperators{})))
	require.False(t, app.FeeExemptGate.IsFeeExempt(sdk.MsgTypeURL(&distrotypes.MsgRemoveTrustedOperators{})))
}

// The node refuses to start when the fee-exemption gate leaves the vote
// out: distro's start-up checks, which InitGenesis and the first block after
// a start run, read the gate the app gives the keeper (D-19). The app's own
// gate exempts the vote; one built without distro's registration, as an app
// that left it out would build, is refused.
func TestDistroRefusesToStartWithoutVoteFeeExempt(t *testing.T) {
	app := newTestApp(t)
	voteURL := sdk.MsgTypeURL(&distrotypes.MsgVote{})
	require.True(t, app.FeeExemptGate.IsFeeExempt(voteURL))
	start := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	withoutVote, err := feeexemptante.NewGate(app.FeeExemptGate.Options(),
		feeexemptante.Registration{Messages: networktypes.FeeExemptMessages(), Admission: app.NetworkKeeper})
	require.NoError(t, err)
	require.False(t, withoutVote.IsFeeExempt(voteURL))
	app.DistroKeeper.SetFeeExemptChecker(withoutVote)
	ctx, _ := blockCtx(app, 1, start).CacheContext()
	err = app.DistroKeeper.InitGenesis(ctx, distrotypes.DefaultGenesis())
	require.ErrorIs(t, err, distrotypes.ErrInvalidConfig)
	require.ErrorContains(t, err, voteURL)

	app.DistroKeeper.SetFeeExemptChecker(app.FeeExemptGate)
	ctx, _ = blockCtx(app, 1, start).CacheContext()
	require.NoError(t, app.DistroKeeper.InitGenesis(ctx, distrotypes.DefaultGenesis()))
}
