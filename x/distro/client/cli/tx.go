// Package cli holds the distro commands autocli cannot express: the access
// commands, whose repeated grant entries do not map to positional args, and
// the vote and the claim, whose summary, items and proofs are read from a
// JSON file, and the reject and close rulings, whose slash fraction is a
// decimal.
package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/client/tx"
	sdk "github.com/cosmos/cosmos-sdk/types"

	accesscli "github.com/nodelabs-sdk/nodelabs/access/client/cli"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// GetTxCmd returns the custom transaction commands.
func GetTxCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:                        types.ModuleName,
		Short:                      fmt.Sprintf("%s transactions subcommands", types.ModuleName),
		DisableFlagParsing:         true,
		SuggestionsMinimumDistance: 2,
		RunE:                       client.ValidateCmd,
	}
	cmd.AddCommand(CmdGrantAccess(), CmdRevokeAccess(), CmdVote(), CmdClaim(), CmdRejectChallenge(), CmdCloseChallenge())
	return cmd
}

// CmdGrantAccess grants actions: grant-access [grantee] [actions] [scopes].
// [scopes] is a comma-delimited list of distribution type ids, or "-" for
// the module-wide wallet.*, trusted.operators.* and network actions.
func CmdGrantAccess() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "grant-access [grantee] [actions] [scopes]",
		Short: "Grant actions to an address (owner signs)",
		Long: "Grant actions to an address. [actions] is a comma-separated list of actions, each granted for every " +
			"distribution type in [scopes], a comma-separated list of types defined in code. The module-wide actions " +
			"(wallet.hold, wallet.release, trusted.operators.add, trusted.operators.remove) and the network's own actions take \"-\", " +
			"the empty scope, so they are granted in a command of their own. " +
			"All are granted or none. The signer must be the module's owner.",
		Example: `nodelabsd tx distro grant-access nodelabs1... challenge.review,challenge.reject network,staking --from validator
nodelabsd tx distro grant-access nodelabs1... wallet.hold,wallet.release - --from validator
nodelabsd tx distro grant-access nodelabs1... trusted.operators.add,trusted.operators.remove - --from validator`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			if _, err := sdk.AccAddressFromBech32(args[0]); err != nil {
				return fmt.Errorf("invalid grantee address %q: %w", args[0], err)
			}
			entries, err := accesscli.ParseGrantEntries(args[1], args[2])
			if err != nil {
				return err
			}
			msg := &types.MsgGrantAccess{Owner: clientCtx.GetFromAddress().String(), Grantee: args[0], Grants: entries}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// CmdRevokeAccess revokes pairs: revoke-access [grantee] [action[:scope] ...].
func CmdRevokeAccess() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "revoke-access [grantee] [action[:scope] ...]",
		Short: "Revoke (action, scope) pairs from a grantee (owner signs)",
		Long: "Revoke actions from an address. Each argument after the grantee is an action and the distribution type " +
			"it was granted for, as action:type; a module-wide action (wallet.hold, wallet.release, trusted.operators.add, trusted.operators.remove) is given alone. " +
			"Pairs the grantee does not hold are ignored. The signer must be the module's owner.",
		Example: `nodelabsd tx distro revoke-access nodelabs1... challenge.review:network wallet.hold --from validator`,
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			if _, err := sdk.AccAddressFromBech32(args[0]); err != nil {
				return fmt.Errorf("invalid grantee address %q: %w", args[0], err)
			}
			pairs, err := accesscli.ParseRevokePairs(args[1:])
			if err != nil {
				return err
			}
			msg := &types.MsgRevokeAccess{Owner: clientCtx.GetFromAddress().String(), Grantee: args[0], Actions: pairs}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// CmdVote sends a vote: vote [json-file]. The file holds a MsgVote in its
// JSON form (bytes in base64); the agent is the --from address, which
// replaces any agent in the file. A vote with no fee is zero-fee when it is
// the transaction's only message.
func CmdVote() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "vote [json-file]",
		Short: "Send a vote as a voting agent, read from a JSON MsgVote",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			bz, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			var msg types.MsgVote
			if err := clientCtx.Codec.UnmarshalJSON(bz, &msg); err != nil {
				return fmt.Errorf("reading the vote from %s: %w", args[0], err)
			}
			msg.Agent = clientCtx.GetFromAddress().String()
			if err := msg.ValidateBasic(); err != nil {
				return err
			}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), &msg)
		},
	}
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// CmdClaim sends a claim: claim [json-file]. The file holds a MsgClaim in its
// JSON form, its items' proofs in base64; the claimer is the --from
// address, which replaces any claimer in the file. Each reward goes to its
// leaf's recipient, whoever claims it.
func CmdClaim() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "claim [json-file]",
		Short: "Claim finalized rewards, read from a JSON MsgClaim; each reward is paid to its leaf's recipient",
		Long: "Claim finalized rewards. The file is a MsgClaim in JSON: items, each a leaf of a FINALIZED distribution " +
			"(distribution_type, day YYYY-MM-DD, index, recipient, reward_type, amount in base units, attributes one per " +
			"field in the reward type's order, \"\" for an optional field with no value, and proof, the rewards-subtree aunts " +
			"in base64). The distributor " +
			"service gives each leaf and its proof. The claimer is the --from address. Every item is paid, or the claim " +
			"fails: a reward already paid fails it unless --skip-already-paid, a reward that is ineligible now (a held " +
			"wallet, a paused date, or the network's own check) unless --skip-ineligible; a skipped reward pays nothing " +
			"and the response gives each item's result. An invalid item always fails the claim.",
		Example: `nodelabsd tx distro claim claim.json --from dev0 --gas auto --gas-adjustment 1.5 --gas-prices 10000000anodelabs
nodelabsd tx distro claim claim.json --skip-already-paid --skip-ineligible --from dev0 --gas auto --gas-adjustment 1.5 --gas-prices 10000000anodelabs

where claim.json is
{"items": [{"distribution_type": "network", "day": "2026-11-14", "index": "4117",
  "recipient": "nodelabs1...", "reward_type": "network.node.lite", "amount": "1211693709",
  "attributes": [], "proof": ["3q2+7w...=", "..."]}]}`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			bz, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			var msg types.MsgClaim
			if err := clientCtx.Codec.UnmarshalJSON(bz, &msg); err != nil {
				return fmt.Errorf("reading the claim from %s: %w", args[0], err)
			}
			msg.Claimer = clientCtx.GetFromAddress().String()
			// A flag given sets its field, replacing the file's.
			for name, field := range map[string]*bool{flagSkipAlreadyPaid: &msg.SkipAlreadyPaid, flagSkipIneligible: &msg.SkipIneligible} {
				if cmd.Flags().Changed(name) {
					if *field, err = cmd.Flags().GetBool(name); err != nil {
						return err
					}
				}
			}
			if err := msg.ValidateBasic(); err != nil {
				return err
			}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), &msg)
		},
	}
	cmd.Flags().Bool(flagSkipAlreadyPaid, false, "skip rewards already paid instead of failing (sets skip_already_paid, replacing the file's)")
	cmd.Flags().Bool(flagSkipIneligible, false, "skip rewards that are ineligible now instead of failing (sets skip_ineligible, replacing the file's)")
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// The claim command's flags (D-180).
const (
	flagSkipAlreadyPaid = "skip-already-paid"
	flagSkipIneligible  = "skip-ineligible"
)
