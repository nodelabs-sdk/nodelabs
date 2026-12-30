package keeper_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// keysRead runs fn with the store traced and returns the keys it read by
// get.
func keysRead(t testing.TB, f *keepertest.Fixture, fn func()) [][]byte {
	t.Helper()
	var trace bytes.Buffer
	f.Store.SetTracer(&trace)
	fn()
	f.Store.SetTracer(nil)
	var keys [][]byte
	dec := json.NewDecoder(&trace)
	for dec.More() {
		var o struct {
			Operation string `json:"operation"`
			Key       []byte `json:"key"`
		}
		require.NoError(t, dec.Decode(&o))
		if o.Operation == "read" {
			keys = append(keys, o.Key)
		}
	}
	return keys
}

// A date waiting only on finalization.min_interval reads the date before it
// and not its own round record: the round record is read only once the
// spacing has passed (finalizeIfDue, check 5 after check 4). Network Nov 1
// is finalized at 01:00 with a 12-hour spacing; Nov 2, past its challenge
// period at 02:00, waits until 13:00. The block at 02:00 reads no round
// record; the block at 13:00 reads Nov 2's and finalizes it.
func TestFinalizeSpacingWaitReadsNoRoundRecord(t *testing.T) {
	f := approvedChain(t, 12*time.Hour)
	approved := at(t, "2026-11-10T00:00:05Z")
	approveByHand(t, f, "network", "2026-11-01", approved, at(t, "2026-11-10T01:00:00Z"), 1)
	approveByHand(t, f, "network", "2026-11-02", approved, at(t, "2026-11-10T02:00:00Z"), 1)
	block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
	require.Equal(t, day(t, "2026-11-01"), lastFinalizedDay(t, f, "network"))

	roundKey := func(date string) []byte {
		k, err := collections.EncodeKeyWithPrefix(types.DistributionRoundsPrefix,
			collections.TripleKeyCodec(collections.StringKey, collections.Uint32Key, collections.Uint32Key),
			collections.Join3("network", day(t, date), uint32(1)))
		require.NoError(t, err)
		return k
	}
	prevKey, err := collections.EncodeKeyWithPrefix(types.DistributionsPrefix,
		collections.PairKeyCodec(collections.StringKey, collections.Uint32Key), collections.Join("network", day(t, "2026-11-01")))
	require.NoError(t, err)
	has := func(keys [][]byte, k []byte) bool {
		for _, x := range keys {
			if bytes.Equal(x, k) {
				return true
			}
		}
		return false
	}
	var ctx = f.Ctx
	keys := keysRead(t, f, func() { ctx = block(t, f, 102, at(t, "2026-11-10T02:00:00Z")) })
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	require.True(t, has(keys, prevKey), "the date before is read for the spacing")
	for _, k := range keys {
		require.False(t, bytes.HasPrefix(k, types.DistributionRoundsPrefix.Bytes()), "no round record is read while the spacing holds: %x", k)
	}

	keys = keysRead(t, f, func() { ctx = block(t, f, 103, at(t, "2026-11-10T13:00:00Z")) })
	require.Equal(t, []string{"network/2026-11-02"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	require.True(t, has(keys, roundKey("2026-11-02")), "once due, its round record is read")
}

// The date before the walk's first date is read from the store and checked
// against its key, by the finalize walk (previousFinalized) and the approve
// walk (previousApprovedTime): a record whose day is not its key's is
// written to the node's log (fields "day") and the date after it is
// left alone. Here network Nov 1 is finalized and then its record is
// changed to carry Nov 5.
func TestPreviousDateCheckedAgainstItsKey(t *testing.T) {
	breakIt := func(t *testing.T, f *keepertest.Fixture) {
		d := distributionOf(t, f, "network", "2026-11-01")
		d.Day = day(t, "2026-11-05")
		require.NoError(t, f.Keeper.Distributions.Set(f.Ctx, collections.Join("network", day(t, "2026-11-01")), d))
	}
	t.Run("finalize walk", func(t *testing.T) {
		f := approvedChain(t, 0)
		approved := at(t, "2026-11-10T00:00:05Z")
		approveByHand(t, f, "network", "2026-11-01", approved, at(t, "2026-11-10T01:00:00Z"), 1)
		approveByHand(t, f, "network", "2026-11-02", approved, at(t, "2026-11-10T02:00:00Z"), 1)
		block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
		breakIt(t, f)
		f.Logs.Reset()
		ctx := block(t, f, 102, at(t, "2026-11-10T02:00:00Z"))
		require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
		require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-02"), "held")
		// Finalizing reports it as EventFinalizationBlocked, once, with
		// the reason record_mismatch and the record it names, and its line
		// in the node's log; it is not a skipped step.
		require.Empty(t, mismatchLogs(t, f))
		logged := blockedLogsAt(t, f, keeper.LogStepFinalization)
		require.Len(t, logged, 1)
		require.Equal(t, types.BlockedRecordMismatch, logged[0].Reasons)
		require.Contains(t, logged[0].Detail, "distribution network/2026-11-01: day")
		mm := eventsOf(ctx, types.EventTypeFinalizationBlocked)
		require.Len(t, mm, 1)
		require.Equal(t, types.BlockedRecordMismatch, attr(t, mm[0], types.AttributeKeyReason))
		require.Equal(t, "network/2026-11-01", attr(t, mm[0], types.AttributeKeyKey))
		require.Equal(t, "day", attr(t, mm[0], types.AttributeKeyFields))
		require.Equal(t, "2026-11-02", attr(t, mm[0], types.AttributeKeyDate))
		ctx = block(t, f, 103, at(t, "2026-11-10T03:00:00Z"))
		require.Empty(t, eventsOf(ctx, types.EventTypeFinalizationBlocked), "reported once")
		require.Equal(t, types.StatusApproved, statusOf(t, f, "network", "2026-11-02"), "still held")
	})

	t.Run("approve walk", func(t *testing.T) {
		f := approvedChain(t, 0)
		approveByHand(t, f, "network", "2026-11-01", at(t, "2026-11-10T00:00:05Z"), at(t, "2026-11-10T01:00:00Z"), 1)
		block(t, f, 101, at(t, "2026-11-10T01:00:00Z"))
		require.Equal(t, day(t, "2026-11-01"), lastFinalizedDay(t, f, "network"))
		require.Equal(t, types.StatusVoting, statusOf(t, f, "network", "2026-11-02"))
		breakIt(t, f)
		// Nov 2 is due for its tally; staking Nov 1 is tallied in the same
		// block, network Nov 2 is not.
		f.Logs.Reset()
		ctx := block(t, f, 102, at(t, "2026-11-13T00:00:00Z"))
		var tallied []string
		for _, e := range eventsOf(ctx, types.EventTypeTallyRun) {
			tallied = append(tallied, attr(t, e, types.AttributeKeyDistributionType)+"/"+attr(t, e, types.AttributeKeyDate))
		}
		require.Contains(t, tallied, "staking/2026-11-01")
		require.NotContains(t, tallied, "network/2026-11-02")
		// The line names the date skipped, Nov 2; the key names the
		// record at fault, Nov 1's.
		l := requireMismatchLog(t, mismatchLogs(t, f), keeper.LogStepTally, "network", "2026-11-02", "distribution", "day")
		require.Equal(t, "network/2026-11-01", l.Key)
	})
}
