package keeper

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/telemetry"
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
//     (runStartupChecks). In every block, create the type record of any
//     type new in code (addTypeRecords).
//  1. If yesterday has no snapshot, record every missing date's snapshot at
//     the previous block's height (recordDueSnapshots). Then create each
//     type's missing distributions (createDueDistributions).
//  2. For each type, walk its dates three times: finalize, approve, open
//     (walkTypes).
//  3. In a block whose height is a multiple of pruning.interval, prune the
//     kinds the network turned on: votes and vote counters of finalized
//     dates, then claim chunks of CLOSED dates, up to
//     pruning.max_records_per_block in all (prune).
//
// Closing is not scheduled: EndBlock closes the distributions whose last
// reward was claimed in the block (closing.go).
//
// On a block with no work due it writes nothing: no record of the block is
// kept. It still reads: each type's type record, once (addTypeRecords),
// yesterday's snapshot, each type's date for yesterday or its last date
// and, in the walk, each type's dates from the day after its last_finalized_day to its
// first STALE date or its newest date (walkTypes). When a type's first
// unfinalized date is APPROVED, past its challenge period, not paused and
// not held by a challenge, and waits only on finalization.min_interval, the
// block also reads the type's last finalized date, which the type's first
// date in code does not have, and not the date's round record
// (finalizeIfDue);
// a date still in its challenge period costs no more read. It reads no other finalized date, and nothing more for a type with
// finalized dates (addTypeRecords). Pruning reads nothing in a block whose
// height is not a multiple of pruning.interval, or with every kind off; in
// a pruning block it reads one key past what it deletes for each kind of
// each type, and its pruning records (prune).
//
// An error here stops the chain. Every stored input it reads was validated
// when it entered state, by a message handler or by genesis validation. The
// network's limit rules and summary check are inputs that are not stored:
// they are code, a software upgrade can change them, and they are asked about
// a date only when a tally would approve it and when it is due to finalize
// (readAllocation, checkSummary). A failure there never stops the chain
// (D-150): the tally approves nothing and tries again after
// approval.tally_interval, and finalization waits and checks again in later
// blocks. Only setting up the module's state (InitGenesis) refuses limit
// rules that fail on a type's first date not yet finalized; at a restart the
// start-up checks log such a failure and go on (checkLimitRules).
func (k Keeper) BeginBlock(ctx context.Context) error {
	defer recordBeginBlock(ctx, telemetry.Now())
	if !k.startup.checked {
		if err := k.runStartupChecks(ctx, false); err != nil {
			return err
		}
		k.startup.checked = true
	}
	// Not behind the flag: the flag is set by the first execution of a block
	// in this process, and that execution's writes may be discarded
	// (optimistic execution), so the kept one must write the records itself.
	states, reads, err := k.addTypeRecords(ctx)
	if err != nil {
		return err
	}
	if err := k.recordDueSnapshots(ctx); err != nil {
		return err
	}
	if err := k.createDueDistributions(ctx, states, reads); err != nil {
		return err
	}
	if err := k.walkTypes(ctx, states); err != nil {
		return err
	}
	return k.prune(ctx, states)
}

// createDistribution creates a type's distribution for day: WAITING, round
// 0, with no root and no summary, which only an approval writes. Nothing
// about its limits is stored or asked for: they are read from the network's
// code at each check (D-148). It opens in the open walk of the same block,
// unless an earlier date of its type is stale.
func (k Keeper) createDistribution(ctx context.Context, typeID string, day uint32) error {
	d := types.Distribution{
		DistributionType: typeID,
		Day:              day,
		Status:           types.StatusWaiting,
		Round:            0,
	}
	if err := k.Distributions.Set(ctx, collections.Join(typeID, day), d); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionCreated, append(distributionAttrs(d),
		sdk.NewAttribute(types.AttributeKeyStatus, d.Status.String()))...))
	countType(ctx, MetricDistributionCreated, typeID, 1)
	return nil
}

// walkTypes is step 2: for each type with a type record, ended ones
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
// The parameters are read once for the block, when a date is first due to
// finalize, tally or open, and every tally in it shares one read of each
// voter's weights (P-19), built at the block's first tally (blockInputs).
//
// A round record that is missing, or that does not match the key it is
// stored under, is written to the node's log (logRecordMismatch) and its date
// is not tallied or opened in the block; other dates and types carry on. At
// finalization it is one of the checks that block the date (finalizeIfDue).
// A distribution record that does not match the key it is read from ends
// the type's walk in the block at that date (typeDates.at).
//
// states are every stored type record in key order, as addTypeRecords
// returns them; the walk leaves them with last_finalized_day moved, for
// pruning.
func (k Keeper) walkTypes(ctx context.Context, states []types.DistributionType) error {
	in := &blockInputs{k: k}
	for i := range states {
		if err := k.walkType(ctx, &states[i], in); err != nil {
			return err
		}
	}
	return nil
}

// blockInputs is what the walk reads or builds once for the block, on first
// use: the parameters, read when a date is first otherwise due to finalize,
// tally or open, and the tallies' shared weights, built at the block's first
// tally. No step of the block before or during the walk writes the
// parameters (only genesis and the owner's and authority's messages do), so
// a read on first use gives what a read at the start of the walk would.
type blockInputs struct {
	k       Keeper
	params  *types.Params
	weights *blockWeights
}

func (in *blockInputs) Params(ctx context.Context) (types.Params, error) {
	if in.params == nil {
		p, err := in.k.GetParams(ctx)
		if err != nil {
			return types.Params{}, err
		}
		in.params = &p
	}
	return *in.params, nil
}

func (in *blockInputs) Weights() *blockWeights {
	if in.weights == nil {
		in.weights = newBlockWeights(in.k)
	}
	return in.weights
}

func (k Keeper) walkType(ctx context.Context, s *types.DistributionType, in *blockInputs) error {
	// The type's first date comes from code: the start-up checks pin a type
	// with distributions to its coded first date (CheckTypesAgainstState),
	// and every type with a type record is in code.
	startDay, ok := k.defs.FirstDay(s.Id)
	if !ok {
		return types.ErrInvalidConfig.Wrapf("distribution type %q has a type record but is not defined in code", s.Id)
	}
	dates := &typeDates{k: k, typ: s.Id, first: s.LastFinalizedDay + 1}
	finalized, err := k.finalizePass(ctx, s, in, dates, startDay)
	if err != nil {
		return err
	}
	// The approve and open walks start after the dates just finalized, as
	// they would from the moved last_finalized_day.
	if err := k.approvePass(ctx, *s, in, dates, finalized); err != nil {
		return err
	}
	if err := k.openPass(ctx, *s, in, dates, finalized); err != nil {
		return err
	}
	k.recordTypeGauges(ctx, *s, dates, finalized)
	return nil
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
// the run: it is written once to the node's log (record distribution), by
// the walk that read it (step), and no walk acts on it or on any later date
// of the type in this block. The design never writes one; the audit reports
// it. ended records that the run has ended, so a walk that asks again past
// its end reads nothing and reports nothing again.
type typeDates struct {
	k     Keeper
	typ   string
	first uint32
	step  string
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
			t.k.logRecordMismatch(ctx, t.step, types.Distribution{DistributionType: key.K1(), Day: key.K2(), Round: d.Round},
				recordFault{"distribution", distributionKeyString(key), fields})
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
func (k Keeper) finalizePass(ctx context.Context, s *types.DistributionType, in *blockInputs, dates *typeDates, startDay uint32) (int, error) {
	dates.step = LogStepFinalization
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
		prev := func() (*types.Distribution, *recordFault, error) {
			if i > 0 {
				pd, err := dates.at(ctx, i-1)
				return pd, nil, err
			}
			if d.Day <= startDay {
				return nil, nil, nil
			}
			return k.previousFinalized(ctx, *d)
		}
		done, err := k.finalizeIfDue(ctx, *s, in, d, prev)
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
	return n, k.DistributionTypes.Set(ctx, s.Id, *s)
}

// previousFinalized returns the date before d when the walk starts at d: the
// type's last finalized date, which must be FINALIZED or CLOSED and stored
// under its own key. If it is missing, does not match its key, or is not
// finalized, the state breaks the rule that every date to
// last_finalized_day is finalized: it returns a recordFault naming the
// record (fields "missing", the mismatched fields, or "status"), and d is
// blocked with record_mismatch (finalizeIfDue).
func (k Keeper) previousFinalized(ctx context.Context, d types.Distribution) (*types.Distribution, *recordFault, error) {
	key := collections.Join(d.DistributionType, d.Day-1)
	pd, err := k.Distributions.Get(ctx, key)
	keyString := distributionKeyString(key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return nil, &recordFault{"distribution", keyString, faultMissing}, nil
	case err != nil:
		return nil, nil, err
	}
	if fields := distributionKeyMismatch(key, pd); fields != "" {
		return nil, &recordFault{"distribution", keyString, fields}, nil
	}
	if !types.IsFinalized(pd) {
		return nil, &recordFault{"distribution", keyString, "status"}, nil
	}
	return &pd, nil, nil
}

// recordFault is a record that contradicts a distribution's status, or
// that a step needs and finds missing or wrong: its kind, the key it is
// stored under, and the fields that do not agree, or missing or
// already_exists. A block step that finds one skips the distribution and
// names the record in the node's log, or in its event.
type recordFault struct {
	record, key, fields string
}

// attrs are the fault's attributes on an event.
func (f recordFault) attrs() []sdk.Attribute {
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyRecord, f.record),
		sdk.NewAttribute(types.AttributeKeyKey, f.key),
		sdk.NewAttribute(types.AttributeKeyFields, f.fields),
	}
}

// statusFault is the check that d's records agree with its status
// (Technical reference 6.1), made before a distribution is created, opened,
// approved, made stale or reset: the two rules of types.RecordsDisagree,
// then, for a distribution that is not FINALIZED or CLOSED, that it has no
// claims record, which only finalizing creates (D-222). It returns the
// record that does not agree as a recordFault, or nil when they agree.
// lastFinalizedDay is its type's. It costs one read, of the claims record,
// for a distribution that passes the first two rules. Finalizing makes the
// first two rules itself (recordsFault), and the claims record check last
// (finalizeIfDue).
func (k Keeper) statusFault(ctx context.Context, d types.Distribution, lastFinalizedDay uint32) (*recordFault, error) {
	if f := recordsFault(d, lastFinalizedDay); f != nil || types.IsFinalized(d) {
		return f, nil
	}
	key := collections.Join(d.DistributionType, d.Day)
	if has, err := k.DistributionClaims.Has(ctx, key); err != nil {
		return nil, err
	} else if has {
		return &recordFault{"distribution_claims", distributionKeyString(key), faultAlreadyExists}, nil
	}
	return nil, nil
}

// recordsFault is the check of types.RecordsDisagree, as a recordFault, or
// nil when the records agree. lastFinalizedDay is d's type's.
func recordsFault(d types.Distribution, lastFinalizedDay uint32) *recordFault {
	record, field := types.RecordsDisagree(d, lastFinalizedDay)
	switch record {
	case "":
		return nil
	case "distribution_type":
		return &recordFault{record, d.DistributionType, field}
	default:
		return &recordFault{record, distributionKeyString(collections.Join(d.DistributionType, d.Day)), field}
	}
}

// failedCheck is a check a date failed at finalization or closing: the
// reason its event gives, the name the module's metric counts it under
// (FinalizationCheck* and ClosingCheck* in metrics.go), and what explains
// it, in words, for the node's log and FinalizationPreview.
type failedCheck struct {
	reason, metric, detail string
}

// failedChecks are the checks a date failed, in the order they were made.
type failedChecks []failedCheck

func (f *failedChecks) add(reason, metric, detail string) {
	*f = append(*f, failedCheck{reason: reason, metric: metric, detail: detail})
}

// reasons are the failed checks' reasons for the event, in the order of the
// checks, each listed once even when two checks give it.
func (f failedChecks) reasons() []string {
	out := make([]string, 0, len(f))
	for _, c := range f {
		if !slices.Contains(out, c.reason) {
			out = append(out, c.reason)
		}
	}
	return out
}

// problems are the failed checks as FinalizationPreview gives them: one for
// each reason, in the order of reasons, with the details of every check
// that gave it, separated by "; ". It is the one place a blocked
// distribution's detail is written: the line in the node's log joins the
// problems' details (detail).
func (f failedChecks) problems() []types.FinalizationProblem {
	reasons := f.reasons()
	out := make([]types.FinalizationProblem, 0, len(reasons))
	for _, r := range reasons {
		var parts []string
		for _, c := range f {
			if c.reason == r && c.detail != "" {
				parts = append(parts, c.detail)
			}
		}
		out = append(out, types.FinalizationProblem{Reason: r, Detail: joinDetails(parts)})
	}
	return out
}

// detail is what the line in the node's log gives for the failed checks:
// each problem's detail, in the order of the reasons, separated by "; ".
func (f failedChecks) detail() string {
	problems := f.problems()
	parts := make([]string, 0, len(problems))
	for _, p := range problems {
		parts = append(parts, p.Detail)
	}
	return joinDetails(parts)
}

// finalizeIfDue finalizes an APPROVED date if it is due, and reports whether
// it did (Technical reference 8.5). It is due when all of these hold, checked
// in this order so that a date still in its challenge period costs no read:
//
//  1. block time >= its stored challenge_period_end_time. The end is stored
//     when the date is approved, from finalization.challenge_period in force
//     then (the approve walk; Technical reference 8.4), so a later change to
//     the parameter applies to dates approved after it and never moves a
//     stored end. An extension, a rejection and a close move it later
//     (extendChallengePeriod);
//  2. it is not paused (its type's pause covers its day; D-127);
//  3. its open_challenge_count, kept by filing and the rulings, is 0 (D-48,
//     D-49). The count is on the date the walk already holds, so while it is
//     above 0 the date waits at no read, and its challenges are not read;
//  4. the date before it, if any, was finalized at least
//     finalization.min_interval ago, with the value in force now: the
//     spacing is worked out each block, not stored. The date before is the
//     one finalized just before it in this walk, or else the type's last
//     finalized date, read from the store; the type's first date in code
//     has none;
//  5. its records agree with its status (types.RecordsDisagree): a
//     finalized_height of 0 and a date after last_finalized_day; and the
//     records the checks above need are there: its
//     challenge_period_end_time, and the date before it, FINALIZED or
//     CLOSED, under its own key, with a finalized_time. Otherwise
//     record_mismatch, naming the record;
//  6. the checks at finalization (finalizationChecks): its round record is
//     usable (else record_mismatch), its root, halves and summary are set
//     and match the approved root (types.ApprovedRootMismatch; else
//     approved_root_mismatch), its summary names the algorithm the
//     network's code defines and gives for the date (D-194; else
//     wrong_algorithm, a defensive check, since a node does not start with
//     such a date), its total is within its distribution type's allocation
//     read from the network's code now (readAllocation, D-148, D-197; else
//     allocation_exceeded), and then the network's summary check gives no
//     reason (checkSummary, D-198; else summary_check, with the reasons).
//     Limit rules that fail give limit_unavailable, and a summary check
//     that fails summary_check_unavailable (D-150);
//  7. the date's checks across every type (scheduleFaults, D-165): the
//     allocations of every type with a distribution on the day, and the
//     reward_total of every APPROVED, FINALIZED or CLOSED distribution on
//     the day, this one included, are each within the day's allocation
//     (AllocationForDay; else daily_allocation_exceeded). A day's
//     allocation or another type's allocation that cannot be read gives
//     limit_unavailable;
//  8. the module's finalized total with its reward_total added fits in 256
//     bits (finalizedTotalAfter); one that would not blocks it, with
//     finalized_total_overflow;
//  9. when every other check passes, its challenges themselves, read
//     through ChallengesByDistribution (openChallengeFound): none is OPEN or
//     UNDER_REVIEW. One that is means the count is wrong, and blocks it with
//     record_mismatch, so a wrong count never finalizes a date with an open
//     challenge;
//  10. when every other check passes, the date has no claims record and no
//     claim chunk (claimsRecorded, D-222); else record_mismatch, so
//     finalizing never overwrites what claims have already paid.
//
// The event lists each reason once, in the order of the checks, though
// several checks give record_mismatch and limit_unavailable; the metric
// counts each check that failed under its own name (failedChecks).
//
// A date that fails one of checks 5 to 10 is not finalized and holds back the
// dates after it; it stays APPROVED and is checked again in every later
// block in which it is otherwise due, so rules that work again, a raised
// limit, or a check that passes again, let it finalize with no reset. A
// lowered limit, or a stricter check, keeps it blocked until a challenge is
// upheld and the date reset. The first block that finds it emits
// EventFinalizationBlocked, naming the record for record_mismatch, and sets
// finalization_blocked, so later blocks stay silent (P-13).
//
// The date before it is read after check 3, and its round record only
// after check 5, so a date waiting only on the spacing costs the one read of
// the date before it. A date already flagged finalization_blocked that
// still fails check 5 or 6 stops there: the later checks could only add
// reasons, and nothing is written or emitted for a flagged date, so it costs
// its round record, its candidate root, its own allocation and, if that passes,
// the summary check, each block. A flagged date that passes them goes on to
// the later checks as any other.
//
// Finalizing sets FINALIZED with finalized_height and finalized_time, clears
// finalization_blocked, creates the claims record and emits
// EventDistributionFinalized; a date with no reward leaves (R = 0) is then
// closed through the closing step (finalize). The caller moves
// last_finalized_day.
//
// A STALE or WAITING date never reaches here: it is not APPROVED, so the
// walk stops at it, and an uphold or a reset clears finalization_blocked
// as the date leaves APPROVED.
func (k Keeper) finalizeIfDue(ctx context.Context, s types.DistributionType, in *blockInputs, d *types.Distribution,
	prev func() (*types.Distribution, *recordFault, error),
) (bool, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	if d.ChallengePeriodEndTime != nil && now.Before(*d.ChallengePeriodEndTime) {
		return false, nil
	}
	if types.IsPaused(s, d.Day) || d.OpenChallengeCount > 0 {
		return false, nil
	}
	// The date before it is read only when the date has a challenge period
	// end, so a date that lacks one costs no more read: it is blocked by
	// check 5 whatever the date before it is.
	var pd *types.Distribution
	var prevFault *recordFault
	if d.ChallengePeriodEndTime != nil {
		var err error
		if pd, prevFault, err = prev(); err != nil {
			return false, err
		}
		// The params are read whenever there is a date before it, before
		// its finalized_time is looked at.
		if pd != nil {
			p, err := in.Params(ctx)
			if err != nil {
				return false, err
			}
			if pd.FinalizedTime != nil && now.Before(pd.FinalizedTime.Add(p.Finalization.MinInterval)) {
				return false, nil
			}
		}
	}
	res, err := k.finalizationChecksFor(ctx, s, *d, pd, prevFault, d.FinalizationBlocked)
	if err != nil {
		return false, err
	}
	if len(res.failed) > 0 {
		// Already flagged and still failing: nothing is written or emitted
		// for it, and nothing is logged again.
		if d.FinalizationBlocked {
			return false, nil
		}
		d.FinalizationBlocked = true
		if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
			return false, err
		}
		attrs := append(distributionAttrs(*d),
			sdk.NewAttribute(types.AttributeKeyReason, strings.Join(res.failed.reasons(), ",")),
			sdk.NewAttribute(types.AttributeKeyRewardTotal, rewardTotalString(*d)),
			sdk.NewAttribute(types.AttributeKeyRoot, hex.EncodeToString(res.round.ApprovedRoot)),
			sdk.NewAttribute(types.AttributeKeySummaryRoot, hex.EncodeToString(d.SummaryRoot)),
			sdk.NewAttribute(types.AttributeKeyRewardsRoot, hex.EncodeToString(d.RewardsRoot)))
		if res.fault != nil {
			attrs = append(attrs, res.fault.attrs()...)
		}
		attrs = append(attrs, res.own.attrs()...)
		attrs = append(attrs, res.sched.attrs()...)
		if res.finalized == nil {
			attrs = append(attrs, sdk.NewAttribute(types.AttributeKeyFinalizedTotal, res.finalizedTotal))
		}
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeFinalizationBlocked, attrs...))
		k.logBlocked(LogStepFinalization, *d, res.failed.reasons(), res.failed.detail())
		recordFinalizationBlocked(ctx, d.DistributionType, res.failed, res.own, res.sched)
		return false, nil
	}
	return true, k.finalize(ctx, d, res.own.allocation, sdkmath.NewIntFromBigInt(res.finalized))
}

// finalizationResult is what the checks at finalization found for a date
// (finalizationChecksFor): the checks it failed, in the order they were
// made, and what the event reports.
type finalizationResult struct {
	failed failedChecks
	// round is the date's current round record, as read; fault the record
	// that check 5 found missing or wrong, if any.
	round     types.DistributionRound
	fault     *recordFault
	own       finalizationCheck
	sched     scheduleCheck
	finalized *big.Int
	// finalizedTotal is the module's finalized_total as check 8 read it,
	// "0" when unset, for the event and the detail.
	finalizedTotal string
}

// finalizationChecksFor makes checks 5 to 10 of finalizeIfDue on an
// APPROVED date, in that order, and only reads: it writes, emits and logs
// nothing, so FinalizationPreview runs it as it is. pd is the date before
// it, or nil when it has none or it was not read; prevFault the record
// that reading it found missing or wrong. The checks of whether the date is
// due (its challenge period, a pause, its open challenges and the spacing)
// are not here. With stopEarly, for a date already flagged
// finalization_blocked, a date that fails check 5 or 6 stops there: nothing
// is written or emitted for it, so the later checks would change nothing.
// Otherwise every check that can be made is made, except checks 9 and 10,
// which are made only when every other passes.
func (k Keeper) finalizationChecksFor(ctx context.Context, s types.DistributionType, d types.Distribution, pd *types.Distribution, prevFault *recordFault,
	stopEarly bool,
) (finalizationResult, error) {
	var res finalizationResult
	switch {
	case d.ChallengePeriodEndTime == nil:
		res.fault = &recordFault{"distribution", distributionKeyString(collections.Join(d.DistributionType, d.Day)), "challenge_period_end_time"}
	case prevFault != nil:
		res.fault = prevFault
	case pd != nil && pd.FinalizedTime == nil:
		res.fault = &recordFault{"distribution", distributionKeyString(collections.Join(pd.DistributionType, pd.Day)), "finalized_time"}
	default:
		res.fault = recordsFault(d, s.LastFinalizedDay)
	}
	if res.fault != nil {
		res.failed.add(types.BlockedRecordMismatch, FinalizationCheckRecordMismatch, res.fault.detail())
	}
	round, roundFault, err := k.roundRecord(ctx, d)
	if err != nil {
		return res, err
	}
	res.round = round
	own, err := k.finalizationChecks(ctx, d, round, roundFault)
	if err != nil {
		return res, err
	}
	res.own = own
	res.failed = append(res.failed, own.failed...)
	if stopEarly && len(res.failed) > 0 {
		return res, nil
	}
	if res.sched, err = k.scheduleFaults(ctx, d, own.allocation, own.allocationFault); err != nil {
		return res, err
	}
	res.failed = append(res.failed, res.sched.failed...)
	if res.finalized, res.finalizedTotal, err = k.finalizedTotalAfter(ctx, d); err != nil {
		return res, err
	}
	if res.finalized == nil {
		res.failed.add(types.BlockedFinalizedTotalOverflow, FinalizationCheckFinalizedTotalOverflow,
			fmt.Sprintf("the module's finalized_total, %s, with reward_total %s added would not fit in 256 bits",
				k.coinTextOf(res.finalizedTotal), k.coinText(rewardTotalOf(d))))
	}
	// finalizeIfDue never gets here with open challenges counted; a
	// FinalizationPreview of such a date leaves the check out, since it is
	// not due.
	if len(res.failed) == 0 && d.OpenChallengeCount == 0 {
		open, err := k.openChallengeFound(ctx, d)
		if err != nil {
			return res, err
		}
		if open != nil {
			res.failed.add(types.BlockedRecordMismatch, FinalizationCheckOpenChallengeMismatch,
				fmt.Sprintf("challenge %d on it is %s, but its open_challenge_count is 0", open.Id, open.Status.ShortName()))
		}
	}
	if len(res.failed) == 0 {
		// Claims are never started twice (D-222): finalizing never
		// overwrites what claims have already paid.
		key := collections.Join(d.DistributionType, d.Day)
		recorded, err := k.claimsRecorded(ctx, key)
		if err != nil {
			return res, err
		}
		if recorded != "" {
			res.failed.add(types.BlockedRecordMismatch, FinalizationCheckClaimsAlreadyRecorded,
				fmt.Sprintf("%s %s: %s", recorded, distributionKeyString(key), faultAlreadyExists))
		}
	}
	return res, nil
}

// rewardTotalOf is a distribution's summary.reward_total, unset when it has
// no summary.
func rewardTotalOf(d types.Distribution) sdkmath.Int {
	if d.Summary == nil {
		return sdkmath.Int{}
	}
	return d.Summary.RewardTotal
}

// openChallengeFound reads a date's challenges through
// ChallengesByDistribution, in id order, and returns the first that is OPEN
// or UNDER_REVIEW, or nil, stopping at the first that is (D-49). finalizeIfDue asks
// only when the date's open_challenge_count is 0 and every other check
// passes, so it runs in the block that finalizes the date, or while this
// check alone blocks it. Its cost is one read of the index and one of each
// challenge the date has had, every one of which took a bond. An index
// entry with no challenge, or a challenge of another date, is skipped: the
// CheckChallenges invariant reports it.
func (k Keeper) openChallengeFound(ctx context.Context, d types.Distribution) (*types.Challenge, error) {
	var found *types.Challenge
	err := k.ChallengesByDistribution.Walk(ctx, collections.NewSuperPrefixedTripleRange[string, uint32, uint64](d.DistributionType, d.Day),
		func(key collections.Triple[string, uint32, uint64]) (bool, error) {
			c, err := k.Challenges.Get(ctx, key.K3())
			if errors.Is(err, collections.ErrNotFound) {
				return false, nil
			}
			if err != nil {
				return true, err
			}
			if c.DistributionType == d.DistributionType && c.Day == d.Day && types.IsUnresolved(c.Status) {
				found = &c
				return true, nil
			}
			return false, nil
		})
	return found, err
}

// rewardTotalString is a distribution's summary.reward_total for an event,
// "" when it has no summary.
func rewardTotalString(d types.Distribution) string {
	if d.Summary == nil || d.Summary.RewardTotal.IsNil() {
		return ""
	}
	return d.Summary.RewardTotal.String()
}

// finalizedTotalAfter is the module's finalized total with d's reward_total
// added, worked out in big.Int, or nil when it would not fit in 256 bits
// (BlockedFinalizedTotalOverflow): each term fits, but their sum need not,
// and math.Int's Add would panic and halt the chain. A total that would not
// fit blocks the date's finalization; it is never wrapped or capped. It
// also returns the finalized total it read, "0" when unset, so the event
// and the detail need no read of their own.
func (k Keeper) finalizedTotalAfter(ctx context.Context, d types.Distribution) (*big.Int, string, error) {
	totals, err := k.GetModuleTotals(ctx)
	if err != nil {
		return nil, "", err
	}
	sum, before := new(big.Int), "0"
	if !totals.FinalizedTotal.IsNil() {
		sum.Set(totals.FinalizedTotal.BigInt())
		before = totals.FinalizedTotal.String()
	}
	if d.Summary != nil && !d.Summary.RewardTotal.IsNil() {
		sum.Add(sum, d.Summary.RewardTotal.BigInt())
	}
	if sum.BitLen() > sdkmath.MaxBitLen {
		return nil, before, nil
	}
	return sum, before, nil
}

// finalizationCheck is what finalizationChecks found for a date: the
// checks that block finalization, in the order they were made, and the
// values the event reports.
type finalizationCheck struct {
	failed failedChecks
	// allocation is the distribution type's allocation for the date, set
	// when it was read (allocationFault nil).
	allocation      sdkmath.Int
	allocationFault *types.LimitError
	// summaryReasons are the reasons the network's summary check gave;
	// fault is the failure of the limit rules or of the summary check, if
	// either failed.
	summaryReasons []string
	fault          *types.LimitError
}

// attrs are the check's values for EventFinalizationBlocked: the
// distribution type's allocation when it was read, the summary check's
// reasons when it gave any, and which of the network's limit rules and
// summary check failed, and why, when one did.
func (c finalizationCheck) attrs() []sdk.Attribute {
	var attrs []sdk.Attribute
	if c.allocationFault == nil {
		attrs = append(attrs, allocationAttr(c.allocation))
	}
	if len(c.summaryReasons) > 0 {
		attrs = append(attrs, sdk.NewAttribute(types.AttributeKeySummaryCheckReasons, strings.Join(c.summaryReasons, ",")))
	}
	if c.fault != nil {
		attrs = append(attrs,
			sdk.NewAttribute(types.AttributeKeyLimitSource, c.fault.Source),
			sdk.NewAttribute(types.AttributeKeyLimitReason, c.fault.Reason),
			sdk.NewAttribute(types.AttributeKeyLimitDetail, c.fault.Detail))
	}
	return attrs
}

// finalizationChecks makes the checks at finalization of an APPROVED date,
// in the order the event lists them: its round record can be used
// (roundFault, from roundRecord); its root, summary_root, rewards_root and
// summary are set and match the approved root, read with the candidate root of
// the round's approved root (approvedRootFault; approved_root_mismatch);
// its summary names the algorithm the network's code defines and gives for
// the date (D-194); its total is within its distribution type's allocation
// read now (readAllocation, D-197); and the network's summary check, asked
// only when the total is within the allocation, gives no reason
// (checkSummary, D-198). Limit rules that fail give limit_unavailable, and
// a summary check that fails summary_check_unavailable (D-150). A date with
// no summary is blocked by the
// approved root check, and its algorithm, allocation and summary check are
// not asked. Approval and voting never write the first two faults; the
// checks are there so a faulty record is never paid. The limit rules and
// the summary check are code a software upgrade can change, so the last
// three can hold a date that passed them when it was approved. err is a
// failed store read only.
//
// A date blocked by a round record or a root mismatch is a fault to repair,
// not a state genesis accepts. A chain holding one exports, and that export
// does not import: genesis validation refuses both (no round record for the
// date's round, ErrApprovedRootMismatch), because it accepts only states
// that satisfy the invariants, and the invariant that validates an export
// reports it. This is kept on purpose. A date blocked only by its limits
// or its summary check imports: nothing about them is stored, so genesis has
// nothing to compare. A blocked date is cleared by repairing its record,
// the rules or the check in a software upgrade, or by a challenge that is
// upheld and a reset: the uphold makes it STALE and clears
// finalization_blocked (only an APPROVED date may carry it, and genesis
// refuses any other that does), and the reset clears its approval, after
// which its state imports again. EventFinalizationBlocked is emitted once,
// in the first block in which the date is due and fails, with that block's
// reasons; finalization_blocked then keeps it silent, and it is not emitted
// again if the reasons change.
func (k Keeper) finalizationChecks(ctx context.Context, d types.Distribution, round types.DistributionRound, roundFault string) (finalizationCheck, error) {
	var c finalizationCheck
	if roundFault != "" {
		f := recordFault{"round", roundKeyString(collections.Join3(d.DistributionType, d.Day, d.Round)), roundFault}
		c.failed.add(types.BlockedRecordMismatch, FinalizationCheckRoundRecord, f.detail())
	} else {
		fields, err := k.approvedRootFault(ctx, d, round)
		if err != nil {
			return c, err
		}
		if fields != "" {
			c.failed.add(types.BlockedApprovedRootMismatch, FinalizationCheckApprovedRootMismatch,
				"it does not match its round's approved root: "+fields)
		}
	}
	if d.Summary == nil {
		if roundFault != "" {
			c.failed.add(types.BlockedApprovedRootMismatch, FinalizationCheckApprovedRootMismatch, "it has no summary")
		}
		return c, nil
	}
	if k.defs.CheckAlgorithmFor(d.Summary.Algorithm, d.Day) != nil {
		code, found := k.defs.AlgorithmFor(d.Day)
		c.failed.add(types.BlockedWrongAlgorithm, FinalizationCheckAlgorithmMismatch, algorithmDetail(d.Summary.Algorithm, code, found))
	}
	allocation, err := k.readAllocation(ctx, d.DistributionType, d.Day)
	if err != nil {
		le, ok := types.AsLimitError(err)
		if !ok {
			return c, err
		}
		c.allocationFault, c.fault = le, le
		c.failed.add(types.BlockedLimitUnavailable, FinalizationCheckLimitUnavailable, limitFaultDetail(le, "the type's allocation"))
		return c, nil
	}
	c.allocation = allocation
	if types.CheckAllocation(d.Summary.RewardTotal, allocation) != nil {
		c.failed.add(types.BlockedAllocationExceeded, FinalizationCheckAllocationExceeded, k.allocationDetail(d.Summary.RewardTotal, allocation))
		return c, nil
	}
	reasons, err := k.checkSummary(ctx, d.DistributionType, d.Day, *d.Summary)
	if err != nil {
		le, ok := types.AsLimitError(err)
		if !ok {
			return c, err
		}
		c.fault = le
		c.failed.add(types.BlockedSummaryCheckUnavailable, FinalizationCheckLimitUnavailable, limitFaultDetail(le, ""))
		return c, nil
	}
	if len(reasons) > 0 {
		c.summaryReasons = reasons
		c.failed.add(types.BlockedSummaryCheck, FinalizationCheckSummaryCheck, summaryReasonsDetail(reasons))
	}
	return c, nil
}

// approvedRootFault is the check that d matches its approved root
// (types.ApprovedRootMismatch), the one shared by finalization, claims and
// the invariants: it reads the candidate root of round's approved root, the
// distribution's current round, and names the checks that fail, or returns
// "". round must be d's current round record, usable. A distribution
// without root, summary_root, rewards_root and summary fails it too.
func (k Keeper) approvedRootFault(ctx context.Context, d types.Distribution, round types.DistributionRound) (string, error) {
	var voted *types.CandidateRoot
	if len(round.ApprovedRoot) != 0 {
		vr, err := k.CandidateRoots.Get(ctx, collections.Join4(d.DistributionType, d.Day, d.Round, round.ApprovedRoot))
		switch {
		case errors.Is(err, collections.ErrNotFound):
		case err != nil:
			return "", err
		default:
			voted = &vr
		}
	}
	return types.ApprovedRootMismatch(d, round, voted), nil
}

// scheduleCheck is what scheduleFaults found for a date: the checks that
// block finalization, and the values the event reports.
type scheduleCheck struct {
	failed      failedChecks
	forDay      *big.Int // the day's allocation, every type together, when read
	allocations *big.Int // the allocations' sum, when every one was read
	approved    *big.Int // the approved, finalized and closed reward_totals' sum
	fault       *types.LimitError
	// faultOf names what could not be read: the date's allocation, or
	// another type's.
	faultOf string
}

// attrs are the check's values for EventFinalizationBlocked, whatever
// blocked the date: the day's allocation and the types' allocations' sum
// when they were worked out, the approved totals' sum, and why the day's
// allocation or another type's could not be read.
func (c scheduleCheck) attrs() []sdk.Attribute {
	var attrs []sdk.Attribute
	if c.forDay != nil {
		attrs = append(attrs, sdk.NewAttribute(types.AttributeKeyAllocationForDate, c.forDay.String()))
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
// (D-165): with S the day's allocation, every type together
// (AllocationForDay), the sum of the distribution type allocations of every
// defined type with a distribution on the day, and the sum of the
// reward_total of every APPROVED, FINALIZED or CLOSED distribution on the
// day, this one included, must each be at most S
// (BlockedDailyAllocationExceeded). S, or another type's allocation, that
// cannot be read is BlockedLimitUnavailable. This date's own allocation
// is allocation, already read; when it could not be read (allocationFault)
// the date is blocked by check 5 and the allocations' sum is not worked out.
//
// It reads one distribution record per defined type, and the allocation of
// each other type with a distribution on the day, at each finalization
// check.
// Amounts are exact integers. The sums are worked out and compared in
// big.Int, never math.Int: each term fits in 256 bits but a sum of several
// need not, and math.Int's Add would panic in the block step. A sum that
// would not fit is simply over the day's allocation, which does fit.
func (k Keeper) scheduleFaults(ctx context.Context, d types.Distribution, allocation sdkmath.Int, allocationFault *types.LimitError) (scheduleCheck, error) {
	c := scheduleCheck{approved: new(big.Int)}
	allocations := new(big.Int)
	allocationsKnown := allocationFault == nil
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
		if other.Status.ApprovedOrLater() && other.Summary != nil && !other.Summary.RewardTotal.IsNil() {
			c.approved.Add(c.approved, other.Summary.RewardTotal.BigInt())
		}
		if !allocationsKnown {
			continue
		}
		if t.Id == d.DistributionType {
			addAmount(allocations, allocation)
			continue
		}
		ol, err := k.readAllocation(ctx, t.Id, d.Day)
		if err != nil {
			lf, ok := types.AsLimitError(err)
			if !ok {
				return c, err
			}
			allocationsKnown = false
			if c.fault == nil {
				c.fault, c.faultOf = lf, "the allocation of type "+t.Id
			}
			continue
		}
		addAmount(allocations, ol)
	}
	if allocationsKnown {
		c.allocations = allocations
	}
	s, err := k.readAllocationForDay(ctx, d.Day)
	if err != nil {
		lf, ok := types.AsLimitError(err)
		if !ok {
			return c, err
		}
		c.fault, c.faultOf = lf, "the date's allocation"
		c.failed.add(types.BlockedLimitUnavailable, FinalizationCheckScheduleUnavailable, limitFaultDetail(lf, c.faultOf))
		return c, nil
	}
	c.forDay = s.BigInt()
	if c.fault != nil {
		c.failed.add(types.BlockedLimitUnavailable, FinalizationCheckScheduleUnavailable, limitFaultDetail(c.fault, c.faultOf))
	}
	var over []string
	if c.allocations != nil && c.allocations.Cmp(c.forDay) > 0 {
		over = append(over, "the types' allocations together, "+k.bigCoinText(c.allocations))
	}
	if c.approved.Cmp(c.forDay) > 0 {
		over = append(over, "the approved, finalized and closed reward_totals together, "+k.bigCoinText(c.approved))
	}
	if len(over) > 0 {
		c.failed.add(types.BlockedDailyAllocationExceeded, FinalizationCheckScheduledEmissionExceeded,
			fmt.Sprintf("%s over the date's allocation, %s", strings.Join(over, ", and "), k.bigCoinText(c.forDay)))
	}
	return c, nil
}

// addAmount adds a, which may be nil (unset), to sum.
func addAmount(sum *big.Int, a sdkmath.Int) {
	if !a.IsNil() {
		sum.Add(sum, a.BigInt())
	}
}

// finalize finalizes a due date (finalizeIfDue) with the distribution type's
// allocation it was checked against (Technical reference 8.5): FINALIZED,
// finalized in this block, finalization_blocked cleared, the module's
// finalized total set to finalized, the total with its reward_total added
// (finalizedTotalAfter, D-166); its claims record created with nothing
// claimed (D-222); EventDistributionFinalized with the allocation. A date
// with no reward leaves (R = 0) is then closed at once through the closing
// step, with the same checks (closeDistribution): CLOSED in this block too,
// or left FINALIZED with EventClosingBlocked. d is left as stored.
func (k Keeper) finalize(ctx context.Context, d *types.Distribution, allocation sdkmath.Int, finalized sdkmath.Int) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	totals, err := k.GetModuleTotals(ctx)
	if err != nil {
		return err
	}
	totals.FinalizedTotal = finalized
	if err := k.ModuleTotals.Set(ctx, totals); err != nil {
		return err
	}
	key := collections.Join(d.DistributionType, d.Day)
	d.Status = types.StatusFinalized
	d.FinalizedHeight, d.FinalizedTime = sdkCtx.BlockHeight(), types.TimeRef(sdkCtx.BlockTime().UTC())
	d.FinalizationBlocked = false
	if err := k.Distributions.Set(ctx, key, *d); err != nil {
		return err
	}
	if err := k.DistributionClaims.Set(ctx, key, types.NewDistributionClaims(d.DistributionType, d.Day)); err != nil {
		return err
	}
	// finalizeIfDue checked that the summary is set.
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionFinalized, append(append(distributionAttrs(*d),
		sdk.NewAttribute(types.AttributeKeyRewardCount, strconv.FormatUint(d.Summary.RewardCount, 10)),
		sdk.NewAttribute(types.AttributeKeyRewardTotal, d.Summary.RewardTotal.String())),
		allocationAttr(allocation))...))
	countType(ctx, MetricDistributionFinalized, d.DistributionType, 1)
	if d.Summary.RewardCount == 0 {
		_, closed, err := k.closeDistribution(ctx, key)
		if err != nil {
			return err
		}
		*d = closed
	}
	return nil
}

// claimsRecorded says whether a date has a claims record or any claim
// chunk: the check that claims are never started twice (D-222). It gives
// the kind of record found, distribution_claims or claim_chunk, or "". It
// reads the claims record and at most one chunk key.
func (k Keeper) claimsRecorded(ctx context.Context, key collections.Pair[string, uint32]) (string, error) {
	if has, err := k.DistributionClaims.Has(ctx, key); err != nil || has {
		if has {
			return "distribution_claims", nil
		}
		return "", err
	}
	chunk, err := k.hasClaimChunk(ctx, key.K1(), key.K2())
	if err != nil || !chunk {
		return "", err
	}
	return "claim_chunk", nil
}

// approvePass is walk 2: from the from-th date of the walk (the first not
// finalized in this block) it skips APPROVED dates and tallies the first
// date that is not, if it is VOTING, its next tally is due and it is not
// paused, after checking again that its minimum voting period and the
// approval spacing have passed (tallyMinimumsPassed). It tallies at most
// one date, so a type has at most one approval per block: with
// approval.min_interval 0 the next date is tallied in the next block. It
// reads no date after the first that is not APPROVED, and an approval
// changes no other date: the next date's tally is held back by the spacing
// (D-13) when it comes due.
func (k Keeper) approvePass(ctx context.Context, s types.DistributionType, in *blockInputs, dates *typeDates, from int) error {
	now := sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	dates.step = LogStepTally
	for i := from; ; i++ {
		d, err := dates.at(ctx, i)
		if err != nil || d == nil {
			return err
		}
		if d.Status == types.StatusApproved {
			continue
		}
		if d.Status != types.StatusVoting {
			return nil
		}
		if d.NextTallyTime == nil {
			// A mismatch between records the design never produces: the date
			// is left as it is, without a panic.
			k.logRecordMismatch(ctx, LogStepTally, *d, recordFault{"distribution", distributionKeyString(collections.Join(d.DistributionType, d.Day)), "next_tally_time"})
			return nil
		}
		if now.Before(*d.NextTallyTime) || types.IsPaused(s, d.Day) {
			return nil
		}
		// Its records must agree with its status before it is tallied
		// (Technical reference 6.1): if not, it is not tallied, and the
		// node's log names the record.
		if f, err := k.statusFault(ctx, *d, s.LastFinalizedDay); err != nil || f != nil {
			if f != nil {
				k.logRecordMismatch(ctx, LogStepTally, *d, *f)
			}
			return err
		}
		var prev *types.Distribution
		if i > 0 {
			if prev, err = dates.at(ctx, i-1); err != nil {
				return err
			}
		}
		p, err := in.Params(ctx)
		if err != nil {
			return err
		}
		passed, err := k.tallyMinimumsPassed(ctx, p, d, prev)
		if err != nil || !passed {
			return err
		}
		// An approval changes no other date: a later date's tally checks
		// the spacing again when it comes due (tallyMinimumsPassed).
		_, err = k.tallyDistribution(ctx, p, in.Weights(), d)
		return err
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
// If the date's round record, or the previous date's records when they
// count, are missing or wrong, it returns false and writes nothing: the date
// is not tallied, and the node's log names the record (logRecordMismatch).
func (k Keeper) tallyMinimumsPassed(ctx context.Context, p types.Params, d *types.Distribution, prev *types.Distribution) (bool, error) {
	now := sdk.UnwrapSDKContext(ctx).BlockTime().UTC()
	round, fault, err := k.currentRound(ctx, *d)
	if err != nil {
		return false, err
	}
	if fault != nil {
		k.logRecordMismatch(ctx, LogStepTally, *d, *fault)
		return false, nil
	}
	due := round.OpenedTime.Add(p.Approval.VotingPeriod - k.config.Approval.VotingPeriodTolerance)
	prevApproved, ok, fault, err := k.previousApprovedTime(ctx, *d, prev)
	if err != nil {
		return false, err
	}
	if fault != nil {
		k.logRecordMismatch(ctx, LogStepTally, *d, *fault)
		return false, nil
	}
	if ok {
		if spacing := prevApproved.Add(p.Approval.MinInterval); spacing.After(due) {
			due = spacing
		}
	}
	if !now.Before(due) {
		return true, nil
	}
	d.NextTallyTime = types.TimeRef(due)
	return false, k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d)
}

// currentRound returns the record of a distribution's current round, which
// opening writes, or the fault that keeps it from being used. A record that
// is missing, or whose type, date or round differ from its key, is a state
// fault the design never produces: the caller writes it to the node's log
// and leaves the date alone in this block. A failed read is an error.
func (k Keeper) currentRound(ctx context.Context, d types.Distribution) (types.DistributionRound, *recordFault, error) {
	r, fault, err := k.roundRecord(ctx, d)
	if err != nil {
		return r, nil, err
	}
	if fault != "" {
		return r, &recordFault{"round", roundKeyString(collections.Join3(d.DistributionType, d.Day, d.Round)), fault}, nil
	}
	return r, nil, nil
}

// roundRecord reads a distribution's current round record and says what is
// wrong with it, if anything, without reporting it: "missing", or the fields
// that differ from its key (roundKeyMismatch); "" when it can be used.
func (k Keeper) roundRecord(ctx context.Context, d types.Distribution) (types.DistributionRound, string, error) {
	key := collections.Join3(d.DistributionType, d.Day, d.Round)
	r, err := k.DistributionRounds.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		return r, faultMissing, nil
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
// fault is set when the previous date read from the store does not match
// its key, or is approved or later and its round record cannot be used
// (currentRound) or has no approved_time: the caller leaves d alone and
// writes the fault to the node's log, naming d, the date it skips; the
// fault's key names the previous date's record.
func (k Keeper) previousApprovedTime(ctx context.Context, d types.Distribution, prev *types.Distribution) (approvedTime time.Time, approved bool, fault *recordFault, err error) {
	var pd types.Distribution
	switch {
	case prev != nil && prev.Day+1 == d.Day:
		pd = *prev
	case d.Day > 0 && (prev == nil || prev.Day+1 < d.Day):
		key := collections.Join(d.DistributionType, d.Day-1)
		pd, err = k.Distributions.Get(ctx, key)
		if errors.Is(err, collections.ErrNotFound) {
			return time.Time{}, false, nil, nil
		}
		if err != nil {
			return time.Time{}, false, nil, err
		}
		if fields := distributionKeyMismatch(key, pd); fields != "" {
			return time.Time{}, false, &recordFault{"distribution", distributionKeyString(key), fields}, nil
		}
	default:
		return time.Time{}, false, nil, nil
	}
	if !pd.Status.ApprovedOrLater() {
		return time.Time{}, false, nil, nil
	}
	r, fault, err := k.currentRound(ctx, pd)
	if err != nil || fault != nil {
		return time.Time{}, false, fault, err
	}
	if r.ApprovedTime == nil {
		return time.Time{}, false, &recordFault{"round", roundKeyString(collections.Join3(pd.DistributionType, pd.Day, pd.Round)), "approved_time"}, nil
	}
	return *r.ApprovedTime, true, nil, nil
}

// openPass is walk 3: from the from-th date of the walk it opens each
// WAITING date, stopping at the first STALE one. It must look past VOTING
// and APPROVED dates for the WAITING ones after them, such as the date
// created in this block, so it reads to the first STALE date or the type's
// newest date.
func (k Keeper) openPass(ctx context.Context, s types.DistributionType, in *blockInputs, dates *typeDates, from int) error {
	dates.step = LogStepOpening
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
		p, err := in.Params(ctx)
		if err != nil {
			return err
		}
		stop, err := k.openDistribution(ctx, s, d, p, prev)
		if err != nil || stop {
			return err
		}
	}
}

// openDistribution opens voting on a WAITING date (D-117, D-118): round + 1,
// VOTING, a new round record opened in this block, and next_tally_time from
// three terms (D-12, D-13, D-35). The catch-up term counts only when the
// previous date is approved or later, from its round record. A reopened date
// gets a full voting period from reopening. Lockstep, which is deferred and
// must be off in the config, would add a condition here (Q-4).
//
// It does not open the date, and reports that the open walk stops there
// (stop), when its records contradict its status (Technical reference 6.1)
// or a round record already exists for the round it would open, so an
// earlier round is never overwritten. It does not open the date either, and
// the walk goes on, when the previous date is approved and its round record
// cannot be used. Each is written to the node's log, naming the record
// (logRecordMismatch), in every block until the record is corrected.
func (k Keeper) openDistribution(ctx context.Context, s types.DistributionType, d *types.Distribution, p types.Params, prev *types.Distribution) (stop bool, err error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	if f, err := k.statusFault(ctx, *d, s.LastFinalizedDay); err != nil {
		return false, err
	} else if f != nil {
		k.logRecordMismatch(ctx, LogStepOpening, *d, *f)
		return true, nil
	}
	next := collections.Join3(d.DistributionType, d.Day, d.Round+1)
	if has, err := k.DistributionRounds.Has(ctx, next); err != nil {
		return false, err
	} else if has {
		k.logRecordMismatch(ctx, LogStepOpening, *d, recordFault{"round", roundKeyString(next), faultAlreadyExists})
		return true, nil
	}
	prevApproved, ok, fault, err := k.previousApprovedTime(ctx, *d, prev)
	if err != nil {
		return false, err
	}
	if fault != nil {
		k.logRecordMismatch(ctx, LogStepOpening, *d, *fault)
		return false, nil
	}
	var catchup *time.Time
	if ok {
		catchup = &prevApproved
	}
	d.Status = types.StatusVoting
	d.Round++
	d.NextTallyTime = types.TimeRef(types.NextTallyTimeAtOpening(d.Day, now, p.Approval, k.config.Approval.VotingPeriodTolerance, catchup))
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
		return false, err
	}
	round := types.DistributionRound{
		DistributionType: d.DistributionType, Day: d.Day, Round: d.Round,
		OpenedHeight: sdkCtx.BlockHeight(), OpenedTime: now,
	}
	if err := k.DistributionRounds.Set(ctx, collections.Join3(d.DistributionType, d.Day, d.Round), round); err != nil {
		return false, err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionOpened, append(distributionAttrs(*d),
		sdk.NewAttribute(types.AttributeKeyNextTallyTime, formatTime(*d.NextTallyTime)))...))
	countType(ctx, MetricDistributionOpened, d.DistributionType, 1)
	return false, nil
}

// formatTime is the event form of a time: RFC 3339 in UTC.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// formatOptionalTime formats an optional time, "" when it is unset.
func formatOptionalTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return formatTime(*t)
}
