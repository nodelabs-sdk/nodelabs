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
	require.Equal(t, []string{"wallet.hold", "wallet.release", "trusted.operators.add", "trusted.operators.remove"}, types.UnscopedActions)
	spec := types.Spec(func(_ context.Context, _ string) (bool, error) { return true, nil })
	require.NoError(t, spec.Validate())
	require.True(t, spec.IsUnscoped(types.ActionWalletHold))
	require.True(t, spec.IsUnscoped(types.ActionTrustedAdd))
	require.True(t, spec.IsUnscoped(types.ActionTrustedRemove))
	require.False(t, spec.IsUnscoped(types.ActionDistributionReset))
}
