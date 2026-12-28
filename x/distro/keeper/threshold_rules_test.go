package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// An enabled voter group whose threshold is outside (0.5, 1], 0 included,
// or a disabled group whose threshold is not 0, is refused when the keeper
// is built (D-155, D-156, D-178): the groups are coded configuration, so a
// node never starts with them. A valid change applies from the next tally.
func TestGroupThresholdsRefusedInCode(t *testing.T) {
	cases := map[string]func(*types.VoterGroups){
		"enabled, no threshold": func(g *types.VoterGroups) { g.Validator.Threshold = math.LegacyDec{} },
		"enabled at 0":          func(g *types.VoterGroups) { g.Validator.Threshold = math.LegacyZeroDec() },
		"enabled at 0.3":        func(g *types.VoterGroups) { g.Validator.Threshold = math.LegacyMustNewDecFromStr("0.3") },
		"enabled at 0.5":        func(g *types.VoterGroups) { g.Validator.Threshold = math.LegacyMustNewDecFromStr("0.5") },
		"enabled at 1.5":        func(g *types.VoterGroups) { g.Validator.Threshold = math.LegacyMustNewDecFromStr("1.5") },
		"disabled at 1": func(g *types.VoterGroups) {
			g.TrustedOperator = &types.VoterGroup{Enabled: false, Threshold: math.LegacyOneDec()}
		},
		"license on, no weights": func(g *types.VoterGroups) { g.License.Weights = nil },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			tf := newTallyFixture(t)
			require.Panics(t, func() { tf.groups(t, change) })
			err := tf.Config.Validate()
			require.ErrorIs(t, err, types.ErrInvalidConfig)
			require.ErrorContains(t, err, "voting.groups.")
		})
	}

	// A valid change applies from the next tally.
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	tf.groups(t, func(g *types.VoterGroups) { g.Validator.Threshold = math.LegacyOneDec() })
	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.True(t, rec.Approved)
	require.True(t, rec.GroupsValid)
	require.Equal(t, "1.000000000000000000", rec.Groups.Validator.Threshold.String())
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
}

// RootMeetsGroups never lets an enabled group with a threshold outside
// (0.5, 1] through, whatever the totals, and ignores a disabled group's
// threshold (D-155). The rule stays as a guard for recorded tallies.
func TestRootMeetsGroupsThresholdRange(t *testing.T) {
	rt := types.RootTally{LicenseWeight: math.LegacyNewDec(10), ValidatorPower: math.NewInt(10), Stake: math.ZeroInt()}
	eligible := types.EligibleTotals{LicenseWeight: math.LegacyNewDec(10), ValidatorPower: math.NewInt(10), Stake: math.ZeroInt()}
	groups := func(th math.LegacyDec) types.VoterGroups {
		return types.VoterGroups{
			License:         &types.LicenseVoterGroup{Enabled: true, Threshold: keepertest.TestThreshold},
			Validator:       &types.VoterGroup{Enabled: true, Threshold: th},
			Stakeholder:     &types.VoterGroup{},
			TrustedOperator: &types.VoterGroup{},
		}
	}
	require.True(t, types.RootMeetsGroups(rt, eligible, groups(math.LegacyOneDec())))
	require.True(t, types.RootMeetsGroups(rt, eligible, groups(math.LegacyMustNewDecFromStr("0.51"))))
	for _, th := range []math.LegacyDec{{}, math.LegacyZeroDec(), math.LegacyMustNewDecFromStr("0.1"),
		math.LegacyMustNewDecFromStr("0.5"), math.LegacyMustNewDecFromStr("1.000000000000000001")} {
		require.False(t, types.RootMeetsGroups(rt, eligible, groups(th)), "%v", th)
	}
	disabled := groups(math.LegacyOneDec())
	disabled.TrustedOperator = &types.VoterGroup{Enabled: false, Threshold: math.LegacyMustNewDecFromStr("0.3")}
	require.True(t, types.RootMeetsGroups(rt, eligible, disabled))
	// A record missing a group meets nothing (D-202).
	undefined := groups(math.LegacyOneDec())
	undefined.Stakeholder = nil
	require.False(t, types.RootMeetsGroups(rt, eligible, undefined))

	// The license group compares exactly: 6.669999999999999999 of 10 is
	// short of 0.667; 6.67 meets it.
	rt.LicenseWeight = math.LegacyMustNewDecFromStr("6.669999999999999999")
	require.False(t, types.RootMeetsGroups(rt, eligible, groups(math.LegacyOneDec())))
	rt.LicenseWeight = math.LegacyMustNewDecFromStr("6.67")
	require.True(t, types.RootMeetsGroups(rt, eligible, groups(math.LegacyOneDec())))
}
