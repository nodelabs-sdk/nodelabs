// Package keeper builds a distro keeper on an in-memory store for tests.
package keeper

import (
	"bytes"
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
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Fixture is a distro keeper with a fresh authority. No owner is set. Store
// is the multistore under Ctx, for tests that trace store access. Rules is
// the limit rules the keeper was given; a test may change them. Summary is
// the summary check the keeper was given: a test changes its answers in
// place, and its reasons with SetSummaryCheck, which rebuilds the keeper,
// since the keeper reads them once. Network is
// the node registry the keeper reads for voting; License and Staking are
// the weights the tally reads. Formats is the tree formats the keeper was
// given; SetTreeFormats rebuilds the keeper with others. Config and Types are the coded config and
// distribution types the keeper was built with, each type with its first
// and last dates and the reward types the fixture's algorithms give it;
// SetTypes rebuilds the keeper with others over the same store, as a
// software upgrade would. Algorithms, when not nil, are the algorithms the
// keeper is built with (SetAlgorithms); while it is nil the keeper is built
// with DefaultAlgorithms, worked out from Types so that each type's first
// and last dates are the ones its Type gives, or, when that gives none,
// with NoTypesAlgorithm, since the keeper needs at least one algorithm.
type Fixture struct {
	Keeper    keeper.Keeper
	Ctx       sdk.Context
	Authority string
	Cdc       codec.Codec
	Store     storetypes.CommitMultiStore
	Rules     *Rules
	Summary   *SummaryCheck
	Formats   types.TreeFormats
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
	// QueryOptions, when set, are the node's query options the keeper is
	// given (SetQueryOptions); otherwise it has the defaults.
	QueryOptions *types.QueryOptions

	key          *storetypes.KVStoreKey
	tkey         *storetypes.TransientStoreKey
	limitRules   types.LimitRules
	summaryCheck types.SummaryCheck
	noLicense    bool
}

// DropLicense rebuilds the keeper with no license keeper, as on a chain
// without the license module.
func (f *Fixture) DropLicense() {
	f.noLicense = true
	f.Keeper = f.build()
}

// TestRewardDenom is the reward denom of TestConfig.
const TestRewardDenom = "atoken"

// TestThreshold is the threshold of TestConfig's enabled groups, 0.667.
var TestThreshold = math.LegacyMustNewDecFromStr("0.667")

// TestVoterGroups are TestConfig's voter groups, all four defined (D-202):
// the license group on at TestThreshold, weighing TestLicenseType at 1 with
// no per-holder cap, so a holder's license weight is its count
// (License.Set); the validator group on at TestThreshold; the stakeholder
// and trusted groups off. Each call returns new groups, so a test may
// change them.
func TestVoterGroups() types.VoterGroups {
	return types.VoterGroups{
		License: &types.LicenseVoterGroup{
			Enabled: true, Threshold: TestThreshold,
			Weights:            []types.LicenseWeight{{LicenseType: TestLicenseType, Weight: math.LegacyOneDec()}},
			MaxWeightPerHolder: math.LegacyZeroDec(),
		},
		Validator:       &types.VoterGroup{Enabled: true, Threshold: TestThreshold},
		Stakeholder:     &types.VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
		TrustedOperator: &types.VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
	}
}

// TestConfig is the default config with TestRewardDenom and
// TestVoterGroups.
func TestConfig() types.Config {
	c := types.DefaultConfig()
	c.RewardDenom = TestRewardDenom
	c.Voting.Groups = TestVoterGroups()
	return c
}

// Type is a distribution type as a test defines it: its id, the first and
// last dates the fixture's algorithms give it (DefaultAlgorithms), and the
// reward types they give it. The module keeps reward types per algorithm
// (D-192); this pairing is the tests' shorthand for a network whose every
// algorithm lists the same reward types for a type.
type Type struct {
	types.TypeDates
	RewardTypes []types.AlgorithmRewardType
}

// NewType returns a Type with the given reward types.
func NewType(t types.TypeDates, rts ...types.AlgorithmRewardType) Type {
	return Type{TypeDates: t, RewardTypes: rts}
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

// DefaultAlgorithms works algorithms out from the types' FirstDay and
// EndDay, so that the first and last dates the module works out from them
// are the types' own: one algorithm on each day a type starts or the day
// after one ends, numbered from 1 in date order, listing every type whose
// dates cover that day. Types that all start on one day and never end give
// one algorithm, number 1, on that day. A type with no FirstDay is left out.
// A type with no reward types is listed with one, "<id>.default", since an
// algorithm must list at least one for each type it lists.
func DefaultAlgorithms(ts []Type) []types.Algorithm {
	set := map[uint32]bool{}
	for _, t := range ts {
		if t.FirstDay == 0 {
			continue
		}
		set[t.FirstDay] = true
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
			if t.FirstDay != 0 && types.CreatesDistributionFor(t.TypeDates, d) {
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

// NoTypesAlgorithm is the algorithm the fixture's keeper is built with when
// its types give none: number 1 from 1970-01-02, listing no type. The
// keeper refuses an empty algorithm list.
func NoTypesAlgorithm() types.Algorithm { return types.Algorithm{Number: 1, EffectiveDay: 1} }

// Definitions returns what the keeper is built with: the config and the
// algorithms, Algorithms or, while it is nil, DefaultAlgorithms, or
// NoTypesAlgorithm when those give none.
func (f *Fixture) Definitions() types.Definitions {
	as := f.Algorithms
	if as == nil {
		as = DefaultAlgorithms(f.Types)
		if len(as) == 0 {
			as = []types.Algorithm{NoTypesAlgorithm()}
		}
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
// DefaultAlgorithms, as SetTypes does. With none NewKeeper panics: a
// network defines at least one algorithm.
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

// SetSummaryCheck rebuilds the keeper with the given summary check, as
// SetTypes does; Summary is left as it is. NewKeeper panics on nil or on
// reasons that break the rules.
func (f *Fixture) SetSummaryCheck(c types.SummaryCheck) {
	f.summaryCheck = c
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
// rules, Uncovered and hooks, sharing their maps and functions), f's
// summary check, and f's types, algorithms, config, claim check and network
// actions. Each edit
// then changes the new fixture before its keeper is built. Its bond
// account, distro_bonds, is given funds, if any, as bank's genesis would,
// and gs is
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
	g.Summary, g.summaryCheck = f.Summary, f.summaryCheck
	for _, edit := range edits {
		edit(g)
	}
	g.Keeper = g.build()
	g.Ctx = g.Ctx.WithChainID(f.Ctx.ChainID())
	if !funds.IsZero() {
		g.Bank.Fund(ModuleAddress(types.BondAccountName).String(), funds...)
	}
	return g, g.Keeper.InitGenesis(g.Ctx, gs)
}

// TransientStore is the module's raw transient store under ctx, for tests
// that read what admission of a zero-fee claim kept (FreeClaimRewards),
// which the keeper does not export.
func (f *Fixture) TransientStore(ctx sdk.Context) storetypes.KVStore {
	return ctx.TransientStore(f.tkey)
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
	k := keeper.NewKeeper(f.Cdc, runtime.NewKVStoreService(f.key), runtime.NewTransientStoreService(f.tkey),
		log.NewLogger(f.Logs, log.OutputJSONOption()), f.Authority,
		f.Network, license, f.Staking, bonds,
		f.Config, d.Algorithms, f.limitRules, f.summaryCheck, f.ClaimCheck, f.NetworkActions, f.Formats)
	if f.FeeExempt != nil {
		k.SetFeeExemptChecker(f.FeeExempt)
	}
	if f.QueryOptions != nil {
		if err := k.SetQueryOptions(*f.QueryOptions); err != nil {
			panic(err)
		}
	}
	return k
}

// SetQueryOptions rebuilds the keeper over the same store with the node's
// query options o, as a node restarted with another app.toml would be.
func (f *Fixture) SetQueryOptions(o types.QueryOptions) {
	f.QueryOptions = &o
	f.Keeper = f.build()
}

// KeeperWith builds a second keeper over the same stores and the same
// network, license, staking and bank keepers, with the node's query options
// o, and leaves f's keeper as it is: two nodes with different app.toml
// files over one state.
func (f *Fixture) KeeperWith(o types.QueryOptions) keeper.Keeper {
	saved := f.QueryOptions
	f.QueryOptions = &o
	k := f.build()
	f.QueryOptions = saved
	return k
}

// AllQueriesOn are query options with every query on and a largest page of
// max.
func AllQueriesOn(max uint64) types.QueryOptions {
	return types.QueryOptions{MaxPageSize: max, ModuleAudit: true, DistributionAudit: true, TallyPreview: true, ChallengeSupport: true}
}

// SetTreeFormats rebuilds the keeper over the same store with other tree
// formats, as a software upgrade that changes them would.
func (f *Fixture) SetTreeFormats(formats types.TreeFormats) {
	f.Formats = formats
	f.Keeper = f.build()
}

// DefaultTreeFormats is the fixture's tree formats: version 1 from day 0.
func DefaultTreeFormats() types.TreeFormats { return types.TreeFormats{{Number: 1, EffectiveDay: 0}} }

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

// NewFixture builds the fixture with rules that cover every type and a
// summary check that lists no reason and gives none.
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

// NewFixtureWithRules builds the fixture with the given limit rules and no
// distribution types. Rules is left nil unless rules is a *Rules. The
// keeper refuses nil rules.
func NewFixtureWithRules(t testing.TB, rules types.LimitRules) *Fixture {
	t.Helper()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	tkey := storetypes.NewTransientStoreKey(types.TransientStoreKey)
	db := dbm.NewMemDB()
	ms := store.NewCommitMultiStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	ms.MountStoreWithDB(key, storetypes.StoreTypeIAVL, db)
	ms.MountStoreWithDB(tkey, storetypes.StoreTypeTransient, nil)
	require.NoError(t, ms.LoadLatestVersion())

	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)
	authority := sample.AccAddress()
	network, license, staking := NewNetwork(), NewLicense(), NewStaking()
	ctx := sdk.NewContext(ms, tmproto.Header{}, false, log.NewNopLogger())
	bank := NewBank()
	summary := &SummaryCheck{}
	f := &Fixture{
		Ctx: ctx, Authority: authority, Cdc: cdc, Store: ms, Network: network, License: license, Staking: staking,
		Bank: bank, Accounts: NewAccounts(bank), Pool: &Pool{bank: bank},
		Config: TestConfig(), FeeExempt: RequiredFeeExempt(), Logs: new(bytes.Buffer), key: key, tkey: tkey, limitRules: rules,
		Formats: DefaultTreeFormats(), Summary: summary, summaryCheck: summary,
	}
	if r, ok := rules.(*Rules); ok {
		f.Rules = r
	}
	f.Keeper = f.build()
	return f
}
