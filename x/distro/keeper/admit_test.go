package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	protov2 "google.golang.org/protobuf/proto"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// zeroFeeTx is a transaction that pays no fee: what the fee-exemption gate
// admits when every message is listed.
type zeroFeeTx struct{ msgs []sdk.Msg }

func (tx zeroFeeTx) GetMsgs() []sdk.Msg                    { return tx.msgs }
func (tx zeroFeeTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }
func (tx zeroFeeTx) GetGas() uint64                        { return 1_000_000 }
func (tx zeroFeeTx) GetFee() sdk.Coins                     { return sdk.Coins{} }
func (tx zeroFeeTx) FeePayer() []byte                      { return nil }
func (tx zeroFeeTx) FeeGranter() []byte                    { return nil }

// gate builds a fee-exemption gate over the fixture's keeper, with the
// module's required list and, when withAgentChanges is set, the
// voting-agent list: a gate built in tests, since nodelabsd lists only the
// vote (P-22).
func gate(t testing.TB, f *keepertest.Fixture, withAgentChanges bool) *feeexemptante.Gate {
	t.Helper()
	return gateFor(t, f, types.FeeExemptionsConfig{VotingAgentMessages: withAgentChanges})
}

// gateFor builds a fee-exemption gate over the fixture's keeper with the
// lists fe turns on.
func gateFor(t testing.TB, f *keepertest.Fixture, fe types.FeeExemptionsConfig) *feeexemptante.Gate {
	t.Helper()
	g, err := feeexemptante.NewGate(feeexemptante.Options{BaseGas: feeexempt.MeasuredBaseGas, BaseTxBytes: feeexempt.MeasuredBaseTxBytes},
		feeexemptante.Registration{Messages: types.FeeExemptMessages(fe), Admission: f.Keeper})
	require.NoError(t, err)
	return g
}

// admit runs a zero-fee transaction of msgs through the gate's admission
// decorator, as the ante chain would, and returns the context the message
// handlers then get: marked as admitted when every admission check passed.
func admit(t testing.TB, g *feeexemptante.Gate, ctx sdk.Context, msgs ...sdk.Msg) (sdk.Context, error) {
	t.Helper()
	var out sdk.Context
	_, err := g.AdmissionDecorator().AnteHandle(ctx, zeroFeeTx{msgs: msgs}, false, func(c sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
		out = c
		return c, nil
	})
	return out, err
}
