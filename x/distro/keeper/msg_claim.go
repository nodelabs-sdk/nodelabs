package keeper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Claims (Technical reference 7.8; D-65 to D-70, D-75, D-77, D-78, D-179 to
// D-181).
//
// A claim message carries up to limits.max_claims_per_msg items, each one
// leaf of a FINALIZED or CLOSED distribution's rewards subtree with its
// proof. A claim pays every reward it names or fails (D-180): an invalid
// item always fails the message; a reward already paid or ineligible fails
// it too, unless the sender chose to skip such rewards (skip_already_paid,
// skip_ineligible), in which case it is skipped: not paid, not counted, no
// event. A message whose every item is skipped succeeds, pays nothing and
// writes nothing. The response gives every item's result (D-181).
//
// The handler groups the work so that each distribution, its round record,
// its type's state, each claim chunk and each recipient's hold is read once,
// and each chunk and distribution written at most once, whatever the number
// of items. The result is exactly what processing the items one by one would
// give. All checks run before any write, so a message that fails writes
// nothing. Groups are taken in a fixed order, sorted by (type, date, index)
// and by recipient bytes, never in map order, and the network's claim check
// runs in the message's order, so every node does the same reads and charges
// the same gas.
//
// The work of a message is bounded by its size: an item's proof has at most
// limits.max_proof_depth aunts of 32 bytes, all carried in the transaction,
// and verifying it hashes one 288-byte leaf and one 65-byte node per aunt.
// The store work is at most 3 reads per distribution named (the
// distribution, its round record, its type's state the first time), one
// read per chunk named, one hold read per recipient, and a fixed number of
// reads for the message (emission settings, module totals, the module
// account, the supply when supply.check is on) and the schedule's answers
// (at most three), so at most 5 × items + 4 reads and 2 × items + 3 writes,
// plus whatever the network's claim check reads, once per item. No algorithm
// version record is read: a claim builds its leaves in the tree format
// version stored with the approved summary (D-173), with the reward type
// definitions of the algorithm version stored with it (FB-6), which the
// running code holds.

// ClaimErrorItems is how many rewards a failed claim's error text names, in
// the message's order (Technical reference 7.8, Proposed).
const ClaimErrorItems = 10

// claimEntry is one item while the message is processed.
type claimEntry struct {
	pos   int
	item  *types.ClaimItem
	leaf  types.ClaimLeaf
	group *claimDistGroup
	// alreadyPaid is set when the item's bit is set or its distribution is
	// CLOSED (D-67, D-180).
	alreadyPaid bool
	// reasons are why the reward is ineligible, in the order checked:
	// claim.wallet_hold, claim.date_paused, then the network's (D-181).
	reasons []string
	// pay is set when the message pays the item.
	pay bool
}

// claimChunkGroup is one claim chunk and the entries whose bits are in it.
type claimChunkGroup struct {
	key     collections.Triple[string, uint32, uint64]
	chunk   types.ClaimChunk
	entries []*claimEntry
}

// claimDistGroup is one distribution and its entries, sorted by index.
type claimDistGroup struct {
	key     collections.Pair[string, uint32]
	d       types.Distribution
	root    merkle.Word
	paused  bool
	entries []*claimEntry
	chunks  []*claimChunkGroup
	total   *big.Int // the paid entries' amounts
	paid    uint64   // the number of paid entries
	closes  bool
}

// Claim pays the message's leaves (D-65, D-67, D-68, D-69, D-77, D-179 to
// D-181), in the order of "Processing a claim message" (Technical reference
// 7.8):
//
//  1. each item on its own, reading nothing (CheckClaimItem): 1 to
//     limits.max_claims_per_msg items (ErrTooManyClaims), field shapes,
//     distribution type defined (ErrUnknownDistributionType), proof at
//     most limits.max_proof_depth aunts (ErrInvalidProof); and no two items
//     for the same leaf (ErrDuplicateClaim);
//  2. every item valid, reading state once per group; any failure fails the
//     message whatever the skip flags (D-180). Once per distribution
//     (claimDistribution): it exists, is FINALIZED or CLOSED
//     (ErrDistributionNotFinalized); it and its current round record match
//     their keys and its round (ErrRecordMismatch); it pays in the chain's
//     denomination (ErrRewardDenomMismatch); its roots join to the approved
//     root (ErrApprovedRootMismatch); the tree format version stored with
//     its approved summary is supported (ErrUnsupportedFormatVersion); the
//     running code defines the algorithm version stored with its approved
//     summary (ErrUnsupportedAlgorithmVersion, FB-6), never the version
//     active for the date now; every index is below R (ErrIndexOutOfRange);
//     and each item against that version (ClaimLeaf.Build): its reward type
//     in the version's list (ErrUnknownRewardType), its attributes one per
//     field, each in its one text form, "" only for an optional field
//     (ErrInvalidAttributes). Then each item's proof against its
//     distribution's rewards root with total R (ErrInvalidProof), a CLOSED
//     distribution's included; and each recipient one the bank sends to
//     (ErrInvalidAddress);
//  3. already paid, by claim chunk (claimChunks): every item of a CLOSED
//     distribution, whose chunk is not read since it may be pruned; else an
//     item whose bit is set, the chunk's key fields matching
//     (ErrRecordMismatch);
//  4. the eligibility of every other item, collecting every reason: its
//     recipient on hold (claim.wallet_hold, one read per recipient), its date
//     paused (claim.date_paused, the type's state read in step 2), and the
//     network's claim check (claimCheckReasons), once per item, in message
//     order, even for an item already ineligible;
//  5. the sender's choice: any ineligible and skip_ineligible false fails
//     with ErrRewardsIneligible; otherwise any already paid and
//     skip_already_paid false fails with ErrRewardsAlreadyPaid; every other
//     item already paid or ineligible is skipped;
//  6. the totals of the items being paid only: once per distribution,
//     amount_claimed plus its paid total within summary.reward_total
//     (ErrClaimExceedsTotal; after finalization the limit rules are not
//     asked, D-148); once per message, when it pays anything, the minted
//     total within the finalized total and the schedule, the supply within
//     supply.base and the schedule when supply.check is on
//     (checkMintLimits), the module's mint within the supply cap
//     (ErrSupplyCapExceeded), and the stored module account can mint
//     (checkMinter);
//  7. the writes, once per group: each chunk with a bit set, each
//     distribution with a paid item (closing it when leaves_claimed reaches
//     R, D-67), the module totals, one mint, one transfer per recipient; one
//     EventRewardClaimed per paid item, in message order, then
//     EventDistributionClosed for each date closed.
//
// Status is checked before the record and denomination checks, which the
// reference's per-item list puts first: a date not finalized has no
// approved summary or round to compare, and its error must say so.
func (ms msgServer) Claim(ctx context.Context, msg *types.MsgClaim) (*types.MsgClaimResponse, error) {
	k := ms.k
	if err := types.ValidateAddress("claimer", msg.Claimer); err != nil {
		return nil, err
	}
	limits := k.config.Limits
	if len(msg.Items) == 0 {
		return nil, types.ErrTooManyClaims.Wrap("a claim needs at least one item")
	}
	if len(msg.Items) > int(limits.MaxClaimsPerMsg) {
		return nil, types.ErrTooManyClaims.Wrapf("%d items, more than %d", len(msg.Items), limits.MaxClaimsPerMsg)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// 1. Each item on its own.
	entries := make([]*claimEntry, len(msg.Items))
	type leafKey struct {
		typ   string
		day   uint32
		index uint64
	}
	seen := make(map[leafKey]int, len(msg.Items))
	for i := range msg.Items {
		it := &msg.Items[i]
		leaf, err := types.CheckClaimItem(i, it, k.defs, limits.MaxProofDepth)
		if err != nil {
			return nil, err
		}
		lk := leafKey{it.DistributionType, leaf.Day, it.Index}
		if j, dup := seen[lk]; dup {
			return nil, types.ErrDuplicateClaim.Wrapf("items %d and %d both claim %s %s index %d", j, i, it.DistributionType, it.Day, it.Index)
		}
		seen[lk] = i
		entries[i] = &claimEntry{pos: i, item: it, leaf: leaf}
	}

	// 2. Validity. By distribution, in (type, date, index) order.
	sorted := slices.Clone(entries)
	sort.Slice(sorted, func(a, b int) bool {
		x, y := sorted[a], sorted[b]
		if x.item.DistributionType != y.item.DistributionType {
			return x.item.DistributionType < y.item.DistributionType
		}
		if x.leaf.Day != y.leaf.Day {
			return x.leaf.Day < y.leaf.Day
		}
		return x.item.Index < y.item.Index
	})
	var groups []*claimDistGroup
	for _, e := range sorted {
		if n := len(groups); n > 0 && groups[n-1].key.K1() == e.item.DistributionType && groups[n-1].key.K2() == e.leaf.Day {
			e.group = groups[n-1]
			groups[n-1].entries = append(groups[n-1].entries, e)
			continue
		}
		e.group = &claimDistGroup{key: collections.Join(e.item.DistributionType, e.leaf.Day), entries: []*claimEntry{e}, total: new(big.Int)}
		groups = append(groups, e.group)
	}
	states := map[string]*types.DistributionTypeState{}
	for _, g := range groups {
		if err := k.claimDistribution(ctx, g, states); err != nil {
			return nil, err
		}
	}
	// Every item's proof, those that end up skipped included, so a claim
	// from a wrong tree always fails.
	for _, g := range groups {
		for _, e := range g.entries {
			err := merkle.VerifyRewardProof(g.root, g.d.Summary.RewardCount, e.leaf.Leaf, e.leaf.Aunts)
			switch {
			case errors.Is(err, merkle.ErrIndexOutOfRange):
				return nil, types.ErrIndexOutOfRange.Wrapf("item %d: %s", e.pos, err)
			case err != nil:
				return nil, types.ErrInvalidProof.Wrapf("item %d: %s", e.pos, err)
			}
		}
	}
	// Each recipient, in address-byte order: one the bank sends to.
	sums := map[string]*big.Int{}
	var recipients []sdk.AccAddress
	for _, e := range entries {
		key := string(e.leaf.Recipient)
		if sums[key] == nil {
			sums[key] = new(big.Int)
			recipients = append(recipients, e.leaf.Recipient)
		}
	}
	slices.SortFunc(recipients, func(a, b sdk.AccAddress) int { return bytes.Compare(a, b) })
	for _, r := range recipients {
		if k.bonds.Bank.BlockedAddr(r) {
			return nil, types.ErrInvalidAddress.Wrapf("the bank module does not send to recipient %s", r)
		}
	}

	// 3. Already paid, by claim chunk.
	for _, g := range groups {
		if err := k.claimChunks(ctx, g); err != nil {
			return nil, err
		}
	}

	// 4. Eligibility of the items not already paid: wallet holds once per
	// recipient, in address order; the pause once per distribution, read in
	// step 2; the network's check once per item, in message order.
	held := map[string]bool{}
	for _, r := range recipients {
		need := false
		for _, e := range entries {
			if !e.alreadyPaid && bytes.Equal(e.leaf.Recipient, r) {
				need = true
				break
			}
		}
		if !need {
			continue
		}
		_, h, err := k.walletHold(ctx, r)
		if err != nil {
			return nil, err
		}
		held[string(r)] = h
	}
	for _, e := range entries {
		if e.alreadyPaid {
			continue
		}
		if held[string(e.leaf.Recipient)] {
			e.reasons = append(e.reasons, types.ReasonWalletHold)
		}
		if e.group.paused {
			e.reasons = append(e.reasons, types.ReasonDatePaused)
		}
		rs, err := k.claimCheckReasons(sdkCtx, e)
		if err != nil {
			return nil, err
		}
		e.reasons = append(e.reasons, rs...)
	}

	// 5. The sender's choice (D-180).
	var ineligible, alreadyPaid []*claimEntry
	for _, e := range entries {
		switch {
		case e.alreadyPaid:
			alreadyPaid = append(alreadyPaid, e)
		case len(e.reasons) > 0:
			ineligible = append(ineligible, e)
		default:
			e.pay = true
		}
	}
	if len(ineligible) > 0 && !msg.SkipIneligible {
		return nil, types.ErrRewardsIneligible.Wrap(claimFailureText(ineligible, "cannot be paid now", true))
	}
	if len(alreadyPaid) > 0 && !msg.SkipAlreadyPaid {
		return nil, types.ErrRewardsAlreadyPaid.Wrap(claimFailureText(alreadyPaid, "already paid", false))
	}

	// 6. The totals of the items being paid: each distribution's, then the
	// message's against the finalized total, the schedule, the supply and
	// the supply cap, and the minter. A message that pays nothing mints
	// nothing, so it is not checked.
	for _, g := range groups {
		for _, e := range g.entries {
			if !e.pay {
				continue
			}
			g.total.Add(g.total, e.leaf.Leaf.Amount)
			g.paid++
			sums[string(e.leaf.Recipient)].Add(sums[string(e.leaf.Recipient)], e.leaf.Leaf.Amount)
		}
		if g.paid == 0 {
			continue
		}
		claimed := new(big.Int)
		if !g.d.AmountClaimed.IsNil() {
			claimed.Set(g.d.AmountClaimed.BigInt())
		}
		after := claimed.Add(claimed, g.total)
		total := g.d.Summary.RewardTotal
		if total.IsNil() || after.Cmp(total.BigInt()) > 0 {
			return nil, types.ErrClaimExceedsTotal.Wrapf("%s: amount_claimed would be %s, the summary's total is %s",
				claimWhere(g.key), after, total)
		}
	}
	msgTotal := new(big.Int)
	for _, g := range groups {
		msgTotal.Add(msgTotal, g.total)
	}
	var totals types.ModuleTotals
	minted := new(big.Int)
	if msgTotal.Sign() > 0 {
		var err error
		if totals, err = k.GetModuleTotals(ctx); err != nil {
			return nil, err
		}
		minted.Add(totals.MintedTotal.BigInt(), msgTotal)
		if minted.BitLen() > 256 {
			return nil, types.ErrSupplyCapExceeded.Wrap("the module's minted total would exceed 2^256 - 1")
		}
		if err := k.checkMintLimits(ctx, totals, msgTotal, minted); err != nil {
			return nil, err
		}
		es, err := k.GetEmissionSettings(ctx)
		if err != nil {
			return nil, err
		}
		if es.SupplyCap != nil && !es.SupplyCap.IsNil() {
			need := new(big.Int).Add(es.EmittedBefore.BigInt(), minted)
			if need.Cmp(es.SupplyCap.BigInt()) > 0 {
				return nil, types.ErrSupplyCapExceeded.Wrapf("emitted_before + minted_total would be %s, above supply_cap %s", need, es.SupplyCap)
			}
		}
		if err := k.checkMinter(ctx); err != nil {
			return nil, err
		}
	}

	// 7. Writes, once per group, only for the items being paid.
	now := sdkCtx.BlockTime().UTC()
	var closedTypes []string
	for _, g := range groups {
		if g.paid == 0 {
			continue // nothing changes
		}
		for _, c := range g.chunks {
			changed := false
			for _, e := range c.entries {
				if !e.pay {
					continue
				}
				_, byteIdx, mask := types.ChunkOf(e.item.Index)
				c.chunk.Bits[byteIdx] |= mask
				changed = true
			}
			if !changed {
				continue
			}
			if err := k.ClaimChunks.Set(ctx, c.key, c.chunk); err != nil {
				return nil, err
			}
		}
		g.d.LeavesClaimed += g.paid
		claimed := math.ZeroInt()
		if !g.d.AmountClaimed.IsNil() {
			claimed = g.d.AmountClaimed
		}
		g.d.AmountClaimed = claimed.Add(math.NewIntFromBigInt(g.total))
		if g.d.LeavesClaimed == g.d.Summary.RewardCount {
			g.closes = true
			g.d.Status = types.StatusClosed
			g.d.ClosedHeight = sdkCtx.BlockHeight()
			g.d.ClosedTime = now
			if err := k.ClosedDaysToPrune.Set(ctx, g.key); err != nil {
				return nil, err
			}
			states[g.key.K1()].ClosedDaysToPrune++
			// Groups are sorted by type, so a type is appended once.
			if n := len(closedTypes); n == 0 || closedTypes[n-1] != g.key.K1() {
				closedTypes = append(closedTypes, g.key.K1())
			}
		}
		if err := k.Distributions.Set(ctx, g.key, g.d); err != nil {
			return nil, err
		}
	}
	// The type states of the types with a date closed, once each, in type
	// order.
	for _, typ := range closedTypes {
		if err := k.DistributionTypeStates.Set(ctx, typ, *states[typ]); err != nil {
			return nil, err
		}
	}
	if msgTotal.Sign() > 0 {
		totals.MintedTotal = math.NewIntFromBigInt(minted)
		if err := k.ModuleTotals.Set(ctx, totals); err != nil {
			return nil, err
		}
		denom := k.config.RewardDenom
		if err := k.bonds.Bank.MintCoins(ctx, types.ModuleName, sdk.NewCoins(sdk.NewCoin(denom, math.NewIntFromBigInt(msgTotal)))); err != nil {
			return nil, err
		}
		for _, r := range recipients {
			amt := sums[string(r)]
			if amt.Sign() == 0 {
				continue
			}
			if err := k.bonds.Bank.SendCoinsFromModuleToAccount(ctx, types.ModuleName, r, sdk.NewCoins(sdk.NewCoin(denom, math.NewIntFromBigInt(amt)))); err != nil {
				return nil, err
			}
		}
	}

	resp := &types.MsgClaimResponse{
		Results:    make([]types.RewardClaimResult, 0, len(entries)),
		AmountPaid: sdk.NewCoin(k.config.RewardDenom, math.NewIntFromBigInt(msgTotal)),
	}
	for _, e := range entries {
		r := types.RewardClaimResult{
			DistributionType: e.item.DistributionType, Day: e.item.Day, Index: e.item.Index,
			Recipient: e.item.Recipient, RewardType: e.item.RewardType, Amount: e.item.Amount,
		}
		switch {
		case e.pay:
			r.Result = types.ClaimResult_CLAIM_RESULT_PAID
		case e.alreadyPaid:
			r.Result = types.ClaimResult_CLAIM_RESULT_ALREADY_PAID
		default:
			r.Result = types.ClaimResult_CLAIM_RESULT_INELIGIBLE
			r.Reasons = append([]string(nil), e.reasons...)
		}
		resp.Results = append(resp.Results, r)
		if !e.pay {
			continue
		}
		g := e.group
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeRewardClaimed, append(distributionAttrs(g.d),
			sdk.NewAttribute(types.AttributeKeyIndex, strconv.FormatUint(e.item.Index, 10)),
			sdk.NewAttribute(types.AttributeKeyRecipient, e.item.Recipient),
			sdk.NewAttribute(types.AttributeKeyRewardType, e.item.RewardType),
			sdk.NewAttribute(types.AttributeKeyAmount, e.item.Amount.String()),
			sdk.NewAttribute(types.AttributeKeyDenom, k.config.RewardDenom),
			sdk.NewAttribute(types.AttributeKeyClaimer, msg.Claimer))...))
	}
	for _, g := range groups {
		if g.closes {
			sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionClosed, append(distributionAttrs(g.d),
				sdk.NewAttribute(types.AttributeKeyRewardCount, strconv.FormatUint(g.d.Summary.RewardCount, 10)),
				sdk.NewAttribute(types.AttributeKeyLeavesClaimed, strconv.FormatUint(g.d.LeavesClaimed, 10)),
				sdk.NewAttribute(types.AttributeKeyAmountClaimed, g.d.AmountClaimed.String()))...))
		}
	}
	return resp, nil
}

// claimFailureText is a failed claim's error text (Technical reference 7.8):
// how many rewards stopped the message and what, then the first
// ClaimErrorItems of them in the message's order, each with its type, date,
// index and, when withReasons, its reasons. stopped is in message order.
func claimFailureText(stopped []*claimEntry, what string, withReasons bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d of the message's rewards %s", len(stopped), what)
	for i, e := range stopped {
		if i == ClaimErrorItems {
			fmt.Fprintf(&b, "; and %d more", len(stopped)-ClaimErrorItems)
			break
		}
		sep := "; "
		if i == 0 {
			sep = ": "
		}
		fmt.Fprintf(&b, "%s%s %s index %d", sep, e.item.DistributionType, types.DateFromDay(e.leaf.Day), e.item.Index)
		if withReasons {
			fmt.Fprintf(&b, " (%s)", strings.Join(e.reasons, ", "))
		}
	}
	return b.String()
}

// claimCheckReasons runs the network's claim check on one valid reward that
// is not already paid (D-179), and returns its reasons as given; none
// without a claim check. It runs on a copy of state that is never written
// back (CacheContext), so nothing it writes is kept and no event it emits is
// kept either; the gas meter is the block's, so the gas it uses counts. An
// error from it fails the whole message, whatever the skip flags; a panic
// is not caught.
func (k Keeper) claimCheckReasons(ctx sdk.Context, e *claimEntry) ([]string, error) {
	if k.claimCheck == nil {
		return nil, nil
	}
	cache, _ := ctx.CacheContext()
	reward := types.ClaimReward{
		DistributionType: e.item.DistributionType,
		Day:              e.leaf.Day,
		AlgorithmVersion: e.group.d.Summary.AlgorithmVersion,
		RewardType:       e.item.RewardType,
		Recipient:        append(sdk.AccAddress(nil), e.leaf.Recipient...),
		Amount:           e.item.Amount,
		Attributes:       types.AttributeMap(e.leaf.RewardType, e.item.Attributes),
	}
	reasons, err := k.claimCheck.CheckClaim(cache, reward)
	if err != nil {
		return nil, fmt.Errorf("item %d: the network's claim check failed: %w", e.pos, err)
	}
	return append([]string(nil), reasons...), nil
}

// checkMintLimits makes a paying claim's checks against what the module may
// mint (D-164, D-166), with t the message's total and minted the minted
// total after it. With Y the day before the block's UTC date:
//
//   - minted is within the finalized total, every FINALIZED or CLOSED
//     date's reward_total (ErrMintExceedsFinalized);
//   - minted is within the schedule's emission from the earliest type's
//     start date through Y (scheduleSince, ErrMintExceedsSchedule);
//   - when supply.check is on, the reward coin's supply plus t is within
//     supply.base plus the schedule's total through Y
//     (ErrSupplyExceedsSchedule).
//
// A schedule the rules cannot answer fails the claim with the
// *types.LimitError wrapping ErrLimitUnavailable, as limits do.
func (k Keeper) checkMintLimits(ctx context.Context, totals types.ModuleTotals, t, minted *big.Int) error {
	finalized := new(big.Int)
	if !totals.FinalizedTotal.IsNil() {
		finalized = totals.FinalizedTotal.BigInt()
	}
	if minted.Cmp(finalized) > 0 {
		return types.ErrMintExceedsFinalized.Wrapf("minted_total would be %s, the finalized total is %s", minted, finalized)
	}
	y := lastEndedDay(ctx)
	if y > int64(^uint32(0)) {
		y = int64(^uint32(0))
	}
	scheduled := math.ZeroInt()
	if start, ok := k.defs.EarliestStartDay(); ok && y >= int64(start) {
		s, err := k.scheduleSince(ctx, start, uint32(y))
		if err != nil {
			return err
		}
		scheduled = s
	}
	if minted.Cmp(scheduled.BigInt()) > 0 {
		return types.ErrMintExceedsSchedule.Wrapf("minted_total would be %s, the schedule's emission through %s is %s",
			minted, dateOrNone(y), scheduled)
	}
	sc := k.config.Supply
	if !sc.Check {
		return nil
	}
	through := math.ZeroInt()
	if y >= 0 {
		s, err := k.readSchedule(ctx, uint32(y), true)
		if err != nil {
			return err
		}
		through = s
	}
	limit := new(big.Int).Add(sc.Base.BigInt(), through.BigInt())
	supply := k.bonds.Bank.GetSupply(ctx, k.config.RewardDenom).Amount
	after := new(big.Int).Set(t)
	if !supply.IsNil() {
		after.Add(after, supply.BigInt())
	}
	if after.Cmp(limit) > 0 {
		return types.ErrSupplyExceedsSchedule.Wrapf("the supply would be %s, supply.base plus the schedule's total through %s is %s",
			after, dateOrNone(y), limit)
	}
	return nil
}

// dateOrNone formats a day that may be before the epoch.
func dateOrNone(day int64) string {
	if day < 0 {
		return "(before 1970-01-01)"
	}
	return types.DateFromDay(uint32(day))
}

// claimDistribution makes a distribution group's validity checks (step 2),
// reading the distribution, its current round record and its type's state
// the first time the type is seen (states), notes whether its date is
// paused, and builds each entry's leaf under the algorithm version stored
// with the approved summary.
func (k Keeper) claimDistribution(ctx context.Context, g *claimDistGroup, states map[string]*types.DistributionTypeState) error {
	typ, day := g.key.K1(), g.key.K2()
	where := claimWhere(g.key)
	d, err := k.getDistribution(ctx, typ, day)
	if err != nil {
		return err
	}
	if f := distributionKeyMismatch(g.key, d); f != "" {
		return types.ErrRecordMismatch.Wrapf("%s: the distribution record's %s differ from its key", where, f)
	}
	switch d.Status {
	case types.StatusFinalized, types.StatusClosed:
	default:
		return types.ErrDistributionNotFinalized.Wrapf("%s is %s", where, d.Status)
	}
	s := states[typ]
	if s == nil {
		st, err := k.DistributionTypeStates.Get(ctx, typ)
		if err != nil {
			return err
		}
		s = &st
		states[typ] = s
	}
	g.paused = types.IsPaused(*s, day)
	round, fault, err := k.roundRecord(ctx, d)
	if err != nil {
		return err
	}
	if fault != "" {
		return types.ErrRecordMismatch.Wrapf("%s: the record of its current round %d: %s", where, d.Round, fault)
	}
	if d.Summary.RewardDenom != k.config.RewardDenom {
		return types.ErrRewardDenomMismatch.Wrapf("%s pays in %q, the chain's reward denomination is %q", where, d.Summary.RewardDenom, k.config.RewardDenom)
	}
	summaryRoot, err1 := merkle.WordFromBytes(d.SummaryRoot)
	rewardsRoot, err2 := merkle.WordFromBytes(d.RewardsRoot)
	if err1 != nil || err2 != nil || !bytes.Equal(merkle.Join(summaryRoot, rewardsRoot).Bytes(), round.ApprovedRoot) {
		return types.ErrApprovedRootMismatch.Wrapf("%s: its summary and rewards roots do not join to round %d's approved root", where, d.Round)
	}
	if v := d.Summary.TreeFormatVersion; !merkle.IsSupportedFormat(v) {
		return types.ErrUnsupportedFormatVersion.Wrapf("%s: its approved summary's tree format version %d is not supported by the running code", where, v)
	}
	// The definitions are those of the version stored with the approved
	// summary, never of the version active for the date now (FB-6).
	version := d.Summary.AlgorithmVersion
	if !k.defs.HasVersion(version) {
		return types.ErrUnsupportedAlgorithmVersion.Wrapf("%s: the running code does not define algorithm version %d, its approved summary's", where, version)
	}
	r := d.Summary.RewardCount
	for _, e := range g.entries {
		if e.item.Index >= r {
			return types.ErrIndexOutOfRange.Wrapf("item %d: index %d, %s has %d reward leaves", e.pos, e.item.Index, where, r)
		}
	}
	chainID := sdk.UnwrapSDKContext(ctx).ChainID()
	for _, e := range g.entries {
		if err := e.leaf.Build(e.pos, e.item, k.defs, version, chainID); err != nil {
			return err
		}
	}
	g.d = d
	g.root = rewardsRoot
	return nil
}

// claimChunks finds a distribution group's items already paid (step 3).
// Every item of a CLOSED distribution is, and no chunk is read: a closed
// distribution's chunks may have been pruned (Technical reference 8.6).
// Otherwise its entries, sorted by index, are split by chunk; each chunk is
// read once and, if stored, must carry its key's fields and 32 bytes of bits
// (ErrRecordMismatch); an entry whose bit is set is already paid. Bits are
// set only when the message is written, for the entries it pays.
func (k Keeper) claimChunks(ctx context.Context, g *claimDistGroup) error {
	if g.d.Status == types.StatusClosed {
		for _, e := range g.entries {
			e.alreadyPaid = true
		}
		return nil
	}
	where := claimWhere(g.key)
	for _, e := range g.entries {
		chunk, byteIdx, mask := types.ChunkOf(e.item.Index)
		n := len(g.chunks)
		if n == 0 || g.chunks[n-1].key.K3() != chunk {
			key := collections.Join3(g.key.K1(), g.key.K2(), chunk)
			c, err := k.ClaimChunks.Get(ctx, key)
			switch {
			case errors.Is(err, collections.ErrNotFound):
				c = types.ClaimChunk{DistributionType: key.K1(), Day: key.K2(), Chunk: chunk, Bits: make([]byte, types.ChunkBytes)}
			case err != nil:
				return err
			default:
				if c.DistributionType != key.K1() || c.Day != key.K2() || c.Chunk != chunk || len(c.Bits) != types.ChunkBytes {
					return types.ErrRecordMismatch.Wrapf("%s: claim chunk %d does not match its key", where, chunk)
				}
			}
			g.chunks = append(g.chunks, &claimChunkGroup{key: key, chunk: c})
			n++
		}
		cg := g.chunks[n-1]
		if cg.chunk.Bits[byteIdx]&mask != 0 {
			e.alreadyPaid = true
			continue
		}
		cg.entries = append(cg.entries, e)
	}
	return nil
}

// checkMinter fails with ErrMinterUnavailable unless the module can mint:
// the account the chain stores at the module address, if any, is a module
// account with the Minter permission. Before one is stored the bank keeper
// creates it from the app's permissions, which NewKeeper checked give
// Minter. As a burn reads the stored account for Burner
// (checkSlashDestination), so a claim never reaches the bank keeper's panic.
func (k Keeper) checkMinter(ctx context.Context) error {
	addr, perms := k.bonds.Account.GetModuleAddressAndPermissions(types.ModuleName)
	stored := k.bonds.Account.GetAccount(ctx, addr)
	if stored == nil {
		if !slices.Contains(perms, authtypes.Minter) {
			return types.ErrMinterUnavailable.Wrapf("the app gives the %s module account no %s permission", types.ModuleName, authtypes.Minter)
		}
		return nil
	}
	macc, ok := stored.(sdk.ModuleAccountI)
	if !ok {
		return types.ErrMinterUnavailable.Wrapf("the account stored at the %s module address %s is not a module account", types.ModuleName, addr)
	}
	if !macc.HasPermission(authtypes.Minter) {
		return types.ErrMinterUnavailable.Wrapf("the stored %s module account has no %s permission", types.ModuleName, authtypes.Minter)
	}
	return nil
}

func claimWhere(key collections.Pair[string, uint32]) string {
	return key.K1() + " " + types.DateFromDay(key.K2())
}
