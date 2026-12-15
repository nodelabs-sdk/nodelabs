package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle/merkletest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// heldLicenseType and heldRewardType are the license type and network reward
// type of TestDistroClaimLicenseHold: a held reward's leaf names, in its
// "issued" attribute, the date of the license hold it waits on.
const (
	heldLicenseType = "nodelabs.node.nano"
	heldRewardType  = "network.node.nano"
)

// useHeldRewardType adds heldRewardType, with a LICENSE_HOLD claim rule on
// heldLicenseType by its "issued" date, to the network reward types of every
// algorithm version in the app's code, for the apps the test builds after
// it.
func useHeldRewardType(t *testing.T) {
	t.Helper()
	useHeldRewardTypeBy(t, "issued")
}

// useHeldRewardTypeBy is useHeldRewardType with the date attribute named
// field.
func useHeldRewardTypeBy(t *testing.T, field string) {
	t.Helper()
	prev := distroAlgorithmVersions
	t.Cleanup(func() { distroAlgorithmVersions = prev })
	distroAlgorithmVersions = func() []distrotypes.AlgorithmVersionDefinition {
		vs := prev()
		for v := range vs {
			for i, g := range vs[v].DistributionTypes {
				if g.DistributionType == "network" {
					vs[v].DistributionTypes[i].RewardTypes = append(g.RewardTypes, distrotypes.RewardType{
						Id: heldRewardType, Description: "Held rewards for nano nodes",
						AttributeFields: []distrotypes.AttributeField{{Name: field, Kind: distrotypes.AttributeKind_ATTRIBUTE_KIND_DATE}},
						ClaimRule: distrotypes.ClaimRule{Kind: distrotypes.ClaimRuleKind_CLAIM_RULE_KIND_LICENSE_HOLD,
							LicenseType: heldLicenseType, DateField: field},
					})
				}
			}
		}
		return vs
	}
}

// TestDistroClaimLicenseHold runs the LICENSE_HOLD claim rule against the
// real x/license keeper, so distro and x/license must agree on the hold's
// key (holder as canonical bech32, license type id, hold day). A holder is
// issued a held nano license with x/license's own messages; network
// voteDate is voted with a tree whose leaf 0 pays the holder a nano reward
// issued on the hold's date; the claim fails with ErrClaimRuleNotMet and
// pays nothing; the hold is released with x/license's message; the same
// claim then pays.
func TestDistroClaimLicenseHold(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	useHeldRewardType(t)
	f := newVotingAppFixture(t)
	denom := f.app.DistroKeeper.GetConfig().RewardDenom

	// An admin who may create license types, issue and release holds of
	// the nano type; the grants are written as x/license's tests do.
	admin, holder, claimer, other := newTestAccount(), newTestAccount(), newTestAccount(), newTestAccount()
	ctx := f.uncachedCtx()
	for _, a := range []testAccount{admin, holder, claimer, other} {
		f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, a.addr))
	}
	g := f.app.LicenseKeeper.Grants
	require.NoError(t, g.Set(ctx, admin.addr.String(), licensetypes.ActionCreateType, ""))
	require.NoError(t, g.Set(ctx, admin.addr.String(), licensetypes.ActionIssue, heldLicenseType))
	require.NoError(t, g.Set(ctx, admin.addr.String(), licensetypes.ActionReleaseHold, heldLicenseType))
	f.nextBlock(t)
	for _, a := range []testAccount{admin, claimer} {
		f.fund(t, a.addr)
	}

	res := f.paid(t, admin, &licensetypes.MsgCreateLicenseType{Creator: admin.addr.String(), Id: heldLicenseType, MaxSupply: math.ZeroInt()})
	require.Zero(t, res.Code, res.Log)
	res = f.paid(t, admin, &licensetypes.MsgIssueLicenses{Issuer: admin.addr.String(), Entries: []licensetypes.IssueLicenseEntry{
		{LicenseTypeId: heldLicenseType, Holder: holder.addr.String(), StartDate: "2026-01-01", Count: 2, Hold: true},
	}})
	require.Zero(t, res.Code, res.Log)
	// The hold x/license stored, and its date.
	var holdDay uint32
	n := 0
	require.NoError(t, f.app.LicenseKeeper.LicenseHolds.Walk(f.queryCtx(),
		collections.NewPrefixedTripleRange[string, string, uint32](holder.addr.String()),
		func(k collections.Triple[string, string, uint32], h licensetypes.LicenseHold) (bool, error) {
			require.Equal(t, heldLicenseType, k.K2())
			require.False(t, h.Released)
			holdDay = k.K3()
			n++
			return false, nil
		}))
	require.Equal(t, 1, n, "one hold")
	holdDate := licensetypes.HoldDate(holdDay)

	// The tree: leaf 0 is the holder's nano reward issued on the hold date;
	// leaf 1 a lite reward to someone else.
	issued, err := distrotypes.EncodeAttribute(distrotypes.AttributeKind_ATTRIBUTE_KIND_DATE, holdDate)
	require.NoError(t, err)
	amounts := []math.Int{math.NewIntWithDecimal(3, 18), math.NewIntWithDecimal(1, 18)}
	recipients := []sdk.AccAddress{holder.addr, other.addr}
	rtypes := []string{heldRewardType, "network.node.lite"}
	attrs := [][]string{{holdDate}, nil}
	attrWords := [][]merkle.Word{{issued}, nil}
	leaves := make([]merkle.RewardLeaf, 2)
	for i := range leaves {
		w, err := merkle.AddressWord(recipients[i])
		require.NoError(t, err)
		leaves[i] = merkle.RewardLeaf{ChainIDHash: distrotypes.ChainIDHash(testChainID), DistributionTypeID: merkle.TypeIDWord("network"),
			Day: uint64(dayOf(t, voteDate)), Index: uint64(i), Recipient: w, RewardTypeID: merkle.TypeIDWord(rtypes[i]),
			Amount: amounts[i].BigInt(), AttributesHash: merkle.AttributesHash(attrWords[i])}
	}
	root, aunts, err := merkletest.RewardsTree(leaves)
	require.NoError(t, err)
	claim := func(i int) *distrotypes.MsgClaim {
		proof := make([][]byte, len(aunts[i]))
		for j, a := range aunts[i] {
			proof[j] = a.Bytes()
		}
		return &distrotypes.MsgClaim{Claimer: claimer.addr.String(), Items: []distrotypes.ClaimItem{{
			DistributionType: "network", Day: voteDate, Index: uint64(i), Recipient: recipients[i].String(),
			RewardType: rtypes[i], Amount: amounts[i], Attributes: attrs[i], Proof: proof,
		}}}
	}

	// Vote, approve and finalize network voteDate with that tree.
	f.licenseWeights(t)
	big := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, big.operator.addr, 100)
	m := votetest.New(big.agent.addr.String(), "network", voteDate, 1, 1, f.snapshotHeight(t, voteDate), "held",
		distrotypes.RewardTypeAmount{RewardType: "network.node.lite", Amount: amounts[1]},
		distrotypes.RewardTypeAmount{RewardType: heldRewardType, Amount: amounts[0]})
	m.RewardsRoot = root.Bytes()
	m.Summary.RewardCount = 2
	vres := f.zeroFee(t, big.agent, votetest.Seal(f.inAppDenom(m), testChainID, 3))
	require.Zero(t, vres.Code, vres.Log)
	for i := 0; i < 20 && f.distribution(t, "network", voteDate).Status != distrotypes.StatusFinalized; i++ {
		f.time = f.time.Add(12 * time.Hour)
		f.nextBlock(t)
	}
	require.Equal(t, distrotypes.StatusFinalized, f.distribution(t, "network", voteDate).Status)

	bal := func(a sdk.AccAddress) math.Int { return f.app.BankKeeper.GetBalance(f.queryCtx(), a, denom).Amount }
	supply := func() math.Int { return f.app.BankKeeper.GetSupply(f.queryCtx(), denom).Amount }

	// Held: the claim fails and pays nothing.
	released, _, err := f.app.LicenseKeeper.HoldReleased(f.queryCtx(), holder.addr, heldLicenseType, holdDay)
	require.NoError(t, err)
	require.False(t, released)
	res = f.paid(t, claimer, claim(0))
	requireCode(t, distrotypes.ErrClaimRuleNotMet, res.Code, res.Codespace, res.Log)
	require.True(t, bal(holder.addr).IsZero())
	require.Zero(t, f.distribution(t, "network", voteDate).LeavesClaimed)

	// A leaf with no hold rule is not affected.
	res = f.paid(t, claimer, claim(1))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, amounts[1], bal(other.addr))

	// Released with x/license's message, the same claim pays.
	res = f.paid(t, admin, &licensetypes.MsgReleaseLicenseHold{Releaser: admin.addr.String(), Holder: holder.addr.String(),
		LicenseTypeId: heldLicenseType, HoldDate: holdDate, ExpectedCount: 2})
	require.Zero(t, res.Code, res.Log)
	s := supply()
	res = f.paid(t, claimer, claim(0))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, amounts[0], bal(holder.addr))
	require.Equal(t, s.Add(amounts[0]), supply())
	d := f.distribution(t, "network", voteDate)
	require.Equal(t, distrotypes.StatusClosed, d.Status)
	require.Equal(t, amounts[0].Add(amounts[1]), d.AmountClaimed)
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(f.queryCtx()))
}

// TestDistroClaimLicenseHoldPeriod runs the LICENSE_HOLD claim rule against
// a license type with a hold period: the first network's design puts on
// each reward of the type available_date = the license's start_date plus
// the period, and x/license now holds every license of the type under that
// day. A license is issued without the hold flag; the hold is dated start +
// hold_days, in the future; a reward naming that date cannot be claimed;
// the release is refused before the date and accepted on it; the claim then
// pays. x/distro is unchanged: it looks the hold up by the date it reads.
func TestDistroClaimLicenseHoldPeriod(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	const holdDays = 15
	useHeldRewardTypeBy(t, "available_date")
	f := newVotingAppFixture(t)
	denom := f.app.DistroKeeper.GetConfig().RewardDenom

	admin, holder, claimer := newTestAccount(), newTestAccount(), newTestAccount()
	ctx := f.uncachedCtx()
	for _, a := range []testAccount{admin, holder, claimer} {
		f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, a.addr))
	}
	g := f.app.LicenseKeeper.Grants
	require.NoError(t, g.Set(ctx, admin.addr.String(), licensetypes.ActionCreateType, ""))
	require.NoError(t, g.Set(ctx, admin.addr.String(), licensetypes.ActionIssue, heldLicenseType))
	require.NoError(t, g.Set(ctx, admin.addr.String(), licensetypes.ActionReleaseHold, heldLicenseType))
	f.nextBlock(t)
	for _, a := range []testAccount{admin, claimer} {
		f.fund(t, a.addr)
	}

	res := f.paid(t, admin, &licensetypes.MsgCreateLicenseType{Creator: admin.addr.String(), Id: heldLicenseType,
		MaxSupply: math.ZeroInt(), HoldDays: holdDays})
	require.Zero(t, res.Code, res.Log)
	start := f.time.UTC().Format(licensetypes.HoldDateLayout)
	res = f.paid(t, admin, &licensetypes.MsgIssueLicenses{Issuer: admin.addr.String(), Entries: []licensetypes.IssueLicenseEntry{
		{LicenseTypeId: heldLicenseType, Holder: holder.addr.String(), StartDate: start, Count: 1},
	}})
	require.Zero(t, res.Code, res.Log)
	holdDay, err := f.app.LicenseKeeper.HoldDayForStart(f.queryCtx(), heldLicenseType, start)
	require.NoError(t, err)
	h, found, err := f.app.LicenseKeeper.GetLicenseHold(f.queryCtx(), holder.addr.String(), heldLicenseType, holdDay)
	require.NoError(t, err)
	require.True(t, found, "issued on hold without the flag")
	require.Equal(t, uint64(1), h.Count)
	availableDate := licensetypes.HoldDate(holdDay)

	// The tree: one leaf, the holder's reward available on start + hold_days.
	available, err := distrotypes.EncodeAttribute(distrotypes.AttributeKind_ATTRIBUTE_KIND_DATE, availableDate)
	require.NoError(t, err)
	amount := math.NewIntWithDecimal(3, 18)
	w, err := merkle.AddressWord(holder.addr)
	require.NoError(t, err)
	leaves := []merkle.RewardLeaf{{ChainIDHash: distrotypes.ChainIDHash(testChainID), DistributionTypeID: merkle.TypeIDWord("network"),
		Day: uint64(dayOf(t, voteDate)), Index: 0, Recipient: w, RewardTypeID: merkle.TypeIDWord(heldRewardType),
		Amount: amount.BigInt(), AttributesHash: merkle.AttributesHash([]merkle.Word{available})}}
	root, aunts, err := merkletest.RewardsTree(leaves)
	require.NoError(t, err)
	proof := make([][]byte, len(aunts[0]))
	for j, a := range aunts[0] {
		proof[j] = a.Bytes()
	}
	claim := &distrotypes.MsgClaim{Claimer: claimer.addr.String(), Items: []distrotypes.ClaimItem{{
		DistributionType: "network", Day: voteDate, Index: 0, Recipient: holder.addr.String(),
		RewardType: heldRewardType, Amount: amount, Attributes: []string{availableDate}, Proof: proof,
	}}}

	f.licenseWeights(t)
	big := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, big.operator.addr, 100)
	m := votetest.New(big.agent.addr.String(), "network", voteDate, 1, 1, f.snapshotHeight(t, voteDate), "held",
		distrotypes.RewardTypeAmount{RewardType: heldRewardType, Amount: amount})
	m.RewardsRoot = root.Bytes()
	m.Summary.RewardCount = 1
	vres := f.zeroFee(t, big.agent, votetest.Seal(f.inAppDenom(m), testChainID, 3))
	require.Zero(t, vres.Code, vres.Log)
	for i := 0; i < 20 && f.distribution(t, "network", voteDate).Status != distrotypes.StatusFinalized; i++ {
		f.time = f.time.Add(12 * time.Hour)
		f.nextBlock(t)
	}
	require.Equal(t, distrotypes.StatusFinalized, f.distribution(t, "network", voteDate).Status)
	today, err := licensetypes.HoldDayOf(f.time)
	require.NoError(t, err)
	require.Less(t, today, holdDay, "the hold day is still ahead")

	bal := func(a sdk.AccAddress) math.Int { return f.app.BankKeeper.GetBalance(f.queryCtx(), a, denom).Amount }
	release := &licensetypes.MsgReleaseLicenseHold{Releaser: admin.addr.String(), Holder: holder.addr.String(),
		LicenseTypeId: heldLicenseType, HoldDate: availableDate, ExpectedCount: 1}

	// Before the hold day: the claim fails, and so does the release.
	res = f.paid(t, claimer, claim)
	requireCode(t, distrotypes.ErrClaimRuleNotMet, res.Code, res.Codespace, res.Log)
	require.True(t, bal(holder.addr).IsZero())
	res = f.paid(t, admin, release)
	requireCode(t, licensetypes.ErrHoldNotReleasable, res.Code, res.Codespace, res.Log)

	// On the hold day the release is accepted and the claim pays.
	for {
		d, err := licensetypes.HoldDayOf(f.time)
		require.NoError(t, err)
		if d >= holdDay {
			require.Equal(t, holdDay, d)
			break
		}
		f.time = f.time.Add(12 * time.Hour)
		f.nextBlock(t)
	}
	res = f.paid(t, admin, release)
	require.Zero(t, res.Code, res.Log)
	res = f.paid(t, claimer, claim)
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, amount, bal(holder.addr))
	require.NoError(t, f.app.DistroKeeper.CheckInvariants(f.queryCtx()))
	require.NoError(t, f.app.LicenseKeeper.CheckInvariants(f.queryCtx()))
}
