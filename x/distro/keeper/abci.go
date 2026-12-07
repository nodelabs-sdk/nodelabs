package keeper

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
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
//  3. Prune, up to max_prune_per_block: stage 5.
//
// On a block with no work due it writes nothing: no record of the block is
// kept. It still reads: each type's state record, yesterday's snapshot, each
// type's date for yesterday or its last date, the parameters and, in the
// walk, every date of each type from the day after its last_finalized_day.
//
// An error here stops the chain. Every stored input it reads was validated
// when it entered state, by a message handler or by genesis validation. The
// network's limit rules are an input that is not stored: they are code, a
// software upgrade can change them, and they are checked only for the dates
// they are asked about. allocationFor checks what they give each time a
// distribution is created, and a failure there stops the chain until the
// rules are fixed.
func (k Keeper) BeginBlock(ctx context.Context) error {
	if !k.startup.checked {
		if err := k.runStartupChecks(ctx); err != nil {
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
	// 3. Pruning: stage 5.
	return k.walkTypes(ctx)
}

// createDistribution creates a type's distribution for day: WAITING, round 0,
// with the allocation and reward-type limit amounts from the network's limit
// rules, stored so a later change to the rules never changes them (D-63). It
// opens in the open walk of the same block, unless an earlier date of its
// type is stale.
func (k Keeper) createDistribution(ctx context.Context, typeID string, day uint32) error {
	alloc, limitAmounts, err := k.allocationFor(ctx, typeID, day)
	if err != nil {
		return err
	}
	d := types.Distribution{
		DistributionType: typeID,
		Day:              day,
		Status:           types.StatusWaiting,
		Round:            0,
		Summary:          types.Summary{TotalAmount: sdkmath.ZeroInt()},
		Allocation:       alloc,
		RewardTypeLimits: limitAmounts,
		AmountClaimed:    sdkmath.ZeroInt(),
	}
	if err := k.Distributions.Set(ctx, collections.Join(typeID, day), d); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionCreated,
		sdk.NewAttribute(types.AttributeKeyDistributionType, d.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDay, types.DateFromDay(d.Day)),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(d.Round), 10)),
		sdk.NewAttribute(types.AttributeKeyStatus, d.Status.String()),
		sdk.NewAttribute(types.AttributeKeyAllocation, d.Allocation.String())))
	return nil
}

// allocationFor asks the network's limit rules for a type's figures on a
// date, at the precision of the algorithm version active for that date, and
// checks them: the rules are written for the stored base_decimals, the
// allocation is truncated to that precision, and the reward-type limits are
// well formed. It returns the allocation and each limit's amount,
// trunc_p(allocation x share). The start-up checks call it for each type's
// start date, so a node whose rules do not cover a type does not start.
func (k Keeper) allocationFor(ctx context.Context, typeID string, day uint32) (sdkmath.Int, []types.RewardTypeLimitAmount, error) {
	es, err := k.GetEmissionSettings(ctx)
	if err != nil {
		return sdkmath.Int{}, nil, err
	}
	if err := k.checkRuleDecimals(es.BaseDecimals); err != nil {
		return sdkmath.Int{}, nil, err
	}
	version, found, err := k.activeAlgorithmVersion(ctx, day)
	if err != nil {
		return sdkmath.Int{}, nil, err
	}
	if !found {
		return sdkmath.Int{}, nil, types.ErrAlgorithmVersionNotFound.Wrapf("no algorithm version covers %s", types.DateFromDay(day))
	}
	alloc, err := k.limitRules.Allocation(ctx, typeID, day, version.Precision)
	if err != nil {
		return sdkmath.Int{}, nil, types.ErrInvalidLimitRule.Wrapf("allocation for %q on %s: %v", typeID, types.DateFromDay(day), err)
	}
	if err := types.ValidateAllocation(alloc, es.BaseDecimals, version.Precision); err != nil {
		return sdkmath.Int{}, nil, err
	}
	rtl, err := k.limitRules.RewardTypeLimits(ctx, typeID, day)
	if err != nil {
		return sdkmath.Int{}, nil, types.ErrInvalidLimitRule.Wrapf("reward-type limits for %q on %s: %v", typeID, types.DateFromDay(day), err)
	}
	if err := types.ValidateRewardTypeLimits(rtl); err != nil {
		return sdkmath.Int{}, nil, err
	}
	amounts := make([]types.RewardTypeLimitAmount, 0, len(rtl))
	for _, l := range rtl {
		a, err := limits.ApplyShare(alloc, l.Share, es.BaseDecimals, version.Precision)
		if err != nil {
			return sdkmath.Int{}, nil, types.ErrInvalidLimitRule.Wrapf("reward-type limit %q: %v", l.ID, err)
		}
		amounts = append(amounts, types.RewardTypeLimitAmount{
			Id: l.ID, Amount: a, RewardTypes: append([]string(nil), l.RewardTypes...),
		})
	}
	return alloc, amounts, nil
}

// checkRuleDecimals requires the app's limit rules and the decimals they are
// written in: an amount in base units of other decimals than the stored
// base_decimals is a different number of tokens, and truncation to a
// precision cannot tell when the figure happens to be round.
func (k Keeper) checkRuleDecimals(baseDecimals uint32) error {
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
//  1. finalize (finalizePass): stage 5;
//  2. approve (approvePass): skip APPROVED dates and tally the first date
//     that is not, if it is VOTING, due and not paused. At most one tally,
//     so at most one approval, per type per block;
//  3. open (openPass): open each WAITING date, stopping at the first STALE
//     one. Nothing after a stale date is finalized, approved or opened.
//
// A date created in this block is WAITING during the approve walk, so it
// opens in this block and is tallied in a later one. Until finalization
// exists last_finalized_day never moves, and the walk reads every date of a
// type each block; stage 5 bounds it.
//
// The parameters are read once for the block, and every tally in it shares
// one read of each voter's weights (P-19).
//
// A round record that is missing, or that does not match the key it is
// stored under, is reported with EventRecordMismatch and its date is not
// tallied or opened in the block; other dates and types carry on.
func (k Keeper) walkTypes(ctx context.Context) error {
	states, err := values(ctx, k.DistributionTypeStates)
	if err != nil {
		return err
	}
	params, err := k.GetParams(ctx)
	if err != nil {
		return err
	}
	weights := newBlockWeights(k, params)
	for _, s := range states {
		if err := k.walkType(ctx, s, params, weights); err != nil {
			return err
		}
	}
	return nil
}

func (k Keeper) walkType(ctx context.Context, s types.DistributionTypeState, p types.Params, weights *blockWeights) error {
	// Read first, then write: a collection is not changed while it is being
	// iterated. The passes update dists in place as they write.
	//
	// It reads every date from last_finalized_day + 1, though the approve
	// pass acts on at most one date and the open pass only on WAITING ones.
	// Once finalization lands (stage 5), the approve and open passes should
	// stop reading at the first date they cannot act on, so that an idle
	// block reads a bounded number of dates.
	rng := collections.NewPrefixedPairRange[string, uint32](s.DistributionType).StartInclusive(s.LastFinalizedDay + 1)
	it, err := k.Distributions.Iterate(ctx, rng)
	if err != nil {
		return err
	}
	dists, err := it.Values()
	if err != nil {
		return err
	}
	finalized, err := k.finalizePass(ctx, s, p, dists)
	if err != nil {
		return err
	}
	// The approve and open walks start after the dates just finalized, as
	// they would from the moved last_finalized_day.
	dists = dists[finalized:]
	if err := k.approvePass(ctx, s, p, weights, dists); err != nil {
		return err
	}
	return k.openPass(ctx, p, dists)
}

// finalizePass is walk 1 (Technical reference 8.5): it finalizes the APPROVED
// dates at the front of dists that are due, in date order, up to
// performance.max_finalizations_per_block, stopping at the first that is not,
// and returns how many it finalized. Finalization is stage 5, which fills in
// finalizationDue and finalize: until then no date is due, so this pass
// finalizes nothing and reads nothing more.
func (k Keeper) finalizePass(ctx context.Context, s types.DistributionTypeState, p types.Params, dists []types.Distribution) (int, error) {
	n := 0
	for n < len(dists) && n < int(k.config.Performance.MaxFinalizationsPerBlock) {
		d := &dists[n]
		if d.Status != types.StatusApproved || !finalizationDue(s, p, d) {
			break
		}
		if err := k.finalize(ctx, d); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// finalizationDue is whether an APPROVED date can be finalized in this
// block (Technical reference 8.5). Stage 5 builds it; until then no date is.
func finalizationDue(types.DistributionTypeState, types.Params, *types.Distribution) bool {
	return false
}

// finalize finalizes a date and moves last_finalized_day: stage 5.
// finalizationDue never lets it be reached before then.
func (k Keeper) finalize(context.Context, *types.Distribution) error {
	return types.ErrDistributionNotFinalized.Wrap("finalization is not built until stage 5")
}

// approvePass is walk 2: it skips APPROVED dates and tallies the first date
// that is not, if it is VOTING, its next tally is due and it is not paused,
// after checking again that its minimum voting period and the approval
// spacing have passed (tallyMinimumsPassed). An approval spaces the next
// date's tally by approval.min_interval (D-13). It tallies at most one
// date, so a type has at most one approval per block: with
// approval.min_interval 0 the next date is tallied in the next block.
func (k Keeper) approvePass(ctx context.Context, s types.DistributionTypeState, p types.Params, weights *blockWeights, dists []types.Distribution) error {
	now := sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	for i := range dists {
		d := &dists[i]
		if d.Status == types.StatusApproved {
			continue
		}
		if d.Status != types.StatusVoting || now.Before(d.NextTallyTime) || types.IsPaused(s, d.Day) {
			return nil
		}
		var prev *types.Distribution
		if i > 0 {
			prev = &dists[i-1]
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
		if i+1 < len(dists) && dists[i+1].Day == d.Day+1 && dists[i+1].Status == types.StatusVoting {
			next := &dists[i+1]
			if spacing := now.Add(p.Approval.MinInterval); spacing.After(next.NextTallyTime) {
				next.NextTallyTime = spacing
				if err := k.Distributions.Set(ctx, collections.Join(next.DistributionType, next.Day), *next); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return nil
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
	key := collections.Join3(d.DistributionType, d.Day, d.Round)
	r, err := k.DistributionRounds.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		emitRecordMismatch(sdk.UnwrapSDKContext(ctx), d, "round", roundKeyString(key), "missing")
		return r, false, nil
	case err != nil:
		return r, false, err
	}
	if fields := roundKeyMismatch(key, r); fields != "" {
		emitRecordMismatch(sdk.UnwrapSDKContext(ctx), d, "round", roundKeyString(key), fields)
		return r, false, nil
	}
	return r, true, nil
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
// usable is false when the previous date is approved or later and its round
// record cannot be used (currentRound): the caller leaves d alone.
func (k Keeper) previousApprovedTime(ctx context.Context, d types.Distribution, prev *types.Distribution) (approvedTime time.Time, approved, usable bool, err error) {
	var pd types.Distribution
	switch {
	case prev != nil && prev.Day+1 == d.Day:
		pd = *prev
	case d.Day > 0 && (prev == nil || prev.Day+1 < d.Day):
		pd, err = k.Distributions.Get(ctx, collections.Join(d.DistributionType, d.Day-1))
		if errors.Is(err, collections.ErrNotFound) {
			return time.Time{}, false, true, nil
		}
		if err != nil {
			return time.Time{}, false, false, err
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

// openPass is walk 3: it opens each WAITING date, stopping at the first
// STALE one.
func (k Keeper) openPass(ctx context.Context, p types.Params, dists []types.Distribution) error {
	for i := range dists {
		d := &dists[i]
		if d.Status == types.StatusStale {
			return nil
		}
		if d.Status != types.StatusWaiting {
			continue
		}
		var prev *types.Distribution
		if i > 0 {
			prev = &dists[i-1]
		}
		if err := k.openDistribution(ctx, d, p, prev); err != nil {
			return err
		}
	}
	return nil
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
