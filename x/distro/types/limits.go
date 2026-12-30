package types

import (
	"errors"
	"fmt"
	"unicode/utf8"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"
)

// CheckAllocation checks a summary's reward_total against its distribution
// type's allocation for the date (D-197): at most the allocation, else
// ErrAllocationExceeded. The vote handler, the approving tally and
// finalization use it, each with the allocation read at that moment.
func CheckAllocation(total, allocation math.Int) error {
	if total.IsNil() {
		return ErrAllocationExceeded.Wrap("the reward total is unset")
	}
	if total.GT(allocation) {
		return ErrAllocationExceeded.Wrapf("reward total %s is over the distribution type's allocation %s", total, allocation)
	}
	return nil
}

// The two pieces of a network's code whose failure is a limit failure
// (D-150): finalization_blocked's limit_source, the metrics' source
// label, and the node's log.
const (
	// LimitSourceRules: the network's limit rules (LimitRules).
	LimitSourceRules = "limit_rules"
	// LimitSourceSummaryCheck: the network's summary check (SummaryCheck).
	LimitSourceSummaryCheck = "summary_check"
)

// The reasons a limit failure records (D-150).
const (
	// LimitReasonError: the network's code returned an error, or an answer
	// the module cannot use. The detail is the message.
	LimitReasonError = "error"
	// LimitReasonPanic: the network's code panicked. There is no detail, so
	// every node records the same bytes.
	LimitReasonPanic = "panic"
)

// LimitError is a failure of the network's limit rules or summary check
// (D-150). It wraps ErrLimitUnavailable, or ErrSummaryCheckUnavailable for
// the summary check, and carries what events record: which of the two
// failed, the reason and the detail.
type LimitError struct {
	// Source is LimitSourceRules or LimitSourceSummaryCheck.
	Source string
	// Reason is LimitReasonError or LimitReasonPanic.
	Reason string
	// Detail is the error's message, cut to MaxLimitDetailBytes, or empty.
	Detail string
	err    error
}

// MaxLimitDetailBytes bounds a limit failure's detail, which events and the
// vote's error carry: the network's own error message, or the module's
// message about its answer, which may quote values it supplied.
const MaxLimitDetailBytes = 256

// CutLimitDetail cuts s to at most MaxLimitDetailBytes, at the start of a
// UTF-8 character, so the cut never splits one.
func CutLimitDetail(s string) string {
	if len(s) <= MaxLimitDetailBytes {
		return s
	}
	n := MaxLimitDetailBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// NewLimitError returns the failure of source for reason and detail,
// wrapping ErrLimitUnavailable for the limit rules and
// ErrSummaryCheckUnavailable for the summary check. what says which date it
// was.
func NewLimitError(source, reason, detail, what string) *LimitError {
	base := ErrLimitUnavailable
	if source == LimitSourceSummaryCheck {
		base = ErrSummaryCheckUnavailable
	}
	var err error
	if reason == LimitReasonPanic {
		err = base.Wrapf("%s: the network's %s panicked", what, sourceName(source))
	} else {
		err = base.Wrapf("%s: the network's %s failed: %s", what, sourceName(source), detail)
	}
	return &LimitError{Source: source, Reason: reason, Detail: detail, err: err}
}

func sourceName(source string) string {
	if source == LimitSourceSummaryCheck {
		return "summary check"
	}
	return "limit rules"
}

func (e *LimitError) Error() string { return e.err.Error() }

func (e *LimitError) Unwrap() error { return e.err }

// AsLimitError returns err's LimitError, if it is one.
func AsLimitError(err error) (*LimitError, bool) {
	var le *LimitError
	if errors.As(err, &le) {
		return le, true
	}
	return nil, false
}

// GuardNetworkCode runs f, which calls the network's limit rules or summary
// check or a method of a value they returned, and reports whether it
// panicked. The panic value is dropped unread, since reading it could call
// the network's code again. With passOutOfGas, the SDK's out-of-gas and
// gas-overflow panics are passed on: on a transaction's path, or in a
// gas-limited query, such a panic is the transaction running out of the gas
// it paid for, and the SDK turns it into an out-of-gas result; recovering it
// would charge the message as if the network's code had failed. The block
// step's meter has no limit, so there such a panic can only come from the
// network's code itself, and it is recovered like any other.
func GuardNetworkCode(passOutOfGas bool, f func()) (panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			if passOutOfGas && isOutOfGas(r) {
				panic(r)
			}
			panicked = true
		}
	}()
	f()
	return false
}

// isOutOfGas reports whether a recovered panic value is the SDK's
// out-of-gas or gas-overflow panic.
func isOutOfGas(r any) bool {
	switch r.(type) {
	case storetypes.ErrorOutOfGas, storetypes.ErrorGasOverflow:
		return true
	}
	return false
}

// ReadDistributionTypeAllocation asks the rules for a distribution type's
// allocation for day (DistributionTypeAllocationForDay), under
// GuardNetworkCode. The keeper, its start-up checks and the network test
// helper all read it through here, so they agree. A failure is a
// *LimitError (source limit_rules): reason error with the message, also for
// an amount that is nil or negative, or panic with no detail. The amount
// returned is a copy.
func ReadDistributionTypeAllocation(rules LimitRules, distributionType string, day uint32, passOutOfGas bool) (math.Int, error) {
	return readAmount(fmt.Sprintf("the allocation of %q on %s", distributionType, DateFromDay(day)), passOutOfGas, func() (math.Int, error) {
		return rules.DistributionTypeAllocationForDay(distributionType, day)
	})
}

// ReadAllocationForDay asks the rules for day's allocation, every type
// together (AllocationForDay, D-165), as ReadDistributionTypeAllocation
// does.
func ReadAllocationForDay(rules LimitRules, day uint32, passOutOfGas bool) (math.Int, error) {
	return readAmount("the allocation for "+DateFromDay(day), passOutOfGas, func() (math.Int, error) {
		return rules.AllocationForDay(day)
	})
}

// ReadAllocationThroughDay asks the rules for the schedule's total through
// day (AllocationThroughDay, D-164, D-166), as
// ReadDistributionTypeAllocation does.
func ReadAllocationThroughDay(rules LimitRules, day uint32, passOutOfGas bool) (math.Int, error) {
	return readAmount("the allocation through "+DateFromDay(day), passOutOfGas, func() (math.Int, error) {
		return rules.AllocationThroughDay(day)
	})
}

// readAmount runs ask under GuardNetworkCode and checks its answer: an
// amount that is set and not negative. A math.Int cannot exceed 2^256 - 1,
// so no range check is needed; its precision is the network's own and is
// not checked (D-170). Only plain data leaves the guard: a copy of the
// amount, or the failure message cut to MaxLimitDetailBytes.
func readAmount(what string, passOutOfGas bool, ask func() (math.Int, error)) (math.Int, error) {
	var out math.Int
	var failure string
	panicked := GuardNetworkCode(passOutOfGas, func() {
		v, err := ask()
		switch {
		case err != nil:
			failure = CutLimitDetail(err.Error())
		case v.IsNil() || v.IsNegative():
			failure = "the amount must be set and at least 0"
		default:
			out = math.NewIntFromBigInt(v.BigInt())
		}
	})
	switch {
	case panicked:
		return math.Int{}, NewLimitError(LimitSourceRules, LimitReasonPanic, "", what)
	case failure != "":
		return math.Int{}, NewLimitError(LimitSourceRules, LimitReasonError, failure, what)
	}
	return out, nil
}

// SummaryCheckReasons is the set of reasons a network's summary check
// lists, read once when the keeper is built (NewSummaryCheckReasons).
type SummaryCheckReasons map[string]struct{}

// NewSummaryCheckReasons reads check's reasons and checks them
// (ValidateSummaryCheckReasons). A nil check is ErrInvalidConfig: every
// network supplies one, NoSummaryCheck if it has no rules (D-198).
func NewSummaryCheckReasons(check SummaryCheck) (SummaryCheckReasons, error) {
	if check == nil {
		return nil, ErrInvalidConfig.Wrap("no summary check is given: a network with no rules of its own passes types.NoSummaryCheck{}")
	}
	listed := check.Reasons()
	if err := ValidateSummaryCheckReasons(listed); err != nil {
		return nil, err
	}
	out := make(SummaryCheckReasons, len(listed))
	for _, r := range listed {
		out[r] = struct{}{}
	}
	return out, nil
}

// RunSummaryCheck asks the network's summary check about a summary (D-198),
// under GuardNetworkCode. The check is given a copy of the summary
// (CloneSummary), so it cannot change the caller's. It returns the reasons
// the check gives, none when the summary passes, or a *LimitError (source
// summary_check) when the check fails: it returned an error (reason error,
// with the message), panicked (reason panic), or gave a reason that listed
// does not hold or the same reason twice (reason error). The answer is
// bounded: a valid one holds each listed reason at most once, so no more
// than len(listed) reasons are copied out, and a longer one is a failure.
func RunSummaryCheck(check SummaryCheck, listed SummaryCheckReasons, distributionType string, day uint32, summary DistributionSummary,
	passOutOfGas bool,
) ([]string, error) {
	var out []string
	var failure string
	in := CloneSummary(summary)
	panicked := GuardNetworkCode(passOutOfGas, func() {
		reasons, err := check.CheckSummary(distributionType, day, in)
		if err != nil {
			failure = CutLimitDetail(err.Error())
			return
		}
		if len(reasons) == 0 {
			return
		}
		got := make([]string, 0, min(len(reasons), len(listed)))
		seen := make(map[string]struct{}, cap(got))
		for _, r := range reasons {
			if _, ok := listed[r]; !ok {
				failure = CutLimitDetail(fmt.Sprintf("it gave the reason %q, which it does not list", CutLimitDetail(r)))
				return
			}
			if _, dup := seen[r]; dup {
				failure = CutLimitDetail(fmt.Sprintf("it gave the reason %q twice", r))
				return
			}
			seen[r] = struct{}{}
			got = append(got, r)
		}
		out = got
	})
	what := fmt.Sprintf("the summary check of %q on %s", distributionType, DateFromDay(day))
	switch {
	case panicked:
		return nil, NewLimitError(LimitSourceSummaryCheck, LimitReasonPanic, "", what)
	case failure != "":
		return nil, NewLimitError(LimitSourceSummaryCheck, LimitReasonError, failure, what)
	}
	return out, nil
}

// CloneSummary returns a deep copy of s: its reward-type totals in a new
// slice, and every amount a new value.
func CloneSummary(s DistributionSummary) DistributionSummary {
	out := s
	out.RewardTotal = cloneInt(s.RewardTotal)
	if s.RewardTypeTotals != nil {
		out.RewardTypeTotals = make([]RewardTypeAmount, len(s.RewardTypeTotals))
		for i, t := range s.RewardTypeTotals {
			out.RewardTypeTotals[i] = RewardTypeAmount{RewardType: t.RewardType, Amount: cloneInt(t.Amount)}
		}
	}
	return out
}

// cloneInt copies an amount, keeping an unset one unset.
func cloneInt(i math.Int) math.Int {
	if i.IsNil() {
		return math.Int{}
	}
	return math.NewIntFromBigInt(i.BigInt())
}
