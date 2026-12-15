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

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Claims (Technical reference 7.8; D-65 to D-70, D-75, D-77, D-78).
//
// A claim message carries up to limits.max_claims_per_msg items, each one
// leaf of a FINALIZED distribution's rewards subtree with its proof. The
// handler groups the work so that each distribution, its round record, its
// type's state and each claim chunk is read once,
// and each chunk and distribution written at most once, whatever the number
// of items. All checks run before any write, so one bad item fails the
// message with nothing paid and nothing written (D-69). Groups are taken in
// a fixed order, sorted by (type, date, index) and by recipient bytes, never
// in map order, so every node does the same reads and charges the same gas.
//
// The work of a message is bounded by its size: an item's proof has at most
// limits.max_proof_depth aunts of 32 bytes, all carried in the transaction,
// and verifying it hashes one 288-byte leaf and one 65-byte node per aunt.
// The store work is at most 3 reads per distribution named (the
// distribution, its round record, its type's state the first time), one
// read per chunk named, and a fixed number of reads for the message
// (emission settings, module totals, the module account, the supply when
// supply.check is on) and the schedule's answers (at most three), so at
// most 4 × items + 4 reads and 2 × items + 3 writes. No algorithm version
// record is read: a claim builds its leaves in the tree format version
// stored with the approved summary (D-173), with the reward type
// definitions of the algorithm version stored with it (FB-6), which the
// running code holds.
//
// A claim is idempotent (D-162): an item whose bit is already set is
// checked like any other, its proof and claim rule included, and then
// skipped: not paid, not counted, no event. Any other failure still fails
// the whole message. A message whose every item is skipped succeeds, pays
// nothing and mints nothing, so a wallet may resend a claim whose first
// send it never saw confirmed.

// claimEntry is one item while the message is processed.
type claimEntry struct {
	pos   int
	item  *types.ClaimItem
	leaf  types.ClaimLeaf
	group *claimDistGroup
	// skip is set when the item's bit is already set (D-162).
	skip bool
}

// claimChunkGroup is one claim chunk and the entries whose bits are in it.
type claimChunkGroup struct {
	key     collections.Triple[string, uint32, uint64]
	chunk   types.ClaimChunk
	entries []*claimEntry // the entries whose bits this claim sets
}

// claimDistGroup is one distribution and its entries, sorted by index.
type claimDistGroup struct {
	key     collections.Pair[string, uint32]
	d       types.Distribution
	root    merkle.Word
	entries []*claimEntry
	chunks  []*claimChunkGroup
	total   *big.Int // the paid (not skipped) entries' amounts
	paid    uint64   // the number of paid entries
	closes  bool
}

// Claim pays the message's leaves (D-65, D-67, D-68, D-69, D-77). The checks
// run in the grouped order of Technical reference 7.8:
//
//  1. each item on its own, reading nothing (CheckClaimItem): 1 to
//     limits.max_claims_per_msg items (ErrTooManyClaims), field shapes,
//     distribution type defined (ErrUnknownDistributionType), proof at
//     most limits.max_proof_depth aunts (ErrInvalidProof); and no two items
//     for the same leaf (ErrDuplicateClaim);
//  2. once per distribution (claimDistribution): it exists, is FINALIZED
//     (CLOSED: ErrDistributionClosed; earlier: ErrDistributionNotFinalized)
//     and not paused (ErrDistributionPaused); it and its current round
//     record match their keys and its round (ErrRecordMismatch); it pays in
//     the chain's denomination (ErrRewardDenomMismatch); its roots join to
//     the approved root (ErrApprovedRootMismatch); the tree format version
//     stored with its approved summary is one this code supports
//     (ErrUnsupportedFormatVersion, D-151, D-173), so no leaf is built for
//     a format it does not know, and never the network's current answer
//     for the date, which an upgrade may have changed; the running code
//     defines the algorithm version stored with its approved summary
//     (ErrUnsupportedAlgorithmVersion, FB-6), never the version active for
//     the date now; every index is below R (ErrIndexOutOfRange); and each
//     item against that version (ClaimLeaf.Build): its reward type in the
//     version's list for the type (ErrUnknownRewardType), its attributes
//     empty or one per field of the version's reward type, in the
//     version's order, each canonical (ErrInvalidAttributes), and its leaf
//     built with the attributes hash in that order;
//  3. once per recipient: not on a wallet hold (recipientOnHold,
//     ErrWalletOnHold), and one the bank sends to;
//  4. once per claim chunk: its key fields match (ErrRecordMismatch); an
//     item whose bit is set is marked skipped (D-162), and takes every
//     other check;
//  5. each item's proof against its distribution's rewards root with
//     total R (ErrInvalidProof);
//  6. once per distribution: amount_claimed plus its paid items' total is within
//     summary.reward_total (ErrClaimExceedsTotal). After finalization the
//     approved total is the only limit: the limit rules are not asked
//     (D-148), so a later change to them never stops a claim;
//  7. each item's claim rule, as the version stored with its
//     distribution's approved summary defines it (claimRuleMet,
//     ErrClaimRuleNotMet);
//  8. once per message, when it pays anything: the minted total stays
//     within the finalized total and the schedule, and the supply within
//     supply.base and the schedule when supply.check is on
//     (checkMintLimits: ErrMintExceedsFinalized, ErrMintExceedsSchedule,
//     ErrSupplyExceedsSchedule, ErrLimitUnavailable), the module's mint
//     within the supply cap when one is set (ErrSupplyCapExceeded), and
//     the stored module account can mint (checkMinter,
//     ErrMinterUnavailable).
//
// Status is checked before the record and denomination checks, which the
// reference's per-item list puts first: a date not finalized has no
// approved summary or round to compare, and its error must say so.
//
// Then it writes each chunk with a bit set once, each distribution with a
// paid item once (closing it when leaves_claimed reaches R, D-67), the
// module totals once, mints the total once, sends each recipient its sum
// once, and emits one EventRewardClaimed per paid item, in message order,
// then EventDistributionClosed for each date closed. The response lists
// the paid and the skipped items, each in message order, and the amount
// paid.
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

	// 2. By distribution, in (type, date, index) order.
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

	// 3. By recipient, in address-byte order. A skipped item's recipient is
	// checked too: a skipped item takes every check.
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
		if err := k.recipientOnHold(ctx, r); err != nil {
			return nil, err
		}
		if k.bonds.Bank.BlockedAddr(r) {
			return nil, types.ErrInvalidAddress.Wrapf("the bank module does not send to recipient %s", r)
		}
	}

	// 4. By claim chunk.
	for _, g := range groups {
		if err := k.claimChunks(ctx, g); err != nil {
			return nil, err
		}
	}

	// 5. Each proof; 6. each distribution's total.
	for _, g := range groups {
		for _, e := range g.entries {
			err := merkle.VerifyRewardProof(g.root, g.d.Summary.RewardCount, e.leaf.Leaf, e.leaf.Aunts)
			switch {
			case errors.Is(err, merkle.ErrIndexOutOfRange):
				return nil, types.ErrIndexOutOfRange.Wrapf("item %d: %s", e.pos, err)
			case err != nil:
				return nil, types.ErrInvalidProof.Wrapf("item %d: %s", e.pos, err)
			}
			if e.skip {
				continue
			}
			g.total.Add(g.total, e.leaf.Leaf.Amount)
			g.paid++
			sums[string(e.leaf.Recipient)].Add(sums[string(e.leaf.Recipient)], e.leaf.Leaf.Amount)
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

	// 7. Each claim rule.
	released := map[holdKey]bool{}
	for _, e := range sorted {
		if err := k.claimRuleMet(ctx, e, released); err != nil {
			return nil, err
		}
	}

	// 8. The message's total against the finalized total, the schedule,
	// the supply and the supply cap, and the minter. A message that pays
	// nothing mints nothing, so it is not checked.
	msgTotal := new(big.Int)
	for _, g := range groups {
		msgTotal.Add(msgTotal, g.total)
	}
	totals, err := k.GetModuleTotals(ctx)
	if err != nil {
		return nil, err
	}
	minted := new(big.Int).Add(totals.MintedTotal.BigInt(), msgTotal)
	if msgTotal.Sign() > 0 {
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

	// Writes, once per group.
	now := sdkCtx.BlockTime().UTC()
	var closedTypes []string
	for _, g := range groups {
		for _, c := range g.chunks {
			if len(c.entries) == 0 {
				continue // no bit changed
			}
			if err := k.ClaimChunks.Set(ctx, c.key, c.chunk); err != nil {
				return nil, err
			}
		}
		if g.paid == 0 {
			continue // nothing changed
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
		Claimed:       []types.ClaimedItem{},
		Skipped:       []types.ClaimedItem{},
		AmountClaimed: sdk.NewCoin(k.config.RewardDenom, math.NewIntFromBigInt(msgTotal)),
	}
	for _, e := range entries {
		ci := types.ClaimedItem{DistributionType: e.item.DistributionType, Day: e.item.Day, Index: e.item.Index}
		if e.skip {
			resp.Skipped = append(resp.Skipped, ci)
			continue
		}
		resp.Claimed = append(resp.Claimed, ci)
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

// claimDistribution makes a distribution group's checks (step 2), reading
// the distribution, its current round record and its type's state the
// first time the type is seen (states), and builds each entry's leaf under
// the algorithm version stored with the approved summary.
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
	case types.StatusFinalized:
	case types.StatusClosed:
		return types.ErrDistributionClosed.Wrapf("%s: every leaf is paid", where)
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
	if types.IsPaused(*s, day) {
		return types.ErrDistributionPaused.Wrapf("%s: the type is paused from %s", where, types.DateFromDay(s.Pause.FromDay))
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

// claimChunks makes a distribution group's chunk checks (step 4): its
// entries, sorted by index, are split by chunk; each chunk is read once and,
// if stored, must carry its key's fields and 32 bytes of bits
// (ErrRecordMismatch). An entry whose bit is set is marked skipped (D-162).
// The other entries' bits are set in the group's copy, written only after
// every check, and only for a chunk with a bit set.
func (k Keeper) claimChunks(ctx context.Context, g *claimDistGroup) error {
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
			e.skip = true
			continue
		}
		cg.chunk.Bits[byteIdx] |= mask
		cg.entries = append(cg.entries, e)
	}
	return nil
}

// holdKey is a license hold a claim rule reads.
type holdKey struct {
	holder      string
	licenseType string
	day         uint32
}

// claimRuleMet checks an item's claim rule (Q-34, Q-37): NONE is always
// met. LICENSE_HOLD is met by a leaf without attributes, and otherwise when
// x/license reports the hold (recipient, license_type, the date in
// date_field) released. The release height is never compared with anything
// (plan 7.1, L2). Each hold is read once per message (released).
func (k Keeper) claimRuleMet(ctx context.Context, e *claimEntry, released map[holdKey]bool) error {
	rule := e.leaf.RewardType.ClaimRule
	switch rule.Kind {
	case types.ClaimRuleKind_CLAIM_RULE_KIND_NONE:
		return nil
	case types.ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD:
	default:
		return types.ErrClaimRuleNotMet.Wrapf("item %d: claim rule %s", e.pos, rule.Kind)
	}
	if len(e.item.Attributes) == 0 {
		return nil
	}
	idx := types.AttributeIndex(e.leaf.RewardType, rule.DateField)
	if idx < 0 {
		return types.ErrClaimRuleNotMet.Wrapf("item %d: reward type %q has no attribute field %q", e.pos, e.item.RewardType, rule.DateField)
	}
	day, err := types.DayFromDate(e.item.Attributes[idx])
	if err != nil {
		return types.ErrInvalidAttributes.Wrapf("item %d: %s", e.pos, err)
	}
	hk := holdKey{string(e.leaf.Recipient), rule.LicenseType, day}
	ok, seen := released[hk]
	if !seen {
		if k.licenseKeeper == nil {
			return types.ErrClaimRuleNotMet.Wrapf("item %d: this chain has no license module to read the hold from", e.pos)
		}
		// The height is never compared with anything.
		r, _, err := k.licenseKeeper.HoldReleased(ctx, e.leaf.Recipient, rule.LicenseType, day)
		if err != nil {
			return err
		}
		ok = r
		released[hk] = ok
	}
	if !ok {
		return types.ErrClaimRuleNotMet.Wrapf("item %d: %s's %s hold of %s is not released", e.pos, e.item.Recipient, rule.LicenseType, e.item.Attributes[idx])
	}
	return nil
}

// recipientOnHold fails with ErrWalletOnHold if a recipient is on a wallet
// hold (D-78), which blocks its claims in every distribution of every type.
// It makes one read of WalletHolds, keyed by the recipient's address bytes,
// the key a hold writes. The claim handler calls it once per recipient, in
// address order, however many items name the recipient. Only the recipient
// is checked: a held wallet may still send a claim for others.
func (k Keeper) recipientOnHold(ctx context.Context, r sdk.AccAddress) error {
	h, held, err := k.walletHold(ctx, r)
	if err != nil || !held {
		return err
	}
	msg := fmt.Sprintf("recipient %s has been on hold since height %d (%s), held by %s", r, h.Height, formatTime(h.Time), h.HeldBy)
	if h.Reason != "" {
		msg += fmt.Sprintf(": %q", h.Reason)
	}
	return types.ErrWalletOnHold.Wrap(msg)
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
