package types

import (
	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/feeexempt"
)

var (
	_ sdk.Msg = &MsgUpdateParams{}
	_ sdk.Msg = &MsgSetOwner{}
	_ sdk.Msg = &MsgTransferOwnership{}
	_ sdk.Msg = &MsgGrantAccess{}
	_ sdk.Msg = &MsgRevokeAccess{}
	_ sdk.Msg = &MsgAddTrustedMembers{}
	_ sdk.Msg = &MsgRemoveTrustedMembers{}
	_ sdk.Msg = &MsgRegisterAlgorithmVersion{}
	_ sdk.Msg = &MsgUpdateAlgorithmVersion{}
	_ sdk.Msg = &MsgRemoveAlgorithmVersion{}
	_ sdk.Msg = &MsgAuthorizeVotingAgent{}
	_ sdk.Msg = &MsgRevokeVotingAgent{}
	_ sdk.Msg = &MsgVote{}
)

// The fee-exempt figures (D-19, D-131, D-143): each message's MaxGas and
// MaxBytes are its costliest valid transaction, measured in a real block by
// the app's measurement tests, less the measured base figures
// (feeexempt.MeasuredBaseGas, feeexempt.MeasuredBaseTxBytes), plus the
// headroom rule (feeexempt.WithHeadroom). The figures are consensus rules:
// changing one takes a coordinated chain upgrade (D-130).
//
// The costliest vote (app/distro_vote_measure_test.go, TestDistroVoteMeasure)
// carries the longest summary proof (MaxSummaryProofAunts aunts), the most
// reward-type totals (MaxVoteRewardTypeTotals), each with a 64-byte reward
// type id and an amount of (2^256 - 1) / 32, and a 32-byte reward
// denomination, replacing the operator's earlier vote, to a distribution
// whose stored limits and algorithm version records are at their largest.
// It is sent by a 20-byte agent, the signer, for a 32-byte operator, whose
// address the vote record stores.
//
// The costliest authorisation and revocation
// (app/distro_agents_measure_test.go, TestDistroAgentsMeasure) come from a
// 20-byte operator, the signer, that already has
// voting.agents.max_per_operator - 1 agents (the count walks
// AgentsByOperator), with the most a parameter allows, naming a 32-byte
// agent, and a daily counter already written.
//
// Each is measured with a signer of every single-key type the app's ante
// chain accepts, secp256k1 and eth_secp256k1 (its signature gas consumer,
// cosmos/evm's SigVerificationGasConsumer, refuses ed25519 and every other
// single-key type), whose addresses are 20 bytes. A multisig signer cannot
// be covered: its transaction grows with its keys and signatures and costs
// gas for each signature verified, so it can be larger than any figure. A
// message from a multisig signer may exceed its transaction's fee-exempt
// limit; it is then refused as a zero-fee transaction and must pay a fee.
const (
	voteGas   uint64 = 298_350
	voteBytes uint64 = 6_255
	// voteMaxPerTx is one vote per zero-fee transaction (D-131). A
	// transaction that pays a fee may carry several (P-15).
	voteMaxPerTx = 1

	authorizeGas   uint64 = 65_588
	authorizeBytes uint64 = 161
	revokeGas      uint64 = 11_967
	revokeBytes    uint64 = 158
	// grantChangeMaxPerTx is one authorisation or revocation per zero-fee
	// transaction, when a network makes them fee-exempt.
	grantChangeMaxPerTx = 1
)

// The measurements behind the figures, for the measurement tests to compare
// with.
const (
	MeasuredVoteGas        = voteGas
	MeasuredVoteBytes      = voteBytes
	MeasuredAuthorizeGas   = authorizeGas
	MeasuredAuthorizeBytes = authorizeBytes
	MeasuredRevokeGas      = revokeGas
	MeasuredRevokeBytes    = revokeBytes
)

func feeExemptMessage(msg sdk.Msg, gas, bytes, perTx uint64) feeexempt.Message {
	return feeexempt.Message{
		TypeURL:  sdk.MsgTypeURL(msg),
		MaxGas:   feeexempt.WithHeadroom(gas, feeexempt.GasUnit),
		MaxBytes: feeexempt.WithHeadroom(bytes, feeexempt.BytesUnit),
		MaxPerTx: perTx,
	}
}

// RequiredFeeExemptMessages returns the messages every network must make
// fee-exempt: MsgVote (D-19). The keeper refuses to start if the app's gate
// does not exempt them (Keeper.SetFeeExemptChecker).
func RequiredFeeExemptMessages() []feeexempt.Message {
	return []feeexempt.Message{feeExemptMessage(&MsgVote{}, voteGas, voteBytes, voteMaxPerTx)}
}

// OptionalFeeExemptMessages returns the messages a network may make
// fee-exempt: MsgAuthorizeVotingAgent and MsgRevokeVotingAgent (D-143). The
// daily limit on grant changes applies either way (D-142); when they are
// exempt, admission counts a zero-fee one and the handler a paid one.
// nodelabsd does not make them exempt (P-22).
func OptionalFeeExemptMessages() []feeexempt.Message {
	return []feeexempt.Message{
		feeExemptMessage(&MsgAuthorizeVotingAgent{}, authorizeGas, authorizeBytes, grantChangeMaxPerTx),
		feeExemptMessage(&MsgRevokeVotingAgent{}, revokeGas, revokeBytes, grantChangeMaxPerTx),
	}
}

// FeeExemptMessages returns this module's fee-exempt messages, for building
// an app's fee-exemption gate together with Keeper.AdmitFeeExempt: the
// required list, and the optional list when withGrantChanges is set.
//
// Integrating them. The keeper's start-up check (Keeper.SetFeeExemptChecker)
// proves only that the checker the app gives it lists the vote as
// fee-exempt. An app must also do three things the module cannot check:
//
//  1. Install that same gate in its Cosmos ante chain: its caps decorator,
//     its fee checker, its zero-fee skip of the minimum gas price, and its
//     admission decorator after signature verification. A gate the keeper
//     is given but the ante chain does not use exempts nothing.
//  2. Register these messages with the distro keeper as their admission
//     check: feeexemptante.Registration{Messages: FeeExemptMessages(...),
//     Admission: distroKeeper}. AdmitFeeExempt makes the vote's checks and
//     counts its allowance, and makes an authorisation's or revocation's
//     checks and counts the operator's daily changes. Another admission
//     check would let zero-fee messages through uncounted, because the
//     handlers count nothing for a transaction the gate admitted
//     (feeexempt.Admitted).
//  3. Never make fee-exempt a message type that carries other messages,
//     such as authz's MsgExec or group's MsgExec. A vote or grant change
//     nested in one admitted as zero-fee would be counted nowhere: admission
//     sees only the outer message, and the nested handler sees the
//     transaction marked admitted and counts nothing.
func FeeExemptMessages(withGrantChanges bool) []feeexempt.Message {
	out := RequiredFeeExemptMessages()
	if withGrantChanges {
		out = append(out, OptionalFeeExemptMessages()...)
	}
	return out
}

// ValidateBasic checks both addresses.
func (m *MsgAuthorizeVotingAgent) ValidateBasic() error {
	return validateAgentPair(m.Operator, m.Agent)
}

// ValidateBasic checks both addresses.
func (m *MsgRevokeVotingAgent) ValidateBasic() error {
	return validateAgentPair(m.Operator, m.Agent)
}

func validateAgentPair(operator, agent string) error {
	if err := ValidateAddress("operator", operator); err != nil {
		return err
	}
	return ValidateAddress("agent", agent)
}

// ValidateBasic checks the signer and the params.
func (m *MsgUpdateParams) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	return m.Params.Validate()
}

// ValidateBasic checks the signer and, when one is given, the new owner. An
// empty owner clears it.
func (m *MsgSetOwner) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	if m.Owner == "" {
		return nil
	}
	return ValidateAddress("owner", m.Owner)
}

// ValidateBasic checks both addresses are canonical.
func (m *MsgTransferOwnership) ValidateBasic() error {
	if err := ValidateAddress("owner", m.Owner); err != nil {
		return err
	}
	return ValidateAddress("new owner", m.NewOwner)
}

// ValidateBasic checks the addresses and the grant entries' shape.
func (m *MsgGrantAccess) ValidateBasic() error {
	if err := ValidateAddress("owner", m.Owner); err != nil {
		return err
	}
	if err := ValidateAddress("grantee", m.Grantee); err != nil {
		return err
	}
	if err := accesstypes.ValidateGrantEntries(m.Grants); err != nil {
		return sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	return nil
}

// ValidateBasic checks the addresses and the pairs' shape.
func (m *MsgRevokeAccess) ValidateBasic() error {
	if err := ValidateAddress("owner", m.Owner); err != nil {
		return err
	}
	if err := ValidateAddress("grantee", m.Grantee); err != nil {
		return err
	}
	if err := accesstypes.ValidateRevokePairs(m.Actions); err != nil {
		return sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	return nil
}

// ValidateBasic checks the signer and the members: at least one, each a
// canonical address, none repeated. Whether each already is a member is the
// handler's check.
func (m *MsgAddTrustedMembers) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	return validateMemberList(m.Members)
}

// ValidateBasic checks the signer and the members: at least one, each a
// canonical address, none repeated. Whether each is a member is the
// handler's check.
func (m *MsgRemoveTrustedMembers) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	return validateMemberList(m.Members)
}

// validateMemberList is the stateless rule for a trusted-members message.
func validateMemberList(members []string) error {
	if len(members) == 0 {
		return sdkerrors.ErrInvalidRequest.Wrap("members must name at least one account")
	}
	return ValidateTrustedMembers(members)
}

// algorithmVersion builds a version record from a message's fields, with
// its effective date converted. A malformed date is ErrInvalidDate.
func algorithmVersion(version uint32, effectiveDay string, precision, format uint32) (AlgorithmVersion, error) {
	day, err := DayFromDate(effectiveDay)
	if err != nil {
		return AlgorithmVersion{}, errorsmod.Wrap(err, "effective_day")
	}
	return AlgorithmVersion{Version: version, EffectiveDay: day, Precision: precision, FormatVersion: format}, nil
}

// AlgorithmVersion returns the record the message registers.
func (m *MsgRegisterAlgorithmVersion) AlgorithmVersion() (AlgorithmVersion, error) {
	return algorithmVersion(m.Version, m.EffectiveDay, m.Precision, m.FormatVersion)
}

// ValidateBasic checks the signer and the version on its own.
func (m *MsgRegisterAlgorithmVersion) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	v, err := m.AlgorithmVersion()
	if err != nil {
		return err
	}
	return ValidateAlgorithmVersion(v)
}

// AlgorithmVersion returns the record the message leaves in place of the
// version it names.
func (m *MsgUpdateAlgorithmVersion) AlgorithmVersion() (AlgorithmVersion, error) {
	return algorithmVersion(m.Version, m.EffectiveDay, m.Precision, m.FormatVersion)
}

// ValidateBasic checks the signer and the new values on their own.
func (m *MsgUpdateAlgorithmVersion) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	v, err := m.AlgorithmVersion()
	if err != nil {
		return err
	}
	return ValidateAlgorithmVersion(v)
}

// ValidateBasic checks the signer and that a version is named.
func (m *MsgRemoveAlgorithmVersion) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	if m.Version == 0 {
		return sdkerrors.ErrInvalidRequest.Wrap("algorithm version must be at least 1")
	}
	return nil
}
