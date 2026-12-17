package types

import (
	"fmt"
	"math/big"
)

// validateClaims checks the claim chunks against the distributions, and the
// module totals and the prune counts against both (Technical reference 13):
//
//   - a chunk is of a FINALIZED or CLOSED distribution, listed once, with 32
//     bytes of bits, at least one set (a chunk is written only with a bit
//     set), and none set for an index at or beyond R;
//   - a FINALIZED date's chunks hold exactly leaves_claimed set bits;
//   - a CLOSED date's chunks, which may have been pruned if the network
//     turns that on (performance.prune_claim_chunks, D-188), have every bit below R
//     set (its leaves are all paid);
//   - module_totals.minted_total is the sum of every distribution's
//     amount_claimed: claims are the only mint (D-65), and pruning keeps the
//     distributions; module_totals.finalized_total is the sum of the
//     summary.reward_total of every FINALIZED or CLOSED distribution, which
//     finalization adds (D-166). Nothing prunes a distribution, so both hold
//     with equality (the design states them "while nothing has been
//     pruned"); minted_total <= finalized_total is checked by validate;
//   - each type state's closed_days_to_prune is the number of its dates
//     that still have a chunk and are CLOSED with every reward and their
//     whole total paid (ClaimChunksPrunable), the dates the prune queue
//     holds (D-188).
//
// The distributions themselves have passed validateDistribution.
func (gs GenesisState) validateClaims() error {
	type dk struct {
		typ string
		day uint32
	}
	dists := make(map[dk]Distribution, len(gs.Distributions))
	minted, finalized := new(big.Int), new(big.Int)
	for _, d := range gs.Distributions {
		dists[dk{d.DistributionType, d.Day}] = d
		if !d.AmountClaimed.IsNil() {
			minted.Add(minted, d.AmountClaimed.BigInt())
		}
		if (d.Status == StatusFinalized || d.Status == StatusClosed) && !d.Summary.RewardTotal.IsNil() {
			finalized.Add(finalized, d.Summary.RewardTotal.BigInt())
		}
	}
	if minted.Cmp(gs.ModuleTotals.MintedTotal.BigInt()) != 0 {
		return fmt.Errorf("module_totals.minted_total %s is not the sum of the distributions' amount_claimed, %s", gs.ModuleTotals.MintedTotal, minted)
	}
	if finalized.Cmp(gs.ModuleTotals.FinalizedTotal.BigInt()) != 0 {
		return fmt.Errorf("module_totals.finalized_total %s is not the sum of the finalized distributions' reward_total, %s",
			gs.ModuleTotals.FinalizedTotal, finalized)
	}

	type ck struct {
		dk
		chunk uint64
	}
	seen := make(map[ck]struct{}, len(gs.ClaimChunks))
	setBits := map[dk]uint64{}
	for _, c := range gs.ClaimChunks {
		where := fmt.Sprintf("claim chunk %s %s %d", c.DistributionType, DateFromDay(c.Day), c.Chunk)
		k := ck{dk{c.DistributionType, c.Day}, c.Chunk}
		if _, dup := seen[k]; dup {
			return fmt.Errorf("%s listed twice", where)
		}
		seen[k] = struct{}{}
		d, ok := dists[k.dk]
		if !ok {
			return fmt.Errorf("%s: no such distribution", where)
		}
		if d.Status != StatusFinalized && d.Status != StatusClosed {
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
		setBits[k.dk] += n
	}

	prune := map[string]uint32{}
	for _, d := range gs.Distributions {
		k := dk{d.DistributionType, d.Day}
		switch d.Status {
		case StatusFinalized:
			if setBits[k] != d.LeavesClaimed {
				return fmt.Errorf("distribution %s %s: leaves_claimed %d, but its claim chunks have %d bits set",
					d.DistributionType, DateFromDay(d.Day), d.LeavesClaimed, setBits[k])
			}
		case StatusClosed:
			if setBits[k] != 0 && ClaimChunksPrunable(d) {
				prune[d.DistributionType]++
			}
		}
	}
	for _, s := range gs.TypeStates {
		if s.ClosedDaysToPrune != prune[s.DistributionType] {
			return fmt.Errorf("type state for %q has closed_days_to_prune %d, but %d CLOSED dates with every reward and their whole total paid have claim chunks",
				s.DistributionType, s.ClosedDaysToPrune, prune[s.DistributionType])
		}
	}
	return nil
}
