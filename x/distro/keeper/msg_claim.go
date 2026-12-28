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
	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Claims (Technical reference 7.7; D-65 to D-70, D-75, D-77, D-164, D-179
// to D-181, D-187, D-189, D-203).
//
// A claim message carries 1 to limits.max_claims_per_msg items, each one
// leaf of a FINALIZED or CLOSED distribution's rewards subtree with its
// proof. A claim pays every reward it names or fails (D-180): an invalid
// item, a paused date or a recipient the chain cannot pay always fails the
// message; a reward already paid or ineligible fails it too, unless the
// sender named every one of its reasons in skip, in which case it is
// skipped: not paid, not counted, no event. A message whose every item is
// skipped succeeds, pays nothing and writes nothing. The response gives
// every item's result, with its reasons (D-181).
//
// The handler groups the work so that each distribution, its round record,
// its type's state and each claim chunk is read once,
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
// read per chunk named, and a fixed number of reads for the message (module
// totals, the module account, the reward coin's supply once) and the
// schedule's answers (at most three), so at most 4 × items + 3 reads and
// 2 × items + 3 writes, plus, for each date the message closes
// with its whole total paid, its prune-queue entry and, once per type, the
// type's state, and whatever the network's claim check reads, once per
// item. A claim builds its leaves in the tree format version
// stored with the approved summary (D-173), with the reward type definitions
// of the algorithm it names, which the running code must define and give
// for the date (D-194).

// ClaimErrorItems is how many rewards a failed claim's error text names, in
// the message's order (Technical reference 7.7, Proposed).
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
	// reasons are why the reward is not paid: claim.already_paid alone for a
	// reward already paid; otherwise the network's, in the order its check
	// gave them (D-181).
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
	// queued is set when the date closes with its whole total paid, so its
	// chunks join the prune queue (Technical reference 8.6, D-188).
	queued bool
}

// claimPlan is a claim message once every check has passed, before any
// write: what the handler writes and pays, and what admission of a zero-fee
// claim reads.
type claimPlan struct {
	entries    []*claimEntry
	groups     []*claimDistGroup
	states     map[string]*types.DistributionType
	recipients []sdk.AccAddress
	sums       map[string]*big.Int
	msgTotal   *big.Int
	// totals and minted are read and worked out only when the message pays
	// anything.
	totals types.ModuleTotals
	minted *big.Int
	// skipped are the entries not paid because skip names every one of
	// their reasons, in message order.
	skipped []*claimEntry
}

// freeRewardFn reports whether a reward is already to be paid by a zero-fee
// claim admitted earlier in the block (FreeClaimRewards, D-203). Only
// admission passes one; the handler passes nil.
type freeRewardFn func(ctx context.Context, key collections.Triple[string, uint32, uint64]) (bool, error)

// Claim pays the message's leaves (D-65, D-67, D-68, D-69, D-77, D-164,
// D-179 to D-181, D-187, D-189), in the order of "Processing a claim
// message" (Technical reference 7.7). planClaim makes every check, steps 1
// to 6; then the handler writes, step 7. The handler never reads or writes
// FreeClaimRewards, whether or not the transaction paid a fee: only
// admission of a zero-fee claim does (AdmitFeeExempt). So a paid claim is
// processed exactly as before zero-fee claims existed.
func (ms msgServer) Claim(ctx context.Context, msg *types.MsgClaim) (resp *types.MsgClaimResponse, rerr error) {
	defer trackMsg(ctx, "Claim", &resp, &rerr)()
	plan, err := ms.k.planClaim(ctx, msg, nil)
	if err != nil {
		return nil, err
	}
	if resp, err = ms.k.applyClaim(ctx, msg, plan); err != nil {
		return resp, err
	}
	recordClaim(ctx, plan)
	return resp, nil
}

// planClaim makes every check of a claim message, steps 1 to 6, reading
// state and writing none of it (the network's claim check runs on a copy
// that is thrown away):
//
//  1. the message and each item on its own, reading nothing: 1 to
//     limits.max_claims_per_msg items (ErrNoClaims, ErrTooManyClaims);
//     skip names only reasons the network has, each once
//     (ErrInvalidSkipReason); each item's field shapes and amount from 1 to
//     2^256 - 1 (ErrInvalidAmount), its distribution type defined
//     (ErrUnknownDistributionType), its proof at most limits.max_proof_depth
//     aunts (ErrInvalidProof) (CheckClaimItem), and its recipient one the
//     bank module sends to (ErrInvalidAddress); and no two items for the
//     same leaf (ErrDuplicateClaim);
//  2. every item valid, reading state once per group; any failure fails the
//     message whatever skip names (D-180). Once per distribution, first for
//     every distribution (claimDistributionStatus): it exists and matches
//     its key (ErrRecordMismatch), and is FINALIZED or CLOSED
//     (ErrDistributionNotFinalized); then, if any of the message's dates is
//     paused, the message fails with ErrDistributionPaused naming every
//     paused date, whether or not its rewards are already paid. Then once
//     per distribution (claimDistribution): its summary and three roots are
//     set (ErrRecordMismatch); its status matches what has been
//     paid (a FINALIZED one has leaves_claimed below R and no closed_height,
//     a CLOSED one leaves_claimed equal to R, else ErrRecordMismatch,
//     D-187); its current round record matches its key and round
//     (ErrRecordMismatch); it pays in the chain's denomination
//     (ErrRewardDenomMismatch); the tree format version stored with its
//     approved summary is supported (ErrUnsupportedFormatVersion); its root
//     is the round's approved root, its halves join to it and its summary is
//     the approved root's voted summary (ErrApprovedRootMismatch); the
//     running code defines the algorithm its approved summary names
//     (ErrUnsupportedAlgorithm) and gives it for the date (ErrWrongAlgorithm,
//     D-194); every index is below R (ErrIndexOutOfRange); and each item
//     against that algorithm (ClaimLeaf.Build): its reward type in the
//     algorithm's list (ErrUnknownRewardType), its attributes one per field,
//     each in its one text form, "" only for an optional field
//     (ErrInvalidAttributes). Then each item's proof against its
//     distribution's rewards root with total R (ErrInvalidProof), a CLOSED
//     distribution's included;
//  3. already paid, by claim chunk (claimChunks): every item of a CLOSED
//     distribution, whose chunk is not read since a network can prune it;
//     else an item whose bit is set, the chunk's key fields matching
//     (ErrRecordMismatch);
//  4. the eligibility of every other item: the network's claim check
//     (claimCheckReasons), once per item, in message order, collecting every
//     reason it gives; a reason the check did not list fails the message
//     (ErrInvalidTypeConfig);
//  5. the sender's choice: an ineligible item is skipped if every one of its
//     reasons is in skip, and any other fails the message with
//     ErrClaimIneligible; then an item already paid is skipped if
//     claim.already_paid is in skip, and otherwise fails it with
//     ErrClaimAlreadyPaid;
//  6. the totals of the items being paid only: once per distribution,
//     amount_claimed plus its paid total within summary.reward_total
//     (ErrClaimExceedsTotal; after finalization the limit rules are not
//     asked, D-148), and leaves_claimed plus its paid count within R
//     (ErrRecordMismatch, D-187); once per message, when it pays anything,
//     the minted total within the finalized total and the schedule, the
//     reward coin's supply within the schedule, always, and within
//     supply.max_supply when that is set
//     (checkMintLimits, ErrMaxSupplyExceeded, D-189), and the stored module
//     account can mint (checkMinter, ErrMinterUnavailable);
//
// free, when not nil, is admission's: a reward it reports is treated as
// already paid in step 3, as if its bit were set (D-203).
//
// Status is checked before the record and denomination checks, which the
// reference's per-item list puts first: a date not finalized has no
// approved summary or round to compare, and its error must say so.
func (k Keeper) planClaim(ctx context.Context, msg *types.MsgClaim, free freeRewardFn) (*claimPlan, error) {
	if err := types.ValidateAddress("claimer", msg.Claimer); err != nil {
		return nil, err
	}
	limits := k.config.Limits
	if err := types.CheckClaimItemCount(len(msg.Items), limits.MaxClaimsPerMsg); err != nil {
		return nil, err
	}
	skip, err := types.CheckSkip(msg.Skip, k.skipReasons)
	if err != nil {
		return nil, err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)

	// 1. Each item on its own: its shape, then its recipient one the bank
	// module sends to, then no two items for one leaf.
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
		if k.bonds.Bank.BlockedAddr(leaf.Recipient) {
			return nil, types.ErrInvalidAddress.Wrapf("item %d: the chain cannot pay recipient %s: the bank module does not send to it", i, it.Recipient)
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
	states := map[string]*types.DistributionType{}
	var paused []string
	for _, g := range groups {
		if err := k.claimDistributionStatus(ctx, g, states); err != nil {
			return nil, err
		}
		if g.paused {
			paused = append(paused, claimWhere(g.key))
		}
	}
	// A paused date always fails the message, whether or not its rewards
	// are already paid; no skip applies (D-180).
	if len(paused) > 0 {
		return nil, types.ErrDistributionPaused.Wrapf("the message names %d paused date(s): %s", len(paused), strings.Join(paused, "; "))
	}
	chainIDHash := types.ChainIDHash(sdk.UnwrapSDKContext(ctx).ChainID())
	for _, g := range groups {
		if err := k.claimDistribution(ctx, g, chainIDHash); err != nil {
			return nil, err
		}
	}
	// Every item's proof, those that end up skipped included, so a claim
	// from a wrong tree always fails. claimDistribution has refused every
	// index at or above the reward count (ErrIndexOutOfRange), so the only
	// failure left here is the proof's.
	for _, g := range groups {
		for _, e := range g.entries {
			if err := merkle.VerifyRewardProof(g.root, g.d.Summary.RewardCount, e.leaf.Leaf, e.leaf.Aunts); err != nil {
				return nil, types.ErrInvalidProof.Wrapf("item %d: %s", e.pos, err)
			}
		}
	}
	// The recipients, in address-byte order.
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

	// 3. Already paid, by claim chunk.
	for _, g := range groups {
		if err := k.claimChunks(ctx, g, free); err != nil {
			return nil, err
		}
	}

	// 4. Eligibility of the items not already paid: the network's check once
	// per item, in message order.
	for _, e := range entries {
		if e.alreadyPaid {
			e.reasons = []string{types.ReasonAlreadyPaid}
			continue
		}
		rs, err := k.claimCheckReasons(sdkCtx, e)
		if err != nil {
			return nil, err
		}
		e.reasons = append(e.reasons, rs...)
	}

	// 5. The sender's choice (D-180): a reward is skipped only if every one
	// of its reasons is in skip. Ineligible rewards are reported first,
	// since one may need someone to act.
	var ineligible, alreadyPaid, skipped []*claimEntry
	for _, e := range entries {
		switch {
		case e.alreadyPaid:
			if _, ok := skip[types.ReasonAlreadyPaid]; !ok {
				alreadyPaid = append(alreadyPaid, e)
			} else {
				skipped = append(skipped, e)
			}
		case len(e.reasons) > 0:
			named := true
			for _, r := range e.reasons {
				if _, ok := skip[r]; !ok {
					named = false
					break
				}
			}
			if named {
				skipped = append(skipped, e)
			} else {
				ineligible = append(ineligible, e)
			}
		default:
			e.pay = true
		}
	}
	if len(ineligible) > 0 {
		return nil, types.ErrClaimIneligible.Wrap(claimFailureText(ineligible, len(entries)))
	}
	if len(alreadyPaid) > 0 {
		return nil, types.ErrClaimAlreadyPaid.Wrap(claimFailureText(alreadyPaid, len(entries)))
	}

	// 6. The totals of the items being paid: each distribution's amount and
	// count, then the message's against the finalized total, the schedule,
	// the supply and the maximum supply, and the minter. A message that pays
	// nothing mints nothing, so it is not checked.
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
		// D-187: a claim never takes the number of rewards paid above R.
		if r := g.d.Summary.RewardCount; g.d.LeavesClaimed > r || g.paid > r-g.d.LeavesClaimed {
			return nil, types.ErrRecordMismatch.Wrapf("%s: leaves_claimed %d plus the %d rewards this message pays would be above its %d rewards",
				claimWhere(g.key), g.d.LeavesClaimed, g.paid, r)
		}
	}
	msgTotal := new(big.Int)
	for _, g := range groups {
		msgTotal.Add(msgTotal, g.total)
	}
	plan := &claimPlan{entries: entries, groups: groups, states: states, recipients: recipients, sums: sums,
		msgTotal: msgTotal, minted: new(big.Int), skipped: skipped}
	if msgTotal.Sign() > 0 {
		var err error
		if plan.totals, err = k.GetModuleTotals(ctx); err != nil {
			return nil, err
		}
		plan.minted.Add(plan.totals.MintedTotal.BigInt(), msgTotal)
		if plan.minted.BitLen() > 256 {
			return nil, types.ErrMintExceedsFinalized.Wrap("the module's minted total would exceed 2^256 - 1")
		}
		if err := k.checkMintLimits(ctx, plan.totals, msgTotal, plan.minted); err != nil {
			return nil, err
		}
		if err := k.checkMinter(ctx); err != nil {
			return nil, err
		}
	}
	return plan, nil
}

// applyClaim makes a planned claim's writes and pays it, step 7 of
// "Processing a claim message":
//
//  7. the writes, once per group: each chunk with a bit set, each
//     distribution with a paid item (closing it when leaves_claimed reaches
//     R, D-67, and queueing its chunks for pruning when its whole total is
//     paid, D-188), the module totals, one mint, one transfer per recipient;
//     one EventRewardClaimed per paid item, in message order, then
//     EventDistributionClosed for each date closed, and EventClaimChunksKept
//     for each closed with less than its total paid.
func (k Keeper) applyClaim(ctx context.Context, msg *types.MsgClaim, plan *claimPlan) (*types.MsgClaimResponse, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	entries, groups, states, recipients, sums, msgTotal := plan.entries, plan.groups, plan.states, plan.recipients, plan.sums, plan.msgTotal
	totals, minted := plan.totals, plan.minted
	// 7. Writes, once per group, only for the items being paid.
	now := sdkCtx.BlockTime().UTC()
	var queuedTypes []string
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
			g.d.ClosedTime = types.TimeRef(now)
			// The date's chunks join the prune queue only if its whole
			// total is paid: a date closed with less is never pruned, and
			// says so below (Technical reference 8.6, D-188). The queue is
			// kept whatever performance.prune_claim_chunks says, so turning
			// it on later prunes this date too.
			if types.ClaimChunksPrunable(g.d) {
				g.queued = true
				if err := k.ClosedDaysToPrune.Set(ctx, g.key); err != nil {
					return nil, err
				}
				states[g.key.K1()].ClosedDaysToPrune++
				// Groups are sorted by type, so a type is appended once.
				if n := len(queuedTypes); n == 0 || queuedTypes[n-1] != g.key.K1() {
					queuedTypes = append(queuedTypes, g.key.K1())
				}
			}
		}
		if err := k.Distributions.Set(ctx, g.key, g.d); err != nil {
			return nil, err
		}
	}
	// The type records of the types with a date queued, once each, in type
	// order.
	for _, typ := range queuedTypes {
		if err := k.DistributionTypes.Set(ctx, typ, *states[typ]); err != nil {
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
			r.Reasons = append([]string(nil), e.reasons...)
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
		if !g.closes {
			continue
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionClosed, append(distributionAttrs(g.d),
			sdk.NewAttribute(types.AttributeKeyRewardCount, strconv.FormatUint(g.d.Summary.RewardCount, 10)),
			sdk.NewAttribute(types.AttributeKeyLeavesClaimed, strconv.FormatUint(g.d.LeavesClaimed, 10)),
			sdk.NewAttribute(types.AttributeKeyAmountClaimed, g.d.AmountClaimed.String()))...))
		if !g.queued {
			emitClaimChunksKept(sdkCtx, g.d)
		}
	}
	return resp, nil
}

// emitClaimChunksKept emits EventClaimChunksKept for d: its chunks are kept
// for good, and why (Technical reference 8.6, 10).
func emitClaimChunksKept(ctx sdk.Context, d types.Distribution) {
	amount, total := "0", "0"
	if !d.AmountClaimed.IsNil() {
		amount = d.AmountClaimed.String()
	}
	if !d.Summary.RewardTotal.IsNil() {
		total = d.Summary.RewardTotal.String()
	}
	ctx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeClaimChunksKept, append(distributionAttrs(d),
		sdk.NewAttribute(types.AttributeKeyStatus, d.Status.ShortName()),
		sdk.NewAttribute(types.AttributeKeyLeavesClaimed, strconv.FormatUint(d.LeavesClaimed, 10)),
		sdk.NewAttribute(types.AttributeKeyRewardCount, strconv.FormatUint(d.Summary.RewardCount, 10)),
		sdk.NewAttribute(types.AttributeKeyAmountClaimed, amount),
		sdk.NewAttribute(types.AttributeKeyRewardTotal, total))...))
}

// claimFailureText is a failed claim's error text (Technical reference 7.7):
// how many of the message's n rewards stopped it, then the first
// ClaimErrorItems of them in the message's order, each with its type, date,
// index and reasons, for example "2 of 50 rewards can't be paid: network
// 2027-01-04 index 14 (example.claim.not_released); ...". stopped is in message
// order.
func claimFailureText(stopped []*claimEntry, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d of %d rewards can't be paid", len(stopped), n)
	for i, e := range stopped {
		if i == ClaimErrorItems {
			fmt.Fprintf(&b, "; and %d more", len(stopped)-ClaimErrorItems)
			break
		}
		sep := "; "
		if i == 0 {
			sep = ": "
		}
		fmt.Fprintf(&b, "%s%s %s index %d (%s)", sep, e.item.DistributionType, types.DateFromDay(e.leaf.Day), e.item.Index,
			strings.Join(e.reasons, ", "))
	}
	return b.String()
}

// claimCheckReasons runs the network's claim check on one valid reward that
// is not already paid (D-179), and returns its reasons as given; none
// without a claim check. Each must be one the check lists (Reasons, read
// when the keeper was built): one it does not list fails the message with
// ErrInvalidTypeConfig, since a claim could not name it in skip. It runs on
// a copy of state that is never written back (CacheContext), so nothing it
// writes is kept and no event it emits is kept either; the gas meter is the
// block's, so the gas it uses counts. An error from it fails the whole
// message, whatever skip names; a panic is not caught.
func (k Keeper) claimCheckReasons(ctx sdk.Context, e *claimEntry) ([]string, error) {
	if k.claimCheck == nil {
		return nil, nil
	}
	cache, _ := ctx.CacheContext()
	reward := types.ClaimReward{
		DistributionType: e.item.DistributionType,
		Day:              e.leaf.Day,
		Algorithm:        e.group.d.Summary.Algorithm,
		RewardType:       e.item.RewardType,
		Recipient:        append(sdk.AccAddress(nil), e.leaf.Recipient...),
		Amount:           e.item.Amount,
		Attributes:       types.AttributeMap(e.leaf.RewardType, e.item.Attributes),
	}
	reasons, err := k.claimCheck.CheckClaim(cache, reward)
	if err != nil {
		return nil, fmt.Errorf("item %d: the network's claim check failed: %w", e.pos, err)
	}
	for _, r := range reasons {
		if _, ok := k.networkReasons[r]; !ok {
			return nil, types.ErrInvalidTypeConfig.Wrapf("item %d: the network's claim check gave the reason %q, which its Reasons does not list", e.pos, r)
		}
	}
	return append([]string(nil), reasons...), nil
}

// checkMintLimits makes a paying claim's checks against what may be minted
// (D-164, D-166, D-189), with t the message's total and minted the minted
// total after it. With Y the day before the block's UTC date:
//
//   - minted is within the finalized total, every FINALIZED or CLOSED
//     date's reward_total (ErrMintExceedsFinalized);
//   - minted is within the schedule's emission from the earliest type's
//     first date through Y (scheduleSince, ErrMintExceedsSchedule);
//   - always, the reward coin's supply plus t is within the schedule's
//     total through Y, with nothing added (ErrSupplyExceedsSchedule, D-164):
//     the schedule covers all of the coin's supply, and nothing else mints
//     it, so a coin minted by anything else makes claims fail while the
//     supply is above the schedule;
//   - when supply.max_supply is above 0, the reward coin's supply plus t is
//     within it (ErrMaxSupplyExceeded). It counts every coin in supply,
//     whoever minted it (D-2, D-189).
//
// The reward coin's supply is read once, for both of the last two. A
// schedule the rules cannot answer fails the claim with the
// *types.LimitError wrapping ErrLimitUnavailable, as limits do.
func (k Keeper) checkMintLimits(ctx context.Context, totals types.ModuleTotals, t, minted *big.Int) error {
	finalized := new(big.Int)
	if !totals.FinalizedTotal.IsNil() {
		finalized = totals.FinalizedTotal.BigInt()
	}
	if minted.Cmp(finalized) > 0 {
		return types.ErrMintExceedsFinalized.Wrapf("minted_total would be %s, the finalized total is %s", minted, finalized)
	}
	// The schedule's total through Y, asked of the rules once for both
	// checks that use it.
	y, throughY := scheduleWindow(ctx)
	scheduled, err := k.scheduledFromStart(ctx, y, throughY)
	if err != nil {
		return err
	}
	if minted.Cmp(scheduled.BigInt()) > 0 {
		return types.ErrMintExceedsSchedule.Wrapf("minted_total would be %s, the schedule's emission through %s is %s",
			minted, dateOrNone(y), scheduled)
	}
	// The reward coin's supply after the claim, read once for both checks.
	after := new(big.Int).Set(t)
	if supply := k.bonds.Bank.GetSupply(ctx, k.config.RewardDenom).Amount; !supply.IsNil() {
		after.Add(after, supply.BigInt())
	}
	through := math.ZeroInt()
	if throughY != nil {
		s, err := k.scheduleThrough(ctx, throughY)
		if err != nil {
			return err
		}
		through = s
	}
	if after.Cmp(through.BigInt()) > 0 {
		return types.ErrSupplyExceedsSchedule.Wrapf("the supply of %s would be %s, the schedule's total through %s is %s",
			k.config.RewardDenom, after, dateOrNone(y), through)
	}
	sc := k.config.Supply
	if maxSupply := !sc.MaxSupply.IsNil() && sc.MaxSupply.IsPositive(); maxSupply && after.Cmp(sc.MaxSupply.BigInt()) > 0 {
		return types.ErrMaxSupplyExceeded.Wrapf("the supply of %s would be %s, above supply.max_supply %s",
			k.config.RewardDenom, after, sc.MaxSupply)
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

// claimDistributionStatus makes the first of a distribution group's
// validity checks (step 2), for every group before the rest: it reads the
// distribution, which must exist and match its key (ErrRecordMismatch) and
// be FINALIZED or CLOSED (ErrDistributionNotFinalized), and its type's state
// the first time the type is seen (states), and notes whether its date is
// paused.
func (k Keeper) claimDistributionStatus(ctx context.Context, g *claimDistGroup, states map[string]*types.DistributionType) error {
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
		return types.ErrDistributionNotFinalized.Wrapf("%s is %s", where, d.Status.ShortName())
	}
	s := states[typ]
	if s == nil {
		st, err := k.DistributionTypes.Get(ctx, typ)
		if err != nil {
			return err
		}
		s = &st
		states[typ] = s
	}
	g.paused = types.IsPaused(*s, day)
	g.d = d
	return nil
}

// claimDistribution makes the rest of a distribution group's validity
// checks (step 2), on the distribution claimDistributionStatus read: its
// summary and roots are set (ErrRecordMismatch); its status matches what has
// been paid (D-187); its current round record; its denomination, tree
// format, and stored root and summary against the approved root
// (ErrApprovedRootMismatch); and builds each entry's leaf
// under the algorithm the approved summary names, once the running code is
// found to define it and give it for the date (D-194). chainIDHash is
// types.ChainIDHash of the chain ID, worked out once for the message.
func (k Keeper) claimDistribution(ctx context.Context, g *claimDistGroup, chainIDHash merkle.Word) error {
	day := g.key.K2()
	where := claimWhere(g.key)
	d := g.d
	// Its summary and three roots must be set (D-116): a FINALIZED or
	// CLOSED distribution always carries them.
	if !d.HasApprovedRoot() {
		return types.ErrRecordMismatch.Wrapf("%s is %s, but its summary, root, summary_root or rewards_root is not set", where, d.Status.ShortName())
	}
	// Preventing a second payment (Technical reference 7.7, D-187): the
	// status must match what has been paid, so a wrong status or count
	// never pays a reward again.
	r := d.Summary.RewardCount
	switch d.Status {
	case types.StatusFinalized:
		if d.LeavesClaimed >= r || d.ClosedHeight != 0 {
			return types.ErrRecordMismatch.Wrapf("%s is FINALIZED with leaves_claimed %d of its %d rewards and closed_height %d: a FINALIZED distribution has fewer paid than it has and no closed_height",
				where, d.LeavesClaimed, r, d.ClosedHeight)
		}
	case types.StatusClosed:
		if d.LeavesClaimed != r {
			return types.ErrRecordMismatch.Wrapf("%s is CLOSED with leaves_claimed %d of its %d rewards: a CLOSED distribution has every reward paid",
				where, d.LeavesClaimed, r)
		}
	}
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
	if v := d.Summary.TreeFormat; !merkle.IsSupportedFormat(v) {
		return types.ErrUnsupportedFormatVersion.Wrapf("%s: its approved summary's tree format version %d is not supported by the running code", where, v)
	}
	// Matching the approved root (Technical reference 3): the stored root
	// is the round's approved root, the two halves join to it, and the
	// summary is the one a vote proved against it. Once per distribution in
	// the message, before any of its rewards is paid.
	f, err := k.approvedRootFault(ctx, d, round)
	if err != nil {
		return err
	}
	if f != "" {
		return types.ErrApprovedRootMismatch.Wrapf("%s: its %s does not match round %d's approved root", where, f, d.Round)
	}
	// The definitions are those of the algorithm the approved summary
	// names, which the running code must define (ErrUnsupportedAlgorithm)
	// and give for the date (ErrWrongAlgorithm, D-194). It is a validity
	// check: no skip applies to it.
	algorithm := d.Summary.Algorithm
	if err := k.defs.CheckAlgorithmFor(algorithm, day); err != nil {
		return errorsmod.Wrapf(err, "%s: its approved summary's algorithm", where)
	}
	for _, e := range g.entries {
		if e.item.Index >= r {
			return types.ErrIndexOutOfRange.Wrapf("item %d: index %d, %s has %d reward leaves", e.pos, e.item.Index, where, r)
		}
	}
	typeID := merkle.TypeIDWord(g.key.K1())
	for _, e := range g.entries {
		if err := e.leaf.Build(e.pos, e.item, k.defs, algorithm, chainIDHash, typeID); err != nil {
			return err
		}
	}
	// 32 bytes: the approved-root check joined it to the root.
	copy(g.root[:], d.RewardsRoot)
	return nil
}

// claimChunks finds a distribution group's items already paid (step 3).
// Every item of a CLOSED distribution is, and no chunk is read: a network
// can prune a closed distribution's chunks (Technical reference 8.6).
// Otherwise its entries, sorted by index, are split by chunk; each chunk is
// read once and, if stored, must carry its key's fields and 32 bytes of bits
// (ErrRecordMismatch); an entry whose bit is set is already paid. Bits are
// set only when the message is written, for the entries it pays. free is
// planClaim's: nil in the handler.
func (k Keeper) claimChunks(ctx context.Context, g *claimDistGroup, free freeRewardFn) error {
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
		if free != nil {
			// Admission only: a reward an admitted zero-fee claim will pay in
			// this block counts as already paid (D-203).
			isFree, err := free(ctx, collections.Join3(g.key.K1(), g.key.K2(), e.item.Index))
			if err != nil {
				return err
			}
			if isFree {
				e.alreadyPaid = true
				continue
			}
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
