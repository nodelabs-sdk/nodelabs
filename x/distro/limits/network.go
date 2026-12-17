package limits

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// CheckNetwork is the test helper of Technical reference 12: a network calls
// it from its own tests with its coded definitions (its config and its
// algorithms, D-192), a copy of those algorithms written out in the test,
// its limit rules, the decimals of its reward coin's base unit as the
// network states them in its test, and, optionally, its genesis, so a
// mistake the module would refuse at start-up, or meet only on a later
// date, where it would fail votes and hold back approval and finalization
// until an upgrade fixed the rules (D-150), is caught before release. It
// reports every problem it finds, not just the first:
//
//   - each algorithm in code is, field by field, the one written out in the
//     test (CheckAlgorithmsMatch): the chain cannot see an algorithm's
//     definitions change in code, so a change must fail the build (D-192);
//   - the definitions pass the module's own checks (Config.Validate,
//     types.NewTypeDefinitions): algorithm numbers of at least 1, numbers
//     and effective dates both strictly increasing, distribution type ids
//     and reward type ids well formed and unique, every listed type with a
//     reward type, attribute fields valid, and no type listed again after an
//     algorithm left it out (D-193);
//   - the rules are written for the reward coin's decimals: their
//     BaseDecimals is rewardDecimals. The chain records no decimals and
//     cannot check this, and an amount written for other decimals is a
//     different number of tokens;
//   - the rules are valid, types sharing a base schedule can never
//     together exceed it, and their precision covers every date they give
//     an amount for (Rules.Validate, CheckShares, ValidatePrecision);
//   - every type has rules that apply from its first date, and every type
//     the rules name is a type in code, since a rule for no type is never
//     used;
//   - every reward-type limit of every rule a type uses names only reward
//     types some algorithm in code gives that type (FB-6).
//
// With a genesis (gs not nil) it also checks, as InitGenesis and the
// start-up checks would:
//
//   - gs is valid for the algorithms (GenesisState.ValidateWithTypes);
//   - the rules give a valid allocation and reward-type limits for each
//     type on its first date and on each later day a rule, an algorithm or
//     a precision step takes effect, up to the type's last date if it has
//     one, for the algorithm the code gives that day, as the module reads
//     them at each check (D-148), with each reward-type limit naming only
//     reward types that algorithm gives the type;
//   - on each of those days, the allocations of the types with a
//     distribution that day together are within the day's scheduled
//     emission, the check the module makes at each finalization (D-165).
//
// It reads no state; a chain's own state can hold more than its genesis
// (distributions approved under an algorithm), which the module checks at
// start-up (D-194).
func CheckNetwork(network types.Definitions, written []types.Algorithm, rules Rules, rewardDecimals uint32, gs *types.GenesisState) error {
	var errs []error
	if err := CheckAlgorithmsMatch(network.Algorithms, written); err != nil {
		errs = append(errs, err)
	}
	if rules.BaseDecimals != rewardDecimals {
		errs = append(errs, fmt.Errorf("the limit rules are written for %d decimals, the reward coin has %d", rules.BaseDecimals, rewardDecimals))
	}
	if err := network.Config.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("config: %w", err))
	}
	defs, err := types.NewTypeDefinitions(network.Algorithms, network.Config.Limits.AllowLongRewardTypeIds)
	if err != nil {
		errs = append(errs, fmt.Errorf("algorithms: %w", err))
	}
	if err := rules.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("limit rules: %w", err))
	}
	// The types' dates as the algorithms give them, even when the
	// algorithms fail their checks, so the rules are still checked.
	distTypes := types.TypeDates(types.NormalizeAlgorithms(network.Algorithms))
	defined := make(map[string]bool, len(distTypes))
	for _, t := range distTypes {
		defined[t.Id] = true
		errs = append(errs, checkTypeRules(t, network.Algorithms, rules.Types[t.Id])...)
	}
	ruleTypes := make([]string, 0, len(rules.Types))
	for id := range rules.Types {
		ruleTypes = append(ruleTypes, id)
	}
	sort.Strings(ruleTypes)
	for _, id := range ruleTypes {
		if !defined[id] {
			errs = append(errs, fmt.Errorf("limit rules name distribution type %q, which no algorithm in code lists", id))
		}
	}
	if gs != nil && err == nil {
		errs = append(errs, checkNetworkGenesis(defs, rules, gs)...)
	}
	return errors.Join(errs...)
}

// CheckAlgorithmsMatch compares a network's algorithms in code with a copy
// written out in its test, field by field, and fails naming the first
// difference (D-192): an algorithm missing from either, its effective date,
// the distribution types it lists, each type's reward types, and each
// reward type's attribute fields with their names, kinds, whether they are
// optional, and their order. The order of distribution types and of reward
// types is not compared: the module keeps both in id order. The order of
// attribute fields is, since it is the order of the attributes hash.
func CheckAlgorithmsMatch(coded, written []types.Algorithm) error {
	c, w := types.NormalizeAlgorithms(coded), types.NormalizeAlgorithms(written)
	for i := 0; i < len(c) || i < len(w); i++ {
		switch {
		case i >= len(w):
			return fmt.Errorf("algorithm %d is in code but not in the written-out copy", c[i].Number)
		case i >= len(c):
			return fmt.Errorf("algorithm %d is in the written-out copy but not in code", w[i].Number)
		case c[i].Number != w[i].Number:
			return fmt.Errorf("algorithm number %d in code, %d in the written-out copy, at position %d in number order", c[i].Number, w[i].Number, i)
		}
		if err := compareAlgorithm(c[i], w[i]); err != nil {
			return fmt.Errorf("algorithm %d differs from the written-out copy: %w", c[i].Number, err)
		}
	}
	return nil
}

// compareAlgorithm compares two normalized algorithms with the same number.
func compareAlgorithm(c, w types.Algorithm) error {
	if c.EffectiveDay != w.EffectiveDay {
		return fmt.Errorf("effective date %s in code, %s written out", types.DateFromDay(c.EffectiveDay), types.DateFromDay(w.EffectiveDay))
	}
	for i := 0; i < len(c.DistributionTypes) || i < len(w.DistributionTypes); i++ {
		switch {
		case i >= len(w.DistributionTypes):
			return fmt.Errorf("distribution type %q is listed in code but not written out", c.DistributionTypes[i].Id)
		case i >= len(c.DistributionTypes):
			return fmt.Errorf("distribution type %q is written out but not listed in code", w.DistributionTypes[i].Id)
		case c.DistributionTypes[i].Id != w.DistributionTypes[i].Id:
			return fmt.Errorf("distribution type %q in code where %q is written out", c.DistributionTypes[i].Id, w.DistributionTypes[i].Id)
		}
		cd, wd := c.DistributionTypes[i], w.DistributionTypes[i]
		for j := 0; j < len(cd.RewardTypes) || j < len(wd.RewardTypes); j++ {
			switch {
			case j >= len(wd.RewardTypes):
				return fmt.Errorf("distribution type %q: reward type %q is in code but not written out", cd.Id, cd.RewardTypes[j].Id)
			case j >= len(cd.RewardTypes):
				return fmt.Errorf("distribution type %q: reward type %q is written out but not in code", cd.Id, wd.RewardTypes[j].Id)
			case cd.RewardTypes[j].Id != wd.RewardTypes[j].Id:
				return fmt.Errorf("distribution type %q: reward type %q in code where %q is written out", cd.Id, cd.RewardTypes[j].Id, wd.RewardTypes[j].Id)
			}
			if err := compareFields(cd.RewardTypes[j].AttributeFields, wd.RewardTypes[j].AttributeFields); err != nil {
				return fmt.Errorf("distribution type %q: reward type %q: %w", cd.Id, cd.RewardTypes[j].Id, err)
			}
		}
	}
	return nil
}

// compareFields compares two reward types' attribute fields, in order.
func compareFields(c, w []types.AttributeField) error {
	for k := 0; k < len(c) || k < len(w); k++ {
		switch {
		case k >= len(w):
			return fmt.Errorf("attribute field %d (%q) is in code but not written out", k, c[k].Name)
		case k >= len(c):
			return fmt.Errorf("attribute field %d (%q) is written out but not in code", k, w[k].Name)
		case c[k].Name != w[k].Name:
			return fmt.Errorf("attribute field %d is %q in code, %q written out", k, c[k].Name, w[k].Name)
		case c[k].Kind != w[k].Kind:
			return fmt.Errorf("attribute field %q has kind %s in code, %s written out", c[k].Name, c[k].Kind, w[k].Kind)
		case c[k].Optional != w[k].Optional:
			return fmt.Errorf("attribute field %q is optional %t in code, %t written out", c[k].Name, c[k].Optional, w[k].Optional)
		}
	}
	return nil
}

// checkTypeRules checks one type's rules against the type: they apply from
// its first date, and each limit of each rule it uses names only reward
// types some algorithm in algorithms gives it. Which algorithm a rule is
// used with is checked day by day with a genesis (checkNetworkGenesis).
func checkTypeRules(t types.DistributionType, algorithms []types.Algorithm, rs []Rule) []error {
	if _, ok := RuleForDay(rs, t.StartDay); !ok {
		return []error{fmt.Errorf("distribution type %q: no limit rule applies on its first date %s", t.Id, types.DateFromDay(t.StartDay))}
	}
	own := map[string]bool{}
	for _, a := range algorithms {
		for _, g := range a.DistributionTypes {
			if g.Id != t.Id {
				continue
			}
			for _, rt := range g.RewardTypes {
				own[rt.Id] = true
			}
		}
	}
	var errs []error
	for i, r := range rs {
		if i+1 < len(rs) && rs[i+1].FromDay <= t.StartDay {
			continue // replaced before the type starts
		}
		if t.EndDay != 0 && r.FromDay > t.EndDay {
			continue // after the type's last date
		}
		for _, l := range r.RewardTypeLimits {
			for _, id := range l.RewardTypes {
				if !own[id] {
					errs = append(errs, fmt.Errorf("distribution type %q: the rule from %s has reward-type limit %q naming %q, which no algorithm in code gives it",
						t.Id, types.DateFromDay(r.FromDay), l.ID, id))
				}
			}
		}
	}
	return errs
}

// checkNetworkGenesis is CheckNetwork's checks with a genesis, for
// algorithms that passed NewTypeDefinitions.
func checkNetworkGenesis(defs types.TypeDefinitions, rules Rules, gs *types.GenesisState) []error {
	var errs []error
	if err := gs.ValidateWithTypes(defs); err != nil {
		errs = append(errs, fmt.Errorf("genesis: %w", err))
	}
	distTypes := defs.List()
	allDays := map[uint32]bool{}
	for _, t := range distTypes {
		rs := rules.Types[t.Id]
		if len(rs) == 0 {
			continue // reported by checkTypeRules
		}
		for _, d := range checkDays(t, rs, defs, rules.Precision) {
			allDays[d] = true
			n, ok := defs.AlgorithmFor(d)
			if !ok {
				continue // a type's dates are on or after the first algorithm's
			}
			p, ok := PrecisionOn(rules.Precision, d)
			if !ok {
				continue // reported by Rules.Validate
			}
			if err := checkAllocationOn(t.Id, rs, d, rules.BaseDecimals, p); err != nil {
				errs = append(errs, err)
			}
			errs = append(errs, checkLimitNamesOn(defs, t.Id, rs, d, n)...)
		}
	}
	return append(errs, checkScheduleOn(defs, rules, allDays)...)
}

// checkScheduleOn is the module's check at finalization across types
// (D-165), made on each of days: the allocations of the types with a date
// that day together are within the day's scheduled emission.
func checkScheduleOn(defs types.TypeDefinitions, rules Rules, days map[uint32]bool) []error {
	list := make([]uint32, 0, len(days))
	for d := range days {
		list = append(list, d)
	}
	sort.Slice(list, func(i, j int) bool { return list[i] < list[j] })
	ctx := context.Background()
	var errs []error
	for _, d := range list {
		n, ok := defs.AlgorithmFor(d)
		if !ok {
			continue
		}
		sched, err := rules.ScheduledEmission(ctx, d)
		if err != nil {
			errs = append(errs, fmt.Errorf("scheduled emission on %s: %w", types.DateFromDay(d), err))
			continue
		}
		sum := math.ZeroInt()
		for _, t := range defs.List() {
			if !types.CreatesDistributionFor(t, d) {
				continue
			}
			a, err := rules.Allocation(ctx, t.Id, d, n)
			if err != nil {
				continue // reported by checkAllocationOn
			}
			sum = sum.Add(a)
		}
		if sum.GT(sched) {
			errs = append(errs, fmt.Errorf("on %s the types' allocations together, %s, are over the scheduled emission %s: the module would not finalize the date",
				types.DateFromDay(d), sum, sched))
		}
	}
	return errs
}

// checkDays is the type's first date and each later day on which a rule,
// an algorithm or a precision step takes effect, to its last date, in
// order.
func checkDays(t types.DistributionType, rs []Rule, defs types.TypeDefinitions, steps []PrecisionStep) []uint32 {
	set := map[uint32]bool{t.StartDay: true}
	add := func(d uint32) {
		if d > t.StartDay && (t.EndDay == 0 || d <= t.EndDay) {
			set[d] = true
		}
	}
	for _, r := range rs {
		add(r.FromDay)
	}
	for _, a := range defs.Algorithms() {
		add(a.EffectiveDay)
	}
	for _, s := range steps {
		add(s.FromDay)
	}
	out := make([]uint32, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// checkAllocationOn checks the limits the module would read for a type's
// distribution on day: a valid allocation, valid reward-type limits, and
// each limit's amount.
func checkAllocationOn(id string, rs []Rule, day, baseDecimals, precision uint32) error {
	where := fmt.Sprintf("distribution type %q on %s", id, types.DateFromDay(day))
	r, ok := RuleForDay(rs, day)
	if !ok {
		return fmt.Errorf("%s: no limit rule applies", where)
	}
	a, err := Allocation(r, day, baseDecimals, precision)
	if err != nil {
		return fmt.Errorf("%s: allocation: %w", where, err)
	}
	if err := types.ValidateAllocation(a); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	if err := types.ValidateRewardTypeLimits(r.RewardTypeLimits); err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	for _, l := range r.RewardTypeLimits {
		if _, err := ApplyShare(a, l.Share, baseDecimals, precision); err != nil {
			return fmt.Errorf("%s: reward-type limit %q: %w", where, l.ID, err)
		}
	}
	return nil
}

// checkLimitNamesOn checks that the reward-type limits of the rule a type
// uses on day name only reward types that algorithm, the one the code gives
// that day, gives the type, as the module checks them when it reads the
// limits (FB-6).
func checkLimitNamesOn(defs types.TypeDefinitions, id string, rs []Rule, day, algorithm uint32) []error {
	r, ok := RuleForDay(rs, day)
	if !ok {
		return nil // reported by checkAllocationOn
	}
	var errs []error
	for _, l := range r.RewardTypeLimits {
		for _, rt := range l.RewardTypes {
			if _, ok := defs.RewardTypeOf(algorithm, id, rt); !ok {
				errs = append(errs, fmt.Errorf("distribution type %q on %s: reward-type limit %q names %q, which algorithm %d does not give it",
					id, types.DateFromDay(day), l.ID, rt, algorithm))
			}
		}
	}
	return errs
}
