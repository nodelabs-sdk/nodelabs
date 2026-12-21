package keeper_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	distrov2 "github.com/nodelabs-sdk/nodelabs/api/distro/v2"
	"github.com/nodelabs-sdk/nodelabs/x/distro"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Wallet holds are each network's own code (D-204): no message or query
// names them, the module's only claim reason is claim.already_paid, and
// genesis fields 22 and 23 are retired: a genesis that still carries
// wallet_holds, even an empty list, is refused when it is parsed, since the
// JSON codec refuses an unknown field. The default genesis, and one that
// drops the field, parse and import.
func TestNoWalletHolds(t *testing.T) {
	for _, m := range distrov2.Msg_ServiceDesc.Methods {
		require.NotContains(t, strings.ToLower(m.MethodName), "wallet")
	}
	for _, m := range distrov2.Query_ServiceDesc.Methods {
		require.NotContains(t, strings.ToLower(m.MethodName), "wallet")
	}
	require.Equal(t, []string{types.ReasonAlreadyPaid}, types.ModuleClaimReasons)
	require.NotContains(t, types.ModuleActionCategories, "wallet")

	f := keepertest.NewFixture(t)
	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())
	def := cdc.MustMarshalJSON(types.DefaultGenesis())
	require.NotContains(t, string(def), "wallet")
	for _, field := range []string{"wallet_holds", "wallet_hold_history"} {
		for _, v := range []string{`[]`, `[{"wallet":"` + sample.AccAddress() + `"}]`} {
			var obj map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(def, &obj))
			obj[field] = json.RawMessage(v)
			old, err := json.Marshal(obj)
			require.NoError(t, err)
			var gs types.GenesisState
			require.ErrorContains(t, cdc.UnmarshalJSON(old, &gs), field, "%s %s", field, v)
			require.Error(t, distro.AppModuleBasic{}.ValidateGenesis(cdc, nil, old), "%s %s", field, v)
		}
	}
	gs := types.GenesisState{}
	require.NoError(t, cdc.UnmarshalJSON(def, &gs))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, &gs))
}

// With no claim check of its own a network has no way to make a reward
// ineligible: the module refuses nothing for who the recipient is. With
// one, the network's check is the only refusal, and its reasons are the
// only ones beside claim.already_paid. Nov 15's leaf 2 is recipients[2]'s.
func TestOnlyTheNetworkRefusesARecipient(t *testing.T) {
	rc := newRulesChain(t)
	rc.hold.HeldWallets[rc.recipients[2]] = true
	_, err := rc.claim(t, "2026-11-25T01:00:00Z", claimOf(sample.AccAddress(), rc.tr15.item(2)))
	require.ErrorIs(t, err, types.ErrClaimIneligible)
	require.ErrorContains(t, err, "("+reasonWallet+")")
	delete(rc.hold.HeldWallets, rc.recipients[2])
	res, err := rc.claim(t, "2026-11-25T01:01:00Z", claimOf(sample.AccAddress(), rc.tr15.item(2)))
	require.NoError(t, err, "released by the network, nothing in the module holds it")
	require.Equal(t, []string{"2026-11-15/2:PAID"}, outcomes(res))

	// The same reward on a chain with no claim check: always paid.
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, sample.AccAddress(), "network.node.lite", 5))
	require.Nil(t, lc.ClaimCheck)
	_, err = lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(tr.specs[0].recipient, 0, 1, 2))
	require.NoError(t, err)
}

// The wallet category is freed for networks (D-204): a network action
// named wallet.something builds, is listed and is granted like any other
// network action.
func TestNetworkWalletActionAccepted(t *testing.T) {
	f, _, owner := setup(t)
	f.SetNetworkActions(types.NetworkAction{Name: "wallet.freeze"}, types.NetworkAction{Name: "wallet.hold"})
	ms := newMsgServer(f)
	grantee := sample.AccAddress()
	_, err := ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: "wallet.freeze"}, {Action: "wallet.hold"}}})
	require.NoError(t, err)
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, "wallet.freeze", ""))
	require.NoError(t, f.Keeper.RequireAction(f.Ctx, grantee, "wallet.hold", ""))
	_, err = ms.GrantAccess(f.Ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee,
		Grants: []accesstypes.ActionScopes{{Action: "wallet.release"}}})
	require.ErrorIs(t, err, accesstypes.ErrInvalidAction, "an action no one defines stays invalid")
}
