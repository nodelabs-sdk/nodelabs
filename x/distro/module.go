package distro

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/grpc-ecosystem/grpc-gateway/runtime"
	"github.com/spf13/cobra"

	abci "github.com/cometbft/cometbft/abci/types"

	"cosmossdk.io/client/v2/autocli"
	"cosmossdk.io/core/appmodule"
	errorsmod "cosmossdk.io/errors"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	"github.com/nodelabs-sdk/nodelabs/x/distro/client/cli"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// ConsensusVersion is the module's state version.
const ConsensusVersion = 1

var (
	_ module.AppModuleBasic   = AppModuleBasic{}
	_ module.AppModuleGenesis = AppModule{}
	_ module.AppModule        = AppModule{}

	_ appmodule.HasPreBlocker  = AppModule{}
	_ autocli.HasAutoCLIConfig = AppModule{}
)

// AppModuleBasic is the module's basic part.
type AppModuleBasic struct{ cdc codec.Codec }

// AppModule is the distro module. All of its block work runs in its
// PreBlocker; it has no BeginBlocker and no EndBlocker (DV2.R58).
type AppModule struct {
	AppModuleBasic
	keeper keeper.Keeper
}

// NewAppModule builds the module.
func NewAppModule(cdc codec.Codec, k keeper.Keeper) *AppModule {
	return &AppModule{AppModuleBasic: AppModuleBasic{cdc: cdc}, keeper: k}
}

// Name returns "distro".
func (AppModuleBasic) Name() string { return types.ModuleName }

// DefaultGenesis returns the default genesis. It is not a working
// configuration: challenge_bond and reward_denom have no default.
func (AppModuleBasic) DefaultGenesis(cdc codec.JSONCodec) json.RawMessage {
	return cdc.MustMarshalJSON(types.DefaultGenesis())
}

// ValidateGenesis validates a genesis state.
func (AppModuleBasic) ValidateGenesis(cdc codec.JSONCodec, _ client.TxEncodingConfig, bz json.RawMessage) error {
	var gs types.GenesisState
	if err := cdc.UnmarshalJSON(bz, &gs); err != nil {
		return err
	}
	if err := gs.Validate(); err != nil {
		return errorsmod.Wrap(err, "genesis validation")
	}
	return nil
}

// RegisterGRPCGatewayRoutes registers the REST routes under /nodelabs/distro.
func (AppModuleBasic) RegisterGRPCGatewayRoutes(clientCtx client.Context, mux *runtime.ServeMux) {
	if err := types.RegisterQueryHandlerClient(context.Background(), mux, types.NewQueryClient(clientCtx)); err != nil {
		panic(err)
	}
}

// RegisterLegacyAminoCodec registers amino names.
func (AppModuleBasic) RegisterLegacyAminoCodec(cdc *codec.LegacyAmino) {
	types.RegisterLegacyAminoCodec(cdc)
}

// RegisterInterfaces registers the messages.
func (AppModuleBasic) RegisterInterfaces(r codectypes.InterfaceRegistry) { types.RegisterInterfaces(r) }

// GetTxCmd returns the custom access commands.
func (AppModuleBasic) GetTxCmd() *cobra.Command { return cli.GetTxCmd() }

// InitGenesis imports genesis.
func (am AppModule) InitGenesis(ctx sdk.Context, cdc codec.JSONCodec, bz json.RawMessage) []abci.ValidatorUpdate {
	var gs types.GenesisState
	cdc.MustUnmarshalJSON(bz, &gs)
	if err := am.keeper.InitGenesis(ctx, &gs); err != nil {
		panic(err)
	}
	return nil
}

// ExportGenesis exports genesis.
func (am AppModule) ExportGenesis(ctx sdk.Context, cdc codec.JSONCodec) json.RawMessage {
	gs, err := am.keeper.ExportGenesis(ctx)
	if err != nil {
		panic(err)
	}
	return cdc.MustMarshalJSON(gs)
}

// RegisterServices registers the Msg and Query servers.
func (am AppModule) RegisterServices(cfg module.Configurator) {
	types.RegisterMsgServer(cfg.MsgServer(), keeper.NewMsgServerImpl(am.keeper))
	types.RegisterQueryServer(cfg.QueryServer(), keeper.NewQuerier(am.keeper))
}

// PreBlock runs the start-of-block step. The app must register it
// immediately after x/upgrade's: see CheckPreBlockerOrder.
func (am AppModule) PreBlock(ctx context.Context) (appmodule.ResponsePreBlock, error) {
	return sdk.ResponsePreBlock{}, am.keeper.PreBlocker(ctx)
}

// upgradeModuleName is x/upgrade's module name. It is written out rather
// than imported so this module does not depend on x/upgrade for one string.
const upgradeModuleName = "upgrade"

// CheckPreBlockerOrder returns an error unless the PreBlocker order starts
// with x/upgrade and then distro (DV2.R52, DV2.R281). Snapshots must see the
// state the previous block left: only x/upgrade, whose upgrade handlers call
// RecordDueSnapshots before migrating (DV2.R284), may run first. An app calls
// it after SetOrderPreBlockers and refuses to start on an error (O-26).
func CheckPreBlockerOrder(order []string) error {
	if len(order) < 2 || order[0] != upgradeModuleName || order[1] != types.ModuleName {
		return fmt.Errorf("the PreBlocker order must start with %q then %q, got %q", upgradeModuleName, types.ModuleName, order)
	}
	for _, name := range order[2:] {
		if name == types.ModuleName {
			return fmt.Errorf("%q is listed in the PreBlocker order more than once: %q", types.ModuleName, order)
		}
	}
	return nil
}

// ConsensusVersion returns the state version.
func (AppModule) ConsensusVersion() uint64 { return ConsensusVersion }

// IsAppModule implements appmodule.AppModule.
func (AppModule) IsAppModule() {}

// IsOnePerModuleType implements depinject.OnePerModuleType.
func (AppModule) IsOnePerModuleType() {}
