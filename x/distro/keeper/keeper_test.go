package keeper_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	modulev2 "github.com/nodelabs-sdk/nodelabs/api/distro/module/v2"
	distrov2 "github.com/nodelabs-sdk/nodelabs/api/distro/v2"
	"github.com/nodelabs-sdk/nodelabs/x/distro"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func validParams() types.Params {
	p := types.DefaultParams()
	p.Challenges.Bond = sdk.NewInt64Coin("stake", 1000)
	return p
}

// distType is a type starting on day 20500. The fixture's limit rules cover
// every type unless a test says otherwise.
func distType(id string) keepertest.Type {
	return keepertest.Type{TypeDates: types.TypeDates{Id: id, FirstDay: 20500}}
}

// withTypes rebuilds the fixture's keeper with the given types defined in
// code, by the algorithms the fixture works out from them, and sets the
// state record each has in genesis.
func withTypes(f *keepertest.Fixture, gs *types.GenesisState, ts ...keepertest.Type) {
	f.SetTypes(ts...)
	gs.DistributionTypes = nil
	for _, t := range ts {
		gs.DistributionTypes = append(gs.DistributionTypes, types.DistributionType{Id: t.Id, LastFinalizedDay: t.FirstDay - 1})
	}
}

// setTrusted replaces the trusted operators with members, in the store.
func setTrusted(t testing.TB, f *keepertest.Fixture, members ...string) {
	t.Helper()
	require.NoError(t, f.Keeper.TrustedOperators.Clear(f.Ctx, nil))
	for _, m := range members {
		require.NoError(t, f.Keeper.TrustedOperators.Set(f.Ctx, m))
	}
}

// newMsgServer is the module's message server as most tests use it: a
// claim that succeeds is followed by the module's end-of-block step, as if
// it were the block's last transaction, so a claim that pays a
// distribution's last reward leaves it closed (Technical reference 8.7).
// Tests of the end-of-block step itself use keeper.NewMsgServerImpl and run
// EndBlock themselves.
//
// For tests about something else, it also fills in what a challenge
// message must state when the test leaves it out: a filing's bond, as
// challenges.bond now, and the challenged distribution's type and date in
// the other challenge messages, both read from the stored challenge, when
// both are empty, and a rejection's slash fraction, as 0, when it is
// missing. It fills in nothing a test gives. The tests of those checks
// (TestFileChallengeBondMismatch, TestChallengeDistributionNamed, and
// TestBondAccountMovements' "reject with no slash fraction") send through
// keeper.NewMsgServerImpl, which fills in nothing.
func newMsgServer(f *keepertest.Fixture) types.MsgServer {
	return endingMsgServer{MsgServer: keeper.NewMsgServerImpl(f.Keeper), f: f}
}

// endingMsgServer runs EndBlock after each successful claim, and fills in
// what newMsgServer says.
type endingMsgServer struct {
	types.MsgServer
	f *keepertest.Fixture
}

// target fills in a challenge message's distribution type and date from
// the stored challenge when the test gave neither. For a challenge that
// does not exist it fills in a well-formed type and date, so the message
// reaches the handler's own not-found check.
func (s endingMsgServer) target(ctx context.Context, id uint64, typ, date *string) {
	if *typ != "" || *date != "" {
		return
	}
	if c, err := s.f.Keeper.Challenges.Get(ctx, id); err == nil {
		*typ, *date = c.DistributionType, types.DateFromDay(c.Day)
		return
	}
	*typ, *date = "network", "2026-01-01"
}

func (s endingMsgServer) FileChallenge(ctx context.Context, msg *types.MsgFileChallenge) (*types.MsgFileChallengeResponse, error) {
	if msg.Bond.Denom == "" && msg.Bond.Amount.IsNil() {
		m := *msg
		if p, err := s.f.Keeper.GetParams(ctx); err == nil && p.Challenges.Bond.Denom != "" {
			m.Bond = p.Challenges.Bond
		}
		msg = &m
	}
	return s.MsgServer.FileChallenge(ctx, msg)
}

func (s endingMsgServer) AddChallengeEvidence(ctx context.Context, msg *types.MsgAddChallengeEvidence) (*types.MsgAddChallengeEvidenceResponse, error) {
	m := *msg
	s.target(ctx, m.ChallengeId, &m.DistributionType, &m.Date)
	return s.MsgServer.AddChallengeEvidence(ctx, &m)
}

func (s endingMsgServer) SupportChallenge(ctx context.Context, msg *types.MsgSupportChallenge) (*types.MsgSupportChallengeResponse, error) {
	m := *msg
	s.target(ctx, m.ChallengeId, &m.DistributionType, &m.Date)
	return s.MsgServer.SupportChallenge(ctx, &m)
}

func (s endingMsgServer) WithdrawChallengeSupport(ctx context.Context, msg *types.MsgWithdrawChallengeSupport) (*types.MsgWithdrawChallengeSupportResponse, error) {
	m := *msg
	s.target(ctx, m.ChallengeId, &m.DistributionType, &m.Date)
	return s.MsgServer.WithdrawChallengeSupport(ctx, &m)
}

func (s endingMsgServer) ReviewChallenge(ctx context.Context, msg *types.MsgReviewChallenge) (*types.MsgReviewChallengeResponse, error) {
	m := *msg
	s.target(ctx, m.ChallengeId, &m.DistributionType, &m.Date)
	return s.MsgServer.ReviewChallenge(ctx, &m)
}

func (s endingMsgServer) UpholdChallenge(ctx context.Context, msg *types.MsgUpholdChallenge) (*types.MsgUpholdChallengeResponse, error) {
	m := *msg
	s.target(ctx, m.ChallengeId, &m.DistributionType, &m.Date)
	return s.MsgServer.UpholdChallenge(ctx, &m)
}

func (s endingMsgServer) RejectChallenge(ctx context.Context, msg *types.MsgRejectChallenge) (*types.MsgRejectChallengeResponse, error) {
	m := *msg
	s.target(ctx, m.ChallengeId, &m.DistributionType, &m.Date)
	if m.SlashFraction.IsNil() {
		m.SlashFraction = math.LegacyZeroDec()
	}
	return s.MsgServer.RejectChallenge(ctx, &m)
}

func (s endingMsgServer) CloseChallenge(ctx context.Context, msg *types.MsgCloseChallenge) (*types.MsgCloseChallengeResponse, error) {
	m := *msg
	s.target(ctx, m.ChallengeId, &m.DistributionType, &m.Date)
	return s.MsgServer.CloseChallenge(ctx, &m)
}

func (s endingMsgServer) Claim(ctx context.Context, msg *types.MsgClaim) (*types.MsgClaimResponse, error) {
	res, err := s.MsgServer.Claim(ctx, msg)
	if err != nil {
		return res, err
	}
	return res, s.f.Keeper.EndBlock(ctx)
}

func queryServer(f *keepertest.Fixture) keeper.Querier { return keeper.NewQuerier(f.Keeper) }

// setup returns a fixture with an owner set and the types network and staking
// defined in code, as a node of the chain would be built.
func setup(t *testing.T) (*keepertest.Fixture, types.MsgServer, string) {
	f := keepertest.NewFixture(t)
	owner := sample.AccAddress()
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.Params.Owner = owner
	withTypes(f, gs, distType("network"), distType("staking"))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	return f, keeper.NewMsgServerImpl(f.Keeper), owner
}

func TestNoOwnerRejectsEveryGrant(t *testing.T) {
	f := keepertest.NewFixture(t)
	ms := keeper.NewMsgServerImpl(f.Keeper)
	anyone := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: anyone, Grantee: anyone,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	can, err := f.Keeper.HasAction(f.Ctx, anyone, types.ActionTrustedAdd)
	require.NoError(t, err)
	require.False(t, can)
}

func TestGrantRevokeTransfer(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()

	// An action covers every distribution type: it is granted with no
	// scope.
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: []accesstypes.ActionScopes{
		{Action: types.ActionDistributionPause},
		{Action: types.ActionTrustedRemove},
	}})
	require.NoError(t, err)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause))
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionTrustedRemove))

	// Holding pause does not allow resume; trusted.operators.remove does not allow
	// trusted.operators.add.
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionResume), types.ErrUnauthorized)
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionTrustedAdd), types.ErrUnauthorized)

	// A scope, a type's id or any other, on any action is rejected, and
	// nothing is granted. Each is a registered error, so clients get a real
	// codespace and code.
	for _, c := range []struct {
		grants []accesstypes.ActionScopes
		want   *errorsmod.Error
	}{
		{[]accesstypes.ActionScopes{{Action: types.ActionDistributionReset, Scopes: []string{"network"}}}, accesstypes.ErrInvalidScope},
		{[]accesstypes.ActionScopes{{Action: types.ActionDistributionReset, Scopes: []string{"nosuchtype"}}}, accesstypes.ErrInvalidScope},
		{[]accesstypes.ActionScopes{{Action: types.ActionTrustedAdd, Scopes: []string{"network"}}}, accesstypes.ErrInvalidScope},
		{[]accesstypes.ActionScopes{{Action: types.ActionChallengeReview}, {Action: types.ActionChallengeUphold, Scopes: []string{"network", "staking"}}}, accesstypes.ErrInvalidScope},
		{[]accesstypes.ActionScopes{{Action: "not.an.action"}}, accesstypes.ErrInvalidAction},
		{[]accesstypes.ActionScopes{{Action: "distribution.votes.raise_limit"}}, accesstypes.ErrInvalidAction},
		{nil, sdkerrors.ErrInvalidRequest},
	} {
		_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: c.grants})
		requireRegistered(t, err, c.want)
	}
	for _, a := range []string{types.ActionDistributionReset, types.ActionChallengeReview, types.ActionTrustedAdd} {
		require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, a), types.ErrUnauthorized, "a refused grant grants nothing")
	}
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: "not-an-address",
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	requireRegistered(t, err, types.ErrInvalidAddress)

	// Revoke refuses an action the module does not have and the grantee
	// does not hold, revoking nothing; a real action not held is ignored. A
	// pair that gives a scope is refused, and nothing is revoked. Its
	// malformed requests are registered errors too.
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee, Actions: []accesstypes.ActionScope{
		{Action: types.ActionTrustedAdd},
		{Action: "not.an.action"},
	}})
	requireRegistered(t, err, accesstypes.ErrInvalidAction)
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee, Actions: []accesstypes.ActionScope{
		{Action: types.ActionTrustedAdd},
	}})
	require.NoError(t, err)
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee, Actions: []accesstypes.ActionScope{
		{Action: types.ActionTrustedRemove},
		{Action: types.ActionDistributionPause, Scope: "network"},
	}})
	requireRegistered(t, err, accesstypes.ErrInvalidScope)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionTrustedRemove), "a refused revoke revokes nothing")
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause))
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee,
		Actions: []accesstypes.ActionScope{{Action: "Not An Action"}}})
	requireRegistered(t, err, sdkerrors.ErrInvalidRequest)
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: "not-an-address",
		Actions: []accesstypes.ActionScope{{Action: types.ActionTrustedAdd}}})
	requireRegistered(t, err, types.ErrInvalidAddress)
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee})
	requireRegistered(t, err, sdkerrors.ErrInvalidRequest)

	// A non-owner cannot grant.
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: grantee, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// Revoke removes listed actions and ignores actions not held.
	_, err = ms.RevokeAccess(f.Ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee, Actions: []accesstypes.ActionScope{
		{Action: types.ActionTrustedRemove},
		{Action: types.ActionChallengeExtend},
	}})
	require.NoError(t, err)
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionTrustedRemove), types.ErrUnauthorized)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause))

	// Transfer replaces only the owner; grants stay.
	before, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	newOwner := sample.AccAddress()
	_, err = ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: grantee, NewOwner: newOwner})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: owner, NewOwner: "not-an-address"})
	requireRegistered(t, err, types.ErrInvalidAddress)
	_, err = ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: owner, NewOwner: newOwner})
	require.NoError(t, err)
	after, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	before.Owner = newOwner
	require.Equal(t, before, after)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionDistributionPause))
}

func TestOwnerAndGovernanceHoldNoAction(t *testing.T) {
	f, _, owner := setup(t)
	for _, a := range types.ValidActions {
		require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, owner, a), types.ErrUnauthorized, a)
		require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, f.Authority, a), types.ErrUnauthorized, a)
	}
	grants, err := f.Keeper.Grants.Export(f.Ctx)
	require.NoError(t, err)
	require.Empty(t, grants)
}

func TestUpdateParams(t *testing.T) {
	f, ms, owner := setup(t)
	p := validParams()
	p.Owner = owner
	p.Approval.TallyInterval = 30 * time.Minute
	p.Approval.VotingPeriod = 24 * time.Hour

	_, err := ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: owner, Params: p})
	require.ErrorIs(t, err, types.ErrUnauthorized, "only the governance authority")

	bad := p
	bad.Approval.TallyInterval = 1441 * time.Minute
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: bad})
	require.ErrorIs(t, err, types.ErrInvalidParams, "out of range")
	cur, _ := f.Keeper.GetParams(f.Ctx)
	require.Equal(t, 60*time.Minute, cur.Approval.TallyInterval, "nothing changed")

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, p, cur)

	// EventParamsUpdated has only the signer: the Params query gives the
	// values.
	requireParamsUpdated(t, f.Ctx, f.Authority)

	// An update with the same values emits it too.
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
	require.NoError(t, err)
	requireParamsUpdated(t, f.Ctx, f.Authority)

	// A message that fails emits nothing.
	for name, msg := range map[string]*types.MsgUpdateParams{
		"not the authority": {Authority: owner, Params: p},
		"out of range":      {Authority: f.Authority, Params: bad},
	} {
		ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
		_, err = ms.UpdateParams(ctx, msg)
		require.Error(t, err, name)
		require.Empty(t, ctx.EventManager().Events(), name)
	}
}

// requireParamsUpdated checks ctx holds exactly one event, params_updated,
// whose only field is the signer.
func requireParamsUpdated(t *testing.T, ctx sdk.Context, signer string) {
	t.Helper()
	evs := ctx.EventManager().Events()
	require.Len(t, evs, 1)
	require.Equal(t, types.EventTypeParamsUpdated, evs[0].Type)
	require.Len(t, evs[0].Attributes, 1)
	require.Equal(t, types.AttributeKeySigner, evs[0].Attributes[0].Key)
	require.Equal(t, signer, evs[0].Attributes[0].Value)
}

// Governance sets the owner (with MsgSetOwner), grants itself, then acts; if the last
// message fails, everything is rolled back. No handler is permissioned
// handler yet, so the third step is RequireAction on a cached context that is
// discarded, as the SDK discards a failed proposal's writes.
func TestGovernanceTakeover(t *testing.T) {
	f, ms, _ := setup(t)
	gov := f.Authority
	cache, _ := f.Ctx.CacheContext()
	_, err := ms.SetOwner(cache, &types.MsgSetOwner{Authority: gov, Owner: gov})
	require.NoError(t, err)
	_, err = ms.GrantAccess(cache, &types.MsgGrantAccess{Owner: gov, Grantee: gov,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionDistributionReset}}})
	require.NoError(t, err)
	require.NoError(t, f.Keeper.RequireAction(cache, gov, types.ActionDistributionReset))
	// Not written back: the original context is unchanged.
	require.ErrorIs(t, f.Keeper.RequireAction(f.Ctx, gov, types.ActionDistributionReset), types.ErrUnauthorized)
	cur, _ := f.Keeper.GetParams(f.Ctx)
	require.NotEqual(t, gov, cur.Owner)
}

// Nothing about emission is stored (D-170, D-189): no message or query
// names emission settings, and a genesis that still carries the retired
// field emission_settings (genesis field 4) is refused when it is parsed,
// since the JSON codec refuses an unknown field. The default genesis, and
// one that drops the field, parse and import.
func TestNoEmissionSettings(t *testing.T) {
	for _, m := range distrov2.Msg_ServiceDesc.Methods {
		require.NotContains(t, m.MethodName, "Emission")
		require.NotContains(t, m.MethodName, "LimitRule")
	}
	for _, m := range distrov2.Query_ServiceDesc.Methods {
		require.NotContains(t, m.MethodName, "Emission")
	}
	f := keepertest.NewFixture(t)
	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())
	def := cdc.MustMarshalJSON(types.DefaultGenesis())
	require.NotContains(t, string(def), "emission_settings")
	var obj map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(def, &obj))
	obj["emission_settings"] = json.RawMessage(`{"base_decimals":18}`)
	old, err := json.Marshal(obj)
	require.NoError(t, err)

	var gs types.GenesisState
	require.ErrorContains(t, cdc.UnmarshalJSON(old, &gs), "emission_settings")
	require.Error(t, distro.AppModuleBasic{}.ValidateGenesis(cdc, nil, old))

	gs = types.GenesisState{}
	require.NoError(t, cdc.UnmarshalJSON(def, &gs))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, &gs))
}

func TestQueries(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionChallengeUphold}}})
	require.NoError(t, err)
	q := keeper.NewQuerier(f.Keeper)

	// Every action is module-wide: none has a scope type. They come in the
	// order of the Technical reference.
	a, err := q.Actions(f.Ctx, &types.QueryActionsRequest{})
	require.NoError(t, err)
	require.Equal(t, []types.Action{
		{Id: "distribution.pause"}, {Id: "distribution.resume"}, {Id: "distribution.reset"},
		{Id: "challenge.review"}, {Id: "challenge.uphold"}, {Id: "challenge.reject"},
		{Id: "challenge.close"}, {Id: "challenge.extend"},
		{Id: "trusted.operators.add"}, {Id: "trusted.operators.remove"},
	}, a.Actions)

	byGrantee, err := q.GranteeGrants(f.Ctx, &types.QueryGranteeGrantsRequest{Grantee: grantee})
	require.NoError(t, err)
	require.Equal(t, []accesstypes.Grant{{Grantee: grantee, Action: types.ActionChallengeUphold}}, byGrantee.Grants)
	none, err := q.GranteeGrants(f.Ctx, &types.QueryGranteeGrantsRequest{Grantee: sample.AccAddress()})
	require.NoError(t, err)
	require.Empty(t, none.Grants, "a valid address with no grants")
	pr, err := q.Params(f.Ctx, &types.QueryParamsRequest{})
	require.NoError(t, err)
	require.Equal(t, owner, pr.Params.Owner)
}

func TestGenesisRoundTrip(t *testing.T) {
	f, ms, owner := setup(t)
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: owner,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	require.NoError(t, err)
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())

	g := keepertest.NewFixtureWithTypes(t, distType("network"), distType("staking"))
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, exported))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)

	// A lifecycle collection this stage cannot import is refused, not dropped.
	exported.Votes = []types.Vote{{}}
	require.Error(t, exported.Validate())
	// A grant with a scope is refused, with or without the definitions,
	// even one naming a type defined in code, as an earlier build stored.
	bad := types.DefaultGenesis()
	bad.Params = validParams()
	bad.Grants = []accesstypes.Grant{{Grantee: owner, Action: types.ActionDistributionPause, Scope: "network"}}
	require.ErrorContains(t, bad.Validate(), "the module's actions take no scope")
	require.ErrorContains(t, bad.ValidateWithTypes(g.Keeper.TypeDefinitions()), "the module's actions take no scope")
	require.Error(t, g.Keeper.InitGenesis(keepertest.NewFixtureWithTypes(t, distType("network")).Ctx, bad))
	// The removed vote-limit raise action is not in the vocabulary.
	bad.Grants = []accesstypes.Grant{{Grantee: owner, Action: "distribution.votes.raise_limit"}}
	require.ErrorContains(t, bad.Validate(), "is not part of this module's vocabulary")
}

// A configured authority is used. With none configured the wiring passes ""
// and the keeper, the one place the default lives, uses the governance module
// account.
func TestAuthorityDefault(t *testing.T) {
	custom := sample.AccAddress()
	require.Equal(t, custom, distro.Authority(&modulev2.Module{Authority: custom}))
	require.Equal(t, "", distro.Authority(&modulev2.Module{}))
	require.Equal(t, "", distro.Authority(nil))

	gov := authtypes.NewModuleAddress(govtypes.ModuleName).String()
	f := keepertest.NewFixture(t)
	require.Equal(t, f.Authority, f.Keeper.GetAuthority())
	registry := codectypes.NewInterfaceRegistry()
	defaulted := keeper.NewKeeper(codec.NewProtoCodec(registry),
		runtime.NewKVStoreService(storetypes.NewKVStoreKey("authority_default")), runtime.NewTransientStoreService(storetypes.NewTransientStoreKey("transient_authority_default")), log.NewNopLogger(), distro.Authority(nil),
		nil, nil, nil, bondKeepers(),
		keepertest.TestConfig(), []types.Algorithm{keepertest.NoTypesAlgorithm()}, keepertest.NewRules(), types.NoSummaryCheck{}, nil, nil, keepertest.DefaultTreeFormats())
	require.Equal(t, gov, defaulted.GetAuthority())
}

// A nil request is an InvalidArgument error, not a crash.
func TestQueriesRejectNilRequest(t *testing.T) {
	f, _, _ := setup(t)
	q := keeper.NewQuerier(f.Keeper)
	_, err := q.Grants(f.Ctx, nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = q.GranteeGrants(f.Ctx, nil)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	// The handlers that read nothing from the request accept nil.
	_, err = q.Params(f.Ctx, nil)
	require.NoError(t, err)
}

// The keeper's action vocabulary is its own copy: writing to the exported
// lists after the keeper is built changes nothing it checks.
func TestSpecDoesNotShareActionLists(t *testing.T) {
	f, _, _ := setup(t)
	original := types.ValidActions[0]
	defer func() { types.ValidActions[0] = original }()
	types.ValidActions[0] = "injected.action"

	spec := f.Keeper.Grants.Spec()
	require.True(t, spec.HasAction(original))
	require.False(t, spec.HasAction("injected.action"))
}

// requireRegistered checks err is the registered error want and reaches a
// client with that error's codespace and code, not as "undefined", code 1.
func requireRegistered(t *testing.T, err error, want *errorsmod.Error) {
	t.Helper()
	require.ErrorIs(t, err, want)
	codespace, code, _ := errorsmod.ABCIInfo(err, false)
	require.Equal(t, want.Codespace(), codespace, "codespace of %v", err)
	require.Equal(t, want.ABCICode(), code, "code of %v", err)
}

// MsgUpdateParams never changes the owner, whatever its params carry.
func TestUpdateParamsLeavesOwner(t *testing.T) {
	f, ms, owner := setup(t)
	newOwner := sample.AccAddress()

	// A settings change is drafted while owner is the owner...
	drafted := validParams()
	drafted.Owner = owner
	drafted.Approval.TallyInterval = 30 * time.Minute
	// ...ownership moves during voting...
	_, err := ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: owner, NewOwner: newOwner})
	require.NoError(t, err)
	// ...and the change executes. The transfer is not undone.
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: drafted})
	require.NoError(t, err)
	cur, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, newOwner, cur.Owner)
	require.Equal(t, 30*time.Minute, cur.Approval.TallyInterval)
	for _, a := range f.Ctx.EventManager().Events()[0].Attributes {
		require.NotEqual(t, "owner", a.Value, "the event lists no owner change")
	}

	// A message that leaves the owner out does not clear it.
	noOwner := validParams()
	noOwner.Approval.TallyInterval = 45 * time.Minute
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: noOwner})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, newOwner, cur.Owner)
	require.Equal(t, 45*time.Minute, cur.Approval.TallyInterval)

	// Nor does one naming a third address set it.
	other := validParams()
	other.Owner = sample.AccAddress()
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: other})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, newOwner, cur.Owner)
}

func TestSetOwner(t *testing.T) {
	f, ms, owner := setup(t)
	grantee := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}}})
	require.NoError(t, err)
	before, _ := f.Keeper.GetParams(f.Ctx)
	next := sample.AccAddress()

	// Only the authority: not the owner, not anyone else.
	for _, signer := range []string{owner, grantee} {
		_, err = ms.SetOwner(f.Ctx, &types.MsgSetOwner{Authority: signer, Owner: next})
		require.ErrorIs(t, err, types.ErrUnauthorized)
	}
	_, err = ms.SetOwner(f.Ctx, &types.MsgSetOwner{Authority: f.Authority, Owner: "not-an-address"})
	requireRegistered(t, err, types.ErrInvalidAddress)
	cur, _ := f.Keeper.GetParams(f.Ctx)
	require.Equal(t, owner, cur.Owner, "nothing changed")

	// It replaces only the owner, without the current owner's cooperation,
	// and emits the ownership event.
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.SetOwner(f.Ctx, &types.MsgSetOwner{Authority: f.Authority, Owner: next})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	before.Owner = next
	require.Equal(t, before, cur)
	evs := f.Ctx.EventManager().Events()
	require.Len(t, evs, 1)
	require.Equal(t, accesstypes.EventTypeTransferOwnership, evs[0].Type)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, types.ActionTrustedAdd), "grants are unchanged")
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedRemove}}})
	require.ErrorIs(t, err, types.ErrUnauthorized, "the previous owner can no longer grant")

	// An empty owner clears it: nobody can grant until one is set again.
	_, err = ms.SetOwner(f.Ctx, &types.MsgSetOwner{Authority: f.Authority, Owner: ""})
	require.NoError(t, err)
	cur, _ = f.Keeper.GetParams(f.Ctx)
	require.Equal(t, "", cur.Owner)
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: next, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: types.ActionTrustedRemove}}})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// It is also how the first owner is set on a module that has none.
	g := keepertest.NewFixture(t)
	gms := keeper.NewMsgServerImpl(g.Keeper)
	_, err = gms.SetOwner(g.Ctx, &types.MsgSetOwner{Authority: g.Authority, Owner: next})
	require.NoError(t, err)
	gp, _ := g.Keeper.GetParams(g.Ctx)
	require.Equal(t, next, gp.Owner)

	require.NoError(t, (&types.MsgSetOwner{Authority: f.Authority}).ValidateBasic())
	require.Error(t, (&types.MsgSetOwner{Authority: f.Authority, Owner: "nope"}).ValidateBasic())
}

// The challenge bond has no default and may be left unset, or unset again,
// whatever types the network defines: a challenge cannot be filed while it
// is unset.
func TestChallengeBondMayBeUnset(t *testing.T) {
	f, ms, _ := setup(t)
	for _, p := range []types.Params{types.DefaultParams(), validParams(), types.DefaultParams()} {
		_, err := ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
		require.NoError(t, err)
		cur, err := f.Keeper.GetParams(f.Ctx)
		require.NoError(t, err)
		require.Equal(t, p.ChallengeBondUnset(), cur.ChallengeBondUnset())
	}
}

func TestDefaultGenesisIsValidAndInert(t *testing.T) {
	gs := types.DefaultGenesis()
	require.NoError(t, gs.Validate())
	require.NoError(t, gs.ValidateWithTypes(types.TypeDefinitions{}))
	f := keepertest.NewFixture(t)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	require.True(t, exported.Params.ChallengeBondUnset())
	require.Empty(t, exported.DistributionTypes)
	require.Empty(t, exported.TrustedOperators)

	// With a type defined in code, the default genesis imports: the
	// algorithms that give the type its dates are in code, not in genesis.
	g := keepertest.NewFixtureWithTypes(t, distType("network"))
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, types.DefaultGenesis()))
}

func TestGenesisValidation(t *testing.T) {
	base := func() *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		return gs
	}
	require.NoError(t, base().Validate())
}

// Genesis import asks the limit rules for each type's allocation on its
// first date, and refuses rules that do not cover a type with
// ErrInvalidConfig, naming the type. Genesis validation does not ask
// the rules.
func TestGenesisLimitRulesCoverage(t *testing.T) {
	gs := func() *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		return gs
	}
	f := keepertest.NewFixtureWithTypes(t, distType("network"), distType("staking"))
	f.Rules.Uncovered["staking"] = true
	require.NoError(t, gs().ValidateWithTypes(f.Keeper.TypeDefinitions()), "validation has no rules to ask")
	err := f.Keeper.InitGenesis(f.Ctx, gs())
	requireRegistered(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, `the limit rules fail for distribution type "staking"`)
	require.ErrorContains(t, err, `no limit rules for distribution type "staking"`)

	f = keepertest.NewFixtureWithTypes(t, distType("network"), distType("staking"))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs()))
}

// Grants lists every grant of several accounts, each action its own entry
// under the empty scope, in order of account and then action; GranteeGrants
// lists one account's.
func TestGrantsSeveralAccounts(t *testing.T) {
	f, ms, owner := setup(t)
	a, b := sample.AccAddress(), sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: a, Grants: []accesstypes.ActionScopes{
		{Action: types.ActionTrustedAdd},
		{Action: types.ActionTrustedRemove},
		{Action: types.ActionDistributionPause},
	}})
	require.NoError(t, err)
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: b, Grants: []accesstypes.ActionScopes{
		{Action: types.ActionChallengeReject},
	}})
	require.NoError(t, err)
	q := keeper.NewQuerier(f.Keeper)
	all, err := q.Grants(f.Ctx, &types.QueryGrantsRequest{})
	require.NoError(t, err)
	require.Len(t, all.Grants, 4)
	for i, g := range all.Grants {
		require.Equal(t, "", g.Scope)
		if i > 0 {
			prev := all.Grants[i-1]
			require.True(t, prev.Grantee < g.Grantee || (prev.Grantee == g.Grantee && prev.Action < g.Action), "in order")
		}
	}
	ofA, err := q.GranteeGrants(f.Ctx, &types.QueryGranteeGrantsRequest{Grantee: a})
	require.NoError(t, err)
	require.Len(t, ofA.Grants, 3)
	ofB, err := q.GranteeGrants(f.Ctx, &types.QueryGranteeGrantsRequest{Grantee: b})
	require.NoError(t, err)
	require.Equal(t, []accesstypes.Grant{{Grantee: b, Action: types.ActionChallengeReject}}, ofB.Grants)
}

// Every defined type has exactly one type record: block processing reads
// it for every type. InitGenesis creates the record of a type the genesis
// has none for, with last_finalized_day the day before its first date, and
// a type record of a type not defined in code is refused.
func TestGenesisTypeStates(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	f := keepertest.NewFixture(t)
	withTypes(f, gs, distType("network"), distType("staking"))
	defs := f.Keeper.TypeDefinitions()
	require.NoError(t, gs.ValidateWithTypes(defs))

	twice := *gs
	twice.DistributionTypes = append(append([]types.DistributionType{}, gs.DistributionTypes...), gs.DistributionTypes[0])
	require.ErrorContains(t, twice.ValidateWithTypes(defs), "listed twice")

	orphan := *gs
	orphan.DistributionTypes = append(append([]types.DistributionType{}, gs.DistributionTypes...),
		types.DistributionType{Id: "other", LastFinalizedDay: 20499})
	require.NoError(t, orphan.Validate(), "without the definitions a state's type is not known")
	require.ErrorIs(t, orphan.ValidateWithTypes(defs), types.ErrInvalidConfig)
	require.Error(t, f.Keeper.InitGenesis(f.Ctx, &orphan))

	// One record is missing: InitGenesis creates it and says so.
	missing := *gs
	missing.DistributionTypes = gs.DistributionTypes[:1]
	require.NoError(t, missing.ValidateWithTypes(defs))
	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	require.NoError(t, f.Keeper.InitGenesis(ctx, &missing))
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs.DistributionTypes, exported.DistributionTypes)
	added := eventsOf(ctx, types.EventTypeDistributionTypeAdded)
	require.Len(t, added, 1)
	require.Equal(t, "staking", attr(t, added[0], types.AttributeKeyID))
	require.Equal(t, types.DateFromDay(20500), attr(t, added[0], types.AttributeKeyStartDate))
	require.Equal(t, "", attr(t, added[0], types.AttributeKeyEndDate))
	require.NoError(t, exported.ValidateWithTypes(defs))
}

// vote_limit_raises, the list of the removed vote-limit raise, is gone:
// the default genesis has no such key, a file that still has it is refused
// as an unknown field, and the rest still exports and imports.
func TestGenesisWithoutVoteLimitRaises(t *testing.T) {
	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())
	def := cdc.MustMarshalJSON(types.DefaultGenesis())
	require.NotContains(t, string(def), "vote_limit_raises")
	var obj map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(def, &obj))
	obj["vote_limit_raises"] = json.RawMessage(`[]`)
	old, err := json.Marshal(obj)
	require.NoError(t, err)
	var gs types.GenesisState
	require.ErrorContains(t, cdc.UnmarshalJSON(old, &gs), "vote_limit_raises")
	require.Error(t, distro.AppModuleBasic{}.ValidateGenesis(cdc, nil, old))
}

// Every address in a message is checked the same way and fails with the same
// registered error, signer or not.
func TestMessageAddressesUseOneError(t *testing.T) {
	good := sample.AccAddress()
	for name, msg := range map[string]interface{ ValidateBasic() error }{
		"update params authority": &types.MsgUpdateParams{Authority: "nope", Params: validParams()},
		"set owner authority":     &types.MsgSetOwner{Authority: "nope", Owner: good},
		"set owner owner":         &types.MsgSetOwner{Authority: good, Owner: "nope"},
		"transfer owner":          &types.MsgTransferOwnership{Owner: "nope", NewOwner: good},
		"transfer new owner":      &types.MsgTransferOwnership{Owner: good, NewOwner: "nope"},
		"grant owner":             &types.MsgGrantAccess{Owner: "nope", Grantee: good},
		"grant grantee":           &types.MsgGrantAccess{Owner: good, Grantee: "nope"},
		"revoke owner":            &types.MsgRevokeAccess{Owner: "nope", Grantee: good},
		"revoke grantee":          &types.MsgRevokeAccess{Owner: good, Grantee: "nope"},
		"add trusted signer":      &types.MsgAddTrustedOperators{Signer: "nope", Operators: []string{good}},
		"add trusted operator":    &types.MsgAddTrustedOperators{Signer: good, Operators: []string{"nope"}},
		"remove trusted signer":   &types.MsgRemoveTrustedOperators{Signer: "nope", Operators: []string{good}},
		"remove trusted operator": &types.MsgRemoveTrustedOperators{Signer: good, Operators: []string{"nope"}},
	} {
		requireRegistered(t, msg.ValidateBasic(), types.ErrInvalidAddress)
		_ = name
	}
}
