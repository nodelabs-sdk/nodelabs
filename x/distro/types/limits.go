package types

import (
	"fmt"
	"math/big"
	"regexp"
	"sort"

	"cosmossdk.io/math"
)

// Emission arithmetic (DV2.F5, Specification §12). Every function here is
// pure: it reads no state and uses exact integer arithmetic.

// MaxCycles is the cycle count at and beyond which the base amount is 0
// (DV2.R36 AC1).
const MaxCycles = 256

// List maximums. Only governance writes these lists, but the module reads
// them unmetered: a type's rules and shares every day when its allocation is
// computed, and the trusted set at every tally. The design asks for every
// list to be bounded (DV2.F21) without giving these numbers; they are set
// well above any configuration the design describes.
const (
	// MaxLimitRulesPerType bounds a distribution type's limit rules. Rules
	// accumulate: each change of limits adds one.
	MaxLimitRulesPerType = 100
	// MaxSharesPerRule bounds the shares applied in order to the base amount.
	MaxSharesPerRule = 8
	// MaxRewardTypeLimitsPerRule bounds a rule's reward-type limits.
	MaxRewardTypeLimitsPerRule = 32
	// MaxRewardTypesPerLimit bounds the reward types one limit covers.
	MaxRewardTypesPerLimit = 32
	// MaxTrustedValidators bounds trusted_validator_group.validators.
	MaxTrustedValidators = 100
	// MaxDistributionTypes bounds the distribution type registry. Each
	// midnight creates one distribution per enabled type for every day it
	// records, and the cross-type check reads every type, both unmetered.
	MaxDistributionTypes = 32
)

// Registry text and list maximums (DV2.F21: every list and text field is
// bounded). The design gives no numbers; these are this plan's choice.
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
	// MaxMetadataFields bounds a reward type's metadata fields.
	MaxMetadataFields = 16
	// MaxNameBytes bounds a metadata field name, a claim rule's
	// license_type and a reward-type limit's id.
	MaxNameBytes = 64
)

var decScale = new(big.Int).Exp(big.NewInt(10), big.NewInt(math.LegacyPrecision), nil)

// TruncP returns trunc_p(x) = ⌊x / 10^(base_decimals − p)⌋ × 10^(base_decimals − p)
// for x >= 0 (DV2.R39). p above base_decimals is an error: the design does
// not define it.
func TruncP(x *big.Int, baseDecimals, precision uint32) (*big.Int, error) {
	if precision > baseDecimals {
		return nil, ErrInvalidPrecision.Wrapf("precision %d exceeds base_decimals %d", precision, baseDecimals)
	}
	if x.Sign() < 0 {
		return nil, fmt.Errorf("trunc_p of a negative amount %s", x)
	}
	unit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(baseDecimals-precision)), nil)
	q := new(big.Int).Quo(x, unit)
	return q.Mul(q, unit), nil
}

// BaseAmount returns base(d) for one base schedule (DV2.R36):
// n = ⌊(d − origin_day) / cycle_days⌋ and
// base(d) = trunc_p(cycle_amount × decay_numeratorⁿ / (cycle_days × decay_denominatorⁿ)),
// with integer division; 0 when n >= 256.
func BaseAmount(b BaseSchedule, day, baseDecimals, precision uint32) (math.Int, error) {
	if err := validateBase(b); err != nil {
		return math.Int{}, err
	}
	return baseAmount(b, day, baseDecimals, precision)
}

// baseAmount is BaseAmount for a schedule the caller has already validated.
// An unvalidated schedule can divide by zero here.
func baseAmount(b BaseSchedule, day, baseDecimals, precision uint32) (math.Int, error) {
	if day < b.OriginDay {
		return math.Int{}, ErrInvalidLimitRule.Wrapf("day %d is before origin_day %d", day, b.OriginDay)
	}
	n := (day - b.OriginDay) / b.CycleDays
	if n >= MaxCycles {
		return math.ZeroInt(), nil
	}
	en := big.NewInt(int64(n))
	num := new(big.Int).Exp(new(big.Int).SetUint64(b.DecayNumerator), en, nil)
	den := new(big.Int).Exp(new(big.Int).SetUint64(b.DecayDenominator), en, nil)
	num.Mul(num, b.CycleAmount.BigInt())
	den.Mul(den, big.NewInt(int64(b.CycleDays)))
	v, err := TruncP(num.Quo(num, den), baseDecimals, precision)
	if err != nil {
		return math.Int{}, err
	}
	return math.NewIntFromBigInt(v), nil
}

// ApplyShare returns trunc_p(amount × share), share a decimal (exact: the
// product of an integer and an 18-decimal fraction is floored, then
// truncated to p).
func ApplyShare(amount math.Int, share math.LegacyDec, baseDecimals, precision uint32) (math.Int, error) {
	prod := new(big.Int).Mul(amount.BigInt(), share.BigInt())
	prod.Quo(prod, decScale)
	v, err := TruncP(prod, baseDecimals, precision)
	if err != nil {
		return math.Int{}, err
	}
	return math.NewIntFromBigInt(v), nil
}

// RuleForDay returns the last rule with from_day <= day (DV2.R36 step 1).
// Rules are in increasing from_day order.
func RuleForDay(rules []LimitRule, day uint32) (LimitRule, bool) {
	for i := len(rules) - 1; i >= 0; i-- {
		if rules[i].FromDay <= day {
			return rules[i], true
		}
	}
	return LimitRule{}, false
}

// Allocation is a distribution's limit and its reward-type limits.
type Allocation struct {
	Amount           math.Int
	RewardTypeLimits []RewardTypeLimitAmount
}

// ComputeAllocation returns the allocation of type rules for day: the base
// amount, then each share in order, truncating after each (DV2.R37), and
// each reward-type limit as trunc_p(allocation × share) (DV2.R38).
func ComputeAllocation(rules []LimitRule, day, baseDecimals, precision uint32) (Allocation, error) {
	rule, ok := RuleForDay(rules, day)
	if !ok {
		return Allocation{}, ErrInvalidLimitRule.Wrapf("no limit rule applies to day %d", day)
	}
	// Validated here, once, even though stored rules were validated when
	// they were written: this runs at the start of a block, where a nil share
	// or a zero divisor would stop the chain instead of failing a
	// transaction.
	if err := ValidateLimitRule(rule); err != nil {
		return Allocation{}, err
	}
	amount, err := baseAmount(rule.Base, day, baseDecimals, precision)
	if err != nil {
		return Allocation{}, err
	}
	for _, s := range rule.Shares {
		if amount, err = ApplyShare(amount, s, baseDecimals, precision); err != nil {
			return Allocation{}, err
		}
	}
	out := Allocation{Amount: amount, RewardTypeLimits: []RewardTypeLimitAmount{}}
	for _, l := range rule.RewardTypeLimits {
		v, err := ApplyShare(amount, l.Share, baseDecimals, precision)
		if err != nil {
			return Allocation{}, err
		}
		out.RewardTypeLimits = append(out.RewardTypeLimits, RewardTypeLimitAmount{
			Id: l.Id, Amount: v, RewardTypes: append([]string{}, l.RewardTypes...),
		})
	}
	return out, nil
}

var (
	rewardTypeIDPattern       = regexp.MustCompile(`^[a-z0-9._]{1,64}$`)
	distributionTypeIDPattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
)

// ValidateDistributionTypeID checks [a-z0-9_]{1,32} (DV2.R20 AC2).
func ValidateDistributionTypeID(id string) error {
	if !distributionTypeIDPattern.MatchString(id) {
		return ErrInvalidDistributionType.Wrapf("id %q does not match [a-z0-9_]{1,32}", id)
	}
	return nil
}

// ValidateRewardTypeID checks [a-z0-9._]{1,64} (DV2.R26 AC1).
func ValidateRewardTypeID(id string) error {
	if !rewardTypeIDPattern.MatchString(id) {
		return ErrInvalidRewardType.Wrapf("id %q does not match [a-z0-9._]{1,64}", id)
	}
	return nil
}

func validateBase(b BaseSchedule) error {
	if b.CycleDays < 1 {
		return ErrInvalidLimitRule.Wrap("cycle_days must be at least 1")
	}
	if b.DecayNumerator == 0 || b.DecayNumerator > b.DecayDenominator {
		return ErrInvalidLimitRule.Wrapf("decay %d/%d must satisfy 0 < numerator <= denominator", b.DecayNumerator, b.DecayDenominator)
	}
	if b.CycleAmount.IsNil() || b.CycleAmount.IsNegative() {
		return ErrInvalidLimitRule.Wrap("cycle_amount must be >= 0")
	}
	return nil
}

func validShare(s math.LegacyDec) bool {
	return !s.IsNil() && s.IsPositive() && s.LTE(math.LegacyOneDec())
}

// ValidateLimitRule checks one rule on its own (DV2.R41): cycle_days >= 1;
// 0 < decay_numerator <= decay_denominator; origin_day <= from_day; at least
// one share; every share in (0, 1]; reward-type limit shares summing to at
// most 1; no reward type in two limits. Whether the reward types belong to
// the distribution type needs the registry: see ValidateRewardTypeOwnership.
func ValidateLimitRule(r LimitRule) error {
	if err := validateBase(r.Base); err != nil {
		return err
	}
	if r.Base.OriginDay > r.FromDay {
		return ErrInvalidLimitRule.Wrapf("origin_day %d is after from_day %d", r.Base.OriginDay, r.FromDay)
	}
	if len(r.Shares) == 0 {
		return ErrInvalidLimitRule.Wrap("a limit rule needs at least one share")
	}
	if len(r.Shares) > MaxSharesPerRule {
		return ErrInvalidLimitRule.Wrapf("%d shares, more than %d", len(r.Shares), MaxSharesPerRule)
	}
	if len(r.RewardTypeLimits) > MaxRewardTypeLimitsPerRule {
		return ErrInvalidLimitRule.Wrapf("%d reward-type limits, more than %d", len(r.RewardTypeLimits), MaxRewardTypeLimitsPerRule)
	}
	for i, s := range r.Shares {
		if !validShare(s) {
			return ErrInvalidLimitRule.Wrapf("share %d (%s) is outside (0, 1]", i, s)
		}
	}
	sum := math.LegacyZeroDec()
	ids := map[string]struct{}{}
	seen := map[string]string{}
	for _, l := range r.RewardTypeLimits {
		if l.Id == "" {
			return ErrInvalidLimitRule.Wrap("reward-type limit with an empty id")
		}
		if len(l.Id) > MaxNameBytes {
			return ErrInvalidLimitRule.Wrapf("reward-type limit id is %d bytes, more than %d", len(l.Id), MaxNameBytes)
		}
		if _, dup := ids[l.Id]; dup {
			return ErrInvalidLimitRule.Wrapf("reward-type limit %q listed twice", l.Id)
		}
		ids[l.Id] = struct{}{}
		if !validShare(l.Share) {
			return ErrInvalidLimitRule.Wrapf("reward-type limit %q share %s is outside (0, 1]", l.Id, l.Share)
		}
		sum = sum.Add(l.Share)
		if len(l.RewardTypes) == 0 {
			return ErrInvalidLimitRule.Wrapf("reward-type limit %q names no reward types", l.Id)
		}
		if len(l.RewardTypes) > MaxRewardTypesPerLimit {
			return ErrInvalidLimitRule.Wrapf("reward-type limit %q names %d reward types, more than %d", l.Id, len(l.RewardTypes), MaxRewardTypesPerLimit)
		}
		for _, rt := range l.RewardTypes {
			if err := ValidateRewardTypeID(rt); err != nil {
				return ErrInvalidLimitRule.Wrapf("reward-type limit %q: %v", l.Id, err)
			}
			if other, dup := seen[rt]; dup {
				return ErrInvalidLimitRule.Wrapf("reward type %q is in limits %q and %q", rt, other, l.Id)
			}
			seen[rt] = l.Id
		}
	}
	if sum.GT(math.LegacyOneDec()) {
		return ErrInvalidLimitRule.Wrapf("reward-type limit shares sum to %s, over 1", sum)
	}
	return nil
}

// ValidateLimitRules checks a type's rules (DV2.R20 AC5, DV2.R40 AC2): at
// least one rule, the first with from_day <= start_day, from_day strictly
// increasing, every rule valid.
func ValidateLimitRules(startDay uint32, rules []LimitRule) error {
	if len(rules) == 0 {
		return ErrInvalidLimitRule.Wrap("a distribution type needs at least one limit rule")
	}
	if len(rules) > MaxLimitRulesPerType {
		return ErrInvalidLimitRule.Wrapf("%d limit rules, more than %d", len(rules), MaxLimitRulesPerType)
	}
	if rules[0].FromDay > startDay {
		return ErrInvalidLimitRule.Wrapf("first rule's from_day %d is after start_day %d", rules[0].FromDay, startDay)
	}
	for i, r := range rules {
		if i > 0 && r.FromDay <= rules[i-1].FromDay {
			return ErrInvalidLimitRule.Wrapf("rule %d from_day %d is not after the previous rule's %d", i, r.FromDay, rules[i-1].FromDay)
		}
		if err := ValidateLimitRule(r); err != nil {
			return err
		}
	}
	return nil
}

// ValidateRewardTypeOwnership rejects a reward-type limit naming a reward
// type registered for another distribution type (DV2.R41, last bullet).
// owner returns the distribution type a reward type is registered for, and
// whether it is registered. A reward type not registered yet is not rejected
// here: reward types are registered after their distribution type (DV2.R26
// AC3), so it cannot exist when the type's first rule is checked.
func ValidateRewardTypeOwnership(distributionType string, rules []LimitRule, owner func(rewardType string) (string, bool)) error {
	for _, r := range rules {
		for _, l := range r.RewardTypeLimits {
			for _, rt := range l.RewardTypes {
				if dt, ok := owner(rt); ok && dt != distributionType {
					return ErrInvalidLimitRule.Wrapf("reward type %q belongs to distribution type %q, not %q", rt, dt, distributionType)
				}
			}
		}
	}
	return nil
}

// CheckCrossTypeLimits is the cross-type check (DV2.R42, D-167): for types
// whose base settings are identical, the products of their shares must sum
// to at most 1 on every day where their rules overlap. A type counts from
// its start_day. The check walks every day on which any type's rule (or
// start) changes, so every overlapping date range is covered.
func CheckCrossTypeLimits(types []DistributionType) error {
	boundaries := map[uint32]struct{}{}
	for _, t := range types {
		boundaries[t.StartDay] = struct{}{}
		for _, r := range t.LimitRules {
			if r.FromDay > t.StartDay {
				boundaries[r.FromDay] = struct{}{}
			}
		}
	}
	days := make([]uint32, 0, len(boundaries))
	for d := range boundaries {
		days = append(days, d)
	}
	sort.Slice(days, func(i, j int) bool { return days[i] < days[j] })

	one := big.NewRat(1, 1)
	for _, d := range days {
		sums := map[string]*big.Rat{}
		members := map[string][]string{}
		for _, t := range types {
			if d < t.StartDay {
				continue
			}
			r, ok := RuleForDay(t.LimitRules, d)
			if !ok {
				continue
			}
			key := baseKey(r.Base)
			prod := big.NewRat(1, 1)
			for _, s := range r.Shares {
				prod.Mul(prod, new(big.Rat).SetFrac(s.BigInt(), decScale))
			}
			if sums[key] == nil {
				sums[key] = new(big.Rat)
			}
			sums[key].Add(sums[key], prod)
			members[key] = append(members[key], t.Id)
		}
		// Sorted, so when several groups are over the error always names the
		// same one.
		keys := make([]string, 0, len(sums))
		for key := range sums {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if s := sums[key]; s.Cmp(one) > 0 {
				return ErrInvalidLimitRule.Wrapf("from day %d (%s), types %v sharing one base sum their shares to %s, over 1",
					d, DateFromDay(d), members[key], s.FloatString(18))
			}
		}
	}
	return nil
}

func baseKey(b BaseSchedule) string {
	amt := "nil"
	if !b.CycleAmount.IsNil() {
		amt = b.CycleAmount.String()
	}
	return fmt.Sprintf("%d/%s/%d/%d/%d", b.OriginDay, amt, b.CycleDays, b.DecayNumerator, b.DecayDenominator)
}
