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
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

var _ appmodule.AppModule = AppModule{}

func init() {
	appmodule.Register(&modulev2.Module{}, appmodule.Provide(ProvideModule))
}

// ModuleInputs are the depinject inputs. Definitions is the network's coded
// config, its algorithms (each with its effective date, the distribution
// types it lists and their reward types), and its optional claim check
// (with the reasons it may give, each a reason a claim can name in skip)
// and own actions, which the app supplies (D-192, D-179, D-180, D-182); an
// invalid one stops the app being built. LimitRules is the network's
// emission schedule and limit rules (D-61, D-199), and SummaryCheck its
// summary check (D-198), types.NoSummaryCheck{} for none, which the app
// supplies; both are required. TreeFormats is the network's list of SDK Tree
// Format versions, each with its first date (D-173), which the app supplies;
// it is required, and an empty or badly ordered list stops the app being
// built.
// NetworkKeeper is
// x/network's node registry, read by voting (D-16); without it voting-agent
// authorizations and votes fail. LicenseKeeper and StakingKeeper are what the tally
// reads weights from; without them those weights read zero. BankKeeper and
// AccountKeeper hold challenge bonds and are required.
//
// The app builds its fee-exemption gate from the keeper's AdmitFeeExempt,
// so the gate cannot be an input: the app passes it to the keeper with
// Keeper.SetFeeExemptChecker before the first block, or the node refuses to
// start.
type ModuleInputs struct {
	depinject.In

	Config       *modulev2.Module
	Cdc          codec.Codec
	StoreService store.KVStoreService
	// TransientStoreService is the module's transient store, which the
	// runtime provides and clears after every block: it holds the rewards
	// admitted zero-fee claims will pay in the block (D-203).
	TransientStoreService store.TransientStoreService
	Logger                log.Logger
	Definitions           types.Definitions
	LimitRules            types.LimitRules
	SummaryCheck          types.SummaryCheck
	TreeFormats           types.TreeFormats
	NetworkKeeper         types.NetworkKeeper `optional:"true"`
	LicenseKeeper         types.LicenseKeeper `optional:"true"`
	StakingKeeper         types.StakingKeeper `optional:"true"`
	BankKeeper            types.BankKeeper
	AccountKeeper         types.AccountKeeper
	// CommunityPoolKeeper is optional: without one, a slash to the
	// community pool is refused (D-139).
	CommunityPoolKeeper types.CommunityPoolKeeper `optional:"true"`
	// ConsensusVersionOffset is optional: without one the module reports
	// ConsensusVersion.
	ConsensusVersionOffset ConsensusVersionOffset `optional:"true"`
}

// ModuleOutputs are the depinject outputs.
type ModuleOutputs struct {
	depinject.Out

	Module appmodule.AppModule
	Keeper keeper.Keeper
}

// ProvideModule builds the module with the app's logger, the configured
// authority, the network's definitions, limit rules, summary check and tree formats and x/network's
// keeper. Two gaps in the sibling modules' depinject are not repeated
// here: a logger of their own on stderr, which ignores the node's log
// settings, and in x/license a hard-coded governance address.
func ProvideModule(in ModuleInputs) ModuleOutputs {
	k := keeper.NewKeeper(in.Cdc, in.StoreService, in.TransientStoreService, in.Logger, Authority(in.Config),
		in.NetworkKeeper, in.LicenseKeeper, in.StakingKeeper,
		types.BondKeepers{Bank: in.BankKeeper, Account: in.AccountKeeper, CommunityPool: in.CommunityPoolKeeper},
		in.Definitions.Config, in.Definitions.Algorithms, in.LimitRules, in.SummaryCheck,
		in.Definitions.ClaimCheck, in.Definitions.NetworkActions, in.TreeFormats)
	return ModuleOutputs{Module: NewAppModule(in.Cdc, k).WithConsensusVersionOffset(in.ConsensusVersionOffset), Keeper: k}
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
