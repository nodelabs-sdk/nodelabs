package keeper

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// AdmitFeeExempt is the admission check of this module's fee-exempt
// messages (types.FeeExemptMessages), which the app passes to its
// fee-exemption gate. The gate calls it only for a zero-fee transaction,
// after signature verification, and what it writes is kept even when the
// message then fails. The handlers see the transaction marked as admitted
// (feeexempt.Admitted) and count nothing again; a paid message skips
// admission and its handler counts it, so each message is counted once.
//
// For MsgVote it makes the checks the handler starts with (checkVote): the
// agent's voting-agent record and node, the distribution's status and round, and a
// duplicate of the operator's current vote. A duplicate is therefore
// rejected before the mempool, and in a block it fails here and uses no
// allowance. Then it counts the agent's allowance for the distribution and
// round (useVoteAllowance, D-20).
//
// For MsgAuthorizeVotingAgent and MsgRevokeVotingAgent, which a network may
// make fee-exempt (types.OptionalFeeExemptMessages), it makes the checks
// their handlers start with and counts the operator's daily changes
// (useAgentChange, D-142).
func (k Keeper) AdmitFeeExempt(ctx context.Context, msg sdk.Msg) error {
	switch m := msg.(type) {
	case *types.MsgVote:
		// The transaction's ValidateBasic ran before the ante chain; this
		// keeps the check independent of that.
		if err := m.Validate(); err != nil {
			return err
		}
		t, err := k.checkVote(ctx, m)
		if err != nil {
			return err
		}
		return k.useVoteAllowance(ctx, m, t)
	case *types.MsgAuthorizeVotingAgent:
		if err := m.ValidateBasic(); err != nil {
			return err
		}
		params, err := k.GetParams(ctx)
		if err != nil {
			return err
		}
		if err := k.checkAuthorize(ctx, m, params); err != nil {
			return err
		}
		return k.useAgentChange(ctx, m.Operator, params)
	case *types.MsgRevokeVotingAgent:
		if err := m.ValidateBasic(); err != nil {
			return err
		}
		if _, err := k.checkRevoke(ctx, m); err != nil {
			return err
		}
		params, err := k.GetParams(ctx)
		if err != nil {
			return err
		}
		return k.useAgentChange(ctx, m.Operator, params)
	default:
		return types.ErrUnauthorized.Wrapf("%s is not a fee-exempt message of the distro module", sdk.MsgTypeURL(msg))
	}
}
