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
	cdc.RegisterConcrete(&MsgAddTrustedMembers{}, "nodelabs/x/distro/MsgAddTrustedMembers", nil)
	cdc.RegisterConcrete(&MsgRemoveTrustedMembers{}, "nodelabs/x/distro/MsgRemoveTrustedMembers", nil)
	cdc.RegisterConcrete(&MsgRegisterAlgorithmVersion{}, "nodelabs/x/distro/MsgRegisterAlgorithmVersion", nil)
	cdc.RegisterConcrete(&MsgUpdateAlgorithmVersion{}, "nodelabs/x/distro/MsgUpdateAlgorithmVersion", nil)
	cdc.RegisterConcrete(&MsgRemoveAlgorithmVersion{}, "nodelabs/x/distro/MsgRemoveAlgorithmVersion", nil)
	cdc.RegisterConcrete(&MsgAuthorizeVotingAgent{}, "nodelabs/x/distro/MsgAuthorizeVotingAgent", nil)
	cdc.RegisterConcrete(&MsgRevokeVotingAgent{}, "nodelabs/x/distro/MsgRevokeVotingAgent", nil)
	cdc.RegisterConcrete(&MsgVote{}, "nodelabs/x/distro/MsgVote", nil)
	cdc.RegisterConcrete(&MsgFileChallenge{}, "nodelabs/x/distro/MsgFileChallenge", nil)
	cdc.RegisterConcrete(&MsgAddChallengeEvidence{}, "nodelabs/x/distro/MsgAddChallengeEvidence", nil)
	cdc.RegisterConcrete(&MsgSupportChallenge{}, "nodelabs/x/distro/MsgSupportChallenge", nil)
	cdc.RegisterConcrete(&MsgReviewChallenge{}, "nodelabs/x/distro/MsgReviewChallenge", nil)
	cdc.RegisterConcrete(&MsgUpholdChallenge{}, "nodelabs/x/distro/MsgUpholdChallenge", nil)
	cdc.RegisterConcrete(&MsgRejectChallenge{}, "nodelabs/x/distro/MsgRejectChallenge", nil)
	cdc.RegisterConcrete(&MsgCloseChallenge{}, "nodelabs/x/distro/MsgCloseChallenge", nil)
	cdc.RegisterConcrete(&MsgExtendChallengePeriod{}, "nodelabs/x/distro/MsgExtendChallengePeriod", nil)
	cdc.RegisterConcrete(&MsgPauseDistributions{}, "nodelabs/x/distro/MsgPauseDistributions", nil)
	cdc.RegisterConcrete(&MsgResumeDistributions{}, "nodelabs/x/distro/MsgResumeDistributions", nil)
	cdc.RegisterConcrete(&MsgResetDistribution{}, "nodelabs/x/distro/MsgResetDistribution", nil)
	cdc.RegisterConcrete(&MsgClaim{}, "nodelabs/x/distro/MsgClaim", nil)
	cdc.RegisterConcrete(&MsgHoldWallets{}, "nodelabs/x/distro/MsgHoldWallets", nil)
	cdc.RegisterConcrete(&MsgReleaseWallets{}, "nodelabs/x/distro/MsgReleaseWallets", nil)
}

// RegisterInterfaces registers the messages and the Msg service.
func RegisterInterfaces(registry cdctypes.InterfaceRegistry) {
	registry.RegisterImplementations((*sdk.Msg)(nil),
		&MsgUpdateParams{},
		&MsgSetOwner{},
		&MsgTransferOwnership{},
		&MsgGrantAccess{},
		&MsgRevokeAccess{},
		&MsgAddTrustedMembers{},
		&MsgRemoveTrustedMembers{},
		&MsgRegisterAlgorithmVersion{},
		&MsgUpdateAlgorithmVersion{},
		&MsgRemoveAlgorithmVersion{},
		&MsgAuthorizeVotingAgent{},
		&MsgRevokeVotingAgent{},
		&MsgVote{},
		&MsgFileChallenge{},
		&MsgAddChallengeEvidence{},
		&MsgSupportChallenge{},
		&MsgReviewChallenge{},
		&MsgUpholdChallenge{},
		&MsgRejectChallenge{},
		&MsgCloseChallenge{},
		&MsgExtendChallengePeriod{},
		&MsgPauseDistributions{},
		&MsgResumeDistributions{},
		&MsgResetDistribution{},
		&MsgClaim{},
		&MsgHoldWallets{},
		&MsgReleaseWallets{},
	)
	msgservice.RegisterMsgServiceDesc(registry, &_Msg_serviceDesc)
}
