package keeper_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// rootBreak is one way an approved date's records stop matching its
// approved root. It edits the distribution and the candidate root of the
// round's approved root, or deletes the candidate root (gone).
type rootBreak struct {
	edit func(d *types.Distribution, vr *types.CandidateRoot)
	gone bool
	// round edits the record of the date's current round.
	round func(r *types.DistributionRound)
	// nextDate puts the next date's summary on the distribution.
	nextDate bool
	// reason is the fields ApprovedRootMismatch names.
	reason string
	// blocked is finalization_blocked's reason when another check than the
	// approved root's also fails; claimErr is a claim's error when a check
	// made before the approved root's fails first.
	blocked  string
	claimErr error
}

func flip(b []byte) []byte {
	out := append([]byte(nil), b...)
	out[0] ^= 0xff
	return out
}

// rootBreaks are the edits the approved-root check must catch.
var rootBreaks = map[string]rootBreak{
	"root changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) { d.Root = flip(d.Root) }, reason: "root,join"},
	"summary_root changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.SummaryRoot = flip(d.SummaryRoot)
	}, reason: "join"},
	"rewards_root changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.RewardsRoot = flip(d.RewardsRoot)
	}, reason: "join"},
	"summary changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.Summary.RewardCount++
	}, reason: "summary"},
	"candidate root's summary changed": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
		vr.Summary.RewardCount++
	}, reason: "summary"},
	// Each other field of the stored summary.
	"summary's reward_denom changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.Summary.RewardDenom = "other"
	}, reason: "summary", claimErr: types.ErrWrongRewardDenom},
	"summary's reward_total changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.Summary.RewardTotal = d.Summary.RewardTotal.AddRaw(1)
	}, reason: "summary"},
	"summary's algorithm changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.Summary.Algorithm++
	}, reason: "summary", blocked: types.BlockedApprovedRootMismatch + "," + types.BlockedWrongAlgorithm},
	"summary's snapshot_height changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.Summary.SnapshotHeight++
	}, reason: "summary"},
	"summary's tree_format changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.Summary.TreeFormat++
	}, reason: "summary", claimErr: types.ErrUnsupportedTreeFormat},
	"summary's summary_leaf_count changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.Summary.SummaryLeafCount++
	}, reason: "summary"},
	"summary's reward_type_totals changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		d.Summary.RewardTypeTotals[0].Amount = d.Summary.RewardTypeTotals[0].Amount.AddRaw(1)
	}, reason: "summary"},
	// Another distribution's summary: the next date's, and one as another
	// type's would be, with that type's reward types.
	"summary of the next date": {nextDate: true, reason: "summary"},
	"summary of another type": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
		for i := range d.Summary.RewardTypeTotals {
			d.Summary.RewardTypeTotals[i].RewardType = "staking.delegator"
		}
	}, reason: "summary"},
	"round's approved_root changed": {round: func(r *types.DistributionRound) {
		r.ApprovedRoot = flip(r.ApprovedRoot)
	}, reason: "root,candidate_root"},
	"candidate root deleted": {gone: true, reason: "candidate_root"},
	// The candidate root is under the approved root's key, but its record
	// disagrees with the key.
	"candidate root of another day": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
		vr.Day++
	}, reason: "candidate_root"},
	"candidate root of another round": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
		vr.Round++
	}, reason: "candidate_root"},
	"candidate root of another root": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
		vr.Root = flip(vr.Root)
	}, reason: "candidate_root"},
	"candidate root's halves do not give its root": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
		vr.RewardsRoot = flip(vr.RewardsRoot)
	}, reason: "candidate_root"},
}

// breakRoot applies b to date and returns a function that puts the
// distribution's approval fields and the candidate root back, keeping the
// date's other fields as they are then.
func breakRoot(t *testing.T, f *keepertest.Fixture, date string, b rootBreak) func() {
	t.Helper()
	dkey := collections.Join("network", day(t, date))
	d, err := f.Keeper.Distributions.Get(f.Ctx, dkey)
	require.NoError(t, err)
	vkey := collections.Join4("network", d.Day, d.Round, d.Root)
	vr, err := f.Keeper.CandidateRoots.Get(f.Ctx, vkey)
	require.NoError(t, err)
	saved, savedV := cloneDist(d), vr
	savedV.Summary.RewardTypeTotals = append([]types.RewardTypeTotal(nil), vr.Summary.RewardTypeTotals...)
	d = cloneDist(d)
	vr.Summary.RewardTypeTotals = append([]types.RewardTypeTotal(nil), vr.Summary.RewardTypeTotals...)
	rkey := collections.Join3("network", d.Day, d.Round)
	round, err := f.Keeper.DistributionRounds.Get(f.Ctx, rkey)
	require.NoError(t, err)
	savedRound := round
	switch {
	case b.gone:
		require.NoError(t, f.Keeper.CandidateRoots.Remove(f.Ctx, vkey))
	case b.round != nil:
		round.ApprovedRoot = append([]byte(nil), round.ApprovedRoot...)
		b.round(&round)
		require.NoError(t, f.Keeper.DistributionRounds.Set(f.Ctx, rkey, round))
	case b.nextDate:
		next, err := f.Keeper.Distributions.Get(f.Ctx, collections.Join("network", d.Day+1))
		require.NoError(t, err)
		require.NotNil(t, next.Summary)
		require.NotEqual(t, *d.Summary, *next.Summary, "the test needs another summary")
		d.Summary = cloneDist(next).Summary
	default:
		b.edit(&d, &vr)
		require.NoError(t, f.Keeper.CandidateRoots.Set(f.Ctx, vkey, vr))
	}
	require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, dkey, d))
	return func() {
		now, err := f.Keeper.Distributions.Get(f.Ctx, dkey)
		require.NoError(t, err)
		now.Root, now.SummaryRoot, now.RewardsRoot, now.Summary = saved.Root, saved.SummaryRoot, saved.RewardsRoot, saved.Summary
		require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, dkey, now))
		require.NoError(t, f.Keeper.CandidateRoots.Set(f.Ctx, vkey, savedV))
		require.NoError(t, f.Keeper.DistributionRounds.Set(f.Ctx, rkey, savedRound))
	}
}

// An approved date whose root, roots, summary or candidate root no longer
// match its round's approved root is not finalized: one
// finalization_blocked with approved_root_mismatch, the date kept
// APPROVED with its round, and nothing else written. Once the records are
// put back it is finalized.
func TestApprovedRootCheckAtFinalization(t *testing.T) {
	for name, b := range rootBreaks {
		t.Run(name, func(t *testing.T) {
			lc := recordsChain(t)
			before := lc.dist(t, "2026-12-02")
			restore := breakRoot(t, lc.Fixture, "2026-12-02", b)
			totals, err := lc.Keeper.GetModuleTotals(lc.Ctx)
			require.NoError(t, err)
			var blocked []sdk.Event
			end := *before.ChallengePeriodEndTime
			lc.run(t, at(t, "2026-12-08T10:00:02Z"), end.Add(3*time.Hour), time.Hour, func(ctx sdk.Context) {
				blocked = append(blocked, eventsFor(t, ctx, types.EventTypeFinalizationBlocked, "2026-12-02")...)
			})
			require.Len(t, blocked, 1, "once")
			want := types.BlockedApprovedRootMismatch
			if b.blocked != "" {
				want = b.blocked
			}
			require.Equal(t, want, attr(t, blocked[0], types.AttributeKeyReasons))
			d := lc.dist(t, "2026-12-02")
			require.Equal(t, types.StatusApproved, d.Status)
			require.Equal(t, before.Round, d.Round)
			require.True(t, d.FinalizationBlocked)
			require.Zero(t, d.FinalizedHeight)
			require.Equal(t, day(t, "2026-12-01"), lc.state(t).LastFinalizedDay)
			after, err := lc.Keeper.GetModuleTotals(lc.Ctx)
			require.NoError(t, err)
			require.Equal(t, totals.FinalizedTotal, after.FinalizedTotal, "nothing added to the finalized total")
			f := types.ApprovedRootMismatch(d, lc.round(t, "2026-12-02", d.Round), candidateRootOf(t, lc.Fixture, d, lc.round(t, "2026-12-02", d.Round).ApprovedRoot))
			require.Equal(t, b.reason, f)
			restore()
			lc.blockAt(t, end.Add(4*time.Hour))
			require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-12-02").Status, "finalized once put back")
			lc.roundTrip(t)
		})
	}
}

func candidateRootOf(t *testing.T, f *keepertest.Fixture, d types.Distribution, root []byte) *types.CandidateRoot {
	t.Helper()
	vr, err := f.Keeper.CandidateRoots.Get(f.Ctx, collections.Join4(d.DistributionType, d.Day, d.Round, root))
	if err != nil {
		require.ErrorIs(t, err, collections.ErrNotFound)
		return nil
	}
	return &vr
}

// A finalized date whose records no longer match its approved root pays
// nothing: a claim fails with ErrApprovedRootMismatch before any bit is set
// or token minted, and succeeds once the records are put back. A finalized
// date missing its summary, root, summary_root or rewards_root (each on its
// own) fails with ErrRecordMismatch, changes nothing and does not panic.
func TestApprovedRootCheckAtClaim(t *testing.T) {
	alice := sample.AccAddress()
	specs := []leafSpec{
		{recipient: alice, rewardType: "network.node.lite", amount: tokens(t, "3")},
		{recipient: alice, rewardType: "network.node.trust", amount: tokens(t, "2")},
	}
	run := func(t *testing.T, breakIt func(lc *liveChain) func(), want error) {
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", specs, lifecycleTypes(t, "2026-11-14")...)
		restore := breakIt(lc)
		minted := mintedTotal(t, lc.Fixture)
		before := lc.claims(t, "2026-11-14")
		_, err := lc.claim(t, "2026-11-25T10:00:00Z", tr.claim(alice, 0, 1))
		require.ErrorIs(t, err, want)
		require.True(t, balance(lc.Fixture, alice).IsZero(), "nothing paid")
		require.Equal(t, minted, mintedTotal(t, lc.Fixture))
		_, ok := chunkOf(t, lc, "network", "2026-11-14", 0)
		require.False(t, ok, "no bit set")
		require.Zero(t, lc.claims(t, "2026-11-14").ClaimedRewardCount)
		require.Equal(t, before, lc.claims(t, "2026-11-14"))
		require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)

		restore()
		res, err := lc.claim(t, "2026-11-25T11:00:00Z", tr.claim(alice, 0, 1))
		require.NoError(t, err)
		require.Equal(t, tokens(t, "5"), res.PaidTotal.Amount)
	}
	for name, b := range rootBreaks {
		b := b
		t.Run(name, func(t *testing.T) {
			var want error = types.ErrApprovedRootMismatch
			if b.claimErr != nil {
				want = b.claimErr
			}
			run(t, func(lc *liveChain) func() { return breakRoot(t, lc.Fixture, "2026-11-14", b) }, want)
		})
	}
	for name, empty := range map[string]func(d *types.Distribution){
		"summary removed":      func(d *types.Distribution) { d.Summary = nil },
		"root emptied":         func(d *types.Distribution) { d.Root = nil },
		"summary_root emptied": func(d *types.Distribution) { d.SummaryRoot = nil },
		"rewards_root emptied": func(d *types.Distribution) { d.RewardsRoot = nil },
	} {
		t.Run(name, func(t *testing.T) {
			run(t, func(lc *liveChain) func() {
				dkey := collections.Join("network", day(t, "2026-11-14"))
				d := lc.dist(t, "2026-11-14")
				saved := cloneDist(d)
				d = cloneDist(d)
				empty(&d)
				require.NoError(t, lc.Keeper.Distributions.Set(lc.Ctx, dkey, d))
				return func() { require.NoError(t, lc.Keeper.Distributions.Set(lc.Ctx, dkey, saved)) }
			}, types.ErrRecordMismatch)
		})
	}
}

// The approved-root check does not depend on the summary leaf count: with
// 1, 2, 3 or 5 summary leaves a date is approved, finalized and claimed,
// and a changed summary still blocks it.
func TestApprovedRootCheckSummaryLeafCounts(t *testing.T) {
	alice := sample.AccAddress()
	specs := []leafSpec{{recipient: alice, rewardType: "network.node.lite", amount: tokens(t, "1.5")}}
	for _, n := range []int{1, 2, 3, 5} {
		t.Run(math.NewInt(int64(n)).String(), func(t *testing.T) {
			lc := newLiveChainWith(t, "2026-11-14", 1, lifecycleTypes(t, "2026-11-14"))
			tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", "2026-11-14", specs)
			tr.summaryLeaves = n
			lc.trees["2026-11-14"] = tr
			lc.summaryLeaves = n
			finalizeOn(t, lc, "2026-11-14")
			d := lc.dist(t, "2026-11-14")
			r := lc.round(t, "2026-11-14", d.Round)
			require.Empty(t, types.ApprovedRootMismatch(d, r, candidateRootOf(t, lc.Fixture, d, r.ApprovedRoot)))
			res, err := lc.claim(t, "2026-11-25T10:00:00Z", tr.claim(alice, 0))
			require.NoError(t, err)
			require.Equal(t, specs[0].amount, res.PaidTotal.Amount)
			d = lc.dist(t, "2026-11-14")
			d.Summary.RewardCount++
			require.Equal(t, "summary", types.ApprovedRootMismatch(d, r, candidateRootOf(t, lc.Fixture, d, r.ApprovedRoot)))
		})
	}
}

// open_challenge_count is checked against the challenges themselves at
// finalization: a date whose count reads 0 while it has an open challenge
// is not finalized, with one finalization_blocked naming
// record_mismatch; once the count is put back and the challenge
// rejected, it is finalized.
func TestOpenChallengeCountCheckedAtFinalization(t *testing.T) {
	for _, review := range []bool{false, true} {
		name := "open"
		if review {
			name = "under review"
		}
		t.Run(name, func(t *testing.T) {
			lc := recordsChain(t)
			ctx := lc.tx(t, "2026-12-08T10:00:00Z")
			id := lc.file(t, ctx, "2026-12-02")
			if review {
				_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: id})
				require.NoError(t, err)
			}
			d := lc.dist(t, "2026-12-02")
			require.Equal(t, uint64(1), d.OpenChallengeCount)
			d.OpenChallengeCount = 0
			setDistribution(t, lc.Fixture, d)
			end := *d.ChallengePeriodEndTime
			var blocked []sdk.Event
			lc.run(t, at(t, "2026-12-08T10:00:02Z"), end.Add(3*time.Hour), time.Hour, func(ctx sdk.Context) {
				blocked = append(blocked, eventsFor(t, ctx, types.EventTypeFinalizationBlocked, "2026-12-02")...)
			})
			require.Len(t, blocked, 1, "once")
			require.Equal(t, types.BlockedRecordMismatch, attr(t, blocked[0], types.AttributeKeyReasons))
			require.Equal(t, types.StatusApproved, lc.dist(t, "2026-12-02").Status)

			d = lc.dist(t, "2026-12-02")
			d.OpenChallengeCount = 1
			setDistribution(t, lc.Fixture, d)
			ctx = lc.tx(t, end.Add(3*time.Hour+time.Minute).Format(time.RFC3339))
			if !review {
				_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: id})
				require.NoError(t, err)
			}
			_, err := lc.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: lc.owner, ChallengeId: id, ResolutionSummary: "ruled"})
			require.NoError(t, err)
			require.Zero(t, lc.dist(t, "2026-12-02").OpenChallengeCount)
			// A ruling may keep the challenge period open a little longer.
			finalizeOn(t, lc, "2026-12-02")
			lc.roundTrip(t)
		})
	}
}
