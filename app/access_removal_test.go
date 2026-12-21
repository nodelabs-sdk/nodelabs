package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// accessRemovalMsgs are the three grant-removal messages of each module that
// embeds the access library (D-205, D-206, D-207): the owner's revoke with
// all and clear, and the holder's renounce with all.
func accessRemovalMsgs(owner, holder sdk.AccAddress) []sdk.Msg {
	o, h := owner.String(), holder.String()
	return []sdk.Msg{
		&distrotypes.MsgRevokeAccess{Owner: o, Grantee: h, All: true},
		&distrotypes.MsgClearAccess{Owner: o},
		&distrotypes.MsgRenounceAccess{Grantee: h, All: true},
		&licensetypes.MsgRevokeAccess{Owner: o, Grantee: h, All: true},
		&licensetypes.MsgClearAccess{Owner: o},
		&licensetypes.MsgRenounceAccess{Grantee: h, All: true},
		&networktypes.MsgRevokeAccess{Owner: o, Grantee: h, All: true},
		&networktypes.MsgClearAccess{Owner: o},
		&networktypes.MsgRenounceAccess{Grantee: h, All: true},
	}
}

// Each removal message has a handler, is signed by the owner (revoke and
// clear) or by the holder (renounce), and is not fee-exempt.
func TestAccessRemovalMsgsRouteSignAndPay(t *testing.T) {
	app := newTestApp(t)
	owner, holder := newTestAccount().addr, newTestAccount().addr
	for _, msg := range accessRemovalMsgs(owner, holder) {
		url := sdk.MsgTypeURL(msg)
		require.NotNil(t, app.MsgServiceRouter().Handler(msg), url)
		signers, _, err := app.AppCodec().GetMsgV1Signers(msg)
		require.NoError(t, err, url)
		want := owner
		switch msg.(type) {
		case *distrotypes.MsgRenounceAccess, *licensetypes.MsgRenounceAccess, *networktypes.MsgRenounceAccess:
			want = holder
		}
		require.Equal(t, [][]byte{want}, signers, url)
		require.False(t, app.FeeExemptGate.IsFeeExempt(url), url)
	}
}

// In real blocks: each removal message sent with no fee is refused for its
// fee; with a fee, a holder renounces, the owner revokes all and clears,
// and a non-owner's clear is refused by the module. It runs in its own
// process, as the other block-level app tests do: the EVM module's global
// configuration can be set only once per process.
func TestAccessRemovalMsgsInABlock(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newAppFixture(t)
	owner, holder, stranger := newTestAccount(), newTestAccount(), newTestAccount()
	for _, a := range []testAccount{owner, holder, stranger} {
		f.fund(t, a.addr)
	}

	ctx := f.uncachedCtx()
	o, h := owner.addr.String(), holder.addr.String()
	dp, err := f.app.DistroKeeper.GetParams(ctx)
	require.NoError(t, err)
	dp.Owner = o
	require.NoError(t, f.app.DistroKeeper.Params.Set(ctx, dp))
	lp, err := f.app.LicenseKeeper.GetParams(ctx)
	require.NoError(t, err)
	lp.Owner = o
	require.NoError(t, f.app.LicenseKeeper.Params.Set(ctx, lp))
	np, err := f.app.NetworkKeeper.GetParams(ctx)
	require.NoError(t, err)
	np.Owner = o
	require.NoError(t, f.app.NetworkKeeper.Params.Set(ctx, np))
	// grant gives holder one grant in each module, written directly.
	grant := func() {
		ctx := f.uncachedCtx()
		require.NoError(t, f.app.DistroKeeper.Grants.Set(ctx, h, distrotypes.ActionTrustedAdd, ""))
		require.NoError(t, f.app.LicenseKeeper.Grants.Set(ctx, h, licensetypes.ActionCreateType, ""))
		require.NoError(t, f.app.NetworkKeeper.Grants.Set(ctx, h, networktypes.ActionWalletCreate, ""))
		f.nextBlock(t)
	}
	holds := func() []bool {
		ctx := f.queryCtx()
		return []bool{
			f.app.DistroKeeper.Grants.Can(ctx, h, distrotypes.ActionTrustedAdd, ""),
			f.app.LicenseKeeper.Grants.Can(ctx, h, licensetypes.ActionCreateType, ""),
			f.app.NetworkKeeper.Grants.Can(ctx, h, networktypes.ActionWalletCreate, ""),
		}
	}
	grant()
	require.Equal(t, []bool{true, true, true}, holds())

	msgs := accessRemovalMsgs(owner.addr, holder.addr)
	signerOf := func(i int) testAccount {
		if i%3 == 2 {
			return holder
		}
		return owner
	}
	for i, msg := range msgs {
		res := f.nextBlock(t, f.signTx(t, signerOf(i), 500_000, nil, msg))[0]
		requireCode(t, sdkerrors.ErrInsufficientFee, res.Code, res.Codespace, res.Log)
	}
	require.Equal(t, []bool{true, true, true}, holds(), "a refused message removes nothing")

	// Renounce, revoke with all and clear each remove the holder's grant.
	for kind := 2; kind >= 0; kind-- {
		for m := 0; m < 3; m++ {
			i := m*3 + kind
			res := f.paid(t, signerOf(i), msgs[i])
			require.Zero(t, res.Code, "%s: %s", sdk.MsgTypeURL(msgs[i]), res.Log)
		}
		require.Equal(t, []bool{false, false, false}, holds(), "kind %d", kind)
		grant()
	}

	// A non-owner's clear is refused by each module, and removes nothing.
	for _, msg := range []sdk.Msg{
		&distrotypes.MsgClearAccess{Owner: stranger.addr.String()},
		&licensetypes.MsgClearAccess{Owner: stranger.addr.String()},
		&networktypes.MsgClearAccess{Owner: stranger.addr.String()},
	} {
		res := f.paid(t, stranger, msg)
		require.NotZero(t, res.Code, sdk.MsgTypeURL(msg))
		require.Contains(t, res.Log, "is not the owner", sdk.MsgTypeURL(msg))
	}
	require.Equal(t, []bool{true, true, true}, holds())
}
