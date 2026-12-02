package types

import (
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// SettingRange is one uint32 setting's inclusive range (Plan §7).
type SettingRange struct {
	Name     string
	Min, Max uint32
	Get      func(p Params) uint32
}

// UintSettings lists every uint32 setting with a fixed range. Two settings
// with ranges that depend on another setting are checked separately:
// min_resume_window_hours (0 to max_challenge_extend_hours) and
// vote_daily_backstop (>= vote_limit_per_round).
var UintSettings = []SettingRange{
	{"voting_period_hours", 1, 720, func(p Params) uint32 { return p.VotingPeriodHours }},
	{"min_voting_margin_minutes", 0, 60, func(p Params) uint32 { return p.MinVotingMarginMinutes }},
	{"catchup_interval_hours", 0, 168, func(p Params) uint32 { return p.CatchupIntervalHours }},
	{"tally_interval_minutes", 1, 1440, func(p Params) uint32 { return p.TallyIntervalMinutes }},
	{"challenge_period_hours", 0, 720, func(p Params) uint32 { return p.ChallengePeriodHours }},
	{"max_challenge_extend_hours", 0, 720, func(p Params) uint32 { return p.MaxChallengeExtendHours }},
	{"max_resume_delay_hours", 0, 720, func(p Params) uint32 { return p.MaxResumeDelayHours }},
	{"max_voting_agents", 1, 50, func(p Params) uint32 { return p.MaxVotingAgents }},
	{"grant_daily_quota", 1, 1000, func(p Params) uint32 { return p.GrantDailyQuota }},
	{"vote_limit_per_round", 1, 1000, func(p Params) uint32 { return p.VoteLimitPerRound }},
	{"max_open_challenges", 1, 100, func(p Params) uint32 { return p.MaxOpenChallenges }},
	{"max_challenges_per_challenger", 1, 10, func(p Params) uint32 { return p.MaxChallengesPerChallenger }},
	{"max_evidence_summary_bytes", 64, 4096, func(p Params) uint32 { return p.MaxEvidenceSummaryBytes }},
	{"max_evidence_additions", 0, 10, func(p Params) uint32 { return p.MaxEvidenceAdditions }},
	{"max_reason_bytes", 32, 4096, func(p Params) uint32 { return p.MaxReasonBytes }},
	{"self_claim_daily_quota", 0, 100, func(p Params) uint32 { return p.SelfClaimDailyQuota }},
	{"max_claims_per_msg", 1, 500, func(p Params) uint32 { return p.MaxClaimsPerMsg }},
	{"max_accounts_per_admin_msg", 1, 1000, func(p Params) uint32 { return p.MaxAccountsPerAdminMsg }},
	{"max_finalizations_per_block", 1, 1000, func(p Params) uint32 { return p.MaxFinalizationsPerBlock }},
	{"max_prune_per_block", 0, 10000, func(p Params) uint32 { return p.MaxPrunePerBlock }},
}

// Default thresholds (Plan §7; O-8: each network sets its own).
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
// reward_denom have no default (Plan §7), so they are left unset. Params in
// that state are valid but the module is not Configured: no distribution type
// can be registered, so nothing can run, until a network sets both.
func DefaultParams() Params {
	return Params{
		Owner:                      "",
		VotingPeriodHours:          72,
		MinVotingMarginMinutes:     10,
		CatchupIntervalHours:       12,
		TallyIntervalMinutes:       60,
		ChallengePeriodHours:       72,
		MaxChallengeExtendHours:    168,
		MaxResumeDelayHours:        168,
		MinResumeWindowHours:       6,
		LicenseGroup:               VoterGroup{Enabled: true, Threshold: DefaultLicenseThreshold},
		ValidatorGroup:             VoterGroup{Enabled: true, Threshold: DefaultValidatorThreshold},
		TrustedValidatorGroup:      TrustedValidatorGroup{Enabled: false, Threshold: DefaultTrustedThreshold},
		StakeholderGroup:           VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
		Lockstep:                   false,
		MaxVotingAgents:            3,
		GrantDailyQuota:            10,
		VoteLimitPerRound:          5,
		VoteDailyBackstop:          100,
		ChallengeBond:              sdk.Coin{},
		MaxOpenChallenges:          10,
		MaxChallengesPerChallenger: 1,
		SlashedBondDestination:     SlashedBondDestination_SLASHED_BOND_DESTINATION_COMMUNITY_POOL,
		MaxEvidenceSummaryBytes:    1024,
		MaxEvidenceAdditions:       3,
		MaxReasonBytes:             512,
		RewardDenom:                "",
		SelfClaimDailyQuota:        5,
		MaxClaimsPerMsg:            50,
		MaxAccountsPerAdminMsg:     100,
		MaxFinalizationsPerBlock:   100,
		MaxPrunePerBlock:           500,
	}
}

// Validate checks every setting against its range. Errors wrap
// ErrInvalidParams.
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
	if p.VoteDailyBackstop < p.VoteLimitPerRound {
		return ErrInvalidParams.Wrapf("vote_daily_backstop %d is below vote_limit_per_round %d",
			p.VoteDailyBackstop, p.VoteLimitPerRound)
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
	if p.StakeholderGroup.Enabled {
		return ErrInvalidParams.Wrap("stakeholder_group cannot be enabled before F-25 ships (DV2.R14)")
	}
	if err := validateTrusted(p.TrustedValidatorGroup); err != nil {
		return err
	}
	if !p.LicenseGroup.Enabled && !p.ValidatorGroup.Enabled && !p.TrustedValidatorGroup.Enabled {
		return ErrInvalidParams.Wrap("at least one of license_group, validator_group and trusted_validator_group must be enabled")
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

func validateTrusted(g TrustedValidatorGroup) error {
	if err := validateGroup("trusted_validator_group", g.Enabled, g.Threshold); err != nil {
		return err
	}
	if g.Enabled && len(g.Validators) == 0 {
		return ErrInvalidParams.Wrap("trusted_validator_group is enabled with no validators")
	}
	if len(g.Validators) > MaxTrustedValidators {
		return ErrInvalidParams.Wrapf("trusted_validator_group lists %d validators, more than %d", len(g.Validators), MaxTrustedValidators)
	}
	seen := make(map[string]struct{}, len(g.Validators))
	for _, v := range g.Validators {
		addr, err := sdk.ValAddressFromBech32(v)
		if err != nil {
			return ErrInvalidParams.Wrapf("trusted validator %q: %v", v, err)
		}
		if addr.String() != v {
			return ErrInvalidParams.Wrapf("trusted validator %q is not canonical", v)
		}
		if _, dup := seen[v]; dup {
			return ErrInvalidParams.Wrapf("trusted validator %q listed twice", v)
		}
		seen[v] = struct{}{}
	}
	return nil
}

// ThresholdsFromParams is the copy taken at creation and reset (D-207).
func ThresholdsFromParams(p Params) Thresholds {
	return Thresholds{
		License:     GroupThreshold{Enabled: p.LicenseGroup.Enabled, Threshold: p.LicenseGroup.Threshold},
		Validator:   GroupThreshold{Enabled: p.ValidatorGroup.Enabled, Threshold: p.ValidatorGroup.Threshold},
		Trusted:     GroupThreshold{Enabled: p.TrustedValidatorGroup.Enabled, Threshold: p.TrustedValidatorGroup.Threshold},
		Stakeholder: GroupThreshold{Enabled: p.StakeholderGroup.Enabled, Threshold: p.StakeholderGroup.Threshold},
	}
}

// DefaultEmissionSettings has no supply cap and nothing emitted before.
// base_decimals has no default (O-49): a network sets it in genesis or the
// deploying upgrade. Until it does, only precision 0 fits.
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

// ValidateAgainst checks supply_cap >= emitted_before + minted_total
// (DV2.R44 AC1).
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
