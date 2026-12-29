package types

import (
	"cosmossdk.io/collections"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

const (
	// ModuleName and StoreKey are "distro" (D-1, D-2).
	ModuleName = "distro"
	StoreKey   = ModuleName
	// TransientStoreKey is the module's transient store, which the Cosmos
	// SDK clears after every block (Technical reference 2.8, D-203, D-222).
	// It holds FreeClaimRewards and DistributionsToClose. An app that builds the keeper by hand mounts it
	// with NewTransientStoreKeys; depinject's runtime provides it. Its name
	// does not start with another store's whole name.
	TransientStoreKey = "transient_" + ModuleName
)

// Actions (D-39, D-183). The module's actions take no scope: each covers
// every distribution type, and every grant is module-wide, with an empty
// scope (Technical reference 7.9). The messages still name the type they act
// on. trusted.operators.add and trusted.operators.remove let a grantee
// change the trusted voter group (D-154). A pause covers a type from a date onward, so one pair of actions
// pauses and resumes (D-127). There are no operator power caps, so no cap
// actions (D-124). An action name is one or more categories and then the
// action, separated by dots (D-183); each first part is one of
// ModuleActionCategories. A network adds its own actions (NetworkAction,
// D-182), which join this vocabulary in the keeper's access spec.
const (
	ActionDistributionPause  = "distribution.pause"
	ActionDistributionResume = "distribution.resume"
	ActionDistributionReset  = "distribution.reset"
	ActionChallengeReview    = "challenge.review"
	ActionChallengeUphold    = "challenge.uphold"
	ActionChallengeReject    = "challenge.reject"
	ActionChallengeClose     = "challenge.close"
	ActionChallengeExtend    = "challenge.extend"

	ActionTrustedAdd    = "trusted.operators.add"
	ActionTrustedRemove = "trusted.operators.remove"
	// wallet.hold and wallet.release were the wallet-hold actions, which
	// the module no longer has (D-204). They are retired: the module never
	// uses them again, and the wallet category is free for a network's own
	// actions.
	// distribution.votes.raise_limit raised the vote limit of one date. It
	// was never used (Q-26) and is removed: granting it fails as for any
	// unknown action.
)

// ValidActions is the module's own vocabulary: 10 actions, in the order of
// the Technical reference (7.9). A network's own actions are added to it in
// the keeper's spec (TypeDefinitions.SpecFor).
var ValidActions = []string{
	ActionDistributionPause, ActionDistributionResume, ActionDistributionReset,
	ActionChallengeReview, ActionChallengeUphold, ActionChallengeReject,
	ActionChallengeClose, ActionChallengeExtend,
	ActionTrustedAdd, ActionTrustedRemove,
}

// Spec returns the module's access configuration with its own actions
// only.
//
// The spec gets its own copy of the action list. The keeper holds the spec
// for the life of the process, so sharing the exported slice would let any
// code that writes to it change which actions exist.
func Spec() accesstypes.Spec {
	return TypeDefinitions{}.SpecFor()
}

// SpecFor returns the access configuration for td: the module's own actions
// and the network's (D-182). It has no scope check: the module's actions
// take no scope, so the access package would store any scope it was given
// and never match it, and the module's messages refuse a scope themselves
// (ErrInvalidScope).
func (td TypeDefinitions) SpecFor() accesstypes.Spec {
	return accesstypes.Spec{Actions: td.ActionList()}
}

// Store prefixes. Every prefix this module uses is below 100
// (FirstNetworkPrefix). A network keeps its own data in a store of its own,
// with prefixes from 100 to 255, so the two cannot clash even if code opens
// the wrong store (Technical reference 2; Network Implementation Guide 8.1).
// The module never walks the whole store, except
// ReplaceEarlierModule, which deletes every key of the module it replaces.
// Each collection the Technical reference lists has the
// prefix of its place in the reference's list, starting at 1. Prefix 0 is
// never used: the module this replaces on TSC kept its parameters there, so
// an entry left behind by mistake is never read as new state. Collections the
// reference does not list are numbered after its list: the module totals,
// and prefix 23, which held the emission settings and is retired. Never
// reuse a number once released. TestModulePrefixesBelowNetworkRange checks that
// every collection's prefix is below FirstNetworkPrefix.
var (
	// Module-wide values (Technical reference 2.1).
	ParamsPrefix           = collections.NewPrefix(1)
	GrantsPrefix           = collections.NewPrefix(2)
	TrustedOperatorsPrefix = collections.NewPrefix(3)
	ChallengeSeqPrefix     = collections.NewPrefix(4)

	// Registries (2.2). Algorithms, with their distribution types and
	// reward types, are in code (D-191, D-192). Prefix 6 held the stored
	// algorithm versions, which are gone; it is retired and never reused.
	DistributionTypesPrefix = collections.NewPrefix(5)

	// Snapshots and distributions (2.3, 2.4). Distributions have no
	// secondary index: due work is found by walking each type's dates
	// (D-125).
	SnapshotsPrefix          = collections.NewPrefix(7)
	DistributionsPrefix      = collections.NewPrefix(8)
	DistributionRoundsPrefix = collections.NewPrefix(9)

	// Votes and tallies (2.5).
	VotesPrefix          = collections.NewPrefix(10)
	CandidateRootsPrefix = collections.NewPrefix(11)
	RootTalliesPrefix    = collections.NewPrefix(12)
	TalliesPrefix        = collections.NewPrefix(13)
	VoteCountersPrefix   = collections.NewPrefix(14)

	// Voting agents (2.6). VotingAgents is keyed by agent and holds one
	// record per authorized agent; a revoke deletes it. AgentsByOperator is
	// its one index, (operator, agent). AgentChangeCounters is the daily
	// count of each operator's authorizations and revocations.
	VotingAgentsPrefix        = collections.NewPrefix(15)
	AgentsByOperatorPrefix    = collections.NewPrefix(16)
	AgentChangeCountersPrefix = collections.NewPrefix(17)

	// Challenges (2.7). Challenges is keyed by challenge id;
	// ChallengesByDistribution is its index, (type, day, id), kept with each
	// challenge it names; ChallengeSupporters is keyed by (id, address).
	ChallengesPrefix               = collections.NewPrefix(18)
	ChallengesByDistributionPrefix = collections.NewPrefix(19)
	ChallengeSupportersPrefix      = collections.NewPrefix(20)

	// Claims (2.8). Prefix 22 held WalletHolds, the wallet holds the module
	// no longer has (D-204). It is retired and never reused.
	ClaimChunksPrefix = collections.NewPrefix(21)

	// Prefix 23 held the emission settings (base_decimals). The chain stores
	// no precision and no decimals (D-170, D-189): the network's limit rules
	// are written in the reward coin's decimals, which its own tests check.
	// It is retired and never reused.

	// Not in the reference's list. ModuleTotalsPrefix holds the running
	// totals: minted_total, which each claim adds to, and finalized_total,
	// which each finalization adds to; a claim's mint checks read both.
	ModuleTotalsPrefix = collections.NewPrefix(24)
	// 25 and 26 held the last block and the last snapshot day: midnight is
	// found from the snapshots themselves. 27 to 32 held the voting-agent
	// grant records and their indexes, which VotingAgents and
	// AgentsByOperator replaced. They are left unused.

	// ClaimChunksToPrunePrefix is ClaimChunksToPrune (Technical reference
	// 2.8, D-188): (type, day) of each CLOSED date whose claim chunks can be
	// pruned. Not exported; an import rebuilds it from the CLOSED dates that have
	// claim chunks. It takes 33, the first number this layout had never
	// used.
	ClaimChunksToPrunePrefix = collections.NewPrefix(33)
	// DistributionPruningPrefix is DistributionPruning (Technical reference
	// 2.4, D-222): which of each distribution's records have been pruned.
	DistributionPruningPrefix = collections.NewPrefix(34)
	// DistributionClaimsPrefix is DistributionClaims (Technical reference
	// 2.8, D-222): what each finalized distribution's claims have paid.
	DistributionClaimsPrefix = collections.NewPrefix(35)
)

// Transient store prefixes (TransientStoreKey). The store is cleared after
// every block, so nothing in it is exported or migrated.
var (
	// FreeClaimRewardsPrefix is FreeClaimRewards: (type, day, index) of each
	// reward an admitted zero-fee claim will pay in this block (D-203).
	FreeClaimRewardsPrefix = collections.NewPrefix(1)
	// DistributionsToClosePrefix is DistributionsToClose: (type, day) of
	// each distribution whose last reward was claimed in this block, which
	// the module's EndBlock closes (Technical reference 8.7, D-222).
	DistributionsToClosePrefix = collections.NewPrefix(2)
)

// FirstNetworkPrefix is the first store prefix left to a network: a network
// numbers the collections of its own store from 100 to 255 (Network
// Implementation Guide 8.1). The module's own prefixes are all below it.
const FirstNetworkPrefix = 100

// Short aliases for generated enum constants.
const (
	StatusWaiting   = DistributionStatus_DISTRIBUTION_STATUS_WAITING
	StatusVoting    = DistributionStatus_DISTRIBUTION_STATUS_VOTING
	StatusApproved  = DistributionStatus_DISTRIBUTION_STATUS_APPROVED
	StatusStale     = DistributionStatus_DISTRIBUTION_STATUS_STALE
	StatusFinalized = DistributionStatus_DISTRIBUTION_STATUS_FINALIZED
	StatusClosed    = DistributionStatus_DISTRIBUTION_STATUS_CLOSED

	ChallengeOpen        = ChallengeStatus_CHALLENGE_STATUS_OPEN
	ChallengeUnderReview = ChallengeStatus_CHALLENGE_STATUS_UNDER_REVIEW
	ChallengeUpheld      = ChallengeStatus_CHALLENGE_STATUS_UPHELD
	ChallengeRejected    = ChallengeStatus_CHALLENGE_STATUS_REJECTED
	ChallengeClosed      = ChallengeStatus_CHALLENGE_STATUS_CLOSED
)
