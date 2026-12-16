package types

import "cosmossdk.io/errors"

// The error catalogue, registered with fixed codes and grouped by the area
// that owns each error, so later stages never renumber. Which errors are
// needed is Q-17; the names follow the Technical reference. A code that was
// released and then retired is never reused: 1102, 1114, 1162, 1167, 1169
// and 1172 are left empty.
var (
	// Settings, access and input.
	ErrUnauthorized  = errors.Register(ModuleName, 1100, "unauthorized")
	ErrInvalidParams = errors.Register(ModuleName, 1101, "invalid params")
	// 1102 was ErrInvalidVoterGroups. The voter groups are coded
	// configuration (D-178): Config.Validate refuses groups that break the
	// voter-group rule with ErrInvalidConfig. Never reuse the code.
	ErrInvalidDate = errors.Register(ModuleName, 1103, "invalid date")
	// ErrInvalidAddress: an address that is malformed or not in canonical
	// form. The design's messages use it (Technical reference 7.9, the
	// trusted members), but its error catalogue (section 11) does not list
	// it.
	ErrInvalidAddress = errors.Register(ModuleName, 1104, "invalid address")

	// Coded configuration and trusted members.
	ErrInvalidConfig  = errors.Register(ModuleName, 1105, "invalid config")
	ErrAlreadyTrusted = errors.Register(ModuleName, 1106, "already a trusted member")
	ErrNotTrusted     = errors.Register(ModuleName, 1107, "not a trusted member")

	// Distribution types and reward types, defined in code (D-136, D-137).
	// ErrInvalidTypeConfig is the coded types breaking a start-up rule: the
	// module refuses to start.
	ErrUnknownDistributionType = errors.Register(ModuleName, 1108, "unknown distribution type")
	ErrInvalidTypeConfig       = errors.Register(ModuleName, 1109, "invalid type config")
	// ErrUnknownRewardType: the reward type is not in the algorithm
	// version's list for the distribution type, in the running code (FB-6):
	// for a vote the version active for the date, for a claim the version
	// stored with the distribution's approved summary.
	ErrUnknownRewardType = errors.Register(ModuleName, 1110, "reward type not in the algorithm version's list for the distribution type")

	// Algorithm versions (D-82, D-83).
	ErrAlgorithmVersionExists   = errors.Register(ModuleName, 1111, "algorithm version not greater than every existing version")
	ErrAlgorithmVersionNotFound = errors.Register(ModuleName, 1112, "algorithm version not found")
	ErrInvalidEffectiveDay      = errors.Register(ModuleName, 1113, "invalid effective day")
	// 1114 was ErrInvalidPrecision. Precision left the chain (D-170): the
	// module never records or checks it. Never reuse the code.
	ErrWrongAlgorithmVersion = errors.Register(ModuleName, 1115, "algorithm version is not the one active for the day")
	// A version that has taken effect is fixed: it cannot be updated or
	// removed (D-83). Only the latest version can be removed.
	ErrAlgorithmVersionInEffect  = errors.Register(ModuleName, 1116, "algorithm version already in effect")
	ErrNotLatestAlgorithmVersion = errors.Register(ModuleName, 1117, "only the latest algorithm version can be removed")
	// ErrUnsupportedFormatVersion: the running code does not support the SDK
	// Tree Format version needed: the date's version under the running code
	// for votes, or the version stored with the approved summary for
	// claims. Votes and claims for that date fail until an upgrade adds it;
	// it never stops a node from starting (D-151). A date for which the
	// network's code gives no usable version (TreeFormats answers 0 or
	// panics) is treated the same way.
	ErrUnsupportedFormatVersion = errors.Register(ModuleName, 1118, "unsupported tree format version")

	// Emission limits (D-61 to D-64, D-148 to D-150). ErrInvalidLimitRule is
	// a network's limit rules failing their own validation (the limits
	// package) or written for other decimals than base_decimals, which the
	// start-up checks refuse. ErrAllocationExceeded is a total over the
	// limits read now.
	ErrInvalidLimitRule        = errors.Register(ModuleName, 1119, "invalid limit rule")
	ErrInvalidEmissionSettings = errors.Register(ModuleName, 1120, "invalid emission settings")
	ErrAllocationExceeded      = errors.Register(ModuleName, 1121, "allocation exceeded")

	// Distributions.
	ErrDistributionNotFound  = errors.Register(ModuleName, 1122, "distribution not found")
	ErrDistributionNotVoting = errors.Register(ModuleName, 1123, "distribution is not open for voting")
	ErrDistributionApproved  = errors.Register(ModuleName, 1124, "distribution already approved")

	// Voting agents (D-16, D-17).
	ErrNotVotingAgent         = errors.Register(ModuleName, 1125, "not an active voting agent")
	ErrNodeNotActive          = errors.Register(ModuleName, 1126, "node is not active")
	ErrNodeNotOwned           = errors.Register(ModuleName, 1127, "node is not activated under the operator")
	ErrAgentAlreadyAuthorized = errors.Register(ModuleName, 1128, "agent already authorized")
	ErrTooManyVotingAgents    = errors.Register(ModuleName, 1129, "too many voting agents")
	ErrVotingAgentNotFound    = errors.Register(ModuleName, 1130, "voting agent not found")
	ErrNotVotingAgentOperator = errors.Register(ModuleName, 1131, "voting agent belongs to another operator")
	// ErrVotingAgentChangeLimit: the operator has made voting.agents.
	// max_changes_per_day authorizations and revocations today, paid or not.
	ErrVotingAgentChangeLimit = errors.Register(ModuleName, 1132, "daily voting agent change limit reached")

	// Votes (D-14 to D-21).
	ErrWrongRound            = errors.Register(ModuleName, 1133, "wrong round")
	ErrDuplicateVote         = errors.Register(ModuleName, 1134, "duplicate vote")
	ErrVoteLimitReached      = errors.Register(ModuleName, 1135, "vote limit reached")
	ErrInvalidImplementation = errors.Register(ModuleName, 1136, "invalid implementation")
	ErrInvalidSummaryProof   = errors.Register(ModuleName, 1137, "invalid summary proof")
	ErrRootMismatch          = errors.Register(ModuleName, 1138, "root mismatch")
	ErrSummaryTotalsMismatch = errors.Register(ModuleName, 1139, "reward-type totals do not add up to the reward total")
	ErrInvalidVoteLimit      = errors.Register(ModuleName, 1140, "invalid vote limit")
	ErrMemoNotAllowed        = errors.Register(ModuleName, 1141, "memo not allowed")
	// ErrRewardDenomMismatch: the summary's reward denomination is not the
	// chain's reward denomination (D-146).
	ErrRewardDenomMismatch = errors.Register(ModuleName, 1142, "reward denomination does not match the chain's")

	// Challenges (D-42 to D-60, D-138, D-139, D-141, D-144, D-145). There is
	// no limit on challenges, so no error for one.
	// ErrNotChallengeable: the distribution is WAITING, FINALIZED or CLOSED.
	ErrNotChallengeable = errors.Register(ModuleName, 1143, "distribution cannot be challenged")
	// ErrChallengeNotUnderReview: a ruling on a challenge that is OPEN; it
	// must be moved to review first (D-145).
	ErrChallengeNotUnderReview = errors.Register(ModuleName, 1144, "challenge not under review")
	// ErrSlashDestinationUnavailable: challenges.slashing.destination needs
	// something the chain does not provide (the Burner permission, a
	// community pool, or a recipient the bank module lets receive coins).
	// Refused when the parameters are written, and by a ruling whose slash
	// cannot be paid, with the reason (D-139).
	ErrSlashDestinationUnavailable = errors.Register(ModuleName, 1145, "slash destination unavailable")
	ErrInsufficientBond            = errors.Register(ModuleName, 1146, "insufficient bond")
	ErrInvalidChallenge            = errors.Register(ModuleName, 1147, "invalid challenge")
	ErrInvalidEvidence             = errors.Register(ModuleName, 1148, "invalid evidence")
	ErrNotChallenger               = errors.Register(ModuleName, 1149, "signer is not the challenger")
	ErrTooManyEvidenceAdditions    = errors.Register(ModuleName, 1150, "too many evidence additions")
	ErrChallengeNotFound           = errors.Register(ModuleName, 1151, "challenge not found")
	ErrChallengeNotOpen            = errors.Register(ModuleName, 1152, "challenge not open")
	ErrChallengeResolved           = errors.Register(ModuleName, 1153, "challenge already resolved")
	ErrAlreadySupported            = errors.Register(ModuleName, 1154, "challenge already supported")
	ErrNoVotingWeight              = errors.Register(ModuleName, 1155, "no voting weight")
	ErrInvalidSlashFraction        = errors.Register(ModuleName, 1156, "invalid slash fraction")
	// ErrBelowMinExtend: a challenge's minimum remaining time is below
	// extensions.challenge.min. ErrInvalidDuration: a minimum remaining
	// time or a resume extension is above its most (Technical reference 7.4,
	// 7.5).
	ErrBelowMinExtend  = errors.Register(ModuleName, 1157, "below the minimum extension")
	ErrInvalidDuration = errors.Register(ModuleName, 1158, "invalid duration")

	// Pausing, resuming and reset (D-30 to D-38, D-127, D-140).
	// ErrAlreadyPaused: a pause from a date later than the one in force,
	// which would release dates. ErrNotPaused: a resume of a type that is not
	// paused. ErrInvalidResumeDate: a resume to a date not later than the
	// pause's, which would release nothing. ErrNotStale: a reset of a date
	// that is not STALE; ErrDistributionFinalized one that is finalized.
	// ErrClaimsPaid: a reset of a date with a claim paid. ErrChallengesOpen
	// is below. 1162 was ErrDistributionPaused: a paused date makes a reward
	// ineligible now (ErrRewardsIneligible, D-180). Never reuse the code.
	ErrAlreadyPaused         = errors.Register(ModuleName, 1159, "already paused")
	ErrNotPaused             = errors.Register(ModuleName, 1160, "not paused")
	ErrInvalidResumeDate     = errors.Register(ModuleName, 1161, "invalid resume date")
	ErrNotStale              = errors.Register(ModuleName, 1163, "distribution not stale")
	ErrDistributionFinalized = errors.Register(ModuleName, 1164, "distribution finalized")
	ErrClaimsPaid            = errors.Register(ModuleName, 1165, "claims already paid")

	// Claims (D-65 to D-70, D-77).
	ErrDistributionNotFinalized = errors.Register(ModuleName, 1166, "distribution not finalized")
	// 1167 was ErrDistributionClosed: a CLOSED distribution's rewards are
	// already paid (D-67, D-180). Never reuse the code.
	ErrIndexOutOfRange = errors.Register(ModuleName, 1168, "index out of range")
	// 1169 was ErrAlreadyClaimed. Claims are idempotent (D-162): an item
	// already claimed is skipped, not refused. Never reuse the code.
	ErrInvalidAttributes = errors.Register(ModuleName, 1170, "invalid attributes")
	ErrInvalidProof      = errors.Register(ModuleName, 1171, "invalid proof")
	// 1172 was ErrClaimRuleNotMet. Reward types have no claim rules; a
	// network's claim check refuses with reasons (D-179). Never reuse the
	// code.
	ErrClaimExceedsTotal = errors.Register(ModuleName, 1173, "claim exceeds the committed total")
	ErrSupplyCapExceeded = errors.Register(ModuleName, 1174, "supply cap exceeded")
	ErrTooManyClaims     = errors.Register(ModuleName, 1175, "too many claims")
	// ErrFeeExemptClaimForOthers and ErrClaimQuotaExceeded are used only if
	// self-claims become zero-fee (Q-33). Claims pay a fee in the first
	// release (D-70).
	ErrFeeExemptClaimForOthers = errors.Register(ModuleName, 1176, "claims for other recipients must pay a fee")
	ErrClaimQuotaExceeded      = errors.Register(ModuleName, 1177, "daily self-claim quota exceeded")

	// Wallet holds (D-78). ErrWalletOnHold: a hold names a wallet already on
	// hold (or names it twice). A claim no longer fails with it: a held
	// recipient makes a reward ineligible (claim.wallet_hold, D-180). The
	// Technical reference no longer lists it; it is kept for the hold
	// message, which still needs an error for this case.
	// ErrWalletHoldNotFound: a release names a wallet not on hold (or names
	// it twice). ErrTooManyWallets: a hold or release names no wallet, or
	// more than limits.max_wallets_per_hold_msg.
	ErrWalletOnHold       = errors.Register(ModuleName, 1178, "wallet on hold")
	ErrWalletHoldNotFound = errors.Register(ModuleName, 1179, "wallet hold not found")
	ErrTooManyWallets     = errors.Register(ModuleName, 1180, "too many wallets")

	// ErrInvalidVote is added to the design's catalogue, which names no error
	// for a vote whose fields are malformed: a root or hash that is not 32
	// bytes, an amount outside 0 to 2^256 - 1, too many or repeated reward
	// types, a negative snapshot height or a reward denom of the wrong length.
	ErrInvalidVote = errors.Register(ModuleName, 1181, "invalid vote")

	// ErrInvalidSeededSnapshot: a seeded snapshot overlaps one already
	// recorded, leaves a gap, is for a date that has not ended, or has a
	// height out of order (D-135).
	ErrInvalidSeededSnapshot = errors.Register(ModuleName, 1182, "invalid seeded snapshot")
	// ErrRecordMismatch: a stored record's key fields do not match the key it
	// is stored under, or a record does not join to its root. A state fault,
	// reported by the CheckRecordKeys invariant.
	ErrRecordMismatch = errors.Register(ModuleName, 1183, "record mismatch")
	// ErrApprovedRootMismatch: a distribution's summary and rewards roots do
	// not join to its round's approved root. Genesis validation refuses such
	// a distribution; the finalize pass does not finalize one, and reports it
	// with EventTypeFinalizationBlocked; a claim fails on it.
	ErrApprovedRootMismatch = errors.Register(ModuleName, 1184, "subtree roots do not join to the approved root")
	// ErrInvalidReason: a reason longer than limits.max_reason_bytes or not
	// UTF-8 text, or one with no visible character on a ruling (D-126).
	ErrInvalidReason = errors.Register(ModuleName, 1185, "invalid reason")
	// ErrInvalidText: a summary or reason holds a character the text rule
	// refuses: a control character other than line feed, or a bidirectional
	// embedding, override or isolate control. The message names the field
	// and the code point (types.ValidateText).
	ErrInvalidText = errors.Register(ModuleName, 1186, "invalid text")
	// ErrChallengesOpen: a reset of a date with a challenge still OPEN or
	// UNDER_REVIEW (D-140). Every challenge on the date is ruled on first.
	ErrChallengesOpen = errors.Register(ModuleName, 1187, "challenges still open")
	// ErrDuplicateClaim: two items of one claim message name the same leaf
	// (type, date, index). In the design's catalogue, without a code.
	ErrDuplicateClaim = errors.Register(ModuleName, 1188, "two claim items for the same leaf")
	// ErrMinterUnavailable is added to the design's catalogue: the module
	// account the chain stores for distro is not a module account with the
	// Minter permission, so a claim cannot mint what it pays (D-65). The
	// design says the module refuses to start without it; the app declares
	// the permission and NewKeeper checks the declaration, and a claim reads
	// the stored account, as a burn reads it for Burner (stage 5 part 2).
	ErrMinterUnavailable = errors.Register(ModuleName, 1189, "module account cannot mint")
	// ErrInvalidSnapshotCorrection is added to the design's catalogue: an
	// upgrade's correction of a recorded snapshot height breaks one of
	// Keeper.CorrectSnapshot's rules (plan P-10).
	ErrInvalidSnapshotCorrection = errors.Register(ModuleName, 1190, "invalid snapshot correction")
	// ErrUnsupportedAlgorithmVersion: the running code does not support an
	// algorithm version, in one of two ways.
	//
	//   - The network's limit rules do not support the version in effect for
	//     a date. A network's LimitRules return it (wrapped or not) for a
	//     version they do not know. A vote fails with it; a tally or
	//     finalization waits and tries again (D-150).
	//   - The network's code does not define the version's reward types
	//     (FB-6). Registering the version fails with it, and so do votes
	//     under it and claims on distributions whose approved summary
	//     names it. It never stops a node.
	ErrUnsupportedAlgorithmVersion = errors.Register(ModuleName, 1191, "algorithm version not supported by the running code: its limit rules or its reward type definitions")
	// ErrLimitUnavailable: the network's limit rules failed for another
	// reason, panicked, or gave an answer the module cannot use. Handled as
	// ErrUnsupportedAlgorithmVersion is (D-150).
	ErrLimitUnavailable = errors.Register(ModuleName, 1192, "limits unavailable")

	// Emission to date (D-164 to D-166). ErrMintExceedsFinalized: a claim
	// would take the module's minted total past its finalized total.
	// ErrMintExceedsSchedule: past the schedule's emission from the earliest
	// type's start date through the day before the block's date.
	// ErrSupplyExceedsSchedule: where supply.check is on, the reward coin's
	// total supply past supply.base plus the schedule's total through that
	// day.
	ErrMintExceedsFinalized  = errors.Register(ModuleName, 1193, "minted total would exceed the finalized total")
	ErrMintExceedsSchedule   = errors.Register(ModuleName, 1194, "minted total would exceed the schedule's emission")
	ErrSupplyExceedsSchedule = errors.Register(ModuleName, 1195, "supply would exceed the schedule's total")

	// ErrWrongFormatVersion: a vote's summary states an SDK Tree Format
	// version other than the date's version under the running code (D-173).
	ErrWrongFormatVersion = errors.Register(ModuleName, 1196, "tree format version is not the date's version")

	// Claims (D-180, D-181). ErrRewardsIneligible: a claim includes a reward
	// that cannot be paid now (a held recipient, a paused date or a refusal
	// by the network's claim check) and the sender did not choose to skip
	// those; returned even if other rewards are already paid.
	// ErrRewardsAlreadyPaid: a claim includes a reward already paid and the
	// sender did not choose to skip those. The text gives how many rewards
	// stopped the message and the first ClaimErrorItems of them.
	ErrRewardsIneligible  = errors.Register(ModuleName, 1197, "rewards ineligible")
	ErrRewardsAlreadyPaid = errors.Register(ModuleName, 1198, "rewards already paid")
)
