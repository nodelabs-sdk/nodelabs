package keeper

import (
	"context"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Pausing, resuming and reset (Technical reference 7.5; D-30 to D-38, D-119,
// D-127, D-140), and the staleness an uphold causes (D-32, D-116). Each
// handler repeats ValidateBasic's checks, then checks the reason's length
// against limits.max_reason_bytes, the type, the signer's grant and the
// state. None is fee-exempt.

// PauseDistributions pauses a type's dates from effective_day on, every date
// when none is given (D-127). A pause blocks approval, finalization and
// claims of the dates it covers; voting, challenges and
// opening go on. An unpaused type is paused from the date. A paused type's
// date may only move earlier, covering more (ErrAlreadyPaused otherwise); the
// same date changes nothing and emits nothing. Signer must hold
// distribution.pause.
func (ms msgServer) PauseDistributions(ctx context.Context, msg *types.MsgPauseDistributions) (resp *types.MsgPauseDistributionsResponse, rerr error) {
	defer trackMsg(ctx, "PauseDistributions", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	if err := types.ValidateReason(msg.Reason, k.config.Limits.MaxReasonBytes, false); err != nil {
		return nil, err
	}
	from, _ := msg.FromDay()
	s, err := k.typeStateFor(ctx, msg.Signer, types.ActionDistributionPause, msg.DistributionType)
	if err != nil {
		return nil, err
	}
	previous := ""
	if p := s.Pause; p != nil {
		switch {
		case from > p.FromDay:
			return nil, types.ErrAlreadyPaused.Wrapf("%s is paused from %s: a pause can only move earlier; resume to move it later",
				msg.DistributionType, pauseDate(p.FromDay))
		case from == p.FromDay:
			return &types.MsgPauseDistributionsResponse{}, nil
		}
		previous = optionalDate(p.FromDay)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	s.Pause = &types.DistributionTypePause{
		FromDay: from, UpdatedHeight: sdkCtx.BlockHeight(), UpdatedTime: sdkCtx.BlockTime().UTC(),
		UpdatedBy: msg.Signer, Reason: msg.Reason,
	}
	if err := k.DistributionTypes.Set(ctx, s.Id, s); err != nil {
		return nil, err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionsPaused,
		sdk.NewAttribute(types.AttributeKeyDistributionType, s.Id),
		sdk.NewAttribute(types.AttributeKeyEffectiveDay, optionalDate(from)),
		sdk.NewAttribute(types.AttributeKeyPreviousEffectiveDay, previous),
		sdk.NewAttribute(types.AttributeKeySigner, msg.Signer),
		sdk.NewAttribute(types.AttributeKeyReason, msg.Reason)))
	return &types.MsgPauseDistributionsResponse{}, nil
}

// ResumeDistributions lifts a type's pause, or with effective_day moves it
// to that later date (D-37, D-38, D-127): ErrNotPaused if the type is not
// paused, ErrInvalidResumeDate if the date is not later than the pause's,
// ErrInvalidDuration if extend is above extensions.resume.max. Lifting
// releases every date from the pause's; moving releases those from the
// pause's to the day before the new one. Each released date after
// last_finalized_day is held until m = now + MAX(extend,
// extensions.resume.min) (D-52): a VOTING date's next_tally_time and an
// APPROVED date's challenge_period_end_time move to m if that is later. The
// extension is applied once, here, and not stored. Each APPROVED date whose
// end moved also gets EventChallengePeriodExtended with cause resume. A
// resume to a date at or before the first unfinalized one releases only
// finalized dates and moves no time. Signer must hold distribution.resume.
//
// It reads the released dates after last_finalized_day up to the first STALE
// one: after a STALE date there is no VOTING or APPROVED date (an uphold
// makes them all stale, and the open walk stops at a stale date), so none
// has a time to move. That is at most the type's unfinalized dates.
func (ms msgServer) ResumeDistributions(ctx context.Context, msg *types.MsgResumeDistributions) (resp *types.MsgResumeDistributionsResponse, rerr error) {
	defer trackMsg(ctx, "ResumeDistributions", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	if err := types.ValidateReason(msg.Reason, k.config.Limits.MaxReasonBytes, false); err != nil {
		return nil, err
	}
	if msg.Extend > k.config.Extensions.Resume.Max {
		return nil, types.ErrInvalidDuration.Wrapf("extend %s is more than extensions.resume.max %s", msg.Extend, k.config.Extensions.Resume.Max)
	}
	to, moved, _ := msg.ToDay()
	s, err := k.typeStateFor(ctx, msg.Signer, types.ActionDistributionResume, msg.DistributionType)
	if err != nil {
		return nil, err
	}
	p := s.Pause
	if p == nil {
		return nil, types.ErrNotPaused.Wrapf("%s is not paused", msg.DistributionType)
	}
	if moved && to <= p.FromDay {
		return nil, types.ErrInvalidResumeDate.Wrapf("%s is paused from %s: a resume to %s releases nothing",
			msg.DistributionType, pauseDate(p.FromDay), msg.EffectiveDay)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	releasedFrom := p.FromDay
	releasedTo := ""
	if moved {
		releasedTo = types.DateFromDay(to - 1)
		s.Pause = &types.DistributionTypePause{
			FromDay: to, UpdatedHeight: sdkCtx.BlockHeight(), UpdatedTime: now, UpdatedBy: msg.Signer, Reason: msg.Reason,
		}
	} else {
		s.Pause = nil
	}
	if err := k.DistributionTypes.Set(ctx, s.Id, s); err != nil {
		return nil, err
	}

	hold := msg.Extend
	if hold < k.config.Extensions.Resume.Min {
		hold = k.config.Extensions.Resume.Min
	}
	m := now.Add(hold)
	first := releasedFrom
	if first <= s.LastFinalizedDay {
		first = s.LastFinalizedDay + 1
	}
	rng := collections.NewPrefixedPairRange[string, uint32](s.Id).StartInclusive(first)
	if moved {
		rng = rng.EndExclusive(to)
	}
	var timesMoved []string
	var changed []types.Distribution
	var extended []types.Distribution
	// Moved to a date at or before the first unfinalized one, the resume
	// releases only finalized dates (their claims), and there is
	// no time to move: the range would end before it starts.
	skip := moved && to <= first
	err = k.walkReleased(ctx, rng, skip, func(d types.Distribution) (bool, error) {
		switch d.Status {
		case types.StatusStale:
			return true, nil
		case types.StatusVoting:
			// A VOTING date without a next tally, or an APPROVED one
			// without an end, is a mismatch reported when its tally or
			// finalization is due; the resume leaves it.
			if d.NextTallyTime != nil && d.NextTallyTime.Before(m) {
				d.NextTallyTime = types.TimeRef(m)
				timesMoved = append(timesMoved, types.DateFromDay(d.Day)+":next_tally_time="+formatTime(m))
				changed = append(changed, d)
			}
		case types.StatusApproved:
			if d.ChallengePeriodEndTime != nil && d.ChallengePeriodEndTime.Before(m) {
				d.ChallengePeriodEndTime = types.TimeRef(m)
				timesMoved = append(timesMoved, types.DateFromDay(d.Day)+":challenge_period_end_time="+formatTime(m))
				changed = append(changed, d)
				extended = append(extended, d)
			}
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	// Written after the walk: a store must not be written while it is
	// iterated.
	for _, d := range changed {
		if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d); err != nil {
			return nil, err
		}
	}
	// An APPROVED date's end moving later is EventChallengePeriodExtended
	// (Technical reference 10), with cause resume and the hold applied as
	// min_remaining.
	for _, d := range extended {
		sdkCtx.EventManager().EmitEvent(challengePeriodExtendedEvent(d, types.CauseResume, "", msg.Signer, hold, formatTime(m)))
	}
	effective := ""
	if moved {
		effective = types.DateFromDay(to)
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionsResumed,
		sdk.NewAttribute(types.AttributeKeyDistributionType, s.Id),
		sdk.NewAttribute(types.AttributeKeyEffectiveDay, effective),
		sdk.NewAttribute(types.AttributeKeyLifted, strconv.FormatBool(!moved)),
		sdk.NewAttribute(types.AttributeKeyReleasedFrom, optionalDate(releasedFrom)),
		sdk.NewAttribute(types.AttributeKeyReleasedTo, releasedTo),
		sdk.NewAttribute(types.AttributeKeyExtend, msg.Extend.String()),
		sdk.NewAttribute(types.AttributeKeyHeldUntil, formatTime(m)),
		sdk.NewAttribute(types.AttributeKeyTimesMoved, strings.Join(timesMoved, ",")),
		sdk.NewAttribute(types.AttributeKeySigner, msg.Signer),
		sdk.NewAttribute(types.AttributeKeyReason, msg.Reason)))
	return &types.MsgResumeDistributionsResponse{}, nil
}

// ResetDistribution returns a STALE date to WAITING (D-30, D-33, D-119,
// D-140), checking in order: the date exists; it is not finalized
// (ErrDistributionFinalized) and is STALE (ErrNotStale); its records agree
// with its status, a finalized_height of 0 and a date after its type's
// last_finalized_day (Technical reference 6.1, ErrRecordMismatch); no claim was paid,
// leaves_claimed and amount_claimed both 0 and no claim chunk for the date
// (ErrClaimsPaid; the chunk check reads at most one key of the date's
// range);
// no challenge on it is OPEN or UNDER_REVIEW (ErrChallengesOpen); and its
// current round record matches its key and was not reset already
// (ErrRecordMismatch). Signer must hold distribution.reset.
//
// It writes the reset on the current round's record, and on the date clears
// what an uphold left (challenge_period_end_time and
// min_challenge_period_end_time; root, summary_root, rewards_root, summary
// and next_tally_time, which the uphold cleared, are cleared again), and
// sets WAITING with the round unchanged. Everything of
// the ended round is kept: its record, votes, voted roots, counters, tally
// record and root tallies (Q-46). Challenges, the pause and every other date
// are untouched. The open walk reopens the date in round + 1 with a full
// voting period once no earlier date of its type is STALE, so resets can be
// sent in any order.
func (ms msgServer) ResetDistribution(ctx context.Context, msg *types.MsgResetDistribution) (resp *types.MsgResetDistributionResponse, rerr error) {
	defer trackMsg(ctx, "ResetDistribution", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	day, _ := types.DayFromDate(msg.Day)
	if err := k.requireTypeAction(ctx, msg.Signer, types.ActionDistributionReset, msg.DistributionType); err != nil {
		return nil, err
	}
	d, err := k.getDistribution(ctx, msg.DistributionType, day)
	if err != nil {
		return nil, err
	}
	if types.IsFinalized(d) {
		return nil, types.ErrDistributionFinalized.Wrapf("%s %s is %s: a finalized distribution is never reset", msg.DistributionType, msg.Day, d.Status.ShortName())
	}
	if d.Status != types.StatusStale {
		return nil, types.ErrNotStale.Wrapf("%s %s is %s: only a STALE distribution can be reset", msg.DistributionType, msg.Day, d.Status.ShortName())
	}
	// Its records must agree with its status (Technical reference 6.1).
	s, err := k.DistributionTypes.Get(ctx, msg.DistributionType)
	if err != nil {
		return nil, err
	}
	if f := statusFault(d, s.LastFinalizedDay); f != nil {
		return nil, types.ErrRecordMismatch.Wrapf("%s %s is STALE, but %s %s gives %s", msg.DistributionType, msg.Day, f.record, f.key, f.fields)
	}
	if d.LeavesClaimed != 0 || (!d.AmountClaimed.IsNil() && !d.AmountClaimed.IsZero()) {
		return nil, types.ErrClaimsPaid.Wrapf("%s %s has %d leaves claimed, %s paid", msg.DistributionType, msg.Day, d.LeavesClaimed, d.AmountClaimed)
	}
	if has, err := k.hasClaimChunk(ctx, msg.DistributionType, day); err != nil {
		return nil, err
	} else if has {
		return nil, types.ErrClaimsPaid.Wrapf("%s %s has a claim chunk", msg.DistributionType, msg.Day)
	}
	if d.OpenChallengeCount > 0 {
		return nil, types.ErrChallengesOpen.Wrapf("%s %s has %d challenges OPEN or UNDER_REVIEW: each must be ruled on first",
			msg.DistributionType, msg.Day, d.OpenChallengeCount)
	}
	round, fault, err := k.roundRecord(ctx, d)
	if err != nil {
		return nil, err
	}
	if fault != "" {
		return nil, types.ErrRecordMismatch.Wrapf("round record %s: %s", roundKeyString(collections.Join3(d.DistributionType, d.Day, d.Round)), fault)
	}
	if round.ResetHeight != 0 || round.ResetTime != nil {
		return nil, types.ErrRecordMismatch.Wrapf("%s %s round %d is STALE but its round record is already reset", msg.DistributionType, msg.Day, d.Round)
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	round.ResetHeight, round.ResetTime = sdkCtx.BlockHeight(), types.TimeRef(sdkCtx.BlockTime())
	if err := k.DistributionRounds.Set(ctx, collections.Join3(d.DistributionType, d.Day, d.Round), round); err != nil {
		return nil, err
	}
	d.Status = types.StatusWaiting
	d.Root, d.SummaryRoot, d.RewardsRoot, d.Summary = nil, nil, nil, nil
	d.ChallengePeriodEndTime, d.MinChallengePeriodEndTime, d.NextTallyTime = nil, nil, nil
	d.FinalizationBlocked = false
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d); err != nil {
		return nil, err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionReset, append(distributionAttrs(d),
		sdk.NewAttribute(types.AttributeKeyRoot, hex.EncodeToString(round.ApprovedRoot)),
		sdk.NewAttribute(types.AttributeKeySigner, msg.Signer))...))
	countType(ctx, MetricDistributionReset, d.DistributionType, 1)
	return &types.MsgResetDistributionResponse{}, nil
}

// walkReleased walks the released dates in rng, or none when skip is set.
func (k Keeper) walkReleased(ctx context.Context, rng collections.Ranger[collections.Pair[string, uint32]], skip bool,
	fn func(d types.Distribution) (bool, error),
) error {
	if skip {
		return nil
	}
	return k.Distributions.Walk(ctx, rng, func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) { return fn(d) })
}

// requireTypeAction checks that a type is defined (ErrUnknownDistributionType)
// and then that the signer holds action (RequireAction), which covers every
// type.
func (k Keeper) requireTypeAction(ctx context.Context, signer, action, typ string) error {
	if !k.defs.Has(typ) {
		return types.ErrUnknownDistributionType.Wrapf("distribution type %q", typ)
	}
	return k.RequireAction(ctx, signer, action)
}

// typeStateFor checks that a type is defined and the signer holds action
// (requireTypeAction), and returns the type's type record. A type
// defined in code has one from the first block on (addTypeRecords).
func (k Keeper) typeStateFor(ctx context.Context, signer, action, typ string) (types.DistributionType, error) {
	if err := k.requireTypeAction(ctx, signer, action, typ); err != nil {
		return types.DistributionType{}, err
	}
	s, err := k.DistributionTypes.Get(ctx, typ)
	if errors.Is(err, collections.ErrNotFound) {
		return s, types.ErrUnknownDistributionType.Wrapf("distribution type %q has no type record yet", typ)
	}
	return s, err
}

// staleCandidates reads the dates an uphold of c would make stale (D-32,
// D-116, Technical reference 7.4): the challenged date, if VOTING or
// APPROVED, and every later VOTING or APPROVED date of its type. Before
// anything changes, the bond included, it checks that each one's records
// agree with its status (Technical reference 6.1), and fails with
// ErrRecordMismatch naming the first that does not: a root that may have
// paid is never cleared because of a wrong status. It reads the type's
// record for its last_finalized_day.
//
// The walk starts at the challenged date and stops at the first STALE date.
// That misses nothing: after a STALE date there is no VOTING or APPROVED
// date. The uphold that made a date stale made every later VOTING or
// APPROVED date stale with it; the open walk never opens a date after a
// stale one, a date a reset made WAITING included; and approval needs the
// date before to be APPROVED or later, which STALE is not. Genesis
// validation and the invariants hold every state to the same rule
// (validateDateRuns). So its reads are the dates from the challenged one to
// the first STALE date or the type's newest, and one read past them.
func (k Keeper) staleCandidates(ctx context.Context, c types.Challenge) ([]types.Distribution, error) {
	s, err := k.DistributionTypes.Get(ctx, c.DistributionType)
	if errors.Is(err, collections.ErrNotFound) {
		return nil, types.ErrRecordMismatch.Wrapf("distribution type %q has a challenged date but no type record", c.DistributionType)
	}
	if err != nil {
		return nil, err
	}
	var stale []types.Distribution
	var fault *recordFault
	rng := collections.NewPrefixedPairRange[string, uint32](c.DistributionType).StartInclusive(c.Day)
	err = k.Distributions.Walk(ctx, rng, func(_ collections.Pair[string, uint32], dist types.Distribution) (bool, error) {
		switch dist.Status {
		case types.StatusStale:
			return true, nil
		case types.StatusVoting, types.StatusApproved:
			if fault = statusFault(dist, s.LastFinalizedDay); fault != nil {
				return true, nil
			}
			stale = append(stale, dist)
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	if fault != nil {
		return nil, types.ErrRecordMismatch.Wrapf("the uphold would make a date stale whose records contradict its status: %s %s: %s",
			fault.record, fault.key, fault.fields)
	}
	return stale, nil
}

// markStale is what an uphold does to the dates staleCandidates read: each
// becomes STALE, with finalization_blocked cleared, since only an APPROVED
// date carries it; root, summary_root, rewards_root and summary cleared
// together (D-116), while the round's record keeps its approved root; and
// next_tally_time cleared, since only a VOTING date has one. A WAITING date
// stays waiting; a STALE one stays as it is. Nothing else is reset: the
// round, its record, the challenge period and any minimum end stay until a
// reset clears them, and other challenges on the dates, unresolved ones
// included, are untouched and keep their dates' open_challenge_count, which
// a reset requires to be 0 (D-140). challenged is the challenged date as
// the ruling left it, whose count it keeps.
//
// It returns the dates made stale as type/date/round, in date order, and
// emits EventDistributionsMarkedStale when there are any.
func (k Keeper) markStale(ctx context.Context, c types.Challenge, stale []types.Distribution, challenged types.Distribution) ([]string, error) {
	if len(stale) == 0 {
		return nil, nil
	}
	entries := make([]string, len(stale))
	for i, s := range stale {
		if s.Day == challenged.Day {
			s.OpenChallengeCount = challenged.OpenChallengeCount
		}
		s.Status = types.StatusStale
		s.FinalizationBlocked = false
		s.Root, s.SummaryRoot, s.RewardsRoot, s.Summary = nil, nil, nil, nil
		s.NextTallyTime = nil
		if err := k.Distributions.Set(ctx, collections.Join(s.DistributionType, s.Day), s); err != nil {
			return nil, err
		}
		entries[i] = s.DistributionType + "/" + types.DateFromDay(s.Day) + "/" + strconv.FormatUint(uint64(s.Round), 10)
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionsMarkedStale, append(challengeAttrs(c),
		sdk.NewAttribute(types.AttributeKeyStaleDistributions, strings.Join(entries, ",")))...))
	return entries, nil
}

// optionalDate is a date attribute where 0 means every date: empty.
func optionalDate(day uint32) string {
	if day == 0 {
		return ""
	}
	return types.DateFromDay(day)
}

// pauseDate names a pause's first date in an error.
func pauseDate(day uint32) string {
	if day == 0 {
		return "every date"
	}
	return types.DateFromDay(day)
}
