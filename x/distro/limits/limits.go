// Package limits is the emission arithmetic a network's code uses to give
// the distro module its limits (D-61, D-62): a base amount from a schedule
// that decays each cycle, shares applied to it in order, optional
// reward-type limits within it, the precision amounts are truncated to,
// which may change by date (D-170), and the network's whole schedule, every
// type together, for the module's checks of emission to date (D-164 to
// D-166). Rules implements types.LimitRules from rules written in code.
//
// Every function here is pure: it reads no state and uses exact integer
// arithmetic. The module stores nothing it is given: it asks for a date's
// limits each time it checks them, until the date is finalized (D-148), so
// a software upgrade that changes a network's rules changes the limits of
// every date not yet finalized. Rules supports every algorithm;
// Versioned ties a network's rules to algorithms (D-149).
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
// rules in increasing FromDay order, the precision amounts are truncated to
// on each date, and the network's emission schedule, every type together.
// It implements types.LimitRules.
type Rules struct {
	// BaseDecimals is the number of decimals of the reward denom's base unit
	// that the schedules' amounts are written in; the arithmetic needs it to
	// truncate to a precision. It is at most MaxBaseDecimals. The chain does
	// not record it or compare it with the reward coin: a network's tests
	// check that it is the reward coin's decimals (CheckNetwork).
	BaseDecimals uint32
	// Precision is the decimal places amounts are truncated to, by date
	// (D-170): ordered steps, each from its FromDay until the next step's.
	// Build it with FixedPrecision or PrecisionByCycles. A date before the
	// first step has no precision, and its limits and schedule cannot be
	// read.
	Precision []PrecisionStep
	// Emission is the network's emission schedule, every distribution type
	// together (D-165): ScheduledEmission is its amount for one date,
	// truncated to that date's precision, and ScheduledEmissionThrough the
	// sum of those amounts from Emission.OriginDay, its first date. The
	// types' own rules may use it as their Base with shares summing to at
	// most 1 (CheckShares), or another schedule; either way the module
	// checks at each finalization that the types' allocations on the date
	// together stay within it.
	Emission Schedule
	// Types maps a distribution type id to its rules.
	Types map[string][]Rule
}

var _ types.LimitRules = Rules{}

// MaxBaseDecimals bounds BaseDecimals. The arithmetic raises 10 to the
// power of BaseDecimals less a precision (TruncP), so a larger value is
// refused before that power is computed.
const MaxBaseDecimals = 36

// Decimals returns BaseDecimals, the decimals the rules' schedules are
// written in. Versioned.Validate compares it across entries.
func (r Rules) Decimals() uint32 { return r.BaseDecimals }

// Allocation implements types.LimitRules: the base amount of the type's rule
// for day, then each share in order, truncating after each to the precision
// of day (Precision). It gives limits for every algorithm.
func (r Rules) Allocation(_ context.Context, distributionType string, day uint32, _ uint32) (math.Int, error) {
	rule, err := r.rule(distributionType, day)
	if err != nil {
		return math.Int{}, err
	}
	p, err := r.precisionOn(day)
	if err != nil {
		return math.Int{}, err
	}
	return Allocation(rule, day, r.BaseDecimals, p)
}

// ScheduledEmission implements types.LimitRules: Emission's amount for day,
// truncated to day's precision, every type together; 0 before
// Emission.OriginDay.
func (r Rules) ScheduledEmission(_ context.Context, day uint32) (math.Int, error) {
	if err := validateSchedule(r.Emission); err != nil {
		return math.Int{}, fmt.Errorf("emission schedule: %w", err)
	}
	if day < r.Emission.OriginDay {
		return math.ZeroInt(), nil
	}
	p, err := r.precisionOn(day)
	if err != nil {
		return math.Int{}, err
	}
	return baseAmount(r.Emission, day, r.BaseDecimals, p)
}

// ScheduledEmissionThrough implements types.LimitRules: the sum of
// ScheduledEmission from Emission.OriginDay through day, inclusive; 0 before
// Emission.OriginDay (EmissionThrough). It reads no state and takes a
// bounded number of steps, whatever the day.
func (r Rules) ScheduledEmissionThrough(_ context.Context, day uint32) (math.Int, error) {
	if err := validateSchedule(r.Emission); err != nil {
		return math.Int{}, fmt.Errorf("emission schedule: %w", err)
	}
	return EmissionThrough(r.Emission, r.Precision, day, r.BaseDecimals)
}

func (r Rules) precisionOn(day uint32) (uint32, error) {
	p, ok := PrecisionOn(r.Precision, day)
	if !ok {
		return 0, types.ErrInvalidLimitRule.Wrapf("no precision step covers %s", types.DateFromDay(day))
	}
	if p > r.BaseDecimals {
		return 0, types.ErrInvalidLimitRule.Wrapf("precision %d on %s exceeds base_decimals %d", p, types.DateFromDay(day), r.BaseDecimals)
	}
	return p, nil
}

// RewardTypeLimits implements types.LimitRules: the reward-type limits of the
// type's rule for day, for every algorithm.
func (r Rules) RewardTypeLimits(_ context.Context, distributionType string, day uint32, _ uint32) ([]types.RewardTypeLimit, error) {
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

// Validate checks that BaseDecimals is at most MaxBaseDecimals, the
// emission schedule, every type's rules, that types sharing a base schedule
// can never together exceed it (CheckShares), and the precision steps
// (ValidatePrecision): in increasing FromDay order, each at most
// BaseDecimals, and the first on or before the emission schedule's first
// date and every rule's FromDay, so every date the rules or the schedule
// give an amount for has a precision. An app calls it when it is built,
// before giving the rules to the module, and refuses to start on an error.
func (r Rules) Validate() error {
	if err := checkBaseDecimals(r.BaseDecimals); err != nil {
		return err
	}
	if err := validateSchedule(r.Emission); err != nil {
		return fmt.Errorf("emission schedule: %w", err)
	}
	first := r.Emission.OriginDay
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
		if rs := r.Types[id]; rs[0].FromDay < first {
			first = rs[0].FromDay
		}
	}
	if err := ValidatePrecision(r.Precision, r.BaseDecimals, first); err != nil {
		return err
	}
	return CheckShares(r.Types)
}

// Versioned is a network's limit rules keyed by algorithm number (D-149):
// the rules for an algorithm give that algorithm's limits, and an algorithm
// with no entry is answered with types.ErrUnsupportedAlgorithm, which the
// module reports apart from other failures. A network that changes its
// limits for a new algorithm adds an entry in the upgrade that adds the
// algorithm to its code.
//
// The schedule, ScheduledEmission and ScheduledEmissionThrough, belongs to
// the network, not to an algorithm: the module asks for it with no
// algorithm and the answer may not read state, so Versioned cannot pick the
// entry of the algorithm for the date. The lowest-numbered entry that is not
// nil answers both, and Validate refuses entries that would answer
// differently, as far as it can tell (Validate).
//
// CheckNetwork takes a Rules: a network using Versioned runs it on each
// algorithm's Rules. Entries keyed under the wrong algorithm numbers are not
// found at start-up: the Algorithms query reports those algorithms with
// limits_supported false, and votes on their dates fail with
// ErrUnsupportedAlgorithm.
type Versioned map[uint32]types.LimitRules

var _ types.LimitRules = Versioned{}

// Allocation implements types.LimitRules: the entry for algorithm's
// allocation.
func (v Versioned) Allocation(ctx context.Context, distributionType string, day uint32, algorithm uint32) (math.Int, error) {
	r, err := v.entry(algorithm)
	if err != nil {
		return math.Int{}, err
	}
	return r.Allocation(ctx, distributionType, day, algorithm)
}

// RewardTypeLimits implements types.LimitRules: the entry for
// algorithm's reward-type limits.
func (v Versioned) RewardTypeLimits(ctx context.Context, distributionType string, day uint32, algorithm uint32) ([]types.RewardTypeLimit, error) {
	r, err := v.entry(algorithm)
	if err != nil {
		return nil, err
	}
	return r.RewardTypeLimits(ctx, distributionType, day, algorithm)
}

// ScheduledEmission implements types.LimitRules: the lowest-numbered entry
// that is not nil answers (Versioned).
func (v Versioned) ScheduledEmission(ctx context.Context, day uint32) (math.Int, error) {
	r, err := v.scheduleEntry()
	if err != nil {
		return math.Int{}, err
	}
	return r.ScheduledEmission(ctx, day)
}

// ScheduledEmissionThrough implements types.LimitRules: the lowest-numbered
// entry that is not nil answers (Versioned).
func (v Versioned) ScheduledEmissionThrough(ctx context.Context, day uint32) (math.Int, error) {
	r, err := v.scheduleEntry()
	if err != nil {
		return math.Int{}, err
	}
	return r.ScheduledEmissionThrough(ctx, day)
}

// scheduleEntry is the entry that answers for the schedule: the
// lowest-numbered one that is not nil.
func (v Versioned) scheduleEntry() (types.LimitRules, error) {
	for _, n := range v.versions() {
		if v[n] != nil {
			return v[n], nil
		}
	}
	return nil, types.ErrInvalidLimitRule.Wrap("versioned limit rules have no entry to give the schedule")
}

func (v Versioned) entry(algorithm uint32) (types.LimitRules, error) {
	r, ok := v[algorithm]
	if !ok || r == nil {
		return nil, types.ErrUnsupportedAlgorithm.Wrapf("no limit rules for algorithm %d", algorithm)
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

// Validate checks every entry, with its own Validate when it has one, that
// every entry that states its decimals (a Decimals method, as Rules has)
// states the same, since the schedule's amounts are shared, and that every
// entry gives the schedule the lowest-numbered entry gives, since that
// entry answers for all (Versioned): entries that are Rules must have the
// same Emission and Precision as each other; an entry of another kind must
// give the same ScheduledEmission and ScheduledEmissionThrough on every day
// where a Rules entry's schedule or precision changes, and the day before.
// With no Rules entry there is nothing to probe, and only the entries' own
// Validate applies. An app calls it when it is built and refuses to start
// on an error.
func (v Versioned) Validate() error {
	if len(v) == 0 {
		return fmt.Errorf("versioned limit rules have no entries")
	}
	var decimals uint32
	hasDecimals := false
	var ref *Rules
	var refVersion uint32
	for _, n := range v.versions() {
		r := v[n]
		if r == nil {
			return fmt.Errorf("algorithm %d: no limit rules", n)
		}
		if val, ok := r.(interface{ Validate() error }); ok {
			if err := val.Validate(); err != nil {
				return fmt.Errorf("algorithm %d: %w", n, err)
			}
		}
		if d, ok := r.(interface{ Decimals() uint32 }); ok {
			switch {
			case !hasDecimals:
				decimals, hasDecimals = d.Decimals(), true
			case d.Decimals() != decimals:
				return fmt.Errorf("algorithm %d: limit rules in %d decimals, other algorithms' in %d", n, d.Decimals(), decimals)
			}
		}
		if rr, ok := asRules(r); ok {
			if ref == nil {
				ref, refVersion = &rr, n
			} else if !sameSchedule(*ref, rr) {
				return fmt.Errorf("algorithm %d: its emission schedule or precision differs from algorithm %d's; every algorithm must give the network's one schedule",
					n, refVersion)
			}
		}
	}
	if ref == nil {
		return nil
	}
	answer, err := v.scheduleEntry()
	if err != nil {
		return err
	}
	ctx := context.Background()
	for _, n := range v.versions() {
		if _, ok := asRules(v[n]); ok {
			continue
		}
		for _, d := range scheduleProbeDays(*ref) {
			if err := sameAnswers(ctx, answer, v[n], d); err != nil {
				return fmt.Errorf("algorithm %d: %w", n, err)
			}
		}
	}
	return nil
}

// asRules returns r as a Rules when it is one, by value or by pointer.
func asRules(r types.LimitRules) (Rules, bool) {
	switch x := r.(type) {
	case Rules:
		return x, true
	case *Rules:
		if x != nil {
			return *x, true
		}
	}
	return Rules{}, false
}

// sameSchedule reports whether two Rules give the same schedule: the same
// emission schedule and the same precision steps.
func sameSchedule(a, b Rules) bool {
	if scheduleKey(a.Emission) != scheduleKey(b.Emission) || len(a.Precision) != len(b.Precision) {
		return false
	}
	for i := range a.Precision {
		if a.Precision[i] != b.Precision[i] {
			return false
		}
	}
	return true
}

// maxProbeDays bounds the days Versioned.Validate compares answers on.
const maxProbeDays = 1024

// scheduleProbeDays are the days on which r's schedule or precision changes,
// and the day before each, in order, at most maxProbeDays.
func scheduleProbeDays(r Rules) []uint32 {
	set := map[uint32]bool{}
	add := func(d uint64) {
		if d <= math32 {
			set[uint32(d)] = true
			if d > 0 {
				set[uint32(d-1)] = true
			}
		}
	}
	for _, s := range r.Precision {
		add(uint64(s.FromDay))
	}
	if validateSchedule(r.Emission) == nil {
		for n := uint32(0); n <= MaxCycles; n++ {
			start, ok := cycleStart(r.Emission, n)
			if !ok {
				break
			}
			add(start)
		}
	}
	out := make([]uint32, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	if len(out) > maxProbeDays {
		out = out[:maxProbeDays]
	}
	return out
}

// sameAnswers compares two entries' schedule answers on one day.
func sameAnswers(ctx context.Context, a, b types.LimitRules, day uint32) error {
	ea, errA := a.ScheduledEmission(ctx, day)
	eb, errB := b.ScheduledEmission(ctx, day)
	if (errA == nil) != (errB == nil) || (errA == nil && !ea.Equal(eb)) {
		return fmt.Errorf("its scheduled emission on %s differs from the schedule the versioned rules give", types.DateFromDay(day))
	}
	ta, errA := a.ScheduledEmissionThrough(ctx, day)
	tb, errB := b.ScheduledEmissionThrough(ctx, day)
	if (errA == nil) != (errB == nil) || (errA == nil && !ta.Equal(tb)) {
		return fmt.Errorf("its scheduled emission through %s differs from the schedule the versioned rules give", types.DateFromDay(day))
	}
	return nil
}

var decScale = new(big.Int).Exp(big.NewInt(10), big.NewInt(math.LegacyPrecision), nil)

// TruncP returns trunc_p(x) = floor(x / 10^(base_decimals - p)) x 10^(base_decimals - p)
// for x >= 0. A base_decimals above MaxBaseDecimals, or a precision above
// base_decimals, is an error, found before the power is computed. It is the
// only place the package raises 10 to a power of the decimals.
func TruncP(x *big.Int, baseDecimals, precision uint32) (*big.Int, error) {
	if err := checkBaseDecimals(baseDecimals); err != nil {
		return nil, err
	}
	if precision > baseDecimals {
		return nil, types.ErrInvalidLimitRule.Wrapf("precision %d exceeds base_decimals %d", precision, baseDecimals)
	}
	if x.Sign() < 0 {
		return nil, fmt.Errorf("trunc_p of a negative amount %s", x)
	}
	unit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(baseDecimals-precision)), nil)
	q := new(big.Int).Quo(x, unit)
	return q.Mul(q, unit), nil
}

// checkBaseDecimals refuses base decimals above MaxBaseDecimals.
func checkBaseDecimals(baseDecimals uint32) error {
	if baseDecimals > MaxBaseDecimals {
		return types.ErrInvalidLimitRule.Wrapf("base_decimals %d is more than %d", baseDecimals, MaxBaseDecimals)
	}
	return nil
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
	v, err := cycleDailyAmount(b, n, days, baseDecimals, precision)
	if err != nil {
		return math.Int{}, err
	}
	return math.NewIntFromBigInt(v), nil
}

// cycleDailyAmount is the base amount of every day of cycle n, days days
// long, at one precision: trunc_p(cycle_amount x num^n / (days x den^n)),
// and 0 from MaxCycles on. It is the same for every day of the cycle, which
// is what lets EmissionThrough sum a run of days in one step.
func cycleDailyAmount(b Schedule, n, days, baseDecimals, precision uint32) (*big.Int, error) {
	if n >= MaxCycles {
		return TruncP(new(big.Int), baseDecimals, precision)
	}
	en := big.NewInt(int64(n))
	num := new(big.Int).Exp(new(big.Int).SetUint64(b.DecayNumerator), en, nil)
	den := new(big.Int).Exp(new(big.Int).SetUint64(b.DecayDenominator), en, nil)
	num.Mul(num, b.CycleAmount.BigInt())
	den.Mul(den, big.NewInt(int64(days)))
	return TruncP(num.Quo(num, den), baseDecimals, precision)
}

// math32 is the largest day number.
const math32 = uint64(^uint32(0))

// cycleStart returns the first day of cycle n of a validated schedule, and
// false when it is past the largest day number.
func cycleStart(b Schedule, n uint32) (uint64, bool) {
	var start uint64
	if b.CycleYears == 0 {
		start = uint64(b.OriginDay) + uint64(n)*uint64(b.CycleDays)
	} else {
		oy, om, od := civilFromDays(int64(b.OriginDay))
		d := daysFromCivil(oy+int64(n)*int64(b.CycleYears), om, od)
		if d < 0 {
			return 0, false
		}
		start = uint64(d)
	}
	return start, start <= math32
}

// EmissionThrough is the sum of the schedule's daily amounts from its
// OriginDay through day, inclusive, each truncated to its date's precision
// (steps): 0 before OriginDay. It never loops over days. A run of days in
// one cycle at one precision has a constant daily amount, so each run is
// summed in one multiplication: the runs end at each cycle's last day and
// before each precision step, and from MaxCycles on the amount is 0. So it
// takes at most MaxCycles + len(steps) + 1 steps, for any day. A day of the
// schedule with no precision step covering it is an error.
func EmissionThrough(b Schedule, steps []PrecisionStep, day, baseDecimals uint32) (math.Int, error) {
	if err := validateSchedule(b); err != nil {
		return math.Int{}, err
	}
	total := new(big.Int)
	if day < b.OriginDay {
		return math.ZeroInt(), nil
	}
	end := uint64(day)
	for d := uint64(b.OriginDay); d <= end; {
		n, start, days, err := cycle(b, uint32(d))
		if err != nil {
			return math.Int{}, err
		}
		if n >= MaxCycles {
			break
		}
		i, ok := precisionIndex(steps, uint32(d))
		if !ok {
			return math.Int{}, types.ErrInvalidLimitRule.Wrapf("no precision step covers %s", types.DateFromDay(uint32(d)))
		}
		runEnd := uint64(start) + uint64(days) - 1
		if i+1 < len(steps) && uint64(steps[i+1].FromDay)-1 < runEnd {
			runEnd = uint64(steps[i+1].FromDay) - 1
		}
		if runEnd > end {
			runEnd = end
		}
		amount, err := cycleDailyAmount(b, n, days, baseDecimals, steps[i].Decimals)
		if err != nil {
			return math.Int{}, err
		}
		total.Add(total, amount.Mul(amount, new(big.Int).SetUint64(runEnd-d+1)))
		d = runEnd + 1
	}
	if total.BitLen() > math.MaxBitLen {
		return math.Int{}, types.ErrInvalidLimitRule.Wrap("the schedule's total emission exceeds 2^256 - 1")
	}
	return math.NewIntFromBigInt(total), nil
}

// PrecisionStep is the precision amounts are truncated to from FromDay on:
// Decimals decimal places of the reward coin, until the next step's FromDay
// (D-170).
type PrecisionStep struct {
	// FromDay is the first Unix day the step applies to.
	FromDay uint32
	// Decimals is the number of decimal places, at most the rules'
	// BaseDecimals.
	Decimals uint32
}

// MaxPrecisionSteps bounds a network's precision steps.
const MaxPrecisionSteps = 256

// FixedPrecision is one precision for every date.
func FixedPrecision(decimals uint32) []PrecisionStep {
	return []PrecisionStep{{FromDay: 0, Decimals: decimals}}
}

// PrecisionByCycles is a precision that follows schedule b's cycles: first
// decimal places for its first every cycles, from day 0 on, then one more
// decimal place at the start of every every-th cycle after, up to max. For
// example, 8 decimal places for cycles 1 to 3, then one more every 3 cycles,
// up to 18, is PrecisionByCycles(b, 8, 3, 18): 8 from day 0, 9 from the
// first day of cycle 4 (n = 3), and so on, 18 from cycle 31 (n = 30) on.
// Cycles from MaxCycles on emit nothing, so no step is made for them.
func PrecisionByCycles(b Schedule, first, every, max uint32) ([]PrecisionStep, error) {
	if err := validateSchedule(b); err != nil {
		return nil, err
	}
	if every == 0 {
		return nil, types.ErrInvalidLimitRule.Wrap("precision steps need at least 1 cycle each")
	}
	if first > max {
		return nil, types.ErrInvalidLimitRule.Wrapf("first precision %d is above the most, %d", first, max)
	}
	steps := []PrecisionStep{{FromDay: 0, Decimals: first}}
	for dec, n := first+1, uint64(every); dec <= max && n < MaxCycles; dec, n = dec+1, n+uint64(every) {
		start, ok := cycleStart(b, uint32(n))
		if !ok {
			break
		}
		steps = append(steps, PrecisionStep{FromDay: uint32(start), Decimals: dec})
	}
	return steps, nil
}

// PrecisionOn returns the precision of day: the Decimals of the last step
// whose FromDay is on or before it, and false when there is none. Steps are
// in increasing FromDay order (ValidatePrecision).
func PrecisionOn(steps []PrecisionStep, day uint32) (uint32, bool) {
	i, ok := precisionIndex(steps, day)
	if !ok {
		return 0, false
	}
	return steps[i].Decimals, true
}

func precisionIndex(steps []PrecisionStep, day uint32) (int, bool) {
	i := sort.Search(len(steps), func(i int) bool { return steps[i].FromDay > day })
	if i == 0 {
		return 0, false
	}
	return i - 1, true
}

// ValidatePrecision checks precision steps: 1 to MaxPrecisionSteps, FromDay
// strictly increasing, each Decimals at most baseDecimals, and the first
// step's FromDay on or before firstDay, the earliest date the rules give an
// amount for.
func ValidatePrecision(steps []PrecisionStep, baseDecimals, firstDay uint32) error {
	if len(steps) == 0 {
		return types.ErrInvalidLimitRule.Wrap("the rules need at least one precision step")
	}
	if len(steps) > MaxPrecisionSteps {
		return types.ErrInvalidLimitRule.Wrapf("%d precision steps, more than %d", len(steps), MaxPrecisionSteps)
	}
	for i, s := range steps {
		if i > 0 && s.FromDay <= steps[i-1].FromDay {
			return types.ErrInvalidLimitRule.Wrapf("precision step %d from_day %d is not after the previous step's %d", i, s.FromDay, steps[i-1].FromDay)
		}
		if s.Decimals > baseDecimals {
			return types.ErrInvalidLimitRule.Wrapf("precision step %d has %d decimal places, more than base_decimals %d", i, s.Decimals, baseDecimals)
		}
	}
	if steps[0].FromDay > firstDay {
		return types.ErrInvalidLimitRule.Wrapf("the first precision step starts on %s, after %s, the first date the rules give an amount for",
			types.DateFromDay(steps[0].FromDay), types.DateFromDay(firstDay))
	}
	return nil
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
