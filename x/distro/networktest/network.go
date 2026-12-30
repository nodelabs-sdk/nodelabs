// Package networktest is the distro module's test helper for networks
// (Technical reference 12.5): a network calls CheckNetwork from its own tests
// with its coded definitions, a written-out copy of its algorithms, its
// limit rules, its summary check, its tree formats and amounts of its
// schedule written out in the test, so a mistake the module would refuse at start-up, or meet only
// on a later date, is caught before release.
package networktest

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// ScheduleAmount is one day of a network's schedule as its test writes it
// out, in base units: the most the network can emit on Day, every
// distribution type together (LimitRules.AllocationForDay), and the most it
// can emit from its schedule's first day through Day
// (LimitRules.AllocationThroughDay). Write the amounts out as literals,
// never worked out from the schedule's own constants, so a mistake in the
// schedule's code fails the test (D-199).
type ScheduleAmount struct {
	Day        uint32
	ForDay     math.Int
	ThroughDay math.Int
}

// CheckNetwork is the test helper of Technical reference 12.5. It takes the
// network's coded definitions (its config and its algorithms, D-192), a copy
// of those algorithms written out in the test, its limit rules, its summary
// check, its SDK Tree Format versions (the list it gives the keeper),
// amounts of its schedule written out in the test (at least one), and,
// optionally, its genesis. It reports every problem it finds, not just the
// first:
//
//   - each algorithm in code is, field by field, the one written out in the
//     test (CheckAlgorithmsMatch): the chain cannot see an algorithm's
//     definitions change in code, so a change must fail the build (D-192);
//   - the definitions pass the module's own checks at keeper build
//     (Config.Validate, types.NewTypeDefinitions): at least one algorithm,
//     algorithm numbers of at least 1, numbers and effective dates both
//     strictly increasing, distribution type ids and reward type ids well
//     formed and unique, every listed type with a reward type, attribute
//     fields valid, and no type listed again after an algorithm left it out
//     (D-193);
//   - the tree formats pass the keeper's check (TreeFormats.Validate: at
//     least one version, each at least 1, effective dates strictly
//     increasing), every version is one the running code supports
//     (merkle.IsSupportedFormat), and the first takes effect on or before
//     every type's first date, so no date the module handles is without a
//     version. The keeper itself starts with a version it does not support
//     (D-151): votes and claims that need it fail, which this check catches
//     before release;
//   - limit rules and a summary check are given, and the summary check's
//     reasons pass the reason rules the keeper applies
//     (types.NewSummaryCheckReasons): named like a network action, not too
//     long, not starting with "claim", none listed twice;
//   - the start-up check of the limit rules (Technical reference 12.2), as
//     the keeper makes it at genesis (types.FirstOpenDay,
//     types.ReadDistributionTypeAllocation): the rules give each type's
//     allocation on its first date not yet finalized, which is its first
//     date in code unless gs records the type's state;
//   - on each written day the rules give exactly the written amounts, and
//     the total through the day less the total through the day before is
//     the day's amount;
//   - on every written day, every algorithm's effective day and every
//     type's first date, the types that have a distribution that day each
//     have an allocation the module can use (set and not negative), and
//     together stay within the day's AllocationForDay, the check the module
//     makes at each finalization (D-165).
//
// With a genesis (gs not nil) it also checks that gs is valid for the
// algorithms (GenesisState.ValidateWithTypes), as InitGenesis would.
//
// It reads no state; a chain's own state can hold more than its genesis
// (distributions approved under an algorithm), which the module checks at
// start-up (D-194). The rules and the check are called as the module calls
// them, a panic included, which is reported as a failure.
func CheckNetwork(network types.Definitions, written []types.Algorithm, rules types.LimitRules, check types.SummaryCheck,
	formats types.TreeFormats, schedule []ScheduleAmount, gs *types.GenesisState,
) error {
	var errs []error
	if err := CheckAlgorithmsMatch(network.Algorithms, written); err != nil {
		errs = append(errs, err)
	}
	if err := network.Config.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("config: %w", err))
	}
	if len(network.Algorithms) == 0 {
		errs = append(errs, errors.New("algorithms: none is given: a network defines at least one"))
	}
	defs, defsErr := types.NewTypeDefinitions(network.Algorithms, network.Config.Limits.AllowLongRewardTypeIds)
	if defsErr != nil {
		errs = append(errs, fmt.Errorf("algorithms: %w", defsErr))
	}
	if check == nil {
		errs = append(errs, errors.New("summary check: none is given: a network with no rules of its own passes types.NoSummaryCheck{}"))
	} else if _, err := types.NewSummaryCheckReasons(check); err != nil {
		errs = append(errs, fmt.Errorf("summary check: %w", err))
	}
	errs = append(errs, checkTreeFormats(formats, types.TypesFromAlgorithms(types.NormalizeAlgorithms(network.Algorithms)))...)
	if gs != nil && defsErr == nil {
		if err := gs.ValidateWithTypes(defs); err != nil {
			errs = append(errs, fmt.Errorf("genesis: %w", err))
		}
	}
	if rules == nil {
		return errors.Join(append(errs, errors.New("limit rules: none are given"))...)
	}
	// The types' dates as the algorithms give them, even when the
	// algorithms fail their checks, so the rules are still checked.
	distTypes := types.TypesFromAlgorithms(types.NormalizeAlgorithms(network.Algorithms))
	errs = append(errs, checkStartup(distTypes, rules, gs)...)
	errs = append(errs, checkSchedule(rules, schedule)...)
	days := map[uint32]bool{}
	for _, s := range schedule {
		days[s.Day] = true
	}
	for _, a := range network.Algorithms {
		days[a.EffectiveDay] = true
	}
	for _, t := range distTypes {
		days[t.FirstDay] = true
	}
	errs = append(errs, checkTypesWithinSchedule(distTypes, rules, slices.Sorted(maps.Keys(days)))...)
	return errors.Join(errs...)
}

// checkTreeFormats checks the network's tree formats as the keeper does at
// build (Validate), and what the keeper allows but votes and claims refuse:
// a version the running code does not support, and a type's first date
// before the first version.
func checkTreeFormats(formats types.TreeFormats, distTypes []types.TypeDates) []error {
	if err := formats.Validate(); err != nil {
		return []error{err}
	}
	var errs []error
	for _, f := range formats {
		if !merkle.IsSupportedFormat(f.Number) {
			errs = append(errs, fmt.Errorf("tree formats: version %d, from %s, is not one this code supports (%v)",
				f.Number, types.DateFromDay(f.EffectiveDay), merkle.SupportedFormatVersions))
		}
	}
	for _, t := range distTypes {
		if t.FirstDay < formats[0].EffectiveDay {
			errs = append(errs, fmt.Errorf("tree formats: distribution type %q starts on %s, before the first version takes effect on %s",
				t.Id, types.DateFromDay(t.FirstDay), types.DateFromDay(formats[0].EffectiveDay)))
		}
	}
	return errs
}

// checkStartup is the start-up check of the limit rules as the keeper makes
// it at genesis: each type's allocation on its first date not yet
// finalized, from gs's type record when it has one.
func checkStartup(distTypes []types.TypeDates, rules types.LimitRules, gs *types.GenesisState) []error {
	states := map[string]*types.DistributionType{}
	if gs != nil {
		for i := range gs.DistributionTypes {
			states[gs.DistributionTypes[i].Id] = &gs.DistributionTypes[i]
		}
	}
	var errs []error
	for _, t := range distTypes {
		day, open := types.FirstOpenDay(t, states[t.Id])
		if !open {
			continue
		}
		if _, err := types.ReadDistributionTypeAllocation(rules, t.Id, day, false); err != nil {
			errs = append(errs, fmt.Errorf("start-up: distribution type %q on its first date not yet finalized, %s: %w", t.Id, types.DateFromDay(day), err))
		}
	}
	return errs
}

// checkSchedule compares the rules' schedule with the written amounts.
func checkSchedule(rules types.LimitRules, schedule []ScheduleAmount) []error {
	if len(schedule) == 0 {
		return []error{errors.New("schedule: no amounts are written out: write out the schedule's amounts for fixed dates")}
	}
	var errs []error
	for _, s := range schedule {
		date := types.DateFromDay(s.Day)
		if s.ForDay.IsNil() || s.ThroughDay.IsNil() {
			errs = append(errs, fmt.Errorf("schedule on %s: a written amount is not set", date))
			continue
		}
		forDay, err := types.ReadAllocationForDay(rules, s.Day, false)
		if err != nil {
			errs = append(errs, fmt.Errorf("schedule on %s: %w", date, err))
		} else if !forDay.Equal(s.ForDay) {
			errs = append(errs, fmt.Errorf("schedule on %s: AllocationForDay gives %s, %s is written out", date, forDay, s.ForDay))
		}
		through, err := types.ReadAllocationThroughDay(rules, s.Day, false)
		if err != nil {
			errs = append(errs, fmt.Errorf("schedule through %s: %w", date, err))
			continue
		}
		if !through.Equal(s.ThroughDay) {
			errs = append(errs, fmt.Errorf("schedule through %s: AllocationThroughDay gives %s, %s is written out", date, through, s.ThroughDay))
		}
		if s.Day == 0 {
			continue
		}
		before, err := types.ReadAllocationThroughDay(rules, s.Day-1, false)
		if err != nil {
			errs = append(errs, fmt.Errorf("schedule through %s: %w", types.DateFromDay(s.Day-1), err))
			continue
		}
		if diff := through.Sub(before); !diff.Equal(s.ForDay) {
			errs = append(errs, fmt.Errorf("schedule on %s: the total through it less the total through the day before is %s, the day's amount is %s",
				date, diff, s.ForDay))
		}
	}
	return errs
}

// checkTypesWithinSchedule is the module's check at finalization across
// types (D-165), made on each of days: the allocations of the types with a
// distribution that day are each usable and together within the day's
// AllocationForDay.
func checkTypesWithinSchedule(distTypes []types.TypeDates, rules types.LimitRules, days []uint32) []error {
	var errs []error
	for _, d := range days {
		date := types.DateFromDay(d)
		sum, ok := math.ZeroInt(), true
		listed := false
		for _, t := range distTypes {
			if !types.CreatesDistributionFor(t, d) {
				continue
			}
			listed = true
			a, err := types.ReadDistributionTypeAllocation(rules, t.Id, d, false)
			if err != nil {
				errs = append(errs, fmt.Errorf("distribution type %q on %s: %w", t.Id, date, err))
				ok = false
				continue
			}
			sum = sum.Add(a)
		}
		if !listed || !ok {
			continue
		}
		forDay, err := types.ReadAllocationForDay(rules, d, false)
		if err != nil {
			errs = append(errs, fmt.Errorf("schedule on %s: %w", date, err))
			continue
		}
		if sum.GT(forDay) {
			errs = append(errs, fmt.Errorf("on %s the types' allocations together, %s, are over the day's AllocationForDay %s: the module would not finalize the date",
				date, sum, forDay))
		}
	}
	return errs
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
