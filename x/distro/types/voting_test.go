package types_test

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// setGroup sets one group's enabled flag and threshold in c. An enabled
// license group gets one weight if it has none; a disabled one loses its
// weights and cap, which a disabled group may not have (D-202).
func setGroup(c *types.Config, name string, g types.VoterGroup) {
	gs := &c.Voting.Groups
	switch name {
	case "license":
		gs.License.Enabled, gs.License.Threshold = g.Enabled, g.Threshold
		if !g.Enabled {
			gs.License.Weights, gs.License.MaxWeightPerHolder = nil, math.LegacyDec{}
		} else if len(gs.License.Weights) == 0 {
			gs.License.Weights = []types.LicenseWeight{{LicenseType: "node", Weight: math.LegacyOneDec()}}
		}
	case "validator":
		gs.Validator = &g
	case "stakeholder":
		gs.Stakeholder = &g
	case "trusted_operator":
		gs.TrustedOperator = &g
	default:
		panic("unknown group " + name)
	}
}

// offConfig is validConfig with every group disabled at 0.
func offConfig() types.Config {
	c := validConfig()
	for _, g := range []string{"license", "validator", "stakeholder", "trusted_operator"} {
		setGroup(&c, g, types.VoterGroup{Threshold: math.LegacyZeroDec()})
	}
	return c
}

// TestNoDefaultVoterGroups: the module has no default voter groups; a
// network defines all four, enabled or disabled, and a config with any of
// them undefined is refused, naming the group (D-202). They are coded
// configuration, not parameters (D-178).
func TestNoDefaultVoterGroups(t *testing.T) {
	g := types.DefaultConfig().Voting.Groups
	require.Nil(t, g.License)
	require.Nil(t, g.Validator)
	require.Nil(t, g.Stakeholder)
	require.Nil(t, g.TrustedOperator)
	require.ErrorIs(t, types.ValidateVoterGroupSettings(g), types.ErrInvalidConfig)

	for _, c := range []struct {
		name  string
		unset func(*types.VoterGroups)
	}{
		{"license", func(g *types.VoterGroups) { g.License = nil }},
		{"validator", func(g *types.VoterGroups) { g.Validator = nil }},
		{"stakeholder", func(g *types.VoterGroups) { g.Stakeholder = nil }},
		{"trusted_operator", func(g *types.VoterGroups) { g.TrustedOperator = nil }},
	} {
		cfg := validConfig()
		c.unset(&cfg.Voting.Groups)
		err := cfg.Validate()
		require.ErrorIs(t, err, types.ErrInvalidConfig, c.name)
		require.ErrorContains(t, err, "voting.groups."+c.name+" is not defined", c.name)
		require.ErrorIs(t, cfg.Voting.Groups.CheckDefined(), types.ErrInvalidConfig, c.name)
		require.ErrorIs(t, types.ValidateVoterGroups(cfg.Voting.Groups), types.ErrInvalidConfig, c.name)
		// Nothing that reads the groups panics on the undefined one.
		require.False(t, types.NewTallyVoterGroups(cfg.Voting.Groups, types.EligibleTotals{}).RootMeets(types.RootTally{}), c.name)
		require.Equal(t, "undefined", types.GroupSetting(nil))
		require.Equal(t, "undefined", types.LicenseWeightsSetting(nil))
	}
	require.NoError(t, validConfig().Validate())
}

// TestDisabledLicenseGroup: a disabled license group may not carry weights
// or a cap; one with only enabled set (false) is valid, as is one with a
// zero threshold and a zero cap (D-202).
func TestDisabledLicenseGroup(t *testing.T) {
	dec := math.LegacyMustNewDecFromStr
	c := validConfig()
	c.Voting.Groups.License = &types.LicenseVoterGroup{Enabled: false}
	require.NoError(t, c.Validate(), "only enabled set")

	c.Voting.Groups.License = &types.LicenseVoterGroup{Threshold: math.LegacyZeroDec(), MaxWeightPerHolder: math.LegacyZeroDec()}
	require.NoError(t, c.Validate(), "zero threshold and cap")

	c.Voting.Groups.License = &types.LicenseVoterGroup{Weights: []types.LicenseWeight{{LicenseType: "node", Weight: math.LegacyOneDec()}}}
	err := c.Validate()
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, "voting.groups.license.weights")

	c.Voting.Groups.License = &types.LicenseVoterGroup{MaxWeightPerHolder: dec("2")}
	err = c.Validate()
	require.ErrorIs(t, err, types.ErrInvalidConfig)
	require.ErrorContains(t, err, "voting.groups.license.max_weight_per_holder")
}

// TestGroupThresholds: an enabled group's threshold is in (0.5, 1], a
// disabled group's is 0, nil or zero (D-156). Every failure is
// ErrInvalidConfig and names the group.
func TestGroupThresholds(t *testing.T) {
	dec := math.LegacyMustNewDecFromStr
	for _, g := range []string{"license", "validator", "trusted_operator", "stakeholder"} {
		set := func(enabled bool, th string) types.Config {
			c := validConfig()
			var d math.LegacyDec
			if th != "" {
				d = dec(th)
			}
			setGroup(&c, g, types.VoterGroup{Enabled: enabled, Threshold: d})
			return c
		}
		require.NoError(t, set(true, "0.500000000000000001").Validate(), g)
		require.NoError(t, set(true, "1").Validate(), g)
		require.NoError(t, set(true, "0.51").Validate(), g)
		require.NoError(t, set(true, "0.75").Validate(), g)
		require.ErrorIs(t, set(true, "").Validate(), types.ErrInvalidConfig, g+" enabled without threshold")
		require.ErrorIs(t, set(true, "0").Validate(), types.ErrInvalidConfig, g+" enabled at 0")
		require.ErrorIs(t, set(true, "0.5").Validate(), types.ErrInvalidConfig, g+" 0.5")
		require.ErrorContains(t, set(true, "0.5").Validate(), "voting.groups."+g+".threshold")
		require.ErrorIs(t, set(true, "1.000000000000000001").Validate(), types.ErrInvalidConfig, g+" over 1")
		// Disabled: only 0.
		require.NoError(t, set(false, "").Validate(), g+" disabled, nil threshold")
		require.NoError(t, set(false, "0").Validate(), g+" disabled, zero threshold")
		for _, th := range []string{"0.4", "0.667", "1", "0.000000000000000001", "2"} {
			err := set(false, th).Validate()
			require.ErrorIs(t, err, types.ErrInvalidConfig, g+" disabled at "+th)
			require.ErrorContains(t, err, "voting.groups."+g+" is disabled", g)
		}
	}
	// The stakeholder group alone satisfies the voter-group rule (D-121,
	// D-122); with the license group off, no weight is needed.
	c := offConfig()
	setGroup(&c, "stakeholder", types.VoterGroup{Enabled: true, Threshold: dec("0.7")})
	require.NoError(t, c.Validate())

	require.True(t, types.ThresholdInRange(dec("0.51")))
	require.True(t, types.ThresholdInRange(dec("1")))
	for _, th := range []string{"0", "0.5", "1.000000000000000001", "-1"} {
		require.False(t, types.ThresholdInRange(dec(th)), th)
	}
	require.False(t, types.ThresholdInRange(math.LegacyDec{}))
}

// TestVoterGroupRule is the voter-group rule (D-121): at least one group
// enabled, and at least one enabled group's threshold above 0.5, checked
// before the per-group ranges. Config.Validate refuses a config that breaks
// it, so a node does not start with one (D-178).
func TestVoterGroupRule(t *testing.T) {
	dec := math.LegacyMustNewDecFromStr
	off := offConfig()
	require.ErrorIs(t, off.Validate(), types.ErrInvalidConfig, "no group enabled")
	require.ErrorIs(t, types.ValidateVoterGroups(off.Voting.Groups), types.ErrInvalidConfig)
	require.ErrorContains(t, off.Validate(), "no voter group is enabled")

	c := offConfig()
	setGroup(&c, "license", types.VoterGroup{Enabled: true, Threshold: dec("0.5")})
	require.ErrorContains(t, c.Validate(), "no enabled voter group has a threshold above 0.5")
	setGroup(&c, "validator", types.VoterGroup{Enabled: true, Threshold: dec("0.4")})
	require.ErrorIs(t, c.Validate(), types.ErrInvalidConfig, "two enabled, neither above 0.5")
	// A disabled group's threshold does not count toward the rule.
	c = offConfig()
	setGroup(&c, "license", types.VoterGroup{Enabled: true, Threshold: dec("0.5")})
	setGroup(&c, "validator", types.VoterGroup{Threshold: dec("0.9")})
	require.ErrorIs(t, types.ValidateVoterGroups(c.Voting.Groups), types.ErrInvalidConfig)

	for _, g := range []string{"license", "validator", "stakeholder", "trusted_operator"} {
		c = offConfig()
		setGroup(&c, g, types.VoterGroup{Enabled: true, Threshold: dec("0.667")})
		require.NoError(t, c.Validate(), g+" only")
	}

	// One enabled group above 0.5 satisfies the rule; another enabled group
	// out of range then fails its own threshold check.
	c = validConfig()
	c.Voting.Groups.Validator.Threshold = dec("0.5")
	require.NoError(t, types.ValidateVoterGroups(c.Voting.Groups))
	require.ErrorContains(t, c.Validate(), "voting.groups.validator.threshold")
}

// TestLicenseWeightsValidation: while the license group is enabled at least
// one weight is needed; each weight names a license type once and is in
// (0, 10^18]; the cap is in [0, 10^18], 0 for none. A disabled group may
// list none (D-176).
func TestLicenseWeightsValidation(t *testing.T) {
	dec := math.LegacyMustNewDecFromStr
	w := func(lt, v string) types.LicenseWeight { return types.LicenseWeight{LicenseType: lt, Weight: dec(v)} }
	ok := map[string]func(*types.LicenseVoterGroup){
		"one weight":         func(g *types.LicenseVoterGroup) {},
		"fractional weights": func(g *types.LicenseVoterGroup) { g.Weights = []types.LicenseWeight{w("a", "0.25"), w("b", "1.5")} },
		"smallest weight":    func(g *types.LicenseVoterGroup) { g.Weights = []types.LicenseWeight{w("a", "0.000000000000000001")} },
		"largest weight": func(g *types.LicenseVoterGroup) {
			g.Weights = []types.LicenseWeight{{LicenseType: "a", Weight: types.MaxLicenseWeight}}
		},
		"cap":         func(g *types.LicenseVoterGroup) { g.MaxWeightPerHolder = dec("2.5") },
		"largest cap": func(g *types.LicenseVoterGroup) { g.MaxWeightPerHolder = types.MaxLicenseWeight },
		"nil cap":     func(g *types.LicenseVoterGroup) { g.MaxWeightPerHolder = math.LegacyDec{} },
		"disabled with none": func(g *types.LicenseVoterGroup) {
			g.Enabled, g.Threshold, g.Weights = false, math.LegacyZeroDec(), nil
		},
	}
	bad := map[string]func(*types.LicenseVoterGroup){
		"enabled with none": func(g *types.LicenseVoterGroup) { g.Weights = nil },
		"type unset":        func(g *types.LicenseVoterGroup) { g.Weights = []types.LicenseWeight{w("", "1")} },
		"type repeated":     func(g *types.LicenseVoterGroup) { g.Weights = []types.LicenseWeight{w("a", "1"), w("a", "2")} },
		"weight 0":          func(g *types.LicenseVoterGroup) { g.Weights = []types.LicenseWeight{w("a", "0")} },
		"weight negative":   func(g *types.LicenseVoterGroup) { g.Weights = []types.LicenseWeight{w("a", "-1")} },
		"weight nil":        func(g *types.LicenseVoterGroup) { g.Weights = []types.LicenseWeight{{LicenseType: "a"}} },
		"weight above the most": func(g *types.LicenseVoterGroup) {
			g.Weights = []types.LicenseWeight{{LicenseType: "a", Weight: types.MaxLicenseWeight.Add(dec("0.000000000000000001"))}}
		},
		"cap negative": func(g *types.LicenseVoterGroup) { g.MaxWeightPerHolder = dec("-1") },
		"cap above the most": func(g *types.LicenseVoterGroup) {
			g.MaxWeightPerHolder = types.MaxLicenseWeight.Add(math.LegacyOneDec())
		},
		"disabled with weights": func(g *types.LicenseVoterGroup) { g.Enabled, g.Threshold = false, math.LegacyZeroDec() },
		"disabled with a cap": func(g *types.LicenseVoterGroup) {
			g.Enabled, g.Threshold, g.Weights, g.MaxWeightPerHolder = false, math.LegacyZeroDec(), nil, dec("1")
		},
		"disabled, bad weight": func(g *types.LicenseVoterGroup) {
			g.Enabled, g.Threshold, g.Weights = false, math.LegacyZeroDec(), []types.LicenseWeight{w("a", "0")}
		},
	}
	for name, m := range ok {
		c := validConfig()
		m(c.Voting.Groups.License)
		require.NoError(t, c.Validate(), name)
	}
	for name, m := range bad {
		c := validConfig()
		m(c.Voting.Groups.License)
		err := c.Validate()
		require.ErrorIs(t, err, types.ErrInvalidConfig, name)
		require.ErrorContains(t, err, "voting.groups.license", name)
	}
}

// TestLicenseWeightMath: a holder's weight is the sum of count × weight over
// the weighted types, then capped; types with no weight add nothing; the
// arithmetic is exact in the LegacyDec's integer form (D-176).
func TestLicenseWeightMath(t *testing.T) {
	dec := math.LegacyMustNewDecFromStr
	g := types.LicenseVoterGroup{Enabled: true, Threshold: dec("0.667"), Weights: []types.LicenseWeight{
		{LicenseType: "a", Weight: dec("0.333333333333333333")},
		{LicenseType: "b", Weight: dec("2")},
	}, MaxWeightPerHolder: dec("5")}
	lw := types.NewLicenseWeights(g)

	acc := new(big.Int)
	lw.AddCount(acc, "a", 3)
	lw.AddCount(acc, "c", 100)
	require.Equal(t, "0.999999999999999999", types.DecFromRaw(acc).String(), "exact, no rounding up")
	lw.AddCount(acc, "b", 1)
	require.Equal(t, "2.999999999999999999", types.DecFromRaw(lw.Capped(acc)).String(), "under the cap")
	lw.AddCount(acc, "b", 10)
	require.Equal(t, "5.000000000000000000", types.DecFromRaw(lw.Capped(acc)).String(), "capped")

	// No cap: 0 or nil.
	g.MaxWeightPerHolder = math.LegacyZeroDec()
	acc = new(big.Int)
	types.NewLicenseWeights(g).AddCount(acc, "b", 1_000_000)
	require.Equal(t, "2000000.000000000000000000", types.DecFromRaw(types.NewLicenseWeights(g).Capped(acc)).String())

	// The largest weight times the largest count stays a valid LegacyDec.
	g.Weights = []types.LicenseWeight{{LicenseType: "a", Weight: types.MaxLicenseWeight}}
	acc = new(big.Int)
	types.NewLicenseWeights(g).AddCount(acc, "a", ^uint64(0))
	d := types.DecFromRaw(acc)
	require.True(t, d.IsPositive())
	require.Equal(t, new(big.Int).Mul(types.MaxLicenseWeight.BigInt(), new(big.Int).SetUint64(^uint64(0))), d.BigInt())
}

// TestMeetsDecThreshold: the license group's comparison is exact: support
// meets the threshold when support × 10^18 ≥ threshold × eligible in
// integer form, with no rounding (D-155, D-176).
func TestMeetsDecThreshold(t *testing.T) {
	dec := math.LegacyMustNewDecFromStr
	th := dec("0.667")
	require.True(t, types.MeetsDecThreshold(dec("667"), dec("1000"), th))
	require.False(t, types.MeetsDecThreshold(dec("666.999999999999999999"), dec("1000"), th))
	require.True(t, types.MeetsDecThreshold(dec("0.667"), dec("1"), th))
	require.False(t, types.MeetsDecThreshold(dec("0.666999999999999999"), dec("1"), th))
	// A third of a weight, three times, is just short of one.
	third := dec("0.333333333333333333")
	require.False(t, types.MeetsDecThreshold(third.MulInt64(3), dec("1"), dec("1")))
	require.False(t, types.MeetsDecThreshold(math.LegacyZeroDec(), math.LegacyZeroDec(), th), "no eligible weight meets nothing")
}
