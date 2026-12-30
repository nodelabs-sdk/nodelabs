package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The Tally query: a round that approved a root gives its tally and the
// approved root's totals; one that approved nothing its tally alone; a
// round opened but not yet tallied an empty answer; a round not yet opened
// NotFound; round 0 an invalid request.
func TestTallyQuery(t *testing.T) {
	g := newTallyGenesis(t)
	tf := g.tf
	q := queryServer(tf.Fixture)
	ask := func(typ, date string, round uint32) (*types.QueryTallyResponse, error) {
		return q.Tally(tf.Ctx, &types.QueryTallyRequest{DistributionType: typ, Date: date, Round: round})
	}

	res, err := ask("network", voteDate, 1)
	require.NoError(t, err)
	require.NotNil(t, res.Tally)
	require.True(t, res.Tally.Approved)
	require.Equal(t, rootOf(g.a, "R"), res.Tally.ApprovedRoot)
	require.Equal(t, tf.roundRecord(t, "network", voteDate, 1).ApprovedRoot, res.Tally.ApprovedRoot, "the same root in the tally and the round")
	require.NotNil(t, res.ApprovedRootTally)
	require.Equal(t, types.NewRootTallyView(tf.rootTally(t, "network", voteDate, 1, rootOf(g.a, "R"))), *res.ApprovedRootTally)
	require.Equal(t, voteDate, res.Tally.Date)
	require.Equal(t, voteDate, res.ApprovedRootTally.Date)

	res, err = ask("staking", voteDate, 1)
	require.NoError(t, err)
	require.NotNil(t, res.Tally)
	require.False(t, res.Tally.Approved)
	require.Empty(t, res.Tally.ApprovedRoot)
	require.Nil(t, res.ApprovedRootTally)

	res, err = ask("network", "2026-11-15", 1)
	require.NoError(t, err, "opened, not yet tallied")
	require.Nil(t, res.Tally)
	require.Nil(t, res.ApprovedRootTally)

	_, err = ask("network", voteDate, 2)
	require.Equal(t, codes.NotFound, status.Code(err), "a round not yet opened")
	_, err = ask("network", voteDate, 0)
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	_, err = ask("network", "2027-01-01", 1)
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.Tally(tf.Ctx, nil)
	require.Error(t, err)
}

// A disabled group is not in the tally's groups, and a root's weight in it
// is 0, even for a root validators voted for; an enabled group with nobody
// eligible shows a total of 0.
func TestTallyDisabledAndEmptyGroups(t *testing.T) {
	tf := newTallyFixture(t)
	tf.groups(t, func(g *types.VoterGroups) {
		g.Validator = &types.VoterGroup{Enabled: false}
		g.TrustedOperator = &types.VoterGroup{Enabled: true, Threshold: math.LegacyOneDec()}
	})
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	tf.blockAt(t, firstTally)
	rec := tf.record(t, "network", voteDate, 1)
	require.Nil(t, rec.VoterGroups.Validator, "a disabled group is unset")
	require.Nil(t, rec.VoterGroups.Stakeholder)
	require.NotNil(t, rec.VoterGroups.TrustedOperator)
	require.Equal(t, "0", rec.VoterGroups.TrustedOperator.TotalEligibleWeight.String(), "no trusted operator: 0, not unset")
	require.NotNil(t, rec.VoterGroups.License)
	rt := tf.rootTally(t, "network", voteDate, 1, rootOf(a, "R"))
	require.True(t, rt.ValidatorWeight.IsZero(), "the validator group is disabled: weight 0")
	require.Equal(t, "1000.000000000000000000", rt.LicenseWeight.String())
	require.False(t, rec.Approved, "the trusted group has nobody eligible and is never met")
	require.Empty(t, rec.BlockedReasons, "no root met every enabled group")
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
}

// A root loses its root tally at the next tally once its last vote with
// weight has none; its votes stay stored.
func TestTallyRootWithoutWeightRemoved(t *testing.T) {
	tf := newTallyFixture(t)
	a, b := tf.voterWith(t, 300, 300), tf.voterWith(t, 300, 300)
	tf.weigh(bystander(t), 1000, 1000) // eligible weight nobody votes with
	tf.cast(t, a, "R")
	tf.cast(t, b, "S")
	tf.blockAt(t, firstTally)
	require.False(t, tf.record(t, "network", voteDate, 1).Approved)
	tf.rootTally(t, "network", voteDate, 1, rootOf(a, "R"))

	tf.License.Set(a.operator, 0)
	tf.Staking.SetValidator(sdk.MustAccAddressFromBech32(a.operator), math.ZeroInt(), math.LegacyZeroDec(), 0, true)
	tf.blockAt(t, "2026-11-18T01:00:02Z")
	rec := tf.record(t, "network", voteDate, 1)
	require.Equal(t, at(t, "2026-11-18T01:00:02Z"), rec.Time, "tallied again")
	tf.requireNoRootTally(t, "network", voteDate, 1, rootOf(a, "R"))
	tf.rootTally(t, "network", voteDate, 1, rootOf(b, "S"))
	_, err := tf.Keeper.Votes.Get(tf.Ctx, collections.Join4("network", day(t, voteDate), uint32(1), a.operator))
	require.NoError(t, err, "the vote stays stored")
	require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
}

// A root that meets every group but states another snapshot height is the
// tally's blocked root, with wrong_snapshot_height; a root whose candidate root
// record no longer matches is blocked with candidate_root_mismatch alone, and
// the tally reports the record.
func TestTallyBlockedReasons(t *testing.T) {
	t.Run("wrong_snapshot_height", func(t *testing.T) {
		tf := newTallyFixture(t)
		a := tf.voterWith(t, 1000, 1000)
		tf.castMsg(t, votetest.Seal(votetest.New(a.agent, "network", voteDate, 1, 1, voteSnapshot+1, "R",
			votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)), voteChain, 3))
		ctx := tf.blockAt(t, firstTally)
		rec := tf.record(t, "network", voteDate, 1)
		require.False(t, rec.Approved)
		require.Len(t, rec.BlockedRoot, 32)
		require.Equal(t, []string{"wrong_snapshot_height"}, rec.BlockedReasons)
		runs := eventsFor(t, ctx, types.EventTypeDistributionTallied, voteDate)
		require.NotEmpty(t, runs)
		for _, r := range runs {
			if attr(t, r, types.AttributeKeyDistributionType) == "network" {
				require.Equal(t, "wrong_snapshot_height", attr(t, r, types.AttributeKeyBlockedReasons))
				require.Empty(t, attr(t, r, types.AttributeKeyApprovedRoot))
			}
		}
		require.Equal(t, types.StatusVoting, distributionOf(t, tf.Fixture, "network", voteDate).Status)
		require.NoError(t, tf.Keeper.CheckInvariants(tf.Ctx))
	})

	// Either half of the candidate root changed: its halves no longer give
	// its root.
	for half, change := range map[string]func(vr *types.CandidateRoot){
		"summary_root": func(vr *types.CandidateRoot) { vr.SummaryRoot = votetest.Word("another summary root") },
		"rewards_root": func(vr *types.CandidateRoot) { vr.RewardsRoot = votetest.Word("another rewards root") },
	} {
		t.Run("candidate_root_mismatch: "+half, func(t *testing.T) {
			tf := newTallyFixture(t)
			a := tf.voterWith(t, 1000, 1000)
			tf.cast(t, a, "R")
			key := collections.Join4("network", day(t, voteDate), uint32(1), rootOf(a, "R"))
			vr, err := tf.Keeper.CandidateRoots.Get(tf.Ctx, key)
			require.NoError(t, err)
			change(&vr)
			require.NoError(t, tf.Keeper.CandidateRoots.Set(tf.Ctx, key, vr))
			tf.Logs.Reset()
			ctx := tf.blockAt(t, firstTally)
			rec := tf.record(t, "network", voteDate, 1)
			require.False(t, rec.Approved, "nothing is approved")
			require.Equal(t, rootOf(a, "R"), rec.BlockedRoot)
			require.Equal(t, []string{types.TallyCandidateRootMismatch}, rec.BlockedReasons, "given alone")
			require.NotEmpty(t, eventsFor(t, ctx, types.EventTypeDistributionTallied, voteDate))
			require.Empty(t, mismatchLogs(t, tf.Fixture), "a blocked reason, in the tally's line")
			require.NotEmpty(t, blockedLogsAt(t, tf.Fixture, keeper.LogStepTally))
			d := distributionOf(t, tf.Fixture, "network", voteDate)
			require.Equal(t, types.StatusVoting, d.Status)
			require.Empty(t, d.Root)
			require.Nil(t, d.Summary)
		})
	}
}

// bystander is an account address that holds weight and does not vote.
func bystander(t *testing.T) string {
	t.Helper()
	return sdk.AccAddress(votetest.Word(t.Name() + "/eligible")[:20]).String()
}
