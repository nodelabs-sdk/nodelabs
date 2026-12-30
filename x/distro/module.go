package distro

import (
	"context"
	"encoding/json"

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

// ConsensusVersion is the module's own state version: the version of the
// state layout this code writes. A migration of the module's state raises
// it and registers a migration (registerMigrations).
const ConsensusVersion = 1

// ConsensusVersionOffset is added to ConsensusVersion in the version the
// module reports to the app (AppModule.ConsensusVersion), and in every
// migration it registers. A network sets it when the store name "distro"
// already holds an earlier module whose stored version is at or above
// ConsensusVersion, so the stored number never goes down: an offset of 2
// reports 3, and the module's own migration from 1 to 2 is registered as
// 3 to 4. It is app wiring, set once in code (WithConsensusVersionOffset,
// or a ConsensusVersionOffset supplied to depinject), never a parameter.
// The default, 0, reports ConsensusVersion itself.
type ConsensusVersionOffset uint64

// migration is one of the module's own state migrations, from its own
// version From to From+1. Its handler is built from the module, so it can
// use the keeper.
type migration struct {
	From    uint64
	Handler func(am AppModule) module.MigrationHandler
}

// migrations are the module's state migrations, by its own version numbers
// (ConsensusVersion's), in order. There are none at version 1. A migration
// added here is registered by registerMigrations with the app's offset; never
// call cfg.RegisterMigration for this module anywhere else, or a network with
// an offset would register it at the wrong version.
var migrations []migration

var (
	_ module.AppModuleBasic   = AppModuleBasic{}
	_ module.AppModuleGenesis = AppModule{}
	_ module.AppModule        = AppModule{}

	_ appmodule.HasBeginBlocker = AppModule{}
	_ appmodule.HasEndBlocker   = AppModule{}
	_ autocli.HasAutoCLIConfig  = AppModule{}
)

// AppModuleBasic is the module's basic part.
type AppModuleBasic struct{}

// AppModule is the distro module. Its block work runs in its BeginBlocker, in
// any position among the app's BeginBlockers (D-8), except closing the
// distributions whose last reward was claimed in the block, which runs in its
// EndBlocker (D-222). The app lists it in its EndBlock order after the
// Governance Module (types.ValidateEndBlockerOrder). It has no PreBlocker.
type AppModule struct {
	AppModuleBasic
	keeper keeper.Keeper
	// versionOffset is the app's ConsensusVersionOffset, 0 unless set.
	versionOffset uint64
}

// NewAppModule builds the module. It reports ConsensusVersion until
// WithConsensusVersionOffset says otherwise. The codec is not used; the
// parameter stays so that callers need not change.
func NewAppModule(_ codec.Codec, k keeper.Keeper) *AppModule {
	return &AppModule{keeper: k}
}

// WithConsensusVersionOffset sets the app's ConsensusVersionOffset and
// returns the module. Set it before the module manager is built, and use
// the same value for every node of a chain and every later release: it
// decides the version stored for the module and which migrations run.
func (am *AppModule) WithConsensusVersionOffset(offset ConsensusVersionOffset) *AppModule {
	am.versionOffset = uint64(offset)
	return am
}

// Name returns "distro".
func (AppModuleBasic) Name() string { return types.ModuleName }

// DefaultGenesis returns the default genesis.
func (AppModuleBasic) DefaultGenesis(cdc codec.JSONCodec) json.RawMessage {
	return cdc.MustMarshalJSON(types.DefaultGenesis())
}

// ValidateGenesis validates a genesis state on its own, without the
// network's type definitions (types.GenesisState.Validate). AppModule
// overrides it with the definitions.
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

// ValidateGenesis validates a genesis state against the network's coded
// types (types.GenesisState.ValidateWithTypes): what InitGenesis checks
// before it writes anything.
func (am AppModule) ValidateGenesis(cdc codec.JSONCodec, _ client.TxEncodingConfig, bz json.RawMessage) error {
	var gs types.GenesisState
	if err := cdc.UnmarshalJSON(bz, &gs); err != nil {
		return err
	}
	if err := gs.ValidateWithTypes(am.keeper.TypeDefinitions()); err != nil {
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

// GetTxCmd returns the six hand-written transaction commands (cli.GetTxCmd):
// grant and revoke access, vote, claim, and the two challenge rulings that
// take a decimal.
func (AppModuleBasic) GetTxCmd() *cobra.Command { return cli.GetTxCmd() }

// GetQueryCmd returns the hand-written query command, claimed-rewards
// (cli.GetQueryCmd); autocli adds the other query commands to it.
func (AppModuleBasic) GetQueryCmd() *cobra.Command { return cli.GetQueryCmd() }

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

// RegisterServices registers the Msg and Query servers and the module's
// migrations (registerMigrations).
func (am AppModule) RegisterServices(cfg module.Configurator) {
	types.RegisterMsgServer(cfg.MsgServer(), keeper.NewMsgServerImpl(am.keeper))
	types.RegisterQueryServer(cfg.QueryServer(), keeper.NewQuerier(am.keeper))
	if err := am.registerMigrations(cfg); err != nil {
		panic(err)
	}
}

// registerMigrations registers every migration in migrations from its own
// version plus the app's offset, so a network with offset 2 runs the
// module's migration from 1 to 2 as 3 to 4. It is the only place this
// module registers a migration.
func (am AppModule) registerMigrations(cfg module.Configurator) error {
	for _, m := range migrations {
		if err := cfg.RegisterMigration(types.ModuleName, m.From+am.versionOffset, m.Handler(am)); err != nil {
			return err
		}
	}
	return nil
}

// BeginBlock runs the start-of-block step. Its position among the app's
// BeginBlockers does not matter, and an upgrade handler calls nothing first.
func (am AppModule) BeginBlock(ctx context.Context) error {
	return am.keeper.BeginBlock(ctx)
}

// EndBlock runs the end-of-block step: it closes the distributions whose last
// reward was claimed in the block (Technical reference 8.7, D-222). The app
// lists the module after the Governance Module in its EndBlock order, and
// after any other module that runs messages at the end of a block
// (types.ValidateEndBlockerOrder).
func (am AppModule) EndBlock(ctx context.Context) error {
	return am.keeper.EndBlock(ctx)
}

// ConsensusVersion returns the version the module reports: ConsensusVersion
// plus the app's ConsensusVersionOffset (1 unless the app sets one).
func (am AppModule) ConsensusVersion() uint64 { return ConsensusVersion + am.versionOffset }

// IsAppModule implements appmodule.AppModule.
func (AppModule) IsAppModule() {}

// IsOnePerModuleType implements depinject.OnePerModuleType.
func (AppModule) IsOnePerModuleType() {}
