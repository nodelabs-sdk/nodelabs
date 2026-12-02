package types

import (
	"github.com/cosmos/cosmos-sdk/codec"
	cdctypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/msgservice"
)

// RegisterLegacyAminoCodec registers the stage 1 messages under
// nodelabs/x/distro/... amino names.
func RegisterLegacyAminoCodec(cdc *codec.LegacyAmino) {
	cdc.RegisterConcrete(&MsgUpdateParams{}, "nodelabs/x/distro/MsgUpdateParams", nil)
	cdc.RegisterConcrete(&MsgSetOwner{}, "nodelabs/x/distro/MsgSetOwner", nil)
	cdc.RegisterConcrete(&MsgTransferOwnership{}, "nodelabs/x/distro/MsgTransferOwnership", nil)
	cdc.RegisterConcrete(&MsgGrantAccess{}, "nodelabs/x/distro/MsgGrantAccess", nil)
	cdc.RegisterConcrete(&MsgRevokeAccess{}, "nodelabs/x/distro/MsgRevokeAccess", nil)
	cdc.RegisterConcrete(&MsgUpdateEmissionSettings{}, "nodelabs/x/distro/MsgUpdateEmissionSettings", nil)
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
	)
	msgservice.RegisterMsgServiceDesc(registry, &_Msg_serviceDesc)
}
