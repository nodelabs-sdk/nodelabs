package keeper_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// selfClaimChain is rulesChain with fee_exemptions.self_claims on and a gate
// over its keeper that lists the vote and the claim.
func selfClaimChain(t *testing.T) (*rulesChain, func(sdk.Context, ...sdk.Msg) (sdk.Context, error)) {
	t.Helper()
	rc := newRulesChain(t)
	list := keepertest.RequiredFeeExempt()
	list[sdk.MsgTypeURL(&types.MsgClaim{})] = true
	rc.SetFeeExempt(list)
	rc.setConfig(func(c *types.Config) { c.FeeExemptions.SelfClaims = true })
	g := gateFor(t, rc.Fixture, types.FeeExemptionsConfig{SelfClaims: true})
	return rc, func(ctx sdk.Context, msgs ...sdk.Msg) (sdk.Context, error) { return admit(t, g, ctx, msgs...) }
}

// free reports whether a reward of rc's trees is in FreeClaimRewards.
func free(t *testing.T, rc *rulesChain, ctx sdk.Context, date string, index uint64) bool {
	t.Helper()
	ok, err := keeper.FreeClaimRewardForTest(ctx, rc.Keeper, "network", day(t, date), index)
	require.NoError(t, err)
	return ok
}

// Admission of a zero-fee claim (D-203), in its order: self-claims on, the
// claimer the recipient of every item, every check of a claim passing with
// FreeClaimRewards counted as paid, and at least one reward paid. An
// admitted claim's paid rewards go into FreeClaimRewards, so a copy is
// refused before its handler runs; the handler then pays as before.
// recipients[0] has Nov 15's leaves 0, 3, 6 and 9, of which 9 is paid first
// by a paid claim, and Nov 16's leaf 0; recipients[1]'s Nov 16 leaf 1 is
// held by the network.
func TestAdmitSelfClaim(t *testing.T) {
	rc, admitTx := selfClaimChain(t)
	me := rc.recipients[0]
	_, err := rc.claim(t, "2026-11-25T00:30:00Z", claimOf(me, rc.tr15.item(9)))
	require.NoError(t, err)
	ctx := rc.tx(t, "2026-11-25T01:00:00Z")

	// Another's reward, alone or beside the claimer's own.
	for _, m := range []*types.MsgClaim{
		claimOf(me, rc.tr15.item(1)),
		claimOf(me, rc.tr15.item(0), rc.tr15.item(1)),
		claimOf(sample.AccAddress(), rc.tr15.item(0)),
	} {
		_, err := admitTx(ctx, m)
		require.ErrorIs(t, err, types.ErrFeeExemptClaimForOthers)
		require.ErrorContains(t, err, "not the claimer")
	}
	require.False(t, free(t, rc, ctx, "2026-11-15", 0))

	// A bad proof fails with the handler's own error.
	bad := rc.tr15.item(0)
	bad.Amount = bad.Amount.AddRaw(1)
	_, err = admitTx(ctx, claimOf(me, bad))
	require.ErrorIs(t, err, types.ErrInvalidProof)

	// Nothing to pay: already paid, even with claim.already_paid in skip.
	_, err = admitTx(ctx, claimOf(me, rc.tr15.item(9)))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid, "not skipped: the claim's own error")
	_, err = admitTx(ctx, skipPaid(claimOf(me, rc.tr15.item(9))))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	require.ErrorContains(t, err, "a zero-fee claim must pay at least one reward")
	// Nothing to pay: only an ineligible reward, skipped.
	r1 := rc.recipients[1]
	_, err = admitTx(ctx, skip(claimOf(r1, rc.tr16.item(1)), reasonHeld))
	require.ErrorIs(t, err, types.ErrClaimIneligible)
	require.ErrorContains(t, err, "a zero-fee claim must pay at least one reward")
	// Ineligible and not skipped: the claim's own error.
	_, err = admitTx(ctx, claimOf(r1, rc.tr16.item(1)))
	require.ErrorIs(t, err, types.ErrClaimIneligible)

	// Admitted: the paid rewards are listed, the skipped one is not.
	m := skipPaid(claimOf(me, rc.tr15.item(0), rc.tr15.item(9), rc.tr16.item(0)))
	hctx, err := admitTx(ctx, m)
	require.NoError(t, err)
	require.True(t, feeexempt.Admitted(hctx))
	require.True(t, free(t, rc, ctx, "2026-11-15", 0))
	require.True(t, free(t, rc, ctx, "2026-11-16", 0))
	require.False(t, free(t, rc, ctx, "2026-11-15", 9), "already paid: not listed")
	require.False(t, free(t, rc, ctx, "2026-11-15", 3))

	// A copy, before the handler runs, is refused: its rewards are counted
	// as paid. With claim.already_paid in skip and another reward to pay,
	// only that one is admitted.
	_, err = admitTx(ctx, m)
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	_, err = admitTx(ctx, claimOf(me, rc.tr15.item(0)))
	require.ErrorIs(t, err, types.ErrClaimAlreadyPaid)
	_, err = admitTx(ctx, skipPaid(claimOf(me, rc.tr15.item(0), rc.tr15.item(3))))
	require.NoError(t, err)
	require.True(t, free(t, rc, ctx, "2026-11-15", 3))

	// The handler of the first pays as before, reading nothing of the list.
	before := balance(rc.Fixture, me)
	res, err := rc.ms.Claim(hctx, m)
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-15/0:PAID", "2026-11-15/9:ALREADY_PAID claim.already_paid", "2026-11-16/0:PAID"}, outcomes(res))
	require.Equal(t, before.Add(math.NewInt(1000+5000)), balance(rc.Fixture, me))
	// A paid claim later in the block, for a listed reward not yet paid
	// (leaf 3, whose zero-fee claim has not run), pays it: the handler does
	// not read the list. The zero-fee claim's handler then finds it paid.
	res, err = rc.ms.Claim(ctx, claimOf(me, rc.tr15.item(3)))
	require.NoError(t, err)
	require.Equal(t, []string{"2026-11-15/3:PAID"}, outcomes(res))
	_, err = rc.ms.Claim(ctx, skipPaid(claimOf(me, rc.tr15.item(0), rc.tr15.item(3))))
	require.NoError(t, err, "admitted, then everything already paid: skipped, nothing paid")
}

// With fee_exemptions.self_claims off, a zero-fee claim is refused at
// admission (the gate would not list it on a correctly wired chain).
func TestAdmitSelfClaimOff(t *testing.T) {
	rc := newRulesChain(t)
	g := gateFor(t, rc.Fixture, types.FeeExemptionsConfig{SelfClaims: true})
	ctx := rc.tx(t, "2026-11-25T01:00:00Z")
	_, err := admit(t, g, ctx, claimOf(rc.recipients[0], rc.tr15.item(0)))
	require.ErrorIs(t, err, types.ErrUnauthorized)
	require.ErrorContains(t, err, "fee_exemptions.self_claims is off")
	require.False(t, free(t, rc, ctx, "2026-11-15", 0))
}

// The node refuses to start when a fee_exemptions value and the app's gate
// differ, either way, naming the value (D-143, D-203): on with the gate
// leaving its messages out, and off with the gate exempting one.
func TestStartupFeeExemptionsMatchGate(t *testing.T) {
	claimURL := sdk.MsgTypeURL(&types.MsgClaim{})
	authURL := sdk.MsgTypeURL(&types.MsgAuthorizeVotingAgent{})
	revokeURL := sdk.MsgTypeURL(&types.MsgRevokeVotingAgent{})
	gate := func(urls ...string) keepertest.FeeExemptList {
		l := keepertest.RequiredFeeExempt()
		for _, u := range urls {
			l[u] = true
		}
		return l
	}
	for name, c := range map[string]struct {
		fe   types.FeeExemptionsConfig
		gate keepertest.FeeExemptList
		want string
	}{
		"self_claims on, claim not exempt":         {types.FeeExemptionsConfig{SelfClaims: true}, gate(), "fee_exemptions.self_claims is on"},
		"self_claims off, claim exempt":            {types.FeeExemptionsConfig{}, gate(claimURL), "fee_exemptions.self_claims is off"},
		"agent messages on, not exempt":            {types.FeeExemptionsConfig{VotingAgentMessages: true}, gate(authURL), "fee_exemptions.voting_agent_messages is on"},
		"agent messages off, revocation exempt":    {types.FeeExemptionsConfig{}, gate(revokeURL), "fee_exemptions.voting_agent_messages is off"},
		"agent messages off, authorization exempt": {types.FeeExemptionsConfig{}, gate(authURL), "fee_exemptions.voting_agent_messages is off"},
	} {
		t.Run(name, func(t *testing.T) {
			f := recorded(t)
			c2 := f.Config
			c2.FeeExemptions = c.fe
			f.SetFeeExempt(c.gate)
			f.SetConfig(c2)
			err := restart(t, f)
			require.ErrorIs(t, err, types.ErrInvalidConfig)
			require.ErrorContains(t, err, c.want)

			g := keepertest.NewFixture(t)
			g.SetFeeExempt(c.gate)
			gc := g.Config
			gc.FeeExemptions = c.fe
			g.SetConfig(gc)
			err = g.Keeper.InitGenesis(g.Ctx, types.DefaultGenesis())
			require.ErrorIs(t, err, types.ErrInvalidConfig)
			require.ErrorContains(t, err, c.want)
		})
	}
	// Matching, every way.
	for _, fe := range []types.FeeExemptionsConfig{{}, {SelfClaims: true}, {VotingAgentMessages: true}, {SelfClaims: true, VotingAgentMessages: true}} {
		f := recorded(t)
		l := keepertest.RequiredFeeExempt()
		for _, m := range types.FeeExemptMessages(fe) {
			l[m.TypeURL] = true
		}
		c2 := f.Config
		c2.FeeExemptions = fe
		f.SetFeeExempt(l)
		f.SetConfig(c2)
		require.NoError(t, restart(t, f), "%+v", fe)
	}
}

// Only admission reads or writes FreeClaimRewards: the claim handler, which
// an EVM precompile may reach, never opens the transient store (an EVM
// precompile panics on any transient store access). The field is named in
// keeper.go, where it is built, and in admission.go only.
func TestFreeClaimRewardsOnlyInAdmission(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	var users []string
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		require.NoError(t, err)
		f, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
		require.NoError(t, err)
		named := false
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok && (s.Sel.Name == "freeClaimRewards" || s.Sel.Name == "transientSchema") {
				named = true
			}
			return true
		})
		if named {
			users = append(users, path)
		}
	}
	require.ElementsMatch(t, []string{"admission.go", "keeper.go"}, users)
}
