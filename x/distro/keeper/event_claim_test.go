package keeper_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// reward_claimed's attributes: each of the reward's attributes as
// name=value, separated by commas, in the order the algorithm lists the
// reward type's fields, the values as the claim gives them; an optional
// attribute with no value left out; empty for a reward with none.
func TestRewardClaimedAttributes(t *testing.T) {
	r, holder := sample.AccAddress(), sample.AccAddress()
	hash := strings.Repeat("ab", 32)
	ts := lifecycleTypes(t, "2026-11-14")
	ts[0].RewardTypes = append(ts[0].RewardTypes,
		types.AlgorithmRewardType{
			Id:              "network.node.counted",
			AttributeFields: []types.AttributeField{{Name: "n", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT, Optional: true}},
		},
		types.AlgorithmRewardType{
			Id: "network.node.multi",
			AttributeFields: []types.AttributeField{
				{Name: "issued", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE, Optional: true},
				{Name: "serial", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT},
				{Name: "holder", Kind: types.AttributeKind_ATTRIBUTE_KIND_ADDRESS},
				{Name: "hash", Kind: types.AttributeKind_ATTRIBUTE_KIND_BYTES32, Optional: true},
			},
		})
	specs := []leafSpec{
		{recipient: r, rewardType: "network.node.lite", amount: math.NewInt(1)},
		{recipient: r, rewardType: "network.node.counted", amount: math.NewInt(2), attrs: []string{""}},
		{recipient: r, rewardType: "network.node.counted", amount: math.NewInt(3), attrs: []string{"0"}},
		{recipient: r, rewardType: "network.node.multi", amount: math.NewInt(4), attrs: []string{"2026-10-21", "7", holder, hash}},
		{recipient: r, rewardType: "network.node.multi", amount: math.NewInt(5), attrs: []string{"", "8", holder, ""}},
	}
	want := []string{
		"",
		"",
		"n=0",
		"issued=2026-10-21,serial=7,holder=" + holder + ",hash=" + hash,
		"serial=8,holder=" + holder,
	}
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs, ts...)
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0, 1, 2, 3, 4))
	require.NoError(t, err)
	ev := eventsOf(lc.Ctx, types.EventTypeRewardClaimed)
	require.Len(t, ev, len(want))
	for i, e := range ev {
		requireKeys(t, e, eventFields[types.EventTypeRewardClaimed]...)
		require.Equal(t, want[i], attr(t, e, types.AttributeKeyAttributes), "reward %d", i)
	}
}

// The events of the owner, access, parameter and trusted-operator messages
// have exactly the Event reference's fields, in order.
func TestAdminEventFields(t *testing.T) {
	f, ms, owner := setup(t)
	grantee, next, op := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	seen := map[string]bool{}
	send := func(run func(ctx sdk.Context) error) {
		t.Helper()
		ctx := f.Ctx.WithEventManager(checkedEvents(t))
		require.NoError(t, run(ctx))
		require.NoError(t, checkEventFields(ctx.EventManager().Events()))
		for _, e := range ctx.EventManager().Events() {
			seen[e.Type] = true
		}
	}
	grants := []accesstypes.ActionScopes{{Action: types.ActionTrustedAdd}, {Action: types.ActionTrustedRemove}}
	send(func(ctx sdk.Context) error {
		_, err := ms.GrantAccess(ctx, &types.MsgGrantAccess{Owner: owner, Grantee: grantee, Grants: grants})
		return err
	})
	send(func(ctx sdk.Context) error {
		_, err := ms.AddTrustedOperators(ctx, &types.MsgAddTrustedOperators{Signer: grantee, Operators: []string{op}})
		return err
	})
	send(func(ctx sdk.Context) error {
		_, err := ms.RemoveTrustedOperators(ctx, &types.MsgRemoveTrustedOperators{Signer: grantee, Operators: []string{op}})
		return err
	})
	send(func(ctx sdk.Context) error {
		_, err := ms.RevokeAccess(ctx, &types.MsgRevokeAccess{Owner: owner, Grantee: grantee, All: true})
		return err
	})
	send(func(ctx sdk.Context) error {
		p, err := f.Keeper.GetParams(ctx)
		if err != nil {
			return err
		}
		_, err = ms.UpdateParams(ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: p})
		return err
	})
	send(func(ctx sdk.Context) error {
		_, err := ms.TransferOwnership(ctx, &types.MsgTransferOwnership{Owner: owner, NewOwner: next})
		return err
	})
	send(func(ctx sdk.Context) error {
		_, err := ms.SetOwner(ctx, &types.MsgSetOwner{Authority: f.Authority, Owner: owner})
		return err
	})
	for _, e := range []string{"grant_access", "revoke_access", "transfer_ownership", types.EventTypeParamsUpdated,
		types.EventTypeTrustedOperatorAdded, types.EventTypeTrustedOperatorRemoved} {
		require.True(t, seen[e], "%s not emitted", e)
		require.Contains(t, eventFields, e)
	}
}
