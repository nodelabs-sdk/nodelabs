package types

import (
	"context"
	"regexp"

	"cosmossdk.io/math"
)

// LimitRules is how a network's code gives this module its emission limits
// (D-61, D-62). The chain app supplies an implementation when it builds the
// module; the package x/distro/limits has the schedule arithmetic one can be
// built from. Nothing about the limits is stored or changed by a vote.
//
// The module asks for a date's limits each time it checks them: when a vote
// is cast, at the tally that would approve a root, and at finalization
// (D-148). A software upgrade that changes the rules therefore changes the
// limits of every date not yet finalized. After finalization the approved
// total is the only limit on a distribution's claims; the schedule bounds
// what the module mints in all (D-164 to D-166). It asks for the schedule at
// each finalization (ScheduledEmission, D-165) and at each claim that pays
// (ScheduledEmissionThrough, D-164, D-166).
//
// The precision amounts are truncated to is part of the rules, not of the
// chain (D-170): the rules truncate what they return, and the module never
// truncates or checks precision.
//
// The rules may depend only on the distribution type, the date and the
// algorithm version in effect for that date, which the module passes in
// (D-149), and must not read or write any other state. The module calls
// them in a cached context it never writes back, and recovers a panic, in
// them or in a method of a value they return, so they cannot change state
// or stop a block (D-150). An error, a panic or an answer the module cannot
// use fails the check without halting the chain: a vote fails, and a tally
// or a finalization waits and tries again in a later block. Code that never
// returns or exhausts memory cannot be guarded, so the rules must be simple
// arithmetic. A version the rules do not know should be answered with
// ErrUnsupportedAlgorithmVersion, which the module reports apart from other
// failures, so operators can tell they are waiting for an upgrade.
//
// At genesis import, and at the first block after a node starts, the module
// checks Decimals and reads each type's limits on its first date not yet
// finalized; an unsupported version or no version covering that date
// passes. Any other failure refuses only at genesis import, where every
// node stops together before the chain has run. At a restart it is logged
// and the node goes on, writing no state and emitting no event, since only
// that node runs the check and refusing would stop it alone while the chain
// carries on; the chain meets the failure where every node does, in votes,
// tallies and finalizations. Finalized dates are not read: nothing reads
// their limits again, so the rules may drop them in an upgrade.
type LimitRules interface {
	// Decimals returns the number of decimals of the base unit the rules'
	// amounts are written in. The module requires it to equal its emission
	// setting base_decimals at genesis import and at the start-up checks,
	// and treats any other answer as unusable when it reads limits, because
	// an amount written for other decimals is a different amount of tokens.
	Decimals() uint32
	// Allocation returns the maximum for one distribution type on one date,
	// in base units of Decimals decimals, already truncated to the precision
	// the network's algorithm sets for day. version is the algorithm version
	// in effect for day.
	Allocation(ctx context.Context, distributionType string, day uint32, version AlgorithmVersion) (math.Int, error)
	// RewardTypeLimits returns the optional limits on groups of reward types
	// within the type, as shares of the allocation. None is an empty list.
	// The module works out each group's amount as allocation x share,
	// floored to a whole base unit (no further truncation, D-170).
	RewardTypeLimits(ctx context.Context, distributionType string, day uint32, version AlgorithmVersion) ([]RewardTypeLimit, error)
	// ScheduledEmission returns the schedule's emission for one date, every
	// distribution type together, in base units of Decimals decimals (D-165).
	// Must not read state.
	ScheduledEmission(ctx context.Context, day uint32) (math.Int, error)
	// ScheduledEmissionThrough returns the schedule's total emission from its
	// first date through day, inclusive (D-164, D-166): 0 before the first
	// date. It is asked at every claim that pays, so it must be cheap for any
	// day: no loop over days. Must not read state.
	ScheduledEmissionThrough(ctx context.Context, day uint32) (math.Int, error)
}

// RewardTypeLimit caps the sum of some reward types' summary totals at
// floor(allocation x share), to a whole base unit, with no truncation to a
// precision (D-170).
type RewardTypeLimit struct {
	// ID names the limit, for example "standard".
	ID string
	// Share is the fraction of the allocation, in (0, 1].
	Share math.LegacyDec
	// RewardTypes are the reward types of the distribution type it caps.
	RewardTypes []string
}

// List maximums. The module reads these lists at the start of a block,
// unmetered, so every one is bounded. The design gives no numbers; these are set
// well above any configuration it describes.
const (
	// MaxRewardTypeLimits bounds the reward-type limits of one type on one
	// date.
	MaxRewardTypeLimits = 32
	// MaxRewardTypesPerLimit bounds the reward types one limit covers.
	MaxRewardTypesPerLimit = 32
	// MaxRewardTypesPerDistributionType bounds the reward types defined
	// for one distribution type, the reward types its reward-type limits name
	// together, and the reward-type totals a vote may carry. A vote reads
	// each of its reward types and the distribution's limits, so this bounds
	// a vote's cost, which its fee-exempt figures must cover.
	MaxRewardTypesPerDistributionType = 32
	// MaxDistributionTypes bounds the distribution types a network defines.
	// Each midnight creates one distribution per type for every day it
	// records, and every block walks every type, both unmetered.
	MaxDistributionTypes = 32
)

// Type-definition text and list maximums. The design gives no numbers;
// these are this plan's choice.
const (
	// MaxDescriptionBytes bounds a distribution type's or reward type's
	// description.
	MaxDescriptionBytes = 1024
	// MaxAttributeFields bounds a reward type's attribute fields.
	MaxAttributeFields = 16
	// MaxNameBytes bounds an attribute field name, a claim rule's
	// license_type and a reward-type limit's id.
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

// ValidShare reports whether s is a share in (0, 1].
func ValidShare(s math.LegacyDec) bool {
	return !s.IsNil() && s.IsPositive() && s.LTE(math.LegacyOneDec())
}

// ValidateRewardTypeLimits checks the reward-type limits a network's rules
// give for one type and date: at most MaxRewardTypeLimits, each with a
// unique non-empty id and a share in (0, 1], naming 1 to
// MaxRewardTypesPerLimit valid reward type ids, no reward type in two
// limits, at most MaxRewardTypesPerDistributionType reward types named in
// all, and shares summing to at most 1. Errors wrap ErrInvalidLimitRule.
func ValidateRewardTypeLimits(limits []RewardTypeLimit) error {
	if len(limits) > MaxRewardTypeLimits {
		return ErrInvalidLimitRule.Wrapf("%d reward-type limits, more than %d", len(limits), MaxRewardTypeLimits)
	}
	sum := math.LegacyZeroDec()
	names := newLimitNames()
	for _, l := range limits {
		if err := names.check(l.ID, l.RewardTypes); err != nil {
			return err
		}
		if !ValidShare(l.Share) {
			return ErrInvalidLimitRule.Wrapf("reward-type limit %q share %s is outside (0, 1]", l.ID, l.Share)
		}
		sum = sum.Add(l.Share)
	}
	if sum.GT(math.LegacyOneDec()) {
		return ErrInvalidLimitRule.Wrapf("reward-type limit shares sum to %s, over 1", sum)
	}
	return nil
}

// limitNames is the id and name rules of a list of reward-type limits: each
// id non-empty, at most MaxNameBytes and unique; each limit naming 1 to
// MaxRewardTypesPerLimit valid reward type ids; no reward type named twice,
// in one limit or in two; and at most MaxRewardTypesPerDistributionType
// named in all.
type limitNames struct {
	ids  map[string]struct{}
	seen map[string]string
}

func newLimitNames() limitNames {
	return limitNames{ids: map[string]struct{}{}, seen: map[string]string{}}
}

func (n limitNames) check(id string, rewardTypes []string) error {
	if id == "" {
		return ErrInvalidLimitRule.Wrap("reward-type limit with an empty id")
	}
	if len(id) > MaxNameBytes {
		return ErrInvalidLimitRule.Wrapf("reward-type limit id is %d bytes, more than %d", len(id), MaxNameBytes)
	}
	if _, dup := n.ids[id]; dup {
		return ErrInvalidLimitRule.Wrapf("reward-type limit %q listed twice", id)
	}
	n.ids[id] = struct{}{}
	if len(rewardTypes) == 0 {
		return ErrInvalidLimitRule.Wrapf("reward-type limit %q names no reward types", id)
	}
	if len(rewardTypes) > MaxRewardTypesPerLimit {
		return ErrInvalidLimitRule.Wrapf("reward-type limit %q names %d reward types, more than %d", id, len(rewardTypes), MaxRewardTypesPerLimit)
	}
	for _, rt := range rewardTypes {
		if err := ValidateRewardTypeID(rt); err != nil {
			return ErrInvalidLimitRule.Wrapf("reward-type limit %q: %v", id, err)
		}
		if other, dup := n.seen[rt]; dup {
			return ErrInvalidLimitRule.Wrapf("reward type %q is in limits %q and %q", rt, other, id)
		}
		n.seen[rt] = id
	}
	if len(n.seen) > MaxRewardTypesPerDistributionType {
		return ErrInvalidLimitRule.Wrapf("reward-type limits name %d reward types together, more than %d", len(n.seen), MaxRewardTypesPerDistributionType)
	}
	return nil
}

// ValidateAllocation checks an amount a network's rules returned, an
// allocation or a scheduled emission: set and not negative. Its precision is
// the rules' own and is not checked (D-170). Errors wrap
// ErrInvalidLimitRule.
func ValidateAllocation(a math.Int) error {
	if a.IsNil() || a.IsNegative() {
		return ErrInvalidLimitRule.Wrap("the amount must be >= 0")
	}
	return nil
}
