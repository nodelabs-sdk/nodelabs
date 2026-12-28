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
	flagSlashFraction     = "slash-fraction"
	flagMinRemaining      = "min-remaining"
	flagResolutionSummary = "resolution-summary"
	flagResolutionURI     = "resolution-uri"
)

// The reject and close commands are custom because the slash fraction is a
// LegacyDec, which autocli in this SDK version sends as the decimal text,
// not the integer form the message's encoding needs.

// rulingFields are a reject or close command's values.
type rulingFields struct {
	signer       string
	id           uint64
	fraction     math.LegacyDec
	minRemaining *time.Duration
	summary, uri string
}

// CmdRejectChallenge is reject-challenge [challenge-id].
func CmdRejectChallenge() *cobra.Command {
	return rulingCmd("reject-challenge",
		"Reject a challenge under review, slashing --slash-fraction of its bond and leaving at least --min-remaining of the challenge period (needs challenge.reject)",
		`nodelabsd tx distro reject-challenge 1 --resolution-summary "The tree is correct" --slash-fraction 0.2 --min-remaining 24h --from reviewer`,
		func(f rulingFields) sdk.Msg {
			return &types.MsgRejectChallenge{
				Signer: f.signer, ChallengeId: f.id, SlashFraction: f.fraction, MinRemaining: f.minRemaining,
				ResolutionSummary: f.summary, ResolutionUri: f.uri,
			}
		})
}

// CmdCloseChallenge is close-challenge [challenge-id].
func CmdCloseChallenge() *cobra.Command {
	return rulingCmd("close-challenge",
		"Close a challenge under review without a finding, slashing --slash-fraction of its bond and leaving at least --min-remaining of the challenge period (needs challenge.close)",
		`nodelabsd tx distro close-challenge 1 --resolution-summary "A duplicate of challenge 2" --from reviewer`,
		func(f rulingFields) sdk.Msg {
			return &types.MsgCloseChallenge{
				Signer: f.signer, ChallengeId: f.id, SlashFraction: f.fraction, MinRemaining: f.minRemaining,
				ResolutionSummary: f.summary, ResolutionUri: f.uri,
			}
		})
}

func rulingCmd(use, short, example string, build func(rulingFields) sdk.Msg) *cobra.Command {
	cmd := &cobra.Command{
		Use:     use + " [challenge-id]",
		Short:   short,
		Example: example,
		Args:    cobra.ExactArgs(1),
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
			summary, _ := cmd.Flags().GetString(flagResolutionSummary)
			uri, _ := cmd.Flags().GetString(flagResolutionURI)
			msg := build(rulingFields{
				signer: clientCtx.GetFromAddress().String(), id: id, fraction: fraction, minRemaining: min,
				summary: summary, uri: uri,
			})
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	cmd.Flags().String(flagSlashFraction, "", "part of the bond slashed, 0 to 1 (default 0)")
	cmd.Flags().Duration(flagMinRemaining, 0, "least time left of the challenge period, at least extensions.challenge.min (the default)")
	cmd.Flags().String(flagResolutionSummary, "", "a short explanation of the ruling (optional)")
	cmd.Flags().String(flagResolutionURI, "", "a longer explanation of the ruling: ipfs:// and a CID (optional)")
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}
