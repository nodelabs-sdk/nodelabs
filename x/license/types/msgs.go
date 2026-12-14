package types

import (
	"fmt"
	"time"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// ValidateDates validates start_date and end_date strings in YYYY-MM-DD form.
// start_date is required; end_date is optional and, if present, must not be
// before start_date.
func ValidateDates(startDate, endDate string) error {
	if startDate == "" {
		return fmt.Errorf("start_date is required")
	}
	sd, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return fmt.Errorf("invalid start_date %q: must be YYYY-MM-DD format", startDate)
	}
	if endDate != "" {
		ed, err := time.Parse("2006-01-02", endDate)
		if err != nil {
			return fmt.Errorf("invalid end_date %q: must be YYYY-MM-DD format", endDate)
		}
		if ed.Before(sd) {
			return fmt.Errorf("end_date %s must not be before start_date %s", endDate, startDate)
		}
	}
	return nil
}

var (
	_ sdk.Msg = &MsgCreateLicenseType{}
	_ sdk.Msg = &MsgIssueLicenses{}
	_ sdk.Msg = &MsgRevokeLicenses{}
	_ sdk.Msg = &MsgReleaseLicenseHold{}
	_ sdk.Msg = &MsgUpdateLicenseType{}
	_ sdk.Msg = &MsgUpdateParams{}
	_ sdk.Msg = &MsgUpdateVoteSettings{}
	_ sdk.Msg = &MsgTransferOwnership{}
	_ sdk.Msg = &MsgGrantAccess{}
	_ sdk.Msg = &MsgRevokeAccess{}
)

func (msg *MsgUpdateParams) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("authority", msg.Authority); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	return msg.Params.Validate()
}

func (msg *MsgUpdateVoteSettings) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("authority", msg.Authority); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	return msg.VoteSettings.Validate()
}

func (msg *MsgTransferOwnership) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("owner", msg.Owner); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	// new_owner becomes Params.Owner, which every owner check compares by
	// string equality — a non-canonical alias there would be an owner nobody
	// can authenticate as.
	return accesstypes.ValidateCanonicalAddress("new owner", msg.NewOwner)
}

func (msg *MsgGrantAccess) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("owner", msg.Owner); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	// The grantee is a state key. A non-canonical alias would be a second
	// identity for the same account: exercisable by its holder, but invisible
	// to a revoke or an audit query using the canonical form.
	if err := accesstypes.ValidateCanonicalAddress("grantee", msg.Grantee); err != nil {
		return err
	}
	return accesstypes.ValidateGrantEntries(msg.Grants)
}

func (msg *MsgRevokeAccess) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("owner", msg.Owner); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	if err := accesstypes.ValidateCanonicalAddress("grantee", msg.Grantee); err != nil {
		return err
	}
	return accesstypes.ValidateRevokePairs(msg.Actions)
}

func (msg *MsgCreateLicenseType) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("creator", msg.Creator); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	if msg.Id == "" {
		return ErrEmptyLicenseTypeID
	}
	if err := ValidateHoldDays(msg.HoldDays); err != nil {
		return err
	}
	return ValidateMaxSupply(msg.MaxSupply)
}

func (msg *MsgUpdateLicenseType) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("owner", msg.Owner); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	if msg.Id == "" {
		return ErrEmptyLicenseTypeID
	}
	return nil
}

func ValidateMaxSupply(v math.Int) error {
	if v.IsNil() {
		return ErrInvalidMaxSupply.Wrap("max_supply must be set")
	}
	if v.IsNegative() {
		return ErrInvalidMaxSupply.Wrapf("max_supply must not be negative, got %s", v.String())
	}
	return nil
}

func (msg *MsgIssueLicenses) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("issuer", msg.Issuer); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	if len(msg.Entries) == 0 {
		return ErrEmptyBatchEntries
	}
	if len(msg.Entries) > MaxIssueBatchSize {
		return fmt.Errorf("entries length %d exceeds max batch size %d", len(msg.Entries), MaxIssueBatchSize)
	}
	for i, entry := range msg.Entries {
		if entry.LicenseTypeId == "" {
			return ErrEmptyLicenseTypeID.Wrapf("entry %d", i)
		}
		if err := accesstypes.ValidateCanonicalAddress("holder", entry.Holder); err != nil {
			return ErrEmptyHolder.Wrapf("entry %d: %s", i, err)
		}
		if entry.Count == 0 {
			return ErrInvalidCount.Wrapf("entry %d: count must be greater than zero", i)
		}
	}
	return nil
}

func (msg *MsgRevokeLicenses) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("revoker", msg.Revoker); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	if msg.LicenseTypeId == "" {
		return ErrEmptyLicenseTypeID
	}
	if len(msg.LicenseIds) == 0 {
		return ErrEmptyLicenseIDs
	}
	if len(msg.LicenseIds) > MaxRevokeBatchSize {
		return fmt.Errorf("license ids length %d exceeds max batch size %d", len(msg.LicenseIds), MaxRevokeBatchSize)
	}
	seen := make(map[uint64]struct{}, len(msg.LicenseIds))
	for _, id := range msg.LicenseIds {
		if id < FirstLicenseID {
			return ErrLicenseNotFound.Wrapf("license id %d is not a valid id", id)
		}
		if _, ok := seen[id]; ok {
			return ErrDuplicateLicenseID.Wrapf("license id %d", id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func (msg *MsgReleaseLicenseHold) ValidateBasic() error {
	if err := accesstypes.ValidateCanonicalAddress("releaser", msg.Releaser); err != nil {
		return ErrInvalidSigner.Wrap(err.Error())
	}
	// Canonical, not merely decodable: holds are keyed by the holder string,
	// so an alias would name a hold that cannot exist.
	if err := accesstypes.ValidateCanonicalAddress("holder", msg.Holder); err != nil {
		return ErrEmptyHolder.Wrap(err.Error())
	}
	if msg.LicenseTypeId == "" {
		return ErrEmptyLicenseTypeID
	}
	if _, err := ParseHoldDate(msg.HoldDate); err != nil {
		return err
	}
	if msg.ExpectedCount == 0 {
		return ErrInvalidCount.Wrap("expected_count must be at least 1")
	}
	return nil
}

// ParseHoldDate parses the hold_date of a release or a hold query: a
// date by HoldDayFromDate's rule, and not 1970-01-01, whose day 0 means "no
// hold".
func ParseHoldDate(date string) (uint32, error) {
	day, err := HoldDayFromDate(date)
	if err != nil {
		return 0, err
	}
	if day == 0 {
		return 0, ErrInvalidHoldDate.Wrapf("%q is not a hold date: holds start on 1970-01-02", date)
	}
	return day, nil
}
