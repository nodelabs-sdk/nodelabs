package networktest_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/networktest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// start is 2026-11-14, the example network's first date.
const start = 20771

// exampleAlgorithms is the example network's algorithms: algorithm 1 from
// start lists network and staking, and algorithm 2 from start + 10 lists
// network only, so staking's last date is start + 9. Each call returns a new
// copy.
func exampleAlgorithms() []types.Algorithm {
	rt := func(id string) types.AlgorithmRewardType { return types.AlgorithmRewardType{Id: id} }
	network := types.AlgorithmDistributionType{Id: "network", RewardTypes: []types.AlgorithmRewardType{rt("network.a"), rt("network.b")}}
	staking := types.AlgorithmDistributionType{Id: "staking", RewardTypes: []types.AlgorithmRewardType{rt("staking.a")}}
	return []types.Algorithm{
		{Number: 1, EffectiveDay: start, DistributionTypes: []types.AlgorithmDistributionType{network, staking}},
		{Number: 2, EffectiveDay: start + 10, DistributionTypes: []types.AlgorithmDistributionType{network}},
	}
}

func exampleNetwork() types.Definitions {
	cfg := types.DefaultConfig()
	cfg.RewardDenom = "atoken"
	// Every network defines all four voter groups (D-202).
	th := math.LegacyMustNewDecFromStr("0.667")
	cfg.Voting.Groups = types.VoterGroups{
		License: &types.LicenseVoterGroup{Enabled: true, Threshold: th,
			Weights: []types.LicenseWeight{{LicenseType: "node", Weight: math.LegacyOneDec()}}},
		Validator:       &types.VoterGroup{Enabled: true, Threshold: th},
		Stakeholder:     &types.VoterGroup{},
		TrustedOperator: &types.VoterGroup{},
	}
	return types.Definitions{Config: cfg, Algorithms: exampleAlgorithms()}
}

// rules is the example network's limit rules: 100 a day from day 1, network
// 80 and staking 20. Each hook, when set, answers in place of the rule.
type rules struct {
	forDay     func(day uint32) (math.Int, error)
	throughDay func(day uint32) (math.Int, error)
	allocation func(id string, day uint32) (math.Int, error)
}

func (r rules) AllocationForDay(day uint32) (math.Int, error) {
	if r.forDay != nil {
		return r.forDay(day)
	}
	return math.NewInt(100), nil
}

func (r rules) AllocationThroughDay(day uint32) (math.Int, error) {
	if r.throughDay != nil {
		return r.throughDay(day)
	}
	return math.NewInt(100 * int64(day)), nil
}

func (r rules) DistributionTypeAllocationForDay(id string, day uint32) (math.Int, error) {
	if r.allocation != nil {
		return r.allocation(id, day)
	}
	switch id {
	case "network":
		return math.NewInt(80), nil
	case "staking":
		return math.NewInt(20), nil
	}
	return math.Int{}, errors.New("no rule")
}

// written is the example schedule written out for two dates.
func written() []networktest.ScheduleAmount {
	return []networktest.ScheduleAmount{
		{Day: start, ForDay: math.NewInt(100), ThroughDay: math.NewInt(100 * start)},
		{Day: start + 20, ForDay: math.NewInt(100), ThroughDay: math.NewInt(100 * (start + 20))},
	}
}

// check is a summary check listing the given reasons.
type check []string

func (c check) Reasons() []string { return c }
func (check) CheckSummary(string, uint32, types.DistributionSummary) ([]string, error) {
	return nil, nil
}

// The example network passes, with and without a genesis, with a summary
// check listing reasons or NoSummaryCheck.
func TestCheckNetworkPasses(t *testing.T) {
	require.NoError(t, networktest.CheckNetwork(exampleNetwork(), exampleAlgorithms(), rules{}, types.NoSummaryCheck{}, formats(), written(), nil))
	require.NoError(t, networktest.CheckNetwork(exampleNetwork(), exampleAlgorithms(), rules{}, check{"example.a", "example.b"}, formats(), written(),
		types.DefaultGenesis()))
}

// Each thing CheckNetwork checks has a case that fails it, and every
// problem is reported, not just the first.
func TestCheckNetworkFails(t *testing.T) {
	type input struct {
		network  types.Definitions
		written  []types.Algorithm
		rules    types.LimitRules
		check    types.SummaryCheck
		formats  types.TreeFormats
		schedule []networktest.ScheduleAmount
		gs       *types.GenesisState
	}
	good := func() input {
		return input{exampleNetwork(), exampleAlgorithms(), rules{}, types.NoSummaryCheck{}, formats(), written(), nil}
	}
	for name, c := range map[string]struct {
		edit func(*input)
		want string
	}{
		"algorithm differs from the written copy": {func(in *input) {
			in.written[0].DistributionTypes[0].RewardTypes[0].Id = "network.c"
		}, "algorithm 1 differs from the written-out copy"},
		"algorithm missing from the written copy": {func(in *input) { in.written = in.written[:1] },
			"algorithm 2 is in code but not in the written-out copy"},
		"invalid config": {func(in *input) { in.network.Config.RewardDenom = "" }, "config:"},
		"no algorithm": {func(in *input) { in.network.Algorithms, in.written = nil, nil },
			"algorithms: none is given"},
		"a type returns after it is left out": {func(in *input) {
			a3 := in.network.Algorithms[0]
			a3.Number, a3.EffectiveDay = 3, start+20
			in.network.Algorithms = append(in.network.Algorithms, a3)
			in.written = append(in.written, a3)
		}, "a type cannot return once an algorithm leaves it out"},
		"no summary check": {func(in *input) { in.check = nil }, "summary check: none is given"},
		"summary check reason listed twice": {func(in *input) { in.check = check{"example.a", "example.a"} },
			`summary check reason "example.a" is listed twice`},
		"summary check reason badly named": {func(in *input) { in.check = check{"Example"} }, `summary check reason "Example"`},
		"summary check reason starting with claim": {func(in *input) { in.check = check{"claim.a"} },
			`starts with "claim"`},
		"invalid genesis": {func(in *input) {
			in.gs = types.DefaultGenesis()
			in.gs.TrustedOperators = []string{"not an address"}
		}, "genesis:"},
		"no limit rules":  {func(in *input) { in.rules = nil }, "limit rules: none are given"},
		"no tree formats": {func(in *input) { in.formats = nil }, "tree formats: the list is empty"},
		"tree formats out of order": {func(in *input) {
			in.formats = types.TreeFormats{{Number: 1, EffectiveDay: start}, {Number: 1, EffectiveDay: start}}
		}, "is not after entry 0's"},
		"unsupported tree format version": {func(in *input) {
			in.formats = append(in.formats, types.TreeFormat{Number: 2, EffectiveDay: start + 30})
		}, "tree formats: version 2, from 2026-12-14, is not one this code supports"},
		"tree formats start after a type": {func(in *input) {
			in.formats = types.TreeFormats{{Number: 1, EffectiveDay: start + 1}}
		}, "before the first version takes effect"},
		"rules fail on a type's first date": {func(in *input) {
			in.rules = rules{allocation: func(id string, day uint32) (math.Int, error) {
				if id == "staking" && day == start {
					return math.Int{}, errors.New("staking not covered")
				}
				return rules{}.DistributionTypeAllocationForDay(id, day)
			}}
		}, `start-up: distribution type "staking" on its first date not yet finalized, 2026-11-14`},
		"rules panic on a type's first date": {func(in *input) {
			in.rules = rules{allocation: func(id string, day uint32) (math.Int, error) {
				if day == start {
					panic("broken")
				}
				return rules{}.DistributionTypeAllocationForDay(id, day)
			}}
		}, "the network's limit rules panicked"},
		"no amounts written out": {func(in *input) { in.schedule = nil }, "schedule: no amounts are written out"},
		"a written amount unset": {func(in *input) { in.schedule[0].ForDay = math.Int{} }, "a written amount is not set"},
		"the day's amount differs": {func(in *input) { in.schedule[1].ForDay = math.NewInt(99) },
			"AllocationForDay gives 100, 99 is written out"},
		"the total through the day differs": {func(in *input) { in.schedule[1].ThroughDay = in.schedule[1].ThroughDay.AddRaw(1) },
			"AllocationThroughDay gives"},
		"the total through the day does not step by the day's amount": {func(in *input) {
			in.rules = rules{throughDay: func(day uint32) (math.Int, error) {
				if day == start+20 {
					return math.NewInt(100*int64(day) + 1), nil
				}
				return math.NewInt(100 * int64(day)), nil
			}}
			in.schedule[1].ThroughDay = in.schedule[1].ThroughDay.AddRaw(1)
		}, "the total through it less the total through the day before is 101, the day's amount is 100"},
		"the schedule fails": {func(in *input) {
			in.rules = rules{forDay: func(uint32) (math.Int, error) { return math.Int{}, errors.New("no schedule") }}
		}, "no schedule"},
		"types together over the schedule on a written day": {func(in *input) {
			in.rules = rules{forDay: func(day uint32) (math.Int, error) {
				if day == start+5 {
					return math.NewInt(99), nil
				}
				return math.NewInt(100), nil
			}}
			in.schedule = append(in.schedule, networktest.ScheduleAmount{Day: start + 5, ForDay: math.NewInt(99), ThroughDay: math.NewInt(100*(start+5) - 1)})
			in.rules = rules{forDay: in.rules.(rules).forDay, throughDay: func(day uint32) (math.Int, error) {
				if day >= start+5 {
					return math.NewInt(100*int64(day) - 1), nil
				}
				return math.NewInt(100 * int64(day)), nil
			}}
		}, "on 2026-11-19 the types' allocations together, 100, are over the day's AllocationForDay 99"},
		"types together over the schedule on an effective day": {func(in *input) {
			in.rules = rules{allocation: func(id string, day uint32) (math.Int, error) {
				if id == "network" && day == start+10 {
					return math.NewInt(101), nil
				}
				return rules{}.DistributionTypeAllocationForDay(id, day)
			}}
		}, "on 2026-11-24 the types' allocations together, 101"},
		"a negative allocation": {func(in *input) {
			in.rules = rules{allocation: func(id string, day uint32) (math.Int, error) {
				if id == "network" && day == start+20 {
					return math.NewInt(-1), nil
				}
				return rules{}.DistributionTypeAllocationForDay(id, day)
			}}
		}, `distribution type "network" on 2026-12-04`},
	} {
		in := good()
		c.edit(&in)
		err := networktest.CheckNetwork(in.network, in.written, in.rules, in.check, in.formats, in.schedule, in.gs)
		require.ErrorContains(t, err, c.want, name)
	}

	// Every problem is reported.
	in := good()
	in.written = in.written[:1]
	in.check = nil
	in.schedule = nil
	err := networktest.CheckNetwork(in.network, in.written, in.rules, in.check, in.formats, in.schedule, in.gs)
	require.ErrorContains(t, err, "algorithm 2 is in code but not in the written-out copy")
	require.ErrorContains(t, err, "summary check: none is given")
	require.ErrorContains(t, err, "schedule: no amounts are written out")
}

// With a genesis that records a type's state, the start-up check reads its
// first date not yet finalized, as the keeper does: rules that drop the
// finalized dates pass, and rules that miss that date fail.
func TestCheckNetworkStartupWithGenesis(t *testing.T) {
	gs := types.DefaultGenesis()
	gs.DistributionTypes = []types.DistributionType{{Id: "network", LastFinalizedDay: start + 1}}
	dropped := func(missing uint32) rules {
		return rules{allocation: func(id string, day uint32) (math.Int, error) {
			if id == "network" && day <= missing {
				return math.Int{}, errors.New("dropped")
			}
			return rules{}.DistributionTypeAllocationForDay(id, day)
		}}
	}
	err := networktest.CheckNetwork(exampleNetwork(), exampleAlgorithms(), dropped(start+1), types.NoSummaryCheck{}, formats(), written(), gs)
	require.NotContains(t, errString(err), "start-up")
	err = networktest.CheckNetwork(exampleNetwork(), exampleAlgorithms(), dropped(start+2), types.NoSummaryCheck{}, formats(), written(), gs)
	require.ErrorContains(t, err, `start-up: distribution type "network" on its first date not yet finalized, 2026-11-16`)
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// CheckAlgorithmsMatch ignores the order of types and reward types and
// compares attribute fields in order.
func TestCheckAlgorithmsMatch(t *testing.T) {
	a := exampleAlgorithms()
	b := exampleAlgorithms()
	b[0].DistributionTypes[0], b[0].DistributionTypes[1] = b[0].DistributionTypes[1], b[0].DistributionTypes[0]
	require.NoError(t, networktest.CheckAlgorithmsMatch(a, b))
	a[0].DistributionTypes[0].RewardTypes[0].AttributeFields = []types.AttributeField{{Name: "x", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT}}
	require.ErrorContains(t, networktest.CheckAlgorithmsMatch(a, b), `attribute field 0 ("x") is in code but not written out`)
	b = exampleAlgorithms()
	b[1].EffectiveDay++
	require.ErrorContains(t, networktest.CheckAlgorithmsMatch(exampleAlgorithms(), b), "effective date")
}

// formats is the example network's tree formats: version 1 from its first
// date.
func formats() types.TreeFormats { return types.TreeFormats{{Number: 1, EffectiveDay: start}} }
