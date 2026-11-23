package keeper_test

import (
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// The voting configuration nodelabsd runs with: a full node license is 20
// units, a nano license 1, and a holder votes with at most 4,000 units.
const (
	trustType = "nodelabs.node.trust"
	nanoType  = "nodelabs.node.nano"
	otherType = "nodelabs.node"
)

var testVotingConfig = types.VotingConfig{
	CountedTypes: []types.CountedType{{ID: trustType, Weight: 20}, {ID: nanoType, Weight: 1}},
	Cap:          4000,
}

func newVotingFixture(t *testing.T) *keepertest.LicenseFixture {
	t.Helper()
	f := keepertest.NewLicenseFixture(t, keeper.WithVotingConfig(testVotingConfig))
	// The fixture skips InitGenesis, which is where a new chain records the
	// (empty) total and the configuration's fingerprint; do it here.
	require.NoError(t, f.Keeper.RebuildCappedVotingTotal(f.Ctx))
	return f
}

// setupTypes creates license types with a finite max supply, as the startup
// guard requires of counted types, and grants the fixture owner issue and
// revoke on each.
func setupTypes(t *testing.T, f *keepertest.LicenseFixture, ids ...string) types.MsgServer {
	t.Helper()
	ms := keeper.NewMsgServerImpl(f.Keeper)
	for _, id := range ids {
		_, err := ms.CreateLicenseType(f.Ctx, &types.MsgCreateLicenseType{Creator: f.Owner, Id: id, MaxSupply: math.NewInt(1_000_000)})
		require.NoError(t, err)
		f.Grant(t, f.Owner, types.ActionIssue, id)
		f.Grant(t, f.Owner, types.ActionRevoke, id)
	}
	return ms
}

func issue(t testing.TB, ctx sdk.Context, ms types.MsgServer, issuer, holder, typeID string, count uint64) []uint64 {
	t.Helper()
	res, err := ms.IssueLicenses(ctx, &types.MsgIssueLicenses{
		Issuer:  issuer,
		Entries: []types.IssueLicenseEntry{{LicenseTypeId: typeID, Holder: holder, StartDate: "2026-01-01", Count: count}},
	})
	require.NoError(t, err)
	return res.Ids
}

func revoke(t testing.TB, ctx sdk.Context, ms types.MsgServer, revoker, typeID string, ids []uint64) {
	t.Helper()
	_, err := ms.RevokeLicenses(ctx, &types.MsgRevokeLicenses{Revoker: revoker, LicenseTypeId: typeID, LicenseIds: ids})
	require.NoError(t, err)
}

// oracleTotal recomputes the capped total from the Licenses records
// themselves rather than from ActiveLicenseCounts, so it shares no code path
// with the keeper's maintenance or rebuild.
func oracleTotal(t *testing.T, f *keepertest.LicenseFixture) (uint64, map[string]uint64) {
	t.Helper()
	per := map[string]map[string]uint64{}
	require.NoError(t, f.Keeper.Licenses.Walk(f.Ctx, nil, func(_ uint64, l types.License) (bool, error) {
		if l.Status != types.StatusActive {
			return false, nil
		}
		if per[l.Holder] == nil {
			per[l.Holder] = map[string]uint64{}
		}
		per[l.Holder][l.Type]++
		return false, nil
	}))
	units := map[string]uint64{}
	var total uint64
	for holder, c := range per {
		u := 20*c[trustType] + c[nanoType]
		if u > 4000 {
			u = 4000
		}
		units[holder] = u
		total += u
	}
	return total, units
}

// TestCappedVotingTotalRandomSequence is stage 1's main property: after any
// random sequence of issues and revokes, across counted and uncounted types
// and holders on both sides of the cap, the stored total equals a
// recomputation and each holder's capped units are right.
func TestCappedVotingTotalRandomSequence(t *testing.T) {
	f := newVotingFixture(t)
	ms := setupTypes(t, f, trustType, nanoType, otherType)
	r := rand.New(rand.NewSource(42))

	holders := make([]string, 6)
	for i := range holders {
		holders[i] = sample.AccAddress()
	}
	typeIDs := []string{trustType, nanoType, otherType}
	// active[holder][type] is the ids the test may revoke.
	active := map[string]map[string][]uint64{}
	for _, h := range holders {
		active[h] = map[string][]uint64{}
	}

	for step := 0; step < 300; step++ {
		h := holders[r.Intn(len(holders))]
		typeID := typeIDs[r.Intn(len(typeIDs))]
		if r.Intn(3) > 0 || len(active[h][typeID]) == 0 {
			// Trust licenses in tens, nano in hundreds: enough to push
			// holders across the 4,000 unit cap in either type.
			n := uint64(1 + r.Intn(40))
			if typeID != trustType {
				n = uint64(1 + r.Intn(800))
			}
			ids := issue(t, f.Ctx, ms, f.Owner, h, typeID, n)
			active[h][typeID] = append(active[h][typeID], ids...)
		} else {
			ids := active[h][typeID]
			r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
			k := 1 + r.Intn(len(ids))
			if k > types.MaxRevokeBatchSize {
				k = types.MaxRevokeBatchSize
			}
			revoke(t, f.Ctx, ms, f.Owner, typeID, ids[:k])
			active[h][typeID] = ids[k:]
		}

		require.NoError(t, f.Keeper.CheckCappedVotingTotal(f.Ctx), "step %d", step)
		if step%25 == 0 {
			want, units := oracleTotal(t, f)
			got, err := f.Keeper.GetCappedVotingTotal(f.Ctx)
			require.NoError(t, err)
			require.Equal(t, want, got, "step %d", step)
			for _, h := range holders {
				u, err := f.Keeper.CappedUnits(f.Ctx, h)
				require.NoError(t, err)
				require.Equal(t, units[h], u, "step %d holder %s", step, h)
			}
		}
	}

	want, units := oracleTotal(t, f)
	got, err := f.Keeper.GetCappedVotingTotal(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// The sequence must have exercised the cap.
	var atCap int
	for _, u := range units {
		if u == 4000 {
			atCap++
		}
	}
	t.Logf("final total %d, holders at cap %d of %d", got, atCap, len(holders))
	require.Positive(t, atCap)
}

// TestCappedUnitsCap checks the cap for a holder above it in one type, in the
// other, and only when the two are combined, and that revoking below the cap
// takes units back off the total.
func TestCappedUnitsCap(t *testing.T) {
	cases := []struct {
		name        string
		trust, nano uint64
		want        uint64
	}{
		{"none", 0, 0, 0},
		{"trust below cap", 199, 0, 3980},
		{"trust exactly at cap", 200, 0, 4000},
		{"trust above cap", 201, 0, 4000},
		{"nano below cap", 0, 3999, 3999},
		{"nano above cap", 0, 4001, 4000},
		{"each below, combined above", 150, 1001, 4000},
		{"each below, combined at cap", 150, 1000, 4000},
		{"each below, combined below", 150, 999, 3999},
		{"plan example: 150 full and 2,000 nano", 150, 2000, 4000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newVotingFixture(t)
			ms := setupTypes(t, f, trustType, nanoType, otherType)
			holder, other := sample.AccAddress(), sample.AccAddress()
			// Uncounted licenses never add units.
			issue(t, f.Ctx, ms, f.Owner, holder, otherType, 50)
			// A second holder below the cap shows the total is a sum.
			issue(t, f.Ctx, ms, f.Owner, other, trustType, 3)

			var trustIDs, nanoIDs []uint64
			if tc.trust > 0 {
				trustIDs = issue(t, f.Ctx, ms, f.Owner, holder, trustType, tc.trust)
			}
			if tc.nano > 0 {
				nanoIDs = issue(t, f.Ctx, ms, f.Owner, holder, nanoType, tc.nano)
			}

			u, err := f.Keeper.CappedUnits(f.Ctx, holder)
			require.NoError(t, err)
			require.Equal(t, tc.want, u)
			total, err := f.Keeper.GetCappedVotingTotal(f.Ctx)
			require.NoError(t, err)
			require.Equal(t, tc.want+60, total)

			// Revoke everything counted, in batches, and the holder's units
			// leave the total, crossing back under the cap on the way.
			for typeID, ids := range map[string][]uint64{trustType: trustIDs, nanoType: nanoIDs} {
				for len(ids) > 0 {
					n := min(len(ids), types.MaxRevokeBatchSize)
					revoke(t, f.Ctx, ms, f.Owner, typeID, ids[:n])
					ids = ids[n:]
					require.NoError(t, f.Keeper.CheckCappedVotingTotal(f.Ctx))
				}
			}
			total, err = f.Keeper.GetCappedVotingTotal(f.Ctx)
			require.NoError(t, err)
			require.Equal(t, uint64(60), total)
		})
	}
}

func TestVotingConfigCappedUnitsSaturates(t *testing.T) {
	cfg := types.VotingConfig{CountedTypes: []types.CountedType{{ID: "a", Weight: 1 << 40}, {ID: "b", Weight: 3}}, Cap: 1 << 62}
	// Weight x count overflows uint64; the result is the cap, not a wrapped value.
	require.Equal(t, uint64(1<<62), cfg.CappedUnits(map[string]uint64{"a": 1 << 30}))
	require.Equal(t, uint64(1<<62), cfg.CappedUnits(map[string]uint64{"a": 1 << 21, "b": 1 << 62}))
	require.Equal(t, uint64(3*7), cfg.CappedUnits(map[string]uint64{"b": 7, "c": 1 << 63}))
}

func TestVotingConfigValidateAndFingerprint(t *testing.T) {
	cases := []struct {
		name string
		cfg  types.VotingConfig
		ok   bool
	}{
		{"nodelabsd", testVotingConfig, true},
		{"no types", types.VotingConfig{Cap: 1}, false},
		{"zero cap", types.VotingConfig{CountedTypes: []types.CountedType{{ID: "a", Weight: 1}}}, false},
		{"zero weight", types.VotingConfig{CountedTypes: []types.CountedType{{ID: "a"}}, Cap: 1}, false},
		{"empty id", types.VotingConfig{CountedTypes: []types.CountedType{{Weight: 1}}, Cap: 1}, false},
		{"duplicate id", types.VotingConfig{CountedTypes: []types.CountedType{{ID: "a", Weight: 1}, {ID: "a", Weight: 2}}, Cap: 1}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.ok {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Panics(t, func() { keeper.WithVotingConfig(tc.cfg) })
		})
	}

	// Order of the listed types does not matter; every value does.
	swapped := types.VotingConfig{CountedTypes: []types.CountedType{{ID: nanoType, Weight: 1}, {ID: trustType, Weight: 20}}, Cap: 4000}
	require.Equal(t, testVotingConfig.Fingerprint(), swapped.Fingerprint())
	for _, changed := range []types.VotingConfig{
		{CountedTypes: []types.CountedType{{ID: trustType, Weight: 21}, {ID: nanoType, Weight: 1}}, Cap: 4000},
		{CountedTypes: []types.CountedType{{ID: trustType, Weight: 20}, {ID: nanoType, Weight: 1}}, Cap: 4001},
		{CountedTypes: []types.CountedType{{ID: trustType, Weight: 20}}, Cap: 4000},
		{CountedTypes: []types.CountedType{{ID: "tsc.node.trust", Weight: 20}, {ID: nanoType, Weight: 1}}, Cap: 4000},
	} {
		require.NotEqual(t, testVotingConfig.Fingerprint(), changed.Fingerprint())
	}
}

// populateV2 issues licenses through a keeper without a voting
// configuration, which is what a v2 store holds: counts, no total.
func populateV2(t *testing.T, f *keepertest.LicenseFixture) (holders []string) {
	t.Helper()
	ms := setupTypes(t, f, trustType, nanoType, otherType)
	for _, spec := range [][3]uint64{{0, 0, 5}, {3, 0, 0}, {0, 17, 0}, {150, 2000, 1}, {250, 0, 0}, {10, 3000, 0}} {
		h := sample.AccAddress()
		holders = append(holders, h)
		for j, typeID := range []string{trustType, nanoType, otherType} {
			if spec[j] > 0 {
				issue(t, f.Ctx, ms, f.Owner, h, typeID, spec[j])
			}
		}
	}
	return holders
}

// TestMigrate2to3BackfillsCappedVotingTotal: a populated v2 store, read by a
// binary with the voting configuration, gets the total and fingerprint from
// the migration, and the invariants then hold.
func TestMigrate2to3BackfillsCappedVotingTotal(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	holders := populateV2(t, f)

	// The v2 keeper kept no total.
	has, err := f.Keeper.CappedVotingTotal.Has(f.Ctx)
	require.NoError(t, err)
	require.False(t, has)

	k3 := f.KeeperWith(keeper.WithVotingConfig(testVotingConfig))
	// Before the migration the new binary's invariants fail: no fingerprint.
	require.ErrorIs(t, k3.CheckVotingConfigFingerprint(f.Ctx), types.ErrVotingConfigMismatch)
	require.Error(t, k3.CheckInvariants(f.Ctx))

	require.NoError(t, keeper.NewMigrator(k3).Migrate2to3(f.Ctx))
	require.NoError(t, k3.CheckInvariants(f.Ctx))

	want, _ := oracleTotal(t, f)
	// 0 + 60 + 17 + 4000 + 4000 + 3200 by hand, as a check on the oracle.
	require.Equal(t, uint64(11277), want)
	got, err := k3.GetCappedVotingTotal(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, want, got)

	// The total is then maintained by the new keeper's writes.
	ms := keeper.NewMsgServerImpl(k3)
	issue(t, f.Ctx, ms, f.Owner, holders[1], nanoType, 5)
	got, err = k3.GetCappedVotingTotal(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, want+5, got)
	require.NoError(t, k3.CheckInvariants(f.Ctx))
}

// TestVotingConfigChangeDetected is LG-3: a binary whose configuration
// differs from the one the total was built under is caught, and a rebuild
// (what an upgrade changing the configuration must run) clears it.
func TestVotingConfigChangeDetected(t *testing.T) {
	f := newVotingFixture(t)
	ms := setupTypes(t, f, trustType, nanoType)
	issue(t, f.Ctx, ms, f.Owner, sample.AccAddress(), trustType, 300)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	changed := types.VotingConfig{CountedTypes: []types.CountedType{{ID: trustType, Weight: 10}, {ID: nanoType, Weight: 1}}, Cap: 4000}
	k2 := f.KeeperWith(keeper.WithVotingConfig(changed))
	require.ErrorIs(t, k2.CheckVotingConfigFingerprint(f.Ctx), types.ErrVotingConfigMismatch)
	require.Error(t, k2.CheckInvariants(f.Ctx))

	require.NoError(t, k2.RebuildCappedVotingTotal(f.Ctx))
	require.NoError(t, k2.CheckInvariants(f.Ctx))
	got, err := k2.GetCappedVotingTotal(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(3000), got)
}

// TestNoVotingConfigKeepsNoTotal: a keeper built without the option behaves
// as x/license did before: nothing is written, every holder has zero units,
// and the new checks pass trivially.
func TestNoVotingConfigKeepsNoTotal(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	ms := setupTypes(t, f, trustType, nanoType)
	h := sample.AccAddress()
	ids := issue(t, f.Ctx, ms, f.Owner, h, trustType, 10)
	revoke(t, f.Ctx, ms, f.Owner, trustType, ids[:3])

	for _, has := range []func() (bool, error){
		func() (bool, error) { return f.Keeper.CappedVotingTotal.Has(f.Ctx) },
		func() (bool, error) { return f.Keeper.VotingConfigFingerprint.Has(f.Ctx) },
	} {
		ok, err := has()
		require.NoError(t, err)
		require.False(t, ok)
	}
	u, err := f.Keeper.CappedUnits(f.Ctx, h)
	require.NoError(t, err)
	require.Zero(t, u)
	_, ok := f.Keeper.VotingConfig()
	require.False(t, ok)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	require.NoError(t, keeper.NewMigrator(f.Keeper).Migrate2to3(f.Ctx))
	ok2, err := f.Keeper.CappedVotingTotal.Has(f.Ctx)
	require.NoError(t, err)
	require.False(t, ok2)
}

// TestCappedVotingTotalGenesisRoundTrip: the total is not exported; import
// derives it and records the fingerprint.
func TestCappedVotingTotalGenesisRoundTrip(t *testing.T) {
	src := keepertest.NewLicenseFixture(t)
	populateV2(t, src)
	gen := src.Keeper.ExportGenesis(src.Ctx)
	want, _ := oracleTotal(t, src)
	// A chain without a voting configuration never stored voting params.
	require.Nil(t, gen.VotingParams)
	vp := types.DefaultVotingParams()
	gen.VotingParams = &vp

	dst := newVotingFixture(t)
	require.NoError(t, dst.Keeper.InitGenesis(dst.Ctx, gen))
	got, err := dst.Keeper.GetCappedVotingTotal(dst.Ctx)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.NoError(t, dst.Keeper.CheckInvariants(dst.Ctx))

	// An empty genesis has no counted types, so the startup guard refuses it.
	empty := newVotingFixture(t)
	require.ErrorContains(t, empty.Keeper.InitGenesis(empty.Ctx, types.DefaultGenesis()), "does not exist")
}

// TestCappedVotingTotalDriftDetected: the invariant catches a stored total
// that disagrees with the counts.
func TestCappedVotingTotalDriftDetected(t *testing.T) {
	f := newVotingFixture(t)
	ms := setupTypes(t, f, trustType)
	issue(t, f.Ctx, ms, f.Owner, sample.AccAddress(), trustType, 2)
	require.NoError(t, f.Keeper.CappedVotingTotal.Set(f.Ctx, 41))
	require.ErrorContains(t, f.Keeper.CheckInvariants(f.Ctx), "stored 41, recomputed 40")
}

// TestCappedVotingTotalIssueGas measures the gas the capped total adds to
// issuing a counted license: one MsgIssueLicenses of a single license, with
// and without the voting configuration, for a holder below the cap, at the
// cap, and for an uncounted type. The measured figures are logged; the test
// pins them loosely so a change that walks a holder's licenses would fail.
func TestCappedVotingTotalIssueGas(t *testing.T) {
	measure := func(f *keepertest.LicenseFixture, ms types.MsgServer, holder, typeID string) uint64 {
		ctx := f.Ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		issue(t, ctx, ms, f.Owner, holder, typeID, 1)
		return ctx.GasMeter().GasConsumed()
	}

	// The same holder addresses on both chains, so key lengths match.
	below, atCap := sample.AccAddress(), sample.AccAddress()
	prepare := func(f *keepertest.LicenseFixture) types.MsgServer {
		ms := setupTypes(t, f, trustType, nanoType, otherType)
		issue(t, f.Ctx, ms, f.Owner, below, nanoType, 10)
		issue(t, f.Ctx, ms, f.Owner, atCap, trustType, 250)
		return ms
	}
	off := keepertest.NewLicenseFixture(t)
	on := newVotingFixture(t)
	msOff, msOn := prepare(off), prepare(on)

	type row struct {
		name           string
		holder, typeID string
	}
	rows := []row{
		{"counted, below cap", below, trustType},
		{"counted, at cap", atCap, nanoType},
		{"uncounted type", below, otherType},
	}
	added := map[string]int64{}
	for _, r := range rows {
		gOff := measure(off, msOff, r.holder, r.typeID)
		gOn := measure(on, msOn, r.holder, r.typeID)
		added[r.name] = int64(gOn) - int64(gOff)
		t.Logf("%-20s without config %6d gas, with config %6d gas, added %5d", r.name, gOff, gOn, added[r.name])
	}
	// No extra work for uncounted types; for counted ones, a few reads and
	// one write at most, independent of holdings.
	require.Zero(t, added["uncounted type"])
	for _, name := range []string{"counted, below cap", "counted, at cap"} {
		require.Positive(t, added[name])
		require.Less(t, added[name], int64(10_000), name)
	}

	// A batch of 100 counted licenses to one holder, issued and then revoked,
	// with and without the configuration: the added gas per license.
	batch := func(f *keepertest.LicenseFixture, ms types.MsgServer) (issueGas, revokeGas uint64) {
		ctx := f.Ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		ids := issue(t, ctx, ms, f.Owner, below, trustType, 100)
		issueGas = ctx.GasMeter().GasConsumed()
		ctx = f.Ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		revoke(t, ctx, ms, f.Owner, trustType, ids)
		return issueGas, ctx.GasMeter().GasConsumed()
	}
	issueOff, revokeOff := batch(off, msOff)
	issueOn, revokeOn := batch(on, msOn)
	addedIssue := (int64(issueOn) - int64(issueOff)) / 100
	addedRevoke := (int64(revokeOn) - int64(revokeOff)) / 100
	t.Logf("batch of 100: issue %d -> %d gas (added %d per license); revoke %d -> %d gas (added %d per license)",
		issueOff, issueOn, addedIssue, revokeOff, revokeOn, addedRevoke)
	require.NoError(t, on.Keeper.CheckInvariants(on.Ctx))
}

// TestRebuildActiveLicenseCountsKeepsCappedTotal: RebuildActiveLicenseCounts
// rewrites the counts the capped total is derived from, so with a voting
// configuration it must leave the total consistent with them.
func TestRebuildActiveLicenseCountsKeepsCappedTotal(t *testing.T) {
	f := newVotingFixture(t)
	ms := setupTypes(t, f, trustType, nanoType)
	a, b := sample.AccAddress(), sample.AccAddress()
	issue(t, f.Ctx, ms, f.Owner, a, trustType, 250) // capped at 4,000
	issue(t, f.Ctx, ms, f.Owner, b, nanoType, 30)
	want, _ := oracleTotal(t, f)
	require.Equal(t, uint64(4030), want)

	// Counts and total both wrong, as on a store the migration repairs.
	require.NoError(t, f.Keeper.ActiveLicenseCounts.Clear(f.Ctx, nil))
	require.NoError(t, f.Keeper.CappedVotingTotal.Set(f.Ctx, 7))
	require.Error(t, f.Keeper.CheckInvariants(f.Ctx))

	require.NoError(t, f.Keeper.RebuildActiveLicenseCounts(f.Ctx))
	got, err := f.Keeper.GetCappedVotingTotal(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// Through the 1->2 migration as well.
	require.NoError(t, f.Keeper.ActiveLicenseCounts.Clear(f.Ctx, nil))
	require.NoError(t, keeper.NewMigrator(f.Keeper).Migrate1to2(f.Ctx))
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))

	// Without a voting configuration it still writes no total.
	plain := keepertest.NewLicenseFixture(t)
	ms2 := setupTypes(t, plain, trustType)
	issue(t, plain.Ctx, ms2, plain.Owner, a, trustType, 3)
	require.NoError(t, plain.Keeper.RebuildActiveLicenseCounts(plain.Ctx))
	has, err := plain.Keeper.CappedVotingTotal.Has(plain.Ctx)
	require.NoError(t, err)
	require.False(t, has)
}
