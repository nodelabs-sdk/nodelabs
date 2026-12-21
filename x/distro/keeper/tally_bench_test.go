package keeper_test

import (
	"fmt"
	"testing"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The tally's cost (P-19), in memory: the store is the fixture's in-memory
// one and x/license, x/staking and x/network are the test stand-ins, so
// this measures the module's own work, not disk reads. The disk-backed
// figures are in the plan.
//
//	go test ./keeper -run '^$' -bench BenchmarkTally -benchtime 10x
//
// Each voter has an authorized voting agent with an active node, license weight, and delegations
// to bonded validators; all four groups are enabled. 90% vote one root.
// "one type" tallies network alone, "two types" network and staking in one
// block, sharing one read of each voter's weights; "all votes skipped" has
// every agent's node deactivated, so it is the validity check alone.

const benchValidators = 150

func benchTallyFixture(b *testing.B, voters, delegations int, both bool) *votingFixture {
	b.Helper()
	vf := newVotingFixture(b)
	vf.SetVoterGroups(func(g *types.VoterGroups) {
		g.Stakeholder = &types.VoterGroup{Enabled: true, Threshold: keepertest.TestThreshold}
		g.Trusted = &types.VoterGroup{Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.6")}
	})
	vf.ms = newMsgServer(vf.Fixture)
	p, err := vf.Keeper.Params.Get(vf.Ctx)
	if err != nil {
		b.Fatal(err)
	}
	p.Voting.Agents.MaxVotesPerRound = 1000
	// The first benchValidators voters are the bonded validators.
	vs := make([]voter, voters)
	vals := make([]sdk.AccAddress, 0, benchValidators)
	for i := range vs {
		if i%500 == 0 {
			// IAVL's unsaved additions grow costly; commit as a chain would.
			vf.Store.Commit()
		}
		vs[i] = vf.newVoter(b)
		if i < benchValidators {
			acc := sdk.MustAccAddressFromBech32(vs[i].operator)
			vf.Staking.SetValidator(acc, math.NewInt(1_000_000_000), math.LegacyNewDec(1_000_000_000), 1000, true)
			vals = append(vals, acc)
		}
	}
	for i, v := range vs {
		if i%500 == 0 {
			vf.Store.Commit()
		}
		vf.License.Set(v.operator, uint64(1+i%20))
		acc := sdk.MustAccAddressFromBech32(v.operator)
		for j := 0; j < delegations; j++ {
			vf.Staking.Delegate(acc, vals[(i*delegations+j)%len(vals)], math.LegacyNewDec(int64(1000+j)))
		}
		if i < 100 {
			if err := vf.Keeper.TrustedMembers.Set(vf.Ctx, v.operator); err != nil {
				b.Fatal(err)
			}
		}
		label := "A"
		if i%10 == 9 {
			label = fmt.Sprintf("B%d", i%7)
		}
		if _, err := vf.ms.Vote(vf.Ctx, v.vote(label)); err != nil {
			b.Fatal(err)
		}
		if both {
			m := votetest.Seal(votetest.New(v.agent, "staking", voteDate, 1, 1, voteSnapshot, label,
				votetest.Total("staking.standard", 100), votetest.Total("staking.extended", 100)), voteChain, 3)
			if _, err := vf.ms.Vote(vf.Ctx, m); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := vf.Keeper.Params.Set(vf.Ctx, p); err != nil {
		b.Fatal(err)
	}
	if !both {
		s, err := vf.Keeper.DistributionTypeStates.Get(vf.Ctx, "staking")
		if err != nil {
			b.Fatal(err)
		}
		s.Pause = &types.DistributionTypePause{FromDay: day(b, voteDate), UpdatedHeight: 1, UpdatedTime: at(b, "2026-11-15T00:00:00Z"), UpdatedBy: sample.AccAddress()}
		if err := vf.Keeper.DistributionTypeStates.Set(vf.Ctx, "staking", s); err != nil {
			b.Fatal(err)
		}
	}
	vf.Store.Commit()
	// Open the later dates first, so the measured block only tallies.
	vf.Ctx = block(b, vf.Fixture, 9_451_840, at(b, "2026-11-17T23:59:57Z"))
	return vf
}

func benchTally(b *testing.B, vf *votingFixture, voters int, wantApproved bool) {
	b.Helper()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx, _ := vf.Ctx.CacheContext()
		ctx = ctx.WithBlockHeight(9_451_841).WithBlockTime(at(b, firstTally)).WithEventManager(sdk.NewEventManager())
		if err := vf.Keeper.BeginBlock(ctx); err != nil {
			b.Fatal(err)
		}
		if i == 0 {
			b.StopTimer()
			r, err := vf.Keeper.TallyRecords.Get(ctx, collections.Join3("network", day(b, voteDate), uint32(1)))
			if err != nil {
				b.Fatal(err)
			}
			if r.Approved != wantApproved {
				b.Fatalf("approved %v, want %v", r.Approved, wantApproved)
			}
			b.StartTimer()
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(voters), "ns/voter")
}

func BenchmarkTally(b *testing.B) {
	for _, voters := range []int{1_000, 10_000} {
		const delegations = 5
		b.Run(fmt.Sprintf("one type/%d voters x %d delegations", voters, delegations), func(b *testing.B) {
			benchTally(b, benchTallyFixture(b, voters, delegations, false), voters, true)
		})
		b.Run(fmt.Sprintf("two types/%d voters x %d delegations", voters, delegations), func(b *testing.B) {
			benchTally(b, benchTallyFixture(b, voters, delegations, true), voters, true)
		})
		b.Run(fmt.Sprintf("all votes skipped/%d voters", voters), func(b *testing.B) {
			vf := benchTallyFixture(b, voters, delegations, false)
			for node := range vf.Network.Nodes {
				vf.Network.Deactivate(sdk.MustAccAddressFromBech32(node))
			}
			benchTally(b, vf, voters, false)
		})
	}
}
