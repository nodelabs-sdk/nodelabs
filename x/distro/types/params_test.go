package types_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func validParams() types.Params {
	p := types.DefaultParams()
	p.ChallengeBond = sdk.NewInt64Coin("stake", 1000)
	p.RewardDenom = "atoken"
	return p
}

func acc(b byte) string { return sdk.AccAddress(make20(b)).String() }
func make20(b byte) []byte {
	out := make([]byte, 20)
	out[19] = b
	return out
}

func TestDefaultParams(t *testing.T) {
	require.NoError(t, validParams().Validate())
	// challenge_bond and reward_denom have no default. Left unset, the
	// params are valid but the module is not configured.
	require.NoError(t, types.DefaultParams().Validate())
	require.False(t, types.DefaultParams().Configured())
	require.True(t, validParams().Configured())
	require.Equal(t, "", types.DefaultParams().Owner, "owner empty by default")
	require.Len(t, types.UintSettings, 19)
	require.Equal(t, uint32(12), types.DefaultParams().FinalizationCatchupHours)
}

// TestUintSettingRanges covers each fixed-range setting at both bounds and
// one step outside each.
func TestUintSettingRanges(t *testing.T) {
	for _, r := range types.UintSettings {
		set := func(v uint32) types.Params {
			p := validParams()
			// Keep the dependent rule satisfiable while testing the bounds.
			p.MinResumeWindowHours = 0
			setUint(&p, r.Name, v)
			require.Equal(t, v, r.Get(p), r.Name)
			return p
		}
		require.NoError(t, set(r.Min).Validate(), "%s min", r.Name)
		require.NoError(t, set(r.Max).Validate(), "%s max", r.Name)
		require.ErrorIs(t, set(r.Max+1).Validate(), types.ErrInvalidParams, "%s max+1", r.Name)
		if r.Min > 0 {
			require.ErrorIs(t, set(r.Min-1).Validate(), types.ErrInvalidParams, "%s min-1", r.Name)
		}
	}
}

func setUint(p *types.Params, name string, v uint32) {
	m := map[string]*uint32{
		"voting_period_hours": &p.VotingPeriodHours, "min_voting_margin_minutes": &p.MinVotingMarginMinutes,
		"catchup_interval_hours": &p.CatchupIntervalHours, "finalization_catchup_hours": &p.FinalizationCatchupHours,
		"tally_interval_minutes": &p.TallyIntervalMinutes,
		"challenge_period_hours": &p.ChallengePeriodHours, "max_challenge_extend_hours": &p.MaxChallengeExtendHours,
		"max_resume_delay_hours": &p.MaxResumeDelayHours, "max_voting_agents": &p.MaxVotingAgents,
		"vote_limit_per_round": &p.VoteLimitPerRound,
		"max_open_challenges":  &p.MaxOpenChallenges, "max_challenges_per_challenger": &p.MaxChallengesPerChallenger,
		"max_evidence_summary_bytes": &p.MaxEvidenceSummaryBytes, "max_evidence_additions": &p.MaxEvidenceAdditions,
		"max_reason_bytes":   &p.MaxReasonBytes,
		"max_claims_per_msg": &p.MaxClaimsPerMsg, "max_accounts_per_admin_msg": &p.MaxAccountsPerAdminMsg,
		"max_finalizations_per_block": &p.MaxFinalizationsPerBlock, "max_prune_per_block": &p.MaxPrunePerBlock,
	}
	ptr, ok := m[name]
	if !ok {
		panic("unknown setting " + name)
	}
	*ptr = v
}

func TestDependentRanges(t *testing.T) {
	// min_resume_window_hours: 0 to max_challenge_extend_hours.
	p := validParams()
	p.MinResumeWindowHours = p.MaxChallengeExtendHours
	require.NoError(t, p.Validate())
	p.MinResumeWindowHours = p.MaxChallengeExtendHours + 1
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams)
	p.MinResumeWindowHours = 0
	require.NoError(t, p.Validate())
}

func TestGroupThresholds(t *testing.T) {
	for _, g := range []string{"license", "validator", "trusted", "stakeholder"} {
		set := func(enabled bool, th string) types.Params {
			p := validParams()
			var d math.LegacyDec
			if th != "" {
				d = dec(th)
			}
			switch g {
			case "license":
				p.LicenseGroup = types.VoterGroup{Enabled: enabled, Threshold: d}
			case "validator":
				p.ValidatorGroup = types.VoterGroup{Enabled: enabled, Threshold: d}
			case "trusted":
				p.TrustedGroup = types.TrustedGroup{Enabled: enabled, Threshold: d, Members: []string{acc(1)}}
			case "stakeholder":
				p.StakeholderGroup = types.VoterGroup{Enabled: enabled, Threshold: d}
			}
			return p
		}
		require.NoError(t, set(true, "0.500000000000000001").Validate(), g)
		require.NoError(t, set(true, "1").Validate(), g)
		require.ErrorIs(t, set(true, "").Validate(), types.ErrInvalidParams, g+" enabled without threshold")
		require.ErrorIs(t, set(true, "0.5").Validate(), types.ErrInvalidParams, g+" 0.5")
		require.ErrorIs(t, set(true, "1.000000000000000001").Validate(), types.ErrInvalidParams, g+" over 1")
		require.ErrorIs(t, set(false, "0.4").Validate(), types.ErrInvalidParams, g+" disabled but out of range")
		require.NoError(t, set(false, "").Validate(), g+" disabled, no threshold")
	}
	// The stakeholder group can be enabled now that its tally exists, and
	// alone satisfies the voter-group rule (D-121, D-122).
	p := validParams()
	p.LicenseGroup.Enabled, p.ValidatorGroup.Enabled = false, false
	p.StakeholderGroup = types.VoterGroup{Enabled: true, Threshold: dec("0.7")}
	require.NoError(t, p.Validate())
}

// TestTrustedMembers: the trusted group holds account addresses, unique and
// canonical, at most MaxTrustedMembers. An enabled group with no members is
// valid; it is never met (D-7).
func TestTrustedMembers(t *testing.T) {
	p := validParams()
	p.TrustedGroup = types.TrustedGroup{Enabled: true, Threshold: dec("1"), Members: nil}
	require.NoError(t, p.Validate(), "enabled and empty")
	p.TrustedGroup.Members = []string{acc(1), acc(2)}
	require.NoError(t, p.Validate())
	p.TrustedGroup.Members = []string{acc(1), acc(1)}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, "duplicate")
	p.TrustedGroup.Members = []string{sdk.ValAddress(make20(1)).String()}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, "validator operator address, not an account")
	p.TrustedGroup.Members = []string{"nope"}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, "not an address")

	// The list is bounded, enabled or not.
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			b := make20(0)
			b[18], b[19] = byte(i>>8), byte(i)
			out[i] = sdk.AccAddress(b).String()
		}
		return out
	}
	p.TrustedGroup.Members = many(types.MaxTrustedMembers)
	require.NoError(t, p.Validate())
	p.TrustedGroup.Members = many(types.MaxTrustedMembers + 1)
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams)
	p.TrustedGroup.Enabled = false
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, "disabled but still over the maximum")
}

func TestOtherSettings(t *testing.T) {
	cases := map[string]func(*types.Params){
		"owner not an address": func(p *types.Params) { p.Owner = "nope" },
		"lockstep true":        func(p *types.Params) { p.Lockstep = true },
		"challenge bond zero":  func(p *types.Params) { p.ChallengeBond = sdk.NewInt64Coin("stake", 0) },
		"challenge bond amount without denom": func(p *types.Params) {
			p.ChallengeBond = sdk.Coin{Amount: math.NewInt(5)}
		},
		"challenge bond bad denom": func(p *types.Params) {
			p.ChallengeBond = sdk.Coin{Denom: "1x", Amount: math.NewInt(5)}
		},
		"slashed bond unspecified": func(p *types.Params) {
			p.SlashedBondDestination = types.SlashedBondDestination_SLASHED_BOND_DESTINATION_UNSPECIFIED
		},
		"reward denom invalid": func(p *types.Params) { p.RewardDenom = "1x" },
	}
	for name, mutate := range cases {
		p := validParams()
		mutate(&p)
		require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, name)
	}
	p := validParams()
	p.Owner = sdk.AccAddress(make20(9)).String()
	require.NoError(t, p.Validate())
	p.SlashedBondDestination = types.SlashedBondDestination_SLASHED_BOND_DESTINATION_BURN
	require.NoError(t, p.Validate())
}

// TestUnsetRequiredSettings covers the two settings with no default: each may
// be left unset, and RequireConfigured names what is missing.
func TestUnsetRequiredSettings(t *testing.T) {
	p := validParams()
	require.NoError(t, p.RequireConfigured())

	noBond := validParams()
	noBond.ChallengeBond = sdk.Coin{}
	require.NoError(t, noBond.Validate())
	require.False(t, noBond.Configured())
	require.ErrorIs(t, noBond.RequireConfigured(), types.ErrInvalidParams)
	require.ErrorContains(t, noBond.RequireConfigured(), "challenge_bond must be set")

	// A zero amount with no denom reads back from the store as the empty coin.
	zeroBond := validParams()
	zeroBond.ChallengeBond = sdk.Coin{Amount: math.ZeroInt()}
	require.NoError(t, zeroBond.Validate())
	require.False(t, zeroBond.Configured())

	noDenom := validParams()
	noDenom.RewardDenom = ""
	require.NoError(t, noDenom.Validate())
	require.False(t, noDenom.Configured())
	require.ErrorContains(t, noDenom.RequireConfigured(), "reward_denom must be set")

	require.ErrorContains(t, types.DefaultParams().RequireConfigured(), "challenge_bond and reward_denom must be set")
}

// TestVoterGroupRule is the voter-group rule (D-121): at least one group
// enabled, and at least one enabled group's threshold above 0.5. It fails
// with ErrInvalidVoterGroups, checked before the per-group ranges, so a
// threshold of 0.5 or below on every enabled group is reported as the rule.
func TestVoterGroupRule(t *testing.T) {
	off := func() types.Params {
		p := validParams()
		p.LicenseGroup.Enabled = false
		p.ValidatorGroup.Enabled = false
		p.TrustedGroup.Enabled = false
		p.StakeholderGroup.Enabled = false
		return p
	}
	require.ErrorIs(t, off().Validate(), types.ErrInvalidVoterGroups, "no group enabled")
	require.ErrorIs(t, types.ValidateVoterGroups(off()), types.ErrInvalidVoterGroups)

	// Every enabled threshold at or below 0.5.
	p := off()
	p.LicenseGroup = types.VoterGroup{Enabled: true, Threshold: dec("0.5")}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups, "only enabled threshold is 0.5")
	p.ValidatorGroup = types.VoterGroup{Enabled: true, Threshold: dec("0.4")}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups, "two enabled, neither above 0.5")
	p = off()
	p.LicenseGroup = types.VoterGroup{Enabled: true}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups, "enabled with no threshold")
	// A disabled group's threshold does not count.
	p = off()
	p.LicenseGroup = types.VoterGroup{Enabled: true, Threshold: dec("0.5")}
	p.ValidatorGroup = types.VoterGroup{Enabled: false, Threshold: dec("0.9")}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups, "the threshold above 0.5 is on a disabled group")

	// Any single group enabled above 0.5 satisfies it.
	p = off()
	p.LicenseGroup.Enabled = true
	require.NoError(t, p.Validate(), "license only")
	p = off()
	p.ValidatorGroup.Enabled = true
	require.NoError(t, p.Validate(), "validator only")
	p = off()
	p.TrustedGroup = types.TrustedGroup{Enabled: true, Threshold: dec("1")}
	require.NoError(t, p.Validate(), "trusted only, even with no members")

	// One enabled group above 0.5 satisfies the rule; another enabled group
	// out of range is then a range error, not a voter-group error.
	p = validParams()
	p.ValidatorGroup.Threshold = dec("0.5")
	require.NoError(t, types.ValidateVoterGroups(p))
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams)
}

func TestEmissionSettingRanges(t *testing.T) {
	e := types.DefaultEmissionSettings()
	require.NoError(t, e.Validate())
	// base_decimals: 0 to MaxBaseDecimals.
	for _, bd := range []uint32{0, 6, 18, types.MaxBaseDecimals} {
		e.BaseDecimals = bd
		require.NoError(t, e.Validate())
	}
	for _, bd := range []uint32{types.MaxBaseDecimals + 1, 255, 4_000_000_000} {
		e.BaseDecimals = bd
		require.ErrorIs(t, e.Validate(), types.ErrInvalidEmissionSettings, "base_decimals %d", bd)
	}
	e.BaseDecimals = 18
	e.EmittedBefore = math.NewInt(-1)
	require.ErrorIs(t, e.Validate(), types.ErrInvalidEmissionSettings)
	e.EmittedBefore = math.NewInt(100)
	capv := math.NewInt(150)
	e.SupplyCap = &capv
	require.NoError(t, e.ValidateAgainst(math.NewInt(50)), "cap equal to emitted_before + minted_total")
	require.ErrorIs(t, e.ValidateAgainst(math.NewInt(51)), types.ErrInvalidEmissionSettings)
	neg := math.NewInt(-1)
	e.SupplyCap = &neg
	require.ErrorIs(t, e.Validate(), types.ErrInvalidEmissionSettings)
}

func TestActions(t *testing.T) {
	require.Len(t, types.ValidActions, 11)
	require.Len(t, types.ScopedActions, 9)
	require.Len(t, types.UnscopedActions, 2)
	spec := types.Spec(func(_ context.Context, _ string) (bool, error) { return true, nil })
	require.NoError(t, spec.Validate())
	require.True(t, spec.IsUnscoped(types.ActionWalletHold))
	require.False(t, spec.IsUnscoped(types.ActionDistributionReset))
}
