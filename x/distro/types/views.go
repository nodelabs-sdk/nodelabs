package types

import sdkmath "cosmossdk.io/math"

// The response models. A stored record that has a date is returned as its
// …View model: the same fields in the same order, with each date, a Unix
// day number in the record, as YYYY-MM-DD text (DateFromDay). An …Item model
// is a record without the fields at the top of its response. None of them is
// ever stored, and each is built only here, so a query never fills one in
// another way.

// NewDistributionTypeView is a type's record as DistributionTypes and
// DistributionType return it.
func NewDistributionTypeView(id string, lastFinalizedDay uint32, pause *DistributionTypePause) DistributionTypeView {
	return DistributionTypeView{Id: id, LastFinalizedDate: DateFromDay(lastFinalizedDay), Pause: NewDistributionTypePauseView(pause)}
}

// NewDistributionTypePauseView is a type's pause with its date as text: nil
// for no pause, and a from_date of nil (null) for a pause of every date,
// which the record stores as from_day 0. 1970-01-01 is never given.
func NewDistributionTypePauseView(p *DistributionTypePause) *DistributionTypePauseView {
	if p == nil {
		return nil
	}
	v := &DistributionTypePauseView{
		UpdatedHeight: p.UpdatedHeight, UpdatedTime: p.UpdatedTime, UpdatedBy: p.UpdatedBy, Reason: p.Reason,
	}
	if p.FromDay != 0 {
		date := DateFromDay(p.FromDay)
		v.FromDate = &date
	}
	return v
}

// NewDistributionView is a distribution as Distributions and Distribution
// return it: every field of its record, its date as text, whether it is
// paused, and its claimed count and total from its claims record.
func NewDistributionView(d Distribution, paused bool, claimedCount uint64, claimedTotal sdkmath.Int) DistributionView {
	return DistributionView{
		DistributionType:          d.DistributionType,
		Date:                      DateFromDay(d.Day),
		Status:                    d.Status,
		Round:                     d.Round,
		Paused:                    paused,
		OpenChallengeCount:        d.OpenChallengeCount,
		FinalizationBlocked:       d.FinalizationBlocked,
		NextTallyTime:             d.NextTallyTime,
		Root:                      d.Root,
		SummaryRoot:               d.SummaryRoot,
		RewardsRoot:               d.RewardsRoot,
		Summary:                   d.Summary,
		ChallengePeriodEndTime:    d.ChallengePeriodEndTime,
		MinChallengePeriodEndTime: d.MinChallengePeriodEndTime,
		FinalizedHeight:           d.FinalizedHeight,
		FinalizedTime:             d.FinalizedTime,
		ClosedHeight:              d.ClosedHeight,
		ClosedTime:                d.ClosedTime,
		ClaimedRewardCount:        claimedCount,
		ClaimedRewardTotal:        claimedTotal,
	}
}

// NewDistributionRoundView is a round's record with its date as text.
func NewDistributionRoundView(r DistributionRound) DistributionRoundView {
	return DistributionRoundView{
		DistributionType: r.DistributionType,
		Date:             DateFromDay(r.Day),
		Round:            r.Round,
		OpenedHeight:     r.OpenedHeight,
		OpenedTime:       r.OpenedTime,
		ApprovedRoot:     r.ApprovedRoot,
		ApprovedHeight:   r.ApprovedHeight,
		ApprovedTime:     r.ApprovedTime,
		ResetHeight:      r.ResetHeight,
		ResetTime:        r.ResetTime,
	}
}

// NewSnapshotView is a snapshot record with its date as text.
func NewSnapshotView(s Snapshot) SnapshotView {
	return SnapshotView{Date: DateFromDay(s.Day), Height: s.Height}
}

// NewAlgorithmView is an algorithm with its effective date as text.
func NewAlgorithmView(a Algorithm) AlgorithmView {
	return AlgorithmView{Number: a.Number, EffectiveDate: DateFromDay(a.EffectiveDay), DistributionTypes: a.DistributionTypes}
}

// NewTreeFormatView is an SDK Tree Format version with its effective date
// as text.
func NewTreeFormatView(f TreeFormat) TreeFormatView {
	return TreeFormatView{Number: f.Number, EffectiveDate: DateFromDay(f.EffectiveDay)}
}

// NewVoteView is a vote record with its date as text.
func NewVoteView(v Vote) VoteView {
	return VoteView{
		DistributionType: v.DistributionType,
		Date:             DateFromDay(v.Day),
		Operator:         v.Operator,
		Agent:            v.Agent,
		Round:            v.Round,
		Root:             v.Root,
		Implementation:   v.Implementation,
		Height:           v.Height,
		Time:             v.Time,
	}
}

// NewVoteItem is a vote record without its distribution type, date and
// round.
func NewVoteItem(v Vote) VoteItem {
	return VoteItem{
		Operator: v.Operator, Agent: v.Agent, Root: v.Root, Implementation: v.Implementation, Height: v.Height, Time: v.Time,
	}
}

// NewCandidateRootItem is a candidate root record without its distribution
// type, date and round.
func NewCandidateRootItem(r CandidateRoot) CandidateRootItem {
	return CandidateRootItem{Root: r.Root, SummaryRoot: r.SummaryRoot, RewardsRoot: r.RewardsRoot, Summary: r.Summary}
}

// NewTallyView is a tally record with its date as text.
func NewTallyView(t Tally) TallyView {
	return TallyView{
		DistributionType: t.DistributionType,
		Date:             DateFromDay(t.Day),
		Round:            t.Round,
		Height:           t.Height,
		Time:             t.Time,
		VoterGroups:      t.VoterGroups,
		Approved:         t.Approved,
		ApprovedRoot:     t.ApprovedRoot,
		BlockedRoot:      t.BlockedRoot,
		BlockedReasons:   t.BlockedReasons,
	}
}

// NewRootTallyView is a root tally record with its date as text.
func NewRootTallyView(t RootTally) RootTallyView {
	return RootTallyView{
		DistributionType:      t.DistributionType,
		Date:                  DateFromDay(t.Day),
		Round:                 t.Round,
		Root:                  t.Root,
		VoteCount:             t.VoteCount,
		LicenseWeight:         t.LicenseWeight,
		ValidatorWeight:       t.ValidatorWeight,
		StakeholderWeight:     t.StakeholderWeight,
		TrustedOperatorWeight: t.TrustedOperatorWeight,
	}
}

// NewRootTallyItem is a root tally record without its distribution type,
// date and round.
func NewRootTallyItem(t RootTally) RootTallyItem {
	return RootTallyItem{
		Root: t.Root, VoteCount: t.VoteCount, LicenseWeight: t.LicenseWeight, ValidatorWeight: t.ValidatorWeight,
		StakeholderWeight: t.StakeholderWeight, TrustedOperatorWeight: t.TrustedOperatorWeight,
	}
}

// NewChallengeView is a challenge record with its date as text.
func NewChallengeView(c Challenge) ChallengeView {
	return ChallengeView{
		Id:                c.Id,
		DistributionType:  c.DistributionType,
		Date:              DateFromDay(c.Day),
		Round:             c.Round,
		Challenger:        c.Challenger,
		Bond:              c.Bond,
		Summary:           c.Summary,
		Status:            c.Status,
		FiledHeight:       c.FiledHeight,
		FiledTime:         c.FiledTime,
		ReviewedHeight:    c.ReviewedHeight,
		ReviewedTime:      c.ReviewedTime,
		ResolvedHeight:    c.ResolvedHeight,
		ResolvedTime:      c.ResolvedTime,
		ResolutionSummary: c.ResolutionSummary,
		ResolutionUri:     c.ResolutionUri,
		SlashedAmount:     c.SlashedAmount,
		Evidence:          c.Evidence,
	}
}

// NewChallengeSupporterItem is a supporter record without its challenge id.
func NewChallengeSupporterItem(s ChallengeSupporter) ChallengeSupporterItem {
	return ChallengeSupporterItem{Address: s.Address, SupportedHeight: s.SupportedHeight, SupportedTime: s.SupportedTime}
}
