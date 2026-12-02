package types

import (
	"github.com/cosmos/cosmos-sdk/codec"
	cdctypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/msgservice"
)

// RegisterLegacyAminoCodec registers the messages under
// nodelabs/x/distro/... amino names.
func RegisterLegacyAminoCodec(cdc *codec.LegacyAmino) {
	cdc.RegisterConcrete(&MsgUpdateParams{}, "nodelabs/x/distro/MsgUpdateParams", nil)
	cdc.RegisterConcrete(&MsgSetOwner{}, "nodelabs/x/distro/MsgSetOwner", nil)
	cdc.RegisterConcrete(&MsgTransferOwnership{}, "nodelabs/x/distro/MsgTransferOwnership", nil)
	cdc.RegisterConcrete(&MsgGrantAccess{}, "nodelabs/x/distro/MsgGrantAccess", nil)
	cdc.RegisterConcrete(&MsgRevokeAccess{}, "nodelabs/x/distro/MsgRevokeAccess", nil)
	cdc.RegisterConcrete(&MsgUpdateEmissionSettings{}, "nodelabs/x/distro/MsgUpdateEmissionSettings", nil)
	cdc.RegisterConcrete(&MsgRegisterDistributionType{}, "nodelabs/x/distro/MsgRegisterDistributionType", nil)
	cdc.RegisterConcrete(&MsgUpdateDistributionType{}, "nodelabs/x/distro/MsgUpdateDistributionType", nil)
	cdc.RegisterConcrete(&MsgDisableDistributionType{}, "nodelabs/x/distro/MsgDisableDistributionType", nil)
	cdc.RegisterConcrete(&MsgAddLimitRule{}, "nodelabs/x/distro/MsgAddLimitRule", nil)
	cdc.RegisterConcrete(&MsgRegisterRewardType{}, "nodelabs/x/distro/MsgRegisterRewardType", nil)
	cdc.RegisterConcrete(&MsgUpdateRewardType{}, "nodelabs/x/distro/MsgUpdateRewardType", nil)
	cdc.RegisterConcrete(&MsgRegisterAlgorithmVersion{}, "nodelabs/x/distro/MsgRegisterAlgorithmVersion", nil)
}

// RegisterInterfaces registers the messages and the Msg service.
func RegisterInterfaces(registry cdctypes.InterfaceRegistry) {
	registry.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUpdateParams{},
		&MsgSetOwner{},
		&MsgTransferOwnership{},
		&MsgGrantAccess{},
		&MsgRevokeAccess{},
		&MsgUpdateEmissionSettings{},
		&MsgRegisterDistributionType{},
		&MsgUpdateDistributionType{},
		&MsgDisableDistributionType{},
		&MsgAddLimitRule{},
		&MsgRegisterRewardType{},
		&MsgUpdateRewardType{},
		&MsgRegisterAlgorithmVersion{},
	)
	msgservice.RegisterMsgServiceDesc(registry, &_Msg_serviceDesc)
}
