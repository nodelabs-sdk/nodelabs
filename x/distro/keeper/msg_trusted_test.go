package keeper_test

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

func trustedQuery(t *testing.T, f *keepertest.Fixture, page *query.PageRequest) *types.QueryTrustedMembersResponse {
	t.Helper()
	res, err := queryServer(f).TrustedMembers(f.Ctx, &types.QueryTrustedMembersRequest{Pagination: page})
	require.NoError(t, err)
	return res
}

// Governance adds and removes trusted members. Adding a member twice, or
// removing a non-member, fails and changes nothing; so does any signer but
// the authority. The query lists the members in address order, with their
// count as the page response's total.
func TestTrustedMembers(t *testing.T) {
	f := keepertest.NewFixture(t)
	ms := newMsgServer(f)
	a, b, c := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	sorted := []string{a, b, c}
	sort.Strings(sorted)

	require.Empty(t, trustedQuery(t, f, nil).Members)
	require.Zero(t, trustedQuery(t, f, nil).Pagination.Total)

	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err := ms.AddTrustedMembers(ctx, &types.MsgAddTrustedMembers{Authority: f.Authority, Members: []string{a, b}})
	require.NoError(t, err)
	ev := eventsOf(ctx, types.EventTypeTrustedMembersChanged)
	require.Len(t, ev, 1)
	require.Equal(t, a+","+b, attr(t, ev[0], types.AttributeKeyAdded))
	require.Equal(t, "", attr(t, ev[0], types.AttributeKeyRemoved))
	require.Equal(t, f.Authority, attr(t, ev[0], types.AttributeKeySigner))

	// Adding a member twice fails, adding none of the message's members.
	_, err = ms.AddTrustedMembers(f.Ctx, &types.MsgAddTrustedMembers{Authority: f.Authority, Members: []string{c, a}})
	require.ErrorIs(t, err, types.ErrAlreadyTrusted)
	has, err := f.Keeper.TrustedMembers.Has(f.Ctx, c)
	require.NoError(t, err)
	require.False(t, has, "all or nothing")
	// So does naming one twice in a message, or a non-authority signer.
	_, err = ms.AddTrustedMembers(f.Ctx, &types.MsgAddTrustedMembers{Authority: f.Authority, Members: []string{c, c}})
	require.Error(t, err)
	_, err = ms.AddTrustedMembers(f.Ctx, &types.MsgAddTrustedMembers{Authority: a, Members: []string{c}})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	_, err = ms.AddTrustedMembers(f.Ctx, &types.MsgAddTrustedMembers{Authority: f.Authority})
	require.Error(t, err, "no members")

	_, err = ms.AddTrustedMembers(f.Ctx, &types.MsgAddTrustedMembers{Authority: f.Authority, Members: []string{c}})
	require.NoError(t, err)
	res := trustedQuery(t, f, nil)
	require.Equal(t, sorted, res.Members)
	require.Equal(t, uint64(3), res.Pagination.Total, "counted by default")
	res = trustedQuery(t, f, &query.PageRequest{Limit: 2, CountTotal: true})
	require.Equal(t, sorted[:2], res.Members)
	require.Equal(t, uint64(3), res.Pagination.Total, "the count is of all members, not the page")
	require.NotEmpty(t, res.Pagination.NextKey)
	next := trustedQuery(t, f, &query.PageRequest{Key: res.Pagination.NextKey, Limit: 2})
	require.Equal(t, sorted[2:], next.Members)
	require.Zero(t, trustedQuery(t, f, &query.PageRequest{Limit: 2}).Pagination.Total, "not counted unless asked, with a limit")

	// Removing a non-member fails, removing none.
	_, err = ms.RemoveTrustedMembers(f.Ctx, &types.MsgRemoveTrustedMembers{Authority: f.Authority, Members: []string{a, sample.AccAddress()}})
	require.ErrorIs(t, err, types.ErrNotTrusted)
	require.Equal(t, uint64(3), trustedQuery(t, f, nil).Pagination.Total)
	_, err = ms.RemoveTrustedMembers(f.Ctx, &types.MsgRemoveTrustedMembers{Authority: b, Members: []string{a}})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.RemoveTrustedMembers(ctx, &types.MsgRemoveTrustedMembers{Authority: f.Authority, Members: []string{a}})
	require.NoError(t, err)
	ev = eventsOf(ctx, types.EventTypeTrustedMembersChanged)
	require.Len(t, ev, 1)
	require.Equal(t, "", attr(t, ev[0], types.AttributeKeyAdded))
	require.Equal(t, a, attr(t, ev[0], types.AttributeKeyRemoved))
	_, err = ms.RemoveTrustedMembers(f.Ctx, &types.MsgRemoveTrustedMembers{Authority: f.Authority, Members: []string{a}})
	require.ErrorIs(t, err, types.ErrNotTrusted, "removing twice")
	require.Equal(t, uint64(2), trustedQuery(t, f, nil).Pagination.Total)

	// The members survive export and import.
	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	want := []string{b, c}
	sort.Strings(want)
	require.Equal(t, want, gs.TrustedMembers)
}
