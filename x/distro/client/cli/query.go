package cli

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// GetQueryCmd returns the custom query commands. autocli adds the others to
// it.
func GetQueryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:                        types.ModuleName,
		Short:                      fmt.Sprintf("Querying commands for the %s module", types.ModuleName),
		DisableFlagParsing:         true,
		SuggestionsMinimumDistance: 2,
		RunE:                       client.ValidateCmd,
	}
	cmd.AddCommand(CmdClaimedRewards())
	return cmd
}

// CmdClaimedRewards queries ClaimedRewards and lists the claimed indexes,
// so nobody has to decode the bits.
func CmdClaimedRewards() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "claimed-rewards [distribution-type] [day]",
		Short: "Query which rewards of a distribution are claimed: its status, reward count, leaves claimed and the claimed indexes",
		Long: "Query which rewards of a distribution are claimed. Prints the date's status, reward_count and leaves_claimed, " +
			"and claimed_indexes, every claimed reward's index in ascending order, worked out from the query's bits. " +
			"Every reward of a CLOSED date is claimed, so its list holds every index; before approval it is empty.",
		Example: `nodelabsd query distro claimed-rewards network 2026-11-14`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}
			res, err := types.NewQueryClient(clientCtx).ClaimedRewards(cmd.Context(),
				&types.QueryClaimedRewardsRequest{DistributionType: args[0], Day: args[1]})
			if err != nil {
				return err
			}
			return PrintClaimedRewards(clientCtx, res)
		},
	}
	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// claimedRewardsOutput is what claimed-rewards prints. The numbers are
// strings, as in the query's own JSON.
type claimedRewardsOutput struct {
	Status         string   `json:"status"`
	RewardCount    string   `json:"reward_count"`
	LeavesClaimed  string   `json:"leaves_claimed"`
	ClaimedIndexes []string `json:"claimed_indexes"`
}

// PrintClaimedRewards prints a ClaimedRewards answer as claimed-rewards
// does: status, reward_count, leaves_claimed and claimed_indexes, in the
// client's output format (JSON, or YAML for text).
func PrintClaimedRewards(clientCtx client.Context, res *types.QueryClaimedRewardsResponse) error {
	indexes := types.ClaimedIndexes(res.Bits, res.RewardCount)
	out := claimedRewardsOutput{
		Status:         res.Status.String(),
		RewardCount:    strconv.FormatUint(res.RewardCount, 10),
		LeavesClaimed:  strconv.FormatUint(res.LeavesClaimed, 10),
		ClaimedIndexes: make([]string, len(indexes)),
	}
	for i, idx := range indexes {
		out.ClaimedIndexes[i] = strconv.FormatUint(idx, 10)
	}
	bz, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return clientCtx.PrintRaw(bz)
}
