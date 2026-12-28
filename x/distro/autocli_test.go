package distro

import (
	"testing"

	"github.com/stretchr/testify/require"

	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
)

// rpcOptions returns the autocli options of method, or nil.
func rpcOptions(cmds []*autocliv1.RpcCommandOptions, method string) *autocliv1.RpcCommandOptions {
	for _, c := range cmds {
		if c.RpcMethod == method {
			return c
		}
	}
	return nil
}

// uphold-challenge takes only the challenge id, with the resolution summary
// and URI as optional flags; withdraw-challenge-support takes the challenge
// id; the supporters query is challenge-supporters.
func TestAutoCLIChallengeCommands(t *testing.T) {
	opts := NewAppModule(nil, keeper.Keeper{}).AutoCLIOptions()
	tx, q := opts.Tx.RpcCommandOptions, opts.Query.RpcCommandOptions

	uphold := rpcOptions(tx, "UpholdChallenge")
	require.NotNil(t, uphold)
	require.Equal(t, "uphold-challenge [challenge-id]", uphold.Use)
	require.Len(t, uphold.PositionalArgs, 1)
	require.Contains(t, uphold.FlagOptions, "resolution_summary")
	require.Contains(t, uphold.FlagOptions, "resolution_uri")

	withdraw := rpcOptions(tx, "WithdrawChallengeSupport")
	require.NotNil(t, withdraw)
	require.Equal(t, "withdraw-challenge-support [challenge-id]", withdraw.Use)
	require.Equal(t, "challenge_id", withdraw.PositionalArgs[0].ProtoField)

	supporters := rpcOptions(q, "ChallengeSupporters")
	require.NotNil(t, supporters)
	require.Equal(t, "challenge-supporters [challenge-id]", supporters.Use)
	require.Nil(t, rpcOptions(q, "ChallengeSupports"))
}
