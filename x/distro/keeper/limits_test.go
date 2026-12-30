package keeper_test

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// limitUnit is the smallest limit the TSC-configured fixtures accept: 18
// base decimals truncated to precision 8.
var limitUnit = math.NewIntWithDecimal(1, 10)

// units is n limit units.
func units(n int64) math.Int { return limitUnit.MulRaw(n) }

// fixedRule is a rule from 1970-01-02 whose allocation is amount on every
// day: one cycle of a million days, so the cycle count stays 0.
func fixedRule(amount math.Int) keepertest.Rule {
	return keepertest.Rule{
		FromDay: 1,
		Base:    keepertest.Schedule{OriginDay: 1, CycleAmount: amount.MulRaw(1_000_000), CycleDays: 1_000_000, DecayNumerator: 1, DecayDenominator: 1},
	}
}

// failWith is a keepertest.Rules.Before that makes every call fail with err.
func failWith(err error) func(string, uint32) error {
	return func(string, uint32) error { return err }
}

// panicWith is a keepertest.Rules.Before that makes every call panic with v.
func panicWith(v any) func(string, uint32) error {
	return func(string, uint32) error { panic(v) }
}

// allocationNow is a type's allocation for a date as the fixture's limit
// rules give it now, which a check reads in the rules' own precision
// (D-170).
func allocationNow(t testing.TB, f *keepertest.Fixture, typ, date string) math.Int {
	t.Helper()
	l, err := f.Rules.DistributionTypeAllocationForDay(typ, day(t, date))
	require.NoError(t, err)
	return l
}

// allocationOf is a type's entry in the Allocations query for a date, or
// the query's error. A type the date's algorithm does not list is
// ErrDistributionNotFound.
func allocationOf(f *keepertest.Fixture, typ, date string) (math.Int, error) {
	r, err := queryServer(f).Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: date})
	if err != nil {
		return math.Int{}, err
	}
	for _, a := range r.Allocations {
		if a.DistributionType == typ {
			return a.Limit, nil
		}
	}
	return math.Int{}, types.ErrDistributionNotFound.Wrapf("the algorithm for %s does not list %s", date, typ)
}

// limitChain is a live chain from 2026-11-14 with three voters whose
// network limit is limit units on every date, and whose voters state
// network.node.trust 7 units and network.node.lite 3: 10 units in all.
func limitChain(t *testing.T, limit int64) *liveChain {
	t.Helper()
	lc := newLiveChain(t, "2026-11-14", 3)
	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(limit))}
	lc.totals = func(string) []types.RewardTypeTotal { return totalsOf(7, 3) }
	return lc
}

// totalsOf is network.node.trust and network.node.lite totals, in units.
func totalsOf(trust, lite int64) []types.RewardTypeTotal {
	return []types.RewardTypeTotal{
		{RewardType: "network.node.trust", Amount: units(trust)},
		{RewardType: "network.node.lite", Amount: units(lite)},
	}
}

// voteFor is v's vote on a network date in its current round for label's
// root with the given totals.
func (lc *liveChain) voteFor(t *testing.T, ctx sdk.Context, v voter, date, label string, totals ...types.RewardTypeTotal) (*types.MsgVote, error) {
	t.Helper()
	m := votetest.Seal(votetest.New(v.agent, "network", date, lc.dist(t, date).Round, 1, snapshotOf(t, lc.Fixture, date).Height, label, totals...), voteChain, 3)
	_, err := lc.ms.Vote(ctx, m)
	return m, err
}

// eventsFor are a block's events of a type about one network date.
func eventsFor(t *testing.T, ctx sdk.Context, typ, date string) []sdk.Event {
	t.Helper()
	var out []sdk.Event
	for _, e := range eventsOf(ctx, typ) {
		if attr(t, e, types.AttributeKeyDistributionType) == "network" && attr(t, e, types.AttributeKeyDate) == date {
			out = append(out, e)
		}
	}
	return out
}

// runCollect runs hourly blocks from from (inclusive) to to (exclusive) and
// returns their events of typ about the network date.
func (lc *liveChain) runCollect(t *testing.T, from, to, typ, date string) []sdk.Event {
	t.Helper()
	var out []sdk.Event
	lc.run(t, at(t, from), at(t, to), time.Hour, func(ctx sdk.Context) {
		out = append(out, eventsFor(t, ctx, typ, date)...)
	})
	return out
}

// A limit lowered after the votes: the tally finds the root that meets
// every group over the limit read now and approves nothing, says so on
// tally_run, and tallies again after approval.tally_interval. The over-limit
// root can no longer be voted; a new vote within the new limit is approved
// at the next tally, and the approval carries the allocation it was checked
// against.
func TestLimitLoweredAfterVote(t *testing.T) {
	lc := limitChain(t, 10)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	require.Equal(t, 3, lc.votesOn(t, "2026-11-14"))
	lc.noVotes = true
	oldRoot := hex.EncodeToString(lc.rootTallyRoot(t, "2026-11-14"))

	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:02Z"), time.Hour, nil)
	ctx := lc.blockAtString(t, "2026-11-18T00:00:02Z")
	runs := eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
	require.Len(t, runs, 1)
	require.Equal(t, "false", attr(t, runs[0], types.AttributeKeyApproved))
	require.Equal(t, types.LimitCheckOver, attr(t, runs[0], types.AttributeKeyLimitCheck))
	require.Equal(t, oldRoot, attr(t, runs[0], types.AttributeKeyBlockedRoot))
	require.Equal(t, types.TallyAllocationExceeded, attr(t, runs[0], types.AttributeKeyBlockedReasons))
	require.Empty(t, eventsOf(ctx, removedLimitUnavailableEvent))
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusVoting, d.Status)
	requireTime(t, at(t, "2026-11-18T01:00:02Z"), d.NextTallyTime, "tallied again after the interval")

	// The over-limit root cannot be voted again; one within the new limit can.
	_, err := lc.voteFor(t, ctx, lc.voters[0], "2026-11-14", "again", totalsOf(7, 3)...)
	require.ErrorIs(t, err, types.ErrAllocationExceeded)
	var m *types.MsgVote
	for _, v := range lc.voters {
		m, err = lc.voteFor(t, ctx, v, "2026-11-14", "lowered", totalsOf(6, 3)...)
		require.NoError(t, err)
	}

	ctx = lc.blockAtString(t, "2026-11-18T01:00:02Z")
	runs = eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
	require.Len(t, runs, 1)
	require.Equal(t, types.LimitCheckWithin, attr(t, runs[0], types.AttributeKeyLimitCheck))
	approved := eventsFor(t, ctx, types.EventTypeDistributionApproved, "2026-11-14")
	require.Len(t, approved, 1)
	require.Equal(t, hex.EncodeToString(m.Root), attr(t, approved[0], types.AttributeKeyRoot))
	require.Equal(t, units(9).String(), attr(t, approved[0], types.AttributeKeyDistributionTypeAllocation))
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
}

// rootTallyRoot is the one root voted on a network date's current round.
func (lc *liveChain) rootTallyRoot(t *testing.T, date string) []byte {
	t.Helper()
	var roots [][]byte
	d := lc.dist(t, date)
	require.NoError(t, lc.Keeper.CandidateRoots.Walk(lc.Ctx, collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, []byte]("network", d.Day, d.Round),
		func(k collections.Quad[string, uint32, uint32, []byte], _ types.CandidateRoot) (bool, error) {
			roots = append(roots, k.K4())
			return false, nil
		}))
	require.Len(t, roots, 1)
	return roots[0]
}

// approvedLimitChain is limitChain(10) with network 2026-11-14 approved at
// 10 units on 2026-11-18 00:00:02, its challenge period ending 2026-11-21
// 00:00:02, and the voters stopped.
func approvedLimitChain(t *testing.T) *liveChain {
	t.Helper()
	lc := limitChain(t, 10)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	lc.noVotes = true
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:03Z"), time.Hour, nil)
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusApproved, d.Status)
	requireTime(t, at(t, "2026-11-21T00:00:02Z"), d.ChallengePeriodEndTime)
	return lc
}

// A limit lowered after approval blocks finalization, reported once with
// the limits read; the date stays APPROVED. An upheld challenge and a reset
// reopen voting, where the over-limit root can no longer be voted, and a
// root within the new limit is approved and finalized with the limits used.
func TestLimitLoweredAfterApproval(t *testing.T) {
	lc := approvedLimitChain(t)
	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
	blocked := lc.runCollect(t, "2026-11-18T01:00:02Z", "2026-11-21T06:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
	require.Len(t, blocked, 1, "reported once")
	require.Equal(t, types.BlockedAllocationExceeded, attr(t, blocked[0], types.AttributeKeyReason))
	require.Equal(t, units(10).String(), attr(t, blocked[0], types.AttributeKeyRewardTotal))
	require.Equal(t, units(9).String(), attr(t, blocked[0], types.AttributeKeyDistributionTypeAllocation))
	_, hasReason := blocked[0].GetAttribute(types.AttributeKeyLimitReason)
	require.False(t, hasReason, "the limits were read")
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusApproved, d.Status)
	require.True(t, d.FinalizationBlocked)

	ctx := lc.tx(t, "2026-11-21T06:30:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-14"))
	require.NoError(t, lc.reset(ctx, "2026-11-14"))
	lc.blockAtString(t, "2026-11-21T07:00:02Z")
	d = lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusVoting, d.Status)
	require.Equal(t, uint32(2), d.Round)

	_, err := lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "old", totalsOf(7, 3)...)
	require.ErrorIs(t, err, types.ErrAllocationExceeded, "the over-limit root cannot be voted")
	for _, v := range lc.voters {
		_, err = lc.voteFor(t, lc.Ctx, v, "2026-11-14", "new", totalsOf(6, 3)...)
		require.NoError(t, err)
	}
	finalized := lc.runCollect(t, "2026-11-21T08:00:02Z", "2026-11-28T00:00:02Z", types.EventTypeDistributionFinalized, "2026-11-14")
	require.Len(t, finalized, 1)
	require.Equal(t, units(9).String(), attr(t, finalized[0], types.AttributeKeyDistributionTypeAllocation))
	require.Equal(t, units(9).String(), attr(t, finalized[0], types.AttributeKeyRewardTotal))
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
}

// A limit raised: a vote over the old limit passes, and a finalization
// blocked by a lowered limit goes through once it is raised again, with no
// reset.
func TestLimitRaised(t *testing.T) {
	lc := limitChain(t, 9)
	lc.noVotes = true
	ctx := lc.blockAtString(t, "2026-11-15T00:00:02Z")
	_, err := lc.voteFor(t, ctx, lc.voters[0], "2026-11-14", "r", totalsOf(7, 3)...)
	require.ErrorIs(t, err, types.ErrAllocationExceeded)
	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(10))}
	for _, v := range lc.voters {
		_, err = lc.voteFor(t, ctx, v, "2026-11-14", "r", totalsOf(7, 3)...)
		require.NoError(t, err)
	}
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:03Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)

	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(9))}
	blocked := lc.runCollect(t, "2026-11-18T01:00:02Z", "2026-11-21T03:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
	require.Len(t, blocked, 1)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)

	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(11))}
	ctx = lc.blockAtString(t, "2026-11-21T03:00:02Z")
	finalized := eventsFor(t, ctx, types.EventTypeDistributionFinalized, "2026-11-14")
	require.Len(t, finalized, 1, "finalized with no reset")
	require.Equal(t, units(11).String(), attr(t, finalized[0], types.AttributeKeyDistributionTypeAllocation))
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusFinalized, d.Status)
	require.Equal(t, uint32(1), d.Round)
	require.False(t, d.FinalizationBlocked)
}

// After finalization the approved total is the only limit on claims: the
// rules are not asked, so a lowered limit, or rules that panic, stop
// nothing, and claims stop exactly at reward_total.
func TestClaimsBoundOnlyByApprovedTotal(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(2, r, "network.node.lite", 5))
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, math.NewInt(10), d.Summary.RewardTotal)
	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(math.ZeroInt())}
	calls := 0
	lc.Rules.Before = func(string, uint32) error { calls++; panic("not asked") }

	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0))
	require.NoError(t, err)
	c := lc.claims(t, "2026-11-14")
	require.Equal(t, math.NewInt(5), c.ClaimedRewardTotal)

	// One base unit more than the total is refused...
	over := c
	over.ClaimedRewardTotal = math.NewInt(6)
	require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, collections.Join("network", d.Day), over))
	_, err = lc.claim(t, "2026-11-22T10:01:00Z", tr.claim(r, 1))
	require.ErrorIs(t, err, types.ErrClaimExceedsTotal)
	// ...and exactly the total is paid.
	require.NoError(t, lc.Keeper.DistributionClaims.Set(lc.Ctx, collections.Join("network", d.Day), c))
	_, err = lc.claim(t, "2026-11-22T10:02:00Z", tr.claim(r, 1))
	require.NoError(t, err)
	d = lc.dist(t, "2026-11-14")
	require.Equal(t, d.Summary.RewardTotal, lc.claims(t, "2026-11-14").ClaimedRewardTotal)

	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, math.NewInt(10), balance(lc.Fixture, r))
	require.Zero(t, calls, "claims never ask the rules")
}

// panickyError is a rule error whose Error or Unwrap panics.
type panickyError struct{ panicIn string }

func (e panickyError) Error() string {
	if e.panicIn == "Error" {
		panic("Error")
	}
	return "panicky"
}

func (e panickyError) Unwrap() error {
	if e.panicIn == "Unwrap" {
		panic("Unwrap")
	}
	return nil
}

// panickyIsError is a rule error whose Is panics.
type panickyIsError struct{}

func (panickyIsError) Error() string { return "panicky" }
func (panickyIsError) Is(error) bool { panic("Is") }

// negativeRules is the chain's rules giving every type an allocation of
// -1, an answer the module cannot use.
type negativeRules struct{ *keepertest.Rules }

func (negativeRules) DistributionTypeAllocationForDay(string, uint32) (math.Int, error) {
	return math.NewInt(-1), nil
}

// nilRules is the chain's rules giving every type an unset allocation.
type nilRules struct{ *keepertest.Rules }

func (nilRules) DistributionTypeAllocationForDay(string, uint32) (math.Int, error) {
	return math.Int{}, nil
}

// Rules that fail, at the vote, the tally and finalization, each way they
// can: an error, ErrUnsupportedAlgorithm (now an error like any other), a
// panic, and an answer the module cannot use, an amount that is negative or
// unset. The vote fails with ErrLimitUnavailable, not the summary check's
// ErrSummaryCheckUnavailable; no block fails; the tally
// approves nothing, reports limit_unavailable with the source, the reason
// and the detail (none for a panic) and moves its next tally by the
// interval; finalization is blocked once with the same reason; and the date
// approves and finalizes, with no reset, once the rules work again.
func TestLimitRulesFailing(t *testing.T) {
	for name, c := range map[string]struct {
		before func(string, uint32) error
		reason string
		detail string
		// override, when set, gives the keeper other rules (Rules.Override).
		override func(lc *liveChain) types.LimitRules
	}{
		"error":                       {failWith(errors.New("rules broken")), types.LimitReasonError, "rules broken", nil},
		"unsupported algorithm":       {failWith(types.ErrUnsupportedAlgorithm), types.LimitReasonError, types.ErrUnsupportedAlgorithm.Error(), nil},
		"panic":                       {panicWith("secret from the rules"), types.LimitReasonPanic, "", nil},
		"out-of-gas panic in a block": {panicWith(storetypes.ErrorOutOfGas{Descriptor: "rules"}), types.LimitReasonPanic, "", nil},
		// Methods of a value the rules returned run under the recover too.
		"error whose Error panics":  {failWith(panickyError{panicIn: "Error"}), types.LimitReasonPanic, "", nil},
		"error whose Unwrap panics": {failWith(panickyError{panicIn: "Unwrap"}), types.LimitReasonError, "panicky", nil},
		"error whose Is panics":     {failWith(panickyIsError{}), types.LimitReasonError, "panicky", nil},
		"a 1 MiB error":             {failWith(errors.New(strings.Repeat("x", 1<<20))), types.LimitReasonError, strings.Repeat("x", types.MaxLimitDetailBytes), nil},
		"negative": {nil, types.LimitReasonError, "the amount must be set and at least 0", func(lc *liveChain) types.LimitRules {
			inner := *lc.Rules
			return negativeRules{&inner}
		}},
		"unset": {nil, types.LimitReasonError, "the amount must be set and at least 0", func(lc *liveChain) types.LimitRules {
			inner := *lc.Rules
			return nilRules{&inner}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			lc := limitChain(t, 10)
			lc.blockAtString(t, "2026-11-15T00:00:02Z")
			lc.noVotes = true

			// The vote. Its context has no gas limit, as a block's.
			lc.Rules.Before = c.before
			if c.override != nil {
				lc.Rules.Override = c.override(lc)
			}
			_, err := lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "other", totalsOf(7, 3)...)
			require.ErrorIs(t, err, types.ErrLimitUnavailable)
			require.NotErrorIs(t, err, types.ErrSummaryCheckUnavailable, "the summary check's error is its own")
			le, ok := types.AsLimitError(err)
			require.True(t, ok)
			require.Equal(t, types.LimitSourceRules, le.Source)
			require.Equal(t, c.reason, le.Reason)
			require.Equal(t, c.detail, le.Detail)
			require.NotContains(t, err.Error(), "secret")

			// The tally: limit_unavailable in blocked_reasons, no event of
			// its own, and the error's message in the node's log.
			lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:02Z"), time.Hour, nil)
			lc.Logs.Reset()
			ctx := lc.blockAtString(t, "2026-11-18T00:00:02Z")
			runs := eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
			require.Len(t, runs, 1)
			require.Equal(t, "false", attr(t, runs[0], types.AttributeKeyApproved))
			require.Equal(t, types.LimitCheckUnavailable, attr(t, runs[0], types.AttributeKeyLimitCheck))
			require.Equal(t, "limit_unavailable", attr(t, runs[0], types.AttributeKeyBlockedReasons))
			require.Empty(t, eventsOf(ctx, removedLimitUnavailableEvent))
			logged := tallyFaultLogs(t, lc.Fixture)
			require.Len(t, logged, 1)
			requireTallyFaultLog(t, logged[0], types.TallyLimitUnavailable, tallyFaultText(types.LimitSourceRules, c.reason, c.detail))
			require.NotContains(t, lc.Logs.String(), "secret")
			d := lc.dist(t, "2026-11-14")
			require.Equal(t, types.StatusVoting, d.Status)
			requireTime(t, at(t, "2026-11-18T01:00:02Z"), d.NextTallyTime, "tallied again after the interval")

			// The rules work again: approved at the next tally.
			lc.Rules.Before, lc.Rules.Override = nil, nil
			lc.blockAtString(t, "2026-11-18T01:00:02Z")
			require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)

			// Finalization.
			lc.Rules.Before = c.before
			if c.override != nil {
				lc.Rules.Override = c.override(lc)
			}
			blocked := lc.runCollect(t, "2026-11-18T02:00:02Z", "2026-11-21T05:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
			require.Len(t, blocked, 1, "reported once")
			// The schedule is read through the same rules: when they cannot
			// answer it either, that is limit_unavailable too, listed once
			// (D-165).
			require.Contains(t, strings.Split(attr(t, blocked[0], types.AttributeKeyReason), ","), types.BlockedLimitUnavailable)
			require.Equal(t, types.LimitSourceRules, attr(t, blocked[0], types.AttributeKeyLimitSource))
			require.Equal(t, c.reason, attr(t, blocked[0], types.AttributeKeyLimitReason))
			require.Equal(t, c.detail, attr(t, blocked[0], types.AttributeKeyLimitDetail))
			_, hasAllocation := blocked[0].GetAttribute(types.AttributeKeyDistributionTypeAllocation)
			require.False(t, hasAllocation, "no allocation was read")
			require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)

			lc.Rules.Before, lc.Rules.Override = nil, nil
			ctx = lc.blockAtString(t, "2026-11-21T05:00:02Z")
			require.Len(t, eventsFor(t, ctx, types.EventTypeDistributionFinalized, "2026-11-14"), 1)
			d = lc.dist(t, "2026-11-14")
			require.Equal(t, types.StatusFinalized, d.Status)
			require.Equal(t, uint32(1), d.Round, "no reset")
		})
	}
}

// An out-of-gas panic in the rules on a transaction's path, which has a gas
// limit, is not recovered: it is the transaction's own gas running out, and
// the SDK turns it into an out-of-gas result. Gas overflow is the same.
func TestLimitRulesOutOfGasInVotePropagates(t *testing.T) {
	for name, v := range map[string]any{
		"out of gas":   storetypes.ErrorOutOfGas{Descriptor: "rules"},
		"gas overflow": storetypes.ErrorGasOverflow{Descriptor: "rules"},
	} {
		t.Run(name, func(t *testing.T) {
			lc := limitChain(t, 10)
			lc.blockAtString(t, "2026-11-15T00:00:02Z")
			lc.Rules.Before = panicWith(v)
			limited := func() sdk.Context { return lc.Ctx.WithGasMeter(storetypes.NewGasMeter(50_000_000)) }
			require.PanicsWithValue(t, v, func() {
				_, _ = lc.voteFor(t, limited(), lc.voters[0], "2026-11-14", "other", totalsOf(6, 3)...)
			})
			// Any other panic is recovered there too.
			lc.Rules.Before = panicWith("other")
			_, err := lc.voteFor(t, limited(), lc.voters[0], "2026-11-14", "other", totalsOf(6, 3)...)
			require.ErrorIs(t, err, types.ErrLimitUnavailable)
		})
	}
}

// A date whose SDK Tree Format version under the network's code is one
// this code does not support (D-151, D-173): the node keeps running and
// restarts, genesis exports, validates and imports, the date is created,
// opened and tallied with nothing built for it, and a vote for it fails
// with ErrUnsupportedTreeFormat after the algorithm check, while a
// vote stating another version fails with ErrWrongTreeFormat. (A claim
// under a stored version it does not support fails the same way:
// TestClaimStoredRecordFaults.)
func TestUnsupportedFormatVersion(t *testing.T) {
	lc := limitChain(t, 10)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	lc.noVotes = true
	lc.tx(t, "2026-11-15T06:00:00Z")
	// An upgrade schedules version 2 from Nov 16, which this code does not
	// support.
	lc.SetTreeFormats(types.TreeFormats{{Number: 1, EffectiveDay: 0}, {Number: 2, EffectiveDay: day(t, "2026-11-16")}})
	lc.ms = newMsgServer(lc.Fixture)
	lc.run(t, at(t, "2026-11-15T07:00:02Z"), at(t, "2026-11-17T01:00:02Z"), time.Hour, nil)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-16").Status)

	vote := func(algorithm, format uint32) error {
		v := lc.voters[0]
		m := votetest.New(v.agent, "network", "2026-11-16", 1, algorithm, snapshotOf(t, lc.Fixture, "2026-11-16").Height, "f",
			totalsOf(7, 3)...)
		m.Summary.TreeFormat = format
		_, err := lc.ms.Vote(lc.Ctx, votetest.Seal(m, voteChain, 3))
		return err
	}
	require.ErrorIs(t, vote(2, 2), types.ErrUnsupportedAlgorithm, "the algorithm check comes first")
	require.ErrorIs(t, vote(1, 1), types.ErrWrongTreeFormat)
	// A summary in version 2 cannot even be built by this code, and the
	// vote fails before it would be.
	require.ErrorIs(t, vote(1, 2), types.ErrUnsupportedTreeFormat)

	tf, err := queryServer(lc.Fixture).TreeFormats(lc.Ctx, &types.QueryTreeFormatsRequest{})
	require.NoError(t, err)
	require.Equal(t, []types.TreeFormatView{{Number: 1, EffectiveDate: "1970-01-01"}, {Number: 2, EffectiveDate: "2026-11-16"}},
		tf.TreeFormats)

	// Tallies of the date and the rest of the chain carry on; Nov 14 and
	// Nov 15, under version 1, finalize, and Nov 16 is tallied after them.
	for _, v := range lc.voters {
		_, err := lc.voteFor(t, lc.Ctx, v, "2026-11-15", "r15", totalsOf(7, 3)...)
		require.NoError(t, err)
	}
	lc.run(t, at(t, "2026-11-17T02:00:02Z"), at(t, "2026-11-23T12:00:02Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-15").Status)
	require.True(t, lc.hasTallyRecord(t, "2026-11-16"))
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-16").Status)

	// A restart, and an export that validates and imports.
	lc.SetTypes(lc.Types...)
	lc.ms = newMsgServer(lc.Fixture)
	lc.blockAtString(t, "2026-11-23T12:00:07Z")
	lc.roundTrip(t)
}

func (lc *liveChain) hasTallyRecord(t *testing.T, date string) bool {
	t.Helper()
	has, err := lc.Keeper.Tallies.Has(lc.Ctx, collections.Join3("network", day(t, date), uint32(1)))
	require.NoError(t, err)
	return has
}

// The algorithm queries give each algorithm from code only, and never ask
// the limit rules: rules that panic for every type change nothing. The
// Allocations query gives the date's algorithm, the limit of every type
// together and each listed type's allocation; it fails with
// ErrLimitUnavailable when the rules fail or panic for the date or for any
// of its types, and never returns part of an answer.
func TestAlgorithmsQueryAndAllocations(t *testing.T) {
	f := lifecycle(t)
	ts := lifecycleTypes(t, "2026-11-14")
	network, both := ts[:1], ts
	// Algorithm 3 leaves staking out: its last date is 2026-11-24.
	f.SetAlgorithms(
		keepertest.Algorithm(1, day(t, "2026-11-14"), both...),
		keepertest.Algorithm(2, day(t, "2026-11-20"), both...),
		keepertest.Algorithm(3, day(t, "2026-11-25"), network...),
	)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	q := queryServer(f)
	f.Rules.Before = panicWith("never asked")
	res, err := q.Algorithms(f.Ctx, &types.QueryAlgorithmsRequest{})
	require.NoError(t, err)
	require.Len(t, res.Algorithms, 3)
	for i, e := range res.Algorithms {
		a, ok := f.Keeper.TypeDefinitions().Algorithm(uint32(i + 1))
		require.True(t, ok)
		require.Equal(t, types.NewAlgorithmView(a), e)
	}
	one, err := q.Algorithm(f.Ctx, &types.QueryAlgorithmRequest{Number: 2})
	require.NoError(t, err)
	require.Equal(t, res.Algorithms[1], one.Algorithm)
	_, err = q.Algorithm(f.Ctx, &types.QueryAlgorithmRequest{Number: 4})
	require.ErrorIs(t, err, types.ErrAlgorithmNotFound)

	f.Rules.Before = func(id string, d uint32) error {
		switch {
		case id == "staking" && d == day(t, "2026-11-21"):
			panic("staking broke")
		case id == "network" && d == day(t, "2026-11-29"):
			return errors.New("network broke")
		}
		return nil
	}
	r, err := q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: "2026-11-20"})
	require.NoError(t, err)
	wantNetwork, err := f.Rules.DistributionTypeAllocationForDay("network", day(t, "2026-11-20"))
	require.NoError(t, err)
	wantStaking, err := f.Rules.DistributionTypeAllocationForDay("staking", day(t, "2026-11-20"))
	require.NoError(t, err)
	wantLimit, err := f.Rules.AllocationForDay(day(t, "2026-11-20"))
	require.NoError(t, err)
	require.Equal(t, &types.QueryAllocationsResponse{
		Date: "2026-11-20", Algorithm: 2, Limit: wantLimit,
		Allocations: []types.DistributionTypeAllocation{
			{DistributionType: "network", Limit: wantNetwork},
			{DistributionType: "staking", Limit: wantStaking},
		},
	}, r)
	for _, date := range []string{"2026-11-21", "2026-11-29"} {
		r, err = q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: date})
		require.ErrorIs(t, err, types.ErrLimitUnavailable, date)
		require.Nil(t, r, "no part of an answer")
	}
	require.ErrorContains(t, err, "network broke")
	_, err = allocationOf(f, "staking", "2026-11-24")
	require.NoError(t, err, "staking's last date")
	r, err = q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: "2026-11-25"})
	require.NoError(t, err)
	require.Equal(t, uint32(3), r.Algorithm)
	require.Len(t, r.Allocations, 1, "algorithm 3 lists only network")
	require.Equal(t, "network", r.Allocations[0].DistributionType)
	_, err = q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: "2026-11-13"})
	require.ErrorIs(t, err, types.ErrAlgorithmNotFound, "before the first algorithm")
	for _, bad := range []string{"", "2026-13-01", "20261120"} {
		_, err = q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: bad})
		require.ErrorIs(t, err, types.ErrInvalidDate, bad)
	}
	_, err = q.Allocations(f.Ctx, nil)
	require.Error(t, err)

	// The day's limit (AllocationForDay) failing, by an error or a panic,
	// with every type's rules good: ErrLimitUnavailable, and no part of an
	// answer.
	f.Rules.Before = nil
	for name, before := range map[string]func(uint32, bool) error{
		"error": func(d uint32, through bool) error {
			if !through && d == day(t, "2026-11-20") {
				return errors.New("day broke")
			}
			return nil
		},
		"panic": func(d uint32, through bool) error {
			if !through && d == day(t, "2026-11-20") {
				panic("day broke")
			}
			return nil
		},
	} {
		f.Rules.BeforeSchedule = before
		r, err = q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: "2026-11-20"})
		require.ErrorIs(t, err, types.ErrLimitUnavailable, name)
		require.Nil(t, r, name)
		_, err = q.Allocations(f.Ctx, &types.QueryAllocationsRequest{Date: "2026-11-19"})
		require.NoError(t, err, "%s: another day's limit is read", name)
	}
	f.Rules.BeforeSchedule = nil
}

// The start-up check reads each type's allocation on its first date not
// yet finalized (here, with nothing finalized, its first date) and logs any
// failure at a restart: an error, ErrUnsupportedAlgorithm (no longer a pass)
// or a panic. Genesis import asks the rules only for the types' first
// dates, never for the distributions it imports.
func TestStartupLimitCoverage(t *testing.T) {
	for name, c := range map[string]struct {
		before func(string, uint32) error
		ok     bool
	}{
		"working":     {nil, true},
		"unsupported": {failWith(types.ErrUnsupportedAlgorithm), false},
		"error":       {failWith(errors.New("rules broken")), false},
		"panic":       {panicWith("rules broken"), false},
	} {
		t.Run(name, func(t *testing.T) {
			f := recorded(t)
			f.Rules.Before = c.before
			f.SetTypes(f.Types...)
			f.Logs.Reset()
			require.NoError(t, restart(t, f))
			logs := ruleLogs(t, f)
			if c.ok {
				require.Empty(t, logs)
				return
			}
			require.Len(t, logs, 2, "both types")
			for _, l := range logs {
				require.Equal(t, "2026-11-14", l.Date)
			}
		})
	}

	lc := approvedLimitChain(t)
	lc.run(t, at(t, "2026-11-18T01:00:02Z"), at(t, "2026-11-22T00:00:02Z"), time.Hour, nil)
	gs, err := lc.Keeper.ExportGenesis(lc.Ctx)
	require.NoError(t, err)
	require.Greater(t, len(gs.Distributions), 10)
	var asked []string
	_, err = lc.ImportFresh(t, gs, lc.Bank.BondBalance(), func(f *keepertest.Fixture) {
		f.Rules.Before = func(id string, d uint32) error {
			asked = append(asked, id+"/"+types.DateFromDay(d))
			return nil
		}
	})
	require.NoError(t, err)
	// Each type's allocation, on its first date not yet finalized only:
	// network finalized 2026-11-14, staking nothing.
	require.Equal(t, []string{"network/2026-11-15", "staking/2026-11-14"}, asked)
}

// Export then import gives identical state, and nothing about the limits
// is in it.
func TestExportHasNoLimits(t *testing.T) {
	lc := approvedLimitChain(t)
	lc.run(t, at(t, "2026-11-18T01:00:02Z"), at(t, "2026-11-22T00:00:02Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	gs := lc.roundTrip(t)
	bz, err := json.Marshal(gs)
	require.NoError(t, err)
	require.NotContains(t, strings.ToLower(string(bz)), "allocation")
}

// restartLiveAt runs the first block of a node restarted, with the chain's
// current types and rules, at when, and returns its error.
func (lc *liveChain) restartLiveAt(t *testing.T, when string) error {
	t.Helper()
	lc.SetTypes(lc.Types...)
	lc.ms = newMsgServer(lc.Fixture)
	lc.height++
	ctx := lc.Ctx.WithBlockHeight(lc.height).WithBlockTime(at(t, when)).WithEventManager(sdk.NewEventManager())
	return lc.Keeper.BeginBlock(ctx)
}

// ruleFrom is fixedRule(units(10)) beginning on date.
func ruleFrom(t *testing.T, date string) keepertest.Rule {
	r := fixedRule(units(10))
	r.FromDay = day(t, date)
	return r
}

// The start-up check reads each type's first date not yet finalized, so a
// network may drop finalized dates from its rules: rules that begin after
// the type's start date, every earlier date being finalized, start cleanly;
// rules that do not cover the first date not yet finalized are logged, for
// that date.
func TestStartupLimitCoverageReadsFirstUnfinalizedDate(t *testing.T) {
	newChain := func(t *testing.T) *liveChain {
		lc := approvedLimitChain(t)
		lc.run(t, at(t, "2026-11-18T01:00:02Z"), at(t, "2026-11-22T00:00:02Z"), time.Hour, nil)
		require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
		s, err := lc.Keeper.DistributionTypes.Get(lc.Ctx, "network")
		require.NoError(t, err)
		require.Equal(t, day(t, "2026-11-14"), s.LastFinalizedDay)
		return lc
	}
	t.Run("rules begin after the finalized dates", func(t *testing.T) {
		lc := newChain(t)
		lc.Rules.Types["network"] = []keepertest.Rule{ruleFrom(t, "2026-11-15")}
		lc.Logs.Reset()
		require.NoError(t, lc.restartLiveAt(t, "2026-11-22T00:00:03Z"))
		require.Empty(t, ruleLogs(t, lc.Fixture))
	})
	t.Run("rules miss the first date not yet finalized", func(t *testing.T) {
		lc := newChain(t)
		lc.Rules.Types["network"] = []keepertest.Rule{ruleFrom(t, "2026-11-16")}
		lc.Logs.Reset()
		require.NoError(t, lc.restartLiveAt(t, "2026-11-22T00:00:03Z"))
		logs := ruleLogs(t, lc.Fixture)
		require.Len(t, logs, 1)
		require.Equal(t, "network", logs[0].DistributionType)
		require.Equal(t, "2026-11-15", logs[0].Date)
	})
}

// A type whose last date is finalized has nothing left to read: the
// start-up check skips it, whatever its rules answer. Until that last date
// is finalized, it is read.
func TestStartupLimitCoverageSkipsEndedType(t *testing.T) {
	newChain := func(t *testing.T) *liveChain {
		ts := lifecycleTypes(t, "2026-11-14")
		ts[0].EndDay = day(t, "2026-11-14")
		lc := newLiveChainWith(t, "2026-11-14", 3, ts)
		lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(10))}
		lc.totals = func(string) []types.RewardTypeTotal { return totalsOf(7, 3) }
		lc.blockAtString(t, "2026-11-15T00:00:02Z")
		lc.noVotes = true
		return lc
	}
	historyDropped := func(id string, _ uint32) error {
		if id == "network" {
			return errors.New("network's history dropped")
		}
		return nil
	}

	lc := newChain(t)
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-22T00:00:02Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	lc.Rules.Before = historyDropped
	lc.Logs.Reset()
	require.NoError(t, lc.restartLiveAt(t, "2026-11-22T00:00:03Z"))
	require.Empty(t, ruleLogs(t, lc.Fixture))

	// The last date approved but not finalized is still read.
	lc = newChain(t)
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:03Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
	lc.Rules.Before = historyDropped
	lc.Logs.Reset()
	require.NoError(t, lc.restartLiveAt(t, "2026-11-18T00:00:04Z"))
	logs := ruleLogs(t, lc.Fixture)
	require.Len(t, logs, 1)
	require.Equal(t, "network", logs[0].DistributionType)
	require.Equal(t, "2026-11-14", logs[0].Date)
}

// ruleLog is one error-level line the keeper logged about the limit rules.
type ruleLog struct {
	Level            string `json:"level"`
	Message          string `json:"message"`
	DistributionType string `json:"distribution_type"`
	Date             string `json:"date"`
	Reason           string `json:"reason"`
	Detail           string `json:"detail"`
}

// removedLimitUnavailableEvent is the type of the event a tally whose limit
// rules or summary check failed used to emit. Nothing emits it any more:
// the tally's blocked reasons say so, and the node's log has the error.
const removedLimitUnavailableEvent = "limit_unavailable"

// tallyFaultText is what a blocked tally's line gives in its detail for a
// failure of the limit rules or the summary check: which of the two failed,
// and the error's message, or that it panicked.
func tallyFaultText(source, reason, detail string) string {
	who := "the network's limit rules"
	if source == types.LimitSourceSummaryCheck {
		who = "the network's summary check"
	}
	if reason == types.LimitReasonPanic {
		return who + " panicked"
	}
	return who + " failed: " + detail
}

// tallyFaultLogs are the lines tallies wrote since f.Logs was last reset for
// a tally whose limit rules or summary check failed: the blocked tally's
// line, with limit_unavailable or summary_check_unavailable, in order.
func tallyFaultLogs(t *testing.T, f *keepertest.Fixture) []logLine {
	t.Helper()
	var out []logLine
	for _, l := range blockedLogsAt(t, f, keeper.LogStepTally) {
		if strings.Contains(l.Reasons, types.TallyLimitUnavailable) || strings.Contains(l.Reasons, types.TallySummaryCheckUnavailable) {
			out = append(out, l)
		}
	}
	return out
}

// requireTallyFaultLog checks a blocked tally's line for network/2026-11-14
// round 1: an error, with reasons and the failure's text in its detail.
func requireTallyFaultLog(t *testing.T, l logLine, reasons string, texts ...string) {
	t.Helper()
	require.Equal(t, "error", l.Level)
	require.Equal(t, "network", l.DistributionType)
	require.Equal(t, "2026-11-14", l.Date)
	require.Equal(t, uint32(1), l.Round)
	require.Equal(t, reasons, l.Reasons)
	for _, text := range texts {
		require.Contains(t, l.Detail, text)
	}
}

// ruleLogs are the error-level lines about the limit rules logged since
// f.Logs was last reset by the start-up checks.
func ruleLogs(t *testing.T, f *keepertest.Fixture) []ruleLog {
	t.Helper()
	var out []ruleLog
	for _, line := range strings.Split(f.Logs.String(), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var l ruleLog
		require.NoError(t, json.Unmarshal([]byte(line), &l), line)
		if l.Level == "error" && strings.Contains(l.Message, "limit rules") && !strings.Contains(l.Message, "at a tally") {
			out = append(out, l)
		}
	}
	return out
}

// badRuleCase is limit rules that fail on the first date not yet finalized,
// as genesis import refuses them and a restart logs them. set installs them
// on the chain; types are the types whose limits fail.
type badRuleCase struct {
	set   func(lc *liveChain)
	types []string
	// genesisErr is the error genesis import gives, with want in it.
	genesisErr error
	want       string
}

func badRuleCases(t *testing.T) map[string]badRuleCase {
	onlyNetwork := func(err error, panics bool) func(lc *liveChain) {
		return func(lc *liveChain) {
			lc.Rules.Before = func(id string, _ uint32) error {
				if id != "network" {
					return nil
				}
				if panics {
					panic("rules broken")
				}
				return err
			}
		}
	}
	return map[string]badRuleCase{
		"error": {onlyNetwork(errors.New("rules broken"), false), []string{"network"},
			types.ErrInvalidConfig, `the limit rules fail for distribution type "network" on its first date not yet finalized, 2026-11-14`},
		"panic": {onlyNetwork(nil, true), []string{"network"},
			types.ErrInvalidConfig, `the limit rules fail for distribution type "network" on its first date not yet finalized, 2026-11-14`},
		"uncovered": {func(lc *liveChain) {
			delete(lc.Rules.Types, "network")
			lc.Rules.Uncovered["network"] = true
		}, []string{"network"}, types.ErrInvalidConfig, `no limit rules for distribution type "network"`},
	}
}

// goodRules undoes every badRuleCase.
func goodRules(lc *liveChain) {
	lc.Rules.Before, lc.Rules.Override = nil, nil
	delete(lc.Rules.Uncovered, "network")
	lc.Rules.Types["network"] = []keepertest.Rule{fixedRule(units(10))}
}

// restartCached runs, in a cache that is dropped, the first block of a node
// restarted at when, and returns its context and error.
func (lc *liveChain) restartCached(t *testing.T, when string) (sdk.Context, error) {
	t.Helper()
	lc.SetTypes(lc.Types...)
	lc.ms = newMsgServer(lc.Fixture)
	ctx, _ := lc.Ctx.WithBlockHeight(lc.height + 1).WithBlockTime(at(t, when)).WithEventManager(sdk.NewEventManager()).CacheContext()
	return ctx, lc.Keeper.BeginBlock(ctx)
}

// A chain that has been running restarts with limit rules that fail on a
// type's first date not yet finalized. The first block after the restart
// returns no error and does exactly what it does after a restart with good
// rules: the same events and the same state. The failure is logged once,
// naming the type, the date and the reason, and not again in later blocks.
// Votes for the type fail; other types are unaffected. After a second
// restart with good rules the date moves on to approval.
func TestLimitRulesLoggedAtRestart(t *testing.T) {
	for name, c := range badRuleCases(t) {
		t.Run(name, func(t *testing.T) {
			lc := limitChain(t, 10)
			lc.blockAtString(t, "2026-11-15T00:00:02Z")
			lc.noVotes = true
			const restartAt = "2026-11-15T00:30:00Z"

			goodCtx, err := lc.restartCached(t, restartAt)
			require.NoError(t, err)
			require.Empty(t, ruleLogs(t, lc.Fixture))

			c.set(lc)
			badCtx, err := lc.restartCached(t, restartAt)
			require.NoError(t, err)
			require.Equal(t, goodCtx.EventManager().Events(), badCtx.EventManager().Events(), "the same events")
			goodState, err := lc.Keeper.ExportGenesis(goodCtx)
			require.NoError(t, err)
			badState, err := lc.Keeper.ExportGenesis(badCtx)
			require.NoError(t, err)
			require.Equal(t, goodState, badState, "the same state")

			logs := ruleLogs(t, lc.Fixture)
			var typesLogged []string
			for _, l := range logs {
				require.NotEmpty(t, l.DistributionType, "every log names a type")
				typesLogged = append(typesLogged, l.DistributionType)
				require.Equal(t, "2026-11-14", l.Date)
				require.Contains(t, []string{types.LimitReasonError, types.LimitReasonPanic}, l.Reason)
				require.Contains(t, l.Message, "votes fail")
			}
			require.ElementsMatch(t, c.types, typesLogged, "each failing type once")

			// The restarted node goes on: later blocks log nothing more.
			lc.Logs.Reset()
			lc.blockAtString(t, "2026-11-15T00:30:00Z")
			lc.blockAtString(t, "2026-11-15T01:00:00Z")
			require.Empty(t, ruleLogs(t, lc.Fixture), "logged once per process start")

			_, err = lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "other", totalsOf(6, 3)...)
			require.ErrorIs(t, err, types.ErrLimitUnavailable)
			_, err = queryServer(lc.Fixture).Allocations(lc.Ctx, &types.QueryAllocationsRequest{Date: "2026-11-14"})
			require.ErrorIs(t, err, types.ErrLimitUnavailable, "the query reads the rules as the vote does")

			// Good rules again, at a second restart: the date is approved.
			goodRules(lc)
			_, err = lc.restartCached(t, "2026-11-15T01:30:00Z")
			require.NoError(t, err)
			lc.run(t, at(t, "2026-11-15T02:00:00Z"), at(t, "2026-11-18T00:00:03Z"), time.Hour, nil)
			require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
		})
	}
}

// The same rules refuse at genesis import, with the errors they give there.
func TestLimitRulesRefusedAtGenesis(t *testing.T) {
	for name, c := range badRuleCases(t) {
		t.Run(name, func(t *testing.T) {
			lc := limitChain(t, 10)
			lc.blockAtString(t, "2026-11-15T00:00:02Z")
			gs, err := lc.Keeper.ExportGenesis(lc.Ctx)
			require.NoError(t, err)
			c.set(lc)
			f, err := lc.ImportFresh(t, gs, lc.Bank.BondBalance())
			require.ErrorIs(t, err, c.genesisErr)
			require.ErrorContains(t, err, c.want)
			require.Empty(t, ruleLogs(t, f), "refused, not logged")
		})
	}
}
