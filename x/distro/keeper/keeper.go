package keeper

import (
	"context"
	"errors"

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
// module totals, the type states and algorithm versions, the
// block-processing singletons,
// snapshots and distributions, voting-agent grants and votes, root tallies,
// tally records and round records, the network's limit rules and the
// x/network, x/license and x/staking keepers. Later stages add the other
// lifecycle collections under the prefixes numbered in types/keys.go, and
// the other modules' keepers declared in types/expected_keepers.go.
type Keeper struct {
	cdc    codec.BinaryCodec
	logger log.Logger

	Schema collections.Schema

	Params           collections.Item[types.Params]
	EmissionSettings collections.Item[types.EmissionSettings]
	ModuleTotals     collections.Item[types.ModuleTotals]
	Grants           accesskeeper.Grants
	// TrustedMembers is the trusted voter group's members (D-25), with no
	// upper limit.
	TrustedMembers collections.KeySet[string]

	LastBlock       collections.Item[types.LastBlock]
	LastSnapshotDay collections.Item[types.LastSnapshotDay]
	GrantSeq        collections.Sequence
	ChallengeSeq    collections.Sequence

	// DistributionTypeStates holds each defined type's state record, created
	// when the type is first seen: at genesis or at the first block after
	// the start that added it to code.
	DistributionTypeStates collections.Map[string, types.DistributionTypeState]
	AlgorithmVersions      collections.Map[uint32, types.AlgorithmVersion]

	Snapshots collections.Map[uint32, types.Snapshot]
	// Distributions is keyed by (type, day). There is no secondary index:
	// block processing walks each type's dates from the day after its last
	// finalized date (D-125), and queries by status scan a type's dates.
	Distributions collections.Map[collections.Pair[string, uint32], types.Distribution]

	// Votes is keyed by (type, day, operator): one vote per operator per
	// distribution, replaced by its next (D-14, D-15).
	Votes collections.Map[collections.Triple[string, uint32, string], types.Vote]
	// RootSummaries is keyed by (type, day, round, root).
	RootSummaries collections.Map[collections.Quad[string, uint32, uint32, []byte], types.RootSummary]
	// VoteCounters is keyed by (type, day, round, agent) (D-20).
	VoteCounters collections.Map[collections.Quad[string, uint32, uint32, string], types.VoteCounter]
	// RootTallies is keyed by (type, day, round, root): the latest tally's
	// totals for each root with a counted vote (D-81).
	RootTallies collections.Map[collections.Quad[string, uint32, uint32, []byte], types.RootTally]
	// TallyRecords is keyed by (type, day, round): the round's latest tally
	// (Q-12, Q-20).
	TallyRecords collections.Map[collections.Triple[string, uint32, uint32], types.TallyRecord]
	// DistributionRounds is keyed by (type, day, round): written at approval
	// (and, from stage 5, at reset), never pruned (D-80).
	DistributionRounds collections.Map[collections.Triple[string, uint32, uint32], types.DistributionRound]

	// VotingAgentGrants is keyed by grant id. Grants are never removed: a
	// revoked one is kept as DISABLED (D-16).
	VotingAgentGrants collections.Map[uint64, types.VotingAgentGrant]
	// ActiveGrantByNode maps a node to its one ACTIVE grant.
	ActiveGrantByNode collections.Map[string, uint64]
	// GrantsByOperator indexes (operator, grant id) for every grant.
	GrantsByOperator collections.KeySet[collections.Pair[string, uint64]]
	// ActiveGrantsByOperator indexes (operator, grant id) for ACTIVE grants:
	// at most voting.agents.max_per_operator per operator.
	ActiveGrantsByOperator collections.KeySet[collections.Pair[string, uint64]]
	// NodesGrantedByOperator indexes (operator, node) for every grant.
	NodesGrantedByOperator collections.KeySet[collections.Pair[string, string]]

	authority     string
	config        types.Config
	defs          types.TypeDefinitions
	startup       *startupState
	limitRules    types.LimitRules
	networkKeeper types.NetworkKeeper
	licenseKeeper types.LicenseKeeper
	stakingKeeper types.StakingKeeper
}

// startupState is shared by every copy of the keeper: whether the start-up
// checks have run since this process started. It is memory, not state, and
// it guards only checks that read and can refuse (runStartupChecks): a
// discarded execution that set it leaves the kept execution of the same
// block nothing to do that it would have done differently. Nothing that
// writes state depends on it.
type startupState struct{ checked bool }

// NewKeeper builds the keeper. An empty authority defaults to the governance
// module account; depinject passes the configured one. config is the
// network's coded config and distTypes its distribution types (D-136,
// D-137); NewKeeper panics if either is invalid, so an app with a bad
// definition is never built. limitRules is the network's emission limits
// (D-61, D-62). It may be nil only on a network that defines no type:
// NewKeeper panics otherwise. networkKeeper is x/network's
// keeper. It may be nil only on a chain with no voting: authorising a voting
// agent and voting fail without it, and a tally counts no vote.
// licenseKeeper and stakingKeeper are what the tally reads weights from
// (D-6). Either may be nil only on a chain that never tallies: without the
// license keeper every license weight and the license group's eligible total
// read zero, and without the staking keeper every validator and stake weight
// and those groups' eligible totals read zero, so an enabled group that
// depends on it is never met (D-7).
func NewKeeper(cdc codec.BinaryCodec, storeService storetypes.KVStoreService, logger log.Logger, authority string,
	config types.Config, distTypes []types.DistributionType,
	limitRules types.LimitRules, networkKeeper types.NetworkKeeper, licenseKeeper types.LicenseKeeper, stakingKeeper types.StakingKeeper,
) Keeper {
	if authority == "" {
		authority = authtypes.NewModuleAddress(govtypes.ModuleName).String()
	}
	if err := config.Validate(); err != nil {
		panic(err)
	}
	defs, err := types.NewTypeDefinitions(distTypes)
	if err != nil {
		panic(err)
	}
	if defs.Len() > 0 && limitRules == nil {
		panic(types.ErrInvalidTypeConfig.Wrap("distribution types are defined but no limit rules are given"))
	}
	sb := collections.NewSchemaBuilder(storeService)

	k := Keeper{
		cdc:    cdc,
		logger: logger.With(log.ModuleKey, "x/"+types.ModuleName),

		Params:           collections.NewItem(sb, types.ParamsPrefix, "params", codec.CollValue[types.Params](cdc)),
		EmissionSettings: collections.NewItem(sb, types.EmissionSettingsPrefix, "emission_settings", codec.CollValue[types.EmissionSettings](cdc)),
		ModuleTotals:     collections.NewItem(sb, types.ModuleTotalsPrefix, "module_totals", codec.CollValue[types.ModuleTotals](cdc)),
		// Scoped actions name a distribution type defined in code.
		Grants: accesskeeper.NewGrants(sb, types.GrantsPrefix, "grants", types.ModuleName,
			types.Spec(func(_ context.Context, scope string) (bool, error) {
				return defs.Has(scope), nil
			})),
		TrustedMembers: collections.NewKeySet(sb, types.TrustedMembersPrefix, "trusted_members", collections.StringKey),

		LastBlock:       collections.NewItem(sb, types.LastBlockPrefix, "last_block", codec.CollValue[types.LastBlock](cdc)),
		LastSnapshotDay: collections.NewItem(sb, types.LastSnapshotDayPrefix, "last_snapshot_day", codec.CollValue[types.LastSnapshotDay](cdc)),
		GrantSeq:        collections.NewSequence(sb, types.GrantSeqPrefix, "grant_seq"),
		ChallengeSeq:    collections.NewSequence(sb, types.ChallengeSeqPrefix, "challenge_seq"),

		DistributionTypeStates: collections.NewMap(sb, types.DistributionTypeStatesPrefix, "distribution_type_states", collections.StringKey,
			codec.CollValue[types.DistributionTypeState](cdc)),
		AlgorithmVersions: collections.NewMap(sb, types.AlgorithmVersionsPrefix, "algorithm_versions", collections.Uint32Key, codec.CollValue[types.AlgorithmVersion](cdc)),

		Snapshots: collections.NewMap(sb, types.SnapshotsPrefix, "snapshots", collections.Uint32Key, codec.CollValue[types.Snapshot](cdc)),
		Distributions: collections.NewMap(sb, types.DistributionsPrefix, "distributions",
			collections.PairKeyCodec(collections.StringKey, collections.Uint32Key), codec.CollValue[types.Distribution](cdc)),

		Votes: collections.NewMap(sb, types.VotesPrefix, "votes",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.StringKey), codec.CollValue[types.Vote](cdc)),
		RootSummaries: collections.NewMap(sb, types.RootSummariesPrefix, "root_summaries",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.BytesKey), codec.CollValue[types.RootSummary](cdc)),
		VoteCounters: collections.NewMap(sb, types.VoteCountersPrefix, "vote_counters",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.StringKey), codec.CollValue[types.VoteCounter](cdc)),
		RootTallies: collections.NewMap(sb, types.RootTalliesPrefix, "root_tallies",
			collections.QuadKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key, collections.BytesKey), codec.CollValue[types.RootTally](cdc)),
		TallyRecords: collections.NewMap(sb, types.TallyRecordsPrefix, "tally_records",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key), codec.CollValue[types.TallyRecord](cdc)),
		DistributionRounds: collections.NewMap(sb, types.DistributionRoundsPrefix, "distribution_rounds",
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key), codec.CollValue[types.DistributionRound](cdc)),

		VotingAgentGrants: collections.NewMap(sb, types.VotingAgentGrantsPrefix, "voting_agent_grants", collections.Uint64Key, codec.CollValue[types.VotingAgentGrant](cdc)),
		ActiveGrantByNode: collections.NewMap(sb, types.ActiveGrantByNodePrefix, "active_grant_by_node", collections.StringKey, collections.Uint64Value),
		GrantsByOperator: collections.NewKeySet(sb, types.GrantsByOperatorPrefix, "grants_by_operator",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key)),
		ActiveGrantsByOperator: collections.NewKeySet(sb, types.ActiveGrantsByOperatorPrefix, "active_grants_by_operator",
			collections.PairKeyCodec(collections.StringKey, collections.Uint64Key)),
		NodesGrantedByOperator: collections.NewKeySet(sb, types.NodesGrantedByOperatorPrefix, "nodes_granted_by_operator",
			collections.PairKeyCodec(collections.StringKey, collections.StringKey)),

		authority:     authority,
		config:        config,
		defs:          defs,
		startup:       &startupState{},
		limitRules:    limitRules,
		networkKeeper: networkKeeper,
		licenseKeeper: licenseKeeper,
		stakingKeeper: stakingKeeper,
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

// TypeDefinitions returns the network's coded distribution types.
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

// lastSnapshotDay returns LastSnapshotDay. Before the module's first block it
// is unset; the first block will set it to the day before its own day, and
// that block is no earlier than the current one, so the day before the
// current block's day is returned then. The start-up checks compare a new
// type's start day against it.
func (k Keeper) lastSnapshotDay(ctx context.Context) (int64, error) {
	d, err := k.LastSnapshotDay.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return types.DayOf(sdk.UnwrapSDKContext(ctx).BlockTime()) - 1, nil
	}
	if err != nil {
		return 0, err
	}
	return int64(d.Day), nil
}

// activeAlgorithmVersion returns the version active for day: the one with
// the latest activation_day at or before it (D-83). Versions and
// activation days increase together, so it is the first such version going
// down from the newest. found is false when no version covers the day.
func (k Keeper) activeAlgorithmVersion(ctx context.Context, day uint32) (v types.AlgorithmVersion, found bool, err error) {
	err = k.AlgorithmVersions.Walk(ctx, new(collections.Range[uint32]).Descending(), func(_ uint32, av types.AlgorithmVersion) (bool, error) {
		if av.ActivationDay <= day {
			v, found = av, true
			return true, nil
		}
		return false, nil
	})
	return v, found, err
}

// isActiveVersion reports whether version is the algorithm version active
// for day (D-83): it activates on or before day, and the next version, if
// any, activates after day. It reads at most two records, whatever the
// number of versions, so a vote's cost does not grow with them.
func (k Keeper) isActiveVersion(ctx context.Context, version, day uint32) (bool, error) {
	v, err := k.AlgorithmVersions.Get(ctx, version)
	if errors.Is(err, collections.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// A version not yet activated is refused without reading the next one.
	if !types.VersionActivated(v, day) {
		return false, nil
	}
	it, err := k.AlgorithmVersions.Iterate(ctx, new(collections.Range[uint32]).StartExclusive(version))
	if err != nil {
		return false, err
	}
	defer it.Close()
	if !it.Valid() {
		return types.VersionActiveFor(v, nil, day), nil
	}
	next, err := it.Value()
	if err != nil {
		return false, err
	}
	return types.VersionActiveFor(v, &next, day), nil
}
