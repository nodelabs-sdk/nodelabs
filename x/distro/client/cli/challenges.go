package cli

import (
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/client/tx"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

const (
	flagSlashFraction = "slash-fraction"
	flagMinRemaining  = "min-remaining"
)

// The reject and close commands are custom because the slash fraction is a
// LegacyDec, which autocli in this SDK version sends as the decimal text,
// not the integer form the message's encoding needs.

// CmdRejectChallenge is reject-challenge [challenge-id] [reason].
func CmdRejectChallenge() *cobra.Command {
	return rulingCmd("reject-challenge",
		"Reject a challenge under review, slashing --slash-fraction of its bond and leaving at least --min-remaining of the challenge period (needs challenge.reject for the distribution type)",
		`nodelabsd tx distro reject-challenge 1 "The tree is correct" --slash-fraction 0.2 --min-remaining 24h --from reviewer`,
		func(signer string, id uint64, f math.LegacyDec, min *time.Duration, reason string) sdk.Msg {
			return &types.MsgRejectChallenge{Signer: signer, ChallengeId: id, SlashFraction: f, MinRemaining: min, Reason: reason}
		})
}

// CmdCloseChallenge is close-challenge [challenge-id] [reason].
func CmdCloseChallenge() *cobra.Command {
	return rulingCmd("close-challenge",
		"Close a challenge under review without a finding, slashing --slash-fraction of its bond and leaving at least --min-remaining of the challenge period (needs challenge.close for the distribution type)",
		`nodelabsd tx distro close-challenge 1 "Withdrawn by the challenger" --from reviewer`,
		func(signer string, id uint64, f math.LegacyDec, min *time.Duration, reason string) sdk.Msg {
			return &types.MsgCloseChallenge{Signer: signer, ChallengeId: id, SlashFraction: f, MinRemaining: min, Reason: reason}
		})
}

func rulingCmd(use, short, example string, build func(string, uint64, math.LegacyDec, *time.Duration, string) sdk.Msg) *cobra.Command {
	cmd := &cobra.Command{
		Use:     use + " [challenge-id] [reason]",
		Short:   short,
		Example: example,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			id, err := strconv.ParseUint(args[0], 10, 64)
			if err != nil {
				return fmt.Errorf("invalid challenge id %q: %w", args[0], err)
			}
			fraction := math.LegacyZeroDec()
			if s, _ := cmd.Flags().GetString(flagSlashFraction); s != "" {
				if fraction, err = math.LegacyNewDecFromStr(s); err != nil {
					return fmt.Errorf("invalid --%s %q: %w", flagSlashFraction, s, err)
				}
			}
			var min *time.Duration
			if cmd.Flags().Changed(flagMinRemaining) {
				d, err := cmd.Flags().GetDuration(flagMinRemaining)
				if err != nil {
					return err
				}
				min = &d
			}
			msg := build(clientCtx.GetFromAddress().String(), id, fraction, min, args[1])
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	cmd.Flags().String(flagSlashFraction, "", "part of the bond slashed, 0 to 1 (default 0)")
	cmd.Flags().Duration(flagMinRemaining, 0, "least time left of the challenge period, at least extensions.challenge.min (the default)")
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}
