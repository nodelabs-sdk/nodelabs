package types

import (
	"context"
	"math/big"
	"regexp"

	"cosmossdk.io/math"
)

// LimitRules is how a network's code gives this module its emission limits
// (D-61, D-62). The chain app supplies an implementation when it builds the
// module; the package x/distro/limits has the schedule arithmetic one can be
// built from. Nothing about the limits is stored or changed by a vote.
//
// The module asks for a distribution's figures once, when it creates the
// distribution, and stores them on it (D-63), so a later software upgrade
// that changes the rules never changes the figures of a date already
// created. The start-up checks ask for each type's start date's figures, so
// the node refuses to start while the rules do not cover a type.
//
// The methods run at the start of a block with no gas limit, and an error
// from any of them stops the chain there: an implementation must be cheap,
// read no mutable state that could make it fail, and cover every date of
// every type the network defines.
type LimitRules interface {
	// Decimals returns the number of decimals of the base unit the rules'
	// amounts are written in. The module requires it to equal its emission
	// setting base_decimals at genesis import, at the start-up checks and
	// each time it creates a distribution, because an amount written for other
	// decimals is a different amount of tokens.
	Decimals() uint32
	// Allocation returns the maximum for one distribution type on one date,
	// in base units of Decimals decimals, already truncated to precision, the
	// precision of the algorithm version active for that date.
	Allocation(ctx context.Context, distributionType string, day uint32, precision uint32) (math.Int, error)
	// RewardTypeLimits returns the optional limits on groups of reward types
	// within the type, as shares of the allocation. None is an empty list.
	RewardTypeLimits(ctx context.Context, distributionType string, day uint32) ([]RewardTypeLimit, error)
}

// RewardTypeLimit caps the sum of some reward types' summary totals at
// trunc_p(allocation x share).
type RewardTypeLimit struct {
	// ID names the limit, for example "standard".
	ID string
	// Share is the fraction of the allocation, in (0, 1].
	Share math.LegacyDec
	// RewardTypes are the reward types of the distribution type it caps.
	RewardTypes []string
}

// List maximums. The module reads these lists unmetered at the start of a
// block, so every one is bounded. The design gives no numbers; these are set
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

// Type-definition and algorithm-version text and list maximums. The design gives no numbers; these are
// this plan's choice.
const (
	// MaxDescriptionBytes bounds a distribution type's or reward type's
	// description and an algorithm version's change_description.
	MaxDescriptionBytes = 1024
	// MaxURIBytes bounds an algorithm version's change_uri.
	MaxURIBytes = 512
	// MaxHashBytes bounds change_hash, release_hash and each test vector root.
	MaxHashBytes = 64
	// MaxTestVectorRoots bounds an algorithm version's test_vector_roots.
	MaxTestVectorRoots = 64
	// MaxAttributeFields bounds a reward type's attribute fields.
	MaxAttributeFields = 16
	// MaxNameBytes bounds an attribute field name, a claim rule's
	// license_type and a reward-type limit's id.
	MaxNameBytes = 64
)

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

// ValidateRewardTypeID checks [a-z0-9._]{1,64}. A malformed id names no
// reward type: ErrUnknownRewardType.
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

// ValidateRewardTypeLimitAmounts checks the reward-type limits stored on a
// distribution by the id and name rules of ValidateRewardTypeLimits, and
// each amount from 0 to the allocation. Their shares are not stored. Errors
// wrap ErrInvalidLimitRule.
func ValidateRewardTypeLimitAmounts(limits []RewardTypeLimitAmount, allocation math.Int) error {
	if len(limits) > MaxRewardTypeLimits {
		return ErrInvalidLimitRule.Wrapf("%d reward-type limits, more than %d", len(limits), MaxRewardTypeLimits)
	}
	names := newLimitNames()
	for _, l := range limits {
		if err := names.check(l.Id, l.RewardTypes); err != nil {
			return err
		}
		if l.Amount.IsNil() || l.Amount.IsNegative() || l.Amount.GT(allocation) {
			return ErrInvalidLimitRule.Wrapf("reward-type limit %q must be from 0 to the allocation", l.Id)
		}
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

// ValidateAllocation checks an allocation a network's rules returned: set,
// not negative, and a whole multiple of 10^(base_decimals - precision), that
// is, already truncated to the precision. Errors wrap ErrInvalidLimitRule.
func ValidateAllocation(a math.Int, baseDecimals, precision uint32) error {
	if a.IsNil() || a.IsNegative() {
		return ErrInvalidLimitRule.Wrap("the allocation must be >= 0")
	}
	if precision > baseDecimals {
		return ErrInvalidPrecision.Wrapf("precision %d exceeds base_decimals %d", precision, baseDecimals)
	}
	unit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(baseDecimals-precision)), nil)
	if new(big.Int).Rem(a.BigInt(), unit).Sign() != 0 {
		return ErrInvalidLimitRule.Wrapf("allocation %s is not truncated to precision %d of %d base decimals", a, precision, baseDecimals)
	}
	return nil
}
