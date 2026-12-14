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
// it from its own tests with its coded distribution types, its limit rules
// and, optionally, its genesis, so a mistake the module would refuse at
// start-up, or meet only on a later date, where it would fail votes and
// hold back approval and finalization until an upgrade fixed the rules
// (D-150), is caught before release. It reports every problem it finds,
// not just the first:
//
//   - the types pass the module's own checks (types.NewTypeDefinitions);
//   - the rules are valid, types sharing a base schedule can never
//     together exceed it, and their precision covers every date they give
//     an amount for (Rules.Validate, CheckShares, ValidatePrecision);
//   - every type has rules that apply from its start_day, and every type the
//     rules name is a type in code, since a rule for no type is never used;
//   - every reward-type limit of every rule a type uses names only that
//     type's own reward types, as the start-up check requires on the start
//     date, here for every rule, not only the first.
//
// With a genesis (gs not nil) it also checks, as InitGenesis and the
// start-up checks would:
//
//   - gs is valid for the types (GenesisState.ValidateWithTypes);
//   - the rules are written for gs's base_decimals;
//   - the first algorithm version takes effect by every type's start_day;
//   - the rules give a valid allocation and reward-type limits for each
//     type on its start_day and on each later day a rule, a version or a
//     precision step takes effect, up to the type's end_day if it has one,
//     for the version in effect that day, as the module reads them at each
//     check (D-148);
//   - on each of those days, the allocations of the types with a
//     distribution that day together are within the day's scheduled
//     emission, the check the module makes at each finalization (D-165).
//
// It reads no state; a chain's own state can hold more than its genesis
// (later versions, distributions), which the module checks at start-up.
func CheckNetwork(distTypes []types.DistributionType, rules Rules, gs *types.GenesisState) error {
	var errs []error
	defs, err := types.NewTypeDefinitions(distTypes)
	if err != nil {
		errs = append(errs, fmt.Errorf("distribution types: %w", err))
	}
	if err := rules.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("limit rules: %w", err))
	}
	defined := make(map[string]bool, len(distTypes))
	for _, t := range distTypes {
		defined[t.Id] = true
		errs = append(errs, checkTypeRules(t, rules.Types[t.Id])...)
	}
	ruleTypes := make([]string, 0, len(rules.Types))
	for id := range rules.Types {
		ruleTypes = append(ruleTypes, id)
	}
	sort.Strings(ruleTypes)
	for _, id := range ruleTypes {
		if !defined[id] {
			errs = append(errs, fmt.Errorf("limit rules name distribution type %q, which is not in code", id))
		}
	}
	if gs != nil {
		errs = append(errs, checkNetworkGenesis(distTypes, defs, rules, gs, err == nil)...)
	}
	return errors.Join(errs...)
}

// checkTypeRules checks one type's rules against the type: they apply from
// its start_day, and each limit of each rule it uses names only its reward
// types.
func checkTypeRules(t types.DistributionType, rs []Rule) []error {
	if _, ok := RuleForDay(rs, t.StartDay); !ok {
		return []error{fmt.Errorf("distribution type %q: no limit rule applies on its start_day %s", t.Id, types.DateFromDay(t.StartDay))}
	}
	own := make(map[string]bool, len(t.RewardTypes))
	for _, rt := range t.RewardTypes {
		own[rt.Id] = true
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
					errs = append(errs, fmt.Errorf("distribution type %q: the rule from %s has reward-type limit %q naming %q, which is not one of its reward types",
						t.Id, types.DateFromDay(r.FromDay), l.ID, id))
				}
			}
		}
	}
	return errs
}

// checkNetworkGenesis is CheckNetwork's checks with a genesis. defsOK says
// whether the types passed NewTypeDefinitions; validation with types that
// did not would only repeat that error.
func checkNetworkGenesis(distTypes []types.DistributionType, defs types.TypeDefinitions, rules Rules, gs *types.GenesisState, defsOK bool) []error {
	var errs []error
	if defsOK {
		if err := gs.ValidateWithTypes(defs); err != nil {
			errs = append(errs, fmt.Errorf("genesis: %w", err))
		}
	}
	es := gs.EmissionSettings
	if rules.BaseDecimals != es.BaseDecimals {
		errs = append(errs, fmt.Errorf("the limit rules are written for %d base decimals, genesis has base_decimals %d", rules.BaseDecimals, es.BaseDecimals))
		return errs
	}
	vs := gs.AlgorithmVersions
	if err := types.CheckVersionsCoverTypes(vs, distTypes); err != nil {
		errs = append(errs, err)
	}
	allDays := map[uint32]bool{}
	for _, t := range distTypes {
		rs := rules.Types[t.Id]
		if len(rs) == 0 {
			continue // reported by checkTypeRules
		}
		for _, d := range checkDays(t, rs, vs, rules.Precision) {
			allDays[d] = true
			if _, ok := versionOn(vs, d); !ok {
				continue // reported by CheckVersionsCoverTypes
			}
			p, ok := PrecisionOn(rules.Precision, d)
			if !ok {
				continue // reported by Rules.Validate
			}
			if err := checkAllocationOn(t.Id, rs, d, es.BaseDecimals, p); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return append(errs, checkScheduleOn(distTypes, rules, vs, allDays)...)
}

// checkScheduleOn is the module's check at finalization across types
// (D-165), made on each of days: the allocations of the types with a date
// that day together are within the day's scheduled emission.
func checkScheduleOn(distTypes []types.DistributionType, rules Rules, vs []types.AlgorithmVersion, days map[uint32]bool) []error {
	list := make([]uint32, 0, len(days))
	for d := range days {
		list = append(list, d)
	}
	sort.Slice(list, func(i, j int) bool { return list[i] < list[j] })
	ctx := context.Background()
	var errs []error
	for _, d := range list {
		v, ok := versionOn(vs, d)
		if !ok {
			continue
		}
		sched, err := rules.ScheduledEmission(ctx, d)
		if err != nil {
			errs = append(errs, fmt.Errorf("scheduled emission on %s: %w", types.DateFromDay(d), err))
			continue
		}
		sum := math.ZeroInt()
		for _, t := range distTypes {
			if d < t.StartDay || (t.EndDay != 0 && d > t.EndDay) {
				continue
			}
			a, err := rules.Allocation(ctx, t.Id, d, v)
			if err != nil {
				continue // reported by checkAllocationOn
			}
			sum = sum.Add(a)
		}
		if sum.GT(sched) {
			errs = append(errs, fmt.Errorf("on %s the types' allocations together, %s, are over the scheduled emission %s: the module would not finalize the date (D-165)",
				types.DateFromDay(d), sum, sched))
		}
	}
	return errs
}

// checkDays is the type's start_day and each later day on which a rule, a
// version or a precision step takes effect, to its end_day, in order.
func checkDays(t types.DistributionType, rs []Rule, vs []types.AlgorithmVersion, steps []PrecisionStep) []uint32 {
	set := map[uint32]bool{t.StartDay: true}
	add := func(d uint32) {
		if d > t.StartDay && (t.EndDay == 0 || d <= t.EndDay) {
			set[d] = true
		}
	}
	for _, r := range rs {
		add(r.FromDay)
	}
	for _, v := range vs {
		add(v.EffectiveDay)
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

// versionOn is the version in effect on day: the last whose effective day
// is on or before it. Versions are in increasing order (genesis validation).
func versionOn(vs []types.AlgorithmVersion, day uint32) (types.AlgorithmVersion, bool) {
	for i := len(vs) - 1; i >= 0; i-- {
		if vs[i].EffectiveDay <= day {
			return vs[i], true
		}
	}
	return types.AlgorithmVersion{}, false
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
