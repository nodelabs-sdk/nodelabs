package keeper_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// limitUnit is the smallest limit the TSC-configured fixtures accept: 18
// base decimals truncated to precision 8.
var limitUnit = math.NewIntWithDecimal(1, 10)

// units is n limit units.
func units(n int64) math.Int { return limitUnit.MulRaw(n) }

// fixedRule is a rule from 1970-01-02 whose allocation is amount on every
// day, with the given reward-type limits: one cycle of a million days, so
// the cycle count stays 0.
func fixedRule(amount math.Int, rtl ...types.RewardTypeLimit) limits.Rule {
	return limits.Rule{
		FromDay:          1,
		Base:             limits.Schedule{OriginDay: 1, CycleAmount: amount.MulRaw(1_000_000), CycleDays: 1_000_000, DecayNumerator: 1, DecayDenominator: 1},
		Shares:           []math.LegacyDec{math.LegacyOneDec()},
		RewardTypeLimits: rtl,
	}
}

// failWith is a keepertest.Rules.Before that makes every call fail with err.
func failWith(err error) func(context.Context, string, uint32, types.AlgorithmVersion) error {
	return func(context.Context, string, uint32, types.AlgorithmVersion) error { return err }
}

// panicWith is a keepertest.Rules.Before that makes every call panic with v.
func panicWith(v any) func(context.Context, string, uint32, types.AlgorithmVersion) error {
	return func(context.Context, string, uint32, types.AlgorithmVersion) error { panic(v) }
}

// allocationNow is a date's allocation as the Limits query reads it now.
func allocationNow(t testing.TB, f *keepertest.Fixture, typ, date string) math.Int {
	t.Helper()
	r, err := queryServer(f).Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: typ, Day: date})
	require.NoError(t, err)
	return r.Allocation
}

// limitChain is a live chain from 2026-11-14 with three voters whose
// network limit is limit units on every date, and whose voters state
// network.node.trust 7 units and network.node.lite 3: 10 units in all.
func limitChain(t *testing.T, limit int64) *liveChain {
	t.Helper()
	lc := newLiveChain(t, "2026-11-14", 3)
	lc.Rules.Types["network"] = []limits.Rule{fixedRule(units(limit))}
	lc.totals = func(string) []types.RewardTypeAmount { return totalsOf(7, 3) }
	return lc
}

// totalsOf is network.node.trust and network.node.lite totals, in units.
func totalsOf(trust, lite int64) []types.RewardTypeAmount {
	return []types.RewardTypeAmount{
		{RewardType: "network.node.trust", Amount: units(trust)},
		{RewardType: "network.node.lite", Amount: units(lite)},
	}
}

// voteFor is v's vote on a network date in its current round for label's
// root with the given totals.
func (lc *liveChain) voteFor(t *testing.T, ctx sdk.Context, v voter, date, label string, totals ...types.RewardTypeAmount) (*types.MsgVote, error) {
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
		if attr(t, e, types.AttributeKeyDistributionType) == "network" && attr(t, e, types.AttributeKeyDay) == date {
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
// at the next tally, and the approval carries the limits it was checked
// against.
func TestLimitLoweredAfterVote(t *testing.T) {
	lc := limitChain(t, 10)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	require.Equal(t, 3, lc.votesOn(t, "2026-11-14"))
	lc.noVotes = true
	oldRoot := hex.EncodeToString(lc.rootTallyRoot(t, "2026-11-14"))

	lc.Rules.Types["network"] = []limits.Rule{fixedRule(units(9))}
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:02Z"), time.Hour, nil)
	ctx := lc.blockAtString(t, "2026-11-18T00:00:02Z")
	runs := eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
	require.Len(t, runs, 1)
	require.Equal(t, "false", attr(t, runs[0], types.AttributeKeyApproved))
	require.Equal(t, types.LimitCheckOver, attr(t, runs[0], types.AttributeKeyLimitCheck))
	require.Equal(t, oldRoot, attr(t, runs[0], types.AttributeKeyLimitRoot))
	require.Empty(t, eventsOf(ctx, types.EventTypeLimitUnavailable))
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusVoting, d.Status)
	require.Equal(t, at(t, "2026-11-18T01:00:02Z"), d.NextTallyTime, "tallied again after the interval")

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
	require.Equal(t, units(9).String(), attr(t, approved[0], types.AttributeKeyAllocation))
	require.Equal(t, "1", attr(t, approved[0], types.AttributeKeyAlgorithmVersion))
	require.Equal(t, "", attr(t, approved[0], types.AttributeKeyRewardTypeLimits))
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
}

// rootTallyRoot is the one root voted on a network date's current round.
func (lc *liveChain) rootTallyRoot(t *testing.T, date string) []byte {
	t.Helper()
	var roots [][]byte
	d := lc.dist(t, date)
	require.NoError(t, lc.Keeper.VotedRoots.Walk(lc.Ctx, collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, []byte]("network", d.Day, d.Round),
		func(k collections.Quad[string, uint32, uint32, []byte], _ types.VotedRoot) (bool, error) {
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
	require.Equal(t, at(t, "2026-11-21T00:00:02Z"), d.ChallengePeriodEndTime)
	return lc
}

// A limit lowered after approval blocks finalization, reported once with
// the limits read; the date stays APPROVED. An upheld challenge and a reset
// reopen voting, where the over-limit root can no longer be voted, and a
// root within the new limit is approved and finalized with the limits used.
func TestLimitLoweredAfterApproval(t *testing.T) {
	lc := approvedLimitChain(t)
	lc.Rules.Types["network"] = []limits.Rule{fixedRule(units(9))}
	blocked := lc.runCollect(t, "2026-11-18T01:00:02Z", "2026-11-21T06:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
	require.Len(t, blocked, 1, "reported once")
	require.Equal(t, types.BlockedAllocationExceeded, attr(t, blocked[0], types.AttributeKeyReason))
	require.Equal(t, units(10).String(), attr(t, blocked[0], types.AttributeKeyRewardTotal))
	require.Equal(t, units(9).String(), attr(t, blocked[0], types.AttributeKeyAllocation))
	require.Equal(t, "1", attr(t, blocked[0], types.AttributeKeyAlgorithmVersion))
	_, hasReason := blocked[0].GetAttribute(types.AttributeKeyLimitReason)
	require.False(t, hasReason, "the limits were read")
	d := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusApproved, d.Status)
	require.True(t, d.FinalizationBlocked)

	ctx := lc.tx(t, "2026-11-21T06:30:00Z")
	lc.uphold(t, ctx, lc.file(t, ctx, "2026-11-14"))
	require.NoError(t, lc.reset(ctx, "2026-11-14", "the limit was lowered"))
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
	require.Equal(t, units(9).String(), attr(t, finalized[0], types.AttributeKeyAllocation))
	require.Equal(t, units(9).String(), attr(t, finalized[0], types.AttributeKeyRewardTotal))
	require.Equal(t, "1", attr(t, finalized[0], types.AttributeKeyAlgorithmVersion))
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
	lc.Rules.Types["network"] = []limits.Rule{fixedRule(units(10))}
	for _, v := range lc.voters {
		_, err = lc.voteFor(t, ctx, v, "2026-11-14", "r", totalsOf(7, 3)...)
		require.NoError(t, err)
	}
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:03Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)

	lc.Rules.Types["network"] = []limits.Rule{fixedRule(units(9))}
	blocked := lc.runCollect(t, "2026-11-18T01:00:02Z", "2026-11-21T03:00:02Z", types.EventTypeFinalizationBlocked, "2026-11-14")
	require.Len(t, blocked, 1)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)

	lc.Rules.Types["network"] = []limits.Rule{fixedRule(units(11))}
	ctx = lc.blockAtString(t, "2026-11-21T03:00:02Z")
	finalized := eventsFor(t, ctx, types.EventTypeDistributionFinalized, "2026-11-14")
	require.Len(t, finalized, 1, "finalized with no reset")
	require.Equal(t, units(11).String(), attr(t, finalized[0], types.AttributeKeyAllocation))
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
	lc.Rules.Types["network"] = []limits.Rule{fixedRule(math.ZeroInt())}
	calls := 0
	lc.Rules.Before = func(context.Context, string, uint32, types.AlgorithmVersion) error { calls++; panic("not asked") }

	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0))
	require.NoError(t, err)
	d = lc.dist(t, "2026-11-14")
	require.Equal(t, math.NewInt(5), d.AmountClaimed)

	// One base unit more than the total is refused...
	over := d
	over.AmountClaimed = math.NewInt(6)
	setDistribution(t, lc.Fixture, over)
	_, err = lc.claim(t, "2026-11-22T10:01:00Z", tr.claim(r, 1))
	require.ErrorIs(t, err, types.ErrClaimExceedsTotal)
	// ...and exactly the total is paid.
	setDistribution(t, lc.Fixture, d)
	_, err = lc.claim(t, "2026-11-22T10:02:00Z", tr.claim(r, 1))
	require.NoError(t, err)
	d = lc.dist(t, "2026-11-14")
	require.Equal(t, d.Summary.RewardTotal, d.AmountClaimed)
	require.Equal(t, types.StatusClosed, d.Status)
	require.Equal(t, math.NewInt(10), balance(lc.Fixture, r))
	require.Zero(t, calls, "claims never ask the rules")
}

// Rules that fail, at the vote, the tally and finalization, each way they
// can: an error, ErrUnsupportedAlgorithmVersion plain or wrapped, and a
// panic. The vote fails with the error for the reason; no block fails; the
// tally approves nothing, reports limit_unavailable with the reason and
// detail (none for a panic) and moves its next tally by the interval;
// finalization is blocked once with the same reason; and the date approves
// and finalizes, with no reset, once the rules work again.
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

// panickyDecimals is working rules whose Decimals panics.
type panickyDecimals struct{ types.LimitRules }

func (panickyDecimals) Decimals() uint32 { panic("Decimals") }

// workingCopy is a copy of the chain's rules, without its hooks.
func workingCopy(lc *liveChain) *keepertest.Rules {
	return &keepertest.Rules{Rules: lc.Rules.Rules, Uncovered: lc.Rules.Uncovered}
}

func TestLimitRulesFailing(t *testing.T) {
	for name, c := range map[string]struct {
		before func(context.Context, string, uint32, types.AlgorithmVersion) error
		is     error
		reason string
		detail string
		// override, when set, gives the keeper other rules (Rules.Override).
		override func(lc *liveChain) types.LimitRules
	}{
		"error":                       {failWith(errors.New("rules broken")), types.ErrLimitUnavailable, types.LimitReasonError, "rules broken", nil},
		"unsupported":                 {failWith(types.ErrUnsupportedAlgorithmVersion), types.ErrUnsupportedAlgorithmVersion, types.LimitReasonUnsupportedVersion, "1", nil},
		"unsupported wrapped":         {failWith(fmt.Errorf("waiting for an upgrade: %w", types.ErrUnsupportedAlgorithmVersion)), types.ErrUnsupportedAlgorithmVersion, types.LimitReasonUnsupportedVersion, "1", nil},
		"panic":                       {panicWith("secret from the rules"), types.ErrLimitUnavailable, types.LimitReasonPanic, "", nil},
		"out-of-gas panic in a block": {panicWith(storetypes.ErrorOutOfGas{Descriptor: "rules"}), types.ErrLimitUnavailable, types.LimitReasonPanic, "", nil},
		// Methods of a value the rules returned run under the recover too.
		"error whose Error panics":  {failWith(panickyError{panicIn: "Error"}), types.ErrLimitUnavailable, types.LimitReasonPanic, "", nil},
		"error whose Unwrap panics": {failWith(panickyError{panicIn: "Unwrap"}), types.ErrLimitUnavailable, types.LimitReasonPanic, "", nil},
		"error whose Is panics":     {failWith(panickyIsError{}), types.ErrLimitUnavailable, types.LimitReasonPanic, "", nil},
		"a 1 MiB error":             {failWith(errors.New(strings.Repeat("x", 1<<20))), types.ErrLimitUnavailable, types.LimitReasonError, strings.Repeat("x", types.MaxLimitDetailBytes), nil},
		"Decimals panics": {nil, types.ErrLimitUnavailable, types.LimitReasonPanic, "", func(lc *liveChain) types.LimitRules {
			return panickyDecimals{workingCopy(lc)}
		}},
		// A nil entry is a version with no rules, not a crash.
		"Versioned with a nil entry": {nil, types.ErrUnsupportedAlgorithmVersion, types.LimitReasonUnsupportedVersion, "1", func(lc *liveChain) types.LimitRules {
			return limits.Versioned{1: nil, 2: workingCopy(lc)}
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
			require.ErrorIs(t, err, c.is)
			if c.is == types.ErrLimitUnavailable {
				require.NotErrorIs(t, err, types.ErrUnsupportedAlgorithmVersion)
			}
			le, ok := types.AsLimitError(err)
			require.True(t, ok)
			require.Equal(t, c.reason, le.Reason)
			require.Equal(t, c.detail, le.Detail)
			require.NotContains(t, err.Error(), "secret")

			// The tally.
			lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:02Z"), time.Hour, nil)
			ctx := lc.blockAtString(t, "2026-11-18T00:00:02Z")
			runs := eventsFor(t, ctx, types.EventTypeTallyRun, "2026-11-14")
			require.Len(t, runs, 1)
			require.Equal(t, "false", attr(t, runs[0], types.AttributeKeyApproved))
			require.Equal(t, types.LimitCheckUnavailable, attr(t, runs[0], types.AttributeKeyLimitCheck))
			unavailable := eventsFor(t, ctx, types.EventTypeLimitUnavailable, "2026-11-14")
			require.Len(t, unavailable, 1)
			require.Equal(t, c.reason, attr(t, unavailable[0], types.AttributeKeyReason))
			require.Equal(t, c.detail, attr(t, unavailable[0], types.AttributeKeyDetail))
			d := lc.dist(t, "2026-11-14")
			require.Equal(t, types.StatusVoting, d.Status)
			require.Equal(t, at(t, "2026-11-18T01:00:02Z"), d.NextTallyTime, "tallied again after the interval")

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
			// answer it either, schedule_unavailable is listed too (D-165).
			require.Contains(t, strings.Split(attr(t, blocked[0], types.AttributeKeyReason), ","), types.BlockedLimitUnavailable)
			require.Equal(t, c.reason, attr(t, blocked[0], types.AttributeKeyLimitReason))
			require.Equal(t, c.detail, attr(t, blocked[0], types.AttributeKeyLimitDetail))
			_, hasAllocation := blocked[0].GetAttribute(types.AttributeKeyAllocation)
			require.False(t, hasAllocation, "no limits were read")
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

// Rules that write state through the context they are given leave nothing
// behind, on a transaction's path, in a block and in a query.
func TestLimitRulesWritesDropped(t *testing.T) {
	lc := limitChain(t, 10)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	lc.noVotes = true
	calls := 0
	lc.Rules.Before = func(ctx context.Context, _ string, _ uint32, _ types.AlgorithmVersion) error {
		calls++
		return lc.Keeper.Snapshots.Set(ctx, 1, types.Snapshot{Day: 1, Height: 1})
	}
	written := func() bool {
		has, err := lc.Keeper.Snapshots.Has(lc.Ctx, 1)
		require.NoError(t, err)
		return has
	}
	for _, v := range lc.voters {
		_, err := lc.voteFor(t, lc.Ctx, v, "2026-11-14", "other", totalsOf(6, 3)...)
		require.NoError(t, err)
	}
	require.False(t, written(), "vote")
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:03Z"), time.Hour, nil)
	require.Equal(t, types.StatusApproved, lc.dist(t, "2026-11-14").Status)
	require.False(t, written(), "tally")
	lc.run(t, at(t, "2026-11-18T01:00:02Z"), at(t, "2026-11-21T01:00:02Z"), time.Hour, nil)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
	require.False(t, written(), "finalization")
	allocationNow(t, lc.Fixture, "network", "2026-11-20")
	require.False(t, written(), "query")
	require.Greater(t, calls, 4)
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
			// Rules that use up the meter themselves.
			lc.Rules.Before = func(ctx context.Context, _ string, _ uint32, _ types.AlgorithmVersion) error {
				sdk.UnwrapSDKContext(ctx).GasMeter().ConsumeGas(1<<40, "rules")
				return nil
			}
			require.Panics(t, func() {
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
// with ErrUnsupportedFormatVersion after the active-version check, while a
// vote stating another version fails with ErrWrongFormatVersion. (A claim
// under a stored version it does not support fails the same way:
// TestClaimStoredRecordFaults.)
func TestUnsupportedFormatVersion(t *testing.T) {
	lc := limitChain(t, 10)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	lc.noVotes = true
	lc.tx(t, "2026-11-15T06:00:00Z")
	// An upgrade schedules version 2 from Nov 16, which this code does not
	// support.
	lc.Formats.Override = types.TreeFormatSchedule{{FirstDay: 0, Version: 1}, {FirstDay: day(t, "2026-11-16"), Version: 2}}
	lc.SetTypes(lc.Types...)
	lc.ms = newMsgServer(lc.Fixture)
	lc.run(t, at(t, "2026-11-15T07:00:02Z"), at(t, "2026-11-17T01:00:02Z"), time.Hour, nil)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-16").Status)

	vote := func(version, format uint32) error {
		v := lc.voters[0]
		m := votetest.New(v.agent, "network", "2026-11-16", 1, version, snapshotOf(t, lc.Fixture, "2026-11-16").Height, "f",
			totalsOf(7, 3)...)
		m.Summary.TreeFormatVersion = format
		_, err := lc.ms.Vote(lc.Ctx, votetest.Seal(m, voteChain, 3))
		return err
	}
	require.ErrorIs(t, vote(2, 2), types.ErrWrongAlgorithmVersion, "the active-version check comes first")
	require.ErrorIs(t, vote(1, 1), types.ErrWrongFormatVersion)
	// A summary in version 2 cannot even be built by this code, and the
	// vote fails before it would be.
	require.ErrorIs(t, vote(1, 2), types.ErrUnsupportedFormatVersion)

	q := queryServer(lc.Fixture)
	tf, err := q.TreeFormatVersion(lc.Ctx, &types.QueryTreeFormatVersionRequest{Day: "2026-11-16"})
	require.NoError(t, err)
	require.Equal(t, &types.QueryTreeFormatVersionResponse{TreeFormatVersion: 2, Supported: false}, tf)
	inUse, err := q.TreeFormatVersionsInUse(lc.Ctx, &types.QueryTreeFormatVersionsInUseRequest{})
	require.NoError(t, err)
	require.Equal(t, []types.TreeFormatVersionInUse{{TreeFormatVersion: 1, Supported: true}, {TreeFormatVersion: 2, Supported: false}},
		inUse.Versions)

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
	has, err := lc.Keeper.TallyRecords.Has(lc.Ctx, collections.Join3("network", day(t, date), uint32(1)))
	require.NoError(t, err)
	return has
}

// SupportedAlgorithmVersions asks the rules, for each version, on each
// type's first date under it, and reports the first failure with its reason
// and where it was found; a type with no date under a version is skipped.
// The Limits query fails with the error for the reason.
func TestSupportedAlgorithmVersionsAndLimits(t *testing.T) {
	f := lifecycle(t)
	ts := lifecycleTypes(t, "2026-11-14")
	ts[1].EndDay = day(t, "2026-11-22") // staking has no date under versions 3 to 5
	f.SetTypes(ts...)
	block(t, f, 10, at(t, "2026-11-14T10:00:00Z"))
	ms := newMsgServer(f)
	for _, v := range []struct {
		version uint32
		from    string
	}{{2, "2026-11-20"}, {3, "2026-11-25"}, {4, "2026-11-28"}, {5, "2026-12-01"}} {
		_, err := ms.RegisterAlgorithmVersion(f.Ctx, &types.MsgRegisterAlgorithmVersion{Authority: f.Authority, Version: v.version,
			EffectiveDay: v.from})
		require.NoError(t, err)
	}
	f.Rules.Before = func(_ context.Context, id string, _ uint32, v types.AlgorithmVersion) error {
		switch {
		case v.Version == 2 && id == "staking":
			panic("staking broke")
		case v.Version == 3:
			return types.ErrUnsupportedAlgorithmVersion
		case v.Version == 4 && id == "network":
			return errors.New("network broke")
		case v.Version == 5 && id == "staking":
			return errors.New("never asked: staking has ended")
		}
		return nil
	}
	q := queryServer(f)
	res, err := q.SupportedAlgorithmVersions(f.Ctx, &types.QuerySupportedAlgorithmVersionsRequest{})
	require.NoError(t, err)
	type row struct {
		version        uint32
		limits         bool
		reason, detail string
		typ, date      string
	}
	var got []row
	for _, s := range res.Versions {
		got = append(got, row{s.AlgorithmVersion.Version, s.LimitsSupported, s.LimitsReason, s.LimitsDetail, s.LimitsDistributionType, s.LimitsDay})
	}
	require.Equal(t, []row{
		{1, true, "", "", "", ""},
		{2, false, types.LimitReasonPanic, "", "staking", "2026-11-20"},
		{3, false, types.LimitReasonUnsupportedVersion, "3", "network", "2026-11-25"},
		{4, false, types.LimitReasonError, "network broke", "network", "2026-11-28"},
		{5, true, "", "", "", ""},
	}, got)

	page, err := q.SupportedAlgorithmVersions(f.Ctx, &types.QuerySupportedAlgorithmVersionsRequest{Pagination: &query.PageRequest{Limit: 2}})
	require.NoError(t, err)
	require.Len(t, page.Versions, 2)
	require.NotEmpty(t, page.Pagination.NextKey)

	limitsErr := func(typ, date string) error {
		_, err := q.Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: typ, Day: date})
		return err
	}
	require.NoError(t, limitsErr("network", "2026-11-20"))
	require.ErrorIs(t, limitsErr("staking", "2026-11-21"), types.ErrLimitUnavailable)
	require.ErrorIs(t, limitsErr("network", "2026-11-26"), types.ErrUnsupportedAlgorithmVersion)
	require.ErrorIs(t, limitsErr("network", "2026-11-29"), types.ErrLimitUnavailable)
	require.ErrorContains(t, limitsErr("network", "2026-11-29"), "network broke")
	require.ErrorIs(t, limitsErr("staking", "2026-11-26"), types.ErrDistributionNotFound, "after staking's last date")
}

// The start-up check reads each type's limits on its first date not yet
// finalized (here, with nothing finalized, its first date): it passes
// when the rules answer ErrUnsupportedAlgorithmVersion, plain or wrapped,
// and logs any other failure, a panic included, at a restart. Genesis import asks
// the rules only for the types' first dates, never for the distributions it
// imports.
func TestStartupLimitCoverage(t *testing.T) {
	for name, c := range map[string]struct {
		before func(context.Context, string, uint32, types.AlgorithmVersion) error
		ok     bool
	}{
		"unsupported":         {failWith(types.ErrUnsupportedAlgorithmVersion), true},
		"unsupported wrapped": {failWith(fmt.Errorf("later: %w", types.ErrUnsupportedAlgorithmVersion)), true},
		"error":               {failWith(errors.New("rules broken")), false},
		"panic":               {panicWith("rules broken"), false},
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
				require.Equal(t, "2026-11-14", l.Day)
			}
		})
	}

	lc := approvedLimitChain(t)
	lc.run(t, at(t, "2026-11-18T01:00:02Z"), at(t, "2026-11-22T00:00:02Z"), time.Hour, nil)
	gs, err := lc.Keeper.ExportGenesis(lc.Ctx)
	require.NoError(t, err)
	require.Greater(t, len(gs.Distributions), 10)
	f := keepertest.NewFixture(t)
	f.Rules.BaseDecimals = lc.Rules.BaseDecimals
	f.Rules.Precision, f.Rules.Emission = lc.Rules.Precision, lc.Rules.Emission
	f.Rules.Types = lc.Rules.Types
	var asked []string
	f.Rules.Before = func(_ context.Context, id string, d uint32, _ types.AlgorithmVersion) error {
		asked = append(asked, id+"/"+types.DateFromDay(d))
		return nil
	}
	f.SetTypes(lc.Types...)
	f.Ctx = f.Ctx.WithChainID(voteChain)
	f.Bank.Fund(keepertest.ModuleAddress(types.ModuleName).String(), lc.Bank.ModuleBalance()...)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	// Each type's allocation and reward-type limits, on its first date not
	// yet finalized only: network finalized 2026-11-14, staking nothing.
	require.Equal(t, []string{"network/2026-11-15", "network/2026-11-15", "staking/2026-11-14", "staking/2026-11-14"}, asked)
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
	require.NotContains(t, strings.ToLower(string(bz)), "reward_type_limits")
	require.NotContains(t, strings.ToLower(string(bz)), "rewardtypelimits")
}

// A type added in code whose first date no algorithm version covers yet
// passes the limit-coverage check: the network is waiting for a version,
// as votes on the date report.
func TestStartupLimitCoverageWithNoVersion(t *testing.T) {
	f := keepertest.NewFixture(t)
	tscRules(f)
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, EffectiveDay: day(t, "2026-12-31")}}
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	block(t, f, 1, at(t, "2026-11-14T10:00:00Z"))
	asked := 0
	f.Rules.Before = func(context.Context, string, uint32, types.AlgorithmVersion) error { asked++; return nil }
	f.SetTypes(lifecycleTypes(t, "2026-11-15")...)
	block(t, f, 2, at(t, "2026-11-14T10:00:05Z"))
	require.Zero(t, asked)
	_, err := queryServer(f).Limits(f.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-15"})
	require.ErrorIs(t, err, types.ErrLimitUnavailable)
	require.ErrorContains(t, err, "no algorithm version covers 2026-11-15")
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
func ruleFrom(t *testing.T, date string) limits.Rule {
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
		s, err := lc.Keeper.DistributionTypeStates.Get(lc.Ctx, "network")
		require.NoError(t, err)
		require.Equal(t, day(t, "2026-11-14"), s.LastFinalizedDay)
		return lc
	}
	t.Run("rules begin after the finalized dates", func(t *testing.T) {
		lc := newChain(t)
		lc.Rules.Types["network"] = []limits.Rule{ruleFrom(t, "2026-11-15")}
		lc.Logs.Reset()
		require.NoError(t, lc.restartLiveAt(t, "2026-11-22T00:00:03Z"))
		require.Empty(t, ruleLogs(t, lc.Fixture))
	})
	t.Run("rules miss the first date not yet finalized", func(t *testing.T) {
		lc := newChain(t)
		lc.Rules.Types["network"] = []limits.Rule{ruleFrom(t, "2026-11-16")}
		lc.Logs.Reset()
		require.NoError(t, lc.restartLiveAt(t, "2026-11-22T00:00:03Z"))
		logs := ruleLogs(t, lc.Fixture)
		require.Len(t, logs, 1)
		require.Equal(t, "network", logs[0].DistributionType)
		require.Equal(t, "2026-11-15", logs[0].Day)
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
		lc.Rules.Types["network"] = []limits.Rule{fixedRule(units(10))}
		lc.totals = func(string) []types.RewardTypeAmount { return totalsOf(7, 3) }
		lc.blockAtString(t, "2026-11-15T00:00:02Z")
		lc.noVotes = true
		return lc
	}
	historyDropped := func(_ context.Context, id string, _ uint32, _ types.AlgorithmVersion) error {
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
	require.Equal(t, "2026-11-14", logs[0].Day)
}

// Limit rules whose Decimals panics refuse genesis import with an error, are
// logged at a restart, and make the queries answer with an error: none of
// them crashes.
func TestLimitRulesDecimalsPanicAtStartupAndQueries(t *testing.T) {
	lc := approvedLimitChain(t)
	gs, err := lc.Keeper.ExportGenesis(lc.Ctx)
	require.NoError(t, err)

	lc.Rules.Override = panickyDecimals{workingCopy(lc)}
	q := queryServer(lc.Fixture)
	_, err = q.Limits(lc.Ctx, &types.QueryLimitsRequest{DistributionType: "network", Day: "2026-11-20"})
	require.ErrorIs(t, err, types.ErrLimitUnavailable)
	le, ok := types.AsLimitError(err)
	require.True(t, ok)
	require.Equal(t, types.LimitReasonPanic, le.Reason)
	res, err := q.SupportedAlgorithmVersions(lc.Ctx, &types.QuerySupportedAlgorithmVersionsRequest{})
	require.NoError(t, err)
	require.False(t, res.Versions[0].LimitsSupported)
	require.Equal(t, types.LimitReasonPanic, res.Versions[0].LimitsReason)

	lc.Logs.Reset()
	require.NoError(t, lc.restartLiveAt(t, "2026-11-18T00:00:04Z"))
	logs := ruleLogs(t, lc.Fixture)
	require.NotEmpty(t, logs)
	require.Equal(t, "decimals", logs[0].Reason)
	require.Contains(t, logs[0].Detail, "the limit rules panicked when asked for their decimals")

	f := keepertest.NewFixture(t)
	f.Rules.Override = panickyDecimals{workingCopy(lc)}
	f.SetTypes(lc.Types...)
	f.Ctx = f.Ctx.WithChainID(voteChain)
	f.Bank.Fund(keepertest.ModuleAddress(types.ModuleName).String(), lc.Bank.ModuleBalance()...)
	err = f.Keeper.InitGenesis(f.Ctx, gs)
	require.ErrorIs(t, err, types.ErrInvalidLimitRule)
	require.ErrorContains(t, err, "the limit rules panicked when asked for their decimals")
}

// hugeIDRules is working rules whose reward-type limit names a 1 MiB
// reward type id.
type hugeIDRules struct{ *keepertest.Rules }

func (r hugeIDRules) RewardTypeLimits(context.Context, string, uint32, types.AlgorithmVersion) ([]types.RewardTypeLimit, error) {
	return []types.RewardTypeLimit{{ID: "group", Share: math.LegacyOneDec(), RewardTypes: []string{strings.Repeat("y", 1<<20)}}}, nil
}

// The detail the module builds from text the rules supplied, here a 1 MiB
// reward type id its validation quotes, is cut as the rules' own errors
// are: at the vote and in the tally's event.
func TestLimitDetailFromRuleTextBounded(t *testing.T) {
	lc := limitChain(t, 10)
	lc.blockAtString(t, "2026-11-15T00:00:02Z")
	lc.noVotes = true
	lc.Rules.Override = hugeIDRules{workingCopy(lc)}
	_, err := lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "other", totalsOf(7, 3)...)
	require.ErrorIs(t, err, types.ErrLimitUnavailable)
	le, ok := types.AsLimitError(err)
	require.True(t, ok)
	require.Equal(t, types.LimitReasonError, le.Reason)
	require.NotEmpty(t, le.Detail)
	require.LessOrEqual(t, len(le.Detail), types.MaxLimitDetailBytes)
	require.Less(t, len(err.Error()), 1024)

	lc.Rules.Override = nil
	for _, v := range lc.voters {
		_, err := lc.voteFor(t, lc.Ctx, v, "2026-11-14", "other", totalsOf(7, 3)...)
		require.NoError(t, err)
	}
	lc.Rules.Override = hugeIDRules{workingCopy(lc)}
	lc.run(t, at(t, "2026-11-15T01:00:02Z"), at(t, "2026-11-18T00:00:02Z"), time.Hour, nil)
	ctx := lc.blockAtString(t, "2026-11-18T00:00:02Z")
	unavailable := eventsFor(t, ctx, types.EventTypeLimitUnavailable, "2026-11-14")
	require.Len(t, unavailable, 1)
	detail := attr(t, unavailable[0], types.AttributeKeyDetail)
	require.NotEmpty(t, detail)
	require.LessOrEqual(t, len(detail), types.MaxLimitDetailBytes)
}

// ruleLog is one error-level line the keeper logged about the limit rules.
type ruleLog struct {
	Level            string `json:"level"`
	Message          string `json:"message"`
	DistributionType string `json:"distribution_type"`
	Day              string `json:"day"`
	Reason           string `json:"reason"`
	Detail           string `json:"detail"`
}

// ruleLogs are the error-level lines about the limit rules logged since
// f.Logs was last reset.
func ruleLogs(t *testing.T, f *keepertest.Fixture) []ruleLog {
	t.Helper()
	var out []ruleLog
	for _, line := range strings.Split(f.Logs.String(), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var l ruleLog
		require.NoError(t, json.Unmarshal([]byte(line), &l), line)
		if l.Level == "error" && strings.Contains(l.Message, "limit rules") {
			out = append(out, l)
		}
	}
	return out
}

// badRuleCase is limit rules that fail on the first date not yet finalized,
// as genesis import refuses them and a restart logs them. set installs them
// on the chain; types are the types whose limits fail; decimals says the
// decimals check fails too.
type badRuleCase struct {
	set      func(lc *liveChain)
	types    []string
	decimals bool
	// genesisErr is the error genesis import gives, with want in it.
	genesisErr error
	want       string
}

func badRuleCases(t *testing.T) map[string]badRuleCase {
	onlyNetwork := func(err error, panics bool) func(lc *liveChain) {
		return func(lc *liveChain) {
			lc.Rules.Before = func(_ context.Context, id string, _ uint32, _ types.AlgorithmVersion) error {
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
		"error": {onlyNetwork(errors.New("rules broken"), false), []string{"network"}, false,
			types.ErrInvalidTypeConfig, `the limit rules do not cover distribution type "network"`},
		"panic": {onlyNetwork(nil, true), []string{"network"}, false,
			types.ErrInvalidTypeConfig, `the limit rules do not cover distribution type "network"`},
		"other decimals": {func(lc *liveChain) {
			c := workingCopy(lc)
			c.BaseDecimals = 6
			lc.Rules.Override = c
		}, []string{"network", "staking"}, true, types.ErrInvalidLimitRule, mismatch(6, 18)},
		"Decimals panics": {func(lc *liveChain) { lc.Rules.Override = panickyDecimals{workingCopy(lc)} },
			[]string{"network", "staking"}, true, types.ErrInvalidLimitRule, "the limit rules panicked when asked for their decimals"},
		"another type's reward type": {func(lc *liveChain) {
			lc.Rules.Types["network"] = []limits.Rule{fixedRule(units(10),
				types.RewardTypeLimit{ID: "g", Share: math.LegacyOneDec(), RewardTypes: []string{"staking.standard"}})}
		}, []string{"network"}, false, types.ErrInvalidTypeConfig, `names "staking.standard", which is not a reward type of "network"`},
	}
}

// goodRules undoes every badRuleCase.
func goodRules(lc *liveChain) {
	lc.Rules.Before, lc.Rules.Override = nil, nil
	lc.Rules.Types["network"] = []limits.Rule{fixedRule(units(10))}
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
			decimalsLogged := 0
			for _, l := range logs {
				if l.DistributionType == "" {
					decimalsLogged++
					require.Equal(t, "decimals", l.Reason)
					require.NotEmpty(t, l.Detail)
					continue
				}
				typesLogged = append(typesLogged, l.DistributionType)
				require.Equal(t, "2026-11-14", l.Day)
				require.Contains(t, []string{types.LimitReasonError, types.LimitReasonPanic}, l.Reason)
				require.Contains(t, l.Message, "votes fail")
			}
			require.ElementsMatch(t, c.types, typesLogged, "each failing type once")
			if c.decimals {
				require.Equal(t, 1, decimalsLogged)
			} else {
				require.Zero(t, decimalsLogged)
			}

			// The restarted node goes on: later blocks log nothing more.
			lc.Logs.Reset()
			lc.blockAtString(t, "2026-11-15T00:30:00Z")
			lc.blockAtString(t, "2026-11-15T01:00:00Z")
			require.Empty(t, ruleLogs(t, lc.Fixture), "logged once per process start")

			_, err = lc.voteFor(t, lc.Ctx, lc.voters[0], "2026-11-14", "other", totalsOf(6, 3)...)
			require.ErrorIs(t, err, types.ErrLimitUnavailable)
			q := queryServer(lc.Fixture)
			if len(c.types) == 1 {
				_, err = q.Limits(lc.Ctx, &types.QueryLimitsRequest{DistributionType: "staking", Day: "2026-11-14"})
				require.NoError(t, err, "other types are unaffected")
			}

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
			f := keepertest.NewFixture(t)
			f.Rules.BaseDecimals = lc.Rules.BaseDecimals
			f.Rules.Precision, f.Rules.Emission = lc.Rules.Precision, lc.Rules.Emission
			f.Rules.Types = lc.Rules.Types
			f.Rules.Before, f.Rules.Override = lc.Rules.Before, lc.Rules.Override
			f.SetTypes(lc.Types...)
			f.Ctx = f.Ctx.WithChainID(voteChain)
			f.Bank.Fund(keepertest.ModuleAddress(types.ModuleName).String(), lc.Bank.ModuleBalance()...)
			err = f.Keeper.InitGenesis(f.Ctx, gs)
			require.ErrorIs(t, err, c.genesisErr)
			require.ErrorContains(t, err, c.want)
			require.Empty(t, ruleLogs(t, f), "refused, not logged")
		})
	}
}
