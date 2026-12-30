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
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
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
	for _, c := range auditDamages() {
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

// auditDamage is a damage to one record of populatedChain's state, the
// code of the problem the audit reports for it, and a part of its detail.
type auditDamage struct {
	name, code, record string
	damage             func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context)
}

// auditDamages are the damages TestUpgradeAuditRefusesDamage makes, one at a
// time.
func auditDamages() []auditDamage {
	return []auditDamage{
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
		{"candidate root under another key", types.AuditRecordMismatch, "candidate root network/2026-11-15/1/", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			var key collections.Quad[string, uint32, uint32, []byte]
			var r types.CandidateRoot
			require.NoError(t, f.Keeper.CandidateRoots.Walk(ctx, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, []byte]("network", day(t, "2026-11-15")),
				func(k collections.Quad[string, uint32, uint32, []byte], v types.CandidateRoot) (bool, error) {
					key, r = k, v
					return true, nil
				}))
			require.NotEmpty(t, r.Root)
			r.Round++
			require.NoError(t, f.Keeper.CandidateRoots.Set(ctx, key, r))
		}},
		{"vote counter under another key", types.AuditRecordMismatch, "vote counter of", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			var key collections.Quad[string, uint32, uint32, string]
			var c types.VoteCounter
			require.NoError(t, f.Keeper.VoteCounters.Walk(ctx, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, string]("network", day(t, "2026-11-15")),
				func(k collections.Quad[string, uint32, uint32, string], v types.VoteCounter) (bool, error) {
					key, c = k, v
					return true, nil
				}))
			require.NotEmpty(t, c.Agent)
			c.Round++
			require.NoError(t, f.Keeper.VoteCounters.Set(ctx, key, c))
		}},
		// Module audit only, as are the two after it: there is no
		// distribution on the date to ask DistributionAudit about.
		{"approved round with no distribution and no tally", types.AuditTallyMismatch, "approved round 1 of network 2026-12-20 has no tally", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			d := day(t, "2026-12-20")
			require.NoError(t, f.Keeper.DistributionRounds.Set(ctx, collections.Join3("network", d, uint32(1)), types.DistributionRound{
				DistributionType: "network", Day: d, Round: 1, ApprovedRoot: votetest.Word("orphan"), ApprovedHeight: 5,
				ApprovedTime: types.TimeRef(at(t, "2026-11-20T00:00:00Z")),
			}))
		}},
		{"round with no distribution under another key", types.AuditRecordMismatch, "round record of network/20808 round 1 is stored under network/20807 round 1", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			d := day(t, "2026-12-20")
			require.NoError(t, f.Keeper.DistributionRounds.Set(ctx, collections.Join3("network", d, uint32(1)),
				types.DistributionRound{DistributionType: "network", Day: d + 1, Round: 1}))
		}},
		{"vote with no distribution under another key", types.AuditRecordMismatch, "is stored under network/2026-12-20", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			var v types.Vote
			require.NoError(t, f.Keeper.Votes.Walk(ctx, nil, func(_ collections.Quad[string, uint32, uint32, string], vv types.Vote) (bool, error) {
				v = vv
				return true, nil
			}))
			d := day(t, "2026-12-20")
			v.DistributionType, v.Day, v.Round = "network", d, 2
			require.NoError(t, f.Keeper.Votes.Set(ctx, collections.Join4("network", d, uint32(1), v.Operator), v))
		}},
		{"challenge index entry with no challenge", types.AuditRecordMismatch, "the challenge index entry network 2026-11-15/999 has no matching challenge", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.ChallengesByDistribution.Set(ctx, collections.Join3("network", day(t, "2026-11-15"), uint64(999))))
		}},
		{"open_challenge_count too high", types.AuditOpenChallengeMismatch, "network 2026-11-15 has open_challenge_count 1, and 0 challenges OPEN or UNDER_REVIEW", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			d := getDist(t, f, "2026-11-15")
			d.OpenChallengeCount = 1
			require.NoError(t, f.Keeper.Distributions.Set(ctx, collections.Join("network", d.Day), d))
		}},
		{"open_challenge_count too low", types.AuditOpenChallengeMismatch, "network 2026-11-17 has open_challenge_count 1, and 2 challenges OPEN or UNDER_REVIEW", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			d := getDist(t, f, "2026-11-17")
			require.Equal(t, uint64(2), d.OpenChallengeCount)
			d.OpenChallengeCount = 1
			require.NoError(t, f.Keeper.Distributions.Set(ctx, collections.Join("network", d.Day), d))
		}},
		{"challenge OPEN on a FINALIZED date", types.AuditChallengeStillOpen, "challenge 998 on network 2026-11-15 is OPEN, but the date is FINALIZED", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			moveChallenge(t, f, ctx, types.ChallengeOpen, "2026-11-15", 998)
		}},
		// The challenge is named by the id it is stored and indexed under,
		// not by its own id field.
		{"challenge OPEN on a FINALIZED date, with another id", types.AuditChallengeStillOpen, "challenge 997 on network 2026-11-15 is OPEN, but the date is FINALIZED", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			moveChallenge(t, f, ctx, types.ChallengeOpen, "2026-11-15", 997)
			c, err := f.Keeper.Challenges.Get(ctx, 997)
			require.NoError(t, err)
			c.Id = 998
			require.NoError(t, f.Keeper.Challenges.Set(ctx, 997, c))
		}},
		{"challenge UNDER_REVIEW on a CLOSED date", types.AuditChallengeStillOpen, "challenge 998 on network 2026-11-14 is UNDER_REVIEW, but the date is CLOSED", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			moveChallenge(t, f, ctx, types.ChallengeUnderReview, "2026-11-14", 998)
		}},
		{"CLOSED with claim chunks left, not in ClaimChunksToPrune", types.AuditPruningMismatch, "network 2026-11-14 is CLOSED with claim chunks left, but is not in ClaimChunksToPrune", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			key := collections.Join("network", day(t, "2026-11-14"))
			has, err := f.Keeper.ClaimChunksToPrune.Has(ctx, key)
			require.NoError(t, err)
			require.True(t, has)
			require.NoError(t, f.Keeper.ClaimChunksToPrune.Remove(ctx, key))
		}},
		{"claims record under another key, on a STALE date", types.AuditRecordMismatch, "the claims record under network 2026-11-17 does not match its key", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			require.NoError(t, f.Keeper.DistributionClaims.Set(ctx, collections.Join("network", day(t, "2026-11-17")),
				types.NewDistributionClaims("network", day(t, "2026-11-18"))))
		}},
		{"claims record under another key, of a distribution under another key", types.AuditRecordMismatch, "the claims record under network 2026-11-15 does not match its key", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			key := collections.Join("network", day(t, "2026-11-15"))
			d := getDist(t, f, "2026-11-15")
			d.Day++
			require.NoError(t, f.Keeper.Distributions.Set(ctx, key, d))
			c, err := f.Keeper.DistributionClaims.Get(ctx, key)
			require.NoError(t, err)
			c.Day++
			require.NoError(t, f.Keeper.DistributionClaims.Set(ctx, key, c))
		}},
		{"type record", types.AuditRecordMismatch, "network", func(t *testing.T, f *keepertest.Fixture, ctx sdk.Context) {
			s, err := f.Keeper.DistributionTypes.Get(ctx, "network")
			require.NoError(t, err)
			s.LastFinalizedDay--
			require.NoError(t, f.Keeper.DistributionTypes.Set(ctx, "network", s))
		}},
	}
}

// moveChallenge stores a copy of one of the chain's challenges as id, on
// network's date, in round 1, with the status given, and indexes it under
// the date. The date's open_challenge_count is not changed.
func moveChallenge(t *testing.T, f *keepertest.Fixture, ctx sdk.Context, status types.ChallengeStatus, date string, id uint64) {
	t.Helper()
	var c types.Challenge
	require.NoError(t, f.Keeper.Challenges.Walk(ctx, nil, func(_ uint64, v types.Challenge) (bool, error) {
		c = v
		return true, nil
	}))
	d := day(t, date)
	c.Id, c.DistributionType, c.Day, c.Round, c.Status = id, "network", d, 1, status
	require.NoError(t, f.Keeper.Challenges.Set(ctx, id, c))
	require.NoError(t, f.Keeper.ChallengesByDistribution.Set(ctx, collections.Join3("network", d, id)))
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
