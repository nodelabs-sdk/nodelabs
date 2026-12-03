package feeexempt

import (
	"github.com/cosmos/cosmos-sdk/codec"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"cosmossdk.io/core/appmodule"
	"cosmossdk.io/core/store"
	"cosmossdk.io/depinject"
	"cosmossdk.io/log"

	modulev1 "github.com/nodelabs-sdk/nodelabs/api/feeexempt/module/v1"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

var _ appmodule.AppModule = AppModule{}

func init() {
	appmodule.Register(
		&modulev1.Module{},
		appmodule.Provide(ProvideModule),
	)
}

// Messages is the fee-exempt message list an app supplies to dependency
// injection, for example with depinject.Supply. It must be the list the
// app's gate serves (ante.MergeMessages of the same registrations). It is a
// required input: an app that does not supply it fails at start-up with
// depinject's error, instead of starting with an empty list that would
// reject every disabled_messages entry and answer the Messages query with
// nothing.
type Messages struct {
	List []types.Message
}

// ModuleInputs are the dependency-injection inputs.
type ModuleInputs struct {
	depinject.In

	Config       *modulev1.Module
	Cdc          codec.Codec
	StoreService store.KVStoreService
	Logger       log.Logger
	Messages     Messages
}

// ModuleOutputs are the dependency-injection outputs.
type ModuleOutputs struct {
	depinject.Out

	Module appmodule.AppModule
	Keeper keeper.Keeper
}

// ProvideModule builds the module with the app's logger and the configured
// authority.
func ProvideModule(in ModuleInputs) ModuleOutputs {
	k := keeper.NewKeeper(in.Cdc, in.StoreService, in.Logger, Authority(in.Config), in.Messages.List)
	return ModuleOutputs{Module: NewAppModule(in.Cdc, k), Keeper: k}
}

// Authority returns the configured authority as an address, or "" when none
// is configured, in which case keeper.NewKeeper uses the governance module
// account.
func Authority(cfg *modulev1.Module) string {
	if cfg == nil || cfg.Authority == "" {
		return ""
	}
	return authtypes.NewModuleAddressOrBech32Address(cfg.Authority).String()
}
