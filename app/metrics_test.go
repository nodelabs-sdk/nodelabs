package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-metrics"
	"github.com/stretchr/testify/require"

	abci "github.com/cometbft/cometbft/abci/types"

	"cosmossdk.io/math"

	"github.com/cosmos/cosmos-sdk/telemetry"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// metricsChildEnv tells a child process of TestMetricsDoNotChangeTheChain
// whether to run its chain with telemetry "on" or "off".
const metricsChildEnv = "NODELABS_METRICS_APP_TEST"

// metricsBlockLine starts each line a child prints for one block.
const metricsBlockLine = "METRICS_BLOCK "

// TestMetricsDoNotChangeTheChain runs one chain twice, each in a process of
// its own with the same keys: once with telemetry off, as a node runs unless
// app.toml turns it on, and once with it on and every metric recorded. In
// both, a zero-fee node activation passes CheckTx and a block, a voter
// votes zero-fee with a real rewards tree on two dates, both are approved
// and finalized, and every reward of each is claimed: the first date closes
// at the end of its block, and the second, whose summary states a total one
// base unit above what its rewards pay, cannot close (closing_blocked,
// claimed_total_mismatch). Then one claim fails. Every block's
// FinalizeBlock response, which holds the app hash, every transaction's
// result, gas wanted, gas used and events, and the block's own events, must
// be the same byte for byte in both runs.
func TestMetricsDoNotChangeTheChain(t *testing.T) {
	switch os.Getenv(metricsChildEnv) {
	case "off":
		metricsChain(t, false)
		return
	case "on":
		metricsChain(t, true)
		return
	}
	run := func(mode string) []string {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.count=1")
		cmd.Env = append(os.Environ(), metricsChildEnv+"="+mode)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Contains(t, string(out), "--- PASS: "+t.Name(), "%s", out)
		var blocks []string
		for _, line := range strings.Split(string(out), "\n") {
			if i := strings.Index(line, metricsBlockLine); i >= 0 {
				blocks = append(blocks, line[i+len(metricsBlockLine):])
			}
		}
		return blocks
	}
	off, on := run("off"), run("on")
	require.Greater(t, len(off), 20, "the chain ran its blocks")
	require.Equal(t, off, on, "telemetry changed a block")
	t.Logf("%d blocks the same with telemetry off and on; last: %s", len(off), off[len(off)-1])
}

// metricsChain runs the chain of TestMetricsDoNotChangeTheChain, printing one
// line for each block, with telemetry on or off.
func metricsChain(t *testing.T, on bool) {
	var seeds uint64
	testKeys = &seeds
	t.Cleanup(func() { testKeys = nil })

	sink := metrics.NewInmemSink(time.Hour, 2*time.Hour)
	cfg := metrics.DefaultConfig("")
	cfg.EnableHostname, cfg.EnableRuntimeMetrics = false, false
	_, err := metrics.NewGlobal(cfg, sink)
	require.NoError(t, err)
	if on {
		telemetry.EnableTelemetry()
	}
	require.Equal(t, on, telemetry.IsTelemetryEnabled())

	onFinalizeBlock = func(res *abci.ResponseFinalizeBlock) {
		bz, err := json.Marshal(res)
		require.NoError(t, err)
		sum := sha256.Sum256(bz)
		gas := make([]string, len(res.TxResults))
		for i, tx := range res.TxResults {
			gas[i] = fmt.Sprintf("%d/%d/%d", tx.Code, tx.GasWanted, tx.GasUsed)
		}
		fmt.Printf("%sapp_hash=%X response=%s txs=[%s]\n", metricsBlockLine, res.AppHash, hex.EncodeToString(sum[:]), strings.Join(gas, " "))
	}
	t.Cleanup(func() { onFinalizeBlock = nil })

	f := newVotingAppFixture(t)

	// A zero-fee node activation: CheckTx, then a block.
	activation := &networktypes.MsgActivateNode{ActivationAddress: f.key.addr.String(), Operator: f.operator.addr.String(),
		NodeAddress: newTestAccount().addr.String(), NodeType: f.nodeType}
	bz := f.signTx(t, f.key, f.gasLimit(t, activation), nil, activation)
	check := f.checkTx(t, bz)
	require.Zero(t, check.Code, check.Log)
	require.Zero(t, f.nextBlock(t, bz)[0].Code)

	// Zero-fee votes with real trees on two dates, approved and finalized.
	// The second date's summary states one base unit more than its rewards
	// pay, so it can never close.
	const closesShort = "2026-01-06"
	tr, short := newAppTree(t, 4), newAppTreeOn(t, 3, closesShort)
	voter := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, voter.operator.addr, 100)
	vote := func(tr *appTree, over int64) {
		t.Helper()
		totals := map[string]math.Int{"network.node.lite": math.NewInt(over), "network.node.trust": math.ZeroInt()}
		for i, a := range tr.amounts {
			totals[tr.types[i]] = totals[tr.types[i]].Add(a)
		}
		m := votetest.New(voter.agent.addr.String(), "network", tr.date, 1, 1, f.snapshotHeight(t, tr.date), "metrics",
			distrotypes.RewardTypeAmount{RewardType: "network.node.lite", Amount: totals["network.node.lite"]},
			distrotypes.RewardTypeAmount{RewardType: "network.node.trust", Amount: totals["network.node.trust"]})
		m.RewardsRoot = tr.root.Bytes()
		m.Summary.RewardCount = uint64(len(tr.amounts))
		res := f.zeroFee(t, voter.agent, votetest.Seal(f.inAppDenom(m), testChainID, 3))
		require.Zero(t, res.Code, res.Log)
	}
	vote(tr, 0)
	// The second date opens in the first block after it ends.
	f.time = f.time.Add(24 * time.Hour)
	f.nextBlock(t)
	require.Equal(t, distrotypes.StatusVoting, f.distribution(t, "network", closesShort).Status)
	vote(short, 1)
	finalized := func(date string) bool {
		return f.distribution(t, "network", date).Status == distrotypes.StatusFinalized
	}
	for i := 0; i < 20 && !(finalized(voteDate) && finalized(closesShort)); i++ {
		f.time = f.time.Add(12 * time.Hour)
		f.nextBlock(t)
	}
	require.True(t, finalized(voteDate))
	require.True(t, finalized(closesShort))

	// Every reward of each claimed, then one claim that fails.
	claimer := newTestAccount()
	ctx := f.uncachedCtx()
	f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, claimer.addr))
	f.nextBlock(t)
	f.fund(t, claimer.addr)
	res := f.paid(t, claimer, tr.claim(claimer.addr, 0, 1, 2, 3))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, distrotypes.StatusClosed, f.distribution(t, "network", voteDate).Status)
	res = f.paid(t, claimer, short.claim(claimer.addr, 0, 1, 2))
	require.Zero(t, res.Code, res.Log)
	require.Equal(t, distrotypes.StatusFinalized, f.distribution(t, "network", closesShort).Status, "it cannot close")
	res = f.paid(t, claimer, tr.claim(claimer.addr, 0))
	requireCode(t, distrotypes.ErrClaimAlreadyPaid, res.Code, res.Codespace, res.Log)
	f.nextBlock(t)

	keys := map[string]float64{}
	samples := map[string]int{}
	for _, iv := range sink.Data() {
		for k, c := range iv.Counters {
			keys[k] += c.Sum
		}
		for k, g := range iv.Gauges {
			keys[k] = float64(g.Value)
		}
		for k, s := range iv.Samples {
			samples[k] += s.Count
		}
	}
	ours := func(k string) bool {
		for _, p := range []string{"distro.", "license.", "network.", "feeexempt.", "begin_blocker;module=distro", "end_blocker;module=distro"} {
			if strings.HasPrefix(k, p) {
				return true
			}
		}
		return false
	}
	if !on {
		for k := range keys {
			require.False(t, ours(k), "recorded %s with telemetry off", k)
		}
		for k := range samples {
			require.False(t, ours(k), "recorded %s with telemetry off", k)
		}
		return
	}

	voteURL := sdk.MsgTypeURL(&distrotypes.MsgVote{})
	activateURL := sdk.MsgTypeURL(&networktypes.MsgActivateNode{})
	require.Equal(t, 1.0, keys["feeexempt.admitted;mode=check;msg_type="+activateURL])
	require.Equal(t, 2.0, keys["feeexempt.admitted;mode=finalize;msg_type="+activateURL], "the fixture's activation and this one")
	require.Equal(t, 2.0, keys["feeexempt.admitted;mode=finalize;msg_type="+voteURL])
	require.Equal(t, 2.0, keys["network.node_activated;node_type="+f.nodeType])
	require.Equal(t, 2.0, keys["distro.vote_accepted;distribution_type=network"])
	require.Equal(t, 2.0, keys["distro.distribution_finalized;distribution_type=network"])
	require.Equal(t, 7.0, keys["distro.claim_rewards_paid;distribution_type=network"])
	require.Equal(t, 1.0, keys["distro.distribution_closed;distribution_type=network"])
	require.Equal(t, 1.0, keys["distro.closing_blocked;distribution_type=network;reason="+distrotypes.ClosingClaimedTotalMismatch])
	require.Equal(t, 2.0, keys["distro.msg;msg=Claim;result=ok;codespace=;code=0"])
	codespace, code := distrotypes.ErrClaimAlreadyPaid.Codespace(), distrotypes.ErrClaimAlreadyPaid.ABCICode()
	require.Equal(t, 1.0, keys[fmt.Sprintf("distro.msg;msg=Claim;result=error;codespace=%s;code=%d", codespace, code)])
	paused, ok := keys["distro.type_paused;distribution_type=network"]
	require.True(t, ok)
	require.Zero(t, paused, "the network type is not paused")
	require.Greater(t, samples["begin_blocker;module=distro"], 20)
	require.Greater(t, samples["end_blocker;module=distro"], 20)
	require.Greater(t, samples["distro.msg_duration;msg=Vote"], 0)
}
