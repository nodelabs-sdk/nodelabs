package network_test

import (
	"encoding/json"
	"testing"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/stretchr/testify/require"

	network "github.com/nodelabs-sdk/nodelabs/x/network"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// TestGenesisRejectsRemovedCaps: consensus version 3 removed the caps on a
// zero-fee transaction from the x/network settings; the limits are now code.
// A genesis file that still sets one of them is rejected rather than
// silently dropped.
func TestGenesisRejectsRemovedCaps(t *testing.T) {
	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)
	am := network.AppModuleBasic{}

	raw := am.DefaultGenesis(cdc)
	require.NoError(t, am.ValidateGenesis(cdc, nil, raw))

	for _, field := range []string{"max_gasless_gas", "max_gasless_msgs", "max_gasless_tx_bytes"} {
		var doc map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &doc))
		var params map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(doc["params"], &params))
		params[field] = json.RawMessage(`"300000"`)
		doc["params"], _ = json.Marshal(params)
		withCap, err := json.Marshal(doc)
		require.NoError(t, err)

		require.Error(t, am.ValidateGenesis(cdc, nil, withCap), field)
	}
}
