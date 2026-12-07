package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// InitGenesis imports the state after the full Validate. Distribution types
// are written before grants, because scoped grants name them.
//
// Three checks need more than Validate has. A genesis that has not run a
// block yet (no last_snapshot_day) is checked against the block time: the
// first block records nothing before the day it runs in, so a type starting
// earlier would never get its start-day distribution. This is the rule
// MsgRegisterDistributionType applies. When any distribution type exists,
// the network's limit rules must be written for the genesis base_decimals.
// And every enabled type must be covered by the rules on its start date, as
// registration requires. The last two need the rules, which the keeper
// holds.
//
// Registration also rejects a reward-type limit naming a reward type of
// another distribution type. Import does not: a reward type registered
// after its limit's type may belong to any type, so state the messages
// allow can hold such a limit, and its export must import. A limit naming
// another type's reward type never applies, since a distribution's summary
// only has its own type's reward types.
func (k Keeper) InitGenesis(ctx context.Context, gs *types.GenesisState) error {
	if err := gs.Validate(); err != nil {
		return err
	}
	if len(gs.DistributionTypes) > 0 {
		if err := k.checkRuleDecimals(gs.EmissionSettings.BaseDecimals); err != nil {
			return err
		}
	}
	if gs.LastSnapshotDay == nil {
		last, err := k.lastSnapshotDay(ctx)
		if err != nil {
			return err
		}
		for _, t := range gs.DistributionTypes {
			if int64(t.StartDay) <= last {
				return types.ErrInvalidDistributionType.Wrapf("distribution type %q start day %s is not after %s, the last day before the first block",
					t.Id, types.DateFromDay(t.StartDay), types.DateFromDay(uint32(max(last, 0))))
			}
		}
	}
	if err := k.Params.Set(ctx, gs.Params); err != nil {
		return err
	}
	if err := k.EmissionSettings.Set(ctx, gs.EmissionSettings); err != nil {
		return err
	}
	if err := k.ModuleTotals.Set(ctx, gs.ModuleTotals); err != nil {
		return err
	}
	for _, t := range gs.DistributionTypes {
		if err := k.DistributionTypes.Set(ctx, t.Id, t); err != nil {
			return err
		}
	}
	for _, s := range gs.TypeStates {
		if err := k.TypeStates.Set(ctx, s.DistributionType, s); err != nil {
			return err
		}
	}
	for _, rt := range gs.RewardTypes {
		if err := k.setRewardType(ctx, rt); err != nil {
			return err
		}
	}
	for _, v := range gs.AlgorithmVersions {
		if err := k.AlgorithmVersions.Set(ctx, v.Version, v); err != nil {
			return err
		}
	}
	for _, t := range gs.DistributionTypes {
		if !t.Enabled {
			continue
		}
		if _, _, err := k.allocationFor(ctx, t.Id, t.StartDay); err != nil {
			return err
		}
	}
	if err := k.Grants.Init(ctx, gs.Grants); err != nil {
		return err
	}
	if gs.LastBlock != nil {
		if err := k.LastBlock.Set(ctx, *gs.LastBlock); err != nil {
			return err
		}
	}
	if gs.LastSnapshotDay != nil {
		if err := k.LastSnapshotDay.Set(ctx, *gs.LastSnapshotDay); err != nil {
			return err
		}
	}
	for _, s := range gs.Snapshots {
		if err := k.Snapshots.Set(ctx, s.Day, s); err != nil {
			return err
		}
	}
	for _, d := range gs.Distributions {
		if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d); err != nil {
			return err
		}
	}
	// Voting agents, with their indexes, which are not exported.
	for _, g := range gs.VotingAgentGrants {
		if err := k.setGrant(ctx, g); err != nil {
			return err
		}
	}
	for _, v := range gs.Votes {
		if err := k.Votes.Set(ctx, collections.Join3(v.DistributionType, v.Day, v.Operator), v); err != nil {
			return err
		}
	}
	for _, r := range gs.RootSummaries {
		if err := k.RootSummaries.Set(ctx, collections.Join4(r.DistributionType, r.Day, r.Round, r.Root), r); err != nil {
			return err
		}
	}
	for _, c := range gs.VoteCounters {
		if err := k.VoteCounters.Set(ctx, collections.Join4(c.DistributionType, c.Day, c.Round, c.Agent), c); err != nil {
			return err
		}
	}
	for _, t := range gs.RootTallies {
		if err := k.RootTallies.Set(ctx, collections.Join4(t.DistributionType, t.Day, t.Round, t.Root), t); err != nil {
			return err
		}
	}
	for _, r := range gs.TallyRecords {
		if err := k.TallyRecords.Set(ctx, collections.Join3(r.DistributionType, r.Day, r.Round), r); err != nil {
			return err
		}
	}
	for _, r := range gs.DistributionRounds {
		if err := k.DistributionRounds.Set(ctx, collections.Join3(r.DistributionType, r.Day, r.Round), r); err != nil {
			return err
		}
	}
	if err := k.GrantSeq.Set(ctx, gs.GrantSeq); err != nil {
		return err
	}
	return k.ChallengeSeq.Set(ctx, gs.ChallengeSeq)
}

// ExportGenesis exports the state.
func (k Keeper) ExportGenesis(ctx context.Context) (*types.GenesisState, error) {
	gs := types.DefaultGenesis()
	var err error
	if gs.Params, err = k.GetParams(ctx); err != nil {
		return nil, err
	}
	if gs.EmissionSettings, err = k.GetEmissionSettings(ctx); err != nil {
		return nil, err
	}
	if gs.ModuleTotals, err = k.GetModuleTotals(ctx); err != nil {
		return nil, err
	}
	if gs.Grants, err = k.Grants.Export(ctx); err != nil {
		return nil, err
	}
	if gs.DistributionTypes, err = values(ctx, k.DistributionTypes); err != nil {
		return nil, err
	}
	if gs.TypeStates, err = values(ctx, k.TypeStates); err != nil {
		return nil, err
	}
	if gs.RewardTypes, err = values(ctx, k.RewardTypes); err != nil {
		return nil, err
	}
	if gs.AlgorithmVersions, err = values(ctx, k.AlgorithmVersions); err != nil {
		return nil, err
	}
	if lb, err := k.LastBlock.Get(ctx); err == nil {
		gs.LastBlock = &lb
	} else if !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	if d, err := k.LastSnapshotDay.Get(ctx); err == nil {
		gs.LastSnapshotDay = &d
	} else if !errors.Is(err, collections.ErrNotFound) {
		return nil, err
	}
	if gs.Snapshots, err = values(ctx, k.Snapshots); err != nil {
		return nil, err
	}
	if gs.Distributions, err = values(ctx, k.Distributions); err != nil {
		return nil, err
	}
	if gs.VotingAgentGrants, err = values(ctx, k.VotingAgentGrants); err != nil {
		return nil, err
	}
	if gs.Votes, err = values(ctx, k.Votes); err != nil {
		return nil, err
	}
	if gs.RootSummaries, err = values(ctx, k.RootSummaries); err != nil {
		return nil, err
	}
	if gs.VoteCounters, err = values(ctx, k.VoteCounters); err != nil {
		return nil, err
	}
	if gs.RootTallies, err = values(ctx, k.RootTallies); err != nil {
		return nil, err
	}
	if gs.TallyRecords, err = values(ctx, k.TallyRecords); err != nil {
		return nil, err
	}
	if gs.DistributionRounds, err = values(ctx, k.DistributionRounds); err != nil {
		return nil, err
	}
	if gs.GrantSeq, err = k.GrantSeq.Peek(ctx); err != nil {
		return nil, err
	}
	if gs.ChallengeSeq, err = k.ChallengeSeq.Peek(ctx); err != nil {
		return nil, err
	}
	return gs, nil
}

// values returns every value of a map in key order.
func values[K, V any](ctx context.Context, m interface {
	Walk(context.Context, collections.Ranger[K], func(K, V) (bool, error)) error
},
) ([]V, error) {
	out := []V{}
	err := m.Walk(ctx, nil, func(_ K, v V) (bool, error) {
		out = append(out, v)
		return false, nil
	})
	return out, err
}
