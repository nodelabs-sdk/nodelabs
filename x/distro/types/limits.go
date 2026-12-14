package types

import (
	"errors"
	"strings"
	"unicode/utf8"

	"cosmossdk.io/math"
)

// Limits are a date's emission limits as the module reads them from the
// network's code (D-148): the maximum and each reward-type group's amount,
// for the algorithm version in effect for the date (D-149). They are never
// stored; approval and finalization record the ones they used in their
// events.
type Limits struct {
	// AlgorithmVersion is the version in effect for the date, which the
	// rules were asked for.
	AlgorithmVersion uint32
	// Allocation is the maximum, in base units.
	Allocation math.Int
	// RewardTypeLimits are the reward-type groups within it, with their
	// amounts, floor(allocation x share) to a whole base unit, with no
	// truncation to a precision (D-170).
	RewardTypeLimits []RewardTypeLimitAmount
}

// CheckWithinLimits checks a summary's total against the allocation and the
// totals each reward-type group names against the group's amount
// (ErrAllocationExceeded). The vote handler, the approving tally and
// finalization use it, each with the limits read at that moment.
func CheckWithinLimits(total math.Int, totals []RewardTypeAmount, l Limits) error {
	if total.IsNil() {
		return ErrAllocationExceeded.Wrap("the reward total is unset")
	}
	if total.GT(l.Allocation) {
		return ErrAllocationExceeded.Wrapf("reward total %s is over the allocation %s", total, l.Allocation)
	}
	byType := make(map[string]math.Int, len(totals))
	for _, t := range totals {
		byType[t.RewardType] = t.Amount
	}
	for _, g := range l.RewardTypeLimits {
		in := make([]RewardTypeAmount, 0, len(g.RewardTypes))
		for _, id := range g.RewardTypes {
			if a, ok := byType[id]; ok {
				in = append(in, RewardTypeAmount{RewardType: id, Amount: a})
			}
		}
		if s := SumTotals(in); s.Cmp(g.Amount.BigInt()) > 0 {
			return ErrAllocationExceeded.Wrapf("reward-type limit %q: totals %s are over its amount %s", g.Id, s, g.Amount)
		}
	}
	return nil
}

// RewardTypeLimitsString is the reward-type groups as events show them:
// id:amount, separated by ";", in the rules' order. Empty when there are
// none.
func (l Limits) RewardTypeLimitsString() string {
	parts := make([]string, len(l.RewardTypeLimits))
	for i, g := range l.RewardTypeLimits {
		parts[i] = g.Id + ":" + g.Amount.String()
	}
	return strings.Join(parts, ";")
}

// The reasons a date's limits could not be read (D-150), on
// EventLimitUnavailable, EventFinalizationBlocked and the
// SupportedAlgorithmVersions query.
const (
	// LimitReasonUnsupportedVersion: the rules returned
	// ErrUnsupportedAlgorithmVersion. The detail is the version number.
	LimitReasonUnsupportedVersion = "unsupported_version"
	// LimitReasonError: the rules returned another error, or an answer the
	// module cannot use. The detail is the message.
	LimitReasonError = "error"
	// LimitReasonPanic: the rules panicked. There is no detail, so every
	// node records the same bytes.
	LimitReasonPanic = "panic"
)

// LimitError is a failure to read a date's limits (D-150). It wraps
// ErrUnsupportedAlgorithmVersion or ErrLimitUnavailable, so errors.Is tells
// them apart, and carries the reason and detail events record.
type LimitError struct {
	// Reason is one of LimitReasonUnsupportedVersion, LimitReasonError and
	// LimitReasonPanic.
	Reason string
	// Detail is the version number, the error's message, or empty.
	Detail string
	err    error
}

// MaxLimitDetailBytes bounds a limit failure's detail, which events and the
// vote's error carry: the rules' own error message, or the module's message
// about their answer, which may quote ids they supplied.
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

// NewLimitError returns the failure for reason and detail. An unsupported
// version wraps ErrUnsupportedAlgorithmVersion; anything else wraps
// ErrLimitUnavailable. what says which date it was.
func NewLimitError(reason, detail, what string) *LimitError {
	var err error
	switch reason {
	case LimitReasonUnsupportedVersion:
		err = ErrUnsupportedAlgorithmVersion.Wrapf("%s: the limit rules do not support algorithm version %s", what, detail)
	case LimitReasonPanic:
		err = ErrLimitUnavailable.Wrapf("%s: the limit rules panicked", what)
	default:
		err = ErrLimitUnavailable.Wrapf("%s: %s", what, detail)
	}
	return &LimitError{Reason: reason, Detail: detail, err: err}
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
