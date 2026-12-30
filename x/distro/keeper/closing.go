package keeper

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// EndBlock is the module's end-of-block step (Technical reference 8.7,
// D-222): it closes the distributions in DistributionsToClose, the ones
// whose last reward a claim paid in this block, each with the closing
// checks (closeDistribution), in key order, and removes each from the list.
// A claim never closes a distribution itself, because a claim never writes
// the distribution.
//
// The app lists the module in its EndBlock order after the Governance
// Module, and after any other module that runs messages at the end of a
// block: a passed proposal can include a claim, and the list is emptied
// after the block, so a distribution added to it after this step would never
// be closed (types.ValidateEndBlockerOrder). The Cosmos SDK's module manager
// refuses to build an app that leaves out a module with an EndBlock.
//
// It reads nothing more in a block with no claim that paid a last reward:
// one read of the empty transient list. A closing check that fails never
// stops the chain and never undoes a claim; the step reports it with
// EventClosingBlocked and does not try again. An error here is a failed
// store read or write.
func (k Keeper) EndBlock(ctx context.Context) error {
	defer recordEndBlock(ctx, telemetry.Now())
	var keys []collections.Pair[string, uint32]
	if err := k.distributionsToClose.Walk(ctx, nil, func(key collections.Pair[string, uint32]) (bool, error) {
		keys = append(keys, key)
		return false, nil
	}); err != nil {
		return err
	}
	for _, key := range keys {
		// Removed first: the SDK empties the list after the block anyway,
		// and a distribution is closed, or blocked, once.
		if err := k.distributionsToClose.Remove(ctx, key); err != nil {
			return err
		}
		if _, _, err := k.closeDistribution(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// CloseDistribution runs the closing step for one distribution, as EndBlock
// does for each one whose last reward was claimed: the six closing checks,
// then CLOSED with EventDistributionClosed, or EventClosingBlocked with every
// reason that applies. It is for a network's upgrade handler, after it has
// repaired what blocked a distribution's closing: the block steps never try
// a blocked distribution again. It returns whether the distribution closed,
// or ErrDistributionNotFound for a date with no distribution.
func (k Keeper) CloseDistribution(ctx context.Context, typ string, day uint32) (bool, error) {
	key := collections.Join(typ, day)
	if has, err := k.Distributions.Has(ctx, key); err != nil {
		return false, err
	} else if !has {
		return false, types.ErrDistributionNotFound.Wrapf("%s", claimWhere(key))
	}
	closed, _, err := k.closeDistribution(ctx, key)
	return closed, err
}

// closingCheck is what the closing checks found for a distribution: the
// checks that keep it from closing, in the order of the Technical reference
// (8.7), and what they read.
type closingCheck struct {
	failed failedChecks
	d      types.Distribution
	claims *types.DistributionClaims
	// bits is the number of bits set below R in its claim chunks, and
	// chunks how many it has.
	bits   uint64
	chunks int
}

// closingChecks makes the six closing checks on the distribution stored
// under key (Technical reference 8.7):
//
//  1. its status is FINALIZED, and it is the distribution of its key: a
//     record of another type or date is not closed under this one
//     (record_mismatch);
//  2. it has a claims record for its type and date (record_mismatch);
//  3. it matches its approved root, all three checks, with a usable current
//     round record (approved_root_mismatch);
//  4. claimed_reward_count is R (record_mismatch);
//  5. its claim chunks have exactly R bits set, one for each reward: every
//     chunk under the date's keys carries its key's fields and 32 bytes, and
//     no bit at or past R is set (record_mismatch);
//  6. claimed_reward_total is the summary's reward_total
//     (claimed_total_mismatch).
//
// Every check that can be made is, so every reason that applies is listed,
// each once (failedChecks.reasons); the metric counts each failed check
// under its own name. Without a summary, R is unknown and checks 4 to 6 are
// not made: check 3 has already failed. The chunks are read here, once per
// distribution, one read for each 256 rewards, since they can be pruned
// after it closes. A missing distribution fails check 1 alone. err is a
// failed store read.
func (k Keeper) closingChecks(ctx context.Context, key collections.Pair[string, uint32]) (closingCheck, error) {
	var c closingCheck
	where := distributionKeyString(key)
	d, err := k.Distributions.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		c.d = types.Distribution{DistributionType: key.K1(), Day: key.K2()}
		c.failed.add(types.ClosingRecordMismatch, ClosingCheckNotFinalized, recordFault{"distribution", where, faultMissing}.detail())
		return c, nil
	case err != nil:
		return c, err
	}
	c.d = d
	if fields := distributionKeyMismatch(key, d); fields != "" {
		c.failed.add(types.ClosingRecordMismatch, ClosingCheckNotFinalized, recordFault{"distribution", where, fields}.detail())
	} else if d.Status != types.StatusFinalized {
		c.failed.add(types.ClosingRecordMismatch, ClosingCheckNotFinalized,
			fmt.Sprintf("distribution %s: status is %s, not FINALIZED", where, d.Status.ShortName()))
	}
	claims, err := k.DistributionClaims.Get(ctx, key)
	claimsFault := ""
	switch {
	case errors.Is(err, collections.ErrNotFound):
		claimsFault = faultMissing
	case err != nil:
		return c, err
	default:
		if claimsFault = types.ClaimsKeyMismatch(key.K1(), key.K2(), claims); claimsFault == "" {
			c.claims = &claims
		}
	}
	if c.claims == nil {
		c.failed.add(types.ClosingRecordMismatch, ClosingCheckClaimsRecordMissing, recordFault{"distribution_claims", where, claimsFault}.detail())
	}
	round, roundFault, err := k.roundRecord(ctx, d)
	if err != nil {
		return c, err
	}
	if roundFault != "" {
		c.failed.add(types.ClosingApprovedRootMismatch, ClosingCheckApprovedRootMismatch,
			recordFault{"round", roundKeyString(collections.Join3(d.DistributionType, d.Day, d.Round)), roundFault}.detail())
	} else {
		rootFault, err := k.approvedRootFault(ctx, d, round)
		if err != nil {
			return c, err
		}
		if rootFault != "" {
			c.failed.add(types.ClosingApprovedRootMismatch, ClosingCheckApprovedRootMismatch,
				"it does not match its round's approved root: "+rootFault)
		}
	}
	if d.Summary == nil {
		return c, nil
	}
	r := d.Summary.RewardCount
	if c.claims != nil && c.claims.ClaimedRewardCount != r {
		c.failed.add(types.ClosingRecordMismatch, ClosingCheckClaimedCountMismatch,
			fmt.Sprintf("distribution_claims %s: claimed_reward_count is %d, and it has %d rewards", where, c.claims.ClaimedRewardCount, r))
	}
	bits, chunks, chunkFault, err := k.countClaimedBits(ctx, key, r)
	if err != nil {
		return c, err
	}
	c.bits, c.chunks = bits, chunks
	if chunkFault || bits != r {
		c.failed.add(types.ClosingRecordMismatch, ClosingCheckClaimChunksMismatch,
			fmt.Sprintf("claim chunks %s: %d bits set below its %d rewards, in %d chunks (a faulty chunk: %t)", where, bits, r, chunks, chunkFault))
	}
	if c.claims != nil && (c.claims.ClaimedRewardTotal.IsNil() || d.Summary.RewardTotal.IsNil() ||
		!c.claims.ClaimedRewardTotal.Equal(d.Summary.RewardTotal)) {
		c.failed.add(types.ClosingClaimedTotalMismatch, ClosingCheckClaimedTotalMismatch,
			fmt.Sprintf("claimed_reward_total is %s, and its summary's reward_total is %s",
				k.coinText(c.claims.ClaimedRewardTotal), k.coinText(d.Summary.RewardTotal)))
	}
	return c, nil
}

// countClaimedBits reads a date's claim chunks and counts the bits set below
// r, how many chunks it has, and whether any chunk is faulty: stored under
// another chunk's fields, not 32 bytes, or with a bit set at or past r.
func (k Keeper) countClaimedBits(ctx context.Context, key collections.Pair[string, uint32], r uint64) (bits uint64, chunks int, fault bool, err error) {
	rng := collections.NewSuperPrefixedTripleRange[string, uint32, uint64](key.K1(), key.K2())
	err = k.ClaimChunks.Walk(ctx, rng, func(ck collections.Triple[string, uint32, uint64], c types.ClaimChunk) (bool, error) {
		chunks++
		if c.DistributionType != ck.K1() || c.Day != ck.K2() || c.Chunk != ck.K3() || len(c.Bits) != types.ChunkBytes {
			fault = true
			return false, nil
		}
		if ck.K3() >= (r+types.ChunkLeaves-1)/types.ChunkLeaves {
			fault = true // a chunk past the last reward's
			return false, nil
		}
		first := ck.K3() * types.ChunkLeaves
		for i := uint64(0); i < types.ChunkLeaves; i++ {
			if !types.ChunkBitSet(c.Bits, first+i) {
				continue
			}
			if first+i >= r {
				fault = true
				continue
			}
			bits++
		}
		return false, nil
	})
	return bits, chunks, fault, err
}

// closeDistribution is the closing step for the distribution stored under
// key (Technical reference 8.7). If every closing check holds
// (closingChecks), its status becomes CLOSED, with closed_height and
// closed_time of this block; if it has claim chunks it is added to
// ClaimChunksToPrune, whether or not pruning is on; and
// EventDistributionClosed is emitted. Otherwise nothing is written: it stays
// FINALIZED, keeps its claim chunks, EventClosingBlocked gives every
// reason that applies, and one line in the node's log gives them with what
// explains each (logBlocked). It never halts the chain and never undoes a claim:
// each reward passed its own checks before it was paid. It returns whether
// it closed and the distribution as it leaves it.
func (k Keeper) closeDistribution(ctx context.Context, key collections.Pair[string, uint32]) (bool, types.Distribution, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	c, err := k.closingChecks(ctx, key)
	if err != nil {
		return false, c.d, err
	}
	d := c.d
	if len(c.failed) > 0 {
		// The event names the key being closed, even when the record stored
		// under it carries another type or date.
		named := d
		named.DistributionType, named.Day = key.K1(), key.K2()
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeClosingBlocked, append(append(distributionAttrs(named),
			sdk.NewAttribute(types.AttributeKeyReasons, strings.Join(c.failed.reasons(), ","))),
			k.claimedAttrs(d, c.claims)...)...))
		k.logBlocked(LogStepClosing, named, c.failed.reasons(), c.failed.detail())
		recordClosingBlocked(ctx, key.K1(), c.failed)
		return false, d, nil
	}
	d.Status = types.StatusClosed
	d.ClosedHeight, d.ClosedTime = sdkCtx.BlockHeight(), types.TimeRef(sdkCtx.BlockTime().UTC())
	if err := k.Distributions.Set(ctx, key, d); err != nil {
		return false, d, err
	}
	if c.chunks > 0 {
		if err := k.ClaimChunksToPrune.Set(ctx, key); err != nil {
			return false, d, err
		}
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionClosed, append(statusAttrs(d),
		k.claimedAttrs(d, c.claims)...)...))
	countType(ctx, MetricDistributionClosed, key.K1(), 1)
	return true, d, nil
}

// claimedAttrs are a distribution's counts and totals for the closing
// events, in their order: reward_count and reward_total from its summary,
// then claimed_reward_count and claimed_reward_total from its claims record
// c. Both totals are coins: the amount, then the summary's reward_denom, or
// the chain's reward denomination when it has no summary (a claim checks
// that the two are the same). A value that could not be read, with no
// summary or no claims record, is "", never 0.
func (k Keeper) claimedAttrs(d types.Distribution, c *types.DistributionClaims) []sdk.Attribute {
	denom := k.config.RewardDenom
	if d.Summary != nil {
		denom = d.Summary.RewardDenom
	}
	count, claimed := "", ""
	if c != nil {
		count = strconv.FormatUint(c.ClaimedRewardCount, 10)
		claimed = coinString(c.ClaimedRewardTotal, denom)
	}
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyRewardCount, rewardCountString(d)),
		sdk.NewAttribute(types.AttributeKeyRewardTotal, rewardTotalCoin(d)),
		sdk.NewAttribute(types.AttributeKeyClaimedRewardCount, count),
		sdk.NewAttribute(types.AttributeKeyClaimedRewardTotal, claimed),
	}
}

// coinString is an amount for an event, followed by its denomination, ""
// when it is unset.
func coinString(a sdkmath.Int, denom string) string {
	if a.IsNil() {
		return ""
	}
	return a.String() + denom
}

// getClaims reads a distribution's claims record and says what is wrong with
// it, if anything: "missing", or the fields that are not the distribution
// type and date it is stored under; "" when it can be used.
func (k Keeper) getClaims(ctx context.Context, key collections.Pair[string, uint32]) (types.DistributionClaims, string, error) {
	c, err := k.DistributionClaims.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return c, "missing", nil
	case err != nil:
		return c, "", err
	}
	return c, types.ClaimsKeyMismatch(key.K1(), key.K2(), c), nil
}
