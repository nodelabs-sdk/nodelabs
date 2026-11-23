package govtally

import (
	"context"
	"fmt"

	"cosmossdk.io/collections"
	"cosmossdk.io/core/address"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// StakingKeeper is what the copied stake tally and the copied stake checks
// read. It is gov's own expected staking keeper, so the app's staking keeper
// satisfies it exactly as it does for gov.
type StakingKeeper interface {
	ValidatorAddressCodec() address.Codec
	IterateDelegations(
		ctx context.Context, delegator sdk.AccAddress,
		fn func(index int64, delegation stakingtypes.DelegationI) (stop bool),
	) error
	TotalBondedTokens(context.Context) (math.Int, error)
}

// stakeTally is defaultCalculateVoteResultsAndVotingPower copied from
// github.com/cosmos/cosmos-sdk@v0.53.8 x/gov/keeper/tally.go.
//
// gov does not export it and it reads the gov keeper's private staking and
// account keepers, so the only way to run the stock stake tally inside a
// custom tally function is to copy it. The body is kept verbatim so it can be
// diffed against tally.go on every SDK bump; the only edits are the two
// receivers: k.authKeeper.AddressCodec() became accCodec and k.sk became sk.
// The stage 0 differential test (stake_tally_test.go) must pass after any
// change here or any SDK bump.
func stakeTally(
	ctx context.Context,
	k govkeeper.Keeper,
	proposal v1.Proposal,
	validators map[string]v1.ValidatorGovInfo,
	sk StakingKeeper,
	accCodec address.Codec,
) (totalVoterPower math.LegacyDec, results map[v1.VoteOption]math.LegacyDec, err error) {
	totalVotingPower := math.LegacyZeroDec()

	results = make(map[v1.VoteOption]math.LegacyDec)
	results[v1.OptionYes] = math.LegacyZeroDec()
	results[v1.OptionAbstain] = math.LegacyZeroDec()
	results[v1.OptionNo] = math.LegacyZeroDec()
	results[v1.OptionNoWithVeto] = math.LegacyZeroDec()

	rng := collections.NewPrefixedPairRange[uint64, sdk.AccAddress](proposal.Id)
	votesToRemove := []collections.Pair[uint64, sdk.AccAddress]{}
	err = k.Votes.Walk(ctx, rng, func(key collections.Pair[uint64, sdk.AccAddress], vote v1.Vote) (bool, error) {
		// if validator, just record it in the map
		voter, err := accCodec.StringToBytes(vote.Voter)
		if err != nil {
			return false, err
		}

		valAddrStr, err := sk.ValidatorAddressCodec().BytesToString(voter)
		if err != nil {
			return false, err
		}
		if val, ok := validators[valAddrStr]; ok {
			val.Vote = vote.Options
			validators[valAddrStr] = val
		}

		// iterate over all delegations from voter, deduct from any delegated-to validators
		err = sk.IterateDelegations(ctx, voter, func(index int64, delegation stakingtypes.DelegationI) (stop bool) {
			valAddrStr := delegation.GetValidatorAddr()

			if val, ok := validators[valAddrStr]; ok {
				// There is no need to handle the special case that validator address equal to voter address.
				// Because voter's voting power will tally again even if there will be deduction of voter's voting power from validator.
				val.DelegatorDeductions = val.DelegatorDeductions.Add(delegation.GetShares())
				validators[valAddrStr] = val

				// delegation shares * bonded / total shares
				votingPower := delegation.GetShares().MulInt(val.BondedTokens).Quo(val.DelegatorShares)

				for _, option := range vote.Options {
					weight, _ := math.LegacyNewDecFromStr(option.Weight)
					subPower := votingPower.Mul(weight)
					results[option.Option] = results[option.Option].Add(subPower)
				}
				totalVotingPower = totalVotingPower.Add(votingPower)
			}

			return false
		})
		if err != nil {
			return false, err
		}

		votesToRemove = append(votesToRemove, key)
		return false, nil
	})
	if err != nil {
		return math.LegacyZeroDec(), nil, fmt.Errorf("error while iterating delegations: %w", err)
	}

	// remove all votes from store
	for _, key := range votesToRemove {
		if err := k.Votes.Remove(ctx, key); err != nil {
			return math.LegacyDec{}, nil, fmt.Errorf("error while removing vote (%d/%s): %w", key.K1(), key.K2(), err)
		}
	}

	// iterate over the validators again to tally their voting power
	for _, val := range validators {
		if len(val.Vote) == 0 {
			continue
		}

		sharesAfterDeductions := val.DelegatorShares.Sub(val.DelegatorDeductions)
		votingPower := sharesAfterDeductions.MulInt(val.BondedTokens).Quo(val.DelegatorShares)

		for _, option := range val.Vote {
			weight, _ := math.LegacyNewDecFromStr(option.Weight)
			subPower := votingPower.Mul(weight)
			results[option.Option] = results[option.Option].Add(subPower)
		}
		totalVotingPower = totalVotingPower.Add(votingPower)
	}

	return totalVotingPower, results, nil
}

// stakeOutcome is what Keeper.Tally decides from a stake tally.
type stakeOutcome struct {
	passes       bool
	burnDeposits bool
	// threshold is the gov threshold Tally compared against (regular or
	// expedited). It is set whenever the checks reach the threshold
	// comparison, which they always do when passes is true.
	threshold math.LegacyDec
}

// stakeChecks repeats the pass/burn decision of Keeper.Tally, copied from
// github.com/cosmos/cosmos-sdk@v0.53.8 x/gov/keeper/tally.go (the body of
// Tally after the tally function returns). Tally cannot be replaced, and the
// tally function has to know whether gov will pass the proposal before it can
// decide whether to force a rejection, so the decision is recomputed here on
// the same inputs gov will use. Kept verbatim apart from returning a
// stakeOutcome instead of Tally's four values, which also carries the
// threshold applied so the caller need not derive it again.
func stakeChecks(
	ctx context.Context,
	k govkeeper.Keeper,
	sk StakingKeeper,
	proposal v1.Proposal,
	totalVotingPower math.LegacyDec,
	results map[v1.VoteOption]math.LegacyDec,
) (stakeOutcome, error) {
	// TODO: Upgrade the spec to cover all of these cases & remove pseudocode.
	// If there is no staked coins, the proposal fails
	totalBonded, err := sk.TotalBondedTokens(ctx)
	if err != nil {
		return stakeOutcome{}, err
	}

	if totalBonded.IsZero() {
		return stakeOutcome{passes: false, burnDeposits: false}, nil
	}

	params, err := k.Params.Get(ctx)
	if err != nil {
		return stakeOutcome{}, fmt.Errorf("error while getting params: %w", err)
	}

	// If there is not enough quorum of votes, the proposal fails
	percentVoting := totalVotingPower.Quo(math.LegacyNewDecFromInt(totalBonded))
	quorum, _ := math.LegacyNewDecFromStr(params.Quorum)
	if percentVoting.LT(quorum) {
		return stakeOutcome{passes: false, burnDeposits: params.BurnVoteQuorum}, nil
	}

	// If no one votes (everyone abstains), proposal fails
	if totalVotingPower.Sub(results[v1.OptionAbstain]).Equal(math.LegacyZeroDec()) {
		return stakeOutcome{passes: false, burnDeposits: false}, nil
	}

	// If more than 1/3 of voters veto, proposal fails
	vetoThreshold, _ := math.LegacyNewDecFromStr(params.VetoThreshold)
	if results[v1.OptionNoWithVeto].Quo(totalVotingPower).GT(vetoThreshold) {
		return stakeOutcome{passes: false, burnDeposits: params.BurnVoteVeto}, nil
	}

	// If more than 1/2 of non-abstaining voters vote Yes, proposal passes
	// For expedited 2/3
	var thresholdStr string
	if proposal.Expedited {
		thresholdStr = params.GetExpeditedThreshold()
	} else {
		thresholdStr = params.GetThreshold()
	}

	threshold, _ := math.LegacyNewDecFromStr(thresholdStr)

	if results[v1.OptionYes].Quo(totalVotingPower.Sub(results[v1.OptionAbstain])).GT(threshold) {
		return stakeOutcome{passes: true, burnDeposits: false, threshold: threshold}, nil
	}

	// If more than 1/2 of non-abstaining voters vote No, proposal fails
	return stakeOutcome{passes: false, burnDeposits: false, threshold: threshold}, nil
}

// forcedRejectionTotal is the total voting power returned in place of the
// true one when the stake tally passes and the license check fails:
//
//	abstain + yes/threshold + 1
//
// Keeper.Tally then computes yes / (total - abstain) = yes / (yes/threshold + 1),
// which is strictly below threshold, and rejects. The raised total is larger
// than the true one (which passed), so gov's quorum check still passes and the
// veto ratio only falls: neither burn path can trigger and deposits are
// refunded. The results map is returned untouched, so final_tally_result
// stays the true stake tally. The +1 is a whole unit of margin against the
// 18-decimal rounding of yes/threshold; gov's param validation guarantees the
// threshold is positive.
func forcedRejectionTotal(results map[v1.VoteOption]math.LegacyDec, threshold math.LegacyDec) math.LegacyDec {
	return results[v1.OptionAbstain].Add(results[v1.OptionYes].Quo(threshold)).Add(math.LegacyOneDec())
}
