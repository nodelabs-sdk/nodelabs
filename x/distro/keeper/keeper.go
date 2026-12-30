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
// definitions, the params, access, trusted operators, module totals, the type
// states, snapshots and distributions, voting agents and votes,
// root tallies, tallies and round records, pruning records, challenges with
// their index and supports, claims records, claim chunks and the closed
// distributions whose chunks can be pruned, the rewards admitted zero-fee
// claims will pay in this block and the distributions to close at its end
// (in the transient store), the network's
// limit rules, and the x/network, x/license, x/staking, bank, account and
// community pool keepers. Every store prefix is numbered in types/keys.go.
type Keeper struct {
	logger log.Logger

	Schema collections.Schema

	Params       collections.Item[types.Params]
	ModuleTotals collections.Item[types.ModuleTotals]
	Grants       accesskeeper.Grants
	// TrustedOperators is the trusted operator voter group (D-154), with no
	// upper limit.
	TrustedOperators collections.KeySet[string]

	ChallengeSeq collections.Sequence

	// DistributionTypes holds each defined type's type record, created
	// when the type is first seen: at genesis or at the first block after
	// the start that added it to code.
	DistributionTypes collections.Map[string, types.DistributionType]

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
	// CandidateRoots is keyed by (type, day, round, root): each root voted for,
	// with its halves and summary.
	CandidateRoots collections.Map[collections.Quad[string, uint32, uint32, []byte], types.CandidateRoot]
	// VoteCounters is keyed by (type, day, round, agent) (D-20).
	VoteCounters collections.Map[collections.Quad[string, uint32, uint32, string], types.VoteCounter]
	// RootTallies is keyed by (type, day, round, root): the latest tally's
	// totals for each root with weight in an enabled voter group (D-81).
	RootTallies collections.Map[collections.Quad[string, uint32, uint32, []byte], types.RootTally]
	// Tallies is keyed by (type, day, round): the round's latest tally, with
	// the groups, thresholds and total eligible weights it used and its
	// result (D-120).
	Tallies collections.Map[collections.Triple[string, uint32, uint32], types.Tally]
	// DistributionRounds is keyed by (type, day, round): written when the
	// round opens, completed at approval and at reset, never
	// pruned (D-80).
	DistributionRounds collections.Map[collections.Triple[string, uint32, uint32], types.DistributionRound]
	// DistributionPruning is keyed by (type, day): which of a
	// distribution's records have been pruned, written in the block that
	// prunes the first of them (D-222). A distribution with none pruned has
	// no record. Queries answer from it, never from whether pruning is on.
	DistributionPruning collections.Map[collections.Pair[string, uint32], types.DistributionPruning]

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
	// it. ChallengeSupporters is keyed by (challenge id, address).
	Challenges               collections.Map[uint64, types.Challenge]
	ChallengesByDistribution collections.KeySet[collections.Triple[string, uint32, uint64]]
	ChallengeSupporters      collections.Map[collections.Pair[uint64, string], types.ChallengeSupporter]

	// DistributionClaims is keyed by (type, day): what a finalized
	// distribution's claims have paid (D-67, D-222). Finalizing creates it,
	// with nothing claimed; a claim only updates it, never creates it; it is
	// never deleted or overwritten. Every FINALIZED or CLOSED distribution
	// has one, and no other.
	DistributionClaims collections.Map[collections.Pair[string, uint32], types.DistributionClaims]
	// ClaimChunks are the claim bits, 256 leaves a chunk (D-75), keyed
	// (type, day, chunk). A chunk is written with the first claim of one of
	// its leaves. Once its date is CLOSED the block step prunes it, but only
	// while pruning.claim_chunks is on; off, the default, chunks are kept
	// for good (D-188).
	ClaimChunks collections.Map[collections.Triple[string, uint32, uint64], types.ClaimChunk]
	// ClaimChunksToPrune is (type, day) of each CLOSED date whose claim
	// chunks can be pruned (Technical reference 2.8, D-188). Closing adds a
	// date that has claim chunks, whether or not pruning is on; pruning
	// removes it once its chunks are gone, or when it keeps them because a
	// check failed. Its first key says whether there are chunks to prune,
	// for every type at once.
	ClaimChunksToPrune collections.KeySet[collections.Pair[string, uint32]]
	// freeClaimRewards is FreeClaimRewards (Technical reference 2.8,
	// D-203): (type, day, index) of each reward an admitted zero-fee claim
	// will pay in this block, in the transient store, which the SDK clears
	// after every block. It is unexported on purpose: admission of a
	// zero-fee claim (admitSelfClaim) is the only code that reads or writes
	// it. The claim handler, paid claims, queries, genesis, the audit and
	// the block steps never touch it.
	freeClaimRewards collections.KeySet[collections.Triple[string, uint32, uint64]]
	// distributionsToClose is DistributionsToClose (Technical reference 2.8,
	// 8.7, D-222): (type, day) of each distribution whose last reward a
	// claim paid in this block, in the transient store. The claim handler
	// adds to it, and the module's EndBlock closes each one, and removes it,
	// after the claims of the block, those of passed proposals included. A
	// failed claim adds nothing: its writes are discarded with the rest.
	// Since a claim writes the transient store, a claim cannot run inside
	// an EVM precompile that is given only the persistent stores, as Cosmos
	// EVM's are: the module has no precompile, and a network that adds one
	// for claims must give it this store too.
	distributionsToClose collections.KeySet[collections.Pair[string, uint32]]
	// transientSchema is the transient store's schema, kept so tests can
	// read its prefixes.
	transientSchema collections.Schema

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
	// summaryCheck is the network's summary check (D-198); summaryReasons
	// are the reasons it lists, read once when the keeper is built.
	summaryCheck   types.SummaryCheck
	summaryReasons types.SummaryCheckReasons
	// claimCheck is the network's claim check (D-179), or nil for none.
	claimCheck types.ClaimCheck
	// networkReasons are the reasons claimCheck lists, read once when the
	// keeper is built; skipReasons are every reason a claim may name in
	// skip: the module's own and the network's (D-180).
	networkReasons map[string]struct{}
	skipReasons    map[string]struct{}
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
// admission check, so the gate exists only after the keeper. queries are the
// node's query options (SetQueryOptions), which only the query service
// reads.
type wiring struct {
	feeExempt types.FeeExemptChecker
	queries   types.QueryOptions
}

// SetFeeExemptChecker gives the keeper the app's fee-exemption gate, which
// the start-up checks read: the node refuses to start unless the checker
// lists every message in types.RequiredFeeExemptMessages as fee-exempt.
// That proves nothing about the app's ante chain or the admission check the
// gate routes to; types.FeeExemptMessages lists what the app must do
// besides. Call it once, when the app is built, before the first block.
func (k Keeper) SetFeeExemptChecker(c types.FeeExemptChecker) { k.wiring.feeExempt = c }

// SetQueryOptions gives the keeper the node's query options, the
// distro.queries section of its app.toml (types.ReadQueryOptions reads them
// from the app options the node's app constructor is given): the largest
// page of a paged query, and whether the node answers ModuleAudit,
// DistributionAudit, TallyPreview and ChallengeSupport. Without a call the keeper uses
// types.DefaultQueryOptions. Options that fail Validate are refused, and the
// node must not start with them. Call it once, when the app is built, before
// the node serves queries.
//
// They are each node's own choice: only the query service reads them. No
// message, block step, genesis, upgrade or audit reads them, so they never
// change what a block computes.
func (k Keeper) SetQueryOptions(o types.QueryOptions) error {
	if err := o.Validate(); err != nil {
		return err
	}
	k.wiring.queries = o
	return nil
}

// QueryOptions returns the node's query options (SetQueryOptions).
func (k Keeper) QueryOptions() types.QueryOptions { return k.wiring.queries }

// NewKeeper builds the keeper. storeService is the module's store and
// transientStoreService its transient store (types.TransientStoreKey), which
// the SDK clears after every block; both are required. The transient store
// holds FreeClaimRewards, which admission of a zero-fee claim reads and
// writes (D-203), and DistributionsToClose, which a claim that pays a
// distribution's last reward writes and EndBlock reads (D-222). An empty authority defaults to the governance
// module account; depinject passes the configured one. networkKeeper is
// x/network's keeper. It may be nil only on a chain with no voting:
// authorizing a voting agent and voting fail without it, and a tally counts
// no vote. licenseKeeper and stakingKeeper are what the tally reads weights
// from (D-6). Either may be nil only on a chain that never tallies: without
// the license keeper every license weight and the license group's eligible
// total read zero, and the start-up check of the license weights' types is
// skipped; without the staking keeper every validator and stake weight and
// those groups' eligible totals read zero, so an enabled group that depends
// on it is never met (D-7). bonds are the bank and account keepers
// challenge bonds need, both required (NewKeeper panics without them), and
// an optional community pool keeper: without one, a slash to the community
// pool is refused (D-139). The account keeper's module account permissions
// must have an entry for the module (NewKeeper panics without one).
//
// Then the network's parts, in the order of the Technical reference's
// section 5 (Network Implementation Guide, section 2):
//
//   - config is the network's coded config. NewKeeper panics if it is
//     invalid (Config.Validate).
//   - algorithms are its algorithms (D-190 to D-193), at least one: each
//     with its number, its effective date, the distribution types it lists
//     and their reward types, from which each type's first and last dates
//     are worked out once, here (types.NewTypeDefinitions). NewKeeper
//     panics, with ErrInvalidConfig, on none or on an invalid one.
//     Nothing about the algorithms is stored; the checks against state run
//     after genesis and at the first block after each start (D-194).
//   - limitRules is its emission schedule and limit rules (D-61, D-199);
//     required: NewKeeper panics without them.
//   - summaryCheck is its summary check (D-198); required: a network with no
//     rules of its own passes types.NoSummaryCheck{}. NewKeeper panics,
//     with ErrInvalidConfig, without one, or on a reason its Reasons
//     method lists that breaks the reason rules
//     (types.ValidateSummaryCheckReasons).
//   - claimCheck is its own claim check (D-179), or nil for none: it runs
//     once for each valid reward of a claim that is not already paid, on a
//     copy of state that is thrown away, and can only refuse; NewKeeper
//     panics with ErrInvalidConfig, naming the reason, if a reason its
//     Reasons method lists is badly named, starts with the claim category or
//     is listed twice (types.ValidateClaimReasons).
//   - networkActions are its own actions (D-182), or none: they join the
//     module's vocabulary, module-wide like the module's own, and are
//     granted, revoked, queried and checked like the module's own
//     (RequireAction, HasAction); NewKeeper panics with
//     ErrInvalidConfig, naming the action, on one that is badly named,
//     repeats another action or starts with a category the module uses
//     (types.ValidateNetworkActions).
//   - treeFormats is its list of SDK Tree Format versions, each with its
//     first date (D-173); required: NewKeeper panics on an empty or badly
//     ordered list (types.TreeFormats.Validate). A version the running code
//     does not support is allowed (D-151).
func NewKeeper(cdc codec.BinaryCodec, storeService storetypes.KVStoreService, transientStoreService storetypes.TransientStoreService,
	logger log.Logger, authority string,
	networkKeeper types.NetworkKeeper, licenseKeeper types.LicenseKeeper, stakingKeeper types.StakingKeeper,
	bonds types.BondKeepers,
	config types.Config, algorithms []types.Algorithm, limitRules types.LimitRules, summaryCheck types.SummaryCheck,
	claimCheck types.ClaimCheck, networkActions []types.NetworkAction, treeFormats types.TreeFormats,
) Keeper {
	if authority == "" {
		authority = authtypes.NewModuleAddress(govtypes.ModuleName).String()
	}
	if storeService == nil || transientStoreService == nil {
		panic("distro: the module's store and its transient store (types.TransientStoreKey) are both required")
	}
	if bonds.Bank == nil || bonds.Account == nil {
		panic("distro: the bank and account keepers are required for challenge bonds")
	}
	// The bank keeper panics on a module with no entry in the account
	// keeper's permission map, so a missing entry would surface only when
	// the first claim is paid or the first challenge is filed. Both module
	// accounts are checked (D-226).
	for _, name := range []string{types.ModuleName, types.BondAccountName} {
		if addr, _ := bonds.Account.GetModuleAddressAndPermissions(name); addr == nil {
			panic(fmt.Sprintf("distro: the account keeper has no module account permissions for %q: add the module's two accounts to the app's "+
				"module account permissions (maccPerms) with types.ModuleAccountPermissions: %s with %s, and %s with %s if slashed bonds may be burned",
				name, types.ModuleName, authtypes.Minter, types.BondAccountName, authtypes.Burner))
		}
	}
	_, perms := bonds.Account.GetModuleAddressAndPermissions(types.ModuleName)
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
	if len(algorithms) == 0 {
		panic(types.ErrInvalidConfig.Wrap("no algorithm is given: a network defines at least one"))
	}
	defs, err := types.NewTypeDefinitions(algorithms, config.Limits.AllowLongRewardTypeIds)
	if err != nil {
		panic(err)
	}
	if defs, err = defs.WithNetworkActions(networkActions); err != nil {
		panic(err)
	}
	// The network's claim check lists every reason it can give, so a claim
	// can name them in skip (D-180); a badly named or repeated one stops the
	// node (Technical reference 7.7).
	networkReasons := map[string]struct{}{}
	skipReasons := map[string]struct{}{}
	for _, r := range types.ModuleClaimReasons {
		skipReasons[r] = struct{}{}
	}
	if claimCheck != nil {
		listed := claimCheck.Reasons()
		if err := types.ValidateClaimReasons(listed); err != nil {
			panic(err)
		}
		for _, r := range listed {
			networkReasons[r] = struct{}{}
			skipReasons[r] = struct{}{}
		}
	}
	if limitRules == nil {
		panic(types.ErrInvalidConfig.Wrap("no limit rules are given: every network supplies its emission schedule and limit rules"))
	}
	// The summary check lists every reason it can give, read once; a badly
	// named or repeated one stops the node, as a claim check's does.
	summaryReasons, err := types.NewSummaryCheckReasons(summaryCheck)
	if err != nil {
		panic(err)
	}
	if err := treeFormats.Validate(); err != nil {
		panic(fmt.Sprintf("distro: invalid tree formats: %s", err))
	}
	sb := collections.NewSchemaBuilder(storeService)

	k := Keeper{
		logger: logger.With(log.ModuleKey, "x/"+types.ModuleName),

		Params:       collections.NewItem(sb, types.ParamsPrefix, "params", codec.CollValue[types.Params](cdc)),
		ModuleTotals: collections.NewItem(sb, types.ModuleTotalsPrefix, "module_totals", codec.CollValue[types.ModuleTotals](cdc)),
		// The actions, the module's and the network's, take no scope.
		Grants:           accesskeeper.NewGrants(sb, types.GrantsPrefix, "grants", types.ModuleName, defs.SpecFor()),
		TrustedOperators: collections.NewKeySet(sb, types.TrustedOperatorsPrefix, "trusted_operators", collections.StringKey),

		ChallengeSeq: collections.NewSequence(sb, types.ChallengeSeqPrefix, "challenge_seq"),

		DistributionTypes: collections.NewMap(sb, types.DistributionTypesPrefix, "distribution_types", collections.StringKey,
			codec.CollValue[types.DistributionType](cdc)),

		Snapshots: collections.NewMap(sb, types.SnapshotsPrefix, "snapshots", collections.Uint32Key, codec.CollValue[types.Snapshot](cdc)),
		Distributions: collections.NewMap(sb, types.DistributionsPrefix, "distributions",
			collections.PairKeyCodec(collections.StringKey, collections.Uint32Key), codec.CollValue[types.Distribution](cdc)),

		Votes: collections.NewMap(sb, types.VotesPrefix, "votes",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.StringKey), codec.CollValue[types.Vote](cdc)),
		CandidateRoots: collections.NewMap(sb, types.CandidateRootsPrefix, "candidate_roots",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.BytesKey), codec.CollValue[types.CandidateRoot](cdc)),
		VoteCounters: collections.NewMap(sb, types.VoteCountersPrefix, "vote_counters",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.StringKey), codec.CollValue[types.VoteCounter](cdc)),
		RootTallies: collections.NewMap(sb, types.RootTalliesPrefix, "root_tallies",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.BytesKey), codec.CollValue[types.RootTally](cdc)),
		Tallies: collections.NewMap(sb, types.TalliesPrefix, "tallies",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key), codec.CollValue[types.Tally](cdc)),
		DistributionRounds: collections.NewMap(sb, types.DistributionRoundsPrefix, "distribution_rounds",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key), codec.CollValue[types.DistributionRound](cdc)),
		DistributionPruning: collections.NewMap(sb, types.DistributionPruningPrefix, "distribution_pruning",
			collections.PairKeyCodec(collections.StringKey, collections.Uint32Key), codec.CollValue[types.DistributionPruning](cdc)),

		VotingAgents: collections.NewMap(sb, types.VotingAgentsPrefix, "voting_agents", collections.StringKey, codec.CollValue[types.VotingAgent](cdc)),
		AgentsByOperator: collections.NewKeySet(sb, types.AgentsByOperatorPrefix, "agents_by_operator",
			collections.PairKeyCodec(collections.StringKey, collections.StringKey)),
		AgentChangeCounters: collections.NewMap(sb, types.AgentChangeCountersPrefix, "agent_change_counters", collections.StringKey,
			codec.CollValue[types.DailyCounter](cdc)),

		Challenges: collections.NewMap(sb, types.ChallengesPrefix, "challenges", collections.Uint64Key, codec.CollValue[types.Challenge](cdc)),
		ChallengesByDistribution: collections.NewKeySet(sb, types.ChallengesByDistributionPrefix, "challenges_by_distribution",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint64Key)),
		ChallengeSupporters: collections.NewMap(sb, types.ChallengeSupportersPrefix, "challenge_supporters",
			collections.PairKeyCodec(collections.Uint64Key, collections.StringKey), codec.CollValue[types.ChallengeSupporter](cdc)),

		ClaimChunks: collections.NewMap(sb, types.ClaimChunksPrefix, "claim_chunks",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint64Key), codec.CollValue[types.ClaimChunk](cdc)),
		DistributionClaims: collections.NewMap(sb, types.DistributionClaimsPrefix, "distribution_claims",
			collections.PairKeyCodec(collections.StringKey, collections.Uint32Key), codec.CollValue[types.DistributionClaims](cdc)),
		ClaimChunksToPrune: collections.NewKeySet(sb, types.ClaimChunksToPrunePrefix, "claim_chunks_to_prune",
			collections.PairKeyCodec(collections.StringKey, collections.Uint32Key)),

		storeService:   storeService,
		authority:      authority,
		config:         config,
		defs:           defs,
		startup:        &startupState{},
		wiring:         &wiring{queries: types.DefaultQueryOptions()},
		limitRules:     limitRules,
		treeFormats:    treeFormats.Clone(),
		summaryCheck:   summaryCheck,
		summaryReasons: summaryReasons,
		claimCheck:     claimCheck,
		networkReasons: networkReasons,
		skipReasons:    skipReasons,
		// Validate has checked that every group is defined.
		licenseWeights: types.NewLicenseWeights(*config.Voting.Groups.License),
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
	// The transient store has a schema of its own: it is a different store.
	tsb := collections.NewSchemaBuilderFromAccessor(transientStoreService.OpenTransientStore)
	k.freeClaimRewards = collections.NewKeySet(tsb, types.FreeClaimRewardsPrefix, "free_claim_rewards",
		collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint64Key))
	k.distributionsToClose = collections.NewKeySet(tsb, types.DistributionsToClosePrefix, "distributions_to_close",
		collections.PairKeyCodec(collections.StringKey, collections.Uint32Key))
	if k.transientSchema, err = tsb.Build(); err != nil {
		panic(err)
	}
	return k
}

// Logger returns the module logger.
func (k Keeper) Logger() log.Logger { return k.logger }

// GetAuthority returns the module authority.
func (k Keeper) GetAuthority() string { return k.authority }

// GetConfig returns the network's coded config.
func (k Keeper) GetConfig() types.Config { return k.config }

// TypeDefinitions returns the network's coded algorithms and the
// distribution types worked out from them.
func (k Keeper) TypeDefinitions() types.TypeDefinitions { return k.defs }

// GetParams returns the params, or the defaults when never set.
func (k Keeper) GetParams(ctx context.Context) (types.Params, error) {
	p, err := k.Params.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return types.DefaultParams(), nil
	}
	return p, err
}

// GetModuleTotals returns the module totals, zero when never set.
func (k Keeper) GetModuleTotals(ctx context.Context) (types.ModuleTotals, error) {
	t, err := k.ModuleTotals.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return types.DefaultModuleTotals(), nil
	}
	return t, err
}

// HasAction reports whether address holds action. An action covers every
// distribution type: it is checked with the empty scope. No account, the
// owner and governance included, holds an action by default (D-39).
func (k Keeper) HasAction(ctx context.Context, address, action string) (bool, error) {
	return k.Grants.HasGrant(ctx, address, action, "")
}

// RequireAction returns ErrUnauthorized unless address holds the action.
// Every permissioned handler calls it.
func (k Keeper) RequireAction(ctx context.Context, address, action string) error {
	ok, err := k.HasAction(ctx, address, action)
	if err != nil {
		return err
	}
	if !ok {
		return types.ErrUnauthorized.Wrapf("%s does not hold %q", address, action)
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
