package types

import (
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// SettingRange is one uint32 setting's inclusive range, from the Technical
// reference's settings table.
type SettingRange struct {
	Name     string
	Min, Max uint32
	Get      func(p Params) uint32
}

// UintSettings lists every uint32 setting with a fixed range.
// min_resume_window_hours, whose range depends on
// max_challenge_extend_hours, is checked separately.
var UintSettings = []SettingRange{
	{"voting_period_hours", 1, 720, func(p Params) uint32 { return p.VotingPeriodHours }},
	{"min_voting_margin_minutes", 0, 60, func(p Params) uint32 { return p.MinVotingMarginMinutes }},
	{"catchup_interval_hours", 0, 168, func(p Params) uint32 { return p.CatchupIntervalHours }},
	{"finalization_catchup_hours", 0, 168, func(p Params) uint32 { return p.FinalizationCatchupHours }},
	{"tally_interval_minutes", 1, 1440, func(p Params) uint32 { return p.TallyIntervalMinutes }},
	{"challenge_period_hours", 0, 720, func(p Params) uint32 { return p.ChallengePeriodHours }},
	{"max_challenge_extend_hours", 0, 720, func(p Params) uint32 { return p.MaxChallengeExtendHours }},
	{"max_resume_delay_hours", 0, 720, func(p Params) uint32 { return p.MaxResumeDelayHours }},
	{"max_voting_agents", 1, 50, func(p Params) uint32 { return p.MaxVotingAgents }},
	{"vote_limit_per_round", 1, 1000, func(p Params) uint32 { return p.VoteLimitPerRound }},
	{"max_open_challenges", 1, 100, func(p Params) uint32 { return p.MaxOpenChallenges }},
	{"max_challenges_per_challenger", 1, 10, func(p Params) uint32 { return p.MaxChallengesPerChallenger }},
	{"max_evidence_summary_bytes", 64, 4096, func(p Params) uint32 { return p.MaxEvidenceSummaryBytes }},
	{"max_evidence_additions", 0, 10, func(p Params) uint32 { return p.MaxEvidenceAdditions }},
	{"max_reason_bytes", 32, MaxReasonBytesCeiling, func(p Params) uint32 { return p.MaxReasonBytes }},
	{"max_claims_per_msg", 1, 500, func(p Params) uint32 { return p.MaxClaimsPerMsg }},
	{"max_accounts_per_admin_msg", 1, 1000, func(p Params) uint32 { return p.MaxAccountsPerAdminMsg }},
	{"max_finalizations_per_block", 1, 1000, func(p Params) uint32 { return p.MaxFinalizationsPerBlock }},
	{"max_prune_per_block", 0, 10000, func(p Params) uint32 { return p.MaxPrunePerBlock }},
}

// MaxReasonBytesCeiling is the largest max_reason_bytes. A stored reason is
// bounded by it, not by the current setting, which may have been lowered
// since the reason was written.
const MaxReasonBytesCeiling = 4096

// Default thresholds. Each network sets its own.
var (
	// DefaultLicenseThreshold is 0.667.
	DefaultLicenseThreshold = math.LegacyMustNewDecFromStr("0.667")
	// DefaultValidatorThreshold is the design's "2/3". A decimal cannot hold
	// 2/3; this is 2/3 truncated to 18 places, so a share of exactly 2/3
	// meets it.
	DefaultValidatorThreshold = math.LegacyMustNewDecFromStr("0.666666666666666666")
	// DefaultTrustedThreshold is 1.0.
	DefaultTrustedThreshold = math.LegacyOneDec()
	thresholdFloor          = math.LegacyMustNewDecFromStr("0.5")
)

// MaxBaseDecimals is the largest base_decimals. The design gives no range;
// 36 is twice the 18 decimals of an EVM-style denom and keeps every power of
// ten the arithmetic builds small.
const MaxBaseDecimals = 36

// DefaultParams returns the design's neutral defaults. challenge_bond and
// reward_denom have no default, so they are left unset. Params in that state
// are valid but the module is not Configured: no distribution type can be
// registered, so nothing can run, until a network sets both.
func DefaultParams() Params {
	return Params{
		Owner:                      "",
		VotingPeriodHours:          72,
		MinVotingMarginMinutes:     10,
		CatchupIntervalHours:       12,
		FinalizationCatchupHours:   12,
		TallyIntervalMinutes:       60,
		ChallengePeriodHours:       72,
		MaxChallengeExtendHours:    168,
		MaxResumeDelayHours:        168,
		MinResumeWindowHours:       6,
		LicenseGroup:               VoterGroup{Enabled: true, Threshold: DefaultLicenseThreshold},
		ValidatorGroup:             VoterGroup{Enabled: true, Threshold: DefaultValidatorThreshold},
		TrustedGroup:               TrustedGroup{Enabled: false, Threshold: DefaultTrustedThreshold},
		StakeholderGroup:           VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
		Lockstep:                   false,
		MaxVotingAgents:            3,
		VoteLimitPerRound:          5,
		ChallengeBond:              sdk.Coin{},
		MaxOpenChallenges:          10,
		MaxChallengesPerChallenger: 1,
		SlashedBondDestination:     SlashedBondDestination_SLASHED_BOND_DESTINATION_COMMUNITY_POOL,
		MaxEvidenceSummaryBytes:    1024,
		MaxEvidenceAdditions:       3,
		MaxReasonBytes:             512,
		RewardDenom:                "",
		MaxClaimsPerMsg:            50,
		MaxAccountsPerAdminMsg:     100,
		MaxFinalizationsPerBlock:   100,
		MaxPrunePerBlock:           500,
	}
}

// Validate checks every setting against its range and the voter-group rule.
// The voter-group rule fails with ErrInvalidVoterGroups; every other error
// wraps ErrInvalidParams.
func (p Params) Validate() error {
	if p.Owner != "" {
		if err := accesstypes.ValidateCanonicalAddress("owner", p.Owner); err != nil {
			return ErrInvalidParams.Wrap(err.Error())
		}
	}
	for _, r := range UintSettings {
		if v := r.Get(p); v < r.Min || v > r.Max {
			return ErrInvalidParams.Wrapf("%s %d outside %d-%d", r.Name, v, r.Min, r.Max)
		}
	}
	if p.MinResumeWindowHours > p.MaxChallengeExtendHours {
		return ErrInvalidParams.Wrapf("min_resume_window_hours %d exceeds max_challenge_extend_hours %d",
			p.MinResumeWindowHours, p.MaxChallengeExtendHours)
	}
	if err := ValidateVoterGroupSettings(p); err != nil {
		return err
	}
	if p.Lockstep {
		return ErrInvalidParams.Wrap("lockstep is deferred and must be false")
	}
	if !p.challengeBondUnset() {
		if err := p.ChallengeBond.Validate(); err != nil || !p.ChallengeBond.IsPositive() {
			return ErrInvalidParams.Wrapf("challenge_bond %q must be a positive coin, or unset", p.ChallengeBond.String())
		}
	}
	switch p.SlashedBondDestination {
	case SlashedBondDestination_SLASHED_BOND_DESTINATION_BURN, SlashedBondDestination_SLASHED_BOND_DESTINATION_COMMUNITY_POOL:
	default:
		return ErrInvalidParams.Wrapf("slashed_bond_destination %s is not BURN or COMMUNITY_POOL", p.SlashedBondDestination)
	}
	if p.RewardDenom != "" {
		if err := sdk.ValidateDenom(p.RewardDenom); err != nil {
			return ErrInvalidParams.Wrapf("reward_denom: %v", err)
		}
	}
	return nil
}

// ValidateVoterGroups is the voter-group rule (D-121): at least one of the
// four groups is enabled, and at least one enabled group's threshold is above
// 50%. Then at most one root can meet every enabled threshold. It is checked
// before the per-group ranges, so it holds on its own.
func ValidateVoterGroups(p Params) error {
	groups := []struct {
		enabled   bool
		threshold math.LegacyDec
	}{
		{p.LicenseGroup.Enabled, p.LicenseGroup.Threshold},
		{p.ValidatorGroup.Enabled, p.ValidatorGroup.Threshold},
		{p.TrustedGroup.Enabled, p.TrustedGroup.Threshold},
		{p.StakeholderGroup.Enabled, p.StakeholderGroup.Threshold},
	}
	anyEnabled, anyAboveHalf := false, false
	for _, g := range groups {
		if !g.enabled {
			continue
		}
		anyEnabled = true
		if !g.threshold.IsNil() && g.threshold.GT(thresholdFloor) {
			anyAboveHalf = true
		}
	}
	if !anyEnabled {
		return ErrInvalidVoterGroups.Wrap("no voter group is enabled")
	}
	if !anyAboveHalf {
		return ErrInvalidVoterGroups.Wrap("no enabled voter group has a threshold above 0.5")
	}
	return nil
}

// ValidateVoterGroupSettings checks the four voter groups: the voter-group
// rule first (ErrInvalidVoterGroups), then each group's threshold and the
// trusted members (ErrInvalidParams). It is the one check for settings
// validation and for the tally, which approves nothing while it fails
// (D-121).
func ValidateVoterGroupSettings(p Params) error {
	if err := ValidateVoterGroups(p); err != nil {
		return err
	}
	if err := validateGroup("license_group", p.LicenseGroup.Enabled, p.LicenseGroup.Threshold); err != nil {
		return err
	}
	if err := validateGroup("validator_group", p.ValidatorGroup.Enabled, p.ValidatorGroup.Threshold); err != nil {
		return err
	}
	if err := validateGroup("stakeholder_group", p.StakeholderGroup.Enabled, p.StakeholderGroup.Threshold); err != nil {
		return err
	}
	return validateTrusted(p.TrustedGroup)
}

// challengeBondUnset reports whether challenge_bond is the empty coin: no
// denom and a nil or zero amount.
func (p Params) challengeBondUnset() bool {
	return p.ChallengeBond.Denom == "" && (p.ChallengeBond.Amount.IsNil() || p.ChallengeBond.Amount.IsZero())
}

// Configured reports whether the two settings with no default,
// challenge_bond and reward_denom, are both set.
func (p Params) Configured() bool {
	return !p.challengeBondUnset() && p.RewardDenom != ""
}

// RequireConfigured returns ErrInvalidParams naming what is missing unless
// the params are Configured. A distribution type can only exist while they
// are: registering one calls this, genesis checks it when it carries any
// type, and MsgUpdateParams cannot unset either setting once a type exists.
func (p Params) RequireConfigured() error {
	switch {
	case p.challengeBondUnset() && p.RewardDenom == "":
		return ErrInvalidParams.Wrap("challenge_bond and reward_denom must be set before a distribution type can exist")
	case p.challengeBondUnset():
		return ErrInvalidParams.Wrap("challenge_bond must be set before a distribution type can exist")
	case p.RewardDenom == "":
		return ErrInvalidParams.Wrap("reward_denom must be set before a distribution type can exist")
	}
	return nil
}

// validateGroup checks a threshold in (0.5, 1]. An unset threshold is
// allowed only while the group is disabled. Unset is nil or zero: a nil
// decimal is stored and read back as zero, and zero is never a valid
// threshold, so the two mean the same.
func validateGroup(name string, enabled bool, threshold math.LegacyDec) error {
	if threshold.IsNil() || threshold.IsZero() {
		if enabled {
			return ErrInvalidParams.Wrapf("%s is enabled with no threshold", name)
		}
		return nil
	}
	if threshold.LTE(thresholdFloor) || threshold.GT(math.LegacyOneDec()) {
		return ErrInvalidParams.Wrapf("%s threshold %s outside (0.5, 1]", name, threshold)
	}
	return nil
}

// validateTrusted checks the trusted group: its threshold, and members that
// are unique canonical account addresses, at most MaxTrustedMembers. An
// enabled group with no members is valid; it is never met (D-7).
func validateTrusted(g TrustedGroup) error {
	if err := validateGroup("trusted_group", g.Enabled, g.Threshold); err != nil {
		return err
	}
	if len(g.Members) > MaxTrustedMembers {
		return ErrInvalidParams.Wrapf("trusted_group lists %d members, more than %d", len(g.Members), MaxTrustedMembers)
	}
	seen := make(map[string]struct{}, len(g.Members))
	for _, m := range g.Members {
		if err := accesstypes.ValidateCanonicalAddress("trusted_group member", m); err != nil {
			return ErrInvalidParams.Wrap(err.Error())
		}
		if _, dup := seen[m]; dup {
			return ErrInvalidParams.Wrapf("trusted_group member %q listed twice", m)
		}
		seen[m] = struct{}{}
	}
	return nil
}

// DefaultEmissionSettings has no supply cap and nothing emitted before.
// base_decimals has no default: a network sets it in genesis. Until it does,
// only precision 0 fits.
func DefaultEmissionSettings() EmissionSettings {
	return EmissionSettings{BaseDecimals: 0, SupplyCap: nil, EmittedBefore: math.ZeroInt()}
}

// Validate checks the emission settings on their own. The rule against
// minted_total is checked by ValidateAgainst.
func (e EmissionSettings) Validate() error {
	if e.BaseDecimals > MaxBaseDecimals {
		return ErrInvalidEmissionSettings.Wrapf("base_decimals %d outside 0-%d", e.BaseDecimals, MaxBaseDecimals)
	}
	if e.EmittedBefore.IsNil() || e.EmittedBefore.IsNegative() {
		return ErrInvalidEmissionSettings.Wrap("emitted_before must be >= 0")
	}
	if e.SupplyCap != nil {
		if e.SupplyCap.IsNil() || e.SupplyCap.IsNegative() {
			return ErrInvalidEmissionSettings.Wrap("supply_cap must be >= 0 when set")
		}
	}
	return nil
}

// ValidateAgainst checks supply_cap >= emitted_before + minted_total, so the
// cap never sits below what has already been emitted.
func (e EmissionSettings) ValidateAgainst(mintedTotal math.Int) error {
	if err := e.Validate(); err != nil {
		return err
	}
	if e.SupplyCap == nil {
		return nil
	}
	if mintedTotal.IsNil() {
		mintedTotal = math.ZeroInt()
	}
	if need := e.EmittedBefore.Add(mintedTotal); e.SupplyCap.LT(need) {
		return ErrInvalidEmissionSettings.Wrapf("supply_cap %s is below emitted_before + minted_total = %s", e.SupplyCap, need)
	}
	return nil
}
