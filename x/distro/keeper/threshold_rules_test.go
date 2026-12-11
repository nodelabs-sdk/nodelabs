package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// An enabled voter group whose stored threshold is outside (0.5, 1], 0
// included, is never met at a tally: it stays enabled and nothing is
// approved (D-155). The tally is recorded with groups_valid false, the
// invariants report the threshold ("every enabled voter group's threshold
// is in (0.5, 1]"), and a valid threshold applies at the next tally. Only a
// faulty upgrade could store such a threshold: the params write is direct.
func TestTallyEnabledGroupInvalidThresholdNeverMet(t *testing.T) {
	for _, th := range []string{"", "0", "0.3", "0.5", "1.5"} {
		t.Run("threshold "+th, func(t *testing.T) {
			tf := newTallyFixture(t)
			a := tf.voterWith(t, 1000, 1000)
			tf.cast(t, a, "R")
			tf.edit(t, func(p *types.Params) {
				var d math.LegacyDec
				if th != "" {
					d = math.LegacyMustNewDecFromStr(th)
				}
				p.Voting.Groups.Validator = types.VoterGroup{Enabled: true, Threshold: d}
			})
			err := tf.Keeper.CheckInvariants(tf.Ctx)
			require.ErrorIs(t, err, types.ErrInvalidVoterGroups)
			require.ErrorContains(t, err, "voting.groups.validator")

			tf.blockAt(t, firstTally)
			rec := tf.record(t, "network", voteDate, 1)
			require.False(t, rec.Approved, "a root with every vote is not approved")
			require.False(t, rec.GroupsValid)
			require.True(t, rec.Groups.ValidatorGroup.Enabled, "the group stays enabled")
			requireRoot(t, tf.rootTally(t, "network", voteDate, 1, rootOf(a, "R")), 1, 1000, 1000, 0, 0)
			// At the group level too: the root has every eligible unit, and
			// still does not meet the group.
			rt := tf.rootTally(t, "network", voteDate, 1, rootOf(a, "R"))
			require.False(t, types.RootMeetsGroups(rt, rec.Eligible(), rec.Groups))

			tf.edit(t, func(p *types.Params) { p.Voting.Groups.Validator.Threshold = types.DefaultValidatorThreshold })
			require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
			tf.blockAt(t, "2026-11-18T01:00:02Z")
			require.True(t, tf.record(t, "network", voteDate, 1).Approved)
			require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
		})
	}
}

// RootMeetsGroups never lets an enabled group with a threshold outside
// (0.5, 1] through, whatever the totals, and ignores a disabled group's
// threshold (D-155).
func TestRootMeetsGroupsThresholdRange(t *testing.T) {
	rt := types.RootTally{LicenseWeight: math.NewInt(10), ValidatorPower: math.NewInt(10), Stake: math.ZeroInt()}
	eligible := types.EligibleTotals{LicenseWeight: math.NewInt(10), ValidatorPower: math.NewInt(10), Stake: math.ZeroInt()}
	groups := func(th math.LegacyDec) types.VoterGroupsInForce {
		return types.VoterGroupsInForce{
			LicenseGroup:   types.VoterGroup{Enabled: true, Threshold: types.DefaultLicenseThreshold},
			ValidatorGroup: types.VoterGroup{Enabled: true, Threshold: th},
		}
	}
	require.True(t, types.RootMeetsGroups(rt, eligible, groups(math.LegacyOneDec())))
	require.True(t, types.RootMeetsGroups(rt, eligible, groups(math.LegacyMustNewDecFromStr("0.51"))))
	for _, th := range []math.LegacyDec{{}, math.LegacyZeroDec(), math.LegacyMustNewDecFromStr("0.1"),
		math.LegacyMustNewDecFromStr("0.5"), math.LegacyMustNewDecFromStr("1.000000000000000001")} {
		require.False(t, types.RootMeetsGroups(rt, eligible, groups(th)), "%v", th)
	}
	disabled := groups(math.LegacyOneDec())
	disabled.TrustedGroup = types.VoterGroup{Enabled: false, Threshold: math.LegacyMustNewDecFromStr("0.3")}
	require.True(t, types.RootMeetsGroups(rt, eligible, disabled))
}

// A disabled group whose stored threshold is not 0 breaks the invariant
// "every disabled voter group's threshold is 0" (D-156), and while it holds
// the parameters in force are invalid, so a tally approves nothing (D-121).
// Clearing it applies at the next tally.
func TestDisabledGroupThresholdInvariant(t *testing.T) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
	tf.edit(t, func(p *types.Params) {
		p.Voting.Groups.Trusted = types.VoterGroup{Enabled: false, Threshold: math.LegacyOneDec()}
	})
	err := tf.Keeper.CheckInvariants(tf.Ctx)
	require.ErrorIs(t, err, types.ErrInvalidVoterGroups)
	require.ErrorContains(t, err, "voting.groups.trusted is disabled")

	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.False(t, rec.Approved)
	require.False(t, rec.GroupsValid)

	// MsgUpdateParams refuses the same settings.
	p, err := tf.Keeper.Params.Get(tf.Ctx)
	require.NoError(t, err)
	_, err = tf.ms.UpdateParams(tf.Ctx, &types.MsgUpdateParams{Authority: tf.Authority, Params: p})
	require.ErrorIs(t, err, types.ErrInvalidVoterGroups)

	tf.edit(t, func(p *types.Params) { p.Voting.Groups.Trusted = types.VoterGroup{} })
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
	tf.blockAt(t, "2026-11-18T01:00:02Z")
	require.True(t, tf.record(t, "network", voteDate, 1).Approved)
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
}
