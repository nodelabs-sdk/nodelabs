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
// CLOSED dates are stage 6's.
//
// On a block where every type's votes are pruned up to its
// last_finalized_day it reads and writes nothing: the cursor is on the state
// record the walk already read. Otherwise it reads the votes it deletes and
// one more key, to know where to stop, and writes a type's state only when
// its cursor moved. It emits nothing: pruning emits no event (Technical
// reference 10).
func (k Keeper) pruneVotes(ctx context.Context, states []types.DistributionTypeState) error {
	budget := int(k.config.Performance.MaxPrunePerBlock)
	for _, s := range states {
		if budget == 0 {
			return nil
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
			return err
		}
		for _, key := range keys {
			if err := k.Votes.Remove(ctx, key); err != nil {
				return err
			}
		}
		budget -= len(keys)
		if cursor != s.VotesPrunedDay {
			s.VotesPrunedDay = cursor
			if err := k.DistributionTypeStates.Set(ctx, s.DistributionType, s); err != nil {
				return err
			}
		}
	}
	return nil
}
