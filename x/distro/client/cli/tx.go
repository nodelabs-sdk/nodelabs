// Package cli holds the distro commands autocli cannot express: the access
// commands, whose repeated grant entries do not map to positional args, and
// the vote and the claim, whose summary, items and proofs are read from a
// JSON file, the filing of a challenge and the addition of evidence, whose
// bond is a coin and evidence a nested message, the reject and close
// rulings, whose slash fraction is a decimal, and the claimed-rewards query, which lists the claimed indexes
// its answer's bits hold.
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
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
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
	cmd.AddCommand(CmdGrantAccess(), CmdRevokeAccess(), CmdClearAccess(), CmdRenounceAccess(), CmdVote(), CmdClaim(),
		CmdFileChallenge(), CmdAddChallengeEvidence(), CmdRejectChallenge(), CmdCloseChallenge())
	return cmd
}

// CmdGrantAccess grants actions: grant-access [grantee] [actions]. The
// module's actions take no scope, so the command takes none.
func CmdGrantAccess() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "grant-access [grantee] [actions]",
		Short: "Grant actions to an address (owner signs)",
		Long: "Grant actions to an address. [actions] is a comma-separated list of actions, the module's own and the " +
			"network's; query them with `nodelabsd query distro actions`. An action covers every distribution type, so " +
			"no scope is taken. All are granted or none. The signer must be the module's owner.",
		Example: `nodelabsd tx distro grant-access nodelabs1... challenge.review,challenge.reject --from validator
nodelabsd tx distro grant-access nodelabs1... trusted.operators.add,trusted.operators.remove --from validator`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			if _, err := sdk.AccAddressFromBech32(args[0]); err != nil {
				return fmt.Errorf("invalid grantee address %q: %w", args[0], err)
			}
			entries, err := accesscli.ParseGrantEntries(args[1], accesscli.ModuleWideScopes)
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

// CmdRevokeAccess revokes actions: revoke-access [grantee] [action ...], or
// with --all every grant the grantee holds.
func CmdRevokeAccess() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "revoke-access [grantee] [action ...]",
		Short: "Revoke actions, or with --all every grant, from a grantee (owner signs)",
		Long: "Revoke actions from an address. Each argument after the grantee is an action name; the module's actions " +
			"take no scope. Actions the grantee does not hold are ignored. With --all, give no actions: every grant " +
			"the grantee holds is removed. The signer must be the module's owner.",
		Example: `nodelabsd tx distro revoke-access nodelabs1... challenge.review trusted.operators.add --from validator
nodelabsd tx distro revoke-access nodelabs1... --all --from validator`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			if _, err := sdk.AccAddressFromBech32(args[0]); err != nil {
				return fmt.Errorf("invalid grantee address %q: %w", args[0], err)
			}
			pairs, all, err := parseActions(cmd, args[1:])
			if err != nil {
				return err
			}
			msg := &types.MsgRevokeAccess{Owner: clientCtx.GetFromAddress().String(), Grantee: args[0], Actions: pairs, All: all}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	cmd.Flags().Bool(accesscli.FlagAll, false, accesscli.FlagAllUsage)
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// parseActions reads the action arguments of revoke-access and
// renounce-access with --all. The module's actions take no scope, so an
// argument with one is refused here rather than on chain.
func parseActions(cmd *cobra.Command, args []string) ([]accesstypes.ActionScope, bool, error) {
	all, err := cmd.Flags().GetBool(accesscli.FlagAll)
	if err != nil {
		return nil, false, err
	}
	pairs, err := accesscli.ParseRevokeSelection(args, all)
	if err != nil {
		return nil, false, err
	}
	for i, p := range pairs {
		if p.Scope != "" {
			return nil, false, fmt.Errorf("action %d: %q takes no scope (got %q)", i, p.Action, p.Scope)
		}
	}
	return pairs, all, nil
}

// CmdClearAccess removes every grant in the module: clear-access.
func CmdClearAccess() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "clear-access",
		Short: "Remove every grant in the module, whoever holds it (owner signs)",
		Long: "Remove every grant in the module, whoever holds it. Until the owner grants again, nobody can send a " +
			"message that needs an action. The signer must be the module's owner.",
		Example: `nodelabsd tx distro clear-access --from validator`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			msg := &types.MsgClearAccess{Owner: clientCtx.GetFromAddress().String()}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// CmdRenounceAccess gives up the signer's own grants:
// renounce-access [action ...], or with --all every grant it holds.
func CmdRenounceAccess() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "renounce-access [action ...]",
		Short: "Give up your own actions, or with --all every grant you hold (holder signs)",
		Long: "Give up actions the signer holds, without the owner. Each argument is an action name; the module's " +
			"actions take no scope. Actions the signer does not hold are ignored. With --all, give no actions: every " +
			"grant the signer holds is removed. Only the signer's own grants can be removed.",
		Example: `nodelabsd tx distro renounce-access challenge.review --from reviewer
nodelabsd tx distro renounce-access --all --from reviewer`,
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			pairs, all, err := parseActions(cmd, args)
			if err != nil {
				return err
			}
			msg := &types.MsgRenounceAccess{Grantee: clientCtx.GetFromAddress().String(), Actions: pairs, All: all}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	cmd.Flags().Bool(accesscli.FlagAll, false, accesscli.FlagAllUsage)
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
// leaf's recipient, whoever claims it. --skip, when given, replaces the
// file's skip reasons.
func CmdClaim() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "claim [json-file]",
		Short: "Claim finalized rewards, read from a JSON MsgClaim; each reward is paid to its leaf's recipient",
		Long: "Claim finalized rewards. The file is a MsgClaim in JSON: items, each a leaf of a FINALIZED distribution " +
			"(distribution_type, date YYYY-MM-DD, index, recipient, reward_type, amount in base units, attributes one per " +
			"field in the reward type's order, \"\" for an optional field with no value, and proof, the rewards-subtree " +
			"proof hashes in base64), and optionally skip. The distributor service gives each leaf and its proof. The " +
			"claimer is the --from address. Every item is paid, or the claim fails. A reward that can't be paid has its " +
			"reasons: claim.already_paid, or one of the network's own. It is skipped instead, paying " +
			"nothing, only if every one of its reasons is named in skip (--skip replaces the file's); the response gives " +
			"each item's result and reasons. An invalid item, a paused date, a recipient the chain can't pay or a failure " +
			"of the network's claim check always fails the claim; an error about one item starts with its position, " +
			"\"item i: \", counting from 0. A claim pays the normal fee; where the network makes claims for the sender's own rewards " +
			"fee-exempt (fee_exemptions.self_claims), a claim whose every item pays the --from address may be sent with no " +
			"fee, alone in its transaction, if it would pay at least one reward.",
		Example: `nodelabsd tx distro claim claim.json --from dev0 --gas auto --gas-adjustment 1.5 --gas-prices 10000000anodelabs
nodelabsd tx distro claim claim.json --skip claim.already_paid --from dev0 --gas auto --gas-adjustment 1.5 --gas-prices 10000000anodelabs

where claim.json is
{"items": [{"distribution_type": "network", "date": "2026-11-14", "index": "4117",
  "recipient": "nodelabs1...", "reward_type": "network.node.lite", "amount": "1211693709",
  "attributes": [], "proof": ["3q2+7w...=", "..."]}],
 "skip": ["claim.already_paid"]}`,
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
			// The flag, given, replaces the file's reasons; --skip "" names
			// none.
			if cmd.Flags().Changed(flagSkip) {
				if msg.Skip, err = cmd.Flags().GetStringSlice(flagSkip); err != nil {
					return err
				}
			}
			if err := msg.ValidateBasic(); err != nil {
				return err
			}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), &msg)
		},
	}
	cmd.Flags().StringSlice(flagSkip, nil, "the reasons for which a reward is skipped instead of failing the claim, comma-separated: "+
		"claim.already_paid, or one of the network's own (sets skip, replacing the file's)")
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// The claim command's flag (D-180).
const flagSkip = "skip"
