package keeper

import (
	"context"
	"math/big"
	"slices"
	"strconv"
	"time"

	errorsmod "cosmossdk.io/errors"
	sdkmath "cosmossdk.io/math"

	"github.com/hashicorp/go-metrics"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Metrics. The module records them through the Cosmos SDK's telemetry
// package; a node serves them at /metrics?format=prometheus when telemetry is
// on in app.toml. Each name below is the second part of its key, after the
// module name, so Prometheus shows it as distro_<name>. The README's Metrics
// section lists every metric with its type and labels.
//
// A metric never changes the outcome of anything: it is recorded once the
// result is known, from values the code already holds, and it never reads or
// writes a store, uses gas, returns an error or panics. Everything is
// recorded only while telemetry is on and the context is a block's execution
// (sdk.ExecModeFinalize), so gas simulation, CheckTx and queries record
// nothing. The labels take values from fixed sets only: message names,
// results, error codespaces and codes, distribution type IDs, statuses,
// reasons and outcomes defined in code, never an address, a date, a height,
// a root, an ID or an amount.
const (
	// MetricMsg counts the module's messages by handler and result.
	MetricMsg = "msg"
	// MetricMsgDuration times the module's message handlers.
	MetricMsgDuration = "msg_duration"

	// The block step's gauges, per distribution type, set in every block.
	MetricLastFinalizedDay = "last_finalized_day"
	MetricDaysBehind       = "days_behind"
	MetricTypePaused       = "type_paused"
	MetricFirstOpenStatus  = "first_open_status"
	MetricFirstOpenRound   = "first_open_round"
	MetricFirstOpenBlocked = "first_open_finalization_blocked"

	// State changes.
	MetricDistributionCreated   = "distribution_created"
	MetricDistributionOpened    = "distribution_opened"
	MetricTallyRun              = "tally_run"
	MetricDistributionFinalized = "distribution_finalized"
	MetricDistributionClosed    = "distribution_closed"
	MetricDistributionStale     = "distribution_stale"
	MetricDistributionReset     = "distribution_reset"
	MetricSnapshotRecorded      = "snapshot_recorded"
	MetricPruned                = "pruned"

	// Failures the module logs or reports and carries on from.
	MetricStartupLimitRulesFailed = "startup_limit_rules_failed"
	MetricStartupLicenseType      = "startup_license_type_missing"
	MetricLimitUnavailable        = "limit_unavailable"
	MetricSummaryCheckRefused     = "summary_check_refused"
	MetricFinalizationBlocked     = "finalization_blocked"
	MetricClosingBlocked          = "closing_blocked"
	MetricClaimChunksKept         = "claim_chunks_kept"
	MetricRecordMismatch          = "record_mismatch"

	// Messages beyond MetricMsg.
	MetricVoteAccepted         = "vote_accepted"
	MetricVoteSnapshotMismatch = "vote_snapshot_mismatch"
	MetricClaimRewardsPaid     = "claim_rewards_paid"
	MetricClaimAmountPaid      = "claim_amount_paid"
	MetricClaimRewardsSkipped  = "claim_rewards_skipped"
	MetricChallengeFiled       = "challenge_filed"
	MetricChallengeResolved    = "challenge_resolved"
	MetricChallengeBondSlashed = "challenge_bond_slashed"
)

// Label keys.
const (
	LabelMsg              = "msg"
	LabelResult           = "result"
	LabelCodespace        = "codespace"
	LabelCode             = "code"
	LabelDistributionType = "distribution_type"
	LabelStatus           = "status"
	LabelReason           = "reason"
	LabelStage            = "stage"
	LabelSource           = "source"
	LabelRecord           = "record"
	LabelOutcome          = "outcome"
	LabelLicenseType      = "license_type"
)

// Values of LabelResult on MetricMsg: the handler returned no error, returned
// one, or panicked (an out-of-gas panic is the usual cause; baseapp turns it
// into the transaction's error).
const (
	ResultOK    = "ok"
	ResultError = "error"
	ResultPanic = "panic"
)

// Values of LabelResult on MetricTallyRun: approved, no_root, or the first
// of the tally's blocked reasons under its metric name, in the order of
// tallyMetricResults.
const (
	TallyApproved = "approved"
	TallyNoRoot   = "no_root"
)

// The metric names of a tally's blocked reasons, the values of LabelResult
// on MetricTallyRun, in the order the first that applies is chosen. The
// metrics keep the names the reasons had before the reasons were renamed,
// until the metrics are reviewed: a network's own reasons all count as
// summary_check, and both unavailable reasons as limits_unavailable.
const (
	TallyResultVoterGroupsInvalid    = "voter_groups_invalid"
	TallyResultCandidateRootMismatch = types.TallyCandidateRootMismatch
	TallyResultSnapshotMismatch      = "snapshot_mismatch"
	TallyResultTreeFormatMismatch    = "tree_format_mismatch"
	TallyResultAlgorithmMismatch     = "algorithm_mismatch"
	TallyResultOverAllocation        = "over_allocation"
	TallyResultSummaryCheck          = "summary_check"
	TallyResultLimitsUnavailable     = "limits_unavailable"
)

var tallyMetricResults = []string{
	TallyResultVoterGroupsInvalid, TallyResultCandidateRootMismatch, TallyResultSnapshotMismatch, TallyResultTreeFormatMismatch,
	TallyResultAlgorithmMismatch, TallyResultOverAllocation, TallyResultSummaryCheck, TallyResultLimitsUnavailable,
}

// tallyMetricResult is a tally's blocked reason under its metric name.
func tallyMetricResult(reason string) string {
	switch reason {
	case types.TallyInvalidVoterGroups:
		return TallyResultVoterGroupsInvalid
	case types.TallyCandidateRootMismatch:
		return TallyResultCandidateRootMismatch
	case types.TallyWrongSnapshotHeight:
		return TallyResultSnapshotMismatch
	case types.TallyWrongTreeFormat:
		return TallyResultTreeFormatMismatch
	case types.TallyWrongAlgorithm:
		return TallyResultAlgorithmMismatch
	case types.TallyAllocationExceeded:
		return TallyResultOverAllocation
	case types.TallyLimitUnavailable, types.TallySummaryCheckUnavailable:
		return TallyResultLimitsUnavailable
	}
	return TallyResultSummaryCheck
}

// The values of LabelReason on MetricFinalizationBlocked: one for each check
// at finalization, under the name its reason had before the reasons were
// renamed and some merged into record_mismatch, until the metrics are
// reviewed. A date is counted once under each check that failed.
const (
	FinalizationCheckRecordMismatch            = types.BlockedRecordMismatch
	FinalizationCheckRoundRecord               = "round_record"
	FinalizationCheckApprovedRootMismatch      = types.BlockedApprovedRootMismatch
	FinalizationCheckAlgorithmMismatch         = "algorithm_mismatch"
	FinalizationCheckAllocationExceeded        = types.BlockedAllocationExceeded
	FinalizationCheckSummaryCheck              = "summary_check"
	FinalizationCheckLimitUnavailable          = "limit_unavailable"
	FinalizationCheckScheduledEmissionExceeded = "scheduled_emission_exceeded"
	FinalizationCheckScheduleUnavailable       = "schedule_unavailable"
	FinalizationCheckFinalizedTotalOverflow    = types.BlockedFinalizedTotalOverflow
	FinalizationCheckOpenChallengeMismatch     = "open_challenge_mismatch"
	FinalizationCheckClaimsAlreadyRecorded     = "claims_already_recorded"
)

// The values of LabelReason on MetricClosingBlocked: one for each of the
// six closing checks, under the name its reason had before four of them
// were merged into record_mismatch, until the metrics are reviewed.
const (
	ClosingCheckNotFinalized         = "not_finalized"
	ClosingCheckClaimsRecordMissing  = "claims_record_missing"
	ClosingCheckApprovedRootMismatch = types.ClosingApprovedRootMismatch
	ClosingCheckClaimedCountMismatch = "claimed_count_mismatch"
	ClosingCheckClaimChunksMismatch  = "claim_chunks_mismatch"
	ClosingCheckClaimedTotalMismatch = types.ClosingClaimedTotalMismatch
)

// Values of LabelStage on MetricSummaryCheckRefused and MetricLimitUnavailable.
const (
	StageVote         = "vote"
	StageTally        = "tally"
	StageFinalization = "finalization"
)

// Values of LabelRecord on MetricPruned.
const (
	PrunedVote        = "vote"
	PrunedVoteCounter = "vote_counter"
	PrunedClaimChunk  = "claim_chunk"
)

// Values of LabelReason on MetricStartupLicenseType.
const (
	LicenseTypeMissing    = "missing"
	LicenseTypeReadFailed = "read_failed"
)

// FirstOpenNone is MetricFirstOpenStatus's status when a type has no date
// after its last finalized one.
const FirstOpenNone = "NONE"

// firstOpenStatuses are the statuses MetricFirstOpenStatus reports: those a
// date after a type's last finalized date can have, and FirstOpenNone. The
// one that holds is set to 1, the others to 0.
var firstOpenStatuses = []types.DistributionStatus{types.StatusWaiting, types.StatusVoting, types.StatusApproved, types.StatusStale}

// metricsOn reports whether ctx is a block's execution with telemetry on:
// the only time the module records anything. It never panics, whatever ctx
// is.
func metricsOn(ctx context.Context) bool {
	if !telemetry.IsTelemetryEnabled() || ctx == nil {
		return false
	}
	sdkCtx, ok := ctx.(sdk.Context)
	if !ok {
		sdkCtx, ok = ctx.Value(sdk.SdkContextKey).(sdk.Context)
	}
	return ok && sdkCtx.ExecMode() == sdk.ExecModeFinalize
}

func metricKey(name string) []string { return []string{types.ModuleName, name} }

func count(name string, val float32, labels ...metrics.Label) {
	telemetry.IncrCounterWithLabels(metricKey(name), val, labels)
}

func gauge(name string, val float32, labels ...metrics.Label) {
	telemetry.SetGaugeWithLabels(metricKey(name), val, labels)
}

func label(name, value string) metrics.Label { return telemetry.NewLabel(name, value) }

func typeLabel(typ string) metrics.Label { return label(LabelDistributionType, typ) }

// amountValue is an amount in base units as a metric's float32: approximate,
// for trends. +Inf for one beyond float32's range.
func amountValue(x *big.Int) float32 {
	if x == nil {
		return 0
	}
	f, _ := new(big.Float).SetInt(x).Float32()
	return f
}

func intValue(x sdkmath.Int) float32 {
	if x.IsNil() {
		return 0
	}
	return amountValue(x.BigInt())
}

func boolValue(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// trackMsg is how every handler of the module's Msg service is measured. A
// handler names its results and defers what trackMsg returns:
//
//	defer trackMsg(ctx, "Vote", &resp, &rerr)()
//
// When the handler returns, it counts the message in MetricMsg, with
// ResultOK, ResultError (with the error's codespace and code) or ResultPanic
// (no response and no error: the handler panicked), and records the time it
// took in MetricMsgDuration. It reads only the handler's results.
func trackMsg[R any](ctx context.Context, name string, resp **R, rerr *error) func() {
	if !metricsOn(ctx) {
		return func() {}
	}
	start := time.Now()
	return func() { recordMsg(name, start, *resp != nil, *rerr) }
}

func recordMsg(name string, start time.Time, answered bool, err error) {
	result, codespace, code := ResultOK, "", "0"
	switch {
	case err != nil:
		var c uint32
		codespace, c, _ = errorsmod.ABCIInfo(err, false)
		result, code = ResultError, strconv.FormatUint(uint64(c), 10)
	case !answered:
		result = ResultPanic
	}
	count(MetricMsg, 1, label(LabelMsg, name), label(LabelResult, result), label(LabelCodespace, codespace), label(LabelCode, code))
	// The telemetry package has no timing with labels of the caller's; this
	// is go-metrics' own, so the node's global labels are not added to it.
	metrics.MeasureSinceWithLabels(metricKey(MetricMsgDuration), start.UTC(), []metrics.Label{label(LabelMsg, name)})
}

// recordBeginBlock records the block step's time as the SDK's own modules
// do: begin_blocker{module="distro"}. Deferred with telemetry.Now().
func recordBeginBlock(ctx context.Context, start time.Time) {
	if metricsOn(ctx) {
		telemetry.ModuleMeasureSince(types.ModuleName, start, telemetry.MetricKeyBeginBlocker)
	}
}

// recordEndBlock records the end-of-block step's time as the SDK's own
// modules do: end_blocker{module="distro"}. Deferred with telemetry.Now().
func recordEndBlock(ctx context.Context, start time.Time) {
	if metricsOn(ctx) {
		telemetry.ModuleMeasureSince(types.ModuleName, start, telemetry.MetricKeyEndBlocker)
	}
}

// recordTypeGauges sets a type's gauges at the end of its walk, from what the
// walk holds: the type record as it leaves it, and the type's first date
// not finalized if the walk read it. It reads nothing.
func (k Keeper) recordTypeGauges(ctx context.Context, s types.DistributionType, dates *typeDates, finalized int) {
	if !metricsOn(ctx) {
		return
	}
	typ := typeLabel(s.Id)
	gauge(MetricLastFinalizedDay, float32(s.LastFinalizedDay), typ)
	behind := int64(0)
	if t, ok := k.defs.Get(s.Id); ok {
		if y := lastEndedDay(ctx); y >= 0 {
			last := int64(y)
			if y <= int64(^uint32(0)) {
				last = int64(types.LastDayThrough(t, uint32(y)))
			}
			behind = max(last-int64(s.LastFinalizedDay), 0)
		}
	}
	gauge(MetricDaysBehind, float32(behind), typ)
	gauge(MetricTypePaused, boolValue(s.Pause != nil), typ)

	var first *types.Distribution
	if finalized >= 0 && finalized < len(dates.dists) {
		first = dates.dists[finalized]
	}
	for _, st := range firstOpenStatuses {
		gauge(MetricFirstOpenStatus, boolValue(first != nil && first.Status == st), typ, label(LabelStatus, st.ShortName()))
	}
	gauge(MetricFirstOpenStatus, boolValue(first == nil), typ, label(LabelStatus, FirstOpenNone))
	var round float32
	var blocked bool
	if first != nil {
		round, blocked = float32(first.Round), first.FinalizationBlocked
	}
	gauge(MetricFirstOpenRound, round, typ)
	gauge(MetricFirstOpenBlocked, boolValue(blocked), typ)
}

// countType adds val to a counter whose only label is the distribution type.
func countType(ctx context.Context, name, typ string, val float32) {
	if metricsOn(ctx) {
		count(name, val, typeLabel(typ))
	}
}

func recordSnapshots(ctx context.Context, n int) {
	if metricsOn(ctx) && n > 0 {
		count(MetricSnapshotRecorded, float32(n))
	}
}

func recordPruned(ctx context.Context, typ, record string, n int) {
	if metricsOn(ctx) && n > 0 {
		count(MetricPruned, float32(n), typeLabel(typ), label(LabelRecord, record))
	}
}

// tallyOutcome is MetricTallyRun's result for a tally: approved; or the
// first of its blocked reasons, under their metric names, in the order of
// tallyMetricResults, whatever order the tally lists them in, so
// voter_groups_invalid when the groups break the voter-group rule; or
// no_root when no root has enough support yet.
func tallyOutcome(res tallyResult) string {
	t := res.tally
	if t.Approved {
		return TallyApproved
	}
	first := len(tallyMetricResults)
	for _, r := range t.BlockedReasons {
		if i := slices.Index(tallyMetricResults, tallyMetricResult(r)); i < first {
			first = i
		}
	}
	if first < len(tallyMetricResults) {
		return tallyMetricResults[first]
	}
	return TallyNoRoot
}

func recordTally(ctx context.Context, typ string, res tallyResult) {
	if !metricsOn(ctx) {
		return
	}
	count(MetricTallyRun, 1, typeLabel(typ), label(LabelResult, tallyOutcome(res)))
	recordSummaryRefused(ctx, typ, StageTally, res.summaryReasons)
	fault := res.rulesFault
	if fault == nil {
		fault = res.summaryFault
	}
	recordLimitUnavailable(ctx, typ, StageTally, fault)
}

// recordSummaryRefused counts each reason the network's summary check gave;
// the reasons are those the check lists (RunSummaryCheck refuses any other).
func recordSummaryRefused(ctx context.Context, typ, stage string, reasons []string) {
	if !metricsOn(ctx) {
		return
	}
	for _, r := range reasons {
		count(MetricSummaryCheckRefused, 1, typeLabel(typ), label(LabelStage, stage), label(LabelReason, r))
	}
}

// recordLimitUnavailable counts a failure of the network's limit rules or
// summary check: source limit_rules or summary_check, reason error or panic.
// A tally counts one failure, the limit rules' when both fail.
func recordLimitUnavailable(ctx context.Context, typ, stage string, le *types.LimitError) {
	if le == nil || !metricsOn(ctx) {
		return
	}
	count(MetricLimitUnavailable, 1, typeLabel(typ), label(LabelStage, stage), label(LabelSource, le.Source), label(LabelReason, le.Reason))
}

// recordFinalizationBlocked counts a date's first blocking, once per failed
// check (the FinalizationCheck* names), with the failures behind it.
func recordFinalizationBlocked(ctx context.Context, typ string, failed failedChecks, own finalizationCheck, sched scheduleCheck) {
	if !metricsOn(ctx) {
		return
	}
	for _, c := range failed {
		// A check that gives several reasons is counted once, under its
		// first.
		if c.metric != "" {
			count(MetricFinalizationBlocked, 1, typeLabel(typ), label(LabelReason, c.metric))
		}
	}
	recordSummaryRefused(ctx, typ, StageFinalization, own.summaryReasons)
	recordLimitUnavailable(ctx, typ, StageFinalization, own.fault)
	recordLimitUnavailable(ctx, typ, StageFinalization, sched.fault)
}

// recordClosingBlocked counts a date the end-of-block step could not close,
// once per failed check (the ClosingCheck* names).
func recordClosingBlocked(ctx context.Context, typ string, failed failedChecks) {
	if !metricsOn(ctx) {
		return
	}
	for _, c := range failed {
		count(MetricClosingBlocked, 1, typeLabel(typ), label(LabelReason, c.metric))
	}
}

func recordRecordMismatch(ctx context.Context, typ, record string) {
	if metricsOn(ctx) {
		count(MetricRecordMismatch, 1, typeLabel(typ), label(LabelRecord, record))
	}
}

func recordStartupLimitRules(ctx context.Context, typ string, le *types.LimitError) {
	if metricsOn(ctx) {
		count(MetricStartupLimitRulesFailed, 1, typeLabel(typ), label(LabelReason, le.Reason))
	}
}

func recordStartupLicenseType(ctx context.Context, licenseType, reason string) {
	if metricsOn(ctx) {
		count(MetricStartupLicenseType, 1, label(LabelLicenseType, licenseType), label(LabelReason, reason))
	}
}

func recordVote(ctx context.Context, typ string, snapshotMismatch bool) {
	if !metricsOn(ctx) {
		return
	}
	count(MetricVoteAccepted, 1, typeLabel(typ))
	if snapshotMismatch {
		count(MetricVoteSnapshotMismatch, 1, typeLabel(typ))
	}
}

// recordClaim counts a paid claim from its plan: per distribution type the
// rewards paid and their amount, and the rewards skipped by reason (a reward
// skipped for two reasons counts under each). Dates close in the
// end-of-block step, which counts them.
func recordClaim(ctx context.Context, plan *claimPlan) {
	if !metricsOn(ctx) {
		return
	}
	for _, g := range plan.groups {
		if g.paid == 0 {
			continue
		}
		typ := typeLabel(g.key.K1())
		count(MetricClaimRewardsPaid, float32(g.paid), typ)
		count(MetricClaimAmountPaid, amountValue(g.total), typ)
	}
	for _, e := range plan.skipped {
		for _, r := range e.reasons {
			count(MetricClaimRewardsSkipped, 1, typeLabel(e.item.DistributionType), label(LabelReason, r))
		}
	}
}

// recordRuling counts a challenge's ruling: its outcome, the part of the
// bond slashed, and the dates an uphold made stale, all of the challenge's
// distribution type.
func recordRuling(ctx context.Context, typ, outcome string, slashed sdk.Coin, stale int) {
	if !metricsOn(ctx) {
		return
	}
	count(MetricChallengeResolved, 1, typeLabel(typ), label(LabelOutcome, outcome))
	if slashed.IsPositive() {
		count(MetricChallengeBondSlashed, intValue(slashed.Amount), typeLabel(typ))
	}
	if stale > 0 {
		count(MetricDistributionStale, float32(stale), typeLabel(typ))
	}
}
