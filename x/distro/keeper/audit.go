package keeper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Audit checks every invariant of the Technical reference (13) over
// everything the module has stored, every type and date, closed
// distributions included, and returns every problem it finds, each with its
// code and the record and what does not agree. It only reads: it writes
// nothing and emits nothing. It is the call an upgrade handler makes last,
// through UpgradeAudit, and the one the Audit query is to make; no block step
// or message calls it.
//
// It stops, with the context's error, when ctx is cancelled or its deadline
// passes, checked every auditTick records read. Its work grows with the whole
// state: it reads each type record, snapshot, distribution, claims record,
// pruning record and round record once, every claim chunk of every finalized
// distribution whose chunks are not being pruned, each tally and root tally,
// every vote, candidate root and counter once for their keys, each challenge and
// support, and the voting agents and their index. It does not validate the
// state as genesis: between an upgrade's handler and the next block the
// state can rightly fail genesis validation, as when a backfilling upgrade
// leaves the dates to its first BeginBlock.
//
// A distribution that stayed FINALIZED because a closing check failed is not
// a problem by itself (Technical reference 8.7): EventClosingBlocked
// reported it. Only one whose closing checks would all pass now, with every
// reward claimed, is reported, as closing_missed. The fault that blocked a
// closing is reported under its own code.
//
// The problems are sorted by code and then detail, so a report reads the same
// on every node and every run.
func (k Keeper) Audit(ctx context.Context) ([]types.AuditProblem, error) {
	a := &auditor{k: k, ctx: ctx}
	if err := a.run(); err != nil {
		return nil, err
	}
	sort.SliceStable(a.problems, func(i, j int) bool {
		x, y := a.problems[i], a.problems[j]
		if x.Code != y.Code {
			return x.Code < y.Code
		}
		return x.Detail < y.Detail
	})
	return a.problems, nil
}

// UpgradeAudit is the audit as the last step of an upgrade that changes the
// module's state, after all its migrations (Technical reference 13): nil if
// the audit finds nothing, else ErrRecordMismatch with how many problems there
// are and the first types.AuditErrorProblems of them (types.AuditError). The
// handler returns the error, so nothing the upgrade wrote is kept.
func (k Keeper) UpgradeAudit(ctx context.Context) error {
	problems, err := k.Audit(ctx)
	if err != nil {
		return err
	}
	return types.AuditError(problems)
}

// auditTick is how many records the audit reads between checks of its
// context.
const auditTick = 256

// auditor is one run of the audit.
type auditor struct {
	k        Keeper
	ctx      context.Context
	read     int
	problems []types.AuditProblem
}

func (a *auditor) add(code, format string, args ...any) {
	a.problems = append(a.problems, types.AuditProblem{Code: code, Detail: fmt.Sprintf(format, args...)})
}

// tick counts a record read and returns the context's error every auditTick
// of them.
func (a *auditor) tick() error {
	a.read++
	if a.read%auditTick == 0 {
		return a.ctx.Err()
	}
	return nil
}

// addErrors adds each error joined in err as a problem with code.
func (a *auditor) addErrors(code string, err error) {
	if err == nil {
		return
	}
	var joined interface{ Unwrap() []error }
	if errors.As(err, &joined) {
		for _, e := range joined.Unwrap() {
			a.addErrors(code, e)
		}
		return
	}
	a.add(code, "%s", err)
}

func (a *auditor) run() error {
	k, ctx := a.k, a.ctx
	if err := ctx.Err(); err != nil {
		return err
	}
	// The voter groups in coded configuration (D-121, D-155, D-156).
	if err := types.ValidateVoterGroups(k.config.Voting.Groups); err != nil {
		a.add(types.AuditVoterGroupsInvalid, "the coded voter groups: %s", err)
	} else if err := types.ValidateVoterGroupSettings(k.config.Voting.Groups); err != nil {
		a.add(types.AuditVoterGroupsInvalid, "the coded voter groups: %s", err)
	}
	// Every record's key fields against its key, and the agent index.
	keysErr := k.CheckRecordKeys(ctx)
	if keysErr != nil && !errors.Is(keysErr, types.ErrRecordMismatch) {
		return keysErr
	}
	a.addErrors(types.AuditRecordMismatch, keysErr)
	indexErr := k.CheckVotingIndexes(ctx)
	if indexErr != nil {
		var joined interface{ Unwrap() []error }
		if !errors.As(indexErr, &joined) {
			return indexErr
		}
	}
	a.addErrors(types.AuditAgentIndexMismatch, indexErr)
	if err := ctx.Err(); err != nil {
		return err
	}

	states := map[string]types.DistributionType{}
	if err := k.DistributionTypes.Walk(ctx, nil, func(id string, s types.DistributionType) (bool, error) {
		states[id] = s
		return false, a.tick()
	}); err != nil {
		return err
	}
	minted, finalized := new(big.Int), new(big.Int)
	var cur string
	var seenStale bool
	var finalizedCount uint64
	var prev *types.Distribution
	endType := func() {
		if cur == "" {
			return
		}
		a.checkFinalizedRun(cur, states, finalizedCount)
	}
	if err := k.Distributions.Walk(ctx, nil, func(key collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		if key.K1() != cur {
			endType()
			cur, seenStale, finalizedCount, prev = key.K1(), false, 0, nil
		}
		if distributionKeyMismatch(key, d) != "" {
			// CheckRecordKeys reported it; its fields cannot be trusted.
			return false, nil
		}
		where := claimWhere(key)
		s, hasState := states[key.K1()]
		if !hasState {
			a.add(types.AuditRecordMismatch, "%s has no type record", where)
		}
		fin := types.IsFinalized(d)
		if hasState && fin != (d.Day <= s.LastFinalizedDay) {
			a.add(types.AuditRecordMismatch, "%s is %s, and its type's last_finalized_day is %s", where, d.Status.ShortName(), types.DateFromDay(s.LastFinalizedDay))
		}
		if fin {
			finalizedCount++
		}
		if hasState && d.Status == types.StatusApproved {
			first := uint32(0)
			if t, ok := a.k.defs.Get(key.K1()); ok {
				first = t.FirstDay
			}
			if d.Day != first && (prev == nil || prev.Day != d.Day-1 ||
				!(prev.Status == types.StatusApproved || types.IsFinalized(*prev))) {
				a.add(types.AuditApprovalOrderInvalid, "%s is APPROVED, but the date before it is not APPROVED, FINALIZED or CLOSED", where)
			}
		}
		if d.Status == types.StatusStale {
			seenStale = true
		} else if seenStale && (d.Status == types.StatusVoting || d.Status == types.StatusApproved) {
			a.add(types.AuditStaleOrderInvalid, "%s is %s after a STALE date of its type", where, d.Status.ShortName())
		}
		dd := d
		prev = &dd
		if err := a.checkDistribution(key, d, minted, finalized); err != nil {
			return true, err
		}
		return false, nil
	}); err != nil {
		return err
	}
	endType()

	if err := a.checkTotals(minted, finalized); err != nil {
		return err
	}
	if err := a.checkClaimsRecords(); err != nil {
		return err
	}
	if err := a.checkPruning(); err != nil {
		return err
	}
	if err := a.checkTallies(); err != nil {
		return err
	}
	return a.checkChallenges()
}

// checkFinalizedRun reports a type whose finalized dates are not every date
// from its first date in code to its last_finalized_day: count of them were
// found (record_mismatch).
func (a *auditor) checkFinalizedRun(typ string, states map[string]types.DistributionType, count uint64) {
	s, ok := states[typ]
	t, defined := a.k.defs.Get(typ)
	if !ok || !defined || s.LastFinalizedDay < t.FirstDay {
		return
	}
	if want := uint64(s.LastFinalizedDay-t.FirstDay) + 1; count != want {
		a.add(types.AuditRecordMismatch, "distribution type %s has %d finalized dates, but its first date %s to its last_finalized_day %s are %d",
			typ, count, types.DateFromDay(t.FirstDay), types.DateFromDay(s.LastFinalizedDay), want)
	}
}

// checkDistribution makes the checks of one distribution stored under its
// own key, and adds its claimed total to minted and, when it is finalized,
// its reward_total to finalized.
func (a *auditor) checkDistribution(key collections.Pair[string, uint32], d types.Distribution, minted, finalized *big.Int) error {
	k, ctx := a.k, a.ctx
	where := claimWhere(key)
	fin := types.IsFinalized(d)
	if (d.Status == types.StatusClosed) != (d.ClosedHeight > 0) {
		a.add(types.AuditRecordMismatch, "%s is %s with closed_height %d", where, d.Status.ShortName(), d.ClosedHeight)
	}
	if fin != (d.FinalizedHeight > 0) {
		a.add(types.AuditRecordMismatch, "%s is %s with finalized_height %d", where, d.Status.ShortName(), d.FinalizedHeight)
	}
	if (d.NextTallyTime != nil) != (d.Status == types.StatusVoting) {
		a.add(types.AuditNextTallyTimeMismatch, "%s is %s, and its next_tally_time is %s", where, d.Status.ShortName(), map[bool]string{true: "set", false: "unset"}[d.NextTallyTime != nil])
	}
	if d.MinChallengePeriodEndTime != nil && d.Status != types.StatusVoting && d.Status != types.StatusStale {
		a.add(types.AuditMinChallengePeriodEndTimeMismatch, "%s is %s with min_challenge_period_end_time set", where, d.Status.ShortName())
	}
	if d.FinalizationBlocked && d.Status != types.StatusApproved {
		a.add(types.AuditFinalizationBlockedMismatch, "%s is %s with finalization_blocked set", where, d.Status.ShortName())
	}

	// Rounds (D-118, D-119).
	if d.Round == 0 && d.Status != types.StatusWaiting {
		a.add(types.AuditRoundMismatch, "%s is %s in round 0, which only a date never opened is", where, d.Status.ShortName())
	}
	for r := uint32(1); r <= d.Round && r != 0; r++ {
		if err := a.tick(); err != nil {
			return err
		}
		has, err := k.DistributionRounds.Has(ctx, collections.Join3(key.K1(), key.K2(), r))
		if err != nil {
			return err
		}
		if !has {
			a.add(types.AuditRoundRecordMissing, "%s has no record of round %d", where, r)
		}
	}
	var round types.DistributionRound
	roundFault := ""
	if d.Round > 0 {
		var err error
		round, roundFault, err = k.roundRecord(ctx, d)
		if err != nil {
			return err
		}
		if roundFault == "" {
			reset := round.ResetHeight != 0
			if (d.Status == types.StatusWaiting) != reset {
				a.add(types.AuditRoundMismatch, "%s is %s in round %d, whose reset_height is %d: WAITING after round 0 is a reset not yet reopened",
					where, d.Status.ShortName(), d.Round, round.ResetHeight)
			}
		}
	}

	// The approved root (D-72, D-76).
	if d.Status.ApprovedOrLater() {
		f := roundFault
		if f == "" && d.Round == 0 {
			f = "round 0"
		}
		if f == "" {
			var err error
			if f, err = k.approvedRootFault(ctx, d, round); err != nil {
				return err
			}
		}
		if f != "" {
			a.add(types.AuditApprovedRootMismatch, "%s does not match its approved root: %s", where, f)
		}
		if d.Summary != nil && fin {
			addAmount(finalized, d.Summary.RewardTotal)
		}
	} else if !d.HasNoApprovedRoot() {
		a.add(types.AuditApprovedRootMismatch, "%s is %s, but has a root, summary_root, rewards_root or summary", where, d.Status.ShortName())
	}
	return a.checkClaims(key, d, minted)
}

// checkClaims makes the claim checks of one distribution (D-67, D-222):
// its claims record, its claim chunks against the record, and its status
// against what has been paid.
func (a *auditor) checkClaims(key collections.Pair[string, uint32], d types.Distribution, minted *big.Int) error {
	k, ctx := a.k, a.ctx
	where := claimWhere(key)
	fin := types.IsFinalized(d)
	claims, fault, err := k.getClaims(ctx, key)
	if err != nil {
		return err
	}
	has := fault != "missing"
	if !fin {
		if has {
			a.add(types.AuditClaimsAlreadyRecorded, "%s is %s, but has a claims record", where, d.Status.ShortName())
		}
		chunk, err := k.hasClaimChunk(ctx, key.K1(), key.K2())
		if err != nil {
			return err
		}
		if chunk {
			a.add(types.AuditClaimsAlreadyRecorded, "%s is %s, but has a claim chunk", where, d.Status.ShortName())
		}
		return nil
	}
	if !has {
		a.add(types.AuditClaimsRecordMissing, "%s is %s, but has no claims record", where, d.Status.ShortName())
		return nil
	}
	if fault != "" {
		return nil // CheckRecordKeys does not walk claims records: checkClaimsRecords reports it
	}
	if claims.ClaimedRewardTotal.IsNil() || claims.ClaimedRewardTotal.IsNegative() {
		a.add(types.AuditClaimedTotalMismatch, "%s: its claims record's claimed_reward_total is unset or negative", where)
		return nil
	}
	addAmount(minted, claims.ClaimedRewardTotal)
	if d.Summary == nil {
		return nil // reported as approved_root_mismatch
	}
	r, total := d.Summary.RewardCount, d.Summary.RewardTotal
	n := claims.ClaimedRewardCount
	overTotal := total.IsNil() || claims.ClaimedRewardTotal.GT(total)
	if overTotal {
		a.add(types.AuditClaimedTotalMismatch, "%s: claimed_reward_total %s is above its summary's reward_total %s", where, claims.ClaimedRewardTotal, total)
	}
	if n > r {
		a.add(types.AuditClaimedCountMismatch, "%s: claimed_reward_count %d is above its %d rewards", where, n, r)
	}
	closed := d.Status == types.StatusClosed
	if closed {
		if n != r {
			a.add(types.AuditClaimedCountMismatch, "%s is CLOSED with claimed_reward_count %d of its %d rewards", where, n, r)
		}
		if !overTotal && !claims.ClaimedRewardTotal.Equal(total) {
			a.add(types.AuditClaimedTotalMismatch, "%s is CLOSED with claimed_reward_total %s of its summary's %s", where, claims.ClaimedRewardTotal, total)
		}
	}
	pruned, err := k.pruningStarted(ctx, key, func(p types.DistributionPruning) *types.PruningProgress { return p.ClaimChunks })
	if err != nil {
		return err
	}
	if !pruned {
		bits, _, chunkFault, err := k.countClaimedBits(ctx, key, r)
		if err != nil {
			return err
		}
		want := n
		if closed {
			want = r
		}
		if chunkFault || bits != want {
			a.add(types.AuditClaimChunksMismatch, "%s: its claim chunks have %d bits set below its %d rewards (a faulty chunk: %t), its claims record %d",
				where, bits, r, chunkFault, n)
		}
	}
	if d.Status == types.StatusFinalized && n == r {
		// Waiting for the end of the block, or a closing check failed: only
		// one that would close now was missed.
		c, err := k.closingChecks(ctx, key)
		if err != nil {
			return err
		}
		if len(c.reasons) == 0 {
			a.add(types.AuditClosingMissed, "%s is FINALIZED with every reward claimed, and every closing check holds", where)
		}
	}
	return nil
}

// checkTotals compares the module totals with the sums over the
// distributions (D-166).
func (a *auditor) checkTotals(minted, finalized *big.Int) error {
	t, err := a.k.GetModuleTotals(a.ctx)
	if err != nil {
		return err
	}
	if t.MintedTotal.IsNil() || t.MintedTotal.BigInt().Cmp(minted) != 0 {
		a.add(types.AuditMintedTotalMismatch, "minted_total is %s, the distributions' claimed_reward_total add up to %s", t.MintedTotal, minted)
	}
	if t.FinalizedTotal.IsNil() || t.FinalizedTotal.BigInt().Cmp(finalized) != 0 {
		a.add(types.AuditFinalizedTotalMismatch, "finalized_total is %s, the finalized distributions' reward_total add up to %s", t.FinalizedTotal, finalized)
	}
	if !t.MintedTotal.IsNil() && !t.FinalizedTotal.IsNil() && t.MintedTotal.GT(t.FinalizedTotal) {
		a.add(types.AuditMintedTotalMismatch, "minted_total %s is above finalized_total %s", t.MintedTotal, t.FinalizedTotal)
	}
	return nil
}

// checkClaimsRecords reports a claims record stored under another key, or
// with no distribution.
func (a *auditor) checkClaimsRecords() error {
	k, ctx := a.k, a.ctx
	return k.DistributionClaims.Walk(ctx, nil, func(key collections.Pair[string, uint32], c types.DistributionClaims) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		if f := types.ClaimsKeyMismatch(key.K1(), key.K2(), c); f != "" {
			a.add(types.AuditRecordMismatch, "the claims record under %s does not match its key (%s)", claimWhere(key), f)
		}
		has, err := k.Distributions.Has(ctx, key)
		if err != nil {
			return true, err
		}
		if !has {
			a.add(types.AuditClaimsAlreadyRecorded, "%s has a claims record, but no distribution", claimWhere(key))
		}
		return false, nil
	})
}

// checkPruning checks each pruning record (D-169, D-188, D-222) and
// ClaimChunksToPrune.
func (a *auditor) checkPruning() error {
	k, ctx := a.k, a.ctx
	err := k.DistributionPruning.Walk(ctx, nil, func(key collections.Pair[string, uint32], p types.DistributionPruning) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		where := claimWhere(key)
		if f := types.PruningKeyMismatch(key.K1(), key.K2(), p); f != "" {
			a.add(types.AuditRecordMismatch, "the pruning record under %s does not match its key (%s)", where, f)
			return false, nil
		}
		d, err := k.Distributions.Get(ctx, key)
		switch {
		case errors.Is(err, collections.ErrNotFound):
			a.add(types.AuditPruningMismatch, "%s has a pruning record, but no distribution", where)
			return false, nil
		case err != nil:
			return true, err
		}
		if p.Votes == nil && p.VoteCounters == nil && p.ClaimChunks == nil {
			a.add(types.AuditPruningMismatch, "%s has a pruning record with no kind set", where)
		}
		if (p.Votes != nil || p.VoteCounters != nil) && !types.IsFinalized(d) {
			a.add(types.AuditPruningMismatch, "%s is %s, but its votes or vote counters are being pruned", where, d.Status.ShortName())
		}
		if p.ClaimChunks != nil && d.Status != types.StatusClosed {
			a.add(types.AuditPruningMismatch, "%s is %s, but its claim chunks are being pruned", where, d.Status.ShortName())
		}
		kinds := []struct {
			name string
			pr   *types.PruningProgress
			left func() (bool, error)
		}{
			{"votes", p.Votes, func() (bool, error) {
				return anyKey(ctx, k.Votes, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, string](key.K1(), key.K2()))
			}},
			{"vote_counters", p.VoteCounters, func() (bool, error) {
				return anyKey(ctx, k.VoteCounters, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, string](key.K1(), key.K2()))
			}},
			{"claim_chunks", p.ClaimChunks, func() (bool, error) { return k.hasClaimChunk(ctx, key.K1(), key.K2()) }},
		}
		for _, kind := range kinds {
			if kind.pr == nil {
				continue
			}
			if err := types.ValidatePruningProgress(kind.pr); err != nil {
				a.add(types.AuditPruningMismatch, "%s: its %s pruning: %s", where, kind.name, err)
				continue
			}
			left, err := kind.left()
			if err != nil {
				return true, err
			}
			if (kind.pr.FinishedHeight > 0) == left {
				a.add(types.AuditPruningMismatch, "%s: its %s pruning has finished_height %d, and some are left: %t", where, kind.name, kind.pr.FinishedHeight, left)
			}
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	// ClaimChunksToPrune holds exactly the CLOSED distributions with a claim
	// chunk left whose chunks may be pruned.
	inSet := map[dayKey]bool{}
	if err := k.ClaimChunksToPrune.Walk(ctx, nil, func(key collections.Pair[string, uint32]) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		inSet[dayKeyOf(key)] = true
		d, err := k.Distributions.Get(ctx, key)
		if err != nil && !errors.Is(err, collections.ErrNotFound) {
			return true, err
		}
		chunk, cerr := k.hasClaimChunk(ctx, key.K1(), key.K2())
		if cerr != nil {
			return true, cerr
		}
		if err != nil || d.Status != types.StatusClosed || !chunk {
			a.add(types.AuditPruningMismatch, "%s is in ClaimChunksToPrune, but is not a CLOSED distribution with a claim chunk", claimWhere(key))
		}
		return false, nil
	}); err != nil {
		return err
	}
	return k.Distributions.Walk(ctx, nil, func(key collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		if d.Status != types.StatusClosed || inSet[dayKeyOf(key)] {
			return false, nil
		}
		c, fault, err := k.getClaims(ctx, key)
		if err != nil || fault != "" {
			return err != nil, err
		}
		if !types.ClaimChunksPrunable(d, &c) {
			return false, nil // reported by the claim checks; pruning keeps its chunks
		}
		chunk, err := k.hasClaimChunk(ctx, key.K1(), key.K2())
		if err != nil {
			return true, err
		}
		if chunk {
			a.add(types.AuditPruningMismatch, "%s is CLOSED with claim chunks left, but is not in ClaimChunksToPrune", claimWhere(key))
		}
		return false, nil
	})
}

// anyKey reports whether a map has a key under prefix, reading at most one.
func anyKey[K, V any](ctx context.Context, m collections.Map[K, V], prefix collections.Ranger[K]) (bool, error) {
	it, err := m.Iterate(ctx, prefix)
	if err != nil {
		return false, err
	}
	defer it.Close()
	return it.Valid(), nil
}

// checkTallies checks each tally against its distribution and round
// (types.CheckTally), and each approved round's tally and root tally (D-6,
// D-22): the tally approved it, with the round's root, height and time; the
// root has a root tally; and it meets every threshold of the tally.
func (a *auditor) checkTallies() error {
	k, ctx := a.k, a.ctx
	if err := k.Tallies.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint32], t types.Tally) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		where := fmt.Sprintf("tally of %s round %d", claimWhere(collections.Join(key.K1(), key.K2())), key.K3())
		d, err := k.Distributions.Get(ctx, collections.Join(key.K1(), key.K2()))
		switch {
		case errors.Is(err, collections.ErrNotFound):
			a.add(types.AuditTallyMismatch, "%s: no distribution", where)
			return false, nil
		case err != nil:
			return true, err
		}
		if key.K3() == 0 || key.K3() > d.Round {
			a.add(types.AuditTallyMismatch, "%s: the distribution is in round %d", where, d.Round)
			return false, nil
		}
		round, err := k.DistributionRounds.Get(ctx, key)
		switch {
		case errors.Is(err, collections.ErrNotFound):
			return false, nil // round_record_missing
		case err != nil:
			return true, err
		}
		if err := types.CheckTally(t, d, round); err != nil {
			a.add(types.AuditTallyMismatch, "%s: %s", where, err)
		}
		return false, nil
	}); err != nil {
		return err
	}
	return k.DistributionRounds.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint32], r types.DistributionRound) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		if len(r.ApprovedRoot) == 0 {
			return false, nil
		}
		where := fmt.Sprintf("approved round %d of %s", key.K3(), claimWhere(collections.Join(key.K1(), key.K2())))
		t, err := k.Tallies.Get(ctx, key)
		switch {
		case errors.Is(err, collections.ErrNotFound):
			a.add(types.AuditTallyMismatch, "%s has no tally", where)
			return false, nil
		case err != nil:
			return true, err
		}
		if !t.Approved || !bytes.Equal(t.ApprovedRoot, r.ApprovedRoot) || t.Height != r.ApprovedHeight ||
			r.ApprovedTime == nil || !t.Time.Equal(*r.ApprovedTime) {
			a.add(types.AuditTallyMismatch, "%s: its tally is not its approval", where)
			return false, nil
		}
		rt, err := k.RootTallies.Get(ctx, collections.Join4(key.K1(), key.K2(), key.K3(), r.ApprovedRoot))
		switch {
		case errors.Is(err, collections.ErrNotFound):
			a.add(types.AuditTallyMismatch, "%s has no root tally for its approved root", where)
			return false, nil
		case err != nil:
			return true, err
		}
		if !t.VoterGroups.RootMeets(rt) {
			a.add(types.AuditTallyMismatch, "%s: its approved root's tally does not meet every threshold of its tally", where)
		}
		return false, nil
	})
}

// checkChallenges checks the challenges (D-49): each is stored under its own
// id, on a date that exists, and in ChallengesByDistribution; no finalized
// date has one OPEN or UNDER_REVIEW; each date's open_challenge_count is the
// number it has; each support's challenge exists; and the module account
// holds the bonds of the OPEN and UNDER_REVIEW ones.
func (a *auditor) checkChallenges() error {
	k, ctx := a.k, a.ctx
	open := map[dayKey]uint64{}
	index := map[challengeKey]bool{}
	held := sdk.NewCoins()
	if err := k.Challenges.Walk(ctx, nil, func(id uint64, c types.Challenge) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		if c.Id != id {
			a.add(types.AuditRecordMismatch, "the challenge stored under %d has id %d", id, c.Id)
		}
		index[challengeKey{c.DistributionType, c.Day, id}] = true
		key := collections.Join(c.DistributionType, c.Day)
		d, err := k.Distributions.Get(ctx, key)
		switch {
		case errors.Is(err, collections.ErrNotFound):
			a.add(types.AuditRecordMismatch, "challenge %d is on %s, which has no distribution", id, claimWhere(key))
			return false, nil
		case err != nil:
			return true, err
		}
		if !types.IsUnresolved(c.Status) {
			return false, nil
		}
		if !c.Bond.Amount.IsNil() && c.Bond.Amount.IsPositive() && c.Bond.Validate() == nil {
			held = held.Add(c.Bond)
		}
		if types.IsFinalized(d) {
			a.add(types.AuditChallengeStillOpen, "challenge %d on %s is %s, but the date is %s", id, claimWhere(key), c.Status.ShortName(), d.Status.ShortName())
		}
		open[dayKeyOf(key)]++
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.ChallengesByDistribution.Walk(ctx, nil, func(key collections.Triple[string, uint32, uint64]) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		ck := challengeKey{key.K1(), key.K2(), key.K3()}
		if !index[ck] {
			a.add(types.AuditRecordMismatch, "the challenge index entry %s/%d has no matching challenge", claimWhere(collections.Join(key.K1(), key.K2())), key.K3())
		}
		delete(index, ck)
		return false, nil
	}); err != nil {
		return err
	}
	// The problems are sorted at the end, so the map's order does not
	// matter.
	for key := range index {
		a.add(types.AuditRecordMismatch, "challenge %d on %s is missing from the challenge index", key.id, claimWhere(collections.Join(key.typ, key.day)))
	}
	// open_challenge_count, for every date: those with open challenges, and
	// those whose count is above 0.
	if err := k.Distributions.Walk(ctx, nil, func(key collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		if n := open[dayKeyOf(key)]; uint64(d.OpenChallengeCount) != n {
			a.add(types.AuditOpenChallengeMismatch, "%s has open_challenge_count %d, and %d challenges OPEN or UNDER_REVIEW", claimWhere(key), d.OpenChallengeCount, n)
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.ChallengeSupporters.Walk(ctx, nil, func(key collections.Pair[uint64, string], s types.ChallengeSupporter) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		if s.ChallengeId != key.K1() || s.Address != key.K2() {
			a.add(types.AuditRecordMismatch, "the support stored under %d/%s is %d/%s", key.K1(), key.K2(), s.ChallengeId, s.Address)
		}
		has, err := k.Challenges.Has(ctx, key.K1())
		if err != nil {
			return true, err
		}
		if !has {
			a.add(types.AuditSupporterWithoutChallenge, "the support of %s is for challenge %d, which does not exist", key.K2(), key.K1())
		}
		return false, nil
	}); err != nil {
		return err
	}
	if err := k.checkBondsHeld(ctx, held); err != nil {
		a.add(types.AuditBondsNotCovered, "%s", err)
	}
	return nil
}

// dayKey is a distribution's type and date as a map key: a
// collections.Pair holds pointers, so two pairs of the same type and date
// are not equal as map keys.
type dayKey struct {
	typ string
	day uint32
}

func dayKeyOf(key collections.Pair[string, uint32]) dayKey { return dayKey{key.K1(), key.K2()} }

// challengeKey is a challenge's ChallengesByDistribution key as a map key.
type challengeKey struct {
	typ string
	day uint32
	id  uint64
}
