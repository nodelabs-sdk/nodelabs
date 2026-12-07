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

// Actions (D-39). The first eight are scoped to a distribution type; the
// last two are granted module-wide. A pause covers a type from a date
// onward, so one pair of actions pauses and resumes (D-127). There are no
// operator power caps, so no cap actions (D-124).
const (
	ActionDistributionPause           = "distribution.pause"
	ActionDistributionResume          = "distribution.resume"
	ActionDistributionReset           = "distribution.reset"
	ActionDistributionVotesRaiseLimit = "distribution.votes.raise_limit"
	ActionChallengeReview             = "challenge.review"
	ActionChallengeUphold             = "challenge.uphold"
	ActionChallengeDismiss            = "challenge.dismiss"
	ActionChallengeClose              = "challenge.close"
	ActionChallengeExtend             = "challenge.extend"

	ActionWalletHold    = "wallet.hold"
	ActionWalletRelease = "wallet.release"
)

// ScopedActions are scoped to a distribution type.
var ScopedActions = []string{
	ActionDistributionPause, ActionDistributionResume,
	ActionDistributionReset, ActionDistributionVotesRaiseLimit,
	ActionChallengeReview, ActionChallengeUphold, ActionChallengeDismiss,
	ActionChallengeClose, ActionChallengeExtend,
}

// UnscopedActions are granted module-wide (empty scope).
var UnscopedActions = []string{ActionWalletHold, ActionWalletRelease}

// ValidActions is the full vocabulary: 11 actions.
var ValidActions = append(append([]string{}, ScopedActions...), UnscopedActions...)

// Spec returns the module's access configuration. scopeExists resolves a
// distribution type id; the keeper supplies it.
//
// The spec gets its own copies of the action lists. The keeper holds the spec
// for the life of the process, so sharing the exported slices would let any
// code that writes to them change which actions exist.
func Spec(scopeExists accesstypes.ScopeExistsFn) accesstypes.Spec {
	return accesstypes.Spec{
		Actions:     append([]string(nil), ValidActions...),
		ScopeExists: scopeExists,
		Unscoped:    append([]string(nil), UnscopedActions...),
	}
}

// Store prefixes. Each collection the Technical reference lists has the
// prefix of its place in the reference's list, starting at 1. Prefix 0 is
// never used: the module this replaces on TSC kept its parameters there, so
// an entry left behind by mistake is never read as new state. A collection
// a later stage adds takes the number reserved for it here. Collections the
// reference does not list are numbered after its list: the emission
// settings, which this plan keeps (P-2), and the records that stages 4a
// part 2 and part 3 remove or reshape. Never reuse a number once released.
var (
	// Module-wide values (Technical reference 2.1).
	ParamsPrefix         = collections.NewPrefix(1)
	GrantsPrefix         = collections.NewPrefix(2)
	TrustedMembersPrefix = collections.NewPrefix(3)
	ChallengeSeqPrefix   = collections.NewPrefix(4)

	// Registries (2.2). Distribution types and reward types are in code.
	DistributionTypeStatesPrefix = collections.NewPrefix(5)
	AlgorithmVersionsPrefix      = collections.NewPrefix(6)

	// Snapshots and distributions (2.3, 2.4). Distributions have no
	// secondary index: due work is found by walking each type's dates
	// (D-125).
	SnapshotsPrefix          = collections.NewPrefix(7)
	DistributionsPrefix      = collections.NewPrefix(8)
	DistributionRoundsPrefix = collections.NewPrefix(9)

	// Votes and tallies (2.5). RootSummariesPrefix is the reference's
	// VotedRoots, renamed in stage 4a part 2.
	VotesPrefix         = collections.NewPrefix(10)
	RootSummariesPrefix = collections.NewPrefix(11)
	RootTalliesPrefix   = collections.NewPrefix(12)
	TallyRecordsPrefix  = collections.NewPrefix(13)
	VoteCountersPrefix  = collections.NewPrefix(14)

	// Voting agents (2.6), in the reference's shape: used from stage 4a
	// part 3, which replaces the grant records numbered after the list.
	VotingAgentsPrefix        = collections.NewPrefix(15)
	AgentsByOperatorPrefix    = collections.NewPrefix(16)
	GrantChangeCountersPrefix = collections.NewPrefix(17)

	// Challenges (2.7): used from stage 5.
	ChallengesPrefix               = collections.NewPrefix(18)
	ChallengesByDistributionPrefix = collections.NewPrefix(19)
	ChallengeSupportsPrefix        = collections.NewPrefix(20)

	// Claims and wallet holds (2.8): used from stage 6.
	ClaimChunksPrefix = collections.NewPrefix(21)
	WalletHoldsPrefix = collections.NewPrefix(22)

	// Not in the reference's list. EmissionSettingsPrefix stays (P-2).
	EmissionSettingsPrefix = collections.NewPrefix(23)
	// ModuleTotalsPrefix holds the running totals the later stages use.
	ModuleTotalsPrefix = collections.NewPrefix(24)
	// LastBlockPrefix and LastSnapshotDayPrefix are the midnight detection
	// that stage 4a part 2 replaces.
	LastBlockPrefix       = collections.NewPrefix(25)
	LastSnapshotDayPrefix = collections.NewPrefix(26)
	// The voting-agent grant records and their indexes, which stage 4a
	// part 3 replaces with VotingAgents and AgentsByOperator.
	GrantSeqPrefix          = collections.NewPrefix(27)
	VotingAgentGrantsPrefix = collections.NewPrefix(28)
	ActiveGrantByNodePrefix = collections.NewPrefix(29)
	GrantsByOperatorPrefix  = collections.NewPrefix(30)
	// ActiveGrantsByOperatorPrefix indexes (operator, grant id) for ACTIVE
	// grants only, so counting an operator's agents is bounded by
	// voting.agents.max_per_operator however many grants it has had.
	ActiveGrantsByOperatorPrefix = collections.NewPrefix(31)
	// NodesGrantedByOperatorPrefix indexes (operator, node) for every grant,
	// so a revoke tells "already disabled" from "no grant" with one read.
	NodesGrantedByOperatorPrefix = collections.NewPrefix(32)
)

// Short aliases for generated enum constants.
const (
	GrantActive   = GrantStatus_GRANT_STATUS_ACTIVE
	GrantDisabled = GrantStatus_GRANT_STATUS_DISABLED

	StatusWaiting   = DistributionStatus_DISTRIBUTION_STATUS_WAITING
	StatusVoting    = DistributionStatus_DISTRIBUTION_STATUS_VOTING
	StatusApproved  = DistributionStatus_DISTRIBUTION_STATUS_APPROVED
	StatusStale     = DistributionStatus_DISTRIBUTION_STATUS_STALE
	StatusFinalized = DistributionStatus_DISTRIBUTION_STATUS_FINALIZED
	StatusClosed    = DistributionStatus_DISTRIBUTION_STATUS_CLOSED
)
