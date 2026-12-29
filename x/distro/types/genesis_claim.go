package types

import (
	"fmt"
	"math/big"
)

// distKey is a distribution's key, for genesis validation.
type distKey struct {
	typ string
	day uint32
}

func (k distKey) String() string { return k.typ + " " + DateFromDay(k.day) }

// validateClaims checks the claims records and the claim chunks against the
// distributions, and the module totals against both (Technical reference
// 13), then the pruning records (validatePruning):
//
//   - every FINALIZED or CLOSED distribution has exactly one claims record,
//     and no other distribution has one (D-222); its claimed_reward_total is
//     0 or more and within its summary's reward_total (D-148); its
//     claimed_reward_count is at most R, and 0 only with a total of 0. A
//     CLOSED one has every reward claimed and its whole total paid: the
//     closing checks hold both (Technical reference 8.7). A FINALIZED one
//     may have every reward claimed too, when a closing check failed;
//   - a chunk is of a FINALIZED or CLOSED distribution, listed once, with 32
//     bytes of bits, at least one set (a chunk is written only with a bit
//     set), and none set for an index at or beyond R; a CLOSED date's chunks
//     have every bit below R set;
//   - a FINALIZED date's chunks hold exactly claimed_reward_count set bits;
//     a CLOSED date's hold all R, unless pruning of its chunks has started,
//     which a network can turn on (pruning.claim_chunks, D-188);
//   - module_totals.minted_total is the sum of every claims record's
//     claimed_reward_total: claims are the only mint (D-65), and nothing
//     prunes a claims record; module_totals.finalized_total is the sum of
//     the summary.reward_total of every FINALIZED or CLOSED distribution,
//     which finalization adds (D-166). minted_total <= finalized_total is
//     checked by validate.
//
// The distributions themselves have passed validateDistribution.
func (gs GenesisState) validateClaims() error {
	dists := make(map[distKey]Distribution, len(gs.Distributions))
	finalized := new(big.Int)
	for _, d := range gs.Distributions {
		dists[distKey{d.DistributionType, d.Day}] = d
		if IsFinalized(d) && d.Summary != nil && !d.Summary.RewardTotal.IsNil() {
			finalized.Add(finalized, d.Summary.RewardTotal.BigInt())
		}
	}

	claims := make(map[distKey]DistributionClaims, len(gs.DistributionClaims))
	minted := new(big.Int)
	for _, c := range gs.DistributionClaims {
		k := distKey{c.DistributionType, c.Day}
		where := "claims record of " + k.String()
		if _, dup := claims[k]; dup {
			return fmt.Errorf("%s listed twice", where)
		}
		claims[k] = c
		d, ok := dists[k]
		if !ok {
			return fmt.Errorf("%s: no such distribution", where)
		}
		if !IsFinalized(d) {
			return fmt.Errorf("%s: the distribution is %s; only finalizing creates a claims record", where, d.Status.ShortName())
		}
		if c.ClaimedRewardTotal.IsNil() || c.ClaimedRewardTotal.IsNegative() {
			return fmt.Errorf("%s: claimed_reward_total must be set and at least 0", where)
		}
		minted.Add(minted, c.ClaimedRewardTotal.BigInt())
		// validateDistribution checked the summary is set.
		r, total := d.Summary.RewardCount, d.Summary.RewardTotal
		if c.ClaimedRewardCount > r {
			return fmt.Errorf("%s: claimed_reward_count %d is more than its %d rewards", where, c.ClaimedRewardCount, r)
		}
		if c.ClaimedRewardTotal.GT(total) {
			return fmt.Errorf("%s: claimed_reward_total %s is more than the summary's total %s", where, c.ClaimedRewardTotal, total)
		}
		if c.ClaimedRewardCount == 0 && !c.ClaimedRewardTotal.IsZero() {
			return fmt.Errorf("%s: claimed_reward_total %s with no reward claimed", where, c.ClaimedRewardTotal)
		}
		if d.Status == StatusClosed && (c.ClaimedRewardCount != r || !c.ClaimedRewardTotal.Equal(total)) {
			return fmt.Errorf("%s: CLOSED with %d of %d rewards and %s of %s claimed; a distribution closes only with every reward and its whole total claimed",
				where, c.ClaimedRewardCount, r, c.ClaimedRewardTotal, total)
		}
	}
	for _, d := range gs.Distributions {
		if k := (distKey{d.DistributionType, d.Day}); IsFinalized(d) {
			if _, ok := claims[k]; !ok {
				return fmt.Errorf("distribution %s is %s but has no claims record; finalizing creates one", k, d.Status.ShortName())
			}
		}
	}
	if minted.Cmp(gs.ModuleTotals.MintedTotal.BigInt()) != 0 {
		return fmt.Errorf("module_totals.minted_total %s is not the sum of the claims records' claimed_reward_total, %s", gs.ModuleTotals.MintedTotal, minted)
	}
	if finalized.Cmp(gs.ModuleTotals.FinalizedTotal.BigInt()) != 0 {
		return fmt.Errorf("module_totals.finalized_total %s is not the sum of the finalized distributions' reward_total, %s",
			gs.ModuleTotals.FinalizedTotal, finalized)
	}

	type ck struct {
		distKey
		chunk uint64
	}
	seen := make(map[ck]struct{}, len(gs.ClaimChunks))
	setBits := map[distKey]uint64{}
	chunks := map[distKey]int{}
	for _, c := range gs.ClaimChunks {
		where := fmt.Sprintf("claim chunk %s %s %d", c.DistributionType, DateFromDay(c.Day), c.Chunk)
		k := ck{distKey{c.DistributionType, c.Day}, c.Chunk}
		if _, dup := seen[k]; dup {
			return fmt.Errorf("%s listed twice", where)
		}
		seen[k] = struct{}{}
		d, ok := dists[k.distKey]
		if !ok {
			return fmt.Errorf("%s: no such distribution", where)
		}
		if !IsFinalized(d) {
			return fmt.Errorf("%s: the distribution is %s; only a finalized one is claimed", where, d.Status.ShortName())
		}
		if len(c.Bits) != ChunkBytes {
			return fmt.Errorf("%s: bits are %d bytes, not %d", where, len(c.Bits), ChunkBytes)
		}
		n := ChunkSetBits(c.Bits)
		if n == 0 {
			return fmt.Errorf("%s: no bit set; a chunk is written with its first claim", where)
		}
		r := d.Summary.RewardCount
		first := c.Chunk * ChunkLeaves
		if c.Chunk >= (r+ChunkLeaves-1)/ChunkLeaves {
			return fmt.Errorf("%s: beyond the distribution's %d reward leaves", where, r)
		}
		for i := uint64(0); i < ChunkLeaves; i++ {
			set := ChunkBitSet(c.Bits, first+i)
			if first+i >= r && set {
				return fmt.Errorf("%s: bit for index %d set, at or beyond R %d", where, first+i, r)
			}
			if first+i < r && !set && d.Status == StatusClosed {
				return fmt.Errorf("%s: index %d unpaid in a CLOSED distribution", where, first+i)
			}
		}
		setBits[k.distKey] += n
		chunks[k.distKey]++
	}

	pruning, err := gs.indexPruning(dists)
	if err != nil {
		return err
	}
	for _, d := range gs.Distributions {
		k := distKey{d.DistributionType, d.Day}
		switch d.Status {
		case StatusFinalized:
			if c := claims[k]; setBits[k] != c.ClaimedRewardCount {
				return fmt.Errorf("distribution %s: claimed_reward_count %d, but its claim chunks have %d bits set",
					k, c.ClaimedRewardCount, setBits[k])
			}
		case StatusClosed:
			if p := pruning[k]; p.ClaimChunks == nil && setBits[k] != d.Summary.RewardCount {
				return fmt.Errorf("distribution %s: CLOSED with %d rewards, but its claim chunks have %d bits set and none has been pruned",
					k, d.Summary.RewardCount, setBits[k])
			}
		}
	}
	return gs.validatePruning(chunks)
}

// indexPruning checks the pruning records on their own and against their
// distributions, and returns them by distribution (Technical reference 13,
// D-222): each listed once, of a distribution that exists, with at least
// one kind set; votes or vote_counters set only on a FINALIZED or CLOSED
// distribution, and claim_chunks only on a CLOSED one; each kind set has a
// started_height of at least 1 and a finished_height of 0 or at least
// started_height.
func (gs GenesisState) indexPruning(dists map[distKey]Distribution) (map[distKey]DistributionPruning, error) {
	out := make(map[distKey]DistributionPruning, len(gs.DistributionPruning))
	for _, p := range gs.DistributionPruning {
		k := distKey{p.DistributionType, p.Day}
		where := "pruning record of " + k.String()
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("%s listed twice", where)
		}
		out[k] = p
		d, ok := dists[k]
		if !ok {
			return nil, fmt.Errorf("%s: no such distribution", where)
		}
		if p.Votes == nil && p.VoteCounters == nil && p.ClaimChunks == nil {
			return nil, fmt.Errorf("%s has no kind set; it is written with the first record pruned", where)
		}
		if (p.Votes != nil || p.VoteCounters != nil) && !IsFinalized(d) {
			return nil, fmt.Errorf("%s: votes or vote counters pruned, but the distribution is %s; they are pruned only once it is finalized",
				where, d.Status.ShortName())
		}
		if p.ClaimChunks != nil && d.Status != StatusClosed {
			return nil, fmt.Errorf("%s: claim chunks pruned, but the distribution is %s; they are pruned only once it is CLOSED",
				where, d.Status.ShortName())
		}
		for _, kind := range []struct {
			name string
			p    *PruningProgress
		}{{"votes", p.Votes}, {"vote_counters", p.VoteCounters}, {"claim_chunks", p.ClaimChunks}} {
			if err := ValidatePruningProgress(kind.p); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", where, kind.name, err)
			}
		}
	}
	return out, nil
}

// ValidatePruningProgress checks one kind's progress on its own: unset, or
// started at a height of at least 1 and finished at 0 (not yet) or at a
// height no earlier than it started.
func ValidatePruningProgress(p *PruningProgress) error {
	switch {
	case p == nil:
		return nil
	case p.StartedHeight < 1:
		return fmt.Errorf("started_height %d is below 1", p.StartedHeight)
	case p.FinishedHeight != 0 && p.FinishedHeight < p.StartedHeight:
		return fmt.Errorf("finished_height %d is before started_height %d", p.FinishedHeight, p.StartedHeight)
	}
	return nil
}

// validatePruning checks each pruning record against the records it covers
// (Technical reference 13, D-222): for each kind set, finished_height is
// above 0 exactly when none of that kind is left for the distribution, so a
// kind started and not finished still has some. A kind that is unset still
// has all its records: nothing about them is checked here beyond what
// validateVoting and validateClaims check. chunks counts each
// distribution's claim chunks.
func (gs GenesisState) validatePruning(chunks map[distKey]int) error {
	votes := map[distKey]int{}
	for _, v := range gs.Votes {
		votes[distKey{v.DistributionType, v.Day}]++
	}
	counters := map[distKey]int{}
	for _, c := range gs.VoteCounters {
		counters[distKey{c.DistributionType, c.Day}]++
	}
	for _, p := range gs.DistributionPruning {
		k := distKey{p.DistributionType, p.Day}
		for _, kind := range []struct {
			name string
			p    *PruningProgress
			left int
		}{{"votes", p.Votes, votes[k]}, {"vote_counters", p.VoteCounters, counters[k]}, {"claim_chunks", p.ClaimChunks, chunks[k]}} {
			if kind.p == nil {
				continue
			}
			if finished := kind.p.FinishedHeight > 0; finished != (kind.left == 0) {
				return fmt.Errorf("pruning record of %s: %s finished_height %d, but %d of them are left; it is set exactly when none is",
					k, kind.name, kind.p.FinishedHeight, kind.left)
			}
		}
	}
	return nil
}
