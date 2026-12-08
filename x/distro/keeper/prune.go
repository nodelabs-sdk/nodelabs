package keeper

import (
	"context"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// pruneVotes is step 3 of the block (Technical reference 8.6): it deletes the
// vote records of finalized dates, at most performance.max_prune_per_block
// in the block across all types, in type order (the order the walk read the
// states in) and, within a type, in key order: date, then operator. A type's
// votes_pruned_day is where it stopped: every vote of a date up to it is
// gone. It starts at the day before the type's start day, moves forward as
// votes are deleted, and never passes last_finalized_day. states are the
// type states as the walk leaves them.
//
// What it removes, and why nothing reads it afterwards: a vote is read by a
// new vote of the same operator (to find a duplicate, and as the previous
// root), by the tally, and by the Vote and Votes queries. A finalized date
// refuses votes (ErrDistributionApproved, before the vote record is read),
// is never tallied again, and the queries answer for it with what is left.
// FINALIZED never moves back (Technical reference 6.2), so the date never
// needs them again. Its voted roots, root tallies, tally records, vote
// counters and round records are kept: they are the approval's evidence, and
// the queries and genesis validation read them.
//
// What it keeps that the design's 8.6 lists: the votes and counters of an
// ended round of a date not finalized (Q-46: the plan keeps everything a
// reset round leaves for now; the date's votes go once it is finalized), and
// vote counters of finalized dates, which 8.6 does not list. Claim chunks of
// CLOSED dates are pruned after the votes, with what is left of the budget
// (pruneClaimChunks).
//
// On a block where every type's votes are pruned up to its
// last_finalized_day it reads and writes nothing: the cursor is on the state
// record the walk already read. Otherwise it reads the votes it deletes and
// one more key, to know where to stop, and writes a type's state only when
// its cursor moved. It emits nothing: pruning emits no event (Technical
// reference 10). It updates states in place and returns the budget left.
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
		rng := new(collections.Range[collections.Triple[string, uint32, string]]).
			StartInclusive(collections.Join3(s.DistributionType, s.VotesPrunedDay+1, "")).
			EndExclusive(collections.Join3(s.DistributionType, s.LastFinalizedDay+1, ""))
		var keys []collections.Triple[string, uint32, string]
		cursor := s.LastFinalizedDay
		err := k.Votes.Walk(ctx, rng, func(key collections.Triple[string, uint32, string], _ types.Vote) (bool, error) {
			if len(keys) == budget {
				// The first vote left: every date before its own is done.
				cursor = key.K2() - 1
				return true, nil
			}
			keys = append(keys, key)
			return false, nil
		})
		if err != nil {
			return 0, err
		}
		for _, key := range keys {
			if err := k.Votes.Remove(ctx, key); err != nil {
				return 0, err
			}
		}
		budget -= len(keys)
		if cursor != s.VotesPrunedDay {
			s.VotesPrunedDay = cursor
			if err := k.DistributionTypeStates.Set(ctx, s.DistributionType, *s); err != nil {
				return 0, err
			}
		}
	}
	return budget, nil
}

// prune is step 3 of the block: the votes of finalized dates
// (pruneVotes), then the claim chunks of CLOSED dates (pruneClaimChunks)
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
// 8.6), at most budget in the block, in type order and, within a type, in
// the prune queue's order (date), then chunk order. A date's queue entry is
// removed, and its type's closed_days_to_prune lowered, once the date has no
// chunk left; the type's state is written once if that happened. A type
// whose closed_days_to_prune is 0 is skipped without a read, so a block with
// nothing to prune reads and writes nothing more than the walk's states.
//
// Why nothing reads a pruned chunk: only a CLOSED date is queued, and a
// CLOSED date never changes status again (Technical reference 6.2: it is
// never stale, so never reset). A claim on it fails on its status
// (ErrDistributionClosed) before any chunk is read; a reset needs STALE;
// ClaimStatus answers every index of a CLOSED date as claimed without
// reading chunks; genesis exports the chunks left and accepts any subset
// of a CLOSED date's chunks, each fully set below R; and the invariants
// check a CLOSED date's chunks the same way. FINALIZED dates' chunks are
// never queued: they are the double-claim guard.
func (k Keeper) pruneClaimChunks(ctx context.Context, states []types.DistributionTypeState, budget int) error {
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
			var keys []collections.Triple[string, uint32, uint64]
			more := false
			rng := collections.NewSuperPrefixedTripleRange[string, uint32, uint64](s.DistributionType, day)
			err := k.ClaimChunks.Walk(ctx, rng, func(key collections.Triple[string, uint32, uint64], _ types.ClaimChunk) (bool, error) {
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
