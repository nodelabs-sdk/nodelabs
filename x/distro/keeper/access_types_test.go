package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Each protected message, for both distribution types, passes the access
// check for an account that holds its action, granted once with no scope,
// and fails with ErrUnauthorized for one that holds every other action. An
// action covers every type (Technical reference 7.9).
func TestProtectedMessagesForEveryType(t *testing.T) {
	f, _, owner := setup(t)
	ms := newMsgServer(f)
	ctx := f.Ctx.WithBlockTime(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC))
	// One challenge per type and status, stored directly: the access check
	// comes after the challenge is read.
	challenge := map[string]map[types.ChallengeStatus]uint64{}
	id := uint64(0)
	for _, typ := range []string{"network", "staking"} {
		challenge[typ] = map[types.ChallengeStatus]uint64{}
		for _, st := range []types.ChallengeStatus{types.ChallengeOpen, types.ChallengeUnderReview} {
			id++
			require.NoError(t, f.Keeper.Challenges.Set(ctx, id, types.Challenge{Id: id, DistributionType: typ,
				Day: day(t, "2026-11-15"), Round: 1, Status: st}))
			challenge[typ][st] = id
		}
	}
	type protected struct {
		action string
		send   func(ctx sdk.Context, signer, typ string) error
	}
	cases := []protected{
		{types.ActionDistributionPause, func(ctx sdk.Context, signer, typ string) error {
			_, err := ms.PauseDistributions(ctx, &types.MsgPauseDistributions{Signer: signer, DistributionType: typ, EffectiveDay: "2026-11-25"})
			return err
		}},
		{types.ActionDistributionResume, func(ctx sdk.Context, signer, typ string) error {
			_, err := ms.ResumeDistributions(ctx, &types.MsgResumeDistributions{Signer: signer, DistributionType: typ, EffectiveDay: "2026-11-25"})
			return err
		}},
		{types.ActionDistributionReset, func(ctx sdk.Context, signer, typ string) error {
			_, err := ms.ResetDistribution(ctx, &types.MsgResetDistribution{Signer: signer, DistributionType: typ, Date: "2026-11-15"})
			return err
		}},
		{types.ActionChallengeReview, func(ctx sdk.Context, signer, typ string) error {
			_, err := ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: signer, ChallengeId: challenge[typ][types.ChallengeOpen]})
			return err
		}},
		{types.ActionChallengeUphold, func(ctx sdk.Context, signer, typ string) error {
			_, err := ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: signer, ChallengeId: challenge[typ][types.ChallengeUnderReview], ResolutionSummary: "ruled"})
			return err
		}},
		{types.ActionChallengeReject, func(ctx sdk.Context, signer, typ string) error {
			_, err := ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: signer, ChallengeId: challenge[typ][types.ChallengeUnderReview], ResolutionSummary: "ruled"})
			return err
		}},
		{types.ActionChallengeClose, func(ctx sdk.Context, signer, typ string) error {
			_, err := ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: signer, ChallengeId: challenge[typ][types.ChallengeUnderReview], ResolutionSummary: "ruled"})
			return err
		}},
		{types.ActionChallengeExtend, func(ctx sdk.Context, signer, typ string) error {
			_, err := ms.ExtendChallengePeriod(ctx, &types.MsgExtendChallengePeriod{Signer: signer, DistributionType: typ, Date: "2026-11-15",
				MinChallengePeriodRemaining: time.Hour})
			return err
		}},
	}
	require.Len(t, cases, len(types.ValidActions)-2, "every action but the trusted group's, tested below")
	for _, c := range cases {
		holder, other := sample.AccAddress(), sample.AccAddress()
		_, err := ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: owner, Grantee: holder, Grants: []accesstypes.ActionScopes{{Action: c.action}}})
		require.NoError(t, err)
		var rest []accesstypes.ActionScopes
		for _, a := range types.ValidActions {
			if a != c.action {
				rest = append(rest, accesstypes.ActionScopes{Action: a})
			}
		}
		_, err = ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: owner, Grantee: other, Grants: rest})
		require.NoError(t, err)
		for _, typ := range []string{"network", "staking"} {
			cctx, _ := ctx.CacheContext()
			err := c.send(cctx, holder, typ)
			require.NotErrorIs(t, err, types.ErrUnauthorized, "%s on %s by its holder: %v", c.action, typ, err)
			cctx, _ = ctx.CacheContext()
			require.ErrorIs(t, c.send(cctx, other, typ), types.ErrUnauthorized, "%s on %s without it", c.action, typ)
		}
	}

	// The trusted group's actions name no type.
	adder, remover, other := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	_, err := ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: owner, Grantee: adder, Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	require.NoError(t, err)
	_, err = ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: owner, Grantee: remover, Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedRemove}}})
	require.NoError(t, err)
	_, err = ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: owner, Grantee: other, Grants: []accesstypes.ActionScopes{{Action: types.ActionDistributionPause}}})
	require.NoError(t, err)
	op := sample.AccAddress()
	_, err = ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: other, Operators: []string{op}})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: adder, Operators: []string{op}})
	require.NoError(t, err)
	_, err = ms.RemoveTrustedOperators(ctx, &types.MsgRemoveTrustedOperators{Signer: adder, Operators: []string{op}})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = ms.RemoveTrustedOperators(ctx, &types.MsgRemoveTrustedOperators{Signer: remover, Operators: []string{op}})
	require.NoError(t, err)
}
