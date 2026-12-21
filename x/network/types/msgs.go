package types

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/feeexempt"
)

var (
	_ sdk.Msg = &MsgCreateOperatorAccount{}
	_ sdk.Msg = &MsgCreateNodeType{}
	_ sdk.Msg = &MsgAuthorizeActivationKey{}
	_ sdk.Msg = &MsgDeauthorizeActivationKey{}
	_ sdk.Msg = &MsgActivateNode{}
	_ sdk.Msg = &MsgDeactivateNode{}
	_ sdk.Msg = &MsgUpdateNodeStatus{}
	_ sdk.Msg = &MsgUpdateParams{}
	_ sdk.Msg = &MsgTransferOwnership{}
	_ sdk.Msg = &MsgGrantAccess{}
	_ sdk.Msg = &MsgRevokeAccess{}
	_ sdk.Msg = &MsgClearAccess{}
	_ sdk.Msg = &MsgRenounceAccess{}
)

// Measured costs behind this module's fee-exempt allowances, recorded by
// the app's measurement test (app/feeexempt_measure_test.go) in a real block
// with the chain's bech32 prefix, for the costlier of the two key types, as
// what each msg adds to a transaction beyond the transaction's own cost, in
// the stored state that makes the msg cost most (see the test).
// The allowances are these plus feeexempt's headroom rule
// (feeexempt.WithHeadroom); the measurement test fails if a msg comes
// to cost more than its allowance.
//
// The allowances are sized for 32-byte addresses (FE-5, decided
// 2026-12-03): real account addresses are 20 bytes and 32 covers derived and
// module-style accounts. The SDK accepts addresses up to 255 bytes; a msg
// that names a longer address than 32 bytes exceeds its allowance, is
// rejected as zero-fee, and must be sent with a fee.
const (
	// activateNodeGas and activateNodeBytes are for an activation with a
	// 32-byte operator and node and a 64-byte node type id, by an operator
	// whose fleet is over its activation limit (an extra read) or who is
	// activating for the first time (it is registered). x/network sets no
	// limit on a node type id, so a chain that registers a longer one has
	// costlier activations than this covers (FE-7).
	activateNodeGas   = 74_947
	activateNodeBytes = 290
	// deactivateNodeGas and deactivateNodeBytes are for a deactivation of a
	// 32-byte node, signed by its activation key (the signer path with an
	// extra read).
	deactivateNodeGas   = 35_612
	deactivateNodeBytes = 156
	// updateNodeStatusGas is an empty status update of a node of a 32-byte
	// operator and 64-byte node type: the node's first transaction, sent on
	// a day after its activation (key set, license check and recent-window
	// move). Beyond it a status update's gas is the charge per byte of the
	// transaction, so its gas allowance is derived from its size allowance.
	updateNodeStatusGas = 33_580
	// UpdateNodeStatusMaxBytes is the status update's size allowance (FE-10,
	// decided 2026-12-03): more than five times the largest status update
	// seen on a live chain (363 bytes). It is a choice about how much free
	// block space one status update may take, not a measurement, so it gets
	// no headroom. The largest valid status update is about 55,000 bytes;
	// one over this allowance pays a fee.
	UpdateNodeStatusMaxBytes = 2_048
	// txSizeCostPerByte is x/auth's default tx_size_cost_per_byte, which the
	// status update's gas allowance is derived with.
	txSizeCostPerByte = 10

	// The most messages of each type one zero-fee transaction may carry
	// (FE-11, decided 2026-12-03). Activations and deactivations keep the ten
	// messages a zero-fee transaction could carry before; a node sends its
	// status updates one at a time.
	activateNodeMaxPerTx     = 10
	deactivateNodeMaxPerTx   = 10
	updateNodeStatusMaxPerTx = 1
)

// FeeExemptMessages returns the msgs this module admits in a zero-fee
// transaction, with their allowances, for building an app's fee-exemption
// gate. Each is vetted by Keeper.AdmitFeeExempt. Consuming chains register
// their own modules' fee-exempt msgs (e.g. attestation msgs) beside these.
//
// MsgAuthorizeActivationKey is deliberately absent: authorizing a key always
// pays a fee.
func FeeExemptMessages() []feeexempt.Message {
	gas := func(measured uint64) uint64 { return feeexempt.WithHeadroom(measured, feeexempt.GasUnit) }
	size := func(measured uint64) uint64 { return feeexempt.WithHeadroom(measured, feeexempt.BytesUnit) }
	return []feeexempt.Message{
		{TypeURL: sdk.MsgTypeURL(&MsgActivateNode{}), MaxGas: gas(activateNodeGas), MaxBytes: size(activateNodeBytes), MaxPerTx: activateNodeMaxPerTx},
		{TypeURL: sdk.MsgTypeURL(&MsgDeactivateNode{}), MaxGas: gas(deactivateNodeGas), MaxBytes: size(deactivateNodeBytes), MaxPerTx: deactivateNodeMaxPerTx},
		{
			TypeURL:  sdk.MsgTypeURL(&MsgUpdateNodeStatus{}),
			MaxGas:   gas(updateNodeStatusGas + txSizeCostPerByte*UpdateNodeStatusMaxBytes),
			MaxBytes: UpdateNodeStatusMaxBytes,
			MaxPerTx: updateNodeStatusMaxPerTx,
		},
	}
}

// Every address field is validated in its canonical encoding, not merely as
// decodable bech32: these strings become store keys, and a non-canonical
// alias would mint a second identity for the same account (see
// ValidateCanonicalAddress).

func (msg *MsgCreateOperatorAccount) ValidateBasic() error {
	if err := ValidateCanonicalAddress("admin", msg.Admin); err != nil {
		return err
	}
	return ValidateCanonicalAddress("wallet", msg.Wallet)
}

// MsgCreateNodeType is deliberately absent from FeeExemptMessages: registering a
// node type is an administrative action by a granted address, not node
// software running unattended, so it pays gas like any other tx.
func (msg *MsgCreateNodeType) ValidateBasic() error {
	if err := ValidateCanonicalAddress("creator", msg.Creator); err != nil {
		return err
	}
	if msg.Id == "" {
		return ErrInvalidNodeType.Wrap("node type id must not be empty")
	}
	if msg.LicenseTypeId == "" {
		return ErrLicenseTypeNotFound.Wrap("license type id must not be empty")
	}
	return nil
}

func (msg *MsgAuthorizeActivationKey) ValidateBasic() error {
	if err := ValidateCanonicalAddress("operator", msg.Operator); err != nil {
		return err
	}
	if err := ValidateCanonicalAddress("activation", msg.ActivationAddress); err != nil {
		return err
	}
	if msg.ActivationAddress == msg.Operator {
		return ErrSelfAuthorization
	}
	return nil
}

func (msg *MsgDeauthorizeActivationKey) ValidateBasic() error {
	if err := ValidateCanonicalAddress("operator", msg.Operator); err != nil {
		return err
	}
	return ValidateCanonicalAddress("activation", msg.ActivationAddress)
}

func (msg *MsgActivateNode) ValidateBasic() error {
	if err := ValidateCanonicalAddress("activation", msg.ActivationAddress); err != nil {
		return err
	}
	if err := ValidateCanonicalAddress("operator", msg.Operator); err != nil {
		return err
	}
	if err := ValidateCanonicalAddress("node", msg.NodeAddress); err != nil {
		return err
	}
	if msg.NodeType == "" {
		return ErrInvalidNodeType.Wrap("node type must not be empty")
	}
	return nil
}

func (msg *MsgDeactivateNode) ValidateBasic() error {
	if err := ValidateCanonicalAddress("signer", msg.Signer); err != nil {
		return err
	}
	return ValidateCanonicalAddress("node", msg.NodeAddress)
}

func (msg *MsgUpdateNodeStatus) ValidateBasic() error {
	if err := ValidateCanonicalAddress("node", msg.NodeAddress); err != nil {
		return err
	}
	return msg.Payload.Validate()
}

// Validate bounds the payload fields. The chain treats the contents as
// opaque; only sizes are checked.
func (p NodeStatusPayload) Validate() error {
	for name, v := range map[string]string{
		"device": p.Device, "os": p.Os, "hostname": p.Hostname,
		"node_info": p.NodeInfo, "memory": p.Memory, "cpu": p.Cpu,
		"storage": p.Storage,
	} {
		if len(v) > MaxStatusFieldLen {
			return ErrInvalidStatusPayload.Wrapf("%s exceeds %d bytes", name, MaxStatusFieldLen)
		}
	}
	if len(p.Workloads) > MaxStatusWorkloads {
		return ErrInvalidStatusPayload.Wrapf("workloads length %d exceeds %d entries", len(p.Workloads), MaxStatusWorkloads)
	}
	for i, w := range p.Workloads {
		if len(w) > MaxStatusFieldLen {
			return ErrInvalidStatusPayload.Wrapf("workloads[%d] exceeds %d bytes", i, MaxStatusFieldLen)
		}
	}
	return nil
}

func (msg *MsgUpdateParams) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(msg.Authority); err != nil {
		return ErrInvalidSigner.Wrapf("invalid authority address: %s", err)
	}
	return msg.Params.Validate()
}

func (msg *MsgTransferOwnership) ValidateBasic() error {
	if err := ValidateCanonicalAddress("owner", msg.Owner); err != nil {
		return err
	}
	// new_owner becomes Params.Owner, which every owner check compares by
	// string equality — a non-canonical alias there would be an owner nobody
	// can authenticate as.
	return ValidateCanonicalAddress("new owner", msg.NewOwner)
}

func (msg *MsgGrantAccess) ValidateBasic() error {
	if err := ValidateCanonicalAddress("owner", msg.Owner); err != nil {
		return err
	}
	// The grantee is a state key. A non-canonical alias would be a second
	// identity for the same account: exercisable by its holder, but invisible
	// to a revoke or an audit query using the canonical form.
	if err := ValidateCanonicalAddress("grantee", msg.Grantee); err != nil {
		return err
	}
	return accesstypes.ValidateGrantEntries(msg.Grants)
}

func (msg *MsgRevokeAccess) ValidateBasic() error {
	if err := ValidateCanonicalAddress("owner", msg.Owner); err != nil {
		return err
	}
	if err := ValidateCanonicalAddress("grantee", msg.Grantee); err != nil {
		return err
	}
	return ValidateRevokeSelection(msg.Actions, msg.All)
}

func (msg *MsgClearAccess) ValidateBasic() error {
	return ValidateCanonicalAddress("owner", msg.Owner)
}

func (msg *MsgRenounceAccess) ValidateBasic() error {
	// The grantee is the signer, and a state key: an alias would
	// authenticate as the account but match none of its grants.
	if err := ValidateCanonicalAddress("grantee", msg.Grantee); err != nil {
		return err
	}
	return ValidateRevokeSelection(msg.Actions, msg.All)
}

// ValidateRevokeSelection is accesstypes.ValidateRevokeSelection with its
// failure as ErrInvalidRequest: a revoke or renounce lists pairs or sets
// all, never both and never neither (D-205, D-207).
func ValidateRevokeSelection(pairs []accesstypes.ActionScope, all bool) error {
	if err := accesstypes.ValidateRevokeSelection(pairs, all); err != nil {
		return sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	return nil
}
