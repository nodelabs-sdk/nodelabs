package keeper

import (
	"context"
	"errors"
	"strconv"
	"time"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Pausing, resuming and reset (Technical reference 7.5; D-30 to D-38, D-119,
// D-127, D-140), and the staleness an uphold causes (D-32, D-116). Each
// handler repeats ValidateBasic's checks, then checks a resume's times
// against extensions.resume, the type, the signer's grant and the state.
// None is fee-exempt.

// PauseDistributions pauses a type's dates from from_date on, every date
// when none is given (D-127). A pause blocks approval, finalization and
// claims of the dates it covers; voting, challenges and opening go on. A
// valid pause always succeeds, so that one transaction can pause every
// type whether or not one is already paused: a type that is not paused is
// paused from the date, and a type paused from a later date has its pause
// moved back to it, each storing the pause with this block and signer and
// emitting EventDistributionsPaused; a type already paused from the date or
// an earlier one is left exactly as it is, and nothing is emitted. A pause
// never moves to a later date: only a resume releases dates. Signer must
// hold distribution.pause.
func (ms msgServer) PauseDistributions(ctx context.Context, msg *types.MsgPauseDistributions) (resp *types.MsgPauseDistributionsResponse, rerr error) {
	defer trackMsg(ctx, "PauseDistributions", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	from, _ := msg.FromDay()
	s, err := k.typeStateFor(ctx, msg.Signer, types.ActionDistributionPause, msg.DistributionType)
	if err != nil {
		return nil, err
	}
	if p := s.Pause; p != nil && p.FromDay <= from {
		// The dates named are already paused.
		return &types.MsgPauseDistributionsResponse{}, nil
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	s.Pause = &types.DistributionTypePause{
		FromDay: from, UpdatedHeight: sdkCtx.BlockHeight(), UpdatedTime: sdkCtx.BlockTime().UTC(), UpdatedBy: msg.Signer,
	}
	if err := k.DistributionTypes.Set(ctx, s.Id, s); err != nil {
		return nil, err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionsPaused,
		sdk.NewAttribute(types.AttributeKeyDistributionType, s.Id),
		sdk.NewAttribute(types.AttributeKeyFromDate, optionalDate(from)),
		sdk.NewAttribute(types.AttributeKeySigner, msg.Signer)))
	return &types.MsgPauseDistributionsResponse{}, nil
}

// ResumeDistributions releases a paused type's dates (D-37, D-38, D-52,
// D-127). It checks, before anything changes: that the message gives
// through_date or resume_all and not both (ErrInvalidResumeDate, in
// ValidateBasic); each of min_voting_period_remaining and
// min_challenge_period_remaining, if given, against extensions.resume.min
// and extensions.resume.max (ErrInvalidDuration); the type and the
// signer's grant; that the type is paused (ErrNotPaused); and that
// through_date is the first paused date or later (ErrInvalidResumeDate),
// so the resume releases something.
//
// With resume_all the pause is removed. With through_date the pause starts
// the day after it, with this block and signer, so the dates from the first
// paused one through through_date are released and every later one, dates
// not yet created included, stays paused. Of the released dates after
// last_finalized_day, a VOTING date's next_tally_time becomes the latest of
// its current value, now + extensions.resume.min and now +
// min_voting_period_remaining if given, and an APPROVED date's
// challenge_period_end_time the latest of its current value, now +
// extensions.resume.min and now + min_challenge_period_remaining if given;
// neither moves earlier, and neither time is stored. Every other status is
// left as it is: a WAITING date gets a full voting period when it opens, a
// STALE one still needs a reset, and a FINALIZED one's rewards can be
// claimed at once. Each APPROVED date whose end moved gets
// EventChallengePeriodExtended with cause resume, then the resume emits
// EventDistributionsResumed. Signer must hold distribution.resume.
//
// It reads every released date after last_finalized_day, whatever its
// status: it does not stop at a STALE date. Those are at most the type's
// unfinalized dates, which the open walk bounds to one per ended day since
// the type's last finalized date.
func (ms msgServer) ResumeDistributions(ctx context.Context, msg *types.MsgResumeDistributions) (resp *types.MsgResumeDistributionsResponse, rerr error) {
	defer trackMsg(ctx, "ResumeDistributions", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	limits := k.config.Extensions.Resume
	if err := types.ValidateResumeRemaining("min_voting_period_remaining", msg.MinVotingPeriodRemaining, limits); err != nil {
		return nil, err
	}
	if err := types.ValidateResumeRemaining("min_challenge_period_remaining", msg.MinChallengePeriodRemaining, limits); err != nil {
		return nil, err
	}
	through, partial, _ := msg.ThroughDay()
	s, err := k.typeStateFor(ctx, msg.Signer, types.ActionDistributionResume, msg.DistributionType)
	if err != nil {
		return nil, err
	}
	p := s.Pause
	if p == nil {
		return nil, types.ErrNotPaused.Wrapf("%s is not paused", msg.DistributionType)
	}
	if partial && through < p.FromDay {
		return nil, types.ErrInvalidResumeDate.Wrapf("%s is paused from %s: through_date %s is before it, so the resume would release nothing",
			msg.DistributionType, pauseDate(p.FromDay), msg.ThroughDate)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	releasedFrom := p.FromDay
	if partial {
		s.Pause = &types.DistributionTypePause{
			FromDay: through + 1, UpdatedHeight: sdkCtx.BlockHeight(), UpdatedTime: now, UpdatedBy: msg.Signer,
		}
	} else {
		s.Pause = nil
	}
	if err := k.DistributionTypes.Set(ctx, s.Id, s); err != nil {
		return nil, err
	}

	votingUntil := now.Add(resumeRemaining(msg.MinVotingPeriodRemaining, limits.Min))
	challengeUntil := now.Add(resumeRemaining(msg.MinChallengePeriodRemaining, limits.Min))
	first := releasedFrom
	if first <= s.LastFinalizedDay {
		first = s.LastFinalizedDay + 1
	}
	rng := collections.NewPrefixedPairRange[string, uint32](s.Id).StartInclusive(first)
	if partial {
		rng = rng.EndInclusive(through)
	}
	var released []types.Distribution
	// Released only finalized dates (their claims): there is no time to
	// move, and the range would end before it starts.
	if !partial || through >= first {
		err = k.Distributions.Walk(ctx, rng, func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
			// A VOTING date without a next tally, or an APPROVED one
			// without an end, is a mismatch reported when its tally or
			// finalization is due; the resume leaves it.
			switch {
			case d.Status == types.StatusVoting && d.NextTallyTime != nil && d.NextTallyTime.Before(votingUntil),
				d.Status == types.StatusApproved && d.ChallengePeriodEndTime != nil && d.ChallengePeriodEndTime.Before(challengeUntil):
				released = append(released, d)
			}
			return false, nil
		})
		if err != nil {
			return nil, err
		}
	}
	// Written after the walk: a store must not be written while it is
	// iterated.
	for _, d := range released {
		if d.Status == types.StatusVoting {
			d.NextTallyTime = types.TimeRef(votingUntil)
			if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d); err != nil {
				return nil, err
			}
			continue
		}
		moved, err := k.extendChallengePeriod(ctx, &d, challengeUntil)
		if err != nil {
			return nil, err
		}
		// An APPROVED date's end moving later is EventChallengePeriodExtended
		// (Technical reference 10), with cause resume.
		if moved {
			sdkCtx.EventManager().EmitEvent(challengePeriodExtendedEvent(d, types.CauseResume, "", msg.Signer))
		}
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionsResumed,
		sdk.NewAttribute(types.AttributeKeyDistributionType, s.Id),
		sdk.NewAttribute(types.AttributeKeyThroughDate, msg.ThroughDate),
		sdk.NewAttribute(types.AttributeKeyResumeAll, strconv.FormatBool(!partial)),
		sdk.NewAttribute(types.AttributeKeySigner, msg.Signer)))
	return &types.MsgResumeDistributionsResponse{}, nil
}

// resumeRemaining is the least time a resume leaves: the time given, or
// extensions.resume.min when none is given. A time given is at least the
// minimum (ValidateResumeRemaining).
func resumeRemaining(given *time.Duration, least time.Duration) time.Duration {
	if given != nil && *given > least {
		return *given
	}
	return least
}

// ResetDistribution returns a STALE date to WAITING (D-30, D-33, D-119,
// D-140), checking in order: the date exists; it is not finalized
// (ErrDistributionFinalized) and is STALE (ErrNotStale); its records agree
// with its status, a finalized_height of 0 and a date after its type's
// last_finalized_day and no claims record, which only finalizing creates
// (Technical reference 6.1, D-222, ErrRecordMismatch); no claim chunk for
// the date (ErrRecordMismatch; the check reads at most one key of the date's
// range);
// no challenge on it is OPEN or UNDER_REVIEW (ErrChallengesOpen); and its
// current round record matches its key and was not reset already
// (ErrRecordMismatch). Signer must hold distribution.reset.
//
// It writes the reset on the current round's record, and on the date clears
// what an uphold left (challenge_period_end_time; root, summary_root,
// rewards_root, summary and next_tally_time, which the uphold cleared, are
// cleared again), and
// sets WAITING with the round unchanged. Everything of
// the ended round is kept: its record, votes, candidate roots, counters, tally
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
	day, _ := types.DayFromDate(msg.Date)
	if err := k.requireTypeAction(ctx, msg.Signer, types.ActionDistributionReset, msg.DistributionType); err != nil {
		return nil, err
	}
	d, err := k.getDistribution(ctx, msg.DistributionType, day)
	if err != nil {
		return nil, err
	}
	if types.IsFinalized(d) {
		return nil, types.ErrDistributionFinalized.Wrapf("%s %s is %s: a finalized distribution is never reset", msg.DistributionType, msg.Date, d.Status.ShortName())
	}
	if d.Status != types.StatusStale {
		return nil, types.ErrNotStale.Wrapf("%s %s is %s: only a STALE distribution can be reset", msg.DistributionType, msg.Date, d.Status.ShortName())
	}
	// Its records must agree with its status (Technical reference 6.1).
	s, err := k.DistributionTypes.Get(ctx, msg.DistributionType)
	if err != nil {
		return nil, err
	}
	if f, err := k.statusFault(ctx, d, s.LastFinalizedDay); err != nil {
		return nil, err
	} else if f != nil {
		return nil, types.ErrRecordMismatch.Wrapf("%s %s is STALE, but %s %s gives %s", msg.DistributionType, msg.Date, f.record, f.key, f.fields)
	}
	if has, err := k.hasClaimChunk(ctx, msg.DistributionType, day); err != nil {
		return nil, err
	} else if has {
		return nil, types.ErrRecordMismatch.Wrapf("%s %s is STALE, but a claim chunk of it was found", msg.DistributionType, msg.Date)
	}
	if d.OpenChallengeCount > 0 {
		return nil, types.ErrChallengesOpen.Wrapf("%s %s has %d challenges OPEN or UNDER_REVIEW: each must be ruled on first",
			msg.DistributionType, msg.Date, d.OpenChallengeCount)
	}
	round, fault, err := k.roundRecord(ctx, d)
	if err != nil {
		return nil, err
	}
	if fault != "" {
		return nil, types.ErrRecordMismatch.Wrapf("round record %s: %s", roundKeyString(collections.Join3(d.DistributionType, d.Day, d.Round)), fault)
	}
	if round.ResetHeight != 0 || round.ResetTime != nil {
		return nil, types.ErrRecordMismatch.Wrapf("%s %s round %d is STALE but its round record is already reset", msg.DistributionType, msg.Date, d.Round)
	}

	sdkCtx := sdk.UnwrapSDKContext(ctx)
	round.ResetHeight, round.ResetTime = sdkCtx.BlockHeight(), types.TimeRef(sdkCtx.BlockTime())
	if err := k.DistributionRounds.Set(ctx, collections.Join3(d.DistributionType, d.Day, d.Round), round); err != nil {
		return nil, err
	}
	d.Status = types.StatusWaiting
	d.Root, d.SummaryRoot, d.RewardsRoot, d.Summary = nil, nil, nil, nil
	d.ChallengePeriodEndTime, d.NextTallyTime = nil, nil
	d.FinalizationBlocked = false
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d); err != nil {
		return nil, err
	}
	// The event has the round that was reset; its record keeps its approved
	// root.
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionReset, append(distributionAttrs(d),
		sdk.NewAttribute(types.AttributeKeySigner, msg.Signer))...))
	countType(ctx, MetricDistributionReset, d.DistributionType, 1)
	return &types.MsgResetDistributionResponse{}, nil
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
// D-116, Technical reference 7.4): the challenged date and every later date
// of its type that is VOTING or APPROVED. Before anything changes, the bond
// included, it makes four checks on the challenged date and on every later
// date of the type, whatever its status, so that an uphold never clears a
// root that may already have paid out (Technical reference 6.1):
//
//  1. its status is WAITING, VOTING, APPROVED or STALE. These four are
//     named, so a status never set, or one this code does not know, fails
//     too;
//  2. its finalized_height is 0;
//  3. its date is after its type's last_finalized_day;
//  4. it has no DistributionClaims record, which only finalizing creates
//     (D-222).
//
// The first that fails, in date order, fails the uphold with
// ErrRecordMismatch, naming the date and what does not agree. A type's
// dates are finalized in date order, so none of these fails in normal use:
// they guard against a faulty upgrade. For the same reason the walk does
// not stop at a STALE date: a VOTING or APPROVED date after one, which the
// handlers never leave, is still made stale.
//
// It reads the type's record for its last_finalized_day, then every date of
// the type from the challenged one on, and the claims record key of each.
// In normal use those are the type's unfinalized dates, which the open walk
// bounds: it opens a date only once the day has ended, so there is at most
// one per day since the type's last finalized date, and none after a STALE
// date. A type whose finalization has been held back for n days costs 2n + 1
// reads.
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
	err = k.Distributions.Walk(ctx, rng, func(key collections.Pair[string, uint32], dist types.Distribution) (bool, error) {
		switch dist.Status {
		case types.StatusWaiting, types.StatusVoting, types.StatusApproved, types.StatusStale:
		default:
			fault = &recordFault{"distribution", distributionKeyString(key), "status " + dist.Status.ShortName()}
			return true, nil
		}
		f, err := k.statusFault(ctx, dist, s.LastFinalizedDay)
		if err != nil {
			return true, err
		}
		if fault = f; fault != nil {
			return true, nil
		}
		if dist.Status == types.StatusVoting || dist.Status == types.StatusApproved {
			stale = append(stale, dist)
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	if fault != nil {
		return nil, types.ErrRecordMismatch.Wrapf("upholding challenge %d on %s %s reads a date whose records show it may have been finalized: %s %s gives %s",
			c.Id, c.DistributionType, types.DateFromDay(c.Day), fault.record, fault.key, fault.fields)
	}
	return stale, nil
}

// markStale is what an uphold does to the dates staleCandidates read: each
// becomes STALE, with finalization_blocked cleared, since only an APPROVED
// date carries it; root, summary_root, rewards_root and summary cleared
// together (D-116), while the round's record keeps its approved root; and
// next_tally_time cleared, since only a VOTING date has one. A WAITING date
// stays waiting; a STALE one stays as it is. Nothing else is reset: the
// round, its record and the challenge period end stay until a reset clears
// them, and other challenges on the dates, unresolved ones included, are
// untouched and keep their dates' open_challenge_count, which a reset
// requires to be 0 (D-140). challenged is the challenged date as the ruling
// left it, whose count it keeps.
//
// It returns the dates made stale as written, in date order, for the
// uphold to emit distribution_marked_stale for each.
func (k Keeper) markStale(ctx context.Context, stale []types.Distribution, challenged types.Distribution) ([]types.Distribution, error) {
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
		stale[i] = s
	}
	return stale, nil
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
