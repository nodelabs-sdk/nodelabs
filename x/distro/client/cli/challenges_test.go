package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/client/cli"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// reject-challenge and close-challenge take the challenge id and the
// challenged distribution's type and date; the resolution summary and URI
// are optional flags, beside the slash fraction and the least time left.
func TestRulingCommandsTakeOptionalResolution(t *testing.T) {
	for _, use := range []string{"reject-challenge", "close-challenge"} {
		cmd, _, err := cli.GetTxCmd().Find([]string{use})
		require.NoError(t, err, use)
		require.Equal(t, use+" [challenge-id] [distribution-type] [date]", cmd.Use)
		require.NoError(t, cmd.Args(cmd, []string{"1", "network", "2026-11-14"}), use)
		require.Error(t, cmd.Args(cmd, []string{"1"}), use+": the type and date are required")
		require.Error(t, cmd.Args(cmd, []string{"1", "network", "2026-11-14", "a reason"}), use+": no positional reason")
		for _, flag := range []string{"resolution-summary", "resolution-uri", "slash-fraction", "min-remaining"} {
			f := cmd.Flags().Lookup(flag)
			require.NotNil(t, f, "%s --%s", use, flag)
		}
		require.Equal(t, "", cmd.Flags().Lookup("resolution-summary").DefValue)
		require.Equal(t, "", cmd.Flags().Lookup("resolution-uri").DefValue)
	}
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
