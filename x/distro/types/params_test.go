package types_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func validParams() types.Params {
	p := types.DefaultParams()
	p.Challenges.Bond = sdk.NewInt64Coin("stake", 1000)
	return p
}

func acc(b byte) string { return sdk.AccAddress(make20(b)).String() }
func make20(b byte) []byte {
	out := make([]byte, 20)
	out[19] = b
	return out
}

// TestDefaultParams: the defaults are the Technical reference's, with the
// challenge bond unset, and valid.
func TestDefaultParams(t *testing.T) {
	p := types.DefaultParams()
	require.NoError(t, p.Validate())
	require.NoError(t, validParams().Validate())
	require.True(t, p.ChallengeBondUnset())
	require.False(t, validParams().ChallengeBondUnset())
	require.Equal(t, "", p.Owner, "owner empty by default")
	require.Equal(t, 72*time.Hour, p.Approval.VotingPeriod)
	require.Equal(t, 12*time.Hour, p.Approval.MinInterval)
	require.Equal(t, time.Hour, p.Approval.TallyInterval)
	require.Equal(t, 72*time.Hour, p.Finalization.ChallengePeriod)
	require.Equal(t, 12*time.Hour, p.Finalization.MinInterval)
	require.Equal(t, types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL, p.Challenges.Slashing.Destination)
	require.Equal(t, types.VotingAgentParams{MaxPerOperator: 5, MaxChangesPerDay: 10, MaxVotesPerRound: 5}, p.Voting.Agents)
	g := p.Voting.Groups
	require.True(t, g.License.Enabled && g.Validator.Enabled)
	require.False(t, g.Stakeholder.Enabled || g.Trusted.Enabled)
	require.Equal(t, "0.667000000000000000", g.License.Threshold.String())
	require.Equal(t, "0.667000000000000000", g.Validator.Threshold.String())
	// Disabled by default, so 0 (D-156).
	require.True(t, g.Stakeholder.Threshold.IsZero())
	require.True(t, g.Trusted.Threshold.IsZero())
	require.Len(t, types.ParamUints(), 3)
	require.Len(t, types.ParamDurations(), 5)
}

// TestUintParamRanges covers each uint32 parameter at both bounds and one
// step outside each.
func TestUintParamRanges(t *testing.T) {
	want := map[string][2]uint32{
		"voting.agents.max_per_operator":    {1, 50},
		"voting.agents.max_changes_per_day": {1, 1000},
		"voting.agents.max_votes_per_round": {1, 1000},
	}
	for _, r := range types.ParamUints() {
		require.Equal(t, want[r.Name()], [2]uint32{r.Min(), r.Max()}, r.Name())
		set := func(v uint32) types.Params {
			p := validParams()
			setUint(&p, r.Name(), v)
			require.Equal(t, v, r.Get(p), r.Name())
			return p
		}
		require.NoError(t, set(r.Min()).Validate(), "%s min", r.Name())
		require.NoError(t, set(r.Max()).Validate(), "%s max", r.Name())
		require.ErrorIs(t, set(r.Max()+1).Validate(), types.ErrInvalidParams, "%s max+1", r.Name())
		require.ErrorContains(t, set(r.Max()+1).Validate(), r.Name())
		require.ErrorIs(t, set(r.Min()-1).Validate(), types.ErrInvalidParams, "%s min-1", r.Name())
	}
}

func setUint(p *types.Params, name string, v uint32) {
	m := map[string]*uint32{
		"voting.agents.max_per_operator":    &p.Voting.Agents.MaxPerOperator,
		"voting.agents.max_changes_per_day": &p.Voting.Agents.MaxChangesPerDay,
		"voting.agents.max_votes_per_round": &p.Voting.Agents.MaxVotesPerRound,
	}
	ptr, ok := m[name]
	if !ok {
		panic("unknown parameter " + name)
	}
	*ptr = v
}

// TestDurationParamRanges covers each duration parameter at both bounds,
// one minute outside each, and a value that is not whole minutes.
func TestDurationParamRanges(t *testing.T) {
	want := map[string][2]time.Duration{
		"approval.voting_period":        {time.Hour, 30 * 24 * time.Hour},
		"approval.min_interval":         {0, 7 * 24 * time.Hour},
		"approval.tally_interval":       {time.Minute, 24 * time.Hour},
		"finalization.challenge_period": {0, 30 * 24 * time.Hour},
		"finalization.min_interval":     {0, 7 * 24 * time.Hour},
	}
	for _, r := range types.ParamDurations() {
		require.Equal(t, want[r.Name()], [2]time.Duration{r.Min(), r.Max()}, r.Name())
		set := func(v time.Duration) types.Params {
			p := validParams()
			setDuration(&p, r.Name(), v)
			require.Equal(t, v, r.Get(p), r.Name())
			return p
		}
		require.NoError(t, set(r.Min()).Validate(), "%s min", r.Name())
		require.NoError(t, set(r.Max()).Validate(), "%s max", r.Name())
		require.ErrorIs(t, set(r.Max()+time.Minute).Validate(), types.ErrInvalidParams, "%s max+1m", r.Name())
		require.ErrorContains(t, set(r.Max()+time.Minute).Validate(), r.Name())
		if r.Min() > 0 {
			require.ErrorIs(t, set(r.Min()-time.Minute).Validate(), types.ErrInvalidParams, "%s min-1m", r.Name())
		} else {
			require.ErrorIs(t, set(-time.Minute).Validate(), types.ErrInvalidParams, "%s negative", r.Name())
		}
		require.ErrorIs(t, set(r.Min()+time.Minute+time.Second).Validate(), types.ErrInvalidParams, "%s not whole minutes", r.Name())
	}
}

// TestTallyIntervalBounds checks approval.tally_interval's range of 1 minute
// to 24 hours, in whole minutes.
func TestTallyIntervalBounds(t *testing.T) {
	for _, c := range []struct {
		v  time.Duration
		ok bool
	}{
		{0, false},
		{30 * time.Second, false},
		{time.Minute, true},
		{24 * time.Hour, true},
		{24*time.Hour + time.Minute, false},
	} {
		p := validParams()
		p.Approval.TallyInterval = c.v
		if c.ok {
			require.NoError(t, p.Validate(), c.v.String())
		} else {
			require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, c.v.String())
		}
	}
}

func setDuration(p *types.Params, name string, v time.Duration) {
	m := map[string]*time.Duration{
		"approval.voting_period":        &p.Approval.VotingPeriod,
		"approval.min_interval":         &p.Approval.MinInterval,
		"approval.tally_interval":       &p.Approval.TallyInterval,
		"finalization.challenge_period": &p.Finalization.ChallengePeriod,
		"finalization.min_interval":     &p.Finalization.MinInterval,
	}
	ptr, ok := m[name]
	if !ok {
		panic("unknown parameter " + name)
	}
	*ptr = v
}

func groupPtr(p *types.Params, name string) *types.VoterGroup {
	switch name {
	case "license":
		return &p.Voting.Groups.License
	case "validator":
		return &p.Voting.Groups.Validator
	case "stakeholder":
		return &p.Voting.Groups.Stakeholder
	case "trusted":
		return &p.Voting.Groups.Trusted
	}
	panic("unknown group " + name)
}

// TestGroupThresholds: an enabled group's threshold is in (0.5, 1], a
// disabled group's is 0, nil or zero (D-156). Every failure is
// ErrInvalidVoterGroups and names the group.
func TestGroupThresholds(t *testing.T) {
	for _, g := range []string{"license", "validator", "trusted", "stakeholder"} {
		set := func(enabled bool, th string) types.Params {
			p := validParams()
			var d math.LegacyDec
			if th != "" {
				d = dec(th)
			}
			*groupPtr(&p, g) = types.VoterGroup{Enabled: enabled, Threshold: d}
			return p
		}
		require.NoError(t, set(true, "0.500000000000000001").Validate(), g)
		require.NoError(t, set(true, "1").Validate(), g)
		require.NoError(t, set(true, "0.51").Validate(), g)
		require.NoError(t, set(true, "0.75").Validate(), g)
		require.ErrorIs(t, set(true, "").Validate(), types.ErrInvalidVoterGroups, g+" enabled without threshold")
		require.ErrorIs(t, set(true, "0").Validate(), types.ErrInvalidVoterGroups, g+" enabled at 0")
		require.ErrorIs(t, set(true, "0.5").Validate(), types.ErrInvalidVoterGroups, g+" 0.5")
		require.ErrorContains(t, set(true, "0.5").Validate(), "voting.groups."+g+".threshold")
		require.ErrorIs(t, set(true, "1.000000000000000001").Validate(), types.ErrInvalidVoterGroups, g+" over 1")
		// Disabled: only 0.
		require.NoError(t, set(false, "").Validate(), g+" disabled, nil threshold")
		require.NoError(t, set(false, "0").Validate(), g+" disabled, zero threshold")
		for _, th := range []string{"0.4", "0.667", "1", "0.000000000000000001", "2"} {
			err := set(false, th).Validate()
			require.ErrorIs(t, err, types.ErrInvalidVoterGroups, g+" disabled at "+th)
			require.ErrorContains(t, err, "voting.groups."+g+" is disabled", g)
		}
	}
	// The stakeholder group alone satisfies the voter-group rule (D-121,
	// D-122).
	p := validParams()
	p.Voting.Groups.License = types.VoterGroup{}
	p.Voting.Groups.Validator = types.VoterGroup{}
	p.Voting.Groups.Stakeholder = types.VoterGroup{Enabled: true, Threshold: dec("0.7")}
	require.NoError(t, p.Validate())

	// Enabling a group needs its threshold in the same change; disabling one
	// needs it cleared in the same change.
	p = validParams()
	p.Voting.Groups.Trusted.Enabled = true
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups, "enabled without choosing a threshold")
	p.Voting.Groups.Trusted.Threshold = dec("0.75")
	require.NoError(t, p.Validate())
	p.Voting.Groups.Trusted.Enabled = false
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups, "disabled without clearing the threshold")
	p.Voting.Groups.Trusted.Threshold = math.LegacyZeroDec()
	require.NoError(t, p.Validate())

	require.True(t, types.ThresholdInRange(dec("0.51")))
	require.True(t, types.ThresholdInRange(dec("1")))
	for _, th := range []string{"0", "0.5", "1.000000000000000001", "-1"} {
		require.False(t, types.ThresholdInRange(dec(th)), th)
	}
	require.False(t, types.ThresholdInRange(math.LegacyDec{}))
}

// TestValidateTrustedMembers: trusted members are canonical account
// addresses, none repeated, with no upper limit.
func TestValidateTrustedMembers(t *testing.T) {
	require.NoError(t, types.ValidateTrustedMembers(nil))
	require.NoError(t, types.ValidateTrustedMembers([]string{acc(1), acc(2)}))
	require.ErrorIs(t, types.ValidateTrustedMembers([]string{acc(1), acc(1)}), types.ErrInvalidAddress, "duplicate")
	require.ErrorIs(t, types.ValidateTrustedMembers([]string{sdk.ValAddress(make20(1)).String()}), types.ErrInvalidAddress,
		"validator operator address, not an account")
	require.ErrorIs(t, types.ValidateTrustedMembers([]string{"nope"}), types.ErrInvalidAddress, "not an address")
	many := make([]string, 300)
	for i := range many {
		b := make20(0)
		b[18], b[19] = byte(i>>8), byte(i)
		many[i] = sdk.AccAddress(b).String()
	}
	require.NoError(t, types.ValidateTrustedMembers(many), "no upper limit")
}

func TestOtherParams(t *testing.T) {
	cases := map[string]func(*types.Params){
		"owner not an address": func(p *types.Params) { p.Owner = "nope" },
		"challenge bond zero":  func(p *types.Params) { p.Challenges.Bond = sdk.NewInt64Coin("stake", 0) },
		"challenge bond amount without denom": func(p *types.Params) {
			p.Challenges.Bond = sdk.Coin{Amount: math.NewInt(5)}
		},
		"challenge bond bad denom": func(p *types.Params) {
			p.Challenges.Bond = sdk.Coin{Denom: "1x", Amount: math.NewInt(5)}
		},
		"slashing destination unspecified": func(p *types.Params) {
			p.Challenges.Slashing.Destination = types.SlashDestination_SLASH_DESTINATION_UNSPECIFIED
		},
		"recipient with burn": func(p *types.Params) {
			p.Challenges.Slashing = types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_BURN, Recipient: acc(1)}
		},
		"recipient destination without recipient": func(p *types.Params) {
			p.Challenges.Slashing = types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT}
		},
		"recipient not an address": func(p *types.Params) {
			p.Challenges.Slashing = types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: "nope"}
		},
	}
	for name, mutate := range cases {
		p := validParams()
		mutate(&p)
		require.ErrorIs(t, p.Validate(), types.ErrInvalidParams, name)
	}
	p := validParams()
	p.Owner = acc(9)
	require.NoError(t, p.Validate())
	p.Challenges.Slashing = types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_BURN}
	require.NoError(t, p.Validate())
	p.Challenges.Slashing = types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: acc(3)}
	require.NoError(t, p.Validate())
}

// TestUnsetChallengeBond: the bond may be unset, the empty coin or a zero
// amount with no denom, which is how the empty coin reads back.
func TestUnsetChallengeBond(t *testing.T) {
	p := validParams()
	p.Challenges.Bond = sdk.Coin{}
	require.NoError(t, p.Validate())
	require.True(t, p.ChallengeBondUnset())
	p.Challenges.Bond = sdk.Coin{Amount: math.ZeroInt()}
	require.NoError(t, p.Validate())
	require.True(t, p.ChallengeBondUnset())
}

// TestVoterGroupRule is the voter-group rule (D-121): at least one group
// enabled, and at least one enabled group's threshold above 0.5. It fails
// with ErrInvalidVoterGroups, checked before the per-group ranges, so a
// threshold of 0.5 or below on every enabled group is reported as the rule.
func TestVoterGroupRule(t *testing.T) {
	off := func() types.Params {
		p := validParams()
		p.Voting.Groups = types.VoterGroups{}
		return p
	}
	require.ErrorIs(t, off().Validate(), types.ErrInvalidVoterGroups, "no group enabled")
	require.ErrorIs(t, types.ValidateVoterGroups(off().Voting.Groups), types.ErrInvalidVoterGroups)
	require.ErrorContains(t, off().Validate(), "no voter group is enabled")

	// Every enabled threshold at or below 0.5.
	p := off()
	p.Voting.Groups.License = types.VoterGroup{Enabled: true, Threshold: dec("0.5")}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups, "only enabled threshold is 0.5")
	p.Voting.Groups.Validator = types.VoterGroup{Enabled: true, Threshold: dec("0.4")}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups, "two enabled, neither above 0.5")
	p = off()
	p.Voting.Groups.License = types.VoterGroup{Enabled: true}
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups, "enabled with no threshold")
	// A disabled group's threshold does not count toward the rule (and is
	// itself invalid unless 0, D-156).
	p = off()
	p.Voting.Groups.License = types.VoterGroup{Enabled: true, Threshold: dec("0.5")}
	p.Voting.Groups.Validator = types.VoterGroup{Enabled: false, Threshold: dec("0.9")}
	require.ErrorIs(t, types.ValidateVoterGroups(p.Voting.Groups), types.ErrInvalidVoterGroups, "the threshold above 0.5 is on a disabled group")
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups)

	// Any single group enabled above 0.5 satisfies it, the others disabled
	// at 0.
	for _, g := range []string{"license", "validator", "stakeholder", "trusted"} {
		p = validParams()
		p.Voting.Groups = types.VoterGroups{}
		*groupPtr(&p, g) = types.VoterGroup{Enabled: true, Threshold: dec("0.667")}
		require.NoError(t, p.Validate(), g+" only")
	}

	// One enabled group above 0.5 satisfies the rule; another enabled group
	// out of range then fails its own threshold check, also
	// ErrInvalidVoterGroups (D-156).
	p = validParams()
	p.Voting.Groups.Validator.Threshold = dec("0.5")
	require.NoError(t, types.ValidateVoterGroups(p.Voting.Groups))
	require.ErrorIs(t, p.Validate(), types.ErrInvalidVoterGroups)
	require.ErrorContains(t, p.Validate(), "voting.groups.validator.threshold")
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
	require.Len(t, types.ValidActions, 13)
	require.Len(t, types.ScopedActions, 9)
	require.Equal(t, []string{"wallet.hold", "wallet.release", "trusted.add", "trusted.remove"}, types.UnscopedActions)
	spec := types.Spec(func(_ context.Context, _ string) (bool, error) { return true, nil })
	require.NoError(t, spec.Validate())
	require.True(t, spec.IsUnscoped(types.ActionWalletHold))
	require.True(t, spec.IsUnscoped(types.ActionTrustedAdd))
	require.True(t, spec.IsUnscoped(types.ActionTrustedRemove))
	require.False(t, spec.IsUnscoped(types.ActionDistributionReset))
}
