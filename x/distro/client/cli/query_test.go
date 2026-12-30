package cli_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"

	"github.com/nodelabs-sdk/nodelabs/x/distro/client/cli"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// claimed-rewards prints the answer's status, reward_count and
// claimed_reward_count, and the claimed indexes decoded from its bits: for the
// refresh guide's example (10 rewards, CwI=), 0, 1, 3 and 9. As JSON, and
// as YAML for --output text.
func TestPrintClaimedRewards(t *testing.T) {
	res := &types.QueryClaimedRewardsResponse{Status: types.StatusFinalized, RewardCount: 10, ClaimedRewardCount: 4, Bits: []byte{0x0b, 0x02}}
	var out bytes.Buffer
	ctx := client.Context{}.WithOutput(&out).WithOutputFormat(flags.OutputFormatJSON)
	require.NoError(t, cli.PrintClaimedRewards(ctx, res))
	require.JSONEq(t, `{"status":"DISTRIBUTION_STATUS_FINALIZED","reward_count":"10","claimed_reward_count":"4","claimed_indexes":["0","1","3","9"]}`, out.String())

	out.Reset()
	require.NoError(t, cli.PrintClaimedRewards(ctx.WithOutputFormat(flags.OutputFormatText), res))
	require.Equal(t, "claimed_indexes:\n- \"0\"\n- \"1\"\n- \"3\"\n- \"9\"\nclaimed_reward_count: \"4\"\nreward_count: \"10\"\nstatus: DISTRIBUTION_STATUS_FINALIZED\n", out.String())

	// Before approval: no bits, an empty list.
	out.Reset()
	require.NoError(t, cli.PrintClaimedRewards(ctx, &types.QueryClaimedRewardsResponse{Status: types.StatusVoting}))
	require.JSONEq(t, `{"status":"DISTRIBUTION_STATUS_VOTING","reward_count":"0","claimed_reward_count":"0","claimed_indexes":[]}`, out.String())

	// A CLOSED date whose claim chunks have been pruned: rewards but no
	// bits, so null rather than a list of none.
	out.Reset()
	require.NoError(t, cli.PrintClaimedRewards(ctx, &types.QueryClaimedRewardsResponse{Status: types.StatusClosed, RewardCount: 10, ClaimedRewardCount: 10}))
	require.JSONEq(t, `{"status":"DISTRIBUTION_STATUS_CLOSED","reward_count":"10","claimed_reward_count":"10","claimed_indexes":null}`, out.String())
}

// The query root holds claimed-rewards, which takes a type and a date;
// autocli adds the other query commands to it.
func TestQueryCmdHasClaimedRewards(t *testing.T) {
	cmd, _, err := cli.GetQueryCmd().Find([]string{"claimed-rewards"})
	require.NoError(t, err)
	require.Equal(t, "claimed-rewards", cmd.Name())
	require.Error(t, cmd.Args(cmd, []string{"network"}))
	require.NoError(t, cmd.Args(cmd, []string{"network", "2026-11-14"}))
}
