package types

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"cosmossdk.io/math"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

func DefaultGenesis() *GenesisState {
	return &GenesisState{
		LicenseTypes:  []LicenseType{},
		Licenses:      []License{},
		NextLicenseId: FirstLicenseID,
		Params:        DefaultParams(),
		Grants:        []accesstypes.Grant{},
		VoteSettings:  DefaultVoteSettings(),
		LicenseHolds:  []LicenseHold{},
	}
}

// holdKey identifies a license hold.
type holdKey struct {
	holder, typeID string
	day            uint32
}

func (gs GenesisState) Validate() error {
	typeIDs := make(map[string]struct{})
	for _, lt := range gs.LicenseTypes {
		if _, exists := typeIDs[lt.Id]; exists {
			return fmt.Errorf("duplicate license type id: %s", lt.Id)
		}
		typeIDs[lt.Id] = struct{}{}

		if err := ValidateMaxSupply(lt.MaxSupply); err != nil {
			return fmt.Errorf("license type %s: %w", lt.Id, err)
		}
		if err := ValidateHoldDays(lt.HoldDays); err != nil {
			return fmt.Errorf("license type %s: %w", lt.Id, err)
		}
		if err := validateNonNegativeCounter(lt.IssuedCount, "issued_count"); err != nil {
			return fmt.Errorf("license type %s: %w", lt.Id, err)
		}
		if err := validateNonNegativeCounter(lt.ActiveCount, "active_count"); err != nil {
			return fmt.Errorf("license type %s: %w", lt.Id, err)
		}
		if err := validateNonNegativeCounter(lt.RevokedCount, "revoked_count"); err != nil {
			return fmt.Errorf("license type %s: %w", lt.Id, err)
		}
	}

	// Pass 1: detect duplicate license ids. Ids are unique chain-wide, so two
	// licenses of *different* types may not share one either. Done before
	// per-license validation so the duplicate error fires regardless of the
	// offending record's date or holder fields.
	licenseIDs := make(map[uint64]struct{}, len(gs.Licenses))
	for _, l := range gs.Licenses {
		if _, exists := licenseIDs[l.Id]; exists {
			return fmt.Errorf("duplicate license id %d", l.Id)
		}
		licenseIDs[l.Id] = struct{}{}
	}

	// Pass 2: per-license validation + per-type tally of active/revoked and
	// the highest id seen anywhere (for the sequence invariant below).
	activeByType := make(map[string]uint64)
	revokedByType := make(map[string]uint64)
	heldByKey := make(map[holdKey]uint64)
	var maxID uint64
	for _, l := range gs.Licenses {
		if _, exists := typeIDs[l.Type]; !exists {
			return fmt.Errorf("license (type=%s, id=%d) references unknown license type", l.Type, l.Id)
		}

		// Canonical, not merely decodable: holders are keyed by the address
		// string, so an alias would split one account into two holders, each
		// with its own count, vote weight and cap.
		if err := accesstypes.ValidateCanonicalAddress("holder", l.Holder); err != nil {
			return fmt.Errorf("license (type=%s, id=%d): %w", l.Type, l.Id, err)
		}

		switch l.Status {
		case StatusActive:
			activeByType[l.Type]++
			if err := ValidateDates(l.StartDate, l.EndDate); err != nil {
				return fmt.Errorf("license (type=%s, id=%d): %w", l.Type, l.Id, err)
			}
		case StatusRevoked:
			revokedByType[l.Type]++
			if l.EndDate == "" {
				return fmt.Errorf("license (type=%s, id=%d) is revoked but has no end_date", l.Type, l.Id)
			}
			// A revoked license's end_date holds the revocation date, which may
			// precede start_date (revoked before it ever became valid), so the
			// dates are checked for form only, not order.
			if _, err := time.Parse("2006-01-02", l.StartDate); err != nil {
				return fmt.Errorf("license (type=%s, id=%d) has invalid start_date %q: must be YYYY-MM-DD format", l.Type, l.Id, l.StartDate)
			}
			if _, err := time.Parse("2006-01-02", l.EndDate); err != nil {
				return fmt.Errorf("license (type=%s, id=%d) has invalid end_date %q: must be YYYY-MM-DD format", l.Type, l.Id, l.EndDate)
			}
		default:
			return fmt.Errorf("license (type=%s, id=%d) has invalid status %q", l.Type, l.Id, l.Status.String())
		}

		if l.HoldDay != 0 {
			heldByKey[holdKey{l.Holder, l.Type, l.HoldDay}]++
		}

		if l.Id > maxID {
			maxID = l.Id
		}
	}

	// Pass 3: per-type counter invariants must agree with the license set.
	for _, lt := range gs.LicenseTypes {
		wantActive := math.NewIntFromUint64(activeByType[lt.Id])
		wantRevoked := math.NewIntFromUint64(revokedByType[lt.Id])
		wantIssued := wantActive.Add(wantRevoked)

		if !lt.ActiveCount.Equal(wantActive) {
			return fmt.Errorf("license type %s: active_count %s does not match %s active license(s) in genesis", lt.Id, lt.ActiveCount.String(), wantActive.String())
		}
		if !lt.RevokedCount.Equal(wantRevoked) {
			return fmt.Errorf("license type %s: revoked_count %s does not match %s revoked license(s) in genesis", lt.Id, lt.RevokedCount.String(), wantRevoked.String())
		}
		if !lt.IssuedCount.Equal(wantIssued) {
			return fmt.Errorf("license type %s: issued_count %s does not match %s license(s) in genesis (active+revoked)", lt.Id, lt.IssuedCount.String(), wantIssued.String())
		}
	}

	// Pass 4: the chain-wide id sequence must be set and must be past every
	// imported id — otherwise the next issuance would overwrite an existing
	// license. Kept last so the more specific errors above fire first.
	if gs.NextLicenseId < FirstLicenseID {
		return fmt.Errorf("next_license_id must be at least %d, got %d", FirstLicenseID, gs.NextLicenseId)
	}
	if gs.NextLicenseId <= maxID {
		return fmt.Errorf("next_license_id %d is not above the highest license id %d", gs.NextLicenseId, maxID)
	}

	// Pass 5: params and access grants.
	if err := gs.Params.Validate(); err != nil {
		return err
	}
	if err := accesstypes.ValidateGrants(gs.Grants); err != nil {
		return err
	}
	// Grants and the license types they scope to now live in one document, so
	// the reference can be checked here rather than only at import time.
	for i, g := range gs.Grants {
		if err := validateGrantScope(g, typeIDs); err != nil {
			return fmt.Errorf("grant %d: %w", i, err)
		}
	}

	// Pass 6: vote settings. Weighted license types must be declared above.
	if err := gs.VoteSettings.Validate(); err != nil {
		return fmt.Errorf("vote settings: %w", err)
	}
	for i, w := range gs.VoteSettings.Weights {
		if _, exists := typeIDs[w.LicenseTypeId]; !exists {
			return fmt.Errorf("vote settings: weight %d: %w", i, ErrLicenseTypeNotFound.Wrapf("license type %s is not declared in genesis", w.LicenseTypeId))
		}
	}

	// Pass 7: license holds. Each must be well formed and count exactly the
	// licenses carrying its key, and every held license must have its hold.
	if err := validateLicenseHolds(gs.LicenseHolds, typeIDs, heldByKey); err != nil {
		return err
	}

	return nil
}

// validateLicenseHolds checks the genesis holds against the license types and
// the per-key tally of held licenses. heldByKey is consumed.
func validateLicenseHolds(holds []LicenseHold, typeIDs map[string]struct{}, heldByKey map[holdKey]uint64) error {
	seen := make(map[holdKey]struct{}, len(holds))
	for i, h := range holds {
		key := holdKey{h.Holder, h.LicenseTypeId, h.HoldDay}
		if err := ValidateLicenseHold(h); err != nil {
			return fmt.Errorf("license hold %d: %w", i, err)
		}
		if _, exists := typeIDs[h.LicenseTypeId]; !exists {
			return fmt.Errorf("license hold %d: %w", i, ErrLicenseTypeNotFound.Wrapf("license type %s is not declared in genesis", h.LicenseTypeId))
		}
		if _, dup := seen[key]; dup {
			return fmt.Errorf("license hold %d: duplicate hold %s", i, HoldKeyString(h.Holder, h.LicenseTypeId, h.HoldDay))
		}
		seen[key] = struct{}{}
		if want := heldByKey[key]; h.Count != want {
			return fmt.Errorf("license hold %d: count %d does not match %d license(s) in genesis held under %s", i, h.Count, want, HoldKeyString(h.Holder, h.LicenseTypeId, h.HoldDay))
		}
		delete(heldByKey, key)
	}
	if len(heldByKey) > 0 {
		missing := make([]string, 0, len(heldByKey))
		for k, n := range heldByKey {
			missing = append(missing, fmt.Sprintf("%d license(s) held under %s", n, HoldKeyString(k.holder, k.typeID, k.day)))
		}
		sort.Strings(missing)
		return fmt.Errorf("licenses reference holds missing from genesis: %s", strings.Join(missing, "; "))
	}
	return nil
}

// ValidateLicenseHold checks one hold record on its own: a canonical holder,
// a license type, a hold day from 1 to MaxHoldDay, at least one license, and
// release fields that agree with released, a release time being no earlier
// than the start of the hold day.
func ValidateLicenseHold(h LicenseHold) error {
	if err := accesstypes.ValidateCanonicalAddress("holder", h.Holder); err != nil {
		return err
	}
	if h.LicenseTypeId == "" {
		return ErrEmptyLicenseTypeID
	}
	if h.HoldDay == 0 {
		return ErrInvalidHoldDate.Wrap("hold_day must be at least 1")
	}
	if h.HoldDay > MaxHoldDay {
		return ErrInvalidHoldDate.Wrapf("hold_day %d is after %d (%s)", h.HoldDay, MaxHoldDay, HoldDate(MaxHoldDay))
	}
	if h.Count == 0 {
		return ErrInvalidCount.Wrap("a hold covers at least one license")
	}
	if h.Released {
		if h.ReleasedHeight <= 0 {
			return fmt.Errorf("released hold has released_height %d, want at least 1", h.ReleasedHeight)
		}
		// A hold is released no earlier than its hold day (a release before
		// it is refused, and for a type with a hold period that day may be
		// after the issue). An unreleased hold may be dated in the future.
		// The day is widened before multiplying: in uint32 the product
		// overflows.
		if dayStart := int64(h.HoldDay) * SecondsPerDay; h.ReleasedUnixTime < dayStart {
			return fmt.Errorf("released hold has released_unix_time %d, before the start of its hold date %s (%d)", h.ReleasedUnixTime, HoldDate(h.HoldDay), dayStart)
		}
		if err := accesstypes.ValidateCanonicalAddress("released_by", h.ReleasedBy); err != nil {
			return err
		}
		return nil
	}
	if h.ReleasedHeight != 0 || h.ReleasedUnixTime != 0 || h.ReleasedBy != "" {
		return fmt.Errorf("unreleased hold carries release fields (height %d, unix time %d, by %q)", h.ReleasedHeight, h.ReleasedUnixTime, h.ReleasedBy)
	}
	return nil
}

// validateGrantScope checks a genesis grant against the module's action rules:
// module-wide actions carry no scope, and every other action must name a
// license type present in this genesis.
func validateGrantScope(g accesstypes.Grant, typeIDs map[string]struct{}) error {
	spec := Spec(nil)
	if !spec.HasAction(g.Action) {
		return fmt.Errorf("action %q is not part of this module's vocabulary", g.Action)
	}
	if spec.IsUnscoped(g.Action) {
		if g.Scope != "" {
			return fmt.Errorf("action %q is module-wide: scope must be empty, got %q", g.Action, g.Scope)
		}
		return nil
	}
	if g.Scope == "" {
		return fmt.Errorf("action %q must name a license type", g.Action)
	}
	if _, exists := typeIDs[g.Scope]; !exists {
		return fmt.Errorf("action %q references unknown license type %q", g.Action, g.Scope)
	}
	return nil
}

// validateNonNegativeCounter rejects nil or negative math.Int counters that
// would otherwise panic on later arithmetic.
func validateNonNegativeCounter(v math.Int, name string) error {
	if v.IsNil() {
		return fmt.Errorf("%s must be set", name)
	}
	if v.IsNegative() {
		return fmt.Errorf("%s must not be negative, got %s", name, v.String())
	}
	return nil
}
