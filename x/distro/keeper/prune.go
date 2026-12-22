package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// pruneVotes is step 3 of the block (Technical reference 8.6; D-169): it
// deletes the votes and vote counters of every round of finalized dates, at
// most performance.max_prune_per_block records in the block across all
// types, in type order (the order the walk read the states in) and, within
// a type, the votes in key order (date, round, operator) and then the
// counters in key order (date, round, agent). A type's votes_pruned_day is
// where it stopped: every vote and counter of a date up to it is gone. It
// starts at the day before the type's start day, moves forward as records
// are deleted, and never passes last_finalized_day.
//
// The cursor moves to the day before the first date with a record left. A
// type whose votes use the whole budget does not reach its counters in the
// block, so its cursor does not move past what it has not read: it stays
// until a later block finds the counters too. states are the type states
// as the walk leaves them.
//
// Nothing is pruned when a date goes stale, is reset or reopens: only
// finalization makes a date's votes and counters prunable (D-169). What it
// removes, and why nothing reads it afterwards: a vote is read by a new vote
// of the same operator in the same round (to find a duplicate, and as the
// previous root), by the tally (the current round only), and by the Vote
// and Votes queries; a counter is read by the allowance (admission and the
// handler) and by the VoteAllowance query. A finalized date refuses votes
// (ErrDistributionApproved, before the vote or the counter is read), is
// never tallied again, and the queries answer for it with what is left.
// FINALIZED never moves back (Technical reference 6.2), so the date never
// needs them again. Its voted roots, root tallies, tally records and round
// records are kept for good: they are the approval's evidence, and the
// queries and genesis validation read them. Claim chunks of CLOSED dates
// are pruned after the votes, with what is left of the budget
// (pruneClaimChunks).
//
// On a block where every type's votes and counters are pruned up to its
// last_finalized_day it reads and writes nothing: the cursor is on the
// state record the walk already read. Otherwise it reads the records it
// deletes and at most one more key of each kind, to know where to stop, and
// writes a type's state only when its cursor moved. It emits nothing:
// pruning emits no event (Technical reference 10). It updates states in
// place and returns the budget left.
func (k Keeper) pruneVotes(ctx context.Context, states []types.DistributionTypeState) (int, error) {
	budget := int(k.config.Performance.MaxPrunePerBlock)
	for i := range states {
		s := &states[i]
		if budget == 0 {
			return 0, nil
		}
		if s.VotesPrunedDay >= s.LastFinalizedDay {
			continue
		}
		from, to := s.VotesPrunedDay+1, s.LastFinalizedDay
		before := budget
		voteLeft, err := pruneRange(ctx, k.Votes, s.DistributionType, from, to, &budget)
		if err != nil {
			return 0, err
		}
		recordPruned(ctx, s.DistributionType, PrunedVote, before-budget)
		cursor := s.VotesPrunedDay
		if voteLeft == nil {
			// Every vote to last_finalized_day is gone: the counters next,
			// reading at least one key to know where they stop.
			before = budget
			counterLeft, err := pruneRange(ctx, k.VoteCounters, s.DistributionType, from, to, &budget)
			if err != nil {
				return 0, err
			}
			recordPruned(ctx, s.DistributionType, PrunedVoteCounter, before-budget)
			cursor = to
			if counterLeft != nil {
				cursor = *counterLeft - 1
			}
		}
		// Otherwise the counters were not read, and the cursor stays.
		if cursor != s.VotesPrunedDay {
			s.VotesPrunedDay = cursor
			if err := k.DistributionTypeStates.Set(ctx, s.DistributionType, *s); err != nil {
				return 0, err
			}
		}
	}
	return budget, nil
}

// pruneRange deletes the records of a type's dates from through to of a map
// keyed (type, day, round, id), in key order, at most *budget of them,
// lowering *budget by the number deleted. It returns the date of the first
// record left in the range, read as one more key, or nil when none is left.
func pruneRange[V any](ctx context.Context, m collections.Map[collections.Quad[string, uint32, uint32, string], V],
	typ string, from, to uint32, budget *int,
) (*uint32, error) {
	rng := new(collections.Range[collections.Quad[string, uint32, uint32, string]]).
		StartInclusive(collections.Join4(typ, from, uint32(0), ""))
	if to < ^uint32(0) {
		rng = rng.EndExclusive(collections.Join4(typ, to+1, uint32(0), ""))
	}
	var keys []collections.Quad[string, uint32, uint32, string]
	var left *uint32
	err := m.Walk(ctx, rng, func(key collections.Quad[string, uint32, uint32, string], _ V) (bool, error) {
		if key.K1() != typ || key.K2() > to {
			return true, nil // past the range: only without an end bound
		}
		if len(keys) == *budget {
			day := key.K2()
			left = &day
			return true, nil
		}
		keys = append(keys, key)
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if err := m.Remove(ctx, key); err != nil {
			return nil, err
		}
	}
	*budget -= len(keys)
	return left, nil
}

// prune is step 3 of the block: the votes and vote counters of finalized
// dates (pruneVotes), then the claim chunks of CLOSED dates (pruneClaimChunks)
// with what is left of performance.max_prune_per_block. Votes go first so
// that the budget the vote pruning had before claims existed is unchanged,
// and a date's votes, which nothing reads once it is finalized, never wait
// behind chunks.
func (k Keeper) prune(ctx context.Context, states []types.DistributionTypeState) error {
	budget, err := k.pruneVotes(ctx, states)
	if err != nil {
		return err
	}
	return k.pruneClaimChunks(ctx, states, budget)
}

// pruneClaimChunks deletes claim chunks of CLOSED dates (Technical reference
// 8.6, D-188), only while performance.prune_claim_chunks is on: off, the
// default, it does nothing and the chunks are kept for good. The prune
// queue is kept either way (Claim queues a date when it closes with its
// whole total paid), so turning the setting on later prunes the dates
// queued before, in the same bounded batches. The setting is coded
// configuration, the same on every node at a given height, so every node
// prunes the same chunks in the same block.
//
// It deletes at most budget chunks in the block, in type order and, within
// a type, in the queue's order (date), then chunk order. Before it deletes
// any chunk of a date, in each block that reaches the date, it reads the
// distribution again (types.ClaimChunksPrunable): the date's chunks are pruned only if
// it is CLOSED, leaves_claimed is R and amount_claimed is its summary's
// reward_total. Otherwise its chunks are kept, the date leaves the queue so
// it is not tried again, and EventClaimChunksKept says why. A date's queue
// entry is removed, and its type's closed_days_to_prune lowered, once the
// date has no chunk left or is kept; the type's state is written once if
// that happened. A type whose closed_days_to_prune is 0 is skipped without
// a read, so a block with nothing to prune reads and writes nothing more
// than the walk's states. The distribution read is not counted against the
// budget, which counts deletions; at most budget dates of a type are read
// in one block.
//
// Why nothing reads a pruned chunk: only a CLOSED date is queued, and a
// CLOSED date never changes status again (Technical reference 6.2: it is
// never stale, so never reset). A claim on it reports every item already
// paid without reading a chunk; a reset needs STALE; ClaimedRewards answers
// every reward of a CLOSED date as claimed without reading chunks; genesis
// exports the chunks left and accepts any subset of a CLOSED date's
// chunks, each fully set below R; and the invariants check a CLOSED date's
// chunks the same way. FINALIZED dates' chunks are never queued: they are
// the double-claim guard.
func (k Keeper) pruneClaimChunks(ctx context.Context, states []types.DistributionTypeState, budget int) error {
	if !k.config.Performance.PruneClaimChunks {
		return nil
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for i := range states {
		s := &states[i]
		if budget == 0 {
			return nil
		}
		if s.ClosedDaysToPrune == 0 {
			continue
		}
		var days []uint32
		err := k.ClosedDaysToPrune.Walk(ctx, collections.NewPrefixedPairRange[string, uint32](s.DistributionType),
			func(key collections.Pair[string, uint32]) (bool, error) {
				days = append(days, key.K2())
				return len(days) == budget, nil
			})
		if err != nil {
			return err
		}
		changed := false
		for _, day := range days {
			d, err := k.Distributions.Get(ctx, collections.Join(s.DistributionType, day))
			switch {
			case errors.Is(err, collections.ErrNotFound):
				// Nothing to check against: keep the chunks, as for a
				// failed check, with what the key gives.
				d = types.Distribution{DistributionType: s.DistributionType, Day: day}
			case err != nil:
				return err
			}
			if err != nil || !types.ClaimChunksPrunable(d) {
				emitClaimChunksKept(sdkCtx, d)
				if err := k.ClosedDaysToPrune.Remove(ctx, collections.Join(s.DistributionType, day)); err != nil {
					return err
				}
				s.ClosedDaysToPrune--
				changed = true
				continue
			}
			var keys []collections.Triple[string, uint32, uint64]
			more := false
			rng := collections.NewSuperPrefixedTripleRange[string, uint32, uint64](s.DistributionType, day)
			err = k.ClaimChunks.Walk(ctx, rng, func(key collections.Triple[string, uint32, uint64], _ types.ClaimChunk) (bool, error) {
				if len(keys) == budget {
					more = true
					return true, nil
				}
				keys = append(keys, key)
				return false, nil
			})
			if err != nil {
				return err
			}
			for _, key := range keys {
				if err := k.ClaimChunks.Remove(ctx, key); err != nil {
					return err
				}
			}
			budget -= len(keys)
			recordPruned(ctx, s.DistributionType, PrunedClaimChunk, len(keys))
			if more {
				break
			}
			if err := k.ClosedDaysToPrune.Remove(ctx, collections.Join(s.DistributionType, day)); err != nil {
				return err
			}
			s.ClosedDaysToPrune--
			changed = true
			if budget == 0 {
				break
			}
		}
		if changed {
			if err := k.DistributionTypeStates.Set(ctx, s.DistributionType, *s); err != nil {
				return err
			}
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
