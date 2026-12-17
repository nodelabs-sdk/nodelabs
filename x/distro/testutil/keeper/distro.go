// Package keeper builds a distro keeper on an in-memory store for tests.
package keeper

import (
	"bytes"
	"context"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/log"
	"cosmossdk.io/math"
	"cosmossdk.io/store"
	"cosmossdk.io/store/metrics"
	storetypes "cosmossdk.io/store/types"
	dbm "github.com/cosmos/cosmos-db"

	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Fixture is a distro keeper with a fresh authority. No owner is set. Store
// is the multistore under Ctx, for tests that trace store access. Rules is
// the limit rules the keeper was given; a test may change them. Network is
// the node registry the keeper reads for voting; License and Staking are
// the weights the tally reads. Formats is the tree formats the keeper was
// given; a test may change them. Config and Types are the coded config and
// distribution types the keeper was built with, each type with its first
// and last dates and the reward types the fixture's algorithms give it;
// SetTypes rebuilds the keeper with others over the same store, as a
// software upgrade would. Algorithms, when not nil, are the algorithms the
// keeper is built with (SetAlgorithms); while it is nil the keeper is built
// with DefaultAlgorithms, worked out from Types so that each type's first
// and last dates are the ones its Type gives.
type Fixture struct {
	Keeper    keeper.Keeper
	Ctx       sdk.Context
	Authority string
	Cdc       codec.Codec
	Store     storetypes.CommitMultiStore
	Rules     *Rules
	Formats   *Formats
	Network   *Network
	License   *License
	Staking   *Staking
	// Bank, Accounts and Pool are the keepers challenge bonds use. Pool is
	// nil after SetCommunityPool(nil): a chain with no community pool.
	Bank       *Bank
	Accounts   *Accounts
	Pool       *Pool
	Config     types.Config
	Types      []Type
	Algorithms []types.Algorithm
	// FeeExempt is the fee-exemption gate the keeper is given: by default
	// it exempts the required messages, so the start-up checks pass.
	FeeExempt types.FeeExemptChecker
	// Logs holds what the keeper logs, as JSON lines.
	Logs *bytes.Buffer
	// ClaimCheck and NetworkActions are the network's claim check and its
	// own actions the keeper is built with (SetClaimCheck,
	// SetNetworkActions); both are none by default.
	ClaimCheck     types.ClaimCheck
	NetworkActions []types.NetworkAction

	key        *storetypes.KVStoreKey
	limitRules types.LimitRules
	noLicense  bool
}

// DropLicense rebuilds the keeper with no license keeper, as on a chain
// without the license module.
func (f *Fixture) DropLicense() {
	f.noLicense = true
	f.Keeper = f.build()
}

// TestRewardDenom is the reward denom of TestConfig.
const TestRewardDenom = "atoken"

// TestConfig is the default config with TestRewardDenom, and the license
// group weighing TestLicenseType at 1 with no per-holder cap, so a holder's
// license weight is its count (License.Set).
func TestConfig() types.Config {
	c := types.DefaultConfig()
	c.RewardDenom = TestRewardDenom
	c.Voting.Groups.License.Weights = []types.LicenseWeight{{LicenseType: TestLicenseType, Weight: math.LegacyOneDec()}}
	return c
}

// Type is a distribution type as a test defines it: its id, the first and
// last dates the fixture's algorithms give it (DefaultAlgorithms), and the
// reward types they give it. The module keeps reward types per algorithm
// (D-192); this pairing is the tests' shorthand for a network whose every
// algorithm lists the same reward types for a type.
type Type struct {
	types.DistributionType
	RewardTypes []types.AlgorithmRewardType
}

// NewType returns a Type with the given reward types.
func NewType(t types.DistributionType, rts ...types.AlgorithmRewardType) Type {
	return Type{DistributionType: t, RewardTypes: rts}
}

// Algorithm returns algorithm number n, taking effect on effectiveDay and
// listing each type with the reward types its Type lists.
func Algorithm(n, effectiveDay uint32, ts ...Type) types.Algorithm {
	a := types.Algorithm{Number: n, EffectiveDay: effectiveDay}
	for _, t := range ts {
		a.DistributionTypes = append(a.DistributionTypes, types.AlgorithmDistributionType{
			Id: t.Id, RewardTypes: append([]types.AlgorithmRewardType(nil), t.RewardTypes...),
		})
	}
	return a
}

// DefaultAlgorithms works algorithms out from the types' StartDay and
// EndDay, so that the first and last dates the module works out from them
// are the types' own: one algorithm on each day a type starts or the day
// after one ends, numbered from 1 in date order, listing every type whose
// dates cover that day. Types that all start on one day and never end give
// one algorithm, number 1, on that day. A type with no StartDay is left out.
// A type with no reward types is listed with one, "<id>.default", since an
// algorithm must list at least one for each type it lists.
func DefaultAlgorithms(ts []Type) []types.Algorithm {
	set := map[uint32]bool{}
	for _, t := range ts {
		if t.StartDay == 0 {
			continue
		}
		set[t.StartDay] = true
		if t.EndDay != 0 {
			set[t.EndDay+1] = true
		}
	}
	days := make([]uint32, 0, len(set))
	for d := range set {
		days = append(days, d)
	}
	sort.Slice(days, func(i, j int) bool { return days[i] < days[j] })
	out := make([]types.Algorithm, 0, len(days))
	for i, d := range days {
		var listed []Type
		for _, t := range ts {
			if t.StartDay != 0 && types.CreatesDistributionFor(t.DistributionType, d) {
				if len(t.RewardTypes) == 0 {
					t.RewardTypes = []types.AlgorithmRewardType{{Id: t.Id + ".default"}}
				}
				listed = append(listed, t)
			}
		}
		out = append(out, Algorithm(uint32(i+1), d, listed...))
	}
	return out
}

// Definitions returns what the keeper is built with: the config and the
// algorithms, Algorithms or, while it is nil, DefaultAlgorithms.
func (f *Fixture) Definitions() types.Definitions {
	as := f.Algorithms
	if as == nil {
		as = DefaultAlgorithms(f.Types)
	}
	return types.Definitions{
		Config: f.Config, Algorithms: as,
		ClaimCheck: f.ClaimCheck, NetworkActions: f.NetworkActions,
	}
}

// SetTypes rebuilds the keeper with the given distribution types and the
// fixture's config, rules and other keepers, over the same store, with
// DefaultAlgorithms worked out from them unless Algorithms is set. The new
// keeper has not run its start-up checks: its first BeginBlock runs them,
// as after a restart.
func (f *Fixture) SetTypes(ts ...Type) {
	f.Types = ts
	f.Keeper = f.build()
}

// SetAlgorithms rebuilds the keeper with the given algorithms in place of
// DefaultAlgorithms, as SetTypes does. With none the code defines no
// algorithm and no type.
func (f *Fixture) SetAlgorithms(as ...types.Algorithm) {
	f.Algorithms = append([]types.Algorithm{}, as...)
	f.Keeper = f.build()
}

// SetConfig rebuilds the keeper with the given config, as SetTypes does.
func (f *Fixture) SetConfig(c types.Config) {
	f.Config = c
	f.Keeper = f.build()
}

// SetVoterGroups rebuilds the keeper with the config's voter groups
// changed by edit, as SetTypes does.
func (f *Fixture) SetVoterGroups(edit func(*types.VoterGroups)) {
	edit(&f.Config.Voting.Groups)
	f.Keeper = f.build()
}

// SetClaimCheck rebuilds the keeper with the given claim check, as SetTypes
// does. nil gives the keeper none.
func (f *Fixture) SetClaimCheck(c types.ClaimCheck) {
	f.ClaimCheck = c
	f.Keeper = f.build()
}

// SetNetworkActions rebuilds the keeper with the given network actions, as
// SetTypes does. NewKeeper panics on actions that break the rule.
func (f *Fixture) SetNetworkActions(as ...types.NetworkAction) {
	f.NetworkActions = append([]types.NetworkAction(nil), as...)
	f.Keeper = f.build()
}

// SetFeeExempt rebuilds the keeper with the given fee-exemption gate, as
// SetTypes does. nil gives the keeper none.
func (f *Fixture) SetFeeExempt(c types.FeeExemptChecker) {
	f.FeeExempt = c
	f.Keeper = f.build()
}

// SetCommunityPool rebuilds the keeper with or without a community pool, as
// SetTypes does.
func (f *Fixture) SetCommunityPool(present bool) {
	f.Pool = nil
	if present {
		f.Pool = &Pool{bank: f.Bank}
	}
	f.Keeper = f.build()
}

// ImportFresh builds a fresh node like f's and imports gs into it: a new
// fixture on an empty store, with f's chain ID, a copy of f's Rules (its
// limits.Rules, Uncovered and hooks, sharing their maps and functions), and
// f's types, algorithms, config, claim check and network actions. Each edit
// then changes the new fixture before its keeper is built. Its module
// account is given funds, if any, as bank's genesis would, and gs is
// imported with InitGenesis, whose error is returned with the fixture.
// Everything else (the other keepers, the tree formats, the fee-exemption
// gate) is NewFixture's.
func (f *Fixture) ImportFresh(t testing.TB, gs *types.GenesisState, funds sdk.Coins, edits ...func(*Fixture)) (*Fixture, error) {
	t.Helper()
	g := NewFixture(t)
	if f.Rules != nil {
		*g.Rules = *f.Rules
	}
	g.Types = f.Types
	g.Algorithms = f.Algorithms
	g.Config = f.Config
	g.ClaimCheck, g.NetworkActions = f.ClaimCheck, f.NetworkActions
	for _, edit := range edits {
		edit(g)
	}
	g.Keeper = g.build()
	g.Ctx = g.Ctx.WithChainID(f.Ctx.ChainID())
	if !funds.IsZero() {
		g.Bank.Fund(ModuleAddress(types.ModuleName).String(), funds...)
	}
	return g, g.Keeper.InitGenesis(g.Ctx, gs)
}

// KVStore is the module's raw store under ctx, for tests that write or read
// keys the keeper's collections do not name.
func (f *Fixture) KVStore(ctx sdk.Context) storetypes.KVStore {
	return ctx.KVStore(f.key)
}

func (f *Fixture) build() keeper.Keeper {
	bonds := types.BondKeepers{Bank: f.Bank, Account: f.Accounts}
	if f.Pool != nil {
		bonds.CommunityPool = f.Pool
	}
	var license types.LicenseKeeper = f.License
	if f.noLicense {
		license = nil
	}
	d := f.Definitions()
	k := keeper.NewKeeper(f.Cdc, runtime.NewKVStoreService(f.key), log.NewLogger(f.Logs, log.OutputJSONOption()), f.Authority, f.Config,
		d.Algorithms, f.limitRules, f.Formats, f.ClaimCheck, f.NetworkActions, f.Network, license, f.Staking, bonds)
	if f.FeeExempt != nil {
		k.SetFeeExemptChecker(f.FeeExempt)
	}
	return k
}

// Formats is the fixture's tree formats (types.TreeFormats): Default for
// every date, unless ByDay names the date. Before, when set, runs first on
// every call: a test makes the method panic with it. Override, when set,
// answers after Before: a test gives the keeper other formats, such as a
// types.TreeFormatSchedule. A test changes them
// without rebuilding the keeper, as an upgrade that changes a date's
// version would.
type Formats struct {
	Default  uint32
	ByDay    map[uint32]uint32
	Before   func(day uint32)
	Override types.TreeFormats
	// Calls counts the calls.
	Calls int
}

var _ types.TreeFormats = (*Formats)(nil)

// NewFormats returns tree formats that give version 1 for every date.
func NewFormats() *Formats { return &Formats{Default: 1, ByDay: map[uint32]uint32{}} }

// TreeFormatVersionForDate implements types.TreeFormats.
func (f *Formats) TreeFormatVersionForDate(day uint32) uint32 {
	f.Calls++
	if f.Before != nil {
		f.Before(day)
	}
	if f.Override != nil {
		return f.Override.TreeFormatVersionForDate(day)
	}
	if v, ok := f.ByDay[day]; ok {
		return v
	}
	return f.Default
}

// FeeExemptList is a fee-exemption gate for tests: the type URLs it
// exempts.
type FeeExemptList map[string]bool

// IsFeeExempt reports whether the list exempts typeURL.
func (l FeeExemptList) IsFeeExempt(typeURL string) bool { return l[typeURL] }

// RequiredFeeExempt returns a list that exempts the module's required
// fee-exempt messages.
func RequiredFeeExempt() FeeExemptList {
	l := FeeExemptList{}
	for _, m := range types.RequiredFeeExemptMessages() {
		l[m.TypeURL] = true
	}
	return l
}

// DefaultCycleAmount is the cycle amount of DefaultRule: 365,000 base units
// over a 365-day cycle, so 1,000 a day in the first cycle at any precision
// of 0 base decimals.
var DefaultCycleAmount = math.NewInt(365_000)

// DefaultRule covers every day from 1970-01-02: 1,000 base units a day,
// halving every 365 days from that origin, with one share of 1.
func DefaultRule() limits.Rule {
	return limits.Rule{
		FromDay: 1,
		Base: limits.Schedule{
			OriginDay: 1, CycleAmount: DefaultCycleAmount, CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2,
		},
		Shares: []math.LegacyDec{math.LegacyOneDec()},
	}
}

// DefaultEmission is the fixture's schedule: DefaultRule's shape at
// MaxDistributionTypes times its amount, so every type at DefaultRule's
// allocation together stays within it (D-165).
func DefaultEmission() limits.Schedule {
	return limits.Schedule{
		OriginDay: 1, CycleAmount: DefaultCycleAmount.MulRaw(types.MaxDistributionTypes), CycleDays: 365,
		DecayNumerator: 1, DecayDenominator: 2,
	}
}

// Rules is the fixture's limit rules. A type named in Types uses its rules;
// every other type uses DefaultRule, unless it is in Uncovered, which no rule
// covers. BaseDecimals is 0, with precision 0 and DefaultEmission as the
// schedule. Before, when set, runs first on every
// call to Allocation and RewardTypeLimits: a test makes the rules fail,
// panic or write state with it, and its error is returned. BeforeSchedule
// does the same for ScheduledEmission (through false) and
// ScheduledEmissionThrough (through true). Override, when set, answers
// every method after Before or BeforeSchedule: a test gives the keeper
// other rules, such as a limits.Versioned, without rebuilding it.
type Rules struct {
	limits.Rules
	Uncovered      map[string]bool
	Before         func(ctx context.Context, id string, day uint32, algorithm uint32) error
	BeforeSchedule func(ctx context.Context, day uint32, through bool) error
	Override       types.LimitRules
}

var _ types.LimitRules = (*Rules)(nil)

// NewRules returns rules that cover every type with DefaultRule.
func NewRules() *Rules {
	return &Rules{Rules: limits.Rules{
		Types: map[string][]limits.Rule{}, Precision: limits.FixedPrecision(0), Emission: DefaultEmission(),
	}, Uncovered: map[string]bool{}}
}

func (r *Rules) forType(id string) limits.Rules {
	if _, ok := r.Types[id]; ok || r.Uncovered[id] {
		return r.Rules
	}
	return limits.Rules{BaseDecimals: r.BaseDecimals, Precision: r.Precision, Emission: r.Emission,
		Types: map[string][]limits.Rule{id: {DefaultRule()}}}
}

// ScheduledEmission implements types.LimitRules.
func (r *Rules) ScheduledEmission(ctx context.Context, day uint32) (math.Int, error) {
	if r.BeforeSchedule != nil {
		if err := r.BeforeSchedule(ctx, day, false); err != nil {
			return math.Int{}, err
		}
	}
	if r.Override != nil {
		return r.Override.ScheduledEmission(ctx, day)
	}
	return r.Rules.ScheduledEmission(ctx, day)
}

// ScheduledEmissionThrough implements types.LimitRules.
func (r *Rules) ScheduledEmissionThrough(ctx context.Context, day uint32) (math.Int, error) {
	if r.BeforeSchedule != nil {
		if err := r.BeforeSchedule(ctx, day, true); err != nil {
			return math.Int{}, err
		}
	}
	if r.Override != nil {
		return r.Override.ScheduledEmissionThrough(ctx, day)
	}
	return r.Rules.ScheduledEmissionThrough(ctx, day)
}

// Allocation implements types.LimitRules.
func (r *Rules) Allocation(ctx context.Context, id string, day uint32, algorithm uint32) (math.Int, error) {
	if r.Before != nil {
		if err := r.Before(ctx, id, day, algorithm); err != nil {
			return math.Int{}, err
		}
	}
	if r.Override != nil {
		return r.Override.Allocation(ctx, id, day, algorithm)
	}
	return r.forType(id).Allocation(ctx, id, day, algorithm)
}

// RewardTypeLimits implements types.LimitRules.
func (r *Rules) RewardTypeLimits(ctx context.Context, id string, day uint32, algorithm uint32) ([]types.RewardTypeLimit, error) {
	if r.Before != nil {
		if err := r.Before(ctx, id, day, algorithm); err != nil {
			return nil, err
		}
	}
	if r.Override != nil {
		return r.Override.RewardTypeLimits(ctx, id, day, algorithm)
	}
	return r.forType(id).RewardTypeLimits(ctx, id, day, algorithm)
}

// NewFixture builds the fixture with rules that cover every type.
func NewFixture(t testing.TB) *Fixture {
	t.Helper()
	rules := NewRules()
	f := NewFixtureWithRules(t, rules)
	f.Rules = rules
	return f
}

// NewFixtureWithTypes builds the fixture with rules that cover every type
// and the given distribution types.
func NewFixtureWithTypes(t testing.TB, ts ...Type) *Fixture {
	t.Helper()
	f := NewFixture(t)
	f.SetTypes(ts...)
	return f
}

// NewFixtureWithRules builds the fixture with the given limit rules, which
// may be nil, and no distribution types. Rules is left nil.
func NewFixtureWithRules(t testing.TB, rules types.LimitRules) *Fixture {
	t.Helper()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	db := dbm.NewMemDB()
	ms := store.NewCommitMultiStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	ms.MountStoreWithDB(key, storetypes.StoreTypeIAVL, db)
	require.NoError(t, ms.LoadLatestVersion())

	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)
	authority := sample.AccAddress()
	network, license, staking := NewNetwork(), NewLicense(), NewStaking()
	ctx := sdk.NewContext(ms, tmproto.Header{}, false, log.NewNopLogger())
	bank := NewBank()
	f := &Fixture{
		Ctx: ctx, Authority: authority, Cdc: cdc, Store: ms, Network: network, License: license, Staking: staking,
		Bank: bank, Accounts: NewAccounts(bank), Pool: &Pool{bank: bank},
		Config: TestConfig(), FeeExempt: RequiredFeeExempt(), Logs: new(bytes.Buffer), key: key, limitRules: rules,
		Formats: NewFormats(),
	}
	f.Keeper = f.build()
	return f
}
