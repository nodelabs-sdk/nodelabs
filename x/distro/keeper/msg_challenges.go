package keeper

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	sdkmath "cosmossdk.io/math"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The challenge messages. Each handler repeats ValidateBasic's checks and
// then checks, in order, the text against the configured limits, the
// challenge or date, the signer's grant (rulings and extensions) and the
// status. None is fee-exempt.

// FileChallenge opens a challenge on a VOTING, APPROVED or STALE date
// (D-45, D-47, D-141) with a summary and optional evidence, taking the bond
// the message states, which must be exactly challenges.bond, from the
// challenger into the bond account, distro_bonds (D-43, D-138, D-226). It
// checks, in order (Message reference, MsgFileChallenge): the fields
// (ValidateBasic; the summary against limits.max_challenge_summary_bytes,
// ErrInvalidChallenge, and the evidence against the evidence limits,
// ErrInvalidEvidence, with the text rule, ErrInvalidText); the challenger
// an address the chain can pay, since the bond may have to be returned to
// it (ErrInvalidAddress); the date VOTING, APPROVED or STALE
// (ErrNotChallengeable); challenges.bond set (ErrChallengeBondNotSet), so
// filing never takes nothing; the message's bond exactly challenges.bond
// (ErrChallengeBondMismatch, whose text gives the current bond), so a
// challenger never pays an amount they did not sign for; and the challenger
// able to pay it (ErrInsufficientBond). No coin moves before every check
// has passed. There is no limit on challenges per date or per account, and
// none on filing again (D-144, Q-50). In the same step it records the
// challenger's support, whatever their weight (D-224). It emits
// challenge_filed, then challenge_supported for the challenger's support,
// then, when evidence is given, challenge_evidence_added with index 0.
func (ms msgServer) FileChallenge(ctx context.Context, msg *types.MsgFileChallenge) (resp *types.MsgFileChallengeResponse, rerr error) {
	defer trackMsg(ctx, "FileChallenge", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	if err := types.ValidateText("summary", msg.Summary, k.config.Limits.MaxChallengeSummaryBytes, true, types.ErrInvalidChallenge); err != nil {
		return nil, err
	}
	if msg.Evidence != nil {
		if err := k.checkEvidence(msg.Evidence); err != nil {
			return nil, err
		}
	}
	challenger := sdk.MustAccAddressFromBech32(msg.Challenger)
	if k.bonds.Bank.BlockedAddr(challenger) {
		return nil, types.ErrInvalidAddress.Wrapf("the chain cannot pay challenger %s: the bank module does not send to it, so its bond could not be returned", msg.Challenger)
	}
	day, _ := types.DayFromDate(msg.Date)
	d, err := k.getDistribution(ctx, msg.DistributionType, day)
	if err != nil {
		return nil, err
	}
	if !types.IsChallengeable(d.Status) {
		return nil, types.ErrNotChallengeable.Wrapf("%s %s is %s: only a VOTING, APPROVED or STALE date can be challenged",
			msg.DistributionType, msg.Date, d.Status.ShortName())
	}
	p, err := k.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	if p.ChallengeBondUnset() {
		return nil, types.ErrChallengeBondNotSet.Wrap("challenges.bond is unset: no challenge can be filed until governance sets it")
	}
	bond := p.Challenges.Bond
	if !sameCoin(msg.Bond, bond) {
		return nil, types.ErrChallengeBondMismatch.Wrapf("the message's bond is %s, but the network's challenge bond, challenges.bond, is %s: "+
			"send it again with that bond if you agree to post it", coinText(msg.Bond), bond)
	}
	if err := k.bonds.Bank.SendCoinsFromAccountToModule(ctx, challenger, types.BondAccountName, sdk.NewCoins(bond)); err != nil {
		if errors.Is(err, sdkerrors.ErrInsufficientFunds) {
			return nil, types.ErrInsufficientBond.Wrapf("%s cannot pay the bond of %s: %s", msg.Challenger, bond, err)
		}
		return nil, err
	}
	last, err := k.ChallengeSeq.Next(ctx)
	if err != nil {
		return nil, err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	c := types.Challenge{
		Id: last + 1, DistributionType: msg.DistributionType, Day: day, Round: d.Round,
		Challenger: msg.Challenger, Bond: bond, Summary: msg.Summary,
		Status: types.ChallengeOpen, FiledHeight: sdkCtx.BlockHeight(), FiledTime: now,
	}
	if msg.Evidence != nil {
		c.Evidence = []types.ChallengeEvidence{{
			Summary: msg.Evidence.Summary, Uri: msg.Evidence.Uri, Height: sdkCtx.BlockHeight(), Time: now,
		}}
	}
	if err := k.setChallenge(ctx, c); err != nil {
		return nil, err
	}
	if err := k.ChallengeSupporters.Set(ctx, collections.Join(c.Id, c.Challenger), types.ChallengeSupporter{
		ChallengeId: c.Id, Address: c.Challenger, SupportedHeight: sdkCtx.BlockHeight(), SupportedTime: now,
	}); err != nil {
		return nil, err
	}
	d.OpenChallengeCount++
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d); err != nil {
		return nil, err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeChallengeFiled, append(challengeAttrs(c),
		sdk.NewAttribute(types.AttributeKeyChallenger, c.Challenger),
		sdk.NewAttribute(types.AttributeKeyBond, bond.String()))...))
	emitSupportEvent(sdkCtx, types.EventTypeChallengeSupported, c, c.Challenger)
	if msg.Evidence != nil {
		emitEvidenceAdded(sdkCtx, c, 0)
	}
	countType(ctx, MetricChallengeFiled, c.DistributionType, 1)
	return &types.MsgFileChallengeResponse{ChallengeId: c.Id}, nil
}

// sameCoin reports whether a message's coin is exactly want: the same
// denomination and amount. A missing coin, or one with no amount, is not.
func sameCoin(got, want sdk.Coin) bool {
	return got.Denom == want.Denom && !got.Amount.IsNil() && got.Amount.Equal(want.Amount)
}

// coinText is a message's coin as text, "none" when it is missing.
func coinText(c sdk.Coin) string {
	if c.Denom == "" && (c.Amount.IsNil() || c.Amount.IsZero()) {
		return "none"
	}
	if c.Amount.IsNil() {
		return "no amount of " + c.Denom
	}
	return c.Amount.String() + c.Denom
}

// checkEvidence checks evidence against limits.max_evidence_summary_bytes,
// limits.max_uri_bytes and the text rule (types.ValidateEvidence): the same
// rules at filing and when evidence is added.
func (k Keeper) checkEvidence(e *types.EvidenceInput) error {
	return types.ValidateEvidence(e, k.config.Limits.MaxEvidenceSummaryBytes, k.config.Limits.MaxUriBytes)
}

// emitEvidenceAdded emits challenge_evidence_added for the entry at index
// in c's evidence: filing with evidence emits it for index 0, and each
// addition for its own index. The entry's summary and link are stored with
// the challenge, not in the event.
func emitEvidenceAdded(sdkCtx sdk.Context, c types.Challenge, index uint32) {
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeChallengeEvidenceAdded, append(challengeAttrs(c),
		sdk.NewAttribute(types.AttributeKeyChallenger, c.Challenger),
		sdk.NewAttribute(types.AttributeKeyEvidenceIndex, strconv.FormatUint(uint64(index), 10)))...))
}

// requireChallengeDistribution fails with ErrChallengeDistributionMismatch
// unless a message's distribution type and date are the challenged
// distribution's, giving the challenge's own. Every message about a
// challenge checks it right after reading the challenge, before any other
// check of the challenge and before anything changes. The date was checked
// by ValidateBasic.
func requireChallengeDistribution(c types.Challenge, distributionType, date string) error {
	day, err := types.DayFromDate(date)
	if err != nil {
		return err
	}
	if distributionType != c.DistributionType || day != c.Day {
		return types.ErrChallengeDistributionMismatch.Wrapf("challenge %d is on %s %s, not %s %s",
			c.Id, c.DistributionType, types.DateFromDay(c.Day), distributionType, date)
	}
	return nil
}

// AddChallengeEvidence adds an evidence entry to an OPEN challenge: only its
// challenger, and only while it has fewer than limits.max_evidence_entries
// entries, counting any given at filing. The new entry's evidence_index is
// its position in the challenge's evidence, from 0.
func (ms msgServer) AddChallengeEvidence(ctx context.Context, msg *types.MsgAddChallengeEvidence) (resp *types.MsgAddChallengeEvidenceResponse, rerr error) {
	defer trackMsg(ctx, "AddChallengeEvidence", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	if err := k.checkEvidence(msg.Evidence); err != nil {
		return nil, err
	}
	c, err := k.getChallenge(ctx, msg.ChallengeId)
	if err != nil {
		return nil, err
	}
	if err := requireChallengeDistribution(c, msg.DistributionType, msg.Date); err != nil {
		return nil, err
	}
	if c.Challenger != msg.Challenger {
		return nil, types.ErrNotChallenger.Wrapf("challenge %d was filed by %s", c.Id, c.Challenger)
	}
	if err := requireOpen(c); err != nil {
		return nil, err
	}
	if n := uint64(len(c.Evidence)); n >= uint64(k.config.Limits.MaxEvidenceEntries) {
		return nil, types.ErrTooManyEvidenceEntries.Wrapf("challenge %d has %d evidence entries, the most limits.max_evidence_entries allows",
			c.Id, n)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	c.Evidence = append(c.Evidence, types.ChallengeEvidence{
		Summary: msg.Evidence.Summary, Uri: msg.Evidence.Uri, Height: sdkCtx.BlockHeight(), Time: sdkCtx.BlockTime().UTC(),
	})
	if err := k.Challenges.Set(ctx, c.Id, c); err != nil {
		return nil, err
	}
	index := uint32(len(c.Evidence) - 1)
	emitEvidenceAdded(sdkCtx, c, index)
	return &types.MsgAddChallengeEvidenceResponse{EvidenceIndex: index}, nil
}

// requireOpen fails unless the challenge is OPEN: ErrChallengeNotOpen while
// it is under review, ErrChallengeResolved once ruled on.
func requireOpen(c types.Challenge) error {
	switch {
	case c.Status == types.ChallengeOpen:
		return nil
	case types.IsResolved(c.Status):
		return types.ErrChallengeResolved.Wrapf("challenge %d is %s", c.Id, c.Status.ShortName())
	default:
		return types.ErrChallengeNotOpen.Wrapf("challenge %d is %s", c.Id, c.Status.ShortName())
	}
}

// requireUnderReview fails unless the challenge is UNDER_REVIEW (D-145):
// ErrChallengeNotUnderReview while it is OPEN, ErrChallengeResolved once
// ruled on.
func requireUnderReview(c types.Challenge) error {
	switch {
	case c.Status == types.ChallengeUnderReview:
		return nil
	case types.IsResolved(c.Status):
		return types.ErrChallengeResolved.Wrapf("challenge %d is %s", c.Id, c.Status.ShortName())
	default:
		return types.ErrChallengeNotUnderReview.Wrapf("challenge %d is %s: review it first", c.Id, c.Status.ShortName())
	}
}

// SupportChallenge records an account's support of an OPEN challenge, once
// per account, with no weights (D-29, D-223): any account can support, and
// the queries work out weights when asked. Support is a signal for
// reviewers: it changes no status and no time.
func (ms msgServer) SupportChallenge(ctx context.Context, msg *types.MsgSupportChallenge) (resp *types.MsgSupportChallengeResponse, rerr error) {
	defer trackMsg(ctx, "SupportChallenge", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	c, err := k.getChallenge(ctx, msg.ChallengeId)
	if err != nil {
		return nil, err
	}
	if err := requireChallengeDistribution(c, msg.DistributionType, msg.Date); err != nil {
		return nil, err
	}
	if err := requireOpen(c); err != nil {
		return nil, err
	}
	key := collections.Join(c.Id, msg.Supporter)
	if has, err := k.ChallengeSupporters.Has(ctx, key); err != nil {
		return nil, err
	} else if has {
		return nil, types.ErrAlreadySupported.Wrapf("%s already supports challenge %d", msg.Supporter, c.Id)
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	s := types.ChallengeSupporter{
		ChallengeId: c.Id, Address: msg.Supporter,
		SupportedHeight: sdkCtx.BlockHeight(), SupportedTime: sdkCtx.BlockTime().UTC(),
	}
	if err := k.ChallengeSupporters.Set(ctx, key, s); err != nil {
		return nil, err
	}
	emitSupportEvent(sdkCtx, types.EventTypeChallengeSupported, c, msg.Supporter)
	return &types.MsgSupportChallengeResponse{}, nil
}

// WithdrawChallengeSupport deletes an account's support of an OPEN
// challenge, its challenger's included (D-225): ErrChallengeNotFound, then
// ErrChallengeDistributionMismatch, then ErrChallengeNotOpen under review or
// ErrChallengeResolved once ruled on, then ErrNotSupporter. The challenge and its bond don't change, and the
// account can support it again while it is OPEN.
func (ms msgServer) WithdrawChallengeSupport(ctx context.Context, msg *types.MsgWithdrawChallengeSupport) (resp *types.MsgWithdrawChallengeSupportResponse, rerr error) {
	defer trackMsg(ctx, "WithdrawChallengeSupport", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	c, err := k.getChallenge(ctx, msg.ChallengeId)
	if err != nil {
		return nil, err
	}
	if err := requireChallengeDistribution(c, msg.DistributionType, msg.Date); err != nil {
		return nil, err
	}
	if err := requireOpen(c); err != nil {
		return nil, err
	}
	key := collections.Join(c.Id, msg.Supporter)
	if has, err := k.ChallengeSupporters.Has(ctx, key); err != nil {
		return nil, err
	} else if !has {
		return nil, types.ErrNotSupporter.Wrapf("%s does not support challenge %d", msg.Supporter, c.Id)
	}
	if err := k.ChallengeSupporters.Remove(ctx, key); err != nil {
		return nil, err
	}
	emitSupportEvent(sdk.UnwrapSDKContext(ctx), types.EventTypeChallengeSupportWithdrawn, c, msg.Supporter)
	return &types.MsgWithdrawChallengeSupportResponse{}, nil
}

// emitSupportEvent emits challenge_supported or
// challenge_support_withdrawn: the challenge and the supporter, with no
// weights (D-223).
func emitSupportEvent(sdkCtx sdk.Context, typ string, c types.Challenge, supporter string) {
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(typ, append(challengeAttrs(c),
		sdk.NewAttribute(types.AttributeKeySupporter, supporter))...))
}

// ReviewChallenge moves an OPEN challenge to UNDER_REVIEW. Signer must hold
// challenge.review. It takes no reason: every challenge is reviewed before
// it is ruled on, and the ruling has its own explanation. Evidence and
// support close with the review.
func (ms msgServer) ReviewChallenge(ctx context.Context, msg *types.MsgReviewChallenge) (resp *types.MsgReviewChallengeResponse, rerr error) {
	defer trackMsg(ctx, "ReviewChallenge", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	c, err := k.getChallenge(ctx, msg.ChallengeId)
	if err != nil {
		return nil, err
	}
	if err := requireChallengeDistribution(c, msg.DistributionType, msg.Date); err != nil {
		return nil, err
	}
	if err := k.RequireAction(ctx, msg.Signer, types.ActionChallengeReview); err != nil {
		return nil, err
	}
	if err := requireOpen(c); err != nil {
		return nil, err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	c.Status = types.ChallengeUnderReview
	c.ReviewedHeight, c.ReviewedTime = sdkCtx.BlockHeight(), types.TimeRef(sdkCtx.BlockTime())
	if err := k.Challenges.Set(ctx, c.Id, c); err != nil {
		return nil, err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeChallengeUnderReview, append(challengeAttrs(c),
		sdk.NewAttribute(types.AttributeKeySigner, msg.Signer))...))
	return &types.MsgReviewChallengeResponse{}, nil
}

// UpholdChallenge rules a challenge under review upheld (D-145): it records
// the ruling, returns the whole bond, takes the challenge off its date's
// open count, and makes the date, if VOTING or APPROVED, and every later
// VOTING or APPROVED date of its type STALE (markStale; D-32, D-116).
// Signer must hold challenge.uphold.
func (ms msgServer) UpholdChallenge(ctx context.Context, msg *types.MsgUpholdChallenge) (resp *types.MsgUpholdChallengeResponse, rerr error) {
	defer trackMsg(ctx, "UpholdChallenge", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	err := ms.k.rule(ctx, ruling{
		signer: msg.Signer, id: msg.ChallengeId, distributionType: msg.DistributionType, date: msg.Date,
		summary: msg.ResolutionSummary, uri: msg.ResolutionUri,
		action: types.ActionChallengeUphold,
		status: types.ChallengeUpheld, outcome: types.OutcomeUpheld,
	})
	if err != nil {
		return nil, err
	}
	return &types.MsgUpholdChallengeResponse{}, nil
}

// RejectChallenge rules a challenge under review rejected (D-145): it
// slashes slash_fraction of the bond to the slash destination, returns the
// rest, takes the challenge off its date's open count, and leaves at least
// min_remaining of the date's challenge period (D-52), by default
// extensions.challenge.min. Signer must hold challenge.reject.
func (ms msgServer) RejectChallenge(ctx context.Context, msg *types.MsgRejectChallenge) (resp *types.MsgRejectChallengeResponse, rerr error) {
	defer trackMsg(ctx, "RejectChallenge", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	err := ms.k.rule(ctx, ruling{
		signer: msg.Signer, id: msg.ChallengeId, distributionType: msg.DistributionType, date: msg.Date,
		summary: msg.ResolutionSummary, uri: msg.ResolutionUri,
		action: types.ActionChallengeReject,
		status: types.ChallengeRejected, outcome: types.OutcomeRejected, cause: types.CauseRejection,
		fraction: msg.SlashFraction, minRemaining: msg.MinRemaining,
	})
	if err != nil {
		return nil, err
	}
	return &types.MsgRejectChallengeResponse{}, nil
}

// CloseChallenge closes a challenge under review without a finding (D-145),
// as RejectChallenge does: slash, return, least time left. Signer must hold
// challenge.close.
func (ms msgServer) CloseChallenge(ctx context.Context, msg *types.MsgCloseChallenge) (resp *types.MsgCloseChallengeResponse, rerr error) {
	defer trackMsg(ctx, "CloseChallenge", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	err := ms.k.rule(ctx, ruling{
		signer: msg.Signer, id: msg.ChallengeId, distributionType: msg.DistributionType, date: msg.Date,
		summary: msg.ResolutionSummary, uri: msg.ResolutionUri,
		action: types.ActionChallengeClose,
		status: types.ChallengeClosed, outcome: types.OutcomeClosed, cause: types.CauseClose,
		fraction: msg.SlashFraction, minRemaining: msg.MinRemaining,
	})
	if err != nil {
		return nil, err
	}
	return &types.MsgCloseChallengeResponse{}, nil
}

// ruling is one ruling on a challenge. cause is empty for an uphold, which
// applies no least time.
type ruling struct {
	signer, summary, uri, action, outcome, cause string
	distributionType, date                       string
	id                                           uint64
	status                                       types.ChallengeStatus
	fraction                                     sdkmath.LegacyDec
	minRemaining                                 *time.Duration
}

// rule makes a ruling, checking in order: the optional resolution summary
// and URI against limits.max_reason_bytes and limits.max_uri_bytes
// (ErrInvalidResolution, or ErrInvalidText for a character the text rule
// refuses; D-126); the slash fraction
// (ErrInvalidSlashFraction); min_remaining against extensions.challenge
// (ErrInvalidDuration); the challenge (ErrChallengeNotFound); the
// distribution type and date the message names, the challenge's own
// (ErrChallengeDistributionMismatch); the signer's grant (ErrUnauthorized);
// that the
// challenge is under review (ErrChallengeNotUnderReview,
// ErrChallengeResolved); that its date counts it open and is VOTING,
// APPROVED or STALE (ErrRecordMismatch); for a ruling that applies a least
// time (reject and close), that an APPROVED date has a
// challenge_period_end_time (requireChallengePeriodEnd, ErrRecordMismatch);
// for an uphold, that every date it would make stale has records that agree
// with its status (staleCandidates, ErrRecordMismatch); and, for a slash
// above nothing, the slash destination
// (checkSlashDestination, ErrSlashDestinationUnavailable). Only then does it
// pay out the bond (settleBond), record the ruling with slashed_amount, the
// amount it moved (0 of the bond's coin when nothing), take the challenge off
// its date's open count, and apply the least time left (reject and close)
// or the staleness (uphold, markStale), so a refused ruling moves no coin.
func (k Keeper) rule(ctx context.Context, r ruling) error {
	if err := types.ValidateResolution(r.summary, r.uri, k.config.Limits.MaxReasonBytes, k.config.Limits.MaxUriBytes); err != nil {
		return err
	}
	if err := types.ValidateSlashFraction(r.fraction); err != nil {
		return err
	}
	fraction := sdkmath.LegacyZeroDec()
	if !r.fraction.IsNil() {
		fraction = r.fraction
	}
	minRemaining := k.config.Extensions.Challenge.Min
	if r.minRemaining != nil {
		minRemaining = *r.minRemaining
	}
	if r.cause != "" {
		if err := types.ValidateMinRemaining(minRemaining, k.config.Extensions.Challenge, true); err != nil {
			return err
		}
	}
	c, err := k.getChallenge(ctx, r.id)
	if err != nil {
		return err
	}
	if err := requireChallengeDistribution(c, r.distributionType, r.date); err != nil {
		return err
	}
	if err := k.RequireAction(ctx, r.signer, r.action); err != nil {
		return err
	}
	if err := requireUnderReview(c); err != nil {
		return err
	}
	d, err := k.getDistribution(ctx, c.DistributionType, c.Day)
	if err != nil {
		return err
	}
	if d.OpenChallengeCount == 0 {
		return types.ErrRecordMismatch.Wrapf("%s %s counts no open challenge, but challenge %d is %s",
			d.DistributionType, types.DateFromDay(d.Day), c.Id, types.ChallengeUnderReview.ShortName())
	}
	// An unresolved challenge holds back finalization and a reset, so its
	// date is VOTING, APPROVED or STALE; anything else is a state fault.
	if !types.IsChallengeable(d.Status) {
		return types.ErrRecordMismatch.Wrapf("%s %s is %s, but challenge %d on it is %s",
			d.DistributionType, types.DateFromDay(d.Day), d.Status.ShortName(), c.Id, types.ChallengeUnderReview.ShortName())
	}
	// applyMinRemaining refuses an APPROVED date with no end; refused here,
	// before the bond is settled, so that refusal never comes after it. An
	// uphold checks every date it would make stale here too.
	var stale []types.Distribution
	if r.cause != "" {
		if err := requireChallengePeriodEnd(d); err != nil {
			return err
		}
	} else if stale, err = k.staleCandidates(ctx, c); err != nil {
		return err
	}
	p, err := k.GetParams(ctx)
	if err != nil {
		return err
	}
	slashed, returned := bondSplit(c, fraction)
	if slashed.IsPositive() {
		if err := k.checkSlashDestination(ctx, p.Challenges.Slashing); err != nil {
			return err
		}
	}
	// Every check is above: from here on nothing refuses the ruling.
	if err := k.settleBond(ctx, c, slashed, returned, p.Challenges.Slashing); err != nil {
		return err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	c.Status = r.status
	c.ResolvedHeight, c.ResolvedTime = sdkCtx.BlockHeight(), types.TimeRef(sdkCtx.BlockTime())
	c.ResolutionSummary, c.ResolutionUri, c.SlashedAmount = r.summary, r.uri, &slashed
	if err := k.Challenges.Set(ctx, c.Id, c); err != nil {
		return err
	}
	d.OpenChallengeCount--
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d); err != nil {
		return err
	}
	id := strconv.FormatUint(c.Id, 10)
	var staleEntries []string
	minAttr := ""
	if r.cause != "" {
		minAttr = minRemaining.String()
		if err := k.applyMinRemaining(ctx, &d, minRemaining, r.cause, id, r.signer); err != nil {
			return err
		}
	} else {
		if staleEntries, err = k.markStale(ctx, c, stale, d); err != nil {
			return err
		}
	}
	destination := ""
	if slashed.IsPositive() {
		destination = p.Challenges.Slashing.Destination.String()
		if p.Challenges.Slashing.Destination == types.SlashDestination_SLASH_DESTINATION_RECIPIENT {
			destination += ":" + p.Challenges.Slashing.Recipient
		}
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeChallengeResolved, append(challengeAttrs(c),
		sdk.NewAttribute(types.AttributeKeyOutcome, r.outcome),
		sdk.NewAttribute(types.AttributeKeySigner, r.signer),
		sdk.NewAttribute(types.AttributeKeyResolutionSummary, r.summary),
		sdk.NewAttribute(types.AttributeKeyResolutionURI, r.uri),
		sdk.NewAttribute(types.AttributeKeySlashFraction, fraction.String()),
		sdk.NewAttribute(types.AttributeKeySlashedAmount, slashed.String()),
		sdk.NewAttribute(types.AttributeKeySlashDestination, destination),
		sdk.NewAttribute(types.AttributeKeyAmountReturned, returned.String()),
		sdk.NewAttribute(types.AttributeKeyMinRemaining, minAttr),
		sdk.NewAttribute(types.AttributeKeyStaleDistributions, strings.Join(staleEntries, ",")))...))
	recordRuling(ctx, c.DistributionType, r.outcome, slashed, len(staleEntries))
	return nil
}

// ExtendChallengePeriod leaves at least min_remaining of a VOTING or
// APPROVED date's challenge period (D-50, D-51): above 0 and at most
// extensions.challenge.max (ErrInvalidDuration). Signer must hold
// challenge.extend. Any other status fails with
// ErrChallengePeriodNotExtendable: a STALE date's reset would clear the
// extension, so it is extended once voting reopens (D-50, reworded). A
// time left already at least min_remaining changes nothing and emits
// nothing.
func (ms msgServer) ExtendChallengePeriod(ctx context.Context, msg *types.MsgExtendChallengePeriod) (resp *types.MsgExtendChallengePeriodResponse, rerr error) {
	defer trackMsg(ctx, "ExtendChallengePeriod", &resp, &rerr)()
	if err := msg.ValidateBasic(); err != nil {
		return nil, err
	}
	k := ms.k
	if err := types.ValidateReason(msg.Reason, k.config.Limits.MaxReasonBytes, false); err != nil {
		return nil, err
	}
	if err := types.ValidateMinRemaining(msg.MinRemaining, k.config.Extensions.Challenge, false); err != nil {
		return nil, err
	}
	day, _ := types.DayFromDate(msg.Date)
	if err := k.requireTypeAction(ctx, msg.Signer, types.ActionChallengeExtend, msg.DistributionType); err != nil {
		return nil, err
	}
	d, err := k.getDistribution(ctx, msg.DistributionType, day)
	if err != nil {
		return nil, err
	}
	if d.Status != types.StatusVoting && d.Status != types.StatusApproved {
		return nil, types.ErrChallengePeriodNotExtendable.Wrapf("%s %s is %s: only a VOTING or APPROVED date's challenge period can be extended",
			msg.DistributionType, msg.Date, d.Status.ShortName())
	}
	if err := k.applyMinRemaining(ctx, &d, msg.MinRemaining, types.CauseExtension, "", msg.Signer); err != nil {
		return nil, err
	}
	return &types.MsgExtendChallengePeriodResponse{}, nil
}
