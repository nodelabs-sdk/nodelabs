package keeper

import (
	"context"
	"errors"
	"strings"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Pruning (Technical reference 8.6; D-169, D-188, D-222).
//
// The module prunes nothing unless the network turns a kind on in its coded
// configuration: pruning.votes, pruning.vote_counters, pruning.claim_chunks.
// It prunes only in blocks whose height is a multiple of pruning.interval;
// other blocks read nothing for it. A pruning block deletes at most
// pruning.max_records_per_block records, across every type and kind, in this
// order:
//
//  1. for each distribution type, in ID order: its votes, then its vote
//     counters, of every round, each in key order, so the oldest date goes
//     first. Each is read from the type's first key, which is always its
//     oldest date: a date after the type's last_finalized_day, or no key,
//     means nothing to prune. Only finalization makes a date's votes and
//     counters prunable (D-169), and FINALIZED never moves back, so nothing
//     reads them again: a finalized date refuses votes before reading a vote
//     or a counter, and is never tallied again;
//  2. then claim chunks, for each distribution in ClaimChunksToPrune, in key
//     order. Before any chunk of a distribution is deleted, in each block that
//     reaches it, the distribution and its claims record are read again
//     (types.ClaimChunksPrunable): its chunks are pruned only if it is
//     CLOSED, claimed_reward_count is R and claimed_reward_total is its
//     summary's reward_total. Otherwise they are kept for good: it leaves
//     ClaimChunksToPrune, and one line in the node's log says why. A CLOSED
//     distribution never changes status again, a claim on it reports every
//     item already paid without reading a chunk, and the queries answer from
//     its DistributionPruning record, so nothing reads a pruned chunk.
//
// Candidate roots, root tallies, tallies and round records are never pruned.
//
// Each distribution pruned has a DistributionPruning record with the
// progress of each kind: started_height is written in the block of the first
// delete of that kind, before it, so a kind with no progress has all its
// records; finished_height is written when none of that kind is left. Pruning
// reads one key past the ones it deletes: if that key is another
// distribution's, or there is none, the distribution is finished. Each
// record changed in a block is written once, before any delete.
//
// Only keys are read, never the records deleted. The work of a pruning block
// is bounded: at most max_records_per_block deletes, one key more for each
// kind of each type, one pruning record per distribution touched, and at most
// max_records_per_block distributions of ClaimChunksToPrune checked.

// pruner is one block's pruning: what it will delete and the pruning records
// it changes, kept in the order first touched, so they are written in a fixed
// order.
type pruner struct {
	k      Keeper
	height int64
	budget int
	// records are the pruning records read in this block, in the order
	// first touched, and changed whether this block changed each; index
	// finds one by its distribution.
	records []*types.DistributionPruning
	changed []bool
	index   map[dayKey]int
	votes   []collections.Quad[string, uint32, uint32, string]
	counts  []collections.Quad[string, uint32, uint32, string]
	chunks  []collections.Triple[string, uint32, uint64]
	// queued are the distributions leaving ClaimChunksToPrune.
	queued []collections.Pair[string, uint32]
}

// prune is step 3 of the block (Technical reference 8.6). states are the
// type records as the walk leaves them, in ID order, with last_finalized_day
// moved. It returns at once, with no read, unless a kind is on and the
// block's height is a multiple of pruning.interval.
func (k Keeper) prune(ctx context.Context, states []types.DistributionType) error {
	c := k.config.Pruning
	h := sdk.UnwrapSDKContext(ctx).BlockHeight()
	if !c.Any() || c.Interval == 0 || h <= 0 || h%int64(c.Interval) != 0 {
		return nil
	}
	p := &pruner{k: k, height: h, budget: int(c.MaxRecordsPerBlock), index: map[dayKey]int{}}
	for _, s := range states {
		if p.budget == 0 {
			break
		}
		if c.Votes {
			n, err := planVotes(ctx, p, k.Votes, s, func(r *types.DistributionPruning) **types.PruningProgress { return &r.Votes }, &p.votes)
			if err != nil {
				return err
			}
			recordPruned(ctx, s.Id, PrunedVote, n)
		}
		if c.VoteCounters {
			n, err := planVotes(ctx, p, k.VoteCounters, s, func(r *types.DistributionPruning) **types.PruningProgress { return &r.VoteCounters }, &p.counts)
			if err != nil {
				return err
			}
			recordPruned(ctx, s.Id, PrunedVoteCounter, n)
		}
	}
	if c.ClaimChunks {
		if err := p.planClaimChunks(ctx); err != nil {
			return err
		}
	}
	return p.apply(ctx)
}

// planVotes finds the votes or vote counters of type s to delete, from the
// type's first key, up to the budget, and marks the progress of each
// distribution they belong to (field picks the kind's progress in a pruning
// record). It returns the number planned.
func planVotes[V any](ctx context.Context, p *pruner, m collections.Map[collections.Quad[string, uint32, uint32, string], V], s types.DistributionType,
	field func(*types.DistributionPruning) **types.PruningProgress, out *[]collections.Quad[string, uint32, uint32, string],
) (int, error) {
	it, err := m.Iterate(ctx, collections.NewPrefixedQuadRange[string, uint32, uint32, string](s.Id))
	if err != nil {
		return 0, err
	}
	defer it.Close()
	n := 0
	var cur *collections.Pair[string, uint32]
	for ; it.Valid(); it.Next() {
		key, err := it.Key()
		if err != nil {
			return n, err
		}
		dist := collections.Join(key.K1(), key.K2())
		if cur == nil || dayKeyOf(*cur) != dayKeyOf(dist) {
			if cur != nil {
				// The key past the last one deleted is another
				// distribution's: the one before is finished.
				if err := p.finish(ctx, *cur, field); err != nil {
					return n, err
				}
				cur = nil
			}
			// Only a finalized date's are pruned: the first key after
			// last_finalized_day ends the type's, and with it every later key.
			if key.K2() > s.LastFinalizedDay || p.budget == 0 {
				return n, nil
			}
			if err := p.start(ctx, dist, field); err != nil {
				return n, err
			}
			cur = &dist
		} else if p.budget == 0 {
			return n, nil // the next key is the same distribution's: not finished
		}
		*out = append(*out, key)
		p.budget--
		n++
	}
	if cur != nil {
		// No key left for the type: the last distribution is finished.
		if err := p.finish(ctx, *cur, field); err != nil {
			return n, err
		}
	}
	return n, nil
}

// planClaimChunks finds the claim chunks to delete, for each distribution in
// ClaimChunksToPrune in key order, up to the budget. It checks at most the
// block's max_records_per_block distributions, whether their chunks are
// pruned or kept.
func (p *pruner) planClaimChunks(ctx context.Context) error {
	field := func(r *types.DistributionPruning) **types.PruningProgress { return &r.ClaimChunks }
	it, err := p.k.ClaimChunksToPrune.Iterate(ctx, nil)
	if err != nil {
		return err
	}
	defer it.Close()
	checked := 0
	for ; it.Valid() && p.budget > 0 && checked < int(p.k.config.Pruning.MaxRecordsPerBlock); it.Next() {
		checked++
		key, err := it.Key()
		if err != nil {
			return err
		}
		ok, err := p.k.claimChunksPrunable(ctx, key)
		if err != nil {
			return err
		}
		if !ok {
			p.queued = append(p.queued, key)
			continue
		}
		n, finished, err := p.planChunks(ctx, key, field)
		if err != nil {
			return err
		}
		recordPruned(ctx, key.K1(), PrunedClaimChunk, n)
		if !finished {
			return nil // the budget ran out within this distribution
		}
		p.queued = append(p.queued, key)
	}
	return nil
}

// planChunks plans the deletes of one distribution's claim chunks, up to the
// budget, and reports whether none will be left.
func (p *pruner) planChunks(ctx context.Context, key collections.Pair[string, uint32],
	field func(*types.DistributionPruning) **types.PruningProgress,
) (int, bool, error) {
	it, err := p.k.ClaimChunks.Iterate(ctx, collections.NewSuperPrefixedTripleRange[string, uint32, uint64](key.K1(), key.K2()))
	if err != nil {
		return 0, false, err
	}
	defer it.Close()
	n := 0
	for ; it.Valid(); it.Next() {
		if p.budget == 0 {
			return n, false, nil
		}
		ck, err := it.Key()
		if err != nil {
			return n, false, err
		}
		if n == 0 {
			if err := p.start(ctx, key, field); err != nil {
				return n, false, err
			}
		}
		p.chunks = append(p.chunks, ck)
		p.budget--
		n++
	}
	// None left: the block that deletes a distribution's last chunk finishes
	// it, so a distribution with its pruning started always has a chunk left.
	if n > 0 {
		return n, true, p.finish(ctx, key, field)
	}
	return 0, true, nil
}

// claimChunksPrunable reads a distribution in ClaimChunksToPrune and its
// claims record again and reports whether its chunks may be pruned
// (types.ClaimChunksPrunable). If not, the chunks are kept: one line in the
// node's log names the record that is wrong, its key and its fields
// (pruneFault), and distro_claim_chunks_kept counts it. The caller takes the
// distribution out of ClaimChunksToPrune, so the line is not written again.
// A distribution or claims record missing, or stored under another key, is
// never prunable.
func (k Keeper) claimChunksPrunable(ctx context.Context, key collections.Pair[string, uint32]) (bool, error) {
	d, err := k.Distributions.Get(ctx, key)
	missing := false
	switch {
	case errors.Is(err, collections.ErrNotFound):
		d, missing = types.Distribution{DistributionType: key.K1(), Day: key.K2()}, true
	case err != nil:
		return false, err
	}
	claims, fault, err := k.getClaims(ctx, key)
	if err != nil {
		return false, err
	}
	var c *types.DistributionClaims
	if fault == "" {
		c = &claims
	}
	if !missing && distributionKeyMismatch(key, d) == "" && types.ClaimChunksPrunable(d, c) {
		return true, nil
	}
	// The line names the key, even when the record stored under it carries
	// another type or date.
	named := d
	named.DistributionType, named.Day = key.K1(), key.K2()
	k.logRecordFault(LogStepPruning, named, pruneFault(key, d, missing, c, fault))
	countType(ctx, MetricClaimChunksKept, key.K1(), 1)
	return false, nil
}

// pruneFault names what keeps a distribution's claim chunks from being
// pruned (types.ClaimChunksPrunable): the first record that is wrong, the
// distribution record before its claims record, with the key it is stored
// under and every field of it that is wrong. d is the distribution stored
// under key, missing if there is none; c its claims record, nil when
// claimsFault says it is missing or under another key.
func pruneFault(key collections.Pair[string, uint32], d types.Distribution, missing bool, c *types.DistributionClaims, claimsFault string) recordFault {
	where := distributionKeyString(key)
	var fields []string
	switch {
	case missing:
		fields = []string{faultMissing}
	case distributionKeyMismatch(key, d) != "":
		fields = []string{distributionKeyMismatch(key, d)}
	default:
		if d.Status != types.StatusClosed {
			fields = append(fields, "status")
		}
		if d.Summary == nil || d.Summary.RewardTotal.IsNil() {
			fields = append(fields, "summary")
		}
	}
	if len(fields) > 0 {
		return recordFault{"distribution", where, strings.Join(fields, ",")}
	}
	if c == nil {
		return recordFault{"distribution_claims", where, claimsFault}
	}
	if c.ClaimedRewardCount != d.Summary.RewardCount {
		fields = append(fields, "claimed_reward_count")
	}
	if c.ClaimedRewardTotal.IsNil() || !c.ClaimedRewardTotal.Equal(d.Summary.RewardTotal) {
		fields = append(fields, "claimed_reward_total")
	}
	return recordFault{"distribution_claims", where, strings.Join(fields, ",")}
}

// record is the pruning record of a distribution as this block changes it:
// read once, or new.
func (p *pruner) record(ctx context.Context, key collections.Pair[string, uint32]) (*types.DistributionPruning, error) {
	if i, ok := p.index[dayKeyOf(key)]; ok {
		return p.records[i], nil
	}
	r, err := p.k.DistributionPruning.Get(ctx, key)
	switch {
	case errors.Is(err, collections.ErrNotFound):
		r = types.DistributionPruning{DistributionType: key.K1(), Day: key.K2()}
	case err != nil:
		return nil, err
	}
	p.index[dayKeyOf(key)] = len(p.records)
	p.records = append(p.records, &r)
	p.changed = append(p.changed, false)
	return &r, nil
}

// start marks a kind's pruning started for a distribution, in this block,
// unless it started before.
func (p *pruner) start(ctx context.Context, key collections.Pair[string, uint32], field func(*types.DistributionPruning) **types.PruningProgress) error {
	r, err := p.record(ctx, key)
	if err != nil {
		return err
	}
	if pr := field(r); *pr == nil {
		*pr = &types.PruningProgress{StartedHeight: p.height}
		p.changed[p.index[dayKeyOf(key)]] = true
	}
	return nil
}

// finish marks a kind's pruning finished for a distribution, in this block.
func (p *pruner) finish(ctx context.Context, key collections.Pair[string, uint32], field func(*types.DistributionPruning) **types.PruningProgress) error {
	if err := p.start(ctx, key, field); err != nil {
		return err
	}
	i := p.index[dayKeyOf(key)]
	if pr := *field(p.records[i]); pr.FinishedHeight == 0 {
		pr.FinishedHeight = p.height
		p.changed[i] = true
	}
	return nil
}

// apply makes the block's pruning writes: each pruning record changed, once,
// then the deletes, then the distributions leaving ClaimChunksToPrune.
func (p *pruner) apply(ctx context.Context) error {
	k := p.k
	for i, r := range p.records {
		if !p.changed[i] {
			continue
		}
		if err := k.DistributionPruning.Set(ctx, collections.Join(r.DistributionType, r.Day), *r); err != nil {
			return err
		}
	}
	for _, key := range p.votes {
		if err := k.Votes.Remove(ctx, key); err != nil {
			return err
		}
	}
	for _, key := range p.counts {
		if err := k.VoteCounters.Remove(ctx, key); err != nil {
			return err
		}
	}
	for _, key := range p.chunks {
		if err := k.ClaimChunks.Remove(ctx, key); err != nil {
			return err
		}
	}
	for _, key := range p.queued {
		if err := k.ClaimChunksToPrune.Remove(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// hasClaimChunk reports whether a date has a claim chunk, reading at most
// one key of its range.
func (k Keeper) hasClaimChunk(ctx context.Context, typ string, day uint32) (bool, error) {
	it, err := k.ClaimChunks.Iterate(ctx, collections.NewSuperPrefixedTripleRange[string, uint32, uint64](typ, day))
	if err != nil {
		return false, err
	}
	defer it.Close()
	return it.Valid(), nil
}
