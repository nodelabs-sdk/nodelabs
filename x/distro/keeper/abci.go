package keeper

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// BeginBlock is the module's start-of-block step. It runs in any position
// among the app's BeginBlockers and needs nothing from an upgrade handler
// (D-8): a snapshot is only the previous block's height, so in an upgrade
// block the migrations that ran before it change nothing it records. The
// steps, in the Technical reference's order (8.1):
//
//  0. At the first block after the process starts, run the start-up checks
//     (runStartupChecks). In every block, create the state record of any
//     type new in code (addTypeStates).
//  1. If yesterday has no snapshot, record every missing date's snapshot at
//     the previous block's height (recordDueSnapshots). Then create each
//     type's missing distributions (createDueDistributions).
//  2. For each type, walk its dates three times: finalize, approve, open
//     (walkTypes).
//  3. Prune the votes of finalized dates, then the claim chunks of CLOSED
//     dates, up to performance.max_prune_per_block in all (prune).
//
// On a block with no work due it writes nothing: no record of the block is
// kept. It still reads: each type's state record, yesterday's snapshot, each
// type's date for yesterday or its last date, the parameters and, in the
// walk, each type's dates from the day after its last_finalized_day to its
// first STALE date or its newest date (walkTypes). When a type's first
// unfinalized date is APPROVED, past its challenge period, not paused and
// not held by a challenge, and waits only on finalization.min_interval, the
// block also reads the type's last finalized date, which the type's first
// date in code does not have, and not the date's round record
// (finalizeIfDue);
// a date still in its challenge period costs no more read. It reads no other finalized date, and nothing more for a type with
// finalized dates (addTypeStates). Pruning reads nothing more on a block
// whose types' votes are pruned up to their last finalized dates and whose
// types have no CLOSED date with chunks left: the cursor and the count are
// on the type's state record (pruneVotes, pruneClaimChunks).
//
// An error here stops the chain. Every stored input it reads was validated
// when it entered state, by a message handler or by genesis validation. The
// network's limit rules are an input that is not stored: they are code, a
// software upgrade can change them, and they are read for a date only when
// a tally would approve it and when it is due to finalize (readLimits). A
// failure there never stops the chain (D-150): the tally approves nothing
// and tries again after approval.tally_interval, and finalization waits and
// checks again in later blocks. Only genesis import refuses rules that fail
// on a type's first date not yet finalized for a reason other than an
// unsupported algorithm; at a restart the start-up checks log such a failure
// and go on (checkLimitRules).
func (k Keeper) BeginBlock(ctx context.Context) error {
	if !k.startup.checked {
		if err := k.runStartupChecks(ctx, false); err != nil {
			return err
		}
		k.startup.checked = true
	}
	// Not behind the flag: the flag is set by the first execution of a block
	// in this process, and that execution's writes may be discarded
	// (optimistic execution), so the kept one must write the records itself.
	if err := k.addTypeStates(ctx); err != nil {
		return err
	}
	if err := k.recordDueSnapshots(ctx); err != nil {
		return err
	}
	if err := k.createDueDistributions(ctx); err != nil {
		return err
	}
	states, err := k.walkTypes(ctx)
	if err != nil {
		return err
	}
	return k.prune(ctx, states)
}

// createDistribution creates a type's distribution for day: WAITING, round
// 0. Nothing about its limits is stored or asked for: they are read from the
// network's code at each check (D-148). It opens in the open walk of the
// same block, unless an earlier date of its type is stale.
func (k Keeper) createDistribution(ctx context.Context, typeID string, day uint32) error {
	d := types.Distribution{
		DistributionType: typeID,
		Day:              day,
		Status:           types.StatusWaiting,
		Round:            0,
		Summary:          types.DistributionSummary{RewardTotal: sdkmath.ZeroInt()},
		AmountClaimed:    sdkmath.ZeroInt(),
	}
	if err := k.Distributions.Set(ctx, collections.Join(typeID, day), d); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionCreated,
		sdk.NewAttribute(types.AttributeKeyDistributionType, d.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDay, types.DateFromDay(d.Day)),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(d.Round), 10)),
		sdk.NewAttribute(types.AttributeKeyStatus, d.Status.String())))
	return nil
}

// checkRuleDecimals requires the app's limit rules and the decimals they are
// written in: an amount in base units of other decimals than the stored
// base_decimals is a different number of tokens, and truncation to a
// precision cannot tell when the figure happens to be round. Genesis import
// and the start-up checks run it (checkLimitRules), under guardRules, so a
// Decimals that panics gives an error rather than crashing the node: genesis
// import refuses on it, and a restart logs it. readLimits makes the same
// check (askLimitRules) and treats a mismatch as an answer it cannot use.
func (k Keeper) checkRuleDecimals(ctx context.Context, baseDecimals uint32) error {
	var err error
	if guardRules(sdk.UnwrapSDKContext(ctx), func() { err = k.checkRuleDecimalsUnguarded(baseDecimals) }) {
		return types.ErrInvalidLimitRule.Wrap("the limit rules panicked when asked for their decimals")
	}
	return err
}

// checkRuleDecimalsUnguarded is checkRuleDecimals for a caller already
// under guardRules. It builds its error from numbers only.
func (k Keeper) checkRuleDecimalsUnguarded(baseDecimals uint32) error {
	if k.limitRules == nil {
		return types.ErrInvalidLimitRule.Wrap("the app supplied no limit rules")
	}
	if d := k.limitRules.Decimals(); d != baseDecimals {
		return types.ErrInvalidLimitRule.Wrapf("the limit rules are written for %d base decimals but the module's base_decimals is %d; they must be equal", d, baseDecimals)
	}
	return nil
}

// walkTypes is step 2: for each type with a state record, ended ones
// included, since their existing dates continue, walk its dates from the day
// after last_finalized_day three times, in reverse order of a distribution's
// life, so a distribution moves at most one step per block (D-125,
// Technical reference 8.3):
//
//  1. finalize (finalizePass): finalize each APPROVED date that is due, in
//     date order, up to performance.max_finalizations_per_block, stopping
//     at the first that is not;
//  2. approve (approvePass): skip APPROVED dates and tally the first date
//     that is not, if it is VOTING, due and not paused. At most one tally,
//     so at most one approval, per type per block;
//  3. open (openPass): open each WAITING date, stopping at the first STALE
//     one. Nothing after a stale date is finalized, approved or opened.
//
// A date created in this block is WAITING during the approve walk, so it
// opens in this block and is tallied in a later one. A date approved in this
// block is approved after the finalize walk, so it finalizes in a later one,
// even with a challenge period of 0.
//
// The three walks share one read of each date (typeDates), and each reads
// only as far as it can act: the finalize walk to the first date it does not
// finalize, the approve walk to the first date that is not APPROVED, and the
// open walk to the first STALE date or the type's newest date. So a block
// reads a type's dates from the day after last_finalized_day to its first
// STALE date, or to its newest date when none is stale, and no date after a
// stale one. The only finalized date it reads is the type's last, as the
// date before an APPROVED date otherwise due (finalizeIfDue).
//
// The parameters are read once for the block, and every tally in it shares
// one read of each voter's weights (P-19).
//
// A round record that is missing, or that does not match the key it is
// stored under, is reported with EventRecordMismatch and its date is not
// tallied or opened in the block; other dates and types carry on. At
// finalization it is one of the checks that block the date (finalizeIfDue).
// A distribution record that does not match the key it is read from ends
// the type's walk in the block at that date (typeDates.at).
//
// It returns the type states as the walk leaves them, last_finalized_day
// moved, for pruning.
func (k Keeper) walkTypes(ctx context.Context) ([]types.DistributionTypeState, error) {
	states, err := values(ctx, k.DistributionTypeStates)
	if err != nil {
		return nil, err
	}
	params, err := k.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	weights := newBlockWeights(k, params)
	for i := range states {
		if err := k.walkType(ctx, &states[i], params, weights); err != nil {
			return nil, err
		}
	}
	return states, nil
}

func (k Keeper) walkType(ctx context.Context, s *types.DistributionTypeState, p types.Params, weights *blockWeights) error {
	// The type's first date comes from code: the start-up checks pin a type
	// with distributions to its coded first date (CheckTypesAgainstState),
	// and every type with a state record is in code. The stored start_day
	// is only addTypeStates' way to tell a moved first date.
	startDay, ok := k.defs.StartDay(s.DistributionType)
	if !ok {
		return types.ErrInvalidTypeConfig.Wrapf("distribution type %q has a state record but is not defined in code", s.DistributionType)
	}
	dates := &typeDates{k: k, typ: s.DistributionType, first: s.LastFinalizedDay + 1}
	finalized, err := k.finalizePass(ctx, s, p, dates, startDay)
	if err != nil {
		return err
	}
	// The approve and open walks start after the dates just finalized, as
	// they would from the moved last_finalized_day.
	if err := k.approvePass(ctx, *s, p, weights, dates, finalized); err != nil {
		return err
	}
	return k.openPass(ctx, p, dates, finalized)
}

// typeDates reads a type's dates for the walks: the i-th is the date first
// + i, read with one get the first time a walk asks for it and kept for the
// rest of the block, so the three walks share one read of each date and
// none reads further than it needs. A type's dates are an unbroken run from
// its start day (createDueDistributions; genesis validation), so the first
// date that is missing ends the run. The walks change the dates through the
// pointers it returns, and write them to the store themselves, so what it
// keeps is what the store holds.
//
// A record whose own type or day is not the key it was read from also ends
// the run: it is reported once with EventRecordMismatch (record
// distribution), and no walk acts on it or on any later date of the type in
// this block. The design never writes one; the CheckRecordKeys invariant
// reports it. ended records that the run has ended, so a walk that asks
// again past its end reads nothing and reports nothing again.
type typeDates struct {
	k     Keeper
	typ   string
	first uint32
	dists []*types.Distribution
	ended bool
}

// at returns the i-th date of the walk, or nil past the type's newest date
// or at a record that does not match its key.
func (t *typeDates) at(ctx context.Context, i int) (*types.Distribution, error) {
	for !t.ended && len(t.dists) <= i {
		key := collections.Join(t.typ, t.first+uint32(len(t.dists)))
		d, err := t.k.Distributions.Get(ctx, key)
		if errors.Is(err, collections.ErrNotFound) {
			t.ended = true
			break
		}
		if err != nil {
			return nil, err
		}
		if fields := distributionKeyMismatch(key, d); fields != "" {
			emitRecordMismatch(sdk.UnwrapSDKContext(ctx), types.Distribution{DistributionType: key.K1(), Day: key.K2(), Round: d.Round},
				"distribution", distributionKeyString(key), fields)
			t.ended = true
			break
		}
		t.dists = append(t.dists, &d)
	}
	if i < len(t.dists) {
		return t.dists[i], nil
	}
	return nil, nil
}

// distributionKeyMismatch names the fields of a distribution record that
// differ from the key it is stored under, or returns "".
func distributionKeyMismatch(key collections.Pair[string, uint32], d types.Distribution) string {
	var fields []string
	if d.DistributionType != key.K1() {
		fields = append(fields, "distribution_type")
	}
	if d.Day != key.K2() {
		fields = append(fields, "day")
	}
	return strings.Join(fields, ",")
}

func distributionKeyString(key collections.Pair[string, uint32]) string {
	return fmt.Sprintf("%s/%s", key.K1(), types.DateFromDay(key.K2()))
}

// finalizePass is walk 1 (Technical reference 8.5): from the day after the
// type's last_finalized_day, it finalizes each APPROVED date that is due
// (finalizeIfDue), in date order, up to performance.max_finalizations_per_
// block, stopping at the first date that is not APPROVED or not finalized.
// It then moves last_finalized_day to the last date it finalized, in s and
// in the store, and returns how many it finalized. With
// finalization.min_interval above 0 the second date in a block is never due,
// since the first was finalized at this block's time; with 0 the limit
// bounds a backlog's catch-up. startDay is the type's first date in code,
// which has no date before it.
func (k Keeper) finalizePass(ctx context.Context, s *types.DistributionTypeState, p types.Params, dates *typeDates, startDay uint32) (int, error) {
	n := 0
	for n < int(k.config.Performance.MaxFinalizationsPerBlock) {
		d, err := dates.at(ctx, n)
		if err != nil {
			return n, err
		}
		if d == nil || d.Status != types.StatusApproved {
			break
		}
		// The date before d: the one finalized just before it in this walk,
		// or the type's last finalized date, read from the store only when
		// d is otherwise due. The first date of a type has none.
		i := n
		prev := func() (*types.Distribution, error) {
			if i > 0 {
				return dates.at(ctx, i-1)
			}
			if d.Day <= startDay {
				return nil, nil
			}
			return k.previousFinalized(ctx, *d)
		}
		done, err := k.finalizeIfDue(ctx, *s, p, d, prev)
		if err != nil {
			return n, err
		}
		if !done {
			break
		}
		n++
	}
	if n == 0 {
		return 0, nil
	}
	s.LastFinalizedDay = dates.first + uint32(n) - 1
	return n, k.DistributionTypeStates.Set(ctx, s.DistributionType, *s)
}

// previousFinalized returns the date before d when the walk starts at d: the
// type's last finalized date, which must be FINALIZED or CLOSED and stored
// under its own key. If it is missing, does not match its key, or is not
// finalized, the state breaks the rule that every date to
// last_finalized_day is finalized: it is reported with EventRecordMismatch
// (fields "missing", the mismatched fields, or "status"), and d is held
// back (errHeldBack, see finalizeIfDue).
func (k Keeper) previousFinalized(ctx context.Context, d types.Distribution) (*types.Distribution, error) {
	key := collections.Join(d.DistributionType, d.Day-1)
	pd, err := k.Distributions.Get(ctx, key)
	keyString := distributionKeyString(key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		emitRecordMismatch(sdk.UnwrapSDKContext(ctx), d, "distribution", keyString, "missing")
		return nil, errHeldBack
	case err != nil:
		return nil, err
	}
	if fields := distributionKeyMismatch(key, pd); fields != "" {
		emitRecordMismatch(sdk.UnwrapSDKContext(ctx), d, "distribution", keyString, fields)
		return nil, errHeldBack
	}
	if !types.IsFinalized(pd) {
		emitRecordMismatch(sdk.UnwrapSDKContext(ctx), d, "distribution", keyString, "status")
		return nil, errHeldBack
	}
	return &pd, nil
}

// errHeldBack tells finalizeIfDue that the date before d cannot be used: d
// is not finalized in this block. It never leaves this file.
var errHeldBack = errors.New("held back")

// finalizeIfDue finalizes an APPROVED date if it is due, and reports whether
// it did (Technical reference 8.5). It is due when all of these hold, checked
// in this order so that a date still in its challenge period costs no read:
//
//  1. block time >= its stored challenge_period_end_time. The end is stored
//     when the date is approved, from finalization.challenge_period in force
//     then (the approve walk; Technical reference 8.4), so a later change to
//     the parameter applies to dates approved after it and never moves a
//     stored end. An extension, a rejection and a close move it later
//     (applyMinRemaining);
//  2. it is not paused (its type's pause covers its day; D-127);
//  3. no challenge on it is OPEN or UNDER_REVIEW (D-48, D-49): its
//     open_challenges count, kept by filing and the rulings, is 0. The
//     count is on the date the walk already holds, so this costs no read
//     however many challenges there are;
//  4. the date before it, if any, was finalized at least
//     finalization.min_interval ago, with the value in force now: the
//     spacing is worked out each block, not stored. The date before is the
//     one finalized just before it in this walk, or else the type's last
//     finalized date, read from the store; the type's first date in code
//     has none;
//  5. the checks at finalization (finalizationFaults): its round record is
//     usable, its subtree roots join to the round's approved root, its
//     summary names the algorithm the network's code defines and gives for
//     the date (D-194; else algorithm_mismatch, a defensive check, since a
//     node does not start with such a date), and its
//     total and each reward-type group are within the limits read from the
//     network's code now (readLimits, D-148). A date that fails one, or
//     whose limits cannot be read (D-150), is not finalized and holds back
//     the dates after it; it stays APPROVED and is checked again in every
//     later block in which it is otherwise due, so rules that work again, or
//     a raised limit, let it finalize with no reset. A lowered limit keeps
//     it blocked until a challenge is upheld and the date reset. The first
//     block that finds it emits EventFinalizationBlocked and sets
//     finalization_blocked, so later blocks stay silent (P-13);
//  6. the date's checks across every type (scheduleFaults, D-165): the
//     allocations of every type with a distribution on the day, and the
//     reward_total of every APPROVED, FINALIZED or CLOSED distribution on
//     the day, this one included, are each within the day's scheduled
//     emission. A failure, or a schedule or another type's limits that
//     cannot be read, blocks it as check 5 does;
//  7. the module's finalized total with its reward_total added fits in 256
//     bits (finalizedTotalAfter); one that would not blocks it as check 5
//     does, with finalized_total_overflow.
//
// The date before it is read after check 3, and its round record only
// after check 4, so a date waiting only on the spacing costs the one read of
// the date before it.
//
// Finalizing sets FINALIZED with finalized_height and finalized_time, clears
// finalization_blocked, and emits EventDistributionFinalized; a date with
// no reward leaves (R = 0) is CLOSED at once, with closed_height and
// closed_time, and EventDistributionClosed (Technical reference 6.2). The
// caller moves last_finalized_day.
//
// A STALE or WAITING date never reaches here: it is not APPROVED, so the
// walk stops at it, and an uphold or a reset clears finalization_blocked
// as the date leaves APPROVED.
func (k Keeper) finalizeIfDue(ctx context.Context, s types.DistributionTypeState, p types.Params, d *types.Distribution,
	prev func() (*types.Distribution, error),
) (bool, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	if now.Before(d.ChallengePeriodEndTime) || types.IsPaused(s, d.Day) {
		return false, nil
	}
	if d.OpenChallenges > 0 {
		return false, nil
	}
	pd, err := prev()
	if errors.Is(err, errHeldBack) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if pd != nil && now.Before(pd.FinalizedTime.Add(p.Finalization.MinInterval)) {
		return false, nil
	}
	round, roundFault, err := k.roundRecord(ctx, *d)
	if err != nil {
		return false, err
	}
	lim, limErr := k.readLimits(ctx, d.DistributionType, d.Day)
	limFault, isLimitErr := types.AsLimitError(limErr)
	if limErr != nil && !isLimitErr {
		return false, limErr
	}
	algorithmOK := k.defs.CheckAlgorithmFor(d.Summary.Algorithm, d.Day) == nil
	reasons := finalizationFaults(*d, round, roundFault, algorithmOK, lim, limFault)
	sched, err := k.scheduleFaults(ctx, *d, lim, limFault)
	if err != nil {
		return false, err
	}
	reasons = append(reasons, sched.reasons...)
	finalized, err := k.finalizedTotalAfter(ctx, *d)
	if err != nil {
		return false, err
	}
	if finalized == nil {
		reasons = append(reasons, types.BlockedFinalizedTotalOverflow)
	}
	if len(reasons) > 0 {
		if d.FinalizationBlocked {
			return false, nil
		}
		d.FinalizationBlocked = true
		if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
			return false, err
		}
		attrs := append(distributionAttrs(*d),
			sdk.NewAttribute(types.AttributeKeyReason, strings.Join(reasons, ",")),
			sdk.NewAttribute(types.AttributeKeyRewardTotal, d.Summary.RewardTotal.String()),
			sdk.NewAttribute(types.AttributeKeyRoot, hex.EncodeToString(round.ApprovedRoot)),
			sdk.NewAttribute(types.AttributeKeySummaryRoot, hex.EncodeToString(d.SummaryRoot)),
			sdk.NewAttribute(types.AttributeKeyRewardsRoot, hex.EncodeToString(d.RewardsRoot)))
		if limFault != nil {
			attrs = append(attrs,
				sdk.NewAttribute(types.AttributeKeyLimitReason, limFault.Reason),
				sdk.NewAttribute(types.AttributeKeyLimitDetail, limFault.Detail))
		} else {
			attrs = append(attrs, limitAttrs(lim)...)
		}
		attrs = append(attrs, sched.attrs()...)
		if finalized == nil {
			attrs = append(attrs, sdk.NewAttribute(types.AttributeKeyFinalizedTotal, k.finalizedTotalString(ctx)))
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeFinalizationBlocked, attrs...))
		return false, nil
	}
	return true, k.finalize(ctx, d, lim, sdkmath.NewIntFromBigInt(finalized))
}

// finalizedTotalAfter is the module's finalized total with d's reward_total
// added, worked out in big.Int, or nil when it would not fit in 256 bits
// (BlockedFinalizedTotalOverflow): each term fits, but their sum need not,
// and math.Int's Add would panic and halt the chain. A total that would not
// fit blocks the date's finalization; it is never wrapped or capped.
func (k Keeper) finalizedTotalAfter(ctx context.Context, d types.Distribution) (*big.Int, error) {
	totals, err := k.GetModuleTotals(ctx)
	if err != nil {
		return nil, err
	}
	sum := new(big.Int)
	if !totals.FinalizedTotal.IsNil() {
		sum.Set(totals.FinalizedTotal.BigInt())
	}
	if !d.Summary.RewardTotal.IsNil() {
		sum.Add(sum, d.Summary.RewardTotal.BigInt())
	}
	if sum.BitLen() > sdkmath.MaxBitLen {
		return nil, nil
	}
	return sum, nil
}

// finalizationFaults returns the checks at finalization an APPROVED date
// fails, in the order the event lists them: its round record cannot be used
// (roundFault, from roundRecord), its subtree roots do not join to the
// round's approved root, its summary names an algorithm other than the one
// the network's code defines and gives for the date (algorithmOK false,
// D-194), its total or a reward-type group's is over the limits read now
// (lim), or those limits cannot be read (limFault, D-150).
// Approval and voting never write the first two; the checks are there so a
// faulty record is never paid. The limits are code a software upgrade can
// change, so the last two can hold a date that was within its limits when
// it was approved.
//
// A date blocked by a round record or a root mismatch is a fault to repair,
// not a state genesis accepts. A chain holding one exports, and that export
// does not import: genesis validation refuses both (no round record for the
// date's round, ErrApprovedRootMismatch), because it accepts only states
// that satisfy the invariants, and the invariant that validates an export
// reports it. This is kept on purpose. A date blocked only by its limits
// imports: nothing about the limits is stored, so genesis has nothing to
// compare. A blocked date is cleared by repairing its record or the rules
// in a software upgrade, or by a challenge that is upheld and a reset: the
// uphold makes it STALE and clears finalization_blocked (only an APPROVED
// date may carry it, and genesis refuses any other that does), and the
// reset clears its approval, after which its state imports again.
// EventFinalizationBlocked is emitted once, in the first block in which the
// date is due and fails, with that block's reasons; finalization_blocked
// then keeps it silent, and it is not emitted again if the reasons change.
func finalizationFaults(d types.Distribution, round types.DistributionRound, roundFault string, algorithmOK bool,
	lim types.Limits, limFault *types.LimitError,
) []string {
	var reasons []string
	if roundFault != "" {
		reasons = append(reasons, types.BlockedRoundRecord)
	} else if !types.JoinsTo(d.SummaryRoot, d.RewardsRoot, round.ApprovedRoot) {
		reasons = append(reasons, types.BlockedApprovedRootMismatch)
	}
	if !algorithmOK {
		reasons = append(reasons, types.BlockedAlgorithmMismatch)
	}
	switch {
	case limFault != nil:
		reasons = append(reasons, types.BlockedLimitUnavailable)
	case types.CheckWithinLimits(d.Summary.RewardTotal, d.Summary.RewardTypeTotals, lim) != nil:
		reasons = append(reasons, types.BlockedAllocationExceeded)
	}
	return reasons
}

// scheduleCheck is what scheduleFaults found for a date: the reasons it
// blocks finalization, and the values the event reports.
type scheduleCheck struct {
	reasons     []string
	scheduled   *big.Int // the day's scheduled emission, when read
	allocations *big.Int // the allocations' sum, when every one was read
	approved    *big.Int // the approved, finalized and closed reward_totals' sum
	fault       *types.LimitError
}

// attrs are the check's values for EventFinalizationBlocked, whatever
// blocked the date: the scheduled emission and the allocations' sum when
// they were worked out, the approved totals' sum, and why the schedule or
// another type's limits could not be read.
func (c scheduleCheck) attrs() []sdk.Attribute {
	var attrs []sdk.Attribute
	if c.scheduled != nil {
		attrs = append(attrs, sdk.NewAttribute(types.AttributeKeyScheduledEmission, c.scheduled.String()))
	}
	if c.allocations != nil {
		attrs = append(attrs, sdk.NewAttribute(types.AttributeKeyAllocationsTotal, c.allocations.String()))
	}
	attrs = append(attrs, sdk.NewAttribute(types.AttributeKeyApprovedTotal, c.approved.String()))
	if c.fault != nil {
		attrs = append(attrs,
			sdk.NewAttribute(types.AttributeKeyScheduleReason, c.fault.Reason),
			sdk.NewAttribute(types.AttributeKeyScheduleDetail, c.fault.Detail))
	}
	return attrs
}

// scheduleFaults makes the date's checks across every type at finalization
// (D-165): with S the day's scheduled emission (ScheduledEmission), the sum
// of the allocations of every defined type with a distribution on the day,
// and the sum of the reward_total of every APPROVED, FINALIZED or CLOSED
// distribution on the day, this one included, must each be at most S
// (BlockedScheduledEmissionExceeded). A schedule, or another type's limits,
// that cannot be read is BlockedScheduleUnavailable. This date's own limits
// are lim, already read; when they could not be read (limFault) the date is
// blocked by check 5 and the allocations' sum is not worked out.
//
// It reads one distribution record per defined type, and the limits of each
// other type with a distribution on the day, at each finalization check.
// Amounts are exact integers. The sums are worked out and compared in
// big.Int, never math.Int: each term fits in 256 bits but a sum of several
// need not, and math.Int's Add would panic in the block step. A sum that
// would not fit is simply over the scheduled emission, which does fit.
func (k Keeper) scheduleFaults(ctx context.Context, d types.Distribution, lim types.Limits, limFault *types.LimitError) (scheduleCheck, error) {
	c := scheduleCheck{approved: new(big.Int)}
	allocations := new(big.Int)
	allocationsKnown := limFault == nil
	for _, t := range k.defs.List() {
		other := d
		if t.Id != d.DistributionType {
			o, err := k.Distributions.Get(ctx, collections.Join(t.Id, d.Day))
			if errors.Is(err, collections.ErrNotFound) {
				continue
			}
			if err != nil {
				return c, err
			}
			other = o
		}
		if approvedOrLater(other.Status) && !other.Summary.RewardTotal.IsNil() {
			c.approved.Add(c.approved, other.Summary.RewardTotal.BigInt())
		}
		if !allocationsKnown {
			continue
		}
		if t.Id == d.DistributionType {
			addAmount(allocations, lim.Allocation)
			continue
		}
		ol, err := k.readLimits(ctx, t.Id, d.Day)
		if err != nil {
			lf, ok := types.AsLimitError(err)
			if !ok {
				return c, err
			}
			allocationsKnown = false
			if c.fault == nil {
				c.fault = lf
			}
			continue
		}
		addAmount(allocations, ol.Allocation)
	}
	if allocationsKnown {
		c.allocations = allocations
	}
	s, err := k.readSchedule(ctx, d.Day, false)
	if err != nil {
		lf, ok := types.AsLimitError(err)
		if !ok {
			return c, err
		}
		c.fault = lf
		c.reasons = append(c.reasons, types.BlockedScheduleUnavailable)
		return c, nil
	}
	c.scheduled = s.BigInt()
	if c.fault != nil {
		c.reasons = append(c.reasons, types.BlockedScheduleUnavailable)
	}
	if (c.allocations != nil && c.allocations.Cmp(c.scheduled) > 0) || c.approved.Cmp(c.scheduled) > 0 {
		c.reasons = append(c.reasons, types.BlockedScheduledEmissionExceeded)
	}
	return c, nil
}

// finalizedTotalString is the module's finalized total for an event, "0"
// when unset. A failed read gives "": the event is emitted either way.
func (k Keeper) finalizedTotalString(ctx context.Context) string {
	t, err := k.GetModuleTotals(ctx)
	if err != nil {
		return ""
	}
	if t.FinalizedTotal.IsNil() {
		return "0"
	}
	return t.FinalizedTotal.String()
}

// addAmount adds a, which may be nil (unset), to sum.
func addAmount(sum *big.Int, a sdkmath.Int) {
	if !a.IsNil() {
		sum.Add(sum, a.BigInt())
	}
}

// finalize finalizes a due date (finalizeIfDue) with the limits it was
// checked against: FINALIZED, finalized in this block, finalization_blocked
// cleared, the module's finalized total set to finalized, the total with
// its reward_total added (finalizedTotalAfter, D-166),
// EventDistributionFinalized with the limits; and with no reward leaves,
// CLOSED in this block too, with EventDistributionClosed.
func (k Keeper) finalize(ctx context.Context, d *types.Distribution, lim types.Limits, finalized sdkmath.Int) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	totals, err := k.GetModuleTotals(ctx)
	if err != nil {
		return err
	}
	totals.FinalizedTotal = finalized
	if err := k.ModuleTotals.Set(ctx, totals); err != nil {
		return err
	}
	now := sdkCtx.BlockTime().UTC()
	d.Status = types.StatusFinalized
	d.FinalizedHeight, d.FinalizedTime = sdkCtx.BlockHeight(), now
	d.FinalizationBlocked = false
	closed := d.Summary.RewardCount == 0
	if closed {
		d.Status = types.StatusClosed
		d.ClosedHeight, d.ClosedTime = sdkCtx.BlockHeight(), now
	}
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionFinalized, append(append(distributionAttrs(*d),
		sdk.NewAttribute(types.AttributeKeyRewardCount, strconv.FormatUint(d.Summary.RewardCount, 10)),
		sdk.NewAttribute(types.AttributeKeyRewardTotal, d.Summary.RewardTotal.String())),
		limitAttrs(lim)...)...))
	if closed {
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionClosed, append(distributionAttrs(*d),
			sdk.NewAttribute(types.AttributeKeyRewardCount, "0"))...))
	}
	return nil
}

// approvePass is walk 2: from the from-th date of the walk (the first not
// finalized in this block) it skips APPROVED dates and tallies the first
// date that is not, if it is VOTING, its next tally is due and it is not
// paused, after checking again that its minimum voting period and the
// approval spacing have passed (tallyMinimumsPassed). An approval spaces
// the next date's tally by approval.min_interval (D-13). It tallies at most
// one date, so a type has at most one approval per block: with
// approval.min_interval 0 the next date is tallied in the next block. It
// reads no date after the first that is not APPROVED, except the next date
// after an approval.
func (k Keeper) approvePass(ctx context.Context, s types.DistributionTypeState, p types.Params, weights *blockWeights, dates *typeDates, from int) error {
	now := sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	for i := from; ; i++ {
		d, err := dates.at(ctx, i)
		if err != nil || d == nil {
			return err
		}
		if d.Status == types.StatusApproved {
			continue
		}
		if d.Status != types.StatusVoting || now.Before(d.NextTallyTime) || types.IsPaused(s, d.Day) {
			return nil
		}
		var prev *types.Distribution
		if i > 0 {
			if prev, err = dates.at(ctx, i-1); err != nil {
				return err
			}
		}
		passed, err := k.tallyMinimumsPassed(ctx, p, d, prev)
		if err != nil || !passed {
			return err
		}
		approved, err := k.tallyDistribution(ctx, weights, d)
		if err != nil || !approved {
			return err
		}
		// The next date may not be approved before now +
		// approval.min_interval (D-13). One that opens later gets the same
		// term from its opening.
		next, err := dates.at(ctx, i+1)
		if err != nil {
			return err
		}
		if next != nil && next.Day == d.Day+1 && next.Status == types.StatusVoting {
			if spacing := now.Add(p.Approval.MinInterval); spacing.After(next.NextTallyTime) {
				next.NextTallyTime = spacing
				if err := k.Distributions.Set(ctx, collections.Join(next.DistributionType, next.Day), *next); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// tallyMinimumsPassed checks, with the parameters in force now, the two
// minimums before a tally (Technical reference 8.4): the current round
// opened at least approval.voting_period less the configured tolerance ago,
// and the previous date of the type, if any, was approved at least
// approval.min_interval ago. If either has not passed it moves
// next_tally_time to the later of the two, writes it and returns false. So a
// longer value set by governance holds back a date already voting, and a
// shorter one does not bring it forward: next_tally_time only moves later.
// If the date's round record, or the previous date's when it counts, is
// missing or under the wrong key, it returns false and writes nothing: the
// date is not tallied, and EventRecordMismatch reports the record.
func (k Keeper) tallyMinimumsPassed(ctx context.Context, p types.Params, d *types.Distribution, prev *types.Distribution) (bool, error) {
	now := sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	round, usable, err := k.currentRound(ctx, *d)
	if err != nil || !usable {
		return false, err
	}
	due := round.OpenedTime.Add(p.Approval.VotingPeriod - k.config.Approval.VotingPeriodTolerance)
	prevApproved, ok, usable, err := k.previousApprovedTime(ctx, *d, prev)
	if err != nil || !usable {
		return false, err
	}
	if ok {
		if spacing := prevApproved.Add(p.Approval.MinInterval); spacing.After(due) {
			due = spacing
		}
	}
	if !now.Before(due) {
		return true, nil
	}
	d.NextTallyTime = due.UTC()
	return false, k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d)
}

// currentRound returns the record of a distribution's current round, which
// opening writes, and whether it can be used. A record that is missing, or
// whose type, date or round differ from its key, is a state fault the design
// never produces: like the other record faults a tally meets (computeTally),
// it is reported with EventRecordMismatch, and currentRound returns false so
// the caller leaves the date alone in this block. A failed read is an error.
func (k Keeper) currentRound(ctx context.Context, d types.Distribution) (types.DistributionRound, bool, error) {
	r, fault, err := k.roundRecord(ctx, d)
	if err != nil {
		return r, false, err
	}
	if fault != "" {
		emitRecordMismatch(sdk.UnwrapSDKContext(ctx), d, "round", roundKeyString(collections.Join3(d.DistributionType, d.Day, d.Round)), fault)
		return r, false, nil
	}
	return r, true, nil
}

// roundRecord reads a distribution's current round record and says what is
// wrong with it, if anything, without reporting it: "missing", or the fields
// that differ from its key (roundKeyMismatch); "" when it can be used.
func (k Keeper) roundRecord(ctx context.Context, d types.Distribution) (types.DistributionRound, string, error) {
	key := collections.Join3(d.DistributionType, d.Day, d.Round)
	r, err := k.DistributionRounds.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return r, "missing", nil
	case err != nil:
		return r, "", err
	}
	return r, roundKeyMismatch(key, r), nil
}

// roundKeyMismatch names the fields of a round record that differ from the
// key it is stored under, or returns "".
func roundKeyMismatch(key collections.Triple[string, uint32, uint32], r types.DistributionRound) string {
	var fields []string
	if r.DistributionType != key.K1() {
		fields = append(fields, "distribution_type")
	}
	if r.Day != key.K2() {
		fields = append(fields, "day")
	}
	if r.Round != key.K3() {
		fields = append(fields, "round")
	}
	return strings.Join(fields, ",")
}

func roundKeyString(key collections.Triple[string, uint32, uint32]) string {
	return fmt.Sprintf("%s/%s/%d", key.K1(), types.DateFromDay(key.K2()), key.K3())
}

// previousApprovedTime returns when the date before d was approved, from its
// current round's record, and whether it is approved or later. prev is the
// date before d in the walk, if any; when it is not the previous day, or d
// is the first date in the walk, the previous day is read from the store.
// usable is false when the previous date read from the store does not match
// its key, or is approved or later and its round record cannot be used
// (currentRound); each is reported with EventRecordMismatch, and the caller
// leaves d alone.
func (k Keeper) previousApprovedTime(ctx context.Context, d types.Distribution, prev *types.Distribution) (approvedTime time.Time, approved, usable bool, err error) {
	var pd types.Distribution
	switch {
	case prev != nil && prev.Day+1 == d.Day:
		pd = *prev
	case d.Day > 0 && (prev == nil || prev.Day+1 < d.Day):
		key := collections.Join(d.DistributionType, d.Day-1)
		pd, err = k.Distributions.Get(ctx, key)
		if errors.Is(err, collections.ErrNotFound) {
			return time.Time{}, false, true, nil
		}
		if err != nil {
			return time.Time{}, false, false, err
		}
		if fields := distributionKeyMismatch(key, pd); fields != "" {
			emitRecordMismatch(sdk.UnwrapSDKContext(ctx), d, "distribution", distributionKeyString(key), fields)
			return time.Time{}, false, false, nil
		}
	default:
		return time.Time{}, false, true, nil
	}
	if !approvedOrLater(pd.Status) {
		return time.Time{}, false, true, nil
	}
	r, usable, err := k.currentRound(ctx, pd)
	if err != nil || !usable {
		return time.Time{}, false, false, err
	}
	return r.ApprovedTime, true, true, nil
}

// openPass is walk 3: from the from-th date of the walk it opens each
// WAITING date, stopping at the first STALE one. It must look past VOTING
// and APPROVED dates for the WAITING ones after them, such as the date
// created in this block, so it reads to the first STALE date or the type's
// newest date.
func (k Keeper) openPass(ctx context.Context, p types.Params, dates *typeDates, from int) error {
	for i := from; ; i++ {
		d, err := dates.at(ctx, i)
		if err != nil || d == nil {
			return err
		}
		if d.Status == types.StatusStale {
			return nil
		}
		if d.Status != types.StatusWaiting {
			continue
		}
		var prev *types.Distribution
		if i > 0 {
			if prev, err = dates.at(ctx, i-1); err != nil {
				return err
			}
		}
		if err := k.openDistribution(ctx, d, p, prev); err != nil {
			return err
		}
	}
}

// openDistribution opens voting on a WAITING date (D-117, D-118): round + 1,
// VOTING, a new round record opened in this block, and next_tally_time from
// three terms (D-12, D-13, D-35). The catch-up term counts only when the
// previous date is approved or later, from its round record. A reopened date
// gets a full voting period from reopening. Lockstep, which is deferred and
// must be off in the config, would add a condition here (Q-4). If the
// previous date is approved and its round record cannot be used, d is not
// opened in this block, and EventRecordMismatch reports the record.
func (k Keeper) openDistribution(ctx context.Context, d *types.Distribution, p types.Params, prev *types.Distribution) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	prevApproved, ok, usable, err := k.previousApprovedTime(ctx, *d, prev)
	if err != nil || !usable {
		return err
	}
	var catchup *time.Time
	if ok {
		catchup = &prevApproved
	}
	d.Status = types.StatusVoting
	d.Round++
	d.NextTallyTime = types.NextTallyTimeAtOpening(d.Day, now, p.Approval, k.config.Approval.VotingPeriodTolerance, catchup)
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
		return err
	}
	round := types.DistributionRound{
		DistributionType: d.DistributionType, Day: d.Day, Round: d.Round,
		OpenedHeight: sdkCtx.BlockHeight(), OpenedTime: now,
	}
	if err := k.DistributionRounds.Set(ctx, collections.Join3(d.DistributionType, d.Day, d.Round), round); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionOpened,
		sdk.NewAttribute(types.AttributeKeyDistributionType, d.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDay, types.DateFromDay(d.Day)),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(d.Round), 10)),
		sdk.NewAttribute(types.AttributeKeyNextTallyTime, formatTime(d.NextTallyTime))))
	return nil
}

// approvedOrLater reports whether a date is approved, finalized or closed:
// the statuses whose round record carries an approved_time.
func approvedOrLater(s types.DistributionStatus) bool {
	return s == types.StatusApproved || s == types.StatusFinalized || s == types.StatusClosed
}

// formatTime is the event form of a time: RFC 3339 in UTC.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}
