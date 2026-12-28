package distro

import (
	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"

	distrov2 "github.com/nodelabs-sdk/nodelabs/api/distro/v2"
)

// AutoCLIOptions describes the CLI.
func (am AppModule) AutoCLIOptions() *autocliv1.ModuleOptions {
	return &autocliv1.ModuleOptions{
		Query: &autocliv1.ServiceCommandDescriptor{
			Service:              distrov2.Query_ServiceDesc.ServiceName,
			EnhanceCustomCommand: true,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{RpcMethod: "Params", Use: "params", Short: "Query the module parameters, including the owner"},
				{RpcMethod: "Actions", Use: "actions", Short: "Query the action vocabulary"},
				{RpcMethod: "Grants", Use: "grants", Short: "Query every access grant"},
				{RpcMethod: "GrantsByGrantee", Use: "grants-by-grantee [grantee]", Short: "Query the grants held by an address",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "grantee"}}},
				{RpcMethod: "GrantsByScope", Use: "grants-by-scope", Short: "Query the module-wide grants, which are all of the module's grants: its actions take no scope",
					FlagOptions: map[string]*autocliv1.FlagOptions{"scope": {Usage: "omit: the module's actions take no scope"}}},
				{RpcMethod: "Can", Use: "can [grantee] [action]", Short: "Check whether a grantee holds an action; an action covers every distribution type",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "grantee"}, {ProtoField: "action"}},
					FlagOptions:    map[string]*autocliv1.FlagOptions{"scope": {Usage: "omit: the module's actions take no scope"}}},
				{RpcMethod: "Totals", Use: "totals", Short: "Query the module's minted and finalized totals, the schedule's allocation through yesterday and the supply limit a claim checks them against, and supply.max_supply when set"},
				{RpcMethod: "Config", Use: "config", Short: "Query the network's coded config"},
				{RpcMethod: "TrustedOperators", Use: "trusted-operators", Short: "Query the trusted operators, the trusted operator voter group"},
				{RpcMethod: "DistributionType", Use: "distribution-type [id]", Short: "Query a distribution type an algorithm in code lists: its id, last finalized date and pause",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}}},
				{RpcMethod: "DistributionTypes", Use: "distribution-types", Short: "Query every distribution type an algorithm in code lists: each one's id, last finalized date and pause"},
				{RpcMethod: "RewardType", Use: "reward-type [algorithm] [id]", Short: "Query a reward type as an algorithm in this node's code defines it",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "algorithm"}, {ProtoField: "id"}}},
				{RpcMethod: "RewardTypes", Use: "reward-types [algorithm]", Short: "Query the reward types an algorithm in this node's code defines, of one distribution type with --distribution-type",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "algorithm"}}},
				{RpcMethod: "Algorithm", Use: "algorithm [number]", Short: "Query an algorithm in this node's code: its effective date, distribution types, reward types and attribute fields",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "number"}}},
				{RpcMethod: "Algorithms", Use: "algorithms", Short: "Query every algorithm in this node's code"},
				{RpcMethod: "ActiveAlgorithm", Use: "active-algorithm [day]", Short: "Query the algorithm this node's code gives a YYYY-MM-DD date",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "day"}}},
				{RpcMethod: "AlgorithmsInUse", Use: "algorithms-in-use", Short: "Query the algorithms used by distributions that are not closed, and whether this node's code defines each"},
				{RpcMethod: "TreeFormatVersion", Use: "tree-format-version [day]", Short: "Query the SDK Tree Format version the network's code gives a YYYY-MM-DD date, and whether this node supports it",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "day"}}},
				{RpcMethod: "TreeFormatVersionsInUse", Use: "tree-format-versions-in-use", Short: "Query the SDK Tree Format versions used by distributions that are not closed, and whether this node supports each"},
				{RpcMethod: "Limits", Use: "limits [distribution-type] [day]", Short: "Query a distribution type's allocation for a YYYY-MM-DD date as the network's code gives it now",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "Snapshot", Use: "snapshot [day]", Short: "Query a YYYY-MM-DD date's snapshot record",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "day"}}},
				{RpcMethod: "Snapshots", Use: "snapshots", Short: "Query the snapshot records, within --from-day and --to-day when given"},
				{RpcMethod: "Distribution", Use: "distribution [distribution-type] [day]", Short: "Query a distribution's full record and its current round record",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "ClaimedRewards", Skip: true}, // custom command: lists the claimed indexes the bits hold
				{RpcMethod: "Distributions", Use: "distributions", Short: "Query distributions, each with every field of its record and whether it is paused, filtered by --distribution-type, --status, --from-day and --to-day when given"},
				{RpcMethod: "UnfinalizedDistributions", Use: "unfinalized-distributions", Short: "Query each type's last finalized date and pause, and every distribution after it with its status, round, snapshot height and times, of one type with --distribution-type"},
				{RpcMethod: "VotingAgent", Use: "voting-agent [agent]", Short: "Query a voting agent and the operator it votes for",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "agent"}}},
				{RpcMethod: "VotingAgents", Use: "voting-agents [operator]", Short: "Query an operator's voting agents",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "operator"}}},
				{RpcMethod: "AgentChanges", Use: "agent-changes [operator]", Short: "Query how many voting agents an operator has authorized or revoked today (UTC), and the daily limit",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "operator"}}},
				{RpcMethod: "Vote", Use: "vote [distribution-type] [day] [operator]", Short: "Query an operator's latest vote in a round of a distribution (the current one unless --round is given), whether the round is stale or was reset, and whether the vote would count at a tally now",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}, {ProtoField: "operator"}}},
				{RpcMethod: "Votes", Use: "votes [distribution-type] [day]", Short: "Query a distribution's votes in (round, operator) order, every round's unless --round is given, filtered by --root and --implementation-id when given",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "VotedRoots", Use: "voted-roots [distribution-type] [day]", Short: "Query the roots voted for in a round, with their summaries, the current one unless --round is given",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "RootTallies", Use: "root-tallies [distribution-type] [day]", Short: "Query each root's vote count and weight in each voter group at a round's latest tally, the current round unless --round is given",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "Tally", Use: "tally [distribution-type] [day] [round]", Short: "Query a round's latest tally: its voter groups, thresholds and total eligible weights, whether it approved a root, and what blocked one",
					Example:        "nodelabsd query distro tally network 2026-11-14 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}, {ProtoField: "round"}}},
				{RpcMethod: "DistributionRounds", Use: "distribution-rounds [distribution-type] [day]", Short: "Query a distribution's round records: when each opened and, once approved, its root and the tally that approved it",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "VoteAllowance", Use: "vote-allowance [distribution-type] [day] [agent]", Short: "Query how many votes an agent has used on a distribution in its current round, and the limit",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}, {ProtoField: "agent"}}},
				{RpcMethod: "Challenge", Use: "challenge [challenge-id]", Short: "Query a challenge with its evidence, ruling and support totals",
					Example:        "nodelabsd query distro challenge 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "Challenges", Use: "challenges [distribution-type] [day]", Short: "Query a distribution's challenges in id order, with their support totals, filtered by --status when given",
					Example:        "nodelabsd query distro challenges network 2026-11-14 --status open",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "ChallengeSupporters", Use: "challenge-supporters [challenge-id]", Short: "Query who supports a challenge and when, in address order; the totals of their current weights are on the challenge query",
					Example:        "nodelabsd query distro challenge-supporters 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
			},
		},
		Tx: &autocliv1.ServiceCommandDescriptor{
			Service:              distrov2.Msg_ServiceDesc.ServiceName,
			EnhanceCustomCommand: true,
			RpcCommandOptions: []*autocliv1.RpcCommandOptions{
				{RpcMethod: "TransferOwnership", Use: "transfer-ownership [new-owner]", Short: "Transfer module ownership",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "new_owner"}}},
				{RpcMethod: "UpdateParams", Skip: true},   // governance only
				{RpcMethod: "SetOwner", Skip: true},       // governance only
				{RpcMethod: "GrantAccess", Skip: true},    // custom command
				{RpcMethod: "RevokeAccess", Skip: true},   // custom command
				{RpcMethod: "ClearAccess", Skip: true},    // custom command
				{RpcMethod: "RenounceAccess", Skip: true}, // custom command
				{RpcMethod: "AddTrustedOperators", Use: "add-trusted-operators [operator]...",
					Short: "Add accounts to the trusted voter group (needs trusted.operators.add; governance can too)",
					Long: "Add one or more accounts to the trusted voter group. Each must be a canonical address, named once and not a " +
						"trusted operator already; every one is added or none. The change applies at the next tally. The signer must hold " +
						"trusted.operators.add, a module-wide action the owner grants; the module authority (governance) can also add, by proposal.",
					Example:        `nodelabsd tx distro add-trusted-operators nodelabs1... nodelabs1... --from operator`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "operators", Varargs: true}}},
				{RpcMethod: "RemoveTrustedOperators", Use: "remove-trusted-operators [operator]...",
					Short: "Remove accounts from the trusted voter group (needs trusted.operators.remove; governance can too)",
					Long: "Remove one or more accounts from the trusted voter group. Each must be a trusted operator, named once; " +
						"every one is removed or none. The change applies at the next tally. The signer must hold trusted.operators.remove, a module-wide " +
						"action the owner grants; the module authority (governance) can also remove, by proposal.",
					Example:        `nodelabsd tx distro remove-trusted-operators nodelabs1... --from operator`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "operators", Varargs: true}}},
				{RpcMethod: "AuthorizeVotingAgent", Use: "authorize-voting-agent [agent]", Short: "Authorize one of your active nodes to vote for you (counts against your daily limit of voting-agent changes)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "agent"}}},
				{RpcMethod: "RevokeVotingAgent", Use: "revoke-voting-agent [agent]", Short: "Revoke one of your voting agents (counts against your daily limit of voting-agent changes)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "agent"}}},
				{RpcMethod: "Vote", Skip: true},  // custom command: the vote is read from a JSON file
				{RpcMethod: "Claim", Skip: true}, // custom command: the items and proofs are read from a JSON file
				{RpcMethod: "FileChallenge", Use: "file-challenge [distribution-type] [day] [summary]",
					Short:          "Challenge a VOTING, APPROVED or STALE distribution, paying challenges.bond into the module account until the challenge is ruled on",
					Example:        `nodelabsd tx distro file-challenge network 2026-11-14 "Rewards for node X are double counted" --evidence-uri ipfs://bafybeigdyrzt5sfp7udm7hu76uh7y26nf3efuylqabf3oclgtqy55fbzdi --from alice`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}, {ProtoField: "summary"}},
					FlagOptions:    map[string]*autocliv1.FlagOptions{"evidence_uri": {Usage: "optional ipfs:// link to the evidence"}}},
				{RpcMethod: "AddChallengeEvidence", Use: "add-challenge-evidence [challenge-id] [summary]",
					Short:          "Add evidence to your OPEN challenge (at most limits.max_evidence_additions times)",
					Example:        `nodelabsd tx distro add-challenge-evidence 1 "Node X appears twice in the rewards tree" --evidence-uri ipfs://QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG --from alice`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}, {ProtoField: "summary"}},
					FlagOptions:    map[string]*autocliv1.FlagOptions{"evidence_uri": {Usage: "optional ipfs:// link to the evidence"}}},
				{RpcMethod: "SupportChallenge", Use: "support-challenge [challenge-id]",
					Short:          "Support an OPEN challenge; the challenge's totals count your weight in each enabled voter group when asked",
					Example:        "nodelabsd tx distro support-challenge 1 --from bob",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "WithdrawChallengeSupport", Use: "withdraw-challenge-support [challenge-id]",
					Short:          "Withdraw your support of an OPEN challenge, a challenger's own included; the challenge and its bond don't change",
					Example:        "nodelabsd tx distro withdraw-challenge-support 1 --from bob",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "ReviewChallenge", Use: "review-challenge [challenge-id]",
					Short:          "Put an OPEN challenge under review (needs challenge.review)",
					Example:        `nodelabsd tx distro review-challenge 1 --reason "Checking the rewards tree" --from reviewer`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "UpholdChallenge", Use: "uphold-challenge [challenge-id]",
					Short:          "Uphold a challenge under review, returning its bond (needs challenge.uphold)",
					Example:        `nodelabsd tx distro uphold-challenge 1 --resolution-summary "Node X was counted twice" --from reviewer`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"resolution_summary": {Usage: "a short explanation of the ruling (optional)"},
						"resolution_uri":     {Usage: "a longer explanation of the ruling: ipfs:// and a CID (optional)"},
					}},
				{RpcMethod: "RejectChallenge", Skip: true}, // custom command: the slash fraction is a decimal
				{RpcMethod: "CloseChallenge", Skip: true},  // custom command: the slash fraction is a decimal
				{RpcMethod: "ExtendChallengePeriod", Use: "extend-challenge-period [distribution-type] [day] [min-remaining]",
					Short:          "Leave at least min-remaining of a VOTING or APPROVED distribution's challenge period (needs challenge.extend)",
					Example:        `nodelabsd tx distro extend-challenge-period network 2026-11-14 48h --reason "More time to check" --from reviewer`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}, {ProtoField: "min_remaining"}}},
				{RpcMethod: "PauseDistributions", Use: "pause-distributions [distribution-type]",
					Short: "Pause a distribution type's dates from --effective-day on, or every date without it; a pause can only move earlier (needs distribution.pause)",
					Long: "Pause a distribution type's dates from --effective-day (YYYY-MM-DD) on, or every date when it is not given. " +
						"A paused date is not approved or finalized, and its claims stop; voting and challenges go on. " +
						"On a paused type the date can only move earlier; the same date changes nothing.",
					Example:        `nodelabsd tx distro pause-distributions network --effective-day 2026-11-20 --reason "Endpoint misconfiguration" --from kim`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}}},
				{RpcMethod: "ResumeDistributions", Use: "resume-distributions [distribution-type]",
					Short: "Lift a distribution type's pause, or move it to a later --effective-day, holding released dates for --extend (needs distribution.resume)",
					Long: "Lift a distribution type's pause, or with --effective-day (YYYY-MM-DD) move it to that later date. " +
						"Each released VOTING or APPROVED date is held until MAX(--extend, extensions.resume.min) from now " +
						"before its next tally or the end of its challenge period. --extend is at most extensions.resume.max.",
					Example: `nodelabsd tx distro resume-distributions network --extend 6h --reason "Endpoints fixed" --from owner
nodelabsd tx distro resume-distributions network --effective-day 2026-11-21 --from owner`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}}},
				{RpcMethod: "ResetDistribution", Use: "reset-distribution [distribution-type] [day]",
					Short: "Return a STALE distribution to WAITING, ending its round; it reopens in the next round once no earlier date is stale (needs distribution.reset)",
					Long: "Return a STALE distribution to WAITING. Its round ends and stays in its round record; it reopens in round + 1 " +
						"with a full voting period once no earlier date of its type is stale. Fails while a challenge on the date is " +
						"open or under review, or once a claim was paid.",
					Example:        `nodelabsd tx distro reset-distribution network 2026-11-01 --from owner`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
			},
		},
	}
}
