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

// Audit is the module audit. It checks every invariant of the Technical
// reference (13) over everything the module has stored, every type and date,
// closed distributions included, and returns every problem it finds, each
// with its code and the record and what does not agree. It only reads: it
// writes nothing, emits nothing and logs nothing. It is the call an upgrade
// handler makes last, through UpgradeAudit, and the one the ModuleAudit query
// makes; no block step or message calls it.
//
// The checks of one distribution and the records stored under its type and
// date are written once (auditDistribution) and are the same as the
// DistributionAudit query's. The module audit adds what needs more than one
// distribution: the order of a type's dates, its finalized run, the module
// totals, the type records, snapshots and voting agents, the challenges
// themselves and their supports, the bonds held, and checkOrphans' checks of
// the records stored under a type and date with no distribution: the keys of
// its rounds, candidate roots, votes, vote counters, root tallies, tallies,
// claims records and pruning records, an approved round's tally, and that a
// tally, claims record, pruning record, entry in ClaimChunksToPrune or
// challenge index entry has no distribution. Such a round, candidate root,
// vote, vote counter or root tally is not reported for that alone, and the
// keys of claim chunks are not checked.
//
// It stops, with the context's error, when ctx is cancelled or its deadline
// passes, checked every auditTick records read. Its work grows with the whole
// state: it reads each record the module stores, and a distribution's
// rounds, candidate roots, votes, vote counters, root tallies, tallies,
// claims record, pruning record and index entries twice, once for that
// distribution and once by key to find those with no distribution. It does not validate the state as genesis:
// between an upgrade's handler and the next block the state can rightly fail
// genesis validation, as when a backfilling upgrade leaves the dates to its
// first BeginBlock.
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
	a := &auditor{
		k: k, ctx: ctx,
		minted: new(big.Int), finalized: new(big.Int),
		dists: map[dayKey]bool{}, indexed: map[challengeKey]bool{},
	}
	if err := a.run(); err != nil {
		return nil, err
	}
	return a.sorted(), nil
}

// AuditDistribution checks everything stored for the distribution under key
// (auditDistribution: the module audit's checks of one distribution), and
// returns its problems, sorted as Audit's, and how many records of each kind
// are stored under its type and date. It only reads. The distribution must
// exist: the caller reads it first. It stops as Audit does.
func (k Keeper) AuditDistribution(ctx context.Context, key collections.Pair[string, uint32], d types.Distribution) ([]types.AuditProblem, types.DistributionRecordCounts, error) {
	a := &auditor{k: k, ctx: ctx}
	if err := ctx.Err(); err != nil {
		return nil, types.DistributionRecordCounts{}, err
	}
	counts, err := a.auditDistribution(key, d)
	if err != nil {
		return nil, counts, err
	}
	return a.sorted(), counts, nil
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

// auditor is one run of the module audit or of one distribution's.
type auditor struct {
	k        Keeper
	ctx      context.Context
	read     int
	problems []types.AuditProblem

	// Set only for the module audit: the distributions' claimed totals and
	// finalized reward_totals, the type and date of every distribution, and
	// every challenge index entry read under a distribution.
	minted, finalized *big.Int
	dists             map[dayKey]bool
	indexed           map[challengeKey]bool
}

func (a *auditor) add(code, format string, args ...any) {
	a.problems = append(a.problems, types.AuditProblem{Code: code, Detail: fmt.Sprintf(format, args...)})
}

// mismatch adds a record stored under the wrong key (one of the ...KeyFault
// functions' words), with CheckRecordKeys' wording; "" adds nothing.
func (a *auditor) mismatch(fault string) {
	if fault != "" {
		a.add(types.AuditRecordMismatch, "%s", types.ErrRecordMismatch.Wrap(fault))
	}
}

// sorted returns the problems sorted by code and then detail.
func (a *auditor) sorted() []types.AuditProblem {
	sort.SliceStable(a.problems, func(i, j int) bool {
		x, y := a.problems[i], a.problems[j]
		if x.Code != y.Code {
			return x.Code < y.Code
		}
		return x.Detail < y.Detail
	})
	return a.problems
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
		a.add(types.AuditInvalidVoterGroups, "the coded voter groups: %s", err)
	} else if err := types.ValidateVoterGroupSettings(k.config.Voting.Groups); err != nil {
		a.add(types.AuditInvalidVoterGroups, "the coded voter groups: %s", err)
	}
	// The records no distribution holds: type records, snapshots, voting
	// agents and their index.
	if err := k.Snapshots.Walk(ctx, nil, func(day uint32, s types.Snapshot) (bool, error) {
		a.mismatch(snapshotKeyFault(day, s))
		return false, a.tick()
	}); err != nil {
		return err
	}
	if err := k.VotingAgents.Walk(ctx, nil, func(agent string, g types.VotingAgent) (bool, error) {
		a.mismatch(agentKeyFault(agent, g))
		return false, a.tick()
	}); err != nil {
		return err
	}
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
		a.mismatch(typeKeyFault(id, s))
		states[id] = s
		return false, a.tick()
	}); err != nil {
		return err
	}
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
		a.dists[dayKeyOf(key)] = true
		if _, err := a.auditDistribution(key, d); err != nil {
			return true, err
		}
		if distributionKeyMismatch(key, d) != "" {
			// Reported; its fields cannot be trusted.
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
		return false, nil
	}); err != nil {
		return err
	}
	endType()

	if err := a.checkTotals(a.minted, a.finalized); err != nil {
		return err
	}
	if err := a.checkOrphans(); err != nil {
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

// auditDistribution makes every check of the distribution stored under key
// and of the records stored under its type and date, and counts those
// records. The module audit and the DistributionAudit query both call it, so
// their checks of one distribution are the same. A distribution stored under
// another type or date is reported, and then only its records' keys are
// checked: its own fields cannot be trusted.
func (a *auditor) auditDistribution(key collections.Pair[string, uint32], d types.Distribution) (types.DistributionRecordCounts, error) {
	var n types.DistributionRecordCounts
	fault := distributionKeyFault(key, d)
	a.mismatch(fault)
	ok := fault == ""
	if ok {
		if err := a.checkDistribution(key, d); err != nil {
			return n, err
		}
	} else if err := a.checkClaimsKey(key); err != nil {
		return n, err
	}
	for _, check := range []func(collections.Pair[string, uint32], types.Distribution, bool, *types.DistributionRecordCounts) error{
		a.checkRounds, a.checkVoting, a.checkTallies, a.checkChallengeIndex, a.checkPruning,
	} {
		if err := check(key, d, ok, &n); err != nil {
			return n, err
		}
	}
	return n, nil
}

// checkDistribution makes the checks of one distribution stored under its
// own key, and, in the module audit, adds its claimed total to minted and,
// when it is finalized, its reward_total to finalized.
func (a *auditor) checkDistribution(key collections.Pair[string, uint32], d types.Distribution) error {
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
		if d.Summary != nil && fin && a.finalized != nil {
			addAmount(a.finalized, d.Summary.RewardTotal)
		}
	} else if !d.HasNoApprovedRoot() {
		a.add(types.AuditApprovedRootMismatch, "%s is %s, but has a root, summary_root, rewards_root or summary", where, d.Status.ShortName())
	}
	return a.checkClaims(key, d)
}

// checkClaims makes the claim checks of one distribution (D-67, D-222):
// its claims record, its claim chunks against the record, and its status
// against what has been paid.
func (a *auditor) checkClaims(key collections.Pair[string, uint32], d types.Distribution) error {
	k, ctx := a.k, a.ctx
	where := claimWhere(key)
	fin := types.IsFinalized(d)
	claims, fault, err := k.getClaims(ctx, key)
	if err != nil {
		return err
	}
	has := fault != "missing"
	if has && fault != "" {
		// Its fields cannot be trusted; it is reported whatever the status.
		a.add(types.AuditRecordMismatch, "the claims record under %s does not match its key (%s)", where, fault)
	}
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
		return nil // reported above
	}
	if claims.ClaimedRewardTotal.IsNil() || claims.ClaimedRewardTotal.IsNegative() {
		a.add(types.AuditClaimedTotalMismatch, "%s: its claims record's claimed_reward_total is unset or negative", where)
		return nil
	}
	if a.minted != nil {
		addAmount(a.minted, claims.ClaimedRewardTotal)
	}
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
		if len(c.failed) == 0 {
			a.add(types.AuditClosingMissed, "%s is FINALIZED with every reward claimed, and every closing check holds", where)
		}
	}
	return nil
}

// checkClaimsKey reports a claims record stored under key whose own type
// or date is not the key's, for a distribution whose own fields cannot be
// trusted, so that checkClaims is not made.
func (a *auditor) checkClaimsKey(key collections.Pair[string, uint32]) error {
	_, fault, err := a.k.getClaims(a.ctx, key)
	if err == nil && fault != "" && fault != "missing" {
		a.add(types.AuditRecordMismatch, "the claims record under %s does not match its key (%s)", claimWhere(key), fault)
	}
	return err
}

// walkRange walks the records of m in rng, counting each as a read, and
// returns how many there are.
func walkRange[K, V any](a *auditor, m collections.Map[K, V], rng collections.Ranger[K], each func(K, V) error) (uint64, error) {
	var n uint64
	err := m.Walk(a.ctx, rng, func(key K, v V) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		n++
		return false, each(key, v)
	})
	return n, err
}

// checkRounds checks each round record of a distribution: it is stored
// under its own key, and an approved round has its tally and root tally
// (D-6, D-22): the tally approved it, with the round's root, height and
// time; the root has a root tally; and it meets every threshold of the
// tally.
func (a *auditor) checkRounds(key collections.Pair[string, uint32], _ types.Distribution, ok bool, n *types.DistributionRecordCounts) error {
	var err error
	n.RoundCount, err = walkRange(a, a.k.DistributionRounds, collections.NewSuperPrefixedTripleRange[string, uint32, uint32](key.K1(), key.K2()),
		func(rk collections.Triple[string, uint32, uint32], r types.DistributionRound) error {
			a.mismatch(roundKeyFault(rk, r))
			if !ok || len(r.ApprovedRoot) == 0 {
				return nil
			}
			return a.checkApprovedRound(rk, r)
		})
	return err
}

func (a *auditor) checkApprovedRound(key collections.Triple[string, uint32, uint32], r types.DistributionRound) error {
	k, ctx := a.k, a.ctx
	where := fmt.Sprintf("approved round %d of %s", key.K3(), claimWhere(collections.Join(key.K1(), key.K2())))
	t, err := k.Tallies.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		a.add(types.AuditTallyMismatch, "%s has no tally", where)
		return nil
	case err != nil:
		return err
	}
	if !t.Approved || !bytes.Equal(t.ApprovedRoot, r.ApprovedRoot) || t.Height != r.ApprovedHeight ||
		r.ApprovedTime == nil || !t.Time.Equal(*r.ApprovedTime) {
		a.add(types.AuditTallyMismatch, "%s: its tally is not its approval", where)
		return nil
	}
	rt, err := k.RootTallies.Get(ctx, collections.Join4(key.K1(), key.K2(), key.K3(), r.ApprovedRoot))
	switch {
	case errors.Is(err, collections.ErrNotFound):
		a.add(types.AuditTallyMismatch, "%s has no root tally for its approved root", where)
		return nil
	case err != nil:
		return err
	}
	if !t.VoterGroups.RootMeets(rt) {
		a.add(types.AuditTallyMismatch, "%s: its approved root's tally does not meet every threshold of its tally", where)
	}
	return nil
}

// checkVoting checks that each candidate root, vote, vote counter and root
// tally of a distribution is stored under its own key, and counts them.
func (a *auditor) checkVoting(key collections.Pair[string, uint32], _ types.Distribution, _ bool, n *types.DistributionRecordCounts) error {
	k := a.k
	var err error
	if n.CandidateRootCount, err = walkRange(a, k.CandidateRoots, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, []byte](key.K1(), key.K2()),
		func(rk collections.Quad[string, uint32, uint32, []byte], r types.CandidateRoot) error {
			a.mismatch(candidateRootKeyFault(rk, r))
			return nil
		}); err != nil {
		return err
	}
	if n.VoteCount, err = walkRange(a, k.Votes, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, string](key.K1(), key.K2()),
		func(vk collections.Quad[string, uint32, uint32, string], v types.Vote) error {
			a.mismatch(voteKeyFault(vk, v))
			return nil
		}); err != nil {
		return err
	}
	if n.VoteCounterCount, err = walkRange(a, k.VoteCounters, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, string](key.K1(), key.K2()),
		func(ck collections.Quad[string, uint32, uint32, string], c types.VoteCounter) error {
			a.mismatch(counterKeyFault(ck, c))
			return nil
		}); err != nil {
		return err
	}
	n.RootTallyCount, err = walkRange(a, k.RootTallies, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, []byte](key.K1(), key.K2()),
		func(tk collections.Quad[string, uint32, uint32, []byte], t types.RootTally) error {
			a.mismatch(rootTallyKeyFault(tk, t))
			return nil
		})
	return err
}

// checkTallies checks each tally of a distribution: it is stored under its
// own key, it is of a round the distribution has opened, and it agrees with
// the distribution and its round (types.CheckTally).
func (a *auditor) checkTallies(key collections.Pair[string, uint32], d types.Distribution, ok bool, n *types.DistributionRecordCounts) error {
	k, ctx := a.k, a.ctx
	var err error
	n.TallyCount, err = walkRange(a, k.Tallies, collections.NewSuperPrefixedTripleRange[string, uint32, uint32](key.K1(), key.K2()),
		func(tk collections.Triple[string, uint32, uint32], t types.Tally) error {
			a.mismatch(tallyKeyFault(tk, t))
			if !ok {
				return nil
			}
			where := fmt.Sprintf("tally of %s round %d", claimWhere(key), tk.K3())
			if tk.K3() == 0 || tk.K3() > d.Round {
				a.add(types.AuditTallyMismatch, "%s: the distribution is in round %d", where, d.Round)
				return nil
			}
			round, err := k.DistributionRounds.Get(ctx, tk)
			switch {
			case errors.Is(err, collections.ErrNotFound):
				return nil // round_record_missing
			case err != nil:
				return err
			}
			if err := types.CheckTally(t, d, round); err != nil {
				a.add(types.AuditTallyMismatch, "%s: %s", where, err)
			}
			return nil
		})
	return err
}

// checkChallengeIndex checks a distribution's challenges, as its entries in
// ChallengesByDistribution name them (D-49): each entry has its challenge,
// no finalized date has one OPEN or UNDER_REVIEW, and open_challenge_count is
// the number OPEN or UNDER_REVIEW. A challenge missing from the index needs
// every challenge read: the module audit reports it (checkChallenges).
func (a *auditor) checkChallengeIndex(key collections.Pair[string, uint32], d types.Distribution, ok bool, n *types.DistributionRecordCounts) error {
	var open uint64
	var err error
	n.ChallengeCount, err = walkRange(a, collections.Map[collections.Triple[string, uint32, uint64], collections.NoValue](a.k.ChallengesByDistribution), collections.NewSuperPrefixedTripleRange[string, uint32, uint64](key.K1(), key.K2()),
		func(ik collections.Triple[string, uint32, uint64], _ collections.NoValue) error {
			c, found, err := a.indexedChallenge(ik)
			if err != nil || !found {
				return err
			}
			if !types.IsUnresolved(c.Status) {
				return nil
			}
			open++
			if ok && types.IsFinalized(d) {
				a.add(types.AuditChallengeStillOpen, "challenge %d on %s is %s, but the date is %s", ik.K3(), claimWhere(key), c.Status.ShortName(), d.Status.ShortName())
			}
			return nil
		})
	if err != nil {
		return err
	}
	if ok && uint64(d.OpenChallengeCount) != open {
		a.add(types.AuditOpenChallengeMismatch, "%s has open_challenge_count %d, and %d challenges OPEN or UNDER_REVIEW", claimWhere(key), d.OpenChallengeCount, open)
	}
	return nil
}

// indexedChallenge reads the challenge a ChallengesByDistribution entry
// names, and reports the entry when there is no such challenge on its type
// and date. The module audit notes each entry, to find the challenges
// missing from the index.
func (a *auditor) indexedChallenge(ik collections.Triple[string, uint32, uint64]) (types.Challenge, bool, error) {
	if a.indexed != nil {
		a.indexed[challengeKey{ik.K1(), ik.K2(), ik.K3()}] = true
	}
	c, err := a.k.Challenges.Get(a.ctx, ik.K3())
	switch {
	case errors.Is(err, collections.ErrNotFound):
	case err != nil:
		return c, false, err
	case c.DistributionType == ik.K1() && c.Day == ik.K2():
		return c, true, nil
	}
	a.add(types.AuditRecordMismatch, "the challenge index entry %s/%d has no matching challenge", claimWhere(collections.Join(ik.K1(), ik.K2())), ik.K3())
	return c, false, nil
}

// checkPruning counts a distribution's claim chunks, and checks its pruning
// record (D-169, D-188, D-222) and its place in ClaimChunksToPrune, which
// holds exactly the CLOSED distributions with a claim chunk left whose chunks
// may be pruned.
func (a *auditor) checkPruning(key collections.Pair[string, uint32], d types.Distribution, ok bool, n *types.DistributionRecordCounts) error {
	k, ctx := a.k, a.ctx
	where := claimWhere(key)
	var err error
	if n.ClaimChunkCount, err = walkRange(a, k.ClaimChunks, collections.NewSuperPrefixedTripleRange[string, uint32, uint64](key.K1(), key.K2()),
		func(collections.Triple[string, uint32, uint64], types.ClaimChunk) error { return nil }); err != nil {
		return err
	}
	p, err := k.DistributionPruning.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
	case err != nil:
		return err
	default:
		if f := types.PruningKeyMismatch(key.K1(), key.K2(), p); f != "" {
			a.add(types.AuditRecordMismatch, "the pruning record under %s does not match its key (%s)", where, f)
		} else if ok {
			a.checkPruningRecord(where, d, p, n)
		}
	}
	inSet, err := k.ClaimChunksToPrune.Has(ctx, key)
	if err != nil || !ok {
		return err
	}
	chunk := n.ClaimChunkCount > 0
	if inSet && (d.Status != types.StatusClosed || !chunk) {
		a.add(types.AuditPruningMismatch, "%s is in ClaimChunksToPrune, but is not a CLOSED distribution with a claim chunk", where)
	}
	if inSet || d.Status != types.StatusClosed || !chunk {
		return nil
	}
	c, fault, err := k.getClaims(ctx, key)
	if err != nil || fault != "" || !types.ClaimChunksPrunable(d, &c) {
		return err // a faulty one is reported by the claim checks; pruning keeps its chunks
	}
	a.add(types.AuditPruningMismatch, "%s is CLOSED with claim chunks left, but is not in ClaimChunksToPrune", where)
	return nil
}

// checkPruningRecord checks a pruning record stored under its own key
// against its distribution and what is left of each kind it prunes.
func (a *auditor) checkPruningRecord(where string, d types.Distribution, p types.DistributionPruning, n *types.DistributionRecordCounts) {
	if p.Votes == nil && p.VoteCounters == nil && p.ClaimChunks == nil {
		a.add(types.AuditPruningMismatch, "%s has a pruning record with no kind set", where)
	}
	if (p.Votes != nil || p.VoteCounters != nil) && !types.IsFinalized(d) {
		a.add(types.AuditPruningMismatch, "%s is %s, but its votes or vote counters are being pruned", where, d.Status.ShortName())
	}
	if p.ClaimChunks != nil && d.Status != types.StatusClosed {
		a.add(types.AuditPruningMismatch, "%s is %s, but its claim chunks are being pruned", where, d.Status.ShortName())
	}
	for _, kind := range []struct {
		name string
		pr   *types.PruningProgress
		left bool
	}{
		{"votes", p.Votes, n.VoteCount > 0},
		{"vote_counters", p.VoteCounters, n.VoteCounterCount > 0},
		{"claim_chunks", p.ClaimChunks, n.ClaimChunkCount > 0},
	} {
		if kind.pr == nil {
			continue
		}
		if err := types.ValidatePruningProgress(kind.pr); err != nil {
			a.add(types.AuditPruningMismatch, "%s: its %s pruning: %s", where, kind.name, err)
			continue
		}
		if (kind.pr.FinishedHeight > 0) == kind.left {
			a.add(types.AuditPruningMismatch, "%s: its %s pruning has finished_height %d, and some are left: %t", where, kind.name, kind.pr.FinishedHeight, kind.left)
		}
	}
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

// checkOrphans checks the records stored under a type and date that has no
// distribution: auditDistribution checked all the others. Each round,
// candidate root, vote, vote counter, root tally, tally, claims record and
// pruning record is checked against its key; a round with an approved root
// has its tally and root tally checked (checkApprovedRound); and a tally,
// claims record, pruning record, entry in ClaimChunksToPrune or challenge
// index entry is reported for having no distribution. A round, candidate
// root, vote, vote counter or root tally is not reported for having none,
// and claim chunks are not read. Their keys alone tell whether there is a
// distribution, so the walks read each record of the module's distributions
// again.
func (a *auditor) checkOrphans() error {
	k := a.k
	orphan := func(typ string, day uint32) bool { return !a.dists[dayKey{typ, day}] }
	if _, err := walkRange(a, k.DistributionRounds, nil, func(key collections.Triple[string, uint32, uint32], r types.DistributionRound) error {
		if !orphan(key.K1(), key.K2()) {
			return nil
		}
		a.mismatch(roundKeyFault(key, r))
		if len(r.ApprovedRoot) == 0 {
			return nil
		}
		return a.checkApprovedRound(key, r)
	}); err != nil {
		return err
	}
	if _, err := walkRange(a, k.CandidateRoots, nil, func(key collections.Quad[string, uint32, uint32, []byte], r types.CandidateRoot) error {
		if orphan(key.K1(), key.K2()) {
			a.mismatch(candidateRootKeyFault(key, r))
		}
		return nil
	}); err != nil {
		return err
	}
	if _, err := walkRange(a, k.Votes, nil, func(key collections.Quad[string, uint32, uint32, string], v types.Vote) error {
		if orphan(key.K1(), key.K2()) {
			a.mismatch(voteKeyFault(key, v))
		}
		return nil
	}); err != nil {
		return err
	}
	if _, err := walkRange(a, k.VoteCounters, nil, func(key collections.Quad[string, uint32, uint32, string], c types.VoteCounter) error {
		if orphan(key.K1(), key.K2()) {
			a.mismatch(counterKeyFault(key, c))
		}
		return nil
	}); err != nil {
		return err
	}
	if _, err := walkRange(a, k.RootTallies, nil, func(key collections.Quad[string, uint32, uint32, []byte], t types.RootTally) error {
		if orphan(key.K1(), key.K2()) {
			a.mismatch(rootTallyKeyFault(key, t))
		}
		return nil
	}); err != nil {
		return err
	}
	if _, err := walkRange(a, k.Tallies, nil, func(key collections.Triple[string, uint32, uint32], t types.Tally) error {
		if orphan(key.K1(), key.K2()) {
			a.mismatch(tallyKeyFault(key, t))
			a.add(types.AuditTallyMismatch, "tally of %s round %d: no distribution", claimWhere(collections.Join(key.K1(), key.K2())), key.K3())
		}
		return nil
	}); err != nil {
		return err
	}
	if _, err := walkRange(a, k.DistributionClaims, nil, func(key collections.Pair[string, uint32], c types.DistributionClaims) error {
		if !orphan(key.K1(), key.K2()) {
			return nil
		}
		if f := types.ClaimsKeyMismatch(key.K1(), key.K2(), c); f != "" {
			a.add(types.AuditRecordMismatch, "the claims record under %s does not match its key (%s)", claimWhere(key), f)
		}
		a.add(types.AuditClaimsAlreadyRecorded, "%s has a claims record, but no distribution", claimWhere(key))
		return nil
	}); err != nil {
		return err
	}
	if _, err := walkRange(a, k.DistributionPruning, nil, func(key collections.Pair[string, uint32], p types.DistributionPruning) error {
		if !orphan(key.K1(), key.K2()) {
			return nil
		}
		if f := types.PruningKeyMismatch(key.K1(), key.K2(), p); f != "" {
			a.add(types.AuditRecordMismatch, "the pruning record under %s does not match its key (%s)", claimWhere(key), f)
			return nil
		}
		a.add(types.AuditPruningMismatch, "%s has a pruning record, but no distribution", claimWhere(key))
		return nil
	}); err != nil {
		return err
	}
	if _, err := walkRange(a, collections.Map[collections.Pair[string, uint32], collections.NoValue](k.ClaimChunksToPrune), nil, func(key collections.Pair[string, uint32], _ collections.NoValue) error {
		if orphan(key.K1(), key.K2()) {
			a.add(types.AuditPruningMismatch, "%s is in ClaimChunksToPrune, but is not a CLOSED distribution with a claim chunk", claimWhere(key))
		}
		return nil
	}); err != nil {
		return err
	}
	_, err := walkRange(a, collections.Map[collections.Triple[string, uint32, uint64], collections.NoValue](k.ChallengesByDistribution), nil, func(key collections.Triple[string, uint32, uint64], _ collections.NoValue) error {
		if !orphan(key.K1(), key.K2()) {
			return nil
		}
		_, _, err := a.indexedChallenge(key)
		return err
	})
	return err
}

// checkChallenges checks the challenges themselves (D-49): each is stored
// under its own id, on a date that exists, and in ChallengesByDistribution;
// each support's challenge exists; and the module account holds the bonds of
// the OPEN and UNDER_REVIEW ones. The checks of each date's challenges are
// auditDistribution's.
func (a *auditor) checkChallenges() error {
	k, ctx := a.k, a.ctx
	held := sdk.NewCoins()
	if err := k.Challenges.Walk(ctx, nil, func(id uint64, c types.Challenge) (bool, error) {
		if err := a.tick(); err != nil {
			return true, err
		}
		if c.Id != id {
			a.add(types.AuditRecordMismatch, "the challenge stored under %d has id %d", id, c.Id)
		}
		key := collections.Join(c.DistributionType, c.Day)
		if !a.indexed[challengeKey{c.DistributionType, c.Day, id}] {
			a.add(types.AuditRecordMismatch, "challenge %d on %s is missing from the challenge index", id, claimWhere(key))
		}
		if !a.dists[dayKeyOf(key)] {
			a.add(types.AuditRecordMismatch, "challenge %d is on %s, which has no distribution", id, claimWhere(key))
			return false, nil
		}
		if types.IsUnresolved(c.Status) && !c.Bond.Amount.IsNil() && c.Bond.Amount.IsPositive() && c.Bond.Validate() == nil {
			held = held.Add(c.Bond)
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
