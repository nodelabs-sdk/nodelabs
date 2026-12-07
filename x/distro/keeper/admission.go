package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// AdmitFeeExempt is the admission check of this module's fee-exempt
// messages (types.FeeExemptMessages), which the app passes to its
// fee-exemption gate. The gate calls it only for a zero-fee transaction,
// after signature verification, and what it writes is kept even when the
// message then fails.
//
// For MsgVote it makes the checks the handler starts with (checkVote): the
// agent's grant and node, the distribution's status and round, and a
// duplicate of the operator's current vote. A duplicate is therefore
// rejected before the mempool, and in a block it fails here and uses no
// allowance. Then it counts the agent's allowance for the distribution and
// round (D-20): a vote is admitted while the agent has used fewer than
// voting.agents.max_votes_per_round (ErrVoteLimitReached), and the use
// stays even if the handler then rejects the vote. The handler re-reads
// nothing of this and counts nothing.
func (k Keeper) AdmitFeeExempt(ctx context.Context, msg sdk.Msg) error {
	vote, ok := msg.(*types.MsgVote)
	if !ok {
		return types.ErrUnauthorized.Wrapf("%s is not a fee-exempt message of the distro module", sdk.MsgTypeURL(msg))
	}
	// The transaction's ValidateBasic ran before the ante chain; this
	// keeps the check independent of that.
	if err := vote.Validate(); err != nil {
		return err
	}
	t, err := k.checkVote(ctx, vote)
	if err != nil {
		return err
	}
	params, err := k.GetParams(ctx)
	if err != nil {
		return err
	}
	key := collections.Join4(vote.DistributionType, t.day, t.dist.Round, vote.Agent)
	c, err := k.VoteCounters.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		c = types.VoteCounter{DistributionType: vote.DistributionType, Day: t.day, Round: t.dist.Round, Agent: vote.Agent}
	case err != nil:
		return err
	}
	if c.Used >= params.Voting.Agents.MaxVotesPerRound {
		return types.ErrVoteLimitReached.Wrapf("agent %s has used its %d votes on %s %s in round %d",
			vote.Agent, params.Voting.Agents.MaxVotesPerRound, vote.DistributionType, vote.Day, t.dist.Round)
	}
	c.Used++
	return k.VoteCounters.Set(ctx, key, c)
}
