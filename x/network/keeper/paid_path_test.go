package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/network/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// A transaction that pays a fee skips admission (Keeper.AdmitFeeExempt runs
// only for zero-fee transactions), so its msgs reach the handler with no
// admission check at all. These tests take every check AdmitFeeExempt makes
// and show that the handler makes it too, by calling the handler directly,
// as a paid transaction does.
//
// What a paid transaction skips is the daily quotas (open question FE-3,
// deliberately unchanged): admission counts and limits zero-fee msgs only.
// Two checks are found only at admission; they are documented below and
// reported, not changed.

// TestPaidActivateMakesAdmissionChecks: every MsgActivateNode admission check
// is also made by the handler.
func TestPaidActivateMakesAdmissionChecks(t *testing.T) {
	f, ms := setup(t)
	op := sample.AccAddress()
	f.IssueLicenses(t, op, 1)
	key := authorizeKey(t, f, ms, f.Ctx, op)
	activate := func(key, op, nodeType string) error {
		_, err := ms.ActivateNode(f.Ctx, &types.MsgActivateNode{ActivationAddress: key, Operator: op, NodeAddress: sample.AccAddress(), NodeType: nodeType})
		return err
	}

	// Admission: the key exists...
	require.ErrorIs(t, activate(sample.AccAddress(), op, f.NodeType), types.ErrUnauthorized)
	// ...is bound to the named operator...
	other := sample.AccAddress()
	f.IssueLicenses(t, other, 1)
	require.ErrorIs(t, activate(key, other, f.NodeType), types.ErrUnauthorized)
	// ...the node type is registered...
	require.ErrorIs(t, activate(key, op, "no.such.type"), types.ErrInvalidNodeType)
	// ...the operator holds a license of the node type's license type...
	require.ErrorIs(t, activate(key, op, f.NanoNodeType), types.ErrNoActiveLicenses)
	// ...and the key is active.
	_, err := ms.DeauthorizeActivationKey(f.Ctx, &types.MsgDeauthorizeActivationKey{Operator: op, ActivationAddress: key})
	require.NoError(t, err)
	require.ErrorIs(t, activate(key, op, f.NodeType), types.ErrUnauthorized)
}

// TestPaidDeactivateMakesAdmissionChecks: every MsgDeactivateNode admission
// check is also made by the handler.
func TestPaidDeactivateMakesAdmissionChecks(t *testing.T) {
	f, ms := setup(t)
	op := sample.AccAddress()
	f.IssueLicenses(t, op, 2)
	key := authorizeKey(t, f, ms, f.Ctx, op)
	node := activateNode(t, f, ms, f.Ctx, key, op)
	deactivate := func(signer, node string) error {
		_, err := ms.DeactivateNode(f.Ctx, &types.MsgDeactivateNode{Signer: signer, NodeAddress: node})
		return err
	}

	// The node exists.
	require.ErrorIs(t, deactivate(op, sample.AccAddress()), types.ErrNodeNotFound)
	// The signer is the operator, the node, or its still-active original key.
	require.ErrorIs(t, deactivate(sample.AccAddress(), node), types.ErrUnauthorized)
	_, err := ms.DeauthorizeActivationKey(f.Ctx, &types.MsgDeauthorizeActivationKey{Operator: op, ActivationAddress: key})
	require.NoError(t, err)
	require.ErrorIs(t, deactivate(key, node), types.ErrKeyDisabled)
	// The node is active.
	require.NoError(t, deactivate(op, node))
	require.ErrorIs(t, deactivate(op, node), types.ErrNodeDeactivated)
}

// TestPaidStatusUpdateMakesAdmissionChecks: the node-exists and node-active
// checks of MsgUpdateNodeStatus admission are also made by the handler.
func TestPaidStatusUpdateMakesAdmissionChecks(t *testing.T) {
	f, ms := setup(t)
	op := sample.AccAddress()
	f.IssueLicenses(t, op, 1)
	key := authorizeKey(t, f, ms, f.Ctx, op)
	node := activateNode(t, f, ms, f.Ctx, key, op)
	update := func(node string) error {
		_, err := ms.UpdateNodeStatus(f.Ctx, &types.MsgUpdateNodeStatus{NodeAddress: node})
		return err
	}

	require.ErrorIs(t, update(sample.AccAddress()), types.ErrNodeNotFound)
	_, err := ms.DeactivateNode(f.Ctx, &types.MsgDeactivateNode{Signer: op, NodeAddress: node})
	require.NoError(t, err)
	require.ErrorIs(t, update(node), types.ErrNodeDeactivated)
}

// TestPaidStatusUpdateSkipsLicenseCheck documents a check found only at
// admission (reported, not fixed): on a node's first counted status update of
// each UTC day, AdmitFeeExempt requires its operator to still hold a license
// of the node's type (keeper/admission.go, the EnsureOperatorLicensedForNodeType
// call in the MsgUpdateNodeStatus case). The UpdateNodeStatus handler
// (keeper/msg_server.go) does not. So a node whose operator has lost every
// license can still send status updates by paying a fee, and each one keeps
// the node counted in the operator's recent-activity window.
func TestPaidStatusUpdateSkipsLicenseCheck(t *testing.T) {
	f, ms := setup(t)
	op := sample.AccAddress()
	f.IssueLicenses(t, op, 1)
	key := authorizeKey(t, f, ms, f.Ctx, op)
	node := activateNode(t, f, ms, f.Ctx, key, op)
	f.RevokeLicenses(t, op, 1)

	// Zero-fee: admission refuses it.
	require.ErrorIs(t, f.Keeper.AdmitFeeExempt(f.Ctx, &types.MsgUpdateNodeStatus{NodeAddress: node}), types.ErrNoActiveLicenses)
	// Paid: the handler accepts it. This documents current behaviour.
	_, err := ms.UpdateNodeStatus(f.Ctx, &types.MsgUpdateNodeStatus{NodeAddress: node})
	require.NoError(t, err, "admission-only check: a paid status update is not license-gated")
}

// TestPaidStatusUpdateSkipsDailyLimit documents the status quota (FE-3): the
// handler re-reads the node's counter and rejects only a count above
// status_daily_limit, but admission never stores a count above the limit
// (it rejects the msg before writing). So the handler's check fires only if
// governance lowers the limit during a day, and paid status updates are not
// limited per day.
func TestPaidStatusUpdateSkipsDailyLimit(t *testing.T) {
	f, ms := setup(t)
	op := sample.AccAddress()
	f.IssueLicenses(t, op, 1)
	key := authorizeKey(t, f, ms, f.Ctx, op)
	node := activateNode(t, f, ms, f.Ctx, key, op)
	params, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)

	msg := &types.MsgUpdateNodeStatus{NodeAddress: node}
	for i := uint64(0); i < params.StatusDailyLimit; i++ {
		require.NoError(t, f.Keeper.AdmitFeeExempt(f.Ctx, msg))
	}
	require.ErrorIs(t, f.Keeper.AdmitFeeExempt(f.Ctx, msg), types.ErrQuotaExceeded)

	for i := 0; i < 3; i++ {
		_, err := ms.UpdateNodeStatus(f.Ctx, msg)
		require.NoError(t, err, "paid status updates are not limited per day")
	}

	// The handler's own check fires only when the limit is lowered below a
	// count already stored that day.
	setParams(t, f, func(p *types.Params) { p.StatusDailyLimit = 1 })
	_, err = ms.UpdateNodeStatus(f.Ctx, msg)
	require.ErrorIs(t, err, types.ErrQuotaExceeded)
}
