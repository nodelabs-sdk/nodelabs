// Package limits is the emission arithmetic a network's code uses to give
// the distro module its limits (D-61, D-62): a base amount from a schedule
// that decays each cycle, shares applied to it in order, and optional
// reward-type limits within it. Rules implements types.LimitRules from rules
// written in code.
//
// Every function here is pure: it reads no state and uses exact integer
// arithmetic. The module stores nothing it is given: it asks for a date's
// limits each time it checks them, until the date is finalized (D-148), so
// a software upgrade that changes a network's rules changes the limits of
// every date not yet finalized. Rules supports every algorithm version;
// Versioned ties a network's rules to algorithm versions (D-149).
package limits

import (
	"context"
	"fmt"
	"math/big"
	"sort"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// MaxCycles is the cycle count at and beyond which the base amount is 0.
const MaxCycles = 256

// Bounds on a network's rules. Rules are read at the start of a block, so
// they are kept small.
const (
	// MaxRulesPerType bounds a distribution type's rules.
	MaxRulesPerType = 100
	// MaxSharesPerRule bounds the shares applied in order to the base amount.
	MaxSharesPerRule = 8
)

// Schedule is a base schedule:
//
//	base(d) = trunc_p(cycle_amount x decay_numerator^n / (days_n x decay_denominator^n)),
//
// with integer division, and 0 once n reaches MaxCycles. n is the cycle d
// falls in, counted from 0 at OriginDay, and days_n that cycle's length in
// days. Cycles are of one of two kinds; exactly one of CycleDays and
// CycleYears is set:
//
//   - fixed: every cycle is CycleDays days, so n = floor((d - origin_day) /
//     cycle_days) and days_n = cycle_days;
//   - calendar: cycle n runs from the origin's month and day in year
//     origin_year + n x CycleYears to the day before the same month and day
//     CycleYears years later, so days_n is that cycle's own length. Four
//     years from March 29 give 1,461 days with a leap day and 1,460 without
//     (2097-03-29 to 2101-03-28, since 2100 is not a leap year). Each cycle
//     emits its full amount over its own days, less truncation.
type Schedule struct {
	// OriginDay is the Unix day the cycle count starts (n = 0). With
	// CycleYears it must not be a February 29.
	OriginDay uint32
	// CycleAmount is the amount emitted over the first cycle, in base units.
	CycleAmount math.Int
	// CycleDays is the length of every cycle in days, at least 1, or 0 when
	// CycleYears is set.
	CycleDays uint32
	// CycleYears is the length of every cycle in calendar years, from 1 to
	// MaxCycleYears, or 0 when CycleDays is set.
	CycleYears uint32
	// DecayNumerator and DecayDenominator are the factor applied each cycle,
	// with 0 < numerator <= denominator.
	DecayNumerator, DecayDenominator uint64
}

// MaxCycleYears is the longest calendar cycle.
const MaxCycleYears = 1000

// Cycle returns the cycle day falls in: its number n from 0, its first day
// and its length in days. It is an error before OriginDay or for an invalid
// schedule. A cycle at or beyond MaxCycles is still returned; its base
// amount is 0.
func Cycle(b Schedule, day uint32) (n, startDay, days uint32, err error) {
	if err := validateSchedule(b); err != nil {
		return 0, 0, 0, err
	}
	return cycle(b, day)
}

// cycle is Cycle for a validated schedule.
func cycle(b Schedule, day uint32) (n, startDay, days uint32, err error) {
	if day < b.OriginDay {
		return 0, 0, 0, types.ErrInvalidLimitRule.Wrapf("day %d is before origin_day %d", day, b.OriginDay)
	}
	if b.CycleYears == 0 {
		n = (day - b.OriginDay) / b.CycleDays
		return n, b.OriginDay + n*b.CycleDays, b.CycleDays, nil
	}
	oy, om, od := civilFromDays(int64(b.OriginDay))
	y, m, d := civilFromDays(int64(day))
	years := y - oy
	if m < om || (m == om && d < od) {
		years--
	}
	k := years / int64(b.CycleYears)
	start := daysFromCivil(oy+k*int64(b.CycleYears), om, od)
	next := daysFromCivil(oy+(k+1)*int64(b.CycleYears), om, od)
	// start <= day, and k <= years, so both fit a uint32, as does a cycle's
	// length of at most MaxCycleYears x 366 days.
	return uint32(k), uint32(start), uint32(next - start), nil
}

// daysFromCivil is the Unix day of a proleptic Gregorian date, in integers
// only (H. Hinnant's days_from_civil).
func daysFromCivil(y, m, d int64) int64 {
	if m <= 2 {
		y--
	}
	era := y / 400
	if y < 0 && y%400 != 0 {
		era--
	}
	yoe := y - era*400
	mp := (m + 9) % 12
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468
}

// civilFromDays is the proleptic Gregorian date of a Unix day, the inverse
// of daysFromCivil.
func civilFromDays(z int64) (y, m, d int64) {
	z += 719468
	era := z / 146097
	if z < 0 && z%146097 != 0 {
		era--
	}
	doe := z - era*146097
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365
	y = yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d = doy - (153*mp+2)/5 + 1
	m = mp + 3
	if m > 12 {
		m -= 12
	}
	if m <= 2 {
		y++
	}
	return y, m, d
}

// Rule is one distribution type's limits from FromDay on.
type Rule struct {
	// FromDay is the first Unix day the rule applies to. A type's rule for a
	// day is its last rule with FromDay on or before it.
	FromDay uint32
	// Base is the base schedule.
	Base Schedule
	// Shares are applied in order to the base amount, truncating after each.
	Shares []math.LegacyDec
	// RewardTypeLimits are optional limits within the allocation.
	RewardTypeLimits []types.RewardTypeLimit
}

// Rules is a network's limit rules written in code: each distribution type's
// rules in increasing FromDay order. It implements types.LimitRules.
type Rules struct {
	// BaseDecimals is the number of decimals of the reward denom's base unit
	// that the schedules' amounts are written in. The module refuses the
	// rules unless it equals its emission setting base_decimals.
	BaseDecimals uint32
	// Types maps a distribution type id to its rules.
	Types map[string][]Rule
}

var _ types.LimitRules = Rules{}

// Decimals implements types.LimitRules: BaseDecimals, the decimals the
// rules' schedules are written in.
func (r Rules) Decimals() uint32 { return r.BaseDecimals }

// Allocation implements types.LimitRules: the base amount of the type's rule
// for day, then each share in order, truncating to version.Precision after
// each. It gives limits for every algorithm version.
func (r Rules) Allocation(_ context.Context, distributionType string, day uint32, version types.AlgorithmVersion) (math.Int, error) {
	rule, err := r.rule(distributionType, day)
	if err != nil {
		return math.Int{}, err
	}
	return Allocation(rule, day, r.BaseDecimals, version.Precision)
}

// RewardTypeLimits implements types.LimitRules: the reward-type limits of the
// type's rule for day, for every algorithm version.
func (r Rules) RewardTypeLimits(_ context.Context, distributionType string, day uint32, _ types.AlgorithmVersion) ([]types.RewardTypeLimit, error) {
	rule, err := r.rule(distributionType, day)
	if err != nil {
		return nil, err
	}
	out := make([]types.RewardTypeLimit, len(rule.RewardTypeLimits))
	for i, l := range rule.RewardTypeLimits {
		out[i] = types.RewardTypeLimit{ID: l.ID, Share: l.Share, RewardTypes: append([]string(nil), l.RewardTypes...)}
	}
	return out, nil
}

func (r Rules) rule(distributionType string, day uint32) (Rule, error) {
	rules, ok := r.Types[distributionType]
	if !ok {
		return Rule{}, types.ErrInvalidLimitRule.Wrapf("no limit rules for distribution type %q", distributionType)
	}
	rule, ok := RuleForDay(rules, day)
	if !ok {
		return Rule{}, types.ErrInvalidLimitRule.Wrapf("no limit rule of %q applies to %s", distributionType, types.DateFromDay(day))
	}
	return rule, nil
}

// Validate checks every type's rules and that types sharing a base schedule
// can never together exceed it (CheckShares). An app calls it when it is
// built, before giving the rules to the module, and refuses to start on an
// error.
func (r Rules) Validate() error {
	ids := make([]string, 0, len(r.Types))
	for id := range r.Types {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if err := types.ValidateDistributionTypeID(id); err != nil {
			return err
		}
		if err := ValidateRules(r.Types[id]); err != nil {
			return fmt.Errorf("distribution type %q: %w", id, err)
		}
	}
	return CheckShares(r.Types)
}

// Versioned is a network's limit rules keyed by algorithm version number
// (D-149): the rules for a version give that version's limits, and a version
// with no entry is answered with types.ErrUnsupportedAlgorithmVersion, which
// the module reports apart from other failures. A network that changes its
// limits for a new algorithm version adds an entry in the upgrade that
// registers it.
//
// CheckNetwork takes a Rules: a network using Versioned runs it on each
// version's Rules. Entries keyed under the wrong version numbers are not
// found at start-up: SupportedAlgorithmVersions reports those versions with
// limits_supported false, and votes on their dates fail with
// ErrUnsupportedAlgorithmVersion.
type Versioned map[uint32]types.LimitRules

var _ types.LimitRules = Versioned{}

// Decimals implements types.LimitRules: the decimals every entry shares,
// which Validate checks: those of the lowest-numbered entry that is not
// nil. 0 when there is none.
func (v Versioned) Decimals() uint32 {
	for _, n := range v.versions() {
		if v[n] != nil {
			return v[n].Decimals()
		}
	}
	return 0
}

// Allocation implements types.LimitRules: the entry for version.Version's
// allocation.
func (v Versioned) Allocation(ctx context.Context, distributionType string, day uint32, version types.AlgorithmVersion) (math.Int, error) {
	r, err := v.entry(version)
	if err != nil {
		return math.Int{}, err
	}
	return r.Allocation(ctx, distributionType, day, version)
}

// RewardTypeLimits implements types.LimitRules: the entry for
// version.Version's reward-type limits.
func (v Versioned) RewardTypeLimits(ctx context.Context, distributionType string, day uint32, version types.AlgorithmVersion) ([]types.RewardTypeLimit, error) {
	r, err := v.entry(version)
	if err != nil {
		return nil, err
	}
	return r.RewardTypeLimits(ctx, distributionType, day, version)
}

func (v Versioned) entry(version types.AlgorithmVersion) (types.LimitRules, error) {
	r, ok := v[version.Version]
	if !ok || r == nil {
		return nil, types.ErrUnsupportedAlgorithmVersion.Wrapf("no limit rules for algorithm version %d", version.Version)
	}
	return r, nil
}

func (v Versioned) versions() []uint32 {
	out := make([]uint32, 0, len(v))
	for n := range v {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Validate checks every entry, with its own Validate when it has one, and
// that all entries give amounts in the same decimals, since the module
// checks one Decimals answer against base_decimals. An app calls it when it
// is built and refuses to start on an error.
func (v Versioned) Validate() error {
	if len(v) == 0 {
		return fmt.Errorf("versioned limit rules have no entries")
	}
	var decimals uint32
	for i, n := range v.versions() {
		r := v[n]
		if r == nil {
			return fmt.Errorf("algorithm version %d: no limit rules", n)
		}
		if val, ok := r.(interface{ Validate() error }); ok {
			if err := val.Validate(); err != nil {
				return fmt.Errorf("algorithm version %d: %w", n, err)
			}
		}
		if i == 0 {
			decimals = r.Decimals()
		} else if r.Decimals() != decimals {
			return fmt.Errorf("algorithm version %d: limit rules in %d decimals, other versions' in %d", n, r.Decimals(), decimals)
		}
	}
	return nil
}

var decScale = new(big.Int).Exp(big.NewInt(10), big.NewInt(math.LegacyPrecision), nil)

// TruncP returns trunc_p(x) = floor(x / 10^(base_decimals - p)) x 10^(base_decimals - p)
// for x >= 0. A precision above base_decimals is an error.
func TruncP(x *big.Int, baseDecimals, precision uint32) (*big.Int, error) {
	if precision > baseDecimals {
		return nil, types.ErrInvalidPrecision.Wrapf("precision %d exceeds base_decimals %d", precision, baseDecimals)
	}
	if x.Sign() < 0 {
		return nil, fmt.Errorf("trunc_p of a negative amount %s", x)
	}
	unit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(baseDecimals-precision)), nil)
	q := new(big.Int).Quo(x, unit)
	return q.Mul(q, unit), nil
}

// BaseAmount returns base(d) for one schedule.
func BaseAmount(b Schedule, day, baseDecimals, precision uint32) (math.Int, error) {
	if err := validateSchedule(b); err != nil {
		return math.Int{}, err
	}
	return baseAmount(b, day, baseDecimals, precision)
}

// baseAmount is BaseAmount for a schedule the caller has already validated.
// An unvalidated schedule can divide by zero here.
func baseAmount(b Schedule, day, baseDecimals, precision uint32) (math.Int, error) {
	n, _, days, err := cycle(b, day)
	if err != nil {
		return math.Int{}, err
	}
	if n >= MaxCycles {
		return math.ZeroInt(), nil
	}
	en := big.NewInt(int64(n))
	num := new(big.Int).Exp(new(big.Int).SetUint64(b.DecayNumerator), en, nil)
	den := new(big.Int).Exp(new(big.Int).SetUint64(b.DecayDenominator), en, nil)
	num.Mul(num, b.CycleAmount.BigInt())
	den.Mul(den, big.NewInt(int64(days)))
	v, err := TruncP(num.Quo(num, den), baseDecimals, precision)
	if err != nil {
		return math.Int{}, err
	}
	return math.NewIntFromBigInt(v), nil
}

// ApplyShare returns trunc_p(amount x share), share a decimal. It is exact:
// the product of an integer and an 18-decimal fraction is floored, then
// truncated to p.
func ApplyShare(amount math.Int, share math.LegacyDec, baseDecimals, precision uint32) (math.Int, error) {
	prod := new(big.Int).Mul(amount.BigInt(), share.BigInt())
	prod.Quo(prod, decScale)
	v, err := TruncP(prod, baseDecimals, precision)
	if err != nil {
		return math.Int{}, err
	}
	return math.NewIntFromBigInt(v), nil
}

// RuleForDay returns the last rule with FromDay on or before day. Rules are
// in increasing FromDay order.
func RuleForDay(rules []Rule, day uint32) (Rule, bool) {
	for i := len(rules) - 1; i >= 0; i-- {
		if rules[i].FromDay <= day {
			return rules[i], true
		}
	}
	return Rule{}, false
}

// Allocation returns one rule's allocation for day: the base amount, then
// each share in order, truncating after each. The rule is validated first,
// so a bad rule is an error and never a division by zero.
func Allocation(rule Rule, day, baseDecimals, precision uint32) (math.Int, error) {
	if err := ValidateRule(rule); err != nil {
		return math.Int{}, err
	}
	amount, err := baseAmount(rule.Base, day, baseDecimals, precision)
	if err != nil {
		return math.Int{}, err
	}
	for _, s := range rule.Shares {
		if amount, err = ApplyShare(amount, s, baseDecimals, precision); err != nil {
			return math.Int{}, err
		}
	}
	return amount, nil
}

func validateSchedule(b Schedule) error {
	switch {
	case b.CycleYears == 0 && b.CycleDays < 1:
		return types.ErrInvalidLimitRule.Wrap("cycle_days must be at least 1")
	case b.CycleYears != 0 && b.CycleDays != 0:
		return types.ErrInvalidLimitRule.Wrapf("cycle_days %d and cycle_years %d are both set; a schedule has one", b.CycleDays, b.CycleYears)
	case b.CycleYears > MaxCycleYears:
		return types.ErrInvalidLimitRule.Wrapf("cycle_years %d is more than %d", b.CycleYears, MaxCycleYears)
	case b.CycleYears != 0:
		if _, m, d := civilFromDays(int64(b.OriginDay)); m == 2 && d == 29 {
			return types.ErrInvalidLimitRule.Wrap("a calendar schedule's origin_day must not be a February 29")
		}
	}
	if b.DecayNumerator == 0 || b.DecayNumerator > b.DecayDenominator {
		return types.ErrInvalidLimitRule.Wrapf("decay %d/%d must satisfy 0 < numerator <= denominator", b.DecayNumerator, b.DecayDenominator)
	}
	if b.CycleAmount.IsNil() || b.CycleAmount.IsNegative() {
		return types.ErrInvalidLimitRule.Wrap("cycle_amount must be >= 0")
	}
	return nil
}

// ValidateRule checks one rule on its own: a valid schedule with origin_day
// on or before from_day; 1 to MaxSharesPerRule shares, each in (0, 1]; and
// valid reward-type limits (types.ValidateRewardTypeLimits).
func ValidateRule(r Rule) error {
	if err := validateSchedule(r.Base); err != nil {
		return err
	}
	if r.Base.OriginDay > r.FromDay {
		return types.ErrInvalidLimitRule.Wrapf("origin_day %d is after from_day %d", r.Base.OriginDay, r.FromDay)
	}
	if len(r.Shares) == 0 {
		return types.ErrInvalidLimitRule.Wrap("a limit rule needs at least one share")
	}
	if len(r.Shares) > MaxSharesPerRule {
		return types.ErrInvalidLimitRule.Wrapf("%d shares, more than %d", len(r.Shares), MaxSharesPerRule)
	}
	for i, s := range r.Shares {
		if !types.ValidShare(s) {
			return types.ErrInvalidLimitRule.Wrapf("share %d (%s) is outside (0, 1]", i, s)
		}
	}
	return types.ValidateRewardTypeLimits(r.RewardTypeLimits)
}

// ValidateRules checks one type's rules: at least one, at most
// MaxRulesPerType, from_day strictly increasing, every rule valid.
func ValidateRules(rules []Rule) error {
	if len(rules) == 0 {
		return types.ErrInvalidLimitRule.Wrap("a distribution type needs at least one limit rule")
	}
	if len(rules) > MaxRulesPerType {
		return types.ErrInvalidLimitRule.Wrapf("%d limit rules, more than %d", len(rules), MaxRulesPerType)
	}
	for i, r := range rules {
		if i > 0 && r.FromDay <= rules[i-1].FromDay {
			return types.ErrInvalidLimitRule.Wrapf("rule %d from_day %d is not after the previous rule's %d", i, r.FromDay, rules[i-1].FromDay)
		}
		if err := ValidateRule(r); err != nil {
			return err
		}
	}
	return nil
}

// CheckShares is the check that types sharing a schedule cannot together
// exceed it: for types whose base schedules are identical, the products of
// their shares must sum to at most 1 on every day where their rules overlap.
// A type counts from its first rule. The check walks every day on which any
// type's rule changes, so every overlapping range is covered.
func CheckShares(byType map[string][]Rule) error {
	ids := make([]string, 0, len(byType))
	boundaries := map[uint32]struct{}{}
	for id, rules := range byType {
		ids = append(ids, id)
		for _, r := range rules {
			boundaries[r.FromDay] = struct{}{}
		}
	}
	sort.Strings(ids)
	days := make([]uint32, 0, len(boundaries))
	for d := range boundaries {
		days = append(days, d)
	}
	sort.Slice(days, func(i, j int) bool { return days[i] < days[j] })

	one := big.NewRat(1, 1)
	for _, d := range days {
		sums := map[string]*big.Rat{}
		members := map[string][]string{}
		for _, id := range ids {
			r, ok := RuleForDay(byType[id], d)
			if !ok {
				continue
			}
			key := scheduleKey(r.Base)
			prod := big.NewRat(1, 1)
			for _, s := range r.Shares {
				prod.Mul(prod, new(big.Rat).SetFrac(s.BigInt(), decScale))
			}
			if sums[key] == nil {
				sums[key] = new(big.Rat)
			}
			sums[key].Add(sums[key], prod)
			members[key] = append(members[key], id)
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
				return types.ErrInvalidLimitRule.Wrapf("from %s, types %v sharing one schedule sum their shares to %s, over 1",
					types.DateFromDay(d), members[key], s.FloatString(18))
			}
		}
	}
	return nil
}

func scheduleKey(b Schedule) string {
	amt := "nil"
	if !b.CycleAmount.IsNil() {
		amt = b.CycleAmount.String()
	}
	return fmt.Sprintf("%d/%s/%d/%d/%d/%d", b.OriginDay, amt, b.CycleDays, b.CycleYears, b.DecayNumerator, b.DecayDenominator)
}
