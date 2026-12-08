package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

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

// configured returns a fixture with params configured, base_decimals 18,
// version 1 from 2026-11-01 and its first block run on 2026-11-14, so the
// last date that has ended is 2026-11-13. No type is defined. The limit rules give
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
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, EffectiveDay: day(t, "2026-11-01"), FormatVersion: 1}}
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	f.Ctx = block(t, f, 100, at(t, "2026-11-14T10:00:00Z"))
	return f
}

func noneRule() types.ClaimRule {
	return types.ClaimRule{Kind: types.ClaimRuleKind_CLAIM_RULE_KIND_NONE}
}

func TestRegisterAlgorithmVersion(t *testing.T) {
	f := configured(t)
	ms := newMsgServer(f)
	msg := func(v uint32, precision uint32, effective string) *types.MsgRegisterAlgorithmVersion {
		return &types.MsgRegisterAlgorithmVersion{Authority: f.Authority, Version: v, Precision: precision, EffectiveDay: effective, FormatVersion: 1}
	}
	// An effective day that has ended is refused. Version 1 takes effect on
	// 2026-11-01, so only the ended-day rule (the last date that has ended
	// is 2026-11-13) can refuse 2026-11-13.
	_, err := ms.RegisterAlgorithmVersion(f.Ctx, msg(2, 8, "2026-11-13"))
	requireRegistered(t, err, types.ErrInvalidEffectiveDay)
	require.ErrorContains(t, err, "effective_day 2026-11-13 is not after the last date that has ended, 2026-11-13")

	ctx := f.Ctx.WithEventManager(sdk.NewEventManager()).WithBlockHeight(123)
	_, err = ms.RegisterAlgorithmVersion(ctx, msg(2, 8, "2026-11-20"))
	require.NoError(t, err)
	got, err := f.Keeper.AlgorithmVersions.Get(f.Ctx, 2)
	require.NoError(t, err)
	require.Equal(t, types.AlgorithmVersion{Version: 2, EffectiveDay: day(t, "2026-11-20"), Precision: 8, FormatVersion: 1}, got)
	ev := eventsOf(ctx, types.EventTypeAlgorithmVersionRegistered)
	require.Len(t, ev, 1)
	require.Equal(t, "2", attr(t, ev[0], types.AttributeKeyVersion))
	require.Equal(t, "2026-11-20", attr(t, ev[0], types.AttributeKeyEffectiveDay))
	require.Equal(t, "8", attr(t, ev[0], types.AttributeKeyPrecision))
	require.Equal(t, "1", attr(t, ev[0], types.AttributeKeyFormatVersion))
	require.Equal(t, f.Authority, attr(t, ev[0], types.AttributeKeySigner))

	// The date of the block itself has not ended: a version may take effect
	// from today.
	_, err = ms.RegisterAlgorithmVersion(f.Ctx, msg(3, 8, "2026-11-14"))
	requireRegistered(t, err, types.ErrInvalidEffectiveDay) // not after version 2's

	for name, c := range map[string]struct {
		msg  *types.MsgRegisterAlgorithmVersion
		want *errorsmod.Error
	}{
		"not greater":        {msg(2, 8, "2026-11-25"), types.ErrAlgorithmVersionExists},
		"not after previous": {msg(3, 8, "2026-11-20"), types.ErrInvalidEffectiveDay},
		"precision over 18":  {msg(3, 19, "2026-11-25"), types.ErrInvalidPrecision},
		"malformed date":     {msg(3, 8, "2026/11/25"), types.ErrInvalidDate},
		"version 0":          {msg(0, 8, "2026-11-25"), sdkerrors.ErrInvalidRequest},
		"format unsupported": {func() *types.MsgRegisterAlgorithmVersion {
			m := msg(3, 8, "2026-11-25")
			m.FormatVersion = 2
			return m
		}(), types.ErrUnsupportedFormatVersion},
		"format 0": {func() *types.MsgRegisterAlgorithmVersion {
			m := msg(3, 8, "2026-11-25")
			m.FormatVersion = 0
			return m
		}(), types.ErrUnsupportedFormatVersion},
		"not the authority": {func() *types.MsgRegisterAlgorithmVersion {
			m := msg(3, 8, "2026-11-25")
			m.Authority = sample.AccAddress()
			return m
		}(), types.ErrUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ms.RegisterAlgorithmVersion(f.Ctx, c.msg)
			requireRegistered(t, err, c.want)
		})
	}
	// Precision above base_decimals is refused.
	g := keepertest.NewFixture(t)
	_, err = newMsgServer(g).RegisterAlgorithmVersion(g.Ctx, &types.MsgRegisterAlgorithmVersion{Authority: g.Authority, Version: 1, Precision: 1,
		EffectiveDay: "2026-11-25", FormatVersion: 1})
	requireRegistered(t, err, types.ErrInvalidPrecision)
}

// A version can be updated or removed only before it takes effect: once a
// date it applies to has ended, it is fixed (D-83).
func TestUpdateAndRemoveAlgorithmVersion(t *testing.T) {
	f := configured(t) // version 1 from 2026-11-01; today is 2026-11-14
	ms := newMsgServer(f)
	register := func(v uint32, effective string) {
		t.Helper()
		_, err := ms.RegisterAlgorithmVersion(f.Ctx, &types.MsgRegisterAlgorithmVersion{Authority: f.Authority, Version: v,
			Precision: 8, EffectiveDay: effective, FormatVersion: 1})
		require.NoError(t, err)
	}
	update := func(ctx sdk.Context, v uint32, effective string, precision uint32) error {
		_, err := ms.UpdateAlgorithmVersion(ctx, &types.MsgUpdateAlgorithmVersion{Authority: f.Authority, Version: v,
			EffectiveDay: effective, Precision: precision, FormatVersion: 1})
		return err
	}
	remove := func(ctx sdk.Context, v uint32) error {
		_, err := ms.RemoveAlgorithmVersion(ctx, &types.MsgRemoveAlgorithmVersion{Authority: f.Authority, Version: v})
		return err
	}
	register(2, "2026-11-20")
	register(3, "2026-11-25")

	// Version 1 is in effect: it can be neither changed nor removed.
	requireRegistered(t, update(f.Ctx, 1, "2026-11-01", 6), types.ErrAlgorithmVersionInEffect)
	requireRegistered(t, remove(f.Ctx, 1), types.ErrNotLatestAlgorithmVersion)

	// Version 2 is not: it can move between its neighbours and change
	// precision.
	ctx := f.Ctx.WithEventManager(sdk.NewEventManager())
	require.NoError(t, update(ctx, 2, "2026-11-22", 6))
	got, err := f.Keeper.AlgorithmVersions.Get(f.Ctx, 2)
	require.NoError(t, err)
	require.Equal(t, types.AlgorithmVersion{Version: 2, EffectiveDay: day(t, "2026-11-22"), Precision: 6, FormatVersion: 1}, got)
	ev := eventsOf(ctx, types.EventTypeAlgorithmVersionUpdated)
	require.Len(t, ev, 1)
	require.Equal(t, "2026-11-22", attr(t, ev[0], types.AttributeKeyEffectiveDay))
	require.Equal(t, "2026-11-20", attr(t, ev[0], types.AttributeKeyPreviousEffectiveDay))
	require.Equal(t, "6", attr(t, ev[0], types.AttributeKeyPrecision))
	require.Equal(t, "8", attr(t, ev[0], types.AttributeKeyPreviousPrecision))
	require.Equal(t, f.Authority, attr(t, ev[0], types.AttributeKeySigner))

	for name, c := range map[string]struct {
		err  error
		want *errorsmod.Error
	}{
		"not after the previous":    {update(f.Ctx, 2, "2026-11-01", 8), types.ErrInvalidEffectiveDay},
		"not before the next":       {update(f.Ctx, 2, "2026-11-25", 8), types.ErrInvalidEffectiveDay},
		"to a date that has ended":  {update(f.Ctx, 2, "2026-11-13", 8), types.ErrInvalidEffectiveDay},
		"unknown version":           {update(f.Ctx, 9, "2026-11-30", 8), types.ErrAlgorithmVersionNotFound},
		"precision over base":       {update(f.Ctx, 2, "2026-11-22", 19), types.ErrInvalidPrecision},
		"remove one not the latest": {remove(f.Ctx, 2), types.ErrNotLatestAlgorithmVersion},
		"remove an unknown version": {remove(f.Ctx, 9), types.ErrAlgorithmVersionNotFound},
		"update by another": {func() error {
			_, err := ms.UpdateAlgorithmVersion(f.Ctx, &types.MsgUpdateAlgorithmVersion{Authority: sample.AccAddress(), Version: 2, EffectiveDay: "2026-11-22", FormatVersion: 1})
			return err
		}(), types.ErrUnauthorized},
		"remove by another": {func() error {
			_, err := ms.RemoveAlgorithmVersion(f.Ctx, &types.MsgRemoveAlgorithmVersion{Authority: sample.AccAddress(), Version: 3})
			return err
		}(), types.ErrUnauthorized},
		"update to an unknown format": {func() error {
			_, err := ms.UpdateAlgorithmVersion(f.Ctx, &types.MsgUpdateAlgorithmVersion{Authority: f.Authority, Version: 2, EffectiveDay: "2026-11-22", FormatVersion: 2})
			return err
		}(), types.ErrUnsupportedFormatVersion},
	} {
		t.Run(name, func(t *testing.T) { requireRegistered(t, c.err, c.want) })
	}

	// The latest, not in effect, can be removed; then version 2 is the latest.
	ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	require.NoError(t, remove(ctx, 3))
	has, err := f.Keeper.AlgorithmVersions.Has(f.Ctx, 3)
	require.NoError(t, err)
	require.False(t, has)
	ev = eventsOf(ctx, types.EventTypeAlgorithmVersionRemoved)
	require.Len(t, ev, 1)
	require.Equal(t, "3", attr(t, ev[0], types.AttributeKeyVersion))
	require.Equal(t, "2026-11-25", attr(t, ev[0], types.AttributeKeyEffectiveDay))

	// A version taking effect today has not taken effect: no date it applies
	// to has ended. On 2026-11-22 version 2 can still be changed; on
	// 2026-11-23 it cannot.
	f.Ctx = block(t, f, 101, at(t, "2026-11-22T10:00:00Z"))
	require.NoError(t, update(f.Ctx, 2, "2026-11-22", 7))
	f.Ctx = block(t, f, 102, at(t, "2026-11-23T10:00:00Z"))
	requireRegistered(t, update(f.Ctx, 2, "2026-11-24", 7), types.ErrAlgorithmVersionInEffect)
	requireRegistered(t, remove(f.Ctx, 2), types.ErrAlgorithmVersionInEffect)
	got, err = f.Keeper.AlgorithmVersions.Get(f.Ctx, 2)
	require.NoError(t, err)
	require.Equal(t, uint32(7), got.Precision)
}

// The first version must stay in effect by every coded type's first date,
// so an update cannot move it past one and the only version cannot be
// removed while types exist.
func TestAlgorithmVersionKeepsTypesCovered(t *testing.T) {
	f := keepertest.NewFixtureWithTypes(t, types.DistributionType{Id: "network", StartDay: day(t, "2026-12-01"),
		RewardTypes: []types.RewardType{{Id: "network.node", ClaimRule: noneRule()}}})
	f.Rules.BaseDecimals = 18
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, EffectiveDay: day(t, "2026-11-20"), FormatVersion: 1}}
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	f.Ctx = block(t, f, 100, at(t, "2026-11-14T10:00:00Z"))
	ms := newMsgServer(f)

	_, err := ms.UpdateAlgorithmVersion(f.Ctx, &types.MsgUpdateAlgorithmVersion{Authority: f.Authority, Version: 1,
		EffectiveDay: "2026-12-02", Precision: 8, FormatVersion: 1})
	requireRegistered(t, err, types.ErrInvalidEffectiveDay)
	_, err = ms.UpdateAlgorithmVersion(f.Ctx, &types.MsgUpdateAlgorithmVersion{Authority: f.Authority, Version: 1,
		EffectiveDay: "2026-12-01", Precision: 8, FormatVersion: 1})
	require.NoError(t, err)
	_, err = ms.RemoveAlgorithmVersion(f.Ctx, &types.MsgRemoveAlgorithmVersion{Authority: f.Authority, Version: 1})
	requireRegistered(t, err, types.ErrInvalidEffectiveDay)
}

// 2025-03-29 is day 20,176, both ways.
func TestDayConversion(t *testing.T) {
	require.Equal(t, uint32(20176), day(t, "2025-03-29"))
	require.Equal(t, "2025-03-29", types.DateFromDay(20176))
}
