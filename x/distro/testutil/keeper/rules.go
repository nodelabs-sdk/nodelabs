package keeper

import (
	"fmt"
	"math/big"
	"sort"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Schedule is the fixture's emission schedule: cycles of CycleDays days from
// OriginDay, CycleAmount over the first, each cycle's amount
// DecayNumerator / DecayDenominator of the one before, for at most
// maxCycles cycles. A day's amount is its cycle's amount divided by
// CycleDays, truncated to a multiple of Unit (1 when Unit is nil or zero).
// The module provides no schedule of its own (D-199): this is the tests'
// own, as a network writes its own.
type Schedule struct {
	OriginDay                        uint32
	CycleAmount                      math.Int
	CycleDays                        uint32
	DecayNumerator, DecayDenominator uint64
	Unit                             math.Int
}

// maxCycles bounds the fixture schedule's cycles: from it on the amount is 0.
const maxCycles = 256

func (s Schedule) unit() *big.Int {
	if s.Unit.IsNil() || s.Unit.IsZero() {
		return big.NewInt(1)
	}
	return s.Unit.BigInt()
}

func (s Schedule) valid() error {
	if s.CycleAmount.IsNil() || s.CycleAmount.IsNegative() || s.CycleDays == 0 || s.DecayDenominator == 0 ||
		s.DecayNumerator > s.DecayDenominator {
		return fmt.Errorf("invalid fixture schedule %+v", s)
	}
	return nil
}

// cycleDaily is the amount of every day of cycle n.
func (s Schedule) cycleDaily(n uint64) *big.Int {
	if n >= maxCycles {
		return new(big.Int)
	}
	en := new(big.Int).SetUint64(n)
	num := new(big.Int).Exp(new(big.Int).SetUint64(s.DecayNumerator), en, nil)
	den := new(big.Int).Exp(new(big.Int).SetUint64(s.DecayDenominator), en, nil)
	num.Mul(num, s.CycleAmount.BigInt())
	den.Mul(den, new(big.Int).SetUint64(uint64(s.CycleDays)))
	return truncate(num.Quo(num, den), s.unit())
}

func truncate(x, unit *big.Int) *big.Int {
	r := new(big.Int).Quo(x, unit)
	return r.Mul(r, unit)
}

// ForDay is the schedule's amount for day: 0 before OriginDay.
func (s Schedule) ForDay(day uint32) (math.Int, error) {
	if err := s.valid(); err != nil {
		return math.Int{}, err
	}
	if day < s.OriginDay {
		return math.ZeroInt(), nil
	}
	return math.NewIntFromBigInt(s.cycleDaily(uint64(day-s.OriginDay) / uint64(s.CycleDays))), nil
}

// ThroughDay is the sum of ForDay from OriginDay through day, summed per
// cycle: 0 before OriginDay.
func (s Schedule) ThroughDay(day uint32) (math.Int, error) {
	if err := s.valid(); err != nil {
		return math.Int{}, err
	}
	if day < s.OriginDay {
		return math.ZeroInt(), nil
	}
	elapsed := uint64(day-s.OriginDay) + 1
	full := elapsed / uint64(s.CycleDays)
	total := new(big.Int)
	for n := uint64(0); n < full && n < maxCycles; n++ {
		total.Add(total, new(big.Int).Mul(s.cycleDaily(n), new(big.Int).SetUint64(uint64(s.CycleDays))))
	}
	if rest := elapsed % uint64(s.CycleDays); rest > 0 {
		total.Add(total, new(big.Int).Mul(s.cycleDaily(full), new(big.Int).SetUint64(rest)))
	}
	return math.NewIntFromBigInt(total), nil
}

// Rule is one distribution type's allocation from FromDay on: Share of
// Base's amount for the day (all of it when Share is nil), truncated to a
// multiple of Base's Unit.
type Rule struct {
	FromDay uint32
	Base    Schedule
	Share   math.LegacyDec
}

// Allocation is the rule's allocation for day.
func (r Rule) Allocation(day uint32) (math.Int, error) {
	a, err := r.Base.ForDay(day)
	if err != nil || r.Share.IsNil() {
		return a, err
	}
	v := r.Share.MulInt(a).TruncateInt()
	return math.NewIntFromBigInt(truncate(v.BigInt(), r.Base.unit())), nil
}

// ruleForDay is the last of rs whose FromDay is on or before day.
func ruleForDay(rs []Rule, day uint32) (Rule, bool) {
	i := sort.Search(len(rs), func(i int) bool { return rs[i].FromDay > day })
	if i == 0 {
		return Rule{}, false
	}
	return rs[i-1], true
}

// DefaultCycleAmount is the cycle amount of DefaultRule: 365,000 base units
// over a 365-day cycle, so 1,000 a day in the first cycle.
var DefaultCycleAmount = math.NewInt(365_000)

// DefaultRule covers every day from 1970-01-02: 1,000 base units a day,
// halving every 365 days from that origin.
func DefaultRule() Rule {
	return Rule{
		FromDay: 1,
		Base:    Schedule{OriginDay: 1, CycleAmount: DefaultCycleAmount, CycleDays: 365, DecayNumerator: 1, DecayDenominator: 2},
	}
}

// DefaultEmission is the fixture's schedule: DefaultRule's shape at
// MaxDistributionTypes times its amount, so every type at DefaultRule's
// allocation together stays within it (D-165).
func DefaultEmission() Schedule {
	return Schedule{
		OriginDay: 1, CycleAmount: DefaultCycleAmount.MulRaw(types.MaxDistributionTypes), CycleDays: 365,
		DecayNumerator: 1, DecayDenominator: 2,
	}
}

// Rules is the fixture's limit rules (types.LimitRules). A type named in
// Types uses its rules; every other type uses DefaultRule, unless it is in
// Uncovered, which no rule covers. Emission is the schedule, every type
// together (AllocationForDay, AllocationThroughDay). Before, when set, runs
// first on every call to DistributionTypeAllocationForDay: a test makes the
// rules fail or panic with it, and its error is returned. BeforeSchedule
// does the same for AllocationForDay (through false) and
// AllocationThroughDay (through true). Override, when set, answers every
// method after Before or BeforeSchedule: a test gives the keeper other
// rules without rebuilding it. Calls counts the calls of
// DistributionTypeAllocationForDay.
type Rules struct {
	Types          map[string][]Rule
	Uncovered      map[string]bool
	Emission       Schedule
	Before         func(id string, day uint32) error
	BeforeSchedule func(day uint32, through bool) error
	Override       types.LimitRules
	Calls          int
}

var _ types.LimitRules = (*Rules)(nil)

// NewRules returns rules that cover every type with DefaultRule.
func NewRules() *Rules {
	return &Rules{Types: map[string][]Rule{}, Uncovered: map[string]bool{}, Emission: DefaultEmission()}
}

// AllocationForDay implements types.LimitRules.
func (r *Rules) AllocationForDay(day uint32) (math.Int, error) {
	if r.BeforeSchedule != nil {
		if err := r.BeforeSchedule(day, false); err != nil {
			return math.Int{}, err
		}
	}
	if r.Override != nil {
		return r.Override.AllocationForDay(day)
	}
	return r.Emission.ForDay(day)
}

// AllocationThroughDay implements types.LimitRules.
func (r *Rules) AllocationThroughDay(day uint32) (math.Int, error) {
	if r.BeforeSchedule != nil {
		if err := r.BeforeSchedule(day, true); err != nil {
			return math.Int{}, err
		}
	}
	if r.Override != nil {
		return r.Override.AllocationThroughDay(day)
	}
	return r.Emission.ThroughDay(day)
}

// DistributionTypeAllocationForDay implements types.LimitRules.
func (r *Rules) DistributionTypeAllocationForDay(id string, day uint32) (math.Int, error) {
	r.Calls++
	if r.Before != nil {
		if err := r.Before(id, day); err != nil {
			return math.Int{}, err
		}
	}
	if r.Override != nil {
		return r.Override.DistributionTypeAllocationForDay(id, day)
	}
	rs, ok := r.Types[id]
	if !ok {
		if r.Uncovered[id] {
			return math.Int{}, fmt.Errorf("no limit rules for distribution type %q", id)
		}
		rs = []Rule{DefaultRule()}
	}
	rule, ok := ruleForDay(rs, day)
	if !ok {
		return math.Int{}, fmt.Errorf("no limit rule of %q applies to %s", id, types.DateFromDay(day))
	}
	return rule.Allocation(day)
}

// SummaryCheck is the fixture's summary check (types.SummaryCheck). List is
// what Reasons gives; the keeper reads it once, when it is built, so a test
// sets it before SetSummaryCheck. Check, when set, answers CheckSummary;
// while it is nil the check gives no reason. Calls records every call, with
// the summary the check was given.
type SummaryCheck struct {
	List  []string
	Check func(distributionType string, day uint32, summary *types.DistributionSummary) ([]string, error)
	Calls []SummaryCheckCall
}

// SummaryCheckCall is one call of a SummaryCheck.
type SummaryCheckCall struct {
	DistributionType string
	Day              uint32
	Summary          types.DistributionSummary
}

var _ types.SummaryCheck = (*SummaryCheck)(nil)

// Reasons implements types.SummaryCheck.
func (c *SummaryCheck) Reasons() []string { return c.List }

// CheckSummary implements types.SummaryCheck. Check is given a pointer to
// the summary the module passed, so a test can try to change it.
func (c *SummaryCheck) CheckSummary(distributionType string, day uint32, summary types.DistributionSummary) ([]string, error) {
	c.Calls = append(c.Calls, SummaryCheckCall{DistributionType: distributionType, Day: day, Summary: summary})
	if c.Check == nil {
		return nil, nil
	}
	return c.Check(distributionType, day, &summary)
}
