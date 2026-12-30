package keeper_test

import (
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func trustedQuery(t *testing.T, f *keepertest.Fixture) []string {
	t.Helper()
	res, err := queryServer(f).TrustedOperators(f.Ctx, &types.QueryTrustedOperatorsRequest{})
	require.NoError(t, err)
	return res.Operators
}

// Governance adds and removes trusted operators. Adding a member twice, or
// removing a non-member, fails and changes nothing; so does a signer that is
// neither the authority nor a holder of the action. The query lists every
// member in address order, with no pages.
func TestTrustedOperators(t *testing.T) {
	f := keepertest.NewFixture(t)
	ms := newMsgServer(f)
	a, b, c := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	sorted := []string{a, b, c}
	sort.Strings(sorted)

	require.Empty(t, trustedQuery(t, f))

	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err := ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{a, b}})
	require.NoError(t, err)
	require.Equal(t, []string{a + " " + f.Authority, b + " " + f.Authority}, operatorEvents(ctx, types.EventTypeTrustedOperatorAdded))

	// Adding a member twice fails, adding none of the message's members.
	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{c, a}})
	require.ErrorIs(t, err, types.ErrAlreadyTrusted)
	has, err := f.Keeper.TrustedOperators.Has(f.Ctx, c)
	require.NoError(t, err)
	require.False(t, has, "all or nothing")
	// So does naming one twice in a message, or a non-authority signer.
	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{c, c}})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: a, Operators: []string{c}})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority})
	require.Error(t, err, "no members")

	_, err = ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{c}})
	require.NoError(t, err)
	require.Equal(t, sorted, trustedQuery(t, f))

	// Removing a non-member fails, removing none.
	_, err = ms.RemoveTrustedOperators(f.Ctx, &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: []string{a, sample.AccAddress()}})
	require.ErrorIs(t, err, types.ErrNotTrusted)
	require.Len(t, trustedQuery(t, f), 3)
	_, err = ms.RemoveTrustedOperators(f.Ctx, &types.MsgRemoveTrustedOperators{Signer: b, Operators: []string{a}})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.RemoveTrustedOperators(ctx, &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: []string{a}})
	require.NoError(t, err)
	require.Equal(t, []string{a + " " + f.Authority}, operatorEvents(ctx, types.EventTypeTrustedOperatorRemoved))
	require.Empty(t, operatorEvents(ctx, types.EventTypeTrustedOperatorAdded))
	_, err = ms.RemoveTrustedOperators(f.Ctx, &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: []string{a}})
	require.ErrorIs(t, err, types.ErrNotTrusted, "removing twice")
	require.Len(t, trustedQuery(t, f), 2)

	// The members survive export and import.
	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	want := []string{b, c}
	sort.Strings(want)
	require.Equal(t, want, gs.TrustedOperators)
}

// trustedGrantFixture is a module with an owner, a holder of trusted.operators.add and
// a holder of trusted.operators.remove, each granted by the owner.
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

// trusted.operators.add and trusted.operators.remove (unscoped, granted by the owner) let their
// holders change the trusted voter group as the module authority can. Each
// action allows its own message only; the owner has no bypass; a revoked
// grant stops working at once; governance keeps both.
func TestTrustedOperatorsByGrant(t *testing.T) {
	t.Run("a holder of trusted.operators.add adds", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		a, b := sample.AccAddress(), sample.AccAddress()
		tg.f.Ctx = tg.f.Ctx.WithEventManager(sdk.NewEventManager())
		require.NoError(t, tg.add(tg.adder, a, b))
		want := []string{a, b}
		sort.Strings(want)
		require.Equal(t, want, tg.members(t))
		require.Equal(t, []string{a + " " + tg.adder, b + " " + tg.adder}, operatorEvents(tg.f.Ctx, types.EventTypeTrustedOperatorAdded),
			"the events name the grantee")
		// The message's own rules are unchanged for a grantee.
		require.ErrorIs(t, tg.add(tg.adder, sample.AccAddress(), a), types.ErrAlreadyTrusted)
		require.Equal(t, want, tg.members(t), "all or none")
	})

	t.Run("a holder of trusted.operators.remove removes", func(t *testing.T) {
		tg := newTrustedGrantFixture(t)
		a, b := sample.AccAddress(), sample.AccAddress()
		require.NoError(t, tg.add(tg.f.Authority, a, b))
		tg.f.Ctx = tg.f.Ctx.WithEventManager(sdk.NewEventManager())
		require.NoError(t, tg.remove(tg.remover, a))
		require.Equal(t, []string{b}, tg.members(t))
		require.Equal(t, []string{a + " " + tg.remover}, operatorEvents(tg.f.Ctx, types.EventTypeTrustedOperatorRemoved))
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

// A genesis carrying trusted.operators.add and trusted.operators.remove grants imports, exports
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
	require.NoError(t, err, "the imported trusted.operators.add grant works")
	_, err = gms.RemoveTrustedOperators(g.Ctx, &types.MsgRemoveTrustedOperators{Signer: tg.remover, Operators: []string{a}})
	require.NoError(t, err, "the imported trusted.operators.remove grant works")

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

// More than a page's worth of members, 150, all come in one answer, in
// address order: the list is not paginated.
func TestTrustedOperatorsManyMembers(t *testing.T) {
	f := keepertest.NewFixture(t)
	ms := newMsgServer(f)
	members := make([]string, 150)
	for i := range members {
		members[i] = sample.AccAddress()
	}
	_, err := ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: members})
	require.NoError(t, err)
	sort.Strings(members)
	require.Equal(t, members, trustedQuery(t, f))
}

// operatorEvents returns the events of eventType on ctx, each as "operator
// signer", in the order emitted. It fails the test if an event has any other
// field.
func operatorEvents(ctx sdk.Context, eventType string) []string {
	var out []string
	for _, ev := range ctx.EventManager().Events() {
		if ev.Type != eventType {
			continue
		}
		keys := make([]string, 0, len(ev.Attributes))
		vals := map[string]string{}
		for _, a := range ev.Attributes {
			keys = append(keys, a.Key)
			vals[a.Key] = a.Value
		}
		if len(keys) != 2 || keys[0] != types.AttributeKeyOperator || keys[1] != types.AttributeKeySigner {
			return []string{"unexpected fields: " + fmt.Sprint(keys)}
		}
		out = append(out, vals[types.AttributeKeyOperator]+" "+vals[types.AttributeKeySigner])
	}
	return out
}

// Adding three operators emits three trusted_operator_added events and
// removing two emits two trusted_operator_removed, one per operator in the
// message's order (not address order), each with only the operator and the
// signer. A message that fails, for any of its checks, emits none and
// changes nothing.
func TestTrustedOperatorEvents(t *testing.T) {
	f := keepertest.NewFixture(t)
	ms := newMsgServer(f)
	ops := []string{sample.AccAddress(), sample.AccAddress(), sample.AccAddress()}
	sort.Sort(sort.Reverse(sort.StringSlice(ops))) // not address order

	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err := ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: ops})
	require.NoError(t, err)
	want := make([]string, len(ops))
	for i, op := range ops {
		want[i] = op + " " + f.Authority
	}
	require.Equal(t, want, operatorEvents(ctx, types.EventTypeTrustedOperatorAdded))
	require.Empty(t, operatorEvents(ctx, types.EventTypeTrustedOperatorRemoved))

	ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.RemoveTrustedOperators(ctx, &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: []string{ops[2], ops[0]}})
	require.NoError(t, err)
	require.Equal(t, []string{ops[2] + " " + f.Authority, ops[0] + " " + f.Authority},
		operatorEvents(ctx, types.EventTypeTrustedOperatorRemoved))
	require.Empty(t, operatorEvents(ctx, types.EventTypeTrustedOperatorAdded))

	// Failures: the last operator in each list is the one that fails, so
	// an event emitted before the check would show.
	newOp := sample.AccAddress()
	for name, send := range map[string]func(ctx sdk.Context) error{
		"add one already trusted": func(ctx sdk.Context) error {
			_, err := ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{newOp, ops[1]}})
			return err
		},
		"add one twice": func(ctx sdk.Context) error {
			_, err := ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{newOp, newOp}})
			return err
		},
		"add by a stranger": func(ctx sdk.Context) error {
			_, err := ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: newOp, Operators: []string{newOp}})
			return err
		},
		"remove one not trusted": func(ctx sdk.Context) error {
			_, err := ms.RemoveTrustedOperators(ctx, &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: []string{ops[1], newOp}})
			return err
		},
		"remove one twice": func(ctx sdk.Context) error {
			_, err := ms.RemoveTrustedOperators(ctx, &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: []string{ops[1], ops[1]}})
			return err
		},
	} {
		before := trustedQuery(t, f)
		ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
		require.Error(t, send(ctx), name)
		require.Empty(t, ctx.EventManager().Events(), name)
		require.Equal(t, before, trustedQuery(t, f), name)
	}
}

// A repeated operator fails both messages with ErrInvalidRequest, naming
// the address; an invalid one fails with ErrInvalidAddress, even after a
// repeat. Either way nothing changes. The same check refuses a genesis
// with a repeated trusted operator.
func TestTrustedOperatorRepeated(t *testing.T) {
	f := keepertest.NewFixture(t)
	ms := newMsgServer(f)
	held := sample.AccAddress()
	_, err := ms.AddTrustedOperators(f.Ctx, &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: []string{held}})
	require.NoError(t, err)
	a := sample.AccAddress()

	send := map[string]func(ops []string) (error, error){
		"add": func(ops []string) (error, error) {
			m := &types.MsgAddTrustedOperators{Signer: f.Authority, Operators: ops}
			_, err := ms.AddTrustedOperators(f.Ctx, m)
			return m.ValidateBasic(), err
		},
		"remove": func(ops []string) (error, error) {
			m := &types.MsgRemoveTrustedOperators{Signer: f.Authority, Operators: ops}
			_, err := ms.RemoveTrustedOperators(f.Ctx, m)
			return m.ValidateBasic(), err
		},
	}
	for name, s := range send {
		other := a
		if name == "remove" {
			other = held
		}
		basic, err := s([]string{other, held, other})
		for _, e := range []error{basic, err} {
			require.ErrorIs(t, e, sdkerrors.ErrInvalidRequest, name)
			require.NotErrorIs(t, e, types.ErrInvalidAddress, name)
			require.ErrorContains(t, e, "trusted operator "+other+" is listed twice", name)
		}
		basic, err = s([]string{other, other, "cosmos1nope"})
		require.ErrorIs(t, basic, types.ErrInvalidAddress, name)
		require.ErrorIs(t, err, types.ErrInvalidAddress, name)
		require.Equal(t, []string{held}, trustedQuery(t, f), name)
	}

	gs := types.DefaultGenesis()
	gs.TrustedOperators = []string{a, held, a}
	err = gs.Validate()
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	require.ErrorContains(t, err, a)
	g := keepertest.NewFixture(t)
	require.Error(t, g.Keeper.InitGenesis(g.Ctx, gs), "an imported genesis is refused")
}
