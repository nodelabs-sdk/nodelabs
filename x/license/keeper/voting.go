package keeper

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// GovVotes is gov's vote store, x/gov's Keeper.Votes. The license tally reads
// it directly: votes are stored per voter, and a voter's licenses are counted
// at tally time, as their stake is.
type GovVotes = collections.Map[collections.Pair[uint64, sdk.AccAddress], v1.Vote]

// GetVotingParams returns the license tally's voting params. Unset params
// read as the defaults, as GetParams does for Params; on a chain with a
// voting configuration the startup guard has already required them.
func (k Keeper) GetVotingParams(ctx context.Context) (types.VotingParams, error) {
	p, err := k.VotingParams.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return types.DefaultVotingParams(), nil
	}
	return p, err
}

// HasVotingParams reports whether voting params are stored. GetVotingParams
// cannot tell: it reads unset params as the defaults.
func (k Keeper) HasVotingParams(ctx context.Context) (bool, error) {
	return k.VotingParams.Has(ctx)
}

// TallyLicenseVotes reads a proposal's votes and returns the capped license
// units behind them by option, and the units of everyone who voted. It does
// not change the votes, so it serves both the tally function, which runs
// before gov's stake tally deletes them, and the live query.
//
// Only the voter's own licenses count: a validator's vote carries its
// delegators' stake but not their licenses. A weighted vote splits the
// voter's units in its proportions, as gov splits stake. The voter is
// re-encoded from the vote key's bytes, so the read always uses the canonical
// form holders are stored under whatever form the vote's string field has.
func (k Keeper) TallyLicenseVotes(ctx context.Context, votes GovVotes, proposalID uint64) (map[v1.VoteOption]math.LegacyDec, uint64, error) {
	results := types.NewLicenseResults()
	var voted uint64
	rng := collections.NewPrefixedPairRange[uint64, sdk.AccAddress](proposalID)
	err := votes.Walk(ctx, rng, func(key collections.Pair[uint64, sdk.AccAddress], vote v1.Vote) (bool, error) {
		units, err := k.CappedUnits(ctx, key.K2().String())
		if err != nil {
			return true, err
		}
		if units == 0 {
			return false, nil
		}
		voted += units
		unitsDec := math.LegacyNewDecFromInt(math.NewIntFromUint64(units))
		for _, option := range vote.Options {
			weight, err := math.LegacyNewDecFromStr(option.Weight)
			if err != nil {
				return true, fmt.Errorf("vote of %s on proposal %d: invalid weight %q: %w", vote.Voter, proposalID, option.Weight, err)
			}
			results[option.Option] = results[option.Option].Add(unitsDec.Mul(weight))
		}
		return false, nil
	})
	if err != nil {
		return nil, 0, err
	}
	return results, voted, nil
}

// ComputeLicenseTally runs the license check on a proposal's current votes
// against the current eligible weight and voting params. Errors are store or
// decoding failures only; a failed check is the returned tally's outcome.
func (k Keeper) ComputeLicenseTally(ctx context.Context, votes GovVotes, proposal v1.Proposal) (types.LicenseTally, error) {
	results, voted, err := k.TallyLicenseVotes(ctx, votes, proposal.Id)
	if err != nil {
		return types.LicenseTally{}, err
	}
	eligible, err := k.GetCappedVotingTotal(ctx)
	if err != nil {
		return types.LicenseTally{}, err
	}
	vp, err := k.GetVotingParams(ctx)
	if err != nil {
		return types.LicenseTally{}, err
	}
	// Decode only: validation (floors, range, ordering) is for the write
	// paths. A later binary that tightens it must not halt gov's EndBlocker
	// over values already stored; the startup guard reports them instead.
	// Only a string that is not a decimal at all fails here.
	params, err := vp.Decode()
	if err != nil {
		return types.LicenseTally{}, err
	}
	tally := types.EvaluateLicenseTally(proposal.Id, proposal.Expedited, results, voted, eligible, params)
	tally.Height = sdk.UnwrapSDKContext(ctx).BlockHeight()
	return tally, nil
}

// RecordLicenseTally stores a proposal's license tally and emits the license
// tally event. It runs inside gov's tally, so on the TallyResult query path
// both are discarded with the rest of the query's writes.
func (k Keeper) RecordLicenseTally(ctx context.Context, tally types.LicenseTally) error {
	if err := k.LicenseTallies.Set(ctx, tally.ProposalId, tally); err != nil {
		return err
	}
	sdk.UnwrapSDKContext(ctx).EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypeLicenseTally,
		sdk.NewAttribute(types.AttributeKeyProposalID, strconv.FormatUint(tally.ProposalId, 10)),
		sdk.NewAttribute(types.AttributeKeyOutcome, tally.Outcome.String()),
		sdk.NewAttribute(types.AttributeKeyStakePassed, strconv.FormatBool(tally.StakePassed)),
		sdk.NewAttribute(types.AttributeKeyVotedWeight, strconv.FormatUint(tally.VotedWeight, 10)),
		sdk.NewAttribute(types.AttributeKeyEligibleWeight, strconv.FormatUint(tally.EligibleWeight, 10)),
		sdk.NewAttribute(types.AttributeKeyYes, tally.Yes.String()),
		sdk.NewAttribute(types.AttributeKeyAbstain, tally.Abstain.String()),
		sdk.NewAttribute(types.AttributeKeyNo, tally.No.String()),
		sdk.NewAttribute(types.AttributeKeyNoWithVeto, tally.NoWithVeto.String()),
	))
	return nil
}

// CheckGovernanceStartup is the startup guard. Under the strict zero rule a
// chain can be in a state where no governance proposal can ever pass, and
// with it no proposal that could fix that state; the guard refuses to start
// or upgrade into it. It requires:
//
//  1. every counted license type to exist;
//  2. each to have a finite max supply, fixed at creation, so the weight that
//     can ever be issued is bounded;
//  3. at least one active counted license, or a module owner who can grant
//     itself issue rights: the owner is empty by default and only governance
//     can set it, so without one a new chain would be stuck;
//  4. valid voting params;
//  5. the capped total to have been built under this binary's configuration
//     (LG-3).
//
// It runs in InitGenesis and in the upgrade handler, and does nothing for a
// keeper without a voting configuration.
func (k Keeper) CheckGovernanceStartup(ctx context.Context) error {
	if k.voting == nil {
		return nil
	}
	for _, ct := range k.voting.CountedTypes {
		lt, err := k.LicenseTypes.Get(ctx, ct.ID)
		if errors.Is(err, collections.ErrNotFound) {
			return fmt.Errorf("license governance startup: counted license type %q does not exist", ct.ID)
		}
		if err != nil {
			return err
		}
		if lt.MaxSupply.IsNil() || lt.MaxSupply.IsZero() {
			return fmt.Errorf("license governance startup: counted license type %q has unlimited max supply", ct.ID)
		}
	}

	total, err := k.GetCappedVotingTotal(ctx)
	if err != nil {
		return err
	}
	if total == 0 {
		params, err := k.GetParams(ctx)
		if err != nil {
			return err
		}
		if params.Owner == "" {
			return fmt.Errorf("license governance startup: no active counted license and no module owner to issue one; no proposal could ever pass")
		}
	}

	vp, err := k.VotingParams.Get(ctx)
	if errors.Is(err, collections.ErrNotFound) {
		return fmt.Errorf("license governance startup: voting params are not set")
	}
	if err != nil {
		return err
	}
	if err := vp.Validate(); err != nil {
		return fmt.Errorf("license governance startup: %w", err)
	}

	if err := k.CheckVotingConfigFingerprint(ctx); err != nil {
		return fmt.Errorf("license governance startup: %w", err)
	}
	return nil
}
