package keeper_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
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
			s, err := f.Keeper.DistributionTypeStates.Get(f.Ctx, typ)
			require.NoError(t, err)
			s.LastFinalizedDay = first - 1
			require.NoError(t, f.Keeper.DistributionTypeStates.Set(f.Ctx, typ, s))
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
// the open walk must look past them for WAITING dates (walkTypes). The
// counts are logged; run with -v.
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
			// The settling block pruned up to the last finalized date, so
			// pruning reads nothing here.
			for _, typ := range []string{"network", "staking"} {
				s, err := f.Keeper.DistributionTypeStates.Get(f.Ctx, typ)
				require.NoError(t, err)
				require.Equal(t, s.LastFinalizedDay, s.VotesPrunedDay)
			}
			ctx := f.Ctx
			r := storeReads(t, f, func() { ctx = block(t, f, 1002, when) })
			t.Logf("%3d unfinalized dates per type, %s: %s", n, c.name, r)
			require.Zero(t, r.Writes)
			require.Empty(t, ctx.EventManager().Events())
			require.Zero(t, r.DistributionsIterated, "no seek for a type's first distribution")
			counts[c.name] = r
		}
		require.Equal(t, counts["voting"], counts["30 finalized, then voting"], "finalized dates cost no read")
		// Each type's state, the parameters, and per type the stale date and
		// nothing after it.
		require.Equal(t, 2+1+2, counts["30 finalized, first unfinalized stale"].Gets)
		require.Equal(t, counts["30 finalized, first unfinalized stale"], counts["first date stale"])
		// Each voting date of each type, the miss after the newest, the
		// parameters and each type's state.
		require.Equal(t, 2*n+2+1+2, counts["voting"].Gets)
		staleReads = append(staleReads, counts["30 finalized, first unfinalized stale"].Total())
	}
	require.Equal(t, staleReads[0], staleReads[2], "dates after a stale one cost no read")
}

// The VotingDistributions query reads only the dates after each type's
// last_finalized_day: a finalized or closed date is never VOTING. Its
// answers are those of the filtered scan of every date it replaced, for any
// page request: results, next_key, total and errors, by offset and by key,
// in both directions, for one type, for all and for an unknown one. The
// SDK's offset counts store entries, not results, and the query keeps that.
func TestVotingDistributionsReadsNoFinalizedDate(t *testing.T) {
	f, _ := idleChain(t, 30, 6, nil)
	first := day(t, "2027-11-10") - 6
	// Unfinalized dates that are not VOTING, so the filter matters.
	d := distributionOf(t, f, "network", types.DateFromDay(first+1))
	d.Status = types.StatusApproved
	setDistribution(t, f, d)
	d = distributionOf(t, f, "staking", types.DateFromDay(first+3))
	d.Status = types.StatusWaiting
	setDistribution(t, f, d)
	q := queryServer(f)

	var res *types.QueryVotingDistributionsResponse
	r := storeReads(t, f, func() {
		var err error
		res, err = q.VotingDistributions(f.Ctx, &types.QueryVotingDistributionsRequest{})
		require.NoError(t, err)
	})
	require.Len(t, res.Distributions, 10)
	require.Equal(t, 12, r.DistributionsIterated, "the 6 unfinalized dates of each type, and no finalized one")
	full := storeReads(t, f, func() {
		_, _, err := keeper.VotingByFullScanForTest(f.Ctx, q, "", nil)
		require.NoError(t, err)
	})
	require.Equal(t, 72, full.DistributionsIterated, "the scan it replaced read every date")
	r = storeReads(t, f, func() {
		_, err := q.VotingDistributions(f.Ctx, &types.QueryVotingDistributionsRequest{DistributionType: "staking",
			Pagination: &query.PageRequest{Offset: 31, Limit: 2, CountTotal: true}})
		require.NoError(t, err)
	})
	require.Equal(t, 6, r.DistributionsIterated, "an offset past the finalized dates reads only the unfinalized ones")

	clone := func(p *query.PageRequest) *query.PageRequest {
		if p == nil {
			return nil
		}
		c := *p
		c.Key = append([]byte(nil), p.Key...)
		return &c
	}
	compare := func(typ string, p *query.PageRequest) *query.PageResponse {
		t.Helper()
		want, wantPage, wantErr := keeper.VotingByFullScanForTest(f.Ctx, q, typ, clone(p))
		got, err := q.VotingDistributions(f.Ctx, &types.QueryVotingDistributionsRequest{DistributionType: typ, Pagination: clone(p)})
		if wantErr != nil {
			require.EqualError(t, err, wantErr.Error(), "%q %+v", typ, p)
			return nil
		}
		require.NoError(t, err, "%q %+v", typ, p)
		gotDs := make([]types.Distribution, 0, len(got.Distributions))
		for _, vd := range got.Distributions {
			gotDs = append(gotDs, vd.Distribution)
		}
		require.Equal(t, len(want), len(gotDs), "%q %+v", typ, p)
		for i := range want {
			require.Equal(t, want[i], gotDs[i], "%q %+v", typ, p)
		}
		require.Equal(t, wantPage == nil, got.Pagination == nil, "%q %+v", typ, p)
		if wantPage != nil {
			require.True(t, bytes.Equal(wantPage.NextKey, got.Pagination.NextKey), "%q %+v: next_key %x, want %x", typ, p, got.Pagination.NextKey, wantPage.NextKey)
			require.Equal(t, wantPage.Total, got.Pagination.Total, "%q %+v", typ, p)
		}
		return wantPage
	}
	typesToTry := []string{"", "network", "staking", "unknown"}
	for _, typ := range typesToTry {
		compare(typ, nil)
		compare(typ, &query.PageRequest{Offset: 1, Key: []byte{1}})
		for _, reverse := range []bool{false, true} {
			for _, countTotal := range []bool{false, true} {
				for _, limit := range []uint64{0, 1, 2, 3, 4, 5, 6, 9, 10, 11, 100} {
					for _, offset := range []uint64{0, 1, 2, 5, 6, 29, 30, 31, 35, 36, 37, 40, 66, 71, 72, 73, 100} {
						compare(typ, &query.PageRequest{Offset: offset, Limit: limit, CountTotal: countTotal, Reverse: reverse})
					}
					// By key, following next_key to the end.
					p := &query.PageRequest{Limit: limit, Reverse: reverse, CountTotal: countTotal}
					for i := 0; i < 100; i++ {
						page := compare(typ, p)
						if page == nil || len(page.NextKey) == 0 {
							break
						}
						p = &query.PageRequest{Key: page.NextKey, Limit: limit, Reverse: reverse, CountTotal: countTotal}
					}
				}
			}
		}
	}
}
