package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	feeexemptante "github.com/nodelabs-sdk/nodelabs/feeexempt/ante"
	distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
	networktypes "github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// The costliest zero-fee claim, which the fee-exempt figures of MsgClaim
// are measured at (D-203). This app does not make claims fee-exempt; a
// network that does uses these figures, and a network whose claim check
// reads more than none, or whose trees are deeper or whose dates are paid
// differently, measures its own.
//
// A self-claim's cost grows with its items, so its figures fix how many
// rewards a zero-fee claim can carry. Each item is made as costly as this
// app allows:
//   - each in a date of its own, so the claim reads a distribution
//     record, a type state, a claims record and a claim chunk per item,
//     and writes the claims record and the chunk;
//   - each with the longest proof this app accepts, 32 aunts
//     (limits.max_proof_depth 32), from a tree of 2^32 leaves;
//   - an amount of 1,000 tokens (22 digits).
//
// The claimer is a 20-byte key of each type the ante chain accepts, each
// measured as its first transaction (which sets its public key) and as a
// later one. selfClaimMeasureItems is the most items for which the
// headroom rule's figures of the costliest of the four still fit the
// app's zero-fee ceilings, FeeExemptMaxGas and FeeExemptMaxTxBytes, next
// to the base figures: with one item more, they do not.

// selfClaimMeasureDates is how many network dates the measurement votes:
// enough for twice the items plus one.
const selfClaimMeasureDates = 41

// selfClaimMeasureItems is the most items a zero-fee claim carries within
// the published figures (see above).
const selfClaimMeasureItems = 12

// liftedSelfClaimGate is a gate with the limits lifted that lists the
// vote, the voting-agent messages and MsgClaim with no limit of their own,
// so a claim of any size can be measured as a zero-fee transaction.
func (f *appFixture) liftedSelfClaimGate(t *testing.T) func() {
	t.Helper()
	saved := *f.app.FeeExemptGate
	msgs := distrotypes.FeeExemptMessages(distrotypes.FeeExemptionsConfig{SelfClaims: true, VotingAgentMessages: true})
	for i := range msgs {
		msgs[i].MaxGas, msgs[i].MaxBytes = 50_000_000, 5_000_000
	}
	lifted, err := feeexemptante.NewGate(
		feeexemptante.Options{BaseGas: 100_000_000, BaseTxBytes: 10_000_000},
		feeexemptante.Registration{Messages: networktypes.FeeExemptMessages(), Admission: f.app.NetworkKeeper},
		feeexemptante.Registration{Messages: msgs, Admission: f.app.DistroKeeper},
	)
	require.NoError(t, err)
	*f.app.FeeExemptGate = *lifted
	return func() { *f.app.FeeExemptGate = saved }
}

// TestDistroSelfClaimMeasure is the recorded measurement behind the
// fee-exempt figures of MsgClaim (see above). It votes and finalizes
// selfClaimMeasureDates dates, each paying the four claimers one reward;
// finds, by simulation under a lifted gate, the most items whose
// headroom-rule figures fit the ceilings for all four claimers; delivers
// that claim for each; and asserts that the recorded figures are the
// costliest measured, the published ones the headroom rule's values for
// them, and that one item more does not fit. Then, under the app's gate
// with self-claims on, a claim of that many items from a claimer is a
// valid zero-fee transaction declaring its limit.
func TestDistroSelfClaimMeasure(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	useSelfClaims(t)
	f := newVotingAppFixture(t)
	voter := f.newVoter(t, keyTypes[0], 100)
	f.makeValidator(t, voter.operator.addr, 100)

	type scenario struct {
		name    string
		claimer testAccount
		slot    int
		later   bool
	}
	var scenarios []scenario
	var recipients []sdk.AccAddress
	for _, kt := range keyTypes {
		for _, later := range []bool{false, true} {
			name := kt.name + " first transaction"
			if later {
				name = kt.name + " later transaction"
			}
			c := f.newClaimer(t, kt)
			scenarios = append(scenarios, scenario{name: name, claimer: c, slot: len(recipients), later: later})
			recipients = append(recipients, c.addr)
		}
	}
	require.Len(t, recipients, ownTreeSlots)
	trees := f.voteOwnDates(t, voter, recipients, selfClaimMeasureDates, math.NewIntWithDecimal(1000, 18))
	setup := trees[len(trees)-1]

	claim := func(s scenario, from, n int) *distrotypes.MsgClaim {
		m := &distrotypes.MsgClaim{Claimer: s.claimer.addr.String()}
		for _, tr := range trees[from : from+n] {
			m.Items = append(m.Items, tr.item(s.slot))
		}
		return m
	}

	appOpts := f.app.FeeExemptGate.Options()
	restore := f.liftedSelfClaimGate(t)
	// A later claimer's first transaction claims its reward of the last
	// date, which sets its public key.
	for _, s := range scenarios {
		if s.later {
			res := f.nextBlock(t, f.signTx(t, s.claimer, 5_000_000, nil, claimOf(s.claimer.addr, setup.item(s.slot))))[0]
			require.Zero(t, res.Code, res.Log)
		}
	}

	base := cost{gas: feeexempt.MeasuredBaseGas, bytes: feeexempt.MeasuredBaseTxBytes}
	fits := func(c cost) bool {
		b := beyondBase(c, base)
		return appOpts.BaseGas+feeexempt.WithHeadroom(b.gas, feeexempt.GasUnit) <= FeeExemptMaxGas &&
			appOpts.BaseTxBytes+feeexempt.WithHeadroom(b.bytes, feeexempt.BytesUnit) <= FeeExemptMaxTxBytes
	}
	simulate := func(s scenario, n int) cost {
		bz := f.signTx(t, s.claimer, 5_000_000, nil, claim(s, 0, n))
		gi, _, err := f.app.Simulate(bz)
		require.NoError(t, err, "%s, %d items", s.name, n)
		return cost{gas: gi.GasUsed, bytes: uint64(len(bz))}
	}
	// The most items that fit for every claimer, by simulation.
	most := 0
	for n := 1; n < selfClaimMeasureDates; n++ {
		ok := true
		for _, s := range scenarios {
			if !fits(simulate(s, n)) {
				ok = false
				break
			}
		}
		if !ok {
			break
		}
		most = n
	}
	require.Positive(t, most)
	require.LessOrEqual(t, 2*most+1, selfClaimMeasureDates, "too few dates for the check below")
	var worstNext cost
	for _, s := range scenarios {
		worstNext.atLeast(simulate(s, most+1))
	}
	t.Logf("most items that fit: %d; with %d, the costliest simulated is %d gas %d B", most, most+1, worstNext.gas, worstNext.bytes)

	// Deliver that claim for each claimer.
	f.msgSizes = map[string]uint64{}
	var worst cost
	for _, s := range scenarios {
		c := f.deliver(t, s.claimer, claim(s, 0, most))
		t.Logf("%s, %d items: %d gas %d B", s.name, most, c.gas, c.bytes)
		worst.atLeast(beyondBase(c, base))
	}
	claimURL := sdk.MsgTypeURL(&distrotypes.MsgClaim{})
	sent := f.msgSizes[claimURL]
	f.msgSizes = nil
	restore()

	published := distrotypes.SelfClaimFeeExemptMessages()
	require.Len(t, published, 1)
	p := published[0]
	t.Logf("costliest self-claim of %d items less the measured base (%d gas, %d B): %d gas %d B; message as sent %d B; headroom rule gives %d gas %d B; published %d gas %d B",
		most, base.gas, base.bytes, worst.gas, worst.bytes, sent,
		feeexempt.WithHeadroom(worst.gas, feeexempt.GasUnit), feeexempt.WithHeadroom(worst.bytes, feeexempt.BytesUnit), p.MaxGas, p.MaxBytes)
	require.Equal(t, selfClaimMeasureItems, most, "items that fit")
	require.Equal(t, worst.gas, distrotypes.MeasuredSelfClaimGas, "measured gas")
	require.Equal(t, worst.bytes, distrotypes.MeasuredSelfClaimBytes, "measured bytes")
	require.Equal(t, feeexempt.WithHeadroom(worst.gas, feeexempt.GasUnit), p.MaxGas)
	require.Equal(t, feeexempt.WithHeadroom(worst.bytes, feeexempt.BytesUnit), p.MaxBytes)
	require.LessOrEqual(t, sent, p.MaxBytes)
	require.Equal(t, uint64(1), p.MaxPerTx)
	require.LessOrEqual(t, appOpts.BaseGas+p.MaxGas, uint64(FeeExemptMaxGas))
	require.LessOrEqual(t, appOpts.BaseTxBytes+p.MaxBytes, uint64(FeeExemptMaxTxBytes))
	require.False(t, fits(worstNext), "one item more does not fit")

	// Under the app's gate, with self-claims on, the costliest claim of
	// that many items from each later claimer is a valid zero-fee
	// transaction declaring its limit.
	require.True(t, f.app.FeeExemptGate.IsFeeExempt(claimURL))
	for _, s := range scenarios {
		if !s.later {
			continue
		}
		m := claim(s, most, most)
		limit := f.app.FeeExemptGate.LimitsFor([]sdk.Msg{m})
		require.Equal(t, min(appOpts.BaseGas+p.MaxGas, uint64(FeeExemptMaxGas)), limit.Gas)
		bz := f.signTx(t, s.claimer, limit.Gas, nil, m)
		require.LessOrEqual(t, uint64(len(bz)), limit.Bytes)
		res := f.nextBlock(t, bz)[0]
		require.Zero(t, res.Code, "%s: %s", s.name, res.Log)
		t.Logf("%s zero-fee, %d items: declared %d, used %d gas, %d of %d B", s.name, most, limit.Gas, res.GasUsed, len(bz), limit.Bytes)
	}
}
