package govtally

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	licensekeeper "github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// stockRejectedReason is the failed_reason gov writes on every rejection
// (x/gov/abci.go, SDK v0.53.8).
const stockRejectedReason = "proposal did not get enough votes to pass"

// Hooks explains a license rejection on the proposal itself. Gov writes the
// same failed_reason on every rejection and its tally shows only stake, so a
// proposal rejected by licenses alone would otherwise show a passing stake
// tally, status REJECTED and no reason.
//
// It runs in gov's AfterProposalVotingPeriodEnded, after gov has saved the
// proposal. Gov runs the hook in a cached context and only logs its error,
// so a failure here never changes the outcome or halts the chain.
type Hooks struct {
	lk licensekeeper.Keeper
	// gk must be the keeper NewKeeper returned (or share its store); its
	// exported Proposals collection is read and rewritten.
	gk *govkeeper.Keeper
}

var _ govtypes.GovHooks = Hooks{}

// NewHooks returns the gov hooks. Register them with gk.SetHooks.
func NewHooks(lk licensekeeper.Keeper, gk *govkeeper.Keeper) Hooks {
	return Hooks{lk: lk, gk: gk}
}

// AfterProposalVotingPeriodEnded rewrites failed_reason when the license
// check failed on a rejected proposal. It does nothing for a proposal that
// passed, failed on execution, or is back in its voting period after an
// expedited conversion, and nothing unless this block's tally wrote the
// license record it reads.
func (h Hooks) AfterProposalVotingPeriodEnded(ctx context.Context, proposalID uint64) error {
	proposal, err := h.gk.Proposals.Get(ctx, proposalID)
	if err != nil {
		return err
	}
	if proposal.Status != v1.StatusRejected {
		return nil
	}
	tally, err := h.lk.LicenseTallies.Get(ctx, proposalID)
	if errors.Is(err, collections.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if tally.Height != sdk.UnwrapSDKContext(ctx).BlockHeight() || tally.Passed() {
		return nil
	}
	reason := LicenseFailureReason(tally)
	if !tally.StakePassed {
		// Both failed: keep gov's reason and add the license one.
		reason = proposal.FailedReason + "; " + reason
	}
	proposal.FailedReason = reason
	return h.gk.Proposals.Set(ctx, proposalID, proposal)
}

func (Hooks) AfterProposalSubmission(context.Context, uint64) error { return nil }
func (Hooks) AfterProposalDeposit(context.Context, uint64, sdk.AccAddress) error {
	return nil
}
func (Hooks) AfterProposalVote(context.Context, uint64, sdk.AccAddress) error { return nil }
func (Hooks) AfterProposalFailedMinDeposit(context.Context, uint64) error     { return nil }

// LicenseFailureReason describes a failed license check for failed_reason.
func LicenseFailureReason(t types.LicenseTally) string {
	voted := decOf(t.VotedWeight)
	eligible := decOf(t.EligibleWeight)
	switch t.Outcome {
	case types.OutcomeNoEligibleLicenses:
		return "license check failed: no active counted licenses carry voting weight"
	case types.OutcomeQuorumNotMet:
		quorum, _ := math.LegacyNewDecFromStr(t.Quorum)
		required := eligible.Mul(quorum).Ceil()
		return fmt.Sprintf("license quorum not met: %s of %s eligible units voted, %s required",
			fmtUnits(voted), fmtUnits(eligible), fmtUnits(required))
	case types.OutcomeAllAbstained:
		return fmt.Sprintf("license check failed: all %s voted units abstained", fmtUnits(voted))
	case types.OutcomeThresholdNotMet:
		threshold, _ := math.LegacyNewDecFromStr(t.Threshold)
		nonAbstain := voted.Sub(t.Abstain)
		kind := "license threshold"
		if t.Expedited {
			kind = "expedited license threshold"
		}
		return fmt.Sprintf("%s not met: %s of %s non-abstaining units voted yes, more than %s required",
			kind, fmtUnits(t.Yes), fmtUnits(nonAbstain), fmtUnits(nonAbstain.Mul(threshold)))
	default:
		return "license check failed: " + t.Outcome.String()
	}
}

func decOf(u uint64) math.LegacyDec { return math.LegacyNewDecFromInt(math.NewIntFromUint64(u)) }

// fmtUnits formats units with thousands separators, and up to three decimals
// when a weighted vote made them fractional.
func fmtUnits(d math.LegacyDec) string {
	whole := d.TruncateInt().String()
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	frac := d.Sub(d.TruncateDec())
	if frac.IsZero() {
		return b.String()
	}
	s := strings.TrimRight(frac.String(), "0") // "0.25"
	if len(s) > 5 {
		s = s[:5]
	}
	return b.String() + strings.TrimPrefix(s, "0")
}
