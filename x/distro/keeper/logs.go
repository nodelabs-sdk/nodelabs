package keeper

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	sdkmath "cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The node's log (Metrics reference 4). A block step writes one line, as an
// error, when a distribution is blocked (a tally that gives a blocked
// reason, finalization_blocked, closing_blocked) and when a stored record
// that is missing or wrong makes it skip a step. Nothing about these lines
// is written to the chain, and none affects a block: each is written with
// the module's logger from values the step already holds, with no store
// read of its own, and a logger never returns an error. The fields are
// key/value pairs, so an operator can search for them; their order is
// fixed. The metrics count the same events, so an operator can alert on
// them and then read the log.
const (
	// LogDistributionBlocked is the message of the line a tally, a
	// finalization or a closing writes when the distribution is blocked,
	// with step, distribution_type, date, round, reasons (every reason, each
	// once, in the order of the checks, separated by commas) and detail
	// (what explains them).
	LogDistributionBlocked = "distribution blocked"
	// LogRecordMismatch is the message of the line a block step writes when
	// a stored record that is missing or wrong makes it skip a step, with
	// step, distribution_type, date, round, record (its kind), key and
	// fields (the fields that are wrong, or missing or already_exists).
	LogRecordMismatch = "record mismatch"
)

// The steps a line in the node's log names.
const (
	LogStepCreation     = "creation"
	LogStepOpening      = "opening"
	LogStepTally        = "tally"
	LogStepFinalization = "finalization"
	LogStepClosing      = "closing"
	LogStepPruning      = "pruning"
)

// What a recordFault gives in place of fields when the record itself is the
// problem.
const (
	faultMissing       = "missing"
	faultAlreadyExists = "already_exists"
)

// logRecordMismatch writes the line for a step skipped because of a stored
// record (LogRecordMismatch). d is the distribution that was skipped, or
// whose tally skipped a vote; f names the record, its key and the fields
// that are wrong, so it says which record is at fault when that is another
// date's. It counts the record under distro_record_mismatch.
func (k Keeper) logRecordMismatch(ctx context.Context, step string, d types.Distribution, f recordFault) {
	k.logRecordFault(step, d, f)
	recordRecordMismatch(ctx, d.DistributionType, f.record)
}

// logRecordFault writes the LogRecordMismatch line, and counts nothing.
func (k Keeper) logRecordFault(step string, d types.Distribution, f recordFault) {
	k.logger.Error(LogRecordMismatch, "step", step, "distribution_type", d.DistributionType, "date", types.DateFromDay(d.Day),
		"round", d.Round, "record", f.record, "key", f.key, "fields", f.fields)
}

// logBlocked writes the line for a blocked distribution
// (LogDistributionBlocked): its reasons, each once in the order of the
// checks, and the detail that explains them, each part separated by "; ".
func (k Keeper) logBlocked(step string, d types.Distribution, reasons []string, detail string) {
	k.logger.Error(LogDistributionBlocked, "step", step, "distribution_type", d.DistributionType, "date", types.DateFromDay(d.Day),
		"round", d.Round, "reasons", strings.Join(reasons, ","), "detail", detail)
}

// detail is a recordFault in words, for a blocked distribution's
// detail: the record, its key and what is wrong with it.
func (f recordFault) detail() string {
	return fmt.Sprintf("%s %s: %s", f.record, f.key, f.fields)
}

// limitFaultDetail is a failure of the network's limit rules or summary
// check in words: which of the two failed, and its error's message, or that
// it panicked. what says what was being read, or is empty.
func limitFaultDetail(le *types.LimitError, what string) string {
	who := "the network's limit rules"
	if le.Source == types.LimitSourceSummaryCheck {
		who = "the network's summary check"
	}
	if what != "" {
		who += " (" + what + ")"
	}
	if le.Reason == types.LimitReasonPanic {
		return who + " panicked"
	}
	return who + " failed: " + le.Detail
}

// coinText is an amount with the chain's reward denomination, as a detail
// gives it, or "unset".
func (k Keeper) coinText(a sdkmath.Int) string {
	if a.IsNil() {
		return "unset"
	}
	return a.String() + k.config.RewardDenom
}

// bigCoinText is a sum worked out in big.Int with the chain's reward
// denomination, as a detail gives it.
func (k Keeper) bigCoinText(a *big.Int) string {
	return a.String() + k.config.RewardDenom
}

// coinTextOf is an amount already in text with the chain's reward
// denomination, or "unset" for "".
func (k Keeper) coinTextOf(a string) string {
	if a == "" {
		return "unset"
	}
	return a + k.config.RewardDenom
}

// joinDetails joins a blocked distribution's details for its line.
func joinDetails(parts []string) string { return strings.Join(parts, "; ") }
