package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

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

// The algorithm-version messages check their fields on their own.
func TestAlgorithmVersionMsgsValidateBasic(t *testing.T) {
	authority := sdk.AccAddress(make([]byte, 20)).String()
	ok := &types.MsgRegisterAlgorithmVersion{Authority: authority, Version: 2, EffectiveDay: "2026-12-10", Precision: 8, FormatVersion: 1}
	require.NoError(t, ok.ValidateBasic())
	// A format this code does not support is accepted (D-151).
	future := &types.MsgRegisterAlgorithmVersion{Authority: authority, Version: 2, EffectiveDay: "2026-12-10", Precision: 8, FormatVersion: 2}
	require.NoError(t, future.ValidateBasic())
	for name, c := range map[string]struct {
		msg  sdk.HasValidateBasic
		want error
	}{
		"register bad date":    {&types.MsgRegisterAlgorithmVersion{Authority: authority, Version: 2, EffectiveDay: "x", FormatVersion: 1}, types.ErrInvalidDate},
		"register precision":   {&types.MsgRegisterAlgorithmVersion{Authority: authority, Version: 2, EffectiveDay: "2026-12-10", Precision: 19, FormatVersion: 1}, types.ErrInvalidPrecision},
		"update format 0":      {&types.MsgUpdateAlgorithmVersion{Authority: authority, Version: 2, EffectiveDay: "2026-12-10"}, sdkerrors.ErrInvalidRequest},
		"register format 0":    {&types.MsgRegisterAlgorithmVersion{Authority: authority, Version: 2, EffectiveDay: "2026-12-10"}, sdkerrors.ErrInvalidRequest},
		"update bad date":      {&types.MsgUpdateAlgorithmVersion{Authority: authority, Version: 2, EffectiveDay: "2026/12/10", FormatVersion: 1}, types.ErrInvalidDate},
		"remove version 0":     {&types.MsgRemoveAlgorithmVersion{Authority: authority}, nil},
		"remove bad authority": {&types.MsgRemoveAlgorithmVersion{Authority: "nope", Version: 2}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.msg.ValidateBasic()
			require.Error(t, err)
			if c.want != nil {
				require.ErrorIs(t, err, c.want)
			}
		})
	}
	require.NoError(t, (&types.MsgRemoveAlgorithmVersion{Authority: authority, Version: 2}).ValidateBasic())
}
