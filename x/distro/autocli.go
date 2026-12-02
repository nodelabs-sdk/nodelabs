package distro

import (
	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"

	distrov2 "github.com/nodelabs-sdk/nodelabs/api/distro/v2"
)

// AutoCLIOptions describes the CLI.
func (am AppModule) AutoCLIOptions() *autocliv1.ModuleOptions {
	return &autocliv1.ModuleOptions{
		Query: &autocliv1.ServiceCommandDescriptor{
			Service: distrov2.Query_ServiceDesc.ServiceName,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{RpcMethod: "Params", Use: "params", Short: "Query the module parameters, including the owner"},
				{RpcMethod: "Actions", Use: "actions", Short: "Query the action vocabulary"},
				{RpcMethod: "Grants", Use: "grants", Short: "Query every access grant"},
				{RpcMethod: "GrantsByGrantee", Use: "grants-by-grantee [grantee]", Short: "Query the grants held by an address",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "grantee"}}},
				{RpcMethod: "GrantsByScope", Use: "grants-by-scope", Short: "Query the grants for a distribution type (--scope), or the module-wide grants when --scope is omitted",
					FlagOptions: map[string]*autocliv1.FlagOptions{"scope": {Usage: "distribution type; omit for the module-wide grants"}}},
				{RpcMethod: "Can", Use: "can [grantee] [action]", Short: "Check whether a grantee holds an action, for a distribution type (--scope) or module-wide when --scope is omitted",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "grantee"}, {ProtoField: "action"}},
					FlagOptions:    map[string]*autocliv1.FlagOptions{"scope": {Usage: "distribution type; omit for a module-wide action"}}},
				{RpcMethod: "EmissionSettings", Use: "emission-settings", Short: "Query the emission settings"},
			},
		},
		Tx: &autocliv1.ServiceCommandDescriptor{
			Service:              distrov2.Msg_ServiceDesc.ServiceName,
			EnhanceCustomCommand: true,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{RpcMethod: "TransferOwnership", Use: "transfer-ownership [new-owner]", Short: "Transfer module ownership",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "new_owner"}}},
				{RpcMethod: "UpdateParams", Skip: true},           // governance only
				{RpcMethod: "SetOwner", Skip: true},               // governance only
				{RpcMethod: "UpdateEmissionSettings", Skip: true}, // governance only
				{RpcMethod: "GrantAccess", Skip: true},            // custom command
				{RpcMethod: "RevokeAccess", Skip: true},           // custom command
			},
		},
	}
}
