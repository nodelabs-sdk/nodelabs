package feeexempt_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/core/store"
	"cosmossdk.io/depinject"
	"cosmossdk.io/log"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"

	modulev1 "github.com/nodelabs-sdk/nodelabs/api/feeexempt/module/v1"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

// TestProvideModuleRequiresMessages: under dependency injection the
// fee-exempt message list is a required input. An app that does not supply
// it fails with depinject's error instead of starting with an empty list.
func TestProvideModuleRequiresMessages(t *testing.T) {
	inputs := depinject.Supply(
		&modulev1.Module{},
		codec.Codec(codec.NewProtoCodec(codectypes.NewInterfaceRegistry())),
		store.KVStoreService(runtime.NewKVStoreService(storetypes.NewKVStoreKey(types.StoreKey))),
		log.NewNopLogger(),
	)

	var k keeper.Keeper
	err := depinject.Inject(depinject.Configs(depinject.ProvideInModule(types.ModuleName, feeexempt.ProvideModule), inputs), &k)
	require.ErrorContains(t, err, "feeexempt.Messages")

	msgs := []types.Message{{TypeURL: "/nodelabs.example.v1.MsgExample", MaxGas: 1, MaxBytes: 1}}
	err = depinject.Inject(depinject.Configs(
		depinject.ProvideInModule(types.ModuleName, feeexempt.ProvideModule),
		inputs,
		depinject.Supply(feeexempt.Messages{List: msgs}),
	), &k)
	require.NoError(t, err)
	require.Equal(t, msgs, k.Messages())
}
