package types

import (
	"sort"
	"strings"
)

// Algorithms are defined only in each network's code and passed to the
// keeper when the app is built (D-190, D-191, D-192). Each has a number, the
// date it takes effect from, and the distribution types that have a
// distribution on its dates, each with its reward types and their attribute
// fields. Nothing about them is stored, and they change only in a software
// upgrade. A distribution type or reward type is only its id (D-195).
//
// The algorithm for a date is the one with the latest effective date on or
// before it; a date before the first algorithm has none (AlgorithmFor). A
// type's first date is the effective date of the first algorithm that lists
// it, and its last date, if it has one, the day before the first later
// algorithm that leaves it out (D-192). NewTypeDefinitions works them out
// once, when the keeper is built, and everything that needs a type's dates
// reads them from the result. A type an algorithm leaves out is never
// listed again by a later one (D-193).
//
// NewTypeDefinitions checks the algorithms on their own; the keeper checks
// them against state after genesis and at the first block after each start
// (CheckTypesAgainstState, and the check of summaries under another
// algorithm, D-194).

// TypeDefinitions is a network's algorithms, checked, with the distribution
// types worked out from them and lookups by id and by number. The zero
// value has no algorithms and no types.
type TypeDefinitions struct {
	// list is every distribution type an algorithm lists, in id order, with
	// its first and last dates worked out from the algorithms.
	list []TypeDates
	byID map[string]int
	// algorithms are the checked algorithms in number order, which is also
	// effective-date order, each with its types and reward types in id
	// order.
	algorithms []algorithmDefinition
	byNumber   map[uint32]int
	// defs are the algorithms' definitions, in the same order, which
	// AlgorithmFor reads (AlgorithmForDay).
	defs []Algorithm
	// networkActions are the network's own actions (D-182), checked by
	// WithNetworkActions; none by default.
	networkActions []NetworkAction
}

// algorithmDefinition is one checked algorithm, with its reward types by id
// and the distribution type each belongs to.
type algorithmDefinition struct {
	def         Algorithm
	rewardTypes map[string]algorithmRewardType
}

// algorithmRewardType is a reward type of an algorithm with its distribution
// type.
type algorithmRewardType struct {
	distributionType string
	rewardType       AlgorithmRewardType
}

// NewTypeDefinitions checks a network's algorithms (ValidateAlgorithms) and
// returns them with the distribution types worked out from them
// (TypesFromAlgorithms). allowLongRewardTypeIDs is the config's
// limits.allow_long_reward_type_ids: without it a reward type id longer
// than 32 bytes is refused (FB-4). The algorithms are copied, so later
// changes to the caller's slices change nothing.
func NewTypeDefinitions(algorithms []Algorithm, allowLongRewardTypeIDs bool) (TypeDefinitions, error) {
	if err := ValidateAlgorithms(algorithms, allowLongRewardTypeIDs); err != nil {
		return TypeDefinitions{}, err
	}
	sorted := NormalizeAlgorithms(algorithms)
	td := TypeDefinitions{
		list:       TypesFromAlgorithms(sorted),
		algorithms: make([]algorithmDefinition, len(sorted)),
		byNumber:   make(map[uint32]int, len(sorted)),
	}
	td.byID = make(map[string]int, len(td.list))
	for i, t := range td.list {
		td.byID[t.Id] = i
	}
	for i, a := range sorted {
		ad := algorithmDefinition{def: a, rewardTypes: map[string]algorithmRewardType{}}
		for _, dt := range a.DistributionTypes {
			for _, rt := range dt.RewardTypes {
				ad.rewardTypes[rt.Id] = algorithmRewardType{distributionType: dt.Id, rewardType: rt}
			}
		}
		td.algorithms[i] = ad
		td.byNumber[a.Number] = i
		td.defs = append(td.defs, a)
	}
	return td, nil
}

// NormalizeAlgorithms returns a deep copy of algorithms in number order,
// each with its distribution types and each type's reward types in id
// order. A reward type's attribute fields keep their declared order, which
// is the order of the attributes hash and of a claim's values. It is the
// form the keeper keeps and the queries return, and the form the test
// helper compares (CheckAlgorithmsMatch).
func NormalizeAlgorithms(algorithms []Algorithm) []Algorithm {
	out := make([]Algorithm, len(algorithms))
	for i, a := range algorithms {
		out[i] = normalizeAlgorithm(a)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}

// normalizeAlgorithm returns a deep copy of a with its distribution types
// and reward types in id order.
func normalizeAlgorithm(a Algorithm) Algorithm {
	out := Algorithm{Number: a.Number, EffectiveDay: a.EffectiveDay, DistributionTypes: make([]AlgorithmDistributionType, len(a.DistributionTypes))}
	for i, dt := range a.DistributionTypes {
		c := AlgorithmDistributionType{Id: dt.Id, RewardTypes: cloneRewardTypes(dt.RewardTypes)}
		sort.SliceStable(c.RewardTypes, func(i, j int) bool { return c.RewardTypes[i].Id < c.RewardTypes[j].Id })
		out.DistributionTypes[i] = c
	}
	sort.SliceStable(out.DistributionTypes, func(i, j int) bool { return out.DistributionTypes[i].Id < out.DistributionTypes[j].Id })
	return out
}

// cloneAlgorithm deep-copies an algorithm.
func cloneAlgorithm(a Algorithm) Algorithm {
	out := Algorithm{Number: a.Number, EffectiveDay: a.EffectiveDay, DistributionTypes: make([]AlgorithmDistributionType, len(a.DistributionTypes))}
	for i, dt := range a.DistributionTypes {
		out.DistributionTypes[i] = AlgorithmDistributionType{Id: dt.Id, RewardTypes: cloneRewardTypes(dt.RewardTypes)}
	}
	return out
}

// cloneRewardTypes deep-copies reward types.
func cloneRewardTypes(rts []AlgorithmRewardType) []AlgorithmRewardType {
	out := make([]AlgorithmRewardType, len(rts))
	for i, rt := range rts {
		out[i] = cloneRewardType(rt)
	}
	return out
}

// cloneRewardType deep-copies a reward type.
func cloneRewardType(rt AlgorithmRewardType) AlgorithmRewardType {
	rt.AttributeFields = append([]AttributeField(nil), rt.AttributeFields...)
	return rt
}

// TypeDates is a distribution type as the algorithms in a network's code
// give it (D-137, D-192): its id, and its first and last dates worked out
// from the algorithms. It is never stored, and changes only in a software
// upgrade. The type's stored record is DistributionType.
type TypeDates struct {
	// Id matches [a-z0-9_]{1,32}, for example "network".
	Id string
	// FirstDay is the type's first date, as a Unix day number: the effective
	// date of the first algorithm that lists it. It cannot change once the
	// type has distributions.
	FirstDay uint32
	// EndDay, when not 0, is the type's last date: the day before the first
	// later algorithm that leaves it out. No distribution is created after
	// it, and its existing dates carry on.
	EndDay uint32
}

// TypesFromAlgorithms works out each distribution type's first and last
// dates from algorithms, which must be in number order and pass
// ValidateAlgorithms (D-192): a type's first date is the effective date of
// the first algorithm that lists it, and its last date, if it has one, the
// day before the first later algorithm that leaves it out; EndDay 0 means
// none. The types are returned in id order.
func TypesFromAlgorithms(algorithms []Algorithm) []TypeDates {
	byID := map[string]*TypeDates{}
	var ids []string
	for _, a := range algorithms {
		listed := make(map[string]struct{}, len(a.DistributionTypes))
		for _, dt := range a.DistributionTypes {
			listed[dt.Id] = struct{}{}
			if _, seen := byID[dt.Id]; !seen {
				byID[dt.Id] = &TypeDates{Id: dt.Id, FirstDay: a.EffectiveDay}
				ids = append(ids, dt.Id)
			}
		}
		// A type listed before and left out now ends the day before. A type
		// left out never returns (D-193), so its end is set once.
		for _, id := range ids {
			t := byID[id]
			if _, ok := listed[id]; !ok && t.EndDay == 0 {
				t.EndDay = a.EffectiveDay - 1
			}
		}
	}
	sort.Strings(ids)
	out := make([]TypeDates, len(ids))
	for i, id := range ids {
		out[i] = *byID[id]
	}
	return out
}

// List returns copies of the distribution types, in id order, with their
// first and last dates.
func (td TypeDefinitions) List() []TypeDates {
	return append([]TypeDates(nil), td.list...)
}

// Len returns the number of distribution types.
func (td TypeDefinitions) Len() int { return len(td.list) }

// Get returns a copy of a distribution type with its first and last dates,
// and whether an algorithm lists it.
func (td TypeDefinitions) Get(id string) (TypeDates, bool) {
	i, ok := td.byID[id]
	if !ok {
		return TypeDates{}, false
	}
	return td.list[i], true
}

// Has reports whether an algorithm lists a distribution type.
func (td TypeDefinitions) Has(id string) bool {
	_, ok := td.byID[id]
	return ok
}

// FirstDay returns a type's first date and whether an algorithm lists it.
func (td TypeDefinitions) FirstDay(id string) (uint32, bool) {
	i, ok := td.byID[id]
	if !ok {
		return 0, false
	}
	return td.list[i].FirstDay, true
}

// EarliestFirstDay returns the earliest first date of any type, and false
// when no algorithm lists a type. The minted total is checked against the
// schedule from this date (D-166).
func (td TypeDefinitions) EarliestFirstDay() (uint32, bool) {
	if len(td.list) == 0 {
		return 0, false
	}
	first := td.list[0].FirstDay
	for _, t := range td.list[1:] {
		first = min(first, t.FirstDay)
	}
	return first, true
}

// HasAlgorithm reports whether the code defines algorithm number n.
func (td TypeDefinitions) HasAlgorithm(n uint32) bool {
	_, ok := td.byNumber[n]
	return ok
}

// Numbers returns the algorithm numbers the code defines, ascending.
func (td TypeDefinitions) Numbers() []uint32 {
	out := make([]uint32, len(td.algorithms))
	for i, a := range td.algorithms {
		out[i] = a.def.Number
	}
	return out
}

// Algorithms returns copies of every algorithm, in number order, each with
// its distribution types and reward types in id order.
func (td TypeDefinitions) Algorithms() []Algorithm {
	out := make([]Algorithm, len(td.algorithms))
	for i, a := range td.algorithms {
		out[i] = cloneAlgorithm(a.def)
	}
	return out
}

// Algorithm returns a copy of algorithm number n, and whether the code
// defines it.
func (td TypeDefinitions) Algorithm(n uint32) (Algorithm, bool) {
	i, ok := td.byNumber[n]
	if !ok {
		return Algorithm{}, false
	}
	return cloneAlgorithm(td.algorithms[i].def), true
}

// AlgorithmFor returns the number of the algorithm the code gives day: the
// one with the latest effective date on or before it (D-192). found is
// false for a date before the first algorithm. It is the one rule for
// which algorithm applies to a date, used by votes, the tally,
// finalization, claims, the limits and the queries. It reads no state.
func (td TypeDefinitions) AlgorithmFor(day uint32) (number uint32, found bool) {
	return AlgorithmForDay(td.defs, day)
}

// AlgorithmForDay returns the number of the algorithm a list of algorithms
// gives day: the one with the latest effective date on or before it (D-192),
// and found false for a date before every one. It is the rule
// TypeDefinitions.AlgorithmFor applies, for a network's own code, such as
// limit rules that change with an algorithm, to look the algorithm up from
// the day with its own list (Technical reference 14). The list need not be
// in any order. Two algorithms with the same effective date, which a valid
// list never has, give the one listed first. It reads no state.
func AlgorithmForDay(algorithms []Algorithm, day uint32) (number uint32, found bool) {
	var best uint32
	for _, a := range algorithms {
		if a.EffectiveDay <= day && (!found || a.EffectiveDay > best) {
			number, best, found = a.Number, a.EffectiveDay, true
		}
	}
	return number, found
}

// CheckAlgorithmFor checks a summary's algorithm against the code for day
// (D-194): the code defines it, else ErrUnsupportedAlgorithm, and it is
// the algorithm the code gives day, else ErrWrongAlgorithm. Votes and claims
// use it; the tally, finalization and the start-up check apply the same
// rule.
func (td TypeDefinitions) CheckAlgorithmFor(algorithm, day uint32) error {
	if !td.HasAlgorithm(algorithm) {
		return ErrUnsupportedAlgorithm.Wrapf("the running code does not define algorithm %d", algorithm)
	}
	want, ok := td.AlgorithmFor(day)
	if !ok {
		return ErrWrongAlgorithm.Wrapf("algorithm %d: the running code gives %s no algorithm", algorithm, DateFromDay(day))
	}
	if want != algorithm {
		return ErrWrongAlgorithm.Wrapf("algorithm %d is not the one the running code gives %s, %d", algorithm, DateFromDay(day), want)
	}
	return nil
}

// RewardTypes returns copies of the reward types algorithm n lists for
// distributionType, or for every distribution type when it is empty, in id
// order, and whether the code defines the algorithm. A distribution type
// the algorithm does not list has none.
func (td TypeDefinitions) RewardTypes(n uint32, distributionType string) ([]AlgorithmRewardType, bool) {
	i, ok := td.byNumber[n]
	if !ok {
		return nil, false
	}
	out := []AlgorithmRewardType{}
	for _, dt := range td.algorithms[i].def.DistributionTypes {
		if distributionType == "" || dt.Id == distributionType {
			out = append(out, cloneRewardTypes(dt.RewardTypes)...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out, true
}

// RewardType returns a copy of a reward type as algorithm n lists it, with
// the id of the distribution type it belongs to, and whether the algorithm
// lists it. An algorithm the code does not define lists none.
func (td TypeDefinitions) RewardType(n uint32, id string) (AlgorithmRewardType, string, bool) {
	i, ok := td.byNumber[n]
	if !ok {
		return AlgorithmRewardType{}, "", false
	}
	r, ok := td.algorithms[i].rewardTypes[id]
	if !ok {
		return AlgorithmRewardType{}, "", false
	}
	return cloneRewardType(r.rewardType), r.distributionType, true
}

// RewardTypeOf returns a copy of a reward type as algorithm n lists it for
// distributionType, and whether the algorithm lists it for that type: the
// rule of votes and claims (ErrUnknownRewardType). It reads no state.
func (td TypeDefinitions) RewardTypeOf(n uint32, distributionType, id string) (AlgorithmRewardType, bool) {
	rt, owner, ok := td.RewardType(n, id)
	if !ok || owner != distributionType {
		return AlgorithmRewardType{}, false
	}
	return rt, true
}

// HasRewardType reports whether algorithm n lists reward type id for
// distributionType, as RewardTypeOf does, without copying the definition.
func (td TypeDefinitions) HasRewardType(n uint32, distributionType, id string) bool {
	i, ok := td.byNumber[n]
	if !ok {
		return false
	}
	r, ok := td.algorithms[i].rewardTypes[id]
	return ok && r.distributionType == distributionType
}

// CreatesDistributionFor reports whether a type gets a distribution for day:
// day is on or after its first date and on or before its last date, if it
// has one, which is whether the algorithm for day lists it (D-192). A type's
// last date stops new dates and nothing else.
func CreatesDistributionFor(t TypeDates, day uint32) bool {
	return day >= t.FirstDay && (t.EndDay == 0 || day <= t.EndDay)
}

// LastDayThrough returns the last date up to day that a type gets a
// distribution for, as far as its last date goes: day, or the type's last
// date if it has one before day. It does not look at the first date.
func LastDayThrough(t TypeDates, day uint32) uint32 {
	if t.EndDay != 0 && t.EndDay < day {
		return t.EndDay
	}
	return day
}

// ValidateAlgorithms checks a network's algorithms on their own, the
// start-up rules that need no state (Technical reference 12). Every error
// wraps ErrInvalidTypeConfig and names what is wrong.
//
//   - Each number is at least 1 and used once, and the effective dates
//     strictly increase in number order. Each effective date is 1970-01-02
//     or later, since a type's last_finalized_day starts the day before its
//     first date.
//   - In each algorithm, each distribution type id is well formed
//     ([a-z0-9_]{1,32}) and listed once, with 1 to
//     MaxRewardTypesPerDistributionType reward types; each reward type id is
//     well formed ([a-z0-9._]{1,64}), at most 32 bytes unless
//     allowLongRewardTypeIDs (FB-4, D-175), starts with its distribution
//     type's id and a dot, and is listed once; its attribute fields are at
//     most MaxAttributeFields, with names that are set, bounded and not
//     repeated and kinds that are known, each required or optional (D-185).
//     A reward type therefore belongs to one distribution type in every
//     algorithm: its id's prefix before the first dot, since a distribution
//     type id has no dot.
//   - At most MaxDistributionTypes distribution types across every
//     algorithm.
//   - A type that an algorithm leaves out is not listed by a later one
//     (D-193).
func ValidateAlgorithms(algorithms []Algorithm, allowLongRewardTypeIDs bool) error {
	sorted := make([]Algorithm, len(algorithms))
	copy(sorted, algorithms)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Number < sorted[j].Number })
	// ended holds each type an earlier algorithm left out after listing it,
	// with the number of the algorithm that left it out.
	ended := map[string]uint32{}
	listedBefore := map[string]struct{}{}
	for i, a := range sorted {
		if a.Number == 0 {
			return ErrInvalidTypeConfig.Wrap("algorithm 0 is defined: algorithm numbers start at 1")
		}
		if a.EffectiveDay == 0 {
			return ErrInvalidTypeConfig.Wrapf("algorithm %d takes effect on 1970-01-01: an effective date must be later", a.Number)
		}
		if i > 0 {
			prev := sorted[i-1]
			if a.Number == prev.Number {
				return ErrInvalidTypeConfig.Wrapf("algorithm %d is defined twice", a.Number)
			}
			if a.EffectiveDay <= prev.EffectiveDay {
				return ErrInvalidTypeConfig.Wrapf("algorithm %d takes effect on %s, not after algorithm %d's %s: numbers and effective dates must both strictly increase",
					a.Number, DateFromDay(a.EffectiveDay), prev.Number, DateFromDay(prev.EffectiveDay))
			}
		}
		listed := make(map[string]struct{}, len(a.DistributionTypes))
		rewardIDs := map[string]struct{}{}
		for _, dt := range a.DistributionTypes {
			if err := ValidateDistributionTypeID(dt.Id); err != nil {
				return ErrInvalidTypeConfig.Wrapf("algorithm %d: %s", a.Number, err)
			}
			if _, dup := listed[dt.Id]; dup {
				return ErrInvalidTypeConfig.Wrapf("algorithm %d lists distribution type %q twice", a.Number, dt.Id)
			}
			listed[dt.Id] = struct{}{}
			if by, gone := ended[dt.Id]; gone {
				return ErrInvalidTypeConfig.Wrapf("algorithm %d lists distribution type %q, which algorithm %d left out: a type cannot return once an algorithm leaves it out",
					a.Number, dt.Id, by)
			}
			if len(dt.RewardTypes) == 0 {
				return ErrInvalidTypeConfig.Wrapf("algorithm %d lists distribution type %q with no reward types", a.Number, dt.Id)
			}
			if len(dt.RewardTypes) > MaxRewardTypesPerDistributionType {
				return ErrInvalidTypeConfig.Wrapf("algorithm %d gives distribution type %q %d reward types, more than %d",
					a.Number, dt.Id, len(dt.RewardTypes), MaxRewardTypesPerDistributionType)
			}
			for _, rt := range dt.RewardTypes {
				if err := validateRewardTypeDefinition(a.Number, dt.Id, rt, allowLongRewardTypeIDs); err != nil {
					return err
				}
				if _, dup := rewardIDs[rt.Id]; dup {
					return ErrInvalidTypeConfig.Wrapf("algorithm %d lists reward type %q twice", a.Number, rt.Id)
				}
				rewardIDs[rt.Id] = struct{}{}
			}
		}
		// Every type listed before and left out by this algorithm ends here.
		for id := range listedBefore {
			if _, ok := listed[id]; !ok {
				if _, already := ended[id]; !already {
					ended[id] = a.Number
				}
			}
		}
		for id := range listed {
			listedBefore[id] = struct{}{}
		}
		if len(listedBefore) > MaxDistributionTypes {
			return ErrInvalidTypeConfig.Wrapf("the algorithms list %d distribution types, more than %d", len(listedBefore), MaxDistributionTypes)
		}
	}
	return nil
}

// validateRewardTypeDefinition checks one reward type of distribution type
// typeID in algorithm number (D-4, FB-4, D-192).
func validateRewardTypeDefinition(number uint32, typeID string, rt AlgorithmRewardType, allowLong bool) error {
	if err := ValidateRewardTypeID(rt.Id); err != nil {
		return ErrInvalidTypeConfig.Wrapf("algorithm %d: %s", number, err)
	}
	if !allowLong && len(rt.Id) > MaxShortRewardTypeIDBytes {
		return ErrInvalidTypeConfig.Wrapf("algorithm %d: reward type %q is %d bytes, more than %d: longer reward type ids need limits.allow_long_reward_type_ids",
			number, rt.Id, len(rt.Id), MaxShortRewardTypeIDBytes)
	}
	if prefix := typeID + "."; !strings.HasPrefix(rt.Id, prefix) || len(rt.Id) == len(prefix) {
		return ErrInvalidTypeConfig.Wrapf("algorithm %d: reward type %q does not start with its distribution type's id and a dot, %q", number, rt.Id, prefix)
	}
	if len(rt.AttributeFields) > MaxAttributeFields {
		return ErrInvalidTypeConfig.Wrapf("algorithm %d: reward type %q has %d attribute fields, more than %d", number, rt.Id, len(rt.AttributeFields), MaxAttributeFields)
	}
	names := map[string]struct{}{}
	for _, f := range rt.AttributeFields {
		if f.Name == "" {
			return ErrInvalidTypeConfig.Wrapf("algorithm %d: reward type %q has an attribute field with no name", number, rt.Id)
		}
		if len(f.Name) > MaxNameBytes {
			return ErrInvalidTypeConfig.Wrapf("algorithm %d: reward type %q attribute field name is %d bytes, more than %d", number, rt.Id, len(f.Name), MaxNameBytes)
		}
		if _, dup := names[f.Name]; dup {
			return ErrInvalidTypeConfig.Wrapf("algorithm %d: reward type %q lists attribute field %q twice", number, rt.Id, f.Name)
		}
		switch f.Kind {
		case AttributeKind_ATTRIBUTE_KIND_DATE, AttributeKind_ATTRIBUTE_KIND_UINT,
			AttributeKind_ATTRIBUTE_KIND_ADDRESS, AttributeKind_ATTRIBUTE_KIND_BYTES32:
		default:
			return ErrInvalidTypeConfig.Wrapf("algorithm %d: reward type %q attribute field %q has kind %s", number, rt.Id, f.Name, f.Kind)
		}
		names[f.Name] = struct{}{}
	}
	return nil
}
