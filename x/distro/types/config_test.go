package types_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// threshold is the tests' threshold for an enabled group.
var threshold = math.LegacyMustNewDecFromStr("0.667")

// validGroups are four defined groups: license on with one weight, validator
// on, stakeholder and trusted off. A network defines all four (D-202).
func validGroups() types.VoterGroups {
	return types.VoterGroups{
		License: &types.LicenseVoterGroup{
			Enabled: true, Threshold: threshold,
			Weights:            []types.LicenseWeight{{LicenseType: "node", Weight: math.LegacyOneDec()}},
			MaxWeightPerHolder: math.LegacyZeroDec(),
		},
		Validator:       &types.VoterGroup{Enabled: true, Threshold: threshold},
		Stakeholder:     &types.VoterGroup{Threshold: math.LegacyZeroDec()},
		TrustedOperator: &types.VoterGroup{Threshold: math.LegacyZeroDec()},
	}
}

// validConfig is the default config with a reward denom and the four voter
// groups, the things a network must set.
func validConfig() types.Config {
	c := types.DefaultConfig()
	c.RewardDenom = "atoken"
	c.Voting.Groups = validGroups()
	return c
}

// TestDefaultConfig: the defaults are the Technical reference's; without a
// reward denom, or without the voter groups, the config is invalid. The
// module has no default groups (D-202), and both optional fee exemptions
// are off (D-143, D-203).
func TestDefaultConfig(t *testing.T) {
	c := types.DefaultConfig()
	require.ErrorIs(t, c.Validate(), types.ErrInvalidConfig, "reward_denom has no default")
	c.RewardDenom = "atoken"
	require.ErrorIs(t, c.Validate(), types.ErrInvalidConfig, "the voter groups have no default")
	require.ErrorContains(t, c.Validate(), "voting.groups.license is not defined")
	require.Equal(t, types.VoterGroups{}, c.Voting.Groups)
	require.Equal(t, types.FeeExemptionsConfig{}, c.FeeExemptions)
	require.False(t, c.FeeExemptions.SelfClaims)
	require.False(t, c.FeeExemptions.VotingAgentMessages)
	require.True(t, c.Supply.MaxSupply.IsZero())
	c = types.DefaultConfig()
	require.NoError(t, validConfig().Validate())
	require.Equal(t, 10*time.Minute, c.Approval.VotingPeriodTolerance)
	require.False(t, c.Approval.Lockstep)
	require.Equal(t, types.ExtensionRange{Min: 6 * time.Hour, Max: 30 * 24 * time.Hour}, c.Extensions.Challenge)
	require.Equal(t, types.ExtensionRange{Min: 6 * time.Hour, Max: 30 * 24 * time.Hour}, c.Extensions.Resume)
	require.Equal(t, types.LimitsConfig{
		MaxChallengeSummaryBytes: 512, MaxEvidenceSummaryBytes: 1024, MaxEvidenceEntries: 10, MaxResolutionSummaryBytes: 512, MaxImplementationIdBytes: 32,
		MaxUriBytes: 256, MaxProofDepth: 32, MaxClaimsPerMsg: 50,
	}, c.Limits)
	require.False(t, c.Limits.AllowLongRewardTypeIds, "reward type ids are limited to 32 bytes by default (FB-4)")
	require.Equal(t, types.PerformanceConfig{MaxFinalizationsPerBlock: 10}, c.Performance)
	// Nothing is pruned by default (Technical reference 8.6).
	require.Equal(t, types.PruningConfig{Interval: 10, MaxRecordsPerBlock: 500}, c.Pruning)
	require.False(t, c.Pruning.Any())
}

// TestConfigValidation covers each config value at its bounds and outside
// them.
func TestConfigValidation(t *testing.T) {
	type mutate func(*types.Config)
	ok := map[string]mutate{
		"denom of 32 bytes":       func(c *types.Config) { c.RewardDenom = "a" + strings.Repeat("b", 31) },
		"tolerance 0":             func(c *types.Config) { c.Approval.VotingPeriodTolerance = 0 },
		"tolerance 1h":            func(c *types.Config) { c.Approval.VotingPeriodTolerance = time.Hour },
		"challenge 0 to 90d":      func(c *types.Config) { c.Extensions.Challenge = types.ExtensionRange{Min: 0, Max: 90 * types.Day} },
		"resume min equals max":   func(c *types.Config) { c.Extensions.Resume = types.ExtensionRange{Min: time.Hour, Max: time.Hour} },
		"evidence summary 64":     func(c *types.Config) { c.Limits.MaxEvidenceSummaryBytes = 64 },
		"evidence summary 4096":   func(c *types.Config) { c.Limits.MaxEvidenceSummaryBytes = 4096 },
		"evidence entries 1":      func(c *types.Config) { c.Limits.MaxEvidenceEntries = 1 },
		"evidence entries 50":     func(c *types.Config) { c.Limits.MaxEvidenceEntries = 50 },
		"challenge summary 32":    func(c *types.Config) { c.Limits.MaxChallengeSummaryBytes = 32 },
		"challenge summary 4096":  func(c *types.Config) { c.Limits.MaxChallengeSummaryBytes = 4096 },
		"resolution summary 32":   func(c *types.Config) { c.Limits.MaxResolutionSummaryBytes = 32 },
		"resolution summary 4096": func(c *types.Config) { c.Limits.MaxResolutionSummaryBytes = 4096 },
		"implementation id 16":    func(c *types.Config) { c.Limits.MaxImplementationIdBytes = 16 },
		"implementation id 64":    func(c *types.Config) { c.Limits.MaxImplementationIdBytes = 64 },
		"uri 2048":                func(c *types.Config) { c.Limits.MaxUriBytes = 2048 },
		"proof depth 1":           func(c *types.Config) { c.Limits.MaxProofDepth = 1 },
		"proof depth 64":          func(c *types.Config) { c.Limits.MaxProofDepth = 64 },
		"claims 500":              func(c *types.Config) { c.Limits.MaxClaimsPerMsg = 500 },
		// Either way is valid on its own; the reward type ids in code are
		// checked against it when the keeper is built (TestRewardTypeIDLength).
		"long reward type ids allowed": func(c *types.Config) { c.Limits.AllowLongRewardTypeIds = true },
		"finalizations 1000":           func(c *types.Config) { c.Performance.MaxFinalizationsPerBlock = 1000 },
		"pruning group left out":       func(c *types.Config) { c.Pruning = types.PruningConfig{} },
		"pruning off, interval 0":      func(c *types.Config) { c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = 0, 0 },
		"pruning off, out of range":    func(c *types.Config) { c.Pruning.Interval, c.Pruning.MaxRecordsPerBlock = 5000, 50000 },
		"votes on, interval 1":         func(c *types.Config) { c.Pruning.Votes, c.Pruning.Interval = true, 1 },
		"counters on, interval 1000":   func(c *types.Config) { c.Pruning.VoteCounters, c.Pruning.Interval = true, 1000 },
		"chunks on, records 1":         func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.MaxRecordsPerBlock = true, 1 },
		"chunks on, records 10000":     func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.MaxRecordsPerBlock = true, 10000 },
	}
	for name, m := range ok {
		c := validConfig()
		m(&c)
		require.NoError(t, c.Validate(), name)
	}
	bad := map[string]mutate{
		"denom unset":            func(c *types.Config) { c.RewardDenom = "" },
		"denom of 33 bytes":      func(c *types.Config) { c.RewardDenom = "a" + strings.Repeat("b", 32) },
		"denom invalid":          func(c *types.Config) { c.RewardDenom = "1x" },
		"tolerance over 1h":      func(c *types.Config) { c.Approval.VotingPeriodTolerance = time.Hour + time.Minute },
		"tolerance negative":     func(c *types.Config) { c.Approval.VotingPeriodTolerance = -time.Minute },
		"tolerance not minutes":  func(c *types.Config) { c.Approval.VotingPeriodTolerance = 90 * time.Second },
		"lockstep":               func(c *types.Config) { c.Approval.Lockstep = true },
		"challenge max over 90d": func(c *types.Config) { c.Extensions.Challenge.Max = 90*types.Day + time.Minute },
		"challenge min over max": func(c *types.Config) {
			c.Extensions.Challenge = types.ExtensionRange{Min: 2 * time.Hour, Max: time.Hour}
		},
		"resume min over max":     func(c *types.Config) { c.Extensions.Resume = types.ExtensionRange{Min: 2 * time.Hour, Max: time.Hour} },
		"resume not minutes":      func(c *types.Config) { c.Extensions.Resume.Min = time.Second },
		"evidence summary 63":     func(c *types.Config) { c.Limits.MaxEvidenceSummaryBytes = 63 },
		"evidence summary 4097":   func(c *types.Config) { c.Limits.MaxEvidenceSummaryBytes = 4097 },
		"evidence entries 0":      func(c *types.Config) { c.Limits.MaxEvidenceEntries = 0 },
		"evidence entries 51":     func(c *types.Config) { c.Limits.MaxEvidenceEntries = 51 },
		"challenge summary 31":    func(c *types.Config) { c.Limits.MaxChallengeSummaryBytes = 31 },
		"challenge summary 4097":  func(c *types.Config) { c.Limits.MaxChallengeSummaryBytes = 4097 },
		"resolution summary 31":   func(c *types.Config) { c.Limits.MaxResolutionSummaryBytes = 31 },
		"resolution summary 4097": func(c *types.Config) { c.Limits.MaxResolutionSummaryBytes = 4097 },
		"implementation id 15":    func(c *types.Config) { c.Limits.MaxImplementationIdBytes = 15 },
		"implementation id 65":    func(c *types.Config) { c.Limits.MaxImplementationIdBytes = 65 },
		"uri 2049":                func(c *types.Config) { c.Limits.MaxUriBytes = 2049 },
		"proof depth 0":           func(c *types.Config) { c.Limits.MaxProofDepth = 0 },
		"proof depth 65":          func(c *types.Config) { c.Limits.MaxProofDepth = 65 },
		"claims 0":                func(c *types.Config) { c.Limits.MaxClaimsPerMsg = 0 },
		"claims 501":              func(c *types.Config) { c.Limits.MaxClaimsPerMsg = 501 },
		"finalizations 0":         func(c *types.Config) { c.Performance.MaxFinalizationsPerBlock = 0 },
		"finalizations 1001":      func(c *types.Config) { c.Performance.MaxFinalizationsPerBlock = 1001 },
		// The interval and the limit are checked only while a switch is on;
		// 0 is then not allowed for either.
		"votes on, interval 0":       func(c *types.Config) { c.Pruning.Votes, c.Pruning.Interval = true, 0 },
		"counters on, interval 1001": func(c *types.Config) { c.Pruning.VoteCounters, c.Pruning.Interval = true, 1001 },
		"chunks on, records 0":       func(c *types.Config) { c.Pruning.ClaimChunks, c.Pruning.MaxRecordsPerBlock = true, 0 },
		"votes on, records 10001":    func(c *types.Config) { c.Pruning.Votes, c.Pruning.MaxRecordsPerBlock = true, 10001 },
	}
	for name, m := range bad {
		c := validConfig()
		m(&c)
		require.ErrorIs(t, c.Validate(), types.ErrInvalidConfig, name)
	}
}
