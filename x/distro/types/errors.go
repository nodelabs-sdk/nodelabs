package types

import (
	"cosmossdk.io/errors"

	grpccodes "google.golang.org/grpc/codes"
)

// The error catalogue (Technical reference 11; Q-17, answered), registered
// with fixed codes and grouped by the area that owns each error, so later
// stages never renumber. The names follow the Technical reference. A
// renamed error keeps its code where its meaning is unchanged. A code that
// was released and then retired is never reused: 1102, 1109, 1111, 1112,
// 1113, 1114, 1116, 1117, 1119, 1120, 1140, 1157, 1159, 1165, 1167, 1169,
// 1172, 1174, 1177, 1178, 1179, 1180, 1182, 1185, 1190, 1203 and 1204 are
// left empty. 1176 was retired and is back with its old name and meaning
// (ErrFeeExemptClaimForOthers). Errors are named for the problem: "wrong" is
// a value that differs from one the module knows is right, and "mismatch"
// values that disagree when either could be at fault (Error reference 2).
// Every registered code and its exact text are listed in ERRORS.md, which
// TestErrorsFile writes and checks.
//
// The errors a query returns for something that does not exist carry the
// gRPC status NotFound, a 404 over REST (Technical reference 9):
// ErrUnknownDistributionType, ErrDistributionNotFound,
// ErrVotingAgentNotFound, ErrChallengeNotFound, ErrAlgorithmNotFound and
// ErrRecordsPruned. A transaction that fails with one of them is
// unaffected: its result carries the module's codespace and code.
var (
	// Settings, access and input.
	ErrUnauthorized  = errors.Register(ModuleName, 1100, "unauthorized")
	ErrInvalidParams = errors.Register(ModuleName, 1101, "invalid params")
	// 1102 was ErrInvalidVoterGroups. The voter groups are coded
	// configuration (D-178): Config.Validate refuses groups that break the
	// voter-group rule with ErrInvalidConfig. Never reuse the code.
	ErrInvalidDate = errors.Register(ModuleName, 1103, "invalid date")
	// ErrInvalidAddress: an address that is malformed or not in canonical
	// form, or a claim's recipient or a challenger that the chain cannot pay:
	// one the bank module refuses to send to, such as a module account.
	ErrInvalidAddress = errors.Register(ModuleName, 1104, "invalid address")

	// Coded configuration and trusted operators. ErrInvalidConfig: the
	// network's configuration in code is not valid, so the node does not
	// start, the module's state is not set up, or its genesis is refused:
	// its config values, algorithms, distribution and reward types, actions,
	// claim and summary check reasons, limit rules, fee-exempt messages, and
	// whether approved and finalized dates still match their algorithms
	// (Technical reference 5.3, 12.2). The text says what is wrong.
	ErrInvalidConfig  = errors.Register(ModuleName, 1105, "invalid config")
	ErrAlreadyTrusted = errors.Register(ModuleName, 1106, "already a trusted operator")
	ErrNotTrusted     = errors.Register(ModuleName, 1107, "not a trusted operator")

	// Algorithms, distribution types and reward types, defined in code
	// (D-137, D-191, D-192).
	ErrUnknownDistributionType = errors.RegisterWithGRPCCode(ModuleName, 1108, grpccodes.NotFound, "unknown distribution type")
	// 1109 was ErrInvalidTypeConfig, the same as ErrInvalidConfig, which now
	// covers what it did. Never reuse the code.
	// ErrUnknownRewardType: the reward type is not in the summary's
	// algorithm's list for the distribution type, in the running code
	// (D-192).
	ErrUnknownRewardType = errors.Register(ModuleName, 1110, "reward type not in the algorithm's list for the distribution type")

	// 1111 to 1113, 1116 and 1117 were ErrAlgorithmVersionExists,
	// ErrAlgorithmVersionNotFound, ErrInvalidEffectiveDay,
	// ErrAlgorithmVersionInEffect and ErrNotLatestAlgorithmVersion: the
	// errors of the stored algorithm versions and their governance messages.
	// Algorithms are defined only in each network's code (D-191). Never
	// reuse the codes.
	// 1114 was ErrInvalidPrecision. Precision left the chain (D-170): the
	// module never records or checks it. Never reuse the code.
	// ErrWrongAlgorithm: a summary names an algorithm other than the one the
	// network's code gives for the date (D-194). A vote and a claim fail with
	// it. Renamed from ErrWrongAlgorithmVersion, with the same code (D-190).
	ErrWrongAlgorithm = errors.Register(ModuleName, 1115, "algorithm is not the one the network's code gives for the date")
	// ErrUnsupportedTreeFormat: the running code does not support the SDK
	// Tree Format version needed: the date's version under the running code
	// for votes, or the version stored with the approved summary for
	// claims. Votes and claims for that date fail until an upgrade adds it;
	// it never stops a node from starting (D-151). A date before the first
	// entry of the network's tree formats, which has no version, is treated
	// the same way. Renamed from ErrUnsupportedFormatVersion, with the same
	// code.
	ErrUnsupportedTreeFormat = errors.Register(ModuleName, 1118, "unsupported tree format version")

	// Emission limits (D-61 to D-64, D-148, D-150, D-197).
	// ErrAllocationExceeded is a summary's reward_total over its distribution
	// type's allocation read now.
	// 1119 was ErrInvalidLimitRule. The module has no limit rules of its own
	// to validate (D-199), and limit rules that fail when the module's state
	// is first set up are refused with ErrInvalidConfig. Never reuse the
	// code.
	// 1120 was ErrInvalidEmissionSettings. The chain stores no emission
	// settings: no precision and no decimals (D-170, D-189). Never reuse the
	// code.
	ErrAllocationExceeded = errors.Register(ModuleName, 1121, "allocation exceeded")

	// Distributions.
	ErrDistributionNotFound  = errors.RegisterWithGRPCCode(ModuleName, 1122, grpccodes.NotFound, "distribution not found")
	ErrDistributionNotVoting = errors.Register(ModuleName, 1123, "distribution is not open for voting")
	ErrDistributionApproved  = errors.Register(ModuleName, 1124, "distribution already approved")

	// Voting agents (D-16, D-17).
	ErrNotVotingAgent = errors.Register(ModuleName, 1125, "not an active voting agent")
	ErrNodeNotActive  = errors.Register(ModuleName, 1126, "node is not active")
	ErrNodeNotOwned   = errors.Register(ModuleName, 1127, "node is not activated under the operator")
	// ErrVotingAgentAlreadyAuthorized: the node is already a voting agent.
	// Renamed from ErrAgentAlreadyAuthorized, with the same code.
	ErrVotingAgentAlreadyAuthorized = errors.Register(ModuleName, 1128, "agent already authorized")
	ErrTooManyVotingAgents          = errors.Register(ModuleName, 1129, "too many voting agents")
	ErrVotingAgentNotFound          = errors.RegisterWithGRPCCode(ModuleName, 1130, grpccodes.NotFound, "voting agent not found")
	ErrNotVotingAgentOperator       = errors.Register(ModuleName, 1131, "voting agent belongs to another operator")
	// ErrVotingAgentChangeLimitReached: a zero-fee authorization or revocation at
	// fee-exempt admission, when the operator has already made
	// voting.agents.max_changes_per_day zero-fee changes today. The same
	// change with a fee works: paid changes have no daily limit (D-142).
	// Renamed from ErrVotingAgentChangeLimit, with the same code.
	ErrVotingAgentChangeLimitReached = errors.Register(ModuleName, 1132, "daily voting agent change limit reached")

	// Votes (D-14 to D-21).
	ErrWrongRound            = errors.Register(ModuleName, 1133, "wrong round")
	ErrDuplicateVote         = errors.Register(ModuleName, 1134, "duplicate vote")
	ErrVoteLimitReached      = errors.Register(ModuleName, 1135, "vote limit reached")
	ErrInvalidImplementation = errors.Register(ModuleName, 1136, "invalid implementation")
	ErrInvalidSummaryProof   = errors.Register(ModuleName, 1137, "invalid summary proof")
	ErrRootMismatch          = errors.Register(ModuleName, 1138, "root mismatch")
	ErrSummaryTotalsMismatch = errors.Register(ModuleName, 1139, "reward-type totals do not add up to the reward total")
	// 1140 was ErrInvalidVoteLimit, which nothing returned. Never reuse the
	// code.
	ErrMemoNotAllowed = errors.Register(ModuleName, 1141, "memo not allowed")
	// ErrWrongRewardDenom: the summary's reward denomination, or a claimed
	// distribution's, is not the chain's reward denomination (D-146).
	// Renamed from ErrRewardDenomMismatch, with the same code.
	ErrWrongRewardDenom = errors.Register(ModuleName, 1142, "reward denomination does not match the chain's")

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
	// ErrTooManyEvidenceEntries: the challenge already has
	// limits.max_evidence_entries evidence entries, counting any given at
	// filing. Renamed from ErrTooManyEvidenceAdditions, with the same code.
	ErrTooManyEvidenceEntries = errors.Register(ModuleName, 1150, "too many evidence entries")
	ErrChallengeNotFound      = errors.RegisterWithGRPCCode(ModuleName, 1151, grpccodes.NotFound, "challenge not found")
	ErrChallengeNotOpen       = errors.Register(ModuleName, 1152, "challenge not open")
	ErrChallengeResolved      = errors.Register(ModuleName, 1153, "challenge already resolved")
	ErrAlreadySupported       = errors.Register(ModuleName, 1154, "challenge already supported")
	// 1155 was ErrNoVotingWeight. Any account can support a challenge
	// (D-29, D-223). Never reuse the code.
	// ErrInvalidSlashFraction: a rejection with no slash_fraction, which is
	// required (0 slashes nothing), or one outside 0 to 1.
	ErrInvalidSlashFraction = errors.Register(ModuleName, 1156, "invalid slash fraction")
	// 1157 was ErrBelowMinExtend. A ruling's min_challenge_period_remaining
	// below extensions.challenge.min fails with ErrInvalidDuration, as one
	// above the most does (Technical reference 7.4). Never reuse the code.
	// ErrInvalidDuration: a min_challenge_period_remaining, or a resume's
	// min_voting_period_remaining or min_challenge_period_remaining, outside
	// its limits, which the text gives, or an extension that would not move
	// the challenge period end later (Technical reference 7.4, 7.5).
	ErrInvalidDuration = errors.Register(ModuleName, 1158, "invalid duration")

	// Pausing, resuming and reset (D-30 to D-38, D-127, D-140).
	// 1159 was ErrAlreadyPaused: a valid pause always succeeds, and one whose
	// dates are already paused changes nothing (D-127). Never reuse the
	// code. ErrNotPaused: a resume of a type that is not paused.
	// ErrInvalidResumeDate: a resume that gives neither through_date nor
	// resume_all, gives both, or gives a through_date before the first
	// paused date, so would release nothing. ErrNotStale: a reset of a date
	// that is not STALE; ErrDistributionFinalized one that is finalized.
	// ErrChallengesOpen is below. A reset of a date with a claims record or
	// a claim chunk fails with ErrRecordMismatch: 1165 was ErrClaimsPaid,
	// for the chunk. Never reuse the code.
	ErrNotPaused             = errors.Register(ModuleName, 1160, "not paused")
	ErrInvalidResumeDate     = errors.Register(ModuleName, 1161, "invalid resume date")
	ErrNotStale              = errors.Register(ModuleName, 1163, "distribution not stale")
	ErrDistributionFinalized = errors.Register(ModuleName, 1164, "distribution finalized")
	// ErrDistributionPaused: a claim names a paused date, whether or not the
	// reward is already paid; the text names every paused date in the
	// message (D-180). No skip applies to it. It has its old code back:
	// stage 13 had made a paused date a reason a reward is ineligible.
	ErrDistributionPaused = errors.Register(ModuleName, 1162, "distribution paused")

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
	// 1174 was ErrSupplyCapExceeded: a stored supply cap, against what the
	// module minted plus an amount emitted before. The maximum supply is
	// coded configuration, supply.max_supply, against the reward coin's
	// whole supply (ErrMaxSupplyExceeded, D-189). Never reuse the code.
	ErrTooManyClaims = errors.Register(ModuleName, 1175, "too many claims")
	// ErrFeeExemptClaimForOthers: a zero-fee claim names a reward whose
	// recipient is not the claimer (D-203). It has the code and text it had
	// before it was retired, when nothing returned it. 1177 was
	// ErrClaimQuotaExceeded: there is no daily limit on self-claims. Never
	// reuse that code.
	ErrFeeExemptClaimForOthers = errors.Register(ModuleName, 1176, "claims for other recipients must pay a fee")
	// 1178, 1179 and 1180 were ErrWalletAlreadyOnHold, ErrWalletHoldNotFound
	// and ErrTooManyWallets: wallet holds are each network's own code
	// (D-204). Never reuse the codes.

	// ErrInvalidVote is added to the design's catalogue, which names no error
	// for a vote whose fields are malformed: a root or hash that is not 32
	// bytes, an amount outside 0 to 2^256 - 1, too many or repeated reward
	// types, a negative snapshot height or a reward denom of the wrong length.
	ErrInvalidVote = errors.Register(ModuleName, 1181, "invalid vote")

	// 1182 was ErrInvalidSeededSnapshot, and 1190
	// ErrInvalidSnapshotCorrection: both are ErrInvalidSnapshot. Never reuse
	// the codes.
	// ErrRecordMismatch: a stored record's key fields do not match the key it
	// is stored under, or a record does not join to its root, or records
	// disagree with each other. A state fault, which the audit and the
	// CheckRecordKeys invariant report and claims, rulings, resets, the tally
	// and genesis import return.
	ErrRecordMismatch = errors.Register(ModuleName, 1183, "record mismatch")
	// ErrApprovedRootMismatch: a distribution's summary and rewards roots do
	// not join to its round's approved root. Genesis validation refuses such
	// a distribution; the finalize pass does not finalize one, and reports it
	// with EventTypeFinalizationBlocked; a claim fails on it.
	ErrApprovedRootMismatch = errors.Register(ModuleName, 1184, "the distribution's roots don't match its approved root")
	// 1185 was ErrInvalidReason, for a message's reason: no message takes
	// one any more. Never reuse the code.
	// ErrInvalidText: a summary or resolution_summary holds a character the
	// text rule refuses: a control character other than line feed, or a
	// bidirectional embedding, override or isolate control. The message
	// names the field and the code point (types.ValidateText).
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
	// ErrUnsupportedAlgorithm: the running code does not define the
	// algorithm a summary names (D-192, D-194). A vote, and a claim on a
	// distribution whose approved summary names it, fail with it. An
	// approved, or finalized and not closed, distribution under it stops the
	// node from starting (ErrInvalidConfig, D-194). Renamed from
	// ErrUnsupportedAlgorithmVersion, with the same code (D-190).
	ErrUnsupportedAlgorithm = errors.Register(ModuleName, 1191, "algorithm not defined by the running code")
	// ErrLimitUnavailable: the network's limit rules failed, panicked, or
	// gave an answer the module cannot use (D-150). A vote, a claim and the
	// Allocations and Totals queries fail with it; a tally approves nothing and
	// tries again after approval.tally_interval, and a finalization waits and
	// tries again in a later block. The summary check's own failure is
	// ErrSummaryCheckUnavailable.
	ErrLimitUnavailable = errors.Register(ModuleName, 1192, "limits unavailable")

	// Emission to date (D-164 to D-166). ErrMintExceedsFinalized: a claim
	// would take the module's minted total past its finalized total.
	// ErrMintExceedsSchedule: past the schedule's emission from the earliest
	// type's start date through the day before the block's date.
	// ErrSupplyExceedsSchedule: the reward coin's total supply past the
	// schedule's total through that day. The check is always on (D-164).
	ErrMintExceedsFinalized  = errors.Register(ModuleName, 1193, "minted total would exceed the finalized total")
	ErrMintExceedsSchedule   = errors.Register(ModuleName, 1194, "minted total would exceed the schedule's emission")
	ErrSupplyExceedsSchedule = errors.Register(ModuleName, 1195, "supply would exceed the schedule's total")

	// ErrWrongTreeFormat: a vote's summary states an SDK Tree Format
	// version other than the date's version under the running code (D-173).
	// Renamed from ErrWrongFormatVersion, with the same code.
	ErrWrongTreeFormat = errors.Register(ModuleName, 1196, "tree format version is not the date's version")

	// Claims (D-180, D-181). ErrClaimIneligible: a claim includes a reward
	// that cannot be paid now (a held recipient or a refusal by the
	// network's claim check) with at least one of its reasons not in skip;
	// returned even if other rewards are already paid. ErrClaimAlreadyPaid:
	// a claim includes a reward already paid and claim.already_paid is not
	// in skip. The text gives how many rewards stopped the message and the
	// first ClaimErrorItems of them. Renamed from ErrRewardsIneligible and
	// ErrRewardsAlreadyPaid, with the same codes.
	ErrClaimIneligible  = errors.Register(ModuleName, 1197, "claim ineligible")
	ErrClaimAlreadyPaid = errors.Register(ModuleName, 1198, "claim already paid")

	// ErrAlgorithmNotFound: a query names an algorithm number the network's
	// code does not define, or a date no algorithm covers (D-192).
	ErrAlgorithmNotFound = errors.RegisterWithGRPCCode(ModuleName, 1199, grpccodes.NotFound, "algorithm not found")

	// Claims (Technical reference 7.7, 11). ErrNoClaims: a claim with no
	// item. ErrInvalidSkipReason: a claim's skip names a reason the network
	// does not have (claim.already_paid, or one its claim check lists), or
	// names one twice. ErrMaxSupplyExceeded: a claim
	// would take the reward coin's total supply above supply.max_supply
	// (D-189).
	ErrNoClaims          = errors.Register(ModuleName, 1200, "claim has no items")
	ErrInvalidSkipReason = errors.Register(ModuleName, 1201, "invalid skip reason")
	ErrMaxSupplyExceeded = errors.Register(ModuleName, 1202, "supply would exceed the maximum supply")

	// 1203 and 1204 were ErrNoWallets and ErrDuplicateWallet, of the wallet
	// holds the module no longer has (D-204). Never reuse the codes.

	// Challenges (Technical reference 7.3, 7.4, 11). ErrChallengeBondNotSet:
	// challenges.bond is not set, so no challenge can be filed.
	// ErrChallengePeriodNotExtendable: an extension of the challenge period
	// of a distribution that is not APPROVED, the only status with a
	// challenge period end.
	ErrChallengeBondNotSet          = errors.Register(ModuleName, 1205, "challenge bond not set")
	ErrChallengePeriodNotExtendable = errors.Register(ModuleName, 1206, "challenge period cannot be extended")

	// ErrInvalidAmount: a claim item's amount is below 1 or does not fit in
	// 256 bits (Technical reference 7.7). A reward of 0 gets no leaf.
	ErrInvalidAmount = errors.Register(ModuleName, 1207, "invalid amount")

	// ErrSummaryCheckFailed: the network's summary check gave a reason for a
	// vote's summary (D-198). The text names the reasons.
	ErrSummaryCheckFailed = errors.Register(ModuleName, 1208, "summary breaks the network's rules")

	// ErrInvalidResolution: a ruling's resolution_summary is longer than
	// limits.max_resolution_summary_bytes, not UTF-8 text or has no visible character,
	// or its resolution_uri is not ipfs:// and a valid CID or is longer
	// than limits.max_uri_bytes (D-126). A character the text rule refuses
	// fails with ErrInvalidText.
	ErrInvalidResolution = errors.Register(ModuleName, 1209, "invalid resolution")
	// ErrNotSupporter: a withdrawal of support by an account that does not
	// support the challenge (D-225).
	ErrNotSupporter = errors.Register(ModuleName, 1210, "account does not support the challenge")
	// ErrRecordsPruned: a query needs records of a distribution that have
	// been pruned, or partly pruned (Technical reference 8.6): its votes,
	// for Vote, Votes and VoteSummary. No query reads vote counters once
	// they can be pruned (VoteAllowance answers only while a distribution
	// is VOTING). It says
	// so from the distribution's pruning record alone, whether or not
	// pruning is on now. The text names the records and the block pruning
	// started. Older state, from before the distribution was finalized, is
	// on a node that keeps it.
	ErrRecordsPruned = errors.RegisterWithGRPCCode(ModuleName, 1211, grpccodes.NotFound, "records pruned")
	// ErrQueryDisabled: the ModuleAudit, DistributionAudit, TallyPreview or
	// ChallengeSupport query sent to a node that does not answer it (Technical reference 9). Each is
	// off unless the node's operator turns it on in the node's own app.toml;
	// the text names the option. Nothing is read first.
	ErrQueryDisabled = errors.Register(ModuleName, 1212, "query disabled on this node")
	// ErrPageTooLarge: a paged query asks for more entries a page than the
	// node allows, distro.queries.max-page-size in its app.toml (Technical
	// reference 9). The text gives the node's maximum. Nothing is read first,
	// and the answer is never cut short instead.
	ErrPageTooLarge = errors.Register(ModuleName, 1213, "page too large")

	// ErrWrongChallengeBond: a filing's bond is not exactly the network's
	// current challenges.bond, in denomination and amount, or is missing. The
	// text gives the current bond. Nothing is taken. Renamed from
	// ErrChallengeBondMismatch, with the same code.
	ErrWrongChallengeBond = errors.Register(ModuleName, 1214, "bond is not the network's challenge bond")
	// ErrChallengeDistributionMismatch: a message about a challenge names a
	// distribution type or date other than the challenged distribution's, or
	// no type. The handler checks it once the challenge is read, so the text
	// gives the challenge's own type and date, and a challenge that does not
	// exist is ErrChallengeNotFound whatever type the message names.
	ErrChallengeDistributionMismatch = errors.Register(ModuleName, 1215, "distribution is not the challenged one")

	// ErrSummaryCheckUnavailable: the network's summary check failed,
	// panicked, or gave a reason it does not list (D-150, D-198), so a vote
	// fails. A tally and a finalization handle it as they handle the limit
	// rules' failure, and their events name which of the two failed.
	ErrSummaryCheckUnavailable = errors.Register(ModuleName, 1216, "summary check unavailable")

	// ErrInvalidSnapshot: an upgrade or a genesis adds or corrects a
	// snapshot that is not valid (Technical reference 12.3). A seeded
	// snapshot (Keeper.SeedSnapshots, D-135) overlaps one already recorded,
	// leaves a gap, is for a date that has not ended, or has a height out of
	// order; or a correction (Keeper.CorrectSnapshot) breaks one of its
	// rules. A genesis whose snapshots have a gap or a height below 0 gives
	// it too. The text says which date and why. A type whose dates lack
	// snapshots when the state is set up is ErrInvalidConfig.
	ErrInvalidSnapshot = errors.Register(ModuleName, 1217, "invalid snapshot")
	// ErrClaimCheckUnavailable: the network's claim check returned an error,
	// or gave a reason its Reasons does not list, so a reward could not be
	// checked (D-179). The whole claim fails, whatever skip names, and
	// nothing is paid. The text names the item and gives the check's error
	// or the reason.
	ErrClaimCheckUnavailable = errors.Register(ModuleName, 1218, "claim check unavailable")
	// ErrDistributionNotApproved: a FinalizationPreview is asked for a
	// distribution that is not APPROVED. The text gives its status. Only an
	// APPROVED distribution is finalized; a finalized one has nothing left to
	// check.
	ErrDistributionNotApproved = errors.Register(ModuleName, 1219, "distribution not approved")
)
