package distro

import (
	"github.com/cosmos/cosmos-sdk/codec"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"cosmossdk.io/core/appmodule"
	"cosmossdk.io/core/store"
	"cosmossdk.io/depinject"
	"cosmossdk.io/log"

	modulev2 "github.com/nodelabs-sdk/nodelabs/api/distro/module/v2"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
)

var _ appmodule.AppModule = AppModule{}

func init() {
	appmodule.Register(&modulev2.Module{}, appmodule.Provide(ProvideModule))
}

// ModuleInputs are the depinject inputs. Stage 1 needs no other keeper.
type ModuleInputs struct {
	depinject.In

	Config       *modulev2.Module
	Cdc          codec.Codec
	StoreService store.KVStoreService
	Logger       log.Logger
}

// ModuleOutputs are the depinject outputs.
type ModuleOutputs struct {
	depinject.Out

	Module appmodule.AppModule
	Keeper keeper.Keeper
}

// ProvideModule builds the module with the app's logger and the configured
// authority. Two gaps in the sibling modules' depinject are not repeated
// here: a logger of their own on stderr, which ignores the node's log
// settings, and in x/license a hard-coded governance address.
func ProvideModule(in ModuleInputs) ModuleOutputs {
	k := keeper.NewKeeper(in.Cdc, in.StoreService, in.Logger, Authority(in.Config))
	return ModuleOutputs{Module: NewAppModule(in.Cdc, k), Keeper: k}
}

// Authority returns the configured authority as an address, or "" when none
// is configured. The default lives in one place, keeper.NewKeeper, which
// turns "" into the governance module address; an app that builds the keeper
// by hand gets the same default.
func Authority(cfg *modulev2.Module) string {
	if cfg == nil || cfg.Authority == "" {
		return ""
	}
	return authtypes.NewModuleAddressOrBech32Address(cfg.Authority).String()
}
