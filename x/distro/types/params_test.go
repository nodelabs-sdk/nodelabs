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

func valoper(b byte) string { return sdk.ValAddress(make20(b)).String() }
func make20(b byte) []byte {
	out := make([]byte, 20)
	out[19] = b
	return out
}

func TestDefaultParams(t *testing.T) {
	require.NoError(t, validParams().Validate())
	// challenge_bond and reward_denom have no default (Plan §7). Left unset,
	// the params are valid but the module is not configured.
	require.NoError(t, types.DefaultParams().Validate())
	require.False(t, types.DefaultParams().Configured())
	require.True(t, validParams().Configured())
	require.Equal(t, "", types.DefaultParams().Owner, "owner empty by default (D-225)")
	require.Len(t, types.UintSettings, 20)
}

// TestUintSettingRanges covers each fixed-range setting at both bounds and
// one step outside each.
func TestUintSettingRanges(t *testing.T) {
	for _, r := range types.UintSettings {
		set := func(v uint32) types.Params {
			p := validParams()
			// Keep the two dependent rules satisfiable while testing the bounds.
			p.MinResumeWindowHours = 0
			p.VoteDailyBackstop = 1000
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
		"catchup_interval_hours": &p.CatchupIntervalHours, "tally_interval_minutes": &p.TallyIntervalMinutes,
		"challenge_period_hours": &p.ChallengePeriodHours, "max_challenge_extend_hours": &p.MaxChallengeExtendHours,
		"max_resume_delay_hours": &p.MaxResumeDelayHours, "max_voting_agents": &p.MaxVotingAgents,
		"grant_daily_quota": &p.GrantDailyQuota, "vote_limit_per_round": &p.VoteLimitPerRound,
		"max_open_challenges": &p.MaxOpenChallenges, "max_challenges_per_challenger": &p.MaxChallengesPerChallenger,
		"max_evidence_summary_bytes": &p.MaxEvidenceSummaryBytes, "max_evidence_additions": &p.MaxEvidenceAdditions,
		"max_reason_bytes": &p.MaxReasonBytes, "self_claim_daily_quota": &p.SelfClaimDailyQuota,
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

	// vote_daily_backstop >= vote_limit_per_round, no upper bound given.
	p = validParams()
	p.VoteDailyBackstop = p.VoteLimitPerRound
	require.NoError(t, p.Validate())
	p.VoteDailyBackstop = p.VoteLimitPerRound - 1
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams)
	p.VoteDailyBackstop = 4_000_000_000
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
				p.TrustedValidatorGroup = types.TrustedValidatorGroup{Enabled: enabled, Threshold: d, Validators: []string{valoper(1)}}
			case "stakeholder":
				p.StakeholderGroup = types.VoterGroup{Enabled: enabled, Threshold: d}
			}
			return p
		}
		enabled := g != "stakeholder"
		if enabled {
			require.NoError(t, set(true, "0.500000000000000001").Validate(), g)
			require.NoError(t, set(true, "1").Validate(), g)
			require.ErrorIs(t, set(true, "").Validate(), types.ErrInvalidParams, g+" enabled without threshold")
		}
		require.ErrorIs(t, set(enabled, "0.5").Validate(), types.ErrInvalidParams, g+" 0.5")
		require.ErrorIs(t, set(enabled, "1.000000000000000001").Validate(), types.ErrInvalidParams, g+" over 1")
		require.ErrorIs(t, set(false, "0.4").Validate(), types.ErrInvalidParams, g+" disabled but out of range")
		require.NoError(t, set(false, "").Validate(), g+" disabled, no threshold")
	}
	// The stakeholder group cannot be enabled (DV2.R14).
	p := validParams()
	p.StakeholderGroup = types.VoterGroup{Enabled: true, Threshold: dec("0.7")}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams)
}

func TestTrustedValidators(t *testing.T) {
	p := validParams()
	p.TrustedValidatorGroup = types.TrustedValidatorGroup{Enabled: true, Threshold: dec("1"), Validators: nil}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, "enabled and empty")
	p.TrustedValidatorGroup.Validators = []string{valoper(1), valoper(2)}
	require.NoError(t, p.Validate())
	p.TrustedValidatorGroup.Validators = []string{valoper(1), valoper(1)}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, "duplicate")
	p.TrustedValidatorGroup.Validators = []string{sdk.AccAddress(make20(1)).String()}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, "account address, not valoper")

	// The list is bounded, enabled or not.
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			b := make20(0)
			b[18], b[19] = byte(i>>8), byte(i)
			out[i] = sdk.ValAddress(b).String()
		}
		return out
	}
	p.TrustedValidatorGroup.Validators = many(types.MaxTrustedValidators)
	require.NoError(t, p.Validate())
	p.TrustedValidatorGroup.Validators = many(types.MaxTrustedValidators + 1)
	require.ErrorIs(t, p.Validate(), types.ErrInvalidParams)
	p.TrustedValidatorGroup.Enabled = false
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
		"no voter group enabled": func(p *types.Params) {
			p.LicenseGroup.Enabled = false
			p.ValidatorGroup.Enabled = false
			p.TrustedValidatorGroup.Enabled = false
		},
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

// TestAtLeastOneVoterGroup: any single enabled group is enough, none is not.
func TestAtLeastOneVoterGroup(t *testing.T) {
	off := func() types.Params {
		p := validParams()
		p.LicenseGroup.Enabled = false
		p.ValidatorGroup.Enabled = false
		p.TrustedValidatorGroup.Enabled = false
		return p
	}
	require.ErrorIs(t, off().Validate(), types.ErrInvalidParams)

	p := off()
	p.LicenseGroup.Enabled = true
	require.NoError(t, p.Validate(), "license only")

	p = off()
	p.ValidatorGroup.Enabled = true
	require.NoError(t, p.Validate(), "validator only")

	p = off()
	p.TrustedValidatorGroup = types.TrustedValidatorGroup{Enabled: true, Threshold: dec("1"), Validators: []string{valoper(1)}}
	require.NoError(t, p.Validate(), "trusted only")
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
	require.Len(t, types.ValidActions, 15)
	require.Len(t, types.ScopedActions, 11)
	require.Len(t, types.UnscopedActions, 4)
	spec := types.Spec(func(_ context.Context, _ string) (bool, error) { return true, nil })
	require.NoError(t, spec.Validate())
	require.True(t, spec.IsUnscoped(types.ActionWalletHold))
	require.False(t, spec.IsUnscoped(types.ActionDistributionReset))
}
