package keeper

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Node is a node in the fixture's registry.
type Node struct {
	Operator sdk.AccAddress
	Type     string
	Active   bool
}

// Network is an in-memory node registry standing in for x/network. Reads
// counts the calls, for tests of what voting reads.
type Network struct {
	Nodes map[string]Node
	Reads int
}

var _ types.NetworkKeeper = (*Network)(nil)

// NewNetwork returns an empty registry.
func NewNetwork() *Network { return &Network{Nodes: map[string]Node{}} }

// Activate records node as active under operator.
func (n *Network) Activate(node, operator sdk.AccAddress) {
	n.Nodes[node.String()] = Node{Operator: operator, Type: "standard", Active: true}
}

// Deactivate marks node inactive, keeping its operator.
func (n *Network) Deactivate(node sdk.AccAddress) {
	nd := n.Nodes[node.String()]
	nd.Active = false
	n.Nodes[node.String()] = nd
}

// GetNodeOperator implements types.NetworkKeeper.
func (n *Network) GetNodeOperator(_ context.Context, node sdk.AccAddress) (sdk.AccAddress, string, bool, bool, error) {
	n.Reads++
	nd, ok := n.Nodes[node.String()]
	if !ok {
		return nil, "", false, false, nil
	}
	return nd.Operator, nd.Type, nd.Active, true, nil
}

// IsActiveNodeOf implements types.NetworkKeeper.
func (n *Network) IsActiveNodeOf(_ context.Context, node, operator sdk.AccAddress) (bool, error) {
	n.Reads++
	nd, ok := n.Nodes[node.String()]
	return ok && nd.Active && nd.Operator.Equals(operator), nil
}
