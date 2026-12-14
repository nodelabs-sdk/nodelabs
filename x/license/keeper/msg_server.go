package keeper

import (
	"context"
	"errors"
	"fmt"

	"cosmossdk.io/collections"
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// holdRef names a hold within one issue message. Held entries of a type
// with no hold period share the block's hold day; those of a type with one
// are dated by their start_date, so one message may name several days.
type holdRef struct {
	holder, typeID string
	day            uint32
}

type msgServer struct {
	k Keeper
}

var _ types.MsgServer = msgServer{}

func NewMsgServerImpl(keeper Keeper) types.MsgServer {
	return &msgServer{k: keeper}
}

// CreateLicenseType registers a new license type. The signer must hold the
// module-wide "type.create" grant. Module ownership alone does not authorize
// creation: as with "issue" and "revoke", the owner's role is to grant the
// right, including to itself, not to exercise it implicitly.
func (ms msgServer) CreateLicenseType(ctx context.Context, msg *types.MsgCreateLicenseType) (*types.MsgCreateLicenseTypeResponse, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// The empty scope is the only key form a module-wide grant is stored
	// under; the grant store rejects any other at grant time.
	allowed, err := ms.k.can(ctx, msg.Creator, types.ActionCreateType, "")
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, errorsmod.Wrapf(types.ErrUnauthorized, "%s does not hold the %s grant", msg.Creator, types.ActionCreateType)
	}

	if msg.Id == "" {
		return nil, errorsmod.Wrap(types.ErrLicenseTypeNotFound, "license type id cannot be empty")
	}

	if err := types.ValidateMaxSupply(msg.MaxSupply); err != nil {
		return nil, err
	}
	if err := types.ValidateHoldDays(msg.HoldDays); err != nil {
		return nil, err
	}

	// A read failure must fail the message: treating it as "absent" would
	// overwrite an existing type.
	_, exists, err := ms.k.GetLicenseType(ctx, msg.Id)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, errorsmod.Wrapf(types.ErrLicenseTypeExists, "license type %s already exists", msg.Id)
	}

	// The signer is not recorded: the "type.create" grant is the whole
	// authorization, and downstream modules gate on their own grants rather
	// than on who created a license type.
	lt := types.LicenseType{
		Id:            msg.Id,
		Transferrable: msg.Transferrable,
		MaxSupply:     msg.MaxSupply,
		HoldDays:      msg.HoldDays,
		IssuedCount:   math.ZeroInt(),
		ActiveCount:   math.ZeroInt(),
		RevokedCount:  math.ZeroInt(),
	}

	if err := ms.k.LicenseTypes.Set(ctx, msg.Id, lt); err != nil {
		return nil, err
	}

	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypeCreateLicenseType,
		sdk.NewAttribute(types.AttributeKeyLicenseTypeID, msg.Id),
		sdk.NewAttribute(types.AttributeKeyHoldDays, fmt.Sprintf("%d", msg.HoldDays)),
	))

	return &types.MsgCreateLicenseTypeResponse{}, nil
}

func (ms msgServer) UpdateLicenseType(ctx context.Context, msg *types.MsgUpdateLicenseType) (*types.MsgUpdateLicenseTypeResponse, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}

	lt, found, err := ms.k.GetLicenseType(ctx, msg.Id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errorsmod.Wrapf(types.ErrLicenseTypeNotFound, "license type %s not found", msg.Id)
	}

	// Only transferrability is updatable; max_supply and hold_days are fixed
	// at creation. hold_days is not in this message: it has no field
	// presence, so a client that does not know the field would reset it.
	lt.Transferrable = msg.Transferrable

	if err := ms.k.LicenseTypes.Set(ctx, msg.Id, lt); err != nil {
		return nil, err
	}

	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypeUpdateLicenseType,
		sdk.NewAttribute(types.AttributeKeyLicenseTypeID, msg.Id),
	))

	return &types.MsgUpdateLicenseTypeResponse{}, nil
}

// IssueLicenses issues licenses for each entry in the message. Each entry
// carries its own license type, holder, dates, and count; the signer must hold
// the "issue" grant for every referenced license type. All entries are
// validated before any license is issued, and the returned ids are flattened
// in entry order.
//
// An entry is held when its license type has a hold period (hold_days above
// 0), whatever its hold flag, under the day of its start_date plus
// hold_days; otherwise when its hold flag is set, under the issuing block's
// UTC day (entryHoldDay).
func (ms msgServer) IssueLicenses(ctx context.Context, msg *types.MsgIssueLicenses) (*types.MsgIssueLicensesResponse, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	if len(msg.Entries) == 0 {
		return nil, errorsmod.Wrap(types.ErrEmptyBatchEntries, "entries must not be empty")
	}
	if len(msg.Entries) > types.MaxIssueBatchSize {
		return nil, fmt.Errorf("entries length %d exceeds max batch size %d", len(msg.Entries), types.MaxIssueBatchSize)
	}

	// Each held entry's hold day is worked out here (0 for an entry not
	// held). Each distinct hold the message joins is read once, here, before
	// anything is written, and the read is carried to the write below.
	var blockDay uint32
	entryDays := make([]uint32, len(msg.Entries))
	holds := make(map[holdRef]heldEntryHold)
	for i, entry := range msg.Entries {
		// Canonical, not merely decodable: holders are keyed by the address
		// string, so an upper-case alias would give one account a second
		// license index, count and vote weight, each under its own cap.
		if err := accesstypes.ValidateCanonicalAddress("holder", entry.Holder); err != nil {
			return nil, fmt.Errorf("entry %d: %w", i, err)
		}
		if err := types.ValidateDates(entry.StartDate, entry.EndDate); err != nil {
			return nil, fmt.Errorf("entry %d: %w", i, err)
		}
		if entry.Count == 0 {
			return nil, errorsmod.Wrapf(types.ErrInvalidCount, "entry %d: count must be greater than zero", i)
		}

		allowed, err := ms.k.can(ctx, msg.Issuer, types.ActionIssue, entry.LicenseTypeId)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, errorsmod.Wrapf(types.ErrUnauthorized, "%s does not hold the issue grant for license type %s", msg.Issuer, entry.LicenseTypeId)
		}

		day, err := ms.k.entryHoldDay(ctx, entry, &blockDay)
		if err != nil {
			return nil, errorsmod.Wrapf(err, "entry %d", i)
		}
		entryDays[i] = day
		if day != 0 {
			// A released hold is final, so licenses cannot be held under it
			// again. Checked before anything is issued.
			ref := holdRef{entry.Holder, entry.LicenseTypeId, day}
			if _, ok := holds[ref]; !ok {
				e, err := ms.k.readHoldToJoin(ctx, entry.Holder, entry.LicenseTypeId, day)
				if err != nil {
					return nil, errorsmod.Wrapf(err, "entry %d", i)
				}
				holds[ref] = e
			}
		}
	}

	// Check supply caps up front, aggregating requested counts per license
	// type, so no licenses are issued if any entry would exceed a cap.
	//
	// max_supply bounds licenses *outstanding*, not licenses ever issued: the
	// check is against active_count, which revocation decrements. Revoking
	// therefore returns a slot to the pool, which is what a chargeback on a
	// purchased license needs — the sale is undone, so it must stop consuming
	// supply. issued_count keeps counting lifetime issuance for audit and can
	// exceed max_supply over time; it is deliberately not the cap.
	totals := make(map[string]math.Int)
	for i, entry := range msg.Entries {
		lt, found, err := ms.k.GetLicenseType(ctx, entry.LicenseTypeId)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, errorsmod.Wrapf(types.ErrLicenseTypeNotFound, "entry %d: license type %s not found", i, entry.LicenseTypeId)
		}

		total, ok := totals[entry.LicenseTypeId]
		if !ok {
			total = math.ZeroInt()
		}
		total = total.Add(math.NewIntFromUint64(entry.Count))
		totals[entry.LicenseTypeId] = total

		if !lt.MaxSupply.IsZero() && lt.ActiveCount.Add(total).GT(lt.MaxSupply) {
			return nil, errorsmod.Wrapf(types.ErrMaxSupplyReached, "entry %d: license type %s: issuing %d would exceed max supply of %s (outstanding: %s)", i, entry.LicenseTypeId, entry.Count, lt.MaxSupply.String(), lt.ActiveCount.String())
		}
	}

	// Read once for every license this message issues: issuing never changes
	// the settings.
	voteSettings, err := ms.k.GetVoteSettings(ctx)
	if err != nil {
		return nil, err
	}

	ids := make([]uint64, 0, len(msg.Entries))
	for i, entry := range msg.Entries {
		// Re-read the license type each entry so counts accumulate correctly
		// when multiple entries reference the same type.
		lt, err := ms.k.LicenseTypes.Get(ctx, entry.LicenseTypeId)
		if err != nil {
			return nil, err
		}
		countInt := math.NewIntFromUint64(entry.Count)

		// Issuance creates the holder's account if absent, so a wallet
		// holding only a license can sign its first transaction.
		holderAddr, err := sdk.AccAddressFromBech32(entry.Holder)
		if err != nil {
			return nil, fmt.Errorf("invalid holder address %q: %w", entry.Holder, err)
		}
		if err := ms.k.createAccountIfNotExists(ctx, holderAddr); err != nil {
			return nil, err
		}

		// A held license carries its hold's day; with its holder and type that
		// names the hold it was issued under.
		licenseHoldDay := entryDays[i]

		for j := uint64(0); j < entry.Count; j++ {
			id, err := ms.k.nextLicenseID(ctx)
			if err != nil {
				return nil, err
			}

			license := types.License{
				Id:        id,
				Type:      entry.LicenseTypeId,
				Holder:    entry.Holder,
				StartDate: entry.StartDate,
				EndDate:   entry.EndDate,
				Status:    types.StatusActive,
				HoldDay:   licenseHoldDay,
			}

			if err := ms.k.Licenses.Set(ctx, id, license); err != nil {
				return nil, err
			}
			// Written once here and never moved: a license's type is fixed,
			// and this index covers revoked licenses too.
			if err := ms.k.LicensesByType.Set(ctx, collections.Join(entry.LicenseTypeId, id)); err != nil {
				return nil, err
			}
			if err := ms.k.addActiveLicense(ctx, voteSettings, entry.Holder, entry.LicenseTypeId, id); err != nil {
				return nil, err
			}

			ids = append(ids, id)
		}

		lt.IssuedCount = lt.IssuedCount.Add(countInt)
		lt.ActiveCount = lt.ActiveCount.Add(countInt)
		if err := ms.k.LicenseTypes.Set(ctx, entry.LicenseTypeId, lt); err != nil {
			return nil, err
		}

		// The entry's ids were taken from the sequence one after another with
		// nothing in between, so they are the consecutive run ending at the
		// last id appended. Naming the first and last keeps the event the
		// same size however large count is.
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(
			types.EventTypeIssueLicenses,
			sdk.NewAttribute(types.AttributeKeyLicenseTypeID, entry.LicenseTypeId),
			sdk.NewAttribute(types.AttributeKeyHolder, entry.Holder),
			sdk.NewAttribute(types.AttributeKeyCount, fmt.Sprintf("%d", entry.Count)),
			sdk.NewAttribute(types.AttributeKeyFirstLicenseID, fmt.Sprintf("%d", ids[len(ids)-int(entry.Count)])),
			sdk.NewAttribute(types.AttributeKeyLastLicenseID, fmt.Sprintf("%d", ids[len(ids)-1])),
		))

		if licenseHoldDay != 0 {
			// The entry's licenses join the hold for its key: created by the
			// first held issue for that key, its count rising with each later
			// one. One write per held entry, whatever its count; the hold was
			// read in the checks above.
			ref := holdRef{entry.Holder, entry.LicenseTypeId, licenseHoldDay}
			e, err := ms.k.addToHold(ctx, holds[ref], entry.Count)
			if err != nil {
				return nil, err
			}
			holds[ref] = e
			emitPlaceLicenseHold(sdkCtx, e.hold, entry.Count, ids[len(ids)-int(entry.Count)], ids[len(ids)-1])
		}
	}

	return &types.MsgIssueLicensesResponse{Ids: ids}, nil
}

// entryHoldDay returns the hold day of an issue entry's licenses, 0 for
// licenses not held. A license type with a hold period holds every license,
// under its start_date plus hold_days (types.HoldDayFromStart), which may be
// after the block's day; a start_date before 1970-01-01 or a day after
// MaxHoldDay fails the entry. Otherwise the hold flag decides, and the day
// is the issuing block's UTC day, worked out once per message into
// *blockDay. An unknown license type is left to the supply check, which
// refuses it: its entry is treated as having no hold period here.
func (k Keeper) entryHoldDay(ctx context.Context, entry types.IssueLicenseEntry, blockDay *uint32) (uint32, error) {
	lt, found, err := k.GetLicenseType(ctx, entry.LicenseTypeId)
	if err != nil {
		return 0, err
	}
	if found && lt.HoldDays > 0 {
		return types.HoldDayFromStart(entry.StartDate, lt.HoldDays)
	}
	if !entry.Hold {
		return 0, nil
	}
	if *blockDay == 0 {
		d, err := types.HoldDayOf(sdk.UnwrapSDKContext(ctx).BlockTime())
		if err != nil {
			return 0, err
		}
		*blockDay = d
	}
	return *blockDay, nil
}

// RevokeLicenses revokes the licenses named by id in the message. Each id
// must be an active license of the message's license type; the signer must
// hold the "revoke" grant for that type. All ids are checked before any
// license is revoked, so no licenses are revoked if any id fails.
func (ms msgServer) RevokeLicenses(ctx context.Context, msg *types.MsgRevokeLicenses) (*types.MsgRevokeLicensesResponse, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	allowed, err := ms.k.can(ctx, msg.Revoker, types.ActionRevoke, msg.LicenseTypeId)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, errorsmod.Wrapf(types.ErrUnauthorized, "%s does not hold the revoke grant for license type %s", msg.Revoker, msg.LicenseTypeId)
	}

	if len(msg.LicenseIds) == 0 {
		return nil, errorsmod.Wrap(types.ErrEmptyLicenseIDs, "license_ids must not be empty")
	}
	if len(msg.LicenseIds) > types.MaxRevokeBatchSize {
		return nil, fmt.Errorf("license ids length %d exceeds max batch size %d", len(msg.LicenseIds), types.MaxRevokeBatchSize)
	}

	// Duplicates are rejected rather than deduped: each occurrence past the
	// first would decrement active_count again below.
	licenses := make([]types.License, 0, len(msg.LicenseIds))
	seen := make(map[uint64]struct{}, len(msg.LicenseIds))
	for _, id := range msg.LicenseIds {
		if _, ok := seen[id]; ok {
			return nil, errorsmod.Wrapf(types.ErrDuplicateLicenseID, "license id %d", id)
		}
		seen[id] = struct{}{}

		license, err := ms.k.Licenses.Get(ctx, id)
		if err != nil {
			if errors.Is(err, collections.ErrNotFound) {
				return nil, errorsmod.Wrapf(types.ErrLicenseNotFound, "license %d not found", id)
			}
			return nil, err
		}
		if license.Type != msg.LicenseTypeId {
			return nil, errorsmod.Wrapf(types.ErrLicenseNotFound, "license %d is of type %s, not %s", id, license.Type, msg.LicenseTypeId)
		}
		if license.Status != types.StatusActive {
			return nil, errorsmod.Wrapf(types.ErrLicenseNotActive, "license %d has status %s", id, license.Status.Short())
		}
		licenses = append(licenses, license)
	}

	// Read once for every license this message revokes.
	voteSettings, err := ms.k.GetVoteSettings(ctx)
	if err != nil {
		return nil, err
	}

	revokedDate := sdkCtx.BlockTime().Format("2006-01-02")
	revokedIDs := make([]uint64, 0, len(licenses))
	revokedHolders := make([]string, 0, len(licenses))

	for _, license := range licenses {
		// end_date is overwritten with the revocation date: it records when
		// the license stopped being valid, whatever expiry it was issued with.
		license.Status = types.StatusRevoked
		license.EndDate = revokedDate

		// LicensesByType is left alone: it lists revoked licenses too.
		if err := ms.k.Licenses.Set(ctx, license.Id, license); err != nil {
			return nil, err
		}
		if err := ms.k.removeActiveLicense(ctx, voteSettings, license.Holder, license.Type, license.Id); err != nil {
			return nil, err
		}

		revokedIDs = append(revokedIDs, license.Id)
		revokedHolders = append(revokedHolders, license.Holder)
	}

	lt, err := ms.k.LicenseTypes.Get(ctx, msg.LicenseTypeId)
	if err != nil {
		return nil, err
	}
	countInt := math.NewIntFromUint64(uint64(len(revokedIDs)))
	lt.ActiveCount = lt.ActiveCount.Sub(countInt)
	lt.RevokedCount = lt.RevokedCount.Add(countInt)
	if err := ms.k.LicenseTypes.Set(ctx, msg.LicenseTypeId, lt); err != nil {
		return nil, err
	}

	// Each license_id is followed by its holder: the licenses in one message
	// may belong to different holders. The message carries at most
	// MaxRevokeBatchSize ids, which bounds the event's size.
	event := sdk.NewEvent(
		types.EventTypeRevokeLicenses,
		sdk.NewAttribute(types.AttributeKeyLicenseTypeID, msg.LicenseTypeId),
		sdk.NewAttribute(types.AttributeKeyCount, fmt.Sprintf("%d", len(revokedIDs))),
	)
	for i, id := range revokedIDs {
		event = event.AppendAttributes(
			sdk.NewAttribute(types.AttributeKeyLicenseID, fmt.Sprintf("%d", id)),
			sdk.NewAttribute(types.AttributeKeyHolder, revokedHolders[i]),
		)
	}
	sdkCtx.EventManager().EmitEvent(event)

	return &types.MsgRevokeLicensesResponse{Ids: revokedIDs}, nil
}

// ReleaseLicenseHold releases the hold named by (holder, license type, hold
// date) at the current block height. The signer must hold the "hold.release"
// grant for the license type, exactly as issuing and revoking need their own
// grants; owning the module is not enough. Releasing is final: an unknown hold
// and one already released each fail with their own error, and a hold whose
// count is not the message's expected_count fails with ErrHoldCountMismatch.
func (ms msgServer) ReleaseLicenseHold(ctx context.Context, msg *types.MsgReleaseLicenseHold) (*types.MsgReleaseLicenseHoldResponse, error) {
	allowed, err := ms.k.can(ctx, msg.Releaser, types.ActionReleaseHold, msg.LicenseTypeId)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, errorsmod.Wrapf(types.ErrUnauthorized, "%s does not hold the %s grant for license type %s", msg.Releaser, types.ActionReleaseHold, msg.LicenseTypeId)
	}

	// Holds are keyed by the canonical holder string, as licenses are; an
	// alias would name a hold that cannot exist.
	if err := accesstypes.ValidateCanonicalAddress("holder", msg.Holder); err != nil {
		return nil, types.ErrEmptyHolder.Wrap(err.Error())
	}
	holdDay, err := types.ParseHoldDate(msg.HoldDate)
	if err != nil {
		return nil, err
	}

	h, err := ms.k.releaseHold(ctx, msg.Releaser, msg.Holder, msg.LicenseTypeId, holdDay, msg.ExpectedCount)
	if err != nil {
		return nil, err
	}

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypeReleaseLicenseHold,
		sdk.NewAttribute(types.AttributeKeyLicenseTypeID, h.LicenseTypeId),
		sdk.NewAttribute(types.AttributeKeyHolder, h.Holder),
		sdk.NewAttribute(types.AttributeKeyHoldDate, types.HoldDate(h.HoldDay)),
		sdk.NewAttribute(types.AttributeKeyHoldCount, fmt.Sprintf("%d", h.Count)),
		sdk.NewAttribute(types.AttributeKeyHeight, fmt.Sprintf("%d", h.ReleasedHeight)),
		sdk.NewAttribute(types.AttributeKeyReleaser, msg.Releaser),
	))

	return &types.MsgReleaseLicenseHoldResponse{ReleasedHeight: h.ReleasedHeight}, nil
}

// ---------------------------------------------------------------------------
// Ownership and access grants
// ---------------------------------------------------------------------------

// UpdateParams replaces the module parameters. The signer must be the module
// authority (governance). It is how an owner is first established outside
// genesis, and the recovery path when an owner key is lost or compromised —
// so it deliberately does not require the current owner's cooperation.
func (ms msgServer) UpdateParams(ctx context.Context, msg *types.MsgUpdateParams) (*types.MsgUpdateParamsResponse, error) {
	if ms.k.authority != msg.Authority {
		return nil, errorsmod.Wrapf(govtypes.ErrInvalidSigner, "invalid authority; expected %s, got %s", ms.k.authority, msg.Authority)
	}

	if err := msg.Params.Validate(); err != nil {
		return nil, err
	}

	if err := ms.k.Params.Set(ctx, msg.Params); err != nil {
		return nil, err
	}

	return &types.MsgUpdateParamsResponse{}, nil
}

// UpdateVoteSettings replaces the license vote weights and the per-holder cap.
// The signer must be the module authority (governance). Every holder's vote
// weight and the capped total are recomputed from the stored counts before the
// message returns. Params, and so the module owner, are not touched.
func (ms msgServer) UpdateVoteSettings(ctx context.Context, msg *types.MsgUpdateVoteSettings) (*types.MsgUpdateVoteSettingsResponse, error) {
	if ms.k.authority != msg.Authority {
		return nil, errorsmod.Wrapf(govtypes.ErrInvalidSigner, "invalid authority; expected %s, got %s", ms.k.authority, msg.Authority)
	}

	if err := ms.k.SetVoteSettings(ctx, msg.VoteSettings); err != nil {
		return nil, err
	}

	total, err := ms.k.GetTotalCappedVoteWeight(ctx)
	if err != nil {
		return nil, err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypeUpdateVoteSettings,
		sdk.NewAttribute(types.AttributeKeyMaxWeightPerHolder, fmt.Sprintf("%d", msg.VoteSettings.MaxWeightPerHolder)),
		sdk.NewAttribute(types.AttributeKeyTotalCappedVoteWeight, fmt.Sprintf("%d", total)),
	))

	return &types.MsgUpdateVoteSettingsResponse{}, nil
}

// TransferOwnership hands the module to a new owner. The current owner signs.
//
// This is the one path by which a non-authority signer writes a parameter, so
// it reads the current set back and replaces only Owner: a transfer must never
// be usable to reset an unrelated parameter to its zero value.
func (ms msgServer) TransferOwnership(ctx context.Context, msg *types.MsgTransferOwnership) (*types.MsgTransferOwnershipResponse, error) {
	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}

	if err := accesstypes.ValidateCanonicalAddress("new owner", msg.NewOwner); err != nil {
		return nil, err
	}

	params, err := ms.k.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	params.Owner = msg.NewOwner
	if err := ms.k.Params.Set(ctx, params); err != nil {
		return nil, err
	}

	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(
		accesstypes.TransferOwnershipEvent(types.ModuleName, msg.NewOwner))

	return &types.MsgTransferOwnershipResponse{}, nil
}

// GrantAccess merges the incoming grants into the grantee's existing ones.
// Nothing is ever removed by this message; use RevokeAccess for that. Every
// (action, scope) pair is validated before anything is written, so a
// partially-invalid message grants nothing.
func (ms msgServer) GrantAccess(ctx context.Context, msg *types.MsgGrantAccess) (*types.MsgGrantAccessResponse, error) {
	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}

	if err := accesstypes.ValidateCanonicalAddress("grantee", msg.Grantee); err != nil {
		return nil, err
	}

	if err := ms.k.Grants.GrantTo(ctx, msg.Grantee, msg.Grants); err != nil {
		return nil, err
	}

	return &types.MsgGrantAccessResponse{}, nil
}

// RevokeAccess removes specific (action, scope) pairs from a grantee. Pairs
// that are not currently granted are silently ignored, so the same revoke can
// be safely re-sent.
func (ms msgServer) RevokeAccess(ctx context.Context, msg *types.MsgRevokeAccess) (*types.MsgRevokeAccessResponse, error) {
	if err := ms.k.requireOwner(ctx, msg.Owner); err != nil {
		return nil, err
	}

	// Validated here as well as in ValidateBasic: a non-canonical grantee is
	// not merely malformed, it names a key this revoke could never match, and
	// RevokeFrom reports a miss as success.
	if err := accesstypes.ValidateCanonicalAddress("grantee", msg.Grantee); err != nil {
		return nil, err
	}

	if err := ms.k.Grants.RevokeFrom(ctx, msg.Grantee, msg.Actions); err != nil {
		return nil, err
	}

	return &types.MsgRevokeAccessResponse{}, nil
}
