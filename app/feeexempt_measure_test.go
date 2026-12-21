package app

import (
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/address"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/evm/crypto/ethsecp256k1"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	licensetest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	networkkeeper "github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// The form the allowances are sized for.
const (
	// allowanceAddrLen is the address length the allowances are sized for
	// (FE-5, decided 2026-12-03). A fee-exempt msg's signer is a key's
	// address (20 bytes); its other addresses (the operator and the node of
	// an activation, the operator of a status update's node, the node of a
	// deactivation) are measured at this length, which covers 20-byte
	// accounts and 32-byte derived or module-style ones. A msg with longer
	// addresses exceeds its allowance and pays a fee
	// (testOverlongAddressNeedsFee).
	allowanceAddrLen = 32
	// longNodeTypeLen is the node type id length the allowances are sized
	// for. x/network sets no limit on a node type id; a chain that registers
	// a longer one makes its activations cost more than the allowance covers
	// (FE-7).
	longNodeTypeLen = 64
)

// keyType is a key type a signer may use.
type keyType struct {
	name string
	gen  func(t *testing.T) testAccount
}

var keyTypes = []keyType{
	{"secp256k1", func(*testing.T) testAccount { return newTestAccount() }},
	{"eth_secp256k1", func(t *testing.T) testAccount {
		priv, err := ethsecp256k1.GenerateKey()
		require.NoError(t, err)
		return testAccount{priv: priv, addr: sdk.AccAddress(priv.PubKey().Address())}
	}},
}

// sizedAddress returns a random address of n bytes. It has no key, so it can
// be an operator or a node but never a signer.
func sizedAddress(t *testing.T, n int) sdk.AccAddress {
	bz := make([]byte, n)
	_, err := rand.Read(bz)
	require.NoError(t, err)
	return bz
}

// cost is what one delivered transaction used.
type cost struct{ gas, bytes uint64 }

func (c cost) less(base cost) cost { return cost{gas: c.gas - base.gas, bytes: c.bytes - base.bytes} }

// perMsg is what each of n msgs adds to the transaction beyond base.
func (c cost) perMsg(base cost, n uint64) cost {
	d := c.less(base)
	return cost{gas: (d.gas + n - 1) / n, bytes: (d.bytes + n - 1) / n}
}

func (c *cost) atLeast(o cost) {
	c.gas = max(c.gas, o.gas)
	c.bytes = max(c.bytes, o.bytes)
}

// measureOperator is an operator with an authorized activation key,
// licensed for one node type.
type measureOperator struct {
	operator    string
	key         testAccount
	nodeType    string
	licenseType string
}

// newMeasureOperator licenses operator for nodeType and authorizes a fresh
// activation key of kind kt for it.
func newMeasureOperator(t *testing.T, f *appFixture, kt keyType, operator sdk.AccAddress, nodeType, licenseType string) measureOperator {
	key := kt.gen(t)
	ctx := f.uncachedCtx()
	licensetest.SeedActiveLicenses(t, f.app.LicenseKeeper, ctx, operator.String(), licenseType, 100)
	for _, addr := range []sdk.AccAddress{operator, key.addr} {
		if !f.app.AccountKeeper.HasAccount(ctx, addr) {
			f.app.AccountKeeper.SetAccount(ctx, f.app.AccountKeeper.NewAccountWithAddress(ctx, addr))
		}
	}
	_, err := networkkeeper.NewMsgServerImpl(f.app.NetworkKeeper).AuthorizeActivationKey(ctx, &networktypes.MsgAuthorizeActivationKey{
		Operator: operator.String(), ActivationAddress: key.addr.String(),
	})
	require.NoError(t, err)
	f.nextBlock(t)
	return measureOperator{operator: operator.String(), key: key, nodeType: nodeType, licenseType: licenseType}
}

// deliver signs and delivers msgs from signer with a generous declared gas
// and returns what the transaction used. It must succeed. When msgSizes is
// set, it records the largest message of each type by its bytes as sent
// (the value of its Any in the transaction bytes), and requires those to be
// what the binary re-encodes (feeexemptante.MsgSize): the message size limit
// checks both.
func (f *appFixture) deliver(t *testing.T, signer testAccount, msgs ...sdk.Msg) cost {
	t.Helper()
	bz := f.signTx(t, signer, 5_000_000, nil, msgs...)
	if f.msgSizes != nil {
		for i, value := range msgValuesAsSent(t, bz) {
			url := sdk.MsgTypeURL(msgs[i])
			require.Equal(t, feeexemptante.MsgSize(msgs[i]), uint64(len(value)), "%s as sent and re-encoded", url)
			f.msgSizes[url] = max(f.msgSizes[url], uint64(len(value)))
		}
	}
	res := f.nextBlock(t, bz)
	require.Zero(t, res[0].Code, res[0].Log)
	return cost{gas: uint64(res[0].GasUsed), bytes: uint64(len(bz))}
}

// activations builds n activation msgs for m, with node addresses from node.
func (m measureOperator) activations(n int, node func() sdk.AccAddress) ([]sdk.Msg, []string) {
	msgs := make([]sdk.Msg, n)
	nodes := make([]string, n)
	for i := range msgs {
		nodes[i] = node().String()
		msgs[i] = &networktypes.MsgActivateNode{ActivationAddress: m.key.addr.String(), Operator: m.operator, NodeAddress: nodes[i], NodeType: m.nodeType}
	}
	return msgs, nodes
}

// toNextDay sets the clock so that the next block is the first of the next
// UTC day, keeping the nanoseconds of a timestamp at their widest.
func (f *appFixture) toNextDay(t *testing.T) {
	d := f.time.UTC()
	next := time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 999_999_999, time.UTC)
	require.True(t, f.time.Before(next.Add(-5*time.Second)))
	f.time = next.Add(-5 * time.Second)
}

// saturate puts m's tallies in the state that makes an activation and a
// deactivation cost most: an operator with a very large fleet of m's node
// type (so every count is a wide varint) whose lifetime total and recent
// activity are both at or over its activation limit, so an activation also
// reads the recent-activity window, but whose active count and recent
// activity are under the limits that would reject it. It returns a function
// that rebuilds the tallies from the node records and puts the license count
// back.
func (m measureOperator) saturate(t *testing.T, f *appFixture) func() {
	ctx := f.uncachedCtx()
	params, err := f.app.NetworkKeeper.GetParams(ctx)
	require.NoError(t, err)
	licenseKey := collections.Join(m.operator, m.licenseType)
	savedLicenses, err := f.app.LicenseKeeper.ActiveLicenseCounts.Get(ctx, licenseKey)
	require.NoError(t, err)

	const licenses = 1_000_000
	limit := params.ActivationLimitMultiplier * licenses
	spam := params.SpamLimitMultiplier * licenses
	require.Greater(t, spam, limit+(spam-limit)/2+10_000, "spam_limit_multiplier leaves no room between the two limits")
	tally := collections.Join(m.operator, m.nodeType)
	require.NoError(t, f.app.LicenseKeeper.ActiveLicenseCounts.Set(ctx, licenseKey, licenses))
	require.NoError(t, f.app.NetworkKeeper.OperatorNodeCounts.Set(ctx, tally, networktypes.OperatorNodeCounts{Total: 16 * limit, Active: limit - 10_000}))
	require.NoError(t, f.app.NetworkKeeper.RecentNodeCounts.Set(ctx, tally, networktypes.RecentNodeWindow{
		Epoch: networktypes.DayEpoch(f.time.Add(5 * time.Second)), Today: limit, Yesterday: (spam - limit) / 2,
	}))
	f.nextBlock(t)

	return func() {
		ctx := f.uncachedCtx()
		require.NoError(t, f.app.LicenseKeeper.ActiveLicenseCounts.Set(ctx, licenseKey, savedLicenses))
		day := networktypes.DayEpoch(f.time)
		var counts networktypes.OperatorNodeCounts
		window := networktypes.RecentNodeWindow{Epoch: day}
		rng := collections.NewPrefixedPairRange[string, string](m.operator)
		require.NoError(t, f.app.NetworkKeeper.OperatorNodes.Walk(ctx, rng, func(pair collections.Pair[string, string]) (bool, error) {
			node, err := f.app.NetworkKeeper.Nodes.Get(ctx, pair.K2())
			if err != nil || node.Type != m.nodeType {
				return err != nil, err
			}
			counts.Total++
			if node.Status == networktypes.NodeActive {
				counts.Active++
			}
			switch networktypes.DayEpoch(node.LastActiveTime) {
			case day:
				window.Today++
			case day - 1:
				window.Yesterday++
			}
			return false, nil
		}))
		require.NoError(t, f.app.NetworkKeeper.OperatorNodeCounts.Set(ctx, tally, counts))
		require.NoError(t, f.app.NetworkKeeper.RecentNodeCounts.Set(ctx, tally, window))
		f.nextBlock(t)
	}
}

// statusPayloadOfSize returns the largest payload (filling the fields in
// order, then workloads) whose status update message stays within msgSize
// bytes and whose transaction from signer stays within txSize bytes, and that
// transaction's size.
func (f *appFixture) statusPayloadOfSize(t *testing.T, signer testAccount, node string, msgSize, txSize uint64) (networktypes.NodeStatusPayload, uint64) {
	var p networktypes.NodeStatusPayload
	encoded := func() uint64 {
		return uint64(len(f.signTx(t, signer, 5_000_000, nil, &networktypes.MsgUpdateNodeStatus{NodeAddress: node, Payload: p})))
	}
	fits := func() bool {
		return feeexemptante.MsgSize(&networktypes.MsgUpdateNodeStatus{NodeAddress: node, Payload: p}) <= msgSize && encoded() <= txSize
	}
	// grow sets the longest value that keeps the transaction within size
	// and reports whether it reached the field maximum. Encoded length grows
	// with the value's length.
	grow := func(set func(n int)) bool {
		lo, hi := 0, networktypes.MaxStatusFieldLen
		for lo < hi {
			mid := (lo + hi + 1) / 2
			set(mid)
			if fits() {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		set(lo)
		return lo == networktypes.MaxStatusFieldLen
	}
	for _, fld := range []*string{&p.Device, &p.Os, &p.Hostname, &p.NodeInfo, &p.Memory, &p.Cpu, &p.Storage} {
		fld := fld
		if !grow(func(n int) { *fld = strings.Repeat("x", n) }) {
			return p, encoded()
		}
	}
	for len(p.Workloads) < networktypes.MaxStatusWorkloads {
		p.Workloads = append(p.Workloads, "")
		i := len(p.Workloads) - 1
		full := grow(func(n int) { p.Workloads[i] = strings.Repeat("w", n) })
		if p.Workloads[i] == "" {
			p.Workloads = p.Workloads[:i]
		}
		if !full {
			break
		}
	}
	return p, encoded()
}

// liftLimits swaps the app's fee-exemption gate, in place, for one with the
// same registrations and base figures so large that no measured transaction
// reaches its gas or size limit, so a measurement can declare generous gas.
// Distro's registration also lists its optional messages (authorize and
// revoke), which this app does not make fee-exempt, so they can be measured
// as zero-fee transactions.
// The ante handler holds the gate by pointer, so it sees the swap. The
// returned function puts the app's own gate back.
func (f *appFixture) liftLimits(t *testing.T) func() {
	t.Helper()
	saved := *f.app.FeeExemptGate
	lifted, err := feeexemptante.NewGate(
		feeexemptante.Options{BaseGas: 100_000_000, BaseTxBytes: 10_000_000},
		feeexemptante.Registration{Messages: networktypes.FeeExemptMessages(), Admission: f.app.NetworkKeeper},
		feeexemptante.Registration{Messages: distrotypes.FeeExemptMessages(distrotypes.FeeExemptionsConfig{VotingAgentMessages: true}), Admission: f.app.DistroKeeper},
	)
	require.NoError(t, err)
	*f.app.FeeExemptGate = *lifted
	return func() { *f.app.FeeExemptGate = saved }
}

// allowanceOf returns x/network's declared allowance for msg.
func allowanceOf(t *testing.T, msg sdk.Msg) feeexempt.Message {
	t.Helper()
	for _, m := range networktypes.FeeExemptMessages() {
		if m.TypeURL == sdk.MsgTypeURL(msg) {
			return m
		}
	}
	t.Fatalf("%s is not fee-exempt", sdk.MsgTypeURL(msg))
	return feeexempt.Message{}
}

func countFields(p networktypes.NodeStatusPayload) int {
	n := 0
	for _, v := range []string{p.Device, p.Os, p.Hostname, p.NodeInfo, p.Memory, p.Cpu, p.Storage} {
		if v != "" {
			n++
		}
	}
	return n
}

// measured is one measured transaction and the limit it must fit.
type measured struct {
	name string
	c    cost
	msg  sdk.Msg
	n    uint64
}

// testMeasureNetworkMsgs is the recorded measurement behind the figures of
// the three x/network fee-exempt msgs and the two base figures. It
// measures each msg at the form the allowances are sized for
// (allowanceAddrLen-byte addresses, a longNodeTypeLen-byte node type id),
// with the chain's bech32 prefix, for both key types a signer may use, in
// the stored state that makes it cost most, and logs the figures and the
// values the headroom rule (feeexempt.WithHeadroom) gives for them.
//
// The states, per msg:
//   - Activation: the operator's first activation (it also registers the
//     operator), and activations by an operator with a very large fleet
//     whose lifetime total and recent activity are over its activation
//     limit (an extra read of the recent window; every tally a wide varint),
//     one msg and ten. Each node is new and has no account yet.
//   - Deactivation: signed by the node's activation key (the signer path
//     with an extra key read in admission and in the handler), of a node
//     whose record carries a status time, under the large fleet's tallies;
//     the key's first deactivation of the day, a later one, and five in one
//     transaction.
//   - Status update: a node of an allowanceAddrLen-byte operator, on its
//     activation day; on a later day as its first transaction ever (key
//     set, license check, recent-window move); and on a later day after an
//     update the day before (the counter rolls over, the record carries a
//     status time). The empty update and the largest whose message fits
//     the size figure (MaxBytes) and whose transaction fits the base tx
//     bytes plus the size figure.
//
// Block times carry nanoseconds of 999,999,999, the widest timestamp
// encoding.
//
// It asserts that every declared value is at least the measured cost, that
// every measured transaction fits the limit its figures give, and that every
// measured message, by its bytes as sent, is within its type's MaxBytes, so
// a change that makes a msg costlier fails here instead of silently breaking
// zero-fee transactions.
//
// The gas and size limits are lifted for the measurement (liftLimits) and
// restored afterwards.
func testMeasureNetworkMsgs(t *testing.T, f *appFixture) {
	require.Equal(t, "nodelabs", sdk.GetConfig().GetBech32AccountAddrPrefix())

	opts := f.app.FeeExemptGate.Options()
	defer f.liftLimits(t)()
	f.msgSizes = map[string]uint64{}
	defer func() { f.msgSizes = nil }()

	f.time = f.time.Truncate(time.Second).Add(999_999_999 * time.Nanosecond)
	ctx := f.uncachedCtx()

	// A node type with the longest id the allowance covers, on its own
	// license type.
	longNodeType := strings.Repeat("n", longNodeTypeLen)
	const longLicenseType = "nodelabs.node.long"
	licensetest.SeedActiveLicenses(t, f.app.LicenseKeeper, ctx, newTestAccount().addr.String(), longLicenseType, 1)
	require.NoError(t, f.app.NetworkKeeper.NodeTypes.Set(ctx, longNodeType, networktypes.NodeType{Id: longNodeType, LicenseTypeId: longLicenseType}))
	require.NoError(t, f.app.NetworkKeeper.NodeTypeByLicenseType.Set(ctx, longLicenseType, longNodeType))
	f.nextBlock(t)

	activateMsg := &networktypes.MsgActivateNode{}
	deactivateMsg := &networktypes.MsgDeactivateNode{}
	statusMsg := &networktypes.MsgUpdateNodeStatus{}
	statusAllowance := allowanceOf(t, statusMsg)
	statusLimit := opts.BaseTxBytes + statusAllowance.MaxBytes

	var worst struct{ base, activate, deactivate, status, statusFilled cost }
	for _, kt := range keyTypes {
		// Typical form: key-sized operator and node addresses, the
		// fixture's node type. It gives the transaction's own cost.
		typical := newMeasureOperator(t, f, kt, kt.gen(t).addr, f.nodeType, "nodelabs.node.trust")
		typicalNode := func() sdk.AccAddress { return kt.gen(t).addr }
		msgs1, _ := typical.activations(1, typicalNode)
		one := f.deliver(t, typical.key, msgs1...)
		msgs10, _ := typical.activations(10, typicalNode)
		ten := f.deliver(t, typical.key, msgs10...)
		perMsg := cost{gas: (ten.gas - one.gas) / 9, bytes: (ten.bytes - one.bytes) / 9}
		base := one.less(perMsg)
		t.Logf("%s typical activation (20-byte addresses): 1 msg %d gas %d B; 10 msgs %d gas %d B; per msg %d gas %d B; tx's own cost %d gas %d B",
			kt.name, one.gas, one.bytes, ten.gas, ten.bytes, perMsg.gas, perMsg.bytes, base.gas, base.bytes)

		// Activations at the sized form: allowanceAddrLen-byte operator and
		// nodes, the longest node type id.
		op := newMeasureOperator(t, f, kt, sizedAddress(t, allowanceAddrLen), longNodeType, longLicenseType)
		sizedNode := func() sdk.AccAddress { return sizedAddress(t, allowanceAddrLen) }
		msgs1, _ = op.activations(1, sizedNode)
		first := f.deliver(t, op.key, msgs1...)
		msgs10, _ = op.activations(10, sizedNode)
		firstTen := f.deliver(t, op.key, msgs10...)

		restore := op.saturate(t, f)
		msgs1, satNodes := op.activations(1, sizedNode)
		satOne := f.deliver(t, op.key, msgs1...)
		msgs10, satTenNodes := op.activations(10, sizedNode)
		satTen := f.deliver(t, op.key, msgs10...)
		satNodes = append(satNodes, satTenNodes...)

		var activate cost
		for _, c := range []cost{first.less(base), firstTen.perMsg(base, 10), satOne.less(base), satTen.perMsg(base, 10), satTen.perMsg(satOne, 9)} {
			activate.atLeast(c)
		}
		t.Logf("%s activation (%d-byte operator and node, %d-byte node type): operator's first 1 msg %d gas %d B, then 10 msgs %d gas %d B; large fleet over its limit 1 msg %d gas %d B, 10 msgs %d gas %d B; per msg %d gas %d B",
			kt.name, allowanceAddrLen, longNodeTypeLen, first.gas, first.bytes, firstTen.gas, firstTen.bytes, satOne.gas, satOne.bytes, satTen.gas, satTen.bytes, activate.gas, activate.bytes)

		// Nodes for the status updates: key-sized (a node signs its own
		// updates), of the sized operator and node type. a is updated on its
		// activation day; b and c send their first update on a later day;
		// d and e update the day before that.
		var statusNodes []testAccount
		var statusMsgs []sdk.Msg
		for range 5 {
			n := kt.gen(t)
			statusNodes = append(statusNodes, n)
			statusMsgs = append(statusMsgs, &networktypes.MsgActivateNode{ActivationAddress: op.key.addr.String(), Operator: op.operator, NodeAddress: n.addr.String(), NodeType: op.nodeType})
		}
		f.deliver(t, op.key, statusMsgs...)
		na, nb, nc, nd, ne := statusNodes[0], statusNodes[1], statusNodes[2], statusNodes[3], statusNodes[4]

		// Deactivations, signed by the activation key, of nodes whose record
		// carries a status time, under the large fleet's tallies.
		uctx := f.uncachedCtx()
		for _, addr := range satNodes {
			node, err := f.app.NetworkKeeper.Nodes.Get(uctx, addr)
			require.NoError(t, err)
			node.LastStatusTime = f.time
			require.NoError(t, f.app.NetworkKeeper.Nodes.Set(uctx, addr, node))
		}
		f.nextBlock(t)
		deact := func(nodes ...string) cost {
			msgs := make([]sdk.Msg, len(nodes))
			for i, n := range nodes {
				msgs[i] = &networktypes.MsgDeactivateNode{Signer: op.key.addr.String(), NodeAddress: n}
			}
			return f.deliver(t, op.key, msgs...)
		}
		dFirst := deact(satNodes[0])
		dLater := deact(satNodes[1])
		dFive := deact(satNodes[2:7]...)
		var deactivate cost
		for _, c := range []cost{dFirst.less(base), dLater.less(base), dFive.perMsg(base, 5), dFive.perMsg(dLater, 4)} {
			deactivate.atLeast(c)
		}
		t.Logf("%s deactivation (%d-byte node, signed by its activation key): first of the day %d gas %d B; later %d gas %d B; 5 msgs %d gas %d B; per msg %d gas %d B",
			kt.name, allowanceAddrLen, dFirst.gas, dFirst.bytes, dLater.gas, dLater.bytes, dFive.gas, dFive.bytes, deactivate.gas, deactivate.bytes)

		// Status updates.
		empty := func(n testAccount) cost {
			return f.deliver(t, n, &networktypes.MsgUpdateNodeStatus{NodeAddress: n.addr.String()})
		}
		filled := func(n testAccount) cost {
			p, size := f.statusPayloadOfSize(t, n, n.addr.String(), statusAllowance.MaxBytes, statusLimit)
			c := f.deliver(t, n, &networktypes.MsgUpdateNodeStatus{NodeAddress: n.addr.String(), Payload: p})
			require.Equal(t, size, c.bytes)
			t.Logf("%s largest status update within %d B a message and %d B a tx: message %d B, tx %d B, %d of 7 fields, %d workloads",
				kt.name, statusAllowance.MaxBytes, statusLimit, feeexemptante.MsgSize(&networktypes.MsgUpdateNodeStatus{NodeAddress: n.addr.String(), Payload: p}), size, countFields(p), len(p.Workloads))
			// What the size allowance admits with no fee: the first four
			// payload fields, about four of the seven at their 512-byte
			// maximum, and no workloads.
			require.Equal(t, 4, countFields(p), kt.name)
			require.Empty(t, p.Workloads, kt.name)
			return c
		}
		sameDay := empty(na)
		empty(nd)
		empty(ne)
		f.toNextDay(t)
		f.nextBlock(t)
		firstEver := empty(nb)
		rolled := empty(nd)
		firstEverFilled := filled(nc)
		rolledFilled := filled(ne)
		restore()
		var status, statusFilled cost
		for _, c := range []cost{sameDay, firstEver, rolled} {
			status.atLeast(c.less(base))
		}
		for _, c := range []cost{firstEverFilled, rolledFilled} {
			statusFilled.atLeast(c.less(base))
		}
		t.Logf("%s status update (%d-byte operator): empty on the activation day %d gas %d B; empty, first tx ever on a later day %d gas %d B; empty, first of a later day after one the day before %d gas %d B; less the tx's own cost %d gas %d B",
			kt.name, allowanceAddrLen, sameDay.gas, sameDay.bytes, firstEver.gas, firstEver.bytes, rolled.gas, rolled.bytes, status.gas, status.bytes)
		t.Logf("%s largest status update within base tx bytes + size figure = %d B: first tx ever on a later day %d gas %d B; after one the day before %d gas %d B; less the tx's own cost %d gas",
			kt.name, statusLimit, firstEverFilled.gas, firstEverFilled.bytes, rolledFilled.gas, rolledFilled.bytes, statusFilled.gas)

		worst.base.atLeast(base)
		worst.activate.atLeast(activate)
		worst.deactivate.atLeast(deactivate)
		worst.status.atLeast(status)
		worst.statusFilled.atLeast(statusFilled)

		// Every measured transaction fits the limit its allowances give.
		for _, m := range []measured{
			{"1 typical activation", one, activateMsg, 1},
			{"10 typical activations", ten, activateMsg, 10},
			{"operator's first activation", first, activateMsg, 1},
			{"10 activations", firstTen, activateMsg, 10},
			{"1 activation, large fleet", satOne, activateMsg, 1},
			{"10 activations, large fleet", satTen, activateMsg, 10},
			{"first deactivation of the day", dFirst, deactivateMsg, 1},
			{"later deactivation", dLater, deactivateMsg, 1},
			{"5 deactivations", dFive, deactivateMsg, 5},
			{"status update on the activation day", sameDay, statusMsg, 1},
			{"status update, first tx ever on a later day", firstEver, statusMsg, 1},
			{"status update, counter rolled over", rolled, statusMsg, 1},
			{"largest status update, first tx ever on a later day", firstEverFilled, statusMsg, 1},
			{"largest status update, counter rolled over", rolledFilled, statusMsg, 1},
		} {
			a := allowanceOf(t, m.msg)
			gasLimit, bytesLimit := opts.BaseGas+m.n*a.MaxGas, opts.BaseTxBytes+m.n*a.MaxBytes
			require.LessOrEqual(t, m.c.gas, gasLimit, "%s %s gas", kt.name, m.name)
			require.LessOrEqual(t, m.c.bytes, bytesLimit, "%s %s bytes", kt.name, m.name)
			t.Logf("%s %s: %d of %d gas (%.0f%% spare), %d of %d B", kt.name, m.name, m.c.gas, gasLimit,
				100*float64(gasLimit-m.c.gas)/float64(m.c.gas), m.c.bytes, bytesLimit)
		}
		// Ten typical activations fit the app's ceilings.
		require.LessOrEqual(t, ten.gas, opts.MaxGas, "%s: ten activations must fit the gas ceiling", kt.name)
		require.LessOrEqual(t, ten.bytes, opts.MaxTxBytes, "%s: ten activations must fit the size ceiling", kt.name)
		t.Logf("%s ten activations against the gas ceiling %d: typical %d, %d-byte addresses %d, %d-byte addresses with a large fleet %d",
			kt.name, opts.MaxGas, ten.gas, allowanceAddrLen, firstTen.gas, allowanceAddrLen, satTen.gas)
	}

	// The recorded base costs are the measured ones, and the app's base
	// figures are the measurement plus headroom.
	require.Equal(t, feeexempt.MeasuredBaseGas, worst.base.gas, "feeexempt.MeasuredBaseGas")
	require.Equal(t, feeexempt.MeasuredBaseTxBytes, worst.base.bytes, "feeexempt.MeasuredBaseTxBytes")
	require.Equal(t, feeexempt.WithHeadroom(worst.base.gas, feeexempt.GasUnit), opts.BaseGas, "base gas")
	require.Equal(t, feeexempt.WithHeadroom(worst.base.bytes, feeexempt.BytesUnit), opts.BaseTxBytes, "base tx bytes")
	// The declared values are at least the measured costs.
	for _, m := range []struct {
		msg sdk.Msg
		c   cost
	}{{activateMsg, worst.activate}, {deactivateMsg, worst.deactivate}} {
		a := allowanceOf(t, m.msg)
		require.GreaterOrEqual(t, a.MaxGas, m.c.gas, "%s MaxGas", a.TypeURL)
		require.GreaterOrEqual(t, a.MaxBytes, m.c.bytes, "%s MaxBytes", a.TypeURL)
	}
	// The status update's size allowance is a choice (FE-10), not a
	// measurement. Its gas allowance must cover the empty update plus the
	// charge per byte of that size, and so the largest update that fits.
	require.GreaterOrEqual(t, statusAllowance.MaxGas, worst.status.gas+10*statusAllowance.MaxBytes, "%s MaxGas", statusAllowance.TypeURL)
	require.GreaterOrEqual(t, statusAllowance.MaxGas, worst.statusFilled.gas, "%s MaxGas", statusAllowance.TypeURL)

	// Every measured message, at its largest form, is within its type's
	// MaxBytes on its own (the message size limit), by its bytes as sent,
	// not only within the transaction's sum.
	for _, msg := range []sdk.Msg{activateMsg, deactivateMsg, statusMsg} {
		a := allowanceOf(t, msg)
		size, ok := f.msgSizes[a.TypeURL]
		require.True(t, ok, "%s was not measured", a.TypeURL)
		require.LessOrEqual(t, size, a.MaxBytes, "%s message size", a.TypeURL)
		t.Logf("%s largest measured message: %d of %d B", a.TypeURL, size, a.MaxBytes)
	}

	h := func(c cost) (uint64, uint64) {
		return feeexempt.WithHeadroom(c.gas, feeexempt.GasUnit), feeexempt.WithHeadroom(c.bytes, feeexempt.BytesUnit)
	}
	bg, bb := h(worst.base)
	ag, ab := h(worst.activate)
	dg, db := h(worst.deactivate)
	t.Logf("worst case over both key types: base %+v activate %+v deactivate %+v status (empty) %+v status (filled) %+v",
		worst.base, worst.activate, worst.deactivate, worst.status, worst.statusFilled)
	t.Logf("headroom rule gives: base %d gas %d B; activate %d gas %d B; deactivate %d gas %d B; status gas from the empty update %d + 10 x %d B = %d",
		bg, bb, ag, ab, dg, db, worst.status.gas, statusAllowance.MaxBytes,
		feeexempt.WithHeadroom(worst.status.gas+10*statusAllowance.MaxBytes, feeexempt.GasUnit))
}

// testTenActivationsFitCeiling: under the app's options, ten typical
// activations from an eth_secp256k1 key (the costlier one) go through in one
// zero-fee transaction declaring the gate's limit, which is the gas ceiling.
func testTenActivationsFitCeiling(t *testing.T, f *appFixture) {
	kt := keyTypes[1]
	op := newMeasureOperator(t, f, kt, kt.gen(t).addr, f.nodeType, "nodelabs.node.trust")
	msgs, _ := op.activations(10, func() sdk.AccAddress { return kt.gen(t).addr })
	limit := f.gasLimit(t, msgs...)
	require.Equal(t, FeeExemptMaxGas, limit, "ten activations are limited by the gas ceiling")
	res := f.nextBlock(t, f.signTx(t, op.key, limit, nil, msgs...))
	require.Zero(t, res[0].Code, res[0].Log)
	t.Logf("ten activations: declared %d, used %d gas", limit, res[0].GasUsed)
}

// testOverlongAddressNeedsFee: the allowances are sized for
// allowanceAddrLen-byte addresses, so an activation and a deactivation
// naming 255-byte addresses (the longest the SDK accepts) exceed their
// limits: sent with no fee they are rejected, sent with a fee they succeed.
func testOverlongAddressNeedsFee(t *testing.T, f *appFixture) {
	kt := keyTypes[0]
	op := newMeasureOperator(t, f, kt, sizedAddress(t, address.MaxAddrLen), f.nodeType, "nodelabs.node.trust")
	f.fund(t, op.key.addr)
	msgs, nodes := op.activations(1, func() sdk.AccAddress { return sizedAddress(t, address.MaxAddrLen) })
	deactivate := &networktypes.MsgDeactivateNode{Signer: op.key.addr.String(), NodeAddress: nodes[0]}

	for _, step := range []struct {
		name string
		msgs []sdk.Msg
	}{{"activation", msgs}, {"deactivation", []sdk.Msg{deactivate}}} {
		l := f.app.FeeExemptGate.LimitsFor(step.msgs)

		// Zero fee, declaring the limit: over the size limit.
		bz := f.signTx(t, op.key, l.Gas, nil, step.msgs...)
		require.Greater(t, uint64(len(bz)), l.Bytes, step.name)
		res := f.nextBlock(t, bz)
		require.Equal(t, sdkerrors.ErrTxTooLarge.ABCICode(), res[0].Code, "%s: %s", step.name, res[0].Log)

		// With a fee it goes through.
		const gas = 1_000_000
		res = f.nextBlock(t, f.signTx(t, op.key, gas, f.paidFee(gas), step.msgs...))
		require.Zero(t, res[0].Code, "%s: %s", step.name, res[0].Log)
		t.Logf("%s with 255-byte addresses: %d B against a zero-fee limit of %d B; paid, used %d gas against a zero-fee limit of %d",
			step.name, len(bz), l.Bytes, res[0].GasUsed, l.Gas)
	}
	n, found, err := f.app.NetworkKeeper.GetNode(f.queryCtx(), nodes[0])
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, networktypes.NodeDeactivated, n.Status)
}
