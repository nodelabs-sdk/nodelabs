package keeper_test

import (
	"strings"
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
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, Precision: 8, ActivationDay: day(t, "2026-11-01")}}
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
	msg := func(v uint32, precision uint32, activation string) *types.MsgRegisterAlgorithmVersion {
		return &types.MsgRegisterAlgorithmVersion{Authority: f.Authority, Version: v, Precision: precision, ActivationDay: activation,
			ChangeDescription: "c", ChangeUri: "ipfs://x", ChangeHash: []byte{1}, ReleaseHash: []byte{0xab, 0xcd}, TestVectorRoots: [][]byte{{2}}}
	}
	// An activation day that has ended is refused. Version 1 activates on
	// 2026-11-01, so only the ended-day rule (the last date that has ended
	// is 2026-11-13) can refuse 2026-11-13.
	_, err := ms.RegisterAlgorithmVersion(f.Ctx, msg(2, 8, "2026-11-13"))
	requireRegistered(t, err, types.ErrInvalidActivationDay)
	require.ErrorContains(t, err, "activation_day 2026-11-13 is not after the last date that has ended, 2026-11-13")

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
		t.Run(name, func(t *testing.T) {
			_, err := ms.RegisterAlgorithmVersion(f.Ctx, c.msg)
			requireRegistered(t, err, c.want)
		})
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
