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

// Keeper is the distro keeper. It holds the settings, access, emission
// settings, module totals, the registries, the block-processing singletons,
// snapshots and distributions, and the network's limit rules. Later stages
// add the other lifecycle collections under the prefixes numbered in
// types/keys.go, and the other modules' keepers declared in
// types/expected_keepers.go.
type Keeper struct {
	cdc    codec.BinaryCodec
	logger log.Logger

	Schema collections.Schema

	Params           collections.Item[types.Params]
	EmissionSettings collections.Item[types.EmissionSettings]
	ModuleTotals     collections.Item[types.ModuleTotals]
	Grants           accesskeeper.Grants

	LastBlock       collections.Item[types.LastBlock]
	LastSnapshotDay collections.Item[types.LastSnapshotDay]
	GrantSeq        collections.Sequence
	ChallengeSeq    collections.Sequence

	DistributionTypes collections.Map[string, types.DistributionType]
	TypeStates        collections.Map[string, types.TypeState]
	RewardTypes       collections.Map[string, types.RewardType]
	AlgorithmVersions collections.Map[uint32, types.AlgorithmVersion]

	Snapshots collections.Map[uint32, types.Snapshot]
	// Distributions is keyed by (type, day). There is no secondary index:
	// block processing walks each type's dates from the day after its last
	// finalized date (D-125), and queries by status scan a type's dates.
	Distributions collections.Map[collections.Pair[string, uint32], types.Distribution]

	authority  string
	limitRules types.LimitRules
}

// NewKeeper builds the keeper. An empty authority defaults to the governance
// module account; depinject passes the configured one. limitRules is the
// network's emission limits (D-61, D-62). It may be nil only on a chain that
// never registers a distribution type: registration, genesis with a type and
// distribution creation all fail without it.
func NewKeeper(cdc codec.BinaryCodec, storeService storetypes.KVStoreService, logger log.Logger, authority string, limitRules types.LimitRules) Keeper {
	if authority == "" {
		authority = authtypes.NewModuleAddress(govtypes.ModuleName).String()
	}
	sb := collections.NewSchemaBuilder(storeService)

	distTypes := collections.NewMap(sb, types.DistributionTypesPrefix, "distribution_types", collections.StringKey, codec.CollValue[types.DistributionType](cdc))

	k := Keeper{
		cdc:    cdc,
		logger: logger.With(log.ModuleKey, "x/"+types.ModuleName),

		Params:           collections.NewItem(sb, types.ParamsPrefix, "params", codec.CollValue[types.Params](cdc)),
		EmissionSettings: collections.NewItem(sb, types.EmissionSettingsPrefix, "emission_settings", codec.CollValue[types.EmissionSettings](cdc)),
		ModuleTotals:     collections.NewItem(sb, types.ModuleTotalsPrefix, "module_totals", codec.CollValue[types.ModuleTotals](cdc)),
		// Scoped actions name a registered distribution type.
		Grants: accesskeeper.NewGrants(sb, types.GrantsPrefix, "grants", types.ModuleName,
			types.Spec(func(ctx context.Context, scope string) (bool, error) {
				return distTypes.Has(ctx, scope)
			})),

		LastBlock:       collections.NewItem(sb, types.LastBlockPrefix, "last_block", codec.CollValue[types.LastBlock](cdc)),
		LastSnapshotDay: collections.NewItem(sb, types.LastSnapshotDayPrefix, "last_snapshot_day", codec.CollValue[types.LastSnapshotDay](cdc)),
		GrantSeq:        collections.NewSequence(sb, types.GrantSeqPrefix, "grant_seq"),
		ChallengeSeq:    collections.NewSequence(sb, types.ChallengeSeqPrefix, "challenge_seq"),

		DistributionTypes: distTypes,
		TypeStates:        collections.NewMap(sb, types.TypeStatesPrefix, "type_states", collections.StringKey, codec.CollValue[types.TypeState](cdc)),
		RewardTypes:       collections.NewMap(sb, types.RewardTypesPrefix, "reward_types", collections.StringKey, codec.CollValue[types.RewardType](cdc)),
		AlgorithmVersions: collections.NewMap(sb, types.AlgorithmVersionsPrefix, "algorithm_versions", collections.Uint32Key, codec.CollValue[types.AlgorithmVersion](cdc)),

		Snapshots: collections.NewMap(sb, types.SnapshotsPrefix, "snapshots", collections.Uint32Key, codec.CollValue[types.Snapshot](cdc)),
		Distributions: collections.NewMap(sb, types.DistributionsPrefix, "distributions",
			collections.PairKeyCodec(collections.StringKey, collections.Uint32Key), codec.CollValue[types.Distribution](cdc)),

		authority:  authority,
		limitRules: limitRules,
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

// HasDistributionTypes reports whether any distribution type is registered.
func (k Keeper) HasDistributionTypes(ctx context.Context) (bool, error) {
	it, err := k.DistributionTypes.Iterate(ctx, nil)
	if err != nil {
		return false, err
	}
	defer it.Close()
	return it.Valid(), nil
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
// current block's day is returned then. Registrations compare against it,
// so nothing can be registered for a day the first block will treat as
// past.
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
