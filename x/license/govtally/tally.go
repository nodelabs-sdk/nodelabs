// Package govtally makes every governance proposal need the approval of
// license holders as well as stakers. It provides the custom tally function
// handed to x/gov (govkeeper.WithCustomCalculateVoteResultsAndVotingPowerFn)
// and the gov hook that explains a license rejection on the proposal.
//
// It is its own package because it carries code copied from x/gov
// (stake_tally.go): keeping that in one place makes it easy to diff against
// the SDK on every version bump. See docs/gov-license-threshold-plan.md.
package govtally

import (
	"context"

	"cosmossdk.io/core/address"
	"cosmossdk.io/math"

	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	licensekeeper "github.com/nodelabs-sdk/nodelabs/x/license/keeper"
)

// NewTallyFn returns the tally function for govkeeper.NewKeeper. It decides a
// proposal by the stock stake tally and the license check together:
//
//   - stake fails: exactly what stock gov does, whatever licenses say;
//   - stake passes and licenses pass: passes;
//   - stake passes and licenses fail: the true results are returned with a
//     raised total (forcedRejectionTotal), so gov rejects and refunds.
//
// The returned results are always the true stake tally, so gov's stored
// final_tally_result never shows license numbers. The license tally is
// stored in x/license and an event is emitted.
//
// A failed license check is never an error: an error here makes gov's
// EndBlocker return it and halts the chain. Errors are only store failures,
// which halt stock gov too.
//
// lk must be built with a voting configuration; without one the license
// check is off and the function is the stock stake tally. accCodec is the
// account address codec gov's account keeper uses.
func NewTallyFn(lk licensekeeper.Keeper, sk StakingKeeper, accCodec address.Codec) govkeeper.CalculateVoteResultsAndVotingPowerFn {
	_, licensed := lk.VotingConfig()
	return func(ctx context.Context, k govkeeper.Keeper, proposal v1.Proposal, validators map[string]v1.ValidatorGovInfo) (math.LegacyDec, map[v1.VoteOption]math.LegacyDec, error) {
		if !licensed {
			return stakeTally(ctx, k, proposal, validators, sk, accCodec)
		}

		// The license side reads the votes first: the stake tally deletes them.
		// It is a separate walk, not folded into the copied stake tally, so
		// that copy stays verbatim and the live query runs the same code.
		licenseTally, err := lk.ComputeLicenseTally(ctx, k.Votes, proposal)
		if err != nil {
			return math.LegacyDec{}, nil, err
		}

		total, results, err := stakeTally(ctx, k, proposal, validators, sk, accCodec)
		if err != nil {
			return total, results, err
		}

		stake, err := stakeChecks(ctx, k, sk, proposal, total, results)
		if err != nil {
			return math.LegacyDec{}, nil, err
		}

		licenseTally.StakePassed = stake.passes
		if err := lk.RecordLicenseTally(ctx, licenseTally); err != nil {
			return math.LegacyDec{}, nil, err
		}

		if !stake.passes || licenseTally.Passed() {
			return total, results, nil
		}

		params, err := k.Params.Get(ctx)
		if err != nil {
			return math.LegacyDec{}, nil, err
		}
		threshold, err := govThreshold(params, proposal)
		if err != nil {
			return math.LegacyDec{}, nil, err
		}
		return forcedRejectionTotal(results, threshold), results, nil
	}
}
