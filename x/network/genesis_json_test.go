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

// withParamsField returns the genesis document raw with one params field set
// to value.
func withParamsField(t *testing.T, raw json.RawMessage, field, value string) json.RawMessage {
	t.Helper()
	var doc map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &doc))
	var params map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(doc["params"], &params))
	params[field] = json.RawMessage(value)
	var err error
	doc["params"], err = json.Marshal(params)
	require.NoError(t, err)
	out, err := json.Marshal(doc)
	require.NoError(t, err)
	return out
}

// TestGenesisRejectsRemovedCaps: consensus version 3 removed the caps on a
// zero-fee transaction from the x/network settings; the limits are now code.
// A genesis file that still sets max_gasless_tx_bytes (field 10, removed) is
// rejected rather than silently dropped. max_gasless_gas and max_gasless_msgs
// (fields 8 and 9) are known again as deprecated read-only fields: a genesis
// file that sets them is accepted, and InitGenesis ignores them
// (keeper.TestLegacyGaslessParamsNeverStored).
func TestGenesisRejectsRemovedCaps(t *testing.T) {
	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)
	am := network.AppModuleBasic{}

	raw := am.DefaultGenesis(cdc)
	require.NoError(t, am.ValidateGenesis(cdc, nil, raw))

	require.Error(t, am.ValidateGenesis(cdc, nil, withParamsField(t, raw, "max_gasless_tx_bytes", `"300000"`)))

	for _, field := range []string{"max_gasless_gas", "max_gasless_msgs"} {
		require.NoError(t, am.ValidateGenesis(cdc, nil, withParamsField(t, raw, field, `"300000"`)), field)
	}
}
