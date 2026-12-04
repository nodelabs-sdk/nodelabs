package keeper_test

import (
	"math/rand"
	"sort"
	"strconv"
	"testing"
	"time"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// voteFixture is a license fixture with license types created and the owner
// granted issue and revoke on each.
type voteFixture struct {
	*keepertest.LicenseFixture
	ms types.MsgServer
}

func newVoteFixture(t *testing.T, typeIDs ...string) *voteFixture {
	t.Helper()
	f := keepertest.NewLicenseFixture(t)
	f.Ctx = f.Ctx.WithBlockTime(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	ms := keeper.NewMsgServerImpl(f.Keeper)
	for _, id := range typeIDs {
		_, err := ms.CreateLicenseType(f.Ctx, &types.MsgCreateLicenseType{Creator: f.Owner, Id: id, MaxSupply: math.ZeroInt()})
		require.NoError(t, err)
		f.Grant(t, f.Owner, types.ActionIssue, id)
		f.Grant(t, f.Owner, types.ActionRevoke, id)
	}
	return &voteFixture{LicenseFixture: f, ms: ms}
}

func (f *voteFixture) setSettings(t *testing.T, maxPerHolder uint64, weights ...any) {
	t.Helper()
	_, err := f.ms.UpdateVoteSettings(f.Ctx, &types.MsgUpdateVoteSettings{Authority: f.Authority, VoteSettings: settings(maxPerHolder, weights...)})
	require.NoError(t, err)
}

// settings builds VoteSettings from (type id, weight) pairs.
func settings(maxPerHolder uint64, pairs ...any) types.VoteSettings {
	s := types.VoteSettings{MaxWeightPerHolder: maxPerHolder, Weights: []types.LicenseTypeVoteWeight{}}
	for i := 0; i < len(pairs); i += 2 {
		s.Weights = append(s.Weights, types.LicenseTypeVoteWeight{LicenseTypeId: pairs[i].(string), Weight: uint64(pairs[i+1].(int))})
	}
	return s
}

func (f *voteFixture) issue(t *testing.T, typeID, holder string, count uint64) []uint64 {
	t.Helper()
	resp, err := f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: typeID, Holder: holder, StartDate: "2026-01-01", Count: count},
	}})
	require.NoError(t, err)
	return resp.Ids
}

func (f *voteFixture) revoke(t *testing.T, typeID string, ids ...uint64) {
	t.Helper()
	_, err := f.ms.RevokeLicenses(f.Ctx, &types.MsgRevokeLicenses{Revoker: f.Owner, LicenseTypeId: typeID, LicenseIds: ids})
	require.NoError(t, err)
}

// figures reads what x/distro would read: the holder's weight before and after
// the cap, and the capped total.
func (f *voteFixture) figures(t *testing.T, holder string) (weight, capped, total uint64) {
	t.Helper()
	var err error
	weight, err = f.Keeper.GetHolderVoteWeight(f.Ctx, holder)
	require.NoError(t, err)
	capped, err = f.Keeper.GetHolderCappedVoteWeight(f.Ctx, holder)
	require.NoError(t, err)
	total, err = f.Keeper.GetTotalCappedVoteWeight(f.Ctx)
	require.NoError(t, err)
	return weight, capped, total
}

// fromScratch computes every holder's weight and the capped total from the
// license records themselves — not from the counts or the keeper's own
// rebuild — so it is an independent reference.
func fromScratch(t *testing.T, f *voteFixture) (map[string]uint64, uint64) {
	t.Helper()
	s, err := f.Keeper.GetVoteSettings(f.Ctx)
	require.NoError(t, err)
	w := map[string]uint64{}
	for _, e := range s.Weights {
		w[e.LicenseTypeId] = e.Weight
	}
	holders := map[string]uint64{}
	require.NoError(t, f.Keeper.Licenses.Walk(f.Ctx, nil, func(_ uint64, l types.License) (bool, error) {
		if l.Status == types.StatusActive && w[l.Type] > 0 {
			holders[l.Holder] += w[l.Type]
		}
		return false, nil
	}))
	var total uint64
	for _, hw := range holders {
		if s.MaxWeightPerHolder != 0 && hw > s.MaxWeightPerHolder {
			hw = s.MaxWeightPerHolder
		}
		total += hw
	}
	return holders, total
}

// stored returns every stored holder weight and the stored total.
func stored(t *testing.T, f *voteFixture) (map[string]uint64, uint64) {
	t.Helper()
	holders := map[string]uint64{}
	require.NoError(t, f.Keeper.HolderVoteWeights.Walk(f.Ctx, nil, func(h string, w uint64) (bool, error) {
		holders[h] = w
		return false, nil
	}))
	total, err := f.Keeper.GetTotalCappedVoteWeight(f.Ctx)
	require.NoError(t, err)
	return holders, total
}

// TestIssueRevokeMoveWeightByLicenseWeight: each issue and revoke moves the
// holder's weight, and the capped total, by exactly the license type's
// weight — with no cap, and with a cap the holder stays under.
func TestIssueRevokeMoveWeightByLicenseWeight(t *testing.T) {
	for _, tc := range []struct {
		name string
		cap  uint64
	}{
		{"no cap", 0},
		{"cap not reached", 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newVoteFixture(t, "node", "validator", "unweighted")
			f.setSettings(t, tc.cap, "node", 3, "validator", 7)
			a, b := sample.AccAddress(), sample.AccAddress()
			f.issue(t, "node", b, 2) // another holder, so the total is not just a's weight

			step := func(do func(), typeWeight uint64, up bool) {
				w0, c0, t0 := f.figures(t, a)
				do()
				w1, c1, t1 := f.figures(t, a)
				if up {
					require.Equal(t, w0+typeWeight, w1)
					require.Equal(t, c0+typeWeight, c1)
					require.Equal(t, t0+typeWeight, t1)
				} else {
					require.Equal(t, w0-typeWeight, w1)
					require.Equal(t, c0-typeWeight, c1)
					require.Equal(t, t0-typeWeight, t1)
				}
			}

			var nodeIDs, valIDs, unIDs []uint64
			step(func() { nodeIDs = f.issue(t, "node", a, 1) }, 3, true)
			step(func() { valIDs = f.issue(t, "validator", a, 1) }, 7, true)
			step(func() { nodeIDs = append(nodeIDs, f.issue(t, "node", a, 1)...) }, 3, true)
			step(func() { unIDs = f.issue(t, "unweighted", a, 1) }, 0, true)
			step(func() { f.revoke(t, "node", nodeIDs[0]) }, 3, false)
			step(func() { f.revoke(t, "unweighted", unIDs[0]) }, 0, false)
			step(func() { f.revoke(t, "validator", valIDs[0]) }, 7, false)
			step(func() { f.revoke(t, "node", nodeIDs[1]) }, 3, false)

			w, c, total := f.figures(t, a)
			require.Zero(t, w)
			require.Zero(t, c)
			require.Equal(t, uint64(6), total) // b's two node licenses
			has, err := f.Keeper.HolderVoteWeights.Has(f.Ctx, a)
			require.NoError(t, err)
			require.False(t, has, "a zero weight is removed, not stored")
			require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
		})
	}
}

// TestHolderAtCap: a holder at the cap gains no capped weight from another
// license and loses none until its uncapped weight drops below the cap; the
// uncapped weight keeps moving by the license weight throughout.
func TestHolderAtCap(t *testing.T) {
	f := newVoteFixture(t, "node")
	f.setSettings(t, 10, "node", 4)
	a, b := sample.AccAddress(), sample.AccAddress()
	f.issue(t, "node", b, 1) // 4, under the cap

	ids := f.issue(t, "node", a, 2) // 8
	w, c, total := f.figures(t, a)
	require.Equal(t, []uint64{8, 8, 12}, []uint64{w, c, total})

	ids = append(ids, f.issue(t, "node", a, 1)...) // 12: crosses the cap, capped gains only 2
	w, c, total = f.figures(t, a)
	require.Equal(t, []uint64{12, 10, 14}, []uint64{w, c, total})

	ids = append(ids, f.issue(t, "node", a, 1)...) // 16: at the cap, gains nothing
	w, c, total = f.figures(t, a)
	require.Equal(t, []uint64{16, 10, 14}, []uint64{w, c, total})

	f.revoke(t, "node", ids[0]) // 12: still at or above the cap, loses nothing
	w, c, total = f.figures(t, a)
	require.Equal(t, []uint64{12, 10, 14}, []uint64{w, c, total})

	f.revoke(t, "node", ids[1]) // 8: below the cap, loses 2
	w, c, total = f.figures(t, a)
	require.Equal(t, []uint64{8, 8, 12}, []uint64{w, c, total})

	// Exactly at the cap: 10 with weight 5.
	f.setSettings(t, 10, "node", 5)
	w, c, total = f.figures(t, a)
	require.Equal(t, []uint64{10, 10, 15}, []uint64{w, c, total})
	ids = append(ids, f.issue(t, "node", a, 1)...) // 15: no gain
	w, c, total = f.figures(t, a)
	require.Equal(t, []uint64{15, 10, 15}, []uint64{w, c, total})
	f.revoke(t, "node", ids[len(ids)-1]) // back to 10: no loss
	w, c, total = f.figures(t, a)
	require.Equal(t, []uint64{10, 10, 15}, []uint64{w, c, total})
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
}

// TestVoteWeightsRandomizedMatchFromScratch runs random issues, revokes and
// settings changes over a few holders and types, and after every step
// compares the stored holder weights and capped total with a recomputation
// from the license records. After every settings change it also wipes the
// derived figures, rebuilds from nothing, and checks the rebuild stored the
// same figures the settings change did.
func TestVoteWeightsRandomizedMatchFromScratch(t *testing.T) {
	typeIDs := []string{"t0", "t1", "t2", "t3"}
	for seed := int64(1); seed <= 8; seed++ {
		t.Run("seed"+strconv.FormatInt(seed, 10), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			f := newVoteFixture(t, typeIDs...)
			holders := make([]string, 6)
			for i := range holders {
				holders[i] = sample.AccAddress()
			}
			active := map[string][]uint64{} // type -> active ids

			randomSettings := func() types.VoteSettings {
				s := types.VoteSettings{Weights: []types.LicenseTypeVoteWeight{}}
				for _, i := range rng.Perm(len(typeIDs))[:rng.Intn(len(typeIDs)+1)] {
					s.Weights = append(s.Weights, types.LicenseTypeVoteWeight{LicenseTypeId: typeIDs[i], Weight: uint64(1 + rng.Intn(9))})
				}
				if rng.Intn(3) > 0 {
					s.MaxWeightPerHolder = uint64(1 + rng.Intn(30))
				}
				return s
			}

			for step := 0; step < 300; step++ {
				switch op := rng.Intn(10); {
				case op < 5: // issue
					typeID := typeIDs[rng.Intn(len(typeIDs))]
					ids := f.issue(t, typeID, holders[rng.Intn(len(holders))], uint64(1+rng.Intn(3)))
					active[typeID] = append(active[typeID], ids...)
				case op < 9: // revoke
					typeID := typeIDs[rng.Intn(len(typeIDs))]
					if len(active[typeID]) == 0 {
						continue
					}
					n := 1 + rng.Intn(len(active[typeID]))
					rng.Shuffle(len(active[typeID]), func(i, j int) {
						active[typeID][i], active[typeID][j] = active[typeID][j], active[typeID][i]
					})
					f.revoke(t, typeID, active[typeID][:n]...)
					active[typeID] = active[typeID][n:]
				default: // settings change
					_, err := f.ms.UpdateVoteSettings(f.Ctx, &types.MsgUpdateVoteSettings{Authority: f.Authority, VoteSettings: randomSettings()})
					require.NoError(t, err)

					gotHolders, gotTotal := stored(t, f)
					require.NoError(t, f.Keeper.HolderVoteWeights.Clear(f.Ctx, nil))
					require.NoError(t, f.Keeper.TotalCappedVoteWeight.Remove(f.Ctx))
					require.NoError(t, f.Keeper.RebuildVoteWeights(f.Ctx))
					rebuiltHolders, rebuiltTotal := stored(t, f)
					require.Equal(t, rebuiltHolders, gotHolders, "step %d", step)
					require.Equal(t, rebuiltTotal, gotTotal, "step %d", step)
				}

				wantHolders, wantTotal := fromScratch(t, f)
				gotHolders, gotTotal := stored(t, f)
				require.Equal(t, wantHolders, gotHolders, "step %d", step)
				require.Equal(t, wantTotal, gotTotal, "step %d", step)
				for _, h := range holders {
					s, err := f.Keeper.GetVoteSettings(f.Ctx)
					require.NoError(t, err)
					c, err := f.Keeper.GetHolderCappedVoteWeight(f.Ctx, h)
					require.NoError(t, err)
					require.Equal(t, s.Capped(wantHolders[h]), c)
				}
			}
			require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
		})
	}
}

// TestNoWeightsMeansZero: with no vote settings, issuing writes no holder
// weight and both figures distro reads are zero.
func TestNoWeightsMeansZero(t *testing.T) {
	f := newVoteFixture(t, "node")
	a := sample.AccAddress()
	f.issue(t, "node", a, 5)
	w, c, total := f.figures(t, a)
	require.Equal(t, []uint64{0, 0, 0}, []uint64{w, c, total})
	s, err := f.Keeper.GetVoteSettings(f.Ctx)
	require.NoError(t, err)
	require.Empty(t, s.Weights)
	require.Zero(t, s.MaxWeightPerHolder)

	// Setting then clearing the weights removes every holder weight again.
	f.setSettings(t, 0, "node", 2)
	w, _, total = f.figures(t, a)
	require.Equal(t, []uint64{10, 10}, []uint64{w, total})
	f.setSettings(t, 0)
	got, total := stored(t, f)
	require.Empty(t, got)
	require.Zero(t, total)
}

// TestCheckVoteWeightsDetectsTampering: the invariant fails on a tampered
// total, a tampered holder weight, a missing holder weight and a stray one.
func TestCheckVoteWeightsDetectsTampering(t *testing.T) {
	setup := func(t *testing.T) (*voteFixture, string) {
		f := newVoteFixture(t, "node")
		f.setSettings(t, 5, "node", 2)
		a := sample.AccAddress()
		f.issue(t, "node", a, 2)
		f.issue(t, "node", sample.AccAddress(), 4)
		require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
		return f, a
	}

	t.Run("total", func(t *testing.T) {
		f, _ := setup(t)
		require.NoError(t, f.Keeper.TotalCappedVoteWeight.Set(f.Ctx, 10))
		err := f.Keeper.CheckInvariants(f.Ctx)
		require.ErrorContains(t, err, "total capped vote weight: stored 10, counts give 9")
	})
	t.Run("holder weight", func(t *testing.T) {
		f, a := setup(t)
		require.NoError(t, f.Keeper.HolderVoteWeights.Set(f.Ctx, a, 5))
		require.ErrorContains(t, f.Keeper.CheckInvariants(f.Ctx), a+": stored weight 5, counts give 4")
	})
	t.Run("missing holder weight", func(t *testing.T) {
		f, a := setup(t)
		require.NoError(t, f.Keeper.HolderVoteWeights.Remove(f.Ctx, a))
		require.ErrorContains(t, f.Keeper.CheckInvariants(f.Ctx), a+": no stored weight, counts give 4")
	})
	t.Run("stray holder weight", func(t *testing.T) {
		f, _ := setup(t)
		stray := sample.AccAddress()
		require.NoError(t, f.Keeper.HolderVoteWeights.Set(f.Ctx, stray, 0))
		require.ErrorContains(t, f.Keeper.CheckVoteWeights(f.Ctx), stray+": stored weight 0, counts give 0")
	})
}

// TestGenesisRoundTripVoteWeights: export then import gives identical
// settings and identical derived figures, and the derived figures are not in
// the exported document.
func TestGenesisRoundTripVoteWeights(t *testing.T) {
	f := newVoteFixture(t, "node", "validator", "other")
	f.setSettings(t, 9, "node", 2, "validator", 5)
	holders := []string{sample.AccAddress(), sample.AccAddress(), sample.AccAddress()}
	f.issue(t, "node", holders[0], 3)
	ids := f.issue(t, "validator", holders[0], 1)
	f.issue(t, "validator", holders[1], 1)
	f.issue(t, "other", holders[2], 4)
	f.issue(t, "node", holders[2], 1)
	f.revoke(t, "validator", ids...)

	exported := f.Keeper.ExportGenesis(f.Ctx)
	require.Equal(t, settings(9, "node", 2, "validator", 5), exported.VoteSettings)

	dst := &voteFixture{LicenseFixture: keepertest.NewLicenseFixture(t)}
	require.NoError(t, dst.Keeper.InitGenesis(dst.Ctx, exported))
	require.NoError(t, dst.Keeper.CheckInvariants(dst.Ctx))

	srcHolders, srcTotal := stored(t, f)
	dstHolders, dstTotal := stored(t, dst)
	require.Equal(t, srcHolders, dstHolders)
	require.Equal(t, srcTotal, dstTotal)
	require.Equal(t, uint64(6+5+2), dstTotal)
	for _, h := range holders {
		_, c0, _ := f.figures(t, h)
		_, c1, _ := dst.figures(t, h)
		require.Equal(t, c0, c1)
	}

	// The destination fixture adds a grant of its own, so compare what this
	// work exports rather than the whole document.
	reexported := dst.Keeper.ExportGenesis(dst.Ctx)
	require.Equal(t, exported.VoteSettings, reexported.VoteSettings)
	require.Equal(t, exported.Licenses, reexported.Licenses)
}

// TestGenesisValidateVoteSettings: genesis rejects weights for undeclared
// types, zero weights and duplicate entries.
func TestGenesisValidateVoteSettings(t *testing.T) {
	base := func() *types.GenesisState {
		gs := types.DefaultGenesis()
		gs.LicenseTypes = []types.LicenseType{{Id: "node", MaxSupply: math.ZeroInt(), IssuedCount: math.ZeroInt(), ActiveCount: math.ZeroInt(), RevokedCount: math.ZeroInt()}}
		return gs
	}
	gs := base()
	gs.VoteSettings = settings(3, "node", 1)
	require.NoError(t, gs.Validate())

	for name, s := range map[string]types.VoteSettings{
		"unknown type":  settings(0, "nope", 1),
		"zero weight":   settings(0, "node", 0),
		"duplicate":     settings(0, "node", 1, "node", 2),
		"over the max":  settings(0, "node", int(types.MaxLicenseVoteWeight)+1),
		"empty type id": settings(0, "", 1),
	} {
		gs := base()
		gs.VoteSettings = s
		require.Error(t, gs.Validate(), name)
		k, ctx := keepertest.LicenseKeeper(t)
		require.Error(t, k.InitGenesis(ctx, gs), name)
	}
}

// TestUpdateVoteSettingsRejections: the message is refused from a
// non-authority signer (the module owner included), for an unknown license
// type, a zero weight and a duplicate entry; a refused message changes
// nothing, and an accepted one leaves the owner unchanged.
func TestUpdateVoteSettingsRejections(t *testing.T) {
	f := newVoteFixture(t, "node")
	f.setSettings(t, 4, "node", 2)
	f.issue(t, "node", sample.AccAddress(), 3)
	before, err := f.Keeper.GetVoteSettings(f.Ctx)
	require.NoError(t, err)
	_, _, totalBefore := f.figures(t, sample.AccAddress())

	for _, tc := range []struct {
		name      string
		authority string
		s         types.VoteSettings
		errIs     error
	}{
		{"random signer", sample.AccAddress(), settings(0, "node", 1), govtypes.ErrInvalidSigner},
		{"owner is not the authority", f.Owner, settings(0, "node", 1), govtypes.ErrInvalidSigner},
		{"unknown license type", f.Authority, settings(0, "node", 1, "nope", 1), types.ErrLicenseTypeNotFound},
		{"zero weight", f.Authority, settings(0, "node", 0), types.ErrInvalidVoteSettings},
		{"duplicate entry", f.Authority, settings(0, "node", 1, "node", 2), types.ErrInvalidVoteSettings},
		{"weight over the max", f.Authority, settings(0, "node", int(types.MaxLicenseVoteWeight)+1), types.ErrInvalidVoteSettings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := &types.MsgUpdateVoteSettings{Authority: tc.authority, VoteSettings: tc.s}
			_, err := f.ms.UpdateVoteSettings(f.Ctx, msg)
			require.ErrorIs(t, err, tc.errIs)

			after, err := f.Keeper.GetVoteSettings(f.Ctx)
			require.NoError(t, err)
			require.Equal(t, before, after)
			_, _, total := f.figures(t, sample.AccAddress())
			require.Equal(t, totalBefore, total)
			params, err := f.Keeper.GetParams(f.Ctx)
			require.NoError(t, err)
			require.Equal(t, f.Owner, params.Owner)
		})
	}

	// ValidateBasic catches the stateless cases before the handler.
	for _, s := range []types.VoteSettings{settings(0, "node", 0), settings(0, "node", 1, "node", 1)} {
		msg := &types.MsgUpdateVoteSettings{Authority: f.Authority, VoteSettings: s}
		require.ErrorIs(t, msg.ValidateBasic(), types.ErrInvalidVoteSettings)
	}
	require.ErrorIs(t, (&types.MsgUpdateVoteSettings{Authority: "bad", VoteSettings: settings(0)}).ValidateBasic(), types.ErrInvalidSigner)

	// An accepted change leaves the owner alone and emits its event.
	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	f.setSettings(t, 0, "node", 1)
	params, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, f.Owner, params.Owner)
	ev := findEvent(t, f.Ctx, types.EventTypeUpdateVoteSettings)
	require.Equal(t, []string{"0"}, attrs(ev, types.AttributeKeyMaxWeightPerHolder))
	require.Equal(t, []string{"3"}, attrs(ev, types.AttributeKeyTotalCappedVoteWeight))
}

func findEvent(t *testing.T, ctx sdk.Context, typ string) sdk.Event {
	t.Helper()
	var found []sdk.Event
	for _, e := range ctx.EventManager().Events() {
		if e.Type == typ {
			found = append(found, e)
		}
	}
	require.Len(t, found, 1, typ)
	return found[0]
}

func attrs(e sdk.Event, key string) []string {
	var out []string
	for _, a := range e.Attributes {
		if a.Key == key {
			out = append(out, a.Value)
		}
	}
	return out
}

// TestIssueRevokeEventsCarryIDsAndHolders: each issue entry's event names its
// holder and the first and last of its consecutive ids; the revoke event
// pairs every license id with its holder. Existing attributes are kept.
func TestIssueRevokeEventsCarryIDsAndHolders(t *testing.T) {
	f := newVoteFixture(t, "node")
	a, b := sample.AccAddress(), sample.AccAddress()

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	resp, err := f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node", Holder: a, StartDate: "2026-01-01", Count: 3},
		{LicenseTypeId: "node", Holder: b, StartDate: "2026-01-01", Count: 1},
	}})
	require.NoError(t, err)
	require.Equal(t, []uint64{1, 2, 3, 4}, resp.Ids)

	var issued []sdk.Event
	for _, e := range f.Ctx.EventManager().Events() {
		if e.Type == types.EventTypeIssueLicenses {
			issued = append(issued, e)
		}
	}
	require.Len(t, issued, 2)
	for i, want := range []struct{ holder, count, first, last string }{{a, "3", "1", "3"}, {b, "1", "4", "4"}} {
		e := issued[i]
		require.Equal(t, []string{"node"}, attrs(e, types.AttributeKeyLicenseTypeID))
		require.Equal(t, []string{want.holder}, attrs(e, types.AttributeKeyHolder))
		require.Equal(t, []string{want.count}, attrs(e, types.AttributeKeyCount))
		require.Equal(t, []string{want.first}, attrs(e, types.AttributeKeyFirstLicenseID))
		require.Equal(t, []string{want.last}, attrs(e, types.AttributeKeyLastLicenseID))
	}

	f.Ctx = f.Ctx.WithEventManager(sdk.NewEventManager())
	f.revoke(t, "node", 2, 4)
	e := findEvent(t, f.Ctx, types.EventTypeRevokeLicenses)
	require.Equal(t, []string{"node"}, attrs(e, types.AttributeKeyLicenseTypeID))
	require.Equal(t, []string{"2"}, attrs(e, types.AttributeKeyCount))
	var pairs []string
	for _, attr := range e.Attributes[2:] {
		pairs = append(pairs, attr.Key+"="+attr.Value)
	}
	require.Equal(t, []string{"license_id=2", "holder=" + a, "license_id=4", "holder=" + b}, pairs)
}

// TestVoteWeightQueries covers the three new queries.
func TestVoteWeightQueries(t *testing.T) {
	f := newVoteFixture(t, "node")
	q := keeper.NewQuerier(f.Keeper)
	a := sample.AccAddress()

	vs, err := q.VoteSettings(f.Ctx, &types.QueryVoteSettingsRequest{})
	require.NoError(t, err)
	require.Equal(t, types.DefaultVoteSettings(), vs.VoteSettings)

	f.setSettings(t, 5, "node", 2)
	f.issue(t, "node", a, 4)
	f.issue(t, "node", sample.AccAddress(), 1)

	vs, err = q.VoteSettings(f.Ctx, &types.QueryVoteSettingsRequest{})
	require.NoError(t, err)
	require.Equal(t, settings(5, "node", 2), vs.VoteSettings)

	hw, err := q.HolderVoteWeight(f.Ctx, &types.QueryHolderVoteWeightRequest{Holder: a})
	require.NoError(t, err)
	require.Equal(t, uint64(8), hw.Weight)
	require.Equal(t, uint64(5), hw.CappedWeight)

	hw, err = q.HolderVoteWeight(f.Ctx, &types.QueryHolderVoteWeightRequest{Holder: sample.AccAddress()})
	require.NoError(t, err)
	require.Zero(t, hw.Weight)
	require.Zero(t, hw.CappedWeight)

	_, err = q.HolderVoteWeight(f.Ctx, &types.QueryHolderVoteWeightRequest{})
	require.ErrorIs(t, err, types.ErrEmptyHolder)

	tot, err := q.TotalCappedVoteWeight(f.Ctx, &types.QueryTotalCappedVoteWeightRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(7), tot.Total)
}

// TestVoteWeightOverflowFailsClosed: arithmetic past uint64 fails instead of
// wrapping.
func TestVoteWeightOverflowFailsClosed(t *testing.T) {
	_, err := types.AddVoteWeight(^uint64(0), 1)
	require.ErrorIs(t, err, types.ErrVoteWeightOutOfRange)
	_, err = types.MulVoteWeight(1<<32, 1<<32)
	require.ErrorIs(t, err, types.ErrVoteWeightOutOfRange)

	f := newVoteFixture(t, "node")
	f.setSettings(t, 0, "node", 2)
	a := sample.AccAddress()
	require.NoError(t, f.Keeper.HolderVoteWeights.Set(f.Ctx, a, ^uint64(0)-1))
	_, err = f.ms.IssueLicenses(f.Ctx, &types.MsgIssueLicenses{Issuer: f.Owner, Entries: []types.IssueLicenseEntry{
		{LicenseTypeId: "node", Holder: a, StartDate: "2026-01-01", Count: 1},
	}})
	require.ErrorIs(t, err, types.ErrVoteWeightOutOfRange)
}

// TestRebuildRemovesStaleHolders: a settings change removes the stored weight
// of every holder whose weight drops to zero and rewrites the others.
func TestRebuildRemovesStaleHolders(t *testing.T) {
	f := newVoteFixture(t, "a", "b")
	h := []string{sample.AccAddress(), sample.AccAddress(), sample.AccAddress()}
	sort.Strings(h)
	f.issue(t, "a", h[0], 1)
	f.issue(t, "b", h[1], 1)
	f.issue(t, "a", h[2], 2)
	f.setSettings(t, 0, "a", 1, "b", 1)
	got, total := stored(t, f)
	require.Equal(t, map[string]uint64{h[0]: 1, h[1]: 1, h[2]: 2}, got)
	require.Equal(t, uint64(4), total)

	f.setSettings(t, 0, "b", 3)
	got, total = stored(t, f)
	require.Equal(t, map[string]uint64{h[1]: 3}, got)
	require.Equal(t, uint64(3), total)
}

// TestRevokeUnderflowGuards: a stored holder weight below the weight of the
// license being revoked, or a capped total below the amount being removed,
// can only come from drifted state. Revoke then fails with
// ErrVoteWeightOutOfRange instead of wrapping, and — run as the SDK runs a
// message, in a cache context that is dropped on error — changes nothing.
func TestRevokeUnderflowGuards(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tamper func(f *voteFixture, holder string)
	}{
		{"holder weight below the license weight", func(f *voteFixture, holder string) {
			require.NoError(t, f.Keeper.HolderVoteWeights.Set(f.Ctx, holder, 1))
		}},
		{"total below the amount removed", func(f *voteFixture, _ string) {
			require.NoError(t, f.Keeper.TotalCappedVoteWeight.Set(f.Ctx, 1))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A cap, so a wrapped holder weight would be capped back into
			// range rather than overflowing the total: only the guard can
			// catch it.
			f := newVoteFixture(t, "node")
			f.setSettings(t, 10, "node", 2)
			holder := sample.AccAddress()
			ids := f.issue(t, "node", holder, 2) // weight 4, total 4
			tc.tamper(f, holder)

			wBefore, _, tBefore := f.figures(t, holder)
			cacheCtx, _ := f.Ctx.CacheContext()
			_, err := f.ms.RevokeLicenses(cacheCtx, &types.MsgRevokeLicenses{Revoker: f.Owner, LicenseTypeId: "node", LicenseIds: ids[:1]})
			require.ErrorIs(t, err, types.ErrVoteWeightOutOfRange)

			// The cache context is not written, as on a failed tx.
			w, _, total := f.figures(t, holder)
			require.Equal(t, wBefore, w)
			require.Equal(t, tBefore, total)
			l, found, err := f.Keeper.GetLicense(f.Ctx, ids[0])
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, types.StatusActive, l.Status)
			n, err := f.Keeper.CountActiveLicenses(f.Ctx, holder, []string{"node"}, 0)
			require.NoError(t, err)
			require.Equal(t, uint64(2), n)
		})
	}
}
