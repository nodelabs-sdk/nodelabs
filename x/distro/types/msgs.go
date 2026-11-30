package types

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

var (
	_ sdk.Msg = &MsgUpdateParams{}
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

// ValidateBasic checks both addresses are canonical.
func (m *MsgTransferOwnership) ValidateBasic() error {
	if err := signerErr("owner", m.Owner); err != nil {
		return err
	}
	return signerErr("new owner", m.NewOwner)
}

// ValidateBasic checks the addresses and the grant entries' shape.
func (m *MsgGrantAccess) ValidateBasic() error {
	if err := signerErr("owner", m.Owner); err != nil {
		return err
	}
	if err := signerErr("grantee", m.Grantee); err != nil {
		return err
	}
	return accesstypes.ValidateGrantEntries(m.Grants)
}

// ValidateBasic checks the addresses and the pairs' shape.
func (m *MsgRevokeAccess) ValidateBasic() error {
	if err := signerErr("owner", m.Owner); err != nil {
		return err
	}
	if err := signerErr("grantee", m.Grantee); err != nil {
		return err
	}
	return accesstypes.ValidateRevokePairs(m.Actions)
}

// ValidateBasic checks the signer and the settings on their own; the rule
// against minted_total is checked in the handler.
func (m *MsgUpdateEmissionSettings) ValidateBasic() error {
	if err := signerErr("authority", m.Authority); err != nil {
		return err
	}
	return EmissionSettings{SupplyCap: m.SupplyCap, EmittedBefore: m.EmittedBefore}.Validate()
}
