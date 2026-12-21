package app

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
	distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	licensetest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// The largest authorization and revocation, which the optional fee-exempt
// figures of MsgAuthorizeVotingAgent and MsgRevokeVotingAgent are measured
// at (D-143). This app does not make them fee-exempt (P-22); a network that
// does uses these figures.
//
// The messages: the operator signs, so its address is a key's, 20 bytes,
// the longest a signer has; the agent is an allowanceAddrLen-byte (32)
// address, activated under the operator with a node type of
// longNodeTypeLen (64) characters.
//
// The stored state that makes them cost most:
//   - voting.agents.max_per_operator at its most, 50, and the operator
//     already holding 49 agents of allowanceAddrLen bytes, so authorizing
//     walks 49 index entries before it finds room (countAgents);
//   - voting.agents.max_changes_per_day at its most, 1,000, and the
//     operator's counter for today already written with a count of 998, so
//     both messages read and rewrite it at its widest;
//   - each measured once as the operator's first transaction, which also
//     sets its public key, and once after.

// agentsMeasureParams sets the agent parameters at their most.
func agentsMeasureParams(t *testing.T, f *appFixture) {
	t.Helper()
	ctx := f.uncachedCtx()
	p, err := f.app.DistroKeeper.Params.Get(ctx)
	require.NoError(t, err)
	p.Voting.Agents.MaxPerOperator, p.Voting.Agents.MaxChangesPerDay = 50, 1000
	require.NoError(t, p.Validate())
	require.NoError(t, f.app.DistroKeeper.Params.Set(ctx, p))
	f.nextBlock(t)
}

// agentsMeasureOperator is an operator, with a key, holding 49 agents and a
// daily count of 998, with a node of its own not yet authorized.
type agentsMeasureOperator struct {
	operator testAccount
	node     sdk.AccAddress
}

func newAgentsMeasureOperator(t *testing.T, f *appFixture, kt keyType, nodeType, licenseType string) agentsMeasureOperator {
	t.Helper()
	acc := kt.gen(t)
	op := newMeasureOperator(t, f, kt, acc.addr, nodeType, licenseType)
	node := sizedAddress(t, allowanceAddrLen)
	f.deliver(t, op.key, &networktypes.MsgActivateNode{ActivationAddress: op.key.addr.String(), Operator: op.operator,
		NodeAddress: node.String(), NodeType: op.nodeType})

	ctx := f.uncachedCtx()
	k := f.app.DistroKeeper
	for range 49 {
		agent := sizedAddress(t, allowanceAddrLen).String()
		require.NoError(t, k.VotingAgents.Set(ctx, agent, distrotypes.VotingAgent{Agent: agent, Operator: op.operator,
			AuthorizedHeight: 1 << 62, AuthorizedTime: f.time}))
		require.NoError(t, k.AgentsByOperator.Set(ctx, collections.Join(op.operator, agent)))
	}
	require.NoError(t, k.AgentChangeCounters.Set(ctx, op.operator, distrotypes.DailyCounter{Count: 998, LastTime: f.time}))
	f.nextBlock(t)
	return agentsMeasureOperator{operator: acc, node: node}
}

// beyondBase is what c uses beyond the base figures, or zero: a small
// transaction from a signer whose key is already set can use less gas than
// the measured base, which is the cost of a first transaction.
func beyondBase(c, base cost) cost {
	sub := func(a, b uint64) uint64 {
		if a < b {
			return 0
		}
		return a - b
	}
	return cost{gas: sub(c.gas, base.gas), bytes: sub(c.bytes, base.bytes)}
}

func (o agentsMeasureOperator) authorize() *distrotypes.MsgAuthorizeVotingAgent {
	return &distrotypes.MsgAuthorizeVotingAgent{Operator: o.operator.addr.String(), Agent: o.node.String()}
}

func (o agentsMeasureOperator) revoke() *distrotypes.MsgRevokeVotingAgent {
	return &distrotypes.MsgRevokeVotingAgent{Operator: o.operator.addr.String(), Agent: o.node.String()}
}

// TestDistroAgentsMeasure is the recorded measurement behind the optional
// fee-exempt figures of MsgAuthorizeVotingAgent and MsgRevokeVotingAgent.
// For both key types it delivers the largest authorization and revocation
// in the stored state that makes them cost most (see above), with the
// gate's limits lifted and the optional list registered, each as the
// operator's first transaction and as a later one. It asserts that neither
// costs more than its published figures, that the recorded figures are the
// measured ones and the published ones the headroom rule's values for
// them, and that each fits the app's ceilings.
//
// Then it checks the optional list against a gate built here with the
// app's own base figures and ceilings: the largest authorization and
// revocation go through as zero-fee transactions declaring their limits,
// and each is counted once against the daily limit. Under the app's own
// gate, which lists only the vote, a zero-fee authorization is refused.
func TestDistroAgentsMeasure(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newVotingAppFixture(t)
	agentsMeasureParams(t, f)
	longNodeType := strings.Repeat("n", longNodeTypeLen)
	const longLicenseType = "nodelabs.node.long"
	ctx := f.uncachedCtx()
	licensetest.SeedActiveLicenses(t, f.app.LicenseKeeper, ctx, newTestAccount().addr.String(), longLicenseType, 1)
	require.NoError(t, f.app.NetworkKeeper.NodeTypes.Set(ctx, longNodeType, networktypes.NodeType{Id: longNodeType, LicenseTypeId: longLicenseType}))
	require.NoError(t, f.app.NetworkKeeper.NodeTypeByLicenseType.Set(ctx, longLicenseType, longNodeType))
	f.nextBlock(t)

	optional := distrotypes.OptionalFeeExemptMessages()
	require.Len(t, optional, 2)
	authURL, revokeURL := sdk.MsgTypeURL(&distrotypes.MsgAuthorizeVotingAgent{}), sdk.MsgTypeURL(&distrotypes.MsgRevokeVotingAgent{})
	require.Equal(t, authURL, optional[0].TypeURL)
	require.Equal(t, revokeURL, optional[1].TypeURL)

	restore := f.liftLimits(t)
	f.msgSizes = map[string]uint64{}
	base := cost{gas: feeexempt.MeasuredBaseGas, bytes: feeexempt.MeasuredBaseTxBytes}
	var worstAuth, worstRevoke cost
	var measuredTxs []measured
	for _, kt := range keyTypes {
		// The authorization is the operator's first transaction, the
		// revocation its second.
		a := newAgentsMeasureOperator(t, f, kt, longNodeType, longLicenseType)
		authFirst := f.deliver(t, a.operator, a.authorize())
		revokeLater := f.deliver(t, a.operator, a.revoke())
		// The revocation is the operator's first transaction: the agent is
		// authorized directly.
		b := newAgentsMeasureOperator(t, f, kt, longNodeType, longLicenseType)
		ctx := f.uncachedCtx()
		_, err := distrokeeper.NewMsgServerImpl(f.app.DistroKeeper).AuthorizeVotingAgent(ctx, b.authorize())
		require.NoError(t, err)
		// That counted a change; the count goes back to 998.
		require.NoError(t, f.app.DistroKeeper.AgentChangeCounters.Set(ctx, b.operator.addr.String(),
			distrotypes.DailyCounter{Count: 998, LastTime: f.time}))
		f.nextBlock(t)
		revokeFirst := f.deliver(t, b.operator, b.revoke())
		authLater := f.deliver(t, b.operator, b.authorize())

		t.Logf("%s largest authorization: first transaction %d gas %d B, later %d gas %d B", kt.name,
			authFirst.gas, authFirst.bytes, authLater.gas, authLater.bytes)
		t.Logf("%s largest revocation: first transaction %d gas %d B, later %d gas %d B", kt.name,
			revokeFirst.gas, revokeFirst.bytes, revokeLater.gas, revokeLater.bytes)
		for _, c := range []cost{authFirst, authLater} {
			worstAuth.atLeast(beyondBase(c, base))
		}
		for _, c := range []cost{revokeFirst, revokeLater} {
			worstRevoke.atLeast(beyondBase(c, base))
		}
		measuredTxs = append(measuredTxs,
			measured{kt.name + " authorization, first", authFirst, a.authorize(), 1},
			measured{kt.name + " authorization, later", authLater, a.authorize(), 1},
			measured{kt.name + " revocation, first", revokeFirst, a.revoke(), 1},
			measured{kt.name + " revocation, later", revokeLater, a.revoke(), 1})
	}
	sizes := f.msgSizes
	f.msgSizes = nil
	// An operator for the zero-fee checks below, set up while the limits
	// are lifted.
	o := newAgentsMeasureOperator(t, f, keyTypes[0], longNodeType, longLicenseType)
	restore()

	for _, c := range []struct {
		name          string
		worst         cost
		msg           feeexempt.Message
		measuredGas   uint64
		measuredBytes uint64
	}{
		{"authorize", worstAuth, optional[0], distrotypes.MeasuredAuthorizeGas, distrotypes.MeasuredAuthorizeBytes},
		{"revoke", worstRevoke, optional[1], distrotypes.MeasuredRevokeGas, distrotypes.MeasuredRevokeBytes},
	} {
		t.Logf("largest %s less the measured base (%d gas, %d B): %d gas %d B; message as sent %d B; headroom rule gives %d gas %d B; published %d gas %d B",
			c.name, base.gas, base.bytes, c.worst.gas, c.worst.bytes, sizes[c.msg.TypeURL],
			feeexempt.WithHeadroom(c.worst.gas, feeexempt.GasUnit), feeexempt.WithHeadroom(c.worst.bytes, feeexempt.BytesUnit),
			c.msg.MaxGas, c.msg.MaxBytes)
		// Neither costs more than its published figures.
		require.LessOrEqual(t, c.worst.gas, c.msg.MaxGas, "%s gas within the published MaxGas", c.name)
		require.LessOrEqual(t, c.worst.bytes, c.msg.MaxBytes, "%s size within the published MaxBytes", c.name)
		require.LessOrEqual(t, sizes[c.msg.TypeURL], c.msg.MaxBytes, "%s message size", c.name)
		// The recorded figures are the measured ones, and the published ones
		// the headroom rule's values for them.
		require.Equal(t, c.worst.gas, c.measuredGas, "%s measured gas", c.name)
		require.Equal(t, c.worst.bytes, c.measuredBytes, "%s measured bytes", c.name)
		require.Equal(t, feeexempt.WithHeadroom(c.worst.gas, feeexempt.GasUnit), c.msg.MaxGas, "%s MaxGas", c.name)
		require.Equal(t, feeexempt.WithHeadroom(c.worst.bytes, feeexempt.BytesUnit), c.msg.MaxBytes, "%s MaxBytes", c.name)
		require.Equal(t, uint64(1), c.msg.MaxPerTx, "%s MaxPerTx", c.name)
	}

	// A gate built here, with the app's base figures and ceilings and the
	// optional list: every measured transaction fits its message's limit and
	// the ceilings.
	appOpts := f.app.FeeExemptGate.Options()
	testGate, err := feeexemptante.NewGate(appOpts,
		feeexemptante.Registration{Messages: networktypes.FeeExemptMessages(), Admission: f.app.NetworkKeeper},
		feeexemptante.Registration{Messages: distrotypes.FeeExemptMessages(distrotypes.FeeExemptionsConfig{VotingAgentMessages: true}), Admission: f.app.DistroKeeper},
	)
	require.NoError(t, err)
	for _, m := range measuredTxs {
		limit := testGate.LimitsFor([]sdk.Msg{m.msg})
		require.LessOrEqual(t, m.c.gas, limit.Gas, "%s gas", m.name)
		require.LessOrEqual(t, m.c.bytes, limit.Bytes, "%s bytes", m.name)
		require.LessOrEqual(t, limit.Gas, uint64(FeeExemptMaxGas), "%s limit within the gas ceiling", m.name)
		require.LessOrEqual(t, limit.Bytes, uint64(FeeExemptMaxTxBytes), "%s limit within the size ceiling", m.name)
		t.Logf("%s: %d of %d gas, %d of %d B", m.name, m.c.gas, limit.Gas, m.c.bytes, limit.Bytes)
	}

	// Under the app's own gate a zero-fee authorization is refused: it is
	// not fee-exempt here.
	require.False(t, f.app.FeeExemptGate.IsFeeExempt(authURL))
	res := f.nextBlock(t, f.signTx(t, o.operator, 500_000, nil, o.authorize()))[0]
	requireCode(t, sdkerrors.ErrInsufficientFee, res.Code, res.Codespace, res.Log)

	// Under the gate built here, the largest authorization and revocation
	// are valid zero-fee transactions declaring their limits, and each is
	// counted once against the daily limit: 998 before, 1,000 after.
	saved := *f.app.FeeExemptGate
	*f.app.FeeExemptGate = *testGate
	defer func() { *f.app.FeeExemptGate = saved }()
	changes := func() uint32 {
		r, err := distrokeeper.NewQuerier(f.app.DistroKeeper).AgentChanges(f.queryCtx(),
			&distrotypes.QueryAgentChangesRequest{Operator: o.operator.addr.String()})
		require.NoError(t, err)
		return r.Used
	}
	require.Equal(t, uint32(998), changes())
	for _, msg := range []sdk.Msg{o.authorize(), o.revoke()} {
		bz := f.signTx(t, o.operator, f.gasLimit(t, msg), nil, msg)
		require.LessOrEqual(t, uint64(len(bz)), testGate.LimitsFor([]sdk.Msg{msg}).Bytes)
		res := f.nextBlock(t, bz)[0]
		require.Zero(t, res.Code, "%s: %s", sdk.MsgTypeURL(msg), res.Log)
		t.Logf("%s zero-fee: declared %d, used %d gas, %d B", sdk.MsgTypeURL(msg), f.gasLimit(t, msg), res.GasUsed, len(bz))
	}
	require.Equal(t, uint32(1000), changes())
	// The limit holds for zero-fee changes too: refused at admission.
	msg := o.authorize()
	res = f.nextBlock(t, f.signTx(t, o.operator, f.gasLimit(t, msg), nil, msg))[0]
	requireCode(t, distrotypes.ErrVotingAgentChangeLimit, res.Code, res.Codespace, res.Log)
	require.Equal(t, uint32(1000), changes())
}
