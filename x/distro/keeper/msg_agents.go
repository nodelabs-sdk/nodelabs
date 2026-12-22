package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/feeexempt/counter"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Voting agents (D-16, D-17). An operator authorizes its own active nodes
// in x/network to vote for it, up to voting.agents.max_per_operator agents.
// A validator votes through nodes activated under its own operator account,
// which x/network activates only for a licensed account, so a validator's
// voting account needs a license.
//
// A voting agent is one record per agent (VotingAgents), indexed by
// operator (AgentsByOperator); a revoke deletes it. A deactivated node stays
// a voting agent, and still counts toward its operator's limit until
// revoked.
//
// Every authorization and revocation counts against the operator's
// voting.agents.max_changes_per_day, counted per UTC day (D-142). The
// messages pay a fee on nodelabsd (P-22); a network may make them
// fee-exempt (D-143, types.OptionalFeeExemptMessages). A zero-fee one is
// counted by admission (AdmitFeeExempt), a paid one by its handler, so each
// is counted once.

// requireNetwork fails when the keeper was built without x/network's
// keeper, on a chain with no voting.
func (k Keeper) requireNetwork() error {
	if k.networkKeeper == nil {
		return sdkerrors.ErrLogic.Wrap("the distro keeper has no network keeper: voting is not wired on this chain")
	}
	return nil
}

// checkAuthorize makes the checks of an authorization that admission and
// the handler share: the agent is active in x/network under the operator
// (ErrNodeNotActive, ErrNodeNotOwned), is not already a voting agent of any
// operator (ErrAgentAlreadyAuthorized), and the operator has fewer than
// voting.agents.max_per_operator agents (ErrTooManyVotingAgents). The
// message must have passed ValidateBasic.
func (k Keeper) checkAuthorize(ctx context.Context, msg *types.MsgAuthorizeVotingAgent, params types.Params) error {
	if err := k.requireNetwork(); err != nil {
		return err
	}
	operator, _, active, found, err := k.networkKeeper.GetNodeOperator(ctx, sdk.MustAccAddressFromBech32(msg.Agent))
	if err != nil {
		return err
	}
	if !found {
		return types.ErrNodeNotActive.Wrapf("node %s was never activated", msg.Agent)
	}
	if operator.String() != msg.Operator {
		return types.ErrNodeNotOwned.Wrapf("node %s is not activated under %s", msg.Agent, msg.Operator)
	}
	if !active {
		return types.ErrNodeNotActive.Wrapf("node %s", msg.Agent)
	}
	if has, err := k.VotingAgents.Has(ctx, msg.Agent); err != nil {
		return err
	} else if has {
		return types.ErrAgentAlreadyAuthorized.Wrapf("agent %s", msg.Agent)
	}
	limit := params.Voting.Agents.MaxPerOperator
	n, err := k.countAgents(ctx, msg.Operator, limit)
	if err != nil {
		return err
	}
	if n >= limit {
		return types.ErrTooManyVotingAgents.Wrapf("operator %s has %d voting agents, the most allowed", msg.Operator, limit)
	}
	return nil
}

// checkRevoke makes the checks of a revocation that admission and the
// handler share, and returns the voting agent: the agent is a voting agent
// (ErrVotingAgentNotFound) of the signer (ErrNotVotingAgentOperator).
func (k Keeper) checkRevoke(ctx context.Context, msg *types.MsgRevokeVotingAgent) (types.VotingAgent, error) {
	g, err := k.VotingAgents.Get(ctx, msg.Agent)
	if errors.Is(err, collections.ErrNotFound) {
		return g, types.ErrVotingAgentNotFound.Wrapf("agent %s is not a voting agent", msg.Agent)
	}
	if err != nil {
		return g, err
	}
	if g.Operator != msg.Operator {
		return g, types.ErrNotVotingAgentOperator.Wrapf("agent %s is a voting agent of %s", msg.Agent, g.Operator)
	}
	return g, nil
}

// useAgentChange counts one authorization or revocation against the
// operator's daily limit, voting.agents.max_changes_per_day: refused with
// ErrVotingAgentChangeLimit once the operator has made that many on the UTC day
// of the block. The count starts again on the next UTC day.
//
// It emits no event: the Technical reference's event catalogue lists none
// for the counter. The count is read by query (agent-changes,
// Query/AgentChanges) and is implied by the events: every authorization or
// revocation that succeeds used one change and emits
// EventVotingAgentAuthorized or EventVotingAgentRevoked. A paid message
// that fails in its handler reverts its count with the rest of its writes.
// The one silent case is a zero-fee message that passes admission
// (AdmitFeeExempt) and then fails in its handler: admission's count stays,
// and no event says so.
func (k Keeper) useAgentChange(ctx context.Context, operator string, params types.Params) error {
	now := sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	c, err := k.AgentChangeCounters.Get(ctx, operator)
	if err != nil && !errors.Is(err, collections.ErrNotFound) {
		return err
	}
	used := counter.Current(uint64(c.Count), c.LastTime, now)
	limit := params.Voting.Agents.MaxChangesPerDay
	if used >= uint64(limit) {
		return types.ErrVotingAgentChangeLimit.Wrapf("operator %s has made %d voting agent changes today, the most allowed", operator, limit)
	}
	return k.AgentChangeCounters.Set(ctx, operator, types.DailyCounter{Count: uint32(used) + 1, LastTime: now})
}

// agentChangesUsed returns the operator's changes counted on the UTC day of
// the block.
func (k Keeper) agentChangesUsed(ctx context.Context, operator string) (uint32, error) {
	c, err := k.AgentChangeCounters.Get(ctx, operator)
	if errors.Is(err, collections.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return uint32(counter.Current(uint64(c.Count), c.LastTime, sdk.UnwrapSDKContext(ctx).BlockTime())), nil
}

// AuthorizeVotingAgent authorizes one of the operator's active nodes to vote
// for it, after checkAuthorize. A paid message is counted against the daily
// limit here; a zero-fee one was counted at admission. An agent can be
// authorized again after a revoke: an authorization in a later block than a
// vote is later than it, so that vote does not count again (P-20;
// within the vote's own block it does, agentStanding.counts).
func (ms msgServer) AuthorizeVotingAgent(ctx context.Context, msg *types.MsgAuthorizeVotingAgent) (resp *types.MsgAuthorizeVotingAgentResponse, rerr error) {
	defer trackMsg(ctx, "AuthorizeVotingAgent", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	params, err := k.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	if err := k.checkAuthorize(ctx, msg, params); err != nil {
		return nil, err
	}
	if !feeexempt.Admitted(ctx) {
		if err := k.useAgentChange(ctx, msg.Operator, params); err != nil {
			return nil, err
		}
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	g := types.VotingAgent{
		Agent: msg.Agent, Operator: msg.Operator,
		AuthorizedHeight: sdkCtx.BlockHeight(), AuthorizedTime: sdkCtx.BlockTime().UTC(),
	}
	if err := k.setVotingAgent(ctx, g); err != nil {
		return nil, err
	}
	emitAgentEvent(sdkCtx, types.EventTypeVotingAgentAuthorized, g)
	return &types.MsgAuthorizeVotingAgentResponse{}, nil
}

// RevokeVotingAgent removes one of the operator's voting agents, after
// checkRevoke, counting a paid message against the daily limit as
// authorizing does. A vote the agent already cast is kept but no longer
// counts, even if the agent is authorized again in a later block (P-20;
// within the vote's own block it counts again, agentStanding.counts).
func (ms msgServer) RevokeVotingAgent(ctx context.Context, msg *types.MsgRevokeVotingAgent) (resp *types.MsgRevokeVotingAgentResponse, rerr error) {
	defer trackMsg(ctx, "RevokeVotingAgent", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	g, err := k.checkRevoke(ctx, msg)
	if err != nil {
		return nil, err
	}
	if !feeexempt.Admitted(ctx) {
		params, err := k.GetParams(ctx)
		if err != nil {
			return nil, err
		}
		if err := k.useAgentChange(ctx, msg.Operator, params); err != nil {
			return nil, err
		}
	}
	if err := k.VotingAgents.Remove(ctx, g.Agent); err != nil {
		return nil, err
	}
	if err := k.AgentsByOperator.Remove(ctx, collections.Join(g.Operator, g.Agent)); err != nil {
		return nil, err
	}
	emitAgentEvent(sdk.UnwrapSDKContext(ctx), types.EventTypeVotingAgentRevoked, g)
	return &types.MsgRevokeVotingAgentResponse{}, nil
}

// setVotingAgent writes a voting agent and its index. Authorization and genesis
// import both use it.
func (k Keeper) setVotingAgent(ctx context.Context, g types.VotingAgent) error {
	if err := k.VotingAgents.Set(ctx, g.Agent, g); err != nil {
		return err
	}
	return k.AgentsByOperator.Set(ctx, collections.Join(g.Operator, g.Agent))
}

// countAgents returns the operator's agents, from their own index, stopping
// at limit: the cost is bounded by voting.agents.max_per_operator however
// many agents the operator holds (lowering the parameter removes none).
func (k Keeper) countAgents(ctx context.Context, operator string, limit uint32) (uint32, error) {
	var n uint32
	if limit == 0 {
		return 0, nil
	}
	err := k.AgentsByOperator.Walk(ctx, collections.NewPrefixedPairRange[string, string](operator),
		func(collections.Pair[string, string]) (bool, error) {
			n++
			return n >= limit, nil
		})
	return n, err
}

func emitAgentEvent(ctx sdk.Context, typ string, g types.VotingAgent) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(typ,
		sdk.NewAttribute(types.AttributeKeyOperator, g.Operator),
		sdk.NewAttribute(types.AttributeKeyAgent, g.Agent)))
}
