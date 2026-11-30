package distro

import (
	"os"

	"github.com/cosmos/cosmos-sdk/codec"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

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
}

// ModuleOutputs are the depinject outputs.
type ModuleOutputs struct {
	depinject.Out

	Module appmodule.AppModule
	Keeper keeper.Keeper
}

// ProvideModule builds the module, honouring a configured authority (the gap
// in x/license, whose depinject hard-codes the governance address, is not
// repeated here).
func ProvideModule(in ModuleInputs) ModuleOutputs {
	k := keeper.NewKeeper(in.Cdc, in.StoreService, log.NewLogger(os.Stderr), Authority(in.Config))
	return ModuleOutputs{Module: NewAppModule(in.Cdc, k), Keeper: k}
}

// Authority returns the configured authority, or the governance module
// address when none is configured.
func Authority(cfg *modulev2.Module) string {
	if cfg != nil && cfg.Authority != "" {
		return authtypes.NewModuleAddressOrBech32Address(cfg.Authority).String()
	}
	return authtypes.NewModuleAddress(govtypes.ModuleName).String()
}
