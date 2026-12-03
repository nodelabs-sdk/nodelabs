package types_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

func TestDefaultGenesisIsValid(t *testing.T) {
	require.NoError(t, types.DefaultGenesis().Validate())
	require.NoError(t, types.DefaultParams().ValidateFor(nil))
	p := types.DefaultParams()
	require.Equal(t, uint64(700_000), p.MaxGas)
	require.Equal(t, uint64(10), p.MaxMsgs)
	require.Equal(t, uint64(50_000), p.MaxTxBytes)
	require.Empty(t, p.DisabledMessages)
	// The base amounts are the measured costs plus the headroom rule.
	require.Equal(t, uint64(63_820), types.MeasuredBaseGas)
	require.Equal(t, uint64(80_000), p.BaseGas)
	require.Equal(t, uint64(256), p.BaseTxBytes)
}

// TestParamsRanges covers the range rule of every setting.
func TestParamsRanges(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*types.Params)
		want   string // empty: valid
	}{
		{"max_gas zero", func(p *types.Params) { p.MaxGas = 0 }, "max_gas must be positive"},
		{"max_gas equal to base_gas", func(p *types.Params) { p.MaxGas = p.BaseGas }, ""},
		{"max_msgs zero", func(p *types.Params) { p.MaxMsgs = 0 }, "max_msgs must be positive"},
		{"max_msgs one", func(p *types.Params) { p.MaxMsgs = 1 }, ""},
		{"max_tx_bytes zero", func(p *types.Params) { p.MaxTxBytes = 0 }, "max_tx_bytes must be positive"},
		{"max_tx_bytes equal to base", func(p *types.Params) { p.MaxTxBytes = p.BaseTxBytes }, ""},
		{"base_gas zero", func(p *types.Params) { p.BaseGas = 0 }, "base_gas must be positive"},
		{"base_gas at max_gas", func(p *types.Params) { p.BaseGas = p.MaxGas }, ""},
		{"base_gas above max_gas", func(p *types.Params) { p.BaseGas = p.MaxGas + 1 }, ""},
		{"base_tx_bytes zero", func(p *types.Params) { p.BaseTxBytes = 0 }, "base_tx_bytes must be positive"},
		{"base_tx_bytes at max_tx_bytes", func(p *types.Params) { p.BaseTxBytes = p.MaxTxBytes }, ""},
		{"base_tx_bytes above max_tx_bytes", func(p *types.Params) { p.BaseTxBytes = p.MaxTxBytes + 1 }, ""},
		{"disabled empty list", func(p *types.Params) { p.DisabledMessages = nil }, ""},
		{"disabled sorted", func(p *types.Params) { p.DisabledMessages = []string{"/a", "/b"} }, ""},
		{"disabled unsorted", func(p *types.Params) { p.DisabledMessages = []string{"/b", "/a"} }, "must be sorted"},
		{"disabled duplicate", func(p *types.Params) { p.DisabledMessages = []string{"/a", "/a"} }, "twice"},
		{"disabled empty entry", func(p *types.Params) { p.DisabledMessages = []string{""} }, "is empty"},
		{"disabled at the limit", func(p *types.Params) { p.DisabledMessages = urls(types.MaxDisabledMessages) }, ""},
		{"disabled over the limit", func(p *types.Params) { p.DisabledMessages = urls(types.MaxDisabledMessages + 1) }, "at most 64"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := types.DefaultParams()
			tc.modify(&p)
			err := p.Validate()
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestValidateForRejectsUnknownMessages(t *testing.T) {
	known := []types.Message{{TypeURL: "/b", MaxGas: 1, MaxBytes: 1}, {TypeURL: "/a", MaxGas: 1, MaxBytes: 1}}
	p := types.DefaultParams()

	p.DisabledMessages = []string{"/a", "/b"}
	require.NoError(t, p.ValidateFor(known))

	p.DisabledMessages = []string{"/a", "/c"}
	require.ErrorContains(t, p.ValidateFor(known), "/c, which is not a fee-exempt message")

	// The structural rules still apply.
	p.DisabledMessages = []string{"/b", "/a"}
	require.ErrorContains(t, p.ValidateFor(known), "must be sorted")
	p.DisabledMessages = []string{"/a", "/a"}
	require.ErrorContains(t, p.ValidateFor(known), "twice")
}

func TestMessageValidate(t *testing.T) {
	require.NoError(t, types.Message{TypeURL: "/a", MaxGas: 1, MaxBytes: 1}.Validate())
	require.ErrorContains(t, types.Message{MaxGas: 1, MaxBytes: 1}.Validate(), "empty type URL")
	require.ErrorContains(t, types.Message{TypeURL: "/a", MaxBytes: 1}.Validate(), "max gas")
	require.ErrorContains(t, types.Message{TypeURL: "/a", MaxGas: 1}.Validate(), "max bytes")
}

// urls returns n distinct, sorted type URLs.
func urls(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("/m.v1.Msg%03d", i)
	}
	return out
}

func TestWithHeadroom(t *testing.T) {
	require.Equal(t, uint64(80_000), types.WithHeadroom(64_000, types.GasUnit))
	require.Equal(t, uint64(81_000), types.WithHeadroom(64_001, types.GasUnit))
	require.Equal(t, uint64(256), types.WithHeadroom(169, types.BytesUnit)) // 212 -> 256
	require.Equal(t, uint64(0), types.WithHeadroom(0, types.GasUnit))
}
