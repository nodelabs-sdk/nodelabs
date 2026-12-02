package types

import (
	"fmt"
	"time"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// DefaultGenesis is the default genesis state. It is valid and inert: its
// params carry no challenge_bond or reward_denom and its emission settings no
// base_decimals, because the design gives none (Plan §7). No distribution
// type can exist until a network sets them, so nothing runs.
func DefaultGenesis() *GenesisState {
	return &GenesisState{
		Params:           DefaultParams(),
		Grants:           []accesstypes.Grant{},
		EmissionSettings: DefaultEmissionSettings(),
		ModuleTotals:     ModuleTotals{MintedTotal: math.ZeroInt(), EscrowedBonds: sdk.Coins{}},
	}
}

// Validate checks the genesis state: params, grants, emission settings,
// module totals, the registries, the block-processing singletons, snapshots
// and distributions. Distributions are imported only while VOTING, the one
// status this stage creates; the lifecycle collections are imported by the
// stage that owns them, and until then a non-empty list is rejected rather
// than silently dropped.
//
// Block processing reads all of this without a gas limit and cannot fail
// without stopping the chain, so anything that would make it fail is refused
// here.
func (gs GenesisState) Validate() error {
	if err := gs.Params.Validate(); err != nil {
		return err
	}
	if gs.ModuleTotals.MintedTotal.IsNil() || gs.ModuleTotals.MintedTotal.IsNegative() {
		return fmt.Errorf("module_totals.minted_total must be >= 0")
	}
	if err := gs.ModuleTotals.EscrowedBonds.Validate(); err != nil {
		return fmt.Errorf("module_totals.escrowed_bonds: %w", err)
	}
	if err := gs.EmissionSettings.ValidateAgainst(gs.ModuleTotals.MintedTotal); err != nil {
		return err
	}
	if err := ValidateAlgorithmVersions(gs.AlgorithmVersions); err != nil {
		return err
	}
	for _, v := range gs.AlgorithmVersions {
		if err := ValidatePrecisionFits(v, gs.EmissionSettings); err != nil {
			return err
		}
	}

	if len(gs.DistributionTypes) > 0 {
		if err := gs.Params.RequireConfigured(); err != nil {
			return err
		}
	}
	if len(gs.DistributionTypes) > MaxDistributionTypes {
		return ErrInvalidDistributionType.Wrapf("%d distribution types, more than %d", len(gs.DistributionTypes), MaxDistributionTypes)
	}
	typesByID := map[string]DistributionType{}
	for _, t := range gs.DistributionTypes {
		if err := ValidateDistributionType(t); err != nil {
			return err
		}
		if _, dup := typesByID[t.Id]; dup {
			return ErrDistributionTypeExists.Wrapf("distribution type %q listed twice", t.Id)
		}
		typesByID[t.Id] = t
		// Q-4: a type's start day must be covered by an algorithm version,
		// or its first distribution would have no precision. Versions are
		// in activation order and never removed, so the first covers every
		// later day too.
		if len(gs.AlgorithmVersions) == 0 || gs.AlgorithmVersions[0].ActivationDay > t.StartDay {
			return ErrAlgorithmVersionNotFound.Wrapf("no algorithm version covers distribution type %q start day %s", t.Id, DateFromDay(t.StartDay))
		}
	}
	if err := CheckCrossTypeLimits(gs.DistributionTypes); err != nil {
		return err
	}
	statesByID := map[string]TypeState{}
	for _, s := range gs.TypeStates {
		if _, ok := typesByID[s.DistributionType]; !ok {
			return ErrUnknownDistributionType.Wrapf("type state for %q", s.DistributionType)
		}
		if _, dup := statesByID[s.DistributionType]; dup {
			return fmt.Errorf("type state for %q listed twice", s.DistributionType)
		}
		statesByID[s.DistributionType] = s
	}
	// Every type has exactly one state record. Registering a type creates
	// it (DV2.R20), and block processing reads it for every type without
	// expecting it to be missing, so a type imported without one would stop
	// the chain at its first block.
	for _, t := range gs.DistributionTypes {
		if _, ok := statesByID[t.Id]; !ok {
			return ErrInvalidDistributionType.Wrapf("distribution type %q has no type state", t.Id)
		}
	}

	rewardOwner := map[string]string{}
	for _, rt := range gs.RewardTypes {
		if err := ValidateRewardType(rt); err != nil {
			return err
		}
		if _, ok := typesByID[rt.DistributionType]; !ok {
			return ErrUnknownDistributionType.Wrapf("reward type %q names %q", rt.Id, rt.DistributionType)
		}
		if _, dup := rewardOwner[rt.Id]; dup {
			return ErrRewardTypeExists.Wrapf("reward type %q listed twice", rt.Id)
		}
		rewardOwner[rt.Id] = rt.DistributionType
	}
	for _, t := range gs.DistributionTypes {
		// The same rule the messages apply, no stricter. A limit may name a
		// reward type that is not registered: reward types are registered
		// after their distribution type, so a running chain can be in that
		// state, and its export must pass this validation.
		err := ValidateRewardTypeOwnership(t.Id, t.LimitRules, func(id string) (string, bool) {
			dt, ok := rewardOwner[id]
			return dt, ok
		})
		if err != nil {
			return err
		}
	}

	if err := accesstypes.ValidateGrants(gs.Grants); err != nil {
		return err
	}
	spec := Spec(nil)
	for _, g := range gs.Grants {
		if !spec.HasAction(g.Action) {
			return fmt.Errorf("action %q is not part of this module's vocabulary", g.Action)
		}
		if spec.IsUnscoped(g.Action) {
			if g.Scope != "" {
				return fmt.Errorf("action %q is module-wide: scope must be empty, got %q", g.Action, g.Scope)
			}
			continue
		}
		if _, ok := typesByID[g.Scope]; !ok {
			return fmt.Errorf("action %q must name a distribution type in genesis, got %q", g.Action, g.Scope)
		}
	}

	if err := gs.validateBlockState(); err != nil {
		return err
	}
	snapshots, err := gs.validateSnapshots()
	if err != nil {
		return err
	}
	if err := gs.validateDistributions(typesByID, statesByID, snapshots); err != nil {
		return err
	}

	// A slice, not a map: when several lists are non-empty the error always
	// names the first in this order.
	for _, c := range []struct {
		name string
		n    int
	}{
		{"distribution_rounds", len(gs.DistributionRounds)}, {"votes", len(gs.Votes)},
		{"root_summaries", len(gs.RootSummaries)}, {"root_tallies", len(gs.RootTallies)},
		{"vote_counters", len(gs.VoteCounters)}, {"vote_limit_raises", len(gs.VoteLimitRaises)},
		{"voting_agent_grants", len(gs.VotingAgentGrants)}, {"challenges", len(gs.Challenges)},
		{"challenge_supports", len(gs.ChallengeSupports)}, {"power_caps", len(gs.PowerCaps)},
		{"cap_history", len(gs.CapHistory)}, {"wallet_holds", len(gs.WalletHolds)},
		{"wallet_hold_history", len(gs.WalletHoldHistory)}, {"claim_bitmaps", len(gs.ClaimBitmaps)},
	} {
		if c.n != 0 {
			return fmt.Errorf("genesis %s: importing this collection is not supported until the stage that owns it", c.name)
		}
	}
	return nil
}

// validateBlockState checks the block-processing singletons. After any block
// the module has run in, all three are set and LastSnapshotDay is the day
// before LastBlock's day; before the first, none is. Anything else would make
// the next block record a wrong snapshot or fail to record one.
func (gs GenesisState) validateBlockState() error {
	if gs.LastBlock == nil {
		if gs.LastSnapshotDay != nil || gs.NextDueTime != nil {
			return fmt.Errorf("last_snapshot_day and next_due_time need last_block")
		}
		return nil
	}
	if gs.LastBlock.Height < 1 {
		return fmt.Errorf("last_block height %d must be at least 1", gs.LastBlock.Height)
	}
	if gs.LastSnapshotDay == nil {
		return fmt.Errorf("last_block needs last_snapshot_day")
	}
	if want := DayOf(gs.LastBlock.Time) - 1; int64(gs.LastSnapshotDay.Day) != want {
		return fmt.Errorf("last_snapshot_day %d is not the day before last_block's day (%d)", gs.LastSnapshotDay.Day, want)
	}
	// I-12, for the one due time this stage has: never after the next
	// midnight.
	if gs.NextDueTime != nil && gs.NextDueTime.After(StartOfDay(gs.LastSnapshotDay.Day+2)) {
		return fmt.Errorf("next_due_time %s is after the next midnight", gs.NextDueTime.UTC().Format(time.RFC3339))
	}
	return nil
}

// validateSnapshots checks the snapshot records (DV2.R233 genesis rules):
// consecutive days ending at last_snapshot_day, each with its date, heights
// and times non-decreasing, each taken before the midnight that ends its day
// and no later than last_block. It returns the records by day.
func (gs GenesisState) validateSnapshots() (map[uint32]Snapshot, error) {
	byDay := make(map[uint32]Snapshot, len(gs.Snapshots))
	if len(gs.Snapshots) == 0 {
		return byDay, nil
	}
	if gs.LastSnapshotDay == nil {
		return nil, fmt.Errorf("snapshots need last_snapshot_day")
	}
	if last := gs.Snapshots[len(gs.Snapshots)-1].Day; last != gs.LastSnapshotDay.Day {
		return nil, fmt.Errorf("the last snapshot is for day %d, not last_snapshot_day %d", last, gs.LastSnapshotDay.Day)
	}
	for i, s := range gs.Snapshots {
		if i > 0 {
			prev := gs.Snapshots[i-1]
			if s.Day != prev.Day+1 {
				return nil, fmt.Errorf("snapshot days must be consecutive: %d follows %d", s.Day, prev.Day)
			}
			if s.SnapshotHeight < prev.SnapshotHeight || s.SnapshotTime.Before(prev.SnapshotTime) {
				return nil, fmt.Errorf("snapshot for day %d goes back in height or time", s.Day)
			}
		}
		if s.Date != DateFromDay(s.Day) {
			return nil, fmt.Errorf("snapshot for day %d has date %q, want %q", s.Day, s.Date, DateFromDay(s.Day))
		}
		if s.SnapshotHeight < 1 || s.SnapshotHeight > gs.LastBlock.Height {
			return nil, fmt.Errorf("snapshot for day %d has height %d, outside 1 to last_block %d", s.Day, s.SnapshotHeight, gs.LastBlock.Height)
		}
		if DayOf(s.SnapshotTime) > int64(s.Day) {
			return nil, fmt.Errorf("snapshot for day %d was taken after the day ended", s.Day)
		}
		byDay[s.Day] = s
	}
	return byDay, nil
}

// validateDistributions checks the distributions this stage imports: each of
// a registered type, unique, for a day from the type's start day to
// last_snapshot_day with a snapshot record, VOTING and not finalized, with
// valid copied thresholds and a non-negative allocation, and none of the
// fields that only a later stage sets. The stale distributions of a type
// match its stale_count, and every later distribution of a type with a stale
// one is stale (I-3).
func (gs GenesisState) validateDistributions(typesByID map[string]DistributionType, statesByID map[string]TypeState, snapshots map[uint32]Snapshot) error {
	type key struct {
		t string
		d uint32
	}
	seen := make(map[key]struct{}, len(gs.Distributions))
	staleCount := map[string]uint64{}
	firstStale := map[string]uint32{}
	for _, d := range gs.Distributions {
		t, ok := typesByID[d.DistributionType]
		if !ok {
			return ErrUnknownDistributionType.Wrapf("distribution for type %q", d.DistributionType)
		}
		k := key{d.DistributionType, d.Day}
		if _, dup := seen[k]; dup {
			return fmt.Errorf("distribution %s %s listed twice", d.DistributionType, DateFromDay(d.Day))
		}
		seen[k] = struct{}{}
		if err := validateDistribution(d, t, snapshots); err != nil {
			return fmt.Errorf("distribution %s %s: %w", d.DistributionType, DateFromDay(d.Day), err)
		}
		if d.Stale {
			staleCount[d.DistributionType]++
			if f, ok := firstStale[d.DistributionType]; !ok || d.Day < f {
				firstStale[d.DistributionType] = d.Day
			}
		}
	}
	// In the order of the input, so the error is the same every run.
	for _, t := range gs.DistributionTypes {
		if got, want := staleCount[t.Id], statesByID[t.Id].StaleCount; got != want {
			return fmt.Errorf("distribution type %q has stale_count %d but %d stale distributions", t.Id, want, got)
		}
	}
	for _, d := range gs.Distributions {
		if f, ok := firstStale[d.DistributionType]; ok && d.Day > f && !d.Stale {
			return fmt.Errorf("distribution %s %s is not stale, but an earlier one of its type is", d.DistributionType, DateFromDay(d.Day))
		}
	}
	return nil
}

func validateDistribution(d Distribution, t DistributionType, snapshots map[uint32]Snapshot) error {
	if d.Day < t.StartDay {
		return fmt.Errorf("day is before the type's start day %s", DateFromDay(t.StartDay))
	}
	if _, ok := snapshots[d.Day]; !ok {
		return fmt.Errorf("no snapshot record for its day")
	}
	if d.Status != StatusVoting {
		return fmt.Errorf("status %s: only VOTING distributions can be imported until the stage that owns the others", d.Status)
	}
	if IsFinalized(d) {
		return fmt.Errorf("finalized_height is set on a VOTING distribution")
	}
	if d.Round < 1 {
		return fmt.Errorf("round must be at least 1")
	}
	if err := validateThresholds(d.Thresholds); err != nil {
		return err
	}
	if d.Allocation.IsNil() || d.Allocation.IsNegative() {
		return fmt.Errorf("allocation must be >= 0")
	}
	if len(d.RewardTypeLimits) > MaxRewardTypeLimitsPerRule {
		return fmt.Errorf("%d reward-type limits, more than %d", len(d.RewardTypeLimits), MaxRewardTypeLimitsPerRule)
	}
	for _, l := range d.RewardTypeLimits {
		if l.Amount.IsNil() || l.Amount.IsNegative() || l.Amount.GT(d.Allocation) {
			return fmt.Errorf("reward-type limit %q must be from 0 to the allocation", l.Id)
		}
		if len(l.RewardTypes) > MaxRewardTypesPerLimit {
			return fmt.Errorf("reward-type limit %q names more than %d reward types", l.Id, MaxRewardTypesPerLimit)
		}
	}
	// Set by approval, challenges, finalization and claims, none of which
	// has happened to a VOTING distribution this stage can import.
	if len(d.Root) != 0 || len(d.SummaryRoot) != 0 || len(d.RewardsRoot) != 0 || d.ApprovedHeight != 0 ||
		d.ClosedHeight != 0 || d.ClaimsPaid != 0 || !(d.AmountPaid.IsNil() || d.AmountPaid.IsZero()) ||
		d.OpenChallengeCount != 0 || d.StaleCauseChallengeId != 0 {
		return fmt.Errorf("carries approval, challenge or claim fields")
	}
	return nil
}

// validateThresholds checks a distribution's copied thresholds as params
// validation checks the settings they were copied from: each enabled group
// with a threshold in (0.5, 1], at least one of the license, validator and
// trusted groups enabled, and the stakeholder group disabled.
func validateThresholds(th Thresholds) error {
	for _, g := range []struct {
		name string
		g    GroupThreshold
	}{{"license", th.License}, {"validator", th.Validator}, {"trusted", th.Trusted}, {"stakeholder", th.Stakeholder}} {
		if err := validateGroup(g.name, g.g.Enabled, g.g.Threshold); err != nil {
			return err
		}
	}
	if th.Stakeholder.Enabled {
		return ErrInvalidParams.Wrap("stakeholder threshold cannot be enabled before F-25 ships")
	}
	if !th.License.Enabled && !th.Validator.Enabled && !th.Trusted.Enabled {
		return ErrInvalidParams.Wrap("no voter group is enabled")
	}
	return nil
}
