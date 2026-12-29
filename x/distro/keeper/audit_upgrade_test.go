package keeper_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The audit as the last step of an upgrade (Technical reference 13).

// runUpgrade runs an upgrade handler on ctx as an app's would: its
// migration, then the audit last; only if both pass is what it wrote kept.
func runUpgrade(ctx sdk.Context, k interface {
	UpgradeAudit(context.Context) error
}, migrate func(ctx sdk.Context)) error {
	cctx, write := ctx.CacheContext()
	migrate(cctx)
	if err := k.UpgradeAudit(cctx); err != nil {
		return err
	}
	write()
	return nil
}

// A migration that damages one record of each kind fails the upgrade: the
// error is ErrRecordMismatch, names the problem's code and the record, and
// nothing the migration wrote is kept. The chain the migrations run on is
// populatedChain's: CLOSED, part-pruned, FINALIZED, APPROVED, STALE,
// WAITING and VOTING dates, challenges of every status, votes, tallies and
// agents.
func TestUpgradeAuditRefusesDamage(t *testing.T) {
	p := populatedChain(t)
	gs, err := p.Keeper.ExportGenesis(p.Ctx)
	require.NoError(t, err)
	for _, c := range []struct {
		name, code, record string
		damage             func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context)
	}{
		{"distribution under another key", types.AuditRecordMismatch, "distribution network/20773 is stored under network/20772", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			d := getDist(t, f, "2026-11-15")
			d.Day++
			require.NoError(t, f.Keeper.Distributions.Set(ctx, collections.Join("network", day(t, "2026-11-15")), d))
		}},
		{"a lost claim chunk", types.AuditClaimChunksMismatch, "network 2026-11-15", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.ClaimChunks.Remove(ctx, collections.Join3("network", day(t, "2026-11-15"), uint64(0))))
		}},
		{"claims record removed", types.AuditClaimsRecordMissing, "network 2026-11-15", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.DistributionClaims.Remove(ctx, collections.Join("network", day(t, "2026-11-15"))))
		}},
		{"claims record on a voting date", types.AuditClaimsAlreadyRecorded, "staking", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.DistributionClaims.Set(ctx, collections.Join("staking", day(t, "2026-11-15")),
				types.NewDistributionClaims("staking", day(t, "2026-11-15"))))
		}},
		{"claims record count", types.AuditClaimChunksMismatch, "network 2026-11-15", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			key := collections.Join("network", day(t, "2026-11-15"))
			cl, err := f.Keeper.DistributionClaims.Get(ctx, key)
			require.NoError(t, err)
			cl.ClaimedRewardCount++
			require.NoError(t, f.Keeper.DistributionClaims.Set(ctx, key, cl))
		}},
		{"minted total", types.AuditMintedTotalMismatch, "minted_total", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			mt, err := f.Keeper.GetModuleTotals(ctx)
			require.NoError(t, err)
			mt.MintedTotal = mt.MintedTotal.SubRaw(1)
			require.NoError(t, f.Keeper.ModuleTotals.Set(ctx, mt))
		}},
		{"finalized total", types.AuditFinalizedTotalMismatch, "finalized_total", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			mt, err := f.Keeper.GetModuleTotals(ctx)
			require.NoError(t, err)
			mt.FinalizedTotal = mt.FinalizedTotal.AddRaw(1)
			require.NoError(t, f.Keeper.ModuleTotals.Set(ctx, mt))
		}},
		{"pruning record removed", types.AuditClaimChunksMismatch, "network 2026-11-14", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.DistributionPruning.Remove(ctx, collections.Join("network", day(t, "2026-11-14"))))
		}},
		{"pruning record finished too early", types.AuditPruningMismatch, "network 2026-11-14", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			key := collections.Join("network", day(t, "2026-11-14"))
			pr, err := f.Keeper.DistributionPruning.Get(ctx, key)
			require.NoError(t, err)
			pr.ClaimChunks.FinishedHeight = pr.ClaimChunks.StartedHeight
			require.NoError(t, f.Keeper.DistributionPruning.Set(ctx, key, pr))
		}},
		{"ClaimChunksToPrune entry of a FINALIZED date", types.AuditPruningMismatch, "network 2026-11-15", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.ClaimChunksToPrune.Set(ctx, collections.Join("network", day(t, "2026-11-15"))))
		}},
		{"round record removed", types.AuditRoundRecordMissing, "network 2026-11-15", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.DistributionRounds.Remove(ctx, collections.Join3("network", day(t, "2026-11-15"), uint32(1))))
		}},
		{"tally removed", types.AuditTallyMismatch, "network 2026-11-15", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.Tallies.Remove(ctx, collections.Join3("network", day(t, "2026-11-15"), uint32(1))))
		}},
		{"vote under another key", types.AuditRecordMismatch, "vote", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			var key collections.Quad[string, uint32, uint32, string]
			var v types.Vote
			require.NoError(t, f.Keeper.Votes.Walk(ctx, nil, func(k collections.Quad[string, uint32, uint32, string], vv types.Vote) (bool, error) {
				key, v = k, vv
				return true, nil
			}))
			v.Round++
			require.NoError(t, f.Keeper.Votes.Set(ctx, key, v))
		}},
		{"agent index entry", types.AuditAgentIndexMismatch, "", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.AgentsByOperator.Set(ctx, collections.Join(sample.AccAddress(), sample.AccAddress())))
		}},
		{"support of no challenge", types.AuditSupporterWithoutChallenge, "challenge 999", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			s := sample.AccAddress()
			require.NoError(t, f.Keeper.ChallengeSupporters.Set(ctx, collections.Join(uint64(999), s),
				types.ChallengeSupporter{ChallengeId: 999, Address: s}))
		}},
		{"type record", types.AuditRecordMismatch, "network", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			s, err := f.Keeper.DistributionTypes.Get(ctx, "network")
			require.NoError(t, err)
			s.LastFinalizedDay--
			require.NoError(t, f.Keeper.DistributionTypes.Set(ctx, "network", s))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := importGenesis(t, p.liveChain, gs)
			before, err := f.Keeper.ExportGenesis(f.Ctx)
			require.NoError(t, err)
			err = runUpgrade(f.Ctx, f.Keeper, func(ctx sdk.Context) { c.damage(t, f, ctx) })
			require.ErrorIs(t, err, types.ErrRecordMismatch)
			msg := err.Error()
			require.Contains(t, msg, c.code+": ", "the code")
			require.Contains(t, msg, c.record, "the record")
			after, err := f.Keeper.ExportGenesis(f.Ctx)
			require.NoError(t, err)
			require.Equal(t, before, after, "nothing written")
			require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
		})
	}
}

// An upgrade with nothing wrong passes, and its writes are kept; so does one
// on a chain with a distribution whose closing was blocked by
// claimed_total_mismatch, the one reason that is no fault in the state (its
// tree's rewards add up to less than its summary's total).
func TestUpgradeAuditPasses(t *testing.T) {
	t.Run("nothing wrong", func(t *testing.T) {
		p := populatedChain(t)
		require.NoError(t, runUpgrade(p.Ctx, p.Keeper, func(ctx sdk.Context) {
			require.NoError(t, p.Keeper.Snapshots.Set(ctx, day(t, "2026-11-30"), types.Snapshot{Day: day(t, "2026-11-30"), Height: 99}))
		}))
		has, err := p.Keeper.Snapshots.Has(p.Ctx, day(t, "2026-11-30"))
		require.NoError(t, err)
		require.True(t, has, "kept")
	})
	t.Run("closing blocked", func(t *testing.T) {
		r := sample.AccAddress()
		lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 4))
		editApprovedSummary(t, lc.Fixture, "network", "2026-11-14", func(s *types.DistributionSummary) { s.RewardTotal = math.NewInt(13) })
		mt, err := lc.Keeper.GetModuleTotals(lc.Ctx)
		require.NoError(t, err)
		mt.FinalizedTotal = mt.FinalizedTotal.AddRaw(1)
		require.NoError(t, lc.Keeper.ModuleTotals.Set(lc.Ctx, mt))
		ctx := lc.tx(t, "2026-11-22T10:00:00Z")
		_, err = lc.ms.Claim(ctx, tr.claim(r, 0, 1, 2))
		require.NoError(t, err)
		require.Len(t, eventsOf(ctx, types.EventTypeClosingBlocked), 1)
		require.Equal(t, types.StatusFinalized, lc.dist(t, "2026-11-14").Status)
		problems, err := lc.Keeper.Audit(lc.Ctx)
		require.NoError(t, err)
		require.Empty(t, problems)
		require.NoError(t, runUpgrade(lc.Ctx, lc.Keeper, func(sdk.Context) {}))
	})
}

// requireProblem checks that problems hold one with code whose detail is
// detail.
func requireProblem(t *testing.T, problems []types.AuditProblem, code, detail string) {
	t.Helper()
	for _, p := range problems {
		if p.Code == code && p.Detail == detail {
			return
		}
	}
	require.Failf(t, "problem not reported", "%s: %s\nreported: %v", code, detail, problems)
}

// The audit's claim checks, each through Audit itself on a chain whose Nov
// 14 is CLOSED (three rewards, all claimed) and whose later dates are not
// finalized: each damage, made on a cached copy, is reported with its code
// and a detail that names the distribution.
func TestAuditClaimChecks(t *testing.T) {
	r := sample.AccAddress()
	lc, tr := claimChain(t, "2026-11-14", "2026-11-14", fill(3, r, "network.node.lite", 5))
	_, err := lc.claim(t, "2026-11-22T10:00:00Z", tr.claim(r, 0, 1, 2))
	require.NoError(t, err)
	d14 := lc.dist(t, "2026-11-14")
	require.Equal(t, types.StatusClosed, d14.Status)
	require.Positive(t, d14.ClosedHeight)
	open := lc.dist(t, "2026-11-20")
	require.False(t, types.IsFinalized(open), open.Status.ShortName())
	problems, err := lc.Keeper.Audit(lc.Ctx)
	require.NoError(t, err)
	require.Empty(t, problems)
	key14 := collections.Join("network", d14.Day)
	for _, c := range []struct {
		name, code, detail string
		damage             func(t *testing.T, ctx sdk.Context)
	}{
		{"a claim chunk on a date not finalized", types.AuditClaimsAlreadyRecorded,
			"network 2026-11-20 is " + open.Status.ShortName() + ", but has a claim chunk", func(t *testing.T, ctx sdk.Context) {
				bits := make([]byte, types.ChunkBytes)
				bits[0] = 1
				require.NoError(t, lc.Keeper.ClaimChunks.Set(ctx, collections.Join3("network", open.Day, uint64(0)),
					types.ClaimChunk{DistributionType: "network", Day: open.Day, Bits: bits}))
			}},
		{"a claims record with no distribution", types.AuditClaimsAlreadyRecorded,
			"network 2027-06-01 has a claims record, but no distribution", func(t *testing.T, ctx sdk.Context) {
				d := day(t, "2027-06-01")
				require.NoError(t, lc.Keeper.DistributionClaims.Set(ctx, collections.Join("network", d), types.NewDistributionClaims("network", d)))
			}},
		{"CLOSED with closed_height 0", types.AuditRecordMismatch,
			"network 2026-11-14 is CLOSED with closed_height 0", func(t *testing.T, ctx sdk.Context) {
				d := d14
				d.ClosedHeight = 0
				require.NoError(t, lc.Keeper.Distributions.Set(ctx, key14, d))
			}},
		{"FINALIZED with closed_height", types.AuditRecordMismatch,
			fmt.Sprintf("network 2026-11-14 is FINALIZED with closed_height %d", d14.ClosedHeight), func(t *testing.T, ctx sdk.Context) {
				d := d14
				d.Status = types.StatusFinalized
				require.NoError(t, lc.Keeper.Distributions.Set(ctx, key14, d))
			}},
		{"CLOSED with claimed_reward_count below R", types.AuditClaimedCountMismatch,
			"network 2026-11-14 is CLOSED with claimed_reward_count 2 of its 3 rewards", func(t *testing.T, ctx sdk.Context) {
				cl := lc.claims(t, "2026-11-14")
				cl.ClaimedRewardCount = 2
				require.NoError(t, lc.Keeper.DistributionClaims.Set(ctx, key14, cl))
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, _ := lc.Ctx.CacheContext()
			c.damage(t, ctx)
			problems, err := lc.Keeper.Audit(ctx)
			require.NoError(t, err)
			requireProblem(t, problems, c.code, c.detail)
		})
	}
}
