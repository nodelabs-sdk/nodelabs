package types_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// ParseAddress accepts what ValidateAddress accepts and refuses what it
// refuses, with the same error, word for word; what it accepts it returns
// as the address's bytes.
func TestParseAddressMatchesValidateAddress(t *testing.T) {
	good := sample.AccAddress()
	for _, addr := range []string{
		good,
		strings.ToUpper(good),
		"",
		"not an address",
		"cosmos1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqnrql8a",
		good[:len(good)-1] + "q",
		sdk.AccAddress(make([]byte, 32)).String(),
	} {
		want := types.ValidateAddress("recipient", addr)
		got, err := types.ParseAddress("recipient", addr)
		if want == nil {
			require.NoError(t, err, addr)
			decoded, derr := sdk.AccAddressFromBech32(addr)
			require.NoError(t, derr)
			require.Equal(t, decoded, got)
			continue
		}
		require.Error(t, err, addr)
		require.Nil(t, got)
		require.Equal(t, want.Error(), err.Error(), addr)
		require.ErrorIs(t, err, types.ErrInvalidAddress)
	}
}
