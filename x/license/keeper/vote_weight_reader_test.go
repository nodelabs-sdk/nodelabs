package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
)

// TestCappedVoteWeightReaderMatchesHolderCapped: the reader gives every
// holder the figure GetHolderCappedVoteWeight gives, for a holder below the
// cap, above it, with no weight, with no cap set and with no settings at all.
func TestCappedVoteWeightReaderMatchesHolderCapped(t *testing.T) {
	f := newVoteFixture(t, "node")
	below, above, none := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	f.issue(t, "node", below, 2) // 8 once weighted
	f.issue(t, "node", above, 5) // 20 once weighted

	check := func(name string, want map[string]uint64) {
		t.Helper()
		capped, err := f.Keeper.CappedVoteWeightReader(f.Ctx)
		require.NoError(t, err, name)
		for _, h := range []string{below, above, none} {
			got, err := capped(f.Ctx, h)
			require.NoError(t, err, name)
			ref, err := f.Keeper.GetHolderCappedVoteWeight(f.Ctx, h)
			require.NoError(t, err, name)
			require.Equal(t, ref, got, "%s: %s", name, h)
			require.Equal(t, want[h], got, "%s: %s", name, h)
		}
	}

	check("no settings", map[string]uint64{})
	f.setSettings(t, 10, "node", 4)
	check("cap 10", map[string]uint64{below: 8, above: 10})
	f.setSettings(t, 0, "node", 4)
	check("no cap", map[string]uint64{below: 8, above: 20})
	f.setSettings(t, 8, "node", 4)
	check("cap exactly at a holder's weight", map[string]uint64{below: 8, above: 8})
}

// TestCappedVoteWeightReaderReadsSettingsOnce: the reader keeps the settings
// it read, so one read of them serves every holder; a change made after it
// was built is seen by a new reader.
func TestCappedVoteWeightReaderReadsSettingsOnce(t *testing.T) {
	f := newVoteFixture(t, "node")
	a := sample.AccAddress()
	f.issue(t, "node", a, 5)
	f.setSettings(t, 10, "node", 4)
	capped, err := f.Keeper.CappedVoteWeightReader(f.Ctx)
	require.NoError(t, err)

	gas := f.Ctx.GasMeter().GasConsumed()
	w, err := capped(f.Ctx, a)
	require.NoError(t, err)
	require.Equal(t, uint64(10), w)
	oneRead := f.Ctx.GasMeter().GasConsumed() - gas
	require.Positive(t, oneRead)
	gas = f.Ctx.GasMeter().GasConsumed()
	_, err = f.Keeper.GetHolderVoteWeight(f.Ctx, a)
	require.NoError(t, err)
	require.Equal(t, f.Ctx.GasMeter().GasConsumed()-gas, oneRead, "a holder's capped weight costs one read, as GetHolderVoteWeight")

	f.setSettings(t, 0, "node", 4)
	w, err = capped(f.Ctx, a)
	require.NoError(t, err)
	require.Equal(t, uint64(10), w, "the reader keeps the settings it read")
	fresh, err := f.Keeper.CappedVoteWeightReader(f.Ctx)
	require.NoError(t, err)
	w, err = fresh(f.Ctx, a)
	require.NoError(t, err)
	require.Equal(t, uint64(20), w)
}
