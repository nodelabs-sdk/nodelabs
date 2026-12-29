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
				{RpcMethod: "Config", Use: "config", Short: "Query the network's coded config"},
				{RpcMethod: "TrustedOperators", Use: "trusted-operators", Short: "Query every trusted operator, the trusted operator voter group, in address order"},
				{RpcMethod: "Actions", Use: "actions", Short: "Query every action the owner can grant: the module's own, then the network's"},
				{RpcMethod: "Grants", Use: "grants", Short: "Query every access grant"},
				{RpcMethod: "GranteeGrants", Use: "grantee-grants [grantee]", Short: "Query the grants held by an address",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "grantee"}}},
				{RpcMethod: "Allocations", Use: "allocations [date]", Short: "Query the most every distribution type together, and each type, can pay for a YYYY-MM-DD date, as the network's code gives it now",
					Example:        "nodelabsd query distro allocations 2026-11-14",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "date"}}},
				{RpcMethod: "Totals", Use: "totals", Short: "Query the module's minted and finalized totals, the mint limit and the supply limit a claim checks them against, and supply.max_supply when set"},
				{RpcMethod: "DistributionTypes", Use: "distribution-types", Short: "Query every distribution type an algorithm in code lists: each one's id, last finalized date and pause"},
				{RpcMethod: "DistributionType", Use: "distribution-type [id]", Short: "Query a distribution type an algorithm in code lists: its id, last finalized date and pause",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "id"}}},
				{RpcMethod: "Algorithms", Use: "algorithms", Short: "Query every algorithm in this node's code"},
				{RpcMethod: "Algorithm", Use: "algorithm [number]", Short: "Query an algorithm in this node's code: its effective date, distribution types, reward types and attribute fields",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "number"}}},
				{RpcMethod: "TreeFormats", Use: "tree-formats", Short: "Query every SDK Tree Format version in the network's code, with the first date it applies to"},
				{RpcMethod: "Snapshots", Use: "snapshots", Short: "Query the snapshot heights, from --from-date through --to-date when given"},
				{RpcMethod: "Snapshot", Use: "snapshot [date]", Short: "Query a YYYY-MM-DD date's snapshot height",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "date"}}},
				{RpcMethod: "Distributions", Use: "distributions", Short: "Query distributions, each with every field of its record, whether it is paused and what is claimed, filtered by --distribution-type, --status (several allowed), --from-date and --to-date when given",
					Example: "nodelabsd query distro distributions --status voting --status approved --from-date 2026-11-14"},
				{RpcMethod: "Distribution", Use: "distribution [distribution-type] [date]", Short: "Query a distribution: every field of its record, whether it is paused and what is claimed",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}}},
				{RpcMethod: "UnfinalizedDistributions", Use: "unfinalized-distributions", Short: "Query every distribution after its type's last finalized date, with its status, round, snapshot height, root while approved and times, of one type with --distribution-type"},
				{RpcMethod: "DistributionRounds", Use: "distribution-rounds [distribution-type] [date]", Short: "Query a distribution's round records: when each opened and, once approved, its root and the tally that approved it",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}}},
				{RpcMethod: "DistributionRound", Use: "distribution-round [distribution-type] [date] [round]", Short: "Query one round record of a distribution",
					Example:        "nodelabsd query distro distribution-round network 2026-11-14 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "round"}}},
				{RpcMethod: "ClaimedRewards", Skip: true}, // custom command: lists the claimed indexes the bits hold
				{RpcMethod: "VotingAgents", Use: "voting-agents [operator]", Short: "Query every voting agent of an operator",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "operator"}}},
				{RpcMethod: "VotingAgent", Use: "voting-agent [agent]", Short: "Query a voting agent and the operator it votes for",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "agent"}}},
				{RpcMethod: "Votes", Use: "votes [distribution-type] [date] [round]", Short: "Query every vote in a round of a distribution, in operator order",
					Example:        "nodelabsd query distro votes network 2026-11-14 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "round"}}},
				{RpcMethod: "Vote", Use: "vote [distribution-type] [date] [round] [operator]", Short: "Query an operator's vote in a round of a distribution",
					Example:        "nodelabsd query distro vote network 2026-11-14 1 nodelabs1...",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "round"}, {ProtoField: "operator"}}},
				{RpcMethod: "VoteSummary", Use: "vote-summary [distribution-type] [date] [round]", Short: "Query each root voted for in a round, by vote count, with the operators whose current vote is for it",
					Example:        "nodelabsd query distro vote-summary network 2026-11-14 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "round"}}},
				{RpcMethod: "VoteAllowance", Use: "vote-allowance [distribution-type] [date] [agent]", Short: "Query how many votes an agent has used on a VOTING distribution in its current round, and the limit",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "agent"}}},
				{RpcMethod: "CandidateRoots", Use: "candidate-roots [distribution-type] [date] [round]", Short: "Query each root voted for in a round, with its two halves and its summary, in root order",
					Example:        "nodelabsd query distro candidate-roots network 2026-11-14 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "round"}}},
				{RpcMethod: "Tally", Use: "tally [distribution-type] [date] [round]", Short: "Query a round's latest tally: its voter groups, thresholds and total eligible weights, whether it approved a root, and what blocked one",
					Example:        "nodelabsd query distro tally network 2026-11-14 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "round"}}},
				{RpcMethod: "RootTallies", Use: "root-tallies [distribution-type] [date] [round]", Short: "Query each root's vote count and weight in each voter group at a round's latest tally",
					Example:        "nodelabsd query distro root-tallies network 2026-11-14 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "round"}}},
				{RpcMethod: "TallyPreview", Use: "tally-preview [distribution-type] [date]", Short: "Query what a VOTING distribution's tally would find if it ran now, in its current round; off unless the node turns on distro.queries.tally-preview",
					Example:        "nodelabsd query distro tally-preview network 2026-11-14",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}}},
				{RpcMethod: "Challenges", Use: "challenges [distribution-type] [date]", Short: "Query a distribution's challenges in id order, filtered by --status (several allowed) when given",
					Example:        "nodelabsd query distro challenges network 2026-11-14 --status open --status under-review",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}}},
				{RpcMethod: "Challenge", Use: "challenge [challenge-id]", Short: "Query a challenge with its evidence and ruling",
					Example:        "nodelabsd query distro challenge 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "ChallengeSupporters", Use: "challenge-supporters [challenge-id]", Short: "Query who supports a challenge and when, in address order",
					Example:        "nodelabsd query distro challenge-supporters 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "ChallengeSupport", Use: "challenge-support [challenge-id]", Short: "Query how much weight supports an unresolved challenge now, in each voter group; off unless the node turns on distro.queries.challenge-support",
					Example:        "nodelabsd query distro challenge-support 1",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}}},
				{RpcMethod: "Audit", Use: "audit", Short: "Run the module's audit on the node's state (use --height for an earlier one): how many problems it finds and the first 100; off unless the node turns on distro.queries.audit"},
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
				{RpcMethod: "FileChallenge", Use: "file-challenge [distribution-type] [date] [summary]",
					Short:          "Challenge a VOTING, APPROVED or STALE distribution, paying challenges.bond into the module account until the challenge is ruled on",
					Example:        `nodelabsd tx distro file-challenge network 2026-11-14 "Rewards for node X are double counted" --evidence-uri ipfs://bafybeigdyrzt5sfp7udm7hu76uh7y26nf3efuylqabf3oclgtqy55fbzdi --from alice`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "summary"}},
					FlagOptions:    map[string]*autocliv1.FlagOptions{"evidence_uri": {Usage: "optional ipfs:// link to the evidence"}}},
				{RpcMethod: "AddChallengeEvidence", Use: "add-challenge-evidence [challenge-id] [summary]",
					Short:          "Add evidence to your OPEN challenge (at most limits.max_evidence_additions times)",
					Example:        `nodelabsd tx distro add-challenge-evidence 1 "Node X appears twice in the rewards tree" --evidence-uri ipfs://QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG --from alice`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}, {ProtoField: "summary"}},
					FlagOptions:    map[string]*autocliv1.FlagOptions{"evidence_uri": {Usage: "optional ipfs:// link to the evidence"}}},
				{RpcMethod: "SupportChallenge", Use: "support-challenge [challenge-id]",
					Short:          "Support an OPEN challenge",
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
				{RpcMethod: "ExtendChallengePeriod", Use: "extend-challenge-period [distribution-type] [date] [min-remaining]",
					Short:          "Leave at least min-remaining of a VOTING or APPROVED distribution's challenge period (needs challenge.extend)",
					Example:        `nodelabsd tx distro extend-challenge-period network 2026-11-14 48h --reason "More time to check" --from reviewer`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "min_remaining"}}},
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
				{RpcMethod: "ResetDistribution", Use: "reset-distribution [distribution-type] [date]",
					Short: "Return a STALE distribution to WAITING, ending its round; it reopens in the next round once no earlier date is stale (needs distribution.reset)",
					Long: "Return a STALE distribution to WAITING. Its round ends and stays in its round record; it reopens in round + 1 " +
						"with a full voting period once no earlier date of its type is stale. Fails while a challenge on the date is " +
						"open or under review, or once a claim was paid.",
					Example:        `nodelabsd tx distro reset-distribution network 2026-11-01 --from owner`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}}},
			},
		},
	}
}
