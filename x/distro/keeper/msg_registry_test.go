package keeper_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// tscRule is TSC's limit rule from 2025-03-29 (day 20,176) with one share:
// 10,500,000 tokens of 18 decimals over each 1,461-day cycle, halving.
func tscRule(share string) limits.Rule {
	return limits.Rule{
		FromDay: 20176,
		Base: limits.Schedule{OriginDay: 20176, CycleAmount: math.NewIntWithDecimal(10_500_000, 18),
			CycleDays: 1461, DecayNumerator: 1, DecayDenominator: 2},
		Shares: []math.LegacyDec{math.LegacyMustNewDecFromStr(share)},
	}
}

func registerMsg(f *keepertest.Fixture, id, start string) *types.MsgRegisterDistributionType {
	return &types.MsgRegisterDistributionType{Authority: f.Authority, Id: id, Description: "d", StartDay: start}
}

// configured returns a fixture with params configured, base_decimals 18,
// version 1 from 2026-11-01 and its first block run on 2026-11-14, so
// LastSnapshotDay is 2026-11-13. No type is registered. The limit rules give
// network TSC's 0.8 share and staking its 0.2; any other type gets the
// fixture's default rule.
func configured(t *testing.T) *keepertest.Fixture {
	return configuredWith(t, keepertest.NewFixture(t))
}

func configuredWith(t *testing.T, f *keepertest.Fixture) *keepertest.Fixture {
	if f.Rules != nil {
		f.Rules.BaseDecimals = 18
		f.Rules.Types["network"] = []limits.Rule{tscRule("0.8")}
		f.Rules.Types["staking"] = []limits.Rule{tscRule("0.2")}
	}
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, ActivationDay: day(t, "2026-11-01")}}
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	f.Ctx = block(t, f, 100, at(t, "2026-11-14T10:00:00Z"))
	return f
}

func TestRegisterDistributionType(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err := ms.RegisterDistributionType(ctx, registerMsg(f, "network", "2026-11-14"))
	require.NoError(t, err)
	got, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.NoError(t, err)
	require.Equal(t, day(t, "2026-11-14"), got.StartDay)
	require.True(t, got.Enabled)
	require.Equal(t, "d", got.Description)
	require.Equal(t, at(t, "2026-11-14T10:00:00Z"), got.RegisteredAt)
	state, err := f.Keeper.TypeStates.Get(f.Ctx, "network")
	require.NoError(t, err)
	require.Equal(t, types.TypeState{DistributionType: "network", LastFinalizedDay: day(t, "2026-11-14") - 1}, state)
	ev := eventsOf(ctx, types.EventTypeDistributionTypeRegistered)
	require.Len(t, ev, 1)
	require.Equal(t, "network", attr(t, ev[0], types.AttributeKeyID))

	// It gets its start day's distribution at the next midnight, with the
	// figures from the rules, and it opens in the same block.
	block(t, f, 101, at(t, "2026-11-15T00:00:01Z"))
	d := distributionOf(t, f, "network", "2026-11-14")
	require.Equal(t, types.StatusVoting, d.Status)
	require.True(t, d.Allocation.IsPositive())

	// A type the network's rules do not cover is refused.
	f.Rules.Uncovered["extra"] = true
	_, err = ms.RegisterDistributionType(f.Ctx, registerMsg(f, "extra", "2026-11-16"))
	requireRegistered(t, err, types.ErrInvalidLimitRule)
	_, err = ms.RegisterDistributionType(f.Ctx, registerMsg(f, "staking", "2026-11-16"))
	require.NoError(t, err)
}

func TestRegisterDistributionTypeRejections(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-14"))
	require.NoError(t, err)

	f.Rules.Uncovered["uncovered"] = true
	late := tscRule("0.1")
	late.FromDay, late.Base.OriginDay = day(t, "2026-11-15"), day(t, "2026-11-15")
	f.Rules.Types["late"] = []limits.Rule{late}
	// Rules written for 17 base decimals give figures not truncated to
	// precision 8 of the module's 18.
	f.Rules.Types["untruncated"] = []limits.Rule{tscRule("0.1")}
	notAuthority := registerMsg(f, "a", "2026-11-14")
	notAuthority.Authority = sample.AccAddress()
	longDescription := registerMsg(f, "a", "2026-11-14")
	longDescription.Description = strings.Repeat("x", types.MaxDescriptionBytes+1)

	for name, c := range map[string]struct {
		msg  *types.MsgRegisterDistributionType
		want *errorsmod.Error
	}{
		"bad id":                 {registerMsg(f, "Network", "2026-11-14"), types.ErrInvalidDistributionType},
		"existing id":            {registerMsg(f, "network", "2026-11-14"), types.ErrDistributionTypeExists},
		"start day recorded":     {registerMsg(f, "a", "2026-11-13"), types.ErrInvalidDistributionType},
		"not covered":            {registerMsg(f, "uncovered", "2026-11-14"), types.ErrInvalidLimitRule},
		"first rule after start": {registerMsg(f, "late", "2026-11-14"), types.ErrInvalidLimitRule},
		"malformed start day":    {registerMsg(f, "a", "14-11-2026"), types.ErrInvalidDate},
		"start day 1970-01-01":   {registerMsg(f, "a", "1970-01-01"), types.ErrInvalidDate},
		"not the authority":      {notAuthority, types.ErrUnauthorized},
		"description too long":   {longDescription, types.ErrInvalidDistributionType},
	} {
		_, err := ms.RegisterDistributionType(f.Ctx, c.msg)
		requireRegistered(t, err, c.want)
		// ValidateBasic gives the same error where it can tell.
		if vbErr := c.msg.ValidateBasic(); vbErr != nil {
			require.ErrorIs(t, vbErr, c.want, name)
		}
	}

	f.Rules.BaseDecimals = 17
	_, err = ms.RegisterDistributionType(f.Ctx, registerMsg(f, "untruncated", "2026-11-14"))
	requireRegistered(t, err, types.ErrInvalidLimitRule)
	f.Rules.BaseDecimals = 18

	// Rejected until an algorithm version covers the start day.
	_, err = ms.RegisterAlgorithmVersion(f.Ctx, &types.MsgRegisterAlgorithmVersion{Authority: f.Authority, Version: 2, Precision: 8, ActivationDay: "2026-11-20"})
	require.NoError(t, err)
	g := keepertest.NewFixture(t)
	g.Rules.BaseDecimals = 18
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, ActivationDay: day(t, "2026-11-20")}}
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, gs))
	g.Ctx = block(t, g, 1, at(t, "2026-11-14T10:00:00Z"))
	gms := newMsgServer(g)
	_, err = gms.RegisterDistributionType(g.Ctx, registerMsg(g, "network", "2026-11-19"))
	requireRegistered(t, err, types.ErrAlgorithmVersionNotFound)
	_, err = gms.RegisterDistributionType(g.Ctx, registerMsg(g, "network", "2026-11-20"))
	require.NoError(t, err)

	// Rejected while the module is not configured.
	h := keepertest.NewFixture(t)
	_, err = newMsgServer(h).RegisterDistributionType(h.Ctx, registerMsg(h, "network", "2026-11-14"))
	requireRegistered(t, err, types.ErrInvalidParams)

	// Rejected when the app supplied no limit rules.
	n := configuredWith(t, keepertest.NewFixtureWithRules(t, nil))
	_, err = newMsgServer(n).RegisterDistributionType(n.Ctx, registerMsg(n, "network", "2026-11-14"))
	requireRegistered(t, err, types.ErrInvalidLimitRule)
}

// The registry is bounded: one more type than the maximum is refused.
func TestDistributionTypeMaximum(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	for i := 0; i < types.MaxDistributionTypes; i++ {
		_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, fmt.Sprintf("t%d", i), "2026-11-14"))
		require.NoError(t, err)
	}
	_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, "one_more", "2026-11-14"))
	requireRegistered(t, err, types.ErrInvalidDistributionType)
}

func TestUpdateDistributionType(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-14"))
	require.NoError(t, err)
	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateDistributionType(ctx, &types.MsgUpdateDistributionType{Authority: f.Authority, Id: "network", Description: "new"})
	require.NoError(t, err)
	got, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.NoError(t, err)
	require.Equal(t, "new", got.Description)
	// Changing the description never changes whether the type is enabled.
	require.True(t, got.Enabled)
	evs := eventsOf(ctx, types.EventTypeDistributionTypeUpdated)
	require.Len(t, evs, 1)
	require.Equal(t, "true", attr(t, evs[0], types.AttributeKeyEnabled))

	_, err = ms.UpdateDistributionType(f.Ctx, &types.MsgUpdateDistributionType{Authority: f.Authority, Id: "other"})
	requireRegistered(t, err, types.ErrUnknownDistributionType)
	_, err = ms.UpdateDistributionType(f.Ctx, &types.MsgUpdateDistributionType{Authority: sample.AccAddress(), Id: "network"})
	requireRegistered(t, err, types.ErrUnauthorized)
}

// Disabling a type is its own message and is one-way: the type gets
// no new distributions, its existing ones stay, and nothing enables it again.
func TestDisableDistributionTypeIsOneWay(t *testing.T) {
	f := configured(t) // first block 2026-11-14
	ms := newMsgServer(f)
	_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-14"))
	require.NoError(t, err)
	f.Ctx = block(t, f, 200, at(t, "2026-11-15T00:00:05Z")) // creates 2026-11-14

	_, err = ms.DisableDistributionType(f.Ctx, &types.MsgDisableDistributionType{Authority: sample.AccAddress(), Id: "network"})
	requireRegistered(t, err, types.ErrUnauthorized)
	_, err = ms.DisableDistributionType(f.Ctx, &types.MsgDisableDistributionType{Authority: f.Authority, Id: "other"})
	requireRegistered(t, err, types.ErrUnknownDistributionType)

	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.DisableDistributionType(ctx, &types.MsgDisableDistributionType{Authority: f.Authority, Id: "network"})
	require.NoError(t, err)
	got, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.NoError(t, err)
	require.False(t, got.Enabled)
	evs := eventsOf(ctx, types.EventTypeDistributionTypeUpdated)
	require.Len(t, evs, 1)
	require.Equal(t, "false", attr(t, evs[0], types.AttributeKeyEnabled))

	// Disabling again is rejected; a description change leaves it disabled.
	_, err = ms.DisableDistributionType(f.Ctx, &types.MsgDisableDistributionType{Authority: f.Authority, Id: "network"})
	requireRegistered(t, err, types.ErrInvalidDistributionType)
	_, err = ms.UpdateDistributionType(f.Ctx, &types.MsgUpdateDistributionType{Authority: f.Authority, Id: "network", Description: "still off"})
	require.NoError(t, err)
	got, _ = f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.False(t, got.Enabled)

	// Two more days pass: the day created before disabling is still there,
	// and no later one exists, so the type's dates have no hole.
	f.Ctx = block(t, f, 300, at(t, "2026-11-16T00:00:05Z"))
	f.Ctx = block(t, f, 400, at(t, "2026-11-17T00:00:05Z"))
	var days []string
	require.NoError(t, f.Keeper.Distributions.Walk(f.Ctx, nil, func(k collections.Pair[string, uint32], _ types.Distribution) (bool, error) {
		days = append(days, types.DateFromDay(k.K2()))
		return false, nil
	}))
	require.Equal(t, []string{"2026-11-14"}, days)

	// The same id cannot be registered again to get around it.
	_, err = ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-20"))
	requireRegistered(t, err, types.ErrDistributionTypeExists)
	require.NoError(t, (&types.MsgDisableDistributionType{Authority: f.Authority, Id: "network"}).ValidateBasic())
	require.Error(t, (&types.MsgDisableDistributionType{Authority: f.Authority, Id: "Not Valid"}).ValidateBasic())
}

// A state the messages allow must export to a genesis that imports. A type
// may be registered with a reward-type limit naming a reward type that is
// registered later, or never. Genesis import does not check which type the
// named reward types belong to (TestExportImportsWithLimitNamingAnotherTypesRewardType).
func TestExportValidatesWithUnregisteredRewardTypeInLimit(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	limited := tscRule("0.8")
	limited.RewardTypeLimits = []types.RewardTypeLimit{{
		ID: "trust", Share: math.LegacyMustNewDecFromStr("0.5"), RewardTypes: []string{"network.node.trust"},
	}}
	f.Rules.Types["network"] = []limits.Rule{limited}
	_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-14"))
	require.NoError(t, err)

	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	g := keepertest.NewFixture(t)
	g.Rules.BaseDecimals, g.Rules.Types = f.Rules.BaseDecimals, f.Rules.Types
	g.Ctx = g.Ctx.WithBlockTime(f.Ctx.BlockTime())
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, exported))

	// Still valid once the reward type is registered.
	_, err = ms.RegisterRewardType(f.Ctx, &types.MsgRegisterRewardType{Authority: f.Authority, Id: "network.node.trust",
		DistributionType: "network", ClaimRule: noneRule()})
	require.NoError(t, err)
	exported, err = f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
}

// A reward-type limit from the network's rules may not name a reward type
// registered for another distribution type when its type is registered.
func TestRegisterChecksRewardTypeOwnership(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, "staking", "2026-11-14"))
	require.NoError(t, err)
	_, err = ms.RegisterRewardType(f.Ctx, &types.MsgRegisterRewardType{Authority: f.Authority, Id: "staking.validator",
		DistributionType: "staking", ClaimRule: noneRule()})
	require.NoError(t, err)

	limited := tscRule("0.8")
	limited.RewardTypeLimits = []types.RewardTypeLimit{{ID: "x", Share: math.LegacyMustNewDecFromStr("0.5"), RewardTypes: []string{"staking.validator"}}}
	f.Rules.Types["network"] = []limits.Rule{limited}
	_, err = ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-14"))
	requireRegistered(t, err, types.ErrInvalidLimitRule)

	limited.RewardTypeLimits[0].RewardTypes = []string{"network.node"}
	f.Rules.Types["network"] = []limits.Rule{limited}
	_, err = ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-14"))
	require.NoError(t, err)
}

// A reward type registered after a limit named it may belong to another
// distribution type: registering a reward type does not ask the rules. The
// limit then never applies, and the state exports to a genesis that imports,
// so genesis import must not check ownership as registration does.
func TestExportImportsWithLimitNamingAnotherTypesRewardType(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	limited := tscRule("0.2")
	limited.RewardTypeLimits = []types.RewardTypeLimit{{
		ID: "standard", Share: math.LegacyMustNewDecFromStr("0.5"), RewardTypes: []string{"staking.validator"},
	}}
	f.Rules.Types["staking"] = []limits.Rule{limited}
	_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, "staking", "2026-11-14"))
	require.NoError(t, err)
	_, err = ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-14"))
	require.NoError(t, err)
	_, err = ms.RegisterRewardType(f.Ctx, &types.MsgRegisterRewardType{Authority: f.Authority, Id: "staking.validator",
		DistributionType: "network", ClaimRule: noneRule()})
	require.NoError(t, err)
	f.Ctx = block(t, f, 101, at(t, "2026-11-15T00:00:01Z"))
	require.Equal(t, []string{"staking.validator"}, distributionOf(t, f, "staking", "2026-11-14").RewardTypeLimits[0].RewardTypes)

	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
	g := keepertest.NewFixture(t)
	g.Rules.BaseDecimals, g.Rules.Types = f.Rules.BaseDecimals, f.Rules.Types
	require.NoError(t, g.Keeper.InitGenesis(g.Ctx, exported))
	again, err := g.Keeper.ExportGenesis(g.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)
}

func noneRule() types.ClaimRule {
	return types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_NONE}
}

func TestRegisterRewardType(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-14"))
	require.NoError(t, err)

	held := &types.MsgRegisterRewardType{Authority: f.Authority, Id: "network.node.nano", DistributionType: "network",
		MetadataFields: []types.MetadataField{{Name: "issued", Kind: types.MetadataFieldKind_METADATA_FIELD_KIND_DATE}},
		ClaimRule:      types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD, LicenseType: "nano", DateField: "issued"}}
	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.RegisterRewardType(ctx, held)
	require.NoError(t, err)
	got, err := f.Keeper.RewardTypes.Get(f.Ctx, "network.node.nano")
	require.NoError(t, err)
	require.True(t, got.Enabled)
	require.Equal(t, held.MetadataFields, got.MetadataFields)
	ev := eventsOf(ctx, types.EventTypeRewardTypeRegistered)
	require.Len(t, ev, 1)
	require.Equal(t, "network.node.nano", attr(t, ev[0], types.AttributeKeyID))

	mk := func(mut func(m *types.MsgRegisterRewardType)) *types.MsgRegisterRewardType {
		m := &types.MsgRegisterRewardType{Authority: f.Authority, Id: "network.node.trust", DistributionType: "network", ClaimRule: noneRule()}
		mut(m)
		return m
	}
	for name, c := range map[string]struct {
		msg  *types.MsgRegisterRewardType
		want *errorsmod.Error
	}{
		"bad id":       {mk(func(m *types.MsgRegisterRewardType) { m.Id = "Network" }), types.ErrInvalidRewardType},
		"existing id":  {mk(func(m *types.MsgRegisterRewardType) { m.Id = "network.node.nano" }), types.ErrRewardTypeExists},
		"unknown type": {mk(func(m *types.MsgRegisterRewardType) { m.DistributionType = "staking" }), types.ErrUnknownDistributionType},
		"duplicate field": {mk(func(m *types.MsgRegisterRewardType) {
			m.MetadataFields = []types.MetadataField{{Name: "a", Kind: types.MetadataFieldKind_METADATA_FIELD_KIND_UINT}, {Name: "a", Kind: types.MetadataFieldKind_METADATA_FIELD_KIND_UINT}}
		}), types.ErrInvalidRewardType},
		"bad field kind": {mk(func(m *types.MsgRegisterRewardType) {
			m.MetadataFields = []types.MetadataField{{Name: "a"}}
		}), types.ErrInvalidRewardType},
		"unknown claim rule": {mk(func(m *types.MsgRegisterRewardType) { m.ClaimRule.Kind = 7 }), types.ErrUnknownClaimRule},
		"hold on a non-date field": {mk(func(m *types.MsgRegisterRewardType) {
			m.MetadataFields = []types.MetadataField{{Name: "a", Kind: types.MetadataFieldKind_METADATA_FIELD_KIND_UINT}}
			m.ClaimRule = types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD, LicenseType: "nano", DateField: "a"}
		}), types.ErrInvalidRewardType},
		"too many fields": {mk(func(m *types.MsgRegisterRewardType) {
			for i := 0; i <= types.MaxMetadataFields; i++ {
				m.MetadataFields = append(m.MetadataFields, types.MetadataField{Name: fmt.Sprint(i), Kind: types.MetadataFieldKind_METADATA_FIELD_KIND_UINT})
			}
		}), types.ErrInvalidRewardType},
		"not the authority": {mk(func(m *types.MsgRegisterRewardType) { m.Authority = sample.AccAddress() }), types.ErrUnauthorized},
	} {
		_, err := ms.RegisterRewardType(f.Ctx, c.msg)
		requireRegistered(t, err, c.want)
		_ = name
	}

	// Exported state with both passes the strict genesis check.
	exported, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.Validate())
}

func TestUpdateRewardType(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	_, err := ms.RegisterDistributionType(f.Ctx, registerMsg(f, "network", "2026-11-14"))
	require.NoError(t, err)
	fields := []types.MetadataField{{Name: "issued", Kind: types.MetadataFieldKind_METADATA_FIELD_KIND_DATE}}
	_, err = ms.RegisterRewardType(f.Ctx, &types.MsgRegisterRewardType{Authority: f.Authority, Id: "network.node.nano",
		DistributionType: "network", MetadataFields: fields, ClaimRule: noneRule()})
	require.NoError(t, err)

	hold := types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD, LicenseType: "nano", DateField: "issued"}
	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	_, err = ms.UpdateRewardType(ctx, &types.MsgUpdateRewardType{Authority: f.Authority, Id: "network.node.nano", Description: "held", ClaimRule: hold})
	require.NoError(t, err)
	got, err := f.Keeper.RewardTypes.Get(f.Ctx, "network.node.nano")
	require.NoError(t, err)
	require.Equal(t, hold, got.ClaimRule)
	require.False(t, got.Enabled)
	require.Equal(t, "held", got.Description)
	require.Equal(t, fields, got.MetadataFields)
	require.Len(t, eventsOf(ctx, types.EventTypeRewardTypeUpdated), 1)

	_, err = ms.UpdateRewardType(f.Ctx, &types.MsgUpdateRewardType{Authority: f.Authority, Id: "network.node.trust", ClaimRule: noneRule()})
	requireRegistered(t, err, types.ErrRewardTypeNotFound)
	// The date field must be a date field of the stored metadata.
	hold.DateField = "other"
	_, err = ms.UpdateRewardType(f.Ctx, &types.MsgUpdateRewardType{Authority: f.Authority, Id: "network.node.nano", ClaimRule: hold})
	requireRegistered(t, err, types.ErrInvalidRewardType)
	_, err = ms.UpdateRewardType(f.Ctx, &types.MsgUpdateRewardType{Authority: f.Authority, Id: "network.node.nano", ClaimRule: types.ClaimRule{Kind: 9}})
	requireRegistered(t, err, types.ErrUnknownClaimRule)
}

func TestRegisterAlgorithmVersion(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	msg := func(v uint32, precision uint32, activation string) *types.MsgRegisterAlgorithmVersion {
		return &types.MsgRegisterAlgorithmVersion{Authority: f.Authority, Version: v, Precision: precision, ActivationDay: activation,
			ChangeDescription: "c", ChangeUri: "ipfs://x", ChangeHash: []byte{1}, ReleaseHash: []byte{0xab, 0xcd}, TestVectorRoots: [][]byte{{2}}}
	}
	// An activation day already recorded is refused. Version 1 activates on
	// 2026-11-01, so only the recorded-day rule (last recorded 2026-11-13)
	// can refuse 2026-11-13.
	_, err := ms.RegisterAlgorithmVersion(f.Ctx, msg(2, 8, "2026-11-13"))
	requireRegistered(t, err, types.ErrInvalidActivationDay)
	require.ErrorContains(t, err, "activation_day 2026-11-13 is not after the last recorded day 2026-11-13")

	ctx := f.Ctx.WithEventManager(sdk.NewEventManager()).WithBlockHeight(123)
	_, err = ms.RegisterAlgorithmVersion(ctx, msg(2, 8, "2026-11-20"))
	require.NoError(t, err)
	got, err := f.Keeper.AlgorithmVersions.Get(f.Ctx, 2)
	require.NoError(t, err)
	require.Equal(t, int64(123), got.RegisteredHeight)
	require.Equal(t, at(t, "2026-11-14T10:00:00Z"), got.RegisteredTime)
	require.Equal(t, day(t, "2026-11-20"), got.ActivationDay)
	require.Equal(t, [][]byte{{2}}, got.TestVectorRoots)
	ev := eventsOf(ctx, types.EventTypeAlgorithmVersionRegistered)
	require.Len(t, ev, 1)
	require.Equal(t, "2", attr(t, ev[0], types.AttributeKeyVersion))
	require.Equal(t, "2026-11-20", attr(t, ev[0], types.AttributeKeyActivationDay))
	require.Equal(t, "8", attr(t, ev[0], types.AttributeKeyPrecision))
	require.Equal(t, "abcd", attr(t, ev[0], types.AttributeKeyReleaseHash))

	long := msg(3, 8, "2026-11-25")
	long.ChangeUri = strings.Repeat("x", types.MaxURIBytes+1)
	for name, c := range map[string]struct {
		msg  *types.MsgRegisterAlgorithmVersion
		want *errorsmod.Error
	}{
		"not greater":        {msg(2, 8, "2026-11-25"), types.ErrAlgorithmVersionExists},
		"not after previous": {msg(3, 8, "2026-11-20"), types.ErrInvalidActivationDay},
		"precision over 18":  {msg(3, 19, "2026-11-25"), types.ErrInvalidPrecision},
		"malformed date":     {msg(3, 8, "2026/11/25"), types.ErrInvalidDate},
		"uri too long":       {long, sdkerrors.ErrInvalidRequest},
		"not the authority": {func() *types.MsgRegisterAlgorithmVersion {
			m := msg(3, 8, "2026-11-25")
			m.Authority = sample.AccAddress()
			return m
		}(), types.ErrUnauthorized},
	} {
		_, err := ms.RegisterAlgorithmVersion(f.Ctx, c.msg)
		requireRegistered(t, err, c.want)
		_ = name
	}
	// Precision above base_decimals is refused.
	g := keepertest.NewFixture(t)
	_, err = newMsgServer(g).RegisterAlgorithmVersion(g.Ctx, &types.MsgRegisterAlgorithmVersion{Authority: g.Authority, Version: 1, Precision: 1, ActivationDay: "2026-11-25"})
	requireRegistered(t, err, types.ErrInvalidPrecision)
}

// 2025-03-29 is day 20,176, both ways.
func TestDayConversion(t *testing.T) {
	require.Equal(t, uint32(20176), day(t, "2025-03-29"))
	require.Equal(t, "2025-03-29", types.DateFromDay(20176))
}

// A distribution type holds at most MaxRewardTypesPerDistributionType reward
// types, by message and in genesis: a vote reads one index entry per total,
// and its fee-exempt figures are measured at that many.
func TestRewardTypesPerDistributionTypeBounded(t *testing.T) {
	f := lifecycle(t)
	ms := newMsgServer(f)
	register := func(i int) error {
		_, err := ms.RegisterRewardType(f.Ctx, &types.MsgRegisterRewardType{Authority: f.Authority,
			Id: fmt.Sprintf("network.r%02d", i), DistributionType: "network", ClaimRule: noneRule()})
		return err
	}
	for i := range types.MaxRewardTypesPerDistributionType {
		require.NoError(t, register(i))
	}
	require.ErrorIs(t, register(types.MaxRewardTypesPerDistributionType), types.ErrInvalidRewardType)
	_, err := ms.RegisterRewardType(f.Ctx, &types.MsgRegisterRewardType{Authority: f.Authority,
		Id: "staking.one", DistributionType: "staking", ClaimRule: noneRule()})
	require.NoError(t, err, "the bound is per distribution type")

	gs, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.NoError(t, gs.Validate())
	gs.RewardTypes = append(gs.RewardTypes, types.RewardType{Id: "network.extra", DistributionType: "network", Enabled: true, ClaimRule: noneRule()})
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidRewardType)
}
