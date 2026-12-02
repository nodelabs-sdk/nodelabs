package types

import (
	"fmt"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// MaxPrecision is the largest algorithm-version precision (DV2.R31 AC3).
const MaxPrecision = 18

// ValidateRewardType checks a reward type on its own (DV2.R26, DV2.R28).
func ValidateRewardType(rt RewardType) error {
	if err := ValidateRewardTypeID(rt.Id); err != nil {
		return err
	}
	if err := ValidateDistributionTypeID(rt.DistributionType); err != nil {
		return ErrInvalidRewardType.Wrapf("reward type %q: %v", rt.Id, err)
	}
	kinds := map[string]MetadataFieldKind{}
	for _, f := range rt.MetadataFields {
		if f.Name == "" {
			return ErrInvalidRewardType.Wrapf("reward type %q has a metadata field with no name", rt.Id)
		}
		if _, dup := kinds[f.Name]; dup {
			return ErrInvalidRewardType.Wrapf("reward type %q lists metadata field %q twice", rt.Id, f.Name)
		}
		switch f.Kind {
		case MetadataFieldKind_METADATA_FIELD_KIND_DATE, MetadataFieldKind_METADATA_FIELD_KIND_UINT,
			MetadataFieldKind_METADATA_FIELD_KIND_ADDRESS, MetadataFieldKind_METADATA_FIELD_KIND_BYTES32:
		default:
			return ErrInvalidRewardType.Wrapf("reward type %q field %q has kind %s", rt.Id, f.Name, f.Kind)
		}
		kinds[f.Name] = f.Kind
	}
	switch rt.ClaimRule.Kind {
	case ClaimRuleKind_CLAIM_RULE_KIND_NONE:
	case ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD:
		if rt.ClaimRule.LicenseType == "" {
			return ErrInvalidRewardType.Wrapf("reward type %q: LICENSE_HOLD needs a license_type", rt.Id)
		}
		if kinds[rt.ClaimRule.DateField] != MetadataFieldKind_METADATA_FIELD_KIND_DATE {
			return ErrInvalidRewardType.Wrapf("reward type %q: date_field %q is not a date field", rt.Id, rt.ClaimRule.DateField)
		}
	default:
		return ErrUnknownClaimRule.Wrapf("reward type %q: claim rule %s", rt.Id, rt.ClaimRule.Kind)
	}
	return nil
}

// ValidateAlgorithmVersions checks precision (0-18) and strictly increasing
// versions and activation days (DV2.R31).
func ValidateAlgorithmVersions(vs []AlgorithmVersion) error {
	for i, v := range vs {
		if v.Precision > MaxPrecision {
			return ErrInvalidPrecision.Wrapf("version %d precision %d outside 0-%d", v.Version, v.Precision, MaxPrecision)
		}
		if i > 0 {
			if v.Version <= vs[i-1].Version {
				return ErrAlgorithmVersionExists.Wrapf("version %d is not greater than %d", v.Version, vs[i-1].Version)
			}
			if v.ActivationDay <= vs[i-1].ActivationDay {
				return ErrInvalidActivationDay.Wrapf("version %d activation day %d is not after %d", v.Version, v.ActivationDay, vs[i-1].ActivationDay)
			}
		}
	}
	return nil
}

// ValidatePrecisionFits rejects an algorithm version whose precision exceeds
// base_decimals: every allocation for a day it covers would fail. No message
// can change base_decimals, so this is checked wherever a version enters
// state: genesis here, and registration by message.
func ValidatePrecisionFits(v AlgorithmVersion, es EmissionSettings) error {
	if v.Precision > es.BaseDecimals {
		return ErrInvalidPrecision.Wrapf("version %d precision %d exceeds base_decimals %d", v.Version, v.Precision, es.BaseDecimals)
	}
	return nil
}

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

// Validate checks the genesis state. Stage 1 imports params, grants,
// emission settings, module totals, the registries, the block-processing
// singletons and the sequences. The lifecycle collections are imported by the
// stage that owns them; until then a non-empty list is rejected rather than
// silently dropped.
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

	if len(gs.DistributionTypes) > 0 {
		if err := gs.Params.RequireConfigured(); err != nil {
			return err
		}
	}

	typeIDs := map[string]struct{}{}
	for _, t := range gs.DistributionTypes {
		if err := ValidateDistributionTypeID(t.Id); err != nil {
			return err
		}
		if _, dup := typeIDs[t.Id]; dup {
			return ErrDistributionTypeExists.Wrapf("distribution type %q listed twice", t.Id)
		}
		typeIDs[t.Id] = struct{}{}
		if err := ValidateLimitRules(t.StartDay, t.LimitRules); err != nil {
			return fmt.Errorf("distribution type %q: %w", t.Id, err)
		}
	}
	if err := CheckCrossTypeLimits(gs.DistributionTypes); err != nil {
		return err
	}
	stateIDs := map[string]struct{}{}
	for _, s := range gs.TypeStates {
		if _, ok := typeIDs[s.DistributionType]; !ok {
			return ErrUnknownDistributionType.Wrapf("type state for %q", s.DistributionType)
		}
		if _, dup := stateIDs[s.DistributionType]; dup {
			return fmt.Errorf("type state for %q listed twice", s.DistributionType)
		}
		stateIDs[s.DistributionType] = struct{}{}
	}
	// Every type has exactly one state record. Registering a type creates
	// it (DV2.R20), and block processing reads it for every type without
	// expecting it to be missing, so a type imported without one would stop
	// the chain at its first block.
	for _, t := range gs.DistributionTypes {
		if _, ok := stateIDs[t.Id]; !ok {
			return ErrInvalidDistributionType.Wrapf("distribution type %q has no type state", t.Id)
		}
	}

	rewardOwner := map[string]string{}
	for _, rt := range gs.RewardTypes {
		if err := ValidateRewardType(rt); err != nil {
			return err
		}
		if _, ok := typeIDs[rt.DistributionType]; !ok {
			return ErrUnknownDistributionType.Wrapf("reward type %q names %q", rt.Id, rt.DistributionType)
		}
		if _, dup := rewardOwner[rt.Id]; dup {
			return ErrRewardTypeExists.Wrapf("reward type %q listed twice", rt.Id)
		}
		rewardOwner[rt.Id] = rt.DistributionType
	}
	for _, t := range gs.DistributionTypes {
		// Strict: the whole reward-type registry is here, so a limit naming
		// an unregistered reward type is an error.
		err := ValidateRewardTypeOwnershipStrict(t.Id, t.LimitRules, func(id string) (string, bool) {
			dt, ok := rewardOwner[id]
			return dt, ok
		})
		if err != nil {
			return err
		}
	}
	if err := ValidateAlgorithmVersions(gs.AlgorithmVersions); err != nil {
		return err
	}
	for _, v := range gs.AlgorithmVersions {
		if err := ValidatePrecisionFits(v, gs.EmissionSettings); err != nil {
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
		if _, ok := typeIDs[g.Scope]; !ok {
			return fmt.Errorf("action %q must name a distribution type in genesis, got %q", g.Action, g.Scope)
		}
	}

	// A slice, not a map: when several lists are non-empty the error always
	// names the first in this order.
	for _, c := range []struct {
		name string
		n    int
	}{
		{"snapshots", len(gs.Snapshots)}, {"distributions", len(gs.Distributions)},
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
