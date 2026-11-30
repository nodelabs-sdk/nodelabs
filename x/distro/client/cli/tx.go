// Package cli holds the distro commands autocli cannot express: the access
// commands, whose repeated grant entries do not map to positional args.
package cli

import (
	"fmt"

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
	cmd.AddCommand(CmdGrantAccess(), CmdRevokeAccess())
	return cmd
}

// CmdGrantAccess grants actions: grant-access [grantee] [actions] [scopes].
// [scopes] is a comma-delimited list of distribution type ids, or "-" for
// the module-wide actions operator.cap.* and wallet.*.
func CmdGrantAccess() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "grant-access [grantee] [actions] [scopes]",
		Short: "Grant actions to an address (owner signs)",
		Args:  cobra.ExactArgs(3),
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
		Args:  cobra.MinimumNArgs(2),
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
