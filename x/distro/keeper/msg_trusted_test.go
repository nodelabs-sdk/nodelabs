package keeper_test

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func trustedQuery(t *testing.T, f *keepertest.Fixture, page *query.PageRequest) *types.QueryTrustedOperatorsResponse {
	t.Helper()
	res, err := queryServer(f).TrustedOperators(f.Ctx, &types.QueryTrustedOperatorsRequest{Pagination: page})
	require.NoError(t, err)
	return res
}

// Governance adds and removes trusted operators. Adding a member twice, or
// removing a non-member, fails and changes nothing; so does a signer that is
// neither the authority nor a holder of the action. The query lists the members in address order, with their
// count as the page response's total.
func TestTrustedOperators(t *testing.T) {
	f := keepertest.NewFixture(t)
	ms := newMsgServer(f)
	a, b, c := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	sorted := []string{a, b, c}
	sort.Strings(sorted)

	require.Empty(t, trustedQuery(t, f, nil).Operators)
	require.Zero(t, trustedQuery(t, f, nil).Pagination.Total)

	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err := ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{a, b}})
	require.NoError(t, err)
	ev := eventsOf(ctx, types.EventTypeTrustedOperatorsChanged)
	require.Len(t, ev, 1)
	require.Equal(t, a+","+b, attr(t, ev[0], types.AttributeKeyAdded))
	require.Equal(t, "", attr(t, ev[0], types.AttributeKeyRemoved))
	require.Equal(t, f.Authority, attr(t, ev[0], types.AttributeKeySigner))

	// Adding a member twice fails, adding none of the message's members.
	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{c, a}})
	require.ErrorIs(t, err, types.ErrAlreadyTrusted)
	has, err := f.Keeper.TrustedOperators.Has(f.Ctx, c)
	require.NoError(t, err)
	require.False(t, has, "all or nothing")
	// So does naming one twice in a message, or a non-authority signer.
	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{c, c}})
	require.Error(t, err)
	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: a, Operators: []string{c}})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority})
	require.Error(t, err, "no members")

	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{c}})
	require.NoError(t, err)
	res := trustedQuery(t, f, nil)
	require.Equal(t, sorted, res.Operators)
	require.Equal(t, uint64(3), res.Pagination.Total, "counted by default")
	res = trustedQuery(t, f, &query.PageRequest{Limit: 2, CountTotal: true})
	require.Equal(t, sorted[:2], res.Operators)
	require.Equal(t, uint64(3), res.Pagination.Total, "the count is of all members, not the page")
	require.NotEmpty(t, res.Pagination.NextKey)
	next := trustedQuery(t, f, &query.PageRequest{Key: res.Pagination.NextKey, Limit: 2})
	require.Equal(t, sorted[2:], next.Operators)
	require.Zero(t, trustedQuery(t, f, &query.PageRequest{Limit: 2}).Pagination.Total, "not counted unless asked, with a limit")

	// Removing a non-member fails, removing none.
	_, err = ms.RemoveTrustedOperators(f.Ctx, &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: []string{a, sample.AccAddress()}})
	require.ErrorIs(t, err, types.ErrNotTrusted)
	require.Equal(t, uint64(3), trustedQuery(t, f, nil).Pagination.Total)
	_, err = ms.RemoveTrustedOperators(f.Ctx, &types.MsgRemoveTrustedOperators{Signer: b, Operators: []string{a}})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.RemoveTrustedOperators(ctx, &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: []string{a}})
	require.NoError(t, err)
	ev = eventsOf(ctx, types.EventTypeTrustedOperatorsChanged)
	require.Len(t, ev, 1)
	require.Equal(t, "", attr(t, ev[0], types.AttributeKeyAdded))
	require.Equal(t, a, attr(t, ev[0], types.AttributeKeyRemoved))
	_, err = ms.RemoveTrustedOperators(f.Ctx, &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: []string{a}})
	require.ErrorIs(t, err, types.ErrNotTrusted, "removing twice")
	require.Equal(t, uint64(2), trustedQuery(t, f, nil).Pagination.Total)

	// The members survive export and import.
	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	want := []string{b, c}
	sort.Strings(want)
	require.Equal(t, want, gs.TrustedOperators)
}

// trustedGrantFixture is a module with an owner, a holder of trusted.add and
// a holder of trusted.remove, each granted by the owner.
type trustedGrantFixture struct {
	f                     *keepertest.Fixture
	ms                    types.MsgServer
	owner, adder, remover string
}

func newTrustedGrantFixture(t *testing.T) *trustedGrantFixture {
	t.Helper()
	f, ms, owner := setup(t)
	tg := &trustedGrantFixture{f: f, ms: ms, owner: owner, adder: sample.AccAddress(), remover: sample.AccAddress()}
	tg.grant(t, tg.adder, types.ActionTrustedAdd)
	tg.grant(t, tg.remover, types.ActionTrustedRemove)
	return tg
}

func (tg *trustedGrantFixture) grant(t *testing.T, grantee, action string) {
	t.Helper()
	_, err := tg.ms.GrantAccess(tg.f.Ctx, &types.MsgGrantAccess{Owner: tg.owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: action}}})
	require.NoError(t, err)
}

func (tg *trustedGrantFixture) add(signer string, members ...string) error {
	_, err := tg.ms.AddTrustedOperators(tg.f.Ctx, &types.MsgAddTrustedOperators{Signer: signer, Operators: members})
	return err
}

func (tg *trustedGrantFixture) remove(signer string, members ...string) error {
	_, err := tg.ms.RemoveTrustedOperators(tg.f.Ctx, &types.MsgRemoveTrustedOperators{Signer: signer, Operators: members})
	return err
}

func (tg *trustedGrantFixture) members(t *testing.T) []string {
	t.Helper()
	gs, err := tg.f.Keeper.ExportGenesis(tg.f.Ctx)
	require.NoError(t, err)
	return gs.TrustedOperators
}

// trusted.add and trusted.remove (unscoped, granted by the owner) let their
// holders change the trusted voter group as the module authority can. Each
// action allows its own message only; the owner has no bypass; a revoked
// grant stops working at once; governance keeps both.
func TestTrustedOperatorsByGrant(t *testing.T) {
	t.Run("a holder of trusted.add adds", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		a, b := sample.AccAddress(), sample.AccAddress()
		tg.f.Ctx = tg.f.Ctx.WithEventManager(sdk.NewEventManager())
		require.NoError(t, tg.add(tg.adder, a, b))
		want := []string{a, b}
		sort.Strings(want)
		require.Equal(t, want, tg.members(t))
		ev := eventsOf(tg.f.Ctx, types.EventTypeTrustedOperatorsChanged)
		require.Len(t, ev, 1)
		require.Equal(t, a+","+b, attr(t, ev[0], types.AttributeKeyAdded))
		require.Equal(t, tg.adder, attr(t, ev[0], types.AttributeKeySigner), "the event names the grantee")
		// The message's own rules are unchanged for a grantee.
		require.ErrorIs(t, tg.add(tg.adder, sample.AccAddress(), a), types.ErrAlreadyTrusted)
		require.Equal(t, want, tg.members(t), "all or none")
	})

	t.Run("a holder of trusted.remove removes", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		a, b := sample.AccAddress(), sample.AccAddress()
		require.NoError(t, tg.add(tg.f.Authority, a, b))
		tg.f.Ctx = tg.f.Ctx.WithEventManager(sdk.NewEventManager())
		require.NoError(t, tg.remove(tg.remover, a))
		require.Equal(t, []string{b}, tg.members(t))
		ev := eventsOf(tg.f.Ctx, types.EventTypeTrustedOperatorsChanged)
		require.Len(t, ev, 1)
		require.Equal(t, a, attr(t, ev[0], types.AttributeKeyRemoved))
		require.Equal(t, tg.remover, attr(t, ev[0], types.AttributeKeySigner))
		require.ErrorIs(t, tg.remove(tg.remover, b, a), types.ErrNotTrusted)
		require.Equal(t, []string{b}, tg.members(t), "all or none")
	})

	t.Run("an add holder cannot remove", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		a := sample.AccAddress()
		require.NoError(t, tg.add(tg.f.Authority, a))
		require.ErrorIs(t, tg.remove(tg.adder, a), types.ErrUnauthorized)
		require.Equal(t, []string{a}, tg.members(t))
	})

	t.Run("a remove holder cannot add", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		require.ErrorIs(t, tg.add(tg.remover, sample.AccAddress()), types.ErrUnauthorized)
		require.Empty(t, tg.members(t))
	})

	t.Run("no grant and not the authority", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		a, stranger := sample.AccAddress(), sample.AccAddress()
		require.NoError(t, tg.add(tg.f.Authority, a))
		require.ErrorIs(t, tg.add(stranger, sample.AccAddress()), types.ErrUnauthorized)
		require.ErrorIs(t, tg.remove(stranger, a), types.ErrUnauthorized)
		require.Equal(t, []string{a}, tg.members(t))
	})

	t.Run("the owner alone is refused", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		a := sample.AccAddress()
		require.NoError(t, tg.add(tg.f.Authority, a))
		require.ErrorIs(t, tg.add(tg.owner, sample.AccAddress()), types.ErrUnauthorized)
		require.ErrorIs(t, tg.remove(tg.owner, a), types.ErrUnauthorized)
		require.Equal(t, []string{a}, tg.members(t))
		// Granted the action like anyone else, it can.
		tg.grant(t, tg.owner, types.ActionTrustedRemove)
		require.NoError(t, tg.remove(tg.owner, a))
	})

	t.Run("governance can still do both", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		a := sample.AccAddress()
		require.NoError(t, tg.add(tg.f.Authority, a))
		require.Equal(t, []string{a}, tg.members(t))
		require.NoError(t, tg.remove(tg.f.Authority, a))
		require.Empty(t, tg.members(t))
	})

	t.Run("a revoked grant is refused at once", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		a := sample.AccAddress()
		require.NoError(t, tg.add(tg.adder, a))
		_, err := tg.ms.RevokeAccess(tg.f.Ctx, &types.MsgRevokeAccess{Owner: tg.owner, Grantee: tg.adder,
			Actions: []accesstypes.ActionScope{{Action: types.ActionTrustedAdd}}})
		require.NoError(t, err)
		require.ErrorIs(t, tg.add(tg.adder, sample.AccAddress()), types.ErrUnauthorized)
		_, err = tg.ms.RevokeAccess(tg.f.Ctx, &types.MsgRevokeAccess{Owner: tg.owner, Grantee: tg.remover,
			Actions: []accesstypes.ActionScope{{Action: types.ActionTrustedRemove}}})
		require.NoError(t, err)
		require.ErrorIs(t, tg.remove(tg.remover, a), types.ErrUnauthorized)
		require.Equal(t, []string{a}, tg.members(t))
	})

	t.Run("the actions take no scope", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		for _, action := range []string{types.ActionTrustedAdd, types.ActionTrustedRemove} {
			_, err := tg.ms.GrantAccess(tg.f.Ctx, &types.MsgGrantAccess{Owner: tg.owner, Grantee: sample.AccAddress(),
				Grants: []accesstypes.ActionScopes{{Action: action, Scopes: []string{"network"}}}})
			require.ErrorIs(t, err, accesstypes.ErrInvalidScope, action)
		}
	})
}

// A genesis carrying trusted.add and trusted.remove grants imports, exports
// the same, and the imported grants work; one with a scope is refused.
func TestTrustedGrantsGenesisRoundTrip(t *testing.T) {
	tg := newTrustedGrantFixture(t)
	a := sample.AccAddress()
	require.NoError(t, tg.add(tg.adder, a))
	exported, err := tg.f.Keeper.ExportGenesis(tg.f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	require.Contains(t, exported.Grants, accesstypes.Grant{Grantee: tg.adder, Action: types.ActionTrustedAdd})
	require.Contains(t, exported.Grants, accesstypes.Grant{Grantee: tg.remover, Action: types.ActionTrustedRemove})

	g := keepertest.NewFixtureWithTypes(t, distType("network"), distType("staking"))
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, exported))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)

	gms := newMsgServer(g)
	b := sample.AccAddress()
	_, err = gms.AddTrustedOperators(g.Ctx, &types.MsgAddTrustedOperators{Signer: tg.adder, Operators: []string{b}})
	require.NoError(t, err, "the imported trusted.add grant works")
	_, err = gms.RemoveTrustedOperators(g.Ctx, &types.MsgRemoveTrustedOperators{Signer: tg.remover, Operators: []string{a}})
	require.NoError(t, err, "the imported trusted.remove grant works")

	bad := *exported
	bad.Grants = append(append([]accesstypes.Grant{}, exported.Grants...),
		accesstypes.Grant{Grantee: sample.AccAddress(), Action: types.ActionTrustedAdd, Scope: "network"})
	require.Error(t, bad.Validate(), "a trusted action takes no scope")
}

// Neither trusted-operators message is fee-exempt: a grantee pays a normal fee.
func TestTrustedMessagesAreNotFeeExempt(t *testing.T) {
	for _, m := range types.FeeExemptMessages(types.FeeExemptionsConfig{VotingAgentMessages: true, SelfClaims: true}) {
		require.NotEqual(t, sdk.MsgTypeURL(&types.MsgAddTrustedOperators{}), m.TypeURL)
		require.NotEqual(t, sdk.MsgTypeURL(&types.MsgRemoveTrustedOperators{}), m.TypeURL)
	}
}
