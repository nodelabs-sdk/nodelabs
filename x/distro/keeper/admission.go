package keeper

import (
	"context"

	"cosmossdk.io/collections"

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
// their handlers start with and counts the operator's free changes for the
// day (useAgentChange, D-142). This is the only place they are counted: a
// paid change has no daily limit.
//
// For MsgClaim, which a network may make fee-exempt for the sender's own
// rewards (fee_exemptions.self_claims, D-203), it makes admitSelfClaim's
// checks and keeps the rewards the claim will pay in FreeClaimRewards until
// the end of the block.
func (k Keeper) AdmitFeeExempt(ctx context.Context, msg sdk.Msg) error {
	switch m := msg.(type) {
	case *types.MsgClaim:
		return k.admitSelfClaim(ctx, m)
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

// admitSelfClaim is the admission check of a zero-fee claim (Technical
// reference 7.7, D-203), in this order:
//
//  1. fee_exemptions.self_claims is on (ErrUnauthorized otherwise). The
//     start-up checks refuse a node whose gate lists MsgClaim while it is
//     off, so with it off a zero-fee claim is an ordinary transaction that
//     pays the fee and this is never reached; it is checked again here so a
//     gate built against the configuration fails closed.
//  2. The claimer is the recipient of every item: each item's recipient is
//     the claimer's address, as text (ErrFeeExemptClaimForOthers). A valid
//     item names its recipient in canonical bech32, as the claimer must be,
//     so a reward of the claimer's own always matches.
//  3. Every check of a claim passes (planClaim, the handler's own checks,
//     with the same errors), with the rewards in FreeClaimRewards treated as
//     already paid: so a second zero-fee claim for a reward that an
//     admitted one will pay in this block fails with ErrClaimAlreadyPaid,
//     or skips it if the claim names claim.already_paid in skip.
//  4. At least one item would be paid. Otherwise it fails with
//     ErrClaimIneligible if any reward was skipped as ineligible, and with
//     ErrClaimAlreadyPaid if every one was already paid, even though skip
//     names every reason: a zero-fee claim that pays nothing is refused.
//
// Then each item that would be paid is added to FreeClaimRewards. It is
// needed because a claim marks its rewards as paid only when its handler
// runs: until then, copies of the same claim would all pass. The gate's
// caps decorator has already limited the transaction to one MsgClaim
// (MaxPerTx 1) and its gas and size to the published figures.
//
// The transaction carries no fee, so everything here is work a node does
// for free when the claim is refused: the reads of planClaim (at most four
// per item and three for the message, and the network's claim check once
// per unpaid item), one FreeClaimRewards read per unpaid item in a
// FINALIZED date, and the proof hashes of every item. The reads and the
// claim check are metered by the transaction's gas meter, whose limit the
// caps decorator has held to the zero-fee limit. The proof hashes are not
// metered: only the transaction's size limit, which bounds the items and
// their proof hashes, holds them. A claim admitted here whose declared gas
// is too little for its handler runs out of gas there and fails with no
// fee, its sequence used and its rewards unpaid, so it can be sent again in
// the next block (TestDistroSelfClaimOutOfGasIsFreeKnownLimit).
//
// It is the only code that reads or writes FreeClaimRewards.
func (k Keeper) admitSelfClaim(ctx context.Context, m *types.MsgClaim) error {
	if !k.config.FeeExemptions.SelfClaims {
		return types.ErrUnauthorized.Wrap("claims are not fee-exempt on this chain (fee_exemptions.self_claims is off): pay the fee")
	}
	if err := types.ValidateAddress("claimer", m.Claimer); err != nil {
		return err
	}
	for i := range m.Items {
		if r := m.Items[i].Recipient; r != m.Claimer {
			return types.ErrFeeExemptClaimForOthers.Wrapf("item %d pays %s, not the claimer %s", i, r, m.Claimer)
		}
	}
	plan, err := k.planClaim(ctx, m, func(ctx context.Context, key collections.Triple[string, uint32, uint64]) (bool, error) {
		return k.freeClaimRewards.Has(ctx, key)
	})
	if err != nil {
		return err
	}
	var paying int
	for _, e := range plan.entries {
		if e.pay {
			paying++
		}
	}
	if paying == 0 {
		var ineligible []*claimEntry
		for _, e := range plan.skipped {
			if !e.alreadyPaid {
				ineligible = append(ineligible, e)
			}
		}
		if len(ineligible) > 0 {
			return types.ErrClaimIneligible.Wrapf("a zero-fee claim must pay at least one reward: %s", claimFailureText(ineligible, len(plan.entries)))
		}
		return types.ErrClaimAlreadyPaid.Wrapf("a zero-fee claim must pay at least one reward: %s", claimFailureText(plan.skipped, len(plan.entries)))
	}
	// In message order, so every node writes the same keys in the same
	// order.
	for _, e := range plan.entries {
		if !e.pay {
			continue
		}
		if err := k.freeClaimRewards.Set(ctx, collections.Join3(e.item.DistributionType, e.leaf.Day, e.item.Index)); err != nil {
			return err
		}
	}
	return nil
}
