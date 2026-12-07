package keeper

import (
	"context"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// runStartupChecks checks the network's coded types against state and the
// limit rules. InitGenesis runs it, and BeginBlock runs it at the first
// block after each process start, so a node whose code breaks a rule stops
// there (Technical reference 12):
//
//   - the rules that need state (types.CheckTypesAgainstState): every type
//     with state is in code, and a type with distributions keeps its first
//     date and has no last date, of its own or of a reward type, before its
//     newest distribution;
//   - the limit rules cover each type (checkLimitCoverage).
//
// It only reads, and what it reads is the code and the state at the start
// of the block, never the block's header, so every execution of the same
// block gets the same answer from it. That is what lets BeginBlock run it
// once per process (startupState). Creating the state record of a type new
// in code, and the rule on its start day, are addTypeStates, which runs
// every block. The checks that need no state ran when the keeper was built.
func (k Keeper) runStartupChecks(ctx context.Context) error {
	states, err := values(ctx, k.DistributionTypeStates)
	if err != nil {
		return err
	}
	stateTypes := make([]string, 0, len(states))
	for _, s := range states {
		stateTypes = append(stateTypes, s.DistributionType)
	}
	withDistributions, err := k.typesWithDistributions(ctx)
	if err != nil {
		return err
	}
	ranges := make(map[string]types.DayRange, len(withDistributions))
	for _, id := range withDistributions {
		r, _, err := k.distributionRange(ctx, id)
		if err != nil {
			return err
		}
		ranges[id] = r
	}
	if err := types.CheckTypesAgainstState(k.defs, stateTypes, ranges); err != nil {
		return err
	}
	for _, t := range k.defs.List() {
		if err := k.checkLimitCoverage(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

// distributionRange returns a type's first and last date, and whether it
// has any. Distributions are keyed by (type, day), so it reads two keys.
func (k Keeper) distributionRange(ctx context.Context, typeID string) (types.DayRange, bool, error) {
	var r types.DayRange
	first, found, err := k.edgeDistributionDay(ctx, typeID, false)
	if err != nil || !found {
		return r, false, err
	}
	lastDay, _, err := k.edgeDistributionDay(ctx, typeID, true)
	if err != nil {
		return r, false, err
	}
	return types.DayRange{First: first, Last: lastDay}, true, nil
}

// typesWithDistributions returns every type that has a distribution, in ID
// order. Distributions are keyed by (type, day) with no index by type, so
// it reads one key per type: after each type's first key it skips past the
// type's last possible key.
func (k Keeper) typesWithDistributions(ctx context.Context) ([]string, error) {
	var out []string
	var rng collections.Ranger[collections.Pair[string, uint32]]
	for {
		it, err := k.Distributions.Iterate(ctx, rng)
		if err != nil {
			return nil, err
		}
		if !it.Valid() {
			it.Close()
			return out, nil
		}
		key, err := it.Key()
		it.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, key.K1())
		rng = new(collections.Range[collections.Pair[string, uint32]]).StartExclusive(collections.Join(key.K1(), ^uint32(0)))
	}
}

func (k Keeper) edgeDistributionDay(ctx context.Context, typeID string, descending bool) (uint32, bool, error) {
	rng := collections.NewPrefixedPairRange[string, uint32](typeID)
	if descending {
		rng = rng.Descending()
	}
	it, err := k.Distributions.Iterate(ctx, rng)
	if err != nil {
		return 0, false, err
	}
	defer it.Close()
	if !it.Valid() {
		return 0, false, nil
	}
	key, err := it.Key()
	if err != nil {
		return 0, false, err
	}
	return key.K2(), true, nil
}

// checkLimitCoverage requires the network's limit rules to cover a type on
// its start date: they are written for the stored base_decimals, an
// algorithm version covers the date, and they give a valid allocation and
// reward-type limits for it (allocationFor). Every reward type a limit
// names must be one of the type's own reward types in code: a limit naming
// any other would never apply.
func (k Keeper) checkLimitCoverage(ctx context.Context, t types.DistributionType) error {
	_, limitAmounts, err := k.allocationFor(ctx, t.Id, t.StartDay)
	if err != nil {
		return types.ErrInvalidTypeConfig.Wrapf("the limit rules do not cover distribution type %q on its start date %s: %v",
			t.Id, types.DateFromDay(t.StartDay), err)
	}
	for _, l := range limitAmounts {
		for _, id := range l.RewardTypes {
			if _, owner, ok := k.defs.RewardType(id); !ok || owner != t.Id {
				return types.ErrInvalidTypeConfig.Wrapf("reward-type limit %q of distribution type %q names %q, which is not one of its reward types",
					l.Id, t.Id, id)
			}
		}
	}
	return nil
}

// addTypeStates creates the state record of every defined type that has
// none, with last_finalized_day the day before its start day (D-125), and
// emits EventDistributionTypeAdded for each. A type new in code must start
// after the last day already recorded (types.CheckNewTypeStartDays), or the
// node stops here. InitGenesis runs it after the start-up checks, and
// BeginBlock in every block, not only the first after a start: an execution
// of a block can be discarded, and the record must be written by the one
// that is kept. With every type recorded it reads one key per type and
// writes nothing.
func (k Keeper) addTypeStates(ctx context.Context) error {
	var added []types.DistributionType
	stateTypes := make([]string, 0, k.defs.Len())
	for _, t := range k.defs.List() {
		has, err := k.DistributionTypeStates.Has(ctx, t.Id)
		if err != nil {
			return err
		}
		if has {
			stateTypes = append(stateTypes, t.Id)
		} else {
			added = append(added, t)
		}
	}
	if len(added) == 0 {
		return nil
	}
	last, err := k.lastSnapshotDay(ctx)
	if err != nil {
		return err
	}
	if err := types.CheckNewTypeStartDays(k.defs, stateTypes, last); err != nil {
		return err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, t := range added {
		s := types.DistributionTypeState{DistributionType: t.Id, LastFinalizedDay: t.StartDay - 1}
		if err := k.DistributionTypeStates.Set(ctx, t.Id, s); err != nil {
			return err
		}
		end := ""
		if t.EndDay != 0 {
			end = types.DateFromDay(t.EndDay)
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionTypeAdded,
			sdk.NewAttribute(types.AttributeKeyID, t.Id),
			sdk.NewAttribute(types.AttributeKeyStartDay, types.DateFromDay(t.StartDay)),
			sdk.NewAttribute(types.AttributeKeyEndDay, end)))
	}
	return nil
}
