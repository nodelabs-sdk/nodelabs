package types_test

import (
	"encoding/hex"
	"testing"

	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/codec"
	gogoproto "github.com/cosmos/gogoproto/proto"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// A summary's per-type total is the message distro.v2.RewardTypeTotal, as
// the Technical reference names it. The rename from RewardTypeAmount kept
// its fields and their numbers, so its bytes and its JSON are unchanged.
func TestRewardTypeTotalMessage(t *testing.T) {
	require.Equal(t, "distro.v2.RewardTypeTotal", gogoproto.MessageName(&types.RewardTypeTotal{}))

	total := types.RewardTypeTotal{RewardType: "network.node.lite", Amount: math.NewInt(300)}
	bz, err := total.Marshal()
	require.NoError(t, err)
	// Field 1, reward_type, and field 2, amount as its decimal text.
	want := "0a11" + hex.EncodeToString([]byte("network.node.lite")) + "1203" + hex.EncodeToString([]byte("300"))
	require.Equal(t, want, hex.EncodeToString(bz))
	js, err := codec.ProtoMarshalJSON(&total, nil)
	require.NoError(t, err)
	require.JSONEq(t, `{"reward_type":"network.node.lite","amount":"300"}`, string(js))
}
