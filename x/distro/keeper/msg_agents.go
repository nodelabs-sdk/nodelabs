package keeper

import (
	"context"
	"errors"
	"strconv"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Voting agents (D-16, D-17). An operator authorises its own active nodes
// in x/network to vote for it, up to voting.agents.max_per_operator ACTIVE
// grants. A validator votes through nodes activated under its own operator
// account, which x/network activates only for a licensed account, so a
// validator's voting account needs a license. Both messages pay a fee (Q-25), so they
// have no admission check and no quota.

// requireNetwork fails when the keeper was built without x/network's
// keeper, on a chain with no voting.
func (k Keeper) requireNetwork() error {
	if k.networkKeeper == nil {
		return sdkerrors.ErrLogic.Wrap("the distro keeper has no network keeper: voting is not wired on this chain")
	}
	return nil
}

// AuthorizeVotingAgent creates an ACTIVE grant for one of the operator's
// active nodes. The node must be active in x/network under the operator
// (ErrNodeNotActive, ErrNodeNotOwned), must have no ACTIVE grant
// (ErrAgentAlreadyAuthorized), and the operator must have fewer than
// voting.agents.max_per_operator ACTIVE grants (ErrTooManyVotingAgents). A
// node can be authorised again after a revoke, as a new grant.
func (ms msgServer) AuthorizeVotingAgent(ctx context.Context, msg *types.MsgAuthorizeVotingAgent) (*types.MsgAuthorizeVotingAgentResponse, error) {
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	if err := k.requireNetwork(); err != nil {
		return nil, err
	}
	node := sdk.MustAccAddressFromBech32(msg.Node)
	operator, _, active, found, err := k.networkKeeper.GetNodeOperator(ctx, node)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, types.ErrNodeNotActive.Wrapf("node %s was never activated", msg.Node)
	}
	if operator.String() != msg.Operator {
		return nil, types.ErrNodeNotOwned.Wrapf("node %s is not activated under %s", msg.Node, msg.Operator)
	}
	if !active {
		return nil, types.ErrNodeNotActive.Wrapf("node %s", msg.Node)
	}
	if has, err := k.ActiveGrantByNode.Has(ctx, msg.Node); err != nil {
		return nil, err
	} else if has {
		return nil, types.ErrAgentAlreadyAuthorized.Wrapf("node %s", msg.Node)
	}
	params, err := k.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	n, err := k.countActiveGrants(ctx, msg.Operator)
	if err != nil {
		return nil, err
	}
	if n >= params.Voting.Agents.MaxPerOperator {
		return nil, types.ErrTooManyVotingAgents.Wrapf("operator %s has %d active voting agents, the most allowed", msg.Operator, n)
	}

	id, err := k.nextGrantID(ctx)
	if err != nil {
		return nil, err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	g := types.VotingAgentGrant{
		GrantId: id, Operator: msg.Operator, Node: msg.Node, Status: types.GrantActive,
		GrantedHeight: sdkCtx.BlockHeight(), GrantedTime: sdkCtx.BlockTime().UTC(),
	}
	if err := k.setGrant(ctx, g); err != nil {
		return nil, err
	}
	emitGrantEvent(sdkCtx, types.EventTypeVotingAgentAuthorized, g)
	return &types.MsgAuthorizeVotingAgentResponse{GrantId: id}, nil
}

// RevokeVotingAgent disables the operator's ACTIVE grant for a node. A vote
// already cast under the grant is kept, but counts at a tally only while its
// grant is ACTIVE and its node an active node of the operator (P-20), so it
// no longer counts. A node whose ACTIVE grant is another operator's is
// ErrNotGrantOwner; a node the operator authorised before but whose grant
// is disabled is ErrGrantAlreadyDisabled; any other node is ErrGrantNotFound.
func (ms msgServer) RevokeVotingAgent(ctx context.Context, msg *types.MsgRevokeVotingAgent) (*types.MsgRevokeVotingAgentResponse, error) {
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	id, err := k.ActiveGrantByNode.Get(ctx, msg.Node)
	if errors.Is(err, collections.ErrNotFound) {
		disabled, err := k.NodesGrantedByOperator.Has(ctx, collections.Join(msg.Operator, msg.Node))
		if err != nil {
			return nil, err
		}
		if disabled {
			return nil, types.ErrGrantAlreadyDisabled.Wrapf("node %s has no active grant of %s", msg.Node, msg.Operator)
		}
		return nil, types.ErrGrantNotFound.Wrapf("node %s has no grant of %s", msg.Node, msg.Operator)
	}
	if err != nil {
		return nil, err
	}
	g, err := k.VotingAgentGrants.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if g.Operator != msg.Operator {
		return nil, types.ErrNotGrantOwner.Wrapf("node %s's active grant belongs to %s", msg.Node, g.Operator)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	g.Status = types.GrantDisabled
	g.RevokedHeight, g.RevokedTime = sdkCtx.BlockHeight(), sdkCtx.BlockTime().UTC()
	if err := k.VotingAgentGrants.Set(ctx, id, g); err != nil {
		return nil, err
	}
	if err := k.ActiveGrantByNode.Remove(ctx, g.Node); err != nil {
		return nil, err
	}
	if err := k.ActiveGrantsByOperator.Remove(ctx, collections.Join(g.Operator, id)); err != nil {
		return nil, err
	}
	emitGrantEvent(sdkCtx, types.EventTypeVotingAgentRevoked, g)
	return &types.MsgRevokeVotingAgentResponse{}, nil
}

// nextGrantID returns the next grant id. Ids start at 1.
func (k Keeper) nextGrantID(ctx context.Context) (uint64, error) {
	id, err := k.GrantSeq.Next(ctx)
	if err != nil || id != 0 {
		return id, err
	}
	return k.GrantSeq.Next(ctx)
}

// setGrant writes a grant and its indexes: every grant is in
// GrantsByOperator and NodesGrantedByOperator, an ACTIVE one also in
// ActiveGrantByNode and ActiveGrantsByOperator. Authorisation and genesis
// import both use it.
func (k Keeper) setGrant(ctx context.Context, g types.VotingAgentGrant) error {
	if err := k.VotingAgentGrants.Set(ctx, g.GrantId, g); err != nil {
		return err
	}
	if err := k.GrantsByOperator.Set(ctx, collections.Join(g.Operator, g.GrantId)); err != nil {
		return err
	}
	if err := k.NodesGrantedByOperator.Set(ctx, collections.Join(g.Operator, g.Node)); err != nil {
		return err
	}
	if g.Status != types.GrantActive {
		return nil
	}
	if err := k.ActiveGrantByNode.Set(ctx, g.Node, g.GrantId); err != nil {
		return err
	}
	return k.ActiveGrantsByOperator.Set(ctx, collections.Join(g.Operator, g.GrantId))
}

// countActiveGrants returns the operator's ACTIVE grants, from their own
// index: at most voting.agents.max_per_operator entries, however many
// grants the operator has had.
func (k Keeper) countActiveGrants(ctx context.Context, operator string) (uint32, error) {
	var n uint32
	err := k.ActiveGrantsByOperator.Walk(ctx, collections.NewPrefixedPairRange[string, uint64](operator),
		func(collections.Pair[string, uint64]) (bool, error) {
			n++
			return false, nil
		})
	return n, err
}

func emitGrantEvent(ctx sdk.Context, typ string, g types.VotingAgentGrant) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(typ,
		sdk.NewAttribute(types.AttributeKeyOperator, g.Operator),
		sdk.NewAttribute(types.AttributeKeyNode, g.Node),
		sdk.NewAttribute(types.AttributeKeyGrantID, strconv.FormatUint(g.GrantId, 10))))
}
