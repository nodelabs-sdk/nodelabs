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
				{RpcMethod: "DistributionType", Use: "distribution-type [id]", Short: "Query a distribution type with its type state",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}}},
				{RpcMethod: "DistributionTypes", Use: "distribution-types", Short: "Query every distribution type with its type state"},
				{RpcMethod: "RewardType", Use: "reward-type [id]", Short: "Query a reward type",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}}},
				{RpcMethod: "RewardTypes", Use: "reward-types", Short: "Query the reward types, of one distribution type with --distribution-type"},
				{RpcMethod: "AlgorithmVersion", Use: "algorithm-version [version]", Short: "Query an algorithm version",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "version"}}},
				{RpcMethod: "AlgorithmVersions", Use: "algorithm-versions", Short: "Query every algorithm version"},
				{RpcMethod: "ActiveAlgorithmVersion", Use: "active-algorithm-version [day]", Short: "Query the algorithm version active for a YYYY-MM-DD date",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "day"}}},
				{RpcMethod: "Allocation", Use: "allocation [distribution-type] [day]", Short: "Query a distribution's allocation, or a future date's under the current rules",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "Snapshot", Use: "snapshot [day]", Short: "Query a YYYY-MM-DD date's snapshot record",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "day"}}},
				{RpcMethod: "Snapshots", Use: "snapshots", Short: "Query the snapshot records, within --from-day and --to-day when given"},
				{RpcMethod: "Distribution", Use: "distribution [distribution-type] [day]", Short: "Query a distribution's full record",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "Distributions", Use: "distributions", Short: "Query distributions, filtered by --distribution-type, --status, --from-day and --to-day when given"},
				{RpcMethod: "VotingDistributions", Use: "voting-distributions", Short: "Query every VOTING distribution with its snapshot height, of one type with --distribution-type"},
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
				// The registries are governance only.
				{RpcMethod: "RegisterDistributionType", Skip: true},
				{RpcMethod: "UpdateDistributionType", Skip: true},
				{RpcMethod: "DisableDistributionType", Skip: true},
				{RpcMethod: "AddLimitRule", Skip: true},
				{RpcMethod: "RegisterRewardType", Skip: true},
				{RpcMethod: "UpdateRewardType", Skip: true},
				{RpcMethod: "RegisterAlgorithmVersion", Skip: true},
			},
		},
	}
}
