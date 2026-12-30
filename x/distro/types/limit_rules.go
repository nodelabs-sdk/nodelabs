package types

import (
	"regexp"

	"cosmossdk.io/math"
)

// LimitRules is a network's emission schedule and limit rules, written in
// its own code and given to the keeper when the app is built (D-61, D-199).
// The module provides no schedule and no limit rules of its own, and stores
// no limit. It limits only two things (D-197): each distribution's
// reward_total to its distribution type's allocation for the date, and a
// date's distributions together to the date's schedule (D-165). Any limit
// within a distribution type is the network's own, in its summary check
// (SummaryCheck, D-198).
//
// The module asks for a date's limits each time it checks them: when a vote
// is cast, at the tally that would approve a root, and at finalization
// (D-148). A software upgrade that changes the rules therefore changes the
// limits of every date not yet finalized. After finalization the approved
// total is the only limit on a distribution's claims; the schedule bounds
// what the module mints in all (D-164 to D-166).
//
// The methods take only the day, and the distribution type where it
// applies: no context, so they cannot read chain state, and no algorithm. A
// network that ties its limits to an algorithm looks the algorithm up from
// the day with AlgorithmForDay over its own algorithms. Amounts are in base
// units of the reward coin, already truncated to the network's precision:
// the module never truncates a reward amount, and records and checks no
// precision (D-170).
//
// The module calls them under a recover (D-150): an error, a panic, or an
// answer it cannot use (an amount that is nil or negative) fails the check
// with ErrLimitUnavailable without halting the chain. A vote fails, and a
// tally or a finalization waits and tries again in a later block. Code that
// never returns or exhausts memory cannot be guarded, so the rules must be
// simple arithmetic.
//
// When the module's state is first set up (InitGenesis, and so
// ReplaceEarlierModule) it asks each type's allocation on its first date not
// yet finalized, and refuses, with ErrInvalidConfig, rules that fail
// there. At the first block after any later start it asks the same and only
// logs a failure, writing no state and emitting no event, since only that
// node runs the check: the chain meets the failure where every node does, in
// votes, tallies and finalizations (Technical reference 12.2).
type LimitRules interface {
	// AllocationForDay is the most the network can emit on day, every
	// distribution type together (D-165).
	AllocationForDay(day uint32) (math.Int, error)
	// AllocationThroughDay is the most the network can emit from its
	// schedule's first day through day, inclusive (D-164, D-166): 0 before
	// the schedule's first day. It is asked at every claim that pays, so it
	// must be cheap for any day: no loop over days.
	AllocationThroughDay(day uint32) (math.Int, error)
	// DistributionTypeAllocationForDay is the most one distribution type
	// can pay for day.
	DistributionTypeAllocationForDay(distributionType string, day uint32) (math.Int, error)
}

// SummaryCheck is a network's own rules on each summary (D-198), such as a
// share of a distribution type's allocation for some of its reward types.
// Every network supplies one; a network with no rules of its own passes
// NoSummaryCheck.
//
// The module calls it after the allocation check, at each vote, for the
// root that meets every enabled group at the approving tally, and at
// finalization; never at a claim. It is given a copy of the summary, so it
// cannot change the one the module goes on to use, and takes no context, so
// it reads no state. It runs under the same recover as the limit rules: an
// error, a panic, a reason Reasons does not list, or a reason given twice in
// one answer is a failure of the check (ErrSummaryCheckUnavailable in a
// vote), which a tally and a finalization handle as a failure of the limit
// rules.
type SummaryCheck interface {
	// Reasons returns every reason CheckSummary can give. NewKeeper reads it
	// once and refuses, with ErrInvalidConfig, a reason that breaks the
	// rules a claim check's reasons follow (ValidateSummaryCheckReasons).
	// Each should start with the network's name, for example
	// "example.summary.staking_standard_over".
	Reasons() []string
	// CheckSummary returns why the summary breaks the network's rules, or
	// none if it does not. An error means the check itself failed.
	CheckSummary(distributionType string, day uint32, summary DistributionSummary) (reasons []string, err error)
}

// NoSummaryCheck is the summary check of a network with no rules of its
// own: it lists no reason and never fails.
type NoSummaryCheck struct{}

var _ SummaryCheck = NoSummaryCheck{}

// Reasons implements SummaryCheck: none.
func (NoSummaryCheck) Reasons() []string { return nil }

// CheckSummary implements SummaryCheck: no reason, no error.
func (NoSummaryCheck) CheckSummary(string, uint32, DistributionSummary) ([]string, error) {
	return nil, nil
}

// List maximums. The module reads these lists at the start of a block,
// unmetered, so every one is bounded. The design gives no numbers; these are set
// well above any configuration it describes.
const (
	// MaxRewardTypesPerDistributionType bounds the reward types defined
	// for one distribution type and the reward-type totals a vote may
	// carry. A vote reads each of its reward types, so this bounds a vote's
	// cost, which its fee-exempt figures must cover.
	MaxRewardTypesPerDistributionType = 32
	// MaxDistributionTypes bounds the distribution types a network defines.
	// Each midnight creates one distribution per type for every day it
	// records, and every block walks every type, both unmetered.
	MaxDistributionTypes = 32
)

// Type-definition list maximums. The design gives no numbers; these are
// this plan's choice.
const (
	// MaxAttributeFields bounds a reward type's attribute fields.
	MaxAttributeFields = 16
	// MaxNameBytes bounds an attribute field name, whose form is
	// [a-z0-9_]{1,64}.
	MaxNameBytes = 64
)

// MaxShortRewardTypeIDBytes is the longest reward type id a network may
// define unless its config sets limits.allow_long_reward_type_ids (FB-4): an
// id of at most 32 bytes is held in a leaf as plain text
// (merkle.TypeIDWord). With the setting, ids may be as long as
// ValidateRewardTypeID allows, 64 bytes, and a longer one is held as its
// SHA-256.
const MaxShortRewardTypeIDBytes = 32

var (
	rewardTypeIDPattern       = regexp.MustCompile(`^[a-z0-9._]{1,64}$`)
	distributionTypeIDPattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	// attributeNamePattern is the form of an attribute field's name: no
	// comma or equals sign, so that reward_claimed's name=value list reads
	// back unambiguously.
	attributeNamePattern = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
)

// ValidateDistributionTypeID checks [a-z0-9_]{1,32}. A malformed id names no
// type: ErrUnknownDistributionType.
func ValidateDistributionTypeID(id string) error {
	if !distributionTypeIDPattern.MatchString(id) {
		return ErrUnknownDistributionType.Wrapf("id %q does not match [a-z0-9_]{1,32}", id)
	}
	return nil
}

// ValidateRewardTypeID checks [a-z0-9._]{1,64}, the form of every reward
// type id whatever the network's config. A malformed id names no reward
// type: ErrUnknownRewardType. A network that keeps the default config
// defines none longer than MaxShortRewardTypeIDBytes.
func ValidateRewardTypeID(id string) error {
	if !rewardTypeIDPattern.MatchString(id) {
		return ErrUnknownRewardType.Wrapf("id %q does not match [a-z0-9._]{1,64}", id)
	}
	return nil
}
