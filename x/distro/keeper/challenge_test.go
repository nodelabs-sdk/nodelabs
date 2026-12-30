package keeper_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/query"

	"github.com/nodelabs-sdk/nodelabs/access/testutil/sample"
	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/distro/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// bondKeepers are bond keepers for a keeper built by hand.
func bondKeepers() types.BondKeepers {
	bank := keepertest.NewBank()
	return types.BondKeepers{Bank: bank, Account: keepertest.NewAccounts(bank)}
}

// A valid CID v0 and v1 for evidence links.
const (
	cidV0 = "QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG"
	cidV1 = "bafybeigdyrzt5sfp7udm7hu76uh7y26nf3efuylqabf3oclgtqy55fbzdi"
)

var challengeActions = []string{
	types.ActionChallengeReview, types.ActionChallengeUphold, types.ActionChallengeReject,
	types.ActionChallengeClose, types.ActionChallengeExtend,
}

// grantChallengeActions grants every challenge action for network.
func grantChallengeActions(t testing.TB, f *keepertest.Fixture, grantee string) {
	t.Helper()
	var entries []accesstypes.ActionScopes
	for _, a := range challengeActions {
		entries = append(entries, accesstypes.ActionScopes{Action: a})
	}
	require.NoError(t, f.Keeper.Grants.GrantTo(f.Ctx, grantee, entries))
}

func stake(n int64) sdk.Coin { return sdk.NewInt64Coin("stake", n) }

func dec(s string) math.LegacyDec { return math.LegacyMustNewDecFromStr(s) }

func dur(d time.Duration) *time.Duration { return &d }

func ptrCoin(c sdk.Coin) *sdk.Coin { return &c }

// challengeFixture is approvedChain with network Nov 1 to Nov 3 approved
// at 2026-11-10 00:00:05, each challenge period ending at 01:00:00, and no
// spacing. The challenger holds 10,000 stake (the bond is 1,000) and the
// reviewer every challenge action for network.
type challengeFixture struct {
	*keepertest.Fixture
	ms                   types.MsgServer
	challenger, reviewer string
	height               int64
}

func newChallengeFixture(t *testing.T) *challengeFixture {
	t.Helper()
	f := approvedChain(t, 0)
	approved := at(t, "2026-11-10T00:00:05Z")
	for _, date := range []string{"2026-11-01", "2026-11-02", "2026-11-03"} {
		approveByHand(t, f, "network", date, approved, at(t, "2026-11-10T01:00:00Z"), 1)
	}
	cf := &challengeFixture{Fixture: f, ms: newMsgServer(f), challenger: sample.AccAddress(), reviewer: sample.AccAddress(), height: 100}
	f.Bank.Fund(cf.challenger, stake(10_000))
	grantChallengeActions(t, f, cf.reviewer)
	return cf
}

// tx is a context for messages in a new block at when, with no BeginBlock.
func (cf *challengeFixture) tx(t testing.TB, when string) sdk.Context {
	t.Helper()
	cf.height++
	return cf.Ctx.WithBlockHeight(cf.height).WithBlockTime(at(t, when)).WithEventManager(checkedEvents(t))
}

// block runs the start of a new block at when.
func (cf *challengeFixture) block(t testing.TB, when string) sdk.Context {
	t.Helper()
	cf.height++
	return block(t, cf.Fixture, cf.height, at(t, when))
}

func (cf *challengeFixture) file(t testing.TB, ctx sdk.Context, date string) uint64 {
	t.Helper()
	res, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network", Date: date, Summary: "the rewards tree double counts a node", Evidence: &types.EvidenceInput{Summary: "the rewards tree double counts a node", Uri: "ipfs://" + cidV1}})
	require.NoError(t, err)
	return res.ChallengeId
}

func (cf *challengeFixture) review(t testing.TB, ctx sdk.Context, id uint64) {
	t.Helper()
	_, err := cf.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: cf.reviewer, ChallengeId: id})
	require.NoError(t, err)
}

func (cf *challengeFixture) reject(ctx sdk.Context, id uint64, fraction string, remaining *time.Duration) error {
	_, err := cf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.reviewer, ChallengeId: id,
		SlashFraction: dec(fraction), MinChallengePeriodRemaining: remaining, ResolutionSummary: "the tree is correct"})
	return err
}

func challengeOf(t testing.TB, f *keepertest.Fixture, id uint64) types.Challenge {
	t.Helper()
	c, err := f.Keeper.Challenges.Get(f.Ctx, id)
	require.NoError(t, err)
	return c
}

// heldBonds sums the bonds of OPEN and UNDER_REVIEW challenges.
func heldBonds(t testing.TB, f *keepertest.Fixture) sdk.Coins {
	t.Helper()
	held := sdk.NewCoins()
	require.NoError(t, f.Keeper.Challenges.Walk(f.Ctx, nil, func(_ uint64, c types.Challenge) (bool, error) {
		if types.IsUnresolved(c.Status) {
			held = held.Add(c.Bond)
		}
		return false, nil
	}))
	return held
}

// requireBondsHeld checks the module account holds exactly the bonds of
// the challenges not yet ruled on, and the challenge invariant. (The dates
// newChallengeFixture approves by hand have no approving tally, so they
// are not valid genesis and the full invariants are run only on chains
// whose dates a tally approved.)
func requireBondsHeld(t testing.TB, f *keepertest.Fixture) {
	t.Helper()
	require.True(t, f.Bank.BondBalance().Equal(heldBonds(t, f)), "module holds %s, bonds held %s", f.Bank.BondBalance(), heldBonds(t, f))
	require.NoError(t, f.Keeper.CheckChallenges(f.Ctx))
}

// scenarioUntilReview is "A challenge is filed, then rejected" up to the
// review: Network Nov 14 approved at Nov 18 00:00:02 by a tally, its
// challenge period ending Nov 21 00:00:02; Nov 15 approved at Nov 19
// 00:00:03, ending Nov 22 00:00:03; challenge 1 filed on Nov 14 at Nov 19
// 08:00 with a 1,000 bond, evidence added at 15:00, two supporters with
// license weight; neither date finalized while it is open; reviewed at
// Nov 22 09:00.
func scenarioUntilReview(t *testing.T) (*tallyFixture, string, string) {
	tf := newTallyFixture(t)
	a := tf.voterWith(t, 1000, 1000)
	tf.cast(t, a, "R")
	tf.blockAt(t, firstTally)
	requireTime(t, at(t, "2026-11-21T00:00:02Z"), distributionOf(t, tf.Fixture, "network", voteDate).ChallengePeriodEndTime)
	tf.blockAt(t, "2026-11-19T00:00:03Z")
	approveByHand(t, tf.Fixture, "network", "2026-11-15", at(t, "2026-11-19T00:00:03Z"), at(t, "2026-11-22T00:00:03Z"), 1)

	challenger, reviewer := sample.AccAddress(), sample.AccAddress()
	tf.Bank.Fund(challenger, stake(5_000))
	grantChallengeActions(t, tf.Fixture, reviewer)
	ms := tf.ms

	ctx := tf.blockAt(t, "2026-11-19T08:00:00Z")
	res, err := ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: challenger, DistributionType: "network", Date: voteDate, Summary: "node X is paid twice", Evidence: &types.EvidenceInput{Summary: "node X is paid twice", Uri: "ipfs://" + cidV0}})
	require.NoError(t, err)
	require.Equal(t, uint64(1), res.ChallengeId)
	filed := eventsOf(ctx, types.EventTypeChallengeFiled)
	require.Len(t, filed, 1)
	require.Equal(t, "1", attr(t, filed[0], types.AttributeKeyChallengeID))
	require.Equal(t, "1000stake", attr(t, filed[0], types.AttributeKeyBond))
	require.Equal(t, challenger, attr(t, filed[0], types.AttributeKeyChallenger))
	require.Equal(t, stake(4_000), tf.Bank.Balance(challenger, "stake"))
	require.Equal(t, sdk.NewCoins(stake(1_000)), tf.Bank.BondBalance())
	require.Equal(t, uint64(1), distributionOf(t, tf.Fixture, "network", voteDate).OpenChallengeCount)

	ctx = tf.blockAt(t, "2026-11-19T15:00:00Z")
	ev, err := ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: challenger, ChallengeId: 1, Evidence: &types.EvidenceInput{Summary: "node X appears under two operators", Uri: "ipfs://" + cidV1 + "/report.pdf"}})
	require.NoError(t, err)
	require.Equal(t, uint32(1), ev.EvidenceIndex)

	s1, s2 := sample.AccAddress(), sample.AccAddress()
	tf.License.Set(s1, 400)
	tf.License.Set(s2, 250)
	ctx = tf.blockAt(t, "2026-11-19T20:00:00Z")
	_, err = ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: s1, ChallengeId: 1})
	require.NoError(t, err)
	ctx = tf.blockAt(t, "2026-11-20T10:00:00Z")
	_, err = ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: s2, ChallengeId: 1})
	require.NoError(t, err)

	ctx = tf.blockAt(t, "2026-11-21T00:00:02Z")
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized), "challenge open")
	ctx = tf.blockAt(t, "2026-11-22T00:00:03Z")
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized), "Nov 15 waits on Nov 14")
	require.Equal(t, types.StatusApproved, statusOf(t, tf.Fixture, "network", "2026-11-15"))

	ctx = tf.blockAt(t, "2026-11-22T09:00:00Z")
	_, err = ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: reviewer, ChallengeId: 1})
	require.NoError(t, err)
	require.Len(t, eventsOf(ctx, types.EventTypeChallengeUnderReview), 1)
	tf.blockAt(t, "2026-11-22T10:00:00Z")
	require.Empty(t, eventsOf(tf.Ctx, types.EventTypeDistributionFinalized), "under review")

	q := queryServer(tf.Fixture)
	got, err := q.Challenge(tf.Ctx, &types.QueryChallengeRequest{ChallengeId: 1})
	require.NoError(t, err)
	require.Equal(t, types.ChallengeUnderReview, got.Challenge.Status)
	require.Len(t, got.Challenge.Evidence, 2)
	support := supportOf(t, tf.Fixture, tf.Ctx, 1)
	require.Equal(t, uint32(2), support.SupporterCount, "two supporters with weight; the challenger has none")
	require.Equal(t, math.LegacyNewDec(650), support.LicenseWeight)
	// Nov 15 is approved by hand, without an approving tally, so only the
	// challenge invariant is run on this chain.
	require.NoError(t, tf.Keeper.CheckChallenges(tf.Ctx))
	return tf, challenger, reviewer
}

// "A challenge is filed, then rejected": rejected at Nov 22 15:00 with a
// 20% slash, 200 goes to the community pool and 800 back; Nov 14 finalizes
// 6 hours later, at the first block from Nov 22 21:00, and Nov 15 12 hours
// after that (finalization.min_interval).
func TestScenarioChallengeFiledThenRejected(t *testing.T) {
	tf, challenger, reviewer := scenarioUntilReview(t)
	ctx := tf.blockAt(t, "2026-11-22T15:00:00Z")
	_, err := tf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: reviewer, ChallengeId: 1,
		SlashFraction: dec("0.2"), ResolutionSummary: "the tree pays node X once"})
	require.NoError(t, err)
	require.Equal(t, stake(4_800), tf.Bank.Balance(challenger, "stake"))
	require.Equal(t, sdk.NewCoins(stake(200)), tf.Pool.Balance())
	require.True(t, tf.Bank.BondBalance().IsZero())

	rejected := eventsOf(ctx, types.EventTypeChallengeRejected)
	require.Len(t, rejected, 1)
	requireAttrs(t, rejected[0], [][2]string{
		{types.AttributeKeyChallengeID, "1"}, {types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, voteDate},
		{types.AttributeKeyRound, "1"}, {types.AttributeKeySigner, reviewer}, {types.AttributeKeySlashedAmount, "200stake"},
		{types.AttributeKeySlashDestination, types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL.String()},
		{types.AttributeKeySlashRecipient, ""}, {types.AttributeKeyReturnedAmount, "800stake"},
		{types.AttributeKeyResolutionSummary, "the tree pays node X once"}, {types.AttributeKeyResolutionURI, ""},
	})
	extended := eventsOf(ctx, types.EventTypeChallengePeriodExtended)
	require.Len(t, extended, 1)
	requireAttrs(t, extended[0], [][2]string{
		{types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, voteDate}, {types.AttributeKeyRound, "1"},
		{types.AttributeKeyCause, types.CauseRejection}, {types.AttributeKeyChallengeID, "1"}, {types.AttributeKeySigner, reviewer},
		{types.AttributeKeyChallengePeriodEnd, "2026-11-22T21:00:00Z"},
	})
	requireEventOrder(t, ctx, types.EventTypeChallengeRejected, types.EventTypeChallengePeriodExtended)

	d := distributionOf(t, tf.Fixture, "network", voteDate)
	requireTime(t, at(t, "2026-11-22T21:00:00Z"), d.ChallengePeriodEndTime)
	require.Zero(t, d.OpenChallengeCount)
	c := challengeOf(t, tf.Fixture, 1)
	require.Equal(t, types.ChallengeRejected, c.Status)
	require.Equal(t, stake(200), *c.SlashedAmount)
	require.Equal(t, "the tree pays node X once", c.ResolutionSummary)

	ctx = tf.blockAt(t, "2026-11-22T20:59:59Z")
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized))
	ctx = tf.blockAt(t, "2026-11-22T21:00:03Z")
	require.Equal(t, []string{"network/" + voteDate}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	ctx = tf.blockAt(t, "2026-11-23T09:00:02Z")
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionFinalized), "spacing")
	ctx = tf.blockAt(t, "2026-11-23T09:00:03Z")
	require.Equal(t, []string{"network/2026-11-15"}, eventDays(t, eventsOf(ctx, types.EventTypeDistributionFinalized)))
	requireBondsHeld(t, tf.Fixture)
}

// The alternative: a rejection leaving 24 hours ends Nov 14's period at
// Nov 23 15:00. A second challenge rejected an hour later with 24 hours
// moves it to Nov 23 16:00, not 24 hours more: least times do not add up.
// One with 6 hours left moves nothing and emits nothing.
func TestScenarioRejectionLeastTimeDoesNotAddUp(t *testing.T) {
	tf, challenger, reviewer := scenarioUntilReview(t)
	ctx := tf.blockAt(t, "2026-11-22T15:00:00Z")
	_, err := tf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: reviewer, ChallengeId: 1,
		SlashFraction: dec("0"), MinChallengePeriodRemaining: dur(24 * time.Hour), ResolutionSummary: "no fault found"})
	require.NoError(t, err)
	requireTime(t, at(t, "2026-11-23T15:00:00Z"), distributionOf(t, tf.Fixture, "network", voteDate).ChallengePeriodEndTime)
	require.Equal(t, stake(5_000), tf.Bank.Balance(challenger, "stake"), "a slash fraction of 0 slashes nothing")

	fileReview := func(when string) uint64 {
		ctx := tf.blockAt(t, when)
		res, err := tf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: challenger, DistributionType: "network", Date: voteDate,
			Summary: "again"})
		require.NoError(t, err, "refiling is allowed")
		_, err = tf.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: reviewer, ChallengeId: res.ChallengeId})
		require.NoError(t, err)
		return res.ChallengeId
	}
	second := fileReview("2026-11-22T15:30:00Z")
	ctx = tf.blockAt(t, "2026-11-22T16:00:00Z")
	_, err = tf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: reviewer, ChallengeId: second,
		MinChallengePeriodRemaining: dur(24 * time.Hour), ResolutionSummary: "duplicate"})
	require.NoError(t, err)
	requireTime(t, at(t, "2026-11-23T16:00:00Z"), distributionOf(t, tf.Fixture, "network", voteDate).ChallengePeriodEndTime)
	require.Equal(t, types.CauseClose, attr(t, eventsOf(ctx, types.EventTypeChallengePeriodExtended)[0], types.AttributeKeyCause))

	third := fileReview("2026-11-22T16:30:00Z")
	ctx = tf.blockAt(t, "2026-11-22T17:00:00Z")
	require.NoError(t, tf.ms2reject(ctx, reviewer, third))
	require.Empty(t, eventsOf(ctx, types.EventTypeChallengePeriodExtended))
	requireTime(t, at(t, "2026-11-23T16:00:00Z"), distributionOf(t, tf.Fixture, "network", voteDate).ChallengePeriodEndTime)
	requireBondsHeld(t, tf.Fixture)
}

func (tf *tallyFixture) ms2reject(ctx sdk.Context, reviewer string, id uint64) error {
	_, err := tf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: reviewer, ChallengeId: id, SlashFraction: dec("0"), ResolutionSummary: "nothing new"})
	return err
}

// A ruling needs a challenge under review, and its summary, when given,
// visible text; review and ruling in one transaction succeed. Each state and signer refusal has its error.
func TestChallengeRulingRules(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")

	uphold := func(ctx sdk.Context, signer string, id uint64, reason string) error {
		_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: signer, ChallengeId: id, ResolutionSummary: reason})
		return err
	}
	closeIt := func(ctx sdk.Context, signer string, id uint64, reason string) error {
		_, err := cf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: signer, ChallengeId: id, ResolutionSummary: reason})
		return err
	}
	reject := func(ctx sdk.Context, signer string, id uint64, reason string) error {
		_, err := cf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: signer, ChallengeId: id, ResolutionSummary: reason})
		return err
	}
	rulings := map[string]func(sdk.Context, string, uint64, string) error{"uphold": uphold, "reject": reject, "close": closeIt}

	for name, rule := range rulings {
		require.ErrorIs(t, rule(ctx, cf.reviewer, id, "  \n"), types.ErrInvalidResolution, name)
		require.ErrorIs(t, rule(ctx, cf.reviewer, id, ""), types.ErrChallengeNotUnderReview, name+" while OPEN")
		require.ErrorIs(t, rule(ctx, cf.reviewer, id, "fine"), types.ErrChallengeNotUnderReview, name+" while OPEN")
		require.ErrorIs(t, rule(ctx, cf.reviewer, 99, "fine"), types.ErrChallengeNotFound, name)
		require.ErrorIs(t, rule(ctx, cf.challenger, id, "fine"), types.ErrUnauthorized, name)
	}
	_, err := cf.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: cf.challenger, ChallengeId: id})
	require.ErrorIs(t, err, types.ErrUnauthorized)
	// Another action does not allow a review.
	other := sample.AccAddress()
	require.NoError(t, cf.Keeper.Grants.GrantTo(cf.Ctx, other, []accesstypes.ActionScopes{
		{Action: types.ActionChallengeUphold}}))
	_, err = cf.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: other, ChallengeId: id})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// Review and ruling in one transaction.
	txCtx, write := ctx.CacheContext()
	cf.review(t, txCtx, id)
	require.NoError(t, closeIt(txCtx, cf.reviewer, id, "withdrawn"))
	write()
	c := challengeOf(t, cf.Fixture, id)
	require.Equal(t, types.ChallengeClosed, c.Status)
	requireTime(t, c.ReviewedTime, c.ResolvedTime)

	for name, rule := range rulings {
		require.ErrorIs(t, rule(ctx, cf.reviewer, id, "again"), types.ErrChallengeResolved, name)
	}
	_, err = cf.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: cf.reviewer, ChallengeId: id})
	require.ErrorIs(t, err, types.ErrChallengeResolved)

	// Reviewing twice, and evidence or support once under review.
	id2 := cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id2)
	_, err = cf.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: cf.reviewer, ChallengeId: id2})
	require.ErrorIs(t, err, types.ErrChallengeNotOpen)
	_, err = cf.ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: cf.challenger, ChallengeId: id2, Evidence: &types.EvidenceInput{Summary: "late"}})
	require.ErrorIs(t, err, types.ErrChallengeNotOpen)
	cf.License.Set(other, 5)
	_, err = cf.ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: other, ChallengeId: id2})
	require.ErrorIs(t, err, types.ErrChallengeNotOpen)

	// Slash fraction and least time ranges.
	require.ErrorIs(t, cf.reject(ctx, id2, "1.01", nil), types.ErrInvalidSlashFraction)
	require.ErrorIs(t, cf.reject(ctx, id2, "-0.1", nil), types.ErrInvalidSlashFraction)
	require.ErrorIs(t, cf.reject(ctx, id2, "0", dur(6*time.Hour-time.Second)), types.ErrInvalidDuration, "below extensions.challenge.min")
	require.ErrorIs(t, cf.reject(ctx, id2, "0", dur(30*24*time.Hour+time.Second)), types.ErrInvalidDuration)
	require.NoError(t, cf.reject(ctx, id2, "1", dur(30*24*time.Hour)))
	requireBondsHeld(t, cf.Fixture)
}

// A slash to a destination the app cannot send to fails, for each
// destination, at the ruling and when the settings are changed; with the
// destination available it arrives.
func TestSlashDestinations(t *testing.T) {
	setDestination := func(t *testing.T, cf *challengeFixture, s types.Slashing) error {
		p, err := cf.Keeper.GetParams(cf.Ctx)
		require.NoError(t, err)
		p.Challenges.Slashing = s
		_, err = cf.ms.UpdateParams(cf.Ctx, &types.MsgUpdateParams{Authority: cf.Authority, Params: p})
		return err
	}
	reviewed := func(t *testing.T, cf *challengeFixture) (sdk.Context, uint64) {
		ctx := cf.tx(t, "2026-11-10T00:30:00Z")
		id := cf.file(t, ctx, "2026-11-02")
		cf.review(t, ctx, id)
		return ctx, id
	}
	burn := types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_BURN}
	pool := types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL}

	t.Run("burn", func(t *testing.T) {
		cf := newChallengeFixture(t)
		// With no module account stored, as on a chain that imported its
		// genesis before InitGenesis stored it, the app's map decides.
		delete(cf.Accounts.Stored, keepertest.ModuleAddress(types.BondAccountName).String())
		require.NoError(t, setDestination(t, cf, burn))
		ctx, id := reviewed(t, cf)
		cf.Accounts.Permissions[types.BondAccountName] = nil
		require.ErrorIs(t, cf.reject(ctx, id, "0.5", nil), types.ErrSlashDestinationUnavailable)
		require.ErrorIs(t, setDestination(t, cf, burn), types.ErrSlashDestinationUnavailable)
		requireBondsHeld(t, cf.Fixture)
		cf.Accounts.Permissions[types.BondAccountName] = []string{"burner"}
		require.NoError(t, cf.reject(ctx, id, "0.5", nil))
		require.Equal(t, sdk.NewCoins(stake(500)), cf.Bank.Burned)
		require.Equal(t, stake(9_500), cf.Bank.Balance(cf.challenger, "stake"))
		requireBondsHeld(t, cf.Fixture)
	})
	t.Run("community pool", func(t *testing.T) {
		cf := newChallengeFixture(t)
		ctx, id := reviewed(t, cf)
		cf.SetCommunityPool(false)
		cf.ms = newMsgServer(cf.Fixture)
		require.ErrorIs(t, cf.reject(ctx, id, "0.5", nil), types.ErrSlashDestinationUnavailable)
		require.ErrorIs(t, setDestination(t, cf, pool), types.ErrSlashDestinationUnavailable)
		// Without a slash nothing goes to the destination, so the ruling
		// goes through.
		require.NoError(t, cf.reject(ctx, id, "0", nil))
		require.Equal(t, stake(10_000), cf.Bank.Balance(cf.challenger, "stake"))
		cf.SetCommunityPool(true)
		cf.ms = newMsgServer(cf.Fixture)
		ctx, id = reviewed(t, cf)
		require.NoError(t, cf.reject(ctx, id, "0.333", nil))
		require.Equal(t, sdk.NewCoins(stake(333)), cf.Pool.Balance())
		requireBondsHeld(t, cf.Fixture)
	})
	t.Run("recipient", func(t *testing.T) {
		cf := newChallengeFixture(t)
		recipient := sample.AccAddress()
		to := types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: recipient}
		require.NoError(t, setDestination(t, cf, to))
		ctx, id := reviewed(t, cf)
		cf.Bank.Blocked[recipient] = true
		require.ErrorIs(t, cf.reject(ctx, id, "1", nil), types.ErrSlashDestinationUnavailable)
		require.ErrorIs(t, setDestination(t, cf, to), types.ErrSlashDestinationUnavailable)
		module := keepertest.ModuleAddress(types.ModuleName).String()
		require.ErrorIs(t, setDestination(t, cf, types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT,
			Recipient: module}), types.ErrSlashDestinationUnavailable)
		delete(cf.Bank.Blocked, recipient)
		require.NoError(t, cf.reject(ctx, id, "1", nil))
		require.Equal(t, stake(1_000), cf.Bank.Balance(recipient, "stake"))
		require.Equal(t, stake(9_000), cf.Bank.Balance(cf.challenger, "stake"))
		requireBondsHeld(t, cf.Fixture)
	})
	t.Run("genesis", func(t *testing.T) {
		f := newFixture(t)
		f.SetCommunityPool(false)
		gs := types.DefaultGenesis()
		gs.Params = validParams()
		withTypes(f, gs, distType("network"))
		require.ErrorIs(t, f.Keeper.InitGenesis(f.Ctx, gs), types.ErrSlashDestinationUnavailable)
		gs.Params.Challenges.Slashing = burn
		require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gs))
	})
}

// Only a VOTING, APPROVED or STALE date can be challenged, and only an
// APPROVED date can have its challenge period extended.
func TestNotChallengeable(t *testing.T) {
	cf := newChallengeFixture(t)
	cf.block(t, "2026-11-10T01:00:00Z")
	require.Equal(t, types.StatusFinalized, statusOf(t, cf.Fixture, "network", "2026-11-01"))
	closed := distributionOf(t, cf.Fixture, "network", "2026-11-02")
	closed.Status = types.StatusClosed
	setDistribution(t, cf.Fixture, closed)
	stale := distributionOf(t, cf.Fixture, "network", "2026-11-03")
	stale.Status = types.StatusStale
	setDistribution(t, cf.Fixture, stale)
	waiting := distributionOf(t, cf.Fixture, "network", "2026-11-04")
	waiting.Status = types.StatusWaiting
	setDistribution(t, cf.Fixture, waiting)

	ctx := cf.tx(t, "2026-11-10T02:00:00Z")
	file := func(date string) error {
		_, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network", Date: date, Summary: "x"})
		return err
	}
	extend := func(date string) error {
		_, err := cf.ms.ExtendChallengePeriod(ctx, &types.MsgExtendChallengePeriod{Signer: cf.reviewer, DistributionType: "network", Date: date,
			MinChallengePeriodRemaining: time.Hour})
		return err
	}
	for _, date := range []string{"2026-11-01", "2026-11-02", "2026-11-04"} {
		require.ErrorIs(t, file(date), types.ErrNotChallengeable, date)
		require.ErrorIs(t, extend(date), types.ErrChallengePeriodNotExtendable, date)
	}
	// D-50 reworded: a STALE date can be challenged but its challenge
	// period cannot be extended.
	require.ErrorIs(t, extend("2026-11-03"), types.ErrChallengePeriodNotExtendable, "STALE")
	require.Equal(t, stake(10_000), cf.Bank.Balance(cf.challenger, "stake"))
	require.NoError(t, file("2026-11-03"), "STALE")
	require.ErrorIs(t, extend("2026-11-03"), types.ErrChallengePeriodNotExtendable, "STALE, with a challenge")
	require.NoError(t, file("2026-11-05"), "VOTING")
	require.Equal(t, types.StatusVoting, statusOf(t, cf.Fixture, "network", "2026-11-05"))
	require.ErrorIs(t, file("2026-12-30"), types.ErrDistributionNotFound)
	_, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "nope", Date: "2026-11-05", Summary: "x"})
	require.ErrorIs(t, err, types.ErrUnknownDistributionType)
}

// An open or under-review challenge holds back its date and the dates after
// it; after a rejection the date finalizes once the least time has passed.
// The finalize pass reads the same keys however many challenges a date
// has.
func TestChallengeHoldsFinalization(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	fin, app := types.StatusFinalized, types.StatusApproved
	check := func(when string, want ...types.DistributionStatus) {
		t.Helper()
		cf.block(t, when)
		for i, date := range []string{"2026-11-01", "2026-11-02", "2026-11-03"} {
			require.Equal(t, want[i], statusOf(t, cf.Fixture, "network", date), date)
		}
	}
	check("2026-11-10T01:00:00Z", fin, app, app)
	cf.review(t, cf.tx(t, "2026-11-10T02:00:00Z"), id)
	check("2026-11-10T03:00:00Z", fin, app, app)
	require.NoError(t, cf.reject(cf.tx(t, "2026-11-10T04:00:00Z"), id, "0", nil))
	requireTime(t, at(t, "2026-11-10T10:00:00Z"), distributionOf(t, cf.Fixture, "network", "2026-11-02").ChallengePeriodEndTime)
	check("2026-11-10T09:59:59Z", fin, app, app)
	// Nov 3's period ended long ago; it follows Nov 2 in the same block.
	check("2026-11-10T10:00:00Z", fin, fin, fin)

	reads := func(n int) readCount {
		cf := newChallengeFixture(t)
		cf.Bank.Fund(cf.challenger, stake(int64(n)*1_000))
		ctx := cf.tx(t, "2026-11-10T00:30:00Z")
		for i := 0; i < n; i++ {
			cf.file(t, ctx, "2026-11-02")
		}
		cf.block(t, "2026-11-10T01:00:00Z")
		var c readCount
		c = storeReads(t, cf.Fixture, func() { cf.block(t, "2026-11-10T02:00:00Z") })
		require.Equal(t, types.StatusApproved, statusOf(t, cf.Fixture, "network", "2026-11-02"))
		return c
	}
	one, many := reads(1), reads(40)
	require.Equal(t, one, many, "1 challenge: %s; 40: %s", one, many)
	require.Zero(t, one.Writes)
}

// Any account can support an OPEN challenge, once, and support stores no
// weights (D-29, D-223): the totals count each supporter's weights now, in
// the enabled groups only. Filing records the challenger's support, with
// weight or without (D-224).
func TestSupportChallenge(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	support := func(ctx sdk.Context, who string) error {
		_, err := cf.ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: who, ChallengeId: id})
		return err
	}
	// The challenger, with no weight, supports it from filing.
	require.ErrorIs(t, support(ctx, cf.challenger), types.ErrAlreadySupported)
	nobody := sample.AccAddress()
	require.NoError(t, support(ctx, nobody), "an account with no weight")
	require.ErrorIs(t, support(ctx, nobody), types.ErrAlreadySupported)

	val, delegator, trusted, holder := sample.AccAddress(), sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	valAcc := sdk.MustAccAddressFromBech32(val)
	cf.Staking.SetValidator(valAcc, math.NewInt(700), math.LegacyNewDec(700), 7, true)
	cf.Staking.Delegate(sdk.MustAccAddressFromBech32(delegator), valAcc, math.LegacyNewDec(300))
	setTrusted(t, cf.Fixture, trusted)
	cf.License.Set(holder, 40)
	ctx = cf.tx(t, "2026-11-10T00:40:00Z")
	for _, who := range []string{holder, val, delegator, trusted} {
		require.NoError(t, support(ctx, who))
	}
	ev := eventsOf(ctx, types.EventTypeChallengeSupported)
	require.Len(t, ev, 4)
	for _, e := range ev {
		// The challenge's four attributes and the supporter: no weights.
		require.Len(t, e.Attributes, 5)
	}
	require.Equal(t, holder, attr(t, ev[0], types.AttributeKeySupporter))

	res, err := queryServer(cf.Fixture).ChallengeSupporters(cf.Ctx, &types.QueryChallengeSupportersRequest{ChallengeId: id})
	require.NoError(t, err)
	require.Len(t, res.Supporters, 6)
	require.Equal(t, id, res.ChallengeId)
	require.Equal(t, "network", res.DistributionType)
	require.Equal(t, "2026-11-02", res.Date)
	for i, s := range res.Supporters {
		if i > 0 {
			require.Less(t, res.Supporters[i-1].Address, s.Address, "address order")
		}
	}
	by := map[string]types.ChallengeSupporterItem{}
	for _, s := range res.Supporters {
		by[s.Address] = s
	}
	require.Equal(t, cf.height, by[trusted].SupportedHeight)
	require.Equal(t, at(t, "2026-11-10T00:40:00Z"), by[trusted].SupportedTime)
	require.Equal(t, at(t, "2026-11-10T00:30:00Z"), by[cf.challenger].SupportedTime)
	page, err := queryServer(cf.Fixture).ChallengeSupporters(cf.Ctx, &types.QueryChallengeSupportersRequest{ChallengeId: id,
		Pagination: &query.PageRequest{Limit: 3, CountTotal: true}})
	require.NoError(t, err)
	require.Len(t, page.Supporters, 3)
	require.Equal(t, uint64(6), page.Pagination.Total)

	totals := func() *types.QueryChallengeSupportResponse {
		return supportOf(t, cf.Fixture, cf.Ctx, id)
	}
	// Stake and trusted count only while their groups are enabled; only the
	// holder and the validator have weight in an enabled group.
	tot := totals()
	require.Equal(t, uint32(2), tot.SupporterCount)
	require.Equal(t, math.LegacyNewDec(40), tot.LicenseWeight)
	require.Equal(t, math.NewInt(7), tot.ValidatorWeight)
	require.True(t, tot.StakeholderWeight.IsZero())
	require.True(t, tot.TrustedOperatorWeight.IsZero())

	// The weights are read now: a license weight that changed after the
	// support counts as it is now.
	cf.License.Set(holder, 99)
	cf.SetVoterGroups(func(g *types.VoterGroups) {
		g.Stakeholder = &types.VoterGroup{Enabled: true, Threshold: keepertest.TestThreshold}
		g.TrustedOperator = &types.VoterGroup{Enabled: true, Threshold: math.LegacyOneDec()}
	})
	cf.ms = newMsgServer(cf.Fixture)
	tot = totals()
	require.Equal(t, math.LegacyNewDec(99), tot.LicenseWeight)
	require.Equal(t, math.NewInt(300), tot.StakeholderWeight)
	require.Equal(t, math.OneInt(), tot.TrustedOperatorWeight)
	require.Equal(t, uint32(4), tot.SupporterCount, "the holder, the validator, the delegator and the trusted operator")

	// Licenses moved to another supporter are counted once, where they are.
	other := sample.AccAddress()
	require.NoError(t, support(ctx, other))
	cf.License.Set(holder, 0)
	cf.License.Set(other, 99)
	tot = totals()
	require.Equal(t, uint32(4), tot.SupporterCount, "the holder has no weight left; the other supporter has it")
	require.Equal(t, math.LegacyNewDec(99), tot.LicenseWeight)
	require.NoError(t, cf.Keeper.CheckChallenges(cf.Ctx))
}

// Filing records the challenger as a supporter in the same step, whether
// it has weight or not, and emits challenge_supported after
// challenge_filed. A supporter, the challenger included, can withdraw
// while the challenge is OPEN and support again; the challenge and its
// bond don't change. Withdrawing without support fails with
// ErrNotSupporter; supporting or withdrawing under review or once ruled
// on fails.
func TestChallengeSupportFilingAndWithdrawal(t *testing.T) {
	cf := tallyChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-18T00:30:00Z")
	weighty := sample.AccAddress()
	cf.License.Set(weighty, 50)
	cf.Bank.Fund(weighty, stake(1_000))
	id := cf.file(t, ctx, voteDate)
	types_ := []string{}
	for _, e := range ctx.EventManager().Events() {
		types_ = append(types_, e.Type)
	}
	filed := slicesIndex(types_, types.EventTypeChallengeFiled)
	require.GreaterOrEqual(t, filed, 0)
	require.Equal(t, types.EventTypeChallengeSupported, types_[filed+1], "supported right after filed")
	require.Equal(t, cf.challenger, attr(t, ctx.EventManager().Events()[filed+1], types.AttributeKeySupporter))
	res, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: weighty, DistributionType: "network", Date: voteDate, Summary: "x"})
	require.NoError(t, err)
	weightyID := res.ChallengeId
	for _, c := range []struct {
		id  uint64
		who string
	}{{id, cf.challenger}, {weightyID, weighty}} {
		has, err := cf.Keeper.ChallengeSupporters.Has(cf.Ctx, collections.Join(c.id, c.who))
		require.NoError(t, err)
		require.True(t, has, "challenge %d", c.id)
	}
	_, err = cf.ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: weighty, ChallengeId: weightyID})
	require.ErrorIs(t, err, types.ErrAlreadySupported)

	withdraw := func(ctx sdk.Context, who string, id uint64) error {
		_, err := cf.ms.WithdrawChallengeSupport(ctx, &types.MsgWithdrawChallengeSupport{Supporter: who, ChallengeId: id})
		return err
	}
	support := func(ctx sdk.Context, who string, id uint64) error {
		_, err := cf.ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: who, ChallengeId: id})
		return err
	}
	supporter := sample.AccAddress()
	require.NoError(t, support(ctx, supporter, id))
	before := challengeOf(t, cf.Fixture, id)
	held := cf.Bank.BondBalance()

	ctx = cf.tx(t, "2026-11-18T00:35:00Z")
	require.NoError(t, withdraw(ctx, supporter, id))
	require.NoError(t, withdraw(ctx, cf.challenger, id), "the challenger can withdraw too")
	ev := eventsOf(ctx, types.EventTypeChallengeSupportWithdrawn)
	require.Len(t, ev, 2)
	require.Equal(t, supporter, attr(t, ev[0], types.AttributeKeySupporter))
	require.Equal(t, strconv.FormatUint(id, 10), attr(t, ev[1], types.AttributeKeyChallengeID))
	require.Len(t, ev[0].Attributes, 5)
	require.Equal(t, before, challengeOf(t, cf.Fixture, id), "the challenge doesn't change")
	require.Equal(t, held, cf.Bank.BondBalance(), "the bond stays")
	require.Equal(t, uint64(2), distributionOf(t, cf.Fixture, "network", voteDate).OpenChallengeCount)
	got, err := queryServer(cf.Fixture).ChallengeSupporters(cf.Ctx, &types.QueryChallengeSupportersRequest{ChallengeId: id})
	require.NoError(t, err)
	require.Empty(t, got.Supporters)
	require.Equal(t, id, got.ChallengeId, "a challenge with no supporters still names itself")
	require.Equal(t, voteDate, got.Date)
	require.ErrorIs(t, withdraw(ctx, supporter, id), types.ErrNotSupporter)
	require.ErrorIs(t, withdraw(ctx, sample.AccAddress(), id), types.ErrNotSupporter)
	require.ErrorIs(t, withdraw(ctx, supporter, 99), types.ErrChallengeNotFound)
	require.ErrorIs(t, (&types.MsgWithdrawChallengeSupport{Supporter: "x", ChallengeId: id}).ValidateBasic(), types.ErrInvalidAddress)
	require.ErrorIs(t, (&types.MsgWithdrawChallengeSupport{Supporter: supporter}).ValidateBasic(), types.ErrChallengeNotFound)

	// Supporting again, the challenger too.
	ctx = cf.tx(t, "2026-11-18T00:40:00Z")
	require.NoError(t, support(ctx, supporter, id))
	require.NoError(t, support(ctx, cf.challenger, id))
	s, err := cf.Keeper.ChallengeSupporters.Get(cf.Ctx, collections.Join(id, supporter))
	require.NoError(t, err)
	require.Equal(t, at(t, "2026-11-18T00:40:00Z"), s.SupportedTime)
	require.NoError(t, withdraw(ctx, cf.challenger, id))

	// Exported and imported with the challenger's support withdrawn.
	gs, err := cf.Keeper.ExportGenesis(cf.Ctx)
	require.NoError(t, err)
	require.NoError(t, gs.Validate())
	f, err := cf.ImportFresh(t, gs, cf.Bank.BondBalance())
	require.NoError(t, err)
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, gs, again)
	has, err := f.Keeper.ChallengeSupporters.Has(f.Ctx, collections.Join(id, cf.challenger))
	require.NoError(t, err)
	require.False(t, has)

	// Under review, then ruled on: neither support nor withdrawal.
	cf.review(t, ctx, id)
	require.ErrorIs(t, support(ctx, sample.AccAddress(), id), types.ErrChallengeNotOpen)
	require.ErrorIs(t, withdraw(ctx, supporter, id), types.ErrChallengeNotOpen)
	require.NoError(t, cf.reject(ctx, id, "0", nil))
	require.ErrorIs(t, support(ctx, sample.AccAddress(), id), types.ErrChallengeResolved)
	require.ErrorIs(t, withdraw(ctx, supporter, id), types.ErrChallengeResolved)
	has, err = cf.Keeper.ChallengeSupporters.Has(cf.Ctx, collections.Join(id, supporter))
	require.NoError(t, err)
	require.True(t, has, "a refused withdrawal deletes nothing")
	require.NoError(t, cf.Keeper.CheckChallenges(cf.Ctx))
}

func slicesIndex(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// The bond is taken into the module account on filing, the module account
// holds exactly the bonds of the challenges not ruled on after any
// sequence of rulings, and no coin is made or lost. With no bond set,
// filing fails and takes nothing.
func TestChallengeBondEscrow(t *testing.T) {
	cf := newChallengeFixture(t)
	recipient := sample.AccAddress()
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	poor := sample.AccAddress()
	cf.Bank.Fund(poor, stake(999))
	_, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: poor, DistributionType: "network", Date: "2026-11-02", Summary: "x"})
	require.ErrorIs(t, err, types.ErrInsufficientBond)
	require.Equal(t, stake(999), cf.Bank.Balance(poor, "stake"))
	module := keepertest.ModuleAddress(types.ModuleName).String()
	cf.Bank.Fund(module, stake(1)) // a module account cannot file: its bond could not be returned
	_, err = cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: module, DistributionType: "network", Date: "2026-11-02", Summary: "x"})
	require.ErrorIs(t, err, types.ErrInvalidAddress)
	delete(cf.Bank.Balances, module)

	total := func() math.Int {
		sum := cf.Bank.Burned.AmountOf("stake")
		for _, b := range cf.Bank.Balances {
			sum = sum.Add(b.AmountOf("stake"))
		}
		return sum
	}
	start := total()
	var ids []uint64
	for i := 0; i < 6; i++ {
		ids = append(ids, cf.file(t, ctx, []string{"2026-11-01", "2026-11-02", "2026-11-03"}[i%3]))
		requireBondsHeld(t, cf.Fixture)
	}
	require.Equal(t, sdk.NewCoins(stake(6_000)), cf.Bank.BondBalance())
	require.Equal(t, uint64(2), distributionOf(t, cf.Fixture, "network", "2026-11-02").OpenChallengeCount)

	// The bond is the one in force at filing: a raised bond leaves earlier
	// challenges' as they were.
	p, err := cf.Keeper.GetParams(cf.Ctx)
	require.NoError(t, err)
	p.Challenges.Bond = stake(1_500)
	p.Challenges.Slashing = types.Slashing{Destination: types.SlashDestination_SLASH_DESTINATION_RECIPIENT, Recipient: recipient}
	_, err = cf.ms.UpdateParams(cf.Ctx, &types.MsgUpdateParams{Authority: cf.Authority, Params: p})
	require.NoError(t, err)
	ids = append(ids, cf.file(t, ctx, "2026-11-02"))
	require.Equal(t, stake(1_500), challengeOf(t, cf.Fixture, ids[6]).Bond)

	steps := []func(id uint64) error{
		func(id uint64) error { return cf.reject(ctx, id, "0.25", nil) },
		func(id uint64) error {
			_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "found"})
			return err
		},
		func(id uint64) error {
			_, err := cf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "closed"})
			return err
		},
		func(id uint64) error { return cf.reject(ctx, id, "1", nil) },
		func(id uint64) error { return nil }, // left under review
		func(id uint64) error { return cf.reject(ctx, id, "0.333333333333333333", nil) },
		func(id uint64) error { return cf.reject(ctx, id, "0", nil) },
	}
	for i, id := range ids {
		cf.review(t, ctx, id)
		require.NoError(t, steps[i](id))
		requireBondsHeld(t, cf.Fixture)
		require.Equal(t, start, total(), "no coin made or lost")
	}
	// 250 + 1000 + 333 (truncated) + 0 slashed to the recipient; the close
	// slashes nothing.
	require.Equal(t, stake(1_583), cf.Bank.Balance(recipient, "stake"))
	require.Equal(t, sdk.NewCoins(stake(1_000)), cf.Bank.BondBalance(), "the one under review")

	// No bond set: filing fails and takes nothing.
	p.Challenges.Bond = sdk.Coin{}
	_, err = cf.ms.UpdateParams(cf.Ctx, &types.MsgUpdateParams{Authority: cf.Authority, Params: p})
	require.NoError(t, err)
	before := cf.Bank.Balance(cf.challenger, "stake")
	_, err = cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network", Date: "2026-11-02", Summary: "x"})
	require.ErrorIs(t, err, types.ErrChallengeBondNotSet)
	require.Equal(t, before, cf.Bank.Balance(cf.challenger, "stake"))
	requireBondsHeld(t, cf.Fixture)

	// More in the bond account than the bonds is allowed; less is not,
	// whatever the module account holds.
	bonds := keepertest.ModuleAddress(types.BondAccountName).String()
	cf.Bank.Fund(bonds, stake(5))
	require.NoError(t, cf.Keeper.CheckChallenges(cf.Ctx))
	cf.Bank.Fund(module, stake(1_000_000))
	cf.Bank.Balances[bonds] = sdk.NewCoins(stake(999))
	require.ErrorIs(t, cf.Keeper.CheckChallenges(cf.Ctx), types.ErrRecordMismatch)
}

// Each size limit is enforced at its boundary: the challenge's own summary
// (limits.max_challenge_summary_bytes, ErrInvalidChallenge), the evidence's
// summary (limits.max_evidence_summary_bytes) and link
// (limits.max_uri_bytes), with the same rules and ErrInvalidEvidence at
// filing and when evidence is added, a ruling's explanation
// (limits.max_resolution_summary_bytes); an extension takes none. A filing refused for
// its summary or evidence stores nothing and takes no bond.
func TestChallengeSizeLimits(t *testing.T) {
	cf := newChallengeFixture(t)
	lim := cf.Config.Limits
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	file := func(summary string, ev *types.EvidenceInput) error {
		_, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network", Date: "2026-11-02",
			Summary: summary, Evidence: ev})
		return err
	}
	evidence := func(summary, uri string) *types.EvidenceInput {
		return &types.EvidenceInput{Summary: summary, Uri: uri}
	}
	uri := func(n int) string {
		base := "ipfs://" + cidV0 + "/"
		return base + strings.Repeat("a", n-len(base))
	}
	balance := cf.Bank.Balance(cf.challenger, "stake")
	for name, err := range map[string]error{
		"summary too long":          file(strings.Repeat("s", int(lim.MaxChallengeSummaryBytes)+1), nil),
		"no summary":                file("", nil),
		"summary of spaces":         file("  ", nil),
		"summary not UTF-8":         file("\xff", nil),
		"summary too long, with ev": file(strings.Repeat("s", int(lim.MaxChallengeSummaryBytes)+1), evidence("e", "")),
	} {
		require.ErrorIs(t, err, types.ErrInvalidChallenge, name)
	}
	for name, err := range map[string]error{
		"evidence with no summary":    file("s", evidence("", "")),
		"evidence with only a link":   file("s", evidence("", "ipfs://"+cidV0)),
		"evidence summary too long":   file("s", evidence(strings.Repeat("s", int(lim.MaxEvidenceSummaryBytes)+1), "")),
		"evidence link too long":      file("s", evidence("e", uri(int(lim.MaxUriBytes)+1))),
		"evidence link not ipfs":      file("s", evidence("e", "https://example.com/x")),
		"evidence link not a CID":     file("s", evidence("e", "ipfs://Qmnotacid")),
		"evidence link with a space":  file("s", evidence("e", "ipfs://"+cidV1+"/a b")),
		"evidence summary not UTF-8":  file("s", evidence("\xff", "")),
		"evidence summary of a space": file("s", evidence(" ", "")),
	} {
		require.ErrorIs(t, err, types.ErrInvalidEvidence, name)
	}
	// Nothing was stored, and no bond taken.
	seq, err := cf.Keeper.ChallengeSeq.Peek(cf.Ctx)
	require.NoError(t, err)
	require.Zero(t, seq)
	require.Equal(t, balance, cf.Bank.Balance(cf.challenger, "stake"))
	require.True(t, cf.Bank.BondBalance().IsZero())

	// At the limits.
	require.NoError(t, file(strings.Repeat("s", int(lim.MaxChallengeSummaryBytes)), nil))
	require.NoError(t, file("s", evidence(strings.Repeat("e", int(lim.MaxEvidenceSummaryBytes)), uri(int(lim.MaxUriBytes)))))

	id := cf.file(t, ctx, "2026-11-02")
	add := func(ev *types.EvidenceInput) error {
		_, err := cf.ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: cf.challenger, ChallengeId: id, Evidence: ev})
		return err
	}
	before := challengeOf(t, cf.Fixture, id)
	for name, err := range map[string]error{
		"no evidence":                 add(nil),
		"evidence with no summary":    add(evidence("", "")),
		"evidence with only a link":   add(evidence("", "ipfs://"+cidV0)),
		"evidence summary too long":   add(evidence(strings.Repeat("s", int(lim.MaxEvidenceSummaryBytes)+1), "")),
		"evidence link too long":      add(evidence("e", uri(int(lim.MaxUriBytes)+1))),
		"evidence link not ipfs":      add(evidence("e", "https://example.com/x")),
		"evidence link not a CID":     add(evidence("e", "ipfs://Qmnotacid")),
		"evidence summary of a space": add(evidence(" ", "")),
	} {
		require.ErrorIs(t, err, types.ErrInvalidEvidence, name)
	}
	require.Equal(t, before, challengeOf(t, cf.Fixture, id), "nothing is stored")
	require.NoError(t, add(evidence(strings.Repeat("e", int(lim.MaxEvidenceSummaryBytes)), uri(int(lim.MaxUriBytes)))))
	_, err = cf.ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: cf.reviewer, ChallengeId: id, Evidence: evidence("s", "")})
	require.ErrorIs(t, err, types.ErrNotChallenger)

	reason := func(n uint32) string { return strings.Repeat("r", int(n)) }
	_, err = cf.ms.ReviewChallenge(ctx, &types.MsgReviewChallenge{Signer: cf.reviewer, ChallengeId: id})
	require.NoError(t, err)
	_, err = cf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: reason(lim.MaxResolutionSummaryBytes + 1)})
	require.ErrorIs(t, err, types.ErrInvalidResolution)
	_, err = cf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionUri: uri(int(lim.MaxUriBytes) + 1)})
	require.ErrorIs(t, err, types.ErrInvalidResolution)
	// An extension takes no reason, and works without one.
	_, err = cf.ms.ExtendChallengePeriod(ctx, &types.MsgExtendChallengePeriod{Signer: cf.reviewer, DistributionType: "network", Date: "2026-11-03",
		MinChallengePeriodRemaining: time.Hour})
	require.NoError(t, err)
	_, err = cf.ms.RejectChallenge(ctx, &types.MsgRejectChallenge{Signer: cf.reviewer, ChallengeId: id,
		ResolutionSummary: reason(lim.MaxResolutionSummaryBytes), ResolutionUri: uri(int(lim.MaxUriBytes))})
	require.NoError(t, err)
	c := challengeOf(t, cf.Fixture, id)
	require.Equal(t, reason(lim.MaxResolutionSummaryBytes), c.ResolutionSummary)
	require.Equal(t, uri(int(lim.MaxUriBytes)), c.ResolutionUri)
}

// limits.max_evidence_entries counts every entry a challenge has, any given
// at filing included: with the default of 10, a challenge filed with
// evidence takes nine more, and one filed without takes ten; the next fails
// with ErrTooManyEvidenceEntries, which keeps the code of the old
// ErrTooManyEvidenceAdditions. With a limit of 1, the single entry is the
// one given at filing, or the first added.
func TestEvidenceEntriesLimit(t *testing.T) {
	cf := newChallengeFixture(t)
	require.Equal(t, uint32(10), cf.Config.Limits.MaxEvidenceEntries)
	require.Equal(t, uint32(1150), types.ErrTooManyEvidenceEntries.ABCICode())
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	fileWith := func(ev *types.EvidenceInput) uint64 {
		t.Helper()
		res, err := cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network", Date: "2026-11-02",
			Summary: "the tree is wrong", Evidence: ev})
		require.NoError(t, err)
		return res.ChallengeId
	}
	add := func(id uint64, i int) error {
		_, err := cf.ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: cf.challenger, ChallengeId: id,
			Evidence: &types.EvidenceInput{Summary: "entry " + strconv.Itoa(i)}})
		return err
	}
	withEvidence := fileWith(&types.EvidenceInput{Summary: "entry 0"})
	without := fileWith(nil)
	for i := 1; i < 10; i++ {
		require.NoError(t, add(withEvidence, i))
	}
	for i := 0; i < 10; i++ {
		require.NoError(t, add(without, i))
	}
	for _, id := range []uint64{withEvidence, without} {
		require.ErrorIs(t, add(id, 10), types.ErrTooManyEvidenceEntries)
		ev := challengeOf(t, cf.Fixture, id).Evidence
		require.Len(t, ev, 10)
		for i, e := range ev {
			require.Equal(t, "entry "+strconv.Itoa(i), e.Summary, "entry %d is at index %d", i, i)
		}
	}

	c := cf.Config
	c.Limits.MaxEvidenceEntries = 1
	cf.SetConfig(c)
	cf.ms = newMsgServer(cf.Fixture)
	withEvidence = fileWith(&types.EvidenceInput{Summary: "entry 0"})
	require.ErrorIs(t, add(withEvidence, 1), types.ErrTooManyEvidenceEntries)
	without = fileWith(nil)
	require.NoError(t, add(without, 0))
	require.ErrorIs(t, add(without, 1), types.ErrTooManyEvidenceEntries)
	require.Len(t, challengeOf(t, cf.Fixture, withEvidence).Evidence, 1)
	require.Len(t, challengeOf(t, cf.Fixture, without).Evidence, 1)
	requireBondsHeld(t, cf.Fixture)
}

// An extension moves an APPROVED date's challenge period end to now + the
// time given, limited to extensions.challenge.max, and emits
// challenge_period_extended with its cause, signer and new end, and no
// other field. One that would not move the end later fails with
// ErrInvalidDuration, giving the current end, whether more time is left
// than it asks for or exactly that much, and writes and emits nothing. It
// works on no other status: WAITING, VOTING, STALE and FINALIZED fail with
// ErrChallengePeriodNotExtendable. An APPROVED date with no end fails with
// ErrRecordMismatch before the time is compared.
func TestExtendChallengePeriod(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	extendIn := func(ctx sdk.Context, date string, d time.Duration) error {
		_, err := cf.ms.ExtendChallengePeriod(ctx, &types.MsgExtendChallengePeriod{Signer: cf.reviewer, DistributionType: "network", Date: date,
			MinChallengePeriodRemaining: d})
		return err
	}
	extend := func(date string, d time.Duration) error { return extendIn(ctx, date, d) }
	require.ErrorIs(t, extend("2026-11-02", 30*24*time.Hour+time.Second), types.ErrInvalidDuration)
	require.ErrorIs(t, extend("2026-11-02", 0), types.ErrInvalidDuration)
	_, err := cf.ms.ExtendChallengePeriod(ctx, &types.MsgExtendChallengePeriod{Signer: cf.challenger, DistributionType: "network",
		Date: "2026-11-02", MinChallengePeriodRemaining: time.Hour})
	require.ErrorIs(t, err, types.ErrUnauthorized)

	// 30 minutes are left: asking for 10, or for exactly 30, moves nothing,
	// so it fails, and the error gives the current end.
	before := distributionOf(t, cf.Fixture, "network", "2026-11-02")
	for _, d := range []time.Duration{10 * time.Minute, 30 * time.Minute} {
		ctx := cf.tx(t, "2026-11-10T00:30:00Z")
		err := extendIn(ctx, "2026-11-02", d)
		require.ErrorIs(t, err, types.ErrInvalidDuration, d)
		require.ErrorContains(t, err, "2026-11-10T01:00:00Z", "the current end")
		require.Equal(t, before, distributionOf(t, cf.Fixture, "network", "2026-11-02"), "nothing written")
		require.Empty(t, ctx.EventManager().Events(), "nothing emitted")
	}
	require.NoError(t, extend("2026-11-02", 30*time.Minute+time.Second), "below the 6h ruling minimum is allowed for an extension that moves the end")
	require.NoError(t, extend("2026-11-02", 48*time.Hour))
	ev := eventsOf(ctx, types.EventTypeChallengePeriodExtended)
	require.Len(t, ev, 2)
	requireAttrs(t, ev[1], [][2]string{
		{types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, "2026-11-02"}, {types.AttributeKeyRound, "1"},
		{types.AttributeKeyCause, types.CauseExtension}, {types.AttributeKeyChallengeID, ""}, {types.AttributeKeySigner, cf.reviewer},
		{types.AttributeKeyChallengePeriodEnd, "2026-11-12T00:30:00Z"},
	})
	requireTime(t, at(t, "2026-11-12T00:30:00Z"), distributionOf(t, cf.Fixture, "network", "2026-11-02").ChallengePeriodEndTime)

	// Every other status.
	require.Equal(t, types.StatusVoting, statusOf(t, cf.Fixture, "network", "2026-11-05"))
	waiting := distributionOf(t, cf.Fixture, "network", "2026-11-09")
	waiting.Status, waiting.NextTallyTime = types.StatusWaiting, nil
	setDistribution(t, cf.Fixture, waiting)
	finalized := distributionOf(t, cf.Fixture, "network", "2026-11-01")
	finalized.Status = types.StatusFinalized
	setDistribution(t, cf.Fixture, finalized)
	id := cf.file(t, ctx, "2026-11-03")
	cf.review(t, ctx, id)
	_, err = cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "found"})
	require.NoError(t, err)
	require.Equal(t, types.StatusStale, statusOf(t, cf.Fixture, "network", "2026-11-03"))
	for _, date := range []string{"2026-11-01", "2026-11-03", "2026-11-05", "2026-11-09"} {
		ctx := cf.tx(t, "2026-11-10T02:00:00Z")
		before := distributionOf(t, cf.Fixture, "network", date)
		require.ErrorIs(t, extendIn(ctx, date, 100*time.Hour), types.ErrChallengePeriodNotExtendable, date)
		require.Equal(t, before, distributionOf(t, cf.Fixture, "network", date), date)
		require.Empty(t, ctx.EventManager().Events(), date)
	}

	// An APPROVED date with no end is a record mismatch, refused before the
	// time is compared.
	broken := distributionOf(t, cf.Fixture, "network", "2026-11-02")
	broken.ChallengePeriodEndTime = nil
	setDistribution(t, cf.Fixture, broken)
	require.ErrorIs(t, extend("2026-11-02", time.Minute), types.ErrRecordMismatch)
}

// An uphold records the ruling, returns the whole bond and makes the
// challenged date and every later VOTING or APPROVED date of its type STALE,
// clearing finalization_blocked; the date before it is untouched.
func TestUpholdReturnsBondAndMakesDatesStale(t *testing.T) {
	cf := newChallengeFixture(t)
	// Nov 3 blocked, as if a finalization check had failed.
	d3 := distributionOf(t, cf.Fixture, "network", "2026-11-03")
	d3.FinalizationBlocked = true
	setDistribution(t, cf.Fixture, d3)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	id := cf.file(t, ctx, "2026-11-02")
	cf.review(t, ctx, id)
	_, err := cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id, ResolutionSummary: "double counted"})
	require.NoError(t, err)
	want := []string{}
	for _, date := range []string{"2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06", "2026-11-07", "2026-11-08", "2026-11-09"} {
		want = append(want, "network/"+date+"/1")
		d := distributionOf(t, cf.Fixture, "network", date)
		require.Equal(t, types.StatusStale, d.Status, date)
		require.False(t, d.FinalizationBlocked, date)
		require.Equal(t, uint32(1), d.Round, date)
	}
	require.Equal(t, types.StatusApproved, statusOf(t, cf.Fixture, "network", "2026-11-01"))
	// The challenge period stays until a reset; the root, its halves, the
	// summary and next_tally_time are cleared on every date made stale,
	// while the round's record keeps its approved root (D-116).
	d2 := distributionOf(t, cf.Fixture, "network", "2026-11-02")
	requireTime(t, at(t, "2026-11-10T01:00:00Z"), d2.ChallengePeriodEndTime)
	require.Zero(t, d2.OpenChallengeCount)
	for _, date := range []string{"2026-11-02", "2026-11-03", "2026-11-09"} {
		d := distributionOf(t, cf.Fixture, "network", date)
		require.Empty(t, d.Root, date)
		require.Empty(t, d.SummaryRoot, date)
		require.Empty(t, d.RewardsRoot, date)
		require.Nil(t, d.Summary, date)
		require.Nil(t, d.NextTallyTime, date)
	}
	require.NotEmpty(t, roundOf(t, cf.Fixture, "network", "2026-11-02", 1).ApprovedRoot)

	// One challenge_upheld, then one distribution_marked_stale for each date
	// made stale, in date order, each with that date's own type, date and
	// round and the challenge.
	upheld := eventsOf(ctx, types.EventTypeChallengeUpheld)
	require.Len(t, upheld, 1)
	requireAttrs(t, upheld[0], [][2]string{
		{types.AttributeKeyChallengeID, strconv.FormatUint(id, 10)}, {types.AttributeKeyDistributionType, "network"},
		{types.AttributeKeyDate, "2026-11-02"}, {types.AttributeKeyRound, "1"}, {types.AttributeKeySigner, cf.reviewer},
		{types.AttributeKeyReturnedAmount, "1000stake"},
		{types.AttributeKeyResolutionSummary, "double counted"}, {types.AttributeKeyResolutionURI, ""},
	})
	ms := eventsOf(ctx, types.EventTypeDistributionMarkedStale)
	require.Len(t, ms, len(want))
	for i, e := range ms {
		date := strings.Split(want[i], "/")[1]
		requireAttrs(t, e, [][2]string{
			{types.AttributeKeyDistributionType, "network"}, {types.AttributeKeyDate, date}, {types.AttributeKeyRound, "1"},
			{types.AttributeKeyStatus, types.StatusStale.String()}, {types.AttributeKeyChallengeID, strconv.FormatUint(id, 10)},
		})
	}
	order := []string{types.EventTypeChallengeUpheld}
	for range want {
		order = append(order, types.EventTypeDistributionMarkedStale)
	}
	requireEventOrder(t, ctx, order...)
	requireNoRetiredEvents(t, ctx)
	require.Empty(t, eventsOf(ctx, types.EventTypeChallengePeriodExtended))
	require.Equal(t, stake(10_000), cf.Bank.Balance(cf.challenger, "stake"))
	c := challengeOf(t, cf.Fixture, id)
	require.Equal(t, types.ChallengeUpheld, c.Status)
	require.Equal(t, "double counted", c.ResolutionSummary)
	require.Equal(t, stake(0), *c.SlashedAmount, "an uphold slashes nothing")
	requireBondsHeld(t, cf.Fixture)
	require.NoError(t, cf.Keeper.CheckChallenges(cf.Ctx))

	// A second uphold on a date already stale makes nothing more stale.
	ctx = cf.tx(t, "2026-11-10T01:30:00Z")
	id2 := cf.file(t, ctx, "2026-11-03")
	cf.review(t, ctx, id2)
	_, err = cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: id2, ResolutionSummary: "same fault"})
	require.NoError(t, err)
	require.Empty(t, eventsOf(ctx, types.EventTypeDistributionMarkedStale))
	require.Len(t, eventsOf(ctx, types.EventTypeChallengeUpheld), 1, "an uphold emits its event even if nothing becomes stale")
}

// The Challenges query lists a distribution's challenges in id order,
// filtered by status, paginated.
func TestChallengesQuery(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	var ids []uint64
	for i := 0; i < 5; i++ {
		ids = append(ids, cf.file(t, ctx, "2026-11-02"))
	}
	cf.file(t, ctx, "2026-11-03")
	cf.review(t, ctx, ids[1])
	cf.review(t, ctx, ids[3])
	q := queryServer(cf.Fixture)
	res, err := q.Challenges(cf.Ctx, &types.QueryChallengesRequest{DistributionType: "network", Date: "2026-11-02"})
	require.NoError(t, err)
	require.Len(t, res.Challenges, 5)
	for i, c := range res.Challenges {
		require.Equal(t, ids[i], c.Id)
		require.Equal(t, "2026-11-02", c.Date)
		one, err := q.Challenge(cf.Ctx, &types.QueryChallengeRequest{ChallengeId: c.Id})
		require.NoError(t, err)
		require.Equal(t, c, one.Challenge, "both queries give the same record")
	}
	res, err = q.Challenges(cf.Ctx, &types.QueryChallengesRequest{DistributionType: "network", Date: "2026-11-02",
		Status: []types.ChallengeStatus{types.ChallengeUnderReview}})
	require.NoError(t, err)
	require.Len(t, res.Challenges, 2)
	require.Equal(t, ids[3], res.Challenges[1].Id)
	res, err = q.Challenges(cf.Ctx, &types.QueryChallengesRequest{DistributionType: "network", Date: "2026-11-02",
		Status: []types.ChallengeStatus{types.ChallengeUnderReview, types.ChallengeOpen}})
	require.NoError(t, err)
	require.Len(t, res.Challenges, 5, "several statuses")
	for _, bad := range []types.ChallengeStatus{0, 99} {
		_, err = q.Challenges(cf.Ctx, &types.QueryChallengesRequest{DistributionType: "network", Date: "2026-11-02",
			Status: []types.ChallengeStatus{types.ChallengeOpen, bad}})
		require.ErrorIs(t, err, sdkerrors.ErrInvalidRequest, "status %d", bad)
	}
	res, err = q.Challenges(cf.Ctx, &types.QueryChallengesRequest{DistributionType: "network", Date: "2026-11-02",
		Pagination: &query.PageRequest{Limit: 2}})
	require.NoError(t, err)
	require.Len(t, res.Challenges, 2)
	res, err = q.Challenges(cf.Ctx, &types.QueryChallengesRequest{DistributionType: "network", Date: "2026-11-02",
		Pagination: &query.PageRequest{Key: res.Pagination.NextKey, Limit: 10}})
	require.NoError(t, err)
	require.Len(t, res.Challenges, 3)
	require.Equal(t, ids[2], res.Challenges[0].Id)
	_, err = q.Challenge(cf.Ctx, &types.QueryChallengeRequest{ChallengeId: 77})
	require.ErrorIs(t, err, types.ErrChallengeNotFound)
	_, err = q.Challenges(cf.Ctx, &types.QueryChallengesRequest{DistributionType: "network", Date: "2026-12-30"})
	require.ErrorIs(t, err, types.ErrDistributionNotFound)
	_, err = q.ChallengeSupporters(cf.Ctx, &types.QueryChallengeSupportersRequest{ChallengeId: 77})
	require.ErrorIs(t, err, types.ErrChallengeNotFound)
}

// challengesInEveryState has challenges OPEN, UNDER_REVIEW, UPHELD,
// REJECTED and CLOSED, with supporters and evidence, on network Nov 14,
// approved by a tally at Nov 18 00:00:02, and Nov 15, VOTING; the state
// is valid genesis.
func challengesInEveryState(t *testing.T) *challengeFixture {
	cf := tallyChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-18T00:30:00Z")
	supporter := sample.AccAddress()
	cf.License.Set(supporter, 12)
	ids := make([]uint64, 5)
	for i := range ids {
		ids[i] = cf.file(t, ctx, []string{voteDate, "2026-11-15"}[i%2])
		_, err := cf.ms.SupportChallenge(ctx, &types.MsgSupportChallenge{Supporter: supporter, ChallengeId: ids[i]})
		require.NoError(t, err)
	}
	_, err := cf.ms.AddChallengeEvidence(ctx, &types.MsgAddChallengeEvidence{Challenger: cf.challenger, ChallengeId: ids[0], Evidence: &types.EvidenceInput{Summary: "more"}})
	require.NoError(t, err)
	ctx = cf.tx(t, "2026-11-18T00:40:00Z")
	for _, id := range ids[1:] {
		cf.review(t, ctx, id)
	}
	ctx = cf.tx(t, "2026-11-18T00:50:00Z")
	_, err = cf.ms.UpholdChallenge(ctx, &types.MsgUpholdChallenge{Signer: cf.reviewer, ChallengeId: ids[2], ResolutionSummary: "found"})
	require.NoError(t, err)
	require.NoError(t, cf.reject(ctx, ids[3], "0.5", nil))
	_, err = cf.ms.CloseChallenge(ctx, &types.MsgCloseChallenge{Signer: cf.reviewer, ChallengeId: ids[4], ResolutionSummary: "closed"})
	require.NoError(t, err)
	requireBondsHeld(t, cf.Fixture)
	require.NoError(t, cf.Keeper.CheckInvariants(cf.Ctx))
	return cf
}

// tallyChallengeFixture is a challengeFixture whose state is valid
// genesis: network Nov 14 approved by a tally at Nov 18 00:00:02, Nov 15
// VOTING. Challenges go on voteDate from Nov 18 00:30.
func tallyChallengeFixture(t *testing.T) *challengeFixture {
	tf := newTallyFixture(t)
	tf.cast(t, tf.voterWith(t, 1000, 1000), "R")
	tf.blockAt(t, firstTally)
	require.Equal(t, types.StatusApproved, statusOf(t, tf.Fixture, "network", voteDate))
	require.Equal(t, types.StatusVoting, statusOf(t, tf.Fixture, "network", "2026-11-15"))
	cf := &challengeFixture{Fixture: tf.Fixture, ms: tf.ms, challenger: sample.AccAddress(), reviewer: sample.AccAddress(), height: tf.height}
	cf.Bank.Fund(cf.challenger, stake(10_000))
	grantChallengeActions(t, cf.Fixture, cf.reviewer)
	return cf
}

// importChallenges imports gs into a fresh fixture with cf's rules and
// types, its module account funded with funds, as bank's genesis would.
func importChallenges(t *testing.T, cf *challengeFixture, gs *types.GenesisState, funds sdk.Coins) (*keepertest.Fixture, error) {
	t.Helper()
	return cf.ImportFresh(t, gs, funds)
}

// Export then import gives identical state with challenges in every state,
// the index rebuilt, and the invariants hold.
func TestGenesisRoundTripWithChallenges(t *testing.T) {
	cf := challengesInEveryState(t)
	exported, err := cf.Keeper.ExportGenesis(cf.Ctx)
	require.NoError(t, err)
	require.Len(t, exported.Challenges, 5)
	require.Len(t, exported.ChallengeSupporters, 10, "the challenger's and another's on each")
	require.Equal(t, uint64(5), exported.ChallengeSeq)
	statuses := map[types.ChallengeStatus]bool{}
	for _, c := range exported.Challenges {
		statuses[c.Status] = true
	}
	require.Len(t, statuses, 5)
	require.NoError(t, exported.Validate())

	held := cf.Bank.BondBalance()
	_, err = importChallenges(t, cf, exported, held.Sub(stake(1)))
	require.ErrorIs(t, err, types.ErrRecordMismatch, "the module account must hold the bonds")
	f, err := importChallenges(t, cf, exported, held)
	require.NoError(t, err)
	again, err := f.Keeper.ExportGenesis(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, exported, again)
	require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
	n := 0
	require.NoError(t, f.Keeper.ChallengesByDistribution.Walk(f.Ctx, nil, func(collections.Triple[string, uint32, uint64]) (bool, error) {
		n++
		return false, nil
	}))
	require.Equal(t, 5, n)
	// The next id follows the imported sequence.
	ms := newMsgServer(f)
	challenger := sample.AccAddress()
	f.Bank.Fund(challenger, stake(1_000))
	ctx := f.Ctx.WithBlockHeight(cf.height + 1).WithBlockTime(at(t, "2026-11-18T01:30:00Z"))
	res, err := ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: challenger, DistributionType: "network", Date: voteDate, Summary: "x"})
	require.NoError(t, err)
	require.Equal(t, uint64(6), res.ChallengeId)
}

// Genesis refuses challenge records that break the rules.
func TestGenesisChallengeValidation(t *testing.T) {
	cf := challengesInEveryState(t)
	base, err := cf.Keeper.ExportGenesis(cf.Ctx)
	require.NoError(t, err)
	byStatus := func(gs *types.GenesisState, s types.ChallengeStatus) *types.Challenge {
		for i := range gs.Challenges {
			if gs.Challenges[i].Status == s {
				return &gs.Challenges[i]
			}
		}
		t.Fatalf("no %s challenge", s)
		return nil
	}
	dist := func(gs *types.GenesisState, date string) *types.Distribution {
		for i := range gs.Distributions {
			if gs.Distributions[i].DistributionType == "network" && gs.Distributions[i].Day == day(t, date) {
				return &gs.Distributions[i]
			}
		}
		t.Fatalf("no %s", date)
		return nil
	}
	cases := map[string]func(gs *types.GenesisState){
		"id above seq":         func(gs *types.GenesisState) { gs.ChallengeSeq = 4 },
		"duplicate id":         func(gs *types.GenesisState) { gs.Challenges[1].Id = gs.Challenges[0].Id },
		"no distribution":      func(gs *types.GenesisState) { gs.Challenges[0].Day = day(t, "2027-01-01") },
		"open count":           func(gs *types.GenesisState) { dist(gs, voteDate).OpenChallengeCount++ },
		"open on waiting date": func(gs *types.GenesisState) { dist(gs, "2026-11-15").Status = types.StatusWaiting },
		"too many evidence entries": func(gs *types.GenesisState) {
			c := &gs.Challenges[0]
			for len(c.Evidence) <= int(types.MaxEvidenceEntriesCeiling) {
				c.Evidence = append(c.Evidence, c.Evidence[0])
			}
		},
		"no summary":        func(gs *types.GenesisState) { gs.Challenges[0].Summary = "" },
		"no bond":           func(gs *types.GenesisState) { gs.Challenges[0].Bond = sdk.Coin{} },
		"open with summary": func(gs *types.GenesisState) { byStatus(gs, types.ChallengeOpen).ResolutionSummary = "x" },
		"review with uri": func(gs *types.GenesisState) {
			byStatus(gs, types.ChallengeUnderReview).ResolutionUri = "ipfs://" + cidV1
		},
		"open with slashed": func(gs *types.GenesisState) {
			byStatus(gs, types.ChallengeOpen).SlashedAmount = &sdk.Coin{Denom: "stake", Amount: math.ZeroInt()}
		},
		"review with slashed": func(gs *types.GenesisState) {
			byStatus(gs, types.ChallengeUnderReview).SlashedAmount = ptrCoin(stake(0))
		},
		"ruled with no slashed": func(gs *types.GenesisState) { byStatus(gs, types.ChallengeRejected).SlashedAmount = nil },
		"slashed above bond": func(gs *types.GenesisState) {
			byStatus(gs, types.ChallengeRejected).SlashedAmount = ptrCoin(stake(1_001))
		},
		"slashed negative": func(gs *types.GenesisState) {
			byStatus(gs, types.ChallengeClosed).SlashedAmount = &sdk.Coin{Denom: "stake", Amount: math.NewInt(-1)}
		},
		"slashed other coin": func(gs *types.GenesisState) {
			byStatus(gs, types.ChallengeRejected).SlashedAmount = ptrCoin(sdk.NewInt64Coin("other", 500))
		},
		"upheld with slash":       func(gs *types.GenesisState) { byStatus(gs, types.ChallengeUpheld).SlashedAmount = ptrCoin(stake(1)) },
		"ruled with bad uri":      func(gs *types.GenesisState) { byStatus(gs, types.ChallengeClosed).ResolutionUri = "ipfs://notacid" },
		"ruled with no height":    func(gs *types.GenesisState) { byStatus(gs, types.ChallengeClosed).ResolvedHeight = 0 },
		"ruled with no time":      func(gs *types.GenesisState) { byStatus(gs, types.ChallengeClosed).ResolvedTime = nil },
		"support of nothing":      func(gs *types.GenesisState) { gs.ChallengeSupporters[0].ChallengeId = 9 },
		"support twice":           func(gs *types.GenesisState) { gs.ChallengeSupporters[1] = gs.ChallengeSupporters[0] },
		"support with no height":  func(gs *types.GenesisState) { gs.ChallengeSupporters[0].SupportedHeight = 0 },
		"support with no address": func(gs *types.GenesisState) { gs.ChallengeSupporters[0].Address = "" },
		"bad evidence link":       func(gs *types.GenesisState) { gs.Challenges[0].Evidence[0].Uri = "http://x" },
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			exported, err := cf.Keeper.ExportGenesis(cf.Ctx)
			require.NoError(t, err)
			edit(exported)
			require.Error(t, exported.Validate())
		})
	}
	require.NoError(t, base.Validate())
}

// The challenge invariant finds a broken index and a challenge or support
// stored under another key. The invariants' genesis validation
// (CheckExportedGenesis) finds a challenge id above challenge_seq, a
// challenge on a date that does not exist, a wrong open count and a support
// for a missing challenge, so CheckInvariants reports each of them.
func TestChallengeInvariants(t *testing.T) {
	cf := challengesInEveryState(t)
	require.NoError(t, cf.Keeper.CheckChallenges(cf.Ctx))
	require.NoError(t, cf.Keeper.ChallengesByDistribution.Remove(cf.Ctx, collections.Join3("network", day(t, voteDate), uint64(1))))
	require.ErrorContains(t, cf.Keeper.CheckChallenges(cf.Ctx), "challenge index")
	require.ErrorContains(t, cf.Keeper.CheckInvariants(cf.Ctx), "challenge index")

	cf = challengesInEveryState(t)
	c, err := cf.Keeper.Challenges.Get(cf.Ctx, 5)
	require.NoError(t, err)
	require.NoError(t, cf.Keeper.Challenges.Set(cf.Ctx, 6, c))
	require.NoError(t, cf.Keeper.Challenges.Remove(cf.Ctx, 5))
	require.ErrorContains(t, cf.Keeper.CheckChallenges(cf.Ctx), "challenge stored under 6 has id 5")
	require.ErrorContains(t, cf.Keeper.CheckInvariants(cf.Ctx), "challenge stored under 6 has id 5")

	cf = challengesInEveryState(t)
	s, err := cf.Keeper.ChallengeSupporters.Get(cf.Ctx, collections.Join(uint64(1), cf.supporterOf(t, 1)))
	require.NoError(t, err)
	require.NoError(t, cf.Keeper.ChallengeSupporters.Set(cf.Ctx, collections.Join(uint64(2), cf.supporterOf(t, 1)), s))
	require.ErrorContains(t, cf.Keeper.CheckChallenges(cf.Ctx), "is 1/")
	require.ErrorContains(t, cf.Keeper.CheckInvariants(cf.Ctx), "is 1/")

	cf = challengesInEveryState(t)
	require.NoError(t, cf.Keeper.ChallengeSeq.Set(cf.Ctx, 4))
	require.NoError(t, cf.Keeper.CheckChallenges(cf.Ctx))
	require.ErrorContains(t, cf.Keeper.CheckInvariants(cf.Ctx), "challenge 5: ids run from 1 to challenge_seq 4")

	cf = challengesInEveryState(t)
	c, err = cf.Keeper.Challenges.Get(cf.Ctx, 5)
	require.NoError(t, err)
	require.False(t, types.IsUnresolved(c.Status))
	require.NoError(t, cf.Keeper.ChallengesByDistribution.Remove(cf.Ctx, collections.Join3(c.DistributionType, c.Day, uint64(5))))
	c.Day = day(t, "2030-01-01")
	require.NoError(t, cf.Keeper.Challenges.Set(cf.Ctx, 5, c))
	require.NoError(t, cf.Keeper.ChallengesByDistribution.Set(cf.Ctx, collections.Join3(c.DistributionType, c.Day, uint64(5))))
	require.NoError(t, cf.Keeper.CheckChallenges(cf.Ctx))
	require.ErrorContains(t, cf.Keeper.CheckInvariants(cf.Ctx), "challenge 5 is on network 2030-01-01, which has no distribution")

	cf = challengesInEveryState(t)
	d := distributionOf(t, cf.Fixture, "network", "2026-11-15")
	d.OpenChallengeCount = 7
	setDistribution(t, cf.Fixture, d)
	require.NoError(t, cf.Keeper.CheckChallenges(cf.Ctx))
	require.ErrorContains(t, cf.Keeper.CheckInvariants(cf.Ctx), "open_challenge_count 7")

	cf = challengesInEveryState(t)
	require.NoError(t, cf.Keeper.ChallengeSupporters.Set(cf.Ctx, collections.Join(uint64(42), cf.challenger),
		types.ChallengeSupporter{ChallengeId: 42, Address: cf.challenger, SupportedHeight: 1, SupportedTime: at(t, "2026-11-18T00:30:00Z")}))
	require.NoError(t, cf.Keeper.CheckChallenges(cf.Ctx))
	require.ErrorContains(t, cf.Keeper.CheckInvariants(cf.Ctx), "no such challenge")
}

// supporterOf returns the supporter of challenge id's first support.
func (cf *challengeFixture) supporterOf(t *testing.T, id uint64) string {
	t.Helper()
	var who string
	require.NoError(t, cf.Keeper.ChallengeSupporters.Walk(cf.Ctx, collections.NewPrefixedPairRange[uint64, string](id),
		func(key collections.Pair[uint64, string], _ types.ChallengeSupporter) (bool, error) {
			who = key.K2()
			return true, nil
		}))
	require.NotEmpty(t, who)
	return who
}

// The challenger must be an address the chain can pay, since its bond may
// be returned to it (D-50 reworded): one the bank module blocks fails with
// ErrInvalidAddress, takes nothing and writes nothing.
func TestFileChallengeBlockedChallenger(t *testing.T) {
	cf := newChallengeFixture(t)
	ctx := cf.tx(t, "2026-11-10T00:30:00Z")
	cf.Bank.Blocked[cf.challenger] = true
	before := cf.Bank.Balance(cf.challenger, "stake")
	var err error
	writes := storeOps(t, cf.Fixture, func() {
		_, err = cf.ms.FileChallenge(ctx, &types.MsgFileChallenge{Challenger: cf.challenger, DistributionType: "network", Date: "2026-11-02", Summary: "x"})
	})
	require.ErrorIs(t, err, types.ErrInvalidAddress)
	require.Empty(t, writes)
	require.Equal(t, before, cf.Bank.Balance(cf.challenger, "stake"))
	delete(cf.Bank.Blocked, cf.challenger)
	cf.file(t, ctx, "2026-11-02")
}
