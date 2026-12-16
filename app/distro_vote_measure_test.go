package app

import (
	"fmt"
	"math"
	"math/big"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/crypto/keys/ed25519"
	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256r1"
	cryptotypes "github.com/cosmos/cosmos-sdk/crypto/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	licensetest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// The largest valid vote, which the vote's fee-exempt figures are measured
// at:
//   - a distribution type id of 32 characters, the longest;
//   - MaxVoteRewardTypeTotals (32) reward-type totals, each for a reward type
//     with a 64-character id, the longest, each amount (2^256 - 1) / 32;
//   - summary_leaf_count 2^32 - 1, the largest, so the summary proof has
//     MaxSummaryProofAunts (32) aunts;
//   - reward_count, snapshot_height, the algorithm version and the
//     implementation's version numbers at their largest varints, and an
//     implementation id of 64 characters (MaxImplementationIDBytes, with
//     limits.max_implementation_id_bytes at its upper bound);
//
// in the stored state that makes it cost most:
//   - limit rules that give the date an allocation of 2^256 - 1 with 32
//     reward-type limits, each with a 64-character id naming one reward type
//     (the most the limit rules allow), which the vote reads from the rules
//     and checks its totals against (nothing about them is stored);
//   - the emission settings, which the vote reads with the limits, with a
//     supply cap and an amount emitted before of 2^256 - 1 each;
//   - the active algorithm version and the next one, which the version check
//     reads, at their largest varints;
//   - a reward denomination of 32 bytes, the longest (maxRewardDenom), in
//     the chain's config and the vote's summary;
//   - params with a long challenge bond denom, and every voter group
//     enabled at 1.0, the longest threshold encoding a valid group has
//     (a disabled group's threshold is 0, D-156) (the trusted members have
//     their own store and the reward denom is config, so neither is in
//     params any more);
//   - an operator with a 32-byte address and a node of a 64-character node
//     type, so the voting agent, the node record and the vote record are at their
//     largest;
//   - the operator's first vote on the distribution (the vote, a new root
//     summary and a new counter are written), and a changed vote (all three
//     rewritten, the summary new).
//
// Each vote is the agent's first or second transaction, so the first also
// sets the agent's public key.

const maxUint32 = math.MaxUint32

// maxVoteType is the 32-character distribution type the measurement votes on.
var maxVoteType = strings.Repeat("t", 32)

// maxRewardTypeID is the 64-character id of the measured type's reward type
// i: the type's id, a dot and 31 characters.
func maxRewardTypeID(i int) string {
	return fmt.Sprintf("%s.r%02d%s", maxVoteType, i, strings.Repeat("x", 28))
}

// maxRewardDenom is a valid reward denomination of MaxRewardDenomBytes (32)
// bytes, the longest a summary leaf holds.
const maxRewardDenom = "ibc/0123456789ABCDEF0123456789AB"

// useMaxRewardDenom makes the apps the test builds after it pay rewards in
// maxRewardDenom.
func useMaxRewardDenom(t *testing.T) {
	t.Helper()
	require.Len(t, maxRewardDenom, distrotypes.MaxRewardDenomBytes)
	prev := distroConfig
	t.Cleanup(func() { distroConfig = prev })
	distroConfig = func() distrotypes.Config {
		c := prev()
		c.RewardDenom = maxRewardDenom
		return c
	}
}

// useMaxLimits sets limits.max_proof_depth and
// limits.max_implementation_id_bytes to their upper bounds, both 64, for the
// apps the test builds after it, so the largest vote carries the largest
// reward count any network's config accepts, merkle.MaxProofLeaves, and the
// longest implementation id.
func useMaxLimits(t *testing.T) {
	t.Helper()
	prev := distroConfig
	t.Cleanup(func() { distroConfig = prev })
	distroConfig = func() distrotypes.Config {
		c := prev()
		c.Limits.MaxProofDepth = 64
		c.Limits.MaxImplementationIdBytes = distrotypes.MaxImplementationIDBytes
		return c
	}
}

// useMaxVoteType adds maxVoteType to the app's types in code, from
// voteDate, with MaxRewardTypesPerDistributionType reward types, and gives
// it limit rules of its own, for the apps the test builds after it: from
// voteDate an allocation of 2^256 - 1 with 32 reward-type limits of 1/32,
// each with a 64-character id naming one reward type, so the largest vote is
// within them and the vote checks the most groups.
func useMaxVoteType(t *testing.T) {
	t.Helper()
	prevTypes, prevVersions, prevConfig, prevRules := distroTypes, distroAlgorithmVersions, distroConfig, DistroLimitRules.Types[maxVoteType]
	t.Cleanup(func() {
		distroTypes, distroAlgorithmVersions, distroConfig = prevTypes, prevVersions, prevConfig
		if prevRules == nil {
			delete(DistroLimitRules.Types, maxVoteType)
		} else {
			DistroLimitRules.Types[maxVoteType] = prevRules
		}
	})
	// Rules of its own schedules, so the shares of the app's schedule are
	// unchanged: network's figures to the day before voteDate, which the
	// start-up checks read for the type's first date when that is earlier,
	// then the largest allocation from voteDate.
	start, err := distrotypes.DayFromDate(DistroStartDate)
	require.NoError(t, err)
	vday, err := distrotypes.DayFromDate(voteDate)
	require.NoError(t, err)
	largest := limits.Rule{FromDay: vday,
		Base:   limits.Schedule{OriginDay: vday, CycleAmount: maxAllocation(), CycleDays: 1, DecayNumerator: 1, DecayDenominator: 1},
		Shares: []sdkmath.LegacyDec{sdkmath.LegacyOneDec()}}
	for i := range distrotypes.MaxRewardTypesPerDistributionType {
		largest.RewardTypeLimits = append(largest.RewardTypeLimits, distrotypes.RewardTypeLimit{
			ID:    fmt.Sprintf("l%02d%s", i, strings.Repeat("y", distrotypes.MaxNameBytes-3)),
			Share: sdkmath.LegacyNewDecWithPrec(3125, 5), RewardTypes: []string{maxRewardTypeID(i)}})
	}
	rules := []limits.Rule{largest}
	if start < vday {
		own := DistroLimitRules.Types["network"][0]
		own.FromDay = start
		own.Base.CycleAmount = own.Base.CycleAmount.AddRaw(1)
		rules = []limits.Rule{own, largest}
	}
	DistroLimitRules.Types[maxVoteType] = rules
	distroTypes = func() []distrotypes.DistributionType {
		start, err := distrotypes.DayFromDate(DistroStartDate)
		require.NoError(t, err)
		return append(prevTypes(), distrotypes.DistributionType{Id: maxVoteType, StartDay: start})
	}
	// Its reward types in every version, with ids of 64 bytes, which need
	// the 32-byte limit off (FB-4); and versions maxUint32 - 1 and
	// maxUint32, which setMaxVoteState registers, defined in code as
	// version 1 is (FB-6).
	distroAlgorithmVersions = func() []distrotypes.AlgorithmVersionDefinition {
		g := distrotypes.VersionRewardTypes{DistributionType: maxVoteType}
		for i := range distrotypes.MaxRewardTypesPerDistributionType {
			g.RewardTypes = append(g.RewardTypes, distrotypes.RewardType{Id: maxRewardTypeID(i)})
		}
		vs := prevVersions()
		for v := range vs {
			vs[v].DistributionTypes = append(vs[v].DistributionTypes, g)
		}
		for _, n := range []uint32{maxUint32 - 1, maxUint32} {
			last := prevVersions()[0]
			last.Version = n
			last.DistributionTypes = append(last.DistributionTypes, g)
			vs = append(vs, last)
		}
		return vs
	}
	distroConfig = func() distrotypes.Config {
		c := prevConfig()
		c.Limits.AllowLongRewardTypeIds = true
		// Every voter group on, each at a threshold of 1 (D-178: in code).
		one := distrotypes.VoterGroup{Enabled: true, Threshold: sdkmath.LegacyOneDec()}
		c.Voting.Groups.License.Enabled, c.Voting.Groups.License.Threshold = true, one.Threshold
		c.Voting.Groups.Validator, c.Voting.Groups.Stakeholder, c.Voting.Groups.Trusted = one, one, one
		return c
	}
}

// maxAllocation is 2^256 - 1, the largest amount.
func maxAllocation() sdkmath.Int {
	return sdkmath.NewIntFromBigInt(new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1)))
}

// maxAmount is the date's allocation over 32: 32 of them add up to less
// than 2^256, and each is within a 1/32 reward-type limit. The allocation
// is 2^256 - 1 truncated by the app's rules to their precision on voteDate
// (D-170).
func maxAmount() sdkmath.Int {
	vday, err := distrotypes.DayFromDate(voteDate)
	if err != nil {
		panic(err)
	}
	p, ok := limits.PrecisionOn(DistroLimitRules.Precision, vday)
	if !ok {
		panic("no precision step covers voteDate")
	}
	unit := sdkmath.NewIntWithDecimal(1, int(DistroLimitRules.BaseDecimals-p))
	return maxAllocation().Quo(unit).Mul(unit).QuoRaw(32)
}

// maxVersion is an algorithm version record at its largest: every field a
// varint, each at its widest the rules allow.
func maxVersion(version, effectiveDay uint32) distrotypes.AlgorithmVersion {
	return distrotypes.AlgorithmVersion{Version: version, EffectiveDay: effectiveDay}
}

// setMaxVoteState writes the stored state described above, for voteDate.
func setMaxVoteState(t *testing.T, f *appFixture) {
	t.Helper()
	ctx := f.uncachedCtx()
	k := f.app.DistroKeeper
	day := dayOf(t, voteDate)

	d := f.distribution(t, "network", voteDate)
	d.DistributionType = maxVoteType
	require.NoError(t, k.Distributions.Set(ctx, collections.Join(maxVoteType, day), d))

	// The emission settings, which the vote reads with the limits, at their
	// largest: a supply cap and an amount emitted before, each 2^256 - 1.
	es, err := k.GetEmissionSettings(ctx)
	require.NoError(t, err)
	supplyCap := maxAllocation()
	es.SupplyCap, es.EmittedBefore = &supplyCap, maxAllocation()
	require.NoError(t, es.Validate())
	require.NoError(t, k.EmissionSettings.Set(ctx, es))

	require.NoError(t, k.AlgorithmVersions.Set(ctx, maxUint32-1, maxVersion(maxUint32-1, day)))
	require.NoError(t, k.AlgorithmVersions.Set(ctx, maxUint32, maxVersion(maxUint32, day+1000)))

	p, err := k.Params.Get(ctx)
	require.NoError(t, err)
	p.Owner = sizedAddress(t, allowanceAddrLen).String()
	p.Challenges.Bond = sdk.NewCoin(strings.Repeat("b", 128), maxAmount())
	require.NoError(t, p.Validate())
	require.NoError(t, k.Params.Set(ctx, p))
	f.nextBlock(t)
}

// maxVote is the largest valid vote of agent, labelled.
func maxVote(t *testing.T, f *appFixture, agent sdk.AccAddress, label string) *distrotypes.MsgVote {
	t.Helper()
	totals := make([]distrotypes.RewardTypeAmount, distrotypes.MaxVoteRewardTypeTotals)
	for i := range totals {
		totals[i] = distrotypes.RewardTypeAmount{RewardType: maxRewardTypeID(i), Amount: maxAmount()}
	}
	m := votetest.New(agent.String(), maxVoteType, voteDate, 1, maxUint32-1, math.MaxInt64, label, totals...)
	// The largest count a vote may state: the most leaves a proof is
	// checked for (MsgVote.CheckLimits), at max_proof_depth 64.
	m.Summary.RewardCount = merkle.MaxProofLeaves
	m.Summary.RewardDenom = f.app.DistroKeeper.GetConfig().RewardDenom
	require.Len(t, m.Summary.RewardDenom, distrotypes.MaxRewardDenomBytes)
	m.Implementation = &distrotypes.Implementation{Id: strings.Repeat("i", distrotypes.MaxImplementationIDBytes), Major: maxUint32, Minor: maxUint32, Patch: maxUint32}
	votetest.SealLarge(m, testChainID, math.MaxUint32)
	require.Len(t, m.SummaryProof, distrotypes.MaxSummaryProofAunts)
	require.NoError(t, m.ValidateBasic())
	return m
}

// TestDistroMeasureKeyTypes checks that the measurements' signer key types,
// keyTypes, are the single-key types the app's ante chain accepts: its
// signature gas consumer accepts secp256k1 and eth_secp256k1, whose
// addresses are 20 bytes, and refuses ed25519 and secp256r1. If it ever
// accepts another single-key type, the vote, authorization and revocation
// must be measured with it too. A multisig signer cannot be covered (see
// the figures in x/distro/types/msgs.go).
func TestDistroMeasureKeyTypes(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newAppFixture(t)
	consume := f.app.anteHandlerOptions(f.app.GetTxConfig(), 0).SigGasConsumer
	params := authtypes.DefaultParams()
	sig := func(pk cryptotypes.PubKey) signing.SignatureV2 {
		return signing.SignatureV2{PubKey: pk, Data: &signing.SingleSignatureData{}}
	}
	for _, kt := range keyTypes {
		acc := kt.gen(t)
		require.Len(t, acc.addr, 20, kt.name)
		require.NoError(t, consume(storetypes.NewInfiniteGasMeter(), sig(acc.priv.PubKey()), params), kt.name)
	}
	r1, err := secp256r1.GenPrivKey()
	require.NoError(t, err)
	for _, refused := range []struct {
		name string
		pk   cryptotypes.PubKey
	}{{"ed25519", ed25519.GenPrivKey().PubKey()}, {"secp256r1", r1.PubKey()}} {
		require.ErrorIs(t, consume(storetypes.NewInfiniteGasMeter(), sig(refused.pk), params), sdkerrors.ErrInvalidPubKey, refused.name)
	}
}

// TestDistroVoteMeasure is the recorded measurement behind MsgVote's
// fee-exempt figures. For both key types it delivers the largest valid vote
// in the stored state that makes it cost most (see above), with the gate's
// limits lifted: an operator's first vote, a changed vote, and a vote from
// a second agent for the root of a standing vote that no longer counts,
// which reads that vote's voting agent and node (P-20). It logs what the
// transactions used. It asserts that the
// recorded figures are the measured ones and the published ones the
// headroom rule's values for them; that every measured transaction fits the
// limit a one-vote transaction gets (base figures plus the vote's) and the
// app's ceilings; and that the largest message, as sent, is within MaxBytes.
// Then, with the app's own gate back, the largest vote goes through as a
// zero-fee transaction declaring its limit. The test fails if the largest
// vote costs more than its published figures.
func TestDistroVoteMeasure(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	useMaxVoteType(t)
	useMaxRewardDenom(t)
	useMaxLimits(t)
	f := newVotingAppFixture(t)
	setMaxVoteState(t, f)
	opts := f.app.FeeExemptGate.Options()
	allowance := distrotypes.RequiredFeeExemptMessages()[0]
	require.Equal(t, sdk.MsgTypeURL(&distrotypes.MsgVote{}), allowance.TypeURL)
	require.Equal(t, uint64(1), allowance.MaxPerTx)

	// A node type with the longest id the allowances cover, on its own
	// license type.
	longNodeType := strings.Repeat("n", longNodeTypeLen)
	const longLicenseType = "nodelabs.node.long"
	ctx := f.uncachedCtx()
	licensetest.SeedActiveLicenses(t, f.app.LicenseKeeper, ctx, newTestAccount().addr.String(), longLicenseType, 1)
	require.NoError(t, f.app.NetworkKeeper.NodeTypes.Set(ctx, longNodeType, networktypes.NodeType{Id: longNodeType, LicenseTypeId: longLicenseType}))
	require.NoError(t, f.app.NetworkKeeper.NodeTypeByLicenseType.Set(ctx, longLicenseType, longNodeType))
	f.nextBlock(t)

	restore := f.liftLimits(t)
	f.msgSizes = map[string]uint64{}
	base := cost{gas: feeexempt.MeasuredBaseGas, bytes: feeexempt.MeasuredBaseTxBytes}
	var worst cost
	var measuredTxs []measured
	agents := map[string]testAccount{}
	for _, kt := range keyTypes {
		op := newMeasureOperator(t, f, kt, sizedAddress(t, allowanceAddrLen), longNodeType, longLicenseType)
		agent := kt.gen(t)
		f.deliver(t, op.key, &networktypes.MsgActivateNode{ActivationAddress: op.key.addr.String(), Operator: op.operator,
			NodeAddress: agent.addr.String(), NodeType: op.nodeType})
		_, err := distrokeeper.NewMsgServerImpl(f.app.DistroKeeper).AuthorizeVotingAgent(f.uncachedCtx(),
			&distrotypes.MsgAuthorizeVotingAgent{Operator: op.operator, Agent: agent.addr.String()})
		require.NoError(t, err)
		f.nextBlock(t)
		agents[kt.name] = agent

		first := f.deliver(t, agent, maxVote(t, f, agent.addr, kt.name+"-first"))
		changed := f.deliver(t, agent, maxVote(t, f, agent.addr, kt.name+"-changed"))

		// The same root again from a second agent, after the first agent's
		// node is deactivated: the duplicate rule reads the standing vote's
		// voting agent and node to find it no longer counts (P-20).
		second := kt.gen(t)
		f.deliver(t, op.key, &networktypes.MsgActivateNode{ActivationAddress: op.key.addr.String(), Operator: op.operator,
			NodeAddress: second.addr.String(), NodeType: op.nodeType})
		_, err = distrokeeper.NewMsgServerImpl(f.app.DistroKeeper).AuthorizeVotingAgent(f.uncachedCtx(),
			&distrotypes.MsgAuthorizeVotingAgent{Operator: op.operator, Agent: second.addr.String()})
		require.NoError(t, err)
		node, err := f.app.NetworkKeeper.Nodes.Get(f.uncachedCtx(), agent.addr.String())
		require.NoError(t, err)
		node.Status = networktypes.NodeDeactivated
		require.NoError(t, f.app.NetworkKeeper.Nodes.Set(f.uncachedCtx(), agent.addr.String(), node))
		f.nextBlock(t)
		replaced := f.deliver(t, second, maxVote(t, f, second.addr, kt.name+"-changed"))
		agents[kt.name] = second
		t.Logf("%s largest vote: operator's first %d gas %d B; changed %d gas %d B; same root after the standing vote's node was deactivated %d gas %d B",
			kt.name, first.gas, first.bytes, changed.gas, changed.bytes, replaced.gas, replaced.bytes)
		for _, c := range []cost{first, changed, replaced} {
			worst.atLeast(c.less(base))
		}
		measuredTxs = append(measuredTxs, measured{kt.name + " first vote", first, &distrotypes.MsgVote{}, 1},
			measured{kt.name + " changed vote", changed, &distrotypes.MsgVote{}, 1},
			measured{kt.name + " replacing an invalid vote", replaced, &distrotypes.MsgVote{}, 1})
	}
	sentSize := f.msgSizes[allowance.TypeURL]
	f.msgSizes = nil
	restore()

	t.Logf("largest vote less the measured base (%d gas, %d B): %d gas %d B; message as sent %d B",
		base.gas, base.bytes, worst.gas, worst.bytes, sentSize)
	t.Logf("headroom rule gives %d gas %d B; published %d gas %d B; one-vote limit %d gas %d B against ceilings %d gas %d B",
		feeexempt.WithHeadroom(worst.gas, feeexempt.GasUnit), feeexempt.WithHeadroom(worst.bytes, feeexempt.BytesUnit),
		allowance.MaxGas, allowance.MaxBytes, opts.BaseGas+allowance.MaxGas, opts.BaseTxBytes+allowance.MaxBytes,
		opts.MaxGas, opts.MaxTxBytes)

	// A one-vote transaction's limit, the base figures plus the vote's, is
	// within the app's ceilings, which are the plan's 700,000 gas and 50,000
	// bytes.
	require.Equal(t, uint64(700_000), uint64(FeeExemptMaxGas), "the gas ceiling the plan names")
	require.Equal(t, uint64(50_000), uint64(FeeExemptMaxTxBytes), "the size ceiling the plan names")
	require.LessOrEqual(t, opts.BaseGas+allowance.MaxGas, uint64(FeeExemptMaxGas), "a vote fits the gas ceiling")
	require.LessOrEqual(t, opts.BaseTxBytes+allowance.MaxBytes, uint64(FeeExemptMaxTxBytes), "a vote fits the size ceiling")
	for _, m := range measuredTxs {
		require.LessOrEqual(t, m.c.gas, uint64(FeeExemptMaxGas), "%s gas", m.name)
		require.LessOrEqual(t, m.c.bytes, uint64(FeeExemptMaxTxBytes), "%s bytes", m.name)
	}

	// Every measured transaction fits a one-vote transaction's limit, and the
	// message as sent is within MaxBytes.
	limit := f.app.FeeExemptGate.LimitsFor([]sdk.Msg{&distrotypes.MsgVote{}})
	require.Equal(t, opts.BaseGas+allowance.MaxGas, limit.Gas)
	require.Equal(t, opts.BaseTxBytes+allowance.MaxBytes, limit.Bytes)
	for _, m := range measuredTxs {
		require.LessOrEqual(t, m.c.gas, limit.Gas, "%s gas", m.name)
		require.LessOrEqual(t, m.c.bytes, limit.Bytes, "%s bytes", m.name)
		t.Logf("%s: %d of %d gas (%.0f%% spare), %d of %d B", m.name, m.c.gas, limit.Gas,
			100*float64(limit.Gas-m.c.gas)/float64(m.c.gas), m.c.bytes, limit.Bytes)
	}
	require.LessOrEqual(t, sentSize, allowance.MaxBytes, "message size")

	// The largest vote costs no more than its published figures; the
	// recorded figures are the measured ones, and the published ones the
	// headroom rule's values for them.
	require.LessOrEqual(t, worst.gas, allowance.MaxGas, "the largest vote's gas is within the published MaxGas")
	require.LessOrEqual(t, worst.bytes, allowance.MaxBytes, "the largest vote's size is within the published MaxBytes")
	require.Equal(t, worst.gas, distrotypes.MeasuredVoteGas, "distrotypes.MeasuredVoteGas")
	require.Equal(t, worst.bytes, distrotypes.MeasuredVoteBytes, "distrotypes.MeasuredVoteBytes")
	require.Equal(t, feeexempt.WithHeadroom(worst.gas, feeexempt.GasUnit), allowance.MaxGas, "MaxGas")
	require.Equal(t, feeexempt.WithHeadroom(worst.bytes, feeexempt.BytesUnit), allowance.MaxBytes, "MaxBytes")

	// Under the app's own gate, the largest vote is a valid zero-fee
	// transaction declaring its limit.
	for _, kt := range keyTypes {
		agent := agents[kt.name]
		m := maxVote(t, f, agent.addr, kt.name+"-zero-fee")
		bz := f.signTx(t, agent, f.gasLimit(t, m), nil, m)
		require.LessOrEqual(t, uint64(len(bz)), limit.Bytes)
		res := f.nextBlock(t, bz)
		require.Zero(t, res[0].Code, "%s: %s", kt.name, res[0].Log)
		t.Logf("%s largest vote, zero-fee: declared %d, used %d gas, %d B", kt.name, f.gasLimit(t, m), res[0].GasUsed, len(bz))
	}
}
