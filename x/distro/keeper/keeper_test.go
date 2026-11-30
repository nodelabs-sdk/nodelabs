package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	modulev2 "github.com/nodelabs-sdk/nodelabs/api/distro/module/v2"
	"github.com/nodelabs-sdk/nodelabs/x/distro"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func validParams() types.Params {
	p := types.DefaultParams()
	p.ChallengeBond = sdk.NewInt64Coin("stake", 1000)
	p.RewardDenom = "atoken"
	return p
}

func distType(id string) types.DistributionType {
	return types.DistributionType{Id: id, StartDay: 20500, Enabled: true, LimitRules: []types.LimitRule{{
		FromDay: 20500, Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr("0.5")},
		Base: types.BaseSchedule{OriginDay: 20500, CycleAmount: math.NewInt(1_000_000), CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2},
	}}}
}

// setup returns a fixture with an owner set and the types network and staking
// registered, as genesis would leave them.
func setup(t *testing.T) (*keepertest.Fixture, types.MsgServer, string) {
	f := keepertest.NewFixture(t)
	owner := sample.AccAddress()
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.Params.Owner = owner
	gs.DistributionTypes = []types.DistributionType{distType("network"), distType("staking")}
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	return f, keeper.NewMsgServerImpl(f.Keeper), owner
}

func TestNoOwnerRejectsEveryGrant(t *testing.T) { // DV2.R2
	f := keepertest.NewFixture(t)
	ms := keeper.NewMsgServerImpl(f.Keeper)
	anyone := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: anyone, Grantee: anyone,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	can, err := f.Keeper.HasAction(f.Ctx, anyone, types.ActionWalletHold, "")
	require.NoError(t, err)
	require.False(t, can)
}

func TestGrantRevokeTransfer(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()

	// Scoped grants list several distribution types (DV2.R3 AC1).
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause, Scopes: []string{"network", "staking"}},
		{Action: types.ActionOperatorCapSet},
	}})
	require.NoError(t, err)
	for _, s := range []string{"network", "staking"} {
		require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, s))
	}
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionOperatorCapSet, ""))

	// Holding pause does not allow resume; cap.set does not allow cap.remove (DV2.R6 AC3).
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionResume, "network"), types.ErrUnauthorized)
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionOperatorCapRemove, ""), types.ErrUnauthorized)

	// An unregistered type as scope (DV2.R3 AC2), a scope on an unscoped
	// action (AC3), and no scope on a scoped action are rejected.
	for _, g := range [][]accesstypes.ActionScopes{
		{{Action: types.ActionDistributionReset, Scopes: []string{"nosuchtype"}}},
		{{Action: types.ActionWalletHold, Scopes: []string{"network"}}},
		{{Action: types.ActionDistributionReset}},
		{{Action: "not.an.action"}},
	} {
		_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: g})
		require.Error(t, err, "%v", g)
	}

	// A non-owner cannot grant (DV2.R3 AC4).
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: grantee, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// Revoke removes listed pairs and ignores pairs not held (DV2.R4).
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee, Actions: []accesstypes.ActionScope{
		{Action: types.ActionDistributionPause, Scope: "network"},
		{Action: types.ActionWalletRelease, Scope: ""},
	}})
	require.NoError(t, err)
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, "network"), types.ErrUnauthorized)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, "staking"))

	// Transfer replaces only the owner; grants stay (DV2.R5).
	before, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	newOwner := sample.AccAddress()
	_, err = ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: grantee, NewOwner: newOwner})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: owner, NewOwner: newOwner})
	require.NoError(t, err)
	after, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	before.Owner = newOwner
	require.Equal(t, before, after)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause, "staking"))
}

func TestOwnerAndGovernanceHoldNoAction(t *testing.T) { // DV2.R7
	f, _, owner := setup(t)
	for _, a := range types.ValidActions {
		scope := "network"
		if f.Keeper.Grants.Spec().IsUnscoped(a) {
			scope = ""
		}
		require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, owner, a, scope), types.ErrUnauthorized, a)
		require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, f.Authority, a, scope), types.ErrUnauthorized, a)
	}
	grants, err := f.Keeper.Grants.Export(f.Ctx)
	require.NoError(t, err)
	require.Empty(t, grants)
}

func TestUpdateParams(t *testing.T) { // DV2.R10
	f, ms, owner := setup(t)
	p := validParams()
	p.Owner = owner
	p.TallyIntervalMinutes = 30
	p.VotingPeriodHours = 24

	_, err := ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: owner, Params: p})
	require.ErrorIs(t, err, types.ErrUnauthorized, "AC1")

	bad := p
	bad.TallyIntervalMinutes = 1441
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: bad})
	require.ErrorIs(t, err, types.ErrInvalidParams, "AC2")
	cur, _ := f.Keeper.GetParams(f.Ctx)
	require.Equal(t, uint32(60), cur.TallyIntervalMinutes, "nothing changed")

	stake := p
	stake.StakeholderGroup = types.VoterGroup{Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.7")}
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: stake})
	require.ErrorIs(t, err, types.ErrInvalidParams, "DV2.R14")

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, p, cur)

	// AC3: EventParamsUpdated lists each changed setting with old and new values and the signer.
	evs := f.Ctx.EventManager().Events()
	require.Len(t, evs, 1)
	require.Equal(t, types.EventTypeParamsUpdated, evs[0].Type)
	attrs := map[string][]string{}
	for _, a := range evs[0].Attributes {
		attrs[a.Key] = append(attrs[a.Key], a.Value)
	}
	require.Equal(t, []string{f.Authority}, attrs["signer"])
	require.Equal(t, []string{"tally_interval_minutes", "voting_period_hours"}, attrs["setting"])
	require.Equal(t, []string{"60", "72"}, attrs["old_value"])
	require.Equal(t, []string{"30", "24"}, attrs["new_value"])
}

// DV2.R8: governance sets the owner, grants itself, then acts; if the last
// message fails, everything is rolled back. Stage 1 has no permissioned
// handler yet, so the third step is RequireAction on a cached context that is
// discarded, as the SDK discards a failed proposal's writes.
func TestGovernanceTakeover(t *testing.T) {
	f, ms, _ := setup(t)
	gov := f.Authority
	cache, _ := f.Ctx.CacheContext()
	p := validParams()
	p.Owner = gov
	_, err := ms.UpdateParams(cache, &types.MsgUpdateParams{Authority: gov, Params: p})
	require.NoError(t, err)
	_, err = ms.GrantAccess(cache, &types.MsgGrantAccess{Owner: gov, Grantee: gov,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionDistributionReset, Scopes: []string{"network"}}}})
	require.NoError(t, err)
	require.NoError(t, f.Keeper.RequireAction(cache, gov, types.ActionDistributionReset, "network"))
	// Not written back: the original context is unchanged.
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, gov, types.ActionDistributionReset, "network"), types.ErrUnauthorized)
	cur, _ := f.Keeper.GetParams(f.Ctx)
	require.NotEqual(t, gov, cur.Owner)
}

func TestUpdateEmissionSettings(t *testing.T) { // DV2.R44
	f, ms, owner := setup(t)
	totals, _ := f.Keeper.GetModuleTotals(f.Ctx)
	totals.MintedTotal = math.NewInt(40)
	require.NoError(t, f.Keeper.ModuleTotals.Set(f.Ctx, totals))

	capv := math.NewInt(100)
	_, err := ms.UpdateEmissionSettings(f.Ctx, &types.MsgUpdateEmissionSettings{Authority: owner, SupplyCap: &capv, EmittedBefore: math.NewInt(60)})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	low := math.NewInt(99)
	_, err = ms.UpdateEmissionSettings(f.Ctx, &types.MsgUpdateEmissionSettings{Authority: f.Authority, SupplyCap: &low, EmittedBefore: math.NewInt(60)})
	require.ErrorIs(t, err, types.ErrInvalidEmissionSettings, "AC1")

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateEmissionSettings(f.Ctx, &types.MsgUpdateEmissionSettings{Authority: f.Authority, SupplyCap: &capv, EmittedBefore: math.NewInt(60)})
	require.NoError(t, err)
	es, _ := f.Keeper.GetEmissionSettings(f.Ctx)
	require.Equal(t, "100", es.SupplyCap.String())
	require.Equal(t, types.EventTypeEmissionSettingsUpdated, f.Ctx.EventManager().Events()[0].Type)

	q := keeper.NewQuerier(f.Keeper)
	resp, err := q.EmissionSettings(f.Ctx, &types.QueryEmissionSettingsRequest{})
	require.NoError(t, err)
	require.Equal(t, "60", resp.EmissionSettings.EmittedBefore.String())
}

func TestQueries(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionChallengeUphold, Scopes: []string{"staking"}}}})
	require.NoError(t, err)
	q := keeper.NewQuerier(f.Keeper)

	a, err := q.Actions(f.Ctx, &types.QueryActionsRequest{})
	require.NoError(t, err)
	require.Len(t, a.Actions, 15)
	require.Len(t, a.Unscoped, 4)

	can, err := q.Can(f.Ctx, &types.QueryCanRequest{Grantee: grantee, Action: types.ActionChallengeUphold, Scope: "staking"})
	require.NoError(t, err)
	require.True(t, can.Can)
	byScope, err := q.GrantsByScope(f.Ctx, &types.QueryGrantsByScopeRequest{Scope: "staking"})
	require.NoError(t, err)
	require.Len(t, byScope.Grants, 1)
	byGrantee, err := q.GrantsByGrantee(f.Ctx, &types.QueryGrantsByGranteeRequest{Grantee: grantee})
	require.NoError(t, err)
	require.Len(t, byGrantee.Grants, 1)
	pr, err := q.Params(f.Ctx, &types.QueryParamsRequest{})
	require.NoError(t, err)
	require.Equal(t, owner, pr.Params.Owner)
}

func TestGenesisRoundTrip(t *testing.T) {
	f, ms, owner := setup(t)
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: owner,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionWalletHold}}})
	require.NoError(t, err)
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())

	g := keepertest.NewFixture(t)
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, exported))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)

	// A lifecycle collection this stage cannot import is refused, not dropped.
	exported.Snapshots = []types.Snapshot{{Day: 1}}
	require.Error(t, exported.Validate())
	// A scoped grant naming a type absent from genesis is refused.
	bad := types.DefaultGenesis()
	bad.Params = validParams()
	bad.Grants = []accesstypes.Grant{{Grantee: owner, Action: types.ActionDistributionPause, Scope: "network"}}
	require.Error(t, bad.Validate())
}

func TestDepinjectHonoursAuthority(t *testing.T) {
	custom := sample.AccAddress()
	require.Equal(t, custom, distro.Authority(&modulev2.Module{Authority: custom}))
	require.NotEqual(t, custom, distro.Authority(&modulev2.Module{}))
	require.Equal(t, distro.Authority(nil), distro.Authority(&modulev2.Module{}))
}
