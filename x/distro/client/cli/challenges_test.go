package cli_test

import (
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/client/cli"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// reject-challenge and close-challenge take the challenge id and the
// challenged distribution's type and date; the resolution summary and URI
// and --min-challenge-period-remaining are optional flags. Only
// reject-challenge has --slash-fraction, and it is required: a rejection
// without it is refused before it is sent, and 0 is sent as 0. No command
// has --min-remaining.
func TestRulingCommandsTakeOptionalResolution(t *testing.T) {
	for _, use := range []string{"reject-challenge", "close-challenge"} {
		cmd, _, err := cli.GetTxCmd().Find([]string{use})
		require.NoError(t, err, use)
		require.Equal(t, use+" [challenge-id] [distribution-type] [date]", cmd.Use)
		require.NoError(t, cmd.Args(cmd, []string{"1", "network", "2026-11-14"}), use)
		require.Error(t, cmd.Args(cmd, []string{"1"}), use+": the type and date are required")
		require.Error(t, cmd.Args(cmd, []string{"1", "network", "2026-11-14", "a reason"}), use+": no positional reason")
		for _, flag := range []string{"resolution-summary", "resolution-uri", "min-challenge-period-remaining"} {
			f := cmd.Flags().Lookup(flag)
			require.NotNil(t, f, "%s --%s", use, flag)
		}
		require.Nil(t, cmd.Flags().Lookup("min-remaining"), use)
		require.Equal(t, "", cmd.Flags().Lookup("resolution-summary").DefValue)
		require.Equal(t, "", cmd.Flags().Lookup("resolution-uri").DefValue)
	}
	args := []string{"7", "network", "2026-11-14"}

	reject, _, err := cli.GetTxCmd().Find([]string{"reject-challenge"})
	require.NoError(t, err)
	f := reject.Flags().Lookup("slash-fraction")
	require.NotNil(t, f)
	require.Equal(t, "", f.DefValue, "no default")
	require.Equal(t, []string{"true"}, f.Annotations[cobra.BashCompOneRequiredFlag], "required")
	_, err = cli.RejectChallengeMsg(reject, "signer", args)
	require.ErrorContains(t, err, "--slash-fraction is required")
	require.NoError(t, reject.Flags().Set("slash-fraction", "0"))
	msg, err := cli.RejectChallengeMsg(reject, "signer", args)
	require.NoError(t, err)
	require.Equal(t, &types.MsgRejectChallenge{Signer: "signer", ChallengeId: 7, DistributionType: "network", Date: "2026-11-14",
		SlashFraction: math.LegacyZeroDec()}, msg)
	require.NoError(t, reject.Flags().Set("min-challenge-period-remaining", "24h"))
	msg, err = cli.RejectChallengeMsg(reject, "signer", args)
	require.NoError(t, err)
	require.Equal(t, 24*time.Hour, *msg.(*types.MsgRejectChallenge).MinChallengePeriodRemaining)

	closeCmd, _, err := cli.GetTxCmd().Find([]string{"close-challenge"})
	require.NoError(t, err)
	require.Nil(t, closeCmd.Flags().Lookup("slash-fraction"), "a close never slashes")
	msg, err = cli.CloseChallengeMsg(closeCmd, "signer", args)
	require.NoError(t, err)
	require.Equal(t, &types.MsgCloseChallenge{Signer: "signer", ChallengeId: 7, DistributionType: "network", Date: "2026-11-14"}, msg)
}

// file-challenge takes the bond as an argument and sends exactly what was
// typed: it never fills it in. Evidence is in the message only when a flag
// gives some. add-challenge-evidence takes the challenge id, type, date and
// the evidence's summary.
func TestFileChallengeCommandTakesTheBond(t *testing.T) {
	cmd, _, err := cli.GetTxCmd().Find([]string{"file-challenge"})
	require.NoError(t, err)
	require.Equal(t, "file-challenge [distribution-type] [date] [bond] [summary]", cmd.Use)
	require.Error(t, cmd.Args(cmd, []string{"network", "2026-11-14", "the tree is wrong"}), "the bond is required")
	require.NoError(t, cmd.Args(cmd, []string{"network", "2026-11-14", "1000stake", "the tree is wrong"}))

	args := []string{"network", "2026-11-14", "999stake", "the tree is wrong"}
	msg, err := cli.FileChallengeMsg(cmd, "challenger", args)
	require.NoError(t, err)
	require.Equal(t, &types.MsgFileChallenge{Challenger: "challenger", DistributionType: "network", Date: "2026-11-14",
		Bond: sdk.NewInt64Coin("stake", 999), Summary: "the tree is wrong"}, msg)

	require.NoError(t, cmd.Flags().Set("evidence-summary", "node X twice"))
	require.NoError(t, cmd.Flags().Set("evidence-uri", "ipfs://QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG"))
	msg, err = cli.FileChallengeMsg(cmd, "challenger", args)
	require.NoError(t, err)
	require.Equal(t, &types.EvidenceInput{Summary: "node X twice", Uri: "ipfs://QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG"}, msg.Evidence)

	_, err = cli.FileChallengeMsg(cmd, "challenger", []string{"network", "2026-11-14", "a lot", "the tree is wrong"})
	require.ErrorContains(t, err, "invalid bond")

	add, _, err := cli.GetTxCmd().Find([]string{"add-challenge-evidence"})
	require.NoError(t, err)
	require.Equal(t, "add-challenge-evidence [challenge-id] [distribution-type] [date] [evidence-summary]", add.Use)
	require.Error(t, add.Args(add, []string{"1", "more"}), "the type and date are required")
	require.NoError(t, add.Args(add, []string{"1", "network", "2026-11-14", "more"}))
	require.NotNil(t, add.Flags().Lookup("evidence-uri"))
}
