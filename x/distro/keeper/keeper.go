package keeper

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"cosmossdk.io/collections"
	storetypes "cosmossdk.io/core/store"
	"cosmossdk.io/log"

	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

	accesskeeper "github.com/nodelabs-sdk/nodelabs/access/keeper"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Keeper is the distro keeper. It holds the network's coded config and type
// definitions, the params, access, trusted members, emission settings,
// module totals, the type states and algorithm versions,
// snapshots and distributions, voting agents and votes, root tallies,
// tally records and round records, challenges with their index and
// supports, the network's limit rules, and the x/network, x/license,
// x/staking, bank, account and community pool keepers. Later stages add the
// other lifecycle collections under the prefixes numbered in types/keys.go.
type Keeper struct {
	cdc    codec.BinaryCodec
	logger log.Logger

	Schema collections.Schema

	Params           collections.Item[types.Params]
	EmissionSettings collections.Item[types.EmissionSettings]
	ModuleTotals     collections.Item[types.ModuleTotals]
	Grants           accesskeeper.Grants
	// TrustedMembers is the trusted voter group's members (D-154), with no
	// upper limit.
	TrustedMembers collections.KeySet[string]

	ChallengeSeq collections.Sequence

	// DistributionTypeStates holds each defined type's state record, created
	// when the type is first seen: at genesis or at the first block after
	// the start that added it to code.
	DistributionTypeStates collections.Map[string, types.DistributionTypeState]
	AlgorithmVersions      collections.Map[uint32, types.AlgorithmVersion]

	// Snapshots is keyed by day: each date's snapshot height, one unbroken
	// run of dates from the earliest first date (D-135). Nothing else marks
	// midnight: a block finds it by whether yesterday has a snapshot.
	Snapshots collections.Map[uint32, types.Snapshot]
	// Distributions is keyed by (type, day). There is no secondary index:
	// block processing walks each type's dates from the day after its last
	// finalized date (D-125), and queries by status scan a type's dates.
	Distributions collections.Map[collections.Pair[string, uint32], types.Distribution]

	// Votes is keyed by (type, day, round, operator) (D-168): one vote per
	// operator per round, replaced by its next vote in the same round
	// (D-14, D-15); a new round leaves earlier rounds' votes in place. They
	// are pruned, every round's, once the distribution is finalized, and
	// never before (pruneVotes, D-169).
	Votes collections.Map[collections.Quad[string, uint32, uint32, string], types.Vote]
	// VotedRoots is keyed by (type, day, round, root): each root voted for,
	// with its halves and summary.
	VotedRoots collections.Map[collections.Quad[string, uint32, uint32, []byte], types.VotedRoot]
	// VoteCounters is keyed by (type, day, round, agent) (D-20).
	VoteCounters collections.Map[collections.Quad[string, uint32, uint32, string], types.VoteCounter]
	// RootTallies is keyed by (type, day, round, root): the latest tally's
	// totals for each root with a counted vote (D-81).
	RootTallies collections.Map[collections.Quad[string, uint32, uint32, []byte], types.RootTally]
	// TallyRecords is keyed by (type, day, round): the round's latest tally
	// (Q-12, Q-20).
	TallyRecords collections.Map[collections.Triple[string, uint32, uint32], types.TallyRecord]
	// DistributionRounds is keyed by (type, day, round): written when the
	// round opens, completed at approval and at reset, never
	// pruned (D-80).
	DistributionRounds collections.Map[collections.Triple[string, uint32, uint32], types.DistributionRound]

	// VotingAgents is keyed by agent: the agent and its one operator
	// (D-16). A revoke deletes it; past voting agents are in the events.
	VotingAgents collections.Map[string, types.VotingAgent]
	// AgentsByOperator indexes (operator, agent) for every voting agent, so
	// counting an operator's agents walks at most its own.
	AgentsByOperator collections.KeySet[collections.Pair[string, string]]
	// AgentChangeCounters is keyed by operator: its authorizations and
	// revocations on the UTC day of the last one (D-142).
	AgentChangeCounters collections.Map[string, types.DailyCounter]

	// Challenges is keyed by challenge id, from 1 (ChallengeSeq holds the
	// last id given out). ChallengesByDistribution indexes (type, day, id)
	// for every challenge, in every status: each write of a challenge keeps
	// it. ChallengeSupports is keyed by (challenge id, supporter).
	Challenges               collections.Map[uint64, types.Challenge]
	ChallengesByDistribution collections.KeySet[collections.Triple[string, uint32, uint64]]
	ChallengeSupports        collections.Map[collections.Pair[uint64, string], types.ChallengeSupport]

	// ClaimChunks are the claim bits, 256 leaves a chunk (D-75), keyed
	// (type, day, chunk). A chunk is written with the first claim of one of
	// its leaves and pruned once its date is CLOSED.
	ClaimChunks collections.Map[collections.Triple[string, uint32, uint64], types.ClaimChunk]
	// ClosedDaysToPrune is the prune queue: (type, day) of each CLOSED date
	// that still has claim chunks. A claim that closes a date adds it; the
	// block step removes it once the date's chunks are gone. Each type
	// state's closed_days_to_prune counts its entries, so a type with none
	// is never walked.
	ClosedDaysToPrune collections.KeySet[collections.Pair[string, uint32]]
	// WalletHolds are the wallets on hold (D-78), keyed by the wallet's
	// address bytes, the form a claim has for its recipient. A hold writes
	// one; a release deletes it.
	WalletHolds collections.Map[sdk.AccAddress, types.WalletHold]

	// storeService opens the module's whole store, for ReplaceEarlierModule,
	// which deletes every key in it, collections or not.
	storeService storetypes.KVStoreService

	authority   string
	config      types.Config
	defs        types.TypeDefinitions
	startup     *startupState
	wiring      *wiring
	limitRules  types.LimitRules
	treeFormats types.TreeFormats
	// claimCheck is the network's claim check (D-179), or nil for none.
	claimCheck types.ClaimCheck
	// licenseWeights is the license group's weights and cap in the form the
	// tally adds them up in, built once from config.
	licenseWeights types.LicenseWeights
	networkKeeper  types.NetworkKeeper
	licenseKeeper  types.LicenseKeeper
	stakingKeeper  types.StakingKeeper
	bonds          types.BondKeepers
}

// startupState is shared by every copy of the keeper: whether the start-up
// checks have run since this process started. It is memory, not state, and
// it guards only checks that read and can refuse (runStartupChecks): a
// discarded execution that set it leaves the kept execution of the same
// block nothing to do that it would have done differently. Nothing that
// writes state depends on it.
type startupState struct{ checked bool }

// wiring is shared by every copy of the keeper: what the app sets after
// building it. The app builds its fee-exemption gate from the keeper's
// admission check, so the gate exists only after the keeper.
type wiring struct{ feeExempt types.FeeExemptChecker }

// SetFeeExemptChecker gives the keeper the app's fee-exemption gate, which
// the start-up checks read: the node refuses to start unless the checker
// lists every message in types.RequiredFeeExemptMessages as fee-exempt.
// That proves nothing about the app's ante chain or the admission check the
// gate routes to; types.FeeExemptMessages lists what the app must do
// besides. Call it once, when the app is built, before the first block.
func (k Keeper) SetFeeExemptChecker(c types.FeeExemptChecker) { k.wiring.feeExempt = c }

// NewKeeper builds the keeper. An empty authority defaults to the governance
// module account; depinject passes the configured one. config is the
// network's coded config, distTypes its distribution types (D-136, D-137)
// and versions the reward types each algorithm version defines (FB-6);
// NewKeeper panics if any of them is invalid (Config.Validate,
// types.NewTypeDefinitions, ErrInvalidTypeConfig), so an app with a bad
// definition is never built. A version may be defined in code before it is
// registered on chain, and must be: registering it fails otherwise. A
// registered version the code does not define fails the votes and claims
// under it and nothing else. limitRules is the network's emission limits
// (D-61, D-62). It may be nil only on a network that defines no type:
// NewKeeper panics otherwise. treeFormats is the network's SDK Tree Format
// version for each date (D-173); it is required, and NewKeeper panics
// without it, or if it has a Validate method (as types.TreeFormatSchedule
// does) that refuses it. claimCheck is the network's own claim check
// (D-179), or nil for none: it runs once for each valid reward of a claim
// that is not already paid, on a copy of state that is thrown away, and can
// only refuse. networkActions are the network's own actions (D-182), or
// none: they join the module's vocabulary, scoped to a distribution type or
// module-wide, and are granted, revoked, queried and checked like the
// module's own (RequireAction, HasAction); NewKeeper panics with
// ErrInvalidTypeConfig, naming the action, on one that is badly named,
// repeats another action or starts with a category the module uses
// (types.ValidateNetworkActions). networkKeeper is x/network's
// keeper. It may be nil only on a chain with no voting: authorizing a voting
// agent and voting fail without it, and a tally counts no vote.
// licenseKeeper and stakingKeeper are what the tally reads weights from
// (D-6). Either may be nil only on a chain that never tallies: without the
// license keeper every license weight and the license group's eligible total
// read zero, and the start-up check of the license weights' types is
// skipped; without the staking keeper every validator and stake weight
// and those groups' eligible totals read zero, so an enabled group that
// depends on it is never met (D-7). bonds are the bank and account keepers
// challenge bonds need, both required (NewKeeper panics without them), and
// an optional community pool keeper: without one, a slash to the community
// pool is refused (D-139). The account keeper's module account permissions
// must have an entry for the module (NewKeeper panics without one).
func NewKeeper(cdc codec.BinaryCodec, storeService storetypes.KVStoreService, logger log.Logger, authority string,
	config types.Config, distTypes []types.DistributionType, versions []types.AlgorithmVersionDefinition,
	limitRules types.LimitRules, treeFormats types.TreeFormats,
	claimCheck types.ClaimCheck, networkActions []types.NetworkAction,
	networkKeeper types.NetworkKeeper, licenseKeeper types.LicenseKeeper, stakingKeeper types.StakingKeeper,
	bonds types.BondKeepers,
) Keeper {
	if authority == "" {
		authority = authtypes.NewModuleAddress(govtypes.ModuleName).String()
	}
	if bonds.Bank == nil || bonds.Account == nil {
		panic("distro: the bank and account keepers are required for challenge bonds")
	}
	// The bank keeper panics on a module with no entry in the account
	// keeper's permission map, so a missing entry would surface only when
	// the first challenge is filed.
	addr, perms := bonds.Account.GetModuleAddressAndPermissions(types.ModuleName)
	if addr == nil {
		panic(fmt.Sprintf("distro: the account keeper has no module account permissions for %q: add it to the app's module account "+
			"permissions (maccPerms) with types.ModuleAccountPermissions: %s, and %s if slashed bonds may be burned", types.ModuleName, authtypes.Minter, authtypes.Burner))
	}
	// Claims mint what they pay (D-65, Technical reference 16): the app
	// must give the module account the Minter permission. A claim also
	// checks the account the chain stores (checkMinter), which an older
	// chain may have written without it.
	if !slices.Contains(perms, authtypes.Minter) {
		panic(fmt.Sprintf("distro: the app's module account permissions (maccPerms) give %q no %s permission; claims mint what they pay",
			types.ModuleName, authtypes.Minter))
	}
	if err := config.Validate(); err != nil {
		panic(err)
	}
	defs, err := types.NewTypeDefinitions(distTypes, versions, config.Limits.AllowLongRewardTypeIds)
	if err != nil {
		panic(err)
	}
	if defs, err = defs.WithNetworkActions(networkActions); err != nil {
		panic(err)
	}
	if defs.Len() > 0 && limitRules == nil {
		panic(types.ErrInvalidTypeConfig.Wrap("distribution types are defined but no limit rules are given"))
	}
	if treeFormats == nil {
		panic("distro: the network's tree formats (types.TreeFormats) are required: they give each date's SDK Tree Format version; " +
			"use types.OneTreeFormat(1) for version 1 on every date")
	}
	if v, ok := treeFormats.(interface{ Validate() error }); ok {
		if err := v.Validate(); err != nil {
			panic(fmt.Sprintf("distro: invalid tree formats: %s", err))
		}
	}
	sb := collections.NewSchemaBuilder(storeService)

	k := Keeper{
		cdc:    cdc,
		logger: logger.With(log.ModuleKey, "x/"+types.ModuleName),

		Params:           collections.NewItem(sb, types.ParamsPrefix, "params", codec.CollValue[types.Params](cdc)),
		EmissionSettings: collections.NewItem(sb, types.EmissionSettingsPrefix, "emission_settings", codec.CollValue[types.EmissionSettings](cdc)),
		ModuleTotals:     collections.NewItem(sb, types.ModuleTotalsPrefix, "module_totals", codec.CollValue[types.ModuleTotals](cdc)),
		// Scoped actions, the module's and the network's, name a
		// distribution type defined in code.
		Grants: accesskeeper.NewGrants(sb, types.GrantsPrefix, "grants", types.ModuleName,
			defs.SpecFor(func(_ context.Context, scope string) (bool, error) {
				return defs.Has(scope), nil
			})),
		TrustedMembers: collections.NewKeySet(sb, types.TrustedMembersPrefix, "trusted_members", collections.StringKey),

		ChallengeSeq: collections.NewSequence(sb, types.ChallengeSeqPrefix, "challenge_seq"),

		DistributionTypeStates: collections.NewMap(sb, types.DistributionTypeStatesPrefix, "distribution_type_states", collections.StringKey,
			codec.CollValue[types.DistributionTypeState](cdc)),
		AlgorithmVersions: collections.NewMap(sb, types.AlgorithmVersionsPrefix, "algorithm_versions", collections.Uint32Key, codec.CollValue[types.AlgorithmVersion](cdc)),

		Snapshots: collections.NewMap(sb, types.SnapshotsPrefix, "snapshots", collections.Uint32Key, codec.CollValue[types.Snapshot](cdc)),
		Distributions: collections.NewMap(sb, types.DistributionsPrefix, "distributions",
			collections.PairKeyCodec(collections.StringKey, collections.Uint32Key), codec.CollValue[types.Distribution](cdc)),

		Votes: collections.NewMap(sb, types.VotesPrefix, "votes",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.StringKey), codec.CollValue[types.Vote](cdc)),
		VotedRoots: collections.NewMap(sb, types.VotedRootsPrefix, "voted_roots",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.BytesKey), codec.CollValue[types.VotedRoot](cdc)),
		VoteCounters: collections.NewMap(sb, types.VoteCountersPrefix, "vote_counters",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.StringKey), codec.CollValue[types.VoteCounter](cdc)),
		RootTallies: collections.NewMap(sb, types.RootTalliesPrefix, "root_tallies",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.BytesKey), codec.CollValue[types.RootTally](cdc)),
		TallyRecords: collections.NewMap(sb, types.TallyRecordsPrefix, "tally_records",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key), codec.CollValue[types.TallyRecord](cdc)),
		DistributionRounds: collections.NewMap(sb, types.DistributionRoundsPrefix, "distribution_rounds",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key), codec.CollValue[types.DistributionRound](cdc)),

		VotingAgents: collections.NewMap(sb, types.VotingAgentsPrefix, "voting_agents", collections.StringKey, codec.CollValue[types.VotingAgent](cdc)),
		AgentsByOperator: collections.NewKeySet(sb, types.AgentsByOperatorPrefix, "agents_by_operator",
			collections.PairKeyCodec(collections.StringKey, collections.StringKey)),
		AgentChangeCounters: collections.NewMap(sb, types.AgentChangeCountersPrefix, "agent_change_counters", collections.StringKey,
			codec.CollValue[types.DailyCounter](cdc)),

		Challenges: collections.NewMap(sb, types.ChallengesPrefix, "challenges", collections.Uint64Key, codec.CollValue[types.Challenge](cdc)),
		ChallengesByDistribution: collections.NewKeySet(sb, types.ChallengesByDistributionPrefix, "challenges_by_distribution",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint64Key)),
		ChallengeSupports: collections.NewMap(sb, types.ChallengeSupportsPrefix, "challenge_supports",
			collections.PairKeyCodec(collections.Uint64Key, collections.StringKey), codec.CollValue[types.ChallengeSupport](cdc)),

		ClaimChunks: collections.NewMap(sb, types.ClaimChunksPrefix, "claim_chunks",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint64Key), codec.CollValue[types.ClaimChunk](cdc)),
		ClosedDaysToPrune: collections.NewKeySet(sb, types.ClosedDaysToPrunePrefix, "closed_days_to_prune",
			collections.PairKeyCodec(collections.StringKey, collections.Uint32Key)),
		WalletHolds: collections.NewMap(sb, types.WalletHoldsPrefix, "wallet_holds", sdk.AccAddressKey, codec.CollValue[types.WalletHold](cdc)),

		storeService:   storeService,
		authority:      authority,
		config:         config,
		defs:           defs,
		startup:        &startupState{},
		wiring:         &wiring{},
		limitRules:     limitRules,
		treeFormats:    treeFormats,
		claimCheck:     claimCheck,
		licenseWeights: types.NewLicenseWeights(config.Voting.Groups.License),
		networkKeeper:  networkKeeper,
		licenseKeeper:  licenseKeeper,
		stakingKeeper:  stakingKeeper,
		bonds:          bonds,
	}
	schema, err := sb.Build()
	if err != nil {
		panic(err)
	}
	k.Schema = schema
	return k
}

// Logger returns the module logger.
func (k Keeper) Logger() log.Logger { return k.logger }

// GetAuthority returns the module authority.
func (k Keeper) GetAuthority() string { return k.authority }

// GetConfig returns the network's coded config.
func (k Keeper) GetConfig() types.Config { return k.config }

// TypeDefinitions returns the network's coded distribution types and the
// reward types each algorithm version defines.
func (k Keeper) TypeDefinitions() types.TypeDefinitions { return k.defs }

// GetParams returns the params, or the defaults when never set.
func (k Keeper) GetParams(ctx context.Context) (types.Params, error) {
	p, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return types.DefaultParams(), nil
	}
	return p, err
}

// GetEmissionSettings returns the emission settings, or the defaults.
func (k Keeper) GetEmissionSettings(ctx context.Context) (types.EmissionSettings, error) {
	e, err := k.EmissionSettings.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return types.DefaultEmissionSettings(), nil
	}
	return e, err
}

// GetModuleTotals returns the module totals, zero when never set.
func (k Keeper) GetModuleTotals(ctx context.Context) (types.ModuleTotals, error) {
	t, err := k.ModuleTotals.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return types.DefaultGenesis().ModuleTotals, nil
	}
	return t, err
}

// HasAction reports whether address holds action for scope: the distribution
// type for a scoped action, empty for an unscoped one. No account, the owner
// and governance included, holds an action by default (D-39).
func (k Keeper) HasAction(ctx context.Context, address, action, scope string) (bool, error) {
	return k.Grants.HasGrant(ctx, address, action, scope)
}

// RequireAction returns ErrUnauthorized unless address holds the action.
// Later stages call it from every permissioned handler.
func (k Keeper) RequireAction(ctx context.Context, address, action, scope string) error {
	ok, err := k.HasAction(ctx, address, action, scope)
	if err != nil {
		return err
	}
	if !ok {
		return types.ErrUnauthorized.Wrapf("%s does not hold %q for scope %q", address, action, scope)
	}
	return nil
}

// setOwner writes the owner, leaving every other setting and every grant as
// it is, and emits the ownership event. An empty owner clears it. It is the
// only writer of the owner outside genesis.
func (k Keeper) setOwner(ctx context.Context, owner string) error {
	p, err := k.GetParams(ctx)
	if err != nil {
		return err
	}
	p.Owner = owner
	if err := k.Params.Set(ctx, p); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(accesstypes.TransferOwnershipEvent(types.ModuleName, owner))
	return nil
}

// requireOwner fails while no owner is set and for any other signer.
func (k Keeper) requireOwner(ctx context.Context, signer string) error {
	p, err := k.GetParams(ctx)
	if err != nil {
		return err
	}
	if p.Owner == "" {
		return types.ErrUnauthorized.Wrapf("no owner is set for module %q", types.ModuleName)
	}
	if p.Owner != signer {
		return types.ErrUnauthorized.Wrapf("signer %s is not the owner of module %q", signer, types.ModuleName)
	}
	return nil
}

// lastEndedDay returns the last date that has ended at this block's time:
// the day before the block's day. It may be -1 near the epoch.
func lastEndedDay(ctx context.Context) int64 {
	return types.DayOf(sdk.UnwrapSDKContext(ctx).BlockTime()) - 1
}

// activeAlgorithmVersion returns the version active for day: the one with
// the latest effective_day at or before it (D-83). Versions and
// effective days increase together, so it is the first such version going
// down from the newest. found is false when no version covers the day.
func (k Keeper) activeAlgorithmVersion(ctx context.Context, day uint32) (v types.AlgorithmVersion, found bool, err error) {
	err = k.AlgorithmVersions.Walk(ctx, new(collections.Range[uint32]).Descending(), func(_ uint32, av types.AlgorithmVersion) (bool, error) {
		if av.EffectiveDay <= day {
			v, found = av, true
			return true, nil
		}
		return false, nil
	})
	return v, found, err
}

// isActiveVersion reports whether version is the algorithm version active
// for day (D-83), and returns its record: it takes effect on or before day,
// and the next version, if any, after day. It reads at most two records,
// whatever the number of versions, so a vote's cost does not grow with them.
func (k Keeper) isActiveVersion(ctx context.Context, version, day uint32) (types.AlgorithmVersion, bool, error) {
	v, err := k.AlgorithmVersions.Get(ctx, version)
	if errors.Is(err, collections.ErrNotFound) {
		return v, false, nil
	}
	if err != nil {
		return v, false, err
	}
	// A version not yet in effect for day is refused without reading the
	// next one.
	if !types.VersionActivated(v, day) {
		return v, false, nil
	}
	it, err := k.AlgorithmVersions.Iterate(ctx, new(collections.Range[uint32]).StartExclusive(version))
	if err != nil {
		return v, false, err
	}
	defer it.Close()
	if !it.Valid() {
		return v, types.VersionActiveFor(v, nil, day), nil
	}
	next, err := it.Value()
	if err != nil {
		return v, false, err
	}
	return v, types.VersionActiveFor(v, &next, day), nil
}
