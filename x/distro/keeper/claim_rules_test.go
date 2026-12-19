package keeper_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// rulesChain is a live chain from Nov 14 with heldTypes: Nov 14 voted with
// the chain's made-up root (2 leaves, not claimable), Nov 15 and Nov 16
// voted with real trees, all three FINALIZED; Nov 17 onward VOTING or
// APPROVED. Nov 15's tree has 12 leaves for recipients[i % 3], leaf 11
// already claimed. Nov 16's has a lite leaf for recipients[0], a nano leaf
// with an issued date that the network's claim check (hold) holds, and a
// lite leaf for blocked, which the test may block.
type rulesChain struct {
	*liveChain
	hold       *holdCheck
	tr15, tr16 *rewardTree
	recipients []string
	blocked    string
}

func newRulesChain(t *testing.T) *rulesChain {
	t.Helper()
	rc := &rulesChain{recipients: []string{sample.AccAddress(), sample.AccAddress(), addr32("thirty-two")}, blocked: sample.AccAddress()}
	rc.liveChain = newLiveChainWith(t, "2026-11-14", 1, heldTypes(t, "2026-11-14"))
	rc.hold = useHoldCheck(rc.liveChain)
	defs := rc.Keeper.TypeDefinitions()
	var s15 []leafSpec
	for i := 0; i < 12; i++ {
		s15 = append(s15, leafSpec{recipient: rc.recipients[i%3], rewardType: "network.node.lite", amount: math.NewInt(int64(1000 + i))})
	}
	rc.tr15 = newRewardTree(t, defs, "network", "2026-11-15", s15)
	rc.tr16 = newRewardTree(t, defs, "network", "2026-11-16", []leafSpec{
		{recipient: rc.recipients[0], rewardType: "network.node.lite", amount: math.NewInt(5000)},
		{recipient: rc.recipients[1], rewardType: "network.node.nano", amount: math.NewInt(6000), attrs: []string{"2026-10-21"}},
		{recipient: rc.blocked, rewardType: "network.node.lite", amount: math.NewInt(7000)},
	})
	rc.trees["2026-11-15"], rc.trees["2026-11-16"] = rc.tr15, rc.tr16
	finalizeOn(t, rc.liveChain, "2026-11-16")
	require.Equal(t, types.StatusFinalized, rc.dist(t, "2026-11-14").Status)
	require.Equal(t, types.StatusFinalized, rc.dist(t, "2026-11-15").Status)
	require.NotEqual(t, types.StatusFinalized, rc.dist(t, "2026-11-17").Status)
	_, err := rc.claim(t, "2026-11-25T00:00:00Z", rc.tr15.claim(rc.recipients[0], 11))
	require.NoError(t, err)
	return rc
}

// errClaimCheck is the error a test's claim check fails with.
var errClaimCheck = errors.New("the network's check could not run")

// One bad item among many fails the message with nothing paid and nothing
// written, for each kind of bad item; the same items without it pay.
func TestClaimOneBadItemPaysNothing(t *testing.T) {
	rc := newRulesChain(t)
	good := func() []types.ClaimItem {
		var items []types.ClaimItem
		for i := 0; i < 10; i++ {
			items = append(items, rc.tr15.item(i))
		}
		return items
	}
	item16 := func(i int, change func(it *types.ClaimItem)) types.ClaimItem {
		it := rc.tr16.item(i)
		if change != nil {
			change(&it)
		}
		return it
	}
	editDist := func(date string, edit func(d *types.Distribution)) func() {
		d := rc.dist(t, date)
		saved := d
		edit(&d)
		setDistribution(t, rc.Fixture, d)
		return func() { setDistribution(t, rc.Fixture, saved) }
	}
	moduleAddr := keepertest.ModuleAddress(types.ModuleName).String()
	cases := []struct {
		name  string
		item  types.ClaimItem
		setup func() func()
		want  error
	}{
		{"unknown distribution type", item16(0, func(it *types.ClaimItem) { it.DistributionType = "nosuch" }), nil, types.ErrUnknownDistributionType},
		{"no such date", item16(0, func(it *types.ClaimItem) { it.Day = "2027-01-01" }), nil, types.ErrDistributionNotFound},
		{"not finalized", item16(0, func(it *types.ClaimItem) { it.Day = "2026-11-17" }), nil, types.ErrDistributionNotFinalized},
		// A CLOSED date's rewards are all paid (D-180), but validity comes
		// first: a proof that does not lead to its root fails as invalid.
		{"closed, with a bad proof", item16(0, func(it *types.ClaimItem) { it.Day = "2026-11-14" }),
			func() func() {
				return editDist("2026-11-14", func(d *types.Distribution) {
					d.Status, d.LeavesClaimed, d.ClosedHeight = types.StatusClosed, d.Summary.RewardCount, 1
				})
			}, types.ErrInvalidProof},
		// D-187: the status matches what has been paid. A CLOSED date has
		// every reward paid; a FINALIZED one has fewer and no closed_height.
		{"closed with leaves_claimed below R", item16(0, nil), func() func() {
			return editDist("2026-11-16", func(d *types.Distribution) { d.Status = types.StatusClosed })
		}, types.ErrRecordMismatch},
		{"finalized with leaves_claimed equal to R", item16(0, nil), func() func() {
			return editDist("2026-11-16", func(d *types.Distribution) { d.LeavesClaimed = d.Summary.RewardCount })
		}, types.ErrRecordMismatch},
		{"finalized with a closed_height", item16(0, nil), func() func() {
			return editDist("2026-11-16", func(d *types.Distribution) { d.ClosedHeight = 5 })
		}, types.ErrRecordMismatch},
		{"paused", item16(0, nil), func() func() {
			s := rc.state(t)
			saved := s
			s.Pause = &types.DistributionTypePause{FromDay: day(t, "2026-11-16"), UpdatedBy: sample.AccAddress(), UpdatedHeight: 1, UpdatedTime: at(t, "2026-11-25T00:00:00Z")}
			require.NoError(t, rc.Keeper.DistributionTypeStates.Set(rc.Ctx, "network", s))
			return func() { require.NoError(t, rc.Keeper.DistributionTypeStates.Set(rc.Ctx, "network", saved)) }
		}, types.ErrDistributionPaused},
		{"record under another key", item16(0, nil), func() func() {
			key := collections.Join("network", day(t, "2026-11-16"))
			d := rc.dist(t, "2026-11-16")
			bad := d
			bad.Day++
			require.NoError(t, rc.Keeper.Distributions.Set(rc.Ctx, key, bad))
			return func() { require.NoError(t, rc.Keeper.Distributions.Set(rc.Ctx, key, d)) }
		}, types.ErrRecordMismatch},
		{"round record mismatch", item16(0, nil), func() func() {
			d := rc.dist(t, "2026-11-16")
			key := collections.Join3("network", d.Day, d.Round)
			r, err := rc.Keeper.DistributionRounds.Get(rc.Ctx, key)
			require.NoError(t, err)
			bad := r
			bad.Round++
			require.NoError(t, rc.Keeper.DistributionRounds.Set(rc.Ctx, key, bad))
			return func() { require.NoError(t, rc.Keeper.DistributionRounds.Set(rc.Ctx, key, r)) }
		}, types.ErrRecordMismatch},
		{"denomination changed", item16(0, nil), func() func() {
			return editDist("2026-11-16", func(d *types.Distribution) { d.Summary.RewardDenom = "other" })
		}, types.ErrRewardDenomMismatch},
		{"roots do not join to the approved root", item16(0, nil), func() func() {
			return editDist("2026-11-16", func(d *types.Distribution) { d.SummaryRoot = bytes.Repeat([]byte{7}, 32) })
		}, types.ErrApprovedRootMismatch},
		{"stored tree format version unsupported", item16(0, nil), func() func() {
			return editDist("2026-11-16", func(d *types.Distribution) { d.Summary.TreeFormatVersion = 9 })
		}, types.ErrUnsupportedFormatVersion},
		{"index beyond R", item16(0, func(it *types.ClaimItem) { it.Index = 3 }), nil, types.ErrIndexOutOfRange},
		{"unknown reward type", item16(0, func(it *types.ClaimItem) { it.RewardType = "network.node.none" }), nil, types.ErrUnknownRewardType},
		{"attributes on a plain leaf", item16(0, func(it *types.ClaimItem) { it.Attributes = []string{"1"} }), nil, types.ErrInvalidAttributes},
		{"attribute not canonical", item16(1, func(it *types.ClaimItem) { it.Attributes = []string{"2026-10-21T00:00:00Z"} }), nil, types.ErrInvalidAttributes},
		{"too many attributes", item16(1, func(it *types.ClaimItem) { it.Attributes = []string{"2026-10-21", "2026-10-22"} }), nil, types.ErrInvalidAttributes},
		{"recipient not canonical", item16(0, func(it *types.ClaimItem) { it.Recipient = "nope" }), nil, types.ErrInvalidAddress},
		{"amount negative", item16(0, func(it *types.ClaimItem) { it.Amount = math.NewInt(-1) }), nil, types.ErrInvalidAmount},
		{"amount 0", item16(0, func(it *types.ClaimItem) { it.Amount = math.ZeroInt() }), nil, types.ErrInvalidAmount},
		{"bad proof", item16(0, func(it *types.ClaimItem) { it.Amount = it.Amount.AddRaw(1) }), nil, types.ErrInvalidProof},
		{"proof too long", item16(0, func(it *types.ClaimItem) { it.Proof = make([][]byte, 41); fillWords(it.Proof) }), nil, types.ErrInvalidProof},
		// An item already paid stops the message (D-180), but only after
		// every validity check: its bad proof fails the message first.
		{"already claimed, with a bad proof", func() types.ClaimItem {
			it := rc.tr15.item(11)
			it.Amount = it.Amount.AddRaw(1)
			return it
		}(), nil, types.ErrInvalidProof},
		// A held recipient with one item already paid and others not: the
		// ineligible ones decide the error, as someone may need to act
		// (D-180, D-181).
		{"already paid, for a held recipient with other items", rc.tr15.item(11), func() func() {
			require.NoError(t, rc.Keeper.WalletHolds.Set(rc.Ctx, sdk.MustAccAddressFromBech32(rc.recipients[2]),
				types.WalletHold{Wallet: rc.recipients[2], HeldBy: rc.Authority, Height: 1, Time: at(t, "2026-11-25T00:00:00Z")}))
			return func() {
				require.NoError(t, rc.Keeper.WalletHolds.Remove(rc.Ctx, sdk.MustAccAddressFromBech32(rc.recipients[2])))
			}
		}, types.ErrClaimIneligible},
		{"already paid", rc.tr15.item(11), nil, types.ErrClaimAlreadyPaid},
		{"held recipient", item16(0, nil), func() func() {
			require.NoError(t, rc.Keeper.WalletHolds.Set(rc.Ctx, sdk.MustAccAddressFromBech32(rc.recipients[0]),
				types.WalletHold{Wallet: rc.recipients[0], HeldBy: rc.Authority, Height: 1, Time: at(t, "2026-11-25T00:00:00Z")}))
			return func() {
				require.NoError(t, rc.Keeper.WalletHolds.Remove(rc.Ctx, sdk.MustAccAddressFromBech32(rc.recipients[0])))
			}
		}, types.ErrClaimIneligible},
		{"duplicate item", rc.tr15.item(4), nil, types.ErrDuplicateClaim},
		{"the network's check refuses", item16(1, nil), nil, types.ErrClaimIneligible},
		{"the network's check fails", item16(0, nil), func() func() {
			rc.hold.Err = errClaimCheck
			return func() { rc.hold.Err = nil }
		}, errClaimCheck},
		{"over the summary's total", item16(0, nil), func() func() {
			return editDist("2026-11-16", func(d *types.Distribution) { d.Summary.RewardTotal = math.NewInt(4999) })
		}, types.ErrClaimExceedsTotal},
		{"over supply.max_supply", item16(0, nil), func() func() {
			m := rc.Bank.GetSupply(rc.Ctx, rc.Config.RewardDenom).Amount.AddRaw(100)
			rc.setConfig(func(c *types.Config) { c.Supply.MaxSupply = m })
			return func() { rc.setConfig(func(c *types.Config) { c.Supply.MaxSupply = math.ZeroInt() }) }
		}, types.ErrMaxSupplyExceeded},
		{"minted past the finalized total", item16(0, nil), func() func() {
			totals, err := rc.Keeper.GetModuleTotals(rc.Ctx)
			require.NoError(t, err)
			low := totals
			low.FinalizedTotal = totals.MintedTotal.AddRaw(100)
			require.NoError(t, rc.Keeper.ModuleTotals.Set(rc.Ctx, low))
			return func() { require.NoError(t, rc.Keeper.ModuleTotals.Set(rc.Ctx, totals)) }
		}, types.ErrMintExceedsFinalized},
		{"minted past the schedule", item16(0, nil), func() func() {
			saved := rc.Rules.Emission
			rc.Rules.Emission = keepertest.Schedule{OriginDay: saved.OriginDay, CycleAmount: math.NewInt(1461), CycleDays: 1461,
				DecayNumerator: 1, DecayDenominator: 2}
			return func() { rc.Rules.Emission = saved }
		}, types.ErrMintExceedsSchedule},
		{"schedule unreadable", item16(0, nil), func() func() {
			rc.Rules.BeforeSchedule = func(uint32, bool) error { return fmt.Errorf("no schedule") }
			return func() { rc.Rules.BeforeSchedule = nil }
		}, types.ErrLimitUnavailable},
		{"schedule panics", item16(0, nil), func() func() {
			rc.Rules.BeforeSchedule = func(uint32, bool) error { panic("schedule") }
			return func() { rc.Rules.BeforeSchedule = nil }
		}, types.ErrLimitUnavailable},
		{"supply past the schedule", item16(0, nil), func() func() {
			rc.setConfig(func(c *types.Config) {
				c.Supply = types.SupplyConfig{Check: true, Base: math.ZeroInt(), MaxSupply: math.ZeroInt()}
			})
			saved := rc.Bank.ExtraSupply
			rc.Bank.ExtraSupply = sdk.NewCoins(sdk.NewCoin(rc.Config.RewardDenom, math.NewIntWithDecimal(1, 40)))
			return func() {
				rc.Bank.ExtraSupply = saved
				rc.setConfig(func(c *types.Config) { c.Supply = types.SupplyConfig{Base: math.ZeroInt(), MaxSupply: math.ZeroInt()} })
			}
		}, types.ErrSupplyExceedsSchedule},
		{"recipient the bank refuses", item16(2, nil), func() func() {
			rc.Bank.Blocked[rc.blocked] = true
			return func() { delete(rc.Bank.Blocked, rc.blocked) }
		}, types.ErrInvalidAddress},
		{"the app gives the module account no Minter permission", item16(0, nil), func() func() {
			saved, stored := rc.Accounts.Permissions[types.ModuleName], rc.Accounts.Stored[moduleAddr]
			rc.Accounts.Permissions[types.ModuleName] = []string{authtypes.Burner}
			delete(rc.Accounts.Stored, moduleAddr) // none stored yet: the app's permissions decide
			return func() {
				rc.Accounts.Permissions[types.ModuleName] = saved
				if stored != nil {
					rc.Accounts.Stored[moduleAddr] = stored
				}
			}
		}, types.ErrMinterUnavailable},
		{"stored module account cannot mint", item16(0, nil), func() func() {
			rc.Accounts.StoreModuleAccount(types.ModuleName, authtypes.Burner)
			return func() { delete(rc.Accounts.Stored, moduleAddr) }
		}, types.ErrMinterUnavailable},
		{"stored account not a module account", item16(0, nil), func() func() {
			rc.Accounts.Stored[moduleAddr] = authtypes.NewBaseAccountWithAddress(keepertest.ModuleAddress(types.ModuleName))
			return func() { delete(rc.Accounts.Stored, moduleAddr) }
		}, types.ErrMinterUnavailable},
	}
	for _, c := range cases {
		restore := func() {}
		if c.setup != nil {
			restore = c.setup()
		}
		items := good()
		items = append(items[:5], append([]types.ClaimItem{c.item}, items[5:]...)...)
		minted, sends := rc.Bank.Minted, rc.Bank.Sends
		var err error
		ctx := rc.tx(t, "2026-11-25T01:00:00Z")
		writes := storeOps(t, rc.Fixture, func() { _, err = rc.ms.Claim(ctx, claimOf(sample.AccAddress(), items...)) })
		require.ErrorIs(t, err, c.want, c.name)
		require.Empty(t, writes, c.name)
		require.Equal(t, minted, rc.Bank.Minted, c.name)
		require.Equal(t, sends, rc.Bank.Sends, c.name)
		require.Empty(t, ctx.EventManager().Events(), c.name)
		restore()
	}
	// Too many items.
	var many []types.ClaimItem
	for i := 0; i < 51; i++ {
		many = append(many, rc.tr15.item(i%10))
	}
	_, err := rc.claim(t, "2026-11-25T02:00:00Z", claimOf(sample.AccAddress(), many...))
	require.ErrorIs(t, err, types.ErrTooManyClaims)
	_, err = rc.claim(t, "2026-11-25T02:00:00Z", claimOf(sample.AccAddress()))
	require.ErrorIs(t, err, types.ErrNoClaims)

	// The good items pay, and the chain round-trips.
	_, err = rc.claim(t, "2026-11-25T03:00:00Z", claimOf(sample.AccAddress(), good()...))
	require.NoError(t, err)
	require.Equal(t, uint64(11), rc.dist(t, "2026-11-15").LeavesClaimed)
	rc.roundTrip(t)
}

// prefixOps runs fn with the store traced and counts, per collection
// prefix, the distinct keys read (by get or iteration) and the writes.
func prefixOps(t testing.TB, f *keepertest.Fixture, fn func()) map[string][2]int {
	t.Helper()
	var trace bytes.Buffer
	f.Store.SetTracer(&trace)
	fn()
	f.Store.SetTracer(nil)
	names := map[byte]string{
		types.DistributionsPrefix[0]: "distributions", types.DistributionRoundsPrefix[0]: "rounds",
		types.DistributionTypeStatesPrefix[0]: "type states", 6: "retired prefix 6",
		types.ClaimChunksPrefix[0]: "chunks", types.ModuleTotalsPrefix[0]: "module totals",
		23: "retired prefix 23", types.ClosedDaysToPrunePrefix[0]: "prune queue",
		types.WalletHoldsPrefix[0]: "wallet holds",
	}
	out := map[string][2]int{}
	seen := map[string]bool{}
	dec := json.NewDecoder(&trace)
	for dec.More() {
		var o struct {
			Operation string `json:"operation"`
			Key       []byte `json:"key"`
		}
		require.NoError(t, dec.Decode(&o))
		if len(o.Key) == 0 {
			continue
		}
		name := names[o.Key[0]]
		if name == "" {
			name = fmt.Sprintf("prefix %d", o.Key[0])
		}
		c := out[name]
		switch o.Operation {
		case "read", "iterKey":
			if !seen[o.Operation+string(o.Key)] {
				seen[o.Operation+string(o.Key)] = true
				c[0]++
			}
		case "write", "delete":
			c[1]++
		}
		out[name] = c
	}
	return out
}

// A batch of 50 items over 3 distributions reads and writes each
// distribution once, each chunk once, the module totals once; and gives
// byte-identical state and the same payments as the same items sent one a
// message, from the same state, in the same block.
func TestClaimGroupedEqualsOneByOne(t *testing.T) {
	recipients := []string{sample.AccAddress(), sample.AccAddress(), addr32("grouped"), sample.AccAddress()}
	lc := newLiveChain(t, "2026-11-14", 1)
	defs := lc.Keeper.TypeDefinitions()
	trees := map[string]*rewardTree{}
	for k, date := range []string{"2026-11-15", "2026-11-16", "2026-11-17"} {
		var specs []leafSpec
		for i := 0; i < 600; i++ {
			specs = append(specs, leafSpec{recipient: recipients[(i+k)%4], rewardType: []string{"network.node.lite", "network.node.trust"}[i%2],
				amount: math.NewInt(int64(100 + i))})
		}
		trees[date] = newRewardTree(t, defs, "network", date, specs)
		lc.trees[date] = trees[date]
	}
	finalizeOn(t, lc, "2026-11-17")
	// 17 items of Nov 15 in chunk 0, 17 of Nov 16 across chunks 0 and 1,
	// 16 of Nov 17 across chunks 1 and 2: five chunks, in a mixed order.
	var items []types.ClaimItem
	for i := 0; i < 17; i++ {
		items = append(items, trees["2026-11-16"].item(247+i), trees["2026-11-15"].item(16-i))
	}
	for i := 0; i < 16; i++ {
		items = append(items, trees["2026-11-17"].item(505+i*2))
	}
	require.Len(t, items, 50)
	before, err := lc.Keeper.ExportGenesis(lc.Ctx)
	require.NoError(t, err)
	claimer := sample.AccAddress()
	when := at(t, "2026-12-01T10:00:00Z")
	height := lc.height + 1

	// Grouped, with the store traced and the gas metered.
	ctx := lc.Ctx.WithBlockHeight(height).WithBlockTime(when).WithEventManager(sdk.NewEventManager()).WithGasMeter(storetypes.NewInfiniteGasMeter())
	var ops map[string][2]int
	ops = prefixOps(t, lc.Fixture, func() {
		_, err = lc.ms.Claim(ctx, claimOf(claimer, items...))
	})
	require.NoError(t, err)
	gas50 := ctx.GasMeter().GasConsumed()
	require.Equal(t, [2]int{3, 3}, ops["distributions"], "each distribution read and written once")
	require.Equal(t, [2]int{3, 0}, ops["rounds"])
	require.Equal(t, [2]int{1, 0}, ops["type states"])
	require.NotContains(t, ops, "retired prefix 6", "a claim reads nothing about algorithms from state (D-192)")
	require.Equal(t, [2]int{5, 5}, ops["chunks"], "each chunk read and written once")
	require.Equal(t, [2]int{1, 1}, ops["module totals"])
	require.NotContains(t, ops, "retired prefix 23", "a claim reads no emission settings: none are stored")
	require.Equal(t, [2]int{4, 0}, ops["wallet holds"], "each recipient's hold read once")
	require.Len(t, ops, 6, "nothing else: %v", ops)
	require.Equal(t, 1, lc.Bank.MintCalls)
	require.Equal(t, 4, lc.Bank.Sends, "one transfer per recipient")
	require.Len(t, ctx.EventManager().Events(), 50, "one reward_claimed per item")
	grouped, err := lc.Keeper.ExportGenesis(ctx)
	require.NoError(t, err)

	// The same items, one a message, on a copy of the state before.
	f := keepertest.NewFixture(t)
	f.Rules.Types, f.Rules.Uncovered, f.Rules.Emission = lc.Rules.Types, lc.Rules.Uncovered, lc.Rules.Emission
	f.SetTypes(lc.Types...)
	f.Ctx = f.Ctx.WithChainID(voteChain)
	f.Bank.Fund(keepertest.ModuleAddress(types.ModuleName).String(), lc.Bank.ModuleBalance()...)
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, before))
	ms := newMsgServer(f)
	one := f.Ctx.WithBlockHeight(height).WithBlockTime(when).WithEventManager(sdk.NewEventManager()).WithGasMeter(storetypes.NewInfiniteGasMeter())
	var gas1 uint64
	for i, it := range items {
		start := one.GasMeter().GasConsumed()
		_, err := ms.Claim(one, claimOf(claimer, it))
		require.NoError(t, err, i)
		if i == 0 {
			gas1 = one.GasMeter().GasConsumed() - start
		}
	}
	single, err := f.Keeper.ExportGenesis(one)
	require.NoError(t, err)
	require.Equal(t, grouped, single)
	gb, err := grouped.Marshal()
	require.NoError(t, err)
	sb, err := single.Marshal()
	require.NoError(t, err)
	require.Equal(t, gb, sb, "byte-identical")
	for _, r := range recipients {
		require.Equal(t, balance(lc.Fixture, r), balance(f, r), r)
	}
	require.Equal(t, lc.Bank.Minted, f.Bank.Minted)
	require.Equal(t, 50, f.Bank.MintCalls)
	t.Logf("store gas: 1 item %d, 50 items grouped %d, 50 items one a message %d", gas1, gas50, one.GasMeter().GasConsumed())
	require.Less(t, gas50, one.GasMeter().GasConsumed())
}

// Pruning removes CLOSED dates' chunks only, at most
// performance.max_prune_per_block a block across types, after the votes,
// in type, date and chunk order; it lowers closed_days_to_prune and
// empties the queue as each date's chunks go; a block with nothing to
// prune reads and writes nothing more. FINALIZED dates' chunks stay.
func TestPruneClaimChunks(t *testing.T) {
	f := lifecycleFrom(t, "2026-11-01")
	f.SetConfig(func() types.Config {
		c := f.Config
		c.Performance.MaxPrunePerBlock = 3
		c.Performance.PruneClaimChunks = true
		return c
	}())
	ctx := f.Ctx
	bits := func() []byte { b := make([]byte, 32); b[0] = 1; return b }
	put := func(typ, date string, chunks ...uint64) {
		if date != "2026-11-03" {
			setDistribution(t, f, closedPaid(typ, day(t, date)))
		}
		for _, c := range chunks {
			require.NoError(t, f.Keeper.ClaimChunks.Set(ctx, collections.Join3(typ, day(t, date), c),
				types.ClaimChunk{DistributionType: typ, Day: day(t, date), Chunk: c, Bits: bits()}))
		}
	}
	queue := func(typ, date string) {
		require.NoError(t, f.Keeper.ClosedDaysToPrune.Set(ctx, collections.Join(typ, day(t, date))))
	}
	// network: Nov 2 (3 chunks) and Nov 4 (2) CLOSED; Nov 3 FINALIZED (2).
	// staking: Nov 2 (2) CLOSED.
	put("network", "2026-11-02", 0, 1, 2)
	put("network", "2026-11-03", 0, 5)
	put("network", "2026-11-04", 3, 4)
	put("staking", "2026-11-02", 0, 1)
	queue("network", "2026-11-02")
	queue("network", "2026-11-04")
	queue("staking", "2026-11-02")
	states := func() []types.DistributionTypeState {
		var out []types.DistributionTypeState
		require.NoError(t, f.Keeper.DistributionTypeStates.Walk(ctx, nil, func(_ string, s types.DistributionTypeState) (bool, error) {
			out = append(out, s)
			return false, nil
		}))
		return out
	}
	for _, s := range states() {
		s.ClosedDaysToPrune = map[string]uint32{"network": 2, "staking": 1}[s.DistributionType]
		require.NoError(t, f.Keeper.DistributionTypeStates.Set(ctx, s.DistributionType, s))
	}
	left := func(typ, date string) int {
		n := 0
		require.NoError(t, f.Keeper.ClaimChunks.Walk(ctx, collections.NewSuperPrefixedTripleRange[string, uint32, uint64](typ, day(t, date)),
			func(collections.Triple[string, uint32, uint64], types.ClaimChunk) (bool, error) {
				n++
				return false, nil
			}))
		return n
	}
	counts := func() []int {
		return []int{left("network", "2026-11-02"), left("network", "2026-11-03"), left("network", "2026-11-04"), left("staking", "2026-11-02")}
	}
	step := func() readCount {
		ss := states()
		return storeReads(t, f, func() { require.NoError(t, keeper.PruneVotesForTest(ctx, f.Keeper, ss)) })
	}
	// Block 1: network Nov 2's three chunks; its queue entry goes and the
	// state is written (3 deletes + 1 queue delete + 1 state write).
	r := step()
	require.Equal(t, []int{0, 2, 2, 2}, counts())
	require.Equal(t, 5, r.Writes)
	// Block 2: network Nov 4's two, then staking Nov 2's first.
	step()
	require.Equal(t, []int{0, 2, 0, 1}, counts())
	// Block 3: staking's last.
	step()
	require.Equal(t, []int{0, 2, 0, 0}, counts(), "FINALIZED Nov 3 keeps its chunks")
	for _, s := range states() {
		require.Zero(t, s.ClosedDaysToPrune, s.DistributionType)
	}
	empty := true
	require.NoError(t, f.Keeper.ClosedDaysToPrune.Walk(ctx, nil, func(collections.Pair[string, uint32]) (bool, error) {
		empty = false
		return true, nil
	}))
	require.True(t, empty)
	// Nothing to prune: no read and no write.
	r = step()
	require.Zero(t, r.Writes)
	require.Zero(t, r.Total())
}

// Genesis refuses claim state that does not add up (Technical reference
// 13): every rule of validateClaims and validateClaimFields. The export of
// a chain with claims and a closed date passes.
func TestGenesisClaimValidation(t *testing.T) {
	rc := newRulesChain(t)
	_, err := rc.claim(t, "2026-11-25T01:00:00Z", rc.tr16.claim(rc.recipients[0], 0, 2))
	require.NoError(t, err)
	rc.hold.Released[rc.recipients[1]+"/2026-10-21"] = true
	_, err = rc.claim(t, "2026-11-25T01:00:01Z", rc.tr16.claim(rc.recipients[0], 1))
	require.NoError(t, err)
	require.Equal(t, types.StatusClosed, rc.dist(t, "2026-11-16").Status)
	base := rc.roundTrip(t)
	require.NotEmpty(t, base.ClaimChunks)
	defs := rc.Keeper.TypeDefinitions()
	dist := func(gs *types.GenesisState, date string) *types.Distribution {
		for i := range gs.Distributions {
			if gs.Distributions[i].DistributionType == "network" && gs.Distributions[i].Day == day(t, date) {
				return &gs.Distributions[i]
			}
		}
		t.Fatalf("no %s", date)
		return nil
	}
	chunk := func(gs *types.GenesisState, date string) *types.ClaimChunk {
		for i := range gs.ClaimChunks {
			if gs.ClaimChunks[i].Day == day(t, date) {
				return &gs.ClaimChunks[i]
			}
		}
		t.Fatalf("no chunk for %s", date)
		return nil
	}
	for name, c := range map[string]struct {
		mutate func(gs *types.GenesisState)
		want   string
	}{
		"bits of 31 bytes":        {func(gs *types.GenesisState) { chunk(gs, "2026-11-15").Bits = chunk(gs, "2026-11-15").Bits[:31] }, "bits are 31 bytes"},
		"no bit set":              {func(gs *types.GenesisState) { chunk(gs, "2026-11-15").Bits = make([]byte, 32) }, "no bit set"},
		"bit at R":                {func(gs *types.GenesisState) { chunk(gs, "2026-11-15").Bits[1] |= 0x10 }, "at or beyond R"},
		"chunk beyond R":          {func(gs *types.GenesisState) { chunk(gs, "2026-11-15").Chunk = 1 }, "beyond the distribution's"},
		"chunk listed twice":      {func(gs *types.GenesisState) { gs.ClaimChunks = append(gs.ClaimChunks, *chunk(gs, "2026-11-15")) }, "listed twice"},
		"chunk of a voting date":  {func(gs *types.GenesisState) { chunk(gs, "2026-11-15").Day = day(t, "2026-11-17") }, "only a finalized one is claimed"},
		"chunk of no date":        {func(gs *types.GenesisState) { chunk(gs, "2026-11-15").Day = day(t, "2027-01-01") }, "no such distribution"},
		"bits and count disagree": {func(gs *types.GenesisState) { dist(gs, "2026-11-15").LeavesClaimed++ }, "its claim chunks have"},
		"closed date leaf unpaid": {func(gs *types.GenesisState) { chunk(gs, "2026-11-16").Bits[0] = 0x05 }, "unpaid in a CLOSED distribution"},
		"minted total":            {func(gs *types.GenesisState) { gs.ModuleTotals.MintedTotal = gs.ModuleTotals.MintedTotal.AddRaw(1) }, "minted_total"},
		"finalized total": {func(gs *types.GenesisState) {
			gs.ModuleTotals.FinalizedTotal = gs.ModuleTotals.FinalizedTotal.AddRaw(1)
		}, "finalized_total"},
		"finalized total unset": {func(gs *types.GenesisState) { gs.ModuleTotals.FinalizedTotal = math.Int{} }, "finalized_total"},
		"finalized total negative": {func(gs *types.GenesisState) {
			gs.ModuleTotals.FinalizedTotal = math.NewInt(-1)
		}, "finalized_total"},
		"minted above finalized": {func(gs *types.GenesisState) {
			// Both sums still match their distributions only if a
			// distribution claims more than its reward_total, which is
			// refused too; the order check is the first to fire here.
			gs.ModuleTotals.MintedTotal = gs.ModuleTotals.FinalizedTotal.AddRaw(1)
		}, "minted_total"},
		"a voting date's reward_total counted": {func(gs *types.GenesisState) {
			gs.ModuleTotals.FinalizedTotal = gs.ModuleTotals.FinalizedTotal.Add(dist(gs, "2026-11-17").Summary.RewardTotal).AddRaw(1)
		}, "finalized_total"},
		"closed_days_to_prune": {func(gs *types.GenesisState) { gs.TypeStates[0].ClosedDaysToPrune = 0 }, "closed_days_to_prune"},
		"claimed over the total": {func(gs *types.GenesisState) {
			d := dist(gs, "2026-11-15")
			d.AmountClaimed = d.Summary.RewardTotal.AddRaw(1)
		}, "more than the summary's total"},
		"all paid but FINALIZED":    {func(gs *types.GenesisState) { d := dist(gs, "2026-11-15"); d.LeavesClaimed = d.Summary.RewardCount }, "the claim that pays the last leaf closes it"},
		"CLOSED with a leaf unpaid": {func(gs *types.GenesisState) { dist(gs, "2026-11-16").LeavesClaimed = 2 }, "CLOSED with 2 of 3 leaves paid"},
		"more leaves paid than R":   {func(gs *types.GenesisState) { d := dist(gs, "2026-11-15"); d.LeavesClaimed = d.Summary.RewardCount + 1 }, "is more than its 12 reward leaves"},
		"closed at height 0": {func(gs *types.GenesisState) {
			d := dist(gs, "2026-11-16")
			d.ClosedHeight = 0
		}, "closes at or after its finalization"},
		"closed before finalized": {func(gs *types.GenesisState) {
			d := dist(gs, "2026-11-16")
			d.ClosedTime = d.FinalizedTime.Add(-time.Second)
		}, "closes at or after its finalization"},
		"claims on a voting date":  {func(gs *types.GenesisState) { dist(gs, "2026-11-17").LeavesClaimed = 1 }, "carries claim fields"},
		"negative amount_claimed":  {func(gs *types.GenesisState) { dist(gs, "2026-11-15").AmountClaimed = math.NewInt(-1) }, "amount_claimed must be >= 0"},
		"amount with no leaf paid": {func(gs *types.GenesisState) { dist(gs, "2026-11-14").AmountClaimed = math.NewInt(1) }, "with no leaf paid"},
	} {
		gs := cloneGenesis(t, rc.Fixture, base)
		c.mutate(gs)
		require.ErrorContains(t, gs.ValidateWithTypes(defs), c.want, name)
	}
	// Part of a CLOSED date's chunks, as pruning leaves them, is accepted.
	gs := cloneGenesis(t, rc.Fixture, base)
	var kept []types.ClaimChunk
	for _, c := range gs.ClaimChunks {
		if c.Day != day(t, "2026-11-16") {
			kept = append(kept, c)
		}
	}
	gs.ClaimChunks = kept
	gs.TypeStates[0].ClosedDaysToPrune = 0
	require.NoError(t, gs.ValidateWithTypes(defs))
	// A closed_height below the finalized_height is accepted: heights are
	// not compared, since a date finalized before a restart from an export
	// closes at a height of the new chain (TestCloseAfterRestartFromExport).
	gs = cloneGenesis(t, rc.Fixture, base)
	d := dist(gs, "2026-11-16")
	d.ClosedHeight = d.FinalizedHeight - 1
	require.NoError(t, gs.ValidateWithTypes(defs))
	// Wallet holds are imported and validated (TestWalletHoldGenesis).
	gs = cloneGenesis(t, rc.Fixture, base)
	gs.WalletHolds = []types.WalletHold{{}}
	require.ErrorContains(t, gs.ValidateWithTypes(defs), "wallet hold 0")

	// The invariants catch a chunk under another key and a queue that
	// does not match.
	require.NoError(t, rc.Keeper.CheckInvariants(rc.Ctx))
	c := *chunk(base, "2026-11-15")
	c.Chunk = 9
	require.NoError(t, rc.Keeper.ClaimChunks.Set(rc.Ctx, collections.Join3("network", c.Day, uint64(0)), c))
	require.ErrorIs(t, rc.Keeper.CheckClaims(rc.Ctx), types.ErrRecordMismatch)
	c.Chunk = 0
	require.NoError(t, rc.Keeper.ClaimChunks.Set(rc.Ctx, collections.Join3("network", c.Day, uint64(0)), c))
	require.NoError(t, rc.Keeper.ClosedDaysToPrune.Remove(rc.Ctx, collections.Join("network", day(t, "2026-11-16"))))
	require.ErrorContains(t, rc.Keeper.CheckClaims(rc.Ctx), "prune queue")
}

// NewKeeper refuses an app whose module account permissions give distro no
// Minter permission: claims mint what they pay.
func TestNewKeeperNeedsMinter(t *testing.T) {
	bank := keepertest.NewBank()
	accounts := keepertest.NewAccounts(bank)
	accounts.Permissions[types.ModuleName] = []string{authtypes.Burner}
	defer func() {
		r := recover()
		require.NotNil(t, r)
		require.Contains(t, fmt.Sprint(r), authtypes.Minter)
	}()
	registry := codectypes.NewInterfaceRegistry()
	keeper.NewKeeper(codec.NewProtoCodec(registry), runtime.NewKVStoreService(storetypes.NewKVStoreKey("minter")), log.NewNopLogger(), "",
		nil, nil, nil, types.BondKeepers{Bank: bank, Account: accounts},
		keepertest.TestConfig(), []types.Algorithm{keepertest.NoTypesAlgorithm()}, keepertest.NewRules(), types.NoSummaryCheck{}, nil, nil, types.OneTreeFormat(1))
}

// ClaimStatus: 1 to 100 indexes, each below R once the date is finalized;
// a date not finalized has nothing claimed.
func TestClaimStatusQuery(t *testing.T) {
	rc := newRulesChain(t)
	q := queryServer(rc.Fixture)
	_, err := q.ClaimStatus(rc.Ctx, nil)
	require.Error(t, err)
	_, err = q.ClaimStatus(rc.Ctx, &types.QueryClaimStatusRequest{DistributionType: "network", Day: "2026-11-15"})
	require.ErrorContains(t, err, "1 to 100")
	_, err = q.ClaimStatus(rc.Ctx, &types.QueryClaimStatusRequest{DistributionType: "network", Day: "2026-11-15", Indexes: make([]uint64, 101)})
	require.ErrorContains(t, err, "1 to 100")
	_, err = q.ClaimStatus(rc.Ctx, &types.QueryClaimStatusRequest{DistributionType: "network", Day: "2026-11-15", Indexes: []uint64{12}})
	require.ErrorContains(t, err, "12 reward leaves")
	res, err := q.ClaimStatus(rc.Ctx, &types.QueryClaimStatusRequest{DistributionType: "network", Day: "2026-11-15", Indexes: []uint64{11, 0, 11}})
	require.NoError(t, err)
	require.Equal(t, []types.LeafClaimStatus{{Index: 11, Claimed: true}, {Index: 0}, {Index: 11, Claimed: true}}, res.Claims)
	require.Equal(t, uint64(12), res.RewardCount)
	require.Equal(t, uint64(1), res.LeavesClaimed)
	res, err = q.ClaimStatus(rc.Ctx, &types.QueryClaimStatusRequest{DistributionType: "network", Day: "2026-11-17", Indexes: []uint64{0, 99}})
	require.NoError(t, err)
	require.Equal(t, []types.LeafClaimStatus{{Index: 0}, {Index: 99}}, res.Claims)
	_, err = q.ClaimStatus(rc.Ctx, &types.QueryClaimStatusRequest{DistributionType: "network", Day: "2027-01-01", Indexes: []uint64{0}})
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
}
