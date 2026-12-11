package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
)

// markProbe records feeexempt.Admitted for every message the router runs.
// It is installed as the router's circuit breaker, which baseapp's router
// calls with the same context it then passes to the message's handler
// (baseapp/msg_service_router.go), so what it sees is what a handler sees.
// It allows every message.
type markProbe struct {
	seen []bool
}

func (p *markProbe) IsAllowed(ctx context.Context, _ string) (bool, error) {
	p.seen = append(p.seen, feeexempt.Admitted(ctx))
	return true, nil
}

// testAdmittedMarkReachesHandler: through the real baseapp path, the context
// a message runs with carries the admitted mark for a zero-fee transaction
// the gate admitted, and not for the same message sent with a fee. One block
// holds a paid, a zero-fee and a paid transaction, so the test also shows the
// mark does not carry from one transaction to the next. Simulation shows the
// same. CheckTx runs no message handlers, so there is nothing to see there.
func testAdmittedMarkReachesHandler(t *testing.T, f *appFixture) {
	f.fund(t, f.key.addr)
	probe := &markProbe{}
	// The app sets no circuit breaker of its own; restore that afterwards.
	f.app.MsgServiceRouter().SetCircuit(probe)
	t.Cleanup(func() { f.app.MsgServiceRouter().SetCircuit(nil) })

	const paidGas = 300_000
	paid1, _ := f.activateMsg()
	free, _ := f.activateMsg()
	paid2, _ := f.activateMsg()
	res := f.nextBlock(t,
		f.signTxWith(t, signOpts{}, f.key, paidGas, f.paidFee(paidGas), paid1),
		f.signTxWith(t, signOpts{seqOffset: 1}, f.key, f.gasLimit(t, free), nil, free),
		f.signTxWith(t, signOpts{seqOffset: 2}, f.key, paidGas, f.paidFee(paidGas), paid2),
	)
	require.Len(t, res, 3)
	for i, r := range res {
		require.Zero(t, r.Code, "tx %d: %s", i, r.Log)
	}
	require.Equal(t, []bool{false, true, false}, probe.seen, "mark seen by the msgs of the block's txs")

	// Simulation runs the messages too.
	probe.seen = nil
	sim, _ := f.activateMsg()
	_, _, err := f.app.Simulate(f.signTx(t, f.key, f.gasLimit(t, sim), nil, sim))
	require.NoError(t, err)
	one := sdk.NewCoins(sdk.NewInt64Coin(evmDenom(), 1))
	_, _, err = f.app.Simulate(f.signTx(t, f.key, paidGas, one, sim))
	require.NoError(t, err)
	require.Equal(t, []bool{true, false}, probe.seen, "mark seen by simulated msgs")
}
