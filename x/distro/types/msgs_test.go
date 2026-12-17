package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The required list is the vote; the optional list is authorize and
// revoke, one per zero-fee transaction each. Every figure is the headroom
// rule's value for its measurement.
func TestFeeExemptLists(t *testing.T) {
	required := types.RequiredFeeExemptMessages()
	require.Len(t, required, 1)
	require.Equal(t, sdk.MsgTypeURL(&types.MsgVote{}), required[0].TypeURL)
	optional := types.OptionalFeeExemptMessages()
	require.Len(t, optional, 2)
	require.Equal(t, sdk.MsgTypeURL(&types.MsgAuthorizeVotingAgent{}), optional[0].TypeURL)
	require.Equal(t, sdk.MsgTypeURL(&types.MsgRevokeVotingAgent{}), optional[1].TypeURL)
	require.Equal(t, required, types.FeeExemptMessages(false))
	require.Equal(t, append(append([]feeexempt.Message{}, required...), optional...), types.FeeExemptMessages(true))

	for _, c := range []struct {
		m          feeexempt.Message
		gas, bytes uint64
	}{
		{required[0], types.MeasuredVoteGas, types.MeasuredVoteBytes},
		{optional[0], types.MeasuredAuthorizeGas, types.MeasuredAuthorizeBytes},
		{optional[1], types.MeasuredRevokeGas, types.MeasuredRevokeBytes},
	} {
		require.NoError(t, c.m.Validate(), c.m.TypeURL)
		require.Equal(t, uint64(1), c.m.MaxPerTx, c.m.TypeURL)
		require.Equal(t, feeexempt.WithHeadroom(c.gas, feeexempt.GasUnit), c.m.MaxGas, c.m.TypeURL)
		require.Equal(t, feeexempt.WithHeadroom(c.bytes, feeexempt.BytesUnit), c.m.MaxBytes, c.m.TypeURL)
	}
}
