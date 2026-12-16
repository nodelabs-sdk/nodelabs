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
				{RpcMethod: "Totals", Use: "totals", Short: "Query the module's minted and finalized totals and the schedule and supply limits a claim checks them against"},
				{RpcMethod: "Config", Use: "config", Short: "Query the network's coded config"},
				{RpcMethod: "TrustedMembers", Use: "trusted-members", Short: "Query the trusted voter group's members"},
				{RpcMethod: "DistributionType", Use: "distribution-type [id]", Short: "Query a distribution type defined in code with its type state",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}}},
				{RpcMethod: "DistributionTypes", Use: "distribution-types", Short: "Query every distribution type defined in code with its type state"},
				{RpcMethod: "RewardType", Use: "reward-type [algorithm-version] [id]", Short: "Query a reward type as an algorithm version defines it in this node's code, with the version's fingerprint",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "algorithm_version"}, {ProtoField: "id"}}},
				{RpcMethod: "RewardTypes", Use: "reward-types [algorithm-version]", Short: "Query the reward types an algorithm version defines in this node's code, of one distribution type with --distribution-type, with the version's fingerprint",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "algorithm_version"}}},
				{RpcMethod: "AlgorithmVersion", Use: "algorithm-version [version]", Short: "Query an algorithm version",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "version"}}},
				{RpcMethod: "AlgorithmVersions", Use: "algorithm-versions", Short: "Query every algorithm version"},
				{RpcMethod: "ActiveAlgorithmVersion", Use: "active-algorithm-version [day]", Short: "Query the algorithm version active for a YYYY-MM-DD date",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "day"}}},
				{RpcMethod: "SupportedAlgorithmVersions", Use: "supported-algorithm-versions", Short: "Query, for each algorithm version, whether the limit rules support it and whether this node's code defines its reward types"},
				{RpcMethod: "AlgorithmVersionsInUse", Use: "algorithm-versions-in-use", Short: "Query the algorithm versions used by distributions that are not closed, and whether this node's code defines each"},
				{RpcMethod: "TreeFormatVersion", Use: "tree-format-version [day]", Short: "Query the SDK Tree Format version the network's code gives a YYYY-MM-DD date, and whether this node supports it",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "day"}}},
				{RpcMethod: "TreeFormatVersionsInUse", Use: "tree-format-versions-in-use", Short: "Query the SDK Tree Format versions used by distributions that are not closed, and whether this node supports each"},
				{RpcMethod: "Limits", Use: "limits [distribution-type] [day]", Short: "Query a YYYY-MM-DD date's limits as the network's code gives them now",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "Snapshot", Use: "snapshot [day]", Short: "Query a YYYY-MM-DD date's snapshot record",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "day"}}},
				{RpcMethod: "Snapshots", Use: "snapshots", Short: "Query the snapshot records, within --from-day and --to-day when given"},
				{RpcMethod: "Distribution", Use: "distribution [distribution-type] [day]", Short: "Query a distribution's full record and its current round record",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "ClaimStatus", Use: "claim-status [distribution-type] [day] [indexes]",
					Short:          "Query whether each of up to 100 leaves of a distribution is claimed; every leaf of a CLOSED distribution is",
					Example:        `nodelabsd query distro claim-status network 2026-11-14 4117,4118,4119`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}, {ProtoField: "indexes"}}},
				{RpcMethod: "Distributions", Use: "distributions", Short: "Query distributions, filtered by --distribution-type, --status, --from-day and --to-day when given"},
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
				{RpcMethod: "RootTallies", Use: "root-tallies [distribution-type] [day]", Short: "Query the totals of each root in a round's last tally and the tally's record, the current round unless --round is given",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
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
				{RpcMethod: "ChallengeSupports", Use: "challenge-supports [challenge-id]", Short: "Query a challenge's supporters with the weights recorded when each supported it",
					Example:        "nodelabsd query distro challenge-supports 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "WalletHold", Use: "wallet-hold [wallet]", Short: "Query a wallet's hold: who held it, when and why; fails with \"wallet hold not found\" when the wallet is not on hold",
					Example:        "nodelabsd query distro wallet-hold nodelabs1...",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "wallet"}}},
				{RpcMethod: "WalletHolds", Use: "wallet-holds", Short: "Query every wallet on hold; released holds are only in the wallet_held and wallet_released events"},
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
				{RpcMethod: "AddTrustedMembers", Use: "add-trusted-members [member]...",
					Short: "Add accounts to the trusted voter group (needs trusted.operators.add; governance can too)",
					Long: "Add one or more accounts to the trusted voter group. Each must be a canonical address, named once and not a " +
						"member already; every member is added or none. The change applies at the next tally. The signer must hold " +
						"trusted.operators.add, a module-wide action the owner grants; the module authority (governance) can also add, by proposal.",
					Example:        `nodelabsd tx distro add-trusted-members nodelabs1... nodelabs1... --from operator`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "members", Varargs: true}}},
				{RpcMethod: "RemoveTrustedMembers", Use: "remove-trusted-members [member]...",
					Short: "Remove accounts from the trusted voter group (needs trusted.operators.remove; governance can too)",
					Long: "Remove one or more accounts from the trusted voter group. Each must be a member, named once; every member " +
						"is removed or none. The change applies at the next tally. The signer must hold trusted.operators.remove, a module-wide " +
						"action the owner grants; the module authority (governance) can also remove, by proposal.",
					Example:        `nodelabsd tx distro remove-trusted-members nodelabs1... --from operator`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "members", Varargs: true}}},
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
					Short:          "Support an OPEN challenge, recording your weight in each enabled voter group now",
					Example:        "nodelabsd tx distro support-challenge 1 --from bob",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "ReviewChallenge", Use: "review-challenge [challenge-id]",
					Short:          "Put an OPEN challenge under review (needs challenge.review for the distribution type)",
					Example:        `nodelabsd tx distro review-challenge 1 --reason "Checking the rewards tree" --from reviewer`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "UpholdChallenge", Use: "uphold-challenge [challenge-id] [reason]",
					Short:          "Uphold a challenge under review, returning its bond (needs challenge.uphold for the distribution type)",
					Example:        `nodelabsd tx distro uphold-challenge 1 "Node X was counted twice" --from reviewer`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}, {ProtoField: "reason"}}},
				{RpcMethod: "RejectChallenge", Skip: true}, // custom command: the slash fraction is a decimal
				{RpcMethod: "CloseChallenge", Skip: true},  // custom command: the slash fraction is a decimal
				{RpcMethod: "ExtendChallengePeriod", Use: "extend-challenge-period [distribution-type] [day] [min-remaining]",
					Short:          "Leave at least min-remaining of a VOTING, APPROVED or STALE distribution's challenge period (needs challenge.extend for the distribution type)",
					Example:        `nodelabsd tx distro extend-challenge-period network 2026-11-14 48h --reason "More time to check" --from reviewer`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}, {ProtoField: "min_remaining"}}},
				{RpcMethod: "PauseDistributions", Use: "pause-distributions [distribution-type]",
					Short: "Pause a distribution type's dates from --effective-day on, or every date without it; a pause can only move earlier (needs distribution.pause for the distribution type)",
					Long: "Pause a distribution type's dates from --effective-day (YYYY-MM-DD) on, or every date when it is not given. " +
						"A paused date is not approved or finalized, and its claims stop; voting and challenges go on. " +
						"On a paused type the date can only move earlier; the same date changes nothing.",
					Example:        `nodelabsd tx distro pause-distributions network --effective-day 2026-11-20 --reason "Endpoint misconfiguration" --from kim`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}}},
				{RpcMethod: "ResumeDistributions", Use: "resume-distributions [distribution-type]",
					Short: "Lift a distribution type's pause, or move it to a later --effective-day, holding released dates for --extend (needs distribution.resume for the distribution type)",
					Long: "Lift a distribution type's pause, or with --effective-day (YYYY-MM-DD) move it to that later date. " +
						"Each released VOTING or APPROVED date is held until MAX(--extend, extensions.resume.min) from now " +
						"before its next tally or the end of its challenge period. --extend is at most extensions.resume.max.",
					Example: `nodelabsd tx distro resume-distributions network --extend 6h --reason "Endpoints fixed" --from owner
nodelabsd tx distro resume-distributions network --effective-day 2026-11-21 --from owner`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}}},
				{RpcMethod: "ResetDistribution", Use: "reset-distribution [distribution-type] [day]",
					Short: "Return a STALE distribution to WAITING, ending its round; it reopens in the next round once no earlier date is stale (needs distribution.reset for the distribution type)",
					Long: "Return a STALE distribution to WAITING. Its round ends and stays in its round record; it reopens in round + 1 " +
						"with a full voting period once no earlier date of its type is stale. Fails while a challenge on the date is " +
						"open or under review, or once a claim was paid.",
					Example:        `nodelabsd tx distro reset-distribution network 2026-11-01 --reason "Fixed in v1.4.1, challenge 7" --from owner`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "day"}}},
				{RpcMethod: "HoldWallets", Use: "hold-wallets [wallet]...",
					Short: "Put wallets on hold: their claims fail in every distribution until released (needs wallet.hold)",
					Long: "Put 1 to limits.max_wallets_per_hold_msg wallets on hold. While held, no claim pays a wallet, in any " +
						"distribution of any type; no distribution's status changes. Every wallet is held or none: one already on hold, " +
						"or named twice, fails the transaction.",
					Example:        `nodelabsd tx distro hold-wallets nodelabs1... nodelabs1... --reason "Reported stolen" --from owner`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "wallets", Varargs: true}}},
				{RpcMethod: "ReleaseWallets", Use: "release-wallets [wallet]...",
					Short: "Release wallets' holds: their claims pay again (needs wallet.release)",
					Long: "Release the holds of 1 to limits.max_wallets_per_hold_msg wallets. Every wallet is released or none: one " +
						"not on hold, or named twice, fails the transaction.",
					Example:        `nodelabsd tx distro release-wallets nodelabs1... --reason "Ownership confirmed" --from owner`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "wallets", Varargs: true}}},
			},
		},
	}
}
