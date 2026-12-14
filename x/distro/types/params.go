package types

import (
	"time"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// paramUint is one uint32 parameter's inclusive range, by full path.
type paramUint struct {
	name     string
	min, max uint32
	get      func(p Params) uint32
}

// paramUints lists every uint32 parameter with its range (Technical
// reference 4.2).
var paramUints = []paramUint{
	{"voting.agents.max_per_operator", 1, 50, func(p Params) uint32 { return p.Voting.Agents.MaxPerOperator }},
	{"voting.agents.max_changes_per_day", 1, 1000, func(p Params) uint32 { return p.Voting.Agents.MaxChangesPerDay }},
	{"voting.agents.max_votes_per_round", 1, 1000, func(p Params) uint32 { return p.Voting.Agents.MaxVotesPerRound }},
}

// paramDuration is one duration parameter's inclusive range, by full path.
type paramDuration struct {
	name     string
	min, max time.Duration
	get      func(p Params) time.Duration
}

// paramDurations lists every duration parameter with its range. Two
// minimums are lower than the Technical reference's, so that a local test
// chain can reach approval and finalization quickly: the tally interval's
// is 1 minute, where the reference has 10 minutes, so a date that was not
// approved is tallied again within the minute; and the challenge period's
// is 0, where the reference has 24 hours, so an approved date can finalize
// at once. A network sets the reference's values or longer in its own
// parameters.
var paramDurations = []paramDuration{
	{"approval.voting_period", time.Hour, 30 * Day, func(p Params) time.Duration { return p.Approval.VotingPeriod }},
	{"approval.min_interval", 0, 7 * Day, func(p Params) time.Duration { return p.Approval.MinInterval }},
	{"approval.tally_interval", time.Minute, Day, func(p Params) time.Duration { return p.Approval.TallyInterval }},
	{"finalization.challenge_period", 0, 30 * Day, func(p Params) time.Duration { return p.Finalization.ChallengePeriod }},
	{"finalization.min_interval", 0, 7 * Day, func(p Params) time.Duration { return p.Finalization.MinInterval }},
}

// MaxReasonBytesCeiling is the largest limits.max_reason_bytes. A stored
// reason is bounded by it, not by the configured value, which a later
// software upgrade may lower.
const MaxReasonBytesCeiling = 4096

// Default thresholds of the groups enabled by default (Technical reference
// 4.2). Each network sets its own. The stakeholder and trusted groups are
// disabled by default, so their default threshold is 0 (D-156).
var (
	// DefaultLicenseThreshold is 0.667.
	DefaultLicenseThreshold = math.LegacyMustNewDecFromStr("0.667")
	// DefaultValidatorThreshold is 0.667.
	DefaultValidatorThreshold = math.LegacyMustNewDecFromStr("0.667")
	thresholdFloor            = math.LegacyMustNewDecFromStr("0.5")
)

// MaxBaseDecimals is the largest base_decimals. The design gives no range;
// 36 is twice the 18 decimals of an EVM-style denom and keeps every power of
// ten the arithmetic builds small.
const MaxBaseDecimals = 36

// DefaultParams returns the Technical reference's defaults. The challenge
// bond has no default and is left unset: the parameters are valid, and a
// challenge cannot be filed until a network sets it.
func DefaultParams() Params {
	return Params{
		Owner: "",
		Approval: ApprovalParams{
			VotingPeriod:  72 * time.Hour,
			MinInterval:   12 * time.Hour,
			TallyInterval: 60 * time.Minute,
		},
		Finalization: FinalizationParams{
			ChallengePeriod: 72 * time.Hour,
			MinInterval:     12 * time.Hour,
		},
		Challenges: ChallengeParams{
			Bond:     sdk.Coin{},
			Slashing: Slashing{Destination: SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL},
		},
		Voting: VotingParams{
			Agents: VotingAgentParams{MaxPerOperator: 5, MaxChangesPerDay: 10, MaxVotesPerRound: 5},
			Groups: VoterGroups{
				License:   VoterGroup{Enabled: true, Threshold: DefaultLicenseThreshold},
				Validator: VoterGroup{Enabled: true, Threshold: DefaultValidatorThreshold},
				// Disabled, so 0 (D-156).
				Stakeholder: VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
				Trusted:     VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
			},
		},
	}
}

// Validate checks every parameter against its range, the voter-group rule
// first. The voter-group rule, each group's threshold included (D-156),
// fails with ErrInvalidVoterGroups; every other error wraps ErrInvalidParams
// and names the parameter by its full path.
func (p Params) Validate() error {
	if err := ValidateVoterGroupSettings(p.Voting.Groups); err != nil {
		return err
	}
	if p.Owner != "" {
		if err := accesstypes.ValidateCanonicalAddress("owner", p.Owner); err != nil {
			return ErrInvalidParams.Wrap(err.Error())
		}
	}
	for _, d := range paramDurations {
		if err := checkDuration(d.name, d.get(p), d.min, d.max); err != nil {
			return ErrInvalidParams.Wrap(err.Error())
		}
	}
	for _, r := range paramUints {
		if v := r.get(p); v < r.min || v > r.max {
			return ErrInvalidParams.Wrapf("%s %d outside %d-%d", r.name, v, r.min, r.max)
		}
	}
	if !p.ChallengeBondUnset() {
		if err := p.Challenges.Bond.Validate(); err != nil || !p.Challenges.Bond.IsPositive() {
			return ErrInvalidParams.Wrapf("challenges.bond %q must be a positive coin, or unset", p.Challenges.Bond.String())
		}
	}
	s := p.Challenges.Slashing
	switch s.Destination {
	case SlashDestination_SLASH_DESTINATION_BURN, SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL:
		if s.Recipient != "" {
			return ErrInvalidParams.Wrapf("challenges.slashing.recipient must be empty unless the destination is %s",
				SlashDestination_SLASH_DESTINATION_RECIPIENT)
		}
	case SlashDestination_SLASH_DESTINATION_RECIPIENT:
		if err := accesstypes.ValidateCanonicalAddress("challenges.slashing.recipient", s.Recipient); err != nil {
			return ErrInvalidParams.Wrap(err.Error())
		}
	default:
		return ErrInvalidParams.Wrapf("challenges.slashing.destination %s is not a destination", s.Destination)
	}
	return nil
}

// ChallengeBondUnset reports whether challenges.bond is the empty coin: no
// denom and a nil or zero amount. A challenge cannot be filed while it is.
func (p Params) ChallengeBondUnset() bool {
	b := p.Challenges.Bond
	return b.Denom == "" && (b.Amount.IsNil() || b.Amount.IsZero())
}

// ValidateVoterGroups is the voter-group rule (D-121): at least one of the
// four groups is enabled, and at least one enabled group's threshold is above
// 50%. Then at most one root can meet every enabled threshold. It is checked
// before the per-group ranges, so it holds on its own.
func ValidateVoterGroups(g VoterGroups) error {
	anyEnabled, anyAboveHalf := false, false
	for _, grp := range []VoterGroup{g.License, g.Validator, g.Stakeholder, g.Trusted} {
		if !grp.Enabled {
			continue
		}
		anyEnabled = true
		if !grp.Threshold.IsNil() && grp.Threshold.GT(thresholdFloor) {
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
// rule first, then each group's threshold (D-156): in (0.5, 1] while the
// group is enabled, 0 while it is disabled. Every failure is
// ErrInvalidVoterGroups, as the Technical reference (4.1) has it for the
// whole voter-group rule. It is the one check for parameter validation and
// for the tally, which approves nothing while it fails (D-121).
func ValidateVoterGroupSettings(g VoterGroups) error {
	if err := ValidateVoterGroups(g); err != nil {
		return err
	}
	for _, grp := range []struct {
		name string
		g    VoterGroup
	}{
		{"voting.groups.license", g.License},
		{"voting.groups.validator", g.Validator},
		{"voting.groups.stakeholder", g.Stakeholder},
		{"voting.groups.trusted", g.Trusted},
	} {
		if err := validateGroup(grp.name, grp.g); err != nil {
			return err
		}
	}
	return nil
}

// validateGroup checks one group's threshold (D-156): an enabled group's is
// in (0.5, 1], a disabled group's is 0, so enabling a group sets its
// threshold and disabling it clears it. 0 is nil or zero: a nil decimal is
// stored and read back as zero, so the two mean the same.
func validateGroup(name string, g VoterGroup) error {
	if !g.Enabled {
		if !ThresholdUnset(g.Threshold) {
			return ErrInvalidVoterGroups.Wrapf("%s is disabled with threshold %s: a disabled group's threshold is 0 (D-156)", name, g.Threshold)
		}
		return nil
	}
	if ThresholdUnset(g.Threshold) {
		return ErrInvalidVoterGroups.Wrapf("%s is enabled with no threshold", name)
	}
	if !ThresholdInRange(g.Threshold) {
		return ErrInvalidVoterGroups.Wrapf("%s.threshold %s outside (0.5, 1]", name, g.Threshold)
	}
	return nil
}

// ThresholdUnset reports whether a threshold is 0: nil or zero.
func ThresholdUnset(t math.LegacyDec) bool { return t.IsNil() || t.IsZero() }

// ThresholdInRange reports whether a threshold is in (0.5, 1], the range of
// an enabled group's. A tally never counts an enabled group with any other
// threshold, 0 included, as met (D-155).
func ThresholdInRange(t math.LegacyDec) bool {
	return !t.IsNil() && t.GT(thresholdFloor) && t.LTE(math.LegacyOneDec())
}

// ValidateTrustedMembers checks a list of trusted members: canonical account
// addresses, none repeated (ErrInvalidAddress). There is no upper limit
// (D-154).
func ValidateTrustedMembers(members []string) error {
	seen := make(map[string]struct{}, len(members))
	for _, m := range members {
		if err := ValidateAddress("trusted member", m); err != nil {
			return err
		}
		if _, dup := seen[m]; dup {
			return ErrInvalidAddress.Wrapf("trusted member %s listed twice", m)
		}
		seen[m] = struct{}{}
	}
	return nil
}

// DefaultEmissionSettings has no supply cap and nothing emitted before.
// base_decimals has no default: a network sets it in genesis, equal to the
// decimals its limit rules are written in.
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
