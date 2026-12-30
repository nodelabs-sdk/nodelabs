package keeper_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/codec"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// storeOp is one traced store operation: read, write, delete, iterKey or
// iterValue, with its key in the module's store.
type storeOp struct {
	op  string
	key []byte
}

// tracedOps traces every store operation fn makes.
func tracedOps(t testing.TB, f *keepertest.Fixture, fn func()) []storeOp {
	t.Helper()
	var trace bytes.Buffer
	f.Store.SetTracer(&trace)
	fn()
	f.Store.SetTracer(nil)
	var out []storeOp
	dec := json.NewDecoder(&trace)
	for dec.More() {
		var o struct {
			Operation string `json:"operation"`
			Key       []byte `json:"key"`
		}
		require.NoError(t, dec.Decode(&o))
		out = append(out, storeOp{o.Operation, o.Key})
	}
	return out
}

// distributionKeysTouched decodes the Distributions keys among ops: every
// distribution read, by Get or by iteration.
func distributionKeysTouched(t testing.TB, f *keepertest.Fixture, ops []storeOp) []collections.Pair[string, uint32] {
	t.Helper()
	var out []collections.Pair[string, uint32]
	p := types.DistributionsPrefix.Bytes()
	for _, o := range ops {
		if len(o.key) == 0 || !bytes.HasPrefix(o.key, p) {
			continue
		}
		_, k, err := f.Keeper.Distributions.KeyCodec().Decode(o.key[len(p):])
		require.NoError(t, err)
		out = append(out, k)
	}
	return out
}

// distroDays is a chain whose network and staking types have recorded
// 2026-11-14 to 11-21, eight dates each, all VOTING but network's Nov 16 and
// staking's Nov 18, APPROVED; network is paused from Nov 18.
func distroDays(t *testing.T) *keepertest.Fixture {
	t.Helper()
	f := lifecycle(t)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	for i := int64(0); i < 8; i++ {
		block(t, f, 11+i, at(t, "2026-11-15T00:00:01Z").Add(time.Duration(i)*24*time.Hour))
	}
	for _, td := range []struct{ typ, date string }{{"network", "2026-11-16"}, {"staking", "2026-11-18"}} {
		d := distributionOf(t, f, td.typ, td.date)
		d.Status = types.StatusApproved
		setDistribution(t, f, d)
	}
	s, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.NoError(t, err)
	s.Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-18"), UpdatedHeight: 15, UpdatedTime: at(t, "2026-11-19T08:00:00Z"),
		UpdatedBy: sample.AccAddress()}
	require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, "network", s))
	return f
}

type typeDay struct {
	typ  string
	date string
}

func keysOf(t testing.TB, ds []types.DistributionView) []typeDay {
	t.Helper()
	out := []typeDay{}
	for _, d := range ds {
		out = append(out, typeDay{d.DistributionType, d.Date})
	}
	return out
}

func span(typ, from string, n int) []typeDay {
	d, _ := types.DayFromDate(from)
	out := make([]typeDay, n)
	for i := range out {
		out[i] = typeDay{typ, types.DateFromDay(d + uint32(i))}
	}
	return out
}

// Each entry is flat: every record field, as the single Distribution query
// gives the record, and paused, worked out from the type's pause as that
// query does: a pause from Nov 18 leaves Nov 17 unpaused and pauses Nov 18 on.
func TestDistributionsEntriesFlatAndPaused(t *testing.T) {
	f := distroDays(t)
	// Every field of one record set, so the entry is checked field by field.
	full := distributionOf(t, f, "network", "2026-11-17")
	full.Round = 2
	full.NextTallyTime = types.TimeRef(at(t, "2026-11-19T00:00:00Z"))
	full.SummaryRoot = bytes.Repeat([]byte{1}, 32)
	full.RewardsRoot = bytes.Repeat([]byte{2}, 32)
	full.Root = bytes.Repeat([]byte{3}, 32)
	full.Summary = &types.DistributionSummary{TreeFormat: 1, RewardCount: 10, RewardDenom: "atsc", RewardTotal: math.NewInt(1000),
		RewardTypeTotals: []types.RewardTypeTotal{{RewardType: "network.node.lite", Amount: math.NewInt(1000)}},
		Algorithm:        1, SnapshotHeight: 12, SummaryLeafCount: 1}
	full.ChallengePeriodEndTime = types.TimeRef(at(t, "2026-11-20T00:00:00Z"))
	full.FinalizedHeight = 30
	full.FinalizedTime = types.TimeRef(at(t, "2026-11-21T00:00:00Z"))
	full.ClosedHeight = 31
	full.ClosedTime = types.TimeRef(at(t, "2026-11-21T00:01:00Z"))
	full.Status = types.StatusClosed
	full.FinalizationBlocked = true
	full.OpenChallengeCount = 2
	v := reflect.ValueOf(full)
	for i := 0; i < v.NumField(); i++ {
		require.False(t, v.Field(i).IsZero(), "field %s is set", v.Type().Field(i).Name)
	}
	setDistribution(t, f, full)
	require.NoError(t, f.Keeper.DistributionClaims.Set(f.Ctx, collections.Join("network", full.Day),
		types.DistributionClaims{DistributionType: "network", Day: full.Day, ClaimedRewardCount: 3, ClaimedRewardTotal: math.NewInt(300)}))

	q := queryServer(f)
	res, err := q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: "network"})
	require.NoError(t, err)
	require.Equal(t, span("network", "2026-11-14", 8), keysOf(t, res.Distributions))
	for _, e := range res.Distributions {
		date := e.Date
		single, err := q.Distribution(f.Ctx, &types.QueryDistributionRequest{DistributionType: "network", Date: date})
		require.NoError(t, err)
		// The single query gives the same entry, built by the same code.
		require.Equal(t, single.Distribution, e, date)
		require.Equal(t, date >= "2026-11-18", e.Paused, date)
		// The claimed figures are the claims record's (D-222).
		if date == "2026-11-17" {
			require.Equal(t, uint64(3), e.ClaimedRewardCount)
			require.Equal(t, "300", e.ClaimedRewardTotal.String())
		}
		// Every field of the record, with its date as text.
		record := distributionOf(t, f, "network", date)
		require.Equal(t, types.NewDistributionView(record, e.Paused, e.ClaimedRewardCount, e.ClaimedRewardTotal), e, date)
		if date == "2026-11-17" {
			require.Equal(t, full.ChallengePeriodEndTime, e.ChallengePeriodEndTime)
			require.Equal(t, full.Root, e.Root)
			require.Equal(t, full.OpenChallengeCount, e.OpenChallengeCount)
		}
	}
	// One list mixes paused and unpaused dates, staking's unpaused.
	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{FromDate: "2026-11-17", ToDate: "2026-11-18"})
	require.NoError(t, err)
	var paused []bool
	for _, e := range res.Distributions {
		paused = append(paused, e.Paused)
	}
	require.Equal(t, []bool{false, true, false, false}, paused)
}

// A range that starts after the types' first date returns exactly the
// dates in range, for one type and for every type, in (type, day) order;
// dates before from_day and after to_day are never read, for any type.
func TestDistributionsRangeReadsOnlyTheRange(t *testing.T) {
	f := distroDays(t)
	q := queryServer(f)
	list := func(req *types.QueryDistributionsRequest) []typeDay {
		res, err := q.Distributions(f.Ctx, req)
		require.NoError(t, err)
		return keysOf(t, res.Distributions)
	}
	require.Equal(t, span("network", "2026-11-17", 5), list(&types.QueryDistributionsRequest{DistributionType: "network", FromDate: "2026-11-17"}))
	require.Equal(t, append(span("network", "2026-11-17", 5), span("staking", "2026-11-17", 5)...),
		list(&types.QueryDistributionsRequest{FromDate: "2026-11-17"}))
	require.Equal(t, append(span("network", "2026-11-17", 3), span("staking", "2026-11-17", 3)...),
		list(&types.QueryDistributionsRequest{FromDate: "2026-11-17", ToDate: "2026-11-19"}))
	require.Equal(t, span("staking", "2026-11-14", 2), list(&types.QueryDistributionsRequest{DistributionType: "staking", ToDate: "2026-11-15"}))
	_, err := q.Distributions(f.Ctx, &types.QueryDistributionsRequest{FromDate: "2026-11-19", ToDate: "2026-11-18"})
	require.ErrorIs(t, err, types.ErrInvalidDate, "to_date before from_date")
	_, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: "network", FromDate: "2026-11-19", ToDate: "2026-11-18"})
	require.ErrorIs(t, err, types.ErrInvalidDate, "to_date before from_date, with a type named")
	_, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: "nosuch"})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)

	for _, c := range []struct {
		req      *types.QueryDistributionsRequest
		from, to string
		n        int
	}{
		{&types.QueryDistributionsRequest{FromDate: "2026-11-17", ToDate: "2026-11-19"}, "2026-11-17", "2026-11-19", 6},
		{&types.QueryDistributionsRequest{FromDate: "2026-11-20"}, "2026-11-20", "2026-11-21", 4},
		{&types.QueryDistributionsRequest{DistributionType: "staking", FromDate: "2026-11-21"}, "2026-11-21", "2026-11-21", 1},
		{&types.QueryDistributionsRequest{ToDate: "2026-11-14"}, "2026-11-14", "2026-11-14", 2},
	} {
		var err error
		touched := distributionKeysTouched(t, f, tracedOps(t, f, func() { _, err = q.Distributions(f.Ctx, c.req) }))
		require.NoError(t, err)
		seen := map[typeDay]bool{}
		for _, k := range touched {
			date := types.DateFromDay(k.K2())
			require.True(t, date >= c.from && date <= c.to, "%v read %s %s", c.req, k.K1(), date)
			seen[typeDay{k.K1(), date}] = true
		}
		require.Len(t, seen, c.n, "%v", c.req)
	}
}

// Paging through a range of both types, forward and in reverse, with every
// limit, returns every entry once and in order; a page key continues across
// the boundary between the types; count_total counts the whole range;
// offset skips selected entries.
func TestDistributionsRangePaging(t *testing.T) {
	f := distroDays(t)
	q := queryServer(f)
	want := append(span("network", "2026-11-16", 6), span("staking", "2026-11-16", 6)...)
	for _, reverse := range []bool{false, true} {
		w := want
		if reverse {
			w = make([]typeDay, len(want))
			for i := range want {
				w[i] = want[len(want)-1-i]
			}
		}
		for limit := uint64(1); limit <= 13; limit++ {
			var got []typeDay
			var key []byte
			for page := 0; ; page++ {
				require.Less(t, page, 20)
				res, err := q.Distributions(f.Ctx, &types.QueryDistributionsRequest{FromDate: "2026-11-16",
					Pagination: &query.PageRequest{Key: key, Limit: limit, CountTotal: true, Reverse: reverse}})
				require.NoError(t, err)
				require.LessOrEqual(t, uint64(len(res.Distributions)), limit)
				if page == 0 {
					require.Equal(t, uint64(12), res.Pagination.Total, "limit %d", limit)
				} else {
					require.Zero(t, res.Pagination.Total, "no total after a key, as the SDK's pagination")
				}
				got = append(got, keysOf(t, res.Distributions)...)
				if len(res.Pagination.NextKey) == 0 {
					break
				}
				key = res.Pagination.NextKey
			}
			require.Equal(t, w, got, "limit %d reverse %v", limit, reverse)
		}
		res, err := q.Distributions(f.Ctx, &types.QueryDistributionsRequest{FromDate: "2026-11-16",
			Pagination: &query.PageRequest{Offset: 5, Limit: 3, CountTotal: true, Reverse: reverse}})
		require.NoError(t, err)
		require.Equal(t, w[5:8], keysOf(t, res.Distributions))
		require.Equal(t, uint64(12), res.Pagination.Total)
	}
	// With no limit, the default page, uncounted unless count_total is set.
	res, err := q.Distributions(f.Ctx, &types.QueryDistributionsRequest{FromDate: "2026-11-16"})
	require.NoError(t, err)
	require.Equal(t, want, keysOf(t, res.Distributions))
	require.Zero(t, res.Pagination.Total, "not counted unless asked")
	require.Empty(t, res.Pagination.NextKey)
	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{FromDate: "2026-11-16", Pagination: &query.PageRequest{CountTotal: true}})
	require.NoError(t, err)
	require.Equal(t, uint64(12), res.Pagination.Total)
	// One type: a key from it pages on within it.
	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: "staking", FromDate: "2026-11-19",
		Pagination: &query.PageRequest{Limit: 2}})
	require.NoError(t, err)
	require.Equal(t, span("staking", "2026-11-19", 2), keysOf(t, res.Distributions))
	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: "staking", FromDate: "2026-11-19",
		Pagination: &query.PageRequest{Limit: 2, Key: res.Pagination.NextKey}})
	require.NoError(t, err)
	require.Equal(t, span("staking", "2026-11-21", 1), keysOf(t, res.Distributions))
	require.Empty(t, res.Pagination.NextKey)

	// Refused: offset with a key, a malformed key, a key of another type.
	netKey := func() []byte {
		k := collections.Join("network", day(t, "2026-11-17"))
		buf := make([]byte, f.Keeper.Distributions.KeyCodec().Size(k))
		_, err := f.Keeper.Distributions.KeyCodec().Encode(buf, k)
		require.NoError(t, err)
		return buf
	}()
	for _, req := range []*types.QueryDistributionsRequest{
		{Pagination: &query.PageRequest{Key: netKey, Offset: 1}},
		{Pagination: &query.PageRequest{Key: []byte{0xff}}},
		{DistributionType: "staking", Pagination: &query.PageRequest{Key: netKey}},
	} {
		_, err := q.Distributions(f.Ctx, req)
		require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	}
	// Refused: a real next key with one extra byte after it, with and
	// without a type named.
	for _, typ := range []string{"", "staking"} {
		res, err := q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: typ, FromDate: "2026-11-16",
			Pagination: &query.PageRequest{Limit: 2}})
		require.NoError(t, err)
		require.NotEmpty(t, res.Pagination.NextKey)
		long := append(append([]byte{}, res.Pagination.NextKey...), 0x00)
		_, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: typ, FromDate: "2026-11-16",
			Pagination: &query.PageRequest{Limit: 2, Key: long}})
		require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "type %q", typ)
	}
	// A key before from_day starts at from_day.
	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{FromDate: "2026-11-20", Pagination: &query.PageRequest{Key: netKey, Limit: 3}})
	require.NoError(t, err)
	require.Equal(t, append(span("network", "2026-11-20", 2), typeDay{"staking", "2026-11-20"}), keysOf(t, res.Distributions))
}

// The status filter works inside a range, and a page with it ends at the
// next distribution it selects.
func TestDistributionsStatusInRange(t *testing.T) {
	f := distroDays(t)
	q := queryServer(f)
	res, err := q.Distributions(f.Ctx, &types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusApproved}, FromDate: "2026-11-16",
		Pagination: &query.PageRequest{CountTotal: true}})
	require.NoError(t, err)
	require.Equal(t, []typeDay{{"network", "2026-11-16"}, {"staking", "2026-11-18"}}, keysOf(t, res.Distributions))
	require.Equal(t, uint64(2), res.Pagination.Total)
	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusApproved}, FromDate: "2026-11-17"})
	require.NoError(t, err)
	require.Equal(t, []typeDay{{"staking", "2026-11-18"}}, keysOf(t, res.Distributions))
	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusApproved}, ToDate: "2026-11-17"})
	require.NoError(t, err)
	require.Equal(t, []typeDay{{"network", "2026-11-16"}}, keysOf(t, res.Distributions))
	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusVoting}, DistributionType: "staking",
		FromDate: "2026-11-17", ToDate: "2026-11-19"})
	require.NoError(t, err)
	require.Equal(t, []typeDay{{"staking", "2026-11-17"}, {"staking", "2026-11-19"}}, keysOf(t, res.Distributions))

	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusApproved},
		Pagination: &query.PageRequest{Limit: 1, CountTotal: true}})
	require.NoError(t, err)
	require.Equal(t, []typeDay{{"network", "2026-11-16"}}, keysOf(t, res.Distributions))
	require.Equal(t, uint64(2), res.Pagination.Total)
	_, next, err := f.Keeper.Distributions.KeyCodec().Decode(res.Pagination.NextKey)
	require.NoError(t, err)
	require.Equal(t, collections.Join("staking", day(t, "2026-11-18")), next, "the next key is the next selected distribution")
	res, err = q.Distributions(f.Ctx, &types.QueryDistributionsRequest{Status: []types.DistributionStatus{types.StatusApproved},
		Pagination: &query.PageRequest{Limit: 1, Key: res.Pagination.NextKey}})
	require.NoError(t, err)
	require.Equal(t, []typeDay{{"staking", "2026-11-18"}}, keysOf(t, res.Distributions))
	require.Empty(t, res.Pagination.NextKey)
}

// DistributionType and DistributionTypes give each type flat: its id, its
// last finalized date and its pause, null when it is not paused, with its
// dates as text. A type the module has not started has the day before its
// first date. The list is distribution_types in JSON.
func TestDistributionTypeEntries(t *testing.T) {
	// Not started: no state record yet.
	fresh := typedFixture(t, "2026-11-20")
	_, err := fresh.Keeper.DistributionTypes.Get(fresh.Ctx, "network")
	require.ErrorIs(t, err, collections.ErrNotFound)
	dt, err := queryServer(fresh).DistributionType(fresh.Ctx, &types.QueryDistributionTypeRequest{Id: "network"})
	require.NoError(t, err)
	require.Equal(t, types.DistributionTypeView{Id: "network", LastFinalizedDate: "2026-11-19"}, dt.DistributionType)

	f := distroDays(t)
	// Started: staking has finalized Nov 15.
	s, err := f.Keeper.DistributionTypes.Get(f.Ctx, "staking")
	require.NoError(t, err)
	s.LastFinalizedDay = day(t, "2026-11-15")
	require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, "staking", s))
	q := queryServer(f)
	dt, err = q.DistributionType(f.Ctx, &types.QueryDistributionTypeRequest{Id: "staking"})
	require.NoError(t, err)
	require.Equal(t, types.DistributionTypeView{Id: "staking", LastFinalizedDate: "2026-11-15"}, dt.DistributionType)
	// Paused: every pause field.
	ns, err := f.Keeper.DistributionTypes.Get(f.Ctx, "network")
	require.NoError(t, err)
	dt, err = q.DistributionType(f.Ctx, &types.QueryDistributionTypeRequest{Id: "network"})
	require.NoError(t, err)
	from := "2026-11-18"
	require.Equal(t, types.DistributionTypeView{Id: "network", LastFinalizedDate: "2026-11-13", Pause: &types.DistributionTypePauseView{
		FromDate: &from, UpdatedHeight: 15, UpdatedTime: at(t, "2026-11-19T08:00:00Z"),
		UpdatedBy: ns.Pause.UpdatedBy,
	}}, dt.DistributionType)
	// Unknown: the same error and status as before.
	_, err = q.DistributionType(f.Ctx, &types.QueryDistributionTypeRequest{Id: "nosuch"})
	requireRegistered(t, err, types.ErrUnknownDistributionType)
	require.Equal(t, codes.NotFound, status.Code(err))

	dts, err := q.DistributionTypes(f.Ctx, &types.QueryDistributionTypesRequest{})
	require.NoError(t, err)
	require.Len(t, dts.DistributionTypes, 2)
	require.Equal(t, dt.DistributionType, dts.DistributionTypes[0])
	require.Equal(t, types.DistributionTypeView{Id: "staking", LastFinalizedDate: "2026-11-15"}, dts.DistributionTypes[1])

	bz, err := codec.ProtoMarshalJSON(dts, nil)
	require.NoError(t, err)
	var j map[string][]map[string]any
	require.NoError(t, json.Unmarshal(bz, &j))
	require.Len(t, j, 1)
	list, ok := j["distribution_types"]
	require.True(t, ok, string(bz))
	require.Len(t, list, 2)
	for _, e := range list {
		require.Len(t, e, 3, "id, last_finalized_date and pause only: %v", e)
		for _, k := range []string{"id", "last_finalized_date", "pause"} {
			require.Contains(t, e, k)
		}
	}
	require.Equal(t, "2026-11-18", list[0]["pause"].(map[string]any)["from_date"])
	require.Nil(t, list[1]["pause"], "null when the type is not paused")
	bz, err = codec.ProtoMarshalJSON(dt, nil)
	require.NoError(t, err)
	require.Contains(t, string(bz), `"distribution_type":{"id":"network"`)

	// A pause of every date, from day 0, has a null from_date.
	ns.Pause.FromDay = 0
	require.NoError(t, f.Keeper.DistributionTypes.Set(f.Ctx, "network", ns))
	dt, err = q.DistributionType(f.Ctx, &types.QueryDistributionTypeRequest{Id: "network"})
	require.NoError(t, err)
	require.Nil(t, dt.DistributionType.Pause.FromDate)
	bz, err = codec.ProtoMarshalJSON(dt, nil)
	require.NoError(t, err)
	require.Contains(t, string(bz), `"from_date":null`)
}
