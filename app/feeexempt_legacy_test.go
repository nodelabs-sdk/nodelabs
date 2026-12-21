package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	networkkeeper "github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// TestFeeExemptLegacyExceptionOff: this app leaves the exception for old
// node software off, in the gate and in x/network's Params query.
func TestFeeExemptLegacyExceptionOff(t *testing.T) {
	app := newTestApp(t)
	opts := app.FeeExemptGate.Options()
	require.Zero(t, opts.LegacyGas)
	require.Nil(t, opts.LegacyTypeURLs)

	ctx, _ := blockCtx(app, 1, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)).CacheContext()
	require.NoError(t, app.NetworkKeeper.Params.Set(ctx, networktypes.DefaultParams()))
	resp, err := networkkeeper.NewQuerier(app.NetworkKeeper).Params(ctx, &networktypes.QueryParamsRequest{})
	require.NoError(t, err)
	require.Zero(t, resp.Params.MaxGaslessGas)
	require.Zero(t, resp.Params.MaxGaslessMsgs)
}

// TestFeeExemptLegacyExceptionLeavesTheVote: with the exception on for
// x/network's three messages, as a chain serving old node software would
// set it, a transaction carrying x/distro's vote, alone or beside a legacy
// message, keeps the limits this app's gate gives it; only a transaction of
// legacy messages alone gets the legacy figure.
func TestFeeExemptLegacyExceptionLeavesTheVote(t *testing.T) {
	app := newTestApp(t)
	opts := app.FeeExemptGate.Options()
	opts.LegacyGas = FeeExemptMaxGas
	for _, m := range networktypes.FeeExemptMessages() {
		opts.LegacyTypeURLs = append(opts.LegacyTypeURLs, m.TypeURL)
	}
	on, err := feeexemptante.NewGate(opts,
		feeexemptante.Registration{Messages: networktypes.FeeExemptMessages(), Admission: app.NetworkKeeper},
		feeexemptante.Registration{Messages: distrotypes.FeeExemptMessages(distrotypes.FeeExemptionsConfig{}), Admission: app.DistroKeeper},
	)
	require.NoError(t, err)

	vote := &distrotypes.MsgVote{}
	status := &networktypes.MsgUpdateNodeStatus{}
	for _, msgs := range [][]sdk.Msg{{vote}, {vote, status}, {status, vote}} {
		l := on.LimitsFor(msgs)
		require.False(t, l.Legacy)
		require.Equal(t, app.FeeExemptGate.LimitsFor(msgs), l)
		require.Less(t, l.Gas, uint64(FeeExemptMaxGas))
	}

	// A status update alone may declare what old node software declares.
	l := on.LimitsFor([]sdk.Msg{status})
	require.True(t, l.Legacy)
	require.Equal(t, uint64(FeeExemptMaxGas), l.Gas)
	require.Equal(t, app.FeeExemptGate.LimitsFor([]sdk.Msg{status}).Bytes, l.Bytes)
}
