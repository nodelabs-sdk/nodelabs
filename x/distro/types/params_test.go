package types_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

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
	require.Equal(t, time.Duration(0), p.Finalization.MinChallengeWindow, "off by default")
	require.Equal(t, types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL, p.Challenges.Slashing.Destination)
	require.Equal(t, types.VotingAgentParams{MaxPerOperator: 5, MaxChangesPerDay: 5, MaxVotesPerRound: 5}, p.Voting.Agents)
	require.Len(t, types.ParamUints(), 3)
	require.Len(t, types.ParamDurations(), 6)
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
		// Also at least voting_period + challenge_period when not 0
		// (TestMinChallengeWindowParam).
		"finalization.min_challenge_window": {0, 60 * 24 * time.Hour},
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

// TestMinChallengeWindowParam: finalization.min_challenge_window is 0 (off)
// or from approval.voting_period + finalization.challenge_period up to 60
// days, checked on the whole parameter set, so a change to either period
// that leaves the window too short is refused as well. Every refusal is
// ErrInvalidParams naming the parameter (D-201).
func TestMinChallengeWindowParam(t *testing.T) {
	set := func(vp, cp, w time.Duration) error {
		p := validParams()
		p.Approval.VotingPeriod, p.Finalization.ChallengePeriod, p.Finalization.MinChallengeWindow = vp, cp, w
		return p.Validate()
	}
	day := 24 * time.Hour
	require.NoError(t, set(72*time.Hour, 72*time.Hour, 0), "off")
	require.NoError(t, set(72*time.Hour, 72*time.Hour, 6*day), "exactly the two periods")
	require.NoError(t, set(72*time.Hour, 72*time.Hour, 60*day), "the most")
	require.NoError(t, set(30*day, 30*day, 60*day), "both periods at their most")
	require.NoError(t, set(time.Hour, 0, time.Hour), "the least periods")
	for name, err := range map[string]error{
		"a minute short":          set(72*time.Hour, 72*time.Hour, 6*day-time.Minute),
		"one minute":              set(72*time.Hour, 72*time.Hour, time.Minute),
		"over 60 days":            set(72*time.Hour, 72*time.Hour, 60*day+time.Minute),
		"negative":                set(72*time.Hour, 72*time.Hour, -time.Minute),
		"not whole minutes":       set(72*time.Hour, 72*time.Hour, 6*day+time.Second),
		"voting period raised":    set(72*time.Hour+time.Minute, 72*time.Hour, 6*day),
		"challenge period raised": set(72*time.Hour, 72*time.Hour+time.Minute, 6*day),
	} {
		require.ErrorIs(t, err, types.ErrInvalidParams, name)
		require.ErrorContains(t, err, "finalization.min_challenge_window", name)
		require.NotRegexp(t, `\b(D|Q|P|FB)-[0-9]+`, err.Error(), name)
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
		"approval.voting_period":            &p.Approval.VotingPeriod,
		"approval.min_interval":             &p.Approval.MinInterval,
		"approval.tally_interval":           &p.Approval.TallyInterval,
		"finalization.challenge_period":     &p.Finalization.ChallengePeriod,
		"finalization.min_interval":         &p.Finalization.MinInterval,
		"finalization.min_challenge_window": &p.Finalization.MinChallengeWindow,
	}
	ptr, ok := m[name]
	if !ok {
		panic("unknown parameter " + name)
	}
	*ptr = v
}

// TestValidateTrustedOperators: trusted operators are canonical account
// addresses (ErrInvalidAddress), none repeated (ErrInvalidRequest, naming the
// address), with no upper limit. Every address is checked before any repeat.
func TestValidateTrustedOperators(t *testing.T) {
	require.NoError(t, types.ValidateTrustedOperators(nil))
	require.NoError(t, types.ValidateTrustedOperators([]string{acc(1), acc(2)}))
	err := types.ValidateTrustedOperators([]string{acc(1), acc(2), acc(1)})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "repeated")
	require.NotErrorIs(t, err, types.ErrInvalidAddress, "the address itself is valid")
	require.ErrorContains(t, err, acc(1), "the error names the repeated address")
	require.ErrorIs(t, types.ValidateTrustedOperators([]string{acc(1), acc(1), "nope"}), types.ErrInvalidAddress,
		"an invalid address is reported as one, even after a repeat")
	require.ErrorIs(t, types.ValidateTrustedOperators([]string{sdk.ValAddress(make20(1)).String()}), types.ErrInvalidAddress,
		"validator operator address, not an account")
	require.ErrorIs(t, types.ValidateTrustedOperators([]string{"nope"}), types.ErrInvalidAddress, "not an address")
	many := make([]string, 300)
	for i := range many {
		b := make20(0)
		b[18], b[19] = byte(i>>8), byte(i)
		many[i] = sdk.AccAddress(b).String()
	}
	require.NoError(t, types.ValidateTrustedOperators(many), "no upper limit")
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

func TestActions(t *testing.T) {
	// In the order of the Technical reference (7.9). wallet.hold and
	// wallet.release are retired: wallet holds are a network's own code
	// (D-204). distribution.votes.raise_limit is removed (Q-26).
	require.Equal(t, []string{
		"distribution.pause", "distribution.resume", "distribution.reset",
		"challenge.review", "challenge.uphold", "challenge.reject", "challenge.close", "challenge.extend",
		"trusted.operators.add", "trusted.operators.remove",
	}, types.ValidActions)
	// The spec has no scope check: the module's actions take no scope.
	spec := types.Spec()
	require.NoError(t, spec.Validate())
	require.Nil(t, spec.ScopeExists)
	require.Empty(t, spec.Unscoped)
	require.Equal(t, types.ValidActions, spec.Actions)
	for _, a := range []string{"wallet.hold", "wallet.release", "distribution.votes.raise_limit"} {
		require.False(t, spec.HasAction(a), a)
	}
}
