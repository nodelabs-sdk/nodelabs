package types_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// codedAlgorithms defines three algorithms. Algorithm 1, from day 100,
// gives staking a validator and a delegator reward and network a node
// reward with one date field. Algorithm 2, from day 150, leaves the
// delegator reward out, gives the node reward a second, optional field, and
// adds the type extra. Algorithm 3, from day 201, leaves network out, so
// network's last date is day 200.
func codedAlgorithms() []types.Algorithm {
	since := types.AttributeField{Name: "since", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE}
	index := types.AttributeField{Name: "index", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT, Optional: true}
	return []types.Algorithm{
		{Number: 1, EffectiveDay: 100, DistributionTypes: []types.AlgorithmDistributionType{
			{Id: "staking", RewardTypes: []types.AlgorithmRewardType{{Id: "staking.validator"}, {Id: "staking.delegator"}}},
			{Id: "network", RewardTypes: []types.AlgorithmRewardType{{Id: "network.node", AttributeFields: []types.AttributeField{since}}}},
		}},
		{Number: 2, EffectiveDay: 150, DistributionTypes: []types.AlgorithmDistributionType{
			{Id: "network", RewardTypes: []types.AlgorithmRewardType{{Id: "network.node", AttributeFields: []types.AttributeField{since, index}}}},
			{Id: "staking", RewardTypes: []types.AlgorithmRewardType{{Id: "staking.validator"}}},
			{Id: "extra", RewardTypes: []types.AlgorithmRewardType{{Id: "extra.reward"}}},
		}},
		{Number: 3, EffectiveDay: 201, DistributionTypes: []types.AlgorithmDistributionType{
			{Id: "staking", RewardTypes: []types.AlgorithmRewardType{{Id: "staking.validator"}}},
			{Id: "extra", RewardTypes: []types.AlgorithmRewardType{{Id: "extra.reward"}}},
		}},
	}
}

// TestTypeDefinitions: the algorithms are checked and copied, the types'
// dates are worked out from them, and the lookups work by type, by
// algorithm and by reward type within an algorithm (FB-6, D-192).
func TestTypeDefinitions(t *testing.T) {
	as := codedAlgorithms()
	defs, err := types.NewTypeDefinitions(as, false)
	require.NoError(t, err)
	require.Equal(t, 3, defs.Len())
	require.Equal(t, []string{"extra", "network", "staking"}, typeIDs(defs.List()), "sorted by id")
	as[0].EffectiveDay = 1
	as[1].DistributionTypes[0].RewardTypes[0].AttributeFields[0].Name = "changed"
	got, ok := defs.Get("staking")
	require.True(t, ok)
	require.Equal(t, uint32(100), got.FirstDay, "a later change to the caller's slice changes nothing")
	require.True(t, defs.Has("network"))
	require.False(t, defs.Has("other"))

	require.Equal(t, []uint32{1, 2, 3}, defs.Numbers())
	require.True(t, defs.HasAlgorithm(1))
	require.True(t, defs.HasAlgorithm(3))
	require.False(t, defs.HasAlgorithm(4))
	require.False(t, defs.HasAlgorithm(0))

	// One reward type, two definitions: each algorithm's own.
	rt, typ, ok := defs.RewardType(1, "network.node")
	require.True(t, ok)
	require.Equal(t, "network", typ)
	require.Equal(t, []types.AttributeField{{Name: "since", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE}}, rt.AttributeFields)
	rt2, ok := defs.RewardTypeOf(2, "network", "network.node")
	require.True(t, ok)
	require.Equal(t, "since", rt2.AttributeFields[0].Name, "a later change to the caller's slice changes nothing")
	require.Len(t, rt2.AttributeFields, 2)
	require.True(t, rt2.AttributeFields[1].Optional)
	rt2.AttributeFields[0].Name = "mutated"
	again, _ := defs.RewardTypeOf(2, "network", "network.node")
	require.Equal(t, "since", again.AttributeFields[0].Name, "lookups return copies")

	// A reward type applies only where its algorithm lists it, for its own
	// distribution type.
	_, ok = defs.RewardTypeOf(1, "staking", "staking.delegator")
	require.True(t, ok)
	_, ok = defs.RewardTypeOf(2, "staking", "staking.delegator")
	require.False(t, ok, "algorithm 2 leaves it out")
	_, ok = defs.RewardTypeOf(3, "network", "network.node")
	require.False(t, ok, "algorithm 3 leaves its type out")
	_, ok = defs.RewardTypeOf(1, "network", "staking.validator")
	require.False(t, ok, "another type's reward type")
	_, ok = defs.RewardTypeOf(4, "staking", "staking.validator")
	require.False(t, ok, "an algorithm the code does not define lists none")
	// HasRewardType answers as RewardTypeOf does.
	for _, c := range []struct {
		n       uint32
		typ, id string
	}{
		{1, "staking", "staking.delegator"}, {2, "staking", "staking.delegator"}, {3, "network", "network.node"},
		{1, "network", "staking.validator"}, {4, "staking", "staking.validator"}, {2, "network", "network.node"},
		{1, "network", "network.other"},
	} {
		_, ok := defs.RewardTypeOf(c.n, c.typ, c.id)
		require.Equal(t, ok, defs.HasRewardType(c.n, c.typ, c.id), "%d %s %s", c.n, c.typ, c.id)
	}
	_, _, ok = defs.RewardType(1, "network.other")
	require.False(t, ok)

	a2, ok := defs.Algorithm(2)
	require.True(t, ok)
	require.Equal(t, uint32(150), a2.EffectiveDay)
	require.Equal(t, []string{"extra", "network", "staking"}, algoTypeIDs(a2), "types in id order")
	_, ok = defs.Algorithm(4)
	require.False(t, ok)
	require.Len(t, defs.Algorithms(), 3)

	var zero types.TypeDefinitions
	require.Equal(t, 0, zero.Len())
	require.False(t, zero.Has("network"))
	require.False(t, zero.HasAlgorithm(1))
	require.Empty(t, zero.Numbers())
	_, found := zero.AlgorithmFor(100)
	require.False(t, found)
}

// TestTypeDates: over three algorithms, a type's first date is the
// effective date of the first algorithm that lists it, and its last date
// the day before the first later one that leaves it out (D-192): staking
// from algorithm 1 with no last date, extra added by algorithm 2, network
// left out by algorithm 3.
func TestTypeDates(t *testing.T) {
	defs, err := types.NewTypeDefinitions(codedAlgorithms(), false)
	require.NoError(t, err)
	require.Equal(t, []types.TypeDates{
		{Id: "extra", FirstDay: 150},
		{Id: "network", FirstDay: 100, EndDay: 200},
		{Id: "staking", FirstDay: 100},
	}, defs.List())
	first, ok := defs.EarliestFirstDay()
	require.True(t, ok)
	require.Equal(t, uint32(100), first)

	// No distribution before a type's first date or after its last.
	network, _ := defs.Get("network")
	extra, _ := defs.Get("extra")
	for _, c := range []struct {
		t    types.TypeDates
		day  uint32
		want bool
	}{
		{network, 99, false}, {network, 100, true}, {network, 200, true}, {network, 201, false},
		{extra, 149, false}, {extra, 150, true}, {extra, 10_000, true},
	} {
		require.Equal(t, c.want, types.CreatesDistributionFor(c.t, c.day), "%s on %d", c.t.Id, c.day)
	}
	// A type is given a date exactly when the algorithm for that date lists it.
	for day := uint32(100); day <= 260; day++ {
		n, found := defs.AlgorithmFor(day)
		require.True(t, found)
		a, _ := defs.Algorithm(n)
		for _, typ := range defs.List() {
			require.Equal(t, slicesContains(algoTypeIDs(a), typ.Id), types.CreatesDistributionFor(typ, day), "%s on %d", typ.Id, day)
		}
	}
}

// TestAlgorithmFor: the algorithm for a date is the one with the latest
// effective date on or before it, and a date before the first has none,
// at and around each effective date. CheckAlgorithmFor refuses an
// algorithm the code does not define with ErrUnsupportedAlgorithm and any
// other with ErrWrongAlgorithm (D-194).
func TestAlgorithmFor(t *testing.T) {
	defs, err := types.NewTypeDefinitions(codedAlgorithms(), false)
	require.NoError(t, err)
	for _, c := range []struct {
		day   uint32
		want  uint32
		found bool
	}{
		{0, 0, false}, {99, 0, false},
		{100, 1, true}, {101, 1, true}, {149, 1, true},
		{150, 2, true}, {151, 2, true}, {200, 2, true},
		{201, 3, true}, {202, 3, true}, {^uint32(0), 3, true},
	} {
		n, found := defs.AlgorithmFor(c.day)
		require.Equal(t, c.found, found, "day %d", c.day)
		require.Equal(t, c.want, n, "day %d", c.day)
		// The exported helper a network calls with its own list gives the
		// same, in any order.
		list := codedAlgorithms()
		n, found = types.AlgorithmForDay(list, c.day)
		require.Equal(t, c.found, found, "day %d", c.day)
		require.Equal(t, c.want, n, "day %d", c.day)
		for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
			list[i], list[j] = list[j], list[i]
		}
		n, found = types.AlgorithmForDay(list, c.day)
		require.Equal(t, c.found, found, "day %d, reversed", c.day)
		require.Equal(t, c.want, n, "day %d, reversed", c.day)
		for m := uint32(0); m <= 4; m++ {
			err := defs.CheckAlgorithmFor(m, c.day)
			switch {
			case !defs.HasAlgorithm(m):
				require.ErrorIs(t, err, types.ErrUnsupportedAlgorithm, "algorithm %d on %d", m, c.day)
			case !c.found || m != c.want:
				require.ErrorIs(t, err, types.ErrWrongAlgorithm, "algorithm %d on %d", m, c.day)
			default:
				require.NoError(t, err)
			}
		}
	}
	// The algorithms may be given in any order.
	as := codedAlgorithms()
	as[0], as[2] = as[2], as[0]
	shuffled, err := types.NewTypeDefinitions(as, false)
	require.NoError(t, err)
	n, _ := shuffled.AlgorithmFor(160)
	require.Equal(t, uint32(2), n)
	require.Equal(t, defs.List(), shuffled.List())
}

func ids(rts []types.AlgorithmRewardType) []string {
	out := make([]string, len(rts))
	for i, rt := range rts {
		out[i] = rt.Id
	}
	return out
}

func typeIDs(ts []types.TypeDates) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Id
	}
	return out
}

func algoTypeIDs(a types.Algorithm) []string {
	out := make([]string, len(a.DistributionTypes))
	for i, t := range a.DistributionTypes {
		out[i] = t.Id
	}
	return out
}

func slicesContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// TestCreatesDistributionFor: a type gets dates from its first date through
// its last date, if it has one.
func TestCreatesDistributionFor(t *testing.T) {
	open := types.TypeDates{Id: "a", FirstDay: 100}
	require.False(t, types.CreatesDistributionFor(open, 99))
	require.True(t, types.CreatesDistributionFor(open, 100))
	require.True(t, types.CreatesDistributionFor(open, 1_000_000))
	ended := types.TypeDates{Id: "a", FirstDay: 100, EndDay: 102}
	require.True(t, types.CreatesDistributionFor(ended, 102))
	require.False(t, types.CreatesDistributionFor(ended, 103))
}

// TestValidateAlgorithms covers the start-up rules that need no state
// (Technical reference 12), each broken alone: numbers and effective dates,
// malformed and repeated ids, a type with no reward types, reward types and
// their attribute fields, and a type listed again after an algorithm left
// it out (D-193).
func TestValidateAlgorithms(t *testing.T) {
	require.NoError(t, types.ValidateAlgorithms(codedAlgorithms(), false))
	require.NoError(t, types.ValidateAlgorithms(nil, false))
	// Algorithm 1's first reward type of its first type (staking.validator),
	// and its network reward type.
	first := func(as []types.Algorithm) *types.AlgorithmRewardType {
		return &as[0].DistributionTypes[0].RewardTypes[0]
	}
	node := func(as []types.Algorithm) *types.AlgorithmRewardType {
		return &as[0].DistributionTypes[1].RewardTypes[0]
	}
	cases := map[string]struct {
		mutate func(as []types.Algorithm) []types.Algorithm
		want   string
	}{
		"number 0": {func(as []types.Algorithm) []types.Algorithm { as[0].Number = 0; return as }, "numbers start at 1"},
		"number repeated": {func(as []types.Algorithm) []types.Algorithm { as[1].Number = 1; return as },
			"algorithm 1 is defined twice"},
		"effective day 0": {func(as []types.Algorithm) []types.Algorithm { as[0].EffectiveDay = 0; return as },
			"takes effect on 1970-01-01"},
		"effective dates not increasing": {func(as []types.Algorithm) []types.Algorithm { as[1].EffectiveDay = 100; return as },
			"numbers and effective dates must both strictly increase"},
		"effective dates decreasing with the numbers": {func(as []types.Algorithm) []types.Algorithm {
			as[1].EffectiveDay, as[2].EffectiveDay = 210, 160
			return as
		}, "numbers and effective dates must both strictly increase"},
		"type id malformed": {func(as []types.Algorithm) []types.Algorithm { as[0].DistributionTypes[0].Id = "Staking"; return as },
			"algorithm 1"},
		"type id empty": {func(as []types.Algorithm) []types.Algorithm { as[0].DistributionTypes[0].Id = ""; return as },
			"algorithm 1"},
		"type id too long": {func(as []types.Algorithm) []types.Algorithm {
			as[0].DistributionTypes[0].Id = strings.Repeat("a", 33)
			return as
		}, "algorithm 1"},
		"type id repeated": {func(as []types.Algorithm) []types.Algorithm {
			as[1].DistributionTypes = append(as[1].DistributionTypes, types.AlgorithmDistributionType{
				Id: "network", RewardTypes: []types.AlgorithmRewardType{{Id: "network.other"}}})
			return as
		}, `algorithm 2 lists distribution type "network" twice`},
		"a type with no reward types": {func(as []types.Algorithm) []types.Algorithm {
			as[1].DistributionTypes[2].RewardTypes = nil
			return as
		}, `algorithm 2 lists distribution type "extra" with no reward types`},
		"a type listed again after it was left out": {func(as []types.Algorithm) []types.Algorithm {
			return append(as, types.Algorithm{Number: 4, EffectiveDay: 300, DistributionTypes: []types.AlgorithmDistributionType{
				{Id: "network", RewardTypes: []types.AlgorithmRewardType{{Id: "network.node"}}},
			}})
		}, `algorithm 4 lists distribution type "network", which algorithm 3 left out`},
		"reward id malformed":                 {func(as []types.Algorithm) []types.Algorithm { first(as).Id = "staking.Validator"; return as }, "algorithm 1"},
		"reward id without its type's prefix": {func(as []types.Algorithm) []types.Algorithm { first(as).Id = "stakingx.validator"; return as }, "does not start with"},
		"reward id only the prefix":           {func(as []types.Algorithm) []types.Algorithm { first(as).Id = "staking."; return as }, "algorithm 1"},
		"reward id of another type":           {func(as []types.Algorithm) []types.Algorithm { first(as).Id = "network.node"; return as }, "does not start with"},
		"reward id repeated in an algorithm": {func(as []types.Algorithm) []types.Algorithm {
			as[0].DistributionTypes[0].RewardTypes[1].Id = "staking.validator"
			return as
		}, `algorithm 1 lists reward type "staking.validator" twice`},
		"reward id over 32 bytes with the limit": {func(as []types.Algorithm) []types.Algorithm {
			first(as).Id = "staking." + strings.Repeat("v", 25)
			return as
		}, "limits.allow_long_reward_type_ids"},
		"reward id over 64 bytes": {func(as []types.Algorithm) []types.Algorithm {
			first(as).Id = "staking." + strings.Repeat("v", 57)
			return as
		}, "algorithm 1"},
		"too many reward types": {func(as []types.Algorithm) []types.Algorithm {
			g := &as[0].DistributionTypes[0]
			g.RewardTypes = nil
			for i := 0; i <= types.MaxRewardTypesPerDistributionType; i++ {
				g.RewardTypes = append(g.RewardTypes, types.AlgorithmRewardType{Id: fmt.Sprintf("staking.r%d", i)})
			}
			return as
		}, "reward types, more than"},
		"attribute field unnamed": {func(as []types.Algorithm) []types.Algorithm {
			first(as).AttributeFields = []types.AttributeField{{Name: "", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
			return as
		}, "does not match [a-z0-9_]{1,64}"},
		"attribute field name with a comma": {func(as []types.Algorithm) []types.Algorithm {
			first(as).AttributeFields = []types.AttributeField{{Name: "a,b", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
			return as
		}, "does not match [a-z0-9_]{1,64}"},
		"attribute field name with an equals sign": {func(as []types.Algorithm) []types.Algorithm {
			first(as).AttributeFields = []types.AttributeField{{Name: "a=b", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
			return as
		}, "does not match [a-z0-9_]{1,64}"},
		"attribute field name with a capital letter": {func(as []types.Algorithm) []types.Algorithm {
			first(as).AttributeFields = []types.AttributeField{{Name: "Since", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
			return as
		}, "does not match [a-z0-9_]{1,64}"},
		"attribute field name with a space": {func(as []types.Algorithm) []types.Algorithm {
			first(as).AttributeFields = []types.AttributeField{{Name: "node since", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
			return as
		}, "does not match [a-z0-9_]{1,64}"},
		"attribute field name of 65 characters": {func(as []types.Algorithm) []types.Algorithm {
			first(as).AttributeFields = []types.AttributeField{{Name: strings.Repeat("a", 65), Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
			return as
		}, "does not match [a-z0-9_]{1,64}"},
		"attribute field repeated": {func(as []types.Algorithm) []types.Algorithm {
			f := types.AttributeField{Name: "a", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}
			first(as).AttributeFields = []types.AttributeField{f, f}
			return as
		}, "algorithm 1"},
		"optional field repeating a required one's name": {func(as []types.Algorithm) []types.Algorithm {
			node(as).AttributeFields = append(node(as).AttributeFields,
				types.AttributeField{Name: "since", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT, Optional: true})
			return as
		}, "algorithm 1"},
		"attribute kind unspecified": {func(as []types.Algorithm) []types.Algorithm {
			first(as).AttributeFields = []types.AttributeField{{Name: "a"}}
			return as
		}, "algorithm 1"},
	}
	for name, c := range cases {
		as := c.mutate(codedAlgorithms())
		err := types.ValidateAlgorithms(as, false)
		require.ErrorIs(t, err, types.ErrInvalidConfig, name)
		require.ErrorContains(t, err, c.want, name)
		_, err = types.NewTypeDefinitions(as, false)
		require.ErrorIs(t, err, types.ErrInvalidConfig, name)
	}
	// The longest name, and digits and underscores, are accepted.
	for _, name := range []string{strings.Repeat("a", 64), "node_since_2", "0"} {
		as := codedAlgorithms()
		first(as).AttributeFields = []types.AttributeField{{Name: name, Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
		require.NoError(t, types.ValidateAlgorithms(as, false), name)
	}
	many := types.Algorithm{Number: 1, EffectiveDay: 1}
	for i := 0; i <= types.MaxDistributionTypes; i++ {
		id := fmt.Sprintf("t%d", i)
		many.DistributionTypes = append(many.DistributionTypes, types.AlgorithmDistributionType{
			Id: id, RewardTypes: []types.AlgorithmRewardType{{Id: id + ".r"}}})
	}
	require.ErrorIs(t, types.ValidateAlgorithms([]types.Algorithm{many}, false), types.ErrInvalidConfig, "too many types")
	many.DistributionTypes = many.DistributionTypes[:types.MaxDistributionTypes]
	require.NoError(t, types.ValidateAlgorithms([]types.Algorithm{many}, false))
}

// TestRewardTypeIDLength: with the limit (the default config), a reward type
// id of 33 bytes is refused and one of 32 accepted; without it, ids up to 64
// bytes are accepted (FB-4). The limit is the config's.
func TestRewardTypeIDLength(t *testing.T) {
	with := func(id string) []types.Algorithm {
		return []types.Algorithm{{Number: 1, EffectiveDay: 100, DistributionTypes: []types.AlgorithmDistributionType{
			{Id: "staking", RewardTypes: []types.AlgorithmRewardType{{Id: id}}},
		}}}
	}
	id32 := "staking." + strings.Repeat("v", 24)
	id33 := id32 + "v"
	id64 := "staking." + strings.Repeat("v", 56)
	require.Len(t, id32, 32)
	require.Len(t, id33, 33)
	require.Len(t, id64, 64)
	require.False(t, types.DefaultConfig().Limits.AllowLongRewardTypeIds, "limited by default")

	require.NoError(t, types.ValidateAlgorithms(with(id32), false))
	err := types.ValidateAlgorithms(with(id33), false)
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, "limits.allow_long_reward_type_ids")
	require.NoError(t, types.ValidateAlgorithms(with(id33), true))
	require.NoError(t, types.ValidateAlgorithms(with(id64), true))
	require.ErrorIs(t, types.ValidateAlgorithms(with(id64+"v"), true), types.ErrInvalidConfig)
}

// TestCheckTypesAgainstState covers each start-up rule that needs state.
func TestCheckTypesAgainstState(t *testing.T) {
	defs, err := types.NewTypeDefinitions(codedAlgorithms(), false)
	require.NoError(t, err)
	both := []string{"network", "staking"}
	run := map[string]types.DayRange{"network": {First: 100, Last: 120}, "staking": {First: 100, Last: 120}}

	require.NoError(t, types.CheckTypesAgainstState(defs, both, run))
	require.NoError(t, types.CheckTypesAgainstState(defs, nil, nil), "no state")
	require.NoError(t, types.CheckTypesAgainstState(defs, both, nil), "states, no distributions")

	// A type with state or distributions that no algorithm lists.
	err = types.CheckTypesAgainstState(defs, append(both, "gone"), run)
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, `"gone" has a type record but is not defined in code`)
	withGone := map[string]types.DayRange{"gone": {First: 1, Last: 2}}
	for k, v := range run {
		withGone[k] = v
	}
	err = types.CheckTypesAgainstState(defs, both, withGone)
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, `"gone" has distributions but is not defined in code`)

	// A first date different from the one the algorithms give.
	moved := map[string]types.DayRange{"network": {First: 101, Last: 120}, "staking": {First: 100, Last: 120}}
	err = types.CheckTypesAgainstState(defs, both, moved)
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, "first distribution")

	// A last date before the newest distribution; on it is fine.
	past := map[string]types.DayRange{"network": {First: 100, Last: 201}, "staking": {First: 100, Last: 120}}
	err = types.CheckTypesAgainstState(defs, both, past)
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, "before its newest distribution")
	onEnd := map[string]types.DayRange{"network": {First: 100, Last: 200}, "staking": {First: 100, Last: 150}}
	require.NoError(t, types.CheckTypesAgainstState(defs, both, onEnd))

}

// TestCheckStartDaysCovered: a type whose first date has ended starts only
// when every date from it to yesterday has a snapshot, or will be recorded
// correctly by the block about to run (D-135). The types already seen are
// given by their stored start days, not by code.
func TestCheckStartDaysCovered(t *testing.T) {
	all := []types.TypeDates{{Id: "network", FirstDay: 105}, {Id: "staking", FirstDay: 100}}
	var err error
	staking, network := all[1], all[0]
	require.Equal(t, "staking", staking.Id)
	none := types.SnapshotRun{}

	// A fresh chain: nothing has ended yet, or something has and nothing was
	// recorded for it.
	require.NoError(t, types.CheckStartDaysCovered(all, nil, none, 99))
	err = types.CheckStartDaysCovered(all, nil, none, 100)
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, `distribution type "staking" starts on 1970-04-11, which has ended, and not every date from it to 1970-04-11 has a snapshot`)

	// No snapshots, but staking is known from 100: the next block records
	// from that day. network starts later, so it is covered too; a halt
	// makes no difference.
	require.NoError(t, types.CheckStartDaysCovered(all, []uint32{100}, none, 120))
	// Only network known: staking's earlier dates were never recorded.
	err = types.CheckStartDaysCovered(all, []uint32{105}, none, 120)
	require.ErrorContains(t, err, `"staking"`)
	// A start day moved in code is judged against the stored one: network
	// stored from 110 and moved to 105 is not covered by itself, but is
	// when staking is known from 100.
	require.ErrorContains(t, types.CheckStartDaysCovered([]types.TypeDates{network}, []uint32{110}, none, 120), `"network" starts on 1970-04-16`)
	require.NoError(t, types.CheckStartDaysCovered([]types.TypeDates{network}, []uint32{100, 110}, none, 120))
	// Only the types given are checked.
	require.NoError(t, types.CheckStartDaysCovered([]types.TypeDates{network}, []uint32{105}, none, 120))

	// With snapshots from 103: a type starting on or after the oldest is
	// covered (the dates after the newest are recorded by the next block),
	// one starting before it is not.
	run := types.SnapshotRun{Any: true, Oldest: 103, Newest: 110}
	require.NoError(t, types.CheckStartDaysCovered(all, []uint32{100, 105}, types.SnapshotRun{Any: true, Oldest: 100, Newest: 110}, 120))
	err = types.CheckStartDaysCovered(all, []uint32{105}, run, 120)
	require.ErrorContains(t, err, `"staking" starts on 1970-04-11`)
	// Seeded back to 100: covered.
	run.Oldest = 100
	require.NoError(t, types.CheckStartDaysCovered(all, []uint32{105}, run, 120))
	// A start day after yesterday is never checked: network starts on 105.
	require.NoError(t, types.CheckStartDaysCovered(all, []uint32{100}, types.SnapshotRun{Any: true, Oldest: 100, Newest: 103}, 104))
	require.ErrorIs(t, types.CheckStartDaysCovered(all, []uint32{100}, types.SnapshotRun{Any: true, Oldest: 104, Newest: 104}, 105), types.ErrInvalidConfig)
}
