package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// TestFeeExemptMessages pins the published list: the figures the README and
// the release state, each valid. The app's measurement test checks that
// each is at least its measured cost.
func TestFeeExemptMessages(t *testing.T) {
	want := []feeexempt.Message{
		{TypeURL: "/network.v1.MsgActivateNode", MaxGas: 94_000, MaxBytes: 384, MaxPerTx: 10},
		{TypeURL: "/network.v1.MsgDeactivateNode", MaxGas: 45_000, MaxBytes: 256, MaxPerTx: 10},
		{TypeURL: "/network.v1.MsgUpdateNodeStatus", MaxGas: 68_000, MaxBytes: 2_048, MaxPerTx: 1},
	}
	got := types.FeeExemptMessages()
	require.Equal(t, want, got)
	for _, m := range got {
		require.NoError(t, m.Validate())
	}
}
