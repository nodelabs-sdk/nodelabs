package keeper_test

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle/merkletest"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// leafSpec is a reward leaf as a test writes it.
type leafSpec struct {
	recipient  string
	rewardType string
	amount     math.Int
	attrs      []string
}

// rewardTree is a real rewards subtree of a network date, for chainID
// voteChain: its leaves, root and every leaf's aunts, and the
// algorithm its votes state.
type rewardTree struct {
	typ, date string
	// algorithm is the algorithm whose fields encode the leaves'
	// attributes, the algorithm the vote states.
	algorithm uint32
	specs     []leafSpec
	leaves    []merkle.RewardLeaf
	root      merkle.Word
	aunts     [][]merkle.Word
	// summaryLeaves, when above 0, is the summary leaf count its votes
	// state; otherwise 4.
	summaryLeaves int
}

// newRewardTree builds the tree of specs for typ's date, encoding each
// leaf's attributes with its reward type's fields in algorithm 1 of
// defs.
func newRewardTree(t testing.TB, defs types.TypeDefinitions, typ, date string, specs []leafSpec) *rewardTree {
	t.Helper()
	return newRewardTreeV(t, defs, 1, typ, date, specs)
}

// newRewardTreeV is newRewardTree with the fields of algorithm
// algorithm.
func newRewardTreeV(t testing.TB, defs types.TypeDefinitions, algorithm uint32, typ, date string, specs []leafSpec) *rewardTree {
	t.Helper()
	d, err := types.DayFromDate(date)
	require.NoError(t, err)
	tr := &rewardTree{typ: typ, date: date, algorithm: algorithm, specs: specs, leaves: make([]merkle.RewardLeaf, len(specs))}
	for i, s := range specs {
		tr.leaves[i] = rewardLeaf(t, defs, algorithm, typ, d, uint64(i), s)
	}
	tr.root, tr.aunts, err = merkletest.RewardsTree(tr.leaves)
	require.NoError(t, err)
	return tr
}

// rewardLeaf encodes one leaf as the chain builds it, with the attribute
// fields algorithm algorithm gives the reward type.
func rewardLeaf(t testing.TB, defs types.TypeDefinitions, algorithm uint32, typ string, day uint32, index uint64, s leafSpec) merkle.RewardLeaf {
	t.Helper()
	addr, err := sdk.AccAddressFromBech32(s.recipient)
	require.NoError(t, err)
	recipient, err := merkle.AddressWord(addr)
	require.NoError(t, err)
	var words []*merkle.Word
	if len(s.attrs) > 0 {
		rt, ok := defs.RewardTypeOf(algorithm, typ, s.rewardType)
		require.True(t, ok, s.rewardType)
		words, err = types.EncodeAttributes(rt, s.attrs)
		require.NoError(t, err)
	}
	return merkle.RewardLeaf{
		ChainIDHash: types.ChainIDHash(voteChain), DistributionTypeID: merkle.TypeIDWord(typ), Day: uint64(day), Index: index,
		Recipient: recipient, RewardTypeID: merkle.TypeIDWord(s.rewardType), Amount: s.amount.BigInt(),
		AttributesHash: merkle.AttributesHash(words),
	}
}

// total is the sum of the leaves' amounts.
func (tr *rewardTree) total() math.Int {
	sum := math.ZeroInt()
	for _, s := range tr.specs {
		sum = sum.Add(s.amount)
	}
	return sum
}

// vote is agent's vote for the tree in round, at the snapshot height, in
// SDK Tree Format version 1.
func (tr *rewardTree) vote(agent string, round uint32, height int64) *types.MsgVote {
	return tr.voteIn(agent, round, height, merkle.TreeFormatVersion1)
}

// voteIn is vote with the summary in the given SDK Tree Format version.
func (tr *rewardTree) voteIn(agent string, round uint32, height int64, format uint32) *types.MsgVote {
	byType := map[string]math.Int{}
	for _, s := range tr.specs {
		if a, ok := byType[s.rewardType]; ok {
			byType[s.rewardType] = a.Add(s.amount)
		} else {
			byType[s.rewardType] = s.amount
		}
	}
	ids := make([]string, 0, len(byType))
	for id := range byType {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	totals := make([]types.RewardTypeAmount, len(ids))
	for i, id := range ids {
		totals[i] = types.RewardTypeAmount{RewardType: id, Amount: byType[id]}
	}
	m := votetest.New(agent, tr.typ, tr.date, round, tr.algorithm, height, "tree/"+tr.date, totals...)
	m.Summary.RewardDenom = keepertest.TestRewardDenom
	m.RewardsRoot = tr.root.Bytes()
	m.Summary.RewardCount = uint64(len(tr.specs))
	m.Summary.TreeFormat = format
	further := 3
	if tr.summaryLeaves > 0 {
		further = tr.summaryLeaves - 1
	}
	return votetest.Seal(m, voteChain, further)
}

// item is the claim item of leaf i, with its proof.
func (tr *rewardTree) item(i int) types.ClaimItem {
	s := tr.specs[i]
	proof := make([][]byte, len(tr.aunts[i]))
	for j, a := range tr.aunts[i] {
		proof[j] = a.Bytes()
	}
	return types.ClaimItem{
		DistributionType: tr.typ, Date: tr.date, Index: uint64(i), Recipient: s.recipient, RewardType: s.rewardType,
		Amount: s.amount, Attributes: append([]string(nil), s.attrs...), Proof: proof,
	}
}

// claim is claimer's message for leaves idx.
func (tr *rewardTree) claim(claimer string, idx ...int) *types.MsgClaim {
	m := &types.MsgClaim{Claimer: claimer}
	for _, i := range idx {
		m.Items = append(m.Items, tr.item(i))
	}
	return m
}

// claimOf is claimer's message for the given items.
func claimOf(claimer string, items ...types.ClaimItem) *types.MsgClaim {
	return &types.MsgClaim{Claimer: claimer, Items: items}
}

// skip adds reasons to the message's skip list (D-190).
func skip(m *types.MsgClaim, reasons ...string) *types.MsgClaim {
	m.Skip = append(m.Skip, reasons...)
	return m
}

// skipPaid adds claim.already_paid to the message's skip list.
func skipPaid(m *types.MsgClaim) *types.MsgClaim {
	return skip(m, types.ReasonAlreadyPaid)
}

// outcomes lists a response's results, one per item in message order, as
// "day/index:result", with the reasons after a space: for example
// "2026-11-15/10:PAID" or "2026-11-16/1:INELIGIBLE example.claim.license_held".
func outcomes(res *types.MsgClaimResponse) []string {
	out := make([]string, len(res.Results))
	for i, r := range res.Results {
		s := fmt.Sprintf("%s/%d:%s", r.Date, r.Index, strings.TrimPrefix(r.Result.String(), "CLAIM_RESULT_"))
		if len(r.Reasons) > 0 {
			s += " " + strings.Join(r.Reasons, ",")
		}
		out[i] = s
	}
	return out
}

// fill returns n leaves of reward type rt for recipient, of amount each.
func fill(n int, recipient, rt string, amount int64) []leafSpec {
	out := make([]leafSpec, n)
	for i := range out {
		out[i] = leafSpec{recipient: recipient, rewardType: rt, amount: math.NewInt(amount)}
	}
	return out
}

// tokens is a decimal number of tokens with 8 decimals, such as
// "12.11693709", in base units of an 18-decimal denomination.
func tokens(t testing.TB, s string) math.Int {
	t.Helper()
	d, err := math.LegacyNewDecFromStr(s)
	require.NoError(t, err)
	return d.MulInt(math.NewIntWithDecimal(1, 18)).TruncateInt()
}

// balance is an address's balance of the reward denomination.
func balance(f *keepertest.Fixture, addr string) math.Int {
	return f.Bank.Balance(addr, keepertest.TestRewardDenom).Amount
}

// mintedTotal is the module's minted_total.
func mintedTotal(t testing.TB, f *keepertest.Fixture) math.Int {
	t.Helper()
	mt, err := f.Keeper.GetModuleTotals(f.Ctx)
	require.NoError(t, err)
	return mt.MintedTotal
}

// claimsOf is a date's claims record (D-222), or an empty one with a zero
// total when it has none, as before it is finalized.
func claimsOf(t testing.TB, f *keepertest.Fixture, typ, date string) types.DistributionClaims {
	t.Helper()
	c, err := f.Keeper.DistributionClaims.Get(f.Ctx, collections.Join(typ, day(t, date)))
	if errors.Is(err, collections.ErrNotFound) {
		return types.DistributionClaims{DistributionType: typ, Day: day(t, date), ClaimedRewardTotal: math.ZeroInt()}
	}
	require.NoError(t, err)
	return c
}

// claims is a network date's claims record (claimsOf).
func (lc *liveChain) claims(t testing.TB, date string) types.DistributionClaims {
	t.Helper()
	return claimsOf(t, lc.Fixture, "network", date)
}

// pruningOf is a date's pruning record, or an empty one when it has none.
func pruningOf(t testing.TB, f *keepertest.Fixture, typ, date string) types.DistributionPruning {
	t.Helper()
	p, err := f.Keeper.DistributionPruning.Get(f.Ctx, collections.Join(typ, day(t, date)))
	if errors.Is(err, collections.ErrNotFound) {
		return types.DistributionPruning{}
	}
	require.NoError(t, err)
	return p
}

// queuedToPrune reports whether a network date is in ClaimChunksToPrune.
func queuedToPrune(t testing.TB, f *keepertest.Fixture, date string) bool {
	t.Helper()
	has, err := f.Keeper.ClaimChunksToPrune.Has(f.Ctx, collections.Join("network", day(t, date)))
	require.NoError(t, err)
	return has
}

// queuedCount is how many distributions ClaimChunksToPrune holds.
func queuedCount(t testing.TB, f *keepertest.Fixture) int {
	t.Helper()
	n := 0
	require.NoError(t, f.Keeper.ClaimChunksToPrune.Walk(f.Ctx, nil, func(collections.Pair[string, uint32]) (bool, error) {
		n++
		return false, nil
	}))
	return n
}
