package keeper

import (
	"context"
	"errors"

	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

	"cosmossdk.io/collections"
	storetypes "cosmossdk.io/core/store"
	"cosmossdk.io/log"

	accesskeeper "github.com/nodelabs-sdk/nodelabs/access/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

type Keeper struct {
	cdc          codec.BinaryCodec
	logger       log.Logger
	storeService storetypes.KVStoreService

	// state management
	Schema collections.Schema
	Params collections.Item[types.Params]

	// Nodes holds every node ever activated, keyed by node address. Records
	// are never removed: a deactivated node's record is what prevents the
	// address from ever being re-activated.
	Nodes collections.Map[string, types.Node]

	// Operators is the set of operator wallets registered by authorizing a
	// key or activating a node.
	Operators collections.KeySet[string]

	// ActivationKeys holds every activation key ever authorized, keyed
	// globally by activation address. Records are never removed: a disabled
	// key's record is what permanently binds (burns) the address.
	ActivationKeys collections.Map[string, types.ActivationKey]

	// NodeStatusCounters is the per-node rolling daily MsgUpdateNodeStatus
	// counter, incremented by ante admission and re-read by the handler.
	NodeStatusCounters collections.Map[string, types.ActivityCounter]

	// NodeTypes holds every registered node type, keyed by id. Records are
	// never removed: a node's type must stay resolvable for the life of the
	// chain, and the registry is what gates activation.
	NodeTypes collections.Map[string, types.NodeType]

	// OperatorNodes indexes (operator, nodeAddress) for all of an operator's
	// nodes, active and deactivated.
	OperatorNodes collections.KeySet[collections.Pair[string, string]]

	// OperatorActivationKeys indexes (operator, activationAddress) for all of
	// an operator's keys, active and disabled.
	OperatorActivationKeys collections.KeySet[collections.Pair[string, string]]

	// OperatorNodeCounts is the denormalized {total, active} node tally per
	// (operator, nodeType), maintained by ActivateNode/DeactivateNode. The
	// node-type dimension is load-bearing: activation limits are per node
	// type, so a tally pooled across types would let one type's nodes consume
	// another's allowance.
	OperatorNodeCounts collections.Map[collections.Pair[string, string], types.OperatorNodeCounts]

	// RecentNodeCounts is the activation algorithm's RecentActiveNodeCount,
	// denormalized per (operator, nodeType) as a rolling two-day window: how
	// many nodes had their most recent counted activity today and yesterday
	// (UTC). ActivateNode counts a new node into today; TouchNodeActivity moves
	// a node into today on its first counted activity of a day. Deactivation
	// does not touch it, so a deactivated node keeps counting until its day
	// ages out. Reads are one Get regardless of fleet size; it is per node type
	// for the same reason OperatorNodeCounts is.
	RecentNodeCounts collections.Map[collections.Pair[string, string], types.RecentNodeWindow]

	// FeeExemptCounters holds the remaining ante-admission daily counters,
	// keyed (kind, signer, scope): authorize per operator, activate per
	// activation key, deactivate per signer.
	//
	// The scope carries the node type for the activate kind and is empty for
	// the others. It is load-bearing for the same reason the node-type
	// dimension on OperatorNodeCounts is: an activate counter is measured
	// against a ceiling derived from the licenses backing *one* node type, so
	// pooling attempts across types would let a well-licensed type's activity
	// exhaust a sparsely-licensed one's daily quota. The other kinds are
	// measured against flat params, so they have nothing to scope by.
	//
	// The collection keeps its stored name, "gasless_counters", which the
	// genesis field shares.
	FeeExemptCounters collections.Map[collections.Triple[string, string, string], types.ActivityCounter]

	// NodeTypeByLicenseType maps a license type id to the single node type bound to
	// it. The binding is one-to-one in both directions — a node type names
	// exactly one license type, and a license type backs at most one node type
	// — so this is a map rather than an index, and the map shape is what makes
	// a second binding to the same license type impossible to represent.
	NodeTypeByLicenseType collections.Map[string, string]

	// Grants holds the module's access grants, keyed (grantee, action, scope).
	// Scope is always empty: this module does not scope its actions.
	Grants accesskeeper.Grants

	licenseKeeper types.LicenseKeeper
	accountKeeper types.AccountKeeper
	bankKeeper    types.BankKeeper

	authority string

	// legacyGaslessGas and legacyGaslessMsgs are the values the Params query
	// returns in its deprecated fields max_gasless_gas and max_gasless_msgs,
	// for nodes on older software. They come from the chain's code
	// (WithLegacyGaslessParams), are never stored, and nothing else reads
	// them. Zero means off.
	legacyGaslessGas  uint64
	legacyGaslessMsgs uint64
}

// Option sets an optional part of a Keeper when NewKeeper builds it.
type Option func(*Keeper)

// WithLegacyGaslessParams makes the Params query return maxGaslessGas and
// maxGaslessMsgs in its deprecated fields max_gasless_gas (8) and
// max_gasless_msgs (9). Node software built when those fields were settings
// reads them before every zero-fee transaction: it declares max_gasless_gas
// as the transaction's gas and sends no more than max_gasless_msgs messages
// in one. A chain that still serves such nodes passes the values they were
// built for, together with the fee-exemption gate's legacy exception
// (feeexempt/ante Options.LegacyGas), and removes both in a later release.
//
// The values are code: they are never stored, governance cannot change
// them, and nothing but the Params query reads them. Without this option, or
// with zeros, the query returns zero in both fields.
func WithLegacyGaslessParams(maxGaslessGas, maxGaslessMsgs uint64) Option {
	return func(k *Keeper) {
		k.legacyGaslessGas = maxGaslessGas
		k.legacyGaslessMsgs = maxGaslessMsgs
	}
}

func NewKeeper(
	cdc codec.BinaryCodec,
	storeService storetypes.KVStoreService,
	logger log.Logger,
	authority string,
	licenseKeeper types.LicenseKeeper,
	accountKeeper types.AccountKeeper,
	bankKeeper types.BankKeeper,
	opts ...Option,
) Keeper {
	logger = logger.With(log.ModuleKey, "x/"+types.ModuleName)

	sb := collections.NewSchemaBuilder(storeService)

	if authority == "" {
		authority = authtypes.NewModuleAddress(govtypes.ModuleName).String()
	}

	k := Keeper{
		cdc:          cdc,
		logger:       logger,
		storeService: storeService,

		Params:             collections.NewItem(sb, types.ParamsPrefix, "params", codec.CollValue[types.Params](cdc)),
		Nodes:              collections.NewMap(sb, types.NodesPrefix, "nodes", collections.StringKey, codec.CollValue[types.Node](cdc)),
		Operators:          collections.NewKeySet(sb, types.OperatorsPrefix, "operators", collections.StringKey),
		ActivationKeys:     collections.NewMap(sb, types.ActivationKeysPrefix, "activation_keys", collections.StringKey, codec.CollValue[types.ActivationKey](cdc)),
		NodeStatusCounters: collections.NewMap(sb, types.NodeStatusCountersPrefix, "node_status_counters", collections.StringKey, codec.CollValue[types.ActivityCounter](cdc)),
		NodeTypes:          collections.NewMap(sb, types.NodeTypesPrefix, "node_types", collections.StringKey, codec.CollValue[types.NodeType](cdc)),

		OperatorNodes:          collections.NewKeySet(sb, types.OperatorNodesPrefix, "operator_nodes", collections.PairKeyCodec(collections.StringKey, collections.StringKey)),
		OperatorActivationKeys: collections.NewKeySet(sb, types.OperatorActivationKeysPrefix, "operator_activation_keys", collections.PairKeyCodec(collections.StringKey, collections.StringKey)),
		OperatorNodeCounts:     collections.NewMap(sb, types.OperatorNodeCountsPrefix, "operator_node_counts", collections.PairKeyCodec(collections.StringKey, collections.StringKey), codec.CollValue[types.OperatorNodeCounts](cdc)),
		RecentNodeCounts:       collections.NewMap(sb, types.RecentNodeCountsPrefix, "recent_node_counts", collections.PairKeyCodec(collections.StringKey, collections.StringKey), codec.CollValue[types.RecentNodeWindow](cdc)),
		FeeExemptCounters:      collections.NewMap(sb, types.FeeExemptCountersPrefix, "gasless_counters", collections.TripleKeyCodec(collections.StringKey, collections.StringKey, collections.StringKey), codec.CollValue[types.ActivityCounter](cdc)),
		NodeTypeByLicenseType:  collections.NewMap(sb, types.NodeTypeByLicenseTypePrefix, "node_type_by_license_type", collections.StringKey, collections.StringValue),

		Grants: accesskeeper.NewGrants(sb, types.GrantsPrefix, "grants", types.ModuleName, types.Spec()),

		licenseKeeper: licenseKeeper,
		accountKeeper: accountKeeper,
		bankKeeper:    bankKeeper,

		authority: authority,
	}

	schema, err := sb.Build()
	if err != nil {
		panic(err)
	}

	k.Schema = schema

	for _, opt := range opts {
		opt(&k)
	}

	return k
}

func (k Keeper) Logger() log.Logger {
	return k.logger
}

func (k Keeper) GetAuthority() string {
	return k.authority
}

// GetParams returns the module parameters. A missing params item is
// surfaced as an error: params are always seeded at genesis or upgrade.
// The deprecated fields max_gasless_gas and max_gasless_msgs are never
// stored, so they are zero here; only the Params query fills them in.
func (k Keeper) GetParams(ctx context.Context) (types.Params, error) {
	return k.Params.Get(ctx)
}

// setParams is the one write of the module parameters: UpdateParams,
// TransferOwnership, InitGenesis and the migrations all go through it. It
// clears the deprecated fields max_gasless_gas and max_gasless_msgs first,
// so they are never stored whatever the caller sends; the Params query
// fills them in from the chain's code instead.
func (k Keeper) setParams(ctx context.Context, params types.Params) error {
	params.MaxGaslessGas = 0
	params.MaxGaslessMsgs = 0
	return k.Params.Set(ctx, params)
}

// GetNode returns a node by address and whether it was found.
func (k Keeper) GetNode(ctx context.Context, address string) (types.Node, bool, error) {
	node, err := k.Nodes.Get(ctx, address)
	if err != nil {
		return types.Node{}, false, nil
	}
	return node, true, nil
}

// GetActivationKey returns an activation key by address and whether it was
// found.
func (k Keeper) GetActivationKey(ctx context.Context, address string) (types.ActivationKey, bool, error) {
	key, err := k.ActivationKeys.Get(ctx, address)
	if err != nil {
		return types.ActivationKey{}, false, nil
	}
	return key, true, nil
}

// IsActiveNode returns the node record for nodeAddr and whether it exists
// with active status. It is the read half of the interface consumed by
// attestation-style modules.
func (k Keeper) IsActiveNode(ctx context.Context, nodeAddr string) (types.Node, bool, error) {
	node, err := k.Nodes.Get(ctx, nodeAddr)
	if err != nil {
		return types.Node{}, false, nil
	}
	return node, node.Status == types.NodeActive, nil
}

// GetNodeOperator returns the operator a node was activated under, its node
// type, whether it is active, and whether it was ever activated. It reads
// the node record only: nothing about the operator's licenses, so its cost
// does not depend on what the operator holds. x/distro uses it to check a
// voting-agent grant.
func (k Keeper) GetNodeOperator(ctx context.Context, node sdk.AccAddress) (sdk.AccAddress, string, bool, bool, error) {
	n, err := k.Nodes.Get(ctx, node.String())
	if errors.Is(err, collections.ErrNotFound) {
		return nil, "", false, false, nil
	}
	if err != nil {
		return nil, "", false, false, err
	}
	operator, err := sdk.AccAddressFromBech32(n.Operator)
	if err != nil {
		return nil, "", false, false, err
	}
	return operator, n.Type, n.Status == types.NodeActive, true, nil
}

// IsActiveNodeOf reports whether node is active and was activated under
// operator. Like GetNodeOperator it reads the node record only. x/distro
// uses it to check a vote's agent.
func (k Keeper) IsActiveNodeOf(ctx context.Context, node, operator sdk.AccAddress) (bool, error) {
	got, _, active, found, err := k.GetNodeOperator(ctx, node)
	if err != nil || !found {
		return false, err
	}
	return active && got.Equals(operator), nil
}

// EnsureOperatorLicensed rejects operators that hold no active license of any
// license type backing a registered node type. It is the gate for actions that
// name no node type. This module's own msgs all use the narrower
// EnsureOperatorLicensedForNodeType; it is exported for consuming chains.
//
// The walk stops at the first license type the operator holds, so a licensed
// operator costs one lookup; only an unlicensed one pays the full sweep, and
// the registry is chain-level configuration rather than user-controlled.
func (k Keeper) EnsureOperatorLicensed(ctx context.Context, operator string) error {
	var licensed bool
	err := k.NodeTypeByLicenseType.Walk(ctx, nil, func(licenseTypeID, _ string) (bool, error) {
		count, err := k.licenseKeeper.CountActiveLicenses(ctx, operator, []string{licenseTypeID}, 1)
		if err != nil {
			return true, err
		}
		licensed = count > 0
		return licensed, nil
	})
	if err != nil {
		return err
	}
	if !licensed {
		return types.ErrNoActiveLicenses.Wrapf("operator %s", operator)
	}
	return nil
}

// EnsureOperatorLicensedForNodeType rejects operators that hold no active
// license of the type backing nodeType. It is the gate for actions that do
// name a node type, and is strictly narrower than EnsureOperatorLicensed:
// licenses of another node type's license type do not satisfy it.
func (k Keeper) EnsureOperatorLicensedForNodeType(ctx context.Context, operator, nodeType string) error {
	nt, err := k.NodeTypes.Get(ctx, nodeType)
	if err != nil {
		return types.ErrInvalidNodeType.Wrapf("node type %q is not registered", nodeType)
	}
	count, err := k.licenseKeeper.CountActiveLicenses(ctx, operator, []string{nt.LicenseTypeId}, 1)
	if err != nil {
		return err
	}
	if count == 0 {
		return types.ErrNoActiveLicenses.Wrapf("operator %s holds no active %s licenses", operator, nt.LicenseTypeId)
	}
	return nil
}

// CreateAccountIfNotExists creates a BaseAccount for addr if none exists.
// Pubkeys are set lazily by the stock SetPubKeyDecorator on the account's
// first signed tx. An address whose account exists is left as it is.
//
// It refuses, with ErrModuleAccountAddress, to create one at the address of
// a module account in the app's permission map that has no account stored
// yet: an ordinary account stored there would make the bank keeper panic
// when the module first uses its account, until a software upgrade rewrote
// it (security audit, finding 1).
func (k Keeper) CreateAccountIfNotExists(ctx context.Context, addr sdk.AccAddress) error {
	if k.accountKeeper.HasAccount(ctx, addr) {
		return nil
	}
	for name, perms := range k.accountKeeper.GetModulePermissions() {
		if perms.GetAddress().Equals(addr) {
			return types.ErrModuleAccountAddress.Wrapf("%s is the address of the %s module account; no account is created there", addr, name)
		}
	}
	acc := k.accountKeeper.NewAccountWithAddress(ctx, addr)
	k.accountKeeper.SetAccount(ctx, acc)
	return nil
}

// can checks whether an address holds an action grant. This module's grants
// are module-wide, so the scope is always empty. A missing grant returns
// (false, nil); a store error is surfaced so the caller can fail the tx
// instead of silently denying the action.
func (k Keeper) can(ctx context.Context, address, action string) (bool, error) {
	return k.Grants.HasGrant(ctx, address, action, "")
}

// isOwner checks whether the sender is the module owner. An owner that has
// never been set is surfaced as ErrOwnerNotSet, so callers can tell "not the
// owner" from "no owner configured" — the module fails closed either way.
func (k Keeper) isOwner(ctx context.Context, sender string) (bool, error) {
	params, err := k.GetParams(ctx)
	if err != nil {
		return false, err
	}
	if params.Owner == "" {
		return false, types.ErrOwnerNotSet.Wrapf("no owner is set for module %q", types.ModuleName)
	}
	return params.Owner == sender, nil
}

// requireOwner is the guard every owner-gated handler runs first.
func (k Keeper) requireOwner(ctx context.Context, signer string) error {
	isOwner, err := k.isOwner(ctx, signer)
	if err != nil {
		return err
	}
	if !isOwner {
		return types.ErrUnauthorized.Wrapf("signer %s is not the owner of module %q", signer, types.ModuleName)
	}
	return nil
}

// registerOperator adds operator to the operator set. Membership is checked
// first: a Has is cheaper than rewriting the key, and every activation after an
// operator's first finds it already registered.
func (k Keeper) registerOperator(ctx context.Context, operator string) error {
	has, err := k.Operators.Has(ctx, operator)
	if err != nil || has {
		return err
	}
	return k.Operators.Set(ctx, operator)
}
