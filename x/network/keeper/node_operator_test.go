package keeper_test

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/network/testutil/sample"
)

// GetNodeOperator and IsActiveNodeOf report a node's operator and status
// from its record, for an active, a deactivated and an unknown node, and
// IsActiveNodeOf is false under any other operator.
func TestGetNodeOperatorAndIsActiveNodeOf(t *testing.T) {
	f, ms := setup(t)
	operator, addrs := nodeFleet(t, f, ms, 2)
	deactivate(t, f, ms, operator, addrs[1])
	op := sdk.MustAccAddressFromBech32(operator)
	other := sdk.MustAccAddressFromBech32(sample.AccAddress())
	active := sdk.MustAccAddressFromBech32(addrs[0])
	gone := sdk.MustAccAddressFromBech32(addrs[1])

	got, nodeType, isActive, found, err := f.Keeper.GetNodeOperator(f.Ctx, active)
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, isActive)
	require.Equal(t, op, got)
	require.NotEmpty(t, nodeType)

	got, _, isActive, found, err = f.Keeper.GetNodeOperator(f.Ctx, gone)
	require.NoError(t, err)
	require.True(t, found)
	require.False(t, isActive)
	require.Equal(t, op, got)

	_, _, _, found, err = f.Keeper.GetNodeOperator(f.Ctx, other)
	require.NoError(t, err)
	require.False(t, found)

	for _, c := range []struct {
		node, operator sdk.AccAddress
		want           bool
	}{{active, op, true}, {active, other, false}, {gone, op, false}, {other, op, false}} {
		ok, err := f.Keeper.IsActiveNodeOf(f.Ctx, c.node, c.operator)
		require.NoError(t, err)
		require.Equal(t, c.want, ok, "node %s operator %s", c.node, c.operator)
	}
}
