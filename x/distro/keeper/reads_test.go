package keeper_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// readCount is what one block read from the store: the distinct keys it
// read with a get, the distinct keys an iterator visited, and its writes.
// The store tracer records neither Has nor the opening of an iterator, so
// those are not counted: an idle block makes three Has calls (yesterday's
// snapshot, and each type's date for yesterday) whatever its state.
// DistributionsIterated counts the distribution keys an iterator visited:
// the walk reads dates with gets, so only a seek reads one this way.
type readCount struct{ Gets, Entries, DistributionsIterated, Writes int }

// Total is the distinct keys read.
func (r readCount) Total() int { return r.Gets + r.Entries }

func (r readCount) String() string {
	return fmt.Sprintf("%d keys read (%d by get, %d by iteration), %d writes", r.Total(), r.Gets, r.Entries, r.Writes)
}

// storeReads runs fn with the store traced and counts its operations.
func storeReads(t testing.TB, f *keepertest.Fixture, fn func()) readCount {
	t.Helper()
	var trace bytes.Buffer
	f.Store.SetTracer(&trace)
	fn()
	f.Store.SetTracer(nil)
	var c readCount
	got, iterated := map[string]bool{}, map[string]bool{}
	dec := json.NewDecoder(&trace)
	for dec.More() {
		var o struct {
			Operation string `json:"operation"`
			Key       []byte `json:"key"`
		}
		require.NoError(t, dec.Decode(&o))
		switch o.Operation {
		case "read":
			if !got[string(o.Key)] {
				got[string(o.Key)] = true
				c.Gets++
			}
		case "iterKey":
			if !iterated[string(o.Key)] {
				iterated[string(o.Key)] = true
				c.Entries++
				if bytes.HasPrefix(o.Key, types.DistributionsPrefix.Bytes()) {
					c.DistributionsIterated++
				}
			}
		case "iterRange", "iterValue":
		case "write", "delete":
			c.Writes++
		default:
			t.Fatalf("unexpected store operation %q", o.Operation)
		}
	}
	return c
}

// idleChain is a chain whose two types each have n dates, all VOTING and
// not due, after finalized more finalized ones. Its next block, on the same
// day, has no work.
func idleChain(t *testing.T, finalized, n int, shape func(f *keepertest.Fixture, first uint32)) (*keepertest.Fixture, time.Time) {
	t.Helper()
	today := day(t, "2027-11-10")
	start := today - uint32(finalized+n)
	f := lifecycleFrom(t, types.DateFromDay(start))
	now := types.StartOfDay(today).Add(time.Hour)
	block(t, f, 1000, now)
	first := start + uint32(finalized)
	for _, typ := range []string{"network", "staking"} {
		for d := start; d < first; d++ {
			dist := distributionOf(t, f, typ, types.DateFromDay(d))
			dist.Status = types.StatusFinalized
			dist.FinalizedHeight = 999
			setDistribution(t, f, dist)
		}
		if finalized > 0 {
			s, err := f.Keeper.DistributionTypes.Get(f.Ctx, typ)
			require.NoError(t, err)
			s.LastFinalizedDay = first - 1
			require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, typ, s))
		}
	}
	if shape != nil {
		shape(f, first)
	}
	// One block to settle, then the measured one.
	block(t, f, 1001, now.Add(5*time.Second))
	return f, now.Add(10 * time.Second)
}

// The reads of a block with no work due, at 1, 30 and 365 unfinalized
// dates per type (two types), with and without 30 finalized dates before
// them, and with the first unfinalized date stale, after finalized dates or
// none. Pruning adds no read: each type's votes are pruned to its last
// finalized date, which its state record, already read, says. Finalized
// dates cost no read: the walk starts after them, and the type-state step compares start
// days without seeking a type's first distribution. Dates after a stale one
// cost no read. VOTING dates before the first stale one are read, because
// the open walk must look past them for WAITING dates (walkTypes). Each
// type's state record is read once, and the parameters only when a date is
// due to finalize, tally or open. The counts are logged; run with -v.
func TestIdleBlockReads(t *testing.T) {
	stale := func(f *keepertest.Fixture, first uint32) {
		for _, typ := range []string{"network", "staking"} {
			d := distributionOf(t, f, typ, types.DateFromDay(first))
			d.Status = types.StatusStale
			setDistribution(t, f, d)
		}
	}
	var staleReads []int
	for _, n := range []int{1, 30, 365} {
		counts := map[string]readCount{}
		for _, c := range []struct {
			name      string
			finalized int
			shape     func(*keepertest.Fixture, uint32)
		}{
			{"voting", 0, nil},
			{"30 finalized, then voting", 30, nil},
			{"30 finalized, first unfinalized stale", 30, stale},
			{"first date stale", 0, stale},
		} {
			f, when := idleChain(t, c.finalized, n, c.shape)
			// Pruning is off, as by default, so it reads nothing here.
			require.False(t, f.Keeper.GetConfig().Pruning.Any())

			ctx := f.Ctx
			r := storeReads(t, f, func() { ctx = block(t, f, 1002, when) })
			t.Logf("%3d unfinalized dates per type, %s: %s", n, c.name, r)
			require.Zero(t, r.Writes)
			require.Empty(t, ctx.EventManager().Events())
			require.Zero(t, r.DistributionsIterated, "no seek for a type's first distribution")
			counts[c.name] = r
		}
		require.Equal(t, counts["voting"], counts["30 finalized, then voting"], "finalized dates cost no read")
		// Per type the stale date and nothing after it. Each type's state is
		// read once, by the walk of the records (the 2 by iteration), not
		// also by a get; the parameters are not read, since no date is due
		// to finalize, tally or open.
		require.Equal(t, 2, counts["30 finalized, first unfinalized stale"].Gets)
		require.Equal(t, 2, counts["30 finalized, first unfinalized stale"].Entries)
		require.Equal(t, counts["30 finalized, first unfinalized stale"], counts["first date stale"])
		// Each voting date of each type and the miss after the newest; each
		// type's state by iteration only, and no parameters.
		require.Equal(t, 2*n+2, counts["voting"].Gets)
		require.Equal(t, 2, counts["voting"].Entries)
		staleReads = append(staleReads, counts["30 finalized, first unfinalized stale"].Total())
	}
	require.Equal(t, staleReads[0], staleReads[2], "dates after a stale one cost no read")
}

// The UnfinalizedDistributions query reads only the dates after each
// type's last_finalized_day, and lists every one of them, whatever its
// status, in one flat list by type then date, each with its round's
// opening and, while APPROVED, its root. Paged by key, the
// pages join to the whole list, and count_total counts it; offset and
// reverse are refused.
func TestUnfinalizedDistributionsReadsNoFinalizedDate(t *testing.T) {
	f, _ := idleChain(t, 30, 6, nil)
	first := day(t, "2027-11-10") - 6
	d := distributionOf(t, f, "network", types.DateFromDay(first+1))
	d.Status = types.StatusApproved
	approvedRoot := bytes.Repeat([]byte{7}, 32)
	d.Root = approvedRoot
	setDistribution(t, f, d)
	d = distributionOf(t, f, "staking", types.DateFromDay(first+3))
	d.Status = types.StatusWaiting
	setDistribution(t, f, d)
	q := queryServer(f)

	var res *types.QueryUnfinalizedDistributionsResponse
	r := storeReads(t, f, func() {
		var err error
		res, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{})
		require.NoError(t, err)
	})
	require.Equal(t, 12, r.DistributionsIterated, "the 6 unfinalized dates of each type, and no finalized one")
	require.Len(t, res.Distributions, 12)
	type entry struct {
		typ  string
		date string
	}
	var all []entry
	for i, u := range res.Distributions {
		s, err := f.Keeper.DistributionTypes.Get(f.Ctx, u.DistributionType)
		require.NoError(t, err)
		require.Equal(t, types.DateFromDay(s.LastFinalizedDay+1+uint32(i%6)), u.Date)
		stored := distributionOf(t, f, u.DistributionType, u.Date)
		require.Equal(t, stored.Status, u.Status)
		require.Equal(t, stored.Round, u.Round)
		if stored.Status == types.StatusVoting {
			requireTime(t, stored.NextTallyTime, u.NextTallyTime)
		} else {
			require.Nil(t, u.NextTallyTime, "a next tally only while VOTING")
		}
		if stored.Status == types.StatusApproved {
			require.Equal(t, stored.Root, u.Root)
		} else {
			require.Empty(t, u.Root, "a root only while APPROVED")
		}
		if stored.Round > 0 {
			r := roundOf(t, f, u.DistributionType, u.Date, stored.Round)
			require.Equal(t, r.OpenedHeight, u.RoundOpenedHeight)
			requireTime(t, &r.OpenedTime, u.RoundOpenedTime)
		} else {
			require.Zero(t, u.RoundOpenedHeight)
			require.Nil(t, u.RoundOpenedTime)
		}
		all = append(all, entry{u.DistributionType, u.Date})
	}
	require.Equal(t, "network", res.Distributions[0].DistributionType)
	require.Equal(t, types.StatusApproved, res.Distributions[1].Status)
	require.Equal(t, approvedRoot, res.Distributions[1].Root, "the APPROVED date's stored root")
	for i, u := range res.Distributions {
		if i != 1 {
			require.Empty(t, u.Root, "no root on a date not APPROVED: %s %s", u.DistributionType, u.Date)
		}
	}
	require.Equal(t, "staking", res.Distributions[6].DistributionType)
	require.Equal(t, types.StatusWaiting, res.Distributions[9].Status)

	// Paged by key, for every limit, the pages join to the whole list.
	for limit := uint64(1); limit <= 13; limit++ {
		var got []entry
		var key []byte
		for pages := 0; ; pages++ {
			require.Less(t, pages, 20)
			page, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{
				Pagination: &query.PageRequest{Key: key, Limit: limit, CountTotal: key == nil}})
			require.NoError(t, err)
			if key == nil {
				require.Equal(t, uint64(12), page.Pagination.Total, "count_total")
			}
			for _, u := range page.Distributions {
				got = append(got, entry{u.DistributionType, u.Date})
			}
			if len(page.Pagination.NextKey) == 0 {
				break
			}
			key = page.Pagination.NextKey
		}
		require.Equal(t, all, got, "limit %d", limit)
	}
	one, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "staking"})
	require.NoError(t, err)
	require.Len(t, one.Distributions, 6)
	for _, u := range one.Distributions {
		require.Equal(t, "staking", u.DistributionType)
	}
	_, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "unknown"})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)

	for name, p := range map[string]*query.PageRequest{
		"offset":    {Offset: 1},
		"reverse":   {Reverse: true},
		"bad key":   {Key: []byte{0xff}},
		"other key": {Key: one.Pagination.NextKey},
	} {
		if name == "other key" {
			page, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network",
				Pagination: &query.PageRequest{Limit: 1}})
			require.NoError(t, err)
			_, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{DistributionType: "staking",
				Pagination: &query.PageRequest{Key: page.Pagination.NextKey}})
			require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, name)
			continue
		}
		_, err := q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{Pagination: p})
		require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, name)
	}
	_, err = q.UnfinalizedDistributions(f.Ctx, &types.QueryUnfinalizedDistributionsRequest{Pagination: &query.PageRequest{Limit: 1001}})
	require.ErrorIs(t, err, types.ErrPageTooLarge, "above the node's largest page")
}
