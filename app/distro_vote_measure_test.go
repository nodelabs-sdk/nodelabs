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

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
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
//   - extra_leaf_count MaxExtraLeafCount (2^32 - 1), so the summary proof
//     has MaxSummaryProofAunts (32) aunts;
//   - reward_count, snapshot_height, the algorithm version and the
//     implementation's version numbers at their largest varints, and an
//     implementation id of 64 characters;
//
// in the stored state that makes it cost most:
//   - a distribution whose allocation is 2^256 - 1 with 32 reward-type limits,
//     each with a 64-character id naming one reward type (the most the limit
//     rules allow);
//   - the active algorithm version and the next one, which the version check
//     reads, at their largest (descriptions, URI, hashes and 64 test vector
//     roots at their maximums);
//   - params with a long challenge bond denom (the trusted members have
//     their own store and the reward denom is config, so neither is in
//     params any more);
//   - an operator with a 32-byte address and a node of a 64-character node
//     type, so the grant, the node record and the vote record are at their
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

// useMaxVoteType adds maxVoteType to the app's types in code, from
// voteDate, with MaxRewardTypesPerDistributionType reward types, and gives
// it the network type's limit rules, for the apps the test builds after it.
func useMaxVoteType(t *testing.T) {
	t.Helper()
	prevTypes, prevRules := distroTypes, DistroLimitRules.Types[maxVoteType]
	t.Cleanup(func() {
		distroTypes = prevTypes
		if prevRules == nil {
			delete(DistroLimitRules.Types, maxVoteType)
		} else {
			DistroLimitRules.Types[maxVoteType] = prevRules
		}
	})
	// A rule of its own schedule, so the shares of the app's schedule are
	// unchanged.
	own := DistroLimitRules.Types["network"][0]
	own.Base.CycleAmount = own.Base.CycleAmount.AddRaw(1)
	DistroLimitRules.Types[maxVoteType] = []limits.Rule{own}
	distroTypes = func() []distrotypes.DistributionType {
		start, err := distrotypes.DayFromDate(DistroStartDate)
		require.NoError(t, err)
		mt := distrotypes.DistributionType{Id: maxVoteType, StartDay: start}
		for i := range distrotypes.MaxRewardTypesPerDistributionType {
			mt.RewardTypes = append(mt.RewardTypes, distrotypes.RewardType{Id: maxRewardTypeID(i),
				ClaimRule: distrotypes.ClaimRule{Kind: distrotypes.ClaimRuleKind_CLAIM_RULE_KIND_NONE}})
		}
		return append(prevTypes(), mt)
	}
}

// maxAmount is (2^256 - 1) / 32: 32 of them add up to less than 2^256.
func maxAmount() sdkmath.Int {
	all := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	return sdkmath.NewIntFromBigInt(new(big.Int).Quo(all, big.NewInt(32)))
}

// maxVersion is an algorithm version record at its largest.
func maxVersion(version, activationDay uint32) distrotypes.AlgorithmVersion {
	roots := make([][]byte, distrotypes.MaxTestVectorRoots)
	for i := range roots {
		roots[i] = []byte(strings.Repeat("v", distrotypes.MaxHashBytes))
	}
	return distrotypes.AlgorithmVersion{
		Version: version, ChangeDescription: strings.Repeat("d", distrotypes.MaxDescriptionBytes),
		ChangeUri: strings.Repeat("u", distrotypes.MaxURIBytes), ChangeHash: []byte(strings.Repeat("h", distrotypes.MaxHashBytes)),
		ReleaseHash: []byte(strings.Repeat("h", distrotypes.MaxHashBytes)), TestVectorRoots: roots,
		Precision: 18, ActivationDay: activationDay, RegisteredHeight: math.MaxInt64,
	}
}

// setMaxVoteState writes the stored state described above, for voteDate.
func setMaxVoteState(t *testing.T, f *appFixture) {
	t.Helper()
	ctx := f.uncachedCtx()
	k := f.app.DistroKeeper
	day := dayOf(t, voteDate)

	d := f.distribution(t, "network", voteDate)
	d.DistributionType = maxVoteType
	d.Allocation = sdkmath.NewIntFromBigInt(new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1)))
	d.RewardTypeLimits = nil
	for i := range distrotypes.MaxRewardTypesPerDistributionType {
		id := maxRewardTypeID(i)
		d.RewardTypeLimits = append(d.RewardTypeLimits, distrotypes.RewardTypeLimitAmount{
			Id: fmt.Sprintf("l%02d%s", i, strings.Repeat("y", distrotypes.MaxNameBytes-3)), Amount: maxAmount(), RewardTypes: []string{id}})
	}
	require.NoError(t, k.Distributions.Set(ctx, collections.Join(maxVoteType, day), d))

	require.NoError(t, k.AlgorithmVersions.Set(ctx, maxUint32-1, maxVersion(maxUint32-1, day)))
	require.NoError(t, k.AlgorithmVersions.Set(ctx, maxUint32, maxVersion(maxUint32, day+1000)))

	p, err := k.Params.Get(ctx)
	require.NoError(t, err)
	p.Owner = sizedAddress(t, allowanceAddrLen).String()
	p.Challenges.Bond = sdk.NewCoin(strings.Repeat("b", 128), maxAmount())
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
	m.Summary.RewardCount = math.MaxUint64
	m.Implementation = distrotypes.Implementation{Id: strings.Repeat("i", 64), Major: maxUint32, Minor: maxUint32, Patch: maxUint32}
	votetest.SealLarge(m, testChainID, distrotypes.MaxExtraLeafCount)
	require.Len(t, m.SummaryProof, distrotypes.MaxSummaryProofAunts)
	require.NoError(t, m.ValidateBasic())
	return m
}

// TestDistroVoteMeasure is the recorded measurement behind MsgVote's
// fee-exempt figures. For both key types it delivers the largest valid vote
// in the stored state that makes it cost most (see above), with the gate's
// limits lifted: an operator's first vote, a changed vote, and a vote from
// a second agent for the root of a standing vote that no longer counts,
// which reads that vote's grant and node (P-20). It logs what the
// transactions used. It asserts that the
// recorded figures are the measured ones and the published ones the
// headroom rule's values for them; that every measured transaction fits the
// limit a one-vote transaction gets (base figures plus the vote's) and the
// app's ceilings; and that the largest message, as sent, is within MaxBytes.
// Then, with the app's own gate back, the largest vote goes through as a
// zero-fee transaction declaring its limit.
func TestDistroVoteMeasure(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	useMaxVoteType(t)
	f := newVotingAppFixture(t)
	setMaxVoteState(t, f)
	opts := f.app.FeeExemptGate.Options()
	allowance := distrotypes.FeeExemptMessages()[0]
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
			&distrotypes.MsgAuthorizeVotingAgent{Operator: op.operator, Node: agent.addr.String()})
		require.NoError(t, err)
		f.nextBlock(t)
		agents[kt.name] = agent

		first := f.deliver(t, agent, maxVote(t, f, agent.addr, kt.name+"-first"))
		changed := f.deliver(t, agent, maxVote(t, f, agent.addr, kt.name+"-changed"))

		// The same root again from a second agent, after the first agent's
		// node is deactivated: the duplicate rule reads the standing vote's
		// grant and node to find it no longer counts (P-20).
		second := kt.gen(t)
		f.deliver(t, op.key, &networktypes.MsgActivateNode{ActivationAddress: op.key.addr.String(), Operator: op.operator,
			NodeAddress: second.addr.String(), NodeType: op.nodeType})
		_, err = distrokeeper.NewMsgServerImpl(f.app.DistroKeeper).AuthorizeVotingAgent(f.uncachedCtx(),
			&distrotypes.MsgAuthorizeVotingAgent{Operator: op.operator, Node: second.addr.String()})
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

	// The recorded figures are the measured ones, and the published ones the
	// headroom rule's values for them.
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
