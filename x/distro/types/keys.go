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

// Store prefixes. Every collection the module will hold is numbered here so
// later stages never renumber. Never reuse a number.
var (
	// Singletons.
	ParamsPrefix           = collections.NewPrefix(1)
	EmissionSettingsPrefix = collections.NewPrefix(2)
	ModuleTotalsPrefix     = collections.NewPrefix(3)
	GrantsPrefix           = collections.NewPrefix(4)
	LastBlockPrefix        = collections.NewPrefix(5)
	LastSnapshotDayPrefix  = collections.NewPrefix(6)
	GrantSeqPrefix         = collections.NewPrefix(7)
	ChallengeSeqPrefix     = collections.NewPrefix(8)

	// Registries.
	DistributionTypesPrefix = collections.NewPrefix(10)
	TypeStatesPrefix        = collections.NewPrefix(11)
	RewardTypesPrefix       = collections.NewPrefix(12)
	AlgorithmVersionsPrefix = collections.NewPrefix(13)
	// RewardTypesByDistributionTypePrefix indexes reward types by their
	// distribution type, so a vote checks each of its reward types with one
	// small read and registration counts a type's reward types.
	RewardTypesByDistributionTypePrefix = collections.NewPrefix(14)

	// Snapshots and distributions. Distributions have no secondary index:
	// due work is found by walking each type's dates (D-125).
	SnapshotsPrefix          = collections.NewPrefix(20)
	DistributionsPrefix      = collections.NewPrefix(21)
	DistributionRoundsPrefix = collections.NewPrefix(22)

	// Votes and tallies.
	VotesPrefix           = collections.NewPrefix(30)
	RootSummariesPrefix   = collections.NewPrefix(31)
	RootTalliesPrefix     = collections.NewPrefix(32)
	TallyRecordsPrefix    = collections.NewPrefix(33)
	VoteCountersPrefix    = collections.NewPrefix(34)
	VoteLimitRaisesPrefix = collections.NewPrefix(35)

	// Voting agents.
	VotingAgentGrantsPrefix = collections.NewPrefix(40)
	ActiveGrantByNodePrefix = collections.NewPrefix(41)
	GrantsByOperatorPrefix  = collections.NewPrefix(42)
	// ActiveGrantsByOperatorPrefix indexes (operator, grant id) for ACTIVE
	// grants only, so counting an operator's agents is bounded by
	// max_voting_agents however many grants it has had.
	ActiveGrantsByOperatorPrefix = collections.NewPrefix(43)
	// NodesGrantedByOperatorPrefix indexes (operator, node) for every grant,
	// so a revoke tells "already disabled" from "no grant" with one read.
	NodesGrantedByOperatorPrefix = collections.NewPrefix(44)

	// Challenges.
	ChallengesPrefix               = collections.NewPrefix(50)
	ChallengesByDistributionPrefix = collections.NewPrefix(51)
	ChallengesByChallengerPrefix   = collections.NewPrefix(52)
	ChallengeSupportsPrefix        = collections.NewPrefix(53)

	// Claims and wallet holds.
	ClaimBitmapsPrefix      = collections.NewPrefix(60)
	WalletHoldsPrefix       = collections.NewPrefix(61)
	WalletHoldHistoryPrefix = collections.NewPrefix(62)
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
