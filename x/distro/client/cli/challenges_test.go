package cli_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/client/cli"
)

// reject-challenge and close-challenge take only the challenge id; the
// resolution summary and URI are optional flags, beside the slash fraction
// and the least time left.
func TestRulingCommandsTakeOptionalResolution(t *testing.T) {
	for _, use := range []string{"reject-challenge", "close-challenge"} {
		cmd, _, err := cli.GetTxCmd().Find([]string{use})
		require.NoError(t, err, use)
		require.Equal(t, use+" [challenge-id]", cmd.Use)
		require.NoError(t, cmd.Args(cmd, []string{"1"}), use)
		require.Error(t, cmd.Args(cmd, []string{"1", "a reason"}), use+": no positional reason")
		for _, flag := range []string{"resolution-summary", "resolution-uri", "slash-fraction", "min-remaining"} {
			f := cmd.Flags().Lookup(flag)
			require.NotNil(t, f, "%s --%s", use, flag)
		}
		require.Equal(t, "", cmd.Flags().Lookup("resolution-summary").DefValue)
		require.Equal(t, "", cmd.Flags().Lookup("resolution-uri").DefValue)
	}
}
