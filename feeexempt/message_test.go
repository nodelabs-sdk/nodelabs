package feeexempt_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
)

func TestDefaultBaseFigures(t *testing.T) {
	// The base figures are the measured costs plus the headroom rule.
	require.Equal(t, uint64(63_820), feeexempt.MeasuredBaseGas)
	require.Equal(t, uint64(169), feeexempt.MeasuredBaseTxBytes)
	require.Equal(t, uint64(80_000), feeexempt.DefaultBaseGas)
	require.Equal(t, uint64(256), feeexempt.DefaultBaseTxBytes)
}

func TestMessageValidate(t *testing.T) {
	require.NoError(t, feeexempt.Message{TypeURL: "/a", MaxGas: 1, MaxBytes: 1, MaxPerTx: 1}.Validate())
	require.ErrorContains(t, feeexempt.Message{MaxGas: 1, MaxBytes: 1, MaxPerTx: 1}.Validate(), "empty type URL")
	require.ErrorContains(t, feeexempt.Message{TypeURL: "network.v1.MsgActivateNode", MaxGas: 1, MaxBytes: 1, MaxPerTx: 1}.Validate(), `must start with "/"`)
	require.ErrorContains(t, feeexempt.Message{TypeURL: "/a", MaxBytes: 1, MaxPerTx: 1}.Validate(), "max gas must be positive")
	require.ErrorContains(t, feeexempt.Message{TypeURL: "/a", MaxGas: 1, MaxPerTx: 1}.Validate(), "max bytes must be positive")
	require.ErrorContains(t, feeexempt.Message{TypeURL: "/a", MaxGas: 1, MaxBytes: 1}.Validate(), "max per tx must be positive")
}

func TestWithHeadroom(t *testing.T) {
	require.Equal(t, uint64(80_000), feeexempt.WithHeadroom(64_000, feeexempt.GasUnit))
	require.Equal(t, uint64(81_000), feeexempt.WithHeadroom(64_001, feeexempt.GasUnit))
	require.Equal(t, uint64(256), feeexempt.WithHeadroom(169, feeexempt.BytesUnit)) // 212 -> 256
	require.Equal(t, uint64(0), feeexempt.WithHeadroom(0, feeexempt.GasUnit))
	// A unit of zero rounds to no multiple: 169 + 43 (25%, rounded up).
	require.Equal(t, uint64(212), feeexempt.WithHeadroom(169, 0))
	require.Equal(t, uint64(0), feeexempt.WithHeadroom(0, 0))
}
