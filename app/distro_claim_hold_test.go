package app

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/core/store"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle/merkletest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// This file is the pattern a network follows for a condition of its own on
// claims (D-179) and an action of its own (D-182, D-183), wired through
// NewKeeper: a test network holds its nano rewards until it releases them.
// The release record is the network's own state. This test keeps it in the
// distro module's store, at a prefix the module leaves unused (100 to 255,
// types.FirstNetworkPrefix), through the distroClaimCheck hook; a real
// network keeps its data in a store of its own (Network implementation
// guide 8.1). The release is a handler of the network's own, gated on the
// network's own action.

const (
	// heldRewardType is the network reward type the test network holds: its
	// optional "issued" date names the release it waits on.
	heldRewardType = "network.node.nano"
	// actionReleaseHeld is the test network's own action, module-wide.
	actionReleaseHeld = "example.held.release"
	// reasonNotReleased is the test network's reason.
	reasonNotReleased = "example.claim.not_released"
	// releasedPrefix is the test network's collection in the distro store.
	releasedPrefix = 128
)

// releasedKey is the test network's key for recipient's release of date.
func releasedKey(recipient sdk.AccAddress, date string) []byte {
	return append(append([]byte{releasedPrefix}, recipient...), date...)
}

// heldCheck is the test network's claim check: a nano reward with an issued
// date is refused until the network has released that date for its
// recipient. A nano reward with no date, and every other reward, passes.
type heldCheck struct{ store store.KVStoreService }

// Reasons implements distrotypes.ClaimCheck: the one reason it gives.
func (c heldCheck) Reasons() []string { return []string{reasonNotReleased} }

// CheckClaim implements distrotypes.ClaimCheck.
func (c heldCheck) CheckClaim(ctx context.Context, r distrotypes.ClaimReward) ([]string, error) {
	issued, ok := r.Attributes["issued"]
	if r.RewardType != heldRewardType || !ok {
		return nil, nil
	}
	has, err := c.store.OpenKVStore(ctx).Has(releasedKey(r.Recipient, issued))
	if err != nil {
		return nil, err
	}
	if has {
		return nil, nil
	}
	return []string{reasonNotReleased}, nil
}

// releaseHeld is the test network's release handler: signer must hold
// actionReleaseHeld in distro's access control.
func releaseHeld(ctx context.Context, a *NodelabsApp, s store.KVStoreService, signer string, recipient sdk.AccAddress, date string) error {
	if err := a.DistroKeeper.RequireAction(ctx, signer, actionReleaseHeld); err != nil {
		return err
	}
	return s.OpenKVStore(ctx).Set(releasedKey(recipient, date), []byte{1})
}

// useHeldNetwork wires the test network into the apps the test builds after
// it: heldRewardType, with an optional issued date, in every algorithm's
// network reward types; heldCheck; and actionReleaseHeld. It returns where
// the store the check reads is put once an app is built.
func useHeldNetwork(t *testing.T) *store.KVStoreService {
	t.Helper()
	prevAlgorithms, prevCheck, prevActions := distroAlgorithms, distroClaimCheck, distroNetworkActions
	t.Cleanup(func() {
		distroAlgorithms, distroClaimCheck, distroNetworkActions = prevAlgorithms, prevCheck, prevActions
	})
	distroAlgorithms = func() []distrotypes.Algorithm {
		as := prevAlgorithms()
		for a := range as {
			for i, g := range as[a].DistributionTypes {
				if g.Id == "network" {
					as[a].DistributionTypes[i].RewardTypes = append(g.RewardTypes, distrotypes.AlgorithmRewardType{
						Id: heldRewardType,
						AttributeFields: []distrotypes.AttributeField{
							{Name: "issued", Kind: distrotypes.AttributeKind_ATTRIBUTE_KIND_DATE, Optional: true},
						},
					})
				}
			}
		}
		return as
	}
	s := new(store.KVStoreService)
	distroClaimCheck = func(ss store.KVStoreService) distrotypes.ClaimCheck {
		*s = ss
		return heldCheck{store: ss}
	}
	distroNetworkActions = []distrotypes.NetworkAction{{Name: actionReleaseHeld}}
	return s
}

// TestDistroNetworkClaimCheck runs a network's claim check and action
// through the whole app. Network voteDate is voted with a tree whose leaf 0
// pays the holder a nano reward issued 2026-10-21, leaf 1 a nano reward
// with no date, and leaf 2 a lite reward to someone else. Leaf 0 is refused
// with the network's reason; with that reason in skip the other two pay; an
// account without the network's action cannot release; granted the action
// as the module's own are granted, it releases; leaf 0 then pays and the
// date closes. The network's key in the distro store breaks neither the
// invariants nor the export.
func TestDistroNetworkClaimCheck(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	s := useHeldNetwork(t)
	f := newVotingAppFixture(t)
	require.NotNil(t, *s)
	denom := f.app.DistroKeeper.GetConfig().RewardDenom

	holder, other, claimer, releaser := newTestAccount(), newTestAccount(), newTestAccount(), newTestAccount()
	ctx := f.uncachedCtx()
	for _, a := range []testAccount{holder, other, claimer, releaser} {
		f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, a.addr))
	}
	f.nextBlock(t)
	f.fund(t, claimer.addr)

	// The tree.
	const issuedDate = "2026-10-21"
	issued, err := distrotypes.EncodeAttribute(distrotypes.AttributeKind_ATTRIBUTE_KIND_DATE, issuedDate)
	require.NoError(t, err)
	amounts := []math.Int{math.NewIntWithDecimal(3, 18), math.NewIntWithDecimal(2, 18), math.NewIntWithDecimal(1, 18)}
	recipients := []sdk.AccAddress{holder.addr, holder.addr, other.addr}
	rtypes := []string{heldRewardType, heldRewardType, "network.node.lite"}
	attrs := [][]string{{issuedDate}, {""}, nil}
	attrWords := [][]*merkle.Word{{&issued}, {nil}, nil}
	leaves := make([]merkle.RewardLeaf, len(amounts))
	for i := range leaves {
		w, err := merkle.AddressWord(recipients[i])
		require.NoError(t, err)
		leaves[i] = merkle.RewardLeaf{ChainIDHash: distrotypes.ChainIDHash(testChainID), DistributionTypeID: merkle.TypeIDWord("network"),
			Day: uint64(dayOf(t, voteDate)), Index: uint64(i), Recipient: w, RewardTypeID: merkle.TypeIDWord(rtypes[i]),
			Amount: amounts[i].BigInt(), AttributesHash: merkle.AttributesHash(attrWords[i])}
	}
	require.Equal(t, merkle.ZeroWord, leaves[1].AttributesHash, "no value: the attributes hash is zero")
	root, aunts, err := merkletest.RewardsTree(leaves)
	require.NoError(t, err)
	claim := func(idx ...int) *distrotypes.MsgClaim {
		m := &distrotypes.MsgClaim{Claimer: claimer.addr.String()}
		for _, i := range idx {
			proof := make([][]byte, len(aunts[i]))
			for j, a := range aunts[i] {
				proof[j] = a.Bytes()
			}
			m.Items = append(m.Items, distrotypes.ClaimItem{
				DistributionType: "network", Date: voteDate, Index: uint64(i), Recipient: recipients[i].String(),
				RewardType: rtypes[i], Amount: amounts[i], Attributes: attrs[i], Proof: proof,
			})
		}
		return m
	}

	// Vote, approve and finalize network voteDate with that tree.
	big := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, big.operator.addr, 100)
	m := votetest.New(big.agent.addr.String(), "network", voteDate, 1, 1, f.snapshotHeight(t, voteDate), "held",
		distrotypes.RewardTypeAmount{RewardType: "network.node.lite", Amount: amounts[2]},
		distrotypes.RewardTypeAmount{RewardType: heldRewardType, Amount: amounts[0].Add(amounts[1])})
	m.RewardsRoot = root.Bytes()
	m.Summary.RewardCount = uint64(len(leaves))
	vres := f.zeroFee(t, big.agent, votetest.Seal(f.inAppDenom(m), testChainID, 3))
	require.Zero(t, vres.Code, vres.Log)
	for i := 0; i < 20 && f.distribution(t, "network", voteDate).Status != distrotypes.StatusFinalized; i++ {
		f.time = f.time.Add(12 * time.Hour)
		f.nextBlock(t)
	}
	require.Equal(t, distrotypes.StatusFinalized, f.distribution(t, "network", voteDate).Status)

	bal := func(a sdk.AccAddress) math.Int { return f.app.BankKeeper.GetBalance(f.queryCtx(), a, denom).Amount }

	// Not released: leaf 0 is refused with the network's reason.
	res := f.paid(t, claimer, claim(0))
	requireCode(t, distrotypes.ErrClaimIneligible, res.Code, res.Codespace, res.Log)
	require.Contains(t, res.Log, reasonNotReleased)
	require.True(t, bal(holder.addr).IsZero())

	// With the network's reason in skip the dateless nano reward and the
	// lite one pay; a reason the network does not have is refused.
	m2 := claim(0, 1, 2)
	m2.Skip = []string{"example.claim.unknown"}
	res = f.paid(t, claimer, m2)
	requireCode(t, distrotypes.ErrInvalidSkipReason, res.Code, res.Codespace, res.Log)
	m2.Skip = []string{reasonNotReleased}
	res = f.paid(t, claimer, m2)
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, amounts[1], bal(holder.addr))
	require.Equal(t, amounts[2], bal(other.addr))
	d := f.distribution(t, "network", voteDate)
	require.Equal(t, uint64(2), f.claims(t, "network", voteDate).ClaimedRewardCount)
	require.Equal(t, distrotypes.StatusFinalized, d.Status)

	// Only an account with the network's action can release; it is granted
	// as the module's own actions are.
	ctx = f.uncachedCtx()
	require.ErrorIs(t, releaseHeld(ctx, f.app, *s, releaser.addr.String(), holder.addr, issuedDate), distrotypes.ErrUnauthorized)
	require.NoError(t, f.app.DistroKeeper.Grants.GrantTo(ctx, releaser.addr.String(), []accesstypes.ActionScopes{{Action: actionReleaseHeld}}))
	require.NoError(t, releaseHeld(ctx, f.app, *s, releaser.addr.String(), holder.addr, issuedDate))
	f.nextBlock(t)

	// Released: leaf 0 pays, and the date closes.
	res = f.paid(t, claimer, claim(0))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, amounts[0].Add(amounts[1]), bal(holder.addr))
	d = f.distribution(t, "network", voteDate)
	require.Equal(t, distrotypes.StatusClosed, d.Status)
	require.Equal(t, amounts[0].Add(amounts[1]).Add(amounts[2]), f.claims(t, "network", voteDate).ClaimedRewardTotal)

	// The network's key in the distro store is the network's: the
	// invariants and the export pass, and the export carries the grant.
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(f.queryCtx()))
	gs, err := f.app.DistroKeeper.ExportGenesis(f.queryCtx())
	require.NoError(t, err)
	require.NoError(t, gs.ValidateWithTypes(f.app.DistroKeeper.TypeDefinitions()))
	found := false
	for _, g := range gs.Grants {
		if g.Grantee == releaser.addr.String() && g.Action == actionReleaseHeld {
			found = true
		}
	}
	require.True(t, found, "the network's action is exported with the module's")
}
