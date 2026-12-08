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
				{RpcMethod: "Config", Use: "config", Short: "Query the network's coded config"},
				{RpcMethod: "TrustedMembers", Use: "trusted-members", Short: "Query the trusted voter group's members"},
				{RpcMethod: "DistributionType", Use: "distribution-type [id]", Short: "Query a distribution type defined in code with its type state",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}}},
				{RpcMethod: "DistributionTypes", Use: "distribution-types", Short: "Query every distribution type defined in code with its type state"},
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
				{RpcMethod: "Distribution", Use: "distribution [distribution-type] [day]", Short: "Query a distribution's full record and its current round record",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "Distributions", Use: "distributions", Short: "Query distributions, filtered by --distribution-type, --status, --from-day and --to-day when given"},
				{RpcMethod: "VotingDistributions", Use: "voting-distributions", Short: "Query every VOTING distribution with its snapshot height and whether it is paused, of one type with --distribution-type"},
				{RpcMethod: "VotingAgent", Use: "voting-agent [agent]", Short: "Query an agent's voting-agent grant",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "agent"}}},
				{RpcMethod: "VotingAgents", Use: "voting-agents [operator]", Short: "Query an operator's voting agents",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "operator"}}},
				{RpcMethod: "GrantChanges", Use: "grant-changes [operator]", Short: "Query how many voting agents an operator has authorised or revoked today (UTC), and the daily limit",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "operator"}}},
				{RpcMethod: "Vote", Use: "vote [distribution-type] [day] [operator]", Short: "Query an operator's latest vote on a distribution and whether it would count at a tally now",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}, {ProtoField: "operator"}}},
				{RpcMethod: "Votes", Use: "votes [distribution-type] [day]", Short: "Query a distribution's votes, filtered by --round, --root and --implementation-id when given",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "VotedRoots", Use: "voted-roots [distribution-type] [day]", Short: "Query the roots voted for in a round, with their summaries, the current one unless --round is given",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "RootTallies", Use: "root-tallies [distribution-type] [day]", Short: "Query the totals of each root in a round's last tally and the tally's record, the current round unless --round is given",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "DistributionRounds", Use: "distribution-rounds [distribution-type] [day]", Short: "Query a distribution's round records: when each opened and, once approved, its root and the tally that approved it",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "VoteAllowance", Use: "vote-allowance [distribution-type] [day] [agent]", Short: "Query how many votes an agent has used on a distribution in its current round, and the limit",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}, {ProtoField: "agent"}}},
			},
		},
		Tx: &autocliv1.ServiceCommandDescriptor{
			Service:              distrov2.Msg_ServiceDesc.ServiceName,
			EnhanceCustomCommand: true,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{RpcMethod: "TransferOwnership", Use: "transfer-ownership [new-owner]", Short: "Transfer module ownership",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "new_owner"}}},
				{RpcMethod: "UpdateParams", Skip: true},             // governance only
				{RpcMethod: "SetOwner", Skip: true},                 // governance only
				{RpcMethod: "GrantAccess", Skip: true},              // custom command
				{RpcMethod: "RevokeAccess", Skip: true},             // custom command
				{RpcMethod: "RegisterAlgorithmVersion", Skip: true}, // governance only
				{RpcMethod: "UpdateAlgorithmVersion", Skip: true},   // governance only
				{RpcMethod: "RemoveAlgorithmVersion", Skip: true},   // governance only
				{RpcMethod: "AddTrustedMembers", Skip: true},        // governance only
				{RpcMethod: "RemoveTrustedMembers", Skip: true},     // governance only
				{RpcMethod: "AuthorizeVotingAgent", Use: "authorize-voting-agent [agent]", Short: "Authorise one of your active nodes to vote for you (counts against your daily limit of voting-agent changes)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "agent"}}},
				{RpcMethod: "RevokeVotingAgent", Use: "revoke-voting-agent [agent]", Short: "Revoke an agent's voting-agent grant (counts against your daily limit of voting-agent changes)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "agent"}}},
				{RpcMethod: "Vote", Skip: true}, // custom command: the vote is read from a JSON file
			},
		},
	}
}
