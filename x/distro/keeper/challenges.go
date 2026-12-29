package keeper

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Challenges (D-45 to D-52, D-138, D-139, D-141, D-144, D-145). Anyone may
// challenge a date from when voting opens until it is finalized: VOTING,
// APPROVED or STALE. There is no limit on how many challenges a date or an
// account may have, and a challenge that was ruled on may be filed again.
//
//	OPEN --review--> UNDER_REVIEW --uphold--> UPHELD
//	                              --reject--> REJECTED
//	                              --close---> CLOSED
//
// A challenge takes challenges.bond from the challenger into the bond
// account, distro_bonds (D-226), and its date's open_challenge_count counts
// it while it is OPEN or
// UNDER_REVIEW. The finalize walk reads that count from the date it already
// holds, so a challenge holds back its date's finalization, and the dates
// after it, at no extra read. A ruling returns the bond from distro_bonds,
// less any slash, and takes the challenge off the count. No bond ever moves
// through the distro account, which only mints and pays rewards.

// moduleAddress returns a module account's address from the app's module
// account permission map: the distro account's or the bond account's.
// NewKeeper refuses to build without either entry, so it is never nil. It
// reads and writes nothing.
func (k Keeper) moduleAddress(name string) sdk.AccAddress {
	addr, _ := k.bonds.Account.GetModuleAddressAndPermissions(name)
	return addr
}

// checkSlashDestination fails with ErrSlashDestinationUnavailable when the
// app cannot send a slash where the settings say (D-139). It is checked when
// the settings change (UpdateParams), at genesis (InitGenesis), and again
// when a ruling slashes, and reads, in order:
//
//  1. the account stored at the bond account's address, distro_bonds, with
//     the account keeper's GetAccount, which never creates one. An account
//     stored there that is not a module account makes every destination
//     unavailable: the bank keeper would panic on it. InitGenesis turns such
//     an account into the bond account before it checks.
//  2. for BURN, the Burner permission of distro_bonds, which slashes are
//     burned from: on the stored module account when there is one, since
//     that is what the bank keeper's BurnCoins loads and panics without;
//     otherwise in the app's permission map, from which the bank keeper
//     creates the account on first use.
//  3. for COMMUNITY_POOL, that a community pool keeper was given; for
//     RECIPIENT, an address the bank module sends to.
func (k Keeper) checkSlashDestination(ctx context.Context, s types.Slashing) error {
	addr, perms := k.bonds.Account.GetModuleAddressAndPermissions(types.BondAccountName)
	stored := k.bonds.Account.GetAccount(ctx, addr)
	var macc sdk.ModuleAccountI
	if stored != nil {
		var ok bool
		if macc, ok = stored.(sdk.ModuleAccountI); !ok {
			return types.ErrSlashDestinationUnavailable.Wrapf("%s: the account stored at the %s module address %s is not a module account, so no slash can be sent from it",
				s.Destination, types.BondAccountName, addr)
		}
	}
	switch s.Destination {
	case types.SlashDestination_SLASH_DESTINATION_BURN:
		if macc != nil && !macc.HasPermission(authtypes.Burner) {
			return types.ErrSlashDestinationUnavailable.Wrapf("%s: the stored %s module account has no %s permission",
				s.Destination, types.BondAccountName, authtypes.Burner)
		}
		if macc == nil && !slices.Contains(perms, authtypes.Burner) {
			return types.ErrSlashDestinationUnavailable.Wrapf("%s: the app gives the %s module account no %s permission",
				s.Destination, types.BondAccountName, authtypes.Burner)
		}
	case types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL:
		if k.bonds.CommunityPool == nil {
			return types.ErrSlashDestinationUnavailable.Wrapf("%s: this chain has no community pool", s.Destination)
		}
	case types.SlashDestination_SLASH_DESTINATION_RECIPIENT:
		addr, err := sdk.AccAddressFromBech32(s.Recipient)
		if err != nil {
			return types.ErrSlashDestinationUnavailable.Wrapf("%s: recipient %q: %s", s.Destination, s.Recipient, err)
		}
		if k.bonds.Bank.BlockedAddr(addr) {
			return types.ErrSlashDestinationUnavailable.Wrapf("%s: the bank module does not send to %s", s.Destination, s.Recipient)
		}
	default:
		return types.ErrSlashDestinationUnavailable.Wrapf("%s is not a destination", s.Destination)
	}
	return nil
}

// bondSplit is the part of a ruled challenge's bond slashed,
// truncate(bond × fraction), and the rest, returned to the challenger.
func bondSplit(c types.Challenge, fraction sdkmath.LegacyDec) (slashed, returned sdk.Coin) {
	slashed = sdk.NewCoin(c.Bond.Denom, types.SlashAmount(c.Bond.Amount, fraction))
	return slashed, sdk.NewCoin(c.Bond.Denom, c.Bond.Amount.Sub(slashed.Amount))
}

// settleBond pays out a ruled challenge's bond from the bond account,
// distro_bonds: the slash to the slash destination in force now, and the
// rest back to the challenger (bondSplit). Every destination is paid
// straight from distro_bonds. The caller has checked the destination
// (checkSlashDestination) when the slash is above nothing; a slash of
// nothing sends nothing to the destination, so it is not checked.
func (k Keeper) settleBond(ctx context.Context, c types.Challenge, slashed, returned sdk.Coin, s types.Slashing) error {
	if slashed.IsPositive() {
		var err error
		coins := sdk.NewCoins(slashed)
		switch s.Destination {
		case types.SlashDestination_SLASH_DESTINATION_BURN:
			err = k.bonds.Bank.BurnCoins(ctx, types.BondAccountName, coins)
		case types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL:
			err = k.bonds.CommunityPool.FundCommunityPool(ctx, coins, k.moduleAddress(types.BondAccountName))
		case types.SlashDestination_SLASH_DESTINATION_RECIPIENT:
			err = k.bonds.Bank.SendCoinsFromModuleToAccount(ctx, types.BondAccountName, sdk.MustAccAddressFromBech32(s.Recipient), coins)
		}
		if err != nil {
			return err
		}
	}
	if returned.IsPositive() {
		return k.bonds.Bank.SendCoinsFromModuleToAccount(ctx, types.BondAccountName,
			sdk.MustAccAddressFromBech32(c.Challenger), sdk.NewCoins(returned))
	}
	return nil
}

// applyMinRemaining makes sure at least minRemaining is left of a date's
// challenge period from now (D-50 to D-52). On an APPROVED date the end
// moves to now + minRemaining if that is later. On a VOTING or STALE date,
// whose end is set at approval, the minimum moves to now + minRemaining if
// that is later, and approval applies it. On a STALE date that was approved
// only the minimum moves too, as the Technical reference words it: the
// stored end is left as it was until a reset clears both, so the minimum
// may then be after the end (genesis compares them only on a date APPROVED
// or later). A time left already at least
// minRemaining changes nothing, so repeated rulings do not add up. It writes
// the date and emits EventChallengePeriodExtended only when something
// moved.
func (k Keeper) applyMinRemaining(ctx context.Context, d *types.Distribution, minRemaining time.Duration,
	cause, challengeID, signer string,
) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	least := sdkCtx.BlockTime().UTC().Add(minRemaining)
	endAttr := ""
	switch {
	case d.Status == types.StatusApproved:
		// Also guards the dereference below.
		if err := requireChallengePeriodEnd(*d); err != nil {
			return err
		}
		if !d.ChallengePeriodEndTime.Before(least) {
			return nil
		}
		d.ChallengePeriodEndTime = types.TimeRef(least)
		endAttr = formatTime(least)
	case types.IsChallengeable(d.Status):
		if d.MinChallengePeriodEndTime != nil && !d.MinChallengePeriodEndTime.Before(least) {
			return nil
		}
		d.MinChallengePeriodEndTime = types.TimeRef(least)
	default:
		return nil
	}
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(challengePeriodExtendedEvent(*d, cause, challengeID, signer, minRemaining, endAttr))
	return nil
}

// requireChallengePeriodEnd fails with ErrRecordMismatch for an APPROVED
// date with no challenge_period_end_time: approval sets the end, so one
// without it is a mismatch between records, refused rather than set.
func requireChallengePeriodEnd(d types.Distribution) error {
	if d.Status == types.StatusApproved && d.ChallengePeriodEndTime == nil {
		return types.ErrRecordMismatch.Wrapf("distribution %s: APPROVED with no challenge_period_end_time",
			distributionKeyString(collections.Join(d.DistributionType, d.Day)))
	}
	return nil
}

// challengePeriodExtendedEvent is EventChallengePeriodExtended for d after
// its times moved: the cause, the challenge (empty for none), the signer,
// the hold applied, challenge_period_end as given (empty when it did not
// move) and d's min_challenge_period_end_time (empty when unset). A ruling,
// a close and a resume all emit it through this one builder.
func challengePeriodExtendedEvent(d types.Distribution, cause, challengeID, signer string, minRemaining time.Duration, endAttr string) sdk.Event {
	minAttr := formatOptionalTime(d.MinChallengePeriodEndTime)
	return sdk.NewEvent(types.EventTypeChallengePeriodExtended, append(distributionAttrs(d),
		sdk.NewAttribute(types.AttributeKeyCause, cause),
		sdk.NewAttribute(types.AttributeKeyChallengeID, challengeID),
		sdk.NewAttribute(types.AttributeKeySigner, signer),
		sdk.NewAttribute(types.AttributeKeyMinRemaining, minRemaining.String()),
		sdk.NewAttribute(types.AttributeKeyChallengePeriodEnd, endAttr),
		sdk.NewAttribute(types.AttributeKeyMinChallengePeriodEnd, minAttr))...)
}

// supportWeights is one supporter's weight in each enabled voter group now.
// Support stores no weights (D-223): the queries work them out when asked.
type supportWeights struct {
	license sdkmath.LegacyDec
	power   int64
	stake   sdkmath.Int
	trusted bool
}

// newSupportWeights is the weight reader for one query's supporters. For the
// stakeholder group it reads only the validators of each supporter's own
// delegations (lookupValidators), not every bonded validator as a tally
// does, and keeps each validator it read for the next supporter.
func (k Keeper) newSupportWeights() *blockWeights {
	b := newBlockWeights(k)
	if sk := k.stakingKeeper; sk != nil && b.groups.Stakeholder.Enabled {
		b.validatorCodec = sk.ValidatorAddressCodec()
		b.validators = map[string]*bondedValidator{}
		b.lookupValidators = true
	}
	return b
}

// supporterWeights reads a supporter's weight in each enabled voter group,
// as a tally in this block would (D-22 to D-24, D-154, D-122): the capped
// license weight, the last validator power, the stake delegated to bonded
// validators (each delegation's tokens truncated), and trusted membership.
// A disabled group's weight is not read and is zero.
func (k Keeper) supporterWeights(ctx context.Context, b *blockWeights, supporter string) (supportWeights, error) {
	s := supportWeights{license: sdkmath.LegacyZeroDec(), stake: sdkmath.ZeroInt()}
	w, err := b.weights(ctx, supporter)
	if err != nil {
		return s, err
	}
	s.license, s.power = w.license, w.power
	for _, d := range w.delegations {
		s.stake = s.stake.Add(d.tokens)
	}
	if b.groups.TrustedOperator.Enabled {
		if s.trusted, err = k.TrustedOperators.Has(ctx, supporter); err != nil {
			return s, err
		}
	}
	return s, nil
}

// challengeSupportTotals is the weight a challenge's supporters have now in
// each voter group, as ChallengeSupport gives it.
type challengeSupportTotals struct {
	// supporters counts the supporters with weight in an enabled group.
	supporters uint32
	license    sdkmath.LegacyDec
	power      sdkmath.Int
	stake      sdkmath.Int
	trusted    sdkmath.Int
}

// supportTotals sums the weight each of a challenge's supporters has now in
// each enabled voter group (supporterWeights, D-223), reading each
// supporter's weight once. Weights are read from current state, so stake or
// a license that moved from one supporter to another counts once, for the
// account that holds it now. A supporter with no weight in any enabled group
// adds nothing and is not counted. A disabled group's total is 0.
func (k Keeper) supportTotals(ctx context.Context, challengeID uint64) (challengeSupportTotals, error) {
	t := challengeSupportTotals{license: sdkmath.LegacyZeroDec(), power: sdkmath.ZeroInt(), stake: sdkmath.ZeroInt(), trusted: sdkmath.ZeroInt()}
	b := k.newSupportWeights()
	err := k.ChallengeSupporters.Walk(ctx, collections.NewPrefixedPairRange[uint64, string](challengeID),
		func(key collections.Pair[uint64, string], _ types.ChallengeSupporter) (bool, error) {
			w, err := k.supporterWeights(ctx, b, key.K2())
			if err != nil {
				return true, err
			}
			if !w.license.IsPositive() && w.power <= 0 && !w.stake.IsPositive() && !w.trusted {
				return false, nil
			}
			t.supporters++
			t.license = t.license.Add(w.license)
			t.power = t.power.Add(sdkmath.NewInt(w.power))
			t.stake = t.stake.Add(w.stake)
			if w.trusted {
				t.trusted = t.trusted.AddRaw(1)
			}
			return false, nil
		})
	return t, err
}

// getChallenge reads a challenge, failing with ErrChallengeNotFound.
func (k Keeper) getChallenge(ctx context.Context, id uint64) (types.Challenge, error) {
	c, err := k.Challenges.Get(ctx, id)
	if errors.Is(err, collections.ErrNotFound) {
		return c, types.ErrChallengeNotFound.Wrapf("challenge %d", id)
	}
	return c, err
}

// getDistribution reads a distribution, failing with
// ErrUnknownDistributionType or ErrDistributionNotFound.
func (k Keeper) getDistribution(ctx context.Context, typ string, day uint32) (types.Distribution, error) {
	d, err := k.Distributions.Get(ctx, collections.Join(typ, day))
	if errors.Is(err, collections.ErrNotFound) {
		if !k.defs.Has(typ) {
			return d, types.ErrUnknownDistributionType.Wrapf("distribution type %q", typ)
		}
		return d, types.ErrDistributionNotFound.Wrapf("%s %s", typ, types.DateFromDay(day))
	}
	return d, err
}

// setChallenge writes a challenge and its index entry.
func (k Keeper) setChallenge(ctx context.Context, c types.Challenge) error {
	if err := k.Challenges.Set(ctx, c.Id, c); err != nil {
		return err
	}
	return k.ChallengesByDistribution.Set(ctx, collections.Join3(c.DistributionType, c.Day, c.Id))
}

// challengeAttrs are the attributes every challenge event carries.
func challengeAttrs(c types.Challenge) []sdk.Attribute {
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyChallengeID, strconv.FormatUint(c.Id, 10)),
		sdk.NewAttribute(types.AttributeKeyDistributionType, c.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDate, types.DateFromDay(c.Day)),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(c.Round), 10)),
	}
}
