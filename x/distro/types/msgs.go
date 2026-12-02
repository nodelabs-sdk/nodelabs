package types

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

var (
	_ sdk.Msg = &MsgUpdateParams{}
	_ sdk.Msg = &MsgSetOwner{}
	_ sdk.Msg = &MsgTransferOwnership{}
	_ sdk.Msg = &MsgGrantAccess{}
	_ sdk.Msg = &MsgRevokeAccess{}
	_ sdk.Msg = &MsgUpdateEmissionSettings{}
)

func signerErr(field, addr string) error {
	if err := accesstypes.ValidateCanonicalAddress(field, addr); err != nil {
		return sdkerrors.ErrInvalidAddress.Wrap(err.Error())
	}
	return nil
}

// ValidateBasic checks the signer and the params.
func (m *MsgUpdateParams) ValidateBasic() error {
	if err := signerErr("authority", m.Authority); err != nil {
		return err
	}
	return m.Params.Validate()
}

// ValidateBasic checks the signer and, when one is given, the new owner. An
// empty owner clears it.
func (m *MsgSetOwner) ValidateBasic() error {
	if err := signerErr("authority", m.Authority); err != nil {
		return err
	}
	if m.Owner == "" {
		return nil
	}
	return ValidateAddress("owner", m.Owner)
}

// ValidateBasic checks both addresses are canonical.
func (m *MsgTransferOwnership) ValidateBasic() error {
	if err := signerErr("owner", m.Owner); err != nil {
		return err
	}
	return ValidateAddress("new owner", m.NewOwner)
}

// ValidateBasic checks the addresses and the grant entries' shape.
func (m *MsgGrantAccess) ValidateBasic() error {
	if err := signerErr("owner", m.Owner); err != nil {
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
	if err := signerErr("owner", m.Owner); err != nil {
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

// ValidateBasic checks the signer and the settings on their own; the rule
// against minted_total is checked in the handler.
func (m *MsgUpdateEmissionSettings) ValidateBasic() error {
	if err := signerErr("authority", m.Authority); err != nil {
		return err
	}
	return EmissionSettings{SupplyCap: m.SupplyCap, EmittedBefore: m.EmittedBefore}.Validate()
}
