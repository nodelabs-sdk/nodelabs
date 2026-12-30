package keeper_test

import (
	"encoding/hex"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// statusEvents are the seven events that change a distribution's status.
var statusEvents = []string{
	types.EventTypeDistributionCreated, types.EventTypeDistributionOpened, types.EventTypeDistributionApproved,
	types.EventTypeDistributionFinalized, types.EventTypeDistributionClosed, types.EventTypeDistributionMarkedStale,
	types.EventTypeDistributionReset,
}

// eventWatch follows a chain's events block by block: what each event's
// fields say against what the store holds at the end of its block.
type eventWatch struct {
	lc   *liveChain
	seen map[string]int
	// tallies are the tally and root tallies of each approving tally, as
	// stored in its block, to compare with the store later.
	tallies map[roundKey]approvedTally
}

type roundKey struct {
	typ        string
	day, round uint32
}

type approvedTally struct {
	tally types.Tally
	roots []types.RootTally
}

// check checks ctx's events against the store at ctx:
//   - status, in each of the seven events, is the distribution's stored
//     status, under its full name: for a distribution with several in the
//     block, the last one's;
//   - each distribution_tallied's approved, approved_root and blocked_root
//     are the stored Tally of its round, written at the event's height;
//     approved_root is empty unless the round is approved;
//   - its next_tally_time is empty when the tally approves, else the
//     stored next tally time;
//   - distribution_approved's root is the tally's approved_root, and its
//     roots, count, total and end are the stored distribution's.
func (w *eventWatch) check(t *testing.T, ctx sdk.Context) {
	t.Helper()
	require.NoError(t, checkEventFields(ctx.EventManager().Events()))
	// Keyed by type and date: a collections key holds pointers.
	type dist struct {
		typ string
		day uint32
	}
	last := map[dist]string{}
	approvedRoots := map[dist]string{}
	for _, e := range ctx.EventManager().Events() {
		w.seen[e.Type]++
		typ, ok := e.GetAttribute(types.AttributeKeyDistributionType)
		if !ok {
			continue
		}
		date, ok := e.GetAttribute(types.AttributeKeyDate)
		if !ok {
			continue
		}
		key := dist{typ.Value, day(t, date.Value)}
		if status, ok := e.GetAttribute(types.AttributeKeyStatus); ok {
			last[key] = status.Value
		}
		switch e.Type {
		case types.EventTypeDistributionTallied:
			round, err := strconv.ParseUint(attr(t, e, types.AttributeKeyRound), 10, 32)
			require.NoError(t, err)
			tk := roundKey{key.typ, key.day, uint32(round)}
			tally, err := w.lc.Keeper.Tallies.Get(ctx, collections.Join3(tk.typ, tk.day, tk.round))
			require.NoError(t, err)
			require.Equal(t, ctx.BlockHeight(), tally.Height, "the tally the event reports is the one stored in its block")
			require.Equal(t, strconv.FormatBool(tally.Approved), attr(t, e, types.AttributeKeyApproved))
			require.Equal(t, hex.EncodeToString(tally.ApprovedRoot), attr(t, e, types.AttributeKeyApprovedRoot))
			require.Equal(t, hex.EncodeToString(tally.BlockedRoot), attr(t, e, types.AttributeKeyBlockedRoot))
			d, err := w.lc.Keeper.Distributions.Get(ctx, collections.Join(key.typ, key.day))
			require.NoError(t, err)
			if tally.Approved {
				require.Empty(t, attr(t, e, types.AttributeKeyNextTallyTime), "no next tally once approved")
			} else {
				require.NotNil(t, d.NextTallyTime)
				require.Equal(t, d.NextTallyTime.UTC().Format(time.RFC3339Nano), attr(t, e, types.AttributeKeyNextTallyTime))
			}
			if tally.Approved {
				require.NotEmpty(t, attr(t, e, types.AttributeKeyApprovedRoot))
				approvedRoots[key] = attr(t, e, types.AttributeKeyApprovedRoot)
				w.tallies[tk] = approvedTally{tally, rootTalliesOf(t, ctx, w.lc.Fixture, key.typ, date.Value, uint32(round))}
			} else {
				require.Empty(t, attr(t, e, types.AttributeKeyApprovedRoot), "no approved root unless approved")
			}
		case types.EventTypeDistributionApproved:
			require.Equal(t, approvedRoots[key], attr(t, e, types.AttributeKeyRoot))
			// The three roots, count, total and end are the stored
			// distribution's, each from its own field.
			d, err := w.lc.Keeper.Distributions.Get(ctx, collections.Join(key.typ, key.day))
			require.NoError(t, err)
			requireDistinctRoots(t, d)
			requireValues(t, e, "root", hex.EncodeToString(d.Root), "summary_root", hex.EncodeToString(d.SummaryRoot),
				"rewards_root", hex.EncodeToString(d.RewardsRoot), "reward_count", strconv.FormatUint(d.Summary.RewardCount, 10),
				"reward_total", d.Summary.RewardTotal.String()+d.Summary.RewardDenom,
				"challenge_period_end_time", d.ChallengePeriodEndTime.UTC().Format(time.RFC3339Nano))
		}
	}
	for key, status := range last {
		d, err := w.lc.Keeper.Distributions.Get(ctx, collections.Join(key.typ, key.day))
		require.NoError(t, err)
		require.Equal(t, d.Status.String(), status, "%s %s", key.typ, types.DateFromDay(key.day))
	}
}

// Over a whole life, from creation to closing, with a challenge upheld and
// a reset on the way: every one of the seven status events carries the
// distribution's stored status, every tally event the stored tally of its
// block, and the tally and root tallies of an approved round are as they
// were when it was approved.
func TestEventStatusAndTallyMatchTheStore(t *testing.T) {
	alice := sample.AccAddress()
	lc := newLiveChainWith(t, "2026-11-14", 1, lifecycleTypes(t, "2026-11-14"))
	tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", "2026-11-14", fill(2, alice, "network.node.lite", 5))
	lc.trees["2026-11-14"] = tr
	w := &eventWatch{lc: lc, seen: map[string]int{}, tallies: map[roundKey]approvedTally{}}
	each := func(ctx sdk.Context) { w.check(t, ctx) }

	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-20T00:00:00Z"), time.Hour, each)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-15").Status)

	// A challenge upheld makes 2026-11-15 stale; a reset sends it back.
	ctx := lc.tx(t, "2026-11-20T00:30:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-15"))
	w.check(t, ctx)
	require.Equal(t, types.StatusStale, lc.dist(t, "2026-11-15").Status)
	ctx = lc.tx(t, "2026-11-20T00:40:00Z")
	require.NoError(t, lc.reset(ctx, "2026-11-15"))
	w.check(t, ctx)

	lc.run(t, at(t, "2026-11-20T01:00:02Z"), at(t, "2026-11-21T02:00:00Z"), time.Hour, each)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)

	// The last claim closes the date at the end of its block.
	ctx = lc.tx(t, "2026-11-21T10:00:00Z")
	_, err := lc.ms.Claim(ctx, tr.claim(alice, 0, 1))
	require.NoError(t, err)
	require.NoError(t, lc.Keeper.EndBlock(ctx))
	w.check(t, ctx)
	require.Equal(t, types.StatusClosed, lc.dist(t, "2026-11-14").Status)

	for _, e := range statusEvents {
		require.Positive(t, w.seen[e], "%s not emitted", e)
	}
	require.Positive(t, w.seen[types.EventTypeDistributionTallied])
	require.NotEmpty(t, w.tallies)
	for tk, at := range w.tallies {
		tally, err := lc.Keeper.Tallies.Get(lc.Ctx, collections.Join3(tk.typ, tk.day, tk.round))
		require.NoError(t, err)
		require.Equal(t, at.tally, tally, "an approved round's tally is kept as it was")
		require.Equal(t, at.roots, rootTalliesOf(t, lc.Ctx, lc.Fixture, tk.typ, types.DateFromDay(tk.day), tk.round))
	}
}

// requireDistinctRoots checks that d's root, summary root and rewards root
// differ, so that an event giving one in another's place is caught.
func requireDistinctRoots(t *testing.T, d types.Distribution) {
	t.Helper()
	require.Len(t, d.Root, 32)
	require.NotEqual(t, d.Root, d.SummaryRoot)
	require.NotEqual(t, d.Root, d.RewardsRoot)
	require.NotEqual(t, d.SummaryRoot, d.RewardsRoot)
}
