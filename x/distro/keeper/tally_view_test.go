package keeper_test

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// tallyView is a round's Tally with the figures the tests read from it, its
// root tallies and its voter groups: the votes on its stored roots, the
// number of stored roots, and each set group's total eligible weight (0 for
// a group not set).
type tallyView struct {
	types.Tally
	VotesCounted, Roots    uint64
	EligibleLicenseWeight  math.LegacyDec
	EligibleValidatorPower math.Int
	EligibleStake          math.Int
	TrustedOperatorCount   uint64
	GroupsValid            bool
}

// Eligible is the view's eligible totals.
func (v tallyView) Eligible() types.EligibleTotals {
	return types.EligibleTotals{LicenseWeight: v.EligibleLicenseWeight, ValidatorPower: v.EligibleValidatorPower,
		Stake: v.EligibleStake, TrustedOperatorCount: v.TrustedOperatorCount}
}

// viewTally reads the round's root tallies and builds the view of tally.
func viewTally(t testing.TB, k keeper.Keeper, ctx context.Context, tally types.Tally) tallyView {
	t.Helper()
	v := tallyView{Tally: tally, EligibleLicenseWeight: math.LegacyZeroDec(), EligibleValidatorPower: math.ZeroInt(),
		EligibleStake: math.ZeroInt(), GroupsValid: !slices.Contains(tally.BlockedReasons, types.TallyInvalidVoterGroups)}
	g := tally.VoterGroups
	if g.License != nil {
		v.EligibleLicenseWeight = g.License.TotalEligibleWeight
	}
	if g.Validator != nil {
		v.EligibleValidatorPower = g.Validator.TotalEligibleWeight
	}
	if g.Stakeholder != nil {
		v.EligibleStake = g.Stakeholder.TotalEligibleWeight
	}
	if g.TrustedOperator != nil {
		v.TrustedOperatorCount = g.TrustedOperator.TotalEligibleWeight.Uint64()
	}
	rng := collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, []byte](tally.DistributionType, tally.Day, tally.Round)
	require.NoError(t, k.RootTallies.Walk(ctx, rng, func(_ collections.Quad[string, uint32, uint32, []byte], rt types.RootTally) (bool, error) {
		v.Roots++
		v.VotesCounted += uint64(rt.VoteCount)
		return false, nil
	}))
	return v
}

// cloneDist is d with its own copy of the summary, so an edit to one does
// not change the other.
func cloneDist(d types.Distribution) types.Distribution {
	if d.Summary != nil {
		s := *d.Summary
		s.RewardTypeTotals = append([]types.RewardTypeAmount(nil), s.RewardTypeTotals...)
		d.Summary = &s
	}
	return d
}

// editApprovedSummary edits an approved date's summary as stored on the
// distribution and in the candidate root of its approved root, so the two
// still match, and returns a function that puts both back.
func editApprovedSummary(t testing.TB, f *keepertest.Fixture, typ, date string, edit func(*types.DistributionSummary)) func() {
	t.Helper()
	dkey := collections.Join(typ, day(t, date))
	d, err := f.Keeper.Distributions.Get(f.Ctx, dkey)
	require.NoError(t, err)
	vkey := collections.Join4(typ, d.Day, d.Round, d.Root)
	vr, err := f.Keeper.CandidateRoots.Get(f.Ctx, vkey)
	require.NoError(t, err)
	savedD, savedV := cloneDist(d), vr
	savedV.Summary.RewardTypeTotals = append([]types.RewardTypeAmount(nil), vr.Summary.RewardTypeTotals...)
	d = cloneDist(d)
	edit(d.Summary)
	vr.Summary = *d.Summary
	require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, dkey, d))
	require.NoError(t, f.Keeper.CandidateRoots.Set(f.Ctx, vkey, vr))
	return func() {
		require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, dkey, savedD))
		require.NoError(t, f.Keeper.CandidateRoots.Set(f.Ctx, vkey, savedV))
	}
}
