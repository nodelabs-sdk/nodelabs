package distro

import (
	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"

	distrov2 "github.com/nodelabs-sdk/nodelabs/api/distro/v2"
)

// challengeArgs are the positional arguments of a command about a
// challenge: its id, then the challenged distribution's type and date, which
// the command never fills in from the challenge, since that would defeat the
// check.
var challengeArgs = []*autocliv1.PositionalArgDescriptor{{ProtoField: "challenge_id"}, {ProtoField: "distribution_type"}, {ProtoField: "date"}}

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
				{RpcMethod: "FinalizationPreview", Use: "finalization-preview [distribution-type] [date]", Short: "Query what would stop an APPROVED distribution from being finalized if it were checked now, with what explains each reason; an empty list does not mean it is due",
					Example:        "nodelabsd query distro finalization-preview network 2026-11-14",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}}},
				{RpcMethod: "DistributionRounds", Use: "distribution-rounds [distribution-type] [date]", Short: "Query a distribution's round records: when each opened, when it was approved and the root it approved, and when it was reset",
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
				{RpcMethod: "ModuleAudit", Use: "module-audit", Short: "Run the module's audit on the node's state (use --height for an earlier one): how many problems it finds and the first 100; off unless the node turns on distro.queries.module-audit"},
				{RpcMethod: "DistributionAudit", Use: "distribution-audit [distribution-type] [date]", Short: "Check everything stored for one distribution (use --height for an earlier state): how many problems, the first 100, its records of each kind and its pruning; off unless the node turns on distro.queries.distribution-audit",
					Example:        "nodelabsd query distro distribution-audit network 2026-11-14",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}}},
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
				{RpcMethod: "AuthorizeVotingAgent", Use: "authorize-voting-agent [agent]", Short: "Authorize one of your active nodes to vote for you (sent without a fee, where the network allows it, it counts against the daily limit of voting-agent changes; with a fee it does not)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "agent"}}},
				{RpcMethod: "RevokeVotingAgent", Use: "revoke-voting-agent [agent]", Short: "Revoke one of your voting agents (sent without a fee, where the network allows it, it counts against the daily limit of voting-agent changes; with a fee it does not)",
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "agent"}}},
				{RpcMethod: "Vote", Skip: true},                 // custom command: the vote is read from a JSON file
				{RpcMethod: "Claim", Skip: true},                // custom command: the items and proofs are read from a JSON file
				{RpcMethod: "FileChallenge", Skip: true},        // custom command: the bond is a coin and the evidence a nested message
				{RpcMethod: "AddChallengeEvidence", Skip: true}, // custom command: the evidence is a nested message
				{RpcMethod: "SupportChallenge", Use: "support-challenge [challenge-id] [distribution-type] [date]",
					Short:          "Support an OPEN challenge; the type and date must be the challenged distribution's",
					Example:        "nodelabsd tx distro support-challenge 1 network 2026-11-14 --from bob",
					PositionalArgs: challengeArgs},
				{RpcMethod: "WithdrawChallengeSupport", Use: "withdraw-challenge-support [challenge-id] [distribution-type] [date]",
					Short:          "Withdraw your support of an OPEN challenge, a challenger's own included; the challenge and its bond don't change",
					Example:        "nodelabsd tx distro withdraw-challenge-support 1 network 2026-11-14 --from bob",
					PositionalArgs: challengeArgs},
				{RpcMethod: "ReviewChallenge", Use: "review-challenge [challenge-id] [distribution-type] [date]",
					Short:          "Put an OPEN challenge under review (needs challenge.review)",
					Example:        `nodelabsd tx distro review-challenge 1 network 2026-11-14 --from reviewer`,
					PositionalArgs: challengeArgs},
				{RpcMethod: "UpholdChallenge", Use: "uphold-challenge [challenge-id] [distribution-type] [date]",
					Short:          "Uphold a challenge under review, returning its bond (needs challenge.uphold)",
					Example:        `nodelabsd tx distro uphold-challenge 1 network 2026-11-14 --resolution-summary "Node X was counted twice" --from reviewer`,
					PositionalArgs: challengeArgs,
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"resolution_summary": {Usage: "a short explanation of the ruling (optional)"},
						"resolution_uri":     {Usage: "a longer explanation of the ruling: ipfs:// and a CID (optional)"},
					}},
				{RpcMethod: "RejectChallenge", Skip: true}, // custom command: the slash fraction is a decimal
				{RpcMethod: "CloseChallenge", Skip: true},  // custom command: shares reject-challenge's shape
				{RpcMethod: "ExtendChallengePeriod", Use: "extend-challenge-period [distribution-type] [date] [min-challenge-period-remaining]",
					Short:          "Move an APPROVED distribution's challenge period end to now + min-challenge-period-remaining, which must be later than its current end (needs challenge.extend)",
					Example:        `nodelabsd tx distro extend-challenge-period network 2026-11-14 48h --from reviewer`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}, {ProtoField: "date"}, {ProtoField: "min_challenge_period_remaining"}}},
				{RpcMethod: "PauseDistributions", Use: "pause-distributions [distribution-type]",
					Short: "Pause a distribution type's dates from --from-date on, or every date without it (needs distribution.pause)",
					Long: "Pause a distribution type's dates from --from-date (YYYY-MM-DD) on, or every date when it is not given. " +
						"A paused date is not approved or finalized, and its claims stop; voting and challenges go on. " +
						"A valid pause always succeeds: on a type paused from the same or an earlier date it changes nothing, " +
						"so one transaction can pause every type. A pause never releases a date.",
					Example:        `nodelabsd tx distro pause-distributions network --from-date 2026-11-20 --from kim`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"from_date": {Usage: "the first date paused, YYYY-MM-DD; every date when not given"},
					}},
				{RpcMethod: "ResumeDistributions", Use: "resume-distributions [distribution-type]",
					Short: "Release a distribution type's paused dates through --through-date, or all of them with --resume-all (needs distribution.resume)",
					Long: "Release a distribution type's paused dates through --through-date (YYYY-MM-DD), the last date released, " +
						"or end its pause with --resume-all; give exactly one. A resume that would release nothing fails. " +
						"Each released VOTING date's next tally is held until at least now + MAX(--min-voting-period-remaining, " +
						"extensions.resume.min), and each released APPROVED date's challenge period end until at least now + " +
						"MAX(--min-challenge-period-remaining, extensions.resume.min); no time moves earlier. Each duration, when " +
						"given, is from extensions.resume.min to extensions.resume.max.",
					Example: `nodelabsd tx distro resume-distributions network --resume-all --min-voting-period-remaining 24h --from owner
nodelabsd tx distro resume-distributions network --through-date 2026-11-21 --min-challenge-period-remaining 12h --from owner`,
					PositionalArgs: []*autocliv1.PositionalArgDescriptor{{ProtoField: "distribution_type"}},
					FlagOptions: map[string]*autocliv1.FlagOptions{
						"through_date":                   {Usage: "the last date released, YYYY-MM-DD; later dates stay paused"},
						"resume_all":                     {Usage: "end the pause, releasing every date"},
						"min_voting_period_remaining":    {Usage: "least time left before a released VOTING date's next tally (default extensions.resume.min)"},
						"min_challenge_period_remaining": {Usage: "least time left in a released APPROVED date's challenge period (default extensions.resume.min)"},
					}},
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
