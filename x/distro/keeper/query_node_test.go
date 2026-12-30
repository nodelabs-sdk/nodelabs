package keeper_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"

	"cosmossdk.io/collections"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	distrov2 "github.com/nodelabs-sdk/nodelabs/api/distro/v2"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// allOn is every query on, with the default largest page.
var allOn = keepertest.AllQueriesOn(types.DefaultMaxPageSize)

// onQuerier is the query service of a node with every query on, over f's
// state.
func onQuerier(f *keepertest.Fixture) keeper.Querier {
	return keeper.NewQuerier(f.KeeperWith(allOn))
}

// supportOf is ChallengeSupport for a challenge, on a node that answers it.
func supportOf(t testing.TB, f *keepertest.Fixture, ctx sdk.Context, id uint64) *types.QueryChallengeSupportResponse {
	t.Helper()
	res, err := onQuerier(f).ChallengeSupport(ctx, &types.QueryChallengeSupportRequest{ChallengeId: id})
	require.NoError(t, err)
	return res
}

// countingMeter counts the store reads made through it: each read, by key
// or by iterator, consumes gas.
type countingMeter struct {
	storetypes.GasMeter
	reads *int
}

func (m countingMeter) ConsumeGas(amount storetypes.Gas, descriptor string) {
	*m.reads++
	m.GasMeter.ConsumeGas(amount, descriptor)
}

// counted is ctx with a gas meter that counts reads into reads.
func counted(ctx sdk.Context, reads *int) sdk.Context {
	return ctx.WithGasMeter(countingMeter{GasMeter: storetypes.NewInfiniteGasMeter(), reads: reads})
}

// cancelAfter cancels the caller's context at the nth read.
type cancelAfter struct {
	storetypes.GasMeter
	n      *int
	cancel context.CancelFunc
}

func (m cancelAfter) ConsumeGas(amount storetypes.Gas, descriptor string) {
	*m.n--
	if *m.n == 0 {
		m.cancel()
	}
	m.GasMeter.ConsumeGas(amount, descriptor)
}

// asGRPC is ctx as the SDK's gRPC server hands it to a handler: the
// request's context, carrying the query's sdk.Context.
func asGRPC(parent context.Context, ctx sdk.Context) context.Context {
	return context.WithValue(parent, sdk.SdkContextKey, ctx)
}

// iterated runs fn with the store traced and returns how many entries it
// read by iterating.
func iterated(t testing.TB, f *keepertest.Fixture, fn func()) int {
	t.Helper()
	var trace bytes.Buffer
	f.Store.SetTracer(&trace)
	fn()
	f.Store.SetTracer(nil)
	n := 0
	dec := json.NewDecoder(&trace)
	for dec.More() {
		var o struct {
			Operation string `json:"operation"`
		}
		require.NoError(t, dec.Decode(&o))
		if o.Operation == "iterKey" {
			n++
		}
	}
	return n
}

// storeDump is every key and value of the module's store, in key order.
func storeDump(t testing.TB, f *keepertest.Fixture, ctx sdk.Context) [][2][]byte {
	t.Helper()
	it := f.KVStore(ctx).Iterator(nil, nil)
	defer it.Close()
	var out [][2][]byte
	for ; it.Valid(); it.Next() {
		out = append(out, [2][]byte{slices.Clone(it.Key()), slices.Clone(it.Value())})
	}
	return out
}

// heavyQueries are the queries a node turns on in app.toml, with the
// option that turns each on.
var heavyQueries = []struct {
	name, option string
	call         func(q keeper.Querier, ctx context.Context) (any, error)
}{
	{"ModuleAudit", types.QueryOptionModuleAudit, func(q keeper.Querier, ctx context.Context) (any, error) {
		return q.ModuleAudit(ctx, &types.QueryModuleAuditRequest{})
	}},
	{"DistributionAudit", types.QueryOptionDistributionAudit, func(q keeper.Querier, ctx context.Context) (any, error) {
		return q.DistributionAudit(ctx, &types.QueryDistributionAuditRequest{DistributionType: "network", Date: voteDate})
	}},
	{"TallyPreview", types.QueryOptionTallyPreview, func(q keeper.Querier, ctx context.Context) (any, error) {
		return q.TallyPreview(ctx, &types.QueryTallyPreviewRequest{DistributionType: "network", Date: voteDate})
	}},
	{"ChallengeSupport", types.QueryOptionChallengeSupport, func(q keeper.Querier, ctx context.Context) (any, error) {
		return q.ChallengeSupport(ctx, &types.QueryChallengeSupportRequest{ChallengeId: 1})
	}},
}

// ModuleAudit, DistributionAudit, TallyPreview and ChallengeSupport are off
// by default: each fails
// with ErrQueryDisabled, naming its option, and reads nothing. Each is on
// once its own option is, and only then. A largest page below 100 is
// refused.
func TestHeavyQueriesOffByDefault(t *testing.T) {
	tf, _, _ := scenarioUntilReview(t)
	f := tf.Fixture
	require.Equal(t, types.DefaultQueryOptions(), f.Keeper.QueryOptions())
	for _, h := range heavyQueries {
		reads := 0
		res, err := h.call(keeper.NewQuerier(f.Keeper), counted(f.Ctx, &reads))
		require.ErrorIs(t, err, types.ErrQueryDisabled, h.name)
		require.True(t, reflect.ValueOf(res).IsNil(), h.name)
		require.ErrorContains(t, err, h.option+" = true", h.name)
		require.ErrorContains(t, err, "does not answer "+h.name, h.name)
		require.Zero(t, reads, "%s read the store while off", h.name)
	}
	for _, h := range heavyQueries {
		o := types.DefaultQueryOptions()
		switch h.option {
		case types.QueryOptionModuleAudit:
			o.ModuleAudit = true
		case types.QueryOptionDistributionAudit:
			o.DistributionAudit = true
		case types.QueryOptionTallyPreview:
			o.TallyPreview = true
		case types.QueryOptionChallengeSupport:
			o.ChallengeSupport = true
		}
		q := keeper.NewQuerier(f.KeeperWith(o))
		for _, other := range heavyQueries {
			_, err := other.call(q, f.Ctx)
			if other.name == h.name {
				require.NotErrorIs(t, err, types.ErrQueryDisabled, "%s on", h.name)
			} else {
				require.ErrorIs(t, err, types.ErrQueryDisabled, "%s on, %s off", h.name, other.name)
			}
		}
	}

	k := f.KeeperWith(allOn)
	require.ErrorContains(t, k.SetQueryOptions(types.QueryOptions{MaxPageSize: 99}), "at least 100")
	require.Equal(t, allOn, k.QueryOptions(), "a refused change leaves the options as they were")
	require.NoError(t, k.SetQueryOptions(types.QueryOptions{MaxPageSize: 100}))
	require.Equal(t, types.QueryOptions{MaxPageSize: 100}, k.QueryOptions())
	require.Panics(t, func() { f.SetQueryOptions(types.QueryOptions{MaxPageSize: 99}) })
}

// The queries that can read a lot stop when the caller gives up or the
// query gas limit is reached, and give no answer: canceled partway, each
// fails with codes.Canceled and reads nothing more; a deadline that has
// passed is DeadlineExceeded; with a gas limit below what it needs, each
// fails with ErrOutOfGas, as the SDK's gRPC server gives it, and returns no
// list; with enough gas, it answers.
func TestHeavyQueriesStop(t *testing.T) {
	tf, _, _ := scenarioUntilReview(t)
	f := tf.Fixture
	q := onQuerier(f)
	queries := append(slices.Clone(heavyQueries), struct {
		name, option string
		call         func(q keeper.Querier, ctx context.Context) (any, error)
	}{"VoteSummary", "", func(q keeper.Querier, ctx context.Context) (any, error) {
		return q.VoteSummary(ctx, &types.QueryVoteSummaryRequest{DistributionType: "network", Date: voteDate, Round: 1})
	}})
	// TallyPreview needs a VOTING date: network Nov 16 is.
	i := slices.IndexFunc(queries, func(h struct {
		name, option string
		call         func(q keeper.Querier, ctx context.Context) (any, error)
	}) bool {
		return h.name == "TallyPreview"
	})
	queries[i].call = func(q keeper.Querier, ctx context.Context) (any, error) {
		return q.TallyPreview(ctx, &types.QueryTallyPreviewRequest{DistributionType: "network", Date: "2026-11-16"})
	}
	require.Equal(t, types.StatusVoting, statusOf(t, f, "network", "2026-11-16"))
	for _, h := range queries {
		t.Run(h.name, func(t *testing.T) {
			reads := 0
			_, err := h.call(q, counted(f.Ctx, &reads))
			require.NoError(t, err)
			require.Greater(t, reads, 2, "it reads more than twice")

			// Canceled at half of its reads.
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			n := reads / 2
			left := n
			ctx := f.Ctx.WithGasMeter(cancelAfter{GasMeter: storetypes.NewInfiniteGasMeter(), n: &left, cancel: cancel})
			res, err := h.call(q, asGRPC(parent, ctx))
			require.Equal(t, codes.Canceled, status.Code(err), "%v", err)
			require.True(t, reflect.ValueOf(res).IsNil())
			require.Zero(t, left, "no read after the one that saw the cancellation")

			// Already past its deadline: nothing is read.
			late, stop := context.WithDeadline(context.Background(), time.Unix(0, 0))
			defer stop()
			none := 0
			_, err = h.call(q, asGRPC(late, counted(f.Ctx, &none)))
			require.Equal(t, codes.DeadlineExceeded, status.Code(err), "%v", err)
			require.Zero(t, none)

			// The query gas limit.
			gas := f.Ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
			_, err = h.call(q, gas)
			require.NoError(t, err)
			used := gas.GasMeter().GasConsumed()
			res, err = h.call(q, f.Ctx.WithGasMeter(storetypes.NewGasMeter(used/2)))
			require.ErrorIs(t, err, sdkerrors.ErrOutOfGas)
			require.ErrorContains(t, err, fmt.Sprintf("query gas limit %d reached", used/2))
			require.True(t, reflect.ValueOf(res).IsNil())
			_, err = h.call(q, f.Ctx.WithGasMeter(storetypes.NewGasMeter(used)))
			require.NoError(t, err, "exactly enough gas")
		})
	}
}

// A caller already gone gets its own error before the run starts, even for
// a request the run would refuse before its first read: TallyPreview and
// VoteSummary check the date before they read anything.
func TestHeavyQueriesCallerGoneFirst(t *testing.T) {
	f := newTallyFixture(t).Fixture
	q := onQuerier(f)
	late, stop := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer stop()
	_, err := q.TallyPreview(asGRPC(late, f.Ctx), &types.QueryTallyPreviewRequest{DistributionType: "network", Date: "2026-11-1"})
	require.Equal(t, codes.DeadlineExceeded, status.Code(err), "%v", err)
	_, err = q.VoteSummary(asGRPC(late, f.Ctx), &types.QueryVoteSummaryRequest{DistributionType: "network", Date: "2026-11-1", Round: 1})
	require.Equal(t, codes.DeadlineExceeded, status.Code(err), "%v", err)

	// The same requests from a caller still there fail on the date.
	_, err = q.TallyPreview(f.Ctx, &types.QueryTallyPreviewRequest{DistributionType: "network", Date: "2026-11-1"})
	require.ErrorIs(t, err, types.ErrInvalidDate)
	_, err = q.VoteSummary(f.Ctx, &types.QueryVoteSummaryRequest{DistributionType: "network", Date: "2026-11-1", Round: 1})
	require.ErrorIs(t, err, types.ErrInvalidDate)
}

// The audit also checks its context itself between reads (after the record
// keys and the agent index, and every so many records), and returns the
// context's error from there: that is codes.Canceled too. Canceled at each
// of its reads in turn, Audit fails with codes.Canceled and no answer, or,
// canceled at a read after which it checks nothing more, answers in full.
func TestAuditCanceledAtEachRead(t *testing.T) {
	tf, _, _ := scenarioUntilReview(t)
	f := tf.Fixture
	q := onQuerier(f)
	reads := 0
	want, err := q.ModuleAudit(counted(f.Ctx, &reads), &types.QueryModuleAuditRequest{})
	require.NoError(t, err)
	canceled := 0
	for n := 1; n <= reads; n++ {
		parent, cancel := context.WithCancel(context.Background())
		left := n
		ctx := f.Ctx.WithGasMeter(cancelAfter{GasMeter: storetypes.NewInfiniteGasMeter(), n: &left, cancel: cancel})
		res, err := q.ModuleAudit(asGRPC(parent, ctx), &types.QueryModuleAuditRequest{})
		cancel()
		if err == nil {
			require.Equal(t, want, res, "canceled at read %d of %d", n, reads)
			continue
		}
		require.Equal(t, codes.Canceled, status.Code(err), "canceled at read %d of %d: %v", n, reads, err)
		require.Nil(t, res)
		canceled++
	}
	require.Positive(t, canceled)
}

// pagedMethods are the query service's methods whose request has
// pagination, read from the service's descriptor, so a paged query added
// later is in the list.
func pagedMethods(t testing.TB) []string {
	t.Helper()
	svc := distrov2.File_distro_v2_query_proto.Services().ByName("Query")
	require.NotNil(t, svc)
	var out []string
	for i := 0; i < svc.Methods().Len(); i++ {
		m := svc.Methods().Get(i)
		if f := m.Input().Fields().ByName("pagination"); f != nil {
			require.Equal(t, protoreflect.FullName("cosmos.base.query.v1beta1.PageRequest"), f.Message().FullName(), string(m.Name()))
			out = append(out, string(m.Name()))
		}
	}
	return out
}

// call calls the query service's method name with req.
func call(q keeper.Querier, name string, ctx context.Context, req any) (any, error) {
	out := reflect.ValueOf(q).MethodByName(name).Call([]reflect.Value{reflect.ValueOf(ctx), reflect.ValueOf(req)})
	err, _ := out[1].Interface().(error)
	return out[0].Interface(), err
}

// emptyPaged is method name's request with nothing set but a page limit.
func emptyPaged(t testing.TB, q keeper.Querier, name string, limit uint64) any {
	t.Helper()
	m := reflect.ValueOf(q).MethodByName(name)
	require.True(t, m.IsValid(), name)
	req := reflect.New(m.Type().In(1).Elem())
	req.Elem().FieldByName("Pagination").Set(reflect.ValueOf(&query.PageRequest{Limit: limit}))
	return req.Interface()
}

// Every paged query checks its page first: built from the service's
// descriptor, so a paged query added without the check fails here. One
// above the node's largest page fails with ErrPageTooLarge, which gives the
// largest page, before anything is read, whatever else the request holds
// but an address, which GranteeGrants checks first; the largest page itself
// is answered. The largest page is 1,000 when the
// option is not set, and follows it lowered, raised and at 100.
func TestEveryPagedQueryChecksItsPage(t *testing.T) {
	cf := challengesInEveryState(t)
	f := cf.Fixture
	pagedReq := map[string]func(limit uint64) any{
		"Grants": func(l uint64) any { return &types.QueryGrantsRequest{Pagination: &query.PageRequest{Limit: l}} },
		"GranteeGrants": func(l uint64) any {
			return &types.QueryGranteeGrantsRequest{Grantee: cf.reviewer, Pagination: &query.PageRequest{Limit: l}}
		},
		"Snapshots": func(l uint64) any { return &types.QuerySnapshotsRequest{Pagination: &query.PageRequest{Limit: l}} },
		"Distributions": func(l uint64) any {
			return &types.QueryDistributionsRequest{DistributionType: "network", Pagination: &query.PageRequest{Limit: l}}
		},
		"UnfinalizedDistributions": func(l uint64) any {
			return &types.QueryUnfinalizedDistributionsRequest{DistributionType: "network", Pagination: &query.PageRequest{Limit: l}}
		},
		"Votes": func(l uint64) any {
			return &types.QueryVotesRequest{DistributionType: "network", Date: voteDate, Round: 1, Pagination: &query.PageRequest{Limit: l}}
		},
		"CandidateRoots": func(l uint64) any {
			return &types.QueryCandidateRootsRequest{DistributionType: "network", Date: voteDate, Round: 1, Pagination: &query.PageRequest{Limit: l}}
		},
		"RootTallies": func(l uint64) any {
			return &types.QueryRootTalliesRequest{DistributionType: "network", Date: voteDate, Round: 1, Pagination: &query.PageRequest{Limit: l}}
		},
		"Challenges": func(l uint64) any {
			return &types.QueryChallengesRequest{DistributionType: "network", Date: voteDate, Pagination: &query.PageRequest{Limit: l}}
		},
		"ChallengeSupporters": func(l uint64) any {
			return &types.QueryChallengeSupportersRequest{ChallengeId: 1, Pagination: &query.PageRequest{Limit: l}}
		},
	}
	methods := pagedMethods(t)
	require.Len(t, methods, 10, "the paged queries: %v", methods)
	for _, m := range methods {
		require.Contains(t, pagedReq, m, "the paged query %s has no request in this test", m)
	}

	check := func(t *testing.T, q keeper.Querier, max uint64) {
		for _, m := range methods {
			reads := 0
			_, err := call(q, m, counted(f.Ctx, &reads), emptyPaged(t, q, m, max+1))
			if m == "GranteeGrants" {
				// Its address is checked first, before the page.
				require.ErrorIs(t, err, types.ErrInvalidAddress, m)
			} else {
				require.ErrorIs(t, err, types.ErrPageTooLarge, m)
				require.ErrorContains(t, err, fmt.Sprintf("pagination.limit is %d, but this node returns at most %d entries a page", max+1, max), m)
			}
			require.Zero(t, reads, "%s read the store before checking its page", m)
			_, err = call(q, m, counted(f.Ctx, &reads), pagedReq[m](max+1))
			require.ErrorIs(t, err, types.ErrPageTooLarge, m)
			require.Zero(t, reads, m)

			res, err := call(q, m, f.Ctx, pagedReq[m](max))
			require.NoError(t, err, m)
			require.False(t, reflect.ValueOf(res).IsNil(), m)
		}
	}
	t.Run("not set", func(t *testing.T) {
		require.Equal(t, uint64(1000), f.Keeper.QueryOptions().MaxPageSize)
		check(t, keeper.NewQuerier(f.Keeper), 1000)
	})
	for _, max := range []uint64{100, 150, 5000} {
		t.Run(fmt.Sprint(max), func(t *testing.T) {
			check(t, keeper.NewQuerier(f.KeeperWith(types.QueryOptions{MaxPageSize: max})), max)
		})
	}
}

// A page request with no limit gets 100 entries and a next_key, and the
// list is not counted: total is 0, and no more than the page and the one
// entry after it are read (the store trace shows each entry's key twice),
// where counting reads all of them. With count_total the total is right.
func TestNoLimitPage(t *testing.T) {
	vf := newVotingFixture(t)
	f := vf.Fixture
	const n = 150
	d := day(t, voteDate)
	for i := 0; i < n; i++ {
		op := sample.AccAddress()
		require.NoError(t, f.Keeper.Votes.Set(f.Ctx, collections.Join4("network", d, uint32(1), op),
			types.Vote{DistributionType: "network", Day: d, Round: 1, Operator: op, Agent: sample.AccAddress(), Root: bytes.Repeat([]byte{7}, 32),
				Height: 1, Time: at(t, "2026-11-15T00:00:00Z")}))
		old := uint32(1000 + i)
		require.NoError(t, f.Keeper.Snapshots.Set(f.Ctx, old, types.Snapshot{Day: old, Height: int64(old)}))
		require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, collections.Join("network", old),
			types.Distribution{DistributionType: "network", Day: old, Status: types.StatusWaiting}))
	}
	q := queryServer(f)
	type pageOf func(p *query.PageRequest) (int, *query.PageResponse, error)
	lists := map[string]pageOf{
		"Votes": func(p *query.PageRequest) (int, *query.PageResponse, error) {
			res, err := q.Votes(f.Ctx, &types.QueryVotesRequest{DistributionType: "network", Date: voteDate, Round: 1, Pagination: p})
			if err != nil {
				return 0, nil, err
			}
			return len(res.Votes), res.Pagination, nil
		},
		"Snapshots": func(p *query.PageRequest) (int, *query.PageResponse, error) {
			res, err := q.Snapshots(f.Ctx, &types.QuerySnapshotsRequest{Pagination: p})
			if err != nil {
				return 0, nil, err
			}
			return len(res.Snapshots), res.Pagination, nil
		},
		"Distributions": func(p *query.PageRequest) (int, *query.PageResponse, error) {
			res, err := q.Distributions(f.Ctx, &types.QueryDistributionsRequest{DistributionType: "network", Status: []types.DistributionStatus{types.StatusWaiting}, Pagination: p})
			if err != nil {
				return 0, nil, err
			}
			return len(res.Distributions), res.Pagination, nil
		},
	}
	// The fixture has one snapshot of its own, for its voting date.
	total := map[string]int{"Votes": n, "Snapshots": n + 1, "Distributions": n}
	for _, name := range slices.Sorted(maps.Keys(lists)) {
		list, want := lists[name], total[name]
		t.Run(name, func(t *testing.T) {
			var read int
			for _, p := range []*query.PageRequest{nil, {}} {
				var got int
				var page *query.PageResponse
				read = iterated(t, f, func() {
					var err error
					got, page, err = list(p)
					require.NoError(t, err)
				})
				require.Equal(t, 100, got)
				require.NotEmpty(t, page.NextKey)
				require.Zero(t, page.Total, "not counted without count_total")
				require.LessOrEqual(t, read, 2*101, "reads stop at the page")

				rest, next, err := list(&query.PageRequest{Key: page.NextKey})
				require.NoError(t, err)
				require.Equal(t, want-100, rest)
				require.Empty(t, next.NextKey)
			}
			var got int
			var page *query.PageResponse
			all := iterated(t, f, func() {
				var err error
				got, page, err = list(&query.PageRequest{CountTotal: true})
				require.NoError(t, err)
			})
			require.Greater(t, all, read+want-101, "counting reads every entry")
			require.Equal(t, 100, got)
			require.Equal(t, uint64(want), page.Total)
			got, page, err := list(&query.PageRequest{Limit: 30, CountTotal: true})
			require.NoError(t, err)
			require.Equal(t, 30, got)
			require.Equal(t, uint64(want), page.Total)
		})
	}
}

// Query options never reach consensus: two nodes over the same state, one
// with the default options and one with every option changed, run the same
// blocks and messages (votes, a tally and approval, a challenge upheld, a
// reset, a second round and its approval, with queries in between) and end
// with byte-equal module stores and the same events in every block.
func TestQueryOptionsNeverReachConsensus(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 3)
	base := lc.Ctx
	baseHeight := lc.height
	baseVoted := maps.Clone(lc.voted)
	baseBank := *lc.Bank
	baseBank.Balances = maps.Clone(lc.Bank.Balances)
	keepers := map[string]keeper.Keeper{
		"defaults": lc.Keeper,
		"changed":  lc.KeeperWith(types.QueryOptions{MaxPageSize: 5000, ModuleAudit: true, TallyPreview: true, ChallengeSupport: true}),
	}
	require.Equal(t, types.DefaultQueryOptions(), keepers["defaults"].QueryOptions())

	type node struct {
		ctx    sdk.Context
		events [][]sdk.Event
		dump   [][2][]byte
	}
	run := func(name string) node {
		ms := lc.Store.CacheMultiStore()
		lc.Ctx = base.WithMultiStore(ms)
		lc.height = baseHeight
		lc.voted = maps.Clone(baseVoted)
		*lc.Bank = baseBank
		lc.Bank.Balances = maps.Clone(baseBank.Balances)
		lc.Keeper = keepers[name]
		lc.ms = newMsgServer(lc.Fixture)
		q := keeper.NewQuerier(lc.Keeper)
		var n node
		ask := func(ctx sdk.Context) {
			// Every query a node may answer, answered or not: none may write.
			_, _ = q.ModuleAudit(ctx, &types.QueryModuleAuditRequest{})
			_, _ = q.TallyPreview(ctx, &types.QueryTallyPreviewRequest{DistributionType: "network", Date: "2026-11-14"})
			_, _ = q.ChallengeSupport(ctx, &types.QueryChallengeSupportRequest{ChallengeId: 1})
			_, _ = q.VoteSummary(ctx, &types.QueryVoteSummaryRequest{DistributionType: "network", Date: "2026-11-14", Round: 1})
			_, _ = q.Votes(ctx, &types.QueryVotesRequest{DistributionType: "network", Date: "2026-11-14", Round: 1, Pagination: &query.PageRequest{Limit: 2000}})
		}
		each := func(ctx sdk.Context) {
			n.events = append(n.events, ctx.EventManager().Events())
			ask(ctx)
		}
		lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-18T02:00:00Z"), time.Hour, each)
		require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status, name)
		ctx := lc.tx(t, "2026-11-18T02:00:00Z")
		id := lc.file(t, ctx, "2026-11-14")
		ask(ctx)
		lc.uphold(t, ctx, id)
		require.NoError(t, lc.reset(ctx, "2026-11-14"))
		n.events = append(n.events, ctx.EventManager().Events())
		lc.run(t, at(t, "2026-11-18T03:00:02Z"), at(t, "2026-11-20T00:00:00Z"), time.Hour, each)
		require.Equal(t, uint32(2), lc.dist(t, "2026-11-14").Round, name)
		n.ctx = lc.Ctx
		n.dump = storeDump(t, lc.Fixture, lc.Ctx)
		return n
	}
	// Each node runs on its own branch of the same committed state.
	a := run("defaults")
	b := run("changed")
	require.NotEmpty(t, a.dump)
	require.Equal(t, a.dump, b.dump, "byte-equal stores")
	require.Equal(t, len(a.events), len(b.events))
	for i := range a.events {
		require.Equal(t, a.events[i], b.events[i], "block %d's events", i)
	}
}
