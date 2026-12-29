package types_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// approvedRootCase is a distribution, its round and the candidate root of the
// round's approved root, all agreeing.
func approvedRootCase() (types.Distribution, types.DistributionRound, types.CandidateRoot) {
	var sr, rr merkle.Word
	sr[0], rr[0] = 1, 2
	root := merkle.Join(sr, rr)
	summary := types.DistributionSummary{
		RewardCount: 3, RewardDenom: "stake", RewardTotal: math.NewInt(5), Algorithm: 1, SnapshotHeight: 10,
		TreeFormat: 1, SummaryLeafCount: 4,
		RewardTypeTotals: []types.RewardTypeAmount{{RewardType: "network.node.lite", Amount: math.NewInt(5)}},
	}
	d := types.Distribution{
		DistributionType: "network", Day: 20_000, Round: 2, Status: types.StatusApproved,
		Root: root[:], SummaryRoot: sr[:], RewardsRoot: rr[:], Summary: &summary,
	}
	r := types.DistributionRound{DistributionType: "network", Day: 20_000, Round: 2, ApprovedRoot: root[:]}
	vr := types.CandidateRoot{
		DistributionType: "network", Day: 20_000, Round: 2, Root: root[:],
		SummaryRoot: sr[:], RewardsRoot: rr[:], Summary: summary,
	}
	vr.Summary.RewardTypeTotals = append([]types.RewardTypeAmount(nil), summary.RewardTypeTotals...)
	return d, r, vr
}

func flipped(b []byte) []byte {
	out := append([]byte(nil), b...)
	out[0] ^= 0xff
	return out
}

// ApprovedRootMismatch names each failing part on its own: root (the
// distribution's root is not the round's approved root), join (its halves
// do not give its root), candidate_root (the approved root's candidate root is
// missing or does not match its key: another type, day, round or root, or
// halves that do not give the root) and summary (the summary differs from
// the candidate root's). Records that agree give "".
func TestApprovedRootMismatchParts(t *testing.T) {
	d, r, vr := approvedRootCase()
	require.Empty(t, types.ApprovedRootMismatch(d, r, &vr), "records that agree")

	for name, c := range map[string]struct {
		edit func(d *types.Distribution, vr *types.CandidateRoot)
		nil_ bool
		want string
	}{
		"root not the approved root": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
			// Another root whose halves give it, so only the round disagrees.
			var sr, rr merkle.Word
			sr[0], rr[0] = 7, 8
			other := merkle.Join(sr, rr)
			d.Root, d.SummaryRoot, d.RewardsRoot = other[:], sr[:], rr[:]
		}, want: "root"},
		"halves do not give the root": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
			d.RewardsRoot = flipped(d.RewardsRoot)
		}, want: "join"},
		"summary root changed": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
			d.SummaryRoot = flipped(d.SummaryRoot)
		}, want: "join"},
		"candidate root missing": {nil_: true, want: "candidate_root"},
		"candidate root of another type": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
			vr.DistributionType = "staking"
		}, want: "candidate_root"},
		"candidate root of another day": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
			vr.Day++
		}, want: "candidate_root"},
		"candidate root of another round": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
			vr.Round++
		}, want: "candidate_root"},
		"candidate root of another root": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
			vr.Root = flipped(vr.Root)
		}, want: "candidate_root"},
		"candidate root's halves do not give the root": {edit: func(_ *types.Distribution, vr *types.CandidateRoot) {
			vr.RewardsRoot = flipped(vr.RewardsRoot)
		}, want: "candidate_root"},
		"summary differs from the candidate root's": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
			d.Summary.RewardCount++
		}, want: "summary"},
		"no summary": {edit: func(d *types.Distribution, _ *types.CandidateRoot) {
			d.Summary = nil
		}, want: "summary"},
	} {
		t.Run(name, func(t *testing.T) {
			d, r, vr := approvedRootCase()
			if c.edit != nil {
				c.edit(&d, &vr)
			}
			voted := &vr
			if c.nil_ {
				voted = nil
			}
			require.Equal(t, c.want, types.ApprovedRootMismatch(d, r, voted))
		})
	}
}
