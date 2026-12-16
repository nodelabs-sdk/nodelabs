package keeper_test

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Reward types per algorithm version (FB-6). The code defines each
// version's reward types; a vote is checked against the list of the version
// active for its date, a claim against the list of the version stored with
// its distribution's approved summary, and no node is stopped over the
// definitions. These tests replace those of the start-up rule on the reward
// types stored summaries name, and of a reward type's last date, which FB-6
// removed.

// nanoV2 is network.node.nano as version 2 defines it: a serial number
// before the issued date, both required. The network's check holds nano
// under version 1 only.
func nanoV2() types.RewardType {
	return types.RewardType{
		Id: "network.node.nano",
		AttributeFields: []types.AttributeField{
			{Name: "serial", Kind: types.AttributeKind_ATTRIBUTE_KIND_UINT},
			{Name: "issued", Kind: types.AttributeKind_ATTRIBUTE_KIND_DATE},
		},
	}
}

// twoVersions is the types' reward types as version 1, and version 2, which
// drops network.node.lite, redefines network.node.nano (nanoV2) and keeps
// the other reward types as they are.
func twoVersions(ts []keepertest.Type) (v1, v2 types.AlgorithmVersionDefinition) {
	v1 = keepertest.Version(1, ts...)
	v2 = keepertest.Version(2, ts...)
	var network []types.RewardType
	for _, rt := range v2.DistributionTypes[0].RewardTypes {
		switch rt.Id {
		case "network.node.lite":
		case "network.node.nano":
			network = append(network, nanoV2())
		default:
			network = append(network, rt)
		}
	}
	v2.DistributionTypes[0].RewardTypes = network
	return v1, v2
}

// versionedChain is a live chain from 2026-11-14 with heldTypes, whose code
// defines twoVersions, and with version 2 registered from from. Voters state
// version 2 on its dates, and on them a date without a tree is voted with
// network.node.trust alone.
func versionedChain(t *testing.T, from string) *liveChain {
	t.Helper()
	ts := heldTypes(t, "2026-11-14")
	lc := newLiveChainWith(t, "2026-11-14", 1, ts)
	v1, v2 := twoVersions(ts)
	lc.SetVersions(v1, v2)
	// The network holds nano under version 1 only.
	useHoldCheck(lc).Versions = map[uint32]bool{1: true}
	_, err := lc.ms.RegisterAlgorithmVersion(lc.tx(t, "2026-11-14T00:00:01Z"),
		&types.MsgRegisterAlgorithmVersion{Authority: lc.Authority, Version: 2, EffectiveDay: from})
	require.NoError(t, err)
	lc.algorithm = func(date string) uint32 {
		if day(t, date) >= day(t, from) {
			return 2
		}
		return 1
	}
	lc.totals = func(date string) []types.RewardTypeAmount {
		if day(t, date) >= day(t, from) {
			return []types.RewardTypeAmount{votetest.Total("network.node.trust", 1000)}
		}
		return []types.RewardTypeAmount{votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)}
	}
	return lc
}

// versionLogs are the error-level lines about undefined algorithm versions
// logged since f.Logs was last reset.
func versionLogs(t *testing.T, f *keepertest.Fixture) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(f.Logs.String(), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var l map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &l), line)
		if l["level"] == "error" && strings.Contains(l["message"].(string), "does not define the algorithm version") {
			out = append(out, l)
		}
	}
	return out
}

// sealedVote is agent's vote on a network date in round 1, at the date's
// snapshot height, stating version and totals.
func sealedVote(t *testing.T, lc *liveChain, agent, date string, version uint32, totals ...types.RewardTypeAmount) *types.MsgVote {
	t.Helper()
	s, err := lc.Keeper.Snapshots.Get(lc.Ctx, day(t, date))
	require.NoError(t, err)
	m := votetest.New(agent, "network", date, 1, version, s.Height, "manual/"+date, totals...)
	return votetest.Seal(m, voteChain, 3)
}

// Two versions with different fields. Each claim uses the version stored
// with its distribution's summary, and the network's check is given it: a
// nano leaf of a version-1 date stays held, as the network holds nano under
// version 1, although version 2 pays nano at once, and a nano leaf of a
// version-2 date is encoded with version 2's two fields and paid. A reward type version 2 drops
// is still claimed on a version-1 date.
func TestClaimsUseTheSummarysAlgorithmVersion(t *testing.T) {
	lc := versionedChain(t, "2026-11-16")
	r1, r2 := sample.AccAddress(), sample.AccAddress()
	defs := lc.Keeper.TypeDefinitions()
	tr15 := newRewardTreeV(t, defs, 1, "network", "2026-11-15", []leafSpec{
		{recipient: r1, rewardType: "network.node.nano", amount: math.NewInt(600), attrs: []string{"2026-10-21"}},
		{recipient: r2, rewardType: "network.node.lite", amount: math.NewInt(300)},
		{recipient: r2, rewardType: "network.node.trust", amount: math.NewInt(100)},
	})
	tr16 := newRewardTreeV(t, defs, 2, "network", "2026-11-16", []leafSpec{
		{recipient: r1, rewardType: "network.node.nano", amount: math.NewInt(500), attrs: []string{"7", "2026-10-21"}},
		{recipient: r2, rewardType: "network.node.trust", amount: math.NewInt(200)},
	})
	lc.trees["2026-11-15"], lc.trees["2026-11-16"] = tr15, tr16
	finalizeOn(t, lc, "2026-11-16")
	require.Equal(t, uint32(1), lc.dist(t, "2026-11-15").Summary.AlgorithmVersion)
	require.Equal(t, uint32(2), lc.dist(t, "2026-11-16").Summary.AlgorithmVersion)
	require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-15").Status)

	// Version 1's nano: held, as version 1 says. Stated with version 2's
	// two fields it fails too.
	_, err := lc.claim(t, "2026-11-25T00:00:00Z", tr15.claim(r1, 0))
	require.ErrorIs(t, err, types.ErrRewardsIneligible)
	other := tr15.item(0)
	other.Attributes = []string{"7", "2026-10-21"}
	_, err = lc.claim(t, "2026-11-25T00:00:00Z", claimOf(r1, other))
	require.ErrorIs(t, err, types.ErrInvalidAttributes)
	require.True(t, balance(lc.Fixture, r1).IsZero())

	// Version 2's nano stated with version 1's single field fails; with
	// version 2's two fields it is paid at once.
	wrong := tr16.item(0)
	wrong.Attributes = []string{"2026-10-21"}
	_, err = lc.claim(t, "2026-11-25T00:00:01Z", claimOf(r1, wrong))
	require.ErrorIs(t, err, types.ErrInvalidAttributes)
	require.True(t, balance(lc.Fixture, r1).IsZero())
	_, err = lc.claim(t, "2026-11-25T00:00:02Z", tr16.claim(r1, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(500), balance(lc.Fixture, r1))

	// lite, which version 2 drops, is claimed on the version-1 date.
	_, err = lc.claim(t, "2026-11-25T00:00:03Z", tr15.claim(r2, 1, 2))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(400), balance(lc.Fixture, r2))

	// The hold released, version 1's nano is paid.
	claimCheckOf(lc).Released[r1+"/2026-10-21"] = true
	_, err = lc.claim(t, "2026-11-25T00:00:04Z", tr15.claim(r1, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(1100), balance(lc.Fixture, r1))
	lc.roundTrip(t)
}

// A vote is checked against the list of the version active for its date: a
// reward type version 2 drops is refused on version 2's dates and accepted
// on version 1's.
func TestVoteChecksTheActiveVersionsList(t *testing.T) {
	lc := versionedChain(t, "2026-11-16")
	lc.noVotes = true
	lc.run(t, at(t, "2026-11-15T00:00:02Z"), at(t, "2026-11-17T02:00:00Z"), time.Hour, nil)
	require.Equal(t, types.StatusVoting, lc.dist(t, "2026-11-16").Status)
	agent := lc.voters[0].agent
	lite := votetest.Total("network.node.lite", 300)
	trust := votetest.Total("network.node.trust", 700)

	_, err := lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-16", 2, lite, trust))
	require.ErrorIs(t, err, types.ErrUnknownRewardType)
	require.ErrorContains(t, err, `"network.node.lite"`)
	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-16", 1, lite, trust))
	require.ErrorIs(t, err, types.ErrWrongAlgorithmVersion)
	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-16", 2, votetest.Total("network.node.trust", 1000)))
	require.NoError(t, err)
	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, agent, "2026-11-15", 1, lite, trust))
	require.NoError(t, err)
}

// A reward type dropped from every version in code while stored summaries
// name it stops nothing: the node restarts and runs its blocks, and the
// state round-trips. Its claims fail with ErrUnknownRewardType until a
// release defines it again, and then are paid.
func TestClaimUnderDroppedRewardType(t *testing.T) {
	a := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", []leafSpec{
		{recipient: a, rewardType: "network.node.lite", amount: math.NewInt(30)},
		{recipient: a, rewardType: "network.node.trust", amount: math.NewInt(70)},
	})
	original := lc.Types
	ts := append([]keepertest.Type(nil), original...)
	ts[0].RewardTypes = []types.RewardType{ts[0].RewardTypes[0]}
	require.Equal(t, "network.node.trust", ts[0].RewardTypes[0].Id)
	lc.SetTypes(ts...)
	lc.ms = newMsgServer(lc.Fixture)
	lc.noVotes = true
	lc.Logs.Reset()
	lc.blockAt(t, lc.Ctx.BlockTime().Add(time.Hour))
	require.Empty(t, versionLogs(t, lc.Fixture))

	_, err := lc.claim(t, "2026-11-25T00:00:00Z", tr.claim(a, 0))
	require.ErrorIs(t, err, types.ErrUnknownRewardType)
	require.True(t, balance(lc.Fixture, a).IsZero())
	_, err = lc.claim(t, "2026-11-25T00:00:01Z", tr.claim(a, 1))
	require.NoError(t, err, "a reward type the version still lists")
	lc.roundTrip(t)

	lc.SetTypes(original...)
	lc.ms = newMsgServer(lc.Fixture)
	_, err = lc.claim(t, "2026-11-25T00:00:02Z", tr.claim(a, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(100), balance(lc.Fixture, a))
}

// A version the code does not define cannot be registered, and nothing is
// stored.
func TestRegisterRefusesAVersionNotInCode(t *testing.T) {
	lc := newLiveChain(t, "2026-11-14", 1)
	lc.SetVersions(keepertest.Version(1, lc.Types...))
	lc.ms = newMsgServer(lc.Fixture)
	ctx := lc.tx(t, "2026-11-14T00:00:01Z")
	_, err := lc.ms.RegisterAlgorithmVersion(ctx, &types.MsgRegisterAlgorithmVersion{Authority: lc.Authority, Version: 2, EffectiveDay: "2026-11-20"})
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithmVersion)
	has, err := lc.Keeper.AlgorithmVersions.Has(ctx, 2)
	require.NoError(t, err)
	require.False(t, has)

	lc.SetVersions(keepertest.DefaultVersions(lc.Types)[:2]...)
	lc.ms = newMsgServer(lc.Fixture)
	_, err = lc.ms.RegisterAlgorithmVersion(ctx, &types.MsgRegisterAlgorithmVersion{Authority: lc.Authority, Version: 2, EffectiveDay: "2026-11-20"})
	require.NoError(t, err)
}

// A version registered on chain that the code no longer defines, as after
// a release that drops it: the node starts, logs it once at error level,
// and runs its blocks; votes and claims under it fail with
// ErrUnsupportedAlgorithmVersion; and a release that defines it again lets
// them through. Genesis import of the same state with the same code is
// refused.
func TestAlgorithmVersionNotInCode(t *testing.T) {
	lc := versionedChain(t, "2026-11-16")
	a := sample.AccAddress()
	tr16 := newRewardTreeV(t, lc.Keeper.TypeDefinitions(), 2, "network", "2026-11-16", []leafSpec{
		{recipient: a, rewardType: "network.node.trust", amount: math.NewInt(200)},
	})
	lc.trees["2026-11-16"] = tr16
	finalizeOn(t, lc, "2026-11-16")
	v1, v2 := twoVersions(lc.Types)

	// The release drops version 2.
	lc.SetVersions(v1)
	lc.ms = newMsgServer(lc.Fixture)
	lc.noVotes = true
	lc.Logs.Reset()
	before := lc.state(t).LastFinalizedDay
	now := lc.Ctx.BlockTime().Add(time.Hour)
	require.NotPanics(t, func() { lc.blockAt(t, now) })
	logs := versionLogs(t, lc.Fixture)
	require.Len(t, logs, 1)
	require.Equal(t, "network", logs[0]["distribution_type"])
	require.Equal(t, float64(2), logs[0]["algorithm_version"])
	require.Equal(t, types.DateFromDay(before+1), logs[0]["day"])

	// The block step runs: the next midnight creates the next date, and
	// nothing more is logged.
	next := types.StartOfDay(uint32(now.Unix()/86400) + 1).Add(2 * time.Second)
	lc.blockAt(t, next)
	newest := types.DateFromDay(uint32(next.Unix()/86400) - 1)
	require.Equal(t, types.StatusVoting, lc.dist(t, newest).Status)
	require.Len(t, versionLogs(t, lc.Fixture), 1, "logged once")

	// Votes and claims under version 2 fail.
	_, err := lc.ms.Vote(lc.Ctx, sealedVote(t, lc, lc.voters[0].agent, newest, 2, votetest.Total("network.node.trust", 1000)))
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithmVersion)
	_, err = lc.claim(t, "2026-11-30T00:00:00Z", tr16.claim(a, 0))
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithmVersion)
	require.True(t, balance(lc.Fixture, a).IsZero())

	// Genesis import with the same code refuses the state.
	exported, err := lc.Keeper.ExportGenesis(lc.Ctx)
	require.NoError(t, err)
	importer := func(vs ...types.AlgorithmVersionDefinition) error {
		f := keepertest.NewFixture(t)
		f.Rules.BaseDecimals = lc.Rules.BaseDecimals
		f.Rules.Precision, f.Rules.Emission = lc.Rules.Precision, lc.Rules.Emission
		f.Rules.Types = lc.Rules.Types
		f.Versions = vs
		f.SetTypes(lc.Types...)
		f.Ctx = f.Ctx.WithChainID(voteChain)
		f.Bank.Fund(keepertest.ModuleAddress(types.ModuleName).String(), lc.Bank.ModuleBalance()...)
		return f.Keeper.InitGenesis(f.Ctx, exported)
	}
	err = importer(v1)
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithmVersion)
	require.ErrorContains(t, err, "algorithm version 2")
	require.NoError(t, importer(v1, v2))

	// A release that defines version 2 again: the claim is paid, the vote
	// counts.
	lc.SetVersions(v1, v2)
	lc.ms = newMsgServer(lc.Fixture)
	_, err = lc.claim(t, "2026-11-30T00:00:01Z", tr16.claim(a, 0))
	require.NoError(t, err)
	require.Equal(t, math.NewInt(200), balance(lc.Fixture, a))
	_, err = lc.ms.Vote(lc.Ctx, sealedVote(t, lc, lc.voters[0].agent, newest, 2, votetest.Total("network.node.trust", 1000)))
	require.NoError(t, err)
}

// The start-up check on versions refuses at genesis and only logs on a
// restart: a genesis whose version active on a type's first date not yet
// finalized is not in code is refused, while a node that restarts with that
// code logs it and runs. A version not in code that no open date uses is
// neither refused nor logged.
func TestVersionCoverageGenesisAndRestart(t *testing.T) {
	ts := lifecycleTypes(t, "2026-11-14")
	gs := types.DefaultGenesis()
	gs.Params = validParams()
	gs.EmissionSettings.BaseDecimals = 18
	gs.AlgorithmVersions = []types.AlgorithmVersion{{Version: 1, EffectiveDay: day(t, "2026-10-01")}, {Version: 2, EffectiveDay: day(t, "2026-11-01")}}
	build := func(vs ...types.AlgorithmVersionDefinition) *keepertest.Fixture {
		f := keepertest.NewFixture(t)
		tscRules(f)
		f.Versions = vs
		withTypes(f, gs, ts...)
		return f
	}
	f := build(keepertest.Version(1, ts...))
	err := f.Keeper.InitGenesis(f.Ctx, gs)
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithmVersion)
	require.ErrorContains(t, err, `algorithm version 2, active for distribution type "network" on its first date not yet finalized, 2026-11-14`)

	// Version 2 takes effect after the first open date: accepted.
	gs.AlgorithmVersions[1].EffectiveDay = day(t, "2026-11-20")
	f = build(keepertest.Version(1, ts...))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	f.Logs.Reset()
	require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(2).WithBlockTime(at(t, "2026-11-14T01:00:00Z"))))
	require.Empty(t, versionLogs(t, f))

	// Restarts with code that lacks version 1, which is active on the open
	// date: logged, and the block runs.
	f.SetVersions(keepertest.Version(2, ts...))
	f.Logs.Reset()
	require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(3).WithBlockTime(at(t, "2026-11-14T02:00:00Z"))))
	logs := versionLogs(t, f)
	require.Len(t, logs, 2, "one line for each type")
	require.Equal(t, float64(1), logs[0]["algorithm_version"])
	require.Equal(t, "2026-11-14", logs[0]["day"])
	require.NoError(t, f.Keeper.BeginBlock(f.Ctx.WithBlockHeight(4).WithBlockTime(at(t, "2026-11-14T03:00:00Z"))))
	require.Len(t, versionLogs(t, f), 2, "once per process")
}

// The queries: RewardType and RewardTypes take a required version and
// return its fingerprint; AlgorithmVersionsInUse lists the versions of
// distributions not closed and whether the code defines each; and
// SupportedAlgorithmVersions says whether the code defines each registered
// version.
func TestAlgorithmVersionQueries(t *testing.T) {
	lc := versionedChain(t, "2026-11-16")
	finalizeOn(t, lc, "2026-11-16")
	q := queryServer(lc.Fixture)
	ctx := lc.Ctx
	v1, v2 := twoVersions(lc.Types)
	fp1, fp2 := types.AlgorithmVersionFingerprint(v1), types.AlgorithmVersionFingerprint(v2)
	require.NotEqual(t, fp1, fp2)

	_, err := q.RewardType(ctx, &types.QueryRewardTypeRequest{Id: "network.node.lite"})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	_, err = q.RewardType(ctx, &types.QueryRewardTypeRequest{AlgorithmVersion: 3, Id: "network.node.lite"})
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithmVersion)
	_, err = q.RewardType(ctx, &types.QueryRewardTypeRequest{AlgorithmVersion: 2, Id: "network.node.lite"})
	require.ErrorIs(t, err, types.ErrUnknownRewardType)
	r, err := q.RewardType(ctx, &types.QueryRewardTypeRequest{AlgorithmVersion: 1, Id: "network.node.lite"})
	require.NoError(t, err)
	require.Equal(t, "network", r.DistributionType)
	require.Equal(t, fp1[:], r.Fingerprint)
	r, err = q.RewardType(ctx, &types.QueryRewardTypeRequest{AlgorithmVersion: 2, Id: "network.node.nano"})
	require.NoError(t, err)
	require.Equal(t, nanoV2(), r.RewardType)
	require.Equal(t, fp2[:], r.Fingerprint)

	_, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{DistributionType: "network"})
	require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest)
	_, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: 3})
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithmVersion)
	_, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: 1, DistributionType: "other"})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)
	ids := func(rts []types.RewardType) []string {
		var out []string
		for _, rt := range rts {
			out = append(out, rt.Id)
		}
		return out
	}
	rs, err := q.RewardTypes(ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: 1, DistributionType: "network"})
	require.NoError(t, err)
	require.Equal(t, []string{"network.node.lite", "network.node.nano", "network.node.trust"}, ids(rs.RewardTypes))
	require.Equal(t, fp1[:], rs.Fingerprint)
	rs, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: 2, DistributionType: "network"})
	require.NoError(t, err)
	require.Equal(t, []string{"network.node.nano", "network.node.trust"}, ids(rs.RewardTypes))
	require.Equal(t, fp2[:], rs.Fingerprint)
	rs, err = q.RewardTypes(ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: 2})
	require.NoError(t, err)
	require.Len(t, rs.RewardTypes, 4, "both types' reward types")

	inUse := func() []types.AlgorithmVersionInUse {
		t.Helper()
		res, err := queryServer(lc.Fixture).AlgorithmVersionsInUse(lc.Ctx, &types.QueryAlgorithmVersionsInUseRequest{})
		require.NoError(t, err)
		return res.Versions
	}
	supported := func() map[uint32]bool {
		t.Helper()
		res, err := queryServer(lc.Fixture).SupportedAlgorithmVersions(lc.Ctx, &types.QuerySupportedAlgorithmVersionsRequest{})
		require.NoError(t, err)
		out := map[uint32]bool{}
		for _, s := range res.Versions {
			out[s.AlgorithmVersion.Version] = s.RewardTypesDefined
		}
		return out
	}
	require.Equal(t, []types.AlgorithmVersionInUse{{AlgorithmVersion: 1, Defined: true}, {AlgorithmVersion: 2, Defined: true}}, inUse())
	require.Equal(t, map[uint32]bool{1: true, 2: true}, supported())

	lc.SetVersions(v1)
	require.Equal(t, []types.AlgorithmVersionInUse{{AlgorithmVersion: 1, Defined: true}, {AlgorithmVersion: 2, Defined: false}}, inUse())
	require.Equal(t, map[uint32]bool{1: true, 2: false}, supported())
	_, err = queryServer(lc.Fixture).RewardTypes(lc.Ctx, &types.QueryRewardTypesRequest{AlgorithmVersion: 2})
	require.ErrorIs(t, err, types.ErrUnsupportedAlgorithmVersion)
}

// Reward type ids of every length end to end: with the default limit, ids
// of 31 and 32 bytes go into the leaves as plain text; with the limit off,
// ids of 33 and 64 bytes go in as their SHA-256 (FB-4). Each is voted,
// approved, finalized and claimed.
func TestRewardTypeIDLengthsEndToEnd(t *testing.T) {
	const (
		id31 = "network.node.thirty_one_bytes_x"
		id32 = "network.node.thirty_two_bytes_xy"
		id33 = "network.node.thirty_three_bytes_x"
		id64 = "network.node.sixty_four_bytes_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
	)
	for _, c := range []struct {
		long bool
		ids  [2]string
		lens [2]int
	}{
		{false, [2]string{id31, id32}, [2]int{31, 32}},
		{true, [2]string{id33, id64}, [2]int{33, 64}},
	} {
		t.Run(c.ids[0], func(t *testing.T) {
			require.Len(t, c.ids[0], c.lens[0])
			require.Len(t, c.ids[1], c.lens[1])
			lc := newLiveChain(t, "2026-11-14", 1)
			ts := append([]keepertest.Type(nil), lc.Types...)
			network := append([]types.RewardType(nil), ts[0].RewardTypes...)
			for _, id := range c.ids {
				network = append(network, types.RewardType{Id: id})
			}
			ts[0].RewardTypes = network
			if c.long {
				// Refused while the limit is on.
				f := keepertest.NewFixture(t)
				require.Panics(t, func() { f.SetTypes(ts...) })
				lc.setConfig(func(cfg *types.Config) { cfg.Limits.AllowLongRewardTypeIds = true })
			}
			lc.SetTypes(ts...)
			lc.ms = newMsgServer(lc.Fixture)

			a := sample.AccAddress()
			tr := newRewardTree(t, lc.Keeper.TypeDefinitions(), "network", "2026-11-15", []leafSpec{
				{recipient: a, rewardType: c.ids[0], amount: math.NewInt(11)},
				{recipient: a, rewardType: c.ids[1], amount: math.NewInt(22)},
			})
			for i, id := range c.ids {
				var want merkle.Word
				if c.long {
					want = sha256.Sum256([]byte(id))
				} else {
					copy(want[:], id)
				}
				require.Equal(t, want, tr.leaves[i].RewardTypeID, id)
			}
			lc.trees["2026-11-15"] = tr
			finalizeOn(t, lc, "2026-11-15")
			_, err := lc.claim(t, "2026-11-30T00:00:00Z", tr.claim(a, 0, 1))
			require.NoError(t, err)
			require.Equal(t, math.NewInt(33), balance(lc.Fixture, a))
			lc.roundTrip(t)
		})
	}
}
