package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// runStartupChecks checks the network's coded types against state and the
// limit rules. InitGenesis runs it, and BeginBlock runs it at the first
// block after each process start, so a node whose code breaks a rule stops
// there (Technical reference 12):
//
//   - the rules that need state (types.CheckTypesAgainstState): every type
//     with state is in code, and a type with distributions keeps its first
//     date and has no last date before its newest distribution;
//   - every reward type a stored summary names is usable on that summary's
//     date under the code's definitions (checkStoredRewardTypes,
//     types.CheckStoredRewardType). This is the predicate genesis validation
//     applies to the voted roots, so a state that passes these checks also
//     passes genesis validation as far as the code's types are concerned,
//     and a chain that starts can export and import;
//   - the limit rules cover each type (checkLimitCoverage);
//   - the fee-exemption checker the app gave the keeper lists every
//     required message, the vote, as fee-exempt (checkFeeExemptGate, D-19;
//     it does not prove the app's ante chain uses that gate);
//   - every algorithm version names a tree format this code supports
//     (checkFormatVersions, D-147).
//
// It only reads, and what it reads is the code and the state at the start
// of the block, never the block's header, so every execution of the same
// block gets the same answer from it. That is what lets BeginBlock run it
// once per process (startupState). Creating the state record of a type new
// in code, rewriting that of a type whose start day moved before it had a
// date, and the rule on their start days, are addTypeStates, which runs
// every block. The checks that need no state ran when the keeper was built.
func (k Keeper) runStartupChecks(ctx context.Context) error {
	if err := k.checkFeeExemptGate(); err != nil {
		return err
	}
	if err := k.checkFormatVersions(ctx); err != nil {
		return err
	}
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
	if err := k.checkStoredRewardTypes(ctx); err != nil {
		return err
	}
	for _, t := range k.defs.List() {
		if err := k.checkLimitCoverage(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

// checkStoredRewardTypes applies types.CheckStoredRewardType to every reward
// type a stored summary names. The stored summaries are the voted roots':
// every root voted for in every round, which are never pruned. A
// distribution's own summary is its approved root's, copied at approval
// (genesis validation and the invariants require the two to be equal), so
// the voted roots cover it. Nothing else stored names a reward type that
// genesis validation compares with the code: a distribution's reward-type
// limits are checked only for their form.
//
// It is one pass over the voted roots in key order, so an error names the
// earliest date that breaks the rule. Each record is decoded whole, as every
// other read of it is. The type and date come from the key, which is what
// the walk is ordered by; the invariants require a record's own fields to
// match it. It runs once per process start and at InitGenesis, with no gas
// limit, and only reads; its cost grows with the number of voted roots, a
// few per date and type (TestStartupRewardTypeWalkCost measures it).
func (k Keeper) checkStoredRewardTypes(ctx context.Context) error {
	return k.VotedRoots.Walk(ctx, nil, func(key collections.Quad[string, uint32, uint32, []byte], r types.VotedRoot) (bool, error) {
		for _, t := range r.Summary.RewardTypeTotals {
			if err := types.CheckStoredRewardType(k.defs, key.K1(), key.K2(), t.RewardType); err != nil {
				return true, err
			}
		}
		return false, nil
	})
}

// checkFeeExemptGate requires the object the app gave with
// SetFeeExemptChecker to list every message in
// types.RequiredFeeExemptMessages as fee-exempt (IsFeeExempt). The checker
// is code, so this reads no state.
//
// That is all it proves. It does not prove that the same gate is installed
// in the app's ante chain, that the listed messages are registered with
// this keeper's admission check (AdmitFeeExempt), or that no fee-exempt
// message type carries other messages. Those are the app's to get right;
// types.FeeExemptMessages says what an app must do. What it does catch is
// an app that builds its gate and leaves the vote out, which would make a
// vote need a fee.
func (k Keeper) checkFeeExemptGate() error {
	if k.wiring.feeExempt == nil {
		return types.ErrInvalidConfig.Wrap("the app has not given the distro keeper its fee-exemption gate (SetFeeExemptChecker)")
	}
	for _, m := range types.RequiredFeeExemptMessages() {
		if !k.wiring.feeExempt.IsFeeExempt(m.TypeURL) {
			return types.ErrInvalidConfig.Wrapf("the app's fee-exemption gate does not exempt %s, which must be fee-exempt", m.TypeURL)
		}
	}
	return nil
}

// checkFormatVersions requires every algorithm version to name a tree
// format version this code supports (ErrUnsupportedFormatVersion): a node
// that cannot build or check a version's trees must not run.
func (k Keeper) checkFormatVersions(ctx context.Context) error {
	return k.AlgorithmVersions.Walk(ctx, nil, func(_ uint32, v types.AlgorithmVersion) (bool, error) {
		if !merkle.IsSupportedFormat(v.FormatVersion) {
			return true, types.ErrUnsupportedFormatVersion.Wrapf("algorithm version %d names tree format version %d; this build supports %v",
				v.Version, v.FormatVersion, merkle.SupportedFormatVersions)
		}
		return false, nil
	})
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
// none, with start_day its coded start day and last_finalized_day the day
// before it (D-125), and emits EventDistributionTypeAdded for each. It also
// rewrites the record of a type that has one but no distributions when its
// start day in code is not the record's start_day: until a type has a
// date, a software upgrade may move its first date, and the record follows
// it, with EventDistributionTypeStartMoved. A type with distributions keeps
// its start day (CheckTypesAgainstState), and its record is left alone.
//
// A type new in code, or moved, whose first date has ended needs a snapshot
// for every date from it to yesterday (types.CheckStartDaysCovered), judged
// against the start days the stored records held before this block; or the
// node stops here and nothing is written. Its backlog is then created and
// opened in this block. InitGenesis runs it after the start-up checks, and
// BeginBlock in every block, not only the first after a start: an execution
// of a block can be discarded, and the record must be written by the one
// that is kept.
//
// It compares the record's start_day, not its last_finalized_day, with the
// code: the record repeats the start day it was written for, so a type
// whose dates have been finalized is told from a moved one without reading
// its distributions. With every type recorded at its coded start day it
// reads one key per type, however many dates are finalized, and writes
// nothing. A record whose start_day differs costs one more seek, for the
// type's first distribution: only a moved type, in the block that rewrites
// it.
func (k Keeper) addTypeStates(ctx context.Context) error {
	type change struct {
		def   types.DistributionType
		state *types.DistributionTypeState // nil for a type new in code
	}
	var changes []change
	// seen holds the start day each stored record gives, as the previous
	// block ran with it.
	seen := make([]uint32, 0, k.defs.Len())
	for _, t := range k.defs.List() {
		s, err := k.DistributionTypeStates.Get(ctx, t.Id)
		if errors.Is(err, collections.ErrNotFound) {
			changes = append(changes, change{def: t})
			continue
		}
		if err != nil {
			return err
		}
		if s.StartDay == t.StartDay {
			seen = append(seen, t.StartDay)
			continue
		}
		_, hasDistributions, err := k.edgeDistributionDay(ctx, t.Id, false)
		if err != nil {
			return err
		}
		if hasDistributions {
			// Its start day is pinned to its first distribution.
			seen = append(seen, t.StartDay)
			continue
		}
		seen = append(seen, s.StartDay)
		changes = append(changes, change{def: t, state: &s})
	}
	if len(changes) == 0 {
		return nil
	}
	check := make([]types.DistributionType, len(changes))
	for i, c := range changes {
		check[i] = c.def
	}
	snaps, err := k.snapshotRun(ctx)
	if err != nil {
		return err
	}
	if err := types.CheckStartDaysCovered(check, seen, snaps, lastEndedDay(ctx)); err != nil {
		return err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, c := range changes {
		t := c.def
		end := ""
		if t.EndDay != 0 {
			end = types.DateFromDay(t.EndDay)
		}
		if c.state != nil {
			previous := c.state.StartDay
			s := *c.state
			s.StartDay = t.StartDay
			s.LastFinalizedDay = t.StartDay - 1
			s.VotesPrunedDay = t.StartDay - 1
			if err := k.DistributionTypeStates.Set(ctx, t.Id, s); err != nil {
				return err
			}
			sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionTypeStartMoved,
				sdk.NewAttribute(types.AttributeKeyID, t.Id),
				sdk.NewAttribute(types.AttributeKeyPreviousStartDay, types.DateFromDay(previous)),
				sdk.NewAttribute(types.AttributeKeyStartDay, types.DateFromDay(t.StartDay)),
				sdk.NewAttribute(types.AttributeKeyEndDay, end)))
			continue
		}
		s := types.DistributionTypeState{
			DistributionType: t.Id, StartDay: t.StartDay, LastFinalizedDay: t.StartDay - 1, VotesPrunedDay: t.StartDay - 1,
		}
		if err := k.DistributionTypeStates.Set(ctx, t.Id, s); err != nil {
			return err
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionTypeAdded,
			sdk.NewAttribute(types.AttributeKeyID, t.Id),
			sdk.NewAttribute(types.AttributeKeyStartDay, types.DateFromDay(t.StartDay)),
			sdk.NewAttribute(types.AttributeKeyEndDay, end)))
	}
	return nil
}
