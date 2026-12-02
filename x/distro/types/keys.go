package types

import (
	"cosmossdk.io/collections"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

const (
	// ModuleName and StoreKey are "distro" (DV2.R18, D-199).
	ModuleName   = "distro"
	StoreKey     = ModuleName
	RouterKey    = ModuleName
	QuerierRoute = ModuleName
)

// Actions (DV2.R6 action table). The first eleven are scoped to a
// distribution type; the last four are granted module-wide.
const (
	ActionDistributionPause           = "distribution.pause"
	ActionDistributionResume          = "distribution.resume"
	ActionTypePause                   = "type.pause"
	ActionTypeResume                  = "type.resume"
	ActionDistributionReset           = "distribution.reset"
	ActionDistributionVotesRaiseLimit = "distribution.votes.raise_limit"
	ActionChallengeReview             = "challenge.review"
	ActionChallengeUphold             = "challenge.uphold"
	ActionChallengeDismiss            = "challenge.dismiss"
	ActionChallengeClose              = "challenge.close"
	ActionChallengeExtend             = "challenge.extend"

	ActionOperatorCapSet    = "operator.cap.set"
	ActionOperatorCapRemove = "operator.cap.remove"
	ActionWalletHold        = "wallet.hold"
	ActionWalletRelease     = "wallet.release"
)

// ScopedActions are scoped to a distribution type.
var ScopedActions = []string{
	ActionDistributionPause, ActionDistributionResume,
	ActionTypePause, ActionTypeResume,
	ActionDistributionReset, ActionDistributionVotesRaiseLimit,
	ActionChallengeReview, ActionChallengeUphold, ActionChallengeDismiss,
	ActionChallengeClose, ActionChallengeExtend,
}

// UnscopedActions are granted module-wide (empty scope).
var UnscopedActions = []string{
	ActionOperatorCapSet, ActionOperatorCapRemove, ActionWalletHold, ActionWalletRelease,
}

// ValidActions is the full vocabulary: 15 actions.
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

// Store prefixes. Every collection the module will hold is numbered here in
// stage 1 so later stages never renumber. Never reuse a number.
var (
	// Singletons.
	ParamsPrefix           = collections.NewPrefix(1)
	EmissionSettingsPrefix = collections.NewPrefix(2)
	ModuleTotalsPrefix     = collections.NewPrefix(3)
	GrantsPrefix           = collections.NewPrefix(4)
	LastBlockPrefix        = collections.NewPrefix(5)
	LastSnapshotDayPrefix  = collections.NewPrefix(6)
	NextDueTimePrefix      = collections.NewPrefix(7)
	GrantSeqPrefix         = collections.NewPrefix(8)
	ChallengeSeqPrefix     = collections.NewPrefix(9)

	// Registries.
	DistributionTypesPrefix = collections.NewPrefix(10)
	TypeStatesPrefix        = collections.NewPrefix(11)
	RewardTypesPrefix       = collections.NewPrefix(12)
	AlgorithmVersionsPrefix = collections.NewPrefix(13)

	// Snapshots and distributions.
	SnapshotsPrefix             = collections.NewPrefix(20)
	DistributionsPrefix         = collections.NewPrefix(21)
	DistributionsByStatusPrefix = collections.NewPrefix(22) // (type, status, day) index, DV2.R71
	DistributionRoundsPrefix    = collections.NewPrefix(23)

	// Votes and tallies.
	VotesPrefix           = collections.NewPrefix(30)
	RootSummariesPrefix   = collections.NewPrefix(31)
	RootTalliesPrefix     = collections.NewPrefix(32)
	VoteCountersPrefix    = collections.NewPrefix(33)
	VoteLimitRaisesPrefix = collections.NewPrefix(34)

	// Voting agents.
	VotingAgentGrantsPrefix = collections.NewPrefix(40)
	ActiveGrantByNodePrefix = collections.NewPrefix(41)
	GrantsByOperatorPrefix  = collections.NewPrefix(42)

	// Challenges.
	ChallengesPrefix               = collections.NewPrefix(50)
	ChallengesByDistributionPrefix = collections.NewPrefix(51)
	ChallengesByChallengerPrefix   = collections.NewPrefix(52)
	ChallengeSupportsPrefix        = collections.NewPrefix(53)

	// Power caps.
	PowerCapsPrefix  = collections.NewPrefix(60)
	CapHistoryPrefix = collections.NewPrefix(61)

	// Claims and wallet holds.
	ClaimBitmapsPrefix      = collections.NewPrefix(70)
	WalletHoldsPrefix       = collections.NewPrefix(71)
	WalletHoldHistoryPrefix = collections.NewPrefix(72)

	// 80-89 are unassigned: kept free for daily quota counters if Q-5 adopts
	// their own collections (stage 3).

	// 90-94 are reserved for the optional update "Snapshot-height voting
	// weights" (D-235, plan section 4.5), which adds five collections:
	// validator snapshots (90), delegation changes (91), delegation changes
	// by height (92), open snapshot heights (93) and cap applications (94).
	// The base design never uses them. Do not assign these numbers.
)

// Short aliases for generated enum constants.
const (
	StatusWaiting   = DistributionStatus_DISTRIBUTION_STATUS_WAITING
	StatusVoting    = DistributionStatus_DISTRIBUTION_STATUS_VOTING
	StatusApproved  = DistributionStatus_DISTRIBUTION_STATUS_APPROVED
	StatusFinalized = DistributionStatus_DISTRIBUTION_STATUS_FINALIZED
	StatusClosed    = DistributionStatus_DISTRIBUTION_STATUS_CLOSED
)
