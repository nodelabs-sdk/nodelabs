package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The required list is the vote; the optional lists are authorize and
// revoke (fee_exemptions.voting_agent_messages) and the claim
// (fee_exemptions.self_claims), one per zero-fee transaction each, each
// added on its own. Every figure is the headroom rule's value for its
// measurement.
func TestFeeExemptLists(t *testing.T) {
	required := types.RequiredFeeExemptMessages()
	require.Len(t, required, 1)
	require.Equal(t, sdk.MsgTypeURL(&types.MsgVote{}), required[0].TypeURL)
	optional := types.OptionalFeeExemptMessages()
	require.Len(t, optional, 2)
	require.Equal(t, sdk.MsgTypeURL(&types.MsgAuthorizeVotingAgent{}), optional[0].TypeURL)
	require.Equal(t, sdk.MsgTypeURL(&types.MsgRevokeVotingAgent{}), optional[1].TypeURL)
	claims := types.SelfClaimFeeExemptMessages()
	require.Len(t, claims, 1)
	require.Equal(t, sdk.MsgTypeURL(&types.MsgClaim{}), claims[0].TypeURL)

	cat := func(lists ...[]feeexempt.Message) []feeexempt.Message {
		var out []feeexempt.Message
		for _, l := range lists {
			out = append(out, l...)
		}
		return out
	}
	require.Equal(t, required, types.FeeExemptMessages(types.FeeExemptionsConfig{}))
	require.Equal(t, cat(required, optional), types.FeeExemptMessages(types.FeeExemptionsConfig{VotingAgentMessages: true}))
	require.Equal(t, cat(required, claims), types.FeeExemptMessages(types.FeeExemptionsConfig{SelfClaims: true}))
	require.Equal(t, cat(required, optional, claims), types.FeeExemptMessages(types.FeeExemptionsConfig{VotingAgentMessages: true, SelfClaims: true}))

	opts := types.OptionalFeeExemptions(types.FeeExemptionsConfig{SelfClaims: true})
	require.Len(t, opts, 2)
	require.Equal(t, "fee_exemptions.voting_agent_messages", opts[0].Name)
	require.False(t, opts[0].On)
	require.Equal(t, optional, opts[0].Messages)
	require.Equal(t, "fee_exemptions.self_claims", opts[1].Name)
	require.True(t, opts[1].On)
	require.Equal(t, claims, opts[1].Messages)

	for _, c := range []struct {
		m          feeexempt.Message
		gas, bytes uint64
	}{
		{required[0], types.MeasuredVoteGas, types.MeasuredVoteBytes},
		{optional[0], types.MeasuredAuthorizeGas, types.MeasuredAuthorizeBytes},
		{optional[1], types.MeasuredRevokeGas, types.MeasuredRevokeBytes},
		{claims[0], types.MeasuredSelfClaimGas, types.MeasuredSelfClaimBytes},
	} {
		require.NoError(t, c.m.Validate(), c.m.TypeURL)
		require.Equal(t, uint64(1), c.m.MaxPerTx, c.m.TypeURL)
		require.Equal(t, feeexempt.WithHeadroom(c.gas, feeexempt.GasUnit), c.m.MaxGas, c.m.TypeURL)
		require.Equal(t, feeexempt.WithHeadroom(c.bytes, feeexempt.BytesUnit), c.m.MaxBytes, c.m.TypeURL)
	}
}

// MsgWithdrawChallengeSupport is registered for transactions and amino
// signing, and pays the normal fee: it is in no fee-exempt list.
func TestWithdrawChallengeSupportRegistered(t *testing.T) {
	reg := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(reg)
	url := sdk.MsgTypeURL(&types.MsgWithdrawChallengeSupport{})
	require.Equal(t, "/distro.v2.MsgWithdrawChallengeSupport", url)
	msg, err := reg.Resolve(url)
	require.NoError(t, err)
	require.IsType(t, &types.MsgWithdrawChallengeSupport{}, msg)

	amino := codec.NewLegacyAmino()
	types.RegisterLegacyAminoCodec(amino)
	js, err := amino.MarshalJSON(&types.MsgWithdrawChallengeSupport{Supporter: "a", ChallengeId: 1})
	require.NoError(t, err)
	require.Contains(t, string(js), `"type":"nodelabs/x/distro/MsgWithdrawChallengeSupport"`)

	all := types.FeeExemptMessages(types.FeeExemptionsConfig{VotingAgentMessages: true, SelfClaims: true})
	for _, m := range all {
		require.NotEqual(t, url, m.TypeURL)
	}
}
