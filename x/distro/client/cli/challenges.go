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
	flagSlashFraction               = "slash-fraction"
	flagMinChallengePeriodRemaining = "min-challenge-period-remaining"
	flagResolutionSummary           = "resolution-summary"
	flagResolutionURI               = "resolution-uri"
	flagEvidenceSummary             = "evidence-summary"
	flagEvidenceURI                 = "evidence-uri"
)

// The filing and evidence commands are custom because the bond is a coin
// and the evidence a nested message, which autocli in this SDK version takes
// only as JSON. The bond is an argument the person types: the command never
// reads challenges.bond to fill it in, so the amount sent is always one the
// person has seen. If it is not the network's current bond, the message
// fails with ErrChallengeBondMismatch, whose text gives the current one.
//
// Every command about a challenge takes the challenged distribution's type
// and date after the challenge id. The commands never read them from the
// challenge, since that would defeat the check.

// CmdFileChallenge is file-challenge [distribution-type] [date] [bond]
// [summary].
func CmdFileChallenge() *cobra.Command {
	cmd := &cobra.Command{
		Use: "file-challenge [distribution-type] [date] [bond] [summary]",
		Short: "Challenge a VOTING, APPROVED or STALE distribution, posting [bond], which must be exactly the network's challenges.bond, " +
			"into the bond account until the challenge is ruled on",
		Long: "Challenge a VOTING, APPROVED or STALE distribution. [bond] is the bond you agree to post, such as 1000stake: it must be " +
			"exactly the network's challenges.bond (query it with `nodelabsd query distro params`); if it is not, the message fails, " +
			"takes nothing, and its error gives the current bond. [summary] says what is wrong with the distribution. Evidence is " +
			"optional: --evidence-summary says what it shows and --evidence-uri links to it; more can be added later with " +
			"add-challenge-evidence.",
		Example: `nodelabsd tx distro file-challenge network 2026-11-14 1000stake "Rewards for node X are double counted" --from alice
nodelabsd tx distro file-challenge network 2026-11-14 1000stake "Rewards for node X are double counted" --evidence-summary "Node X appears twice in the tree" --evidence-uri ipfs://bafybeigdyrzt5sfp7udm7hu76uh7y26nf3efuylqabf3oclgtqy55fbzdi --from alice`,
		Args: cobra.ExactArgs(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			msg, err := FileChallengeMsg(cmd, clientCtx.GetFromAddress().String(), args)
			if err != nil {
				return err
			}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	cmd.Flags().String(flagEvidenceSummary, "", "optional evidence: what it shows (required with --evidence-uri)")
	cmd.Flags().String(flagEvidenceURI, "", "optional ipfs:// link to the evidence")
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// FileChallengeMsg builds the MsgFileChallenge that file-challenge sends
// from its arguments and flags: the bond exactly as typed, and evidence only
// when a flag gives some.
func FileChallengeMsg(cmd *cobra.Command, challenger string, args []string) (*types.MsgFileChallenge, error) {
	bond, err := sdk.ParseCoinNormalized(args[2])
	if err != nil {
		return nil, fmt.Errorf("invalid bond %q: %w", args[2], err)
	}
	summary, _ := cmd.Flags().GetString(flagEvidenceSummary)
	uri, _ := cmd.Flags().GetString(flagEvidenceURI)
	msg := &types.MsgFileChallenge{Challenger: challenger, DistributionType: args[0], Date: args[1], Bond: bond, Summary: args[3]}
	if summary != "" || uri != "" {
		msg.Evidence = &types.EvidenceInput{Summary: summary, Uri: uri}
	}
	return msg, nil
}

// CmdAddChallengeEvidence is add-challenge-evidence [challenge-id]
// [distribution-type] [date] [evidence-summary].
func CmdAddChallengeEvidence() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add-challenge-evidence [challenge-id] [distribution-type] [date] [evidence-summary]",
		Short: "Add evidence to your OPEN challenge, until it has limits.max_evidence_entries entries, counting any given at filing",
		Long: "Add an evidence entry to your OPEN challenge. [distribution-type] and [date] must be the challenged distribution's. " +
			"[evidence-summary] says what the evidence shows, and --evidence-uri optionally links to it. The response's " +
			"evidence_index is the entry's position in the challenge's evidence, from 0.",
		Example: `nodelabsd tx distro add-challenge-evidence 1 network 2026-11-14 "Node X appears twice in the rewards tree" --evidence-uri ipfs://QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG --from alice`,
		Args:    cobra.ExactArgs(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			id, err := parseChallengeID(args[0])
			if err != nil {
				return err
			}
			uri, _ := cmd.Flags().GetString(flagEvidenceURI)
			msg := &types.MsgAddChallengeEvidence{
				Challenger: clientCtx.GetFromAddress().String(), ChallengeId: id, DistributionType: args[1], Date: args[2],
				Evidence: &types.EvidenceInput{Summary: args[3], Uri: uri},
			}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	cmd.Flags().String(flagEvidenceURI, "", "optional ipfs:// link to the evidence")
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

func parseChallengeID(s string) (uint64, error) {
	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid challenge id %q: %w", s, err)
	}
	return id, nil
}

// The reject and close commands are custom because the slash fraction is a
// LegacyDec, which autocli in this SDK version sends as the decimal text,
// not the integer form the message's encoding needs. Close has no slash
// fraction, and shares the reject command's shape so the two take the same
// arguments and flags otherwise.

// CmdRejectChallenge is reject-challenge [challenge-id] [distribution-type]
// [date] --slash-fraction, which is required: 0 slashes nothing.
func CmdRejectChallenge() *cobra.Command {
	return rulingCmd("reject-challenge",
		"Reject a challenge under review, slashing --slash-fraction of its bond, which is required (0 slashes nothing); "+
			"on an APPROVED distribution, leave at least --min-challenge-period-remaining of the challenge period (needs challenge.reject)",
		`nodelabsd tx distro reject-challenge 1 network 2026-11-14 --resolution-summary "The tree is correct" --slash-fraction 0.2 --min-challenge-period-remaining 24h --from reviewer`,
		true, RejectChallengeMsg)
}

// CmdCloseChallenge is close-challenge [challenge-id] [distribution-type]
// [date].
func CmdCloseChallenge() *cobra.Command {
	return rulingCmd("close-challenge",
		"Close a challenge under review without a finding, returning its whole bond (to slash it, reject it instead); "+
			"on an APPROVED distribution, leave at least --min-challenge-period-remaining of the challenge period (needs challenge.close)",
		`nodelabsd tx distro close-challenge 1 network 2026-11-14 --resolution-summary "A duplicate of challenge 2" --from reviewer`,
		false, CloseChallengeMsg)
}

func rulingCmd(use, short, example string, slashes bool, build func(cmd *cobra.Command, signer string, args []string) (sdk.Msg, error)) *cobra.Command {
	cmd := &cobra.Command{
		Use:     use + " [challenge-id] [distribution-type] [date]",
		Short:   short,
		Example: example,
		Args:    cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			msg, err := build(cmd, clientCtx.GetFromAddress().String(), args)
			if err != nil {
				return err
			}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	if slashes {
		cmd.Flags().String(flagSlashFraction, "", "part of the bond slashed, from 0 to 1: required, 0 slashes nothing")
		_ = cmd.MarkFlagRequired(flagSlashFraction)
	}
	cmd.Flags().Duration(flagMinChallengePeriodRemaining, 0, "least time left of an APPROVED distribution's challenge period (optional; extensions.challenge.min always applies)")
	cmd.Flags().String(flagResolutionSummary, "", "a short explanation of the ruling (optional)")
	cmd.Flags().String(flagResolutionURI, "", "a longer explanation of the ruling: ipfs:// and a CID (optional)")
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}

// RejectChallengeMsg builds the MsgRejectChallenge that reject-challenge
// sends from its arguments and flags. --slash-fraction is required and has
// no default; min_challenge_period_remaining is set only when its flag is
// given.
func RejectChallengeMsg(cmd *cobra.Command, signer string, args []string) (sdk.Msg, error) {
	id, remaining, summary, uri, err := rulingFlags(cmd, args)
	if err != nil {
		return nil, err
	}
	s, _ := cmd.Flags().GetString(flagSlashFraction)
	if s == "" {
		return nil, fmt.Errorf("--%s is required: give the share of the bond to slash, from 0 to 1; 0 slashes nothing", flagSlashFraction)
	}
	fraction, err := math.LegacyNewDecFromStr(s)
	if err != nil {
		return nil, fmt.Errorf("invalid --%s %q: %w", flagSlashFraction, s, err)
	}
	return &types.MsgRejectChallenge{
		Signer: signer, ChallengeId: id, DistributionType: args[1], Date: args[2],
		SlashFraction: fraction, MinChallengePeriodRemaining: remaining,
		ResolutionSummary: summary, ResolutionUri: uri,
	}, nil
}

// CloseChallengeMsg builds the MsgCloseChallenge that close-challenge sends
// from its arguments and flags. A close has no slash fraction.
func CloseChallengeMsg(cmd *cobra.Command, signer string, args []string) (sdk.Msg, error) {
	id, remaining, summary, uri, err := rulingFlags(cmd, args)
	if err != nil {
		return nil, err
	}
	return &types.MsgCloseChallenge{
		Signer: signer, ChallengeId: id, DistributionType: args[1], Date: args[2],
		MinChallengePeriodRemaining: remaining, ResolutionSummary: summary, ResolutionUri: uri,
	}, nil
}

// rulingFlags reads what a reject or close command shares: the challenge
// id, --min-challenge-period-remaining (nil unless given) and the
// resolution summary and URI.
func rulingFlags(cmd *cobra.Command, args []string) (uint64, *time.Duration, string, string, error) {
	id, err := parseChallengeID(args[0])
	if err != nil {
		return 0, nil, "", "", err
	}
	var remaining *time.Duration
	if cmd.Flags().Changed(flagMinChallengePeriodRemaining) {
		d, err := cmd.Flags().GetDuration(flagMinChallengePeriodRemaining)
		if err != nil {
			return 0, nil, "", "", err
		}
		remaining = &d
	}
	summary, _ := cmd.Flags().GetString(flagResolutionSummary)
	uri, _ := cmd.Flags().GetString(flagResolutionURI)
	return id, remaining, summary, uri, nil
}
