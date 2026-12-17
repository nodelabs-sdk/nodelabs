package types

import (
	"cosmossdk.io/collections"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

const (
	// ModuleName and StoreKey are "distro" (D-1, D-2).
	ModuleName   = "distro"
	StoreKey     = ModuleName
	RouterKey    = ModuleName
	QuerierRoute = ModuleName
)

// Actions (D-39, D-183). The first nine are scoped to a distribution type;
// the last four are granted module-wide. trusted.operators.add and
// trusted.operators.remove let a grantee change the trusted voter group
// (D-154). A pause covers a type from a date onward, so one pair of actions
// pauses and resumes (D-127). There are no operator power caps, so no cap
// actions (D-124). An action name is one or more categories and then the
// action, separated by dots (D-183); each first part is one of
// ModuleActionCategories. A network adds its own actions (NetworkAction,
// D-182), which join this vocabulary in the keeper's access spec.
const (
	ActionDistributionPause           = "distribution.pause"
	ActionDistributionResume          = "distribution.resume"
	ActionDistributionReset           = "distribution.reset"
	ActionDistributionVotesRaiseLimit = "distribution.votes.raise_limit"
	ActionChallengeReview             = "challenge.review"
	ActionChallengeUphold             = "challenge.uphold"
	ActionChallengeReject             = "challenge.reject"
	ActionChallengeClose              = "challenge.close"
	ActionChallengeExtend             = "challenge.extend"

	ActionWalletHold    = "wallet.hold"
	ActionWalletRelease = "wallet.release"
	ActionTrustedAdd    = "trusted.operators.add"
	ActionTrustedRemove = "trusted.operators.remove"
)

// ScopedActions are scoped to a distribution type.
var ScopedActions = []string{
	ActionDistributionPause, ActionDistributionResume,
	ActionDistributionReset, ActionDistributionVotesRaiseLimit,
	ActionChallengeReview, ActionChallengeUphold, ActionChallengeReject,
	ActionChallengeClose, ActionChallengeExtend,
}

// UnscopedActions are granted module-wide (empty scope).
var UnscopedActions = []string{ActionWalletHold, ActionWalletRelease, ActionTrustedAdd, ActionTrustedRemove}

// ValidActions is the module's own vocabulary: 13 actions. A network's own
// actions are added to it in the keeper's spec (TypeDefinitions.SpecFor).
var ValidActions = append(append([]string{}, ScopedActions...), UnscopedActions...)

// Spec returns the module's access configuration with its own actions
// only. scopeExists resolves a distribution type id.
//
// The spec gets its own copies of the action lists. The keeper holds the spec
// for the life of the process, so sharing the exported slices would let any
// code that writes to them change which actions exist.
func Spec(scopeExists accesstypes.ScopeExistsFn) accesstypes.Spec {
	return TypeDefinitions{}.SpecFor(scopeExists)
}

// SpecFor returns the access configuration for td: the module's own actions
// and the network's (D-182), the network's unscoped ones granted
// module-wide. scopeExists resolves a distribution type id; the keeper
// supplies it.
func (td TypeDefinitions) SpecFor(scopeExists accesstypes.ScopeExistsFn) accesstypes.Spec {
	actions, unscoped := td.ActionSpecLists()
	return accesstypes.Spec{Actions: actions, ScopeExists: scopeExists, Unscoped: unscoped}
}

// Store prefixes. Every prefix this module uses is below 128: prefixes from
// 128 up are left to a network's own collections in the same store, so
// anything a network's version of the module adds cannot clash with them
// (Technical reference 2). The module never walks the whole store, except
// ReplaceEarlierModule, which deletes every key of the module it replaces.
// Each collection the Technical reference lists has the
// prefix of its place in the reference's list, starting at 1. Prefix 0 is
// never used: the module this replaces on TSC kept its parameters there, so
// an entry left behind by mistake is never read as new state. A collection
// a later stage adds takes the number reserved for it here. Collections the
// reference does not list are numbered after its list: the module totals,
// and prefix 23, which held the emission settings and is retired. Never
// reuse a number once released. TestModulePrefixesBelowNetworkRange checks that
// every collection's prefix is below FirstNetworkPrefix.
var (
	// Module-wide values (Technical reference 2.1).
	ParamsPrefix         = collections.NewPrefix(1)
	GrantsPrefix         = collections.NewPrefix(2)
	TrustedMembersPrefix = collections.NewPrefix(3)
	ChallengeSeqPrefix   = collections.NewPrefix(4)

	// Registries (2.2). Algorithms, with their distribution types and
	// reward types, are in code (D-191, D-192). Prefix 6 held the stored
	// algorithm versions, which are gone; it is retired and never reused.
	DistributionTypeStatesPrefix = collections.NewPrefix(5)

	// Snapshots and distributions (2.3, 2.4). Distributions have no
	// secondary index: due work is found by walking each type's dates
	// (D-125).
	SnapshotsPrefix          = collections.NewPrefix(7)
	DistributionsPrefix      = collections.NewPrefix(8)
	DistributionRoundsPrefix = collections.NewPrefix(9)

	// Votes and tallies (2.5).
	VotesPrefix        = collections.NewPrefix(10)
	VotedRootsPrefix   = collections.NewPrefix(11)
	RootTalliesPrefix  = collections.NewPrefix(12)
	TallyRecordsPrefix = collections.NewPrefix(13)
	VoteCountersPrefix = collections.NewPrefix(14)

	// Voting agents (2.6). VotingAgents is keyed by agent and holds one
	// record per authorized agent; a revoke deletes it. AgentsByOperator is
	// its one index, (operator, agent). AgentChangeCounters is the daily
	// count of each operator's authorizations and revocations.
	VotingAgentsPrefix        = collections.NewPrefix(15)
	AgentsByOperatorPrefix    = collections.NewPrefix(16)
	AgentChangeCountersPrefix = collections.NewPrefix(17)

	// Challenges (2.7). Challenges is keyed by challenge id;
	// ChallengesByDistribution is its index, (type, day, id), kept with each
	// challenge it names; ChallengeSupports is keyed by (id, supporter).
	ChallengesPrefix               = collections.NewPrefix(18)
	ChallengesByDistributionPrefix = collections.NewPrefix(19)
	ChallengeSupportsPrefix        = collections.NewPrefix(20)

	// Claims and wallet holds (2.8). WalletHolds is keyed by the held
	// wallet's address bytes, the form a claim reads for its recipient.
	ClaimChunksPrefix = collections.NewPrefix(21)
	WalletHoldsPrefix = collections.NewPrefix(22)

	// Prefix 23 held the emission settings (base_decimals). The chain stores
	// no precision and no decimals (D-170, D-189): the network's limit rules
	// are written in the reward coin's decimals, which its own tests check
	// (limits.CheckNetwork). It is retired and never reused.

	// Not in the reference's list. ModuleTotalsPrefix holds the running
	// totals: minted_total, which each claim adds to and the mint checks
	// read.
	ModuleTotalsPrefix = collections.NewPrefix(24)
	// 25 and 26 held the last block and the last snapshot day, which stage 4a
	// part 2 removed: midnight is found from the snapshots themselves. 27 to
	// 32 held the voting-agent grant records and their indexes, which stage
	// 4a part 3 replaced with VotingAgents and AgentsByOperator. Nothing is
	// released, so the numbers are free, but they are left unused.

	// ClosedDaysToPrunePrefix is the prune queue: (type, day) of each CLOSED
	// date that still has claim chunks. Not in the reference's list; rebuilt
	// from the chunks at genesis, not exported. It takes 33, the first number
	// this layout has never used.
	ClosedDaysToPrunePrefix = collections.NewPrefix(33)
)

// FirstNetworkPrefix is the first store prefix left to a network's own
// collections. The module's own prefixes are all below it.
const FirstNetworkPrefix = 128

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
