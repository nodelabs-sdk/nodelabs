package feeexempt_test

import (
	"testing"

	"cosmossdk.io/log"
	storetypes "cosmossdk.io/store/types"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

// TestDefaultGenesisJSON covers the `nodelabsd init` path: the JSON this
// module emits for a fresh chain passes its own ValidateGenesis.
func TestDefaultGenesisJSON(t *testing.T) {
	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)

	am := feeexempt.AppModuleBasic{}
	raw := am.DefaultGenesis(cdc)
	require.JSONEq(t, `{"params":{"max_gas":"700000","max_msgs":"10","max_tx_bytes":"50000","base_gas":"80000","base_tx_bytes":"256","disabled_messages":[]}}`, string(raw))
	require.NoError(t, am.ValidateGenesis(cdc, nil, raw))

	require.Error(t, am.ValidateGenesis(cdc, nil, []byte(`{"params":{"max_gas":"0","max_msgs":"10","max_tx_bytes":"50000","base_gas":"1","base_tx_bytes":"1","disabled_messages":[]}}`)))
}

// TestAppModuleValidateGenesisKnowsMessages: through the AppModule (which an
// app's module manager uses) genesis validation rejects a disabled_messages
// entry that is not a fee-exempt message, and unsorted or duplicate ones.
func TestAppModuleValidateGenesisKnowsMessages(t *testing.T) {
	registry := codectypes.NewInterfaceRegistry()
	types.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)
	key := storetypes.NewKVStoreKey(types.StoreKey)
	k := keeper.NewKeeper(cdc, runtime.NewKVStoreService(key), log.NewNopLogger(), "", []types.Message{
		{TypeURL: "/a.v1.MsgA", MaxGas: 1, MaxBytes: 1},
		{TypeURL: "/b.v1.MsgB", MaxGas: 1, MaxBytes: 1},
	})
	am := feeexempt.NewAppModule(cdc, k)

	doc := func(disabled string) []byte {
		return []byte(`{"params":{"max_gas":"700000","max_msgs":"10","max_tx_bytes":"50000","base_gas":"80000","base_tx_bytes":"256","disabled_messages":` + disabled + `}}`)
	}
	require.NoError(t, am.ValidateGenesis(cdc, nil, doc(`["/a.v1.MsgA","/b.v1.MsgB"]`)))
	require.ErrorContains(t, am.ValidateGenesis(cdc, nil, doc(`["/c.v1.MsgC"]`)), "not a fee-exempt message")
	require.ErrorContains(t, am.ValidateGenesis(cdc, nil, doc(`["/b.v1.MsgB","/a.v1.MsgA"]`)), "must be sorted")
	require.ErrorContains(t, am.ValidateGenesis(cdc, nil, doc(`["/a.v1.MsgA","/a.v1.MsgA"]`)), "twice")
}
