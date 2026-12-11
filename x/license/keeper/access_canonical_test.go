package keeper_test

import (
	"strings"
	"testing"

	"cosmossdk.io/math"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/stretchr/testify/require"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// The attack this file pins down: an all-uppercase bech32 address decodes to
// the same account and therefore authenticates as it, but grants are keyed on
// the address string. A grant filed under the uppercase alias would be
// exercisable by its holder yet invisible to a revoke or an audit query using
// the canonical form — and RevokeFrom reports a miss as success, so the owner
// would see a successful revoke and an empty grant list while the grant was
// still live.
//
// Every write path that could create such a grant must reject it.

func TestGrantAccessRejectsNonCanonicalGrantee(t *testing.T) {
	f, ms, ctx, owner := setupWithOwner(t)
	seedType(t, f, "node.license")

	grantee := sample.AccAddress()
	alias := strings.ToUpper(grantee)

	// ValidateBasic is the first gate.
	require.ErrorContains(t, (&types.MsgGrantAccess{
		Owner:   owner,
		Grantee: alias,
		Grants:  []accesstypes.ActionScopes{{Action: types.ActionIssue, Scopes: []string{"node.license"}}},
	}).ValidateBasic(), "not in canonical form")

	// The handler is gated independently, so a caller reaching the msg server
	// directly is refused too.
	_, err := ms.GrantAccess(ctx, &types.MsgGrantAccess{
		Owner:   owner,
		Grantee: alias,
		Grants:  []accesstypes.ActionScopes{{Action: types.ActionIssue, Scopes: []string{"node.license"}}},
	})
	require.ErrorContains(t, err, "not in canonical form")

	// Neither encoding gained a grant.
	for _, key := range []string{alias, grantee} {
		has, err := f.Keeper.Grants.HasGrant(ctx, key, types.ActionIssue, "node.license")
		require.NoError(t, err)
		require.False(t, has, key)
	}
}

func TestRevokeAccessRejectsNonCanonicalGrantee(t *testing.T) {
	f, ms, ctx, owner := setupWithOwner(t)
	seedType(t, f, "node.license")
	grantee := sample.AccAddress()
	f.Grant(t, grantee, types.ActionIssue, "node.license")

	// RevokeAccess previously validated the grantee not at all, so an alias
	// reached RevokeFrom and returned success having removed nothing.
	_, err := ms.RevokeAccess(ctx, &types.MsgRevokeAccess{
		Owner:   owner,
		Grantee: strings.ToUpper(grantee),
		Actions: []accesstypes.ActionScope{{Action: types.ActionIssue, Scope: "node.license"}},
	})
	require.ErrorContains(t, err, "not in canonical form")

	// The real grant is untouched, and the caller was told the revoke failed
	// rather than being handed a false success.
	has, err := f.Keeper.Grants.HasGrant(ctx, grantee, types.ActionIssue, "node.license")
	require.NoError(t, err)
	require.True(t, has)
}

func TestTransferOwnershipRejectsNonCanonicalNewOwner(t *testing.T) {
	f, ms, ctx, owner := setupWithOwner(t)
	newOwner := sample.AccAddress()

	// Params.Owner is compared by string equality, so an alias here would
	// install an owner that its own key holder could not match.
	_, err := ms.TransferOwnership(ctx, &types.MsgTransferOwnership{
		Owner:    owner,
		NewOwner: strings.ToUpper(newOwner),
	})
	require.ErrorContains(t, err, "not in canonical form")

	params, err := f.Keeper.GetParams(ctx)
	require.NoError(t, err)
	require.Equal(t, owner, params.Owner)
}

func TestUpdateParamsRejectsNonCanonicalOwner(t *testing.T) {
	f, ms, ctx, _ := setupWithOwner(t)

	_, err := ms.UpdateParams(ctx, &types.MsgUpdateParams{
		Authority: f.Authority,
		Params:    types.Params{Owner: strings.ToUpper(sample.AccAddress())},
	})
	require.ErrorContains(t, err, "not in canonical form")
}

// Genesis is the remaining write path into the grant store.
func TestGenesisRejectsNonCanonicalGrantee(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.Grants = []accesstypes.Grant{
		{Grantee: strings.ToUpper(sample.AccAddress()), Action: types.ActionCreateType},
	}
	require.ErrorContains(t, gs.Validate(), "not in canonical form")
}

// The canonical form must still work everywhere, or the fix is a regression.
func TestCanonicalAddressesStillAccepted(t *testing.T) {
	f, ms, ctx, owner := setupWithOwner(t)
	seedType(t, f, "node.license")
	grantee := sample.AccAddress()

	_, err := ms.GrantAccess(ctx, &types.MsgGrantAccess{
		Owner:   owner,
		Grantee: grantee,
		Grants:  []accesstypes.ActionScopes{{Action: types.ActionIssue, Scopes: []string{"node.license"}}},
	})
	require.NoError(t, err)

	has, err := f.Keeper.Grants.HasGrant(ctx, grantee, types.ActionIssue, "node.license")
	require.NoError(t, err)
	require.True(t, has)

	_, err = ms.RevokeAccess(ctx, &types.MsgRevokeAccess{
		Owner:   owner,
		Grantee: grantee,
		Actions: []accesstypes.ActionScope{{Action: types.ActionIssue, Scope: "node.license"}},
	})
	require.NoError(t, err)

	has, err = f.Keeper.Grants.HasGrant(ctx, grantee, types.ActionIssue, "node.license")
	require.NoError(t, err)
	require.False(t, has, "a canonical revoke must actually remove the grant")
}

// Holders are keyed by the address string too: an upper-case alias would give
// one account a second license index, count and vote weight, each under its
// own cap. Issue and genesis must both refuse it.
func TestIssueLicensesRejectsNonCanonicalHolder(t *testing.T) {
	f, ms, ctx, owner := setupWithOwner(t)
	seedType(t, f, "node.license")
	f.Grant(t, owner, types.ActionIssue, "node.license")
	_, err := ms.UpdateVoteSettings(ctx, &types.MsgUpdateVoteSettings{
		Authority:    f.Authority,
		VoteSettings: types.VoteSettings{Weights: []types.LicenseTypeVoteWeight{{LicenseTypeId: "node.license", Weight: 4}}, MaxWeightPerHolder: 5},
	})
	require.NoError(t, err)

	holder := sample.AccAddress()
	alias := strings.ToUpper(holder)
	msg := &types.MsgIssueLicenses{Issuer: owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node.license", Holder: alias, StartDate: "2026-01-01", Count: 1},
	}}

	// ValidateBasic is the first gate; the handler is gated independently.
	require.ErrorContains(t, msg.ValidateBasic(), "not in canonical form")
	_, err = ms.IssueLicenses(ctx, msg)
	require.ErrorContains(t, err, "not in canonical form")

	for _, key := range []string{alias, holder} {
		n, err := f.Keeper.CountActiveLicenses(ctx, key, []string{"node.license"}, 0)
		require.NoError(t, err)
		require.Zero(t, n, key)
		w, err := f.Keeper.GetHolderVoteWeight(ctx, key)
		require.NoError(t, err)
		require.Zero(t, w, key)
	}
}

// The audit's case: one account's two licenses of weight 4 under cap 5, one
// spelled lower case and one upper case, would import as two holders (total
// 8) instead of one (weight 8, capped 5, total 5).
func TestGenesisRejectsNonCanonicalHolder(t *testing.T) {
	holder := sample.AccAddress()
	gs := types.DefaultGenesis()
	zero := math.ZeroInt()
	gs.LicenseTypes = []types.LicenseType{{Id: "node", MaxSupply: zero, IssuedCount: math.NewInt(2), ActiveCount: math.NewInt(2), RevokedCount: zero}}
	gs.Licenses = []types.License{
		{Id: 1, Type: "node", Holder: holder, StartDate: "2026-01-01", Status: types.StatusActive},
		{Id: 2, Type: "node", Holder: strings.ToUpper(holder), StartDate: "2026-01-01", Status: types.StatusActive},
	}
	gs.NextLicenseId = 3
	gs.VoteSettings = types.VoteSettings{Weights: []types.LicenseTypeVoteWeight{{LicenseTypeId: "node", Weight: 4}}, MaxWeightPerHolder: 5}
	require.ErrorContains(t, gs.Validate(), "not in canonical form")

	// With both spelled canonically it is valid and imports as one holder.
	gs.Licenses[1].Holder = holder
	require.NoError(t, gs.Validate())
	k, ctx := keepertest.LicenseKeeper(t)
	require.NoError(t, k.InitGenesis(ctx, gs))
	w, err := k.GetHolderVoteWeight(ctx, holder)
	require.NoError(t, err)
	require.Equal(t, uint64(8), w)
	total, err := k.GetTotalCappedVoteWeight(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(5), total)
}

// The holder queries canonicalise their input: an upper-case alias reads the
// same account, and an address that does not decode is rejected.
func TestHolderQueriesCanonicaliseHolder(t *testing.T) {
	f, ms, ctx, owner := setupWithOwner(t)
	seedType(t, f, "node.license")
	f.Grant(t, owner, types.ActionIssue, "node.license")
	_, err := ms.UpdateVoteSettings(ctx, &types.MsgUpdateVoteSettings{
		Authority:    f.Authority,
		VoteSettings: types.VoteSettings{Weights: []types.LicenseTypeVoteWeight{{LicenseTypeId: "node.license", Weight: 3}}},
	})
	require.NoError(t, err)
	holder := sample.AccAddress()
	_, err = ms.IssueLicenses(ctx, &types.MsgIssueLicenses{Issuer: owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node.license", Holder: holder, StartDate: "2026-01-01", Count: 2},
	}})
	require.NoError(t, err)

	q := keeper.NewQuerier(f.Keeper)
	for _, in := range []string{holder, strings.ToUpper(holder)} {
		hw, err := q.HolderVoteWeight(ctx, &types.QueryHolderVoteWeightRequest{Holder: in})
		require.NoError(t, err)
		require.Equal(t, uint64(6), hw.Weight, in)
		byHolder, err := q.LicensesByHolder(ctx, &types.QueryLicensesByHolderRequest{Holder: in})
		require.NoError(t, err)
		require.Len(t, byHolder.Licenses, 2, in)
		byBoth, err := q.LicensesByHolderAndType(ctx, &types.QueryLicensesByHolderAndTypeRequest{Holder: in, TypeId: "node.license"})
		require.NoError(t, err)
		require.Len(t, byBoth.Licenses, 2, in)
	}

	_, err = q.HolderVoteWeight(ctx, &types.QueryHolderVoteWeightRequest{Holder: "not-an-address"})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidAddress)
	_, err = q.LicensesByHolder(ctx, &types.QueryLicensesByHolderRequest{Holder: "not-an-address"})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidAddress)
	_, err = q.LicensesByHolderAndType(ctx, &types.QueryLicensesByHolderAndTypeRequest{Holder: "not-an-address", TypeId: "node.license"})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidAddress)
}
