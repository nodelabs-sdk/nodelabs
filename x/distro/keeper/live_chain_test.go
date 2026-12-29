package keeper_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/votetest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// liveChain is a chain whose network dates are approved by real tallies:
// after each block, every voter votes on every VOTING network date it has
// not voted on in the date's current round, all for the same root per
// date. Its state is therefore always valid genesis. The owner holds every
// network action, and the challenger 100,000 stake.
type liveChain struct {
	*keepertest.Fixture
	ms         types.MsgServer
	height     int64
	voters     []voter
	voted      map[string]bool
	owner      string
	challenger string
	// noVotes stops the voters, so dates stay VOTING.
	noVotes bool
	// rootSuffix, when set, is added to the root voted in rounds after the
	// first, so a reopened date is approved with a different root.
	rootSuffix string
	// trees, by network date, are real rewards trees: a date with one is
	// voted with its root, count and totals, so its leaves can be claimed.
	trees map[string]*rewardTree
	// otherTrees are real rewards trees of dates of types other than
	// network: each such date is voted with its tree's root once it is
	// VOTING, and no other date of those types is voted.
	otherTrees []*rewardTree
	// totals, when set, gives the reward-type totals the voters state for a
	// network date without a tree; otherwise network.node.trust 700 and
	// network.node.lite 300.
	totals func(date string) []types.RewardTypeAmount
	// format, when set, is the SDK Tree Format version the voters' summaries
	// state; otherwise version 1.
	format uint32
	// algorithm, when set, gives the algorithm the voters state for a
	// network date without a tree; otherwise algorithm 1.
	algorithm func(date string) uint32
	// summaryLeaves, when above 0, is the summary leaf count the voters'
	// summaries state for a network date without a tree; otherwise 4.
	summaryLeaves int
	// rewardCount, when above 0, is the reward_count the voters' summaries
	// state for a network date without a tree; otherwise one reward per
	// reward type.
	rewardCount uint64
}

// formatVersion is the SDK Tree Format version the voters state.
func (lc *liveChain) formatVersion() uint32 {
	if lc.format != 0 {
		return lc.format
	}
	return 1
}

// newLiveChain starts the types on start, with voters each holding 1,000
// license units and 1,000 validator power, authorized at start's midnight.
func newLiveChain(t *testing.T, start string, voters int) *liveChain {
	t.Helper()
	return newLiveChainWith(t, start, voters, lifecycleTypes(t, start))
}

// newLiveChainWith is newLiveChain with the given types, starting on start.
func newLiveChainWith(t *testing.T, start string, voters int, ts []keepertest.Type) *liveChain {
	t.Helper()
	f := lifecycleFromTypes(t, ts)
	f.Ctx = f.Ctx.WithChainID(voteChain)
	lc := &liveChain{Fixture: f, ms: newMsgServer(f), height: 100, voted: map[string]bool{}, trees: map[string]*rewardTree{},
		owner: sample.AccAddress(), challenger: sample.AccAddress()}
	ctx := f.Ctx.WithBlockHeight(1).WithBlockTime(types.StartOfDay(day(t, start)))
	for i := 0; i < voters; i++ {
		operator, agent := sample.AccAddress(), sample.AccAddress()
		f.Network.Activate(sdk.MustAccAddressFromBech32(agent), sdk.MustAccAddressFromBech32(operator))
		_, err := lc.ms.AuthorizeVotingAgent(ctx, &types.MsgAuthorizeVotingAgent{Operator: operator, Agent: agent})
		require.NoError(t, err)
		f.License.Set(operator, 1000)
		f.Staking.SetValidator(sdk.MustAccAddressFromBech32(operator), math.NewInt(1000), math.LegacyNewDec(1000), 1000, true)
		lc.voters = append(lc.voters, voter{operator: operator, agent: agent})
	}
	var entries []accesstypes.ActionScopes
	for _, a := range types.ValidActions {
		entries = append(entries, accesstypes.ActionScopes{Action: a})
	}
	require.NoError(t, f.Keeper.Grants.GrantTo(f.Ctx, lc.owner, entries))
	f.Bank.Fund(lc.challenger, stake(100_000))
	return lc
}

// setConfig rebuilds the keeper with the config changed.
func (lc *liveChain) setConfig(change func(c *types.Config)) {
	c := lc.Config
	change(&c)
	lc.SetConfig(c)
	lc.ms = newMsgServer(lc.Fixture)
}

// blockAt runs the start of the next block at when, then the voters'
// votes in it. The returned context holds the block's events.
func (lc *liveChain) blockAt(t testing.TB, when time.Time) sdk.Context {
	t.Helper()
	lc.height++
	ctx := block(t, lc.Fixture, lc.height, when)
	lc.Ctx = ctx
	if !lc.noVotes {
		lc.vote(t, ctx)
	}
	return ctx
}

func (lc *liveChain) blockAtString(t testing.TB, when string) sdk.Context {
	t.Helper()
	return lc.blockAt(t, at(t, when))
}

// run runs blocks every step from from (inclusive) to to (exclusive), and
// calls each with every block's context.
func (lc *liveChain) run(t testing.TB, from, to time.Time, step time.Duration, each func(ctx sdk.Context)) {
	t.Helper()
	for now := from; now.Before(to); now = now.Add(step) {
		ctx := lc.blockAt(t, now)
		if each != nil {
			each(ctx)
		}
	}
}

// tx is a context for messages in a new block at when, with no BeginBlock.
func (lc *liveChain) tx(t testing.TB, when string) sdk.Context {
	t.Helper()
	lc.height++
	ctx := lc.Ctx.WithBlockHeight(lc.height).WithBlockTime(at(t, when)).WithEventManager(sdk.NewEventManager())
	lc.Ctx = ctx
	return ctx
}

// vote has every voter vote on every VOTING network date in its current
// round, once.
func (lc *liveChain) vote(t testing.TB, ctx sdk.Context) {
	t.Helper()
	var due []types.Distribution
	require.NoError(t, lc.Keeper.Distributions.Walk(ctx, collections.NewPrefixedPairRange[string, uint32]("network"),
		func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
			if d.Status == types.StatusVoting {
				due = append(due, d)
			}
			return false, nil
		}))
	for _, d := range due {
		date := types.DateFromDay(d.Day)
		for _, v := range lc.voters {
			key := fmt.Sprintf("%s/%d/%s", date, d.Round, v.operator)
			if lc.voted[key] {
				continue
			}
			s, err := lc.Keeper.Snapshots.Get(ctx, d.Day)
			require.NoError(t, err)
			var m *types.MsgVote
			if tr := lc.trees[date]; tr != nil {
				m = tr.voteIn(v.agent, d.Round, s.Height, lc.formatVersion())
			} else {
				totals := []types.RewardTypeAmount{votetest.Total("network.node.trust", 700), votetest.Total("network.node.lite", 300)}
				if lc.totals != nil {
					totals = lc.totals(date)
				}
				algorithm := uint32(1)
				if lc.algorithm != nil {
					algorithm = lc.algorithm(date)
				}
				m = votetest.New(v.agent, "network", date, d.Round, algorithm, s.Height, lc.rootOf(date, d.Round), totals...)
				m.Summary.TreeFormat = lc.formatVersion()
				if lc.rewardCount > 0 {
					m.Summary.RewardCount = lc.rewardCount
				}
				further := 3
				if lc.summaryLeaves > 0 {
					further = lc.summaryLeaves - 1
				}
				m = votetest.Seal(m, voteChain, further)
			}
			_, err = lc.ms.Vote(ctx, m)
			require.NoError(t, err, key)
			lc.voted[key] = true
		}
	}
	for _, tr := range lc.otherTrees {
		d, err := lc.Keeper.Distributions.Get(ctx, collections.Join(tr.typ, day(t, tr.date)))
		if err != nil || d.Status != types.StatusVoting {
			continue
		}
		s, err := lc.Keeper.Snapshots.Get(ctx, d.Day)
		require.NoError(t, err)
		for _, v := range lc.voters {
			key := fmt.Sprintf("%s/%s/%d/%s", tr.typ, tr.date, d.Round, v.operator)
			if lc.voted[key] {
				continue
			}
			_, err = lc.ms.Vote(ctx, tr.voteIn(v.agent, d.Round, s.Height, lc.formatVersion()))
			require.NoError(t, err, key)
			lc.voted[key] = true
		}
	}
}

// rootOf is the root the voters vote for date in round.
func (lc *liveChain) rootOf(date string, round uint32) string {
	if round > 1 && lc.rootSuffix != "" {
		return "root/" + date + lc.rootSuffix
	}
	return "root/" + date
}

// file files a challenge by the challenger on a network date.
func (lc *liveChain) file(t testing.TB, ctx sdk.Context, date string) uint64 {
	t.Helper()
	res, err := lc.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: lc.challenger, DistributionType: "network", Date: date, Summary: "the current release credits held Nano licenses wrongly", Evidence: &types.EvidenceInput{Summary: "the current release credits held Nano licenses wrongly", Uri: "ipfs://" + cidV1}})
	require.NoError(t, err)
	return res.ChallengeId
}

// uphold reviews and upholds a challenge in one transaction.
func (lc *liveChain) uphold(t testing.TB, ctx sdk.Context, id uint64) {
	t.Helper()
	_, err := lc.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: lc.owner, ChallengeId: id})
	require.NoError(t, err)
	_, err = lc.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: lc.owner, ChallengeId: id, ResolutionSummary: "the fault is confirmed"})
	require.NoError(t, err)
}

func (lc *liveChain) reset(ctx sdk.Context, date string) error {
	_, err := lc.ms.ResetDistribution(ctx, &types.MsgResetDistribution{Signer: lc.owner, DistributionType: "network", Date: date})
	return err
}

func (lc *liveChain) dist(t testing.TB, date string) types.Distribution {
	t.Helper()
	return distributionOf(t, lc.Fixture, "network", date)
}

func (lc *liveChain) round(t testing.TB, date string, round uint32) types.DistributionRound {
	t.Helper()
	return roundOf(t, lc.Fixture, "network", date, round)
}

func (lc *liveChain) state(t testing.TB) types.DistributionType {
	t.Helper()
	s, err := lc.Keeper.DistributionTypes.Get(lc.Ctx, "network")
	require.NoError(t, err)
	return s
}

// roundTrip checks the invariants, exports, validates the export with the
// type definitions, imports it into a fresh node with the same config,
// types and algorithms in code, whose module account holds
// the bonds, exports again and compares, and checks the invariants there.
func (lc *liveChain) roundTrip(t testing.TB) *types.GenesisState {
	t.Helper()
	require.NoError(t, lc.Keeper.CheckInvariants(lc.Ctx))
	exported, err := lc.Keeper.ExportGenesis(lc.Ctx)
	require.NoError(t, err)
	require.NoError(t, exported.ValidateWithTypes(lc.Keeper.TypeDefinitions()))
	f, err := lc.ImportFresh(t, exported, lc.Bank.BondBalance())
	require.NoError(t, err)
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	return exported
}

// votesOn counts the vote records of a network date.
func (lc *liveChain) votesOn(t testing.TB, date string) int {
	t.Helper()
	n := 0
	require.NoError(t, lc.Keeper.Votes.Walk(lc.Ctx, collections.NewSuperPrefixedQuadRange[string, uint32, uint32, string]("network", day(t, date)),
		func(collections.Quad[string, uint32, uint32, string], types.Vote) (bool, error) {
			n++
			return false, nil
		}))
	return n
}

// dates lists the dates from first to last, inclusive, as YYYY-MM-DD.
func dates(t testing.TB, first, last string) []string {
	t.Helper()
	var out []string
	for d := day(t, first); d <= day(t, last); d++ {
		out = append(out, types.DateFromDay(d))
	}
	return out
}

// requireTime checks an optional time is set to want, a time.Time or a
// *time.Time that is set too.
func requireTime(t testing.TB, want any, got *time.Time, msgAndArgs ...any) {
	t.Helper()
	require.NotNil(t, got, msgAndArgs...)
	switch w := want.(type) {
	case time.Time:
		require.Equal(t, w, *got, msgAndArgs...)
	case *time.Time:
		require.NotNil(t, w, msgAndArgs...)
		require.Equal(t, *w, *got, msgAndArgs...)
	default:
		t.Fatalf("requireTime: want is a %T", want)
	}
}
