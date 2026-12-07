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
	_ sdk.Msg = &MsgRegisterDistributionType{}
	_ sdk.Msg = &MsgUpdateDistributionType{}
	_ sdk.Msg = &MsgDisableDistributionType{}
	_ sdk.Msg = &MsgRegisterRewardType{}
	_ sdk.Msg = &MsgUpdateRewardType{}
	_ sdk.Msg = &MsgRegisterAlgorithmVersion{}
	_ sdk.Msg = &MsgAuthorizeVotingAgent{}
	_ sdk.Msg = &MsgRevokeVotingAgent{}
	_ sdk.Msg = &MsgVote{}
)

// The vote's fee-exempt figures (D-19, D-131): MaxGas and MaxBytes are the
// costliest valid vote, measured in a real block by the app's measurement
// test (app/distro_vote_measure_test.go, TestDistroVoteMeasure), plus the
// headroom rule. The costliest vote carries the longest summary proof
// (MaxSummaryProofAunts aunts) and the most reward-type totals
// (MaxVoteRewardTypeTotals), each with a 64-byte reward type id and an amount
// of (2^256 - 1) / 32, to a distribution whose stored limits and registry
// records are at their largest. The figures are consensus rules: changing one takes a
// coordinated chain upgrade (D-130).
const (
	// voteGas is the gas of the costliest vote transaction less the
	// measured base gas (feeexempt.MeasuredBaseGas), from the app's
	// TestDistroVoteMeasure.
	voteGas uint64 = 388_284
	// voteBytes is the size of the largest vote transaction less the
	// measured base size (feeexempt.MeasuredBaseTxBytes), from the same
	// test.
	voteBytes uint64 = 6_221
	// voteMaxPerTx is one vote per zero-fee transaction (D-131). A
	// transaction that pays a fee may carry several (P-15).
	voteMaxPerTx = 1
)

// MeasuredVoteGas and MeasuredVoteBytes are the measurements behind the
// vote's figures, for the measurement test to compare with.
const (
	MeasuredVoteGas   = voteGas
	MeasuredVoteBytes = voteBytes
)

// FeeExemptMessages returns this module's fee-exempt messages, for building
// an app's fee-exemption gate together with Keeper.AdmitFeeExempt: MsgVote
// only. Authorising and revoking a voting agent pay a fee (Q-25).
func FeeExemptMessages() []feeexempt.Message {
	return []feeexempt.Message{{
		TypeURL:  sdk.MsgTypeURL(&MsgVote{}),
		MaxGas:   feeexempt.WithHeadroom(voteGas, feeexempt.GasUnit),
		MaxBytes: feeexempt.WithHeadroom(voteBytes, feeexempt.BytesUnit),
		MaxPerTx: voteMaxPerTx,
	}}
}

// ValidateBasic checks both addresses.
func (m *MsgAuthorizeVotingAgent) ValidateBasic() error {
	if err := ValidateAddress("operator", m.Operator); err != nil {
		return err
	}
	return ValidateAddress("node", m.Node)
}

// ValidateBasic checks both addresses.
func (m *MsgRevokeVotingAgent) ValidateBasic() error {
	if err := ValidateAddress("operator", m.Operator); err != nil {
		return err
	}
	return ValidateAddress("node", m.Node)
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

// DistributionType returns the record the message registers, enabled, with
// its dates converted. A malformed date is ErrInvalidDate. registered_at is
// left for the handler to set.
func (m *MsgRegisterDistributionType) DistributionType() (DistributionType, error) {
	start, err := DayFromDate(m.StartDay)
	if err != nil {
		return DistributionType{}, errorsmod.Wrap(err, "start_day")
	}
	return DistributionType{Id: m.Id, Description: m.Description, StartDay: start, Enabled: true}, nil
}

// ValidateBasic checks the signer and the type on its own: id, description
// and start date. Whether the network's limit rules cover the type is
// checked in the handler.
func (m *MsgRegisterDistributionType) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	t, err := m.DistributionType()
	if err != nil {
		return err
	}
	return ValidateDistributionType(t)
}

// ValidateBasic checks the signer, the id and the description.
func (m *MsgUpdateDistributionType) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	if err := ValidateDistributionTypeID(m.Id); err != nil {
		return err
	}
	if len(m.Description) > MaxDescriptionBytes {
		return ErrInvalidDistributionType.Wrapf("description is %d bytes, more than %d", len(m.Description), MaxDescriptionBytes)
	}
	return nil
}

// ValidateBasic checks the signer and the type id.
func (m *MsgDisableDistributionType) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	return ValidateDistributionTypeID(m.Id)
}

// RewardType returns the record the message registers, enabled. registered_at
// is left for the handler to set.
func (m *MsgRegisterRewardType) RewardType() RewardType {
	return RewardType{
		Id: m.Id, DistributionType: m.DistributionType, Description: m.Description,
		MetadataFields: m.MetadataFields, ClaimRule: m.ClaimRule, Enabled: true,
	}
}

// ValidateBasic checks the signer and the reward type on its own.
func (m *MsgRegisterRewardType) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	return ValidateRewardType(m.RewardType())
}

// ValidateBasic checks the signer, the id, the description and the claim
// rule's shape. Whether a LICENSE_HOLD date_field names a date field needs the
// stored metadata fields, and is checked in the handler.
func (m *MsgUpdateRewardType) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	if err := ValidateRewardTypeID(m.Id); err != nil {
		return err
	}
	if len(m.Description) > MaxDescriptionBytes {
		return ErrInvalidRewardType.Wrapf("description is %d bytes, more than %d", len(m.Description), MaxDescriptionBytes)
	}
	switch m.ClaimRule.Kind {
	case ClaimRuleKind_CLAIM_RULE_KIND_NONE, ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD:
		return nil
	default:
		return ErrUnknownClaimRule.Wrapf("claim rule %s", m.ClaimRule.Kind)
	}
}

// AlgorithmVersion returns the record the message registers, with its
// activation date converted. A malformed date is ErrInvalidDate. The
// registration height and time are left for the handler to set.
func (m *MsgRegisterAlgorithmVersion) AlgorithmVersion() (AlgorithmVersion, error) {
	day, err := DayFromDate(m.ActivationDay)
	if err != nil {
		return AlgorithmVersion{}, errorsmod.Wrap(err, "activation_day")
	}
	return AlgorithmVersion{
		Version: m.Version, ChangeDescription: m.ChangeDescription, ChangeUri: m.ChangeUri,
		ChangeHash: m.ChangeHash, ReleaseHash: m.ReleaseHash, TestVectorRoots: m.TestVectorRoots,
		Precision: m.Precision, ActivationDay: day,
	}, nil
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
