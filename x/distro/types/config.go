package types

import (
	"fmt"
	"time"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// The coded configuration (Technical reference section 5): values that
// change only through a software upgrade. A network's app starts from
// DefaultConfig, sets what has no default (reward_denom) and passes the
// result to the keeper, which validates it and panics with ErrInvalidConfig
// on an invalid value, so the node stops before it processes a block. Every
// node of a chain must use the same values, so they are compiled in, never
// read from a node's own files. They are never stored, exported or
// imported; the Config query returns them.

// MaxRewardDenomBytes is the longest reward denomination: the summary leaf
// holds it as text of at most 32 bytes padded with zeros (D-146).
const MaxRewardDenomBytes = 32

// DefaultConfig returns the SDK's defaults. reward_denom and the four voter
// groups have no default: a network sets them, and a config without them is
// invalid (D-202). Both fee exemptions are off (D-143, D-203).
func DefaultConfig() Config {
	return Config{
		RewardDenom: "",
		Approval: ApprovalConfig{
			VotingPeriodTolerance: 10 * time.Minute,
			Lockstep:              false,
		},
		Extensions: ExtensionsConfig{
			Challenge: ExtensionRange{Min: 6 * time.Hour, Max: 30 * Day},
			Resume:    ExtensionRange{Min: 6 * time.Hour, Max: 30 * Day},
		},
		Limits: LimitsConfig{
			MaxChallengeSummaryBytes:  512,
			MaxEvidenceSummaryBytes:   1024,
			MaxEvidenceEntries:        10,
			MaxResolutionSummaryBytes: 512,
			MaxImplementationIdBytes:  32,
			MaxUriBytes:               256,
			MaxProofDepth:             32,
			MaxClaimsPerMsg:           50,
			// Reward type ids are limited to 32 bytes, so every leaf holds
			// them as plain text (FB-4).
			AllowLongRewardTypeIds: false,
		},
		Performance: PerformanceConfig{
			MaxFinalizationsPerBlock: 10,
		},
		// Nothing is pruned unless a network turns a kind on: votes, vote
		// counters and claim chunks are kept for good by default (D-169,
		// D-188).
		Pruning: PruningConfig{
			Votes:              false,
			VoteCounters:       false,
			ClaimChunks:        false,
			Interval:           10,
			MaxRecordsPerBlock: 500,
		},
		// supply.max_supply 0 is no maximum (D-189). The supply check
		// against the schedule is always on and has no setting (D-164).
		Supply: SupplyConfig{MaxSupply: math.ZeroInt()},
		// The voter groups are left undefined: each network defines all
		// four, enabled or disabled (D-202).
		Voting: VotingConfig{Groups: VoterGroups{}},
		// Both optional fee exemptions are off (D-143, D-203).
		FeeExemptions: FeeExemptionsConfig{SelfClaims: false, VotingAgentMessages: false},
	}
}

// Day is 24 hours, for writing durations in days.
const Day = 24 * time.Hour

// configUints lists every uint32 config value with its inclusive range
// (Technical reference 5.2).
var configUints = []uintRange[Config]{
	{"limits.max_challenge_summary_bytes", 32, MaxChallengeSummaryBytesCeiling, func(c Config) uint32 { return c.Limits.MaxChallengeSummaryBytes }},
	{"limits.max_evidence_summary_bytes", 64, MaxEvidenceSummaryBytesCeiling, func(c Config) uint32 { return c.Limits.MaxEvidenceSummaryBytes }},
	{"limits.max_evidence_entries", 1, MaxEvidenceEntriesCeiling, func(c Config) uint32 { return c.Limits.MaxEvidenceEntries }},
	{"limits.max_resolution_summary_bytes", 32, MaxResolutionSummaryBytesCeiling, func(c Config) uint32 { return c.Limits.MaxResolutionSummaryBytes }},
	{"limits.max_implementation_id_bytes", 16, MaxImplementationIDBytes, func(c Config) uint32 { return c.Limits.MaxImplementationIdBytes }},
	{"limits.max_uri_bytes", 32, MaxURIBytesCeiling, func(c Config) uint32 { return c.Limits.MaxUriBytes }},
	{"limits.max_proof_depth", 1, MaxProofDepthBound, func(c Config) uint32 { return c.Limits.MaxProofDepth }},
	{"limits.max_claims_per_msg", 1, MaxClaimsPerMsgBound, func(c Config) uint32 { return c.Limits.MaxClaimsPerMsg }},
	{"performance.max_finalizations_per_block", 1, 1000, func(c Config) uint32 { return c.Performance.MaxFinalizationsPerBlock }},
}

// prunedConfigUints lists the pruning group's uint32 values with their
// inclusive ranges. They are checked only while one of the group's switches
// is on (PruningConfig.Any), so a network that leaves the whole group out
// starts and prunes nothing (Technical reference 5.2).
var prunedConfigUints = []uintRange[Config]{
	{"pruning.interval", 1, 1000, func(c Config) uint32 { return c.Pruning.Interval }},
	{"pruning.max_records_per_block", 1, 10000, func(c Config) uint32 { return c.Pruning.MaxRecordsPerBlock }},
}

// Any reports whether the network prunes any kind of record: one of the
// three switches is on.
func (p PruningConfig) Any() bool { return p.Votes || p.VoteCounters || p.ClaimChunks }

// configDurations lists every duration config value with its fixed range.
// Each extension's minimum is also checked against its maximum.
// extensions.challenge.min is the least time a reject or close leaves on an
// APPROVED date's challenge period, so it is kept to a day at most.
var configDurations = []durationRange[Config]{
	{"approval.voting_period_tolerance", 0, time.Hour, func(c Config) time.Duration { return c.Approval.VotingPeriodTolerance }},
	{"extensions.challenge.min", 0, Day, func(c Config) time.Duration { return c.Extensions.Challenge.Min }},
	{"extensions.challenge.max", 0, 90 * Day, func(c Config) time.Duration { return c.Extensions.Challenge.Max }},
	{"extensions.resume.min", 0, 90 * Day, func(c Config) time.Duration { return c.Extensions.Resume.Min }},
	{"extensions.resume.max", 0, 90 * Day, func(c Config) time.Duration { return c.Extensions.Resume.Max }},
}

// Validate checks every config value against its range: reward_denom set,
// a valid denomination of at most 32 bytes; every duration whole minutes
// and in range; each extension's minimum no more than its maximum; lockstep
// false, since it is deferred (Q-4); supply.max_supply set and at least 0;
// pruning.interval and pruning.max_records_per_block in range, but only
// while one of the pruning switches is on;
// every voter group defined, the voter-group rule and each group's
// threshold (ValidateVoterGroupSettings, D-121, D-155, D-156, D-202); and
// the license weights and cap (ValidateLicenseWeights). The fee exemptions
// may take any values here; the start-up checks compare them with the
// app's fee-exemption gate. Every error wraps
// ErrInvalidConfig and names the value. limits.allow_long_reward_type_ids may take either value on its
// own; NewKeeper checks it against the network's reward types
// (NewTypeDefinitions), which refuse a reward type id longer than 32 bytes
// while it is false (FB-4).
func (c Config) Validate() error {
	switch {
	case c.RewardDenom == "":
		return ErrInvalidConfig.Wrap("reward_denom is required")
	case len(c.RewardDenom) > MaxRewardDenomBytes:
		return ErrInvalidConfig.Wrapf("reward_denom is %d bytes, more than %d", len(c.RewardDenom), MaxRewardDenomBytes)
	}
	if err := sdk.ValidateDenom(c.RewardDenom); err != nil {
		return ErrInvalidConfig.Wrapf("reward_denom: %v", err)
	}
	if err := checkDurations(c, configDurations); err != nil {
		return ErrInvalidConfig.Wrap(err.Error())
	}
	if c.Extensions.Challenge.Min > c.Extensions.Challenge.Max {
		return ErrInvalidConfig.Wrapf("extensions.challenge.min %s is more than extensions.challenge.max %s",
			c.Extensions.Challenge.Min, c.Extensions.Challenge.Max)
	}
	if c.Extensions.Resume.Min > c.Extensions.Resume.Max {
		return ErrInvalidConfig.Wrapf("extensions.resume.min %s is more than extensions.resume.max %s",
			c.Extensions.Resume.Min, c.Extensions.Resume.Max)
	}
	if c.Approval.Lockstep {
		return ErrInvalidConfig.Wrap("approval.lockstep is not supported yet and must be false")
	}
	if c.Supply.MaxSupply.IsNil() || c.Supply.MaxSupply.IsNegative() {
		return ErrInvalidConfig.Wrap("supply.max_supply must be set and at least 0; 0 is no maximum")
	}
	if err := checkUints(c, configUints); err != nil {
		return ErrInvalidConfig.Wrap(err.Error())
	}
	if c.Pruning.Any() {
		if err := checkUints(c, prunedConfigUints); err != nil {
			return ErrInvalidConfig.Wrap(err.Error())
		}
	}
	if err := ValidateVoterGroupSettings(c.Voting.Groups); err != nil {
		return err
	}
	return ValidateLicenseWeights(*c.Voting.Groups.License)
}

// uintRange is one uint32 value's inclusive range, by full path, in the
// parameters (T is Params) or the config (T is Config).
type uintRange[T any] struct {
	name     string
	min, max uint32
	get      func(T) uint32
}

// durationRange is one duration value's inclusive range, by full path, in
// the parameters or the config.
type durationRange[T any] struct {
	name     string
	min, max time.Duration
	get      func(T) time.Duration
}

// checkUints checks v's values against their ranges, in list order, and
// returns the first that is outside its range.
func checkUints[T any](v T, ranges []uintRange[T]) error {
	for _, r := range ranges {
		if x := r.get(v); x < r.min || x > r.max {
			return fmt.Errorf("%s %d outside %d-%d", r.name, x, r.min, r.max)
		}
	}
	return nil
}

// checkDurations checks v's durations, in list order: each is whole
// minutes and within its range. It is the one duration rule for parameters
// and config values.
func checkDurations[T any](v T, ranges []durationRange[T]) error {
	for _, r := range ranges {
		d := r.get(v)
		if d%time.Minute != 0 {
			return fmt.Errorf("%s %s is not a whole number of minutes", r.name, d)
		}
		if d < r.min || d > r.max {
			return fmt.Errorf("%s %s outside %s-%s", r.name, d, r.min, r.max)
		}
	}
	return nil
}

// Definitions is what a network's code gives the module through depinject:
// its config, its algorithms (each with its number, its effective date, the
// distribution types it lists and their reward types), and, optionally, its
// own claim check (D-179) and its own actions (D-182).
type Definitions struct {
	Config     Config
	Algorithms []Algorithm
	// ClaimCheck is the network's claim check, or nil for none.
	ClaimCheck ClaimCheck
	// NetworkActions are the network's own actions, or none.
	NetworkActions []NetworkAction
}
