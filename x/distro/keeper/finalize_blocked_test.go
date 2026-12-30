package keeper_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// readsAndWrites runs fn with the store traced and returns every key it read with
// a get, each as often as it was read, and its writes and deletes.
func readsAndWrites(t *testing.T, f *keepertest.Fixture, fn func()) (reads []string, writes int) {
	t.Helper()
	var trace bytes.Buffer
	f.Store.SetTracer(&trace)
	fn()
	f.Store.SetTracer(nil)
	dec := json.NewDecoder(&trace)
	for dec.More() {
		var o struct {
			Operation string `json:"operation"`
			Key       []byte `json:"key"`
		}
		require.NoError(t, dec.Decode(&o))
		switch o.Operation {
		case "read":
			reads = append(reads, string(o.Key))
		case "write", "delete":
			writes++
		}
	}
	return reads, writes
}

func readsWithPrefix(reads []string, prefix []byte) int {
	n := 0
	for _, k := range reads {
		if bytes.HasPrefix([]byte(k), prefix) {
			n++
		}
	}
	return n
}

// A date already flagged finalization_blocked that still fails its own
// checks (check 5) stops there: no check across types, no schedule, no
// module totals, nothing written or emitted. Every outcome is as when every
// check ran:
//   - not flagged, with faults from check 5 and from check 6: it is flagged
//     and one EventFinalizationBlocked lists every reason;
//   - flagged, the same faults: nothing written or emitted;
//   - flagged, other faults: nothing written or emitted, the flag kept;
//   - flagged, check 5 passing but check 6 failing: the later checks run, and
//     it stays blocked with nothing written or emitted;
//   - flagged, no fault left: finalized, the flag cleared.
func TestFlaggedBlockedDateStopsAtItsOwnChecks(t *testing.T) {
	f := approvedChain(t, 0)
	approved := at(t, "2026-11-10T00:00:05Z")
	when := at(t, "2026-11-10T01:00:00Z")
	approveByHand(t, f, "network", "2026-11-01", approved, when, 2)
	target := day(t, "2026-11-01")

	var limitCalls, otherLimitCalls, scheduleCalls int
	scheduleFails := false
	f.Rules.Before = func(id string, d uint32) error {
		if id == "network" && d == target {
			limitCalls++
		} else if d == target {
			otherLimitCalls++
		}
		return nil
	}
	f.Rules.BeforeSchedule = func(uint32, bool) error {
		scheduleCalls++
		if scheduleFails {
			return errors.New("no schedule")
		}
		return nil
	}
	reset := func() { limitCalls, otherLimitCalls, scheduleCalls = 0, 0, 0 }
	totalsReads := func(reads []string) int { return readsWithPrefix(reads, types.ModuleTotalsPrefix.Bytes()) }

	// Not flagged, faults from check 5 (the root) and check 6 (the schedule).
	setApprovedRoot(t, f, votetest.Word("other"))
	scheduleFails = true
	ctx := block(t, f, 101, when)
	blocked := eventsOf(ctx, types.EventTypeFinalizationBlocked)
	require.Len(t, blocked, 1)
	require.Equal(t, types.BlockedApprovedRootMismatch+","+types.BlockedLimitUnavailable, attr(t, blocked[0], types.AttributeKeyReasons))
	requireBlockedKeys(t, blocked[0])
	// What explains each reason, the schedule's failure included, is in the
	// node's log line.
	details := blockedDetails(t, f, keeper.LogStepFinalization, "2026-11-01")
	require.Len(t, details, 1)
	require.Equal(t, "it does not match its round's approved root: root,candidate_root; "+
		"the network's limit rules (the date's allocation) failed: no schedule", details[0])
	flagged := distributionOf(t, f, "network", "2026-11-01")
	require.True(t, flagged.FinalizationBlocked)

	// Flagged, the same faults: stops at check 5.
	reset()
	var reads []string
	var writes int
	reads, writes = readsAndWrites(t, f, func() { ctx = block(t, f, 102, when.Add(time.Hour)) })
	require.Empty(t, eventsOf(ctx, types.EventTypeFinalizationBlocked))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	require.Zero(t, writes)
	require.Equal(t, flagged, distributionOf(t, f, "network", "2026-11-01"))
	require.Equal(t, 1, limitCalls, "its own allocation")
	require.Zero(t, otherLimitCalls, "no other type's limits")
	require.Zero(t, scheduleCalls, "no schedule")
	require.Zero(t, totalsReads(reads), "no module totals")
	stopped := len(reads)

	// Flagged, other faults: the root repaired, the total over the limit.
	setApprovedRoot(t, f, nil)
	setTotal(t, f, 1)
	flagged = distributionOf(t, f, "network", "2026-11-01")
	reset()
	reads, writes = readsAndWrites(t, f, func() { ctx = block(t, f, 103, when.Add(2*time.Hour)) })
	require.Empty(t, eventsOf(ctx, types.EventTypeFinalizationBlocked))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	require.Zero(t, writes)
	require.Equal(t, flagged, distributionOf(t, f, "network", "2026-11-01"))
	require.Zero(t, scheduleCalls)
	require.Zero(t, totalsReads(reads))

	// Flagged, check 5 passing, check 6 still failing: the later checks run.
	setTotal(t, f, -1)
	flagged = distributionOf(t, f, "network", "2026-11-01")
	reset()
	reads, writes = readsAndWrites(t, f, func() { ctx = block(t, f, 104, when.Add(3*time.Hour)) })
	require.Empty(t, eventsOf(ctx, types.EventTypeFinalizationBlocked))
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	require.Zero(t, writes)
	require.Equal(t, flagged, distributionOf(t, f, "network", "2026-11-01"))
	require.Equal(t, 1, scheduleCalls, "the day's schedule")
	require.Equal(t, 1, otherLimitCalls, "the other type's allocation")
	require.Equal(t, 1, totalsReads(reads), "the module totals")
	require.Less(t, stopped, len(reads), "a flagged date that stops at check 5 reads less than one that runs every check")

	// Flagged, no fault left: finalized, the flag cleared.
	scheduleFails = false
	ctx = block(t, f, 105, when.Add(4*time.Hour))
	require.Empty(t, eventsOf(ctx, types.EventTypeFinalizationBlocked))
	require.Equal(t, []string{"network/2026-11-01"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	d := distributionOf(t, f, "network", "2026-11-01")
	require.Equal(t, types.StatusFinalized, d.Status)
	require.False(t, d.FinalizationBlocked)
}
