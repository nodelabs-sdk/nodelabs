package feeexempt

import (
	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"

	feeexemptv1 "github.com/nodelabs-sdk/nodelabs/api/feeexempt/v1"
)

// AutoCLIOptions describes the module's query and transaction commands.
func (am AppModule) AutoCLIOptions() *autocliv1.ModuleOptions {
	return &autocliv1.ModuleOptions{
		Query: &autocliv1.ServiceCommandDescriptor{
			Service: feeexemptv1.Query_ServiceDesc.ServiceName,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{
					RpcMethod: "Params",
					Use:       "params",
					Short:     "Query the fee-exemption settings",
				},
				{
					RpcMethod: "Messages",
					Use:       "messages",
					Short:     "List the fee-exempt messages, their allowances and whether each is switched off",
				},
			},
		},
		Tx: &autocliv1.ServiceCommandDescriptor{
			Service: feeexemptv1.Msg_ServiceDesc.ServiceName,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{
					// Signed by the module authority; submitted through a
					// governance proposal.
					RpcMethod: "UpdateParams",
					Skip:      true,
				},
			},
		},
	}
}
