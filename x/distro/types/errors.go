package types

import "cosmossdk.io/errors"

// The full error catalogue (Plan Requirements DV2.F19, Specification §9) is
// registered here in stage 1 with fixed codes, grouped by the feature that
// owns each error, so later stages never renumber. Codes are never reused.
//
// Not registered, codes reserved: 1190 ErrLicenseHistoryUnavailable (no
// longer raised, D-234); 1191 ErrDistributionNotApproved and 1192
// ErrResumeDelay (no use, O-43). 1193-1199 are kept for the errors O-43 still
// has to name (over-long reason, empty ruling reason, extending a WAITING
// distribution).
var (
	// DV2.F1
	ErrUnauthorized  = errors.Register(ModuleName, 1100, "unauthorized")
	ErrInvalidParams = errors.Register(ModuleName, 1101, "invalid params")

	// DV2.F2
	ErrUnknownDistributionType = errors.Register(ModuleName, 1102, "unknown distribution type")
	ErrDistributionTypeExists  = errors.Register(ModuleName, 1103, "distribution type already exists")
	ErrInvalidDistributionType = errors.Register(ModuleName, 1104, "invalid distribution type")

	// DV2.F3
	ErrRewardTypeExists   = errors.Register(ModuleName, 1105, "reward type already exists")
	ErrRewardTypeNotFound = errors.Register(ModuleName, 1106, "reward type not found")
	ErrInvalidRewardType  = errors.Register(ModuleName, 1107, "invalid reward type")
	ErrUnknownRewardType  = errors.Register(ModuleName, 1108, "reward type not registered for the distribution type")
	ErrUnknownClaimRule   = errors.Register(ModuleName, 1109, "unknown claim rule")

	// DV2.F4
	ErrAlgorithmVersionExists   = errors.Register(ModuleName, 1110, "algorithm version not greater than every existing version")
	ErrAlgorithmVersionNotFound = errors.Register(ModuleName, 1111, "algorithm version not found")
	ErrInvalidActivationDay     = errors.Register(ModuleName, 1112, "invalid activation day")
	ErrInvalidPrecision         = errors.Register(ModuleName, 1113, "invalid precision")
	ErrWrongAlgorithmVersion    = errors.Register(ModuleName, 1114, "algorithm version is not the one active for the day")

	// DV2.F5
	ErrInvalidLimitRule        = errors.Register(ModuleName, 1115, "invalid limit rule")
	ErrInvalidEmissionSettings = errors.Register(ModuleName, 1116, "invalid emission settings")
	ErrAllocationExceeded      = errors.Register(ModuleName, 1117, "allocation exceeded")

	// DV2.F6
	ErrInvalidDate = errors.Register(ModuleName, 1118, "invalid date")

	// DV2.F7
	ErrDistributionNotFound  = errors.Register(ModuleName, 1119, "distribution not found")
	ErrDistributionNotVoting = errors.Register(ModuleName, 1120, "distribution is not open for voting")

	// DV2.F8
	ErrNotVotingAgent         = errors.Register(ModuleName, 1121, "not an active voting agent")
	ErrNodeNotActive          = errors.Register(ModuleName, 1122, "node is not active")
	ErrNodeNotOwned           = errors.Register(ModuleName, 1123, "node is not activated under the operator")
	ErrAgentAlreadyAuthorized = errors.Register(ModuleName, 1124, "node already has an active grant")
	ErrTooManyVotingAgents    = errors.Register(ModuleName, 1125, "too many voting agents")
	ErrGrantNotFound          = errors.Register(ModuleName, 1126, "grant not found")
	ErrNotGrantOwner          = errors.Register(ModuleName, 1127, "grant belongs to another operator")
	ErrGrantAlreadyDisabled   = errors.Register(ModuleName, 1128, "grant already disabled")
	ErrGrantQuotaExceeded     = errors.Register(ModuleName, 1129, "daily grant quota exceeded")

	// DV2.F9
	ErrDistributionApproved  = errors.Register(ModuleName, 1130, "distribution already approved")
	ErrWrongRound            = errors.Register(ModuleName, 1131, "wrong round")
	ErrDuplicateVote         = errors.Register(ModuleName, 1132, "duplicate vote")
	ErrVoteLimitReached      = errors.Register(ModuleName, 1133, "vote limit reached")
	ErrInvalidImplementation = errors.Register(ModuleName, 1134, "invalid implementation")
	ErrInvalidSummaryProof   = errors.Register(ModuleName, 1135, "invalid summary proof")
	ErrRootMismatch          = errors.Register(ModuleName, 1136, "root mismatch")
	ErrSummaryTotalsMismatch = errors.Register(ModuleName, 1137, "reward-type totals do not add up to the total amount")
	ErrInvalidVoteLimit      = errors.Register(ModuleName, 1138, "invalid vote limit")

	// DV2.F12
	ErrChallengeWindowClosed    = errors.Register(ModuleName, 1139, "challenge window closed")
	ErrTooManyChallenges        = errors.Register(ModuleName, 1140, "too many open challenges")
	ErrChallengerLimit          = errors.Register(ModuleName, 1141, "challenger limit reached")
	ErrInsufficientBond         = errors.Register(ModuleName, 1142, "insufficient bond")
	ErrInvalidChallenge         = errors.Register(ModuleName, 1143, "invalid challenge")
	ErrInvalidEvidence          = errors.Register(ModuleName, 1144, "invalid evidence")
	ErrNotChallenger            = errors.Register(ModuleName, 1145, "signer is not the challenger")
	ErrTooManyEvidenceAdditions = errors.Register(ModuleName, 1146, "too many evidence additions")
	ErrChallengeNotFound        = errors.Register(ModuleName, 1147, "challenge not found")
	ErrChallengeNotOpen         = errors.Register(ModuleName, 1148, "challenge not open")
	ErrChallengeResolved        = errors.Register(ModuleName, 1149, "challenge already resolved")
	ErrAlreadySupported         = errors.Register(ModuleName, 1150, "challenge already supported")
	ErrNoVotingWeight           = errors.Register(ModuleName, 1151, "no voting weight")
	ErrInvalidSlashFraction     = errors.Register(ModuleName, 1152, "invalid slash fraction")
	ErrInvalidHours             = errors.Register(ModuleName, 1153, "invalid hours")
	ErrBelowMinResumeWindow     = errors.Register(ModuleName, 1154, "below the minimum resume window")

	// DV2.F13
	ErrAlreadyPaused         = errors.Register(ModuleName, 1155, "already paused")
	ErrNotPaused             = errors.Register(ModuleName, 1156, "not paused")
	ErrDistributionPaused    = errors.Register(ModuleName, 1157, "distribution paused")
	ErrNotStale              = errors.Register(ModuleName, 1158, "distribution not stale")
	ErrDistributionFinalized = errors.Register(ModuleName, 1159, "distribution finalized")
	ErrClaimsPaid            = errors.Register(ModuleName, 1160, "claims already paid")

	// DV2.F15
	ErrDistributionNotFinalized = errors.Register(ModuleName, 1161, "distribution not finalized")
	ErrDistributionClosed       = errors.Register(ModuleName, 1162, "distribution closed")
	ErrIndexOutOfRange          = errors.Register(ModuleName, 1163, "index out of range")
	ErrAlreadyClaimed           = errors.Register(ModuleName, 1164, "already claimed")
	ErrInvalidMetadata          = errors.Register(ModuleName, 1165, "invalid metadata")
	ErrInvalidProof             = errors.Register(ModuleName, 1166, "invalid proof")
	ErrClaimRuleNotMet          = errors.Register(ModuleName, 1167, "claim rule not met")
	ErrClaimExceedsTotal        = errors.Register(ModuleName, 1168, "claim exceeds the committed total")
	ErrSupplyCapExceeded        = errors.Register(ModuleName, 1169, "supply cap exceeded")
	ErrTooManyClaims            = errors.Register(ModuleName, 1170, "too many claims")
	ErrGaslessClaimForOthers    = errors.Register(ModuleName, 1171, "claims for other recipients must pay a fee")
	ErrClaimQuotaExceeded       = errors.Register(ModuleName, 1172, "daily self-claim quota exceeded")

	// DV2.F16
	ErrWalletOnHold       = errors.Register(ModuleName, 1173, "wallet on hold")
	ErrWalletHoldNotFound = errors.Register(ModuleName, 1174, "wallet hold not found")
	ErrTooManyAccounts    = errors.Register(ModuleName, 1175, "too many accounts")

	// DV2.F17
	ErrInvalidCap  = errors.Register(ModuleName, 1176, "invalid cap")
	ErrCapNotFound = errors.Register(ModuleName, 1177, "cap not found")

	// DV2.F21
	ErrMemoNotAllowed = errors.Register(ModuleName, 1178, "memo not allowed")

	// Added after the design's catalogue, which names no error for an
	// address that is malformed or not in canonical form.
	ErrInvalidAddress = errors.Register(ModuleName, 1179, "invalid address")
)
